package app

import (
	"io/fs"
	"path"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type filePermissions struct {
	loaded   bool
	original fs.FileMode
	mode     fs.FileMode
}

func (a *App) askFilePermissions(s *Session, p string) {
	if s.sftp == nil || p == "" || p == "/" {
		return
	}
	d := &fileDialog{sess: s, op: opChmod, dir: path.Dir(p), old: path.Base(p)}
	a.fileDlg = d
	a.loadFilePermissions(d)
}

func (a *App) loadFilePermissions(d *fileDialog) {
	sc := d.sess.sftp
	if sc == nil || d.busy {
		return
	}
	d.busy, d.err = true, nil
	p := path.Join(d.dir, d.old)
	go func() {
		mode, err := remotefs.FilePermissions(sc, p)
		a.post(func() {
			if a.fileDlg != d {
				return
			}
			d.busy, d.err = false, err
			d.perms = filePermissions{loaded: err == nil, original: mode.Perm(), mode: mode.Perm()}
		})
	}()
}

func (a *App) filePermissionsView(d *fileDialog) {
	busy := a.live(func() bool { return d.busy })
	ui.Column().Style(style.Width(290), style.Gap(10)).Children(func() {
		ui.Text(locales.ChangePermissionsTitle()).Style(style.FontSize(16), style.FontWeight(style.Bold), style.AlignSelf(style.Center))
		ui.Text(d.old).Style(style.SingleLine(true))
		ui.Show(a.live(func() bool { return d.perms.loaded }), func() { a.filePermissionGroups(d) })
		a.fileDialogError(d)
		ui.Show(a.live(func() bool { return d.err != nil && !d.perms.loaded }), func() {
			ui.Button(locales.Retry()).Style(style.AlignSelf(style.Start)).OnClick(a.on(func() { a.loadFilePermissions(d) }))
		})
		ui.Show(busy, func() { ui.Spinner().Style(style.AlignSelf(style.Center)) })
		ui.Row().Style(style.Gap(10), style.Justify(style.Center)).Children(func() {
			ui.PrimaryButton(locales.Ok()).Style(style.Width(108)).Disabled(a.live(func() bool {
				return d.busy || !d.perms.loaded || d.perms.mode == d.perms.original
			})).OnClick(a.on(func() { a.runFileDialog(d) }))
			ui.Button(locales.Cancel()).Style(style.Width(108)).OnClick(a.on(func() { a.closeFileDialog(d) }))
		})
	})
}

func (a *App) filePermissionGroups(d *fileDialog) {
	groups := [...]string{locales.PermissionOwner(), locales.PermissionGroup(), locales.PermissionOthers()}
	actions := [...]string{locales.PermissionRead(), locales.PermissionWrite(), locales.PermissionExecute()}
	for i, group := range groups {
		ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(3), style.Padding(11, 10, 7)).
			Role(ui.RoleGroup).Label(group).Children(func() {
			ui.Text(group).Style(style.FontWeight(style.Bold), style.Padding(0, 4), style.Background(style.Palette.Background), style.Attach(
				style.AnchorTopStart, style.AnchorStart), style.Left(8))
			for j, action := range actions {
				bit := fs.FileMode(0o400 >> (i*len(actions) + j))
				a.check(action, func() bool { return d.perms.mode&bit != 0 }, func(bool) {
					d.perms.mode ^= bit
					d.err = nil
				}).Style(style.Width(88)).Disabled(a.live(func() bool { return d.busy }))
			}
		})
	}
}
