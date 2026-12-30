package app

import (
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
	a.rename = renameState{s: s, text: s.label()}
}

// endRename hides the field, giving its session the name typed when keep
// is set.
func (a *App) endRename(keep bool) {
	if keep && a.rename.s != nil {
		a.rename.s.setName(a.rename.text)
	}
	a.rename = renameState{}
}

// renaming reports whether s's row shows the field.
func (a *App) renaming(s *Session) bool { return a.rename.s == s && s != nil }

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
	m.Item(locales.Rename()).Shortcut(0, ui.KeyF2).OnClick(a.on(func() { a.startRename(s) }))
	if s.name != "" {
		m.Item(locales.ResetName()).OnClick(a.on(func() {
			a.endRename(false)
			s.name = ""
		}))
	}
}

// renameKey renames the selected session, at F2 while the session list
// has the keyboard focus. The terminal keeps F2 for its programs.
func (a *App) renameKey() {
	if s := a.current(); s != nil && a.rename.s == nil {
		a.startRename(s)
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

// renameField is the field in place of the name of the row of s being
// renamed, with the focus and its text selected: Enter keeps what was
// typed, and Escape, a click elsewhere or the focus moving away goes back
// to the name it had. It takes the keys the list would take (Up, Down,
// Page Up, Page Down) and the letters it chooses rows by; a press in it
// selects text rather than dragging the row.
func (a *App) renameField(s *Session, active func() bool) {
	pad := float32(2)
	text := a.bound(&a.rename.text)
	// The list has the keys again after Enter and Escape, as in Finder.
	end := func(keep, toList bool) {
		if a.rename.s != s {
			return // ended already: the field goes, and its focus with it
		}
		a.endRename(keep)
		a.changed()
		if toList && a.sessList != nil {
			a.sessList.Focus()
		}
	}
	var field ui.Element
	in := ui.TextInputBase(text).OnSubmit(func() { end(true, true) })
	field = in.Element
	in.SetTextSelection(0, len([]rune(text.Peek())))
	in.Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(pad, pad*2), style.Margin(-pad-1, -pad*2-1), style.Radius(4), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.TextColor(style.Palette.Text),
		style.FontWeight(func() style.Weight { return rowWeight(active()) })).
		Label(locales.Rename()).AutoFocus().
		OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyEscape:
				end(false, true)
				return true
			case ui.KeyUp, ui.KeyDown, ui.KeyPageUp, ui.KeyPageDown:
				return true
			}
			return false
		}).
		OnPressOutside(func() { end(false, false) }).
		OnFocusLeave(func() {
			// The focus went elsewhere in the window. The window losing the
			// keyboard, as the user switches apps, leaves it on the field.
			if !field.FocusWithin() {
				end(false, false)
			}
		})
}
