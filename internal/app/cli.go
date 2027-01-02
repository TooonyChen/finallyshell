package app

// The finallyshell command (internal/cli), which scripts and AI tools run:
// it lists the connections and runs commands on them through the app. The
// app listens on a socket while the options allow it, asks the user in a
// window of its own before a command runs on a connection, and logs in by
// itself, so that the command never has a password or a key.
//
// A request is answered on a goroutine (answerCLI), and its state, a
// cliRun, belongs to the UI thread. What the user is asked for it, whether
// to allow the command, a password, whether to trust a host key, is a
// cliAsk, which wait in line for the window: one shows at a time.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode"

	"finallyshell/internal/cli"
	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// WindowCLI is the window of the command line's questions.
const WindowCLI WindowKind = "cli"

// cliAskTimeout is how long a question waits for the user once it shows.
const cliAskTimeout = 2 * time.Minute

// cliState is the command line's state in core.
type cliState struct {
	server *cli.Server
	err    error // why it does not listen, though the options say so
	// allowed are the connections the user allowed every command on until
	// the app quits, by ID, with what each was then (cliIdentity): one
	// changed since asks again. In memory alone.
	allowed map[string]string
	asks    []*cliAsk // the first one shows
	// win is the state of the questions' window, for the password prompt,
	// which keeps its fields there.
	win *mainWin
	// closing is set while the app closes the window itself, which is no
	// answer to what it shows.
	closing bool
	// timeout is cliAskTimeout when 0, shorter in tests.
	timeout time.Duration

	install commandInstall // the Options page's (options_cli.go)
}

// cliRun is a command being run for a request.
type cliRun struct {
	ctx      context.Context // ends with the request
	hostID   string
	identity string // the connection's, as the user was asked about it
	command  string
	notices  chan cli.Notice // what the user is asked, for the command to say
	dialed   chan cliDialed  // one answer
}

// cliDialed is a connection logged in to, or why not.
type cliDialed struct {
	client *ssh.Client
	fail   cli.Result
}

func (r *cliRun) fail(code cli.Code, msg string) {
	select {
	case r.dialed <- cliDialed{fail: cli.Result{Code: code, Message: msg}}:
	default: // answered already
	}
}

// cliAnswer is how a question ended.
type cliAnswer int

const (
	cliDenied cliAnswer = iota
	cliOnce
	cliAlways
	cliTimedOut
)

// cliAsk is a question for the user: whether to allow run's command, or
// for need or hostKey when set.
type cliAsk struct {
	run     *cliRun
	title   string // the connection's name
	target  string // user@address
	need    *secretNeed
	needErr error // why the last password did not work
	hostKey *sshx.HostKeyQuestion
	// done is told the answer, once, on the UI thread.
	done  func(cliAnswer)
	shown bool
	timer *time.Timer
}

// StartCommandLine starts listening for the finallyshell command, if the
// options say so: the platform calls it once the main window is there.
func (a *App) StartCommandLine() {
	if !a.settings.CommandLine || a.cli.server != nil {
		return
	}
	a.cli.server, a.cli.err = cli.Listen(cli.SocketPath(), a.answerCLI)
	if a.cli.err != nil {
		log.Printf("command line: %v", a.cli.err)
	}
}

// stopCommandLine stops listening, ends the commands running, and forgets
// what the user allowed.
func (a *App) stopCommandLine() {
	if a.cli.server != nil {
		a.cli.server.Stop()
		a.cli.server = nil
	}
	a.cli.err, a.cli.allowed = nil, nil
	for len(a.cli.asks) > 0 {
		a.cliAnswered(a.cli.asks[0], cliDenied)
	}
}

// setCommandLine turns the command line on or off.
func (a *App) setCommandLine(on bool) {
	a.changeSettings(func() { a.settings.CommandLine = on })
	if on {
		a.StartCommandLine()
	} else {
		a.stopCommandLine()
	}
}

