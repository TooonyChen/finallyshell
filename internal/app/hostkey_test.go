package app

import (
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
