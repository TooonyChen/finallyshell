package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"finallyshell/internal/sshx"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func TestHostKeyChangedDialog(t *testing.T) {
	for _, tag := range []string{"en", "zh-Hans"} {
		for _, action := range []string{"accept", "reject", "escape"} {
			t.Run(tag+"/"+action, func(t *testing.T) {
				a, p := testApp(t)
				p.SetLocale(tag)
				s := demoSession(a, "web-1", "server.example")
				s.status = statusConnecting
				q := &sshx.HostKeyQuestion{
					Host: "server.example:22", KeyType: "ssh-ed25519",
					Fingerprint: "SHA256:" + strings.Repeat("n", 43),
					Previous:    []string{"SHA256:" + strings.Repeat("o", 43)},
					File:        `C:\Users\测试\AppData\Roaming\finallyshell\known_hosts`,
					Answer:      make(chan bool, 1),
				}
				s.hostKeyQ = q
				tt := ui.NewTester(a.View, 1280, 820)
				p.tt = tt
				for _, text := range []string{locales.HostKeyChangedTitle(), locales.HostKeyChangedBody(q.Host), q.Fingerprint, q.Previous[0], q.File} {
					if !tt.HasText(text) {
						t.Errorf("missing %q; texts %q", text, tt.Texts())
					}
				}
				saveShot(t, tt, "host-key-changed-"+tag+".png")
				// Clicking the replacement button before verification sends
				// no answer and keeps the question open.
				tt.Click(locales.ReplaceHostKeyAndConnect())
				if len(q.Answer) != 0 || s.hostKeyQ != q {
					t.Fatal("unverified key accepted")
				}
				switch action {
				case "accept":
					if err := tt.Click(locales.HostKeyVerified()); err != nil {
						t.Fatal(err)
					}
					if !s.hostKeyVerified {
						t.Fatal("verification checkbox not checked")
					}
					if err := tt.Click(locales.ReplaceHostKeyAndConnect()); err != nil {
						t.Fatal(err)
					}
				case "reject":
					if err := tt.Click(locales.Reject()); err != nil {
						t.Fatal(err)
					}
				case "escape":
					tt.Key(0, ui.KeyEscape)
				}
				select {
				case accepted := <-q.Answer:
					if accepted != (action == "accept") || s.hostKeyQ != nil {
						t.Fatalf("answer %v, question %+v", accepted, s.hostKeyQ)
					}
				default:
					t.Fatal("dialog sent no answer")
				}
			})
		}
	}
}

func TestHostKeyFirstConnectionDialog(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "web-1", "server.example")
	s.status = statusConnecting
	q := &sshx.HostKeyQuestion{Host: "server.example:22", Fingerprint: "SHA256:new", File: "/config/known_hosts", Answer: make(chan bool, 1)}
	s.hostKeyQ = q
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	if !tt.HasText(locales.HostKeyTitle()) || !tt.HasText(q.File) || tt.HasText(locales.HostKeyVerified()) {
		t.Fatalf("first connection dialog: %q", tt.Texts())
	}
	if err := tt.Click(locales.TrustAndConnect()); err != nil {
		t.Fatal(err)
	}
	select {
	case accepted := <-q.Answer:
		if !accepted || s.hostKeyQ != nil {
			t.Fatal("first connection was not accepted")
		}
	default:
		t.Fatal("first connection sent no answer")
	}
}

func TestHostKeyChangedDialogManyKeys(t *testing.T) {
	for _, tag := range []string{"en", "zh-Hans"} {
		for _, accept := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/accept-%v", tag, accept), func(t *testing.T) {
				a, p := testApp(t)
				p.SetLocale(tag)
				s := demoSession(a, "web-1", "server.example")
				q := &sshx.HostKeyQuestion{Host: "server.example:22", KeyType: "ssh-ed25519", Fingerprint: "SHA256:new", File: "/config/known_hosts", Answer: make(chan bool, 1)}
				for i := 0; i < 16; i++ {
					q.Previous = append(q.Previous, fmt.Sprintf("SHA256:%043d", i))
				}
				s.hostKeyQ = q
				tt := ui.NewTester(a.View, 900, 560)
				p.tt = tt
				tt.Frame()
				for _, label := range []string{locales.HostKeyVerified(), locales.Reject(), locales.ReplaceHostKeyAndConnect()} {
					el, ok := tt.Access(label)
					if !ok || el.Offscreen || el.Bounds.W <= 0 || el.Bounds.H <= 0 || el.Bounds.X < 0 || el.Bounds.X+el.Bounds.W > 900 || el.Bounds.Y < 0 || el.Bounds.Y+el.Bounds.H > 560 {
						t.Errorf("dialog action outside window: %s %+v", label, el)
					}
				}
				saveShot(t, tt, "host-key-many-"+tag+".png")
				if accept {
					if err := tt.Click(locales.HostKeyVerified()); err != nil {
						t.Fatal(err)
					}
					if err := tt.Click(locales.ReplaceHostKeyAndConnect()); err != nil {
						t.Fatal(err)
					}
				} else if err := tt.Click(locales.Reject()); err != nil {
					t.Fatal(err)
				}
				select {
				case got := <-q.Answer:
					if got != accept || s.hostKeyQ != nil {
						t.Fatalf("answer %v, question %+v", got, s.hostKeyQ)
					}
				default:
					t.Fatal("dialog sent no answer")
				}
			})
		}
	}
}

func TestHostKeyChangedFileError(t *testing.T) {
	_, p := testApp(t)
	for _, tag := range []string{"en", "zh-Hans"} {
		p.SetLocale(tag)
		err := fmt.Errorf("save known host: %w", sshx.ErrKnownHostsChanged)
		if !errors.Is(err, sshx.ErrKnownHostsChanged) || describeError(err) != locales.ErrKnownHostsChanged() {
			t.Fatalf("%s: %s", tag, describeError(err))
		}
	}
}
