package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/sshx"
)

func TestOptions(t *testing.T) {
	base := []string{"-addr", "127.0.0.1:2222", "-user", "test", "-known-hosts", "/nonexistent/known_hosts"}
	o, err := parseOptions(base, io.Discard)
	if err != nil || o.address != "127.0.0.1:2222" || o.lang != "en" {
		t.Fatalf("valid options got %+v: %v", o, err)
	}
	for _, args := range [][]string{nil, append(base, "-lang", "xx"), append(base, "-identity", "key", "-password-file", "pass"), append(base, "unexpected")} {
		if _, err := parseOptions(args, io.Discard); err == nil {
			t.Errorf("invalid options accepted: %v", args)
		}
	}
	if _, err := dial(o); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected to reject missing existing known-hosts file before dial: %v", err)
	}
}

type testedTerminal interface {
	Text() string
	Resize(cols, rows int)
	Search(string)
	Close() error
}

type fixture struct {
	o options
}

func sshFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{o: options{
		address: os.Getenv("EXPERIMENT_SSH_ADDR"), user: os.Getenv("EXPERIMENT_SSH_USER"),
		identity: os.Getenv("EXPERIMENT_SSH_KEY"), knownHosts: os.Getenv("EXPERIMENT_SSH_KNOWN_HOSTS"),
		lang: "en",
	}}
	if f.o.address == "" {
		t.Skip("set EXPERIMENT_SSH_* to a disposable loopback OpenSSH fixture")
	}
	if !strings.HasPrefix(f.o.address, "127.0.0.1:") && !strings.HasPrefix(f.o.address, "[::1]:") {
		t.Fatal("integration test only runs on a loopback server")
	}
	return f
}

func TestLiveSSH(t *testing.T) {
	f := sshFixture(t)
	c, err := dial(f.o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	var terminals [2]testedTerminal
	var send [2]func([]byte)
	for i := range terminals {
		shell, err := c.shell()
		if err != nil {
			t.Fatal(err)
		}
		owned := &closeShell{Shell: shell}
		t.Cleanup(func() { owned.Close() })
		term, write, err := probeTerminal(owned)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { term.Close() })
		terminals[i], send[i] = term, write
		term.Resize(68+i*6, 20+i*3)
		want := fmt.Sprintf("pane%d-%d-%d", i, 20+i*3, 68+i*6)
		// Format, rather than type, the marker so a shell echo can't pass the assertion.
		// Resize is asynchronous on NSGo and the server may schedule it after input.
		until := time.Now().Add(4 * time.Second)
		for !strings.Contains(term.Text(), want) && time.Now().Before(until) {
			write(fmt.Appendf(nil, "printf 'pane%%d-%%s-%%s\\n' %d $(stty size)\r", i))
			time.Sleep(80 * time.Millisecond)
		}
		if !strings.Contains(term.Text(), want) {
			t.Fatalf("pane %d: remote PTY output not found in %q", i, term.Text())
		}
	}
	if strings.Contains(terminals[0].Text(), "pane1-23-74") || strings.Contains(terminals[1].Text(), "pane0-20-68") {
		t.Fatal("shell output crossed panes")
	}

	// Do not accidentally permit trust-on-first-use while running the trial.
	keyFile, err := os.CreateTemp(t.TempDir(), "empty-known-hosts")
	if err != nil {
		t.Fatal(err)
	}
	keyFile.Close()
	f.o.knownHosts = keyFile.Name()
	if wrong, err := dial(f.o); !errors.Is(err, sshx.ErrHostKeyRejected) {
		if wrong != nil {
			wrong.Close()
		}
		t.Fatalf("untrusted SSH key: want rejection, got %v", err)
	}
}
