package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestHostKeyChangedReplaceAndReconnect(t *testing.T) {
	srv := startFakeSSH(t)
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	mainWin := ui.NewTester(a.View, 1280, 820)
	p.tt = mainWin

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	oldKey, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	addr := net.JoinHostPort(srv.host, strconv.Itoa(srv.port))
	khPath := filepath.Join(config.Dir(), "known_hosts")
	oldLine := knownhosts.Line([]string{knownhosts.Normalize(addr)}, oldKey) + "\n"
	if err := os.WriteFile(khPath, []byte(oldLine), 0o600); err != nil {
		t.Fatal(err)
	}

	h := &config.Host{ID: "h1", Name: "reinstalled", Addr: srv.host, Port: srv.port, User: "root", Auth: config.AuthPassword, NoMonitor: true}
	a.hosts.Add(h)
	a.passwords[h.ID] = "secret"

	a.openSession(h)
	s := a.current()
	p.until(t, "host key mismatch failure", func() bool { return s.status == statusFailed })
	var changed *sshx.HostKeyChangedError
	if !errors.As(s.err, &changed) {
		t.Fatalf("expected HostKeyChangedError, got %v", s.err)
	}

	// Banner offers an explicit "Update host key" action.
	mainWin.Frame()
	if !mainWin.HasText(locales.ReplaceHostKey()) {
		t.Fatalf("banner missing %q; texts %q", locales.ReplaceHostKey(), mainWin.Texts())
	}
	p.SetLocale("zh-Hans")
	mainWin.Frame()
	if !mainWin.HasText("更新主机密钥") {
		t.Fatalf("banner missing Chinese button; texts %q", mainWin.Texts())
	}
	p.SetLocale("")
	mainWin.Frame()

	// Clicking opens the warning dialog with both fingerprints; Cancel keeps the old key.
	if err := mainWin.Click(locales.ReplaceHostKey()); err != nil {
		t.Fatal(err)
	}
	mainWin.Frame()
	if a.hostKeyChange == nil || !mainWin.HasText(locales.HostKeyChangedTitle()) ||
		!mainWin.HasText(changed.OldFingerprint) || !mainWin.HasText(changed.Fingerprint) {
		t.Fatalf("warning dialog missing details; texts %q", mainWin.Texts())
	}
	if err := mainWin.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	mainWin.Frame()
	if a.hostKeyChange != nil {
		t.Fatal("dialog stayed open after Cancel")
	}
	got, err := os.ReadFile(khPath)
	if err != nil || string(got) != oldLine {
		t.Fatalf("Cancel modified known_hosts: %q (err %v)", string(got), err)
	}

	// Confirming replaces known_hosts and reconnects without asking a second time.
	if err := mainWin.Click(locales.ReplaceHostKey()); err != nil {
		t.Fatal(err)
	}
	mainWin.Frame()
	if err := mainWin.Click(locales.ReplaceHostKeyAndReconnect()); err != nil {
		t.Fatal(err)
	}
	asked := answerHostKeys(t, p, s)
	if s.status != statusConnected || len(asked) != 0 {
		t.Fatalf("after replace: status %d (%v), asked %v", s.status, s.err, asked)
	}
}
