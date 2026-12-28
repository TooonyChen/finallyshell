package app

import (
	"errors"
	"slices"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// An RDP host starts the system's client without a session or a password
// prompt, and is noted as recently connected.
func TestRDPConnectLaunchesClient(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "r1", Name: "win", Addr: "10.0.0.5", User: "admin", Auth: config.AuthPassword, Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	a.openSession(h)
	p.until(t, "the RDP client", func() bool { return len(p.rdpLaunched) == 1 })
	if len(a.sessions) != 0 || a.pwOpen {
		t.Fatalf("sessions %d, prompt %v", len(a.sessions), a.pwOpen)
	}
	if len(p.rdpLaunched) != 1 || p.rdpLaunched[0] != h || len(p.rdpPasswords) != 1 || p.rdpPasswords[0] != "" {
		t.Fatalf("launched %v", p.rdpLaunched)
	}
	if h.LastConnectedAt.IsZero() {
		t.Error("the host is not marked connected")
	}
}

// An RDP host starts its client with the password the app knows.
func TestRDPConnectPassesPassword(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "r1", Addr: "win", User: "admin", Auth: config.AuthPassword, Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	a.passwords[h.ID] = "s3cret"
	a.openSession(h)
	if len(p.rdpPasswords) != 1 || p.rdpPasswords[0] != "s3cret" {
		t.Errorf("passwords %q", p.rdpPasswords)
	}
}

// Connect all starts each RDP host's client and leaves the new tab for
// the next SSH host.
func TestConnectEachLaunchesRDP(t *testing.T) {
	a, p := testApp(t)
	one := &config.Host{ID: "r1", Addr: "a", Auth: config.AuthPassword, Protocol: config.ProtocolRDP}
	two := &config.Host{ID: "r2", Addr: "b", Auth: config.AuthPassword, Protocol: config.ProtocolRDP}
	a.hosts.Add(one)
	a.hosts.Add(two)
	a.connectEach(nil, []*config.Host{one, two})
	p.until(t, "both RDP launches", func() bool { return len(p.rdpLaunched) == 2 })
	if len(a.sessions) != 0 || len(p.rdpLaunched) != 2 || p.rdpLaunched[0] != one || p.rdpLaunched[1] != two {
		t.Fatalf("sessions %d, launched %v", len(a.sessions), p.rdpLaunched)
	}
}

func TestRDPPasswordRetry(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	key := loginSecretKey(h)
	p.put(key, "outdated")
	p.SetLocale("zh-Hans")
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openRDP(h)
	p.until(t, "RDP launch", func() bool { return len(p.rdpLaunched) == 1 })
	p.rdpReport(ErrRDPAuthentication)
	if !a.pwOpen || a.pwNeed.store != key || a.pwText != "" || a.pwErr == nil ||
		!a.pwRemember || len(a.notices) != 0 || !h.LastConnectedAt.IsZero() {
		t.Fatal("expected an empty password prompt in place of the exit notice")
	}
	tt.Frame()
	if !tt.HasText(h.Target()) || !tt.HasText(locales.EnterPassword()) || !tt.HasText(describeError(a.pwErr)) {
		t.Fatal("missing target or retry message")
	}
	saveShot(t, tt, "rdp-retry-zh.png")
	tt.Type("typo")
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(p.rdpPasswords, []string{"outdated", "typo"}) {
		t.Fatal("Enter did not retry with the new password")
	}
	p.rdpReport(ErrRDPAuthentication)
	p.until(t, "store idle", storeSettled(a, p))
	if !a.pwOpen || a.pwText != "" || p.secrets()[key] != "outdated" {
		t.Fatal("second rejection kept the typo or closed the prompt")
	}
	tt.Frame()
	tt.Type("corrected")
	if err := tt.Click(locales.Connect()); err != nil {
		t.Fatal(err)
	}
	if a.pwOpen || len(a.sessions) != 0 || !slices.Equal(p.rdpPasswords, []string{"outdated", "typo", "corrected"}) {
		t.Fatal("Connect did not retry the same external desktop")
	}
	p.until(t, "store idle", storeSettled(a, p))
	if p.secrets()[key] != "outdated" {
		t.Fatal("process launch alone overwrote the saved password")
	}
	if p.rdpReady == nil {
		t.Fatal("no way to confirm a successful desktop")
	}
	p.rdpReady()
	p.until(t, "replacement password saved", storeSettled(a, p))
	if p.secrets()[key] != "corrected" || len(p.secrets()) != 1 {
		t.Fatal("did not replace only the RDP credential")
	}
}

func TestRDPPasswordForThisRunOnly(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	key := loginSecretKey(h)
	p.put(key, "old")
	a.openRDP(h)
	p.until(t, "RDP launch", func() bool { return len(p.rdpLaunched) == 1 })
	p.rdpReport(ErrRDPAuthentication)
	if !a.pwOpen {
		t.Fatal("no retry prompt")
	}
	a.pwRemember, a.pwText = false, "temporary"
	a.passwordEntered()
	p.rdpReady()
	p.until(t, "store idle", storeSettled(a, p))
	if h.RemembersPassword() || a.passwords[h.ID] != "temporary" || len(p.secrets()) != 0 {
		t.Fatal("password was not limited to this run")
	}
}
func TestRDPPasswordCancelAndStalePrompt(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP, NoRememberPassword: true}
	a.hosts.Add(h)
	tt := ui.NewTester(a.View, 1280, 820)
	p.rdpErr = ErrRDPPasswordRequired
	a.openRDP(h)
	if !a.pwOpen || a.pwErr != nil || a.pwRemember {
		t.Fatal("missing credentials should ask without an error")
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if !a.pwOpen || len(p.rdpLaunched) != 1 {
		t.Fatal("submitted a blank password")
	}
	tt.Type("discard")
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	if a.pwOpen || a.pwText != "" || len(p.rdpLaunched) != 1 || len(a.passwords) != 0 {
		t.Fatal("Cancel kept a password or retried")
	}
	a.openRDP(h)
	h.Addr = "different"
	a.pwText = "private"
	a.passwordEntered()
	if a.pwOpen || len(p.rdpLaunched) != 2 || len(a.passwords) != 0 {
		t.Fatal("prompt applied an answer to a different target")
	}
}

func TestRDPPasswordQueue(t *testing.T) {
	a, p := testApp(t)
	tt := ui.NewTester(a.View, 1280, 820)
	ssh := &config.Host{ID: "ssh", Addr: "shell", User: "user", NoRememberPassword: true}
	a.hosts.Add(ssh)
	a.openSession(ssh)
	tt.Frame()
	tt.Type("keep typing")
	var hosts []*config.Host
	for _, id := range []string{"one", "two"} {
		h := &config.Host{ID: id, Addr: id, User: "user", Protocol: config.ProtocolRDP, NoRememberPassword: true}
		a.hosts.Add(h)
		hosts = append(hosts, h)
		a.passwords[id] = "old"
		a.openRDP(h)
		p.rdpReport(ErrRDPAuthentication)
	}
	for _, h := range append([]*config.Host{ssh}, hosts...) {
		tt.Frame()
		if !a.pwOpen || a.pwNeed.host != h || (h == ssh && a.pwText != "keep typing") {
			t.Fatalf("prompt skipped or overwritten for %s", h.ID)
		}
		if err := tt.Click(locales.Cancel()); err != nil {
			t.Fatal(err)
		}
	}
	if a.pwOpen || len(p.rdpLaunched) != 2 {
		t.Fatal("cancelled prompt retried")
	}
}

func TestRDPPasswordInterruptedRetry(t *testing.T) {
	for _, outcome := range []error{nil, errors.New("offline"), &RDPCertificate{SHA256: "sample"}} {
		a, p := testApp(t)
		h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP, NoRememberPassword: true}
		a.hosts.Add(h)
		p.rdpErr = ErrRDPPasswordRequired
		a.openRDP(h)
		p.rdpErr = nil
		p.answer = false
		a.pwText = "temporary"
		a.passwordEntered()
		p.rdpReport(outcome)
		p.until(t, "client finished", func() bool { return a.rdpPrompts.idle() && len(p.posts) == 0 })
		if len(a.secrets.untried) != 0 || len(a.passwords) != 0 {
			t.Errorf("unconfirmed password retained after %v", outcome)
		}
		p.rdpErr = ErrRDPPasswordRequired
		a.openRDP(h)
		if !a.pwOpen {
			t.Errorf("no prompt on a new connection after %v", outcome)
		}
	}
}

