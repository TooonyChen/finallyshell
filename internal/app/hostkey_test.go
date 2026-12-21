package app

import (
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// TestHostKeyChangedDialog 验证主机密钥与记录不符时的三选项弹窗：
// 展示新旧指纹、支持保存新密钥/仅允许本次/取消，且 Escape 与默认回车均安全取消。
func TestHostKeyChangedDialog(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "h1", Name: "prod", Addr: "10.0.0.1", Port: 22, User: "root"}
	s := newSession(h)
	a.sessions = append(a.sessions, s)
	a.active = 0

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt

	newQuestion := func() *sshx.HostKeyQuestion {
		return &sshx.HostKeyQuestion{
			Host:           "10.0.0.1:22",
			KeyType:        "ssh-ed25519",
			Fingerprint:    "SHA256:NEW_KEY_FINGERPRINT_1234567890",
			Changed:        true,
			OldKeyType:     "ssh-ed25519",
			OldFingerprint: "SHA256:OLD_KEY_FINGERPRINT_0987654321",
			Answer:         make(chan bool, 1),
			Decision:       make(chan sshx.HostKeyAction, 1),
		}
	}

	// 验证中英文文案与按钮展示。
	for _, lang := range []string{"", "zh-Hans"} {
		p.SetLocale(lang)
		q := newQuestion()
		s.hostKeyQ = q
		tt.Frame()
		for _, want := range []string{
			locales.HostKeyChangedTitle(),
			locales.HostKeyChangedBody(q.Host),
			q.OldFingerprint,
			q.Fingerprint,
			locales.Cancel(),
			locales.HostKeyAllowOnce(),
			locales.HostKeySaveNew(),
		} {
			if !tt.HasText(want) {
				t.Errorf("locale %q missing %q; texts=%q", lang, want, tt.Texts())
			}
		}
		s.hostKeyQ = nil
		tt.Frame()
	}
	p.SetLocale("")

	cases := []struct {
		name   string
		act    func() error
		expect sshx.HostKeyAction
	}{
		{
			name:   "save new key",
			act:    func() error { return tt.Click(locales.HostKeySaveNew()) },
			expect: sshx.HostKeySave,
		},
		{
			name:   "allow once",
			act:    func() error { return tt.Click(locales.HostKeyAllowOnce()) },
			expect: sshx.HostKeyAllowOnce,
		},
		{
			name:   "cancel button",
			act:    func() error { return tt.Click(locales.Cancel()) },
			expect: sshx.HostKeyReject,
		},
		{
			name:   "escape cancels",
			act:    func() error { tt.Key(0, ui.KeyEscape); return nil },
			expect: sshx.HostKeyReject,
		},
		{
			name:   "enter defaults to cancel",
			act:    func() error { tt.Key(0, ui.KeyEnter); return nil },
			expect: sshx.HostKeyReject,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := newQuestion()
			s.hostKeyQ = q
			tt.Frame()
			if err := tc.act(); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if s.hostKeyQ != nil {
				t.Fatalf("弹窗未关闭")
			}
			select {
			case got := <-q.Decision:
				if got != tc.expect {
					t.Fatalf("期望决策 %v，实际 %v", tc.expect, got)
				}
			default:
				t.Fatalf("未收到 Decision 响应")
			}
		})
	}
}

// TestHostKeyFirstConnectionDialog 确保首次连接未知主机仍保留原有两按钮交互。
func TestHostKeyFirstConnectionDialog(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "h2", Name: "staging", Addr: "10.0.0.2", Port: 22, User: "root"}
	s := newSession(h)
	a.sessions = append(a.sessions, s)
	a.active = 0

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt

	q := &sshx.HostKeyQuestion{
		Host:        "10.0.0.2:22",
		KeyType:     "ssh-ed25519",
		Fingerprint: "SHA256:FIRST_TIME_KEY_12345",
		Changed:     false,
		Answer:      make(chan bool, 1),
		Decision:    make(chan sshx.HostKeyAction, 1),
	}
	s.hostKeyQ = q
	tt.Frame()
	if !tt.HasText(locales.HostKeyTitle()) || !tt.HasText(locales.TrustAndConnect()) || !tt.HasText(locales.Reject()) {
		t.Fatalf("首次连接弹窗内容不符: %q", tt.Texts())
	}
	if tt.HasText(locales.HostKeyAllowOnce()) || tt.HasText(locales.HostKeySaveNew()) {
		t.Fatalf("首次连接弹窗不应出现变更密钥按钮: %q", tt.Texts())
	}
	if err := tt.Click(locales.TrustAndConnect()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.hostKeyQ != nil {
		t.Fatalf("点击信任后弹窗未关闭")
	}
	select {
	case got := <-q.Decision:
		if got != sshx.HostKeySave {
			t.Fatalf("期望 HostKeySave，实际 %v", got)
		}
	default:
		t.Fatalf("未收到 Decision 响应")
	}
}
