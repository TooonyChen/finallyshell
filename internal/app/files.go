package app

import (
	"path"
	"slices"
	"strings"

	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Selection is gone: a multiple selection is a *ui.Set[K] (ui.NewSet[K]()) given to the collection's .SelectMany, one row a *ui.Signal[K] given to .Select
// TODO(mygo 1.0): ui.OutlineState is gone: ui.Tree and ui.OutlineTable take the items, a key and their children; what is open is .Expanded(set), a *ui.Set of keys
// fileState is the file panel of a session.
type fileState struct {
	cwd         string
	pathEdit    string
	pathEditing bool
	listRequest uint64
	listingDir  string // directory requested by the in-flight listing
	// entries are the folder's files, in the table's sort order; shown are
	// the rows the table shows, those of entries the search lets through
	// (rows derives them). row, the keyboard cursor, is an index into shown,
	// and chosen names only rows in shown.
	entries    []remotefs.Entry
	shown      []remotefs.Entry
	search     fileSearch
	loading    bool
	err        error
	table      ui.ListState
	sort       ui.SortOrder
	sortedBy   ui.SortOrder
	sortLocale string
	chosen     ui.Selection[string] // names in cwd
	row        int
	focusTable bool // give the table the keyboard focus once it is built

	// reveal is a name to choose in the table once cwd is read again: a
	// file just renamed or made.
	reveal string

	// moving is set while a move by dragging runs; moveHint is the
	// folder the rows dragged would go into, as the frame found it, and
	// moveRow the folder row of the table they are over, which the frame
	// after shows in all its cells (moveRowShown).
	moving                bool
	moveHint              string
	moveRow, moveRowShown string

	tree     ui.OutlineState[string]
	treeRow  int
	subdirs  map[string][]string // the directories in each loaded directory
	treeBusy map[string]bool
}

type sftpError struct{ err error }

func (e *sftpError) Error() string { return "sftp: " + e.err.Error() }

type dirError struct {
	dir string
	err error
}

func (e *dirError) Error() string { return e.dir + ": " + e.err.Error() }

func fileErrorText(err error) string {
	switch e := err.(type) {
	case *sftpError:
		return locales.SftpUnavailable(e.err.Error())
	case *dirError:
		return locales.CannotOpenFolder(e.dir, e.err.Error())
	}
	return err.Error()
}

func (f *fileState) init() {
	f.subdirs = map[string][]string{}
	f.treeBusy = map[string]bool{}
	f.row = -1
	f.sort = ui.SortOrder{Column: "name"}
	f.treeRow = -1
	f.tree.Open.Add("/")
}

// chosenNames are the names of the rows chosen in the table, in the
// order it shows them.
func (f *fileState) chosenNames() []string {
	var names []string
	for _, e := range f.rows() {
		if f.chosen.Has(e.Name) {
			names = append(names, e.Name)
		}
	}
	return names
}

// openDir lists dir in the table and makes it the current directory.
func (a *App) openDir(s *Session, dir string) { a.listDir(s, dir, false) }

// listDir is openDir; quiet leaves the panel as it was, with no error,
// when dir can't be read, as when it follows the shell into a folder
// SFTP can't open.
func (a *App) listDir(s *Session, dir string, quiet bool) {
	if s.sftp == nil {
		return
	}
	f := &s.files
	if !path.IsAbs(dir) {
		dir = path.Join("/", f.cwd, dir)
	}
	dir = path.Clean(dir)
	f.listRequest++
	request := f.listRequest
	f.listingDir = dir
	f.loading = true
	if !quiet {
		f.err = nil
		if !a.settings.FilePathBreadcrumbs {
			f.pathEdit = dir
		}
	}
	sc := s.sftp
	go func() {
		entries, err := remotefs.ReadDir(sc, dir)
		a.post(func() {
			// The connection can change, and another request can also
			// supersede this one on the same connection.
			if s.sftp != sc || f.listRequest != request {
				return
			}
			a.dirLoaded(s, dir, entries, err, quiet)
		})
	}()
}

func (a *App) dirLoaded(s *Session, dir string, entries []remotefs.Entry, err error, quiet bool) {
	f := &s.files
	f.listingDir = ""
	f.loading = false
	if err != nil {
		if !quiet {
			f.err = &dirError{dir, err}
			if !a.settings.FilePathBreadcrumbs {
				f.pathEdit = f.cwd
			}
		}
		return
	}
	f.err = nil
	f.setEntries(dir, entries)
	if f.reveal != "" && !slices.ContainsFunc(f.shown, func(e remotefs.Entry) bool { return e.Name == f.reveal }) &&
		slices.ContainsFunc(f.entries, func(e remotefs.Entry) bool { return e.Name == f.reveal }) {
		// The file just made or renamed doesn't match the search:
		// show the whole folder rather than hide it.
		f.closeSearch()
		f.rows()
	}
	if i := slices.IndexFunc(f.shown, func(e remotefs.Entry) bool { return e.Name == f.reveal }); f.reveal != "" && i >= 0 {
		f.chosen.Clear()
		f.chosen.Add(f.reveal)
		f.row = i
		f.table.ScrollIntoView(i)
	}
	f.reveal = ""
	// Open the tree down to the directory.
	for p := dir; ; p = path.Dir(p) {
		f.tree.Open.Add(p)
		if p == "/" {
			break
		}
	}
	for p := path.Dir(dir); p != "/" && f.subdirs[p] == nil; p = path.Dir(p) {
		a.loadSubdirs(s, p)
	}
	if dir != "/" && f.subdirs["/"] == nil {
		a.loadSubdirs(s, "/")
	}
}

// refreshIfShowing lists dir again when the session shows it.
func (a *App) refreshIfShowing(s *Session, dir string) {
	if s.files.cwd == dir {
		a.openDir(s, dir)
	}
	delete(s.files.subdirs, dir)
}

// loadSubdirs reads the directories in dir, for the tree.
func (a *App) loadSubdirs(s *Session, dir string) {
	f := &s.files
	if s.sftp == nil || f.treeBusy[dir] {
		return
	}
	f.treeBusy[dir] = true
	sc := s.sftp
	go func() {
		entries, err := remotefs.ReadDir(sc, dir)
		a.post(func() {
			if s.sftp != sc {
				return
			}
			delete(f.treeBusy, dir)
			if err != nil {
				f.subdirs[dir] = []string{}
				return
			}
			f.subdirs[dir] = dirNames(dir, entries)
		})
	}()
}

func dirNames(dir string, entries []remotefs.Entry) []string {
	names := []string{}
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, path.Join(dir, e.Name))
		}
	}
	return names
}

