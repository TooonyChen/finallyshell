package app

import (
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The command bar is FinalShell's command input box: a line under the
// terminal whose Enter sends what it holds to the shell, as typed there,
// with popups above it to complete what is typed (Terminal › Command bar
// in the options turns it, or each popup, off):
//
//   - Tab: the path picker, a folder of the server in columns, when the
//     word at the caret looks like a path (a slash in it, or starting
//     with ~ or .); else command completion for the first word; else the
//     path picker for the current folder. Typing filters it, Backspace in
//     an empty filter goes up a folder, Enter or Tab takes the entry
//     highlighted.
//   - Up, or the history shortcut: the history picker, the commands sent before that
//     start with what is typed; Left and Right highlight one field (word)
//     of the command highlighted, and Enter takes the field, or the whole
//     command when none is highlighted.
//   - Esc: closes the popup, and then gives the keyboard back to the
//     terminal; the Focus command bar shortcut goes back and forth.
//
// The bar takes no key from the terminal: it has the keys only while it
// has the focus. What it needs from the server, the listings, the
// command names and the server's history, is read on goroutines
// (commandbar_data.go), which change the state through App.post.

// barPopup is the popup the bar shows.
type barPopup int

const (
	popupNone barPopup = iota
	popupPaths
	popupCommands
	popupHistory
)

// cmdBar is a session's command bar.
type cmdBar struct {
	text string
	// caret is where the caret is, in runes of text.
	caret int
	// newCaret is where to put the caret, after a text the bar set, when
	// caretSet.
	newCaret int
	caretSet bool
	focus    bool // give the bar the keyboard
	toTerm   bool // give the terminal the keyboard
	focused  bool // the bar has the keyboard

	popup  barPopup
	sel    int  // the item highlighted
	field  int  // the history picker's field highlighted, -1 for none
	reveal bool // scroll the item highlighted into view
	// start is where the word the path picker or command completion
	// completes starts: a caret in another word closes it.
	start int
	// shown is what the popup's items were made from (the folder and
	// filter, or the text), to start the highlight over as it changes.
	shown string
	cols  int // the columns of the grid, as it is laid out

	data barData // what the popups show, read from the server
}

// commandBarOn tells whether the bar shows (Show the command bar).
func (a *App) commandBarOn() bool { return !a.settings.NoCommandBar }

func (a *App) pathsOn() bool    { return a.commandBarOn() && !a.settings.NoCommandBarPaths }
func (a *App) commandsOn() bool { return a.commandBarOn() && !a.settings.NoCommandBarCommands }
func (a *App) historyOn() bool  { return a.commandBarOn() && !a.settings.NoCommandBarHistory }

// popupOn tells whether p is still turned on.
func (a *App) popupOn(p barPopup) bool {
	switch p {
	case popupPaths:
		return a.pathsOn()
	case popupCommands:
		return a.commandsOn()
	case popupHistory:
		return a.historyOn()
	}
	return false
}

// barLive tells whether s's bar takes input: its shell is there.
func barLive(s *Session) bool { return s.status == statusConnected && s.term() != nil }

// toggleBarFocus is the Focus command bar shortcut: the keyboard goes to
// the bar of the session shown, or back to its terminal.
func (a *App) toggleBarFocus() {
	s := a.current()
	if s == nil || s.isNewTab() || !barLive(s) {
		return
	}
	if s.bar.focused {
		s.bar.popup, s.bar.toTerm = popupNone, true
	} else {
		s.bar.focus = true
	}
}

// historyKey opens the history picker. Option+H types into the input on macOS.
func historyKey(goos string) keyCombo {
	if goos == "darwin" {
		return keyCombo{ui.Super | ui.Shift, ui.KeyH}
	}
	return keyCombo{ui.Alt, ui.KeyH}
}

// commandBar is s's bar, under its terminal, and its popups.
func (a *App) commandBar(s *Session) {
	b := &s.bar
	off := a.live(func() bool { return !barLive(s) })
	a.follow(func() {
		if off() && b.popup != popupNone {
			b.popup = popupNone
			a.changed()
		}
	})
	var input *ui.TextInputElement
	// toggleHistory opens the history picker or closes it, at the button
	// or the key.
	toggleHistory := func() {
		if off() {
			return
		}
		if b.popup == popupHistory {
			b.popup = popupNone
		} else {
			a.openHistory(s)
		}
		a.changed()
	}
	row := ui.Row().Style(style.Padding(4, 8), style.Gap(6), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderColor(colors.line), style.BorderWidth(1, 0, 0, 0)).
		OnKey(func(k ui.KeyEvent) bool {
			if !a.historyOn() || off() || (keyCombo{k.Mods, k.Key}) != historyKey(runtime.GOOS) {
				return false
			}
			toggleHistory()
			return true
		})
	row.Children(func() {
		// The icon says what the bar is for: it has no placeholder, but
		// for which pane it sends to while the session has several.
		ui.Icon(icons.Get("terminal")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
		input = ui.TextInput(a.bound(&b.text)).Placeholder(a.live(func() string {
			if s.split() {
				return locales.CmdBarFocusedPane()
			}
			return ""
		})).OnTextKey(func(k ui.TextKey) bool {
			b.text = k.Text()
			_, b.caret = input.TextSelection()
			taken := a.barKey(s, k)
			a.changed()
			return taken
		})
		input.Style(style.Grow(1), style.MinWidth(0)).Label(locales.CmdBarLabel()).Disabled(off).
			OnFocus(func(on bool) { b.focused = on })
		ui.Show(a.live(a.historyOn), func() {
			// FinalShell's History button, at the bar's end.
			ui.Button(locales.CmdBarHistory()).Style(style.NoShrink(true)).Disabled(off).OnClick(func() {
				toggleHistory()
				input.Focus() // the keys stay the bar's, for the picker
			})
		})
		a.splitButton(s) // the panes' menu (paneview.go)
	})
	// Through a signal, so that the caret moves once the input has the text
	// set with it.
	moveCaret := ui.NewSignal(0)
	ui.Watch(moveCaret.Get, func(int, int) {
		if b.caretSet {
			input.SetTextSelection(b.newCaret, b.newCaret)
			b.caret, b.caretSet = b.newCaret, false
		}
	})
	a.follow(func() {
		if b.caretSet {
			moveCaret.Set(moveCaret.Peek() + 1)
		}
		if b.focus && !off() {
			input.Focus()
			b.focus = false
		}
	})
	// The popups follow the caret, which the keys and the pointer move.
	ui.AfterFrame(func() {
		if _, caret := input.TextSelection(); caret != b.caret && !b.caretSet {
			b.caret = caret
			a.changed()
		}
	})
	ui.OnCleanup(func() { b.focused = false })
	a.barPopover(s, row)
}

// barEdit is the text of the bar to change, and how: through the key
// being handled, or as the state the bar follows.
type barEdit struct {
	text string
	set  func(string)
}

// setBar replaces the bar's text with text, its caret at caret.
func (b *cmdBar) setBar(e barEdit, text string, caret int) {
	e.set(text)
	b.text, b.caret, b.newCaret, b.caretSet = text, caret, caret, true
}

// barKey takes the keys of s's bar that type no text, before the bar
// does: the popups' keys, and Enter, which sends the line.
func (a *App) barKey(s *Session, k ui.TextKey) bool {
	b := &s.bar
	text := k.Text()
	caret := b.caret
	e := barEdit{text: text, set: k.SetText}
	if b.popup != popupNone && !a.popupOn(b.popup) {
		b.popup = popupNone
	}
	if b.popup != popupNone {
		return a.popupKey(s, k, e, caret)
	}
	switch {
	case k.Key == ui.KeyEnter && k.Mods == 0:
		a.sendBar(s, e)
		return true
	case k.Key == ui.KeyTab && k.Mods == 0:
		a.complete(s, e, caret)
		return true
	case k.Key == ui.KeyUp && k.Mods == 0 && a.historyOn():
		a.openHistory(s)
		return true
	case k.Key == ui.KeyEscape && k.Mods == 0:
		b.toTerm = true
		return true
	}
	return false
}

// sendBar sends the bar's line to s's shell, the shell of its focused
// pane, with a carriage return, as Enter typed in the terminal, and keeps
// it in the host's history, without the blanks around it; the bar is
// emptied. It sends to s only, whatever the window's send target is: the
// target (sendtarget.go) is the Commands tab's and its command editor's,
// so that a target of All sessions set there never makes Enter here run
// on every server.
func (a *App) sendBar(s *Session, e barEdit) {
	if !barLive(s) {
		return
	}
	s.bar.popup = popupNone
	a.sendLine(s, e.text, true)
	s.bar.setBar(e, "", 0)
}

// sendLine sends line to s's shell as typed in the terminal, through the
// session's encoding: to the shell of its focused pane. With enter it is
// followed by a carriage return, as Enter: the line runs, the folder
// follower looks again, and the line is kept in the host's history.
// Without, it is only typed, for the user to finish; the bar and the
// quick commands (quickcmds.go) send through it.
func (a *App) sendLine(s *Session, line string, enter bool) {
	s.pane().sendShellLine(line, enter)
	if cmd := strings.TrimSpace(line); enter && a.historyOn() && config.Keepable(cmd) {
		a.addHistory(s.historyID(), cmd)
	}
}

// sendShellLine types into this pane using its terminal's encoding.
func (p *pane) sendShellLine(line string, enter bool) {
	if enter {
		line += "\r"
	}
	p.term.Send([]byte(line))
	if enter {
		p.shellCommandSent()
	}
}

// complete is Tab: it opens the path picker or command completion for
// the word at the caret. A local terminal has neither: it reads the
// server's folders and commands.
func (a *App) complete(s *Session, e barEdit, caret int) {
	if s.isLocal() {
		return
	}
	b := &s.bar
	r := []rune(e.text)
	start, _ := wordBounds(r, caret)
	word := string(r[start:caret])
	first := strings.TrimSpace(string(r[:start])) == ""
	switch {
	case a.pathsOn() && pathLike(word):
		if word == "~" { // the home folder's entries, after its slash
			b.setBar(e, string(r[:caret])+"/"+string(r[caret:]), caret+1)
		}
		a.openPopup(s, popupPaths, start)
	case a.commandsOn() && first:
		a.openPopup(s, popupCommands, start)
	case a.pathsOn():
		a.openPopup(s, popupPaths, start)
	}
}

// openPopup opens p for the word at start.
func (a *App) openPopup(s *Session, p barPopup, start int) {
	b := &s.bar
	b.popup, b.start, b.sel, b.field, b.reveal, b.shown = p, start, 0, -1, true, ""
	if p == popupPaths {
		b.data.dirs = nil // listed again as the picker opens
	}
}

// openHistory opens the history picker, for what is typed.
func (a *App) openHistory(s *Session) {
	a.openPopup(s, popupHistory, 0)
}

// popupKey takes the keys of an open popup.
func (a *App) popupKey(s *Session, k ui.TextKey, e barEdit, caret int) bool {
	b := &s.bar
	view := a.popupView(s, e.text, caret)
	n := len(view.items)
	if k.Mods != 0 {
		return false
	}
	switch k.Key {
	case ui.KeyEscape:
		b.popup = popupNone
		return true
	case ui.KeyEnter, ui.KeyTab:
		if n == 0 {
			b.popup = popupNone
			if k.Key == ui.KeyEnter {
				a.sendBar(s, e)
			}
			return true
		}
		a.choose(s, e, caret, view, min(b.sel, n-1))
		return true
	case ui.KeyBackspace:
		if b.popup == popupPaths && view.path.filter == "" && caret == view.path.end {
			if up, ok := a.parentDir(s, view.path); ok {
				r := []rune(e.text)
				head := string(r[:view.path.start]) + up
				b.setBar(e, head+string(r[view.path.end:]), utf8.RuneCountInString(head))
				b.sel, b.reveal = 0, true
				return true
			}
		}
		return false
	}
	if b.popup == popupHistory {
		return a.historyKey(s, k, view)
	}
	cols := max(b.cols, 1)
	moved := b.sel
	switch k.Key {
	case ui.KeyLeft:
		moved--
	case ui.KeyRight:
		moved++
	case ui.KeyUp:
		moved -= cols
	case ui.KeyDown:
		moved += cols
	case ui.KeyHome:
		moved = 0
	case ui.KeyEnd:
		moved = n - 1
	default:
		return false
	}
	if n > 0 && moved >= 0 && moved < n {
		b.sel, b.reveal = moved, true
	}
	return true
}

// historyKey moves in the history picker: Up to older commands, which
// show above, Down to newer ones, Left and Right through the fields of
// the one highlighted.
func (a *App) historyKey(s *Session, k ui.TextKey, view popupContent) bool {
	b := &s.bar
	n := len(view.items)
	switch k.Key {
	case ui.KeyUp:
		if b.sel+1 < n {
			b.sel, b.field, b.reveal = b.sel+1, -1, true
		}
	case ui.KeyDown:
		if b.sel > 0 {
			b.sel, b.field, b.reveal = b.sel-1, -1, true
		}
	case ui.KeyLeft, ui.KeyRight:
		if n == 0 {
			return true
		}
		count := len(commandFields(view.items[min(b.sel, n-1)].name))
		if count == 0 {
			return true
		}
		// -1, the whole command, comes round between the last field and
		// the first.
		d := 1
		if k.Key == ui.KeyLeft {
			d = -1
		}
		b.field = (b.field+1+d+count+1)%(count+1) - 1
	default:
		return false
	}
	return true
}

// choose takes item i of the popup: it goes into the bar at the word it
// completes, or a command of the history in place of the bar's text.
func (a *App) choose(s *Session, e barEdit, caret int, view popupContent, i int) {
	b := &s.bar
	r := []rune(e.text)
	it := view.items[i]
	if it.bad {
		return // shown, never inserted
	}
	switch b.popup {
	case popupPaths:
		p := view.path
		ins := p.dirRaw + escapePath(it.name)
		if it.dir {
			ins += "/"
		} else if p.end == len(r) || !isBlank(r[p.end]) {
			ins += " "
		}
		head := string(r[:p.start]) + ins
		b.setBar(e, head+string(r[p.end:]), utf8.RuneCountInString(head))
		if it.dir {
			b.sel, b.reveal = 0, true // the folder's entries, as FinalShell
		} else {
			b.popup = popupNone
		}
	case popupCommands:
		_, end := wordBounds(r, caret)
		ins := it.name
		if end == len(r) || !isBlank(r[end]) {
			ins += " "
		}
		head := string(r[:b.start]) + ins
		b.setBar(e, head+string(r[end:]), utf8.RuneCountInString(head))
		b.popup = popupNone
	case popupHistory:
		fields := commandFields(it.name)
		if b.field < 0 || b.field >= len(fields) {
			b.setBar(e, it.name, utf8.RuneCountInString(it.name))
		} else {
			// The field goes in place of the word at the caret.
			f := fields[b.field]
			field := string([]rune(it.name)[f.start:f.end])
			start, end := wordBounds(r, caret)
			head := string(r[:start]) + field
			b.setBar(e, head+string(r[end:]), utf8.RuneCountInString(head))
		}
		b.popup = popupNone
	}
}

// barItem is an entry of a popup: a file or folder, a command name, or a
// command of the history.
type barItem struct {
	name   string
	dir    bool
	hidden bool
	// bad is a name with a control character (config.HasControl): shown,
	// but never inserted, as a newline in it would run what follows as a
	// command of its own.
	bad bool
}

// shownName is how the popup writes an item's name: a bad one with its
// control characters escaped, as \n.
func (it barItem) shownName() string {
	if !it.bad {
		return it.name
	}
	q := strconv.Quote(it.name)
	return q[1 : len(q)-1]
}

// popupContent is what the open popup shows, made from the bar's text
// and caret.
type popupContent struct {
	items   []barItem
	more    int    // the matches past those listed
	title   string // above the items: the folder, or what they are
	loading bool
	err     string // why there are none to show
	path    pathWord
}

// maxPopupItems is the most entries a popup lists, the rest counted.
const maxPopupItems = 2000

// popupView is what the open popup of s shows for text with the caret
// at caret; it starts reading what it lacks, on goroutines.
func (a *App) popupView(s *Session, text string, caret int) popupContent {
	b := &s.bar
	var v popupContent
	switch b.popup {
	case popupPaths:
		v.path = parsePathWord([]rune(text), caret)
		key := a.listKey(s, v.path.dirRaw)
		v.title = key
		l := a.listing(s, key)
		v.loading, v.err = l.loading, l.err
		if l.dir != "" {
			v.title = l.dir
		}
		filter := strings.ToLower(v.path.filter)
		for _, e := range l.entries {
			if strings.HasPrefix(strings.ToLower(e.name), filter) {
				v.items = append(v.items, e)
			}
		}
	case popupCommands:
		r := []rune(text)
		start, _ := wordBounds(r, caret)
		prefix := string(r[start:caret])
		v.title = locales.CmdBarCommands()
		l := a.commandNames(s)
		v.loading, v.err = l.loading, l.err
		for _, name := range l.names {
			if strings.HasPrefix(name, prefix) {
				v.items = append(v.items, barItem{name: name})
			}
		}
	case popupHistory:
		v.title = locales.CmdBarHistory()
		var cmds []string
		cmds, v.loading = a.historyFor(s)
		prefix := strings.TrimLeft(text, " \t")
		for _, c := range cmds {
			if strings.HasPrefix(c, prefix) {
				v.items = append(v.items, barItem{name: c})
			}
		}
	}
	if len(v.items) > maxPopupItems {
		v.more = len(v.items) - maxPopupItems
		v.items = v.items[:maxPopupItems]
	}
	return v
}

// stillOpen tells whether the popup goes on with the caret where it is:
// the path picker and command completion close as the caret leaves the
// word they complete.
func (b *cmdBar) stillOpen(text string, caret int) bool {
	r := []rune(text)
	start, _ := wordBounds(r, caret)
	switch b.popup {
	case popupPaths:
		return start == b.start
	case popupCommands:
		return start == b.start && strings.TrimSpace(string(r[:start])) == ""
	}
	return b.popup != popupNone
}

// The sizes of the popups.
const (
	popupCellWidth  = 200 // a column of the path picker and of commands
	popupMaxHeight  = 280
	historyMaxWidth = 720
	popupInset      = 4 // from the bar's ends
)

// barPopover shows the open popup above the bar, row.
func (a *App) barPopover(s *Session, row ui.Element) {
	b := &s.bar
	open := a.bind(func() bool { return b.popup != popupNone }, func(on bool) {
		if !on {
			b.popup = popupNone
		}
	})
	width := func() float32 {
		w := row.Size().Get().Width
		if w <= 0 {
			w = 600
		}
		if b.popup == popupHistory {
			return min(w, historyMaxWidth)
		}
		return w - 2*popupInset // inside the window's edge
	}
	// What a change of the text or of the caret does to the popup: it
	// closes as the caret leaves the word it completes, and starts its
	// highlight over as what it lists changes.
	a.follow(func() {
		if b.popup == popupNone {
			return
		}
		if !a.popupOn(b.popup) || !b.stillOpen(b.text, b.caret) {
			b.popup = popupNone
			a.changed()
			return
		}
		was := *b
		view := a.popupView(s, b.text, b.caret)
		shown := view.title + "\x00" + view.path.filter
		if b.popup == popupHistory {
			shown = b.text
		}
		if shown != b.shown {
			if b.shown != "" {
				b.sel, b.field = 0, -1
			}
			b.shown, b.reveal = shown, true
		}
		if n := len(view.items); b.sel >= n {
			b.sel = max(n-1, 0)
		}
		if b.sel != was.sel || b.field != was.field || b.reveal != was.reveal {
			a.changed()
		}
	})
	kind := a.live(func() barPopup { return b.popup })
	ui.PopoverBase(row, open, func(panel ui.Element) {
		ui.DynamicOn(kind, func(popup barPopup) {
			if popup != popupNone {
				a.barPopup(s, popup, panel, a.live(width))
			}
		})
	}, ui.Placement{Side: ui.SideTop, Offset: 2})
}

// barPopup makes the popup of the kind popup in panel, width wide.
func (a *App) barPopup(s *Session, popup barPopup, panel ui.Element, width func() float32) {
	b := &s.bar
	view := ui.NewMemoFunc(a.live(func() popupContent { return a.popupView(s, b.text, b.caret) }), nil)
	cols := func() int {
		n := 1
		if popup != popupHistory {
			n = max(int((width()-10)/popupCellWidth), 1)
		}
		b.cols = n // for the keys
		return n
	}
	// The keys stay the bar's as the pointer picks in the popup.
	panel.KeepFocus().Style(style.Margin(0, 0, 0, popupInset), style.Width(width), style.Padding(4), style.Gap(2),
		style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6),
		style.Shadow(style.BoxShadow{Y: 4, Blur: 16, Color: style.RGBA(0, 0, 0, 0.25)})).
		Label(func() string { return view.Get().title })
	a.popupHeader(s, popup, view)
	ui.Show(func() bool { v := view.Get(); return len(v.items) == 0 && v.err != "" }, func() {
		ui.Text(func() string { return view.Get().err }).Style(style.TextColor(style.Palette.Danger), style.Padding(6, 8))
	})
	ui.Show(func() bool { v := view.Get(); return len(v.items) == 0 && v.err == "" && !v.loading }, func() {
		ui.Text(locales.CmdBarNoMatches()).Style(style.TextColor(style.Palette.TextMuted), style.Padding(6, 8))
	})
	ui.Show(func() bool { return len(view.Get().items) > 0 }, func() {
		if popup == popupHistory {
			a.historyRows(s, view)
		} else {
			a.gridRows(s, popup, view, cols)
		}
	})
}

// popupHeader is the line above a popup's items: the folder or what it
// lists, and the keys, or Clear list in the history.
func (a *App) popupHeader(s *Session, popup barPopup, view *ui.Memo[popupContent]) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(2, 6)).Children(func() {
		ui.Text(func() string { return view.Get().title }).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		ui.Show(func() bool { return view.Get().loading }, func() { ui.Spinner().Style(style.FontSize(11)) })
		ui.Box().Style(style.Grow(1))
		hint := locales.CmdBarPickHint
		if popup == popupHistory {
			hint = locales.CmdBarHistoryHint
		}
		ui.Text(hint).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
		ui.Show(func() bool { return popup == popupHistory && len(view.Get().items) > 0 }, func() {
			ui.Text(locales.CmdBarClearList()).Style(style.FontSize(12), style.TextColor(style.Palette.Accent), style.Cursor(style.CursorPointer), style.NoShrink(true)).
				OnClick(a.on(func() { a.clearHostHistory(s) }))
		})
	})
}

