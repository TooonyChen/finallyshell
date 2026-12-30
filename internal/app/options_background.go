package app

import (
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
	ui.Form(func() {
		ui.Field(locales.BackgroundImage(), func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .Background(a.termColors().Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(96), style.Height(60), style.NoShrink(true), style.Radius(4), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(a.termColors().Background), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if img := a.backgroundImage(); img != nil {
						ui.Image(img).Fit(ui.Cover).Style(style.Width(96), style.Height(60))
					} else if a.settings.TermBackground != "" && st.imageErr == nil {
						// TODO(mygo 1.0): .TextColor(a.termColors().Foreground) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Spinner().Style(style.TextColor(a.termColors().Foreground))
					} else {
						// TODO(mygo 1.0): .TextColor(a.termColors().Foreground.Alpha(0.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(locales.BackgroundNone()).Style(style.FontSize(12), style.TextColor(a.termColors().Foreground.Alpha(0.7)))
					}
				})
				ui.Button(locales.ChooseImage()).Disabled(st.choosing).OnClick(func() {
					a.chooseBackground()
				})
				ui.Button(locales.RemoveImage()).Disabled(a.settings.TermBackground == "").OnClick(func() {
					a.removeBackground()
				})
			})
		}).Error(a.imageErrorText()).Description(locales.BackgroundCopyNote())
		ui.Field(locales.BackgroundFit(), func() {
			chosen := a.settings.TermBackgroundFit
			ui.RadioGroup(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, f := range backgroundFits {
					// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
					ui.Radio(&chosen, f.fit, f.name())
				}
			}).Style(style.Direction(style.Horizontal), style.Gap(16)).Label(locales.BackgroundFit()).Disabled(a.settings.TermBackground == "")
			if chosen != a.settings.TermBackgroundFit {
				a.changeTerminalSettings(func() { a.settings.TermBackgroundFit = chosen })
			}
		})
		ui.Field(locales.BackgroundOpacity(), func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				pct := float64(a.backgroundOpacity() * 100)
				// TODO(mygo 1.0): ui.Slider takes a signal in 1.0, not a pointer: keep pct in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Slider(&pct, 5, 100).Style(style.Width(220)).Label(locales.BackgroundOpacity()).Disabled(a.settings.TermBackground == "").Changed() {
					v := float32(math.Round(pct))
					a.changeTerminalSettings(func() { a.settings.TermBackgroundOpacity = orZero(v, config.DefaultBackgroundOpacity) })
				}
				pctText := ui.Textf("%.0f%%", a.backgroundOpacity()*100).Style(style.Width(40))
				if a.settings.TermBackground == "" {
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					pctText.TextColor(style.Palette.TextMuted)
				}
			})
		}).Description(locales.BackgroundOpacityHint())
	})
	a.lookPreview(false)
	s := a.settings
	a.lookFooter(locales.LookAppliesNow(), func() {
		a.settings.TermBackgroundFit, a.settings.TermBackgroundOpacity = "", 0
	}, s.TermBackgroundFit == "" && s.TermBackgroundOpacity == 0)
}

// imageErrorText says why the background image does not show, or "".
func (a *App) imageErrorText() string {
	if a.look.imageErr == nil {
		return ""
	}
	return describeImageError(a.look.imageErr)
}
