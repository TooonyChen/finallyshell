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
			ui.PrimaryButton(locales.Done()).OnClick(func() {
				a.closeWindow(WindowOptions)
			})
		})
	})
}

// generalPage is the General page: the language, the appearance, how
// tabs open, and what closing the window does.
func (a *App) generalPage() {
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Text(locales.SettingsLanguage()).Style(s.FontWeight(s.Bold))
		chosen := a.settings.Language
		ui.RadioGroup(func() {
			// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
			ui.Radio(&chosen, "", locales.FollowSystem())
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, tag := range a.plat.Languages() {
				// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
				ui.Radio(&chosen, tag, i18n.Autonym(tag))
			}
		}).Style(s.Direction(s.Horizontal), s.Gap(16)).Label(locales.SettingsLanguage())
		if chosen != a.settings.Language {
			a.setLanguage(chosen)
		}
	})
	a.appearanceRow()

	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.OptionsTabsAndWindow()).Style(s.FontWeight(s.Bold))
		autoSelect := !a.settings.NoAutoSelectTab
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep autoSelect in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&autoSelect, locales.OptionAutoSelectTab()).Changed() {
			a.changeSettings(func() { a.settings.NoAutoSelectTab = !autoSelect })
		}
		tray := a.settings.MinimizeToTray
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep tray in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&tray, locales.OptionMinimizeToTray()).Changed() {
			a.changeSettings(func() { a.settings.MinimizeToTray = tray })
		}
		confirm := !a.settings.NoConfirmClose
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep confirm in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&confirm, locales.OptionConfirmClose()).Changed() {
			a.changeSettings(func() { a.settings.NoConfirmClose = !confirm })
		}
		widgets.Muted(locales.OptionConfirmCloseNote()).Style(s.FontSize(12), s.PaddingStart(18))
		confirmSession := a.settings.ConfirmCloseSession
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep confirmSession in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&confirmSession, locales.OptionConfirmCloseSession()).Changed() {
			a.changeSettings(func() { a.settings.ConfirmCloseSession = confirmSession })
		}
		widgets.Muted(locales.OptionConfirmCloseSessionNote()).Style(s.FontSize(12), s.PaddingStart(18))
	})

	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.OptionsConnections()).Style(s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(locales.OptionKeepAliveBefore())
			secs := float64(a.settings.KeepAliveInterval())
			// TODO(mygo 1.0): ui.NumberInput takes a signal in 1.0, not a pointer: keep secs in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.NumberInput(&secs, 0, config.MaxKeepAliveSeconds, 1).Style(s.Width(110)).Label(locales.OptionKeepAliveLabel()).Changed() {
				a.changeSettings(func() { a.settings.SetKeepAliveInterval(int(secs)) })
			}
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
	breadcrumbs := a.settings.FilePathBreadcrumbs
	ui.RadioGroup(func() {
		// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep breadcrumbs in a *ui.Signal and pass it
		ui.Radio(&breadcrumbs, false, locales.FilePathBarInput())
		// TODO(mygo 1.0): ui.Radio takes a signal in 1.0, not a pointer: keep breadcrumbs in a *ui.Signal and pass it
		ui.Radio(&breadcrumbs, true, locales.FilePathBarBreadcrumbs())
	}).Style(s.Direction(s.Horizontal), s.Gap(16)).Label(locales.FilePathBarStyle())
	if breadcrumbs != a.settings.FilePathBreadcrumbs {
		a.changeSettings(func() {
			a.settings.FilePathBreadcrumbs = breadcrumbs
			a.resetFilePathEdits()
		})
	}
	enabled := a.settings.SFTPQuickDelete
	// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep enabled in a *ui.Signal and pass it
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if ui.Checkbox(&enabled, locales.OptionSftpQuickDelete()).Changed() {
		a.changeSettings(func() { a.settings.SFTPQuickDelete = enabled })
	}
	widgets.Muted(locales.OptionSftpQuickDeleteNote()).Style(s.FontSize(12), s.PaddingStart(18))
	confirm := !a.settings.NoConfirmSFTPQuickDelete
	// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep confirm in a *ui.Signal and pass it
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if ui.Checkbox(&confirm, locales.OptionConfirmSftpQuickDelete()).Disabled(!a.settings.SFTPQuickDelete).Changed() {
		a.changeSettings(func() { a.settings.NoConfirmSFTPQuickDelete = !confirm })
	}
}