// gridRow is a row of the path picker or of the command names: its items,
// the first of them item first of the popup, or how many more there are.
type gridRow struct {
	first int
	items []barItem
	more  int
}

// gridRows lists the path picker's entries, or command names, in rows of
// cols columns, left to right.
func (a *App) gridRows(s *Session, popup barPopup, view *ui.Memo[popupContent], cols func() int) {
	b := &s.bar
	rows := func() []gridRow {
		v, n := view.Get(), cols()
		var out []gridRow
		for i := 0; i < len(v.items); i += n {
			out = append(out, gridRow{first: i, items: v.items[i:min(i+n, len(v.items))]})
		}
		if v.more > 0 {
			out = append(out, gridRow{first: len(v.items), more: v.more})
		}
		return out
	}
	list := ui.List(rows, func(r gridRow) int { return r.first }, func(r gridRow, _ ui.ListRow) {
		if r.more > 0 {
			ui.Text(func() string { return locales.CmdBarMore(r.more) }).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 8))
			return
		}
		ui.Row().Children(func() {
			for i, it := range r.items {
				a.gridCell(s, popup, it, r.first+i)
			}
		})
	}).KeepFocus().Style(style.MaxHeight(popupMaxHeight))
	a.follow(func() {
		if b.reveal {
			b.reveal = false
			list.ScrollTo(b.sel/cols(), 0)
		}
	})
}

