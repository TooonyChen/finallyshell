package remotefs

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// sides makes the tree site twice, in src and in dst, with some names on
// both sides: files, folders, a link in dst where src has a file.
func sides(t *testing.T) (src, dst string) {
	t.Helper()
	src, dst = t.TempDir(), t.TempDir()
	for p, data := range map[string]string{
		"site/index.html":   "new index",
		"site/fresh.txt":    "fresh",
		"site/css/app.css":  "new css",
		"site/css/more.css": "more",
		"site/new/n.txt":    "n",
		"site/lnk":          "new lnk",
	} {
		writeFile(t, filepath.Join(src, p), []byte(data))
	}
	for p, data := range map[string]string{
		"site/index.html":  "old index",
		"site/css/app.css": "old css",
		"site/old.txt":     "old",
		"target.txt":       "target",
	} {
		writeFile(t, filepath.Join(dst, p), []byte(data))
	}
	if err := os.Symlink(filepath.Join(dst, "target.txt"), filepath.Join(dst, "site", "lnk")); err != nil {
		t.Fatal(err)
	}
	return src, dst
}

// skipped is dst's tree after site went into it skipping the files
// there.
func skipped(dst string) map[string]string {
	return map[string]string{
		"./": "", "site/": "", "site/css/": "", "site/new/": "",
		"site/index.html": "old index", "site/css/app.css": "old css", "site/old.txt": "old",
		"site/lnk": "-> " + filepath.Join(dst, "target.txt"), "target.txt": "target",
		"site/fresh.txt": "fresh", "site/css/more.css": "more", "site/new/n.txt": "n",
	}
}

// Skip leaves the files and links there as they are, sends the others,
// and takes what it skipped off the total.
func TestUploadDownloadSkip(t *testing.T) {
	c := newTestClient(t)
	local, remote := sides(t)
	var measured, last int64
	err := Upload(context.Background(), c, filepath.Join(local, "site"), remote, ConflictSkip,
		func(n int64) { measured = n }, func(n int64) { last = n })
	if err != nil {
		t.Fatal(err)
	}
	sameMap(t, "upload", tree(t, remote), skipped(remote))
	if want := int64(len("fresh") + len("more") + len("n")); measured != want || last != want {
		t.Errorf("measured %d, progress %d, want %d", measured, last, want)
	}

	remote, local = sides(t)
	measured, last = 0, 0
	dst, err := Download(context.Background(), c, filepath.Join(remote, "site"), local, ConflictSkip,
		func(n int64) { measured = n }, func(n int64) { last = n })
	if err != nil || dst != filepath.Join(local, "site") {
		t.Fatal(dst, err)
	}
	sameMap(t, "download", tree(t, local), skipped(local))
	if want := int64(len("fresh") + len("more") + len("n")); measured != want || last != want {
		t.Errorf("measured %d, progress %d, want %d", measured, last, want)
	}

	// A single file, there already: nothing happens.
	measured = -1
	if err := Upload(context.Background(), c, filepath.Join(local, "site", "index.html"), filepath.Join(remote, "site"), ConflictSkip, func(n int64) { measured = n }, nil); err != nil || measured != 0 {
		t.Errorf("one file up: %v, measured %d", err, measured)
	}
	if _, err := Download(context.Background(), c, filepath.Join(remote, "site", "index.html"), filepath.Join(local, "site"), ConflictSkip, nil, nil); err != nil {
		t.Errorf("one file down: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(remote, "site", "index.html")); string(got) != "new index" {
		t.Errorf("remote index.html: %q", got)
	}

	// A file where a folder is, either way, still fails.
	writeFile(t, filepath.Join(local, "x", "css"), []byte("a file"))
	if err := Upload(context.Background(), c, filepath.Join(local, "x", "css"), filepath.Join(remote, "site"), ConflictSkip, nil, nil); err == nil {
		t.Error("uploaded a file onto a folder")
	}
	writeFile(t, filepath.Join(remote, "y", "css"), []byte("a file"))
	if _, err := Download(context.Background(), c, filepath.Join(remote, "y", "css"), filepath.Join(local, "site"), ConflictSkip, nil, nil); err == nil {
		t.Error("downloaded a file onto a folder")
	}
	if fi, err := os.Stat(filepath.Join(local, "site", "css")); err != nil || !fi.IsDir() {
		t.Errorf("the folder: %v", err)
	}

	// Replace, for comparison, merges and replaces.
	local, remote = sides(t)
	if err := Upload(context.Background(), c, filepath.Join(local, "site"), remote, ConflictReplace, nil, nil); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"site/index.html": "new index", "site/css/app.css": "new css", "site/old.txt": "old", "site/fresh.txt": "fresh"} {
		if got, _ := os.ReadFile(filepath.Join(remote, p)); string(got) != want {
			t.Errorf("replace: %s holds %q", p, got)
		}
	}
}

