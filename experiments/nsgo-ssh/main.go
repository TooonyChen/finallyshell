// The standalone FinallyShell session experiment. The default is NSGo;
// the mygo build tag supplies the matched baseline. Neither is the production app.
package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/locales"

	"golang.org/x/crypto/ssh"
)

const (
	windowWidth, windowHeight = 1080, 650
	sidebarWidth              = 202
	ink                       = 0x18191c
	muted                     = 0x676b76
	chrome                    = 0xf1f2f4
	lineColor                 = 0xd6d8dd
	activeColor               = 0x245ce9
	terminalBackground        = 0x1d1f21
	terminalForeground        = 0xc7c7c7
)

type options struct {
	address, user, knownHosts, identity, passwordFile, lang string
}

type connection struct {
	*ssh.Client
	target string
	msg    locales.Messages
}

func parseOptions(args []string, dst io.Writer) (options, error) {
	var o options
	f := flag.NewFlagSet("finallyshell-ssh", flag.ContinueOnError)
	f.SetOutput(dst)
	f.StringVar(&o.address, "addr", "", "SSH address (host:port)")
	f.StringVar(&o.user, "user", "", "SSH user")
	f.StringVar(&o.knownHosts, "known-hosts", "", "file with the already-verified SSH host key (required)")
	f.StringVar(&o.identity, "identity", "", "private key file (default uses the system SSH agent)")
	f.StringVar(&o.passwordFile, "password-file", "", "read SSH password from this file, not the command line")
	f.StringVar(&o.lang, "lang", "en", "UI language: en or zh-Hans")
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if f.NArg() != 0 || o.address == "" || o.user == "" || o.knownHosts == "" {
		return o, fmt.Errorf("-addr, -user and -known-hosts are required")
	}
	if o.identity != "" && o.passwordFile != "" {
		return o, fmt.Errorf("choose either -identity or -password-file")
	}
	if o.lang != "en" && o.lang != "zh-Hans" {
		return o, fmt.Errorf("-lang must be en or zh-Hans")
	}
	return o, nil
}

func dial(o options) (*connection, error) {
	addr, portText, err := net.SplitHostPort(o.address)
	if err != nil {
		return nil, fmt.Errorf("SSH address must be host:port: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if addr == "" || err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("SSH address must have a host and a port from 1 to 65535")
	}
	info, err := os.Stat(o.knownHosts)
	if err != nil {
		return nil, fmt.Errorf("verified known-hosts file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("known-hosts must be a regular file")
	}
	host := &config.Host{Addr: addr, Port: port, User: o.user, Auth: config.AuthAgent}
	opts := sshx.Options{KnownHosts: o.knownHosts} // no trust-on-first-use during an experiment
	switch {
	case o.identity != "":
		host.Auth, host.KeyPath = config.AuthKey, o.identity
	case o.passwordFile != "":
		b, err := os.ReadFile(o.passwordFile)
		if err != nil {
			return nil, fmt.Errorf("password file: %w", err)
		}
		opts.Password = strings.TrimRight(string(b), "\r\n")
		host.Auth = config.AuthPassword
	}
	client, err := sshx.Dial(host, opts)
	if err != nil {
		return nil, err
	}
	return &connection{Client: client, target: o.user + "@" + o.address, msg: locales.In(o.lang)}, nil
}

func (c *connection) shell() (*sshx.Shell, error) {
	return sshx.OpenShell(c.Client, sshx.PTY{Term: config.DefaultTermType})
}

// closeShell may be called by either backend, and by a pending split's
// cancellation handler if its UI disappears before it accepts the shell.
type closeShell struct {
	*sshx.Shell
	once sync.Once
	err  error
}

func (s *closeShell) Close() error {
	s.once.Do(func() { s.err = s.Shell.Close() })
	return s.err
}

func shortcutModifier() string {
	if runtime.GOOS == "darwin" {
		return "mod"
	}
	return "alt"
}

func run(args []string) error {
	o, err := parseOptions(args, os.Stderr)
	if err != nil {
		return err
	}
	c, err := dial(o)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer c.Close()
	shell, err := c.shell()
	if err != nil {
		return fmt.Errorf("open SSH PTY: %w", err)
	}
	first := &closeShell{Shell: shell}
	defer first.Close()
	return showSession(c, first, o.lang)
}

func main() {
	if err := run(os.Args[1:]); err != nil && err != flag.ErrHelp {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
