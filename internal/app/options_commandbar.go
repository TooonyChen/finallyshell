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
	off := func() bool { return !a.commandBarOn() }
	ui.Column().Style(style.Gap(8)).Children(func() {
		a.settingUncheck(locales.OptionShowCommandBar(), &a.settings.NoCommandBar)
		widgets.Muted(locales.OptionShowCommandBarNote()).Style(style.FontSize(12), style.PaddingStart(18))
	})

	// The keys, here rather than in the bar, which shows "Command" alone.
	ui.Column().Style(style.Gap(6), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.CmdBarKeys()).Style(style.FontWeight(style.Bold))
		for i, k := range a.commandBarKeys(runtime.GOOS) {
			ui.Row().Style(style.Gap(12)).Children(func() {
				ui.Text(a.live(func() string { return a.commandBarKeys(runtime.GOOS)[i].keys })).Style(style.Width(110), style.NoShrink(true))
				widgets.Muted(k.does).Style(style.Grow(1), style.MinWidth(0))
			})
		}
	})

	ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.CmdBarPopups()).Style(style.FontWeight(style.Bold))
		for _, sw := range []struct {
			label, note string
			off         *bool
		}{
			{locales.OptionCmdBarPaths(), locales.OptionCmdBarPathsNote(), &a.settings.NoCommandBarPaths},
			{locales.OptionCmdBarHistory(), locales.OptionCmdBarHistoryNote(), &a.settings.NoCommandBarHistory},
			{locales.OptionCmdBarCommands(), locales.OptionCmdBarCommandsNote(), &a.settings.NoCommandBarCommands},
		} {
			a.settingUncheck(sw.label, sw.off).Disabled(a.live(off))
			widgets.Muted(sw.note).Style(style.FontSize(12), style.PaddingStart(18))
		}
	})

	ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.CmdBarHistory()).Style(style.FontWeight(style.Bold))
		a.settingUncheck(locales.OptionServerHistory(), &a.settings.NoServerHistory).Disabled(a.live(func() bool { return off() || a.settings.NoCommandBarHistory }))
		widgets.Muted(locales.OptionServerHistoryNote()).Style(style.FontSize(12), style.PaddingStart(18))
		ui.Row().Style(style.Padding(4, 0, 0, 0)).Children(func() {
			ui.Button(locales.ClearAllHistory()).OnClick(a.askClearAllHistory)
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
