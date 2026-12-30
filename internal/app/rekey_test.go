package app

import (
	"bytes"
	"crypto/sha256"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"
)

// TestRekeyAfterTrustingHostKey downloads from a server that exchanges
// keys again every MiB, on the connection whose host key the user has
// just trusted: the rekeys ask nothing, and the download and the session
// go on. They used to ask about the same key again, and a Reject, Escape
// or click outside the dialog dropped the connection.
func TestRekeyAfterTrustingHostKey(t *testing.T) {
	const name, size = "release.tar.gz", 8 << 20
	home := filepath.ToSlash(t.TempDir())
	f, err := os.Create(filepath.Join(home, name))
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(f, want), rand.NewChaCha8([32]byte{1}), size); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	srv := sshtest.StartSFTPRekeying(t, home, 1<<20)
	a, p := testApp(t)
	defer a.CloseAll()
	h := &config.Host{ID: "rekey", Addr: srv.Host, Port: srv.Port, User: "tester", Auth: config.AuthPassword}
	a.hosts.Add(h)
	s := connectQuiet(t, a, p, h)
	a.changed()
	p.until(t, "SFTP", func() bool { return s.sftp != nil && !s.files.loading })

	dst := t.TempDir()
	a.download(s, []string{name}, dst)
	job := a.transfers.jobs[len(a.transfers.jobs)-1]
	a.changed()
	p.until(t, "the download", func() bool { return job.finished() || s.hostKeyQ != nil })
	if s.hostKeyQ != nil {
		t.Fatalf("a rekey asked about the trusted key %s again, %d of %d bytes done", s.hostKeyQ.Fingerprint, job.done, size)
	}
	if job.state != transferDone || s.status != statusConnected {
		t.Fatalf("transfer %v (%v), session %q", job.state, job.err, s.statusText())
	}
	data, err := os.ReadFile(filepath.Join(dst, name))
	if err != nil {
		t.Fatal(err)
	}
	if got := sha256.Sum256(data); !bytes.Equal(got[:], want.Sum(nil)) {
		t.Fatal("the downloaded file differs")
	}
}
