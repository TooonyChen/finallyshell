package app

import (
	"slices"
	"strings"
	"unicode"

	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A session tab can have a name of its own for this run (Session.name),
// which its row and everything that names the tab show instead of the
// host's title: the user renames it in place, as a file in Finder or
// Explorer, from the row's context menu or with F2 in the session list.
// The name is never saved; closing the tab forgets it.

// renameState is the session row being renamed: its session, nil when
// none, and the text of its field.
type renameState struct {
	s    *Session
	text string
	// fresh is set until the field has shown once: it then takes the
	// focus, with its text selected.
	fresh bool
}

// canRename reports whether s's tab can be renamed: a new tab has no host
// to name it after yet, and a panel row (paneltab.go) is named after its
// session and its tab.
func canRename(s *Session) bool { return !s.isNewTab() }

// startRename shows the field in place of the name of s's row.
func (a *App) startRename(s *Session) {
	if !canRename(s) || a.rename.s == s {
		return
	}
	a.rename = renameState{s: s, text: s.label(), fresh: true}
}

// endRename hides the field, giving its session the name typed when keep
// is set.
func (a *App) endRename(keep bool) {
	if keep && a.rename.s != nil {
		a.rename.s.setName(a.rename.text)
	}
	a.rename = renameState{}
}

// renaming reports whether s's row shows the field. A session closed while
// it did shows none again.
func (a *App) renaming(s *Session) bool {
	if a.rename.s != nil && !slices.Contains(a.sessions, a.rename.s) {
		a.rename = renameState{}
	}
	return a.rename.s == s && s != nil
}

// setName names s's tab name for this run, trimmed and on one line: an
// empty name, or the host's title ("Local terminal" for a local
// terminal), gives it back the one it had.
func (s *Session) setName(name string) {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name))
	if s.Host != nil && name == s.Host.Title() || s.isLocal() && name == locales.LocalTerminal() {
		name = ""
	}
	s.name = name
}

// renameMenu is the items of a session row's context menu that rename it.
func (a *App) renameMenu(m *ui.Menu, s *Session) {
	if !canRename(s) {
		return
	}
	m.Item(locales.Rename()).Shortcut(0, ui.KeyF2).OnClick(func() {
		a.startRename(s)
	})
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if s.name != "" && m.Item(locales.ResetName()).Chosen() {
		a.endRename(false)
		s.name = ""
	}
}

// renameKey renames the selected session with F2 while the session list
// has the keyboard focus. The terminal keeps F2 for its programs.
func (a *App) renameKey() {
	if a.sessList.Shortcut(0, ui.KeyF2) && a.rename.s == nil {
		if s := a.current(); s != nil {
			a.startRename(s)
		}
	}
}

// renamedTooltip is the tooltip of the row of a session with a name of its
// own: the host it is a session of, or that it is a local terminal.
func renamedTooltip(s *Session) string {
	if s.isLocal() {
		return locales.LocalTerminal()
	}
	return s.Host.Title() + "\n" + s.Host.Target()
}

// renameField is the field in place of the name of the row being renamed:
// Enter keeps what was typed, and Escape, a click elsewhere or the focus
// moving away goes back to the name it had. It takes the keys the list
// would take (Up, Down, Page Up, Page Down) and the letters it chooses
// rows by; a press in it selects text rather than dragging the row.
func (a *App) renameField(active bool) {
	r := &a.rename
	pad := float32(2)
	// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep r.text in a *ui.Signal and pass it
	// TODO(mygo 1.0): .Margin(-pad*2 - 1) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	in := ui.TextInputBase(&r.text).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(pad, pad*2), style.Margin(-pad-1, -pad*2-1), style.Radius(4), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.TextColor(style.Palette.Text)).
		Label(locales.Rename())
	if active {
		// TODO(mygo 1.0): .Bold is an attribute now: put s.FontWeight(s.Bold) in the element's Style, given a signal or a function of the state
		in.Bold()
	}
	for _, k := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyPageUp, ui.KeyPageDown} {
		// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
		in.Shortcut(0, k)
	}
	// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
	// TODO(mygo 1.0): PressedOutside() is gone: run the code in .OnPressOutside(func() { … })
	// TODO(mygo 1.0): FocusLeft() is gone: run the code in .OnFocusLeave(func() { … })
	switch {
	case r.fresh:
		r.fresh = false
		// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
		in.Focus().SetTextSelection(0, len([]rune(r.text)))
	case in.Submitted():
		a.endRename(true)
		a.sessList.Focus() // the keys go to the list again, as in Finder
	case in.Shortcut(0, ui.KeyEscape):
		a.endRename(false)
		a.sessList.Focus()
	case in.PressedOutside():
		a.endRename(false)
	case in.FocusLeft() && !in.FocusWithin():
		// The focus went elsewhere in the window. The window losing the
		// keyboard, as the user switches apps, leaves it on the field
		// (FocusWithin, unlike FocusLeft, does not ask the window), which
		// keeps it.
		a.endRename(false)
	}
}
