package app

import (
	"fmt"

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
	s := a.connSession()
	if s != nil && s.isNewTab() {
		s = nil
	}
	ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).ContextMenu(a.monitorMenu).Children(func() {
		if s.isLocal() {
			localMonitor()
			return
		}
		a.serverView(s)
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
			ip := "-"
			if s != nil {
				ip = s.ip
				if ip == "" {
					ip = s.Host.Addr
				}
			}
			ui.Text("IP "+ip).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if s != nil {
				cp := ui.Text(locales.Copy()).Style(style.TextColor(style.Palette.Accent), style.Cursor(style.CursorPointer))
				cp.OnClick(func() {
					c.WriteClipboard(ip)
				})
			}
		})
		a.sysInfoButton(s)
		var st *monitor.Stats
		switch {
		case s == nil:
		case s.status != statusConnected:
			widgets.Muted(s.statusText())
		case !execAllowed(s.Host):
			widgets.Muted(locales.MonitorOff())
		case !s.stats.OK:
			widgets.Muted(locales.ReadingServerInfo())
		default:
			st = &s.stats
		}
		serverStats(st, a.monitorHidden(), a.netPicker(s), a.openProcesses)
	})
}

// serverStats shows st, or the skeleton for nil, without the parts in
// hidden, or the hint to the panel's menu when every part is; net is the
// choice of network interfaces, and a click on the process list calls
// openProcs.
func serverStats(st *monitor.Stats, hidden hiddenParts, net netPicker, openProcs func()) {
	if hidden.none() {
		monitorHint()
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if st == nil {
		if hidden.shows(partUptime) {
			ui.Text(locales.UptimeUnknown())
			ui.Text(locales.LoadAverage("-"))
		}
		if hidden.shows(partCPU) {
			widgets.UsageBar(locales.Cpu(), 0, "0%", colors.cpu)
			widgets.UsageBar(locales.Memory(), 0, "0%", colors.mem)
			widgets.UsageBar(locales.Swap(), 0, "0%", colors.swap)
		}
		if hidden.shows(partProcesses) {
			procTable(nil, nil)
		}
		if hidden.shows(partNetwork) {
			netRow(0, 0, "", "", nil)
			widgets.Sparkline(monitor.HistoryLen, nil, nil, formatBytes)
		}
		if hidden.shows(partLatency) {
			latencyRow("-")
			widgets.Sparkline(monitor.HistoryLen, nil, nil, formatMillis)
		}
		if hidden.shows(partDisks) {
			diskTable(nil)
		}
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if hidden.shows(partUptime) {
		ui.Text(locales.UptimeDays(int(st.Uptime.Hours() / 24)))
		ui.Text(locales.LoadAverage(fmt.Sprintf("%.2f, %.2f, %.2f", st.Load[0], st.Load[1], st.Load[2])))
	}
	if hidden.shows(partCPU) {
		widgets.UsageBar(locales.Cpu(), st.CPU/100, fmt.Sprintf("%.0f%%", st.CPU), colors.cpu)
		widgets.UsageBar(locales.Memory(), ratio(st.MemUsed, st.MemTotal), usage(st.MemUsed, st.MemTotal), colors.mem)
		widgets.UsageBar(locales.Swap(), ratio(st.SwapUsed, st.SwapTotal), usage(st.SwapUsed, st.SwapTotal), colors.swap)
	}
	if hidden.shows(partProcesses) {
		procTable(st.Procs, openProcs)
	}
	if hidden.shows(partNetwork) {
		netGraph(st, net)
	}
	if hidden.shows(partLatency) {
		latencyRow(formatLatency(st.Latency))
		widgets.Sparkline(monitor.HistoryLen, [][]float64{st.LatHist}, []style.Color{latencyChart}, formatMillis)
	}
	if hidden.shows(partDisks) {
		diskTable(st.Disks)
	}
}

func formatMillis(v float64) string { return fmt.Sprintf("%.0f", v) }

// netRow is the speeds above the network graph and, at the right, label:
// the button of the interfaces' menu when there is a menu.
func netRow(tx, rx float64, label, tip string, menu func(m *ui.Menu)) {
	ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0)).Children(func() {
		ui.Text("↑"+formatBytes(tx)).Style(style.TextColor(colors.tx), style.NoShrink(true))
		ui.Text("↓"+formatBytes(rx)).Style(style.TextColor(colors.rx), style.NoShrink(true))
		ui.Spacer()
		if menu != nil {
			netLabelButton(label, tip, menu)
		} else {
			widgets.Muted(label)
		}
	})
}