// gridCell is the entry it, the popup's item i: its icon and name.
func (a *App) gridCell(s *Session, popup barPopup, it barItem, i int) {
	b := &s.bar
	on := a.live(func() bool { return i == b.sel })
	cell := ui.Row().Style(style.Width(popupCellWidth), style.Gap(6), style.Align(style.Center), style.Padding(3, 6), style.Radius(4), style.Background(func() style.Color {
		if on() {
			return style.Palette.Accent
		}
		return style.Transparent
	}))
	if it.bad {
		cell.Style(style.Opacity(0.5)).Tooltip(locales.CmdBarControlName())
	} else {
		cell.Style(style.Cursor(style.CursorPointer)).OnClick(a.on(func() {
			b.sel = i
			a.chooseInView(s, i)
		}))
	}
	cell.Children(func() {
		if popup == popupPaths {
			a.fileIcon(it.name, it.dir, false, false)
		}
		name := it.shownName()
		if it.dir {
			name += "/"
		}
		ui.Text(name).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1), style.TextColor(func() style.Color {
			switch {
			case on():
				return style.Palette.AccentText
			case it.hidden:
				return style.Palette.TextMuted
			}
			return style.Palette.Text
		}))
	})
}

// historyRow is command i of the history picker.
type historyRow struct {
	i    int
	name string
}

