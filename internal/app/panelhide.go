package app

import (
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The bottom panel under the terminal can collapse to its row of tabs,
// which stays at the bottom of the main area, and the terminal takes the
// rest of the height. A click on a tab's label opens the panel on that
// tab, at the height it had (terminalPct stays as it was); so do the
// button at the right end of the row, the row's context menu and the
// shortcut (scBottomPanel), which also collapse it.
//
// On the right of the terminal (rightcolumn.go), hiding the panel takes
// its column away, and a strip at the terminal's right edge keeps the
// button that shows it; under the monitor there, it collapses to its row
// of tabs at the column's bottom.
//
// The state is the settings' BottomPanelHidden, saved with the pane
// sizes. A maximized panel and a panel window (paneltab.go) are the panel
// itself and ignore it, as full screen, which shows the terminal alone,
// does.

// setBottomPanelHidden collapses the bottom panel, or opens it, and
// saves the choice.
func (a *App) setBottomPanelHidden(hidden bool) {
	if a.bottomHidden == hidden {
		return
	}
	a.bottomHidden = hidden
	a.saveLayout()
}

// toggleBottomPanel opens the collapsed bottom panel, or collapses it.
func (a *App) toggleBottomPanel() { a.setBottomPanelHidden(!a.bottomHidden) }

// openBottomTab shows tab in the bottom panel of the session shown: in
// its window when the panel is there, which comes to the front, else in
// the main window, where the panel opens if it was collapsed.
func (a *App) openBottomTab(tab int) {
	if p := a.panelRowOf(a.connSession()); p != nil {
		p.panelTab = tab
		a.retitlePanelWindows()
		a.plat.FocusWindow(panelKind(p))
		a.redraw()
		return
	}
	a.bottomTab = tab
	if !a.panelMaximized() { // maximized, it shows whatever the setting
		a.setBottomPanelHidden(false)
	}
}

// collapsedMainArea is the main area while the bottom panel is collapsed:
// the terminal over the panel's row of tabs.
func (a *App) collapsedMainArea() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() { a.terminalArea() })
		a.panelTabRow(a.bottomTabs(), &a.bottomTab, true)
	})
}

// panelTabRow is the bottom panel's row of tabs, on the tab *tab, with
// its buttons at the right end: over the panel's page, or, collapsed,
// alone under the terminal, where it shows no tab as chosen and a click
// on one opens the panel on it. Under the terminal it has the button
// that collapses and opens the panel, and the context menu
// (bottomPanelMenu); a maximized panel's and a panel window's have
// neither.
func (a *App) panelTabRow(tabs []bottomTab, tab *int, collapsed bool) {
	a.panelTabRowAt(tabs, tab, collapsed, false)
}

// panelTabRowAt is panelTabRow, collapsed at the top of the right column
// with onTop, its line below it rather than above.
func (a *App) panelTabRowAt(tabs []bottomTab, tab *int, collapsed, onTop bool) {
	underTerminal := a.drawing == nil && !a.panelMaximized()
	scroll := &a.panelTabsScroll
	if a.drawing != nil {
		scroll = &a.drawing.panelScroll
	}
	row := ui.Row().Style(style.Padding(0, 6, 0, 6), style.Align(style.Center), style.BorderColor(colors.line))
	if collapsed && !onTop {
		// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
		row.BorderWidth(1, 0, 0, 0)
	} else {
		// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
		row.BorderWidth(0, 0, 1, 0)
	}
	if underTerminal {
		row.ContextMenu(a.bottomPanelMenu)
	}
	row.Children(func() {
		labels := make([]string, len(tabs))
		for i, t := range tabs {
			labels[i] = t.label
		}
		// The tabs scroll sideways where they do not fit, as in the
		// right column, so that the buttons stay in view; the wheel
		// scrolls them too (tabsWheel).
		// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0)).Scrollbars(false).
			TrackScroll(scroll).HandleInput(func(ev ui.InputEvent) bool { return tabsWheel(scroll, ev) }).Children(func() {
			if collapsed {
				a.collapsedTabs(labels, tab)
			} else {
				ui.Tabs(tab, labels...)
			}
		})
		if underTerminal {
			a.bottomPanelButton()
		}
		a.panelCornerButtons(*tab)
	})
}

// collapsedTabs are the tabs of the collapsed bottom panel: ui.Tabs's
// look with none chosen, as no page shows, and a click on one, the tab
// of *tab's included, which ui.Tabs would not report, opens the panel on
// it.
func (a *App) collapsedTabs(labels []string, tab *int) {
	c := ui.Current()
	t := c.Theme()
	chosen := *tab
	// TODO(mygo 1.0): ui.TabsBase takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
	tabs := ui.TabsBase(&chosen)
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	tabs.List.Gap(t.Space(1)).Children(func() {
		for i, label := range labels {
			// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			el := tabs.Tab().Padding(t.Space(2), t.Space(3)).FocusRing(false).TextColor(style.Palette.TextMuted)
			if el.Hovered() {
				el.TextColor(style.Palette.Text)
			}
			el.Children(func() { ui.Text(label).Style(style.SingleLine(true)) })
			if el.Clicked() {
				chosen = i
			}
		}
	})
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	if chosen != *tab || tabs.List.Changed() {
		*tab = chosen
		a.setBottomPanelHidden(false)
	}
}

// bottomPanelButton is the button that collapses the bottom panel, a
// chevron down, or opens it, a chevron up; alone on the right, where it
// hides beside the terminal, the chevrons point right and left.
func (a *App) bottomPanelButton() {
	hide, show := "chevron-down", "chevron-up"
	if a.panelAloneOnRight() {
		hide, show = "chevron-right", "chevron-left"
	}
	icon, label := hide, locales.HidePanel()
	if a.bottomHidden {
		icon, label = show, locales.ShowPanel()
	}
	widgets.IconButton(icon, label).OnClick(func() {
		a.toggleBottomPanel()
	})
}

// bottomPanelMenu is the context menu of the bottom panel's row of tabs
// under the terminal: where the panel goes, whether it shows, and the
// Layout page of the options.
func (a *App) bottomPanelMenu(m *ui.Menu) {
	label := locales.HidePanel()
	if a.bottomHidden {
		label = locales.ShowPanel()
	}
	m.Item(label).OnClick(func() {
		a.toggleBottomPanel()
	})
	m.Separator()
	m.Item(a.movePanelLabel()).OnClick(func() {
		a.setPanelOnRight(!a.panelOnRight())
	})
	m.Separator()
	a.layoutMenuItem(m)
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// tabsWheel has the vertical wheel, or a vertical swipe of a touchpad,
// over the panel's tabs scroll them sideways while they do not fit: down
// toward the last tab. Sideways scrolling, and any while they fit, goes on
// to the container as it would without it.
func tabsWheel(s *ui.ScrollState, ev ui.InputEvent) bool {
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	if ev.Kind != ui.InputScroll || ev.DX != 0 || ev.DY == 0 || s.MaxX <= 0 || ev.Mods&ui.Ctrl != 0 {
		return false
	}
	s.X = min(max(s.X+ev.DY, 0), s.MaxX)
	return true
}
