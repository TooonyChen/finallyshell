package app

import (
	"slices"

	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) dialogs() {
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep a.pwOpen in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&a.pwOpen, func() { a.passwordView() })
	a.passwordCancelled()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s := a.pendingHostKey(); s != nil {
		open := true
		// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
		ui.Modal(&open, func() { a.hostKeyView(s) })
		if !open && s.hostKeyQ != nil { // Escape or a click outside
			s.hostKeyQ.Answer <- false
			s.hostKeyQ = nil
		}
	}
	a.panelDialogs()
	// The Connections page's names and questions (conntree.go).
	a.managerPromptView(&a.connTree)
	a.managerQuestionView(&a.connTree)
}

// panelDialogs are the dialogs the bottom panel raises, in the window
// that shows the panel of their session: the main window, or the
// session's panel window (paneltab.go).
func (a *App) panelDialogs() {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d := a.fileDlg; d != nil && a.dialogHere(d.sess) {
		open := true
		// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
		// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
		ui.Modal(&open, func() { a.fileDialogView(d) })
		// Closed, or its session is gone.
		if !open || d.sess.sftp == nil {
			a.closeFileDialog(d)
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if q := a.replace; q != nil {
		if q.sess.sftp == nil {
			a.declineReplace(q)
		} else if a.dialogHere(q.sess) {
			open := true
			// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
			ui.Modal(&open, func() { a.nameConflictView(q) })
			if !open {
				a.declineReplace(q)
			}
		}
	}
	a.moveReportDialog()
	a.signalDialogs()
	a.sendAskDialog()
	a.traceDialogs()
}

func (a *App) passwordView() {
	need := a.pwNeed
	if need == nil {
		return
	}
	ui.Column().Style(style.Width(380), style.Gap(12)).Children(func() {
		ui.Text(need.title()).Style(style.FontSize(16), style.FontWeight(style.Bold))
		ui.Column().Style(style.Gap(2)).Children(func() {
			widgets.Muted(need.who)
			if need.detail != "" {
				widgets.Muted(need.detail).Style(style.FontSize(12))
			}
			if need.via != "" {
				widgets.Muted(locales.PasswordOnTheWay(need.via)).Style(style.FontSize(12))
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.pwErr != nil {
			ui.Text(describeError(a.pwErr)).Style(style.TextColor(style.Palette.Danger))
		}
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.pwText in a *ui.Signal and pass it
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		submit := ui.TextInput(&a.pwText).Password(true).AutoFocus().Submitted()
		ui.Column().Style(style.Gap(4)).Children(func() {
			a.rememberBox(&a.pwRemember, need.passphrase)
			widgets.Muted(a.rememberNote(a.pwRemember)).Style(style.FontSize(12))
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			// TODO(mygo 1.0): this handler changes a.pwOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(locales.Cancel()).OnClick(func() {
				a.pwOpen = false
			})
			// TODO(mygo 1.0): this handler changes submit, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.PrimaryButton(locales.Connect()).OnClick(func() {
				submit = true
			})
		})
		if submit {
			a.passwordEntered()
		}
	})
}

func (a *App) pendingHostKey() *Session {
	for _, s := range a.sessions {
		if s.hostKeyQ != nil {
			return s
		}
	}
	return nil
}

func (a *App) hostKeyView(s *Session) {
	q := s.hostKeyQ
	ui.Column().Style(style.Width(460), style.Gap(10)).Children(func() {
		ui.Text(locales.HostKeyTitle()).Style(style.FontSize(16), style.FontWeight(style.Bold))
		ui.Text(locales.HostKeyBody(q.Host))
		ui.Column().Style(style.Gap(4), style.Padding(8), style.Radius(6), style.Background(colors.note)).Children(func() {
			widgets.Muted(q.KeyType)
			ui.Text(q.Fingerprint).Style(style.Font("monospace")).Selectable()
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			// TODO(mygo 1.0): this handler changes s.hostKeyQ, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(locales.Reject()).OnClick(func() {
				q.Answer <- false
				s.hostKeyQ = nil
			})
			ui.PrimaryButton(locales.TrustAndConnect()).OnClick(func() {
				q.Answer <- true
				s.hostKeyQ = nil
			})
		})
	})
}

// nameConflictView asks q: the items whose names are taken, each with
// its kind, and whether the folders merge; then Cancel, Skip files and
// Replace files, which has the focus. Escape or closing is Cancel.
func (a *App) nameConflictView(q *replaceQuestion) {
	body := locales.NameConflictBodyFiles()
	if slices.ContainsFunc(q.items, remotefs.Taken.Merges) {
		body = locales.NameConflictBody()
	}
	answer := func(mode remotefs.Conflict) {
		a.replace = nil
		q.yes(mode)
	}
	ui.Column().Style(style.Width(460), style.Gap(12)).Children(func() {
		ui.Text(locales.NameConflictTitle(len(q.items), q.dir)).Style(style.FontSize(16), style.FontWeight(style.Bold), style.MaxLines(3))
		ui.ScrollView().Style(style.MaxHeight(196), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).Children(func() {
			ui.Column().Style(style.Padding(4, 0, 4, 0)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, it := range q.items {
					kind := locales.NameConflictFile()
					switch {
					case it.Merges():
						kind = locales.NameConflictFolderMerges()
					case it.Folder:
						kind = locales.NameConflictFolder()
					}
					ui.Row().Style(style.Gap(8), style.Padding(5, 10), style.Align(style.Center)).Children(func() {
						a.fileIcon(it.Name, it.Folder, false, false)
						ui.Text(it.Name).Style(style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
						widgets.Muted(kind).Style(style.FontSize(12), style.SingleLine(true), style.NoShrink(true))
					})
				}
			})
		})
		widgets.Muted(body)
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			ui.Button(locales.Cancel()).OnClick(func() {
				a.declineReplace(q)
			})
			ui.Button(locales.SkipFiles()).OnClick(func() {
				answer(remotefs.ConflictSkip)
			})
			ui.PrimaryButton(locales.ReplaceFiles()).AutoFocus().OnClick(func() {
				answer(remotefs.ConflictReplace)
			})
		})
	})
}

func (a *App) askReplace(q *replaceQuestion) {
	if a.replace != nil {
		a.declineReplace(a.replace)
	}
	a.replace = q
}

// declineReplace closes the question q without replacing anything.
func (a *App) declineReplace(q *replaceQuestion) {
	if a.replace != q {
		return
	}
	a.replace = nil
	if q.no != nil {
		q.no()
	}
}
