package app

import (
	"testing"

	"fmt"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// pt is the point (x, y) of a window.
func pt(x, y float32) ui.Point { return ui.Point{X: x, Y: y} }

// clickAtWith clicks p with the modifier keys mods held.
func clickAtWith(tt *ui.Tester, mods ui.Modifiers, p ui.Point) {
	tt.HoldModifiers(mods)
	tt.ClickAt(p)
	tt.HoldModifiers(0)
}

// clickWith clicks what shows s with the modifier keys mods held.
func clickWith(tt *ui.Tester, mods ui.Modifiers, s string) error {
	tt.HoldModifiers(mods)
	defer tt.HoldModifiers(0)
	return tt.Click(s)
}

// doubleClick clicks p twice in a row.
func doubleClick(tt *ui.Tester, p ui.Point) {
	tt.ClickAt(p)
	tt.ClickCount(p, 2)
}

// menuOf are the labels of the items of the menu showing, "-" for
// separators, the system's or one drawn in the window: the first of those
// drawn, not its submenus. It is nil while none shows.
func menuOf(tt *ui.Tester) []string {
	if tt.SystemMenu() != nil {
		return tt.Menu()
	}
	var menu uint64
	var out []string
	for _, i := range tt.AccessAll() {
		switch i.Role {
		case ui.RoleMenu:
			if menu == 0 {
				menu = i.ID
			}
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio, ui.RoleMenuButton:
			if menu != 0 && i.ParentID == menu {
				out = append(out, i.Name)
			}
		case ui.RoleSeparator:
			if menu != 0 && i.ParentID == menu {
				out = append(out, "-")
			}
		}
	}
	return out
}

// chooseItem chooses the item at path of the menu showing, the system's
// or one drawn in the window: its label, after those of the submenus it
// is in.
func chooseItem(tt *ui.Tester, path ...string) error {
	if tt.SystemMenu() != nil {
		return tt.ChooseMenuItem(path...)
	}
	for n, label := range path {
		var found *ui.AccessInfo
		for _, i := range tt.AccessAll() {
			switch i.Role {
			case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio, ui.RoleMenuButton:
				// In the menu opened last, which the submenu is.
				if i.Name == label && !i.Disabled {
					found = &i
				}
			}
		}
		if found == nil {
			for _, i := range tt.AccessAll() {
				if i.Name == label && i.Disabled && i.Role != ui.RoleButton {
					return fmt.Errorf("item %q is disabled", path[:n+1])
				}
			}
			return fmt.Errorf("no item %q in the menu %q", path[:n+1], menuOf(tt))
		}
		b := found.Bounds
		tt.ClickAt(pt(b.X+b.W/2, b.Y+b.H/2))
	}
	return nil
}

// closeMenu closes the menu showing, if any, without choosing.
func closeMenu(tt *ui.Tester) {
	if tt.SystemMenu() == nil && len(menuOf(tt)) > 0 {
		tt.Key(0, ui.KeyEscape)
		return
	}
	tt.CloseMenu()
}

// appKeys has the terminal opts makes for s give the app its keys first,
// and tell it of a search, as the app's own terminals do.
func appKeys(a *App, s *Session, opts *terminal.Options) {
	opts.OnKey = func(mods ui.Modifiers, key ui.Key) bool { return a.terminalKey(s, mods, key) }
	opts.OnSearch = func(terminal.SearchStatus) { a.changed() }
}

// newTester is a ui.Tester of view that closes as t ends: an open one is
// kept for good by the signals of the whole program its view follows, as
// the appearance shown.
func newTester(t *testing.T, view func(), w, h float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(view, w, h)
	t.Cleanup(func() {
		// What MyGo logs of in a window with its developer tools: reads
		// that never update, and effects that never run again.
		for _, at := range tt.Untracked() {
			t.Errorf("%s reads a signal outside any binding", at)
		}
		for _, at := range tt.StaticEffects() {
			t.Errorf("%s makes an effect that reads no signal", at)
		}
		for _, at := range tt.OwnedWrites() {
			t.Errorf("%s writes a signal as a view is made", at)
		}
	})
	t.Cleanup(tt.Close)
	return tt
}