func TestRDPPasswordRetryThroughCertificate(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP, NoRememberPassword: true}
	a.hosts.Add(h)
	p.rdpErr = ErrRDPPasswordRequired
	a.openRDP(h)
	p.rdpErr = &RDPCertificate{SHA256: "sample"}
	p.answer = true
	a.pwText = "temporary"
	a.passwordEntered()
	p.until(t, "certificate accepted", func() bool { return a.rdpPrompts.idle() && len(p.posts) == 0 })
	if !slices.Equal(p.rdpPasswords, []string{"", "temporary", "temporary"}) || p.rdpApproved[2] != "sample" {
		t.Fatal("password or certificate missing after approval")
	}
	p.rdpReady()
	if a.passwords[h.ID] != "temporary" || len(p.secrets()) != 0 {
		t.Fatal("failed to keep the accepted password for this run")
	}
}

func TestRDPPasswordPendingTargetChange(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	a.passwords[h.ID] = "old"
	a.openRDP(h)
	p.rdpReport(ErrRDPAuthentication)
	a.pwText = "private"
	a.passwordEntered()
	ready := p.rdpReady
	h.User = "different"
	a.openRDP(h)
	ready()
	p.until(t, "store idle", storeSettled(a, p))
	if !slices.Equal(p.rdpPasswords, []string{"old", "private", ""}) || len(p.secrets()) != 0 {
		t.Fatal("an unconfirmed password reached a different account")
	}
}

