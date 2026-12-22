package sshx

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
)

// TestHostKeyTrustedOnce asks about a new host key once: the key
// exchanges that follow on the same connection, as a server that rekeys
// starts, and the dials made before the answer, find it in known_hosts.
func TestHostKeyTrustedOnce(t *testing.T) {
	known := filepath.Join(t.TempDir(), "known_hosts")
	var asked atomic.Int32
	opts := Options{KnownHosts: known, AskHostKey: func(q *HostKeyQuestion) {
		asked.Add(1)
		q.Answer <- true
	}}
	key := testHostKey(t)
	remote := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 22}

	first, err := hostKeyCallback(opts)
	if err != nil {
		t.Fatal(err)
	}
	// A second connection to the same host, dialed while the first one's
	// question is still open.
	second, err := hostKeyCallback(opts)
	if err != nil {
		t.Fatal(err)
	}
	for i, cb := range []ssh.HostKeyCallback{first, first, first, second} {
		if err := cb("192.0.2.1:22", remote, key); err != nil {
			t.Fatalf("key exchange %d: %v", i+1, err)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times, want once", n)
	}
	if n := knownLines(t, known); n != 1 {
		t.Errorf("known_hosts has %d lines, want 1", n)
	}
}

// TestHostKeyQuestionsAtOnce saves a key once when two connections ask
// about it at the same time and both are trusted.
func TestHostKeyQuestionsAtOnce(t *testing.T) {
	known := filepath.Join(t.TempDir(), "known_hosts")
	var both sync.WaitGroup
	both.Add(2)
	opts := Options{KnownHosts: known, AskHostKey: func(q *HostKeyQuestion) {
		both.Done()
		go func() {
			both.Wait() // both questions are open before either is answered
			q.Answer <- true
		}()
	}}
	key := testHostKey(t)
	remote := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 22}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		cb, err := hostKeyCallback(opts)
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = cb("192.0.2.1:22", remote, key)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("connection %d: %v", i+1, err)
		}
	}
	if n := knownLines(t, known); n != 1 {
		t.Errorf("known_hosts has %d lines, want 1", n)
	}
}

func testHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func knownLines(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for line := range strings.Lines(string(data)) {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}
