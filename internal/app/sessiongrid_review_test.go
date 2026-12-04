package app

import (
	"testing"

	"finallyshell/internal/config"
	"finallyshell/locales"
)

func TestPasswordRequestDoesNotReviveClosedNewTab(t *testing.T) {
	for _, phase := range []string{"store", "queued", "active"} {
		t.Run(phase, func(t *testing.T) {
			a, p, tt := dragApp(t, true, "web", "db")
			a.setGridLayout(1, 2)
			host := &config.Host{ID: config.NewHostID(), Name: "ordinary", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true}
			a.hosts.Add(host)
			if phase != "store" {
				a.secrets.state = storeDown
			}
			if phase == "queued" {
				blocker := &config.Host{ID: config.NewHostID(), Name: "grid", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true}
				a.hosts.Add(blocker)
				a.openGridHost(1, blocker)
			}
			var gate chan struct{}
			released := false
			if phase == "store" {
				gate = make(chan struct{})
				p.gate = gate
				p.put(loginSecretKey(host), "stored")
				t.Cleanup(func() {
					if !released {
						close(gate)
					}
				})
			}
			a.NewTab()
			tab := a.current()
			a.openSession(host)
			if phase == "store" {
				p.until(t, "the blocked credential read", func() bool { return p.atGate() > 0 })
			}
			a.closeSession(tab)
			if phase == "store" {
				close(gate)
				released = true
				p.until(t, "the returned secret", func() bool { return !a.unread(loginNeed(host, host)) })
			} else if phase == "queued" {
				a.pwText = "grid-password"
				a.passwordEntered()
				tt.Frame()
			}
			if a.pwOpen {
				t.Error("closing the destination left or resumed its password prompt")
				a.pwText = "ordinary-password"
				a.passwordEntered()
			}
			for _, s := range a.sessions {
				if s.Host == host {
					t.Fatal("credentials opened a connection after its destination tab closed")
				}
			}
		})
	}
}

func TestGridFocusModeLeftShortcutFromConnections(t *testing.T) {
	a, _, tt, _, _ := panelApp(t)
	a.setLeftPage(leftConnections)
	a.setGridLayout(1, 2)
	a.grid.concentrated = true
	tt.Frame()
	press(tt, a, scLeftPanel)
	if a.grid.concentrated || a.left.page != leftSessions {
		t.Fatalf("shortcut left the panel hidden: concentrated=%v, page=%d", a.grid.concentrated, a.left.page)
	}
	if !tt.HasText(locales.SessionsTitle(a.sessionCount())) {
		t.Fatal("the selected sessions panel is still hidden")
	}
}
