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

	// fit is what the buttons were last fitted to (quickButtonLimit).
	fit quickFit
}

// quickFit is the width the buttons' row had and the window's when the
// buttons were last built, and how many frames in a row were asked for
// because only the row's changed.
type quickFit struct {
	row, win float32
	settling int
}

// groupNaming is the group whose name is being typed in place, in the
// list of groups.
type groupNaming struct {
	id    string // the group renamed; "" for a new one
	text  string
	fresh bool // focus the field, its text selected, as it shows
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
	c := ui.Current()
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
	// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
	c.Invalidate()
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
	c := ui.Current()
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
	// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
	c.Invalidate()
}

// quickPanel is the Commands tab.
func (a *App) quickPanel() {
	q := &a.quickUI
	store := a.quick()
	if store.Group(q.group) == nil {
		q.group = ""
	}
	s, live := a.quickSession()
	tab := ui.Column().Key("quick-commands").Style(style.Grow(1), style.MinHeight(0))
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

// quickBanner says why the file could not be read or saved.
func (a *App) quickBanner() {
	q := &a.quickUI
	var msg string
	var broken *config.BrokenFileError
	switch {
	case q.saveErr != nil:
		msg = locales.ErrSaveFailed(q.saveErr.Error())
	case errors.As(q.loadErr, &broken):
		msg = locales.QuickLoadBroken(filepath.Base(broken.Copy))
	case q.loadErr != nil:
		msg = locales.QuickLoadFailed(q.loadErr.Error())
	default:
		return
	}
	ui.Row().Style(style.Gap(8), style.Padding(4, 8), style.Align(style.Center), style.Background(colors.warningBanner)).Children(func() {
		ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(13), style.NoShrink(true))
		ui.Text(msg).Style(style.Grow(1), style.MinWidth(0))
		// The file not saved over stays said, as long as it is so.
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if !(q.saveErr == nil && q.noSave) && widgets.IconButton("x", locales.Close()).Style(style.Width(20), style.Height(20)).Clicked() {
			if q.saveErr != nil {
				q.saveErr = nil
			} else {
				q.loadErr = nil
			}
		}
	})
}

// quickGroupsWidth is the width of the list of groups, in DIPs.
const quickGroupsWidth = 170

// quickGroups is the list of groups at the tab's left: All, the user's
// groups, and New group.
func (a *App) quickGroups(store *config.QuickCommands) {
	q := &a.quickUI
	var act func()
	ui.Column().Style(style.Width(quickGroupsWidth), style.NoShrink(true), style.BorderColor(colors.line), style.BorderWidth(0, 1, 0, 0)).Children(func() {
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(6), style.Gap(2)).Children(func() {
			a.quickGroupRow(store, nil, &act)
			for _, g := range store.Groups {
				a.quickGroupRow(store, g, &act)
			}
			if q.naming != nil && q.naming.id == "" {
				a.groupNameField()
				return
			}
			add := ui.Row().Key("new-group").Style(style.Gap(4), style.Padding(6, 8), style.Align(style.Center), style.Cursor(style.CursorPointer), style.TextColor(style.Palette.Accent)).Children(func() {
				ui.Icon(icons.Get("plus")).Style(style.FontSize(13))
				ui.Text(locales.QuickNewGroup()).Style(style.SingleLine(true))
			})
			// TODO(mygo 1.0): this handler changes q.naming, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			add.OnClick(func() {
				q.naming = &groupNaming{text: locales.QuickNewGroup(), fresh: true}
			})
		})
	})
	// Build every row against the same order before applying a drop.
	if act != nil {
		act()
	}
}