func entryKind(e remotefs.Entry) string {
	switch {
	case e.IsDir():
		return locales.KindFolder()
	case e.Broken:
		return locales.KindBrokenLink()
	case e.Link:
		return locales.KindLink()
	}
	if ext := path.Ext(e.Name); len(ext) > 1 && len(ext) <= 8 && strings.Trim(ext[1:], "0123456789") != "" {
		return locales.KindExtFile(strings.ToUpper(ext[1:]))
	}
	return locales.KindFile()
}

func fileColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.ColName(), MinWidth: 160, Sortable: true},
		{ID: "size", Title: locales.ColSize(), Width: 90, Align: style.End, Sortable: true},
		{ID: "type", Title: locales.ColType(), Width: 90, Sortable: true},
		{ID: "modified", Title: locales.ColModified(), Width: 140, Sortable: true},
		{ID: "perms", Title: locales.ColPermissions(), Width: 120, Sortable: true},
		{ID: "owner", Title: locales.ColOwner(), Width: 96},
	}
}

// filePanel browses the active session's server over SFTP.
func (a *App) filePanel() {
	s := a.connSession()
	if s == nil || s.isNewTab() {
		return
	}
	if s.isLocal() {
		localUnavailable()
		return
	}
	f := &s.files
	f.moveHint, f.moveRow = "", ""
	defer a.moveFrameDone(f)
	ui.Column().Key(s.ID).Style(style.Grow(1)).Children(func() {
		toolbar := ui.Row().Style(style.Padding(4, 8), style.Gap(4), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0))
		if a.settings.FilePathBreadcrumbs {
			// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
			toolbar.AlignItems(style.Center)
		}
		toolbar.Children(func() {
			a.filePathBar(s)
			a.fileSearchField(s)
			up := widgets.IconButton("arrow-up", locales.ParentFolder())
			if f.cwd != "" && a.moveTarget(up, s, path.Dir(f.cwd)) {
				moveHighlight(up)
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if up.Clicked() && f.cwd != "" {
				a.openDir(s, path.Dir(f.cwd))
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if widgets.IconButton("refresh-cw", locales.Refresh()).Clicked() && f.cwd != "" {
				a.openDir(s, f.cwd)
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if widgets.IconButton("house", locales.HomeFolder()).Clicked() && s.sftp != nil {
				if home, err := s.sftp.Getwd(); err == nil {
					a.openDir(s, home)
				}
			}
			a.followButton(s)
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(colors.line), style.Margin(0, 4))
			// Their context menus also have the archive transfers.
			uploadMenu := func(m *ui.Menu) {
				t := fileTarget{place: fileMenuTable, s: s, in: f.cwd}
				a.fileMenu(m, t, []string{"uploadFiles", "uploadFolder", "uploadArchive"}, "")
			}
			widgets.IconButton("upload", locales.UploadFiles()).ContextMenu(uploadMenu).OnClick(func() {
				a.pickAndUpload(s, f.cwd, false)
			})
			widgets.IconButton("folder-up", locales.UploadFolder()).ContextMenu(uploadMenu).OnClick(func() {
				a.pickAndUpload(s, f.cwd, true)
			})
			names := f.chosenNames()
			dl := widgets.IconButton("download", locales.Download())
			dl.ContextMenu(func(m *ui.Menu) {
				a.fileMenu(m, tableFileTarget(s), []string{"download", "downloadTo", "downloadArchive"}, "")
			})
			if len(names) == 0 {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				dl.Style(ui.LiveOpacity(0.4))
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if dl.Clicked() && len(names) > 0 {
				a.download(s, names, "")
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if f.loading || f.moving {
				ui.Spinner()
			}
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(colors.line), style.Margin(0, 4))
			a.downloadsButton()
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if f.err != nil {
			ui.Text(fileErrorText(f.err)).Style(style.TextColor(style.Palette.Danger), style.Padding(4, 10))
		}
		// TODO(mygo 1.0): ui.Split takes a signal in 1.0, not a pointer: keep a.treeWidth in a *ui.Signal and pass it
		// TODO(mygo 1.0): SplitReset is a split's .Reset in 1.0, called before Style
		split := ui.Split(&a.treeWidth, func() { a.dirTree(s) }, func() { a.fileTable(s) }).SplitReset(defaultTreeWidth).Style(style.Grow(1))
		a.splitMoved(split, &a.treeWidth, treeLimits)
	})
}

// dropZone makes e take files dropped from the system's file manager, to
// upload them into dir, and outlines it while they are over it.
func (a *App) dropZone(e ui.Element, s *Session, dir string) {
	// TODO(mygo 1.0): DroppedFiles() is gone: use .OnFileDrop(func(files []string) { … })
	if files := e.DroppedFiles(); len(files) > 0 && dir != "" {
		a.upload(s, files, dir)
	}
	// TODO(mygo 1.0): FileDragOver() is gone: use .OnFileDragOver(func(over bool) { … })
	if e.FileDragOver() && dir != "" {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		e.Border(2, style.Palette.Accent).Background(style.Palette.Accent.Alpha(0.06))
	}
}

func (a *App) dirTree(s *Session) {
	f := &s.files
	f.tree.List.Selected = &f.treeRow
	// TODO(mygo 1.0): ui.Outline is ui.Tree in 1.0: ui.Tree(roots, key, children, func(it T, r ui.TreeRow) { … }); what is open is .Expanded(set), a *ui.Set of keys
	tree := ui.Outline(&f.tree, []string{"/"}, func(dir string) []string {
		subs, loaded := f.subdirs[dir]
		if !loaded {
			if f.tree.Open.Has(dir) {
				a.loadSubdirs(s, dir)
			}
			return []string{}
		}
		if len(subs) == 0 {
			return nil
		}
		return subs
	}, func(dir string) {
		row := ui.Row().Style(style.Gap(5), style.Grow(1), style.Radius(4))
		a.dropZone(row, s, dir)
		if a.moveTarget(row, s, dir) {
			moveHighlight(row)
		}
		a.fileMenuOn(row, func(m *ui.Menu) {
			a.fileContextMenu(m, treeFileTarget(s, dir))
		})
		row.Children(func() {
			name := path.Base(dir)
			// "/" is a folder like any other, not a workspace's root,
			// which themes give an icon of its own.
			a.fileIcon(name, true, f.tree.Open.Has(dir), false)
			t := ui.Text(name).Style(style.SingleLine(true))
			if dir == f.cwd {
				// TODO(mygo 1.0): .Bold is an attribute now: put s.FontWeight(s.Bold) in the element's Style, given a signal or a function of the state
				t.Bold()
			}
		})
	}).Style(style.Width(style.Fill), style.Height(style.Fill))
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	if tree.Changed() {
		if dir := f.tree.Item(f.treeRow); dir != "" && dir != f.cwd {
			a.openDir(s, dir)
		}
	}
}

func (a *App) fileTable(s *Session) {
	c := ui.Current()
	f := &s.files
	entries := f.rows()
	f.table.Selected = &f.row
	f.table.Sort = &f.sort
	// Sorted again, the list shows the rows that now come first where it
	// is scrolled, rather than following the row that was at its top.
	f.table.KeepOffset = true
	f.table.Selection = &f.chosen
	f.table.Key = func(i int) any { return entries[i].Name }
	f.table.Label = func(i int) string { return entries[i].Name }
	f.table.DragRows = a.fileMoveRows(s, entries)
	zone := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill))
	a.dropZone(zone, s, f.cwd)
	// TODO(mygo 1.0): FileDragOver() is gone: use .OnFileDragOver(func(over bool) { … })
	over := zone.FileDragOver() && f.cwd != ""
	zone.Children(func() {
		// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
		t := ui.Table(&f.table, fileColumns(), len(entries), func(row, col int) {
			e := entries[row]
			if e.IsDir() {
				// A folder, or a link to one, takes rows dropped on it.
				a.folderCell(s, e, col, func() { a.fileCell(f, e, col) })
				return
			}
			a.fileCell(f, e, col)
		}).Style(style.Grow(1))
		if f.focusTable && f.table.Focus() {
			f.focusTable = false
		}
		if len(entries) == 0 && len(f.entries) > 0 {
			// The search hides every row: say so, under the header.
			widgets.Muted(locales.NoMatchingFiles()).Style(style.Attach(style.AnchorTop, style.AnchorTop), style.Top(40))
		}
		// A double click or Enter opens a folder, or a file in the editor.
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		if t.Submitted() && f.row >= 0 && f.row < len(entries) {
			if e := entries[f.row]; e.IsDir() {
				a.openDir(s, path.Join(f.cwd, e.Name))
			} else if editable(e) {
				a.openRemoteFile(s, path.Join(f.cwd, e.Name))
			}
		}
		// Handle the shortcut only with the table's focus.
		if s.sftp != nil && f.cwd != "" && f.table.Shortcut(ui.Cmd, ui.KeyV) && !c.ShortcutRepeated() {
			a.pasteRemoteFiles(s, f.cwd)
		}
		// F2 renames the row chosen; Delete, or Cmd+Backspace as in
		// Finder, deletes those chosen.
		rename := f.table.Shortcut(0, ui.KeyF2)
		del := f.table.Shortcut(0, ui.KeyDelete)
		del = f.table.Shortcut(ui.Cmd, ui.KeyBackspace) || del
		if e, ok := f.entry(f.chosenNames()); ok && rename {
			a.askRename(s, path.Join(f.cwd, e.Name), e.IsDir())
		}
		if del && f.chosen.Len() > 0 {
			a.deleteChosen(s, false)
		}
		if f.table.Shortcut(ui.Cmd, ui.KeyC) && !c.ShortcutRepeated() {
			a.copyRemoteFiles(s, f.chosenNames())
		}
		a.fileMenuOn(t, func(m *ui.Menu) {
			a.fileContextMenu(m, tableFileTarget(s))
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if hint := f.moveHint; hint != "" {
			ui.Text(locales.DropToMove(hint)).Style(style.Padding(6, 12), style.Radius(6), style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText), style.Attach(

				style.AnchorBottom, style.AnchorBottom), style.Bottom(12))
		} else if over {
			ui.Text(locales.DropToUpload(f.cwd)).Style(style.Padding(6, 12), style.Radius(6), style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText), style.Attach(

				style.AnchorBottom, style.AnchorBottom), style.Bottom(12))
		}
	})
}

// fileCell builds the cell of e in the column col of the file table.
func (a *App) fileCell(f *fileState, e remotefs.Entry, col int) {
	switch col {
	case 0:
		// A chosen row keeps the table's text color, which shows on
		// the accent.
		chosen := f.chosen.Has(e.Name)
		ui.Row().Style(style.Gap(6)).Children(func() {
			a.entryIcon(e)
			name := ui.Text(e.Name).Style(style.SingleLine(true))
			if e.Broken && !chosen {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				name.TextColor(style.Palette.Danger)
			}
			if e.Target != "" {
				// As ls -l shows it; cut before the name.
				target := ui.Text("→ "+e.Target).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				if !chosen {
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					target.TextColor(style.Palette.TextMuted)
				}
			}
		})
	case 1:
		// A broken link has no file to measure.
		if !e.IsDir() && !e.Broken {
			ui.Text(formatSize(e.Size))
		}
	case 2:
		ui.Text(entryKind(e)).Style(style.SingleLine(true))
	case 3:
		ui.Text(e.ModTime.Format("2006/01/02 15:04")).Style(style.SingleLine(true))
	case 4:
		ui.Text(e.Mode.Perm().String()).Style(style.Font("monospace"))
	case 5:
		ui.Textf("%d/%d", e.UID, e.GID)
	}
}
