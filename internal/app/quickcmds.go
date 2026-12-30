package app

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The Commands tab of the bottom panel is FinalShell's quick command
// panel: the user's groups on the left, the commands of the group chosen
// as buttons on the right, a click on one sending it to the session
// shown. The commands are the same for every host, in quickcommands.json
// (config/quickcommands.go), read the first time the tab shows and
// written, as hosts.json is, on the UI thread as they change.
//
// A command is sent line by line through the command bar's sendLine, as
// if the bar sent each line: in the session's encoding, the folder
// follower told, and each line run kept in the host's history. With
// Enter off the last line goes without its carriage return, typed for
// the user to check; the lines before it still run.
//
// The editor of a command is a window of its own (quickcmds_editor.go).

// quickState is the Commands tab's state.
type quickState struct {
	// store is quickcommands.json's content: nil until read (quick).
	store *config.QuickCommands
	// loadErr is why the file could not be read, shown above the tab
	// until closed. noSave is set when it could not be copied aside
	// either: saving would replace it, so nothing is saved this run.
	loadErr error
	noSave  bool
	saveErr error // why the last save failed, nil once one works

	group  string // the group shown, "" for All
	query  string // the search
	naming *groupNaming
	ed     *quickEditor // the editor window's fields, while it is open
	box    cmdEditor    // the command editor beside the buttons (cmdeditor.go)
}

// groupNaming is the group whose name is being typed in place, in the
// list of groups.
type groupNaming struct {
	id   string // the group renamed; "" for a new one
	text string
}

// quickDrag is a command being dragged: onto another to move it there,
// onto a group to move it into it.
type quickDrag struct{ id string }

// quickGroupDrag reorders groups; it is distinct from a command moved
// into a group so that the two drags cannot change each other's data.
type quickGroupDrag struct{ id string }

// quick returns the quick commands, reading quickcommands.json the first
// time. A file that cannot be read gives an empty list; LoadQuickCommands
// copies a broken one aside first, else nothing is saved over it.
func (a *App) quick() *config.QuickCommands {
	q := &a.quickUI
	if q.store == nil {
		var err error
		q.store, err = config.LoadQuickCommands()
		if err != nil {
			var broken *config.BrokenFileError
			q.loadErr, q.noSave = err, !errors.As(err, &broken)
		}
	}
	return q.store
}

// saveQuick writes the quick commands, and redraws the windows that show
// them. It keeps the error for the tab to show, and returns it.
func (a *App) saveQuick() error {
	q := &a.quickUI
	a.redraw()
	if q.noSave {
		return nil // the banner says so
	}
	q.saveErr = config.SaveQuickCommands(q.store)
	return q.saveErr
}

// quickSession is the session the tab belongs to, nil in a new tab,
// and whether it can send now: a session of the send target
// (sendtarget.go) is connected, its own for Current session.
func (a *App) quickSession() (*Session, bool) {
	s := a.connSession()
	if s == nil || s.isNewTab() {
		s = nil
	}
	return s, len(a.sendTargets(s)) > 0
}

// sendQuick sends cmd to the shell of each session of the send target,
// s's for Current session, line by line, as the bar does: each line
// followed by a carriage return, but the last when cmd's Enter is off.
// In the session's row the terminal then has the keyboard, to press
// Enter there or type on.
func (a *App) sendQuick(s *Session, cmd *config.QuickCommand) {
	lines := config.QuickCommandLines(cmd.Text)
	send := func(t *Session) {
		sendQuickLines(lines, cmd.Enter, func(line string, enter bool) {
			a.sendLine(t, line, enter)
		})
	}
	a.sendToTargets(s, send, func() {
		if s != nil && barLive(s) && a.drawing == nil && a.terminalShown() {
			s.bar.popup, s.bar.toTerm = popupNone, true
		}
	})
	a.changed()
}

// sendQuickLines applies the saved command's Enter option to its last line.
func sendQuickLines(lines []string, enter bool, send func(line string, enter bool)) {
	for i, line := range lines {
		send(line, enter || i < len(lines)-1)
	}
}