// quickGroupRow is the row of g, or of All for nil: a click shows its
// commands, dragging a group reorders it, a command dropped on a group
// moves into it, and a group's context menu renames or deletes it.
func (a *App) quickGroupRow(store *config.QuickCommands, g *config.QuickGroup, act *func()) {
	q := &a.quickUI
	id, name, count := "", locales.QuickAll(), len(store.Commands)
	if g != nil {
		id, name, count = g.ID, g.Name, len(store.InGroup(g.ID))
		if q.naming != nil && q.naming.id == id {
			a.groupNameField()
			return
		}
	}
	on := q.group == id
	row := ui.Row().Key("group-"+id).Style(style.Gap(6), style.Padding(5, 8), style.Radius(5), style.Align(style.Center), style.Cursor(style.CursorPointer), style.BorderWidth(1), style.BorderColor(style.Transparent)).Label(name)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if on {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(style.Palette.Selection).TextColor(style.Palette.Accent)
	} else if row.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(style.Palette.SurfaceHover)
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if g != nil {
		// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
		row.Cursor(style.CursorGrab).Drag(quickGroupDrag{id})
		// TODO(mygo 1.0): Dragging() is gone: use .OnDragging(func(bool) { … })
		if row.Dragging() {
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			row.Style(ui.LiveOpacity(0.4))
		}
		// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
		_, y, _ := row.PointerPosition()
		after := y >= row.Bounds().H/2
		// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
		if d, over := ui.DragOver[quickGroupDrag](row); over && d.id != id && store.Group(d.id) != nil {
			row.DrawOver(func(p *ui.Painter, r ui.Rect) {
				y := r.Y
				if after {
					y += r.H
				}
				p.Fill(ui.Rect{X: r.X + 4, Y: y - 1, W: r.W - 8, H: 2}, style.Palette.Accent, 1)
			})
		}
		// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
		if d, ok := ui.Drop[quickGroupDrag](row); ok {
			*act = func() {
				if store.MoveGroup(d.id, id, after) {
					a.saveQuick()
				}
			}
		}
		if _, over := ui.DragOver[quickDrag](row); over {
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			row.Border(1, style.Palette.Accent)
		}
		if d, ok := ui.Drop[quickDrag](row); ok {
			if cmd := store.Command(d.id); cmd != nil && cmd.Group != g.ID {
				cmd.Group = g.ID
				a.saveQuick()
			}
		}
		row.ContextMenu(func(m *ui.Menu) {
			// TODO(mygo 1.0): this handler changes q.naming, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			m.Item(locales.Rename()).OnClick(func() {
				q.naming = &groupNaming{id: g.ID, text: g.Name, fresh: true}
			})
			m.Separator()
			m.Item(locales.Delete()).Danger().OnClick(func() {
				a.askDeleteGroup(g)
			})
		})
	}
	row.Children(func() {
		t := ui.Text(name).Style(style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
		if on {
			// TODO(mygo 1.0): .Bold is an attribute now: put s.FontWeight(s.Bold) in the element's Style, given a signal or a function of the state
			t.Bold()
		}
		ui.Text(strconv.Itoa(count)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
	})
	// TODO(mygo 1.0): this handler changes q.group, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	row.OnClick(func() {
		q.group = id
	})
}