func TestRDPPasswordClosedWindow(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		a, p := testApp(t)
		h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP}
		a.hosts.Add(h)
		w := newMainWin()
		w.kind = "other"
		a.wins = append(a.wins, w)
		a.passwords[h.ID] = "old"
		a.in(w, func() {
			a.openRDP(h)
			p.rdpReport(ErrRDPAuthentication)
			a.pwText = "replacement"
			a.passwordEntered()
		})
		a.mainWinClosed(w)
		if accepted {
			p.rdpReady()
			p.rdpReport(nil)
		} else {
			p.rdpReport(ErrRDPAuthentication)
		}
		p.until(t, "store idle", storeSettled(a, p))
		if a.pwOpen || w.pwOpen || (p.secrets()[loginSecretKey(h)] == "replacement") != accepted ||
			(a.passwords[h.ID] == "replacement") != accepted || len(a.secrets.untried) != 0 {
			t.Fatalf("closed parent lost the result or reopened a prompt, accepted=%v", accepted)
		}
	}
}

func TestRDPPasswordDoesNotHideSSHFailure(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP, NoRememberPassword: true}
	a.hosts.Add(h)
	a.openRDP(h)
	p.rdpReport(ErrRDPPasswordRequired)
	a.pwText = "typing"
	ssh := &config.Host{ID: "ssh", Addr: "shell", User: "user", Auth: config.AuthPassword}
	a.hosts.Add(ssh)
	s := newSession(ssh)
	s.status, s.err = statusFailed, errors.New("ssh: unable to authenticate")
	a.sessions = append(a.sessions, s)
	a.passwords[ssh.ID] = "old"
	a.loginFailed(s, s.err)
	if !a.pwOpen || a.pwNeed.host != h || a.pwText != "typing" {
		t.Fatal("SSH failure replaced the RDP prompt")
	}
	a.pwOpen = false
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	if !a.pwOpen || a.pwNeed.host != ssh || a.pwErr != s.err || a.pwText != "" {
		t.Fatal("the rejected SSH password did not get a prompt")
	}
}

