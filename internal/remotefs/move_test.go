package remotefs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// allMoved reports whether every item of res moved without an error.
func allMoved(res []MoveResult) bool {
	return !slices.ContainsFunc(res, func(r MoveResult) bool { return r.Err != nil || r.Kept })
}

func TestMove(t *testing.T) {
	c := newTestClient(t)
	dir := t.TempDir()
	at := func(p ...string) string { return filepath.Join(append([]string{dir}, p...)...) }
	for _, d := range []string{"magpie/sub", "rebel", "other/upgrade-magpie.sh"} {
		if err := os.MkdirAll(at(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, at("upgrade-magpie.sh"), []byte("new"))
	writeFile(t, at("notes.txt"), []byte("notes"))
	writeFile(t, at("rebel", "notes.txt"), []byte("old"))
	if err := os.Symlink("rebel", at("to-rebel")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(at("rebel", "magpie", "sub"), at("to-sub")); err != nil {
		t.Fatal(err)
	}

	// A folder goes into another folder, with what it holds.
	if res := Move(c, dir, []string{"magpie"}, at("rebel"), ConflictAsk); !allMoved(res) || res[0].Merged {
		t.Fatalf("move magpie: %+v", res)
	}
	if _, err := os.Stat(at("rebel", "magpie", "sub")); err != nil {
		t.Errorf("magpie's folder did not go with it: %v", err)
	}
	// Into the folder they are in, directly or through a link: nothing.
	for _, to := range []string{at("rebel"), at("to-rebel"), at("rebel", "magpie", "..")} {
		if res := Move(c, at("rebel"), []string{"magpie", "ghost"}, to, ConflictAsk); !allMoved(res) {
			t.Errorf("into %s: %+v", to, res)
		}
	}
	// Never into itself or a folder inside it, also through a link.
	for _, into := range []string{at("rebel"), at("rebel", "magpie", "sub"), at("to-sub")} {
		if res := Move(c, dir, []string{"rebel"}, into, ConflictReplace); !errors.Is(res[0].Err, ErrMoveIntoItself) {
			t.Errorf("rebel into %s: %+v", into, res)
		}
	}
	// A taken name: refused when asking, the others go.
	writeFile(t, at("a.txt"), []byte("a"))
	res := Move(c, dir, []string{"notes.txt", "a.txt"}, at("to-rebel"), ConflictAsk)
	var exists *ExistsError
	if !errors.As(res[0].Err, &exists) || exists.Folders || res[1].Err != nil {
		t.Fatalf("onto a taken name: %+v", res)
	}
	if got, _ := os.ReadFile(at("rebel", "notes.txt")); string(got) != "old" {
		t.Errorf("a refused move changed the file there: %q", got)
	}
	if _, err := os.Stat(at("rebel", "a.txt")); err != nil {
		t.Errorf("a.txt did not move: %v", err)
	}
	// Skipped: both stay, and it is not an error.
	res = Move(c, dir, []string{"notes.txt"}, at("to-rebel"), ConflictSkip)
	if r := res[0]; r.Err != nil || !r.Kept || r.Merged || r.Moved() || r.Gone() {
		t.Fatalf("skip notes.txt: %+v", res)
	}
	if got, _ := os.ReadFile(at("rebel", "notes.txt")); string(got) != "old" {
		t.Errorf("skipping changed the file there: %q", got)
	}
	if res := Move(c, dir, []string{"notes.txt"}, at("to-rebel"), ConflictReplace); !allMoved(res) {
		t.Fatalf("replace notes.txt: %+v", res)
	}
	if got, _ := os.ReadFile(at("rebel", "notes.txt")); string(got) != "notes" {
		t.Errorf("rebel/notes.txt holds %q", got)
	}
	if _, err := os.Lstat(at("notes.txt")); !os.IsNotExist(err) {
		t.Errorf("notes.txt is still there: %v", err)
	}
	// A file over a folder, and a folder over a file: refused even with
	// replace.
	os.WriteFile(at("other", "rebel"), []byte("a file"), 0o644)
	res = Move(c, dir, []string{"upgrade-magpie.sh", "rebel"}, at("other"), ConflictReplace)
	var folder *FolderExistsError
	if !errors.As(res[0].Err, &folder) || folder.Name != "upgrade-magpie.sh" || !errors.As(res[1].Err, &folder) || folder.Name != "rebel" {
		t.Errorf("over a folder: %+v", res)
	}
	if got, _ := os.ReadFile(at("upgrade-magpie.sh")); string(got) != "new" {
		t.Errorf("upgrade-magpie.sh holds %q", got)
	}
	if got, _ := os.ReadFile(at("other", "rebel")); string(got) != "a file" {
		t.Errorf("other/rebel holds %q", got)
	}
	// A link moves as a link.
	if res := Move(c, dir, []string{"to-sub"}, at("other"), ConflictAsk); !allMoved(res) {
		t.Fatal(res)
	}
	if fi, err := os.Lstat(at("other", "to-sub")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link: %v %v", fi, err)
	}
	res = Move(c, dir, []string{"ghost", "..", "x/y"}, at("other"), ConflictAsk)
	if !errors.Is(res[0].Err, os.ErrNotExist) || !errors.Is(res[1].Err, ErrBadName) || !errors.Is(res[2].Err, ErrBadName) {
		t.Errorf("bad names: %+v", res)
	}
}

// mergeTree makes release/assets and www/assets, two folders of the
// same name to merge, in a new folder, and returns a function that
// gives paths in it.
func mergeTree(t *testing.T) func(...string) string {
	t.Helper()
	dir := t.TempDir()
	at := func(p ...string) string { return filepath.Join(append([]string{dir}, p...)...) }
	for p, data := range map[string]string{
		"release/assets/app.css":        "new css",
		"release/assets/logo.png":       "new logo",
		"release/assets/img/a.png":      "a",
		"release/assets/img/same.png":   "new same",
		"release/assets/fonts/f.woff":   "font",
		"release/assets/deep/x/y/z.txt": "z",
		"www/assets/logo.png":           "old logo",
		"www/assets/keep.txt":           "keep",
		"www/assets/img/b.png":          "b",
		"www/assets/img/same.png":       "old same",
		"www/assets/deep/x/old.txt":     "old",
	} {
		writeFile(t, at(p), []byte(data))
	}
	return at
}

// tree lists the files under dir, with their contents, by their paths
// from it.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			got[rel] = "-> " + target
		case d.IsDir():
			got[rel+"/"] = ""
		default:
			data, _ := os.ReadFile(p)
			got[rel] = string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func sameMap(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s: %s holds %q (there %v), want %q", what, k, g, ok, v)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s: %s should not be there", what, k)
		}
	}
}