// barLine is the line "Put in the command bar" puts there: the command's
// only line, which the bar can hold; false for none.
func (a *App) barLine(s *Session, cmd *config.QuickCommand) (string, bool) {
	lines := config.QuickCommandLines(cmd.Text)
	if s == nil || !barLive(s) || !a.commandBarOn() || len(lines) != 1 || config.HasControl(lines[0], true) {
		return "", false
	}
	return lines[0], true
}

// putInBar puts line in s's command bar, without sending it, the caret
// at its end and the keyboard in the bar; a maximized panel gives the
// terminal its place back, and from a panel window the main window comes
// to the front on the session.
func (a *App) putInBar(s *Session, line string) {
	if a.drawing != nil { // from its panel window: the main window shows it
		if i := slices.Index(a.sessions, s); i >= 0 {
			a.active = i
		}
		a.plat.FocusWindow(a.kind)
		a.redraw()
	}
	s.panelMax = false
	b := &s.bar
	b.popup = popupNone
	b.text, b.newCaret, b.caretSet, b.focus = line, utf8.RuneCountInString(line), true, true
	a.changed()
}

// quickPanel is the Commands tab.
func (a *App) quickPanel() {
	q := &a.quickUI
	store := a.quick()
	a.follow(func() {
		if store.Group(q.group) == nil && q.group != "" {
			q.group = ""
			a.changed()
		}
	})
	s, _ := a.quickSession()
	live := a.live(func() bool { _, live := a.quickSession(); return live })
	tab := ui.Column().Style(style.Grow(1), style.MinHeight(0))
	tab.Children(func() {
		a.quickBanner()
		buttons := func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				a.quickToolbar(s, live)
				a.quickButtons(store, s, live)
			})
		}
		commands := func(buttons func()) {
			ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
				a.quickGroups(store)
				buttons()
			})
		}
		a.withCmdEditor(tab, s, live, commands, buttons)
	})
}

// noteBanner is a note on the tab while msg has one; closes tells whether
// it has a button that closes it, which runs close.
func (a *App) noteBanner(msg func() string, closes func() bool, close func()) {
	ui.Show(a.live(func() bool { return msg() != "" }), func() {
		ui.Row().Style(style.Gap(8), style.Padding(4, 8), style.Align(style.Center), style.Background(colors.warningBanner)).Children(func() {
			ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(13), style.NoShrink(true))
			ui.Text(a.live(msg)).Style(style.Grow(1), style.MinWidth(0))
			ui.Show(a.live(closes), func() {
				widgets.IconButton("x", locales.Close()).Style(style.Width(20), style.Height(20)).OnClick(a.on(close))
			})
		})
	})
}

// quickBanner says why the file could not be read or saved.
func (a *App) quickBanner() {
	q := &a.quickUI
	a.noteBanner(func() string {
		var broken *config.BrokenFileError
		switch {
		case q.saveErr != nil:
			return locales.ErrSaveFailed(q.saveErr.Error())
		case errors.As(q.loadErr, &broken):
			return locales.QuickLoadBroken(filepath.Base(broken.Copy))
		case q.loadErr != nil:
			return locales.QuickLoadFailed(q.loadErr.Error())
		}
		return ""
	}, func() bool {
		// The file not saved over stays said, as long as it is so.
		return q.saveErr != nil || !q.noSave
	}, func() {
		if q.saveErr != nil {
			q.saveErr = nil
		} else {
			q.loadErr = nil
		}
	})
}

// quickGroupsWidth is the width of the list of groups, in DIPs.
const quickGroupsWidth = 170

// quickGroups is the list of groups at the tab's left: All, the user's
// groups, and New group.
func (a *App) quickGroups(store *config.QuickCommands) {
	q := &a.quickUI
	naming := func(id string) func() bool {
		return a.live(func() bool { return q.naming != nil && q.naming.id == id })
	}
	ui.Column().Style(style.Width(quickGroupsWidth), style.NoShrink(true), style.BorderColor(colors.line), style.BorderWidth(0, 1, 0, 0)).Children(func() {
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(6), style.Gap(2)).Children(func() {
			a.quickGroupRow(store, nil)
			ui.For(a.live(func() []*config.QuickGroup { return slices.Clone(store.Groups) }), func(g *config.QuickGroup) string { return g.ID }, func(g *config.QuickGroup) {
				ui.Show(naming(g.ID), a.groupNameField, func() { a.quickGroupRow(store, g) })
			})
			ui.Show(naming(""), a.groupNameField, func() {
				ui.Row().Style(style.Gap(4), style.Padding(6, 8), style.Align(style.Center), style.Cursor(style.CursorPointer), style.TextColor(style.Palette.Accent)).Children(func() {
					ui.Icon(icons.Get("plus")).Style(style.FontSize(13))
					ui.Text(locales.QuickNewGroup()).Style(style.SingleLine(true))
				}).OnClick(a.on(func() {
					q.naming = &groupNaming{text: locales.QuickNewGroup()}
				}))
			})
		})
	})
}

