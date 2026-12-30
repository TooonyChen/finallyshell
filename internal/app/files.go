package app

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
	entries []remotefs.Entry
	shown   []remotefs.Entry
	search  fileSearch
	loading bool
	err     error
	// table is the table made last, whose place the next one takes, as
	// the panel comes back to the session, and columns what the user did
	// to its columns.
	table      *ui.TableElement[remotefs.Entry, string]
	columns    *ui.Signal[ui.TableLayout]
	sort       ui.SortOrder
	sortedBy   ui.SortOrder
	sortLocale string
	chosen     *ui.Set[string] // names in cwd
	row        int
	focusTable bool // give the table the keyboard focus once it is built

	// reveal is a name to choose in the table once cwd is read again: a
	// file just renamed or made.
	reveal string
	// scrollTo is a name to scroll the table to once it shows it.
	scrollTo string

	// moving is set while a move by dragging runs; moveHint is the
	// folder the rows dragged would go into, and moveRow the folder row of
	// the table they are over, which shows it in all its cells.
	moving   bool
	moveHint string
	moveRow  string

	tree     itemTree[string]
	treeList *ui.TreeElement[string, string] // made last, as table
	treeDir  string                          // the folder chosen in the tree
	subdirs  map[string][]string             // the directories in each loaded directory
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
	f.chosen = ui.NewSet[string]()
	f.columns = ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)
	f.tree = newItemTree(func() []treeLine[string] { return treeLines([]string{"/"}, f.tree.Open, f.treeKids) })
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
		f.scrollTo = f.reveal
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

// fileColumnAlign is where the cells of column col of fileColumns stand.
func fileColumnAlign(col int) style.Alignment {
	if col == 1 { // the size
		return style.End
	}
	return style.Start
}

func fileColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.ColName(), MinWidth: 160, Sortable: true},
		{ID: "size", Title: locales.ColSize(), Width: 90, Align: fileColumnAlign(1), Sortable: true},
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
	// First, for what is below to find the rows sorted and filtered.
	a.follow(func() { f.rows() })
	ui.Column().Style(style.Grow(1)).Children(func() {
		ui.Row().Style(style.Padding(4, 8), style.Gap(4), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0), style.Dynamic(a.live(func() style.Attr {
			if a.settings.FilePathBreadcrumbs {
				return style.Of(style.Align(style.Center))
			}
			return style.Of()
		}))).Children(func() {
			a.filePathBar(s)
			a.fileSearchField(s)
			parent := func() string {
				if f.cwd == "" {
					return ""
				}
				return path.Dir(f.cwd)
			}
			up := widgets.IconButton("arrow-up", locales.ParentFolder()).OnClick(a.on(func() {
				if f.cwd != "" {
					a.openDir(s, path.Dir(f.cwd))
				}
			}))
			moveHighlight(up, a.moveTarget(up, s, parent).Get)
			widgets.IconButton("refresh-cw", locales.Refresh()).OnClick(a.on(func() {
				if f.cwd != "" {
					a.openDir(s, f.cwd)
				}
			}))
			widgets.IconButton("house", locales.HomeFolder()).OnClick(a.on(func() {
				if s.sftp == nil {
					return
				}
				if home, err := s.sftp.Getwd(); err == nil {
					a.openDir(s, home)
				}
			}))
			a.followButton(s)
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(colors.line), style.Margin(0, 4))
			// Their context menus also have the archive transfers.
			uploadMenu := func(m *ui.Menu) {
				t := fileTarget{place: fileMenuTable, s: s, in: f.cwd}
				a.fileMenu(m, t, []string{"uploadFiles", "uploadFolder", "uploadArchive"}, "")
			}
			widgets.IconButton("upload", locales.UploadFiles()).ContextMenu(uploadMenu).OnClick(a.on(func() {
				a.pickAndUpload(s, f.cwd, false)
			}))
			widgets.IconButton("folder-up", locales.UploadFolder()).ContextMenu(uploadMenu).OnClick(a.on(func() {
				a.pickAndUpload(s, f.cwd, true)
			}))
			widgets.IconButton("download", locales.Download()).ContextMenu(func(m *ui.Menu) {
				a.fileMenu(m, tableFileTarget(s), []string{"download", "downloadTo", "downloadArchive"}, "")
			}).Style(style.Opacity(a.live(func() float32 {
				if len(f.chosenNames()) == 0 {
					return 0.4
				}
				return 1
			}))).OnClick(a.on(func() {
				if names := f.chosenNames(); len(names) > 0 {
					a.download(s, names, "")
				}
			}))
			ui.Show(a.live(func() bool { return f.loading || f.moving }), func() { ui.Spinner() })
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(colors.line), style.Margin(0, 4))
			a.downloadsButton()
		})
		ui.Show(a.live(func() bool { return f.err != nil }), func() {
			ui.Text(a.live(func() string {
				if f.err == nil {
					return ""
				}
				return fileErrorText(f.err)
			})).Style(style.TextColor(style.Palette.Danger), style.Padding(4, 10))
		})
		a.split(splitDivider{
			shown:  func() float32 { return a.treeWidth },
			set:    func(v float32) { a.treeWidth = v },
			reset:  defaultTreeWidth,
			limits: func() splitLimits { return treeLimits },
		}, func() { a.dirTree(s) }, func() { a.fileTable(s) }).Style(style.Grow(1))
	})
}

