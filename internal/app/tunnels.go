package app

import (
	"errors"
	"slices"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tunnelState is a session's tunnels, as the "Tunnels" tab shows them:
// those of its host when it last connected.
type tunnelState struct {
	runs  []*tunnelRun
	place listPlace
}

// tunnelRun is one of a session's tunnels. The tunnel itself counts its
// connections and bytes, which the view reads as it draws.
type tunnelRun struct {
	spec     config.Tunnel
	fwd      *sshx.Tunnel // while it listens
	starting bool
	err      error // why it did not start, or stopped by itself
	// gen counts the starts and stops, so that a start that ends after
	// a stop, or another start, is undone.
	gen int
}

// startTunnels starts the enabled tunnels of tunnels on s's connection,
// which has just opened; the others are listed, stopped.
func (a *App) startTunnels(s *Session, tunnels []config.Tunnel) {
	s.stopTunnels()
	s.tunnels.runs = nil
	for _, t := range tunnels {
		run := &tunnelRun{spec: t}
		s.tunnels.runs = append(s.tunnels.runs, run)
		if t.Enabled() {
			a.startTunnel(s, run)
		}
	}
}

// startTunnel starts run on s's connection, on a goroutine: asking the
// server to listen takes a round trip.
func (a *App) startTunnel(s *Session, run *tunnelRun) {
	client := s.client
	if client == nil || run.fwd != nil {
		return
	}
	run.gen++
	gen, spec := run.gen, run.spec
	run.starting, run.err = true, nil
	// The tunnel tells of changes to its stats, and of stopping, from its
	// goroutines: posted, the windows draw them.
	notify := func() { a.post(run.refresh) }
	go func() {
		fwd, err := sshx.StartTunnel(client, spec, notify)
		a.post(func() {
			if run.gen != gen || s.client != client { // stopped meanwhile
				if fwd != nil {
					fwd.Stop()
				}
				return
			}
			run.starting, run.fwd, run.err = false, fwd, err
		})
	}()
}

// stop stops run, keeping it in the list.
func (run *tunnelRun) stop() {
	run.gen++
	run.starting, run.err = false, nil
	if run.fwd != nil {
		run.fwd.Stop()
		run.fwd = nil
	}
}

// refresh notes that run's tunnel stopped by itself, as when the server
// is gone.
func (run *tunnelRun) refresh() {
	if run.fwd == nil {
		return
	}
	select {
	case <-run.fwd.Done():
		run.err = run.fwd.Err()
		run.fwd = nil
	default:
	}
}

// stopTunnels stops s's tunnels, as it disconnects.
func (s *Session) stopTunnels() {
	for _, run := range s.tunnels.runs {
		run.stop()
	}
}

// listening is how many of s's tunnels listen.
func (s *Session) listening() int {
	n := 0
	for _, run := range s.tunnels.runs {
		if run.fwd != nil {
			n++
		}
	}
	return n
}

// describeTunnelError says why a tunnel is not listening, in the
// language shown.
func describeTunnelError(err error) string {
	var te *sshx.TunnelError
	switch {
	case errors.Is(err, sshx.ErrUnknownTunnel):
		return locales.ErrTunnelUnknown()
	case errors.Is(err, sshx.ErrConnectionClosed):
		return locales.ErrTunnelLost()
	case errors.As(err, &te):
		switch {
		case te.InUse:
			return locales.ErrTunnelInUse(te.Addr)
		case errors.Is(te.Err, sshx.ErrRemoteListenHost):
			return locales.ErrTunnelRemoteHostName(te.Addr)
		case te.Remote && strings.Contains(te.Err.Error(), "denied"):
			return locales.ErrTunnelRemoteDenied(te.Addr)
		}
		return locales.ErrTunnelListen(te.Addr, te.Err.Error())
	}
	return locales.ErrTunnelStopped(err.Error())
}

func tunnelStatusColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "type", Title: locales.ColTunnelType(), Width: 100},
		{ID: "listen", Title: locales.ColTunnelListen(), Width: 150},
		{ID: "target", Title: locales.ColTunnelTarget(), Width: 150},
		{ID: "status", Title: locales.ColTunnelStatus(), MinWidth: 180},
		{ID: "connections", Title: locales.ColTunnelConnections(), Width: 120},
		{ID: "traffic", Title: locales.ColTunnelTraffic(), Width: 150},
		{ID: "action", Title: "", Width: 80, Align: style.Center, Fixed: true},
	}
}