func TestRDPPasswordStaleFailure(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "win", Addr: "desktop", User: "user", Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	a.passwords[h.ID] = "old"
	a.openRDP(h)
	a.passwords[h.ID] = "new"
	p.rdpReport(ErrRDPAuthentication)
	if a.pwOpen || a.passwords[h.ID] != "new" {
		t.Fatal("stale failure invalidated the newer password")
	}
}

// A client that cannot start shows why in a notice.
func TestRDPLaunchErrorNotice(t *testing.T) {
	a, p := testApp(t)
	p.rdpErr = errors.New("no client")
	h := &config.Host{ID: "r1", Addr: "win", Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	a.openRDP(h)
	p.until(t, "the launch error", func() bool { return len(a.notices) > 0 })
	if !slices.Contains(a.notices, locales.RdpLaunchFailed("no client")) {
		t.Errorf("notices %q", a.notices)
	}
	if h.LastConnectedAt.IsZero() == false {
		t.Error("a failed launch marked the host connected")
	}
}

// The connection editor chooses RDP: the port becomes 3389, the SSH
// pages go away, and the host saves without SSH credentials.
// 连不上 RDP 端口时直接提示连接失败, 不标记主机已连接.
func TestRDPConnectErrorNotice(t *testing.T) {
	a, p := testApp(t)
	p.rdpErr = &RDPConnectError{Address: "10.0.0.5:3389", Err: errors.New("i/o timeout")}
	h := &config.Host{ID: "r1", Addr: "10.0.0.5", Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	a.openRDP(h)
	p.until(t, "the connect error notice", func() bool { return len(a.notices) > 0 })
	if !slices.Contains(a.notices, locales.RdpConnectFailed("10.0.0.5:3389", "i/o timeout")) {
		t.Errorf("notices %q", a.notices)
	}
	if !h.LastConnectedAt.IsZero() {
		t.Error("an unreachable host was marked connected")
	}
}

func TestEditorRDP(t *testing.T) {
	a, p := testApp(t)
	a.newConnection()
	tt := editorWindow(t, a, p)
	if a.editor.protocol != config.ProtocolSSH || fieldValue(t, tt, locales.FieldPort()) != "22" {
		t.Fatalf("editor %+v", a.editor)
	}
	if err := tt.Click(locales.ProtocolSSH()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.ProtocolRDP()); err != nil {
		t.Fatal(err)
	}
	if a.editor.protocol != config.ProtocolRDP || a.editor.port != "3389" || !tt.HasText(locales.EditorPageRDP()) {
		t.Fatalf("editor %+v, texts %q", a.editor, tt.Texts())
	}
	if tt.HasText(locales.EditorPageTerminal()) || tt.HasText(locales.FieldAuth()) {
		t.Errorf("SSH fields left on the RDP page: %q", tt.Texts())
	}
	typeInto(t, tt, locales.FieldHost(), "10.0.0.5")
	typeInto(t, tt, locales.FieldUser(), "Administrator")
	typeInto(t, tt, locales.FieldPassword(), "s3cret")
	if err := tt.Click(locales.RdpAdmin()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.RdpLegacySecurity()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	if a.windowOpen(WindowEditor) {
		t.Fatal("the editor stayed open")
	}
	hosts := a.hosts.Live()
	if len(hosts) != 1 {
		t.Fatalf("hosts %v", a.hosts.Hosts)
	}
	h := hosts[0]
	if h.Protocol != config.ProtocolRDP || !h.IsRDP() || !h.RDPAdmin || !h.RDPLegacySecurity || h.Addr != "10.0.0.5" || h.Port != 3389 || h.User != "Administrator" || h.Auth != config.AuthPassword {
		t.Errorf("host %+v", h)
	}
	if a.passwords[h.ID] != "s3cret" || h.NoRememberPassword {
		t.Errorf("RDP password %q, host %+v", a.passwords[h.ID], h)
	}

	// Opening it again shows the RDP page and port.
	a.editConnection(h)
	tt = editorWindow(t, a, p)
	if fieldValue(t, tt, locales.FieldPort()) != "3389" || a.editor.password != "s3cret" || !a.editor.rdpAdmin || !a.editor.rdpLegacy || !tt.HasText(locales.EditorPageRDP()) {
		t.Errorf("editor %+v, texts %q", a.editor, tt.Texts())
	}
}

func TestHostRDPIconAndTooltip(t *testing.T) {
	h := &config.Host{Addr: "win", User: "admin", Protocol: config.ProtocolRDP}
	if hostIcon(h) != "monitor" || hostTooltip(h) != "admin@win:3389" {
		t.Errorf("icon %q tooltip %q", hostIcon(h), hostTooltip(h))
	}
	ssh := &config.Host{Addr: "web", User: "root"}
	if hostIcon(ssh) != "server" || hostTooltip(ssh) != "root@web:22" {
		t.Errorf("icon %q tooltip %q", hostIcon(ssh), hostTooltip(ssh))
	}
}

func TestRDPSwitchClearsSSHSecrets(t *testing.T) {
	for _, pending := range []bool{false, true} {
		a, p := testApp(t)
		h := &config.Host{ID: "server", Addr: "win", User: "admin", Auth: config.AuthPassword,
			Proxy:   &config.ProxyConfig{Kind: config.ProxyHTTP, Addr: "proxy", User: "alice"},
			KeyPath: "key", LoginCommandID: "cmd", Tunnels: []config.Tunnel{{}}}
		a.hosts.Add(h)
		p.put(loginSecretKey(h), "ssh")
		p.put(hostSecretKey(h.ID, secretProxyPassword), "proxy")
		gate := make(chan struct{})
		if pending {
			p.gate = gate
		}
		a.editConnection(h)
		if !pending {
			p.until(t, "credentials loaded", func() bool { return !a.editor.readingSecret && !a.editor.readingProxySecret })
		}
		setEditorProtocol(a.editor, config.ProtocolRDP)
		a.editor.remember = false
		a.saveEditor()
		close(gate)
		p.until(t, "credential changes", storeSettled(a, p))
		if !h.IsRDP() || h.Proxy != nil || h.LoginCommandID != "" || h.KeyPath != "" || len(h.Tunnels) != 0 {
			t.Errorf("SSH fields retained, pending=%v", pending)
		}
		if len(a.passwords) != 0 || len(p.secrets()) != 0 {
			t.Errorf("old credentials retained, pending=%v", pending)
		}
	}
}

func TestRDPNotAnSSHJump(t *testing.T) {
	a, _ := testApp(t)
	r := &config.Host{ID: "r", Addr: "win", Protocol: config.ProtocolRDP}
	h := &config.Host{ID: "s", Addr: "ssh", Proxy: &config.ProxyConfig{Kind: config.ProxyJump, JumpHost: r.ID}}
	a.hosts.Add(r)
	a.hosts.Add(h)
	if len(jumpChoices(a.hosts, h.ID)) != 0 {
		t.Error("offered RDP as an SSH jump")
	}
	if _, err := a.hosts.JumpHosts(h); err == nil {
		t.Error("accepted a saved RDP jump")
	}
	a.passwords[r.ID] = "rdp-only"
	opts, err := a.dialOptions(h, "ssh-only", nil)
	if !errors.Is(err, config.ErrRDPJumpHost) || opts.Jump != nil {
		t.Error("SSH options included an RDP hop")
	}
	ed := &connEditor{id: h.ID, proxy: a.proxyFieldsOf(h)}
	if ed.problems()[fieldJumpHost] != locales.RdpJumpHost() {
		t.Error("editor did not explain the invalid jump")
	}
}

func TestRDPReconnectAndNewWindow(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "h", Addr: "win", Auth: config.AuthPassword, NoRememberPassword: true}
	a.hosts.Add(h)
	s := newSession(h)
	a.sessions = append(a.sessions, s)
	h.Protocol = config.ProtocolRDP
	a.reconnect(s)
	if a.pwOpen || len(p.rdpLaunched) != 1 {
		t.Error("reconnecting the old SSH tab did not use RDP")
	}
	n := len(a.wins)
	a.openFromTree(&a.manager, []*config.Host{h})
	if len(a.wins) != n || len(p.rdpLaunched) != 2 {
		t.Error("RDP created an extra main window or did not launch")
	}
}

func TestRDPCertificateConfirmation(t *testing.T) {
	for _, accept := range []bool{false, true} {
		a, p := testApp(t)
		h := &config.Host{ID: "h", Addr: "win", Protocol: config.ProtocolRDP, NoRememberPassword: true}
		a.hosts.Add(h)
		p.answer = accept
		p.rdpErr = &RDPCertificate{SHA256: "sample fingerprint"}
		a.openRDP(h)
		p.until(t, "certificate prompt", func() bool { return a.rdpPrompts.idle() && len(p.posts) == 0 })
		qs := p.questions()
		if len(qs) != 1 || qs[0].Detail != "sample fingerprint" || !qs[0].Explicit || qs[0].Message != locales.RdpCertificate("win:3389") {
			t.Fatalf("unexpected confirmation %+v", qs)
		}
		if accept {
			if !slices.Equal(p.rdpApproved, []string{"", "sample fingerprint"}) || h.LastConnectedAt.IsZero() {
				t.Error("approved fingerprint not passed to the client")
			}
		} else if len(p.rdpLaunched) != 1 || !h.LastConnectedAt.IsZero() {
			t.Error("rejected certificate retried or marked connected")
		}
	}
}

func TestRDPLateCertificateFailure(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "h", Addr: "win", Protocol: config.ProtocolRDP, NoRememberPassword: true}
	a.hosts.Add(h)
	a.openRDP(h)
	first := p.rdpReport
	if h.LastConnectedAt.IsZero() {
		t.Fatal("launch not recorded")
	}
	first(errors.New("certificate changed"))
	if !h.LastConnectedAt.IsZero() {
		t.Fatal("failed launch still listed as recent")
	}
	a.openRDP(h)
	older := p.rdpReport
	a.openRDP(h)
	newest := h.LastConnectedAt
	older(errors.New("old failure"))
	if !h.LastConnectedAt.Equal(newest) {
		t.Fatal("newer launch was rolled back")
	}
	p.rdpReport(errors.New("new failure"))
	if !h.LastConnectedAt.IsZero() {
		t.Fatal("the newer failure restored a failed launch")
	}
	a.openRDP(h)
	success := h.LastConnectedAt
	p.rdpReport(nil)
	if len(a.rdpPending) != 0 || !h.LastConnectedAt.Equal(success) {
		t.Fatal("completed session left pending records or moved the launch time")
	}
}

func TestRDPCertificateClosedWindow(t *testing.T) {
	a, p := testApp(t)
	gate := make(chan struct{})
	a.plat = blockingConfirm{p, gate}
	p.answer = true
	p.rdpErr = &RDPCertificate{SHA256: "sample"}
	w := newMainWin()
	w.kind = "other"
	a.wins = append(a.wins, w)
	h := &config.Host{ID: "h", Addr: "win", Protocol: config.ProtocolRDP, NoRememberPassword: true}
	a.hosts.Add(h)
	a.in(w, func() { a.openRDP(h) })
	a.openRDP(h)
	a.wins = a.wins[:1]
	close(gate)
	p.until(t, "both dialogs", func() bool { return a.rdpPrompts.idle() && len(p.posts) == 0 })
	if len(p.questions()) != 2 || p.questions()[0].Parent != w.kind || len(p.rdpLaunched) != 3 {
		t.Fatal("a closed parent retried or prevented the next confirmation")
	}
}

func TestRDPEditorRejectsControlCharacters(t *testing.T) {
	ed := connEditor{addr: "a\nb", user: "c\rd", port: "3389", protocol: config.ProtocolRDP}
	errs := ed.problems()
	if errs[fieldAddr] == "" || errs[fieldUser] == "" {
		t.Fatal("no field error")
	}
}

func TestRDPEditorProtocolRoundTrip(t *testing.T) {
	for _, pending := range []bool{false, true} {
		a, p := testApp(t)
		h := &config.Host{ID: "host", Addr: "server", User: "alice", Auth: config.AuthPassword,
			Proxy: &config.ProxyConfig{Kind: config.ProxyHTTP, Addr: "proxy", Port: 3128, User: "alice"}}
		a.hosts.Add(h)
		login, proxy := loginSecretKey(h), hostSecretKey(h.ID, secretProxyPassword)
		p.put(login, "ssh-only")
		p.put(proxy, "proxy-only")
		if pending {
			p.gate = make(chan struct{})
		}
		a.editConnection(h)
		if !pending {
			p.until(t, "saved SSH secrets", storeSettled(a, p))
		}
		setEditorProtocol(a.editor, config.ProtocolRDP)
		if pending {
			close(p.gate)
			p.until(t, "saved SSH secrets", storeSettled(a, p))
		}
		if a.editor.password != "" {
			t.Fatal("SSH credentials appeared on the RDP page")
		}
		a.editor.password = "rdp-only"
		setEditorProtocol(a.editor, config.ProtocolSSH)
		a.saveEditor()
		p.until(t, "editor saved", storeSettled(a, p))
		if got := p.secrets(); got[login] != "ssh-only" || got[proxy] != "proxy-only" || len(got) != 2 {
			t.Errorf("switching back before OK lost SSH credentials, pending=%v", pending)
		}
	}
}

func TestRDPSyncChangedTarget(t *testing.T) {
	for _, share := range []bool{false, true} {
		remote := &memRemote{}
		one, two := newDevice(t, remote), newDevice(t, remote)
		one.a.settings.Sync.Passwords, two.a.settings.Sync.Passwords = share, share
		one.use(t)
		h := one.addHost("host", "desktop")
		h.Protocol, h.User = config.ProtocolRDP, "admin"
		key := loginSecretKey(h)
		one.p.put(key, "original")
		one.sync(t)
		two.sync(t)
		two.p.until(t, "first sync", storeSettled(two.a, two.p))
		two.a.passwords[h.ID] = "original"
		two.p.put(key, "original")

		one.use(t)
		h.Addr = "another.example"
		one.p.put(key, "replacement")
		one.sync(t)
		two.sync(t)
		two.p.until(t, "target change", storeSettled(two.a, two.p))
		got := two.a.hosts.Host(h.ID)
		two.a.openRDP(got)
		two.p.until(t, "RDP launch", func() bool { return len(two.p.rdpPasswords) > 0 })
		want := ""
		if share {
			want = "replacement"
		}
		if got.Addr != h.Addr || two.p.rdpPasswords[0] != want || two.p.secrets()[key] != want {
			t.Errorf("wrong credentials after a synced address change, password sync=%v", share)
		}
	}
}

func TestRDPCredentialsAfterProtocolChange(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "host", Addr: "win", User: "user", Auth: config.AuthPassword}
	a.hosts.Add(h)
	ssh := loginSecretKey(h)
	p.put(ssh, "ssh-only")
	a.editConnection(h)
	p.until(t, "SSH password", storeSettled(a, p))
	setEditorProtocol(a.editor, config.ProtocolRDP)
	if a.editor.password != "" || p.secrets()[ssh] != "ssh-only" || a.passwords[h.ID] != "ssh-only" {
		t.Fatal("switching exposed a stored password or changed it before OK")
	}
	a.editor.password = "rdp-only"
	a.saveEditor()
	p.until(t, "RDP password", storeSettled(a, p))
	rdp := loginSecretKey(h)
	if ssh == rdp || len(p.secrets()) != 1 || p.secrets()[rdp] != "rdp-only" {
		t.Fatal("RDP and SSH did not have isolated credentials")
	}
	a.editConnection(h)
	setEditorProtocol(a.editor, config.ProtocolSSH)
	a.saveEditor()
	p.until(t, "switch back to SSH", storeSettled(a, p))
	if len(p.secrets()) != 0 || len(a.passwords) != 0 || h.IsRDP() {
		t.Error("RDP password retained after returning to SSH")
	}
}