// groupNameField is the field in place of a group's name, or of New
// group: Enter, or the focus going elsewhere, keeps the name typed, and
// Escape gives it up. An empty name keeps none.
func (a *App) groupNameField() {
	n := a.quickUI.naming
	// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep n.text in a *ui.Signal and pass it
	in := ui.TextInput(&n.text).Key("group-name").Style(style.Width(style.Fill), style.MinWidth(0)).Label(locales.QuickGroupName())
	// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
	// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
	// TODO(mygo 1.0): PressedOutside() is gone: run the code in .OnPressOutside(func() { … })
	// TODO(mygo 1.0): FocusLeft() is gone: run the code in .OnFocusLeave(func() { … })
	switch {
	case n.fresh:
		n.fresh = false
		// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
		in.Focus().SetTextSelection(0, utf8.RuneCountInString(n.text))
	case in.Submitted():
		a.endGroupNaming(true)
	case in.Shortcut(0, ui.KeyEscape):
		a.endGroupNaming(false)
	case in.PressedOutside():
		a.endGroupNaming(true)
	case in.FocusLeft() && !in.FocusWithin():
		a.endGroupNaming(true)
	}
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
func (a *App) quickToolbar(s *Session, live bool) {
	// Narrow, as in the right column or beside the command editor, it
	// wraps: Send to and the search go to a row of their own, at its end.
	// While the command editor shows, Send to is the one by its Send.
	ui.Row().Style(style.Padding(6, 8), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
		add := ui.Button("").Label(locales.QuickNewCommand()).Style(style.NoShrink(true)).Children(func() {
			ui.Icon(icons.Get("plus")).Style(style.FontSize(13))
			ui.Text(locales.QuickNewCommand()).Style(style.SingleLine(true))
		})
		add.OnClick(func() {
			a.newQuickCommand()
		})
		a.cmdEditorToggle()
		if !live && s != nil {
			widgets.Muted(locales.QuickOffline()).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		}
		ui.Row().Style(style.Grow(1), style.Basis(searchMinWidth), style.MinWidth(0), style.Gap(8), style.Wrap(true), style.Justify(style.End), style.Align(style.Center)).Children(func() {
			// Beside the command editor the search has little room: its
			// placeholder is the short one, which fits its least width.
			placeholder := locales.QuickSearch()
			if a.quickUI.box.shown {
				placeholder = locales.QuickSearchShort()
			} else {
				a.quickTarget("quick")
			}
			// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep a.quickUI.query in a *ui.Signal and pass it
			ui.SearchField(&a.quickUI.query).Placeholder(placeholder).Label(locales.QuickSearch()).Style(style.Basis(220), style.Shrink(1), style.MinWidth(searchMinWidth))
		})
	})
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
func (a *App) quickButtons(store *config.QuickCommands, s *Session, live bool) {
	cmds := a.shownQuick(store)
	// What the buttons ask that changes the list is done after it is
	// built: the loop goes on over the list as it was.
	var act func()
	area := ui.ScrollView().Key("quick-buttons").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		row := ui.Row().Key("quick-row").Style(style.Wrap(true), style.Gap(6), style.Padding(2, quickRowPadding, 8, quickRowPadding))
		limit := a.quickButtonLimit(row)
		row.Children(func() {
			for _, cmd := range cmds {
				a.quickButton(store, s, live, limit, cmd, &act)
			}
		})
		if len(cmds) == 0 {
			msg := locales.QuickNoneInGroup()
			switch {
			case len(store.Commands) == 0:
				msg = locales.QuickNone()
			case strings.TrimSpace(a.quickUI.query) != "":
				msg = locales.QuickNoMatches()
			}
			widgets.Muted(msg).Style(style.Padding(4, 10))
		}
	})
	// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d, ok := ui.Drop[quickDrag](area); ok {
		act = func() {
			if store.MoveCommand(d.id, "") {
				a.saveQuick()
			}
		}
	}
	if act != nil {
		act()
	}
}

// quickButtonMaxWidth is the most a command's button takes, in DIPs; it
// never takes more than the panel's width either. quickRowPadding is the
// padding of the buttons' row at each side.
const (
	quickButtonMaxWidth = 420
	quickRowPadding     = 8
)

