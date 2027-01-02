package cli

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(args ...string) (status int, stdout, stderr string) {
	var out, err bytes.Buffer
	status = Main(args, strings.NewReader(""), &out, &err)
	return status, out.String(), err.String()
}

// Each way to ask for help prints all of it on stdout, without the app.
func TestHelp(t *testing.T) {
	t.Setenv("FINALLYSHELL_DIR", t.TempDir())
	for _, args := range [][]string{{}, {"-h"}, {"--help"}, {"help"}, {"hosts", "-h"}, {"hosts", "--help"}, {"exec", "-h"}, {"exec", "--help"}, {"exec", "web-1", "--help"}} {
		if status, out, err := run(args...); status != 0 || out != Help || err != "" {
			t.Errorf("%q: status %d, stdout %.40q, stderr %q", args, status, out, err)
		}
	}
	for _, line := range strings.Split(Help, "\n") {
		if len(line) > 80 {
			t.Errorf("over 80 columns: %q", line)
		}
	}
}

func TestUsage(t *testing.T) {
	t.Setenv("FINALLYSHELL_DIR", t.TempDir())
	for _, args := range [][]string{{"list"}, {"hosts", "--yaml"}, {"exec"}, {"exec", "web-1"}, {"exec", "web-1", " "}, {"exec", "-t", "web-1", "ls"}} {
		if status, out, err := run(args...); status != exitUsage || out != "" || !strings.Contains(err, "--help") {
			t.Errorf("%q: status %d, stdout %q, stderr %q", args, status, out, err)
		}
	}
}

func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "cli") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("FINALLYSHELL_DIR", dir)
	return dir
}

func TestNotRunning(t *testing.T) {
	dir := shortDir(t)
	if status, _, err := run("hosts"); status != exitFailed || !strings.Contains(err, "turned off") {
		t.Errorf("off: status %d, %q", status, err)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"commandLine": true}`), 0o600)
	if status, _, err := run("hosts"); status != exitFailed || !strings.Contains(err, "not running") {
		t.Errorf("not running: status %d, %q", status, err)
	}
	if msg := dialProblem(&net.OpError{Op: "dial", Err: os.ErrPermission}, "x"); !strings.Contains(msg, "sandbox") {
		t.Errorf("no permission: %q", msg)
	}
}

// A socket left by a crash is replaced; one that answers is not.
func TestListen(t *testing.T) {
	shortDir(t)
	path := SocketPath()
	answer := func(context.Context, Request, *Conn) Result {
		return Result{Hosts: []Host{{ID: "h1", Name: "a\tb\x1b"}}}
	}
	s, err := Listen(path, answer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(path, answer); err != ErrRunning {
		t.Errorf("a second one: %v", err)
	}
	if status, out, _ := run("hosts"); status != 0 || !strings.Contains(out, "a b ") {
		t.Errorf("status %d, %q", status, out)
	}
	s.Close()
	os.Remove(path)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()
	s, err = Listen(path, answer)
	if err != nil {
		t.Fatalf("after a crash: %v", err)
	}
	s.Close()
}

func TestVersionMismatch(t *testing.T) {
	shortDir(t)
	s, err := Listen(SocketPath(), func(context.Context, Request, *Conn) Result { return Result{} })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	nc, err := net.Dial("unix", SocketPath())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	writeJSON(nc, frameRequest, Request{Version: Version + 1, Op: opHosts})
	if typ, data, err := readFrame(nc); err != nil || typ != frameResult || !strings.Contains(string(data), `"version"`) {
		t.Errorf("answered %c %s %v", typ, data, err)
	}
}