// Unpacking with skip leaves the files and links there, writes the
// others, and removes nothing to make way.
func TestExtractArchiveSkip(t *testing.T) {
	_, dst := sides(t)
	ar := func() *bytes.Buffer {
		return makeArchive(t,
			entry{name: "site/", typ: tar.TypeDir, mode: 0o755},
			entry{name: "site/index.html", typ: tar.TypeReg, body: "new index"},
			entry{name: "site/fresh.txt", typ: tar.TypeReg, body: "fresh"},
			entry{name: "site/css/", typ: tar.TypeDir, mode: 0o755},
			entry{name: "site/css/app.css", typ: tar.TypeReg, body: "new css"},
			entry{name: "site/css/more.css", typ: tar.TypeReg, body: "more"},
			entry{name: "site/new/n.txt", typ: tar.TypeReg, body: "n"},
			entry{name: "site/lnk", typ: tar.TypeSymlink, link: "index.html"},
			// The archive's own file, twice: the second replaces the first.
			entry{name: "site/twice.txt", typ: tar.TypeReg, body: "first"},
			entry{name: "site/twice.txt", typ: tar.TypeReg, body: "second"},
		)
	}
	var done int64
	if _, err := ExtractArchive(context.Background(), ar(), dst, []string{"site"}, ConflictSkip, func(n int64, _ string) { done = n }); err != nil {
		t.Fatal(err)
	}
	want := skipped(dst)
	want["site/twice.txt"] = "second"
	sameMap(t, "extract", tree(t, dst), want)
	if all := int64(len("new index fresh new css more n first second") - 6); done != all {
		t.Errorf("progress %d, want %d", done, all)
	}

	// A file where a folder goes, a folder where a file goes: it stops,
	// and nothing there is removed.
	_, dst = sides(t)
	writeFile(t, filepath.Join(dst, "site", "new"), []byte("a file"))
	_, err := ExtractArchive(context.Background(), ar(), dst, []string{"site"}, ConflictSkip, nil)
	if !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("a file where a folder goes: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dst, "site", "new")); string(got) != "a file" {
		t.Errorf("site/new: %q", got)
	}
	_, dst = sides(t)
	os.Remove(filepath.Join(dst, "site", "old.txt"))
	os.MkdirAll(filepath.Join(dst, "site", "fresh.txt"), 0o755)
	_, err = ExtractArchive(context.Background(), ar(), dst, []string{"site"}, ConflictSkip, nil)
	if !errors.Is(err, syscall.EISDIR) {
		t.Errorf("a folder where a file goes: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(dst, "site", "fresh.txt")); err != nil || !fi.IsDir() {
		t.Errorf("site/fresh.txt: %v", err)
	}
	// A link where a folder goes is not followed or removed.
	_, dst = sides(t)
	os.Symlink(t.TempDir(), filepath.Join(dst, "site", "new"))
	if _, err := ExtractArchive(context.Background(), ar(), dst, []string{"site"}, ConflictSkip, nil); err == nil {
		t.Error("no error for a link where a folder goes")
	}
	if fi, err := os.Lstat(filepath.Join(dst, "site", "new")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link: %v", err)
	}
}

// The upload script with the system's tar keeps the files there: with
// --skip-old-files, with -k where tar has only that, and where tar has
// neither it fails before it makes or writes anything.
func TestUploadScriptSkip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no sh")
	}
	realTar, err := exec.LookPath("tar")
	if err != nil {
		t.Skip("no tar")
	}
	if out, err := exec.Command(realTar, "--version").Output(); err != nil || !bytes.Contains(out, []byte("GNU tar")) {
		t.Skip("not GNU tar")
	}
	if got := uploadScript("/tmp/x y", ConflictSkip); !strings.HasSuffix(got, "mkdir -p -- '/tmp/x y' && cd '/tmp/x y' && exec tar $keep -xzof -") {
		t.Errorf("script %q", got)
	}
	// Fake tars first on PATH: one without --skip-old-files, as bsdtar or
	// BusyBox, whose -k the real tar's --skip-old-files stands for, and
	// one with neither.
	fakes := map[string]string{
		"gnu": "",
		"bsd": `for a; do case "$a" in --skip-old-files) echo "tar: unknown option" >&2; exit 1;; esac; done
set -- $(printf '%s\n' "$@" | sed 's/^-k$/--skip-old-files/')
exec ` + realTar + ` "$@"`,
		"none": `for a; do case "$a" in --skip-old-files|-k) echo "tar: unknown option" >&2; exit 1;; esac; done
exec ` + realTar + ` "$@"`,
	}
	for name, fake := range fakes {
		t.Run(name, func(t *testing.T) {
			_, remote := sides(t)
			local, _ := sides(t)
			env := os.Environ()
			if fake != "" {
				bin := t.TempDir()
				if err := os.WriteFile(filepath.Join(bin, "tar"), []byte("#!/bin/sh\n"+fake+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
				env = append(env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			}
			into := remote
			if name == "none" {
				into = filepath.Join(remote, "made")
			}
			up := exec.Command("sh", "-c", uploadScript(into, ConflictSkip))
			up.Env = env
			stdin, _ := up.StdinPipe()
			var stderr bytes.Buffer
			up.Stderr = &stderr
			if err := up.Start(); err != nil {
				t.Fatal(err)
			}
			werr := WriteArchive(context.Background(), stdin, []string{filepath.Join(local, "site")}, nil)
			stdin.Close()
			err := up.Wait()
			if name == "none" {
				if err == nil || !strings.Contains(stderr.String(), keepUnsupported) {
					t.Fatalf("no tar to keep files: %v %v %s", err, werr, stderr.Bytes())
				}
				// As UploadArchive tells it.
				tarErr := &TarError{Status: 2, Stderr: strings.TrimSpace(stderr.String())}
				if got := cannotSkip(tarErr); got != ErrTarCannotSkip {
					t.Errorf("tar's error %v", got)
				}
				if _, err := os.Lstat(into); !os.IsNotExist(err) {
					t.Errorf("made %s: %v", into, err)
				}
				return
			}
			if err != nil || werr != nil {
				t.Fatalf("tar -x: %v %v %s", err, werr, stderr.Bytes())
			}
			sameMap(t, "unpacked", tree(t, remote), skipped(remote))
		})
	}
}