func TestRDPPendingReadCannotLaunchSSHHost(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "h", Addr: "win", User: "user", Auth: config.AuthPassword, Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	p.gate = make(chan struct{})
	p.put(loginSecretKey(h), "rdp-only")
	a.openRDP(h)
	a.editConnection(h)
	setEditorProtocol(a.editor, config.ProtocolSSH)
	a.editor.password = "ssh-only"
	a.saveEditor()
	close(p.gate)
	p.until(t, "old password read", storeSettled(a, p))
	if len(p.rdpLaunched) != 0 || a.passwords[h.ID] != "ssh-only" {
		t.Error("obsolete RDP launch used the new SSH host or replaced its password")
	}
}

func TestRDPSyncProtocolIsolation(t *testing.T) {
	remote := &memRemote{}
	one, two := newDevice(t, remote), newDevice(t, remote)
	one.a.settings.Sync.Passwords, two.a.settings.Sync.Passwords = true, true
	one.use(t)
	h := one.addHost("host", "win")
	ssh := loginSecretKey(h)
	one.p.put(ssh, "ssh-only")
	one.sync(t)
	two.sync(t)
	two.p.until(t, "first sync", storeSettled(two.a, two.p))
	if two.a.passwords[h.ID] != "ssh-only" {
		t.Fatal("SSH password not synced")
	}
	one.use(t)
	one.a.editConnection(h)
	setEditorProtocol(one.a.editor, config.ProtocolRDP)
	one.a.editor.password = "rdp-only"
	one.a.saveEditor()
	one.p.until(t, "new password", storeSettled(one.a, one.p))
	one.sync(t)
	two.sync(t)
	two.p.until(t, "changed protocol", storeSettled(two.a, two.p))
	if !two.a.hosts.Host(h.ID).IsRDP() || two.a.passwords[h.ID] != "rdp-only" || two.p.secrets()[ssh] != "" {
		t.Fatal("sync did not replace the SSH credentials")
	}
	two.a.rememberSynced(ssh, "rdp-only", true, "old-ssh", true)
	two.a.rememberSynced(hostSecretKey(h.ID, secretProxyPassword), "", false, "proxy", true)
	if two.a.passwords[h.ID] != "rdp-only" || two.a.passwords[proxySecretKey(h.ID)] != "" {
		t.Fatal("late sync restored SSH secrets")
	}
}

