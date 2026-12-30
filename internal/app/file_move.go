package app

import (
	"errors"
	"path"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fileMoveDrag is rows of the file table dragged onto a folder, to move
// them there: the row pressed, or every row chosen when it is one of
// them, of those the table shows.
type fileMoveDrag struct {
	s     *Session
	dir   string   // the folder they are in
	names []string // in the table's order
	// dirs are the paths of the folders among them, not links to
	// folders: none goes into itself or a folder inside it.
	dirs []string
}

// fileMoveRows is the file table's DragRows: what dragging rows of it
// drags. Nothing drags without SFTP, or while a move
// of the panel is running.
func (a *App) fileMoveRows(s *Session) func(rows []int) any {
	f := &s.files
	return func(rows []int) any {
		if s.sftp == nil || f.cwd == "" || f.moving {
			return nil
		}
		d := &fileMoveDrag{s: s, dir: f.cwd}
		entries := f.rows()
		for _, r := range rows {
			if r < 0 || r >= len(entries) {
				continue
			}
			e := entries[r]
			d.names = append(d.names, e.Name)
			if e.IsDir() && !e.Link {
				d.dirs = append(d.dirs, path.Join(f.cwd, e.Name))
			}
		}
		if len(d.names) == 0 {
			return nil
		}
		return d
	}
}

// takes reports whether the folder to of s takes d: not the folder they
// are in, nor one of them, nor a folder inside one of them.
func (d *fileMoveDrag) takes(s *Session, to string) bool {
	if d == nil || d.s != s || s.sftp == nil || s.files.moving || to == "" || path.Clean(to) == d.dir {
		return false
	}
	to = path.Clean(to)
	for _, n := range d.names {
		if to == path.Join(d.dir, n) {
			return false
		}
	}
	for _, p := range d.dirs {
		if within(to, p) {
			return false
		}
	}
	return true
}

// moveTarget makes e take rows of the file table of s dropped on it, to
// move them into the folder to, and returns whether rows it would take
// are over it, for showing it would. The panel's hint names the folder.
func (a *App) moveTarget(e ui.Element, s *Session, to func() string) *ui.Signal[bool] {
	over := ui.NewSignal(false)
	f := &s.files
	hint := ""
	e.OnDrop(func(d *fileMoveDrag, _ ui.Point) {
		if to := to(); d.takes(s, to) {
			a.moveFiles(s, d, to)
			a.changed()
		}
	}).OnDragOver(func(d *fileMoveDrag, on bool) {
		if on = on && d.takes(s, to()); on == over.Peek() {
			return
		}
		over.Set(on)
		if on {
			hint = to()
			f.moveHint = hint
		} else if f.moveHint == hint {
			f.moveHint = ""
		}
		a.changed()
	})
	return over
}

// moveHighlight shows, while on says so, that what is dragged over e
// would go into it, rows of the table or files from the system's file
// manager.
func moveHighlight(e ui.Element, on func() bool) {
	e.Style(style.Dynamic(func() style.Attr {
		if on() {
			return style.Of(style.BorderWidth(2), style.BorderColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(0.06)))
		}
		return style.Of()
	}))
}

// folderCell builds the cell of a folder row of the file table: it fills
// the cell, padding and all, so that every column of the row takes rows
// dropped on it, and the whole row shows they would go in.
func (a *App) folderCell(s *Session, e remotefs.Entry, col int, content func()) {
	f := &s.files
	// The table's own padding of a cell.
	padY, padX := space(1.5), space(2.5)
	cell := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.AlignSelf(style.Stretch), style.Align(style.Center), style.Margin(-padY, -padX), style.Padding(padY, padX), style.Dynamic(a.live(func() style.Attr {
		if f.moveRow == e.Name {
			return style.Of(style.Background(style.Palette.Accent.Alpha(0.12)), style.BorderWidth(2, 0, 2, 0), style.BorderColor(style.Palette.Accent))
		}
		return style.Of()
	})))
	if fileColumns()[col].Align == style.End {
		cell.Style(style.Justify(style.End))
	}
	// Only the cell under the pointer knows the rows are over it.
	ui.Watch(a.moveTarget(cell, s, func() string { return path.Join(f.cwd, e.Name) }).Get, func(over, was bool) {
		switch {
		case over:
			f.moveRow = e.Name
		case was && f.moveRow == e.Name:
			f.moveRow = ""
		default:
			return
		}
		a.changed()
	})
	cell.Children(content)
}

// fileMoveFailure is an item a move could not move, and why.
type fileMoveFailure struct {
	name string
	err  error
}

// fileMoveReport tells which items a move left where they were.
type fileMoveReport struct {
	sess   *Session
	to     string
	moved  int
	failed []fileMoveFailure
}

// moveFiles moves the items d drags into the folder to, off the UI
// thread. Those whose name is taken there by the same kind of item wait
// for the answer to the question (nameConflictView): merge or replace,
// merge or skip, or stay; the others move at once. What could not move
// is reported, and the panel shows the folders again.
func (a *App) moveFiles(s *Session, d *fileMoveDrag, to string) {
	a.runMove(s, d.dir, d.names, to, remotefs.ConflictAsk, nil, 0)
}

