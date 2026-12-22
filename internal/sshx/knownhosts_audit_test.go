package sshx

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// A change during the verifier's address lookup deterministically models
// another process editing known_hosts after it has been parsed.
type hostKeyRewriteAddr struct {
	net.Addr
	rewrite func()
}

func (a hostKeyRewriteAddr) String() string {
	a.rewrite()
	return a.Addr.String()
}

func TestHostKeyRefreshExternalEdit(t *testing.T) {
	for _, shorter := range []bool{true, false} {
		t.Run(map[bool]string{true: "shorter", false: "same-line-count"}[shorter], func(t *testing.T) {
			old, newKey, other := hostTestKey(t), hostTestKey(t), hostTestKey(t)
			contents := "# original\n# second line\n" + knownhosts.Line([]string{"server.example"}, old) + "\n"
			external := knownhosts.Line([]string{"other.example"}, other) + "\n"
			if !shorter {
				external = "# external edit\n# second line\n" + knownhosts.Line([]string{"server.example"}, other) + "\n"
			}
			path := hostTestFile(t, contents)
			remote := hostKeyRewriteAddr{Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}, rewrite: func() {
				if err := os.WriteFile(path, []byte(external), 0600); err != nil {
					t.Fatal(err)
				}
			}}
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("external edit caused panic: %v", p)
				}
			}()
			if err := saveKnownHost(path, "server.example:22", remote, newKey, []string{ssh.FingerprintSHA256(old)}); !errors.Is(err, ErrKnownHostsChanged) {
				t.Errorf("external edit: got %v, want ErrKnownHostsChanged", err)
			}
			if got := hostTestRead(t, path); got != external {
				t.Errorf("external file changed: %q", got)
			}
			if files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "known_hosts.*.tmp")); err != nil || len(files) != 0 {
				t.Errorf("temporary files after failure: %v, %v", files, err)
			}
		})
	}
}

func TestHostKeyRefreshKeepsHashedHostname(t *testing.T) {
	old, newKey := hostTestKey(t), hostTestKey(t)
	path := hostTestFile(t, knownhosts.Line([]string{knownhosts.HashHostname("private.example")}, old)+"\n")
	cb, err := hostKeyCallback(Options{KnownHosts: path, AskHostKey: func(q *HostKeyQuestion) { q.Answer <- true }})
	if err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	if err := cb("private.example:22", remote, newKey); err != nil {
		t.Fatal(err)
	}
	data := hostTestRead(t, path)
	if strings.Contains(data, "private.example") || !strings.HasPrefix(data, "|1|") {
		t.Fatalf("hashed host disclosed: %q", data)
	}
	if err := cb("private.example:22", remote, newKey); err != nil {
		t.Fatal(err)
	}
}
