package app

import (
	"fmt"
	"math"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// backgroundFits are the ways the Background image page offers to fit
// the image, with their names.
var backgroundFits = []struct {
	fit  string
	name func() string
}{
	{"", locales.BackgroundCover},
	{config.BackgroundContain, locales.BackgroundContain},
	{config.BackgroundTile, locales.BackgroundTile},
}

// backgroundPage is the Background image page: the image under the
// terminal, how it fits, and how much of it shows, over a preview.
func (a *App) backgroundPage() {
	st := &a.look
	none := a.live(func() bool { return a.settings.TermBackground == "" })
	foreground := func() style.Color { return a.termColors().Foreground }
	ui.Form(func() {
		ui.Field(locales.BackgroundImage(), func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				type thumb struct {
					img     *ui.Bitmap
					loading bool
				}
				ui.Box().Style(style.Width(96), style.Height(60), style.NoShrink(true), style.Radius(4), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(a.live(func() style.Color { return a.termColors().Background })), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.DynamicOn(a.live(func() thumb {
						return thumb{a.backgroundImage(), a.settings.TermBackground != "" && st.imageErr == nil}
					}), func(t thumb) {
						switch {
						case t.img != nil:
							ui.Image(t.img).Fit(ui.Cover).Style(style.Width(96), style.Height(60))
						case t.loading:
							ui.Spinner().Style(style.TextColor(a.live(foreground)))
						default:
							ui.Text(locales.BackgroundNone()).Style(style.FontSize(12), style.TextColor(a.live(func() style.Color { return foreground().Alpha(0.7) })))
						}
					})
				})
				ui.Button(locales.ChooseImage()).Disabled(a.live(func() bool { return st.choosing })).OnClick(a.on(a.chooseBackground))
				ui.Button(locales.RemoveImage()).Disabled(none).OnClick(a.on(a.removeBackground))
			})
		}).Error(a.live(a.imageErrorText)).Description(locales.BackgroundCopyNote())
		ui.Field(locales.BackgroundFit(), func() {
			chosen := a.bind(func() string { return a.settings.TermBackgroundFit }, func(fit string) {
				a.changeTerminalSettings(func() { a.settings.TermBackgroundFit = fit })
			})
			ui.RadioGroup(func() {
				for _, f := range backgroundFits {
					ui.Radio(chosen, f.fit, f.name())
				}
			}).Style(style.Direction(style.Horizontal), style.Gap(16)).Label(locales.BackgroundFit()).Disabled(none)
		})
		ui.Field(locales.BackgroundOpacity(), func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Slider(a.bind(func() float64 { return float64(a.backgroundOpacity() * 100) }, func(pct float64) {
					v := float32(math.Round(pct))
					a.changeTerminalSettings(func() { a.settings.TermBackgroundOpacity = orZero(v, config.DefaultBackgroundOpacity) })
				}), 5, 100).Style(style.Width(220)).Label(locales.BackgroundOpacity()).Disabled(none)
				ui.Text(a.live(func() string { return fmt.Sprintf("%.0f%%", a.backgroundOpacity()*100) })).Style(style.Width(40), style.TextColor(func() style.Color {
					if none() {
						return style.Palette.TextMuted
					}
					return style.Palette.Text
				}))
			})
		}).Description(locales.BackgroundOpacityHint())
	})
	a.lookPreview(false)
	a.lookFooter(locales.LookAppliesNow(), func() {
		a.settings.TermBackgroundFit, a.settings.TermBackgroundOpacity = "", 0
	}, func() bool { return a.settings.TermBackgroundFit == "" && a.settings.TermBackgroundOpacity == 0 })
}

// imageErrorText says why the background image does not show, or "".
func (a *App) imageErrorText() string {
	if a.look.imageErr == nil {
		return ""
	}
	return describeImageError(a.look.imageErr)
}