// quickButtonLimit is the most a button of row can be wide: the row's
// content, up to quickButtonMaxWidth. quickButton measures the name
// against it, to tell what else the button has room for.
//
// MyGo lays a frame out after it is built, so the width is the one the
// last frame gave the row: a frame built as the window or the panel is
// resized fits its buttons to the width before. One more frame is asked
// for then, which has the new width: at once when the window's size
// changed, and when the row's width is another than the one last seen, as
// after a divider moved or the scrollbar came, twice in a row at most so
// that two widths that bring each other about cannot go on forever. The
// first frame the row shows in has no width yet, and takes the maximum.
func (a *App) quickButtonLimit(row ui.Element) float32 {
	c := ui.Current()
	fit := &a.quickUI.fit
	rowW := row.Bounds().W
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	winW, _ := c.Size()
	switch {
	case winW != fit.win:
		fit.settling = 0
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	case rowW != fit.row && fit.settling < 2:
		fit.settling++
		c.Invalidate()
	case rowW == fit.row:
		fit.settling = 0
	}
	fit.row, fit.win = rowW, winW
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
func (a *App) quickButton(store *config.QuickCommands, s *Session, live bool, limit float32, cmd *config.QuickCommand, act *func()) {
	c := ui.Current()
	lines := config.QuickCommandLines(cmd.Text)
	title := cmd.Title()
	named := strings.TrimSpace(cmd.Name) != ""
	tip := cmd.Text
	if named {
		tip = title + "\n" + tip
	}
	// The padding, gap and border are the theme's for a button, set here
	// so that the room counted below is the room the button has.
	t := c.Theme()
	const border = 1
	padX, gap := t.Space(3.5), t.Space(1.5)
	// TODO(mygo 1.0): .Padding(t.Space(1.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	btn := ui.Button("").Key(cmd.ID).Label(title).Description(cmd.Text).AccessDisabled(!live).
		Style(style.MaxWidth(style.Percent(100)), style.MinWidth(0), style.Padding(t.Space(1.5), padX), style.Gap(gap), style.BorderWidth(border), style.BorderColor(style.Palette.Border)).Drag(quickDrag{cmd.ID})
	// TODO(mygo 1.0): Dragging() is gone: use .OnDragging(func(bool) { … })
	switch {
	case btn.Dragging():
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		btn.Style(ui.LiveOpacity(0.4))
	case !live:
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		btn.Style(ui.LiveOpacity(0.5))
	}
	// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if _, over := ui.DragOver[quickDrag](btn); over {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		btn.Border(border, style.Palette.Accent)
	}
	const (
		previewFontSize = 12
		badgeFontSize   = 11
		badgePadX       = 4
	)
	width := func(s string, f ui.Font) float32 {
		// TODO(mygo 1.0): ui.ShapeText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
		w, _ := ui.ShapeText(s, f, 0).Size()
		return w
	}
	// room is what the name leaves in the button for what follows it,
	// after the gap between them; a DIP is kept for the rounding.
	room := limit - 2*(padX+border) - width(title, ui.Font{Family: t.Font, Size: t.FontSize}) - gap - 1
	preview, badge := "", ""
	switch {
	case len(lines) > 1:
		badge = locales.QuickLines(len(lines))
		if room < width(badge, ui.Font{Family: t.Font, Size: badgeFontSize})+2*(badgePadX+border) {
			badge = ""
		}
	case len(lines) == 1 && named:
		preview = strings.TrimSpace(lines[0])
		least := preview
		if r := []rune(preview); len(r) > quickPreviewLeast {
			least = string(r[:quickPreviewLeast]) + "…"
		}
		if room < width(least, ui.Font{Family: "monospace", Size: previewFontSize}) {
			preview = ""
		}
	}
	// Beside its gray line or its count the name fits whole, and does not
	// give way; alone it is cut where the button ends.
	nameShrink := float32(1)
	if preview != "" || badge != "" {
		nameShrink = 0
	}
	btn.Children(func() {
		ui.Text(title).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(nameShrink))
		switch {
		case badge != "":
			ui.Text(badge).Style(style.FontSize(badgeFontSize), style.TextColor(style.Palette.TextMuted), style.Padding(0, badgePadX), style.BorderWidth(border), style.BorderColor(style.Palette.Border), style.Radius(3), style.SingleLine(true), style.NoShrink(true))
		case preview != "":
			ui.Text(preview).Style(style.Font("monospace"), style.FontSize(previewFontSize), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		}
	})
	quickCommandTooltip(btn, tip)
	btn.ContextMenu(func(m *ui.Menu) {
		// TODO(mygo 1.0): this handler changes *act, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		m.Item(locales.QuickSend()).Disabled(!live).OnClick(func() {
			*act = func() { a.sendQuick(s, cmd) }
		})
		line, ok := a.barLine(s, cmd)
		m.Item(locales.QuickPutInBar()).Disabled(!ok).OnClick(func() {
			*act = func() { a.putInBar(s, line) }
		})
		m.Separator()
		m.Item(locales.QuickEdit()).OnClick(func() {
			a.editQuickCommand(cmd)
		})
		m.Item(locales.QuickDuplicate()).OnClick(func() {
			*act = func() {
				dup := *cmd
				if n := strings.TrimSpace(cmd.Name); n != "" {
					dup.Name = locales.QuickCopyName(n)
				}
				store.AddCommand(&dup, cmd.ID)
				a.saveQuick()
			}
		})
		m.Submenu(locales.QuickMoveTo(), func(m *ui.Menu) {
			to := func(group string) {
				*act = func() {
					if cmd.Group != group {
						cmd.Group = group
						a.saveQuick()
					}
				}
			}
			m.Item(locales.QuickNoGroup()).ID("no-group").Radio(store.Group(cmd.Group) == nil).OnClick(func() {
				to("")
			})
			for _, g := range store.Groups {
				m.Item(g.Name).ID("group-" + g.ID).Radio(cmd.Group == g.ID).OnClick(func() {
					to(g.ID)
				})
			}
		})
		m.Separator()
		m.Item(locales.Delete()).Danger().OnClick(func() {
			a.askDeleteQuick(cmd)
		})
	})
	// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d, ok := ui.Drop[quickDrag](btn); ok {
		*act = func() {
			if store.MoveCommand(d.id, cmd.ID) {
				a.saveQuick()
			}
		}
	}
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if btn.Clicked() && live {
		*act = func() { a.sendQuick(s, cmd) }
	}
}

