package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// writeFiles writes files, by their paths in dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, data := range files {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// holds checks the files in dir, by their paths in it.
func holds(t *testing.T, what, dir string, files map[string]string) {
	t.Helper()
	for p, want := range files {
		if got, err := os.ReadFile(filepath.Join(dir, p)); err != nil || string(got) != want {
			t.Errorf("%s: %s holds %q (%v), want %q", what, p, got, err, want)
		}
	}
}

// Upload and download ask with the dialog of a move: Skip files leaves
// the files there and sends the others, Replace files replaces them,
// Cancel sends nothing; a retry does what was chosen again.
func TestTransferNameConflict(t *testing.T) {
	a, p := testApp(t)
	s, remote, tt := filesSession(t, a, p)
	local := t.TempDir()
	writeFiles(t, local, map[string]string{
		"site/index.html": "new index", "site/css/app.css": "new css", "site/fresh.txt": "fresh", "notes.txt": "new notes",
	})
	writeFiles(t, remote, map[string]string{"site/index.html": "old index", "site/old.txt": "old", "notes.txt": "old notes"})

	a.upload(s, []string{filepath.Join(local, "site"), filepath.Join(local, "notes.txt")}, remote)
	a.changed()
	p.until(t, "the question", func() bool { return a.replace != nil })
	tt.Frame()
	want := []remotefs.Taken{{Name: "site", Folder: true, FolderThere: true}, {Name: "notes.txt"}}
	if q := a.replace; !slices.Equal(q.items, want) || q.dir != remote {
		t.Fatalf("question %+v", q)
	}
	for _, text := range []string{locales.NameConflictTitle(2, remote), locales.NameConflictFolderMerges(), locales.NameConflictFile(), locales.NameConflictBody()} {
		if !tt.HasText(text) {
			t.Errorf("no %q; texts %q", text, tt.Texts())
		}
	}
	saveShot(t, tt, "transfer-conflict-upload-en.png")
	if err := tt.Click(locales.SkipFiles()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the uploads", func() bool { return len(a.transfers.jobs) == 2 && a.transfers.active() == 0 })
	for _, j := range a.transfers.jobs {
		if j.state != transferDone || j.conflict != remotefs.ConflictSkip {
			t.Fatalf("%s: state %d, %v, conflict %d", j.name(), j.state, j.err, j.conflict)
		}
	}
	skipped := map[string]string{
		"site/index.html": "old index", "site/old.txt": "old", "site/css/app.css": "new css", "site/fresh.txt": "fresh", "notes.txt": "old notes",
	}
	holds(t, "skip up", remote, skipped)
	// A site job of 13 bytes, only the new files'.
	if j := a.transfers.jobs[0]; j.total != int64(len("new css")+len("fresh")) {
		t.Errorf("site's total %d", j.total)
	}

	// Again, as the user retries it: it skips again.
	os.Remove(filepath.Join(remote, "site", "fresh.txt"))
	j := a.transfers.jobs[0]
	j.state = transferCanceled
	a.retry(j)
	a.changed()
	p.until(t, "the retry", idle(a))
	holds(t, "retry", remote, skipped)

	// Download: Cancel downloads nothing.
	writeFiles(t, p.downloads, map[string]string{"site/index.html": "mine", "notes.txt": "my notes"})
	n := len(a.transfers.jobs)
	a.download(s, []string{"site", "notes.txt"}, "")
	a.changed()
	p.until(t, "the question", func() bool { return a.replace != nil })
	tt.Frame()
	if q := a.replace; !slices.Equal(q.items, want) || q.dir != p.downloads || !tt.HasText(locales.NameConflictTitle(2, p.downloads)) {
		t.Fatalf("question %+v; texts %q", q, tt.Texts())
	}
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.replace != nil || len(a.transfers.jobs) != n {
		t.Fatalf("Cancel: question %+v, %d jobs", a.replace, len(a.transfers.jobs)-n)
	}
	// Skip files.
	a.download(s, []string{"site", "notes.txt"}, "")
	a.changed()
	p.until(t, "the question", func() bool { return a.replace != nil })
	if err := tt.Click(locales.SkipFiles()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the downloads", func() bool { return len(a.transfers.jobs) == n+2 && a.transfers.active() == 0 })
	holds(t, "skip down", p.downloads, map[string]string{
		"site/index.html": "mine", "site/old.txt": "old", "site/css/app.css": "new css", "site/fresh.txt": "fresh", "notes.txt": "my notes",
	})
	// Replace files, closing the dialog with Escape first: that is Cancel.
	a.download(s, []string{"site", "notes.txt"}, "")
	a.changed()
	p.until(t, "the question", func() bool { return a.replace != nil })
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.replace != nil || len(a.transfers.jobs) != n+2 {
		t.Fatalf("Escape: question %+v", a.replace)
	}
	a.download(s, []string{"site", "notes.txt"}, "")
	a.changed()
	p.until(t, "the question", func() bool { return a.replace != nil })
	if err := tt.Click(locales.ReplaceFiles()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the downloads", func() bool { return len(a.transfers.jobs) == n+4 && a.transfers.active() == 0 })
	holds(t, "replace down", p.downloads, map[string]string{"site/index.html": "old index", "notes.txt": "old notes", "site/fresh.txt": "fresh"})
}

// Packed transfers ask with the same dialog, and keep the answer, over
// SFTP too.
func TestArchiveNameConflict(t *testing.T) {
	a, p, s, remote, tt := archiveFixture(t)
	local := t.TempDir()
	writeFiles(t, local, map[string]string{"site/part0/sub0/file000.txt": "new", "site/new.txt": "new"})
	before, _ := os.ReadFile(filepath.Join(remote, "site", "part0", "sub0", "file000.txt"))

	a.uploadAs(s, []string{filepath.Join(local, "site")}, remote, true)
	a.changed()
	p.until(t, "the question", func() bool { return a.replace != nil })
	tt.Frame()
	if q := a.replace; !slices.Equal(q.items, []remotefs.Taken{{Name: "site", Folder: true, FolderThere: true}}) || !tt.HasText(locales.NameConflictFolderMerges()) {
		t.Fatalf("question %+v; texts %q", q, tt.Texts())
	}
	if err := tt.Click(locales.SkipFiles()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the archive upload", func() bool { return len(a.transfers.jobs) == 1 && a.transfers.active() == 0 })
	up := a.transfers.jobs[0]
	if !up.archive || up.conflict != remotefs.ConflictSkip || !errors.Is(up.err, remotefs.ErrNoShell) {
		t.Fatalf("job %+v", up)
	}
	// Over SFTP, it skips as chosen.
	a.retryOverSFTP(up)
	a.changed()
	p.until(t, "the SFTP upload", func() bool { return len(a.transfers.jobs) == 1 && a.transfers.active() == 0 })
	if j := a.transfers.jobs[0]; j.archive || j.conflict != remotefs.ConflictSkip || j.state != transferDone {
		t.Fatalf("job %+v", j)
	}
	holds(t, "skip", remote, map[string]string{"site/part0/sub0/file000.txt": string(before), "site/new.txt": "new"})

	os.MkdirAll(filepath.Join(p.downloads, "site"), 0o755)
	a.downloadFrom(s, remote, []string{"site", "notes.txt"}, "", true)
	a.changed()
	p.until(t, "the question", func() bool { return a.replace != nil })
	if q := a.replace; !slices.Equal(q.items, []remotefs.Taken{{Name: "site", Folder: true, FolderThere: true}}) {
		t.Fatalf("question %+v", q)
	}
	if err := tt.Click(locales.ReplaceFiles()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the archive download", func() bool { return len(a.transfers.jobs) == 2 && a.transfers.active() == 0 })
	if j := a.transfers.jobs[1]; !j.archive || j.conflict != remotefs.ConflictReplace {
		t.Fatalf("job %+v", j)
	}
	if got := transferErrorText(remotefs.ErrTarCannotSkip); got != locales.ArchiveCannotSkip() {
		t.Errorf("error text %q", got)
	}
}
