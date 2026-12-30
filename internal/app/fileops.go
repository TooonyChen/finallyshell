package app

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fileOp is what a file dialog does on the server.
type fileOp int

const (
	opRename fileOp = iota
	opMkdir
	opCreate
	opDelete
	opChmod
)

// fileDialog prompts for an operation in the file panel and shows errors.
type fileDialog struct {
	sess  *Session
	op    fileOp
	dir   string   // the folder it happens in
	old   string   // the name renamed
	isDir bool     // what is renamed is a folder
	names []string // the names in dir a delete removes
	dirs  bool     // a delete removes folders, with what they hold
	quick bool     // delete over SSH with rm
	name  string
	// selectStem selects the name without its extension as the dialog
	// opens, as Finder and Explorer do for a rename.
	selectStem bool
	perms      filePermissions

	skipConfirmation bool
	busy             bool
	err              error
	cancel           context.CancelFunc
}

func (d *fileDialog) title() string {
	switch d.op {
	case opRename:
		return locales.RenameFileTitle(d.old)
	case opMkdir:
		return locales.NewFolder()
	case opCreate:
		return locales.NewFile()
	}
	if d.skipConfirmation {
		return locales.SftpQuickDelete()
	}
	if len(d.names) == 1 {
		return locales.DeleteFileTitle(d.names[0])
	}
	return locales.DeleteFilesTitle(len(d.names))
}

// askRename asks for a new name of the file or folder at p.
func (a *App) askRename(s *Session, p string, isDir bool) {
	if s.sftp == nil || p == "/" || p == "" {
		return
	}
	name := path.Base(p)
	a.fileDlg = &fileDialog{sess: s, op: opRename, dir: path.Dir(p), old: name, isDir: isDir, name: name, selectStem: true}
}

// askNew asks for the name of a new folder or file in dir.
func (a *App) askNew(s *Session, dir string, op fileOp) {
	if s.sftp == nil || dir == "" {
		return
	}
	a.fileDlg = &fileDialog{sess: s, op: op, dir: dir}
}

// deleteFiles asks before deleting unless fast deletion is set to start immediately.
func (a *App) deleteFiles(s *Session, dir string, names []string, dirs, quick bool) {
	if s.sftp == nil || dir == "" || len(names) == 0 || quick && s.client == nil {
		return
	}
	d := &fileDialog{sess: s, op: opDelete, dir: dir, names: names, dirs: dirs, quick: quick}
	d.skipConfirmation = quick && a.settings.NoConfirmSFTPQuickDelete
	a.fileDlg = d
	if d.skipConfirmation {
		a.runFileDialog(d)
	}
}

// deleteChosen deletes or asks about the selected rows in the file table.
func (a *App) deleteChosen(s *Session, quick bool) {
	f := &s.files
	names := f.chosenNames()
	dirs := false
	for _, e := range f.rows() {
		// A link to a folder goes alone, as a file does.
		if f.chosen.Has(e.Name) && e.IsDir() && !e.Link {
			dirs = true
		}
	}
	a.deleteFiles(s, f.cwd, names, dirs, quick)
}

func (a *App) closeFileDialog(d *fileDialog) {
	if d.cancel != nil {
		d.cancel()
	}
	if a.fileDlg == d {
		a.fileDlg = nil
	}
}

