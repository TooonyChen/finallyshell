package app

import (
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// releasesURL is where the releases are published, for installs that do
// not update themselves.
const releasesURL = "https://github.com/TooonyChen/finallyshell/releases"

// UpdateStatus is what the app's updater knows, for the Updates row of
// Options › General.
type UpdateStatus struct {
	// Version is the version running, "" for a development build.
	Version string
	// Blocked is why this copy cannot update itself; UpdatesEnabled when
	// it can.
	Blocked UpdateBlock
	// Automatic is whether it checks for updates in the background.
	Automatic bool
	// Available is the newer version the last check found, "" for none
	// (or one the user skipped).
	Available string
}

// UpdateBlock is why a copy of the app cannot update itself.
type UpdateBlock int

const (
	UpdatesEnabled UpdateBlock = iota
	// UpdatesDevelopment: a development build (go run, mygo dev).
	UpdatesDevelopment
	// UpdatesManaged: it cannot write where it is installed, as the .deb
	// in /opt, which the package manager updates.
	UpdatesManaged
)

// updatesSection is the Updates row of the General page: the version, and
// checking for updates now or in the background, or why this copy cannot
// update itself and where to get a new version. The update window itself
// is MyGo's updater plugin's (main.go).
func (a *App) updatesSection() {
	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.OptionsUpdates()).Style(s.FontWeight(s.Bold))
		ui.Text(a.live(func() string {
			if v := a.plat.Updates().Version; v != "" {
				return locales.UpdatesVersion(v)
			}
			return locales.UpdatesVersionDevelopment()
		}))
		ui.DynamicOn(a.live(func() UpdateBlock { return a.plat.Updates().Blocked }), func(blocked UpdateBlock) {
			if blocked != UpdatesEnabled {
				why := locales.UpdatesManaged()
				if blocked == UpdatesDevelopment {
					why = locales.UpdatesDevelopment()
				}
				widgets.Muted(why).Style(s.FontSize(12))
				ui.Link(locales.UpdatesReleasesPage(), releasesURL)
				return
			}
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Button(locales.CheckForUpdates()).OnClick(a.on(a.plat.CheckForUpdates))
				available := a.live(func() string { return a.plat.Updates().Available })
				ui.Show(func() bool { return available() != "" }, func() {
					ui.Text(func() string { return locales.UpdatesAvailable(available()) }).Style(s.TextColor(s.Palette.Accent))
				})
			})
			a.check(locales.OptionCheckUpdatesAutomatically(), func() bool { return a.plat.Updates().Automatic }, a.plat.SetAutomaticUpdateChecks)
		})
	})
}