// quickGroupRow is the row of g, or of All for nil: a click shows its
// commands, dragging a group reorders it, a command dropped on a group
// moves into it, and a group's context menu renames or deletes it.
func (a *App) quickGroupRow(store *config.QuickCommands, g *config.QuickGroup) {
	q := &a.quickUI
	id := ""
	name := locales.QuickAll
	count := func() int { return len(store.Commands) }
	if g != nil {
		id = g.ID
		name = func() string { return g.Name }
		count = func() int { return len(store.InGroup(g.ID)) }
	}
	on := a.live(func() bool { return q.group == id })
	into := ui.NewSignal(false) // a command is dragged over the group
	row := ui.Row().Style(style.Gap(6), style.Padding(5, 8), style.Radius(5), style.Align(style.Center), style.Cursor(style.CursorPointer), style.BorderWidth(1),
		style.BorderColor(func() style.Color {
			if into.Get() {
				return style.Palette.Accent
			}
			return style.Transparent
		}),
		style.Dynamic(func() style.Attr {
			if on() {
				return style.Of(style.Background(style.Palette.Selection), style.TextColor(style.Palette.Accent))
			}
			return style.Of(style.Hover(style.Background(style.Palette.SurfaceHover)))
		})).Label(a.live(name))
	if g != nil {
		row.Style(style.Cursor(style.CursorGrab)).Drag(quickGroupDrag{id})
		dragFade(row, whole)
		// place is where a group dragged over the row would go: before it,
		// after it, or neither.
		place := 0
		after := func(at ui.Point) bool {
			b := row.Bounds()
			return at.Y-b.Y >= b.H/2
		}
		show := func(p int) {
			if p != place {
				place = p
				row.Repaint()
			}
		}
		row.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if place == 0 {
				return
			}
			y := r.Y
			if place > 0 {
				y += r.H
			}
			p.Fill(ui.Rect{X: r.X + 4, Y: y - 1, W: r.W - 8, H: 2}, style.Palette.Accent, 1)
		})
		row.OnDragMove(func(d quickGroupDrag, at ui.Point) {
			switch {
			case d.id == id || store.Group(d.id) == nil:
				show(0)
			case after(at):
				show(1)
			default:
				show(-1)
			}
		}).OnDragOver(func(_ quickGroupDrag, over bool) {
			if !over {
				show(0)
			}
		}).OnDrop(func(d quickGroupDrag, at ui.Point) {
			show(0)
			if store.MoveGroup(d.id, id, after(at)) {
				a.saveQuick()
			}
		}).OnDragOver(func(_ quickDrag, over bool) { into.Set(over) }).OnDrop(func(d quickDrag, _ ui.Point) {
			into.Set(false)
			if cmd := store.Command(d.id); cmd != nil && cmd.Group != g.ID {
				cmd.Group = g.ID
				a.saveQuick()
			}
		})
		row.ContextMenu(func(m *ui.Menu) {
			m.Item(locales.Rename()).OnClick(a.on(func() {
				q.naming = &groupNaming{id: g.ID, text: g.Name}
			}))
			m.Separator()
			m.Item(locales.Delete()).Danger().OnClick(func() { a.askDeleteGroup(g) })
		})
	}
	row.Children(func() {
		ui.Text(a.live(name)).Style(style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0),
			style.FontWeight(func() style.Weight { return rowWeight(on()) }))
		ui.Text(a.live(func() string { return strconv.Itoa(count()) })).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
	})
	row.OnClick(a.on(func() { q.group = id }))
}

