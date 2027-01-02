package app

import (
	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// optionsWindow is how the options window opens: FinalShell's 选项, a tree
// of pages on the left and the page chosen on the right.
var optionsWindow = WindowSpec{
	Kind:  WindowOptions,
	Title: locales.Options,
	Width: 760, Height: 600,
	MinWidth: 560, MinHeight: 400,
}

// The pages of the options window.
const (
	pageGeneral    = "general"
	pageLayout     = "layout"
	pageTransfers  = "transfers"
	pageTerminal   = "terminal"
	pageMouse      = "terminal/mouse"
	pageShortcuts  = "terminal/shortcuts"
	pageColors     = "terminal/colors"
	pageBackground = "terminal/background"
	pageFont       = "terminal/font"
	pageCommandBar = "terminal/commandbar"
	pageFiles      = "files"
	pageFileIcons  = "files/icons"
	pageFileMenus  = "files/menus"
	pageNetwork    = "network"
	pageCLI        = "commandline"
	pageSync       = "sync"
)

// optionPage is a page of the options window.
type optionPage struct {
	id     string
	parent string // the page whose entry this one's sits under, "" at the top
	title  func() string
	// view builds the page below its title; nil shows that it is still to
	// come.
	view func(a *App)
}

// optionPages are the options window's pages, in the order of its tree,
// each parent before its children. A new page is a line here and a view
// of its own; one still to come has no view yet. Each page is an entry of
// several lines so that pages added side by side change lines apart.
var optionPages = []optionPage{
	{
		id: pageGeneral, title: locales.OptionsGeneral,
		view: (*App).generalPage,
	},
	{
		id: pageLayout, title: locales.OptionsLayout,
		view: (*App).layoutPage,
	},
	{
		id: pageTransfers, title: locales.OptionsTransfers,
		view: (*App).transfersPage,
	},
	{
		id: pageTerminal, title: locales.OptionsTerminal,
		view: (*App).terminalDefaultsPage,
	},
	{
		id: pageMouse, parent: pageTerminal, title: locales.OptionsMouse,
		view: (*App).mousePage,
	},
	{
		id: pageShortcuts, parent: pageTerminal, title: locales.OptionsShortcuts,
		view: (*App).shortcutsPageView,
	},
	{
		id: pageColors, parent: pageTerminal, title: locales.OptionsColorScheme,
		view: (*App).colorsPage,
	},
	{
		id: pageBackground, parent: pageTerminal, title: locales.OptionsBackground,
		view: (*App).backgroundPage,
	},
	{
		id: pageFont, parent: pageTerminal, title: locales.OptionsFont,
		view: (*App).fontPage,
	},
	{
		id: pageCommandBar, parent: pageTerminal, title: locales.OptionsCommandBar,
		view: (*App).commandBarPage,
	},
	{
		id: pageFiles, title: locales.OptionsFileManager,
		view: (*App).fileManagerPage,
	},
	{
		id: pageFileMenus, parent: pageFiles, title: locales.OptionsSftpMenus,
		view: (*App).fileMenusPage,
	},
	{
		id: pageFileIcons, parent: pageFiles, title: locales.OptionsFileIcons,
		view: (*App).fileIconsPage,
	},
	{
		id: pageNetwork, title: locales.OptionsNetwork,
		view: (*App).networkPage,
	},
	{
		id: pageCLI, title: locales.OptionsCommandLine,
		view: (*App).commandLinePage,
	},
	{
		id: pageSync, title: locales.OptionsSync,
		view: (*App).syncPage,
	},
}

// openOptions opens the options window, or brings it to the front.
func (a *App) openOptions() { a.openWindow(optionsWindow, a.optionsView) }

// optionsView is the options window: the pages, and Done below them.
// The options apply as they change, so there is nothing to confirm.
func (a *App) optionsView() {
	pages := make([]widgets.NavPage, len(optionPages))
	for i, p := range optionPages {
		pages[i] = widgets.NavPage{ID: p.id, Parent: p.parent, Title: p.title, View: func() {
			if p.view == nil {
				widgets.Muted(locales.OptionsComingLater())
				return
			}
			p.view(a)
		}}
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		widgets.NavPages(&a.optionsNav, pages).Style(s.Grow(1), s.MinHeight(0))
		ui.Row().Style(s.Padding(10, 14), s.Justify(s.End), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.PrimaryButton(locales.Done()).OnClick(a.on(func() { a.closeWindow(WindowOptions) }))
		})
	})
}

