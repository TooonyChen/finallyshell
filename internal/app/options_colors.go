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
	st := &a.look
	if !st.themeTargetSet {
		st.themeDark, st.themeTargetSet = ui.Untrack(isDark), true // as the page opens
	}
	follow := a.live(func() bool { return a.settings.TermFollowAppearance })
	dark := a.live(func() bool { return st.themeDark })
	a.check(locales.TermFollowAppearance(), follow, func(on bool) {
		a.changeTerminalSettings(func() { a.settings.TermFollowAppearance = on })
		st.themeDark, st.themeScrolled = isDark(), false
	})
	ui.Show(follow, func() {
		chosen := a.bind(dark, func(dark bool) { st.themeDark, st.themeScrolled = dark, false })
		radio := func(dark bool, label string) {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Radio(chosen, dark, label)
				widgets.Muted(a.live(func() string { return themeNameFor(a.settings, dark) })).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			})
		}
		ui.RadioGroup(func() {
			radio(false, locales.TermLightTheme())
			radio(true, locales.TermDarkTheme())
		}).Style(s.Gap(6)).Label(locales.OptionsColorScheme())
		widgets.Muted(locales.TermFollowAppearanceNote()).Style(s.FontSize(12))
	})
	ui.SearchField(a.bound(&st.themeQuery)).Placeholder(locales.SearchThemes()).Label(locales.SearchThemes()).Style(s.Width(280))
	names := ui.NewMemoFunc(a.live(func() []string { return matchingThemes(st.themeQuery) }), slices.Equal)
	current := a.bind(func() string { return themeNameFor(a.settings, st.themeDark) }, func(name string) {
		if name == "" {
			return
		}
		a.changeTerminalSettings(func() {
			switch {
			case !a.settings.TermFollowAppearance:
				a.settings.TermTheme = orZero(name, config.DefaultTermTheme)
			case st.themeDark:
				a.settings.TermDarkTheme = orZero(name, config.DefaultTermTheme)
			default:
				a.settings.TermLightTheme = orZero(name, config.DefaultTermLightTheme)
			}
		})
	})
	ui.Column().Style(s.Height(184), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Overflow(s.Clip)).Children(func() {
		list := ui.List(names, func(name string) string { return name }, func(name string, _ ui.ListRow) { a.themeRow(name) }).
			Select(current).RowLabel(func(name string) string { return name }).KeepAccent().
			Style(s.Grow(1), s.Padding(4))
		list.Label(locales.OptionsColorScheme()).Children(func() {
			ui.Show(func() bool { return len(names.Get()) == 0 }, func() {
				widgets.Muted(locales.NoMatchingThemes()).Style(s.Padding(12, 10))
			})
		})
		a.follow(func() {
			if row := slices.Index(names.Get(), themeNameFor(a.settings, st.themeDark)); !st.themeScrolled && row >= 0 {
				st.themeScrolled = true
				list.ScrollTo(row, s.Center)
			}
		})
	})
	a.lookPreviewTheme(true, func() *terminal.Theme {
		if a.settings.TermFollowAppearance {
			return a.termColorsFor(st.themeDark)
		}
		return a.termColors()
	})
	a.lookFooter(locales.ThemesSource(), func() {
		a.settings.TermTheme, a.settings.TermLightTheme, a.settings.TermDarkTheme = "", "", ""
		a.settings.TermFollowAppearance = false
		st.themeScrolled = false
	}, func() bool {
		return !a.settings.TermFollowAppearance && a.settings.TermTheme == "" && a.settings.TermLightTheme == "" && a.settings.TermDarkTheme == ""
	})
}

// themeRow is the row of the theme name in the list: its name, and its
// background with its first eight colors.
func (a *App) themeRow(name string) {
	ui.Row().Style(s.Gap(10), s.Padding(4, 8), s.Align(s.Center)).Children(func() {
		ui.Text(name).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Show(a.live(func() bool {
			if a.settings.TermFollowAppearance && !a.look.themeDark {
				return name == config.DefaultTermLightTheme
			}
			return name == config.DefaultTermTheme
		}), func() {
			ui.Text(locales.ThemeDefault()).Style(s.FontSize(11), s.Opacity(0.75))
		})
		th := a.cachedTheme(name)
		if th == nil {
			return
		}
		ui.Row().Style(s.Gap(2), s.Padding(3), s.Radius(4), s.Background(th.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text("Aa").Style(s.FontSize(11), s.TextColor(th.Foreground), s.Padding(0, 4, 0, 2))
			for _, col := range th.Palette[1:7] {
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
					ui.Box().Style(s.Height(22), s.Grow(1), s.Basis(0), s.Radius(3), s.Background(th.Palette[n]), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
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