// groupNameField is the field in place of a group's name, or of New
// group: Enter, or the focus going elsewhere, keeps the name typed, and
// Escape gives it up. An empty name keeps none.
func (a *App) groupNameField() {
	n := a.quickUI.naming
	if n == nil {
		return
	}
	end := func(keep bool) {
		if a.quickUI.naming == n {
			a.endGroupNaming(keep)
			a.changed()
		}
	}
	in := ui.TextInput(a.bound(&n.text)).OnSubmit(func() { end(true) })
	in.SetTextSelection(0, utf8.RuneCountInString(n.text))
	in.Style(style.Width(style.Fill), style.MinWidth(0)).Label(locales.QuickGroupName()).AutoFocus().
		OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 || k.Key != ui.KeyEscape {
				return false
			}
			end(false)
			return true
		}).OnPressOutside(func() { end(true) }).OnFocusLeave(func() {
		if !in.FocusWithin() { // not as the user switches apps, see renameField
			end(true)
		}
	})
}

// endGroupNaming hides the group name field, adding the group or
// renaming it when keep is set.
func (a *App) endGroupNaming(keep bool) {
	q := &a.quickUI
	n := q.naming
	q.naming = nil
	name := oneLine(n.text)
	if !keep || name == "" {
		return
	}
	store := a.quick()
	if n.id == "" {
		q.group = store.AddGroup(name).ID
	} else if g := store.Group(n.id); g != nil && g.Name != name {
		g.Name = name
	} else {
		return
	}
	a.saveQuick()
}

// oneLine is s trimmed, its control characters as blanks.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// askDeleteGroup asks, then deletes g; its commands stay, in no group.
func (a *App) askDeleteGroup(g *config.QuickGroup) {
	q := Confirmation{
		Title:   locales.AppTitle(),
		Message: locales.QuickDeleteGroupTitle(g.Name),
		Detail:  locales.QuickDeleteGroupDetail(),
		OK:      locales.Delete(),
		Cancel:  locales.Cancel(),
		Parent:  a.here(),
	}
	id := g.ID
	go func() {
		if a.plat.Confirm(q) {
			a.post(func() {
				if a.quick().RemoveGroup(id) {
					a.saveQuick()
				}
			})
		}
	}()
}

// askDeleteQuick asks, then deletes cmd.
func (a *App) askDeleteQuick(cmd *config.QuickCommand) {
	q := Confirmation{
		Title:   locales.AppTitle(),
		Message: locales.QuickDeleteTitle(cmd.Title()),
		Detail:  locales.QuickDeleteDetail(),
		OK:      locales.Delete(),
		Cancel:  locales.Cancel(),
		Parent:  a.here(),
	}
	id := cmd.ID
	go func() {
		if a.plat.Confirm(q) {
			a.post(func() {
				if a.quick().RemoveCommand(id) {
					a.saveQuick()
				}
			})
		}
	}()
}

// quickToolbar is the row above the buttons: New command, the command
// editor's toggle, why the buttons are disabled, Send to and the search.
func (a *App) quickToolbar(s *Session, live func() bool) {
	// Narrow, as in the right column or beside the command editor, it
	// wraps: Send to and the search go to a row of their own, at its end.
	// While the command editor shows, Send to is the one by its Send.
	ui.Row().Style(style.Padding(6, 8), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
		ui.Button("").Label(locales.QuickNewCommand()).Style(style.NoShrink(true)).Children(func() {
			ui.Icon(icons.Get("plus")).Style(style.FontSize(13))
			ui.Text(locales.QuickNewCommand()).Style(style.SingleLine(true))
		}).OnClick(a.on(a.newQuickCommand))
		a.cmdEditorToggle()
		a.check(locales.QuickNamesOnly(), func() bool { return a.settings.QuickCommandNamesOnly }, a.setQuickCommandNamesOnly).Style(style.NoShrink(true))
		ui.Show(func() bool { return !live() && s != nil }, func() {
			widgets.Muted(locales.QuickOffline()).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		})
		ui.Row().Style(style.Grow(1), style.Basis(searchMinWidth), style.MinWidth(0), style.Gap(8), style.Wrap(true), style.Justify(style.End), style.Align(style.Center)).Children(func() {
			beside := a.live(func() bool { return a.quickUI.box.shown })
			ui.Show(func() bool { return !beside() }, func() { a.quickTarget("quick") })
			ui.SearchField(a.bound(&a.quickUI.query)).Placeholder(func() string {
				// Beside the command editor the search has little room:
				// the short one fits its least width.
				if beside() {
					return locales.QuickSearchShort()
				}
				return locales.QuickSearch()
			}).Label(locales.QuickSearch()).Style(style.Basis(220), style.Shrink(1), style.MinWidth(searchMinWidth))
		})
	})
}