// historyRows lists the history picker's commands, the newest at the
// bottom, next to the bar, and the fields of the one highlighted.
func (a *App) historyRows(s *Session, view *ui.Memo[popupContent]) {
	b := &s.bar
	rows := func() []historyRow {
		items := view.Get().items
		out := make([]historyRow, 0, len(items))
		for i := len(items) - 1; i >= 0; i-- {
			out = append(out, historyRow{i, items[i].name})
		}
		return out
	}
	// highlight is what of a row is highlighted: nothing, the whole
	// command, for the field -1, or a field.
	type highlight struct {
		on    bool
		field int
	}
	list := ui.List(rows, func(r historyRow) int { return r.i }, func(r historyRow, _ ui.ListRow) {
		choose := func(field int) func() {
			return a.on(func() {
				b.sel, b.field = r.i, field
				a.chooseInView(s, r.i)
			})
		}
		ui.DynamicOn(a.live(func() highlight {
			if r.i != b.sel {
				return highlight{}
			}
			return highlight{true, b.field}
		}), func(h highlight) {
			bg := style.Color(style.Transparent)
			if h.on && h.field < 0 {
				bg = style.Palette.Accent
			} else if h.on {
				bg = style.Palette.Selection
			}
			row := ui.Row().Style(style.Padding(3, 8), style.Radius(4), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Background(bg)).OnClick(choose(-1))
			row.Children(func() {
				if !h.on || h.field < 0 {
					t := ui.Text(r.name).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Padding(0, 3))
					if h.on {
						t.Style(style.TextColor(style.Palette.AccentText))
					}
					return
				}
				// One text a field, the one highlighted in the accent color.
				rs := []rune(r.name)
				for fi, f := range commandFields(r.name) {
					t := ui.Text(string(rs[f.start:f.end])).Style(style.SingleLine(true), style.Padding(0, 3), style.Radius(3)).OnClick(choose(fi))
					if fi == h.field {
						t.Style(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText), style.Shrink(0))
					} else {
						t.Style(style.Ellipsis("…"), style.MinWidth(0))
					}
				}
			})
		})
	}).KeepFocus().Style(style.MaxHeight(popupMaxHeight))
	a.follow(func() {
		if b.reveal {
			b.reveal = false
			list.ScrollTo(len(view.Get().items)-1-b.sel, 0)
		}
	})
}

