package app

// SSH agents: hosts that log in with the keys an agent holds
// (config.AuthAgent), the agent's address on the General page of the
// options, the Check buttons that list its keys, and its errors in the
// user's words. Logging in is sshx's (sshx/agent.go).

import (
	"errors"
	"runtime"
	"strings"

	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// agentCheck is what a Check button found in the SSH agent: its keys,
// or why it could not be reached. Its fields belong to the UI thread.
type agentCheck struct {
	running bool
	done    bool
	addr    string // the address checked
	keys    []sshx.AgentKey
	err     error
	// seq tells the check whose answer is wanted from those started
	// earlier, or reset since.
	seq int
}

// checkAgent lists the keys of the agent of the settings into ck, on a
// goroutine: an agent may take its time to answer.
func (a *App) checkAgent(ck *agentCheck) {
	ck.reset()
	seq, setting := ck.seq, a.settings.SSHAgent
	ck.running = true
	go func() {
		addr, keys, err := sshx.ListAgentKeys(setting)
		a.post(func() {
			if ck.seq != seq {
				return
			}
			ck.running, ck.done, ck.addr, ck.keys, ck.err = false, true, addr, keys, err
		})
	}()
}

// reset forgets what ck found, and the answer of a check still running.
func (ck *agentCheck) reset() { *ck = agentCheck{seq: ck.seq + 1} }

// agentCheckView shows what ck found, under its Check button: nothing
// before a check.
func agentCheckView(ck *agentCheck) {
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case ck.running:
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Spinner().Label(locales.AgentChecking())
			widgets.Muted(locales.AgentChecking())
		})
	case !ck.done:
	case ck.err != nil:
		ui.Text(describeError(ck.err)).Style(s.TextColor(s.Palette.Danger)).Selectable()
	case len(ck.keys) == 0:
		ui.Text(locales.ErrAgentNoKeys(ck.addr)).Style(s.TextColor(s.Palette.Danger)).Selectable()
	default:
		ui.Column().Style(s.Gap(6), s.Padding(10, 12), s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			msg := locales.AgentConnectedAt(len(ck.keys), ck.addr)
			if name := agentName(ck.addr); name != "" {
				msg = locales.AgentConnectedNamed(len(ck.keys), name)
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text("✓").Style(s.TextColor(s.Palette.Success))
				ui.Text(msg).Style(s.TextColor(s.Palette.Success), s.Grow(1), s.MinWidth(0))
			})
			for i, k := range ck.keys {
				ui.Row().Key(i).Style(s.Gap(10), s.Align(s.Baseline)).Children(func() {
					ui.Text(k.Type).Style(s.Font("monospace"), s.SingleLine(true), s.NoShrink(true))
					ui.Text(shortFingerprint(k.Fingerprint)).Style(s.Font("monospace"), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true)).
						Tooltip(k.Fingerprint)
					ui.Text(k.Comment).Style(s.Font("monospace"), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				})
			}
			widgets.Muted(locales.AgentTriedInTurn()).Style(s.FontSize(12))
		})
	}
}

// shortFingerprint shortens SHA256:<43 characters> to its first and last
// few, as the Check list shows it; the whole one is its tooltip.
func shortFingerprint(fp string) string {
	const head, tail = 6, 4
	b, ok := strings.CutPrefix(fp, "SHA256:")
	if !ok || len(b) <= head+tail+1 {
		return fp
	}
	return "SHA256:" + b[:head] + "…" + b[len(b)-tail:]
}

// agentName is the app an agent's address is known to be, as the Check
// says it: "" when the address does not tell.
func agentName(addr string) string {
	switch l := strings.ToLower(addr); {
	case strings.Contains(l, "bitwarden"):
		return "Bitwarden"
	case strings.Contains(l, "1password"):
		return "1Password"
	}
	return ""
}