// runFileDialog does what d asks on the server, in a goroutine. The
// dialog closes when it is done, or shows the error.
func (a *App) runFileDialog(d *fileDialog) {
	sc, client := d.sess.sftp, d.sess.client
	if sc == nil || d.busy {
		return
	}
	name := strings.TrimSpace(d.name)
	if d.op != opDelete && d.op != opChmod && !remotefs.ValidName(name) {
		d.err = remotefs.ErrBadName
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.busy, d.err, d.cancel = true, nil, cancel
	mode := d.perms.mode
	go func() {
		var made string   // the new path of a rename, a folder or a file
		var gone []string // the paths a delete removed
		var err error
		switch d.op {
		case opRename:
			made, err = remotefs.Rename(sc, path.Join(d.dir, d.old), name)
		case opMkdir:
			made, err = remotefs.Mkdir(sc, d.dir, name)
		case opCreate:
			made, err = remotefs.CreateFile(sc, d.dir, name)
		case opChmod:
			err = remotefs.Chmod(sc, path.Join(d.dir, d.old), mode)
		case opDelete:
			if d.quick {
				gone, err = remotefs.RemoveWithShell(ctx, client, sc, d.dir, d.names)
				break
			}
			for _, n := range d.names {
				p := path.Join(d.dir, n)
				if err = remotefs.RemoveAll(ctx, sc, p); err != nil {
					break
				}
				gone = append(gone, p)
			}
		}
		a.post(func() {
			cancel()
			d.busy = false
			a.filesChanged(d, made, gone, err)
			// A delete that failed half way asks again for what is left
			// alone: what it removed is no longer there to remove.
			if d.op == opDelete {
				d.names = slices.DeleteFunc(d.names, func(n string) bool {
					return slices.Contains(gone, path.Join(d.dir, n))
				})
			}
			if a.fileDlg != d {
				return
			}
			if err == nil || remotefs.IsCanceled(err) {
				a.fileDlg = nil
				return
			}
			d.err = err
		})
	}()
}

// within reports whether p is dir or inside it.
func within(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// filesChanged shows the panel of d's session as d left the server: the
// folder it happened in read again, and the tree and the current folder
// moved off what was renamed or deleted. made is a rename's or a new
// item's path, and gone what a delete removed, even when it failed half
// way.
func (a *App) filesChanged(d *fileDialog, made string, gone []string, err error) {
	s := d.sess
	f := &s.files
	cwd := f.cwd
	moved := f.treeMoved
	switch d.op {
	case opChmod:
		if err == nil && cwd == d.dir {
			a.openDir(s, cwd)
		}
		return
	case opRename:
		if err != nil {
			break
		}
		old := path.Join(d.dir, d.old)
		moved(old, made)
		if within(cwd, old) {
			cwd = made + strings.TrimPrefix(cwd, old)
		} else if cwd == d.dir {
			f.reveal = path.Base(made)
		}
	case opMkdir, opCreate:
		if err == nil && cwd == d.dir {
			f.reveal = path.Base(made)
		}
	case opDelete:
		for _, p := range gone {
			moved(p, "")
			if within(cwd, p) {
				cwd = d.dir
			}
		}
	}
	if _, loaded := f.subdirs[d.dir]; loaded && d.dir != cwd {
		a.loadSubdirs(s, d.dir)
	}
	if cwd != "" {
		a.openDir(s, cwd)
	}
}

// treeMoved moves the tree's folders under from to to, or forgets them
// for "".
func (f *fileState) treeMoved(from, to string) {
	for k := range f.subdirs {
		if within(k, from) {
			delete(f.subdirs, k)
		}
	}
	for _, k := range f.tree.Open.PeekKeys() {
		if !within(k, from) {
			continue
		}
		f.tree.Open.Delete(k)
		if to != "" {
			f.tree.Open.Add(to + strings.TrimPrefix(k, from))
		}
	}
}

// fileOpErrorText is what the file dialog says of err.
func fileOpErrorText(err error) string {
	var taken *remotefs.ExistsError
	switch {
	case errors.Is(err, remotefs.ErrBadName):
		return locales.BadFileName()
	case errors.As(err, &taken):
		return locales.FileNameTaken(taken.Name)
	case errors.Is(err, remotefs.ErrSymlinkPermissions):
		return locales.SymlinkPermissions()
	}
	return err.Error()
}

// stemLength is the number of runes of name before its extension: all of
// it for a folder, or a name such as .bashrc.
func stemLength(name string, dir bool) int {
	if ext := path.Ext(name); !dir && ext != name {
		name = strings.TrimSuffix(name, ext)
	}
	return utf8.RuneCountInString(name)
}

// fileDialogView draws the file dialog, as a modal of the main window.
func (a *App) fileDialogView(d *fileDialog, _ ui.Element) {
	if d.op == opChmod {
		a.filePermissionsView(d)
		return
	}
	empty := a.live(func() bool {
		if d.op == opDelete {
			return len(d.names) == 0
		}
		return strings.TrimSpace(d.name) == ""
	})
	busy := a.live(func() bool { return d.busy })
	submit := a.on(func() {
		if !empty() && a.fileDlg == d {
			a.runFileDialog(d)
		}
	})
	ui.Column().Style(style.Width(400), style.Gap(12)).Children(func() {
		ui.Text(a.live(d.title)).Style(style.FontSize(16), style.FontWeight(style.Bold))
		if d.op == opDelete {
			if !d.skipConfirmation {
				ui.Text(a.live(func() string {
					if d.dirs {
						return locales.DeleteFoldersBody(len(d.names))
					}
					return locales.DeleteFilesBody(len(d.names))
				}))
				if d.quick {
					ui.Text(locales.SftpQuickDeleteWarning())
				}
			}
		} else {
			in := ui.TextInput(a.bind(func() string { return d.name }, func(v string) { d.name, d.err = v, nil })).
				OnSubmit(submit)
			in.Label(locales.FolderName()).AutoFocus()
			if d.selectStem {
				d.selectStem = false
				in.SetTextSelection(0, stemLength(d.name, d.isDir))
			}
		}
		a.fileDialogError(d)
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Show(busy, func() {
				ui.Spinner()
				if d.op == opDelete {
					widgets.Muted(locales.DeletingFiles())
				}
			})
			ui.Spacer()
			ui.Button(locales.Cancel()).OnClick(a.on(func() { a.closeFileDialog(d) }))
			ok := locales.Ok()
			if d.op == opDelete {
				ok = locales.Delete()
				if d.quick {
					ok = locales.SftpQuickDelete()
				}
				if d.skipConfirmation {
					ok = locales.Retry()
				}
			}
			ui.Show(func() bool { return !d.skipConfirmation || !busy() && !empty() }, func() {
				ui.PrimaryButton(ok).Disabled(func() bool { return busy() || empty() }).OnClick(submit)
			})
		})
	})
}