func latencyRow(latency string) {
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
func procTable(procs []monitor.Proc, open func()) {
	headText := colors.procHeadText
	table := ui.Column().Style(style.BorderWidth(1), style.BorderColor(colors.frame), style.Background(colors.procTable))
	if open != nil {
		// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
		table.Cursor(style.CursorPointer).Tooltip(locales.OpenProcesses()).Role(ui.RoleButton).Label(locales.OpenProcesses())
		table.OnClick(func() {
			open()
		})
	}
	table.Children(func() {
		ui.Row().Style(style.Background(colors.procHead), style.Padding(0, 6, 0, 6), style.Height(20)).Children(func() {
			ui.Text(locales.Memory()).Style(style.Width(54), style.TextColor(headText), style.FontSize(12))
			ui.Text(locales.Cpu()).Style(style.Width(40), style.TextColor(headText), style.FontSize(12))
			ui.Text(locales.Command()).Style(style.TextColor(headText), style.FontSize(12))
		})
		for i, p := range procs {
			ui.Row().Key(i).Style(style.Padding(0, 6, 0, 6), style.Height(19)).Children(func() {
				ui.Text(formatBytes(float64(p.RSS))).Style(style.Width(54), style.FontSize(12))
				ui.Textf("%.1f", p.CPU).Style(style.Width(40), style.FontSize(12))
				ui.Text(p.Name).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			})
		}
	})
}

func diskTable(disks []monitor.Disk) {
	ui.Column().Style(style.Margin(6, 0, 0, 0), style.BorderWidth(1), style.BorderColor(colors.frame), style.Background(colors.diskTable)).Children(func() {
		ui.Row().Style(style.Padding(0, 6, 0, 6), style.Height(20), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(locales.DiskPath()).Style(style.Grow(1), style.FontSize(12))
			ui.Text(locales.DiskFreeSize()).Style(style.FontSize(12))
		})
		for i, d := range disks {
			ui.Row().Key(i).Style(style.Padding(0, 6, 0, 6), style.Height(19), style.Gap(6)).Children(func() {
				ui.Text(d.Mount).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				ui.Text(formatBytes(float64(d.Avail)) + "/" + formatBytes(float64(d.Size))).Style(style.FontSize(12))
			})
		}
	})
}

