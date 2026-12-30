package app

import (
	"fmt"
	"slices"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/monitor"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// monitorPanel shows the active session's server, as FinalShell's left
// column does: the skeleton for a new tab. Its context menu chooses the
// parts that show (monitorparts.go). A local terminal has no server: a
// line says what it is.
func (a *App) monitorPanel() {
	ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).ContextMenu(a.monitorMenu).Children(func() {
		ui.DynamicOn(a.live(func() *Session {
			s := a.connSession()
			if s != nil && s.isNewTab() {
				return nil
			}
			return s
		}), func(s *Session) {
			if s.isLocal() {
				localMonitor()
				return
			}
			a.serverView(s)
		})
	})
}

// serverView is a server as the side panel shows it: its IP, the System
// info button, and its stats, without the parts the user hid. Without a
// session, or before the first stats, it is the skeleton FinalShell
// shows: dashes and empty bars.
func (a *App) serverView(s *Session) {
	c := ui.Current()
	ui.Column().Style(style.Width(style.Fill), style.Padding(10, 10, 8, 10), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(6)).Children(func() {
			ip := func() string {
				if s == nil {
					return "-"
				}
				if s.ip == "" {
					return s.Host.Addr
				}
				return s.ip
			}
			ui.Text(a.live(func() string { return "IP " + ip() })).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			if s != nil {
				ui.Text(locales.Copy()).Style(style.TextColor(style.Palette.Accent), style.Cursor(style.CursorPointer)).
					OnClick(func() { c.WriteClipboard(ip()) })
			}
		})
		a.sysInfoButton(s)
		note := a.live(func() string {
			switch {
			case s == nil:
			case s.status != statusConnected:
				return s.statusText()
			case !execAllowed(s.Host):
				return locales.MonitorOff()
			case !s.stats.OK:
				return locales.ReadingServerInfo()
			}
			return ""
		})
		ui.Show(func() bool { return note() != "" }, func() { widgets.Muted(note) })
		a.serverStats(s)
	})
}

// serverStats shows the stats of s, or the skeleton without any, without
// the parts the user hid, or the hint to the panel's menu when every part
// is hidden. A click on the process list opens the process manager.
func (a *App) serverStats(s *Session) {
	type shown struct {
		ready  bool
		hidden config.Names
	}
	ui.DynamicOn(a.live(func() shown {
		ready := s != nil && s.status == statusConnected && execAllowed(s.Host) && s.stats.OK
		return shown{ready, a.monitorHidden().Names}
	}), func(at shown) {
		hidden := a.monitorHidden()
		if hidden.none() {
			monitorHint()
			return
		}
		// The skeleton shows zeros.
		st, openProcs := &monitor.Stats{}, (func())(nil)
		if at.ready {
			st, openProcs = &s.stats, a.openProcesses
		}
		if hidden.shows(partUptime) {
			if at.ready {
				ui.Text(a.live(func() string { return locales.UptimeDays(int(st.Uptime.Hours() / 24)) }))
				ui.Text(a.live(func() string {
					return locales.LoadAverage(fmt.Sprintf("%.2f, %.2f, %.2f", st.Load[0], st.Load[1], st.Load[2]))
				}))
			} else {
				ui.Text(locales.UptimeUnknown())
				ui.Text(func() string { return locales.LoadAverage("-") })
			}
		}
		if hidden.shows(partCPU) {
			// The skeleton's bars say 0% alone.
			text := func(fn func() string) func() string {
				if !at.ready {
					return func() string { return "0%" }
				}
				return a.live(fn)
			}
			widgets.UsageBar(locales.Cpu(), a.live(func() float64 { return st.CPU / 100 }), text(func() string { return fmt.Sprintf("%.0f%%", st.CPU) }), colors.cpu)
			widgets.UsageBar(locales.Memory(), a.live(func() float64 { return ratio(st.MemUsed, st.MemTotal) }), text(func() string { return usage(st.MemUsed, st.MemTotal) }), colors.mem)
			widgets.UsageBar(locales.Swap(), a.live(func() float64 { return ratio(st.SwapUsed, st.SwapTotal) }), text(func() string { return usage(st.SwapUsed, st.SwapTotal) }), colors.swap)
		}
		if hidden.shows(partProcesses) {
			a.procTable(func() []monitor.Proc { return st.Procs }, openProcs)
		}
		if hidden.shows(partNetwork) {
			if at.ready {
				a.netGraph(st, s)
			} else {
				a.netRow(func() monitor.NetView { return monitor.NetView{} }, func() { widgets.Muted("") })
				widgets.Sparkline(monitor.HistoryLen, func() [][]float64 { return nil }, nil, formatBytes)
			}
		}
		if hidden.shows(partLatency) {
			latencyRow(a.live(func() string {
				if !at.ready {
					return "-"
				}
				return formatLatency(st.Latency)
			}))
			widgets.Sparkline(monitor.HistoryLen, a.live(func() [][]float64 {
				if !at.ready {
					return nil
				}
				return [][]float64{st.LatHist}
			}), []style.Color{latencyChart}, formatMillis)
		}
		if hidden.shows(partDisks) {
			a.diskTable(func() []monitor.Disk { return st.Disks })
		}
	})
}

