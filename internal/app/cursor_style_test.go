package app

import (
	"bytes"
	"runtime"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
)

func TestTerminalCursorStyleSettings(t *testing.T) {
	a, p := testApp(t)
	p.SetLocale("en")
	a.openOptions()
	tt := p.show(t, WindowOptions)
	click := func(label string) {
		t.Helper()
		a.changed()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want config.CursorStyle) {
		t.Helper()
		if saved := config.LoadSettings().TermCursorStyle; a.settings.TermCursorStyle != want || saved != want {
			t.Fatalf("cursor style in memory = %q, on disk = %q, want %q", a.settings.TermCursorStyle, saved, want)
		}
	}
	click(locales.OptionsTerminal())
	if !tt.HasText("Cursor style") || !tt.HasText(locales.CursorStyleHint()) {
		t.Fatalf("missing cursor style field or hint: %q", tt.Texts())
	}
	click("Block")
	click("Vertical bar")
	check(config.CursorBar)
	saveShot(t, tt, "options-cursor-style-en.png")
	if got := New(p).terminalOptions(nil).Cursor; got != terminal.CursorBar {
		t.Errorf("new app uses cursor style %v, want a vertical bar", got)
	}

	p.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("光标样式") || !tt.HasText(locales.CursorStyleHint()) {
		t.Fatalf("missing Chinese cursor style field or hint: %q", tt.Texts())
	}
	click("竖线")
	click("短横线")
	check(config.CursorUnderline)
	saveShot(t, tt, "options-cursor-style-zh-Hans.png")
	click("短横线")
	click("块状")
	check("")
	click("块状")
	click("短横线")
	click(locales.LookRestoreDefaults())
	check("")
	if !tt.HasText("块状") {
		t.Errorf("restoring defaults did not select a block: %q", tt.Texts())
	}
}

// A terminal keeps the default it was created with, even while new panes
// and reconnected terminals in the same session take the latest setting.
func TestTerminalCursorStyleInPanes(t *testing.T) {
	for _, mode := range []string{"local", "SSH"} {
		t.Run(mode, func(t *testing.T) {
			local := mode == "local"
			if local && runtime.GOOS == "windows" {
				t.Skip("the test program is sh")
			}
			a, p := testApp(t)
			a.settings.TermCursorStyle = config.CursorBar
			if local {
				t.Cleanup(a.CloseAll)
				a.settings.LocalShell = testShell
				a.openLocal(nil)
			} else {
				srv := sshtest.Start(t)
				t.Cleanup(a.CloseAll)
				h := &config.Host{ID: "cursor-style", Addr: srv.Host, Port: srv.Port, User: "root", Auth: config.AuthPassword, NoMonitor: true}
				a.hosts.Add(h)
				a.passwords[h.ID] = sshtest.Password
				a.openSession(h)
			}
			s := a.current()
			if !local {
				answerHostKeys(t, p, s)
			}
			if s.status != statusConnected {
				t.Fatal(s.err)
			}
			first := s.pane()
			assertDefaultCursor(t, first.term, "\x1b[5 q") // blinking vertical bar

			a.changeSettings(func() { a.settings.TermCursorStyle = config.CursorUnderline })
			a.splitPane(s, splitRight)
			untilPanes(t, p, s, 2)
			assertDefaultCursor(t, first.term, "\x1b[5 q")
			assertDefaultCursor(t, s.term(), "\x1b[3 q") // blinking underline

			// An unrecognized choice also takes the default on reconnect.
			a.changeSettings(func() { a.settings.TermCursorStyle = "future-style" })
			a.reconnect(s)
			if !local {
				answerHostKeys(t, p, s)
			}
			if s.status != statusConnected || s.panes.count() != 2 {
				t.Fatalf("reconnect: status %v (%v), %d panes", s.status, s.err, s.panes.count())
			}
			for _, pane := range s.panes.panes() {
				assertDefaultCursor(t, pane.term, "\x1b[1 q") // blinking block
			}
		})
	}
}

// A mirror emits DECSCUSR 0 for the configured shape and blink, and an
// explicit sequence when the program overrides them.
func assertDefaultCursor(t *testing.T, term *terminal.Terminal, shape string) {
	t.Helper()
	if term == nil {
		t.Fatal("no terminal")
	}
	m, err := term.NewMirror()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	const reset, override = "\x1b[0 q", "\x1b[4 q" // report a steady underline
	for _, step := range []struct{ feed, want string }{
		{"", reset}, {override, override}, {shape, reset}, {override, override}, {reset, reset},
	} {
		term.Feed([]byte(step.feed))
		frame, _ := m.Frame()
		if !bytes.Contains(frame, []byte(step.want)) {
			t.Fatalf("configured %q, after %q: cursor sequence %q missing from %q", shape, step.feed, step.want, frame)
		}
	}
}