// A failed save restores the previous display and reports why it could not
// be kept, so the checkbox agrees with the choice used after a restart.
func (a *App) setQuickCommandNamesOnly(on bool) {
	previous := a.settings.QuickCommandNamesOnly
	a.settings.QuickCommandNamesOnly = on
	if err := a.saveSettings(a.settings); err != nil {
		a.settings.QuickCommandNamesOnly = previous
		a.notify(locales.ErrSaveFailed(err.Error()))
	}
	a.changed()
}

// searchMinWidth is the least width of the toolbar's search, in DIPs.
const searchMinWidth = 100

// shownQuick are the commands the buttons show: the group's, or every
// one under All, that the search finds in their names or their text,
// ignoring case.
func (a *App) shownQuick(store *config.QuickCommands) []*config.QuickCommand {
	cmds := store.InGroup(a.quickUI.group)
	query := strings.ToLower(strings.TrimSpace(a.quickUI.query))
	if query == "" {
		return cmds
	}
	var out []*config.QuickCommand
	for _, c := range cmds {
		if strings.Contains(strings.ToLower(c.Title()), query) || strings.Contains(strings.ToLower(c.Text), query) {
			out = append(out, c)
		}
	}
	return out
}

// quickButtons are the commands shown, as buttons in rows that wrap. A
// command dropped on another takes its place; dropped after the last, it
// goes to the end.
func (a *App) quickButtons(store *config.QuickCommands, s *Session, live func() bool) {
	cmds := ui.NewMemoFunc(a.live(func() []*config.QuickCommand { return slices.Clone(a.shownQuick(store)) }), slices.Equal)
	area := ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		row := ui.Row().Style(style.Wrap(true), style.Gap(6), style.Padding(2, quickRowPadding, 8, quickRowPadding))
		limit := ui.NewMemo(func() float32 { return quickButtonLimit(row.Size().Get().Width) })
		row.Children(func() {
			ui.For(cmds, func(cmd *config.QuickCommand) string { return cmd.ID }, func(cmd *config.QuickCommand) {
				a.quickButton(store, s, live, limit.Get, cmd)
			})
		})
		ui.Show(func() bool { return len(cmds.Get()) == 0 }, func() {
			widgets.Muted(a.live(func() string {
				switch {
				case len(store.Commands) == 0:
					return locales.QuickNone()
				case strings.TrimSpace(a.quickUI.query) != "":
					return locales.QuickNoMatches()
				}
				return locales.QuickNoneInGroup()
			})).Style(style.Padding(4, 10))
		})
	})
	area.OnDrop(func(d quickDrag, _ ui.Point) {
		if store.MoveCommand(d.id, "") {
			a.saveQuick()
		}
	})
}

// quickButtonMaxWidth is the most a command's button takes, in DIPs; it
// never takes more than the panel's width either. quickRowPadding is the
// padding of the buttons' row at each side.
const (
	quickButtonMaxWidth = 420
	quickRowPadding     = 8
)

// quickButtonLimit is the most a button of the buttons' row, rowW wide,
// can be wide: the row's content, up to quickButtonMaxWidth. quickButton
// measures the name against it, to tell what else the button has room
// for. A row not laid out yet (0) gives the maximum.
func quickButtonLimit(rowW float32) float32 {
	limit := float32(quickButtonMaxWidth)
	if w := rowW - 2*quickRowPadding; w > 0 {
		limit = min(limit, w)
	}
	return limit
}

// quickPreviewLeast is how many characters of a command its gray line
// shows at least, before the ellipsis: with room for fewer the line is
// left out, rather than be an ellipsis alone.
const quickPreviewLeast = 3