// dropZone makes e take files dropped from the system's file manager, to
// upload them into dir, and outlines it while they are over it, or while
// also says so. It returns whether they are.
func (a *App) dropZone(e ui.Element, s *Session, dir func() string, also func() bool) *ui.Signal[bool] {
	over := ui.NewSignal(false)
	e.OnFileDrop(a.onWith(func(files []string) {
		if to := dir(); len(files) > 0 && to != "" {
			a.upload(s, files, to)
		}
	})).OnFileDragOver(func(on bool) { over.Set(on && dir() != "") })
	moveHighlight(e, func() bool { return over.Get() || also != nil && also() })
	return over
}

// treeKids are the folders in dir for the tree: none, but a folder all
// the same, while they are not read, and nil for a folder without any.
func (f *fileState) treeKids(dir string) []string {
	subs, loaded := f.subdirs[dir]
	switch {
	case !loaded:
		return []string{}
	case len(subs) == 0:
		return nil
	}
	return subs
}

func (a *App) dirTree(s *Session) {
	f := &s.files
	// The folders open that show are read, as they open or are forgotten.
	ui.WatchFunc(a.live(func() []string { return f.tree.Open.Keys() }), func([]string, []string) {
		for _, l := range f.tree.lines() {
			if _, loaded := f.subdirs[l.it]; !loaded && f.tree.Open.PeekHas(l.it) {
				a.loadSubdirs(s, l.it)
			}
		}
	}, nil)
	chosen := a.bind(func() string { return f.treeDir }, func(dir string) {
		if f.treeDir = dir; dir != "" && dir != f.cwd {
			a.openDir(s, dir)
		}
	})
	list := ui.Tree([]string{"/"}, func(dir string) string { return dir }, func(dir string) []string {
		a.rev.Get()
		return f.treeKids(dir)
	}, func(dir string, r ui.TreeRow) {
		row := ui.Row().Style(style.Gap(5), style.Grow(1), style.Radius(4))
		in := func() string { return dir }
		a.dropZone(row, s, in, a.moveTarget(row, s, in).Get)
		a.fileMenuOn(row, func(m *ui.Menu) {
			a.fileContextMenu(m, treeFileTarget(s, dir))
		})
		row.Children(func() {
			name := path.Base(dir)
			// "/" is a folder like any other, not a workspace's root,
			// which themes give an icon of its own.
			a.fileIconOf(func() string { return name }, true, func() bool { return f.tree.Open.Has(dir) }, false)
			ui.Text(name).Style(style.SingleLine(true), style.FontWeight(a.live(func() style.Weight {
				if dir == f.cwd {
					return style.Bold
				}
				return style.Regular
			})))
		})
	}).Expanded(f.tree.Open).Select(chosen).RowLabel(path.Base)
	list.Style(style.Width(style.Fill), style.Height(style.Fill))
	if f.treeList != nil {
		first, _ := f.treeList.Visible()
		list.ScrollTo(first, style.Start)
	}
	f.treeList = list
}

