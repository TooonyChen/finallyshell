package app

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Sidebar selections identify the current session and chosen connections
// even while another input has the keyboard. Check the rendered background
// after a real focus transfer, rather than just the ListState option.
func TestSidebarSelectionKeepsAccent(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			for _, page := range []int{leftSessions, leftConnections} {
				pageName := "sessions"
				if page == leftConnections {
					pageName = "connections"
				}
				t.Run(fmt.Sprintf("%s/dark=%t/%s", lang, dark, pageName), func(t *testing.T) {
					a, p := testApp(t)
					p.SetLocale(lang)
					demoSession(a, "alpha", "10.0.0.1")
					demoSession(a, "bravo", "10.0.0.2")
					a.active, a.left.page = len(a.sessions)-1, page
					text, label := ui.NewSignal(""), "Other input"
					if lang == "zh-Hans" {
						label = "其他输入框"
					}
					tt := ui.NewTester(func() {
						useTheme()
						ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(s.Palette.Background)).Children(func() {
							ui.Column().Style(s.Width(320), s.NoShrink(true)).Children(func() { a.sessionPanel() })
							ui.Column().Style(s.Grow(1), s.Padding(16)).Children(func() {
								ui.TextInput(text).Label(label)
							})
						})
					}, 640, 360)
					p.tt = tt
					tt.SetDark(dark)
					tt.Frame()
					role := ui.RoleListItem
					if page == leftConnections {
						role = ui.RoleTreeItem
					}
					row, ok := tt.AccessByRole(role, "bravo")
					if !ok {
						t.Fatalf("no sidebar row: %q", tt.Texts())
					}
					tt.ClickAt(pt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2))
					names := []string{"bravo"}
					if page == leftConnections {
						row, _ := tt.AccessByRole(role, "alpha")
						clickAtWith(tt, ui.Cmd, pt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2))
						names = append(names, "alpha")
					}
					check := func() {
						t.Helper()
						for _, name := range names {
							row, _ := tt.AccessByRole(role, name)
							if !row.Selected {
								t.Fatalf("focus transfer cleared the selection of %s", name)
							}
							theme := lightTheme
							if dark {
								theme = darkTheme
							}
							want := theme.Resolve(s.Palette.Accent)
							if got := pixel(tt, int(row.Bounds.X+3), int(row.Bounds.Y+row.Bounds.H/2), 1); !sameColor(got, want) {
								t.Fatalf("selected row %s background %v, want accent %v", name, got, want)
							}
						}
					}
					check()
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
					if !tt.Focused(label) {
						t.Fatal("the other input did not take keyboard focus")
					}
					if !dark {
						saveShot(t, tt, fmt.Sprintf("sidebar-selection-%s-%s.png", pageName, lang))
					}
					check()
				})
			}
		}
	}
}
