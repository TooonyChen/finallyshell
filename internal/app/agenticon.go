package app

import (
	"sync/atomic"
	"time"

	"finallyshell/internal/icons"
	"finallyshell/internal/monitor"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A session's tab shows the logo of the coding agent that runs in its
// shell, as Claude Code or Codex, next to its name: the shell's follower
// (startShellDir) reads the program in the terminal's foreground with the
// directory, from the server's /proc (monitor.ShellState), and tells the
// agent by monitor.FindAgent.

// agentPoll is how often a tab showing an agent reads again, for the
// logo to go when the agent ends by itself; tests shorten it.
var agentPoll = 10 * time.Second

// agentWatch is what a pane's follower shares with the UI thread of the
// program in the shell's foreground.
type agentWatch struct {
	// on is whether the tabs show agents (the setting): the follower
	// reads the program only then.
	on atomic.Bool
	// turns counts the changes of on. The follower sends a read only
	// when it differs from the last it sent, which the UI thread may not
	// have taken yet; after a change of the setting, which clears what
	// the tab shows, it sends the next read whatever it is.
	turns atomic.Int64
	// wake asks the follower to read the program, as after Ctrl+C.
	wake chan struct{}
}

// shellKey tells p's follower of a key typed in its terminal: Enter
// sends a command, which may change the directory and start a program;
// Ctrl+C, Ctrl+D and Ctrl+Z end or stop one.
func (p *pane) shellKey(mods ui.Modifiers, key ui.Key) {
	switch {
	case key == ui.KeyEnter:
		p.shellCommandSent()
	case mods == ui.Ctrl && (key == ui.KeyC || key == ui.KeyD || key == ui.KeyZ):
		if w := p.shell.agents; w != nil && w.on.Load() {
			w.poke()
		}
	}
}

// poke asks the follower to read the program, unless a read is asked
// already.
func (w *agentWatch) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// shellAgentRead takes a read of the agent in p's shell, nil for none.
func (a *App) shellAgentRead(p *pane, ag *monitor.Agent) {
	if a.settings.NoAgentIcons {
		ag = nil // turned off since the read
	}
	p.shell.agent = ag
}

// shownAgent is the agent s's tab shows, the one in its focused pane's
// shell: nil while it shows none.
func (a *App) shownAgent(s *Session) *monitor.Agent {
	p := s.pane()
	if a.settings.NoAgentIcons || s.status != statusConnected || p == nil {
		return nil
	}
	return p.shell.agent
}

// applyAgentIcons tells every session's follower whether the tabs show
// agents, after the setting changed: turned on, they read the program
// now; turned off, the logos go, and so do the reads.
func (a *App) applyAgentIcons() {
	on := !a.settings.NoAgentIcons
	for _, s := range a.everySession() {
		for _, p := range s.panes.panes() {
			w := p.shell.agents
			if w == nil || w.on.Load() == on {
				continue
			}
			w.turns.Add(1) // before on, which the follower reads after it
			w.on.Store(on)
			if !on {
				p.shell.agent = nil
			}
			w.poke()
		}
	}
}

// agentIcon is the logo of ag, or a generic one for an agent without.
func agentIcon(ag *monitor.Agent) *ui.SVG {
	if ag.Icon == "" {
		return icons.Get("bot")
	}
	return icons.Agent(ag.Icon)
}

// sessionName is the name line of s's row: its name, and after it the
// logo of the agent running in its focused pane's shell, and how many
// panes it has, which the name is cut before.
func (a *App) sessionName(s *Session, active bool) {
	ag := a.shownAgent(s)
	if ag == nil && !s.split() {
		rowName(s.label(), active)
		return
	}
	ui.Row().Style(style.Gap(5), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		rowName(s.label(), active).Style(style.MinWidth(0), style.Shrink(1))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ag != nil {
			ui.Icon(agentIcon(ag)).Style(style.FontSize(14), style.NoShrink(true)).Label(ag.Name).Tooltip(ag.Name)
		}
		paneBadge(s, active)
	})
}

// agentIconsOption is the Session tabs part of the Terminal page.
func (a *App) agentIconsOption() {
	ui.Column().Style(style.Gap(8), style.Padding(16, 0, 0, 0)).Children(func() {
		ui.Text(locales.TerminalSessionTabs()).Style(style.FontWeight(style.Bold))
		on := !a.settings.NoAgentIcons
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&on, locales.OptionAgentIcons()).Changed() {
			a.changeSettings(func() { a.settings.NoAgentIcons = !on })
			a.applyAgentIcons()
		}
		widgets.Muted(locales.OptionAgentIconsNote()).Style(style.FontSize(12), style.PaddingStart(18))
	})
}
