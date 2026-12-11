package app

import (
	"fmt"
	"testing"

	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func TestSessionGridCornerMarkerKeepsSpaceAndInput(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%v", lang, dark), func(t *testing.T) {
				a, p := testApp(t)
				p.SetLocale(lang)
				t.Cleanup(a.CloseAll)
				first, firstConn := addTerm(t, a, "a", "10.0.0.1", false)
				second, secondConn := addTerm(t, a, "b", "10.0.0.2", false)
				first.term().Feed([]byte("first-output\r\n$ "))
				second.term().Feed([]byte("second-output\r\n$ "))
				a.active = 0
				tt := ui.NewTester(a.View, 1440, 900)
				p.tt = tt
				tt.SetLocale(lang)
				tt.SetDark(dark)
				a.setGridLayout(2, 2)
				tt.Move(700, 400)
				tt.Frame()
				cols, rows := second.term().Size()
				marker := func(number int) ui.Rect {
					t.Helper()
					info, ok := tt.Access(locales.GridCellCorner(number))
					if !ok {
						t.Fatalf("cell %d has no permanent marker", number)
					}
					cell := groupRect(t, tt, locales.GridCell(number))
					r := info.Bounds
					if r.X < cell.X+cell.W/2 || r.Y < cell.Y || r.Y+r.H > cell.Y+32 || r.X+r.W > cell.X+cell.W {
						t.Fatalf("cell %d marker is not at the upper right: marker=%v cell=%v", number, r, cell)
					}
					return r
				}
				for number := 1; number <= 4; number++ {
					marker(number) // live and empty cells both show a number
				}
				if _, shown := tt.AccessByRole(ui.RoleButton, locales.GridZoom()); shown {
					t.Fatal("permanent markers forced the titles to show")
				}
				tt.ClickAt(center(marker(2)))
				tt.Frame()
				tt.Type("through-marker")
				tt.Key(0, ui.KeyEnter)
				if a.current() != second || secondConn.sent(t, second.term()) != "through-marker\r" || firstConn.sent(t, first.term()) != "" {
					t.Fatal("the corner marker intercepted the press or terminal keyboard focus")
				}
				revealGridHeader(t, tt, 2)
				corner := marker(2)
				button, ok := tt.Access(locales.GridReplace() + " " + paneNumber(2))
				if !ok || button.Bounds.X+button.Bounds.W > corner.X {
					t.Fatalf("the floating title's buttons overlap the corner marker: button=%v found=%v corner=%v hover=%v", button.Bounds, ok, corner, a.grid.headerHover)
				}
				if c, r := second.term().Size(); c != cols || r != rows {
					t.Fatal("showing the title or marker resized the terminal")
				}
				a.openFind()
				tt.Frame()
				corner = marker(2)
				findLabel := "Find"
				if lang == "zh-Hans" {
					findLabel = "查找"
				}
				find, ok := tt.AccessByRole(ui.RoleToolbar, findLabel)
				if !ok || find.Bounds.Y < corner.Y+corner.H {
					t.Fatal("the search bar overlaps the corner marker")
				}
				tt.Type("search-only")
				if second.pane().find.query != "search-only" || secondConn.sent(t, second.term()) != "" {
					t.Fatal("moving the search bar lost its input focus")
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				a.grid.titles = true
				tt.Frame()
				marker(2)
				pinnedCols, pinnedRows := second.term().Size()
				if pinnedCols != cols || pinnedRows >= rows {
					t.Fatal("only explicit pinned titles should reserve terminal height")
				}
				a.grid.titles = false
				tt.Move(700, 400)
				tt.Frame()
				if c, r := second.term().Size(); c != cols || r != rows {
					t.Fatal("unpinning titles did not restore the original terminal space")
				}
				a.zoomGridCell(1)
				tt.Frame()
				marker(2)
				if _, ok := tt.Access(locales.GridCellCorner(1)); ok {
					t.Fatal("zoomed view shows an unrelated cell's marker")
				}
				a.exitSessionGrid()
				tt.Frame()
				if _, ok := tt.Access(locales.GridCellCorner(2)); ok {
					t.Fatal("the grid marker remained after exiting the grid")
				}
			})
		}
	}
}