func TestRDPLegacyPasswordAfterSync(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "host", Addr: "win", Auth: config.AuthPassword}
	a.hosts.Add(h)
	ssh := a.localPayload()
	sharedKey := loginSecretKey(h)
	h.Protocol = config.ProtocolRDP
	p.put(sharedKey, "legacy-rdp")
	a.applyPayload(ssh, false)
	p.until(t, "updated SSH host", storeSettled(a, p))
	if h.IsRDP() || p.secrets()[sharedKey] != "" {
		t.Fatal("sync left a legacy RDP password accessible to SSH")
	}
}

func TestRDPTargetChangedDuringRead(t *testing.T) {
	a, p := testApp(t)
	h := &config.Host{ID: "h", Addr: "win", User: "admin", Protocol: config.ProtocolRDP}
	a.hosts.Add(h)
	p.gate = make(chan struct{})
	p.put(loginSecretKey(h), "old-target-only")
	a.openRDP(h)
	h.Addr = "other"
	close(p.gate)
	p.until(t, "old target read", storeSettled(a, p))
	if len(p.rdpLaunched) != 0 {
		t.Fatal("launched the changed target without a new request")
	}
	a.openRDP(h)
	if !slices.Equal(p.rdpPasswords, []string{""}) {
		t.Fatal("next launch offered the old password to the new target")
	}
}
