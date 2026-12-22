package sshx

import (
	"net"
	"os"
	"testing"

	"golang.org/x/crypto/ssh/knownhosts"
)

func TestHostKeyRefreshLockedFileWindows(t *testing.T) {
	old, newKey := hostTestKey(t), hostTestKey(t)
	contents := knownhosts.Line([]string{"server.example"}, old) + "\n"
	path := hostTestFile(t, contents)
	cb, err := hostKeyCallback(Options{KnownHosts: path, AskHostKey: func(q *HostKeyQuestion) { q.Answer <- true }})
	if err != nil {
		t.Fatal(err)
	}
	// Windows cannot replace a file held open without delete sharing.
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	if err := cb("server.example:22", remote, newKey); err == nil {
		t.Fatal("replaced a locked file")
	}
	if hostTestRead(t, path) != contents {
		t.Fatal("failed replacement changed the saved key")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cb("server.example:22", remote, newKey); err != nil {
		t.Fatalf("replacement after unlock: %v", err)
	}
}