// chooseInView takes item i of the popup as a click does.
func (a *App) chooseInView(s *Session, i int) {
	b := &s.bar
	view := a.popupView(s, b.text, b.caret)
	if i < len(view.items) {
		a.choose(s, barEdit{text: b.text, set: func(string) {}}, b.caret, view, i)
	}
	b.focus = true
}

// The words of the bar: separated by blanks, a blank escaped with a
// backslash belonging to its word, as the shell reads it.

func isBlank(r rune) bool { return r == ' ' || r == '\t' }

// escapedAt tells whether r[i] follows an odd number of backslashes.
func escapedAt(r []rune, i int) bool {
	n := 0
	for j := i - 1; j >= 0 && r[j] == '\\'; j-- {
		n++
	}
	return n%2 == 1
}

// wordBounds returns where the word at caret starts and ends, in runes.
func wordBounds(r []rune, caret int) (start, end int) {
	start = min(max(caret, 0), len(r))
	for start > 0 && !(isBlank(r[start-1]) && !escapedAt(r, start-1)) {
		start--
	}
	end = start
	for end < len(r) && !(isBlank(r[end]) && !escapedAt(r, end)) {
		end++
	}
	return start, max(end, caret)
}

// pathLike tells whether a word looks like a path, for Tab.
func pathLike(word string) bool {
	return strings.Contains(word, "/") || strings.HasPrefix(word, "~") || strings.HasPrefix(word, ".")
}

