package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
	"unicode"

	"finallyshell/internal/config"
)

// The command's own exit statuses; any other is the remote command's.
const (
	exitUsage  = 2
	exitFailed = 255 // as ssh
)

// Main runs the command with its arguments, and returns its exit status.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	c := &command{stdin: stdin, stdout: stdout, stderr: stderr}
	if len(args) == 0 {
		io.WriteString(stdout, Help)
		return 0
	}
	name, rest := args[0], args[1:]
	switch name {
	case "-h", "--help", "help":
		io.WriteString(stdout, Help)
		return 0
	case "hosts":
		return c.hosts(rest)
	case "exec":
		return c.exec(rest)
	}
	return c.usage("unknown command %q", name)
}

type command struct {
	stdin          io.Reader
	stdout, stderr io.Writer
}

func (c *command) say(format string, args ...any) {
	fmt.Fprintf(c.stderr, "finallyshell: "+format+"\n", args...)
}

func (c *command) usage(format string, args ...any) int {
	c.say(format, args...)
	io.WriteString(c.stderr, "Run \"finallyshell --help\" for how to use it.\n")
	return exitUsage
}

func isHelp(arg string) bool { return arg == "-h" || arg == "--help" }

func (c *command) hosts(args []string) int {
	asJSON := false
	for _, a := range args {
		switch {
		case isHelp(a):
			io.WriteString(c.stdout, Help)
			return 0
		case a == "--json":
			asJSON = true
		default:
			return c.usage("hosts does not take %q", a)
		}
	}
	res, ok := c.ask(Request{Op: opHosts})
	if !ok {
		return exitFailed
	}
	if res.Code != "" {
		return c.failed(res, "")
	}
	if asJSON {
		if res.Hosts == nil {
			res.Hosts = []Host{}
		}
		enc := json.NewEncoder(c.stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if enc.Encode(res.Hosts) != nil {
			return exitFailed
		}
		return 0
	}
	writeHosts(c.stdout, res.Hosts)
	return 0
}

// writeHosts prints hosts as a table.
func writeHosts(w io.Writer, hosts []Host) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tADDRESS\tAUTH")
	for _, h := range hosts {
		addr := h.User + "@" + h.Address
		if h.Port != 22 {
			addr = h.User + "@" + net.JoinHostPort(h.Address, fmt.Sprint(h.Port))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", plain(h.ID), plain(h.Name), plain(addr), plain(h.Auth))
	}
	tw.Flush()
}

// plain is s without what would break the table or change the terminal.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, s)
}

func (c *command) exec(args []string) int {
	if len(args) > 0 && isHelp(args[0]) || len(args) == 2 && isHelp(args[1]) {
		io.WriteString(c.stdout, Help)
		return 0
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	} else if len(args) > 0 && strings.HasPrefix(args[0], "-") {
		return c.usage("exec does not take the option %q", args[0])
	}
	if len(args) == 0 || args[0] == "" {
		return c.usage("exec needs a connection and a command")
	}
	host, rest := args[0], args[1:]
	if len(rest) > 0 && rest[0] == "--" {
		rest = rest[1:]
	}
	cmd := strings.Join(rest, " ")
	if strings.TrimSpace(cmd) == "" {
		return c.usage("exec needs a command to run on %q", host)
	}
	res, ok := c.ask(Request{Op: opExec, Host: host, Command: cmd})
	if !ok {
		return exitFailed
	}
	if res.Code != "" {
		return c.failed(res, host)
	}
	return res.Status
}

// failed says why the app did not do what it was asked.
func (c *command) failed(res Result, host string) int {
	switch res.Code {
	case CodeVersion:
		c.say("this command and the running app are of different versions. Quit Finallyshell and open it again, or update it.")
	case CodeNotFound:
		c.say("no saved connection has the ID or name %q. Run \"finallyshell hosts\" for the list.", host)
	case CodeAmbiguous:
		c.say("several connections are named %q. Use the ID of one:", host)
		writeHosts(c.stderr, res.Hosts)
	case CodeDenied:
		c.say("the user denied this command in the app. Ask them before you try again.")
	case CodeTimeout:
		c.say("nobody answered in the app, so the command did not run. Ask the user to be at the computer, then try again.")
	case CodeChanged:
		c.say("the connection was changed while the app asked about it, so the command did not run. Try again.")
	case CodeConnect:
		c.say("could not connect to %q: %s", host, res.Message)
	case CodeLost:
		c.say("the connection to %q was lost before the command ended. It may still be running.", host)
	default:
		c.say("%s", res.Message)
	}
	return exitFailed
}

// ask sends req to the app and passes stdin and the output on until the
// app answers with a Result. It says itself why there is none.
func (c *command) ask(req Request) (Result, bool) {
	req.Version = Version
	path := SocketPath()
	nc, err := net.DialTimeout("unix", path, 5*time.Second)
	if err != nil {
		c.say("%s", dialProblem(err, path))
		return Result{}, false
	}
	defer nc.Close()
	if err := writeJSON(nc, frameRequest, req); err != nil {
		c.say("the app closed the connection: %v", err)
		return Result{}, false
	}
	acks := make(chan struct{}, 1)
	if req.Op == opExec {
		go c.sendStdin(nc, acks)
	}
	r := bufio.NewReaderSize(nc, 2*chunk)
	for {
		typ, data, err := readFrame(r)
		if err != nil {
			c.say("Finallyshell quit, or its command line was turned off, before it answered.")
			return Result{}, false
		}
		switch typ {
		case frameStdout:
			if _, err := c.stdout.Write(data); err != nil {
				return Result{}, false
			}
		case frameStderr:
			c.stderr.Write(data)
		case frameAck:
			select {
			case acks <- struct{}{}:
			default:
			}
		case frameNotice:
			switch Notice(data) {
			case NoticeApproval:
				c.say("waiting for the user to allow this command in the Finallyshell window...")
			case NoticeInput:
				c.say("waiting for the user to answer a question in the Finallyshell window...")
			}
		case frameResult:
			var res Result
			if err := json.Unmarshal(data, &res); err != nil {
				c.say("the app's answer makes no sense: %v", err)
				return Result{}, false
			}
			return res, true
		}
	}
}

// sendStdin sends stdin in pieces, each once the app has written the one
// before, and an empty one at its end. It is left behind, reading, when
// the remote command ends first, as the program then exits.
func (c *command) sendStdin(w io.Writer, acks <-chan struct{}) {
	buf := make([]byte, chunk)
	for {
		n, err := c.stdin.Read(buf)
		if n > 0 {
			if writeFrame(w, frameStdin, buf[:n]) != nil {
				return
			}
			<-acks
		}
		if err != nil {
			writeFrame(w, frameStdin, nil)
			return
		}
	}
}

// dialProblem says why the app's socket cannot be reached, and what to do.
func dialProblem(err error, path string) string {
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EPERM) {
		return "this process may not open Finallyshell's local socket (" + path + "). " +
			"It probably runs in a sandbox: allow access to that socket, or run the command outside the sandbox."
	}
	if !config.LoadSettings().CommandLine {
		return "the command line is turned off in Finallyshell. Ask the user to turn it on in Options > Command line."
	}
	if _, serr := os.Stat(path); errors.Is(serr, fs.ErrPermission) {
		return dialProblem(serr, path)
	}
	return "Finallyshell is not running. Ask the user to open it, then try again."
}