// knownAgents are the addresses of common agents, for the table of the
// General page: the app, its address.
var knownAgents = []struct {
	app, addr string
}{
	{"Bitwarden", "~/.bitwarden-ssh-agent.sock"},
	{"1Password", "~/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock"},
	{"Windows", `\\.\pipe\openssh-ssh-agent`},
}

// describeAgentError says an SSH agent's error; ok is false for another
// error.
func describeAgentError(err error) (msg string, ok bool) {
	var ae *sshx.AgentError
	if !errors.As(err, &ae) {
		return "", false
	}
	switch {
	case errors.Is(ae.Err, sshx.ErrNoAgentAddr):
		return locales.ErrAgentNoAddress(), true
	case errors.Is(ae.Err, sshx.ErrAgentNoKeys):
		return locales.ErrAgentNoKeys(ae.Addr), true
	case errors.Is(ae.Err, sshx.ErrAgentRefused):
		return locales.ErrAgentRefused(), true
	case errors.Is(ae.Err, sshx.ErrAgentSign):
		detail := strings.TrimPrefix(ae.Err.Error(), sshx.ErrAgentSign.Error()+": ")
		return locales.ErrAgentSign(detail), true
	}
	return locales.ErrAgentNotFound(ae.Addr, ae.Err.Error()), true
}

// isAgentError tells whether err is an SSH agent's, of the host or a
// jump host on the way, whose message offers the agent's settings.
func isAgentError(err error) bool {
	var ae *sshx.AgentError
	return errors.As(err, &ae)
}

// openAgentSettings opens the options on the General page, where the
// agent's address is.
func (a *App) openAgentSettings() {
	a.optionsNav.Page = pageGeneral
	a.openOptions()
}

// agentOption is the SSH agent address of the General page's
// Connections part: the address, its Check button, and the addresses of
// common agents.
func (a *App) agentOption() {
	ui.Form(func() {
		ui.Field(locales.OptionSSHAgent(), func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				v := a.settings.SSHAgent
				def := "$SSH_AUTH_SOCK"
				if runtime.GOOS == "windows" {
					def = sshx.DefaultAgentAddr()
				}
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep v in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.TextInput(&v).Placeholder(locales.OptionSSHAgentDefault(def)).Style(s.Font("monospace"), s.Grow(1), s.MinWidth(120)).Label(locales.OptionSSHAgent()).Changed() {
					a.agentOptionCheck.reset()
					a.changeSettings(func() { a.settings.SSHAgent = v })
				}
				ui.Button(locales.AgentCheck()).Label(locales.AgentCheckLabel()).Disabled(a.agentOptionCheck.running).OnClick(func() {
					a.checkAgent(&a.agentOptionCheck)
				})
			})
			agentCheckView(&a.agentOptionCheck)
			widgets.Muted(locales.OptionSSHAgentNote()).Style(s.FontSize(12))
			knownAgentsTable()
			widgets.Muted(locales.OptionThisComputerOnly()).Style(s.FontSize(12))
		})
	})
}

// knownAgentsTable is the table of common agents' addresses.
func knownAgentsTable() {
	ui.Column().Style(s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Padding(5, 10), s.Background(s.Palette.Surface)).Children(func() {
			widgets.Muted(locales.AgentTableApp()).Style(s.FontSize(12), s.Width(96), s.NoShrink(true))
			widgets.Muted(locales.AgentTableAddress()).Style(s.FontSize(12), s.Grow(1))
		})
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, k := range knownAgents {
			addr := k.addr
			if k.app == "Windows" {
				addr = locales.AgentWindowsAddr(addr)
			}
			ui.Column().Key(i).Children(func() {
				ui.Divider()
				ui.Row().Style(s.Gap(10), s.Padding(5, 10)).Children(func() {
					ui.Text(k.app).Style(s.Font("monospace"), s.FontSize(12), s.Width(96), s.NoShrink(true))
					ui.Text(addr).Style(s.Font("monospace"), s.FontSize(12), s.Grow(1), s.MinWidth(0)).Selectable()
				})
			})
		}
	})
}
