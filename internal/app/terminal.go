package app

import (
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// terminalArea shows the active session's terminal, its panes, or what
// keeps it from showing.
func (a *App) terminalArea() {
	type shown struct {
		s      *Session
		newTab bool
	}
	ui.DynamicOn(a.live(func() shown {
		s := a.current()
		return shown{s, s == nil || s.isNewTab()}
	}), func(at shown) {
		if at.newTab {
			a.startPage(at.s)
			return
		}
		a.sessionArea(at.s)
	})
}

// sessionArea is terminalArea for s.
func (a *App) sessionArea(s *Session) {
	termText := a.live(func() style.Color { return a.termColors().Foreground })
	area := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(a.live(func() style.Color { return a.termColors().Background }))).
		OnKey(func(k ui.KeyEvent) bool { return a.reconnectKey(s, keyCombo{k.Mods, k.Key}) })
	area.Children(func() {
		ui.Show(a.live(func() bool {
			return s.status != statusConnected && !(s.status == statusConnecting && s.term() == nil)
		}), func() { a.statusBanner(s) })
		ui.Show(a.live(func() bool { return s.term() != nil }), func() { a.paneArea(s) }, func() {
			ui.DynamicOn(a.live(func() bool { return s.status == statusConnecting }), func(connecting bool) {
				msg := ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12))
				if !connecting && !a.pwOpen {
					// For the key that connects again, but not from the prompt
					// that opens as the session fails.
					msg.Focusable().FocusRing(false).AutoFocus()
				}
				msg.Children(func() {
					if connecting {
						ui.Spinner().Style(style.TextColor(termText), style.FontSize(22))
						ui.Text(a.live(func() string { return locales.ConnectingTo(s.target()) })).Style(style.TextColor(termText))
					} else {
						ui.Text(a.live(s.statusText)).Style(style.TextColor(termText), style.FontSize(15))
					}
				})
			})
		})
		ui.Show(a.live(a.commandBarOn), func() {
			a.commandBar(s) // disabled, until the shell is there
		})
	})
}

// statusBanner is the bar over the terminal of a session that is not
// connected, with what went wrong and a button to connect again.
func (a *App) statusBanner(s *Session) {
	connecting := func() bool { return s.status == statusConnecting }
	bg := a.live(func() style.Color {
		if connecting() {
			return style.Hex("#713f12")
		}
		return style.Hex("#7f1d1d")
	})
	ui.Row().Style(style.Background(bg), style.Padding(6, 10), style.Gap(10)).Children(func() {
		ui.Text(a.live(func() string {
			if s.err != nil {
				return describeError(s.err)
			}
			return s.statusText()
		})).Style(style.TextColor(style.Hex("#fef2f2")), style.Grow(1), style.MinWidth(0))
		ui.Show(a.live(func() bool { return !connecting() && isAgentError(s.err) }), func() {
			ui.Button(locales.AgentSettings()).OnClick(a.on(a.openAgentSettings))
		})
		ui.Show(a.live(func() bool { return !connecting() }), func() {
			ui.Button(locales.Reconnect()).OnClick(a.on(func() { a.reconnect(s) }))
		})
	})
}
