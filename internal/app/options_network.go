package app

import (
	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// networkPage is the Network monitor page: IP locations, from the data
// the user downloads and, if turned on, online; and what Trace Route
// runs. The explanations are here rather than in the tab.
func (a *App) networkPage() {
	off := a.live(func() bool { return !a.locationsOn() })
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Text(locales.OptionGeoHeading()).Style(s.FontWeight(s.Bold))
		a.check(locales.OptionShowLocations(geoDownloadSize(false)), a.locationsOn, a.setLocations)
		widgets.Muted(locales.OptionShowLocationsNote()).Style(s.FontSize(12), s.PaddingStart(18))
		a.check(locales.OptionLocationsV6(geoDownloadSize(true)), func() bool { return a.settings.GeoLocationsV6 == config.GeoOn }, a.setLocationsV6).Disabled(off)
		ui.Show(a.live(func() bool { return a.geo.dl != nil }), func() {
			ui.Row().Style(s.PaddingStart(18)).Children(a.geoBar)
		})
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(4, 0, 0, 0)).Children(func() {
			type data struct {
				size  int64
				known bool
			}
			size := a.live(func() data { size, known := a.geoDataSize(); return data{size, known} })
			ui.DynamicOn(size, func(d data) {
				switch {
				case d.known && d.size > 0:
					ui.Text(locales.OptionGeoData(formatSize(d.size)))
				case d.known:
					widgets.Muted(locales.OptionGeoNoData())
				}
			})
			ui.Button(locales.GeoDeleteData()).Disabled(func() bool { return size().size == 0 }).OnClick(a.askDeleteGeoData)
		})
		widgets.Muted(locales.GeoCredit()).Style(s.FontSize(12))
	})

	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		a.check(locales.OptionGeoOnline(), func() bool { return a.settings.GeoOnline }, a.setOnline).Disabled(off)
		widgets.Muted(locales.OptionGeoOnlineNote()).Style(s.FontSize(12), s.PaddingStart(18))
	})

	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.OptionTraceHeading()).Style(s.FontWeight(s.Bold))
		widgets.Muted(locales.OptionTraceNote()).Style(s.FontSize(12))
	})
}
