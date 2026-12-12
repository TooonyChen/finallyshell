package sshx

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func genPubKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestReplaceKnownHost(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "known_hosts")

	oldKey := genPubKey(t)
	newKey := genPubKey(t)
	otherKey := genPubKey(t)

	addr := "127.0.0.1:2222"
	norm := knownhosts.Normalize(addr)
	hashed := knownhosts.HashHostname(norm)

	initial := strings.Join([]string{
		"# comment kept",
		knownhosts.Line([]string{"other.example", norm}, oldKey) + " keep-peer",
		knownhosts.Line([]string{hashed}, oldKey),
		knownhosts.Line([]string{"keep.example"}, otherKey),
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	cb, err := hostKeyCallback(Options{KnownHosts: path})
	if err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}
	err = cb(addr, remote, newKey)
	var changed *HostKeyChangedError
	if !errors.As(err, &changed) {
		t.Fatalf("expected HostKeyChangedError, got %v", err)
	}
	if changed.Host != addr || changed.File != path || changed.KeyType != newKey.Type() ||
		changed.Fingerprint != ssh.FingerprintSHA256(newKey) ||
		changed.OldFingerprint != ssh.FingerprintSHA256(oldKey) {
		t.Fatalf("unexpected HostKeyChangedError: %+v", changed)
	}

	if err := ReplaceKnownHost(changed); err != nil {
		t.Fatal(err)
	}

	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(updated)
	if !strings.Contains(text, "# comment kept") {
		t.Errorf("comment lost:\n%s", text)
	}
	if !strings.Contains(text, "other.example ") || !strings.Contains(text, "keep-peer") {
		t.Errorf("peer host on shared line lost:\n%s", text)
	}
	if strings.Contains(text, "other.example,"+norm) {
		t.Errorf("old host still on shared line:\n%s", text)
	}
	if strings.Contains(text, hashed) {
		t.Errorf("hashed old entry still present:\n%s", text)
	}
	if !strings.Contains(text, "keep.example ") {
		t.Errorf("unrelated host lost:\n%s", text)
	}

	// Reconnecting with the replaced key now succeeds without asking.
	cb2, err := hostKeyCallback(Options{KnownHosts: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := cb2(addr, remote, newKey); err != nil {
		t.Fatalf("expected new key to be accepted after ReplaceKnownHost, got %v", err)
	}
	// A different key is still refused.
	if err := cb2(addr, remote, otherKey); !errors.As(err, &changed) {
		t.Fatalf("expected mismatch for a third key, got %v", err)
	}
}