// tunnelPanel is the "Tunnels" tab: the active session's tunnels, their
// state and what they carried, with a button to start or stop each.
func (a *App) tunnelPanel() {
	s := a.connSession()
	if s == nil || s.isNewTab() {
		return
	}
	if s.isLocal() {
		localUnavailable()
		return
	}
	ts := &s.tunnels
	connected := func() bool { return s.status == statusConnected && s.client != nil }
	ui.Column().Style(style.Grow(1)).Children(func() {
		ui.Row().Style(style.Padding(4, 8), style.Gap(8), style.Align(style.Center), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			widgets.Muted(a.live(func() string {
				switch {
				case !connected():
					return locales.TunnelsOffline()
				case len(ts.runs) == 0:
					return locales.TunnelsNone()
				}
				return ""
			})).Style(style.Grow(1))
			ui.Button(locales.TunnelsConfigure()).OnClick(a.on(func() { a.editTunnels(s.Host) }))
		})
		t := ui.Table(a.live(func() []*tunnelRun { return slices.Clone(ts.runs) }), func(run *tunnelRun) *tunnelRun { return run }, tunnelStatusColumns(), func(run *tunnelRun, col int) {
			a.tunnelCell(s, run, col, connected)
		}).RowHeight(0).RowLabel(func(run *tunnelRun) string { return tunnelKindLabel(run.spec.Kind) + " " + run.spec.ListenAddr() }).
			Style(style.Grow(1))
		keepTable(&ts.place, t)
	})
}

func (a *App) tunnelCell(s *Session, run *tunnelRun, col int, connected func() bool) {
	t := &run.spec
	// stat is what of returns of the tunnel's stats, "" while it does not
	// listen.
	stat := func(of func(st sshx.TunnelStats) string) func() string {
		return a.live(func() string {
			if run.fwd == nil {
				return ""
			}
			return of(run.fwd.Stats())
		})
	}
	switch col {
	case 0:
		ui.Text(tunnelKindLabel(t.Kind)).Style(style.SingleLine(true))
	case 1:
		ui.Text(a.live(func() string {
			if run.fwd != nil {
				return run.fwd.Addr().String()
			}
			return t.ListenAddr()
		})).Style(style.SingleLine(true))
	case 2:
		ui.Text(tunnelTarget(t)).Style(style.SingleLine(true))
	case 3:
		type status struct {
			color  style.Color
			text   string
			failed bool
		}
		st := a.live(func() status {
			switch {
			case run.starting:
				return status{style.Palette.Warning, locales.TunnelStarting(), false}
			case run.fwd != nil:
				return status{style.Palette.Success, locales.TunnelListening(), false}
			case run.err != nil:
				return status{style.Palette.Danger, describeTunnelError(run.err), true}
			}
			return status{style.Palette.TextMuted, locales.TunnelStopped(), false}
		})
		ui.Column().Style(style.Gap(2), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				widgets.StatusDot(func() style.Color { return st().color })
				text := func() string { return st().text }
				ui.Text(text).Style(style.MaxLines(2), style.Shrink(1), style.MinWidth(0), style.TextColor(func() style.Color {
					if st().failed {
						return style.Palette.Danger
					}
					return style.Color{}
				})).Tooltip(text)
			})
			failed := stat(func(sshx.TunnelStats) string {
				if err := run.fwd.DialErr(); err != nil {
					return locales.TunnelDialFailed(err.Error())
				}
				return ""
			})
			ui.Show(func() bool { return failed() != "" }, func() {
				widgets.Muted(failed).Style(style.FontSize(11.5), style.SingleLine(true)).Tooltip(failed)
			})
		})
	case 4:
		ui.Text(stat(func(st sshx.TunnelStats) string { return locales.TunnelConnectionsCount(int(st.Active), int(st.Total)) })).Style(style.SingleLine(true))
	case 5:
		ui.Text(stat(func(st sshx.TunnelStats) string { return locales.TunnelTraffic(formatSize(st.Up), formatSize(st.Down)) })).Style(style.SingleLine(true))
	case 6:
		ui.Show(a.live(func() bool { return run.fwd != nil || run.starting }), func() {
			ui.Button(locales.TunnelStop()).OnClick(a.on(run.stop))
		}, func() {
			ui.Button(locales.TunnelStart()).Disabled(a.live(func() bool { return !connected() })).OnClick(a.on(func() { a.startTunnel(s, run) }))
		})
	}
}

// editTunnels opens the connection editor on h's Tunnels page, or
// brings the open editor to the front as it is.
func (a *App) editTunnels(h *config.Host) {
	opening := !a.windowOpen(WindowEditor)
	a.editConnection(h)
	if opening && a.editor != nil {
		a.editor.nav.Page.Set(editorTunnels)
	}
}