func formatMillis(v float64) string { return fmt.Sprintf("%.0f", v) }

// netRow is the speeds of v above the network graph and, at the right,
// what label makes.
func (a *App) netRow(v func() monitor.NetView, label func()) {
	ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0)).Children(func() {
		ui.Text(a.live(func() string { return "↑" + formatBytes(v().TxRate) })).Style(style.TextColor(colors.tx), style.NoShrink(true))
		ui.Text(a.live(func() string { return "↓" + formatBytes(v().RxRate) })).Style(style.TextColor(colors.rx), style.NoShrink(true))
		ui.Spacer()
		label()
	})
}

func latencyRow(latency func() string) {
	ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0)).Children(func() {
		ui.Text(latency).Style(style.TextColor(style.Palette.Accent))
		ui.Spacer()
		widgets.Muted(locales.Latency())
	})
}

func ratio(a, b uint64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

func usage(used, total uint64) string {
	return fmt.Sprintf("%.0f%%  %s/%s", 100*ratio(used, total), formatBytes(float64(used)), formatBytes(float64(total)))
}

// procTable is the processes using the most memory; a click opens the
// process manager with open, when it is not nil.
func (a *App) procTable(procs func() []monitor.Proc, open func()) {
	headText := colors.procHeadText
	table := ui.Column().Style(style.BorderWidth(1), style.BorderColor(colors.frame), style.Background(colors.procTable))
	if open != nil {
		table.Style(style.Cursor(style.CursorPointer)).Tooltip(locales.OpenProcesses()).Role(ui.RoleButton).Label(locales.OpenProcesses()).
			OnClick(a.on(open))
	}
	table.Children(func() {
		ui.Row().Style(style.Background(colors.procHead), style.Padding(0, 6, 0, 6), style.Height(20)).Children(func() {
			ui.Text(locales.Memory()).Style(style.Width(54), style.TextColor(headText), style.FontSize(12))
			ui.Text(locales.Cpu()).Style(style.Width(40), style.TextColor(headText), style.FontSize(12))
			ui.Text(locales.Command()).Style(style.TextColor(headText), style.FontSize(12))
		})
		a.rows(func() int { return len(procs()) }, func(i int) {
			cell := func(fn func(p monitor.Proc) string) func() string {
				return a.live(func() string { return fn(at(procs(), i)) })
			}
			ui.Row().Style(style.Padding(0, 6, 0, 6), style.Height(19)).Children(func() {
				ui.Text(cell(func(p monitor.Proc) string { return formatBytes(float64(p.RSS)) })).Style(style.Width(54), style.FontSize(12))
				ui.Text(cell(func(p monitor.Proc) string { return fmt.Sprintf("%.1f", p.CPU) })).Style(style.Width(40), style.FontSize(12))
				ui.Text(cell(func(p monitor.Proc) string { return p.Name })).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			})
		})
	})
}

func (a *App) diskTable(disks func() []monitor.Disk) {
	ui.Column().Style(style.Margin(6, 0, 0, 0), style.BorderWidth(1), style.BorderColor(colors.frame), style.Background(colors.diskTable)).Children(func() {
		ui.Row().Style(style.Padding(0, 6, 0, 6), style.Height(20), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(locales.DiskPath()).Style(style.Grow(1), style.FontSize(12))
			ui.Text(locales.DiskFreeSize()).Style(style.FontSize(12))
		})
		a.rows(func() int { return len(disks()) }, func(i int) {
			disk := func() monitor.Disk { return at(disks(), i) }
			ui.Row().Style(style.Padding(0, 6, 0, 6), style.Height(19), style.Gap(6)).Children(func() {
				ui.Text(a.live(func() string { return disk().Mount })).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				ui.Text(a.live(func() string {
					d := disk()
					return formatBytes(float64(d.Avail)) + "/" + formatBytes(float64(d.Size))
				})).Style(style.FontSize(12))
			})
		})
	})
}

