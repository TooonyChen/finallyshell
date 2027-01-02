package app

import (
	"slices"

	"finallyshell/internal/remotefs"
	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) dialogs() {
	a.dialog(func() *secretNeed {
		if !a.pwOpen {
			return nil
		}
		return a.pwNeed
	}, func(*secretNeed) { a.pwOpen = false }, a.passwordView)
	a.follow(a.passwordCancelled)
	a.dialog(a.pendingHostKey, func(s *Session) { // Escape or a click outside
		s.hostKeyQ.Answer <- false
		s.hostKeyQ = nil
	}, a.hostKeyView)
	a.panelDialogs()
	// The Connections page's names and questions (conntree.go).
	a.managerPromptView(&a.connTree)
	a.managerQuestionView(&a.connTree)
}

// panelDialogs are the dialogs the bottom panel raises, in the window
// that shows the panel of their session: the main window, or the
// session's panel window (paneltab.go).
func (a *App) panelDialogs() {
	a.follow(func() {
		// The session's connection is gone, and what they ask with it.
		if d := a.fileDlg; d != nil && d.sess.sftp == nil {
			a.closeFileDialog(d)
			a.changed()
		}
		if q := a.replace; q != nil && q.sess.sftp == nil {
			a.declineReplace(q)
			a.changed()
		}
	})
	a.dialog(func() *fileDialog {
		if d := a.fileDlg; d != nil && a.dialogHere(d.sess) {
			return d
		}
		return nil
	}, a.closeFileDialog, a.fileDialogView)
	a.dialog(func() *replaceQuestion {
		if q := a.replace; q != nil && a.dialogHere(q.sess) {
			return q
		}
		return nil
	}, a.declineReplace, a.nameConflictView)
	a.moveReportDialog()
	a.signalDialogs()
	a.sendAskDialog()
	a.traceDialogs()
}

func (a *App) passwordView(need *secretNeed, _ ui.Element) {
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
		ui.Show(a.live(func() bool { return a.pwErr != nil }), func() {
			ui.Text(a.live(func() string {
				if a.pwErr == nil {
					return ""
				}
				return describeError(a.pwErr)
			})).Style(style.TextColor(style.Palette.Danger))
		})
		ui.TextInput(a.bound(&a.pwText)).Password(true).OnSubmit(a.on(a.passwordEntered)).AutoFocus()
		ui.Column().Style(style.Gap(4)).Children(func() {
			a.rememberBox(&a.pwRemember, need.passphrase)
			widgets.Muted(a.live(func() string { return a.rememberNote(a.pwRemember) })).Style(style.FontSize(12))
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			ui.Button(locales.Cancel()).OnClick(a.on(func() { a.pwOpen = false }))
			ui.PrimaryButton(locales.Connect()).OnClick(a.on(a.passwordEntered))
		})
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

func (a *App) hostKeyView(s *Session, _ ui.Element) {
	q := s.hostKeyQ
	a.hostKeyQuestion(q, func(yes bool) {
		q.Answer <- yes
		s.hostKeyQ = nil
	})
}

// hostKeyQuestion shows q; answer is told what the user chose.
func (a *App) hostKeyQuestion(q *sshx.HostKeyQuestion, answer func(yes bool)) {
	ui.Column().Style(style.Width(460), style.Gap(10)).Children(func() {
		ui.Text(locales.HostKeyTitle()).Style(style.FontSize(16), style.FontWeight(style.Bold))
		ui.Text(locales.HostKeyBody(q.Host))
		ui.Column().Style(style.Gap(4), style.Padding(8), style.Radius(6), style.Background(colors.note)).Children(func() {
			widgets.Muted(q.KeyType)
			ui.Text(q.Fingerprint).Style(style.Font("monospace")).Selectable()
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			ui.Button(locales.Reject()).OnClick(a.on(func() { answer(false) }))
			ui.PrimaryButton(locales.TrustAndConnect()).OnClick(a.on(func() { answer(true) }))
		})
	})
}

// nameConflictView asks q: the items whose names are taken, each with
// its kind, and whether the folders merge; then Cancel, Skip files and
// Replace files, which has the focus. Escape or closing is Cancel.
func (a *App) nameConflictView(q *replaceQuestion, _ ui.Element) {
	answer := func(mode remotefs.Conflict) func() {
		return a.on(func() {
			a.replace = nil
			q.yes(mode)
		})
	}
	ui.Column().Style(style.Width(460), style.Gap(12)).Children(func() {
		ui.Text(locales.NameConflictTitle(len(q.items), q.dir)).Style(style.FontSize(16), style.FontWeight(style.Bold), style.MaxLines(3))
		ui.ScrollView().Style(style.MaxHeight(196), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).Children(func() {
			ui.Column().Style(style.Padding(4, 0, 4, 0)).Children(func() {
				for _, it := range q.items {
					kind := locales.NameConflictFile
					switch {
					case it.Merges():
						kind = locales.NameConflictFolderMerges
					case it.Folder:
						kind = locales.NameConflictFolder
					}
					ui.Row().Style(style.Gap(8), style.Padding(5, 10), style.Align(style.Center)).Children(func() {
						a.fileIcon(it.Name, it.Folder, false, false)
						ui.Text(it.Name).Style(style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
						widgets.Muted(kind).Style(style.FontSize(12), style.SingleLine(true), style.NoShrink(true))
					})
				}
			})
		})
		widgets.Muted(func() string {
			if slices.ContainsFunc(q.items, remotefs.Taken.Merges) {
				return locales.NameConflictBody()
			}
			return locales.NameConflictBodyFiles()
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			ui.Button(locales.Cancel()).OnClick(a.on(func() { a.declineReplace(q) }))
			ui.Button(locales.SkipFiles()).OnClick(answer(remotefs.ConflictSkip))
			ui.PrimaryButton(locales.ReplaceFiles()).AutoFocus().OnClick(answer(remotefs.ConflictReplace))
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