// pathWord is the word the path picker completes.
type pathWord struct {
	start, end int // where the word is, in runes
	// dirRaw is the word up to its last slash, as typed; "" for the
	// current folder.
	dirRaw string
	// filter is what follows it up to the caret, its backslashes taken
	// out.
	filter string
}

// parsePathWord reads the word at caret as a folder and a filter.
func parsePathWord(r []rune, caret int) pathWord {
	start, end := wordBounds(r, caret)
	w := r[start:min(caret, end)]
	slash := -1
	for i := len(w) - 1; i >= 0; i-- {
		if w[i] == '/' && !escapedAt(w, i) {
			slash = i
			break
		}
	}
	return pathWord{start: start, end: end, dirRaw: string(w[:slash+1]), filter: unescape(string(w[slash+1:]))}
}

// unescape takes the backslashes out of a word: "\ " is a blank.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	esc := false
	for _, c := range s {
		if c == '\\' && !esc {
			esc = true
			continue
		}
		esc = false
		b.WriteRune(c)
	}
	return b.String()
}

// escapePath puts a backslash before the characters of a file name that
// the shell would read as something else.
func escapePath(name string) string {
	var b strings.Builder
	for _, c := range name {
		if strings.ContainsRune(" \t\\'\"`$&;|<>()*?[]{}!", c) {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// field is a field of a command, in runes.
type field struct{ start, end int }

// commandFields splits a command into its fields, as the shell would:
// at blanks, but not in quotes or after a backslash.
func commandFields(cmd string) []field {
	r := []rune(cmd)
	var out []field
	start := -1
	var quote rune
	for i := 0; i <= len(r); i++ {
		if i == len(r) {
			if start >= 0 {
				out = append(out, field{start, i})
			}
			break
		}
		ch := r[i]
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '\\':
			if start < 0 {
				start = i
			}
			if i+1 < len(r) {
				i++ // the next character is the field's
			}
		case ch == '"' || ch == '\'':
			quote = ch
			if start < 0 {
				start = i
			}
		case isBlank(ch):
			if start >= 0 {
				out = append(out, field{start, i})
				start = -1
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	return out
}
