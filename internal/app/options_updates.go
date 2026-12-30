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
	st := a.plat.Updates()
	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.OptionsUpdates()).Style(s.FontWeight(s.Bold))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if st.Version != "" {
			ui.Text(locales.UpdatesVersion(st.Version))
		} else {
			ui.Text(locales.UpdatesVersionDevelopment())
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if st.Blocked != UpdatesEnabled {
			why := locales.UpdatesManaged()
			if st.Blocked == UpdatesDevelopment {
				why = locales.UpdatesDevelopment()
			}
			widgets.Muted(why).Style(s.FontSize(12))
			ui.Link(locales.UpdatesReleasesPage(), releasesURL)
			return
		}
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Button(locales.CheckForUpdates()).OnClick(func() {
				a.plat.CheckForUpdates()
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if st.Available != "" {
				ui.Text(locales.UpdatesAvailable(st.Available)).Style(s.TextColor(s.Palette.Accent))
			}
		})
		auto := st.Automatic
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep auto in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&auto, locales.OptionCheckUpdatesAutomatically()).Changed() {
			a.plat.SetAutomaticUpdateChecks(auto)
			a.redraw()
		}
	})
}
