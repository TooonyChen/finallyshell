package app

import (
	"slices"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// matchingThemes are the names of the themes holding each word of query,
// of any case, in the order GhosttyThemes sorts them.
func matchingThemes(query string) []string {
	names := terminal.GhosttyThemes()
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return names
	}
	return slices.DeleteFunc(names, func(name string) bool {
		name = strings.ToLower(name)
		for _, w := range words {
			if !strings.Contains(name, w) {
				return true
			}
		}
		return false
	})
}

// colorsPage is the Color scheme page: Ghostty's themes to search and
// choose from, each with its colors, over a preview of the one chosen.
func (a *App) colorsPage() {
	c := ui.Current()
	st := &a.look
	if !st.themeTargetSet {
		st.themeDark, st.themeTargetSet = c.Theme().Dark, true
	}
	follow := a.settings.TermFollowAppearance
	// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep follow in a *ui.Signal and pass it
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if ui.Checkbox(&follow, locales.TermFollowAppearance()).Changed() {
		a.changeTerminalSettings(func() { a.settings.TermFollowAppearance = follow })
		st.themeDark, st.themeScrolled = c.Theme().Dark, false
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if follow {
		chosen := st.themeDark
		ui.RadioGroup(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
				ui.Radio(&chosen, false, locales.TermLightTheme())
				widgets.Muted(themeNameFor(a.settings, false)).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			})
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
				ui.Radio(&chosen, true, locales.TermDarkTheme())
				widgets.Muted(themeNameFor(a.settings, true)).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			})
		}).Style(s.Gap(6)).Label(locales.OptionsColorScheme())
		if chosen != st.themeDark {
			st.themeDark, st.themeScrolled = chosen, false
		}
		widgets.Muted(locales.TermFollowAppearanceNote()).Style(s.FontSize(12))
	}
	current := themeNameFor(a.settings, st.themeDark)
	// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep st.themeQuery in a *ui.Signal and pass it
	ui.SearchField(&st.themeQuery).Placeholder(locales.SearchThemes()).Label(locales.SearchThemes()).Style(s.Width(280))
	names := matchingThemes(st.themeQuery)
	row := slices.Index(names, current)
	if !st.themeScrolled && row >= 0 {
		st.themeScrolled = true
		st.themeList.ScrollTo(row, s.Center)
	}
	st.themeList.Selected = &row
	st.themeList.Key = func(i int) any { return names[i] }
	st.themeList.Label = func(i int) string { return names[i] }
	ui.Column().Style(s.Height(184), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Overflow(s.Clip)).Children(func() {
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		ui.List(&st.themeList, len(names), func(i int) {
			a.themeRow(names[i], i == row, follow && !st.themeDark)
		}).Style(s.Grow(1), s.Padding(4)).Label(locales.OptionsColorScheme()).Children(func() {
			if len(names) == 0 {
				widgets.Muted(locales.NoMatchingThemes()).Style(s.Padding(12, 10))
			}
		})
	})
	if row >= 0 && row < len(names) && names[row] != current {
		name := names[row]
		a.changeTerminalSettings(func() {
			switch {
			case !follow:
				a.settings.TermTheme = orZero(name, config.DefaultTermTheme)
			case st.themeDark:
				a.settings.TermDarkTheme = orZero(name, config.DefaultTermTheme)
			default:
				a.settings.TermLightTheme = orZero(name, config.DefaultTermLightTheme)
			}
		})
	}
	preview := a.termColors()
	if follow {
		preview = a.termColorsFor(st.themeDark)
	}
	a.lookPreviewTheme(true, preview)
	a.lookFooter(locales.ThemesSource(), func() {
		a.settings.TermTheme, a.settings.TermLightTheme, a.settings.TermDarkTheme = "", "", ""
		a.settings.TermFollowAppearance = false
		st.themeScrolled = false
	}, !follow && a.settings.TermTheme == "" && a.settings.TermLightTheme == "" && a.settings.TermDarkTheme == "")
}

// themeRow is the row of the theme name in the list: its name, and its
// background with its first eight colors.
func (a *App) themeRow(name string, chosen, light bool) {
	color := s.Palette.Text
	if chosen {
		color = s.Palette.AccentText
	}
	ui.Row().Style(s.Gap(10), s.Padding(4, 8), s.Align(s.Center)).Children(func() {
		ui.Text(name).Style(s.SingleLine(true), s.TextColor(color), s.Grow(1), s.MinWidth(0))
		def := config.DefaultTermTheme
		if light {
			def = config.DefaultTermLightTheme
		}
		if name == def {
			// TODO(mygo 1.0): .TextColor(color.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ThemeDefault()).Style(s.FontSize(11), s.TextColor(color.Alpha(0.75)))
		}
		th := a.cachedTheme(name)
		if th == nil {
			return
		}
		// TODO(mygo 1.0): .Background(th.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Gap(2), s.Padding(3), s.Radius(4), s.Background(th.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			// TODO(mygo 1.0): .TextColor(th.Foreground) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("Aa").Style(s.FontSize(11), s.TextColor(th.Foreground), s.Padding(0, 4, 0, 2))
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, col := range th.Palette[1:7] {
				// TODO(mygo 1.0): .Background(col) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2), s.Background(col))
			}
		})
	})
}

// paletteSwatches are the 16 colors of th, as programs number them, in
// two rows: the normal ones over the bright ones.
func paletteSwatches(th *terminal.Theme) {
	ui.Column().Style(s.Gap(4)).Children(func() {
		for r := range 2 {
			ui.Row().Style(s.Gap(4)).Children(func() {
				for i := range 8 {
					n := r*8 + i
					// TODO(mygo 1.0): .Background(th.Palette[n]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Height(22), s.Grow(1), s.Basis(0), s.Radius(3), s.Background(th.Palette[n]), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						// TODO(mygo 1.0): .TextColor(contrastText(th.Palette[n])) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(strconv.Itoa(n)).Style(s.FontSize(10), s.TextColor(contrastText(th.Palette[n])))
					})
				}
			})
		}
	})
}

// contrastText is black or white, whichever reads better on bg.
func contrastText(bg s.Color) s.Color {
	if 299*int(bg.R)+587*int(bg.G)+114*int(bg.B) < 140*1000 {
		return s.Hex("#ffffff")
	}
	return s.Hex("#000000")
}
