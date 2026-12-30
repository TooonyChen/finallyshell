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

// fileMoveRows is the file table's ListState.DragRows: what dragging
// the rows of entries drags. Nothing drags without SFTP, or while a move
// of the panel is running.
func (a *App) fileMoveRows(s *Session, entries []remotefs.Entry) func(rows []int) any {
	f := &s.files
	return func(rows []int) any {
		if s.sftp == nil || f.cwd == "" || f.moving {
			return nil
		}
		d := &fileMoveDrag{s: s, dir: f.cwd}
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
// move them into the folder to, and reports whether rows it would take
// are over it, for showing it would. The panel's hint names the folder.
func (a *App) moveTarget(e ui.Element, s *Session, to string) bool {
	// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
	if d, ok := ui.Drop[*fileMoveDrag](e); ok && d.takes(s, to) {
		a.moveFiles(s, d, to)
	}
	// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
	d, ok := ui.DragOver[*fileMoveDrag](e)
	if ok && d.takes(s, to) {
		s.files.moveHint = to
		return true
	}
	return false
}

// moveHighlight shows that the rows dragged over e would go into it, as
// a folder taking files from the system's file manager shows it.
func moveHighlight(e ui.Element) {
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	e.Border(2, style.Palette.Accent).Background(style.Palette.Accent.Alpha(0.06))
}

// folderCell builds the cell of a folder row of the file table: it fills
// the cell, padding and all, so that every column of the row takes rows
// dropped on it, and the whole row shows they would go in.
func (a *App) folderCell(s *Session, e remotefs.Entry, col int, content func()) {
	c := ui.Current()
	t := c.Theme()
	// The table's own padding of a cell.
	padY, padX := t.Space(1.5), t.Space(2.5)
	// TODO(mygo 1.0): .Margin(-padY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(padY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	cell := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.AlignSelf(style.Stretch), style.Align(style.Center), style.Margin(-padY, -padX), style.Padding(padY, padX))
	if fileColumns()[col].Align == style.End {
		// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
		cell.Justify(style.End)
	}
	f := &s.files
	// Only the cell under the pointer knows the rows are over it.
	if a.moveTarget(cell, s, path.Join(f.cwd, e.Name)) {
		f.moveRow = e.Name
	}
	if f.moveRowShown == e.Name || f.moveRow == e.Name {
		// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		cell.Background(style.Palette.Accent.Alpha(0.12)).BorderWidth(2, 0, 2, 0).BorderColor(style.Palette.Accent)
	}
	cell.Children(content)
}

// moveFrameDone builds the frame again when the folder row the rows
// dragged are over changed, for every cell of it to show it.
func (a *App) moveFrameDone(f *fileState) {
	c := ui.Current()
	if f.moveRow != f.moveRowShown {
		f.moveRowShown = f.moveRow
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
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
	r := a.moveReport
	if r == nil || !a.dialogHere(r.sess) {
		return
	}
	open := true
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&open, func() {
		ui.Column().Style(style.Width(440), style.Gap(12)).Children(func() {
			ui.Text(locales.MoveFailedTitle(len(r.failed))).Style(style.FontSize(16), style.FontWeight(style.Bold))
			ui.ScrollView().Style(style.MaxHeight(240)).Children(func() {
				ui.Column().Style(style.Gap(6)).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, x := range r.failed {
						ui.Column().Style(style.Gap(2)).Children(func() {
							ui.Text(x.name).Style(style.FontWeight(style.Bold), style.MaxLines(2))
							ui.Text(moveErrorText(x.err)).Style(style.TextColor(style.Palette.Danger), style.MaxLines(3))
						})
					}
				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if r.moved > 0 {
				ui.Text(locales.MoveOthersMoved(r.moved, r.to))
			}
			ui.Row().Style(style.Justify(style.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.PrimaryButton(locales.Ok()).AutoFocus().OnClick(func() {
					open = false
				})
			})
		})
	})
	if !open && a.moveReport == r {
		a.moveReport = nil
	}
}