// sessionPanel is the list of open sessions: the vertical tabs, or the
// saved connections on the other page of the panel (conntree.go).
func (a *App) sessionPanel() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.BorderColor(colors.frame), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		a.leftPanelHeader()
		ui.Show(a.live(func() bool { return a.left.page == leftConnections }), a.connectionPage, a.sessionList)
	})
}

// sessionList is the list of the open sessions, new tabs and panel rows,
// and the hint without any.
func (a *App) sessionList() {
	// The row selected is a.active's: closeSession and moveSessions keep
	// it on the right row. A panel row is never it (leavePanelRow).
	chosen := a.bind(a.current, func(s *Session) {
		if i := slices.Index(a.sessions, s); i >= 0 {
			from := a.active
			a.active = i
			a.leavePanelRow(from) // the keys move over a panel row
		}
	})
	drop := newListDrop(a)
	a.listDrop = drop
	a.sessList = ui.List(a.live(func() []*Session { return slices.Clone(a.sessions) }), func(s *Session) *Session { return s }, func(s *Session, r ui.ListRow) {
		// A new tab becomes a session's in its row.
		ui.DynamicOn(a.live(func() bool { return s.isNewTab() }), func(bool) { a.sessionRow(s, r, drop) })
	}).Select(chosen).
		// Keep the current session visible while typing elsewhere.
		KeepAccent().
		RowLabel(listLabel).
		// A row has its own menu, so a right click on one never shows this
		// one, of the list's blank area.
		Style(style.Grow(1), style.Padding(0, 4, 4, 4))
	a.sessList.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.CloseAllSessions()).Danger().Disabled(len(a.sessions) == 0).OnClick(a.on(a.requestCloseAllSessions))
		m.Separator()
		a.layoutMenuItem(m)
	}).OnShortcut(0, ui.KeyF2, a.on(a.renameKey))
	a.sessList.Children(func() {
		ui.Show(a.live(func() bool { return len(a.sessions) == 0 }), func() {
			widgets.Muted(locales.NoSessions()).Style(style.Padding(8, 10))
		})
	})
	drop.onto(a.sessList.Element)
	list := a.sessList
	keepList(&a.sessPlace, list)
	ui.Watch(chosen.Get, func(s, _ *Session) {
		if i := slices.Index(a.sessions, s); i >= 0 {
			list.ScrollTo(i, 0)
		}
	})
	ui.OnCleanup(func() {
		if a.sessList == list {
			a.sessList = nil
		}
	})
}

// sessionCount is the number of sessions of the main window in use, which
// its list's header shows: local terminals included, new tabs and panel
// rows left out.
func (a *App) sessionCount() int {
	n := 0
	for _, s := range a.sessions {
		if !s.isNewTab() {
			n++
		}
	}
	return n
}