// answerCLI answers a request, on a goroutine of the server's.
func (a *App) answerCLI(ctx context.Context, req cli.Request, c *cli.Conn) cli.Result {
	switch req.Op {
	case "hosts":
		got := make(chan []cli.Host, 1)
		a.post(func() { got <- cliHosts(a.hosts.Live()) })
		select {
		case hosts := <-got:
			return cli.Result{Hosts: hosts}
		case <-ctx.Done():
			return cli.Result{Code: cli.CodeFailed}
		}
	case "exec":
		return a.execCLI(ctx, req, c)
	}
	return cli.Result{Code: cli.CodeFailed, Message: fmt.Sprintf("unknown request %q", req.Op)}
}

// cliHosts are hosts as the command lists them, by name.
func cliHosts(hosts []*config.Host) []cli.Host {
	out := make([]cli.Host, 0, len(hosts))
	for _, h := range hosts {
		auth := h.Auth
		if auth == "" {
			auth = config.AuthPassword
		}
		out = append(out, cli.Host{ID: h.ID, Name: h.Title(), Address: h.Addr, Port: h.PortOr22(), User: h.User, Auth: string(auth)})
	}
	slices.SortStableFunc(out, func(x, y cli.Host) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return out
}

func (a *App) execCLI(ctx context.Context, req cli.Request, c *cli.Conn) cli.Result {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // closes the connection, and takes back a question
	r := &cliRun{ctx: ctx, command: req.Command, notices: make(chan cli.Notice, 8), dialed: make(chan cliDialed, 1)}
	a.post(func() { a.startCLI(r, req.Host) })
	for {
		select {
		case n := <-r.notices:
			c.Notify(n)
		case d := <-r.dialed:
			if d.client == nil {
				if d.fail.Code == cli.CodeAmbiguous || d.fail.Code == cli.CodeNotFound {
					return a.unresolvedCLI(ctx, d.fail, req.Host)
				}
				return d.fail
			}
			return runRemote(ctx, d.client, req.Command, c)
		case <-ctx.Done():
			return cli.Result{Code: cli.CodeFailed}
		}
	}
}

// unresolvedCLI is res with the connections of the name, when several
// have it.
func (a *App) unresolvedCLI(ctx context.Context, res cli.Result, name string) cli.Result {
	if res.Code != cli.CodeAmbiguous {
		return res
	}
	got := make(chan []cli.Host, 1)
	a.post(func() { got <- cliHosts(a.cliMatches(name)) })
	select {
	case res.Hosts = <-got:
	case <-ctx.Done():
	}
	return res
}

// runRemote runs command on client and passes its streams on. The
// connection closes with ctx, when the finallyshell command goes away; the
// remote one may go on until it reads or writes, as with ssh.
func runRemote(ctx context.Context, client *ssh.Client, command string, c *cli.Conn) cli.Result {
	failed := func(err error) cli.Result { return cli.Result{Code: cli.CodeFailed, Message: err.Error()} }
	sess, err := client.NewSession()
	if err != nil {
		return failed(err)
	}
	defer sess.Close()
	in, err := sess.StdinPipe()
	if err != nil {
		return failed(err)
	}
	sess.Stdout, sess.Stderr = c.Stdout(), c.Stderr()
	if err := sess.Start(command); err != nil {
		return failed(err)
	}
	go c.CopyStdin(in)
	wait := make(chan error, 1)
	go func() { wait <- sess.Wait() }()
	select {
	case err = <-wait:
	case <-ctx.Done():
		return cli.Result{Code: cli.CodeFailed}
	}
	var exit *ssh.ExitError
	switch {
	case err == nil:
		return cli.Result{}
	case errors.As(err, &exit):
		return cli.Result{Status: exit.ExitStatus()}
	}
	return cli.Result{Code: cli.CodeLost}
}

// cliMatches are the connections exec means by name: the one with that
// ID, else those with that name.
func (a *App) cliMatches(name string) []*config.Host {
	var out []*config.Host
	for _, h := range a.hosts.Live() {
		if h.ID == name {
			return []*config.Host{h}
		}
		if h.Title() == name {
			out = append(out, h)
		}
	}
	return out
}

// cliIdentity is what the user allows when they allow a connection: where
// it goes, as whom and how, its proxies and jump hosts included. A change
// of it takes what was allowed back.
func (a *App) cliIdentity(h *config.Host) string {
	hosts := []*config.Host{h}
	if jumps, err := a.hosts.JumpHosts(h); err == nil {
		hosts = append(hosts, jumps...)
	}
	var b strings.Builder
	for _, x := range hosts {
		fmt.Fprintf(&b, "%q %q %q %q %q %q %q", x.ID, x.Title(), x.Target(), x.Auth, x.KeyPath, x.KeyID, x.KeyFingerprint)
		if p := config.ProxyOf(x); p != nil {
			fmt.Fprintf(&b, " %q %q %q", p.Kind, p.User, sshx.ProxyAddr(p))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// startCLI finds the connection r runs on, and asks whether to allow it,
// unless the user has.
func (a *App) startCLI(r *cliRun, name string) {
	if r.ctx.Err() != nil {
		return
	}
	hosts := a.cliMatches(name)
	switch len(hosts) {
	case 0:
		r.fail(cli.CodeNotFound, "")
		return
	case 1:
	default:
		r.fail(cli.CodeAmbiguous, "")
		return
	}
	h := hosts[0]
	r.hostID, r.identity = h.ID, a.cliIdentity(h)
	if a.cliAllows(r) {
		a.dialCLI(r)
		return
	}
	a.askCLI(&cliAsk{run: r, done: func(ans cliAnswer) {
		switch ans {
		case cliAlways:
			if a.cliHost(r) != nil {
				if a.cli.allowed == nil {
					a.cli.allowed = map[string]string{}
				}
				a.cli.allowed[r.hostID] = r.identity
			}
			a.dialCLI(r)
			a.answerAllowed()
		case cliOnce:
			a.dialCLI(r)
		case cliTimedOut:
			r.fail(cli.CodeTimeout, "")
		default:
			r.fail(cli.CodeDenied, "")
		}
	}})
}

// cliAllows tells whether the user allowed every command on r's
// connection, as it is now.
func (a *App) cliAllows(r *cliRun) bool {
	was, ok := a.cli.allowed[r.hostID]
	return ok && was == r.identity
}

// answerAllowed answers the questions in line that the user's last answer
// answers too.
func (a *App) answerAllowed() {
	for _, q := range slices.Clone(a.cli.asks) {
		if q.need == nil && q.hostKey == nil && a.cliAllows(q.run) {
			a.cliAnswered(q, cliOnce)
		}
	}
}

// cliHost is r's connection, nil when it was deleted or changed since the
// user was asked about it.
func (a *App) cliHost(r *cliRun) *config.Host {
	h := a.hosts.Host(r.hostID)
	if h == nil || h.Deleted() || a.cliIdentity(h) != r.identity {
		return nil
	}
	return h
}

// dialCLI logs in to r's connection: as a session does (openSessionIn,
// connect), it reads the secrets that takes from the credential store,
// asks for those it does not have, and asks again for one that did not
// work.
func (a *App) dialCLI(r *cliRun) {
	a = a.first()
	if r.ctx.Err() != nil {
		return
	}
	h := a.cliHost(r)
	if h == nil {
		r.fail(cli.CodeChanged, "")
		return
	}
	if a.readChainSecrets(h, func() { a.dialCLI(r) }) {
		return
	}
	if need := a.missingSecret(h); need != nil {
		a.askCLISecret(r, need, nil)
		return
	}
	connectFailed := func(err error) { r.fail(cli.CodeConnect, describeError(err)) }
	opts, err := a.dialOptions(h, a.passwords[h.ID], func(q *sshx.HostKeyQuestion) {
		a.post(func() {
			if r.ctx.Err() != nil {
				q.Answer <- false
				return
			}
			a.askCLI(&cliAsk{run: r, hostKey: q, done: func(ans cliAnswer) { q.Answer <- ans == cliOnce }})
		})
	})
	if err != nil {
		connectFailed(err)
		return
	}
	opts.KeepAlive = a.keepAlive()
	loadKeys, err := a.keyLoader(h)
	if err != nil {
		connectFailed(err)
		return
	}
	passphrase := a.storedPassphrase(h)
	to := *h
	go func() {
		if passphrase != nil {
			opts.Passphrase = passphrase(r.ctx)
		}
		var keys keySecrets
		var client *ssh.Client
		var err error
		if loadKeys != nil {
			if keys, err = loadKeys(r.ctx); err == nil {
				keys.fill(&to, &opts)
			}
		}
		if err == nil {
			client, err = sshx.Dial(&to, opts)
		}
		keys.wipe()
		if err == nil {
			context.AfterFunc(r.ctx, func() { client.Close() })
		}
		a.post(func() {
			if r.ctx.Err() != nil {
				return
			}
			if err != nil {
				a.cliLoginFailed(r, err)
				return
			}
			if h := a.hosts.Host(r.hostID); h != nil {
				a.loggedIn(h)
			}
			r.dialed <- cliDialed{client: client}
		})
	}()
}

// cliLoginFailed asks again for the secret that did not work, as
// loginFailed does for a session.
func (a *App) cliLoginFailed(r *cliRun, err error) {
	h := a.cliHost(r)
	if h == nil {
		r.fail(cli.CodeChanged, "")
		return
	}
	need := a.refusedSecret(h, err)
	if need == nil {
		r.fail(cli.CodeConnect, describeError(err))
		return
	}
	delete(a.secrets.untried, need.key)
	a.forgetSecret(need)
	a.secrets.markRead(need.store)
	a.askCLISecret(r, need, err)
}

// askCLISecret asks for need, which logging in for r takes, and goes on;
// err is why the one before did not work.
func (a *App) askCLISecret(r *cliRun, need *secretNeed, err error) {
	a.askCLI(&cliAsk{run: r, need: need, needErr: err, done: func(ans cliAnswer) {
		switch ans {
		case cliOnce:
			a.dialCLI(r)
		case cliTimedOut:
			r.fail(cli.CodeTimeout, "")
		default:
			r.fail(cli.CodeDenied, "")
		}
	}})
}

// askCLI puts q in line for the user, and takes it back when the command
// that waits for it goes away.
func (a *App) askCLI(q *cliAsk) {
	if h := a.hosts.Host(q.run.hostID); h != nil {
		q.title, q.target = h.Title(), h.Target()
	}
	n := cli.NoticeApproval
	if q.need != nil || q.hostKey != nil {
		n = cli.NoticeInput
	}
	select {
	case q.run.notices <- n:
	default:
	}
	a.cli.asks = append(a.cli.asks, q)
	context.AfterFunc(q.run.ctx, func() { a.post(func() { a.cliAnswered(q, cliDenied) }) })
	a.showCLIAsk()
}

// cliAsked is the question showing, nil for none.
func (a *App) cliAsked() *cliAsk {
	if len(a.cli.asks) == 0 {
		return nil
	}
	return a.cli.asks[0]
}

// cliAnswered ends q with ans, and shows the next question. It does
// nothing when q has ended.
func (a *App) cliAnswered(q *cliAsk, ans cliAnswer) {
	i := slices.Index(a.cli.asks, q)
	if i < 0 {
		return
	}
	a.cli.asks = slices.Delete(a.cli.asks, i, i+1)
	if q.timer != nil {
		q.timer.Stop()
	}
	if w := a.cli.win; q.shown && w != nil {
		w.pwOpen, w.pwNeed, w.pwThen, w.pwText, w.pwErr = false, nil, nil, "", nil
	}
	q.done(ans)
	a.showCLIAsk()
	a.changed()
}

// showCLIAsk shows the first question in line, if it does not show yet,
// in the window, which it opens or brings to the front; without any, it
// closes the window.
func (a *App) showCLIAsk() {
	q := a.cliAsked()
	if q == nil {
		if a.windowOpen(WindowCLI) && !a.cli.closing {
			a.cli.closing = true
			a.closeWindow(WindowCLI)
		}
		return
	}
	if a.cli.closing {
		return // it opens again once closed
	}
	if !q.shown {
		q.shown = true
		limit := a.cli.timeout
		if limit == 0 {
			limit = cliAskTimeout
		}
		q.timer = time.AfterFunc(limit, func() { a.post(func() { a.cliAnswered(q, cliTimedOut) }) })
	} else if a.windowOpen(WindowCLI) {
		return
	}
	if a.cli.win == nil {
		a.cli.win = newMainWin()
		a.cli.win.kind = WindowCLI
	}
	w := a.handle(a.cli.win)
	if q.need != nil {
		w.askSecret(q.need, func() { a.first().cliAnswered(q, cliOnce) })
		w.pwErr = q.needErr
	}
	a.first().openWindow(WindowSpec{
		Kind: WindowCLI, Title: locales.CliWindowTitle,
		Width: 520, Height: 330, MinWidth: 420, MinHeight: 280,
		TopLevel: true, OnTop: true, Closed: a.cliWindowClosed,
	}, w.cliView)
	a.plat.FocusWindow(WindowCLI)
}

// cliWindowClosed is told that the questions' window is gone: closed by
// the user, which denies what it showed.
func (a *App) cliWindowClosed() {
	byApp := a.cli.closing
	a.cli.closing = false
	if q := a.cliAsked(); q != nil && !byApp {
		a.cliAnswered(q, cliDenied)
		return // which shows the next
	}
	a.showCLIAsk()
}

// cliView is the questions' window.
func (a *App) cliView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(18)).Children(func() {
		a.showing(a.cliAsked, func(q *cliAsk) {
			switch {
			case q == nil:
			case q.need != nil:
				a.passwordView(q.need, ui.Element{})
				// Cancel closes the prompt without a password.
				a.follow(func() {
					if !a.pwOpen && a.cliAsked() == q {
						a.cliAnswered(q, cliDenied)
					}
				})
			case q.hostKey != nil:
				a.hostKeyQuestion(q.hostKey, func(yes bool) {
					if yes {
						a.cliAnswered(q, cliOnce)
					} else {
						a.cliAnswered(q, cliDenied)
					}
				})
			default:
				a.cliApprovalView(q)
			}
		})
	})
}

// cliApprovalView asks whether to run q's command. No button has the
// focus: the window comes up while the user may be typing elsewhere, and
// an Enter meant for that must not allow anything.
func (a *App) cliApprovalView(q *cliAsk) {
	answer := func(ans cliAnswer) func() { return a.on(func() { a.cliAnswered(q, ans) }) }
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text(locales.CliApproveTitle(q.title)).Style(s.FontSize(16), s.FontWeight(s.Bold), s.MaxLines(2))
			widgets.Muted(q.target)
		})
		ui.Text(locales.CliCommandToRun())
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(8, 10), s.Radius(6), s.Background(colors.note)).Children(func() {
			ui.Text(visible(q.run.command)).Style(s.Font("monospace")).Selectable()
		})
		ui.Text(locales.CliApproveNote()).Style(s.FontSize(12), s.TextColor(colors.warningText),
			s.Padding(6, 10), s.Radius(6), s.Background(colors.warningBanner))
		ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Button(locales.CliDeny()).OnClick(answer(cliDenied))
			ui.Spacer()
			ui.Button(locales.CliAllowAlways()).OnClick(answer(cliAlways))
			ui.PrimaryButton(locales.CliAllowOnce()).OnClick(answer(cliOnce))
		})
	})
}

// visible is a command with the characters that do not show, or that turn
// the text around, written out, so that it cannot look like another.
func visible(command string) string {
	var b strings.Builder
	for _, r := range command {
		if r == '\n' || unicode.IsPrint(r) {
			b.WriteRune(r)
		} else if r == '\t' {
			b.WriteString(`\t`)
		} else {
			fmt.Fprintf(&b, `\u{%x}`, r)
		}
	}
	return b.String()
}
