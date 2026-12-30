package app

import (
	"runtime"
	"strings"

	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// commandBarPage is the Terminal › Command bar page: the bar itself, each
// of its popups, reading the server's history, and clearing the history
// the app keeps. Each switch applies at once, to every session.
func (a *App) commandBarPage() {
	on := a.commandBarOn()
	ui.Column().Style(style.Gap(8)).Children(func() {
		show := on
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep show in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&show, locales.OptionShowCommandBar()).Changed() {
			a.changeSettings(func() { a.settings.NoCommandBar = !show })
		}
		widgets.Muted(locales.OptionShowCommandBarNote()).Style(style.FontSize(12), style.PaddingStart(18))
	})

	// The keys, here rather than in the bar, which shows "Command" alone.
	ui.Column().Style(style.Gap(6), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.CmdBarKeys()).Style(style.FontWeight(style.Bold))
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, k := range a.commandBarKeys(runtime.GOOS) {
			ui.Row().Style(style.Gap(12)).Children(func() {
				ui.Text(k.keys).Style(style.Width(110), style.NoShrink(true))
				widgets.Muted(k.does).Style(style.Grow(1), style.MinWidth(0))
			})
		}
	})

	ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.CmdBarPopups()).Style(style.FontWeight(style.Bold))
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, sw := range []struct {
			label, note string
			off         *bool
		}{
			{locales.OptionCmdBarPaths(), locales.OptionCmdBarPathsNote(), &a.settings.NoCommandBarPaths},
			{locales.OptionCmdBarHistory(), locales.OptionCmdBarHistoryNote(), &a.settings.NoCommandBarHistory},
			{locales.OptionCmdBarCommands(), locales.OptionCmdBarCommandsNote(), &a.settings.NoCommandBarCommands},
		} {
			checked := !*sw.off
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep checked in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if ui.Checkbox(&checked, sw.label).Disabled(!on).Changed() {
				a.changeSettings(func() { *sw.off = !checked })
			}
			widgets.Muted(sw.note).Style(style.FontSize(12), style.PaddingStart(18))
		}
	})

	ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.CmdBarHistory()).Style(style.FontWeight(style.Bold))
		server := !a.settings.NoServerHistory
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep server in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&server, locales.OptionServerHistory()).Disabled(!on || a.settings.NoCommandBarHistory).Changed() {
			a.changeSettings(func() { a.settings.NoServerHistory = !server })
		}
		widgets.Muted(locales.OptionServerHistoryNote()).Style(style.FontSize(12), style.PaddingStart(18))
		ui.Row().Style(style.Padding(4, 0, 0, 0)).Children(func() {
			ui.Button(locales.ClearAllHistory()).OnClick(func() {
				a.askClearAllHistory()
			})
		})
		widgets.Muted(locales.ClearAllHistoryNote()).Style(style.FontSize(12))
	})
}

// commandBarKey is a line of the page's Keys: keys, and what they do.
type commandBarKey struct{ keys, does string }

// commandBarKeys are the keys of the bar on goos, as the Keys section
// lists them, with the Focus command bar shortcut as it is bound.
func (a *App) commandBarKeys(goos string) []commandBarKey {
	label := func(ks ...keyCombo) string {
		var s []string
		for _, k := range ks {
			s = append(s, k.label(goos, false))
		}
		return strings.Join(s, " / ")
	}
	return []commandBarKey{
		{label(keyCombo{0, ui.KeyEnter}), locales.CmdBarKeyEnter()},
		{label(keyCombo{0, ui.KeyTab}), locales.CmdBarKeyTab()},
		{label(keyCombo{0, ui.KeyUp}, historyKey(goos)), locales.CmdBarKeyHistory()},
		{label(keyCombo{0, ui.KeyLeft}, keyCombo{0, ui.KeyRight}), locales.CmdBarKeyFields()},
		{label(keyCombo{0, ui.KeyEscape}), locales.CmdBarKeyEsc()},
		{a.shortcutLabel(scFocusBar), locales.CmdBarKeyFocus()},
	}
}

// askClearAllHistory asks, then deletes the history the app keeps of
// every host.
func (a *App) askClearAllHistory() {
	q := Confirmation{
		Title:   locales.AppTitle(),
		Message: locales.ClearAllHistoryTitle(),
		Detail:  locales.ClearAllHistoryDetail(),
		OK:      locales.ClearAllHistoryYes(),
		Cancel:  locales.Cancel(),
	}
	go func() {
		if a.plat.Confirm(q) {
			a.post(a.clearAllHistory)
		}
	}()
}
