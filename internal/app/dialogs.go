package app

import (
	"slices"

	"finallyshell/internal/remotefs"
	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func (a *App) dialogs(c *ui.Context) {
	ui.Modal(c, &a.pwOpen, func() { a.passwordView(c) })
	a.passwordCancelled()
	if s := a.pendingHostKey(); s != nil {
		open := true
		ui.Modal(c, &open, func() { a.hostKeyView(c, s) })
		if !open && s.hostKeyQ != nil { // Escape or a click outside
			s.hostKeyQ.Reply(sshx.HostKeyReject)
			s.hostKeyQ = nil
		}
	}
	a.panelDialogs(c)
	// The Connections page's names and questions (conntree.go).
	a.managerPromptView(c, &a.connTree)
	a.managerQuestionView(c, &a.connTree)
}

// panelDialogs are the dialogs the bottom panel raises, in the window
// that shows the panel of their session: the main window, or the
// session's panel window (paneltab.go).
func (a *App) panelDialogs(c *ui.Context) {
	if d := a.fileDlg; d != nil && a.dialogHere(d.sess) {
		open := true
		ui.Modal(c, &open, func() { a.fileDialogView(c, d) })
		// Closed, or its session is gone.
		if !open || d.sess.sftp == nil {
			a.closeFileDialog(d)
		}
	}
	if q := a.replace; q != nil {
		if q.sess.sftp == nil {
			a.declineReplace(q)
		} else if a.dialogHere(q.sess) {
			open := true
			ui.Modal(c, &open, func() { a.nameConflictView(c, q) })
			if !open {
				a.declineReplace(q)
			}
		}
	}
	a.moveReportDialog(c)
	a.signalDialogs(c)
	a.sendAskDialog(c)
	a.traceDialogs(c)
}

func (a *App) passwordView(c *ui.Context) {
	need := a.pwNeed
	if need == nil {
		return
	}
	ui.Column(c).Width(380).Gap(12).Children(func() {
		ui.Text(c, need.title()).FontSize(16).Bold()
		ui.Column(c).Gap(2).Children(func() {
			widgets.Muted(c, need.who)
			if need.detail != "" {
				widgets.Muted(c, need.detail).FontSize(12)
			}
			if need.via != "" {
				widgets.Muted(c, locales.PasswordOnTheWay(need.via)).FontSize(12)
			}
		})
		if a.pwErr != nil {
			ui.Text(c, describeError(a.pwErr)).TextColor(theme.Danger)
		}
		submit := ui.TextInput(c, &a.pwText).Password().AutoFocus().Submitted()
		ui.Column(c).Gap(4).Children(func() {
			a.rememberBox(c, &a.pwRemember, need.passphrase)
			widgets.Muted(c, a.rememberNote(a.pwRemember)).FontSize(12)
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, locales.Cancel()).Clicked() {
				a.pwOpen = false
			}
			if ui.PrimaryButton(c, locales.Connect()).Clicked() {
				submit = true
			}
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

func (a *App) hostKeyView(c *ui.Context, s *Session) {
	q := s.hostKeyQ
	if q.Changed {
		a.hostKeyChangedView(c, s, q)
		return
	}
	ui.Column(c).Width(460).Gap(10).Children(func() {
		ui.Text(c, locales.HostKeyTitle()).FontSize(16).Bold()
		ui.Text(c, locales.HostKeyBody(q.Host))
		ui.Column(c).Gap(4).Padding(8).Radius(6).Background(colors.note).Children(func() {
			widgets.Muted(c, q.KeyType)
			ui.Text(c, q.Fingerprint).Font("monospace").Selectable()
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, locales.Reject()).Clicked() {
				q.Reply(sshx.HostKeyReject)
				s.hostKeyQ = nil
			}
			if ui.PrimaryButton(c, locales.TrustAndConnect()).Clicked() {
				q.Reply(sshx.HostKeySave)
				s.hostKeyQ = nil
			}
		})
	})
}

// hostKeyChangedView 在主机密钥与 known_hosts 记录不符时弹出警示，
// 展示新旧指纹供核对，并让用户选择保存新密钥、仅允许本次或取消。
func (a *App) hostKeyChangedView(c *ui.Context, s *Session, q *sshx.HostKeyQuestion) {
	reply := func(action sshx.HostKeyAction) {
		q.Reply(action)
		s.hostKeyQ = nil
	}
	keyHeader := func(label, keyType string) string {
		if keyType == "" {
			return label
		}
		return label + " · " + keyType
	}
	ui.Column(c).Width(480).Gap(10).Children(func() {
		ui.Text(c, locales.HostKeyChangedTitle()).FontSize(16).Bold().TextColor(theme.Danger)
		ui.Text(c, locales.HostKeyChangedBody(q.Host))
		ui.Column(c).Gap(8).Padding(8).Radius(6).Background(colors.note).Children(func() {
			if q.OldFingerprint != "" {
				ui.Column(c).Gap(2).Children(func() {
					widgets.Muted(c, keyHeader(locales.HostKeySaved(), q.OldKeyType)).FontSize(12)
					ui.Text(c, q.OldFingerprint).Font("monospace").Selectable()
				})
			}
			ui.Column(c).Gap(2).Children(func() {
				widgets.Muted(c, keyHeader(locales.HostKeyNew(), q.KeyType)).FontSize(12)
				ui.Text(c, q.Fingerprint).Font("monospace").Selectable()
			})
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			// 默认焦点落在安全操作“取消”上，避免误按回车确认已变更密钥。
			if ui.Button(c, locales.Cancel()).AutoFocus().Clicked() {
				reply(sshx.HostKeyReject)
			}
			if ui.Button(c, locales.HostKeyAllowOnce()).Clicked() {
				reply(sshx.HostKeyAllowOnce)
			}
			if ui.PrimaryButton(c, locales.HostKeySaveNew()).Clicked() {
				reply(sshx.HostKeySave)
			}
		})
	})
}

// nameConflictView asks q: the items whose names are taken, each with
// its kind, and whether the folders merge; then Cancel, Skip files and
// Replace files, which has the focus. Escape or closing is Cancel.
func (a *App) nameConflictView(c *ui.Context, q *replaceQuestion) {
	body := locales.NameConflictBodyFiles()
	if slices.ContainsFunc(q.items, remotefs.Taken.Merges) {
		body = locales.NameConflictBody()
	}
	answer := func(mode remotefs.Conflict) {
		a.replace = nil
		q.yes(mode)
	}
	ui.Column(c).Width(460).Gap(12).Children(func() {
		ui.Text(c, locales.NameConflictTitle(len(q.items), q.dir)).FontSize(16).Bold().MaxLines(3)
		ui.Scroll(c).MaxHeight(196).Border(1, theme.Border).Radius(6).Children(func() {
			ui.Column(c).PaddingY(4).Children(func() {
				for _, it := range q.items {
					kind := locales.NameConflictFile()
					switch {
					case it.Merges():
						kind = locales.NameConflictFolderMerges()
					case it.Folder:
						kind = locales.NameConflictFolder()
					}
					ui.Row(c).Gap(8).Padding(5, 10).AlignItems(ui.Center).Children(func() {
						a.fileIcon(c, it.Name, it.Folder, false, false)
						ui.Text(c, it.Name).SingleLine().Grow(1).Shrink(1).MinWidth(0)
						widgets.Muted(c, kind).FontSize(12).SingleLine().Shrink(0)
					})
				}
			})
		})
		widgets.Muted(c, body)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, locales.Cancel()).Clicked() {
				a.declineReplace(q)
			}
			if ui.Button(c, locales.SkipFiles()).Clicked() {
				answer(remotefs.ConflictSkip)
			}
			if ui.PrimaryButton(c, locales.ReplaceFiles()).AutoFocus().Clicked() {
				answer(remotefs.ConflictReplace)
			}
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