// quickCommandTooltip shows text, a command under its name, by its
// button: above it, or below where there is more room. A command that
// would run past the window's edge is cut to the lines that fit, and
// ends with a line telling where the whole of it can be read.
func quickCommandTooltip(button ui.Element, text string) {
	c := ui.Current()
	if text == "" {
		return
	}
	// TODO(mygo 1.0): ui.TooltipBase takes the tip's text in 1.0, which also names the anchor for assistive technology: ui.TooltipBase(anchor, text, fn)
	ui.TooltipBase(button, func(tip ui.Element) {
		t := c.Theme()
		const edge = 4
		padX, padY, gap := t.Space(2), t.Space(1.25), t.Space(1.5)
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, height := c.Size()
		maxWidth := min(t.Space(120), width-2*edge)
		font := ui.Font{Family: t.Font, Size: t.FontSize - 1, LineHeight: 1.5}
		lineHeight := font.Size * font.LineHeight
		box := button.Bounds()
		room := max(box.Y, height-box.Y-box.H) - edge - gap - 2*padY
		maxLines := max(1, int(room/lineHeight))
		// TODO(mygo 1.0): ui.ShapeText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
		_, textHeight := ui.ShapeText(text, font, maxWidth-2*padX).Size()
		more := textHeight > float32(maxLines)*lineHeight
		if more {
			maxLines = max(1, maxLines-1)
		}

		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AttachEdgeMargin is not in 1.0: see docs/ui/migration.md
		// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		tip.MaxWidth(maxWidth).Padding(padY, padX).Radius(t.Space(1.25)).
			Background(style.Palette.Text).TextColor(style.Palette.Background).FontSize(font.Size).
			Shadow(0, 2, 8, 0, style.RGBA(0, 0, 0, 0.2)).
			AttachTo(button, style.AnchorTop, style.AnchorBottom).AttachEdgeMargin(edge).Margin(0, 0, gap, 0).
			Children(func() {
				// TODO(mygo 1.0): .FixedLineHeight(lineHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FixedLineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .MaxLines(maxLines) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxLines(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(text).Style(style.FixedLineHeight(lineHeight), style.MaxLines(maxLines))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if more {
					// TODO(mygo 1.0): .FixedLineHeight(lineHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FixedLineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(locales.QuickTooltipMore()).Style(style.FixedLineHeight(lineHeight), style.SingleLine(true))
				}
			})
	})
}
