package app

import (
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The right column is a column on the terminal's right, full height,
// with the blocks the layout puts there (layout.go): the server monitor,
// the session list or the bottom panel, one or two of them, divided at
// rightMonitorPct. Its width, rightPanelWidth, is kept from the window's
// right edge: a wider window gives the room to the terminal. It is the
// same width whichever blocks are in it, at least 410 DIPs while the
// panel is shown there (180 otherwise): it widens to that as the panel
// comes back, if it was dragged narrower without it (widenRightColumn).
//
// Hidden on the right (panelhide.go), the panel goes away. Alone in the
// column, it takes the column with it, and a thin strip at the
// terminal's right edge keeps the button that shows it; beside another
// block, it collapses to its row of tabs, and the other block takes the
// height.
//
// A panel row's panel has the column's other block beside it, still
// following the current session; full screen shows neither.

// defaultRightWidth is the right column's width, in DIPs, when none is
// saved, and where a double click on its divider puts it back.
const defaultRightWidth = 460

// panelOnRight reports whether the bottom panel is in the right column.
func (a *App) panelOnRight() bool { return column(a.layout[blockPanel]) == 1 }

// setPanelOnRight moves the bottom panel to the bottom of the right
// column, or back under the terminal, as the panel's context menu does,
// and saves the choice; a block in the way moves as on the Layout page.
// Whether it is hidden stays as it was.
func (a *App) setPanelOnRight(right bool) {
	if right == a.panelOnRight() {
		return
	}
	to := slotUnderTerminal
	if right {
		to = slotRightBottom
	}
	a.placeBlock(blockPanel, to)
}

// hiddenPanelStrip is the thin strip at the terminal's right edge while
// the panel on the right is hidden: the button that shows it, and the
// panel's context menu.
func (a *App) hiddenPanelStrip() {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .PaddingY(t.Space(1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Height(s.Fill), s.NoShrink(true), s.Padding(t.Space(1), 2, t.Space(1), 2), s.Align(s.Center), s.Background(s.Palette.Background), s.BorderColor(colors.line), s.BorderWidth(0, 0, 0, 1)).
		ContextMenu(a.bottomPanelMenu).Children(func() {
		a.bottomPanelButton()
	})
}

// hiddenRightMainArea is the main area while the panel on the right is
// hidden: the terminal, and the strip on its right.
func (a *App) hiddenRightMainArea() {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(s.Palette.Background)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() { a.terminalArea() })
		a.hiddenPanelStrip()
	})
}

// monitorOnRight reports whether the server monitor is in the right
// column.
func (a *App) monitorOnRight() bool { return column(a.layout[blockMonitor]) == 1 }

// setMonitorOnRight moves the server monitor to the top of the right
// column, or of the left one, as its context menu does, and saves the
// choice; a block in the way moves as on the Layout page.
func (a *App) setMonitorOnRight(right bool) {
	if right == a.monitorOnRight() {
		return
	}
	to := slotLeftTop
	if right {
		to = slotRightTop
	}
	a.placeBlock(blockMonitor, to)
}

// rightMonitor is the monitor in the right column, on the left column's
// color, as it is there.
func (a *App) rightMonitor() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colors.sidebar)).Children(func() { a.monitorPanel() })
}

// moveMonitorLabel is the monitor's context menu's item that moves it to
// the other side.
func (a *App) moveMonitorLabel() string {
	if a.monitorOnRight() {
		return locales.MoveMonitorLeft()
	}
	return locales.MoveMonitorRight()
}

// movePanelLabel is the context menu's item that moves the panel to the
// other side.
func (a *App) movePanelLabel() string {
	if a.panelOnRight() {
		return locales.MovePanelBottom()
	}
	return locales.MovePanelRight()
}
