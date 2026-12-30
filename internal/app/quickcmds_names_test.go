package app

import (
	"errors"
	"testing"
	"time"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func TestQuickCommandsNamesOnly(t *testing.T) {
	for _, tag := range []string{"en", "zh-Hans"} {
		t.Run(tag, func(t *testing.T) {
			a, p, s, conn, tt := barTerm(t)
			p.SetLocale(tag)
			demoQuick(a, tag != "en")
			a.bottomTab = tabCommands
			a.changed()
			tt.Frame()
			store := a.quick()
			named, script, unnamed := store.Commands[0], store.Commands[4], store.Commands[9]
			if !tt.HasText(named.Text) || !tt.HasText(locales.QuickLines(3)) {
				t.Fatal("default details missing")
			}
			if err := tt.Click(locales.QuickNamesOnly()); err != nil {
				t.Fatal(err)
			}
			if !a.settings.QuickCommandNamesOnly || !config.LoadSettings().QuickCommandNamesOnly {
				t.Fatal("names-only setting was not saved")
			}
			if tt.HasText(named.Text) || tt.HasText(locales.QuickLines(3)) {
				t.Fatalf("inline details still visible: %q", tt.Texts())
			}
			if !tt.HasText(named.Title()) || !tt.HasText(script.Title()) || !tt.HasText(unnamed.Title()) {
				t.Fatal("named, script or unnamed label missing")
			}
			saveShot(t, tt, "quick-command-names-only-"+tag+".png")
			button, ok := tt.AccessByRole(ui.RoleButton, script.Title())
			if !ok {
				t.Fatal("script button missing")
			}
			tt.MoveTo(pt(center(button.Bounds)))
			tt.Advance(time.Second)
			if !tt.HasText(script.Title() + "\n" + script.Text) {
				t.Fatal("full command tooltip missing")
			}
			tt.MoveTo(pt(0, 0))
			tt.Advance(time.Second)
			// Hidden command text remains searchable and is sent unchanged.
			a.quickUI.query = named.Text
			a.changed()
			tt.Frame()
			if got := a.shownQuick(store); len(got) != 1 || got[0] != named {
				t.Fatal("hidden command text did not match search")
			}
			if err := tt.Click(named.Title()); err != nil {
				t.Fatal(err)
			}
			if got := conn.sent(t, s.term()); got != named.Text+"\r" {
				t.Fatalf("sent %q", got)
			}
			a.quickUI.query = ""
			a.changed()
			tt.Frame()
			if err := tt.Click(locales.QuickNamesOnly()); err != nil {
				t.Fatal(err)
			}
			if config.LoadSettings().QuickCommandNamesOnly || !tt.HasText(named.Text) || !tt.HasText(locales.QuickLines(3)) {
				t.Fatal("details were not restored")
			}
			s.disconnect()
		})
	}
}

func TestQuickCommandsNamesOnlyNarrow(t *testing.T) {
	a, p := testApp(t)
	p.SetLocale("zh-Hans")
	cmds := fitDemo(a, true)
	a.settings.QuickCommandNamesOnly = true
	var tt *ui.Tester
	tt = newTester(t, func() { a.quickButtons(a.quick(), nil, func() bool { return false }) }, 300, 700)
	for range 3 {
		tt.Frame()
	}
	for _, key := range []string{"mem", "clean", "fail2ban"} {
		button, ok := tt.AccessByRole(ui.RoleButton, cmds[key].Title())
		if !ok || button.Bounds.X+button.Bounds.W > 300.5 {
			t.Fatalf("button outside narrow panel: %+v", button)
		}
	}
	if tt.HasText(cmds["mem"].Text) || tt.HasText(locales.QuickLines(3)) {
		t.Fatal("narrow panel shows details")
	}
}

func TestQuickCommandsNamesOnlySaveFailure(t *testing.T) {
	for _, initial := range []bool{false, true} {
		t.Run(map[bool]string{false: "enable", true: "disable"}[initial], func(t *testing.T) {
			a, p := testApp(t)
			p.SetLocale("en")
			demoQuick(a, false)
			a.settings.QuickCommandNamesOnly = initial
			if err := config.SaveSettings(a.settings); err != nil {
				t.Fatal(err)
			}
			saveErr := errors.New("settings are read-only")
			a.saveSettings = func(config.Settings) error { return saveErr }
			tt := newTester(t, a.quickPanel, 800, 320)
			if err := tt.Click(locales.QuickNamesOnly()); err != nil {
				t.Fatal(err)
			}
			if a.settings.QuickCommandNamesOnly != initial {
				t.Error("failed save changed the display preference")
			}
			if len(a.notices) != 1 || a.notices[0] != locales.ErrSaveFailed(saveErr.Error()) {
				t.Fatalf("save failure was not reported: %q", a.notices)
			}
			if config.LoadSettings().QuickCommandNamesOnly != initial {
				t.Fatal("failed save changed persisted settings")
			}
			tt.Frame()
			if tt.HasText("df -h") == initial {
				t.Fatal("failed save changed inline details")
			}
			a.saveSettings = config.SaveSettings
			if err := tt.Click(locales.QuickNamesOnly()); err != nil {
				t.Fatal(err)
			}
			if a.settings.QuickCommandNamesOnly == initial || config.LoadSettings().QuickCommandNamesOnly == initial {
				t.Fatal("retry did not persist the display preference")
			}
		})
	}
}
