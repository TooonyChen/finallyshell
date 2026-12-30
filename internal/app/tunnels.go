package app

import (
	"errors"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// tunnelState is a session's tunnels, as the "Tunnels" tab shows them:
// those of its host when it last connected.
type tunnelState struct {
	runs  []*tunnelRun
	table ui.ListState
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
	connected := s.status == statusConnected && s.client != nil
	ui.Column().Key(s.ID).Style(style.Grow(1)).Children(func() {
		ui.Row().Style(style.Padding(4, 8), style.Gap(8), style.Align(style.Center), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case !connected:
				widgets.Muted(locales.TunnelsOffline()).Style(style.Grow(1))
			case len(ts.runs) == 0:
				widgets.Muted(locales.TunnelsNone()).Style(style.Grow(1))
			default:
				ui.Spacer()
			}
			ui.Button(locales.TunnelsConfigure()).OnClick(func() {
				a.editTunnels(s.Host)
			})
		})
		runs := ts.runs
		ts.table.Key = func(i int) any { return runs[i] }
		ts.table.Label = func(i int) string { return tunnelKindLabel(runs[i].spec.Kind) + " " + runs[i].spec.ListenAddr() }
		// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
		ui.Table(&ts.table, tunnelStatusColumns(), len(runs), func(row, col int) {
			a.tunnelCell(s, runs[row], col, connected)
		}).Style(style.Grow(1))
	})
}

func (a *App) tunnelCell(s *Session, run *tunnelRun, col int, connected bool) {
	t := &run.spec
	switch col {
	case 0:
		ui.Text(tunnelKindLabel(t.Kind)).Style(style.SingleLine(true))
	case 1:
		addr := t.ListenAddr()
		if run.fwd != nil {
			addr = run.fwd.Addr().String()
		}
		ui.Text(addr).Style(style.SingleLine(true))
	case 2:
		ui.Text(tunnelTarget(t)).Style(style.SingleLine(true))
	case 3:
		ui.Column().Style(style.Gap(2), style.MinWidth(0)).Children(func() {
			color, text := style.Palette.TextMuted, locales.TunnelStopped()
			switch {
			case run.starting:
				color, text = style.Palette.Warning, locales.TunnelStarting()
			case run.fwd != nil:
				color, text = style.Palette.Success, locales.TunnelListening()
			case run.err != nil:
				color, text = style.Palette.Danger, describeTunnelError(run.err)
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				widgets.StatusDot(color)
				st := ui.Text(text).Style(style.MaxLines(2), style.Shrink(1), style.MinWidth(0)).Tooltip(text)
				if run.err != nil && !run.starting {
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					st.TextColor(style.Palette.Danger)
				}
			})
			if run.fwd != nil {
				if err := run.fwd.DialErr(); err != nil {
					msg := locales.TunnelDialFailed(err.Error())
					widgets.Muted(msg).Style(style.FontSize(11.5), style.SingleLine(true)).Tooltip(msg)
				}
			}
		})
	case 4:
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if run.fwd != nil {
			st := run.fwd.Stats()
			ui.Text(locales.TunnelConnectionsCount(int(st.Active), int(st.Total))).Style(style.SingleLine(true))
		}
	case 5:
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if run.fwd != nil {
			st := run.fwd.Stats()
			ui.Text(locales.TunnelTraffic(formatSize(st.Up), formatSize(st.Down))).Style(style.SingleLine(true))
		}
	case 6:
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if run.fwd != nil || run.starting {
			ui.Button(locales.TunnelStop()).OnClick(func() {
				run.stop()
			})
		} else if ui.Button(locales.TunnelStart()).Disabled(!connected).Clicked() && connected {
			a.startTunnel(s, run)
		}
	}
}

// editTunnels opens the connection editor on h's Tunnels page, or
// brings the open editor to the front as it is.
func (a *App) editTunnels(h *config.Host) {
	opening := !a.windowOpen(WindowEditor)
	a.editConnection(h)
	if opening && a.editor != nil {
		a.editor.nav.Page = editorTunnels
	}
}
