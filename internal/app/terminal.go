package app

import (
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// terminalArea shows the active session's terminal, its panes, or what
// keeps it from showing.
func (a *App) terminalArea() {
	s := a.current()
	if s == nil || s.isNewTab() {
		a.startPage(s)
		return
	}
	colors := a.termColors()
	termText := colors.Foreground
	// TODO(mygo 1.0): .Background(colors.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	area := ui.Column().Key(s.ID).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(colors.Background))
	a.reconnectShortcut(area, s)
	area.Children(func() {
		if s.status != statusConnected {
			a.statusBanner(s)
		}
		if s.term() != nil {
			a.paneArea(s)
			if a.commandBarOn() {
				a.commandBar(s)
			}
			return
		}
		connecting := s.status == statusConnecting
		msg := ui.Column().Key(connecting).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12))
		if !connecting {
			// For the key that connects again.
			msg.Focusable().FocusRing(false).AutoFocus()
		}
		msg.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if s.status == statusConnecting {
				// TODO(mygo 1.0): .TextColor(termText) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Spinner().Style(style.TextColor(termText), style.FontSize(22))
				// TODO(mygo 1.0): .TextColor(termText) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.ConnectingTo(s.target())).Style(style.TextColor(termText))
			} else {
				// TODO(mygo 1.0): .TextColor(termText) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(s.statusText()).Style(style.TextColor(termText), style.FontSize(15))
			}
		})
		if a.commandBarOn() {
			a.commandBar(s) // disabled, until the shell is there
		}
	})
}

// statusBanner is the bar over the terminal of a session that is not
// connected, with what went wrong and a button to connect again.
func (a *App) statusBanner(s *Session) {
	if s.status == statusConnecting && s.term() == nil {
		return
	}
	bg := style.Hex("#7f1d1d")
	if s.status == statusConnecting {
		bg = style.Hex("#713f12")
	}
	ui.Row().Style(style.Background(bg), style.Padding(6, 10), style.Gap(10)).Children(func() {
		msg := s.statusText()
		if s.err != nil {
			msg = describeError(s.err)
		}
		ui.Text(msg).Style(style.TextColor(style.Hex("#fef2f2")), style.Grow(1), style.MinWidth(0))
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.status != statusConnecting && isAgentError(s.err) && ui.Button(locales.AgentSettings()).Clicked() {
			a.openAgentSettings()
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.status != statusConnecting && ui.Button(locales.Reconnect()).Clicked() {
			a.reconnect(s)
		}
	})
}
