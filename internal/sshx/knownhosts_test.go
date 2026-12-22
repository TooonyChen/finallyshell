package sshx

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finallyshell/internal/config"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func hostTestKey(t *testing.T) ssh.PublicKey {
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

func hostTestFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "主机密钥", "known_hosts")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func hostTestRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestHostKeyRefresh(t *testing.T) {
	old, newKey, other := hostTestKey(t), hostTestKey(t), hostTestKey(t)
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	for _, tc := range []struct {
		name, hostname, pattern, preserved string
	}{
		{"hostname", "server.example:22", "server.example", ""},
		{"ipv4", "127.0.0.1:22", "127.0.0.1", ""},
		{"ipv6", "[::1]:22", "[::1]", ""},
		{"port", "server.example:2222", "[server.example]:2222", "server.example:22"},
		{"hashed", "server.example:22", knownhosts.HashHostname("server.example"), ""},
		{"aliases", "server.example:22", "server.example,alias.example", "alias.example:22"},
		{"wildcard", "server.example:22", "*.example", "alias.example:22"},
		{"negation", "server.example:22", "!excluded.example,*.example", "alias.example:22"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unrelated := knownhosts.Line([]string{"unrelated.example"}, other) + "\r\n"
			contents := "# retain comments\r\n" + knownhosts.Line([]string{tc.pattern}, old) + "\r\n" + unrelated
			if tc.name == "port" {
				contents += knownhosts.Line([]string{"server.example"}, old) + "\n"
			}
			path := hostTestFile(t, contents)
			asked := 0
			cb, err := hostKeyCallback(Options{KnownHosts: path, AskHostKey: func(q *HostKeyQuestion) {
				asked++
				if q.Host != tc.hostname || q.File != path || q.Fingerprint != ssh.FingerprintSHA256(newKey) ||
					len(q.Previous) != 1 || q.Previous[0] != ssh.FingerprintSHA256(old) {
					t.Errorf("question: %+v", q)
				}
				if hostTestRead(t, path) != contents {
					t.Error("file changed before confirmation")
				}
				q.Answer <- true
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := cb(tc.hostname, remote, newKey); err != nil {
				t.Fatal(err)
			}
			if err := cb(tc.hostname, remote, newKey); err != nil || asked != 1 {
				t.Fatalf("reconnect: %v, questions %d", err, asked)
			}
			if err := checkKnownHost(path, tc.hostname, remote, old); err == nil {
				t.Error("old key still trusted")
			}
			if tc.preserved != "" {
				if err := checkKnownHost(path, tc.preserved, remote, old); err != nil {
					t.Errorf("shared host lost its key: %v", err)
				}
				if err := checkKnownHost(path, tc.preserved, remote, newKey); err == nil {
					t.Error("new key trusted for another host")
				}
			}
			if err := checkKnownHost(path, "unrelated.example:22", remote, other); err != nil {
				t.Errorf("unrelated host: %v", err)
			}
			if got := hostTestRead(t, path); !strings.Contains(got, unrelated) || !strings.HasPrefix(got, "# retain comments\r\n") {
				t.Error("unrelated lines changed")
			}
			if temps, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "known_hosts.*.tmp")); len(temps) != 0 {
				t.Errorf("temporary files remain: %v", temps)
			}
		})
	}
}

func TestHostKeyRejectAndNoPrompt(t *testing.T) {
	old, newKey := hostTestKey(t), hostTestKey(t)
	host := "server.example:22"
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	for _, mode := range []string{"reject", "no prompt", "revoked", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			contents := knownhosts.Line([]string{"server.example"}, old) + "\n"
			if mode == "revoked" {
				contents += "@revoked " + knownhosts.Line([]string{"server.example"}, newKey) + "\n"
			}
			path := hostTestFile(t, contents)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			asked := false
			opts := Options{KnownHosts: path, HostKeyContext: ctx}
			if mode != "no prompt" {
				opts.AskHostKey = func(q *HostKeyQuestion) {
					asked = true
					if mode == "cancel" {
						cancel()
					} else {
						q.Answer <- false
					}
				}
			}
			cb, err := hostKeyCallback(opts)
			if err != nil {
				t.Fatal(err)
			}
			err = cb(host, remote, newKey)
			var changed *HostKeyChangedError
			var revoked *knownhosts.RevokedError
			switch mode {
			case "reject":
				if !asked || !errors.Is(err, ErrHostKeyRejected) {
					t.Fatalf("reject: %v, asked %v", err, asked)
				}
			case "no prompt":
				if !errors.As(err, &changed) || changed.File != path {
					t.Fatalf("no prompt: %v", err)
				}
			case "revoked":
				if asked || !errors.As(err, &revoked) {
					t.Fatalf("revoked: %v, asked %v", err, asked)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancel: %v", err)
				}
			}
			if hostTestRead(t, path) != contents {
				t.Error("unconfirmed key changed the file")
			}
		})
	}
}

func TestHostKeyConcurrentDecision(t *testing.T) {
	old, newKey, concurrent := hostTestKey(t), hostTestKey(t), hostTestKey(t)
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	for _, initial := range []string{"unknown", "changed"} {
		for _, same := range []bool{false, true} {
			t.Run(initial+"/"+map[bool]string{false: "different", true: "same"}[same], func(t *testing.T) {
				contents := ""
				if initial == "changed" {
					contents = knownhosts.Line([]string{"server.example"}, old) + "\n"
				}
				path := hostTestFile(t, contents)
				decision := concurrent
				if same {
					decision = newKey
				}
				saved := knownhosts.Line([]string{"server.example"}, decision) + "\n"
				cb, err := hostKeyCallback(Options{KnownHosts: path, AskHostKey: func(q *HostKeyQuestion) {
					knownHostsMu.Lock()
					err := os.WriteFile(path, []byte(saved), 0o600)
					knownHostsMu.Unlock()
					if err != nil {
						t.Fatal(err)
					}
					q.Answer <- true
				}})
				if err != nil {
					t.Fatal(err)
				}
				err = cb("server.example:22", remote, newKey)
				var changed *HostKeyChangedError
				if same && err != nil || !same && !errors.As(err, &changed) {
					t.Errorf("concurrent decision: %v", err)
				}
				if hostTestRead(t, path) != saved {
					t.Error("overwrote or duplicated concurrent decision")
				}
			})
		}
	}
}

func TestHostKeyRefreshDial(t *testing.T) {
	srv := startServer(t, false)
	old := hostTestKey(t)
	path := hostTestFile(t, knownhosts.Line([]string{knownhosts.Normalize(srv.addr)}, old)+"\n")
	h := &config.Host{Addr: srv.host, Port: srv.port, User: "tester", Auth: config.AuthPassword}
	questions := 0
	opts := Options{KnownHosts: path, Password: "secret", AskHostKey: func(q *HostKeyQuestion) {
		questions++
		if len(q.Previous) != 1 || q.Previous[0] != ssh.FingerprintSHA256(old) {
			t.Errorf("missing previous key: %+v", q)
		}
		q.Answer <- true
	}}
	for range 2 {
		client, err := Dial(h, opts)
		if err != nil {
			t.Fatal(err)
		}
		ping(t, client)
		client.Close()
	}
	if questions != 1 {
		t.Errorf("questions: %d", questions)
	}
}