// fileDialogError is why what d asked failed, if it did.
func (a *App) fileDialogError(d *fileDialog) {
	ui.Show(a.live(func() bool { return d.err != nil }), func() {
		ui.Text(a.live(func() string {
			if d.err == nil {
				return ""
			}
			return fileOpErrorText(d.err)
		})).Style(style.TextColor(style.Palette.Danger), style.MaxLines(3))
	})
}

// fileDeleteMenu groups the two deletion methods when Fast Delete is enabled.
// The file table shows the Delete shortcut next to the regular action.
func (a *App) fileDeleteMenu(m *ui.Menu, s *Session, selected, shortcut bool, run func(quick bool)) {
	if a.settings.SFTPQuickDelete {
		m.Submenu(locales.Delete(), func(m *ui.Menu) {
			regular := m.Item(locales.SftpRegularDelete()).ID("file:regularDelete").Disabled(!selected)
			if shortcut {
				regular.Shortcut(0, ui.KeyDelete)
			}
			regular.OnClick(a.on(func() { run(false) }))
			fast := selected && s.client != nil
			m.Item(locales.SftpQuickDelete()).ID("file:fastDelete").Disabled(!fast).OnClick(a.on(func() { run(true) }))
		}).ID("file:delete").Disabled(!selected)
		return
	}
	item := m.Item(locales.Delete()).ID("file:delete").Disabled(!selected)
	if shortcut {
		item.Shortcut(0, ui.KeyDelete)
	}
	item.OnClick(a.on(func() { run(false) }))
}