// quickButton is cmd's button: its name and, in gray, its one line, or
// how many lines it has. The name has the room first, of limit, the most
// the button can be wide: the gray line gets what the name leaves and is
// cut to it, and is left out when that would not show quickPreviewLeast
// characters of it; the count of lines is left out when the name does not
// fit beside it; the name is cut only when it does not fit alone. MyGo's
// flex shrink would take from the name as well, so the name is measured.
// A click sends the command; it drags, and takes a command dropped on
// it; its context menu has the rest. Its tooltip is quickCommandTooltip's.
func (a *App) quickButton(store *config.QuickCommands, s *Session, live func() bool, limit func() float32, cmd *config.QuickCommand) {
	// The padding, gap and border are the theme's for a button, set here
	// so that the room counted by quickLook is the room the button has.
	over := ui.NewSignal(false) // another command is dragged over it
	btn := ui.Button("").Label(a.live(cmd.Title)).Description(a.live(func() string { return cmd.Text })).AccessDisabled(func() bool { return !live() }).
		Style(style.MaxWidth(limit), style.MinWidth(0), style.Padding(space(1.5), space(3.5)), style.Gap(space(1.5)), style.BorderWidth(quickBorder),
			style.BorderColor(func() style.Color {
				if over.Get() {
					return style.Palette.Accent
				}
				return style.Palette.Border
			})).Drag(quickDrag{cmd.ID})
	dragFade(btn, func() float32 {
		if !live() {
			return 0.5
		}
		return 1
	})
	btn.Children(func() {
		ui.DynamicOn(a.live(func() quickLook { return quickLookOf(cmd, limit(), a.settings.QuickCommandNamesOnly) }), func(look quickLook) {
			// Beside its gray line or its count the name fits whole, and
			// does not give way; alone it is cut where the button ends.
			nameShrink := float32(1)
			if look.preview != "" || look.badge != "" {
				nameShrink = 0
			}
			ui.Text(look.title).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(nameShrink))
			switch {
			case look.badge != "":
				ui.Text(look.badge).Style(style.FontSize(quickBadgeFontSize), style.TextColor(style.Palette.TextMuted), style.Padding(0, quickBadgePadX), style.BorderWidth(quickBorder), style.BorderColor(style.Palette.Border), style.Radius(3), style.SingleLine(true), style.NoShrink(true))
			case look.preview != "":
				ui.Text(look.preview).Style(style.Font("monospace"), style.FontSize(quickPreviewFontSize), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			}
		})
	})
	quickCommandTooltip(btn, a.live(func() string {
		if strings.TrimSpace(cmd.Name) != "" {
			return cmd.Title() + "\n" + cmd.Text
		}
		return cmd.Text
	}))
	btn.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.QuickSend()).Disabled(!live()).OnClick(a.on(func() { a.sendQuick(s, cmd) }))
		line, ok := a.barLine(s, cmd)
		m.Item(locales.QuickPutInBar()).Disabled(!ok).OnClick(a.on(func() { a.putInBar(s, line) }))
		m.Separator()
		m.Item(locales.QuickEdit()).OnClick(a.on(func() { a.editQuickCommand(cmd) }))
		m.Item(locales.QuickDuplicate()).OnClick(a.on(func() {
			dup := *cmd
			if n := strings.TrimSpace(cmd.Name); n != "" {
				dup.Name = locales.QuickCopyName(n)
			}
			store.AddCommand(&dup, cmd.ID)
			a.saveQuick()
		}))
		m.Submenu(locales.QuickMoveTo(), func(m *ui.Menu) {
			to := func(group string) func() {
				return func() {
					if cmd.Group != group {
						cmd.Group = group
						a.saveQuick()
					}
				}
			}
			m.Item(locales.QuickNoGroup()).ID("no-group").Radio(store.Group(cmd.Group) == nil).OnClick(to(""))
			for _, g := range store.Groups {
				m.Item(g.Name).ID("group-" + g.ID).Radio(cmd.Group == g.ID).OnClick(to(g.ID))
			}
		})
		m.Separator()
		m.Item(locales.Delete()).Danger().OnClick(func() { a.askDeleteQuick(cmd) })
	})
	btn.OnDragOver(func(_ quickDrag, on bool) { over.Set(on) }).OnDrop(func(d quickDrag, _ ui.Point) {
		over.Set(false)
		if store.MoveCommand(d.id, cmd.ID) {
			a.saveQuick()
		}
	})
	btn.OnClick(a.on(func() {
		if _, live := a.quickSession(); live {
			a.sendQuick(s, cmd)
		}
	}))
}

