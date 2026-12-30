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
	ui.Column().Style(style.Width(290), style.Gap(10)).Children(func() {
		ui.Text(locales.ChangePermissionsTitle()).Style(style.FontSize(16), style.FontWeight(style.Bold), style.AlignSelf(style.Center))
		ui.Text(d.old).Style(style.SingleLine(true))
		if d.perms.loaded {
			filePermissionGroups(d)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.err != nil {
			ui.Text(fileOpErrorText(d.err)).Style(style.TextColor(style.Palette.Danger), style.MaxLines(3))
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if !d.perms.loaded && ui.Button(locales.Retry()).Style(style.AlignSelf(style.Start)).Clicked() {
				a.loadFilePermissions(d)
			}
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.busy {
			ui.Spinner().Style(style.AlignSelf(style.Center))
		}
		ui.Row().Style(style.Gap(10), style.Justify(style.Center)).Children(func() {
			unchanged := !d.perms.loaded || d.perms.mode == d.perms.original
			ui.PrimaryButton(locales.Ok()).Style(style.Width(108)).Disabled(d.busy || unchanged).OnClick(func() {
				a.runFileDialog(d)
			})
			ui.Button(locales.Cancel()).Style(style.Width(108)).OnClick(func() {
				a.closeFileDialog(d)
			})
		})
	})
}

func filePermissionGroups(d *fileDialog) {
	groups := [...]string{locales.PermissionOwner(), locales.PermissionGroup(), locales.PermissionOthers()}
	actions := [...]string{locales.PermissionRead(), locales.PermissionWrite(), locales.PermissionExecute()}
	for i, group := range groups {
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		ui.Row().Style(style.Gap(8), style.Margin(4, 0, 0, 0), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(3)).Padding(11, 10, 7).
			Role(ui.RoleGroup).Label(group).Children(func() {
			ui.Text(group).Style(style.FontWeight(style.Bold), style.Padding(0, 4), style.Background(style.Palette.Background), style.Attach(
				style.AnchorTopStart, style.AnchorStart), style.Left(8))
			for j, action := range actions {
				bit := fs.FileMode(0o400 >> (i*len(actions) + j))
				on := d.perms.mode&bit != 0
				// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Checkbox(&on, action).Style(style.Width(88)).Disabled(d.busy).Changed() {
					d.perms.mode ^= bit
					d.err = nil
				}
			}
		})
	}
}