// movedItem is an item a move moved, wholly or in part.
type movedItem struct {
	name string
	// merged is a folder that went into the folder of its name; gone,
	// one no longer where it was.
	merged, gone bool
}

// runMove moves names of the folder from into to, doing mode with those
// whose names are taken; failed are the items that did not move before,
// and moved how many did.
func (a *App) runMove(s *Session, from string, names []string, to string, mode remotefs.Conflict, failed []fileMoveFailure, moved int) {
	f := &s.files
	sc := s.sftp
	if sc == nil || f.moving {
		return
	}
	f.moving = true
	go func() {
		results := remotefs.Move(sc, from, names, to, mode)
		a.post(func() {
			f.moving = false
			if s.sftp != sc {
				// Another connection: what it shows is its own.
				return
			}
			var changed []movedItem
			var taken []remotefs.Taken
			for i, r := range results {
				var exists *remotefs.ExistsError
				switch {
				case mode == remotefs.ConflictAsk && errors.As(r.Err, &exists):
					taken = append(taken, remotefs.Taken{Name: names[i], Folder: exists.Folders, FolderThere: exists.Folders})
					continue
				case r.Err != nil:
					// Skipped files are not failures, nor counted.
					failed = append(failed, fileMoveFailure{names[i], r.Err})
				case r.Moved():
					moved++
				}
				if r.Gone() || r.Merged {
					changed = append(changed, movedItem{names[i], r.Merged, r.Gone()})
				}
			}
			a.filesMoved(s, from, changed, to)
			report := func() {
				if len(failed) > 0 {
					a.moveReport = &fileMoveReport{sess: s, to: to, moved: moved, failed: failed}
				}
			}
			if len(taken) == 0 {
				report()
				return
			}
			again := make([]string, len(taken))
			for i, t := range taken {
				again[i] = t.Name
			}
			a.askReplace(&replaceQuestion{items: taken, dir: to, sess: s,
				yes: func(mode remotefs.Conflict) { a.runMove(s, from, again, to, mode, failed, moved) },
				no:  report,
			})
		})
	}()
}

// filesMoved shows the panel of s as a move of items from the folder
// from into to left it: the tree's folders that moved follow them, and
// the folders it changed are read again. A folder merged changed both
// folders of its name, and moved only when it is gone.
func (a *App) filesMoved(s *Session, from string, items []movedItem, to string) {
	f := &s.files
	cwd := f.cwd
	for _, it := range items {
		old, now := path.Join(from, it.name), path.Join(to, it.name)
		if it.gone {
			f.treeMoved(old, now)
			if within(cwd, old) {
				// The panel went into it while it moved.
				cwd = now + cwd[len(old):]
			}
		}
		if it.merged {
			// The folders under either, read again as the tree shows
			// them.
			f.treeMoved(old, old)
			f.treeMoved(now, now)
		}
	}
	if len(items) == 0 {
		return
	}
	for _, dir := range []string{from, to} {
		if _, loaded := f.subdirs[dir]; loaded && dir != cwd {
			a.loadSubdirs(s, dir)
		}
	}
	if cwd != "" {
		a.openDir(s, cwd)
	}
}

// moveErrorText is what the report says of why an item did not move.
func moveErrorText(err error) string {
	var folder *remotefs.FolderExistsError
	switch {
	case errors.Is(err, remotefs.ErrMoveIntoItself):
		return locales.MoveIntoItself()
	case errors.As(err, &folder):
		return locales.MoveFolderExists(folder.Name)
	}
	return fileOpErrorText(err)
}

// moveReportDialog shows a.moveReport, in the window of its session's
// panel.
func (a *App) moveReportDialog() {
	done := func(r *fileMoveReport) {
		if a.moveReport == r {
			a.moveReport = nil
		}
	}
	a.dialog(func() *fileMoveReport {
		if r := a.moveReport; r != nil && a.dialogHere(r.sess) {
			return r
		}
		return nil
	}, done, func(r *fileMoveReport, _ ui.Element) {
		ui.Column().Style(style.Width(440), style.Gap(12)).Children(func() {
			ui.Text(locales.MoveFailedTitle(len(r.failed))).Style(style.FontSize(16), style.FontWeight(style.Bold))
			ui.ScrollView().Style(style.MaxHeight(240)).Children(func() {
				ui.Column().Style(style.Gap(6)).Children(func() {
					for _, x := range r.failed {
						ui.Column().Style(style.Gap(2)).Children(func() {
							ui.Text(x.name).Style(style.FontWeight(style.Bold), style.MaxLines(2))
							ui.Text(moveErrorText(x.err)).Style(style.TextColor(style.Palette.Danger), style.MaxLines(3))
						})
					}
				})
			})
			if r.moved > 0 {
				ui.Text(locales.MoveOthersMoved(r.moved, r.to))
			}
			ui.Row().Style(style.Justify(style.End)).Children(func() {
				ui.PrimaryButton(locales.Ok()).AutoFocus().OnClick(a.on(func() { done(r) }))
			})
		})
	})
}