// Replace merges a folder into the one of the same name: what is only
// in either stays or arrives, files of the same name are replaced, and
// the folder moved is gone once empty.
func TestMoveMergeReplace(t *testing.T) {
	c := newTestClient(t)
	at := mergeTree(t)
	res := Move(c, at("release"), []string{"assets"}, at("www"), ConflictAsk)
	var exists *ExistsError
	if !errors.As(res[0].Err, &exists) || !exists.Folders {
		t.Fatalf("asking: %+v", res)
	}
	res = Move(c, at("release"), []string{"assets"}, at("www"), ConflictReplace)
	if r := res[0]; r.Err != nil || !r.Merged || r.Kept || !r.Gone() || !r.Moved() {
		t.Fatalf("merge: %+v", res)
	}
	sameMap(t, "www", tree(t, at("www")), map[string]string{
		"./": "", "assets/": "", "assets/img/": "", "assets/fonts/": "", "assets/deep/": "", "assets/deep/x/": "", "assets/deep/x/y/": "",
		"assets/app.css": "new css", "assets/logo.png": "new logo", "assets/keep.txt": "keep",
		"assets/img/a.png": "a", "assets/img/b.png": "b", "assets/img/same.png": "new same",
		"assets/fonts/f.woff": "font", "assets/deep/x/y/z.txt": "z", "assets/deep/x/old.txt": "old",
	})
	sameMap(t, "release", tree(t, at("release")), map[string]string{"./": ""})
}

// Skip merges the same way and leaves the files of the same name on
// both sides; the folders that hold them stay where they were.
func TestMoveMergeSkip(t *testing.T) {
	c := newTestClient(t)
	at := mergeTree(t)
	res := Move(c, at("release"), []string{"assets"}, at("www"), ConflictSkip)
	if r := res[0]; r.Err != nil || !r.Merged || !r.Kept || r.Gone() || !r.Moved() {
		t.Fatalf("merge: %+v", res)
	}
	sameMap(t, "www", tree(t, at("www")), map[string]string{
		"./": "", "assets/": "", "assets/img/": "", "assets/fonts/": "", "assets/deep/": "", "assets/deep/x/": "", "assets/deep/x/y/": "",
		"assets/app.css": "new css", "assets/logo.png": "old logo", "assets/keep.txt": "keep",
		"assets/img/a.png": "a", "assets/img/b.png": "b", "assets/img/same.png": "old same",
		"assets/fonts/f.woff": "font", "assets/deep/x/y/z.txt": "z", "assets/deep/x/old.txt": "old",
	})
	sameMap(t, "release", tree(t, at("release")), map[string]string{
		"./": "", "assets/": "", "assets/img/": "",
		"assets/logo.png": "new logo", "assets/img/same.png": "new same",
	})
	// Again: nothing left to move.
	res = Move(c, at("release"), []string{"assets"}, at("www"), ConflictSkip)
	if r := res[0]; r.Err != nil || !r.Merged || !r.Kept {
		t.Fatalf("again: %+v", res)
	}
	if got := tree(t, at("release")); len(got) != 5 {
		t.Errorf("release: %q", got)
	}
}

