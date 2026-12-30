package app

import "github.com/egoist/mygo/ui"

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
