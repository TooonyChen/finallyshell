package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func quickGroupOrder(groups []*config.QuickGroup) []string {
	ids := make([]string, len(groups))
	for i, g := range groups {
		ids[i] = g.ID
	}
	return ids
}

func dragQuickGroup(t *testing.T, tt *ui.Tester, from, to string, after bool) {
	t.Helper()
	src, ok1 := tt.Find(from)
	dst, ok2 := tt.Find(to)
	if !ok1 || !ok2 {
		t.Fatalf("group rows missing: %q", tt.Texts())
	}
	y := dst.Y + 1
	if after {
		y = dst.Y + dst.H - 1
	}
	dragTo(tt, src.X+src.W/2, src.Y+src.H/2, dst.X+dst.W/2, y)
}

func TestQuickGroupReorder(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, panel := range []string{"bottom", "right", "window"} {
			t.Run(lang+"/"+panel, func(t *testing.T) {
				a, p, s, conn, tt := barTerm(t)
				p.SetLocale(lang)
				common, logs := demoQuick(a, lang != "en")
				store := a.quick()
				docker := store.Groups[2]
				a.bottomTab = tabCommands
				if panel == "right" {
					a.setPanelOnRight(true)
				}
				a.changed()
				tt.Frame()
				if panel == "window" {
					_, tt = panelWin(t, a, p, s, tabCommands)
					tt.Resize(420, winH)
				}
				if err := tt.Click(common.Name); err != nil {
					t.Fatal(err)
				}
				commands := quickTitles(store.Commands)
				check := func(want []string) {
					t.Helper()
					if got := quickGroupOrder(store.Groups); !slices.Equal(got, want) {
						t.Fatalf("group order %v, want %v", got, want)
					}
					if got := quickGroupOrder(savedQuick(t).Groups); !slices.Equal(got, want) {
						t.Fatalf("saved order %v, want %v", got, want)
					}
					if a.quickUI.group != common.ID || !slices.Equal(quickTitles(store.Commands), commands) {
						t.Fatal("group drag changed the selected group or commands")
					}
					last, ok := tt.Find(locales.QuickAll())
					if !ok {
						t.Fatal("All row missing")
					}
					for _, g := range store.Groups {
						r, ok := tt.Find(g.Name)
						if !ok || r.Y <= last.Y {
							t.Fatalf("group %s rendered out of order", g.Name)
						}
						last = r
					}
					if r, ok := tt.Find(locales.QuickNewGroup()); !ok || r.Y <= last.Y {
						t.Fatal("New group is not last")
					}
				}
				// Drag the last group to the first position. Keep a frame of
				// the actual insertion hint for the bilingual documentation.
				if panel == "bottom" && os.Getenv("SHOT_DIR") != "" {
					tt.SetScale(2) // tools/screenshots crops frames at this scale
				}
				src, _ := tt.Find(docker.Name)
				dst, _ := tt.Find(common.Name)
				tt.Press(pt(src.X+src.W/2, src.Y+src.H/2), 0)
				tt.MoveTo(pt(dst.X+dst.W/2, dst.Y+1))
				tt.Frame()
				if panel == "bottom" {
					saveShot(t, tt, "quick-group-order-drag-"+lang+".png")
				}
				tt.Release(pt(dst.X+dst.W/2, dst.Y+1))
				tt.Frame()
				check([]string{docker.ID, common.ID, logs.ID})
				dragQuickGroup(t, tt, docker.Name, logs.Name, true)
				check([]string{common.ID, logs.ID, docker.ID})
				dragQuickGroup(t, tt, common.Name, docker.Name, false)
				check([]string{logs.ID, common.ID, docker.ID})
				dragQuickGroup(t, tt, docker.Name, logs.Name, true)
				check([]string{logs.ID, docker.ID, common.ID})
				// A cancelled drag and a drop onto a fixed row do nothing.
				src, _ = tt.Find(logs.Name)
				dst, _ = tt.Find(common.Name)
				tt.Press(pt(src.X+src.W/2, src.Y+src.H/2), 0)
				tt.MoveTo(pt(dst.X+dst.W/2, dst.Y+1))
				tt.Key(0, ui.KeyEscape)
				tt.Release(pt(dst.X+dst.W/2, dst.Y+1))
				tt.Frame()
				check([]string{logs.ID, docker.ID, common.ID})
				dragQuickGroup(t, tt, logs.Name, locales.QuickAll(), false)
				check([]string{logs.ID, docker.ID, common.ID})
				dragQuickGroup(t, tt, logs.Name, locales.QuickNewGroup(), true)
				check([]string{logs.ID, docker.ID, common.ID})
				if a.quickUI.naming != nil {
					t.Fatal("a group drop opened New group")
				}
				// Moving a command into a reordered group still works.
				cmd := store.InGroup(common.ID)[0]
				dragQuickGroup(t, tt, cmd.Title(), logs.Name, false)
				if cmd.Group != logs.ID || savedQuick(t).Command(cmd.ID).Group != logs.ID {
					t.Fatal("command no longer drops into its group")
				}
				if got := conn.sent(t, s.term()); got != "" {
					t.Fatalf("drag sent a command: %q", got)
				}
				// Re-read the file, as after restarting the app.
				a.quickUI.store = nil
				if got := quickGroupOrder(a.quick().Groups); !slices.Equal(got, []string{logs.ID, docker.ID, common.ID}) {
					t.Fatalf("restart order %v", got)
				}
			})
		}
	}
}

