package app

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A list made while the window lays out grows the engine's table of
// elements, after which nothing in the column around it laid out again
// (see reserveElements).
func TestReservedElements(t *testing.T) {
	rows := make([]int, 60)
	for i := range rows {
		rows[i] = i
	}
	on := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		reserveElements()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Show(on.Get, func() {
				ui.List(func() []int { return rows }, func(i int) int { return i }, func(int, ui.ListRow) {
					for range 100 {
						ui.Text("x")
					}
				}).Style(style.Grow(1))
			})
			ui.Text("below")
		})
	}, 300, 500)
	t.Cleanup(tt.Close)
	tt.Frame()
	if n := len(tt.OwnedWrites()); n != 0 {
		t.Errorf("%d writes as the view is made", n)
	}
	if r, ok := tt.Find("below"); !ok || r.Y != 0 {
		t.Errorf("the elements reserved take room: below at %+v", r)
	}
	on.Set(true)
	tt.Frame()
	tt.Frame()
	if r, ok := tt.Find("below"); !ok || r.Y < 400 {
		t.Errorf("below the list at %+v", r)
	}
}