// generalPage is the General page: the language, the appearance, how
// tabs open, and what closing the window does.
func (a *App) generalPage() {
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Text(locales.SettingsLanguage()).Style(s.FontWeight(s.Bold))
		chosen := a.bind(func() string { return a.settings.Language }, a.setLanguage)
		ui.RadioGroup(func() {
			ui.Radio(chosen, "", locales.FollowSystem())
			for _, tag := range a.plat.Languages() {
				ui.Radio(chosen, tag, i18n.Autonym(tag))
			}
		}).Style(s.Direction(s.Horizontal), s.Gap(16)).Label(locales.SettingsLanguage())
	})
	a.appearanceRow()

	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.OptionsTabsAndWindow()).Style(s.FontWeight(s.Bold))
		a.settingUncheck(locales.OptionAutoSelectTab(), &a.settings.NoAutoSelectTab)
		a.settingCheck(locales.OptionMinimizeToTray(), &a.settings.MinimizeToTray)
		a.settingUncheck(locales.OptionConfirmClose(), &a.settings.NoConfirmClose)
		widgets.Muted(locales.OptionConfirmCloseNote()).Style(s.FontSize(12), s.PaddingStart(18))
		a.settingCheck(locales.OptionConfirmCloseSession(), &a.settings.ConfirmCloseSession)
		widgets.Muted(locales.OptionConfirmCloseSessionNote()).Style(s.FontSize(12), s.PaddingStart(18))
	})

	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.OptionsConnections()).Style(s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(locales.OptionKeepAliveBefore())
			ui.NumberInput(a.bind(func() float64 { return float64(a.settings.KeepAliveInterval()) }, func(secs float64) {
				a.changeSettings(func() { a.settings.SetKeepAliveInterval(int(secs)) })
			}), 0, config.MaxKeepAliveSeconds, 1).Style(s.Width(110)).Label(locales.OptionKeepAliveLabel())
			ui.Text(locales.OptionKeepAliveAfter())
		})
		widgets.Muted(locales.OptionKeepAliveNote()).Style(s.FontSize(12))
		a.agentOption()
	})

	a.updatesSection()
}

// changeSettings changes the settings with fn, saves them and shows the
// change in every window.
func (a *App) changeSettings(fn func()) {
	fn()
	a.saveSettings(a.settings)
	a.redraw()
}

func (a *App) fileManagerPage() {
	ui.Text(locales.FilePathBarStyle()).Style(s.FontWeight(s.Bold))
	breadcrumbs := a.bind(func() bool { return a.settings.FilePathBreadcrumbs }, func(on bool) {
		a.changeSettings(func() {
			a.settings.FilePathBreadcrumbs = on
			a.resetFilePathEdits()
		})
	})
	ui.RadioGroup(func() {
		ui.Radio(breadcrumbs, false, locales.FilePathBarInput())
		ui.Radio(breadcrumbs, true, locales.FilePathBarBreadcrumbs())
	}).Style(s.Direction(s.Horizontal), s.Gap(16)).Label(locales.FilePathBarStyle())
	a.settingCheck(locales.OptionSftpQuickDelete(), &a.settings.SFTPQuickDelete)
	widgets.Muted(locales.OptionSftpQuickDeleteNote()).Style(s.FontSize(12), s.PaddingStart(18))
	a.settingUncheck(locales.OptionConfirmSftpQuickDelete(), &a.settings.NoConfirmSFTPQuickDelete).
		Disabled(a.live(func() bool { return !a.settings.SFTPQuickDelete }))
}
