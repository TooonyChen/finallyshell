package app

import (
	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appearanceRow is the Appearance row of the General page: light,
// dark, or the system's appearance.
func (a *App) appearanceRow() {
	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.OptionsAppearance()).Style(s.FontWeight(s.Bold))
		chosen := a.settings.Appearance.Normal()
		ui.RadioGroup(func() {
			// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
			ui.Radio(&chosen, config.AppearanceSystem, locales.AppearanceSystem())
			// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
			ui.Radio(&chosen, config.AppearanceLight, locales.AppearanceLight())
			// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
			ui.Radio(&chosen, config.AppearanceDark, locales.AppearanceDark())
		}).Style(s.Direction(s.Horizontal), s.Gap(16)).Label(locales.OptionsAppearance())
		widgets.Muted(locales.AppearanceNote()).Style(s.FontSize(12))
		if chosen != a.settings.Appearance.Normal() {
			a.setAppearance(chosen)
		}
	})
}

// setAppearance makes every window light, dark, or follow the system,
// and saves the choice; the system's, the default, leaves the key out.
func (a *App) setAppearance(ap config.Appearance) {
	ap = ap.Normal()
	a.plat.SetAppearance(ap)
	a.changeSettings(func() {
		a.settings.Appearance = ap
		if ap == config.AppearanceSystem {
			a.settings.Appearance = ""
		}
	})
}