// sessionRow is the row of s in the session list, r its place there: a
// session's or a new tab's, which dragging moves (sessiondrag.go), or a
// panel row.
func (a *App) sessionRow(s *Session, r ui.ListRow, drop *listDrop) {
	if s.isPanelTab() {
		drop.place(a.panelRow(s), s)
		return
	}
	hovered := ui.NewSignal(false)
	active := r.Selected
	row := ui.Row().Style(style.Gap(8), style.Padding(5, 4, 5, 8), style.Radius(5)).OnHover(hovered.Set).
		OnClick(a.on(func() { a.chooseRow(s) }))
	drop.place(row, s)
	a.dragRow(row, s, active)
	closing := a.on(func() { a.requestCloseSession(s) })
	name := func() { a.sessionName(s, active) }
	if s.isNewTab() {
		row.ContextMenu(func(m *ui.Menu) {
			m.Item(locales.Close()).Danger().OnClick(closing)
		})
		row.Children(func() {
			// As wide as a status dot, so that the names line up.
			ui.Box().Style(style.Width(8), style.Height(8), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				ui.Icon(icons.Get("app-window")).Style(style.FontSize(13), style.TextColor(func() style.Color { return rowSubColor(active()) }))
			})
			rowLines(func() { rowName(locales.NewTab, active) }, locales.NotConnected, active, hovered, closing)
		})
		return
	}
	row.ContextMenu(func(m *ui.Menu) { a.sessionMenu(m, s, closing) })
	// A second click on a session that ended connects it again; the row
	// takes the press from the list, as it drags its session.
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 &&
			!a.renaming(s) && s.status != statusConnected && s.status != statusConnecting {
			a.reconnect(s)
			a.changed()
		}
	})
	row.Tooltip(a.live(func() string {
		if s.name == "" || a.renaming(s) {
			return ""
		}
		return renamedTooltip(s)
	}))
	row.Children(func() {
		sessionMark(a, s, active)
		sub := a.live(func() string {
			switch {
			case s.status != statusConnected:
				return s.statusText()
			case s.isLocal() && s.programTitle() != "":
				return s.programTitle() // the program's own, as a terminal app's tab
			}
			return s.target()
		})
		rowLines(func() {
			ui.Show(a.live(func() bool { return a.renaming(s) }), func() { a.renameField(s, active) }, name)
		}, sub, active, hovered, closing)
	})
}

// sessionMenu is the context menu of the row of the session s, which
// closing closes.
func (a *App) sessionMenu(m *ui.Menu, s *Session, closing func()) {
	m.Item(locales.Reconnect()).OnClick(a.on(func() { a.reconnect(s) }))
	m.Item(locales.DuplicateSession()).OnClick(a.on(func() {
		// In a tab of its own, though a new tab is selected.
		if s.isLocal() {
			a.openLocal(nil)
		} else {
			a.openSessionIn(nil, s.Host)
		}
	}))
	a.moveWindowMenu(m, s)
	m.Separator()
	m.Item(locales.Disconnect()).Disabled(s.status != statusConnected && s.status != statusConnecting).OnClick(a.on(func() {
		a.transfers.cancelSession(s)
		s.stopConnection(true)
		s.status, s.err = statusClosed, nil
	}))
	m.Separator()
	a.paneMenu(m, s)
	m.Separator()
	a.renameMenu(m, s)
	m.Separator()
	m.Item(locales.Close()).Danger().OnClick(closing)
}

// rowLines is the name line of a session row, which name makes (the field
// of a row being renamed: rename.go), and the line under it, and the
// row's close button, which shows on the selected row and the row
// hovered.
func rowLines(name func(), sub func() string, active func() bool, hovered *ui.Signal[bool], closing func()) {
	ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
		name()
		ui.Text(sub).Style(style.FontSize(11.5), style.SingleLine(true), style.TextColor(func() style.Color { return rowSubColor(active()) }))
	})
	widgets.IconButton("x", locales.CloseSession()).
		Style(style.Width(20), style.Height(20), style.Invisible(func() bool { return !hovered.Get() && !active() })).OnClick(closing)
}

// rowName is the name line of a session row.
func rowName(name func() string, active func() bool) ui.Element {
	return ui.Text(name).Style(style.SingleLine(true), style.FontWeight(func() style.Weight { return rowWeight(active()) }))
}

func rowWeight(active bool) style.Weight {
	if active {
		return style.Bold
	}
	return style.Regular
}

func rowSubColor(active bool) style.Color {
	if active {
		return style.Palette.AccentText.Alpha(0.8)
	}
	return style.Palette.TextMuted
}