// sessionPanel is the list of open sessions: the vertical tabs, or the
// saved connections on the other page of the panel (conntree.go).
func (a *App) sessionPanel() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.BorderColor(colors.frame), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		a.leftPanelHeader()
		if a.left.page == leftConnections {
			a.connectionPage()
			return
		}
		// No Key: with one, the list follows the chosen session by it, and
		// chooses none once that session is gone, even though a.active
		// already holds the neighbor closeSession picked, which is on the
		// same row. a.active is the app's: closeSession and moveSessions
		// keep it on the right row.
		a.sessList.Selected = &a.active
		// Keep the current session visible while typing elsewhere.
		a.sessList.KeepAccent = true
		a.sessList.Label = func(i int) string { return listLabel(a.sessions[i]) }
		// The rows drag themselves, to reorder and to leave the window
		// (sessiondrag.go), and choose their session as they are clicked.
		a.startListDrop(len(a.sessions))
		chosen := -1
		// A row asks to close its session, which closes once the list is
		// built: closing it in the row would leave the rows after it to
		// build with fewer sessions than the list was given.
		// The same goes for "Close all", in the menu of the list's blank
		// area, with the Layout page of the options below it: a row has
		// its own menu, so a right click on one never shows this one.
		var closing *Session
		closeAll := false
		from := a.active
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		list := ui.List(&a.sessList, len(a.sessions), func(i int) {
			s := a.sessions[i]
			row, closed := a.sessionRow(s, i == a.active)
			switch {
			case closed:
				closing = s
			case !s.isPanelTab() && row.Clicked():
				chosen = i
			}
			a.placeRow(row, i)
		}).Style(style.Grow(1), style.Padding(0, 4, 4, 4)).ContextMenu(func(m *ui.Menu) {
			// TODO(mygo 1.0): this handler changes closeAll, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			m.Item(locales.CloseAllSessions()).Danger().Disabled(len(a.sessions) == 0).OnClick(func() {
				closeAll = true
			})
			m.Separator()
			a.layoutMenuItem(m)
		}).Children(func() {
			if len(a.sessions) == 0 {
				widgets.Muted(locales.NoSessions()).Style(style.Padding(8, 10))
			}
		})
		if chosen >= 0 {
			a.chooseRow(chosen)
		}
		a.takeListDrop(list)
		a.leavePanelRow(from) // the keys move over a panel row
		a.renameKey()
		if later := a.afterList; later != nil {
			a.afterList = nil
			later()
		}
		switch {
		case closeAll:
			a.requestCloseAllSessions()
		case closing != nil:
			a.requestCloseSession(closing)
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

// sessionRow is the tab of s, a session's or a new tab's dragging it
// (dragRow), or a panel row. It reports whether the user closed it.
func (a *App) sessionRow(s *Session, active bool) (row ui.Element, closed bool) {
	if s.isPanelTab() {
		return a.panelRow(s)
	}
	row = ui.Row().Style(style.Gap(8), style.Padding(5, 4, 5, 8), style.Radius(5))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered := row.Hovered()
	a.dragRow(row, s, active)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.isNewTab() {
		row.ContextMenu(func(m *ui.Menu) {
			// TODO(mygo 1.0): this handler changes closed, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			m.Item(locales.Close()).Danger().OnClick(func() {
				closed = true
			})
		})
		row.Children(func() {
			// As wide as a status dot, so that the names line up.
			ui.Box().Style(style.Width(8), style.Height(8), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				// TODO(mygo 1.0): .TextColor(rowSubColor(active)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(icons.Get("app-window")).Style(style.FontSize(13), style.TextColor(rowSubColor(active)))
			})
			closed = rowText(locales.NewTab(), locales.NotConnected(), active, hovered) || closed
		})
		return row, closed
	}
	row.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.Reconnect()).OnClick(func() {
			a.reconnect(s)
		})
		m.Item(locales.DuplicateSession()).OnClick(func() {
			// In a tab of its own, though a new tab is selected.
			if s.isLocal() {
				a.openLocal(nil)
			} else {
				a.openSessionIn(nil, s.Host)
			}
		})
		a.moveWindowMenu(m, s)
		m.Separator()
		// TODO(mygo 1.0): this handler changes s.status, s.err, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		m.Item(locales.Disconnect()).Disabled(s.status != statusConnected && s.status != statusConnecting).OnClick(func() {
			a.transfers.cancelSession(s)
			s.stopConnection(true)
			s.status, s.err = statusClosed, nil
		})
		m.Separator()
		a.paneMenu(m, s)
		m.Separator()
		a.renameMenu(m, s)
		m.Separator()
		m.Item(locales.Close()).Danger().OnClick(func() {
			closed = true
		})
	})
	// DoubleClicked, not RowDoubleClicked: the row takes the press from
	// the list's, as it drags its session and chooses it (sessionPanel).
	renaming := a.renaming(s)
	// TODO(mygo 1.0): DoubleClicked() is gone: use .OnPointer and the event's click count
	if row.DoubleClicked() && !renaming && s.status != statusConnected && s.status != statusConnecting {
		a.reconnect(s)
	}
	if s.name != "" && !renaming {
		row.Tooltip(renamedTooltip(s))
	}
	row.Children(func() {
		sessionMark(s, active)
		sub := s.target()
		switch {
		case s.status != statusConnected:
			sub = s.statusText()
		case s.isLocal() && s.programTitle() != "":
			sub = s.programTitle() // the program's own, as a terminal app's tab
		}
		name := func() { a.sessionName(s, active) }
		if renaming {
			name = func() { a.renameField(active) }
		}
		closed = rowLines(name, sub, active, hovered) || closed
	})
	return row, closed
}

// rowText is the name and the line under it of a session row, and its
// close button, which shows on the selected row and the row hovered. It
// reports whether the button was clicked.
func rowText(name, sub string, active, hovered bool) bool {
	return rowLines(func() { rowName(name, active) }, sub, active, hovered)
}

// rowLines is rowText with its name line built by name: the field of a
// row being renamed (rename.go).
func rowLines(name func(), sub string, active, hovered bool) bool {
	ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
		name()
		// TODO(mygo 1.0): .TextColor(rowSubColor(active)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(sub).Style(style.FontSize(11.5), style.SingleLine(true), style.TextColor(rowSubColor(active)))
	})
	closeBtn := widgets.IconButton("x", locales.CloseSession()).Style(style.Width(20), style.Height(20))
	if !hovered && !active {
		// TODO(mygo 1.0): .Invisible is an attribute now: put s.Invisible(true) in the element's Style, given a signal or a function of the state
		closeBtn.Invisible()
	}
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return closeBtn.Clicked()
}

// rowName is the name line of a session row.
func rowName(name string, active bool) ui.Element {
	t := ui.Text(name).Style(style.SingleLine(true))
	if active {
		// TODO(mygo 1.0): .Bold is an attribute now: put s.FontWeight(s.Bold) in the element's Style, given a signal or a function of the state
		t.Bold()
	}
	return t
}

func rowSubColor(active bool) style.Color {
	if active {
		return style.Palette.AccentText.Alpha(0.8)
	}
	return style.Palette.TextMuted
}
