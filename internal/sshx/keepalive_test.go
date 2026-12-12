package sshx

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"

	"github.com/pkg/sftp"
)

// closed tells whether wait, a client's Wait, returns within d.
func closed(t *testing.T, wait func() error, d time.Duration) bool {
	t.Helper()
	done := make(chan struct{})
	go func() {
		wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// TestKeepAlive sends keepalives at the interval, and closes the client
// once the server leaves MaxMissed of them unanswered.
func TestKeepAlive(t *testing.T) {
	srv := sshtest.Start(t)
	client := srv.Dial(t)
	ended := make(chan struct{})
	go func() {
		KeepAlive(context.Background(), client, KeepAliveConfig{Interval: 20 * time.Millisecond, MaxMissed: 3})
		close(ended)
	}()
	waitFor(t, "keepalives", func() bool { return srv.KeepAlives() >= 3 })
	if closed(t, client.Wait, 100*time.Millisecond) {
		t.Fatal("closed while the server answers")
	}

	srv.StopAnswering()
	start := time.Now()
	if !closed(t, client.Wait, 5*time.Second) {
		t.Fatal("still open after the server stopped answering")
	}
	// Three timeouts of 20 ms, the first of which may have started.
	if d := time.Since(start); d < 40*time.Millisecond {
		t.Errorf("closed after %v, before 3 were missed", d)
	}
	<-ended
}

// TestKeepAliveEnds ends with its context, and when the client closes,
// leaving the connection as it was.
func TestKeepAliveEnds(t *testing.T) {
	srv := sshtest.Start(t)
	client := srv.Dial(t)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		KeepAlive(ctx, client, KeepAliveConfig{Interval: time.Hour})
		close(ended)
	}()
	cancel()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("did not end with its context")
	}
	if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
		t.Fatalf("connection closed: %v", err)
	}

	ended = make(chan struct{})
	go func() {
		KeepAlive(context.Background(), client, KeepAliveConfig{Interval: time.Hour})
		close(ended)
	}()
	client.Close()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("did not end with the client")
	}
}

// TestDialKeepAliveJumpHost starts the keepalive on the host's client
// and on the jump host's.
func TestDialKeepAliveJumpHost(t *testing.T) {
	jump, srv := sshtest.Start(t), sshtest.Start(t)
	jumpHost := &config.Host{ID: "j", Addr: jump.Host, Port: jump.Port, User: "j", Auth: config.AuthPassword}
	h := &config.Host{ID: "h", Addr: srv.Host, Port: srv.Port, User: "u", Auth: config.AuthPassword,
		Proxy: &config.ProxyConfig{Kind: config.ProxyJump, JumpHost: "j"}}
	var asked []string
	opts := testOptions(t, sshtest.Password, &asked)
	opts.Jump = &Hop{Host: jumpHost, Options: testOptions(t, sshtest.Password, &asked)}
	opts.KeepAlive = KeepAliveConfig{Interval: 20 * time.Millisecond}
	client, err := Dial(h, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	waitFor(t, "keepalives on both", func() bool { return jump.KeepAlives() >= 2 && srv.KeepAlives() >= 2 })

	// Replies from the destination still arrive through the jump host.
	jump.StopAnswering()
	if closed(t, client.Wait, 250*time.Millisecond) {
		t.Fatal("jump host closed while forwarding replies")
	}

	// A separate, quiet connection through the same jump host must
	// still time out. Use an echo server so it sends nothing on its own.
	echo := startEcho(t, "127.0.0.1:0")
	if echo == nil {
		t.Fatal("cannot start echo server")
	}
	conn, err := dialJump(opts.Jump, opts.KeepAlive, echo.String(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if !closed(t, func() error {
		_, err := io.Copy(io.Discard, conn)
		return err
	}, 5*time.Second) {
		t.Fatal("quiet connection still open after the jump host stopped answering")
	}
}

// A server can keep serving SFTP reads while a keepalive is outstanding.
// The connection must survive those reads and time out once they stop.
func TestKeepAliveDuringDownload(t *testing.T) {
	home := t.TempDir()
	const chunk = 32 << 10
	data := bytes.Repeat([]byte("sftp"), 16*chunk)
	if err := os.WriteFile(filepath.Join(home, "file"), data, 0600); err != nil {
		t.Fatal(err)
	}
	srv := sshtest.StartSFTP(t, filepath.ToSlash(home))
	h := &config.Host{Addr: srv.Host, Port: srv.Port, User: "tester", Auth: config.AuthPassword}
	var asked []string
	opts := testOptions(t, sshtest.Password, &asked)
	opts.KeepAlive = KeepAliveConfig{Interval: 100 * time.Millisecond}
	client, err := Dial(h, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	sc, err := sftp.NewClient(client)
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	f, err := sc.Open("file")
	if err != nil {
		t.Fatal(err)
	}

	srv.StopAnswering()
	// Read one file slowly enough to cross several keepalive timeouts.
	buf := make([]byte, chunk)
	for start := 0; start < len(data); start += chunk {
		if _, err := io.ReadFull(f, buf); err != nil {
			t.Fatalf("download stopped at %d bytes: %v", start, err)
		}
		if !bytes.Equal(buf, data[start:start+chunk]) {
			t.Fatalf("wrong data at %d", start)
		}
		time.Sleep(15 * time.Millisecond)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if srv.KeepAlives() == 0 {
		t.Fatal("no keepalive during download")
	}
	if !closed(t, client.Wait, 5*time.Second) {
		t.Fatal("client stayed open after the download went quiet")
	}
}