func TestQuickGroupReorderSaveFailure(t *testing.T) {
	a, _, _, _, tt := barTerm(t)
	common, logs := demoQuick(a, false)
	quickTab(t, tt)
	path := filepath.Join(config.Dir(), "quickcommands.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	dragQuickGroup(t, tt, logs.Name, common.Name, false)
	if a.quickUI.saveErr == nil || !tt.HasText(locales.ErrSaveFailed(a.quickUI.saveErr.Error())) {
		t.Fatal("failed group save was not reported")
	}
	if a.quick().Groups[0].ID != logs.ID {
		t.Fatal("failed save lost the in-memory order")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.saveQuick(); err != nil {
		t.Fatal(err)
	}
	if savedQuick(t).Groups[0].ID != logs.ID || a.quickUI.saveErr != nil {
		t.Fatal("retry did not save the reordered groups")
	}
}

func TestQuickGroupReorderScroll(t *testing.T) {
	a, p, s, _, main := barTerm(t)
	store := config.NewQuickCommands()
	for i := 0; i < 24; i++ {
		store.AddGroup(fmt.Sprintf("Group %02d", i))
	}
	a.quickUI.store = store
	a.bottomTab = tabCommands
	a.changed()
	main.Frame()
	_, tt := panelWin(t, a, p, s, tabCommands)
	tt.Resize(420, 300)
	first, last := store.Groups[0], store.Groups[len(store.Groups)-1]
	src, ok := tt.Find(first.Name)
	if !ok {
		t.Fatal("first group missing")
	}
	x := src.X + src.W/2
	tt.Press(pt(x, src.Y+src.H/2), 0)
	tt.MoveTo(pt(x, 285))
	tt.Advance(3 * time.Second)
	dst, ok := tt.Find(last.Name)
	if !ok || dst.Y < 0 || dst.Y+dst.H > 300 {
		t.Fatalf("drag did not scroll to the last group: %+v, texts %q", dst, tt.Texts())
	}
	tt.MoveTo(pt(x, dst.Y+dst.H-1))
	tt.Release(pt(x, dst.Y+dst.H-1))
	tt.Frame()
	if store.Groups[len(store.Groups)-1] != first || savedQuick(t).Groups[len(store.Groups)-1].ID != first.ID {
		t.Fatal("group did not move to the end of the scrolled list")
	}
}
