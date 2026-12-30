package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// newMoveFixture is the editor's fixture with the folders magpie (with
// sub in it) and rebel beside its files, listed.
func newMoveFixture(t *testing.T) *editorFixture {
	t.Helper()
	f := newEditorFixture(t)
	for _, d := range []string{"magpie/sub", "rebel"} {
		if err := os.MkdirAll(filepath.Join(f.dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.a.openDir(f.s, f.dir)
	f.settled(t)
	f.a.changed()
	f.tt.Frame()
	return f
}

// moved waits for a move to be done and the panel to show it.
func (f *editorFixture) moved(t *testing.T) {
	t.Helper()
	f.p.until(t, "the move", func() bool { return !f.s.files.moving })
	f.settled(t)
	f.tt.Frame()
}

// centerInTree scrolls the folder tree to put the folder p in its
// middle: a drag near the tree's edges scrolls it.
func (f *editorFixture) centerInTree(t *testing.T, p string) {
	t.Helper()
	tree := &f.s.files.tree
	for i := range tree.Rows() {
		if tree.Item(i) == p {
			f.s.files.treeList.ScrollTo(i, style.Center)
			f.tt.Frame()
			f.tt.Frame()
			return
		}
	}
	t.Fatalf("%s is not in the tree", p)
}

// tableRowCenter is a point on the name of the file table's row of
// name: the tree may show the same name.
func tableRowCenter(t *testing.T, tt *ui.Tester, name string) (x, y float32) {
	t.Helper()
	row, ok := tt.AccessByRole(ui.RoleRow, name)
	if !ok {
		t.Fatalf("no row %q; texts %q", name, tt.Texts())
	}
	r := row.Bounds
	return r.X + 60, r.Y + r.H/2
}

// dragOver presses at (x0, y0) and moves the pointer to (x1, y1) in
// steps, without letting go.
func dragOver(tt *ui.Tester, x0, y0, x1, y1 float32) {
	tt.Press(pt(x0, y0), 0)
	for k := 1; k <= 4; k++ {
		s := float32(k) / 4
		tt.MoveTo(pt(x0+(x1-x0)*s, y0+(y1-y0)*s))
	}
	tt.Frame()
}

// dragRow drags the table's row of name onto the row of onto.
func (f *editorFixture) dragRow(t *testing.T, name, onto string) {
	t.Helper()
	x0, y0 := tableRowCenter(t, f.tt, name)
	x1, y1 := tableRowCenter(t, f.tt, onto)
	dragTo(f.tt, x0, y0, x1, y1)
}

func (f *editorFixture) listed(name string) bool {
	return slices.ContainsFunc(f.s.files.entries, func(e remotefs.Entry) bool { return e.Name == name })
}

// Dragging a row onto a folder row moves it there; dragging one of the
// rows chosen moves them all; the listing shows it.
func TestFileMoveToFolderRow(t *testing.T) {
	f := newMoveFixture(t)
	tt, s := f.tt, f.s
	magpie := filepath.Join(f.dir, "magpie")

	// Over the folder, before letting go: the row and the hint show
	// where it would go.
	x0, y0 := tableRowCenter(t, tt, "deploy.sh")
	x1, y1 := tableRowCenter(t, tt, "magpie")
	dragOver(tt, x0, y0, x1, y1)
	if !tt.HasText(locales.DropToMove(magpie)) || s.files.moveHint != magpie || s.files.moveRow != "magpie" {
		t.Fatalf("no hint over magpie: %q", tt.Texts())
	}
	tt.Release(pt(x1, y1))
	f.moved(t)
	if f.exists("deploy.sh") || !f.exists("magpie/deploy.sh") || f.listed("deploy.sh") {
		t.Fatalf("deploy.sh: here %v, in magpie %v, listed %v", f.exists("deploy.sh"), f.exists("magpie/deploy.sh"), f.listed("deploy.sh"))
	}
	if got := f.read(t, "magpie/deploy.sh"); got != deployScript {
		t.Errorf("magpie/deploy.sh holds %q", got)
	}
	if tt.HasText(locales.DropToMove(magpie)) {
		t.Error("the hint stays after the drop")
	}

	// Several chosen: a click, a Cmd-click and a Shift-click choose them,
	// and dragging one of them moves them all, a folder with them.
	tt.ClickAt(pt(tableRowCenter(t, tt, "app.yaml")))
	x, y := tableRowCenter(t, tt, "big.log")
	clickAtWith(tt, ui.Cmd, pt(x, y))
	x, y = tableRowCenter(t, tt, "magpie")
	clickAtWith(tt, ui.Cmd, pt(x, y))
	tt.Frame()
	want := []string{"magpie", "app.yaml", "big.log"}
	if got := s.files.chosenNames(); !slices.Equal(got, want) {
		t.Fatalf("chosen %q, want %q", got, want)
	}
	x0, y0 = tableRowCenter(t, tt, "big.log")
	x1, y1 = tableRowCenter(t, tt, "rebel")
	dragOver(tt, x0, y0, x1, y1)
	// The badge beside the pointer counts them.
	if !tt.HasText(locales.DropToMove(filepath.Join(f.dir, "rebel"))) {
		t.Fatalf("no hint over rebel: %q", tt.Texts())
	}
	saveShot(t, tt, "file-move-several-en.png")
	tt.Release(pt(x1, y1))
	f.moved(t)
	for _, n := range want {
		if f.exists(n) || !f.exists(filepath.Join("rebel", n)) || f.listed(n) {
			t.Errorf("%s: here %v, listed %v", n, f.exists(n), f.listed(n))
		}
	}
	if !f.exists("rebel/magpie/sub") || !f.exists("rebel/magpie/deploy.sh") {
		t.Error("magpie's content did not go with it")
	}
	if got := s.files.chosenNames(); len(got) != 0 {
		t.Errorf("chosen after the move %q", got)
	}
	// The tree shows the folder where it went, and not where it was.
	if subs := s.files.subdirs[f.dir]; slices.Contains(subs, magpie) || !slices.Contains(subs, filepath.Join(f.dir, "rebel")) {
		t.Errorf("tree of %s: %q", f.dir, subs)
	}

	// Files from the system's file manager dropped on a folder row still
	// upload, into the folder shown, as they did.
	local := filepath.Join(t.TempDir(), "report.txt")
	os.WriteFile(local, []byte("numbers"), 0o644)
	x, y = tableRowCenter(t, tt, "rebel")
	if !tt.DropFiles(pt(x, y), local) {
		t.Fatal("the table took no files")
	}
	f.p.until(t, "the upload", func() bool { return f.a.transfers.active() == 0 && f.exists("report.txt") })
	if s.files.moving || f.a.moveReport != nil {
		t.Error("a file drop started a move")
	}

	// A press and release without moving is a click, and a double click
	// still opens a folder.
	tt.ClickAt(pt(tableRowCenter(t, tt, "legacy.ini")))
	tt.Frame()
	if got := s.files.chosenNames(); !slices.Equal(got, []string{"legacy.ini"}) || !f.exists("legacy.ini") {
		t.Fatalf("click: chosen %q", got)
	}
	x, y = tableRowCenter(t, tt, "rebel")
	tt.ClickAt(pt(x, y))
	tt.ClickAt(pt(x, y))
	f.settled(t)
	if s.files.cwd != filepath.Join(f.dir, "rebel") {
		t.Fatalf("double click: cwd %s", s.files.cwd)
	}
}

// Dropping on a folder of the tree moves the rows there, in or out of
// the current folder; the up button takes them to the parent folder.
func TestFileMoveToTree(t *testing.T) {
	f := newMoveFixture(t)
	a, tt, s := f.a, f.tt, f.s
	os.MkdirAll(filepath.Join(f.dir, "srv", "www"), 0o755)
	a.openDir(s, filepath.Join(f.dir, "rebel"))
	f.settled(t)
	a.openDir(s, filepath.Join(f.dir, "srv"))
	f.settled(t)
	// Into rebel, from srv: a folder the table doesn't show.
	os.WriteFile(filepath.Join(f.dir, "srv", "upgrade-magpie.sh"), []byte("#!/bin/sh\n"), 0o755)
	a.openDir(s, filepath.Join(f.dir, "srv"))
	f.settled(t)
	a.changed()
	tt.Frame()
	rebel := filepath.Join(f.dir, "rebel")
	f.centerInTree(t, rebel)
	x0, y0 := tableRowCenter(t, tt, "upgrade-magpie.sh")
	x1, y1 := treeRowCenter(t, tt, rebel)
	dragOver(tt, x0, y0, x1, y1)
	if !tt.HasText(locales.DropToMove(rebel)) {
		t.Fatalf("no hint over the tree's rebel: %q", tt.Texts())
	}
	saveShot(t, tt, "file-move-tree-en.png")
	tt.Release(pt(x1, y1))
	f.moved(t)
	if !f.exists("rebel/upgrade-magpie.sh") || f.exists("srv/upgrade-magpie.sh") || f.listed("upgrade-magpie.sh") {
		t.Fatalf("upgrade-magpie.sh: in rebel %v, in srv %v", f.exists("rebel/upgrade-magpie.sh"), f.exists("srv/upgrade-magpie.sh"))
	}

	// A folder too, which the tree then shows where it went.
	www := filepath.Join(f.dir, "srv", "www")
	f.centerInTree(t, rebel)
	x0, y0 = tableRowCenter(t, tt, "www")
	x1, y1 = treeRowCenter(t, tt, rebel)
	dragTo(tt, x0, y0, x1, y1)
	f.moved(t)
	if !f.exists("rebel/www") || f.exists("srv/www") {
		t.Fatalf("www: in rebel %v, in srv %v", f.exists("rebel/www"), f.exists("srv/www"))
	}
	if slices.Contains(s.files.subdirs[filepath.Join(f.dir, "srv")], www) {
		t.Errorf("the tree still has %s", www)
	}
	f.p.until(t, "rebel's folders", func() bool {
		return slices.Contains(s.files.subdirs[rebel], filepath.Join(rebel, "www"))
	})

	// The up button: into the folder above.
	a.openDir(s, rebel)
	f.settled(t)
	a.changed()
	tt.Frame()
	up, ok := tt.AccessByRole(ui.RoleButton, locales.ParentFolder())
	if !ok {
		t.Fatal("no up button")
	}
	x0, y0 = tableRowCenter(t, tt, "upgrade-magpie.sh")
	x1, y1 = up.Bounds.X+up.Bounds.W/2, up.Bounds.Y+up.Bounds.H/2
	dragOver(tt, x0, y0, x1, y1)
	if !tt.HasText(locales.DropToMove(f.dir)) {
		t.Fatalf("no hint over the up button: %q", tt.Texts())
	}
	tt.Release(pt(x1, y1))
	f.moved(t)
	if !f.exists("upgrade-magpie.sh") || f.exists("rebel/upgrade-magpie.sh") {
		t.Fatal("the up button did not take upgrade-magpie.sh up")
	}

	// A folder of the path bar's breadcrumbs, above the current one.
	a.settings.FilePathBreadcrumbs = true
	a.openDir(s, filepath.Join(rebel, "www"))
	f.settled(t)
	os.WriteFile(filepath.Join(rebel, "www", "index.html"), nil, 0o644)
	a.openDir(s, filepath.Join(rebel, "www"))
	f.settled(t)
	a.changed()
	tt.Frame()
	crumb, ok := tt.AccessByRole(ui.RoleButton, rebel)
	if !ok {
		t.Fatalf("no breadcrumb of %s", rebel)
	}
	x0, y0 = tableRowCenter(t, tt, "index.html")
	dragTo(tt, x0, y0, crumb.Bounds.X+crumb.Bounds.W/2, crumb.Bounds.Y+crumb.Bounds.H/2)
	f.moved(t)
	if !f.exists("rebel/index.html") || f.exists("rebel/www/index.html") {
		t.Fatal("the breadcrumb did not take index.html")
	}
}

// What can't be a move does nothing: a folder onto itself or into a
// folder inside it, rows onto their own folder, a file onto a file.
func TestFileMoveRefused(t *testing.T) {
	f := newMoveFixture(t)
	a, tt, s := f.a, f.tt, f.s
	magpie, sub := filepath.Join(f.dir, "magpie"), filepath.Join(f.dir, "magpie", "sub")
	same := func(what string) {
		t.Helper()
		f.moved(t)
		if !f.exists("magpie/sub") || !f.exists("deploy.sh") || !f.exists("app.yaml") || a.moveReport != nil || a.replace != nil {
			t.Fatalf("%s changed something: report %+v, question %+v", what, a.moveReport, a.replace)
		}
	}
	// Onto itself.
	x0, y0 := tableRowCenter(t, tt, "magpie")
	dragOver(tt, x0, y0, x0+30, y0+1)
	if s.files.moveHint != "" {
		t.Errorf("magpie over itself shows %q", s.files.moveHint)
	}
	tt.Release(pt(x0+30, y0+1))
	same("magpie onto itself")
	// A file onto a file.
	f.dragRow(t, "deploy.sh", "app.yaml")
	same("deploy.sh onto app.yaml")

	// Into a folder inside it, in the tree; onto its own folder.
	s.files.tree.Open.Add(magpie)
	a.changed()
	tt.Frame()
	f.p.until(t, "magpie's folders", func() bool { return s.files.subdirs[magpie] != nil })
	tt.Frame()
	f.centerInTree(t, sub)
	x1, y1 := treeRowCenter(t, tt, sub)
	dragOver(tt, x0, y0, x1, y1)
	if s.files.moveHint != "" || tt.HasText(locales.DropToMove(sub)) {
		t.Errorf("magpie over magpie/sub shows %q", s.files.moveHint)
	}
	tt.Release(pt(x1, y1))
	same("magpie into magpie/sub")
	f.centerInTree(t, f.dir)
	x0, y0 = tableRowCenter(t, tt, "deploy.sh")
	x1, y1 = treeRowCenter(t, tt, f.dir)
	dragOver(tt, x0, y0, x1, y1)
	if s.files.moveHint != "" {
		t.Errorf("deploy.sh over its own folder shows %q", s.files.moveHint)
	}
	tt.Release(pt(x1, y1))
	same("deploy.sh onto its own folder")

	// A header drags no rows.
	hx, hy := tableRowCenter(t, tt, "magpie")
	if r, ok := tt.Find(locales.ColName()); ok {
		dragTo(tt, r.X+r.W/2, r.Y+r.H/2, hx, hy)
	}
	same("a header dragged onto magpie")

	// Without SFTP, or while a move runs, rows don't drag.
	rows := a.fileMoveRows(s)
	if rows([]int{0}) == nil {
		t.Fatal("rows don't drag")
	}
	s.files.moving = true
	if rows([]int{0}) != nil {
		t.Error("rows drag while a move runs")
	}
	s.files.moving = false
	other := &Session{}
	other.files.init()
	other.files.cwd = f.dir
	if a.fileMoveRows(other)([]int{0}) != nil {
		t.Error("rows drag without SFTP")
	}
	d := &fileMoveDrag{s: s, dir: f.dir, names: []string{"deploy.sh"}}
	if d.takes(other, magpie) || !d.takes(s, magpie) {
		t.Error("another session's panel takes the rows")
	}
}

// A taken name asks first: Cancel leaves both, Replace files replaces a
// file, Skip files leaves both; a file and a folder never replace each
// other, which the report says, and what could move moved.
func TestFileMoveConflict(t *testing.T) {
	f := newMoveFixture(t)
	a, tt, s := f.a, f.tt, f.s
	rebel := filepath.Join(f.dir, "rebel")
	os.WriteFile(filepath.Join(rebel, "app.yaml"), []byte("old: true\n"), 0o644)

	f.dragRow(t, "app.yaml", "rebel")
	f.p.until(t, "the question", func() bool { return a.replace != nil && !s.files.moving })
	tt.Frame()
	if !tt.HasText(locales.NameConflictTitle(1, rebel)) || !tt.HasText(locales.NameConflictFile()) ||
		!tt.HasText(locales.NameConflictBodyFiles()) || tt.HasText(locales.NameConflictBody()) {
		t.Fatalf("no question; texts %q", tt.Texts())
	}
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	f.moved(t)
	if a.replace != nil || a.moveReport != nil || f.read(t, "app.yaml") != appYAML || f.read(t, "rebel/app.yaml") != "old: true\n" {
		t.Fatalf("declining changed something: question %+v, report %+v", a.replace, a.moveReport)
	}

	// Skip files: both stay, and it is not a failure.
	f.dragRow(t, "app.yaml", "rebel")
	f.p.until(t, "the question", func() bool { return a.replace != nil && !s.files.moving })
	if err := tt.Click(locales.SkipFiles()); err != nil {
		t.Fatal(err)
	}
	f.moved(t)
	if a.replace != nil || a.moveReport != nil || f.read(t, "app.yaml") != appYAML || f.read(t, "rebel/app.yaml") != "old: true\n" {
		t.Fatalf("skipping changed something: question %+v, report %+v", a.replace, a.moveReport)
	}

	// Replace files, with another file beside it that moves at once.
	tt.ClickAt(pt(tableRowCenter(t, tt, "app.yaml")))
	x, y := tableRowCenter(t, tt, "legacy.ini")
	clickAtWith(tt, ui.Cmd, pt(x, y))
	f.dragRow(t, "app.yaml", "rebel")
	f.p.until(t, "the question", func() bool { return a.replace != nil && !s.files.moving })
	if !f.exists("rebel/legacy.ini") || f.exists("legacy.ini") {
		t.Error("legacy.ini, whose name is free, waited for the question")
	}
	if err := tt.Click(locales.ReplaceFiles()); err != nil {
		t.Fatal(err)
	}
	f.moved(t)
	if f.exists("app.yaml") || f.read(t, "rebel/app.yaml") != appYAML || a.moveReport != nil {
		t.Fatalf("replace: app.yaml %v; report %+v", f.exists("app.yaml"), a.moveReport)
	}

	// A folder onto a file of the same name, beside a file: the file
	// moves, the folder stays, and the report says why; nothing asks.
	os.WriteFile(filepath.Join(rebel, "magpie"), []byte("a file"), 0o644)
	tt.ClickAt(pt(tableRowCenter(t, tt, "magpie")))
	x, y = tableRowCenter(t, tt, "big.log")
	clickAtWith(tt, ui.Cmd, pt(x, y))
	f.dragRow(t, "magpie", "rebel")
	f.moved(t)
	if a.replace != nil {
		t.Fatal("asked to replace a file with a folder")
	}
	r := a.moveReport
	if r == nil || len(r.failed) != 1 || r.failed[0].name != "magpie" || r.moved != 1 {
		t.Fatalf("report %+v", r)
	}
	if !tt.HasText(locales.MoveFailedTitle(1)) || !tt.HasText(locales.MoveFolderExists("magpie")) || !tt.HasText(locales.MoveOthersMoved(1, rebel)) {
		t.Fatalf("report shows %q", tt.Texts())
	}
	if !f.exists("magpie/sub") || !f.exists("rebel/big.log") || f.exists("big.log") || f.read(t, "rebel/magpie") != "a file" {
		t.Errorf("magpie %v, big.log moved %v", f.exists("magpie/sub"), f.exists("rebel/big.log"))
	}
	saveShot(t, tt, "file-move-failed-en.png")
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.moveReport != nil {
		t.Fatal("OK left the report")
	}

	// An item gone from the server since it was listed: the others move,
	// the report says which one did not and why.
	tt.ClickAt(pt(tableRowCenter(t, tt, "deploy.sh")))
	x, y = tableRowCenter(t, tt, "a.out")
	clickAtWith(tt, ui.Cmd, pt(x, y))
	os.Remove(filepath.Join(f.dir, "a.out"))
	f.dragRow(t, "deploy.sh", "magpie")
	f.moved(t)
	if r := a.moveReport; r == nil || len(r.failed) != 1 || r.failed[0].name != "a.out" || !os.IsNotExist(r.failed[0].err) {
		t.Fatalf("report %+v", r)
	}
	if !f.exists("magpie/deploy.sh") || !tt.HasText("a.out") {
		t.Errorf("deploy.sh moved %v; texts %q", f.exists("magpie/deploy.sh"), tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.moveReport != nil {
		t.Fatal("Escape left the report")
	}
}

// mergeFixture is the move fixture with release (assets, logs and
// index.html in it) beside www, which has the same three names, the
// panel in release. assets merges, with a file of the same name in it.
func mergeFixture(t *testing.T) *editorFixture {
	t.Helper()
	f := newMoveFixture(t)
	for p, data := range map[string]string{
		"release/assets/app.css":   "new css",
		"release/assets/logo.png":  "new logo",
		"release/assets/img/a.png": "a",
		"release/logs/today.log":   "today",
		"release/index.html":       "new index",
		"release/robots.txt":       "robots",
		"www/assets/logo.png":      "old logo",
		"www/assets/keep.txt":      "keep",
		"www/logs/old.log":         "old",
		"www/index.html":           "old index",
	} {
		p = filepath.Join(f.dir, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	delete(f.s.files.subdirs, f.dir) // read again, with the new folders
	f.a.openDir(f.s, filepath.Join(f.dir, "release"))
	f.settled(t)
	f.a.changed()
	f.tt.Frame()
	return f
}

// dragAllTo chooses every row of the table and drags them onto the
// folder to of the tree, and waits for the question.
func (f *editorFixture) dragAllTo(t *testing.T, to string) {
	t.Helper()
	tt := f.tt
	names := shownNames(&f.s.files)
	tt.ClickAt(pt(tableRowCenter(t, tt, names[0])))
	for _, n := range names[1:] {
		x, y := tableRowCenter(t, tt, n)
		clickAtWith(tt, ui.Cmd, pt(x, y))
	}
	f.s.files.tree.Open.Add(f.dir)
	tt.Frame()
	f.p.until(t, "the tree", func() bool { return f.s.files.subdirs[f.dir] != nil })
	tt.Frame()
	f.centerInTree(t, to)
	x0, y0 := tableRowCenter(t, tt, names[0])
	x1, y1 := treeRowCenter(t, tt, to)
	dragTo(tt, x0, y0, x1, y1)
	f.p.until(t, "the question", func() bool { return f.a.replace != nil && !f.s.files.moving })
	tt.Frame()
}

// Folders of the same name merge: Replace files replaces the files of
// the same names in them, and the folders moved are gone once empty.
func TestFileMoveMergeReplace(t *testing.T) {
	f := mergeFixture(t)
	a, tt := f.a, f.tt
	www := filepath.Join(f.dir, "www")
	// The tree shows www/assets, which has no folders yet.
	f.s.files.tree.Open.Add(www)
	f.s.files.tree.Open.Add(filepath.Join(www, "assets"))
	f.p.until(t, "www/assets in the tree", func() bool {
		tt.Frame()
		subs, loaded := f.s.files.subdirs[filepath.Join(www, "assets")]
		return loaded && len(subs) == 0
	})
	f.dragAllTo(t, www)
	// robots.txt, whose name is free, moved before the question.
	if !f.exists("www/robots.txt") || f.exists("release/robots.txt") {
		t.Error("robots.txt waited for the question")
	}
	q := a.replace
	want := []remotefs.Taken{
		{Name: "assets", Folder: true, FolderThere: true}, {Name: "logs", Folder: true, FolderThere: true}, {Name: "index.html"},
	}
	if !slices.Equal(q.items, want) || q.dir != www {
		t.Fatalf("question %+v", q)
	}
	for _, s := range []string{locales.NameConflictTitle(3, www), locales.NameConflictFolderMerges(), locales.NameConflictFile(),
		locales.NameConflictBody(), locales.SkipFiles(), locales.ReplaceFiles(), "assets", "logs", "index.html"} {
		if !tt.HasText(s) {
			t.Errorf("no %q; texts %q", s, tt.Texts())
		}
	}
	saveShot(t, tt, "file-move-merge-en.png")
	f.p.SetLocale("zh-Hans")
	tt.Frame()
	for _, s := range []string{www + " 中已经有 3 个同名项目", "文件夹 · 将合并", "文件", "取消", "跳过同名文件", "覆盖同名文件",
		"同名文件夹会合并到已有的文件夹里。同名的文件（包括文件夹里面的）要怎么处理？"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in Chinese; texts %q", s, tt.Texts())
		}
	}
	saveShot(t, tt, "file-move-merge-zh-Hans.png")
	f.p.SetLocale("")
	tt.Frame()

	// The Enter key answers Replace files, which has the focus.
	tt.Key(0, ui.KeyEnter)
	f.moved(t)
	if a.replace != nil || a.moveReport != nil {
		t.Fatalf("question %+v, report %+v", a.replace, a.moveReport)
	}
	for p, want := range map[string]string{
		"www/assets/app.css": "new css", "www/assets/logo.png": "new logo", "www/assets/keep.txt": "keep",
		"www/assets/img/a.png": "a", "www/logs/today.log": "today", "www/logs/old.log": "old", "www/index.html": "new index",
	} {
		if got := f.read(t, p); got != want {
			t.Errorf("%s holds %q, want %q", p, got, want)
		}
	}
	for _, p := range []string{"release/assets", "release/logs", "release/index.html"} {
		if f.exists(p) {
			t.Errorf("%s is still there", p)
		}
	}
	// The tree shows the folders where they are: img, in the assets
	// there now, and no longer in release.
	release := filepath.Join(f.dir, "release")
	f.p.until(t, "the tree", func() bool {
		subs, loaded := f.s.files.subdirs[filepath.Join(www, "assets")]
		return loaded && slices.Contains(subs, filepath.Join(www, "assets", "img")) &&
			!slices.Contains(f.s.files.subdirs[release], filepath.Join(release, "assets"))
	})
	if len(f.s.files.entries) != 0 {
		t.Errorf("release lists %d items", len(f.s.files.entries))
	}
}

// Skip files merges the folders too and leaves the files of the same
// names on both sides; the folders that keep them stay where they were.
// Cancel moves none of the names taken.
func TestFileMoveMergeSkipCancel(t *testing.T) {
	f := mergeFixture(t)
	a, tt := f.a, f.tt
	www := filepath.Join(f.dir, "www")
	f.dragAllTo(t, www)
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	f.moved(t)
	if !f.exists("www/robots.txt") || a.moveReport != nil {
		t.Errorf("robots.txt moved %v; report %+v", f.exists("www/robots.txt"), a.moveReport)
	}
	for p, want := range map[string]string{"release/assets/app.css": "new css", "release/logs/today.log": "today", "release/index.html": "new index", "www/index.html": "old index"} {
		if got := f.read(t, p); got != want {
			t.Errorf("Cancel: %s holds %q", p, got)
		}
	}
	if f.exists("www/assets/app.css") {
		t.Error("Cancel merged assets")
	}

	f.dragAllTo(t, www)
	if err := tt.Click(locales.SkipFiles()); err != nil {
		t.Fatal(err)
	}
	f.moved(t)
	if a.replace != nil || a.moveReport != nil {
		t.Fatalf("question %+v, report %+v", a.replace, a.moveReport)
	}
	for p, want := range map[string]string{
		"www/assets/app.css": "new css", "www/assets/logo.png": "old logo", "www/assets/keep.txt": "keep",
		"www/assets/img/a.png": "a", "www/logs/today.log": "today", "www/logs/old.log": "old", "www/index.html": "old index",
		"release/assets/logo.png": "new logo", "release/index.html": "new index",
	} {
		if got := f.read(t, p); got != want {
			t.Errorf("%s holds %q, want %q", p, got, want)
		}
	}
	for _, p := range []string{"release/logs", "release/assets/app.css", "release/assets/img"} {
		if f.exists(p) {
			t.Errorf("%s is still there", p)
		}
	}
	// What stayed is listed, and the tree shows both.
	f.p.until(t, "the listing", func() bool { return f.listed("assets") && f.listed("index.html") && !f.listed("logs") })
}

// A folder onto a file, deep in a merge: the rest merges, the report
// names the path that did not move.
func TestFileMoveMergeFailure(t *testing.T) {
	f := mergeFixture(t)
	a, tt := f.a, f.tt
	www := filepath.Join(f.dir, "www")
	os.WriteFile(filepath.Join(www, "assets", "img"), []byte("a file"), 0o644)
	f.dragAllTo(t, www)
	if err := tt.Click(locales.ReplaceFiles()); err != nil {
		t.Fatal(err)
	}
	f.moved(t)
	r := a.moveReport
	if r == nil || len(r.failed) != 1 || r.failed[0].name != "assets" || r.moved != 3 {
		t.Fatalf("report %+v", r)
	}
	if !tt.HasText(locales.MoveFolderExists(filepath.Join("assets", "img"))) {
		t.Errorf("report shows %q", tt.Texts())
	}
	if f.read(t, "www/assets/app.css") != "new css" || f.read(t, "release/assets/img/a.png") != "a" || f.read(t, "www/assets/img") != "a file" {
		t.Error("the merge did not go on past the folder that could not move")
	}
}

// With a search, only the rows it shows drag: those chosen before it
// hid them stay. Sorted, the rows drag by name, not by place.
func TestFileMoveSearchSort(t *testing.T) {
	f := newMoveFixture(t)
	p, tt, s := f.p, f.tt, f.s
	tt.ClickAt(pt(tableRowCenter(t, tt, "app.yaml")))
	for _, n := range []string{"legacy.ini", "deploy.sh"} {
		x, y := tableRowCenter(t, tt, n)
		clickAtWith(tt, ui.Cmd, pt(x, y))
	}
	openFileSearch(t, p, tt, &s.files, "a")
	// Sorted by size, largest first.
	for range 2 {
		if err := tt.Click(locales.ColSize()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if s.files.sort.Column != "size" || !s.files.sort.Descending {
		t.Fatalf("sort %+v", s.files.sort)
	}
	if got := s.files.chosenNames(); len(got) != 2 || !slices.Contains(got, "app.yaml") || !slices.Contains(got, "legacy.ini") {
		t.Fatalf("chosen %q", got)
	}
	f.dragRow(t, "app.yaml", "magpie")
	f.moved(t)
	if !f.exists("magpie/app.yaml") || !f.exists("magpie/legacy.ini") || !f.exists("deploy.sh") || f.exists("magpie/deploy.sh") {
		t.Fatalf("app.yaml %v, legacy.ini %v, deploy.sh stayed %v", f.exists("magpie/app.yaml"), f.exists("magpie/legacy.ini"), f.exists("deploy.sh"))
	}
	if got := shownNames(&s.files); slices.Contains(got, "app.yaml") || !slices.Contains(got, "a.out") {
		t.Errorf("shown %q", got)
	}
}