// Links are not folders, on either side: nothing merges into or from
// one. A folder and a file never replace each other inside a merge
// either: they stay, the rest goes, and the first is reported.
func TestMoveMergeLinksAndErrors(t *testing.T) {
	c := newTestClient(t)
	at := mergeTree(t)
	os.MkdirAll(at("elsewhere"), 0o755)
	writeFile(t, at("release", "logs", "today.log"), []byte("today"))
	os.Symlink(at("elsewhere"), at("www", "logs"))
	writeFile(t, at("release", "assets", "zz-file-here"), []byte("a file"))
	writeFile(t, at("www", "assets", "zz-file-here", "in.txt"), []byte("in a folder"))
	os.Symlink(at("elsewhere"), at("release", "assets", "a-link"))
	os.MkdirAll(at("www", "assets", "a-link"), 0o755)
	os.RemoveAll(at("release", "assets", "deep", "x", "y"))
	writeFile(t, at("release", "assets", "deep", "x", "y"), []byte("y as a file"))
	os.MkdirAll(at("www", "assets", "deep", "x", "y"), 0o755)

	res := Move(c, at("release"), []string{"logs", "assets"}, at("www"), ConflictReplace)
	var folder *FolderExistsError
	if !errors.As(res[0].Err, &folder) || folder.Name != "logs" || res[0].Merged {
		t.Errorf("onto a link to a folder: %+v", res[0])
	}
	if !errors.As(res[1].Err, &folder) || !res[1].Merged || res[1].Gone() || res[1].Moved() {
		t.Fatalf("assets: %+v", res[1])
	}
	// The first in the order the server lists them.
	if n := folder.Name; n != "assets/a-link" && n != "assets/deep/x/y" && n != "assets/zz-file-here" {
		t.Errorf("reported %q", n)
	}
	if entries, _ := os.ReadDir(at("elsewhere")); len(entries) != 0 {
		t.Errorf("merged into a link's folder: %v", entries)
	}
	got := tree(t, at("www"))
	for p, want := range map[string]string{
		"assets/app.css": "new css", "assets/logo.png": "new logo", "assets/img/same.png": "new same",
		"assets/zz-file-here/in.txt": "in a folder", "assets/a-link/": "", "assets/deep/x/y/": "", "logs": "-> " + at("elsewhere"),
	} {
		if got[p] != want {
			t.Errorf("www/%s: %q, want %q", p, got[p], want)
		}
	}
	sameMap(t, "release", tree(t, at("release")), map[string]string{
		"./": "", "logs/": "", "logs/today.log": "today", "assets/": "", "assets/deep/": "", "assets/deep/x/": "",
		"assets/zz-file-here": "a file", "assets/a-link": "-> " + at("elsewhere"), "assets/deep/x/y": "y as a file",
	})

	// A link to a folder moved onto a folder of its name.
	os.Symlink(at("elsewhere"), at("release", "img"))
	res = Move(c, at("release"), []string{"img"}, at("www", "assets"), ConflictSkip)
	if !errors.As(res[0].Err, &folder) || folder.Name != "img" {
		t.Errorf("a link onto a folder: %+v", res)
	}
}

// A folder whose namesake there is inside it through links is not
// merged into it.
func TestMoveMergeIntoItself(t *testing.T) {
	c := newTestClient(t)
	dir := t.TempDir()
	at := func(p ...string) string { return filepath.Join(append([]string{dir}, p...)...) }
	writeFile(t, at("rebel", "inner", "rebel", "old.txt"), []byte("old"))
	writeFile(t, at("rebel", "new.txt"), []byte("new"))
	os.Symlink(at("rebel", "inner"), at("link"))
	before := tree(t, dir)
	for _, mode := range []Conflict{ConflictAsk, ConflictReplace, ConflictSkip} {
		res := Move(c, dir, []string{"rebel"}, at("link"), mode)
		if !errors.Is(res[0].Err, ErrMoveIntoItself) || res[0].Merged {
			t.Errorf("mode %d: %+v", mode, res)
		}
	}
	sameMap(t, "after", tree(t, dir), before)
	if !strings.Contains((&FolderExistsError{"x"}).Error(), "never replace") {
		t.Error((&FolderExistsError{"x"}).Error())
	}
}
