package app

import (
	"fmt"
	"testing"

	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func TestSessionGridNarrowCellControlsStayClearOfMarker(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, pinned := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/pinned=%v", lang, pinned), func(t *testing.T) {
				a, p := testApp(t)
				p.SetLocale(lang)
				t.Cleanup(a.CloseAll)
				for i := range 16 {
					addTerm(t, a, fmt.Sprintf("node-%d", i), fmt.Sprintf("10.0.0.%d", i+1), false)
				}
				a.active = 0
				a.setGridLayout(2, 4)
				a.grid.titles = pinned
				tt := ui.NewTester(a.View, mainWinMinWidth, mainWinMinHeight)
				p.tt = tt
				tt.Frame()
				for _, label := range []string{locales.GridNextPage(), locales.GridSettings(), locales.GridCommandScope()} {
					control, ok := tt.Access(label)
					if !ok || control.Bounds.X+control.Bounds.W > mainWinMinWidth {
						t.Fatalf("minimum-width window hides %q: found=%v bounds=%v", label, ok, control.Bounds)
					}
				}
				revealGridHeader(t, tt, 1)
				marker, ok := tt.Access(locales.GridCellCorner(1))
				if !ok {
					t.Fatal("missing cell marker")
				}
				for _, label := range []string{locales.GridReplace() + " " + paneNumber(1)} {
					button, ok := tt.Access(label)
					if !ok {
						t.Fatalf("missing cell control %q; texts=%q", label, tt.Texts())
					}
					if button.Bounds.X+button.Bounds.W > marker.Bounds.X && button.Bounds.Y < marker.Bounds.Y+marker.Bounds.H {
						t.Fatalf("%q overlaps the permanent marker: button=%v marker=%v", label, button.Bounds, marker.Bounds)
					}
				}
				original := a.current()
				openMenu := func() {
					t.Helper()
					revealGridHeader(t, tt, 1)
					if err := tt.Click(locales.GridReplace() + " " + paneNumber(1)); err != nil {
						t.Fatal(err)
					}
				}
				openMenu()
				if err := tt.ChooseMenuItem(locales.GridZoom()); err != nil {
					t.Fatal("narrow-cell menu lost zoom:", err)
				}
				tt.Frame()
				if !a.grid.zoomed || a.current() != original {
					t.Fatal("narrow-cell zoom changed the target")
				}
				a.zoomGridCell(0)
				tt.Frame()
				openMenu()
				if err := tt.ChooseMenuItem(locales.GridRemove()); err != nil {
					t.Fatal("narrow-cell menu lost removal:", err)
				}
				tt.Frame()
				if a.grid.slot(original) >= 0 || !a.isOpen(original) || !barLive(original) {
					t.Fatal("removing the narrow cell closed its connection")
				}
			})
		}
	}
}

func TestSessionGridAllPagesHiddenPanelCannotSend(t *testing.T) {
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	var sessions []*Session
	var conns []*keyConn
	for i := range 4 {
		s, conn := addTerm(t, a, fmt.Sprintf("node-%d", i), fmt.Sprintf("10.0.0.%d", i+1), false)
		sessions, conns = append(sessions, s), append(conns, conn)
	}
	a.active = 0
	a.setGridLayout(1, 2)
	a.grid.commandScope = gridSendAllPages
	a.setPanelMaximized(sessions[0], true)
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	tt.Frame()
	if a.commandBarLive(sessions[0]) || len(a.gridCommandTargets()) != 0 {
		t.Fatal("covered grid exposed all-pages broadcast targets")
	}
	a.sendBar(sessions[0], barEdit{text: "covered-grid", set: func(string) {}})
	for i, conn := range conns {
		if got := conn.sent(t, sessions[i].term()); got != "" {
			t.Fatalf("covered-grid session %d received %q", i, got)
		}
	}
}

func TestSessionGridNarrowToolbarWithWiderText(t *testing.T) {
	saved := *lightTheme
	t.Cleanup(func() { *lightTheme = saved })
	for _, scale := range []float32{1, 1.35, 1.5} {
		*lightTheme = saved
		lightTheme.FontSize *= scale
		for _, lang := range []string{"en", "zh-Hans"} {
			t.Run(fmt.Sprintf("text=%.2f/%s", scale, lang), func(t *testing.T) {
				a, p := testApp(t)
				p.SetLocale(lang)
				t.Cleanup(a.CloseAll)
				for i := range 16 {
					addTerm(t, a, fmt.Sprintf("node-%02d", i), fmt.Sprintf("10.0.0.%d", i+1), false)
				}
				a.active = 0
				a.setGridLayout(2, 4)
				a.grid.commandScope = gridSendAllPages
				tt := ui.NewTester(a.View, mainWinMinWidth, mainWinMinHeight)
				p.tt = tt
				tt.Frame()
				for _, label := range []string{locales.GridNextPage(), locales.GridSettings(), locales.GridFocusMode(), locales.GridCommandScope()} {
					control, ok := tt.Access(label)
					if !ok || control.Bounds.W == 0 || control.Bounds.X+control.Bounds.W > mainWinMinWidth {
						t.Fatalf("wider text hides %q: found=%v bounds=%v", label, ok, control.Bounds)
					}
				}
				clickButton(t, tt, locales.GridNextPage())
				if a.grid.page != 1 || a.grid.commandScope != gridSendAllPages {
					t.Fatal("compact page action changed the command scope or did not navigate")
				}
				clickButton(t, tt, locales.GridPreviousPage())
				if a.grid.page != 0 {
					t.Fatal("compact previous-page action did not navigate")
				}
			})
		}
	}
}
