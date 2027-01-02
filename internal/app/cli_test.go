package app

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/cli"
	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// cliApp is an app listening for the finallyshell command, with the host
// web-1 on an SSH server of the test's, which it trusts, its password
// stored.
func cliApp(t *testing.T) (*App, *fakePlatform, *sshtest.Server, *config.Host) {
	t.Helper()
	srv := sshtest.Start(t)
	srv.RunExec(func(command string, ch ssh.Channel) int {
		switch command {
		case "cat":
			io.Copy(ch, ch)
		case "fail":
			io.WriteString(ch.Stderr(), "no such thing\n")
			return 42
		case "hang":
			io.Copy(io.Discard, ch)
		default:
			fmt.Fprintf(ch, "ran %s\n", command)
		}
		return 0
	})
	a, p := testApp(t)
	// Not t.TempDir(): a socket's path is limited to about 100 bytes.
	dir, err := os.MkdirTemp("", "fs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("FINALLYSHELL_DIR", dir)
	h := addCLIHost(a, p, srv, "web-1")
	trustServer(t, srv)
	a.setCommandLine(true)
	if a.cli.err != nil {
		t.Fatal(a.cli.err)
	}
	t.Cleanup(a.stopCommandLine)
	return a, p, srv, h
}

func addCLIHost(a *App, p *fakePlatform, srv *sshtest.Server, name string) *config.Host {
	h := &config.Host{ID: config.NewHostID(), Name: name, Addr: srv.Host, Port: srv.Port, User: "root", Auth: config.AuthPassword}
	a.hosts.Add(h)
	p.SecretSet(hostSecretKey(h.ID, secretPassword), sshtest.Password)
	return h
}

// trustServer has srv's host key in known_hosts.
func trustServer(t *testing.T, srv *sshtest.Server) {
	t.Helper()
	var line string
	c, err := ssh.Dial("tcp", srv.Addr(), &ssh.ClientConfig{User: "root", Auth: []ssh.AuthMethod{ssh.Password(sshtest.Password)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			line = fmt.Sprintf("[%s]:%d %s", srv.Host, srv.Port, ssh.MarshalAuthorizedKey(key))
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	f, err := os.OpenFile(filepath.Join(config.Dir(), "known_hosts"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	io.WriteString(f, line)
}

// cliCall is the finallyshell command running with args.
type cliCall struct {
	out, err bytes.Buffer // to read once it is done
	status   int
	done     chan struct{}
}

func callCLI(stdin string, args ...string) *cliCall {
	c := &cliCall{done: make(chan struct{})}
	go func() {
		defer close(c.done)
		c.status = cli.Main(args, strings.NewReader(stdin), &c.out, &c.err)
	}()
	return c
}

func (c *cliCall) ended() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// want waits for c to end, and checks its exit status and that its
// outputs hold out and err.
func (c *cliCall) want(t *testing.T, p *fakePlatform, status int, out, err string) {
	t.Helper()
	p.until(t, "the command to end", c.ended)
	if c.status != status || !strings.Contains(c.out.String(), out) || !strings.Contains(c.err.String(), err) {
		t.Errorf("status %d, stdout %q, stderr %q; want %d, %q, %q", c.status, &c.out, &c.err, status, out, err)
	}
}

// clickCLI answers the question showing with the button of label.
func clickCLI(t *testing.T, a *App, p *fakePlatform, label string) {
	t.Helper()
	p.until(t, "a question", func() bool { return a.windowOpen(WindowCLI) && p.windows[WindowCLI] != nil })
	tt := p.show(t, WindowCLI)
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
}

func TestCLIOffByDefault(t *testing.T) {
	a, p := testApp(t)
	a.StartCommandLine()
	if a.cli.server != nil {
		t.Fatal("it listens with the option off")
	}
	callCLI("", "hosts").want(t, p, 255, "", "turned off")
	callCLI("", "exec", "web-1", "ls").want(t, p, 255, "", "turned off")
}

func TestCLIHosts(t *testing.T) {
	a, p, srv, h := cliApp(t)
	h.Notes = "the root password is hunter2"
	gone := addCLIHost(a, p, srv, "gone")
	a.hosts.SoftDelete(gone.ID, time.Now())
	a.passwords[h.ID] = sshtest.Password

	table := callCLI("", "hosts")
	table.want(t, p, 0, "web-1", "")
	list := callCLI("", "hosts", "--json")
	list.want(t, p, 0, "", "")
	var got []map[string]any
	if err := json.Unmarshal(list.out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["id"] != h.ID || got[0]["name"] != "web-1" || got[0]["port"] != float64(srv.Port) || got[0]["auth"] != "password" {
		t.Errorf("hosts %v", got)
	}
	for _, c := range []*cliCall{table, list} {
		if s := c.out.String(); strings.Contains(s, "hunter2") || strings.Contains(s, sshtest.Password) || strings.Contains(s, "gone") {
			t.Errorf("lists what it must not: %s", s)
		}
	}
	if a.windowOpen(WindowCLI) {
		t.Error("listing asked the user")
	}
}

func TestCLIAllowOnce(t *testing.T) {
	a, p, _, _ := cliApp(t)
	c := callCLI("", "exec", "web-1", "uptime", "-p")
	clickCLI(t, a, p, locales.CliAllowOnce())
	c.want(t, p, 0, "ran uptime -p\n", "waiting for the user")
	if a.windowOpen(WindowCLI) {
		t.Error("the window stays open")
	}
	// The next one asks again.
	c = callCLI("", "exec", "web-1", "ls")
	clickCLI(t, a, p, locales.CliDeny())
	c.want(t, p, 255, "", "denied")
}

func TestCLIStreamsAndStatus(t *testing.T) {
	a, p, _, h := cliApp(t)
	big := strings.Repeat("0123456789abcdef\x00\xff", 40_000) // many pieces, not text
	c := callCLI(big, "exec", h.ID, "cat")
	clickCLI(t, a, p, locales.CliAllowAlways())
	c.want(t, p, 0, "", "")
	if c.out.String() != big {
		t.Errorf("%d bytes came back of %d, or others", c.out.Len(), len(big))
	}
	c = callCLI("", "exec", "web-1", "fail")
	c.want(t, p, 42, "", "no such thing\n")
	if s := c.err.String(); s != "no such thing\n" {
		t.Errorf("stderr %q: it asked, or said something itself", s)
	}
}

func TestCLIAllowedUntilChanged(t *testing.T) {
	a, p, _, h := cliApp(t)
	c := callCLI("", "exec", "web-1", "one")
	clickCLI(t, a, p, locales.CliAllowAlways())
	c.want(t, p, 0, "ran one", "")

	// Edited since: it asks again.
	h.User = "admin"
	c = callCLI("", "exec", "web-1", "two")
	clickCLI(t, a, p, locales.CliDeny())
	c.want(t, p, 255, "", "denied")

	// Back as it was, it is allowed, until the option is turned off.
	h.User = "root"
	callCLI("", "exec", "web-1", "three").want(t, p, 0, "ran three", "")
	a.setCommandLine(false)
	callCLI("", "exec", "web-1", "four").want(t, p, 255, "", "turned off")
	a.setCommandLine(true)
	c = callCLI("", "exec", "web-1", "five")
	clickCLI(t, a, p, locales.CliDeny())
	c.want(t, p, 255, "", "denied")
}

func TestCLIChangedWhileAsking(t *testing.T) {
	a, p, _, h := cliApp(t)
	c := callCLI("", "exec", "web-1", "ls")
	p.until(t, "a question", func() bool { return a.windowOpen(WindowCLI) })
	h.Addr = "192.0.2.1"
	clickCLI(t, a, p, locales.CliAllowAlways())
	c.want(t, p, 255, "", "was changed")
	if len(a.cli.allowed) != 0 {
		t.Error("what the user did not see is allowed")
	}
}

func TestCLITimeoutAndClosing(t *testing.T) {
	a, p, _, _ := cliApp(t)
	a.cli.timeout = 50 * time.Millisecond
	callCLI("", "exec", "web-1", "ls").want(t, p, 255, "", "nobody answered")
	a.cli.timeout = 0
	c := callCLI("", "exec", "web-1", "ls")
	p.until(t, "a question", func() bool { return a.windowOpen(WindowCLI) })
	// Hiding to the tray leaves the question up; closing it denies.
	a.closeWindows()
	if !a.windowOpen(WindowCLI) {
		t.Fatal("hiding the main window took the question away")
	}
	p.userClose(WindowCLI)
	c.want(t, p, 255, "", "denied")
}

func TestCLIQuestionsOneAtATime(t *testing.T) {
	a, p, srv, _ := cliApp(t)
	addCLIHost(a, p, srv, "db-1")
	waiting := func(n int) {
		p.until(t, fmt.Sprintf("%d questions", n), func() bool { return len(a.cli.asks) == n })
	}
	one := callCLI("", "exec", "web-1", "one")
	waiting(1)
	two := callCLI("", "exec", "db-1", "two")
	waiting(2)
	three := callCLI("", "exec", "web-1", "three")
	waiting(3)
	// Allowing web-1 for good answers its other question too.
	clickCLI(t, a, p, locales.CliAllowAlways())
	one.want(t, p, 0, "ran one", "")
	three.want(t, p, 0, "ran three", "")
	if two.ended() || !a.windowOpen(WindowCLI) {
		t.Fatal("db-1's question is gone")
	}
	// Closing the window denies the one it shows, and the next opens it.
	four := callCLI("", "exec", "db-1", "four")
	waiting(2)
	p.userClose(WindowCLI)
	two.want(t, p, 255, "", "denied")
	clickCLI(t, a, p, locales.CliAllowOnce())
	four.want(t, p, 0, "ran four", "")
}

func TestCLINames(t *testing.T) {
	a, p, srv, h := cliApp(t)
	callCLI("", "exec", "nowhere", "ls").want(t, p, 255, "", `no saved connection has the ID or name "nowhere"`)
	twin := addCLIHost(a, p, srv, "web-1")
	c := callCLI("", "exec", "web-1", "ls")
	c.want(t, p, 255, "", "several connections")
	if s := c.err.String(); !strings.Contains(s, h.ID) || !strings.Contains(s, twin.ID) {
		t.Errorf("does not list the IDs: %s", s)
	}
}

// A password that is not stored is asked for in the app, and asked for
// again when the server refuses it.
func TestCLIAsksPassword(t *testing.T) {
	a, p, srv, h := cliApp(t)
	p.SecretDelete(hostSecretKey(h.ID, secretPassword))
	c := callCLI("", "exec", "web-1", "ls")
	clickCLI(t, a, p, locales.CliAllowOnce())
	enter := func(pw string) {
		t.Helper()
		p.until(t, "the prompt", func() bool { return a.cli.win.pwOpen })
		a.cli.win.pwText = pw
		clickCLI(t, a, p, locales.Connect())
	}
	enter("wrong")
	p.until(t, "the password refused", func() bool { return a.cli.win.pwErr != nil })
	enter(sshtest.Password)
	c.want(t, p, 0, "ran ls", "answer a question")
	p.until(t, "the password stored", a.secrets.queue.idle)
	if v, _, _ := p.SecretGet(hostSecretKey(h.ID, secretPassword)); v != sshtest.Password {
		t.Errorf("stored %q", v)
	}
	if strings.Contains(c.err.String(), sshtest.Password) {
		t.Error("the command was told the password")
	}

	// Canceling the prompt is a denial.
	delete(a.passwords, h.ID)
	c = callCLI("", "exec", "web-1", "ls")
	clickCLI(t, a, p, locales.CliAllowOnce())
	p.until(t, "the prompt", func() bool { return a.cli.win.pwOpen })
	clickCLI(t, a, p, locales.Cancel())
	c.want(t, p, 255, "", "denied")
	_ = srv
}

func TestCLIAsksHostKey(t *testing.T) {
	a, p, _, _ := cliApp(t)
	known := filepath.Join(config.Dir(), "known_hosts")
	os.Remove(known)
	hostKeyAsked := func() bool { q := a.cliAsked(); return q != nil && q.hostKey != nil }
	c := callCLI("", "exec", "web-1", "ls")
	clickCLI(t, a, p, locales.CliAllowOnce())
	p.until(t, "the host key", hostKeyAsked)
	clickCLI(t, a, p, locales.Reject())
	c.want(t, p, 255, "", locales.ErrHostKeyRejected())

	c = callCLI("", "exec", "web-1", "ls")
	clickCLI(t, a, p, locales.CliAllowOnce())
	p.until(t, "the host key", hostKeyAsked)
	clickCLI(t, a, p, locales.TrustAndConnect())
	c.want(t, p, 0, "ran ls", "")
}

func TestCLIThroughJumpHost(t *testing.T) {
	a, p, srv, h := cliApp(t)
	jump := startJumpSSH(t)
	j := &config.Host{ID: config.NewHostID(), Name: "jump", Addr: jump.host, Port: jump.port, User: "root", Auth: config.AuthPassword}
	a.hosts.Add(j)
	a.passwords[j.ID] = "secret"
	h.Proxy = &config.ProxyConfig{Kind: config.ProxyJump, JumpHost: j.ID}
	c := callCLI("", "exec", "web-1", "ls")
	clickCLI(t, a, p, locales.CliAllowOnce())
	p.until(t, "the jump host's key", func() bool { q := a.cliAsked(); return q != nil && q.hostKey != nil })
	if jump.open.Load() != 0 {
		t.Error("logged in to the jump host before its key was trusted")
	}
	clickCLI(t, a, p, locales.TrustAndConnect())
	c.want(t, p, 0, "ran ls", "")
	p.until(t, "the connections closed", func() bool { return jump.open.Load() == 0 })
	_ = srv
}

// What goes over the socket, as the bytes are, holds no secret.
func TestCLISocketHasNoSecret(t *testing.T) {
	a, p, _, h := cliApp(t)
	a.passwords[h.ID] = sshtest.Password
	h.Notes = "hunter2"
	for _, req := range []cli.Request{
		{Version: cli.Version, Op: "hosts"},
		{Version: cli.Version, Op: "exec", Host: "web-1", Command: "ls"},
	} {
		got := make(chan []byte, 1)
		go func() {
			nc, err := net.Dial("unix", cli.SocketPath())
			if err != nil {
				got <- nil
				return
			}
			defer nc.Close()
			data, _ := json.Marshal(req)
			head := binary.BigEndian.AppendUint32([]byte{'q'}, uint32(len(data)))
			nc.Write(append(head, data...))
			all, _ := io.ReadAll(nc)
			got <- all
		}()
		if req.Op == "exec" {
			clickCLI(t, a, p, locales.CliAllowOnce())
		}
		var all []byte
		p.until(t, "the answer", func() bool {
			select {
			case all = <-got:
				return true
			default:
				return false
			}
		})
		if len(all) == 0 || bytes.Contains(all, []byte(sshtest.Password)) || bytes.Contains(all, []byte("hunter2")) {
			t.Errorf("%s answered %q", req.Op, all)
		}
	}
}

func TestCLICommandGoesAway(t *testing.T) {
	a, p, srv, _ := cliApp(t)
	dial := func(command string) net.Conn {
		t.Helper()
		nc, err := net.Dial("unix", cli.SocketPath())
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(cli.Request{Version: cli.Version, Op: "exec", Host: "web-1", Command: command})
		nc.Write(append(binary.BigEndian.AppendUint32([]byte{'q'}, uint32(len(data))), data...))
		return nc
	}
	// While it is asked about: the question goes.
	nc := dial("ls")
	p.until(t, "a question", func() bool { return a.windowOpen(WindowCLI) })
	nc.Close()
	p.until(t, "the question gone", func() bool { return !a.windowOpen(WindowCLI) })

	// While it runs: its connection closes.
	ended := make(chan struct{})
	started := make(chan struct{})
	srv.RunExec(func(_ string, ch ssh.Channel) int {
		close(started)
		io.Copy(io.Discard, ch)
		close(ended)
		return 0
	})
	nc = dial("hang")
	clickCLI(t, a, p, locales.CliAllowOnce())
	wait := func(what string, ch chan struct{}) {
		p.until(t, what, func() bool {
			select {
			case <-ch:
				return true
			default:
				return false
			}
		})
	}
	wait("the command running", started)
	nc.Close()
	wait("the command's channel closed", ended)
}

func TestCLISocketIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the folder's rights come from the user's profile")
	}
	cliApp(t)
	for path, want := range map[string]os.FileMode{cli.SocketPath(): 0o600, filepath.Dir(cli.SocketPath()): 0o700} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", path, got, want)
		}
	}
}

func TestVisibleCommand(t *testing.T) {
	got := visible("ls\t-l\nrm \u202egnp.x\r\x1b[2J é")
	if want := "ls\\t-l\nrm \\u{202e}gnp.x\\u{d}\\u{1b}[2J é"; got != want {
		t.Errorf("visible = %q, want %q", got, want)
	}
}

// TestCLIShots draws the questions' window and the Options page in both
// languages, and checks that Enter allows nothing.
func TestCLIShots(t *testing.T) {
	a, p, srv, h := cliApp(t)
	h.Addr, h.Port = "45.56.78.90", 22
	_ = srv
	p.command = "/opt/finallyshell/bin/finallyshell"
	t.Setenv("HOME", t.TempDir())
	c := callCLI("", "exec", "web-1", "docker logs --tail 100 app-web-1")
	p.until(t, "a question", func() bool { return a.windowOpen(WindowCLI) })
	a.openOptions()
	a.optionsNav.Page.Set(pageCLI)
	for _, lang := range []string{"en", "zh-Hans"} {
		p.SetLocale(lang)
		for kind, name := range map[WindowKind]string{WindowCLI: "cli-approve", WindowOptions: "cli-options"} {
			tt := p.show(t, kind)
			tt.Frame()
			saveShot(t, tt, name+"-"+lang+".png")
		}
	}
	tt := p.show(t, WindowCLI)
	tt.Key(0, ui.KeyEnter)
	if a.cliAsked() == nil {
		t.Fatal("Enter answered the question")
	}
	opts := p.show(t, WindowOptions)
	if err := opts.Click(locales.CliCopyNotes()); err != nil {
		t.Fatal(err)
	}
	if got := opts.Clipboard(); got != cli.AgentNotes {
		t.Errorf("copied %q", got)
	}
	clickCLI(t, a, p, locales.CliDeny())
	c.want(t, p, 255, "", "denied")
}

func TestCLIThroughProxy(t *testing.T) {
	a, p, _, h := cliApp(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	asked := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		req, err := http.ReadRequest(r)
		if err != nil {
			return
		}
		asked <- req.Method + " " + req.Host
		to, err := net.Dial("tcp", req.Host)
		if err != nil {
			return
		}
		defer to.Close()
		io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		go io.Copy(to, r)
		io.Copy(c, to)
	}()
	h.Proxy = &config.ProxyConfig{Kind: config.ProxyHTTP, Addr: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}
	c := callCLI("", "exec", "web-1", "ls")
	clickCLI(t, a, p, locales.CliAllowOnce())
	c.want(t, p, 0, "ran ls", "")
	select {
	case got := <-asked:
		if want := fmt.Sprintf("CONNECT %s:%d", h.Addr, h.Port); got != want {
			t.Errorf("the proxy was asked %q, want %q", got, want)
		}
	default:
		t.Error("it did not go through the proxy")
	}
}