func (a *App) fileTable(s *Session) {
	f := &s.files
	cwd := func() string { return f.cwd }
	rows := a.live(func() []remotefs.Entry { return slices.Clone(f.rows()) })
	zone := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill))
	over := a.dropZone(zone, s, cwd, nil)
	zone.Children(func() {
		cursor := a.bind(f.cursorName, func(name string) {
			f.row = slices.IndexFunc(f.rows(), func(e remotefs.Entry) bool { return e.Name == name })
		})
		t := ui.Table(rows, func(e remotefs.Entry) string { return e.Name }, fileColumns(), func(e remotefs.Entry, col int) {
			if e.IsDir() {
				// A folder, or a link to one, takes rows dropped on it.
				a.folderCell(s, e, col, func() { a.fileCell(f, e, col) })
				return
			}
			a.fileCell(f, e, col)
		}).RowHeight(0).Select(cursor).SelectMany(f.chosen).Sort(a.bound(&f.sort)).Columns(f.columns).
			RowLabel(func(e remotefs.Entry) string { return e.Name }).
			// Sorted again, the list shows the rows that now come first
			// where it is scrolled, rather than following the row that was
			// at its top.
			KeepOffset(true).
			DragRows(a.fileMoveRows(s)).
			// A double click or Enter opens a folder, or a file in the editor.
			OnActivate(a.onWith(func(e remotefs.Entry) {
				if e.IsDir() {
					a.openDir(s, path.Join(f.cwd, e.Name))
				} else if editable(e) {
					a.openRemoteFile(s, path.Join(f.cwd, e.Name))
				}
			})).Style(style.Grow(1))
		if f.table != nil {
			first, _ := f.table.Rows.Visible()
			t.Rows.ScrollTo(first, style.Start)
		}
		f.table = t
		a.follow(func() {
			if i := slices.IndexFunc(f.rows(), func(e remotefs.Entry) bool { return e.Name == f.scrollTo }); f.scrollTo != "" && i >= 0 {
				t.Rows.ScrollTo(i, 0)
			}
			f.scrollTo = ""
			if f.focusTable {
				f.focusTable = false
				t.Rows.Focus()
			}
		})
		// The search hides every row: say so, under the header.
		ui.Show(a.live(func() bool { return len(f.rows()) == 0 && len(f.entries) > 0 }), func() {
			widgets.Muted(locales.NoMatchingFiles()).Style(style.Attach(style.AnchorTop, style.AnchorTop), style.Top(40))
		})
		// Its keys, with the focus in the table: copy and paste, once each
		// press; F2 renames the row chosen; Delete, or Cmd+Backspace as in
		// Finder, deletes those chosen.
		t.OnKey(func(k ui.KeyEvent) bool {
			switch {
			case k.Mods == ui.Cmd && k.Key == ui.KeyV:
				if s.sftp == nil || f.cwd == "" {
					return false
				}
				if !k.Repeat {
					a.pasteRemoteFiles(s, f.cwd)
				}
			case k.Mods == ui.Cmd && k.Key == ui.KeyC:
				if !k.Repeat {
					a.copyRemoteFiles(s, f.chosenNames())
				}
			case k.Mods == 0 && k.Key == ui.KeyF2:
				if e, ok := f.entry(f.chosenNames()); ok {
					a.askRename(s, path.Join(f.cwd, e.Name), e.IsDir())
				}
			case k.Mods == 0 && k.Key == ui.KeyDelete, k.Mods == ui.Cmd && k.Key == ui.KeyBackspace:
				if f.chosen.Len() > 0 {
					a.deleteChosen(s, false)
				}
			default:
				return false
			}
			a.changed()
			return true
		})
		a.fileMenuOn(t.Element, func(m *ui.Menu) {
			a.fileContextMenu(m, tableFileTarget(s))
		})
		hint := a.live(func() string {
			switch {
			case f.moveHint != "":
				return locales.DropToMove(f.moveHint)
			case over.Get():
				return locales.DropToUpload(f.cwd)
			}
			return ""
		})
		ui.Show(func() bool { return hint() != "" }, func() {
			ui.Text(hint).Style(style.Padding(6, 12), style.Radius(6), style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText),
				style.Attach(style.AnchorBottom, style.AnchorBottom), style.Bottom(12))
		})
	})
}

// fileCell builds the cell of e in the column col of the file table.
func (a *App) fileCell(f *fileState, e remotefs.Entry, col int) {
	switch col {
	case 0:
		// A chosen row keeps the table's text color, which shows on
		// the accent.
		unlessChosen := func(c style.Color) func() style.Color {
			return func() style.Color {
				if f.chosen.Has(e.Name) {
					return style.Color{}
				}
				return c
			}
		}
		ui.Row().Style(style.Gap(6)).Children(func() {
			a.entryIcon(e)
			name := ui.Text(e.Name).Style(style.SingleLine(true))
			if e.Broken {
				name.Style(style.TextColor(unlessChosen(style.Palette.Danger)))
			}
			if e.Target != "" {
				// As ls -l shows it; cut before the name.
				ui.Text("→ "+e.Target).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(unlessChosen(style.Palette.TextMuted)))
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
		ui.Text(fmt.Sprintf("%d/%d", e.UID, e.GID))
	}
}
