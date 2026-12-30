package app

import (
	"slices"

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
	ui.DynamicOn(a.live(func() bool { return a.drawing == nil && !a.panelMaximized() }), func(underTerminal bool) {
		a.panelTabRowIn(tabs, tab, collapsed, onTop, underTerminal)
	})
}

// panelTabRowIn is panelTabRowAt, under the terminal or not.
func (a *App) panelTabRowIn(tabs []bottomTab, tab *int, collapsed, onTop, underTerminal bool) {
	kept := &a.panelTabsScroll
	if a.drawing != nil {
		kept = &a.drawing.panelScroll
	}
	if *kept == nil {
		*kept = ui.NewScrollState()
	}
	scroll := *kept
	line := style.BorderWidth(0, 0, 1, 0)
	if collapsed && !onTop {
		line = style.BorderWidth(1, 0, 0, 0)
	}
	row := ui.Row().Style(style.Padding(0, 6, 0, 6), style.Align(style.Center), style.BorderColor(colors.line), line)
	if underTerminal {
		row.ContextMenu(a.bottomPanelMenu)
	}
	row.Children(func() {
		// The tabs scroll sideways where they do not fit, as in the
		// right column, so that the buttons stay in view; the wheel
		// scrolls them too (tabsWheel).
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0)).Scrollbars(false).
			TrackScroll(scroll).OnScroll(func(ev ui.ScrollEvent) bool { return tabsWheel(scroll, ev) }).Children(func() {
			// The labels are given once: made anew as one changes, as
			// with the number of transfers.
			labels := func() []string {
				out := make([]string, len(tabs))
				for i, t := range tabs {
					out[i] = t.label()
				}
				return out
			}
			ui.DynamicOnFunc(a.live(labels), func(labels []string) {
				if collapsed {
					a.collapsedTabs(labels, tab)
				} else {
					ui.Tabs(a.bound(tab), labels...)
				}
			}, slices.Equal)
		})
		if underTerminal {
			a.bottomPanelButton()
		}
		a.panelCornerButtons(tab)
	})
}

// collapsedTabs are the tabs of the collapsed bottom panel: ui.Tabs's
// look with none chosen, as no page shows, and a click on one, the tab
// of *tab's included, which ui.Tabs would not report, opens the panel on
// it.
func (a *App) collapsedTabs(labels []string, tab *int) {
	chosen := ui.NewSignal(*tab)
	tabs := ui.TabsBase(chosen)
	open := func(i int) {
		*tab = i
		a.setBottomPanelHidden(false)
		a.changed()
	}
	// The arrows choose a tab too, which opens the panel.
	ui.Watch(chosen.Get, func(i, _ int) {
		if i != *tab {
			open(i)
		}
	})
	tabs.List.Style(style.Direction(style.Horizontal), style.Gap(space(1))).Children(func() {
		for i, label := range labels {
			tabs.Tab().Style(style.Padding(space(2), space(3)), style.TextColor(style.Palette.TextMuted), style.Hover(style.TextColor(style.Palette.Text))).
				FocusRing(false).OnClick(func() { open(i) }).
				Children(func() { ui.Text(label).Style(style.SingleLine(true)) })
		}
	})
}

// bottomPanelButton is the button that collapses the bottom panel, a
// chevron down, or opens it, a chevron up; alone on the right, where it
// hides beside the terminal, the chevrons point right and left.
func (a *App) bottomPanelButton() {
	type look struct {
		icon   string
		hidden bool
	}
	ui.DynamicOn(a.live(func() look {
		hide, show := "chevron-down", "chevron-up"
		if a.panelAloneOnRight() {
			hide, show = "chevron-right", "chevron-left"
		}
		if a.bottomHidden {
			return look{show, true}
		}
		return look{hide, false}
	}), func(l look) {
		label := locales.HidePanel
		if l.hidden {
			label = locales.ShowPanel
		}
		widgets.IconButton(l.icon, label).OnClick(a.on(a.toggleBottomPanel))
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
	m.Item(label).OnClick(a.on(a.toggleBottomPanel))
	m.Separator()
	m.Item(a.movePanelLabel()).OnClick(a.on(func() { a.setPanelOnRight(!a.panelOnRight()) }))
	m.Separator()
	a.layoutMenuItem(m)
}

// tabsWheel has the vertical wheel, or a vertical swipe of a touchpad,
// over the panel's tabs scroll them sideways while they do not fit: down
// toward the last tab. Sideways scrolling, and any while they fit, goes on
// to the container as it would without it.
func tabsWheel(s *ui.ScrollState, ev ui.ScrollEvent) bool {
	if ev.DX != 0 || ev.DY == 0 || s.MaxX() <= 0 || ev.Mods&ui.Ctrl != 0 {
		return false
	}
	s.ScrollTo(min(max(s.X()+ev.DY, 0), s.MaxX()), 0)
	return true
}
