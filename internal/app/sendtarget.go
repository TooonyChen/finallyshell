package app

import (
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The send target is where the Commands tab sends: the current session,
// every session, or the sessions chosen, as FinalShell's 发送到. It is one
// for the window, shared by the tab's toolbar and its command editor, and
// never saved: every start sends to the current session, so that nobody
// runs a command on every server by mistake after a restart. The command
// bar does not read it: it always sends to its own session (sendBar).
//
// Every session sent to goes through sendLine (commandbar.go), as one
// does: its encoding, its folder follower and its host's history. A
// panel row is a view of its session, not a session, and a new tab has
// none: neither is sent to, and a session is sent to once. Sessions not
// connected are skipped, the others still get the line. A local
// terminal (local.go) is not in All sessions, so that a command meant
// for every server does not also run on this computer; Choose sessions
// lists it, to check it like any session.
//
// The first send after the target changes to anything but the current
// session asks first, naming the sessions; later sends to the same
// target don't, as this is used for many commands in a row.

// targetMode is what the target is.
type targetMode int

const (
	targetCurrent targetMode = iota
	targetAll
	targetChosen
)

// sendTarget is the window's send target.
type sendTarget struct {
	mode targetMode
	// chosen are the sessions chosen, by ID, for targetChosen; closed
	// sessions drop out of it.
	chosen map[int64]bool
	// confirmed is set once a send to the target was confirmed; a new
	// target asks again.
	confirmed bool
	// picking is the control whose Choose sessions popover is open, ""
	// for none: "quick" for the Commands tab's, "editor" for its command
	// editor's.
	picking string
	ask     *sendAsk // the question shown before the first send
}

// sendAsk is the question before a send to several sessions.
type sendAsk struct {
	sessions []*Session
	send     func() // sends, once confirmed
	// in is the panel row whose window asks, nil for the main window.
	in *Session
}

// setTarget makes m the target; a change asks again before sending.
func (a *App) setTarget(m targetMode) {
	st := &a.sendTo
	if st.mode != m {
		st.mode, st.confirmed = m, false
	}
}

// targetSessions are the sessions a send target could hold, which Choose
// sessions lists: each row that is a session of its own, not a new tab
// nor a panel row, local terminals included.
func (a *App) targetSessions() []*Session {
	var out []*Session
	for _, s := range a.everySession() {
		if !s.isNewTab() {
			out = append(out, s)
		}
	}
	return out
}

// allSessions are the sessions of All sessions: those of servers, the
// target sessions without the local terminals.
func (a *App) allSessions() []*Session {
	var out []*Session
	for _, s := range a.targetSessions() {
		if !s.isLocal() {
			out = append(out, s)
		}
	}
	return out
}

// chosenSessions are the sessions chosen, in the list's order.
func (a *App) chosenSessions() []*Session {
	st := &a.sendTo
	var out []*Session
	for _, s := range a.targetSessions() {
		if st.chosen[s.ID] {
			out = append(out, s)
		}
	}
	return out
}

// dropClosedTargets takes the sessions that closed out of the sessions
// chosen; with none left, the target is the current session again.
func (a *App) dropClosedTargets() {
	st := &a.sendTo
	open := map[int64]bool{}
	for _, s := range a.targetSessions() {
		open[s.ID] = true
	}
	n := len(st.chosen)
	for id := range st.chosen {
		if !open[id] {
			delete(st.chosen, id)
		}
	}
	mode := st.mode
	if mode == targetChosen && len(st.chosen) == 0 && st.picking == "" {
		a.setTarget(targetCurrent)
	}
	if len(st.chosen) != n || st.mode != mode {
		a.changed()
	}
}

// sendTargets are the sessions a send from cur, the session the Commands
// tab belongs to, goes to: those connected, each once.
func (a *App) sendTargets(cur *Session) []*Session {
	var from []*Session
	switch a.sendTo.mode {
	case targetAll:
		from = a.allSessions()
	case targetChosen:
		from = a.chosenSessions()
	default:
		if cur != nil && !cur.isNewTab() {
			from = []*Session{cur}
		}
	}
	var out []*Session
	for _, s := range from {
		if barLive(s) {
			out = append(out, s)
		}
	}
	return out
}

// sendToTargets runs send for each session of the target, asking first
// when the target is not the current session and has not been
// confirmed. done runs after the sends. It reports whether it sent now:
// false when it asks, or when there is no session to send to.
func (a *App) sendToTargets(cur *Session, send func(*Session), done func()) bool {
	targets := a.sendTargets(cur)
	if len(targets) == 0 {
		return false
	}
	st := &a.sendTo
	run := func() {
		for _, s := range targets {
			// The question may have shown a while: skip what went.
			if barLive(s) && a.isOpen(s) {
				send(s)
			}
		}
		if done != nil {
			done()
		}
	}
	if st.mode != targetCurrent && !st.confirmed {
		st.ask = &sendAsk{sessions: targets, send: func() {
			st.confirmed = true
			run()
		}, in: a.drawing}
		return false
	}
	run()
	return true
}

// targetLabel says what the target is.
func (a *App) targetLabel() string {
	switch a.sendTo.mode {
	case targetAll:
		n := 0
		for _, s := range a.allSessions() {
			if barLive(s) {
				n++
			}
		}
		return locales.SendToAllSessionsCount(n)
	case targetChosen:
		return locales.SendToSessions(len(a.chosenSessions()))
	}
	return locales.SendToCurrent()
}

// targetMenu is the menu of a target control, at anchor: Current
// session, All sessions, and Choose sessions…, which opens the popover
// of check boxes there.
func (a *App) targetMenu(m *ui.Menu, anchor string) {
	mode := a.sendTo.mode
	m.Item(locales.SendToCurrent()).Radio(mode == targetCurrent).OnClick(a.on(func() { a.setTarget(targetCurrent) }))
	m.Item(locales.SendToAll()).Radio(mode == targetAll).OnClick(a.on(func() { a.setTarget(targetAll) }))
	m.Item(locales.SendToChoose()).Radio(mode == targetChosen).OnClick(a.on(func() { a.sendTo.picking = anchor }))
}

// warnTarget colors a target control in the warning color while the
// target is not the current session.
func (a *App) warnTarget(e ui.Element) {
	e.Style(style.Dynamic(a.live(func() style.Attr {
		if a.sendTo.mode == targetCurrent {
			return style.Of()
		}
		return style.Of(style.TextColor(style.Palette.Warning), style.BorderWidth(1), style.BorderColor(style.Palette.Warning), style.Background(style.Palette.Warning.Alpha(0.1)))
	})))
}

// quickTarget is a Send to drop-down of the Commands tab: its toolbar's,
// anchor "quick", or its command editor's, "editor".
func (a *App) quickTarget(anchor string) {
	widgets.Muted(locales.SendTo()).Style(style.SingleLine(true), style.NoShrink(true))
	// The button is given its label once: a box around it is what the
	// popover holds on to as the label changes.
	box := ui.Row().Style(style.NoShrink(true)).Children(func() {
		ui.DynamicOn(a.live(a.targetLabel), func(label string) {
			b := ui.MenuButton(label, func(m *ui.Menu) { a.targetMenu(m, anchor) }).Style(style.NoShrink(true))
			a.warnTarget(b)
		})
	})
	a.targetPicker(box, anchor)
}

// targetPicker is Choose sessions' popover below anchor, when it is the
// one open: each session with a check box, its status dot and its name.
// Checking one makes the target the sessions checked; closed with none,
// the target stays what it was.
func (a *App) targetPicker(anchor ui.Element, id string) {
	st := &a.sendTo
	open := a.bind(func() bool { return st.picking == id }, func(on bool) {
		if on {
			return
		}
		st.picking = ""
		if st.mode == targetChosen && len(a.chosenSessions()) == 0 {
			a.setTarget(targetCurrent)
		}
	})
	ui.Popover(anchor, open, func(ui.Element) {
		ui.Column().Style(style.Width(280), style.Gap(4)).Children(func() {
			widgets.Muted(locales.SendTo()).Style(style.FontSize(12), style.Padding(0, 4))
			sessions := a.live(a.targetSessions)
			ui.Show(func() bool { return len(sessions()) == 0 }, func() {
				widgets.Muted(locales.SendToNoSessions()).Style(style.Padding(4))
			}, func() {
				ui.ScrollView().Style(style.MaxHeight(300), style.Gap(2)).Children(func() {
					ui.For(sessions, func(s *Session) int64 { return s.ID }, a.pickerRow)
				})
			})
		})
	})
}

// pickerRow is s's row of the popover; a click on it, as on its box,
// checks it or unchecks it.
func (a *App) pickerRow(s *Session) {
	st := &a.sendTo
	on := a.bind(func() bool { return st.mode == targetChosen && st.chosen[s.ID] }, func(on bool) {
		if st.mode != targetChosen || st.chosen == nil {
			st.chosen = map[int64]bool{}
		}
		if on {
			st.chosen[s.ID] = true
		} else {
			delete(st.chosen, s.ID)
		}
		st.mode, st.confirmed = targetChosen, false
	})
	ui.Row().Style(style.Gap(8), style.Padding(4, 6), style.Radius(4), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(style.Palette.SurfaceHover))).
		OnClick(func() { on.Set(!on.Peek()) }).Children(func() {
		ui.Checkbox(on, "").Label(a.live(func() string { return locales.SendToTip(s.label()) })).Style(style.NoShrink(true))
		sessionMark(a, s, nil)
		ui.Text(a.live(s.label)).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
	})
}

