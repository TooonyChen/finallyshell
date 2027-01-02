package app

// The Command line page of the options: whether the finallyshell command
// may use the connections, putting the command in PATH, and the text that
// tells an AI tool of it. What the command does is in cli.go.

import (
	"errors"

	"finallyshell/internal/cli"
	"finallyshell/internal/clicmd"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// commandInstall is what the page knows of the command in PATH.
type commandInstall struct {
	status clicmd.Status
	busy   bool // installing or removing it
	err    error
}

// readCommandStatus reads whether the command is installed, as the page
// opens.
func (a *App) readCommandStatus() {
	target := a.plat.CommandPath()
	if target == "" || a.cli.install.busy {
		return
	}
	go func() {
		st := clicmd.StatusOf(target)
		a.post(func() {
			if !a.cli.install.busy {
				a.cli.install.status = st
			}
		})
	}()
}

// changeCommand installs the command, or removes it when it is installed.
// It may wait for the user's password, so it runs on a goroutine.
func (a *App) changeCommand() {
	in := &a.cli.install
	target := a.plat.CommandPath()
	if target == "" || in.busy {
		return
	}
	do := clicmd.Install
	if in.status.Installed {
		do = clicmd.Remove
	}
	in.busy, in.err = true, nil
	go func() {
		err := do(target)
		st := clicmd.StatusOf(target)
		a.post(func() {
			if errors.Is(err, clicmd.ErrCanceled) {
				err = nil
			}
			in.busy, in.status, in.err = false, st, err
		})
	}()
}

func describeCommandError(err error) string {
	var at *clicmd.PathError
	switch {
	case errors.Is(err, clicmd.ErrMoved):
		return locales.CliErrMoved()
	case errors.As(err, &at) && errors.Is(err, clicmd.ErrTaken):
		return locales.CliErrTaken(at.Path)
	}
	return err.Error()
}

// commandStatusText says whether the command is installed, and where.
func (a *App) commandStatusText() string {
	in := &a.cli.install
	switch {
	case a.plat.CommandPath() == "":
		return locales.CliNotShipped()
	case in.status.Installed && in.status.OffPath:
		return locales.CliInstalledOffPath(in.status.Path)
	case in.status.Installed:
		return locales.CliInstalled(in.status.Path)
	}
	return locales.CliNotInstalled()
}

// commandLinePage is the Command line page.
func (a *App) commandLinePage() {
	a.readCommandStatus()
	in := &a.cli.install
	problem := func(text func() string) {
		ui.Show(a.live(func() bool { return text() != "" }), func() {
			ui.Text(a.live(text)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
	}
	ui.Column().Style(s.Gap(8)).Children(func() {
		a.check(locales.OptionCommandLine(), func() bool { return a.settings.CommandLine }, a.setCommandLine)
		widgets.Muted(locales.OptionCommandLineNote()).Style(s.FontSize(12), s.PaddingStart(18))
		problem(func() string {
			if a.cli.err == nil {
				return ""
			}
			return locales.CliErrListen(a.cli.err.Error())
		})
	})
	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.CliCommandHeading()).Style(s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Button(a.live(func() string {
				if in.status.Installed {
					return locales.CliRemove()
				}
				return locales.CliInstall()
			})).Disabled(a.live(func() bool { return in.busy || a.plat.CommandPath() == "" })).OnClick(a.on(a.changeCommand))
			widgets.Muted(a.live(a.commandStatusText)).Style(s.Shrink(1), s.MinWidth(0))
		})
		widgets.Muted(locales.CliInstallNote()).Style(s.FontSize(12))
		problem(func() string {
			if in.err == nil {
				return ""
			}
			return describeCommandError(in.err)
		})
	})
	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		c := ui.Current()
		copied := ui.NewSignal(false)
		ui.Text(locales.CliNotesHeading()).Style(s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Button(locales.CliCopyNotes()).OnClick(func() {
				c.WriteClipboard(cli.AgentNotes)
				copied.Set(true)
			})
			ui.Show(copied.Get, func() { widgets.Muted(locales.CliNotesCopied()) })
		})
		widgets.Muted(locales.CliNotesNote()).Style(s.FontSize(12))
	})
}
