package app

import (
	"reflect"
	"slices"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fontWeights are the weights the Font page offers, with their names.
var fontWeights = []struct {
	weight int
	name   func() string
}{
	{300, locales.FontWeightLight},
	{400, locales.FontWeightRegular},
	{500, locales.FontWeightMedium},
	{600, locales.FontWeightSemibold},
	{700, locales.FontWeightBold},
}

// fontPage is the Font page: the terminal's font family, size, line
// height, weight and ligatures, over a preview.
func (a *App) fontPage() {
	number := func(get func() float32, set func(v float32), lo, hi, step float64) {
		ui.NumberInput(a.bind(func() float64 { return float64(get()) }, func(v float64) {
			a.changeTerminalSettings(func() { set(float32(v)) })
		}), lo, hi, step).Style(style.Width(120))
	}
	ui.Form(func() {
		ui.Field(locales.FontFamily(), func() {
			ui.Autocomplete(a.trimmed(func() string { return a.settings.TermFontFamily }, func(v string) {
				a.changeTerminalSettings(func() { a.settings.TermFontFamily = v })
			}), a.live(a.monoFamilies)).Placeholder(locales.FontFamilyPlaceholder()).Style(style.Width(300))
		}).Description(locales.FontFamilyHint())
		ui.Field(locales.FontSize(), func() {
			number(func() float32 { return a.termFont.Size }, func(v float32) { a.settings.TermFontSize = orZero(v, config.DefaultTermFontSize) }, 6, 48, 0.5)
		})
		ui.Field(locales.FontLineHeight(), func() {
			number(func() float32 { return orDefault(a.settings.TermLineHeight, 1) }, func(v float32) { a.settings.TermLineHeight = orZero(v, 1) }, 0.8, 2, 0.05)
		}).Description(locales.FontLineHeightHint())
		ui.Field(locales.FontWeight(), func() {
			weights := make([]int, len(fontWeights))
			for i, w := range fontWeights {
				weights[i] = w.weight
			}
			a.pick(weights, fontWeightName, func() int {
				// A weight that is not on offer shows as Regular.
				if w := orDefault(a.settings.TermFontWeight, 400); slices.Contains(weights, w) {
					return w
				}
				return 400
			}, func(w int) {
				a.changeTerminalSettings(func() { a.settings.TermFontWeight = orZero(w, 400) })
			}).Style(style.Width(160))
		}).Description(locales.FontWeightHint())
		ui.Field("", func() {
			a.check(locales.FontLigatures(), func() bool { return !a.settings.TermNoLigatures }, func(on bool) {
				a.changeTerminalSettings(func() { a.settings.TermNoLigatures = !on })
			})
		}).Description(locales.FontLigaturesHint())
	})
	a.lookPreview(false)
	a.lookFooter(locales.LookAppliesNow(), func() {
		a.settings.TermFontFamily, a.settings.TermFontSize, a.settings.TermLineHeight = "", 0, 0
		a.settings.TermFontWeight, a.settings.TermNoLigatures = 0, false
	}, func() bool {
		s := a.settings
		return s.TermFontFamily == "" && s.TermFontSize == 0 && s.TermLineHeight == 0 && s.TermFontWeight == 0 && !s.TermNoLigatures
	})
}

// fontWeightName is the name of a weight of fontWeights.
func fontWeightName(weight int) string {
	for _, w := range fontWeights {
		if w.weight == weight {
			return w.name()
		}
	}
	return ""
}

// orDefault is v, or def when v is zero.
func orDefault[T comparable](v, def T) T {
	var zero T
	if v == zero {
		return def
	}
	return v
}

// orZero is v, or zero when it is def: a setting at its default is kept
// as zero.
func orZero[T comparable](v, def T) T {
	var zero T
	if v == def {
		return zero
	}
	return v
}

// lookFooter is the end of a page of the terminal's look: a note, and a
// button restoring the page's defaults with reset, disabled when they
// are the defaults already.
func (a *App) lookFooter(note string, reset func(), defaults func() bool) {
	ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(4, 0, 0, 0)).Children(func() {
		widgets.Muted(note).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0))
		ui.Button(locales.LookRestoreDefaults()).Disabled(a.live(defaults)).OnClick(a.on(func() { a.changeTerminalSettings(reset) }))
	})
}

// lookPreview is a sample of what terminals show with the look the
// settings set: a prompt, a listing in color, and code that ligatures
// join, on the background; with palette, the theme's 16 colors under it.
func (a *App) lookPreview(palette bool) {
	a.lookPreviewTheme(palette, a.termColors)
}

// previewLook is what the preview draws with, made again as it changes.
type previewLook struct {
	font        terminal.Font
	noLigatures bool
	theme       *terminal.Theme
}

func (a *App) lookPreviewTheme(palette bool, th func() *terminal.Theme) {
	ui.Text(locales.LookPreview()).Style(style.FontWeight(style.Bold), style.Padding(6, 0, 0, 0))
	a.terminalBackdropColor(6, func() style.Color { return th().Background }).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(8, 10)).Children(func() {
		ui.DynamicOnFunc(a.live(func() previewLook {
			return previewLook{a.termFont, a.settings.TermNoLigatures, th()}
		}), func(look previewLook) {
			ui.Column().Style(style.Gap(10)).Children(func() {
				ui.Column().Children(look.sample)
				if palette {
					paletteSwatches(look.theme)
				}
			})
		}, func(x, y previewLook) bool { return reflect.DeepEqual(x, y) })
	})
}

// sample is the lines of the preview.
func (l previewLook) sample() {
	f, th := l.font, l.theme
	fg, pal := th.Foreground, th.Palette
	weight := orDefault(f.Weight, 400)
	run := func(text string, color style.Color) ui.Span {
		return ui.Span{Text: text, Style: style.Of(style.TextColor(color))}
	}
	bold := func(text string, color style.Color) ui.Span {
		return ui.Span{Text: text, Style: style.Of(style.TextColor(color), style.FontWeight(style.Weight(min(max(weight+300, 700), 900))))}
	}
	lines := [][]ui.Span{
		{bold("tester@web-1", pal[10]), run(":", fg), bold("~/deploy", pal[12]), run("$ ls --color", fg)},
		{bold("logs", pal[4]), run("  ", fg), bold("deploy.sh", pal[2]), run("  README.md  ", fg), bold("backup.tar.gz", pal[1])},
		{run("if (a != b && c >= d) => x -> y   ", fg), run("0O 1lI", pal[3])},
		{bold("WARN ", pal[11]), run("disk 81% ", fg), bold("ERROR ", pal[9]), run("中文 日本語 한국어", pal[6])},
		{bold("tester@web-1", pal[10]), run(":", fg), bold("~/deploy", pal[12]), run("$ ", fg), run("█", orDefault(th.Cursor, fg))},
	}
	features := ""
	if l.noLigatures {
		features = "calt=0, liga=0"
	}
	for _, line := range lines {
		ui.Spans(line).Style(style.Font(f.Family), style.FontSize(f.Size), style.FontWeight(style.Weight(weight)), style.LineHeight(1.2*orDefault(f.LineHeight, 1)), style.SingleLine(true), style.FontFeatures(features))
	}
}