// sendAskDialog is the question before the first send to a new target:
// the sessions it goes to, Send and Cancel.
func (a *App) sendAskDialog() {
	a.dialog(func() *sendAsk {
		q := a.sendTo.ask
		if q == nil || q.in != a.drawing && a.isOpen(q.in) {
			return nil
		}
		return q
	}, func(*sendAsk) { a.sendTo.ask = nil }, func(q *sendAsk, _ ui.Element) {
		ui.Column().Style(style.Width(420), style.Gap(12)).Children(func() {
			ui.Text(locales.SendToConfirm(len(q.sessions))).Style(style.FontSize(16), style.FontWeight(style.Bold))
			ui.ScrollView().Style(style.MaxHeight(240), style.Gap(4), style.Padding(8), style.Radius(6), style.Background(colors.note)).Children(func() {
				for _, s := range q.sessions {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						sessionMark(a, s, nil)
						ui.Text(a.live(s.label)).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
						widgets.Muted(a.live(s.target)).Style(style.FontSize(12), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
					})
				}
			})
			widgets.Muted(locales.SendToConfirmNote()).Style(style.FontSize(12))
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				ui.Button(locales.Cancel()).OnClick(a.on(func() { a.sendTo.ask = nil }))
				ui.PrimaryButton(locales.QuickSend()).AutoFocus().OnClick(a.on(func() {
					a.sendTo.ask = nil
					q.send()
				}))
			})
		})
	})
}