// The measures of a command's button that quickLookOf counts, besides
// the theme's.
const (
	quickBorder          = 1
	quickPreviewFontSize = 12
	quickBadgeFontSize   = 11
	quickBadgePadX       = 4
)

// quickLook is what a command's button shows: its name, and its gray
// line or its count of lines where there is room.
type quickLook struct{ title, preview, badge string }

func quickLookOf(cmd *config.QuickCommand, limit float32, namesOnly bool) quickLook {
	lines := config.QuickCommandLines(cmd.Text)
	look := quickLook{title: cmd.Title()}
	width := func(s, font string, size float32) float32 {
		return ui.ShapeText(s, style.Of(style.Font(font), style.FontSize(size)), 0).Width
	}
	// room is what the name leaves in the button for what follows it,
	// after the gap between them; a DIP is kept for the rounding.
	font := lightTheme.Font
	room := limit - 2*(space(3.5)+quickBorder) - width(look.title, font, lightTheme.FontSize) - space(1.5) - 1
	switch {
	case namesOnly:
		// The title uses the first nonblank command line when unnamed.
		// Hide only the inline details; keep the tooltip and command intact.
	case len(lines) > 1:
		badge := locales.QuickLines(len(lines))
		if room >= width(badge, font, quickBadgeFontSize)+2*(quickBadgePadX+quickBorder) {
			look.badge = badge
		}
	case len(lines) == 1 && strings.TrimSpace(cmd.Name) != "":
		preview := strings.TrimSpace(lines[0])
		least := preview
		if r := []rune(preview); len(r) > quickPreviewLeast {
			least = string(r[:quickPreviewLeast]) + "…"
		}
		if room >= width(least, "monospace", quickPreviewFontSize) {
			look.preview = preview
		}
	}
	return look
}

// quickCommandTooltip shows text, a command under its name, by its
// button: above it, or below where there is more room. A command that
// would run past the window's edge is cut to the lines that fit, and
// ends with a line telling where the whole of it can be read.
func quickCommandTooltip(button ui.Element, text func() string) {
	c := ui.Current()
	button.TooltipPlacement(ui.Placement{Side: ui.SideTop, Offset: space(1.5)})
	ui.TooltipBase(button, text, func(tip ui.Element) {
		text := ui.Untrack(text)
		const edge = 4
		padX, padY, gap := space(2), space(1.25), space(1.5)
		size := c.Size().Peek()
		maxWidth := min(space(120), size.Width-2*edge)
		fontSize := lightTheme.FontSize - 1
		lineHeight := fontSize * 1.5
		box := button.Bounds()
		room := max(box.Y, size.Height-box.Y-box.H) - edge - gap - 2*padY
		maxLines := max(1, int(room/lineHeight))
		textHeight := ui.ShapeText(text, style.Of(style.Font(lightTheme.Font), style.FontSize(fontSize), style.FixedLineHeight(lineHeight)), maxWidth-2*padX).Height
		more := textHeight > float32(maxLines)*lineHeight
		if more {
			maxLines = max(1, maxLines-1)
		}

		tip.Style(style.MaxWidth(maxWidth), style.Padding(padY, padX), style.Radius(space(1.25)),
			style.Background(style.Palette.Text), style.TextColor(style.Palette.Background), style.FontSize(fontSize),
			style.Shadow(style.BoxShadow{Y: 2, Blur: 8, Color: style.RGBA(0, 0, 0, 0.2)})).
			Children(func() {
				ui.Text(text).Style(style.FixedLineHeight(lineHeight), style.MaxLines(maxLines))
				if more {
					ui.Text(locales.QuickTooltipMore()).Style(style.FixedLineHeight(lineHeight), style.SingleLine(true))
				}
			})
	})
}
