package app

import (
	"slices"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// A grid is a window's arrangement of existing sessions, never their owner.
// Removing a view, changing its layout or returning to a single view cannot
// disconnect a session. A session has one visible cell and one owning window.
type sessionGrid struct {
	rows, cols       int
	slots            []*Session // all pages; cells is a slice of the current page
	cells            []*Session
	page             int
	focus            int
	selected         *Session
	refocus          bool // give the keyboard to the selected cell when it is drawn
	peek             bool // temporarily viewing a session alone; cells are retained
	zoomed           bool
	concentrated     bool
	titles           bool          // reserve title rows only when explicitly pinned
	commandScope     gridSendScope // command bar only; never the Commands tab's send target
	emptyBar         cmdBar
	rowSize, colSize [3]float32
	headerHover      [8]bool
	headerMenu       [8]bool
	headerDrag       *Session
	after            func() // structural changes run after the cells have been built
}

func (g *sessionGrid) enabled() bool { return len(g.cells) > 1 }
func (g *sessionGrid) shown() bool   { return g.enabled() && !g.peek }

// focusMode tells whether the grid shows the terminal alone: the
// concentrated view, without the sidebars and the bottom panel.
func (g *sessionGrid) focusMode() bool { return g.enabled() && g.concentrated }

func (a *App) gridVisible() bool {
	return a.grid.shown() && a.terminalShown()
}

func (g *sessionGrid) index(s *Session) int {
	if s == nil {
		return -1
	}
	return slices.Index(g.cells, s)
}

func (g *sessionGrid) slot(s *Session) int {
	if s == nil {
		return -1
	}
	return slices.Index(g.slots, s)
}

func (g *sessionGrid) pageCount() int {
	if !g.enabled() {
		return 0
	}
	return len(g.slots) / len(g.cells)
}

func (g *sessionGrid) showPage(page int) {
	g.page = page
	size := g.rows * g.cols
	g.cells = g.slots[page*size : (page+1)*size]
	g.peek, g.zoomed = false, false
	g.headerHover, g.headerMenu, g.headerDrag = [8]bool{}, [8]bool{}, nil
}

// Empty cells retain their positions, but do not leave empty trailing pages.
func (g *sessionGrid) trimPages() {
	size := len(g.cells)
	end := len(g.slots)
	for end > size && g.slots[end-1] == nil {
		end--
	}
	g.slots = g.slots[:((end+size-1)/size)*size]
	page := min(g.page, g.pageCount()-1)
	if page != g.page {
		g.showPage(page)
	}
}

func (a *App) changeGridPage(page int) {
	g := &a.grid
	if page < 0 || page >= g.pageCount() || page == g.page && !g.peek {
		return
	}
	g.showPage(page)
	a.moving = nil
	index := min(g.focus, len(g.cells)-1)
	if g.cells[index] == nil {
		for i, s := range g.cells {
			if s != nil {
				index = i
				break
			}
		}
	}
	a.focusGridCell(index, true)
}

func (g *sessionGrid) equalize() {
	for i := range g.rowSize {
		g.rowSize[i], g.colSize[i] = 50, 50
		if i < g.rows-1 {
			g.rowSize[i] = 100 / float32(g.rows-i)
		}
		if i < g.cols-1 {
			g.colSize[i] = 100 / float32(g.cols-i)
		}
	}
}

func (a *App) setGridLayout(rows, cols int) {
	if rows < 1 || cols < 1 || rows > 4 || cols > 4 || rows*cols < 2 || rows*cols > 8 {
		return
	}
	g := &a.grid
	first := !g.enabled()
	previous := g.slots
	if first {
		for _, s := range a.sessions {
			if s.isNewTab() || s.isPanelTab() {
				continue
			}
			previous = append(previous, s)
		}
		// Match the connection manager's case-insensitive name ordering.
		// Equal names retain their session-list order.
		slices.SortStableFunc(previous, func(x, y *Session) int {
			return strings.Compare(strings.ToLower(x.label()), strings.ToLower(y.label()))
		})
	}
	for len(previous) > 0 && previous[len(previous)-1] == nil {
		previous = previous[:len(previous)-1]
	}
	size := rows * cols
	slots := make([]*Session, max(1, (len(previous)+size-1)/size)*size)
	copy(slots, previous)
	g.rows, g.cols, g.slots = rows, cols, slots
	page := 0
	if !first {
		page = min(g.page, len(slots)/size-1)
		if slot := g.slot(a.current()); slot >= 0 {
			page = slot / size
		}
	}
	g.showPage(page)
	a.moving = nil
	g.equalize()
	index := g.index(a.current())
	if index < 0 {
		index = min(g.focus, len(g.cells)-1)
		if first || g.cells[index] == nil {
			for i, s := range g.cells {
				if s != nil {
					index = i
					break
				}
			}
		}
	}
	a.focusGridCell(index, true)
}

// Selection is still the window's active session. Rendering a cell never
// temporarily changes it, so files, monitoring, shortcuts and sends agree.
func (a *App) syncGridSelection() {
	g := &a.grid
	if !g.enabled() {
		return
	}
	cur := a.current()
	if cur == g.selected {
		return
	}
	g.selected = cur
	g.refocus = false
	if slot := g.slot(cur); slot >= 0 {
		page, index := slot/len(g.cells), slot%len(g.cells)
		if page != g.page {
			g.showPage(page)
			a.moving = nil
		}
		if index != g.focus {
			g.zoomed = false
		}
		g.focus, g.peek = index, false
		if !cur.isNewTab() {
			a.followShellDir(cur)
		}
	} else {
		g.peek = cur != nil
		g.zoomed = false
	}
}

func (a *App) focusGridCell(index int, keyboard bool) {
	g := &a.grid
	if index < 0 || index >= len(g.cells) {
		return
	}
	if index != g.focus {
		g.zoomed = false
	}
	g.focus, g.peek = index, false
	s := g.cells[index]
	g.selected = s
	g.refocus = keyboard
	a.active = slices.Index(a.sessions, s)
	if s != nil {
		s.panelMax = false
		if !s.isNewTab() {
			a.followShellDir(s)
		}
	}
	a.redraw()
}

// Placing a session already in the grid swaps its old cell with the target.
// Replacing an unshown session just returns the previous one to the list.
func (a *App) putGridSession(index int, s *Session) {
	g := &a.grid
	if !g.enabled() || index < 0 || index >= len(g.cells) || s == nil || s.isNewTab() || s.isPanelTab() {
		return
	}
	owner := a.winOf(s)
	if owner == nil {
		return
	}
	if owner != a.mainWin {
		a.moveToWindow(s, a.mainWin)
	}
	replaced := g.cells[index]
	if old := g.slot(s); old >= 0 {
		g.slots[old], g.cells[index] = g.cells[index], s
	} else {
		g.cells[index] = s
	}
	a.focusGridCell(index, true)
	a.discardGridPlaceholder(replaced)
	g.trimPages()
}

// A pending credential prompt has no live connection to retain. Do not
// leave an abandoned new-tab row when its destination disappears.
func (a *App) discardGridPlaceholder(s *Session) {
	if s == nil || !s.isNewTab() || a.grid.slot(s) >= 0 {
		return
	}
	if a.isOpen(s) {
		a.closeSession(s)
	}
}

func (a *App) removeGridCell(index int) {
	if index < 0 || index >= len(a.grid.cells) {
		return
	}
	a.removeGridSlot(a.grid.page*len(a.grid.cells) + index)
}

func (a *App) removeGridSlot(slot int) {
	g := &a.grid
	if slot < 0 || slot >= len(g.slots) {
		return
	}
	index, page := slot%len(g.cells), slot/len(g.cells)
	s := g.slots[slot]
	g.slots[slot] = nil
	if page == g.page {
		g.headerHover[index], g.headerMenu[index] = false, false
	}
	if g.headerDrag == s {
		g.headerDrag = nil
	}
	defer a.discardGridPlaceholder(s)
	if s != nil && a.moving != nil && s.panes.has(a.moving) {
		a.moving = nil
	}
	oldPage, peek := g.page, g.peek
	g.trimPages()
	g.peek = peek
	if (page == oldPage && index == g.focus || oldPage != g.page) && !g.peek {
		g.zoomed = false
		for step := 1; step < len(g.cells); step++ {
			next := (index + step) % len(g.cells)
			if g.cells[next] != nil {
				a.focusGridCell(next, true)
				return
			}
		}
		a.focusGridCell(index, true)
	}
	a.redraw()
}

func (a *App) forgetGridSession(s *Session) {
	if slot := a.grid.slot(s); slot >= 0 {
		a.removeGridSlot(slot)
	}
}

func (a *App) zoomGridCell(index int) {
	if index < 0 || index >= len(a.grid.cells) || a.grid.cells[index] == nil {
		return
	}
	zoom := !a.grid.zoomed || a.grid.focus != index
	a.focusGridCell(index, true)
	a.grid.zoomed = zoom
}

func (a *App) moveGridFocus(d paneDir) {
	g := &a.grid
	row, col := g.focus/g.cols, g.focus%g.cols
	switch d {
	case paneLeft:
		col--
	case paneRight:
		col++
	case paneUp:
		row--
	case paneDown:
		row++
	}
	if row >= 0 && row < g.rows && col >= 0 && col < g.cols {
		a.focusGridCell(row*g.cols+col, true)
	}
}

// The existing pane keys navigate within a session first, then cross into
// the neighboring session cell at its edge.
func (a *App) moveTerminalFocus(s *Session, d paneDir) {
	if s != nil && s.split() && s.panes.neighbor(s.pane(), d) != nil {
		a.movePaneFocus(s, d)
	} else if a.gridVisible() {
		a.moveGridFocus(d)
	}
}

// Credentials use the existing dialogs. The destination is an explicit new
// tab, so a late answer cannot replace another cell or create a stray session.
func (a *App) openGridHost(index int, h *config.Host) {
	if index < 0 || index >= len(a.grid.cells) || !a.gridHostAvailable(h) {
		return
	}
	w := a.mainWin
	tab := newSession(nil)
	replaced := a.grid.cells[index]
	a.sessions = append(a.sessions, tab)
	a.grid.cells[index] = tab
	a.focusGridCell(index, true)
	a.discardGridPlaceholder(replaced)
	var open func()
	open = func() {
		if a.winOf(tab) != w || w.grid.slot(tab) < 0 || !tab.isNewTab() {
			return
		}
		a.in(w, func() {
			if !a.gridHostAvailable(h) {
				a.closeSession(tab)
				return
			}
			if a.readChainSecrets(h, open) {
				return
			}
			if need := a.missingSecret(h); need != nil {
				if a.deferPasswordPrompt(tab, open) {
					return
				}
				a.askSecret(need, open)
				a.pwTab, a.pwGridHost = tab, h
				a.pwCancel = func() {
					if a.isOpen(tab) && tab.isNewTab() {
						a.closeSession(tab)
					}
				}
				return
			}
			selected := a.current()
			a.fillTab(tab, h, a.passwords[h.ID])
			if selected != tab {
				a.active = slices.Index(a.sessions, selected)
			}
			a.syncGridSelection()
		})
	}
	open()
}

func (a *App) gridHostAvailable(h *config.Host) bool {
	return h != nil && !h.Deleted() && a.hosts.Host(h.ID) == h
}

func (a *App) gridLayoutItems(m *ui.Menu) {
	for _, layout := range []struct {
		rows, cols int
		label      func() string
	}{
		{1, 2, locales.GridHorizontal}, {2, 1, locales.GridVertical},
		{2, 2, locales.GridFour}, {2, 3, locales.GridSix}, {2, 4, locales.GridEight},
	} {
		if m.Item(layout.label()).Checked(a.grid.rows == layout.rows && a.grid.cols == layout.cols && !a.grid.peek).Chosen() {
			a.grid.after = func() { a.setGridLayout(layout.rows, layout.cols) }
		}
	}
	if a.grid.pageCount() > 1 {
		m.Separator()
		if m.Item(locales.GridPreviousPage()).Disabled(a.grid.page == 0).Chosen() {
			a.grid.after = func() { a.changeGridPage(a.grid.page - 1) }
		}
		if m.Item(locales.GridNextPage()).Disabled(a.grid.page == a.grid.pageCount()-1).Chosen() {
			a.grid.after = func() { a.changeGridPage(a.grid.page + 1) }
		}
	}
	m.Separator()
	if m.Item(locales.GridExit()).Disabled(!a.grid.enabled()).Chosen() {
		a.grid.after = a.exitSessionGrid
	}
}

func (a *App) finishGridAction() {
	if later := a.grid.after; later != nil {
		a.grid.after = nil
		later()
	}
}

func (a *App) gridLayoutMenu(m *ui.Menu) {
	m.Submenu(locales.GridTitle(), a.gridLayoutItems)
	// Session list menus finish structural work after their rows are built.
	if a.grid.after != nil {
		a.afterList = a.finishGridAction
	}
}

func (a *App) gridSessionMenu(m *ui.Menu, s *Session) {
	a.gridLayoutMenu(m)
	if !a.grid.enabled() {
		return
	}
	m.Submenu(locales.GridAdd(), func(m *ui.Menu) {
		for index := range a.grid.cells {
			if m.Item(locales.GridCell(index + 1)).ID(paneNumber(index)).Chosen() {
				a.afterList = func() { a.putGridSession(index, s) }
			}
		}
	})
	if slot := a.grid.slot(s); slot >= 0 && m.Item(locales.GridRemove()).Chosen() {
		a.afterList = func() { a.removeGridSlot(slot) }
	}
}

func (a *App) gridButton(c *ui.Context) {
	b := ui.Button(c, "").Label(locales.GridTitle()).Tooltip(locales.GridTitle()).Shrink(0)
	b.Children(func() { ui.Icon(c, icons.Get("layout-grid")).FontSize(13) })
	b.PopoverMenuButton(a.gridLayoutItems, ui.PopoverMenuButtonOptions{At: ui.AnchorTopEnd, Self: ui.AnchorBottomEnd})
	if a.grid.after != nil {
		c.Invalidate()
	}
}

// Show the cell number directly, rather than a dense grid glyph that
// becomes unreadable at the small size of a session row.
func (a *App) gridSessionLocation(slot int) (label, hint string) {
	index := slot % len(a.grid.cells)
	if a.grid.pageCount() > 1 {
		page := slot/len(a.grid.cells) + 1
		return locales.GridPageCellBadge(page, index+1), locales.GridInPageCell(page, index+1)
	}
	return locales.GridCellBadge(index + 1), locales.GridInCell(index + 1)
}

func (a *App) gridSessionBadge(c *ui.Context, slot int, active bool) {
	fg, bg := theme.Accent, theme.Accent.Alpha(0.12)
	if active {
		fg, bg = theme.AccentText, theme.AccentText.Alpha(0.22)
	}
	label, hint := a.gridSessionLocation(slot)
	ui.Text(c.Key("grid-badge"), label).SingleLine().Bold().FontSize(10.5).
		Padding(1, 5).Radius(5).Background(bg).BorderWidth(1).BorderColor(fg.Alpha(0.25)).TextColor(fg).
		Shrink(0).Label(hint).Tooltip(hint)
}

func (a *App) gridArea(c *ui.Context) {
	g := &a.grid
	defer a.finishGridAction()
	if g.shown() && a.moving != nil {
		visible := false
		for i, s := range g.cells {
			if s != nil && s.panes.has(a.moving) && (!g.zoomed || i == g.focus) {
				visible = true
			}
		}
		if !visible {
			a.moving = nil
		}
	}
	ui.Column(c.Key("session-grid")).Fill().MinWidth(0).MinHeight(0).Children(func() {
		a.gridToolbar(c)
		if g.peek {
			a.sessionTerminal(c.Key("single"), a.current(), true)
			return
		}
		ui.Column(c.Key("grid-cells")).Grow(1).MinHeight(0).Children(func() {
			if g.zoomed && g.cells[g.focus] != nil {
				a.sessionGridCell(c, g.focus)
				return
			}
			a.sessionGridRows(c, 0)
		})
		if a.commandBarOn() {
			a.commandBar(c.Key("grid-command-bar"), a.current())
		}
	})
}

func (a *App) gridToolbar(c *ui.Context) {
	g := &a.grid
	row := ui.Row(c.Key("grid-toolbar")).Gap(6).Padding(4, 6).AlignItems(ui.Center).Background(theme.Surface).Shrink(0)
	compact := row.Bounds().W < 780
	button := func(label, icon string) ui.Element {
		text := label
		if compact {
			text = ""
		}
		b := ui.Button(c, text).Label(label).Tooltip(label).Shrink(0)
		if compact {
			b.Padding(3, 5).Children(func() { ui.Icon(c, icons.Get(icon)).FontSize(15) })
		}
		return b
	}
	row.Children(func() {
		b := ui.Button(c, locales.GridTitle()).Shrink(0)
		b.PopoverMenuButton(a.gridLayoutItems, ui.PopoverMenuButtonOptions{})
		ui.Text(c, strconv.Itoa(g.rows)+" × "+strconv.Itoa(g.cols)).TextColor(theme.TextMuted).FontSize(11).Shrink(0)
		if g.pageCount() > 1 {
			if button(locales.GridPreviousPage(), "chevron-left").Disabled(g.page == 0).Clicked() {
				g.after = func() { a.changeGridPage(g.page - 1) }
			}
			ui.Text(c, locales.GridPage(g.page+1, g.pageCount())).SingleLine().TextColor(theme.TextMuted).FontSize(11).Shrink(0)
			if button(locales.GridNextPage(), "chevron-right").Disabled(g.page == g.pageCount()-1).Clicked() {
				g.after = func() { a.changeGridPage(g.page + 1) }
			}
		}
		if g.peek {
			if ui.Button(c, locales.GridReturn()).Shrink(0).Clicked() {
				g.after = func() { a.focusGridCell(g.focus, true) }
			}
		} else {
			a.gridIcon(c, "rotate-cw", locales.GridRotate(), func() { a.setGridLayout(g.cols, g.rows) })
			a.gridIcon(c, "columns-2", locales.GridEqualize(), g.equalize)
		}
		label := locales.GridHint()
		if s := a.current(); s != nil && !s.isNewTab() {
			label = locales.GridCommandTarget(s.label())
			if g.shown() {
				label = locales.GridCell(g.focus+1) + " · " + label
			}
		}
		if g.shown() && g.commandScope != gridSendCurrent {
			label = a.gridCommandScopeLabel()
		}
		ui.Text(c, label).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).FontSize(11).TextColor(theme.TextMuted).Tooltip(locales.GridHint())
		focusLabel := locales.GridFocusMode()
		focusIcon := "maximize-2"
		if g.concentrated {
			focusLabel = locales.GridShowPanels()
			focusIcon = "minimize-2"
		}
		if button(focusLabel, focusIcon).Clicked() {
			g.concentrated = !g.concentrated
			a.redraw()
		}
		more := ui.Button(c, "").Label(locales.GridSettings()).Tooltip(locales.GridSettings()).Shrink(0)
		more.Children(func() { ui.Icon(c, icons.Get("settings")).FontSize(15) })
		more.PopoverMenuButton(func(m *ui.Menu) {
			if g.shown() {
				m.Submenu(locales.GridCell(g.focus+1), func(m *ui.Menu) { a.gridCellMenu(m, g.focus) })
			}
			if m.Item(locales.GridPinTitles()).Checked(g.titles).Chosen() {
				g.after = func() { g.titles = !g.titles; a.redraw() }
			}
			m.Separator()
			if s := a.current(); m.Item(locales.GridSingle()).Disabled(s == nil || s.isNewTab()).Chosen() {
				g.after = func() { g.peek = true }
			}
			if m.Item(locales.GridExit()).Chosen() {
				g.after = a.exitSessionGrid
			}
		}, ui.PopoverMenuButtonOptions{})
	})
}

func (a *App) exitSessionGrid() {
	cells := a.grid.slots
	a.grid = sessionGrid{}
	for _, s := range cells {
		a.discardGridPlaceholder(s)
	}
	a.redraw()
}

func (a *App) gridIcon(c *ui.Context, icon, label string, action func()) {
	b := ui.Button(c, "").Label(label).Tooltip(label).Padding(3, 5).Shrink(0)
	b.Children(func() { ui.Icon(c, icons.Get(icon)).FontSize(13) })
	if b.Clicked() {
		a.grid.after = action
	}
}

func (a *App) sessionGridRows(c *ui.Context, row int) {
	if row == a.grid.rows-1 {
		a.sessionGridCols(c.Key(row), row, 0)
		return
	}
	pct := &a.grid.rowSize[row]
	el := ui.SplitVerticalPercent(c.Key(row), pct, func() { a.sessionGridCols(c.Key("row"), row, 0) }, func() { a.sessionGridRows(c.Key("tail"), row+1) }).SplitReset(100 / float32(a.grid.rows-row)).Fill()
	a.clampGridSplit(el, pct, true, a.grid.rows-row)
}

func (a *App) sessionGridCols(c *ui.Context, row, col int) {
	if col == a.grid.cols-1 {
		a.sessionGridCell(c.Key(col), row*a.grid.cols+col)
		return
	}
	pct := &a.grid.colSize[col]
	el := ui.SplitPercent(c.Key(col), pct, func() { a.sessionGridCell(c.Key("cell"), row*a.grid.cols+col) }, func() { a.sessionGridCols(c.Key("tail"), row, col+1) }).SplitReset(100 / float32(a.grid.cols-col)).Fill()
	a.clampGridSplit(el, pct, false, a.grid.cols-col)
}

func (a *App) clampGridSplit(el ui.Element, pct *float32, vertical bool, remaining int) {
	room, minimum := el.Bounds().W-1, float32(140)
	if vertical {
		room, minimum = el.Bounds().H-1, 90
	}
	minimum = min(minimum, max(0, room/float32(remaining)))
	clampSplit(el, pct, splitLimits{first: minimum, second: minimum * float32(remaining-1), vertical: vertical, percent: true})
}

func (a *App) gridChooseMenu(m *ui.Menu, index int) {
	m.MaxWidth(360)
	m.Submenu(locales.GridExisting(), func(m *ui.Menu) {
		n := 0
		for _, s := range a.sessions {
			if s.isNewTab() || s.isPanelTab() {
				continue
			}
			n++
			name := s.label() + " · " + s.target()
			label, slot := name, a.grid.slot(s)
			if slot >= 0 {
				// Keep a readable label for accessibility and native menus too.
				badge, _ := a.gridSessionLocation(slot)
				label = badge + " · " + name
			}
			item := m.Item(label).ID(paneNumber(int(s.ID))).Checked(a.grid.cells[index] == s)
			if slot >= 0 {
				item.Content(func(x ui.MenuItemContent) {
					ui.Row(x.Context).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
						a.gridSessionBadge(x.Context, slot, x.Highlighted)
						ui.Text(x.Context, name).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).TextColor(x.Text)
					})
				})
			}
			if item.Chosen() {
				a.grid.after = func() { a.putGridSession(index, s) }
			}
		}
		if n == 0 {
			m.Item(locales.GridNoSessions()).Disabled(true)
		}
	})
	m.Submenu(locales.GridNewConnection(), func(m *ui.Menu) {
		a.gridHostMenu(m, index, "")
	})
}

// Use the same folder normalization and ordering as the connection manager:
// nested folders stay nested, deleted hosts are absent and orphans stay reachable.
func (a *App) gridHostMenu(m *ui.Menu, index int, parent string) {
	folders, hosts := a.hosts.Subfolders(parent), a.hosts.HostsIn(parent)
	for _, f := range folders {
		m.Submenu(f.Name, func(m *ui.Menu) { a.gridHostMenu(m, index, f.ID) }).ID("grid-folder-" + f.ID)
	}
	for _, h := range hosts {
		if m.Item(h.Title() + " · " + h.Target()).ID("grid-host-" + h.ID).Chosen() {
			a.grid.after = func() { a.openGridHost(index, h) }
		}
	}
	if len(folders)+len(hosts) == 0 {
		m.Item(locales.GridNoSavedHosts()).Disabled(true)
	}
}

func (a *App) gridCellMenu(m *ui.Menu, index int) {
	a.gridChooseMenu(m, index)
	m.Separator()
	s := a.grid.cells[index]
	zoom := locales.GridZoom()
	if a.grid.zoomed && a.grid.focus == index {
		zoom = locales.GridRestore()
	}
	if m.Item(zoom).Disabled(s == nil || s.isNewTab()).Chosen() {
		a.grid.after = func() { a.zoomGridCell(index) }
	}
	if m.Item(locales.GridRemove()).Disabled(s == nil).Chosen() {
		a.grid.after = func() { a.removeGridCell(index) }
	}
}

const (
	gridHeaderHeight = 28
	gridCornerWidth  = 54
	gridCornerHeight = 22
	gridCornerInset  = 6
)

func (a *App) sessionGridCell(c *ui.Context, index int) {
	g := &a.grid
	s := g.cells[index]
	box := ui.Column(c.Key("grid-cell-" + paneNumber(index))).Fill().MinWidth(0).MinHeight(0).Background(a.termColors().Background).Label(locales.GridCell(index + 1)).Role(ui.RoleGroup)
	if s == nil || s.term() == nil {
		box.TabStop(false).FocusRing(false)
	}
	if g.focus == index && g.refocus {
		g.refocus = false
		if s != nil && s.term() != nil {
			s.panes.refocus = true
		} else {
			box.Focus()
		}
	}
	box.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
			a.focusGridCell(index, false)
		}
	})
	if d, ok := ui.Drop[sessionDrag](box); ok && d.s != nil && !d.s.isNewTab() {
		g.after = func() { a.putGridSession(index, d.s) }
	}
	_, over := ui.DragOver[sessionDrag](box)
	px, py, hover := box.PointerPosition()
	// Enter at the upper corners, keeping the middle available for the
	// session's own pane grip. Once revealed, the whole title can be used.
	corner := px < 24 || px > box.Bounds().W-24
	g.headerHover[index] = hover && py < gridHeaderHeight && (g.headerHover[index] || py < 12 && corner)
	fixed := g.titles || s == nil || s.isNewTab()
	compact := box.Bounds().W < 240
	show := fixed || g.headerHover[index] || g.headerMenu[index] || s != nil && g.headerDrag == s
	if s != nil && a.current() == s && s.pane() != nil && s.pane().find.open && !fixed && !g.headerMenu[index] {
		show = false // leave the find bar and its input unobstructed
	}
	box.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if g.focus == index || over {
			p.Stroke(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, theme.Accent, 0, 2)
		}
	})
	box.Children(func() {
		if fixed {
			a.gridCellHeader(c.Key("header"), index, false, compact)
		}
		ui.Column(c.Key("content")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			if s == nil {
				ui.Column(c.Key("empty-cell")).Grow(1).MinHeight(0).Center().Gap(8).Children(func() {
					ui.Text(c, locales.GridEmpty()).TextColor(a.termColors().Foreground.Alpha(0.65)).FontSize(13)
					ui.Text(c, locales.GridEmptyNote()).SingleLine().Ellipsis("…").MinWidth(0).FontSize(10).TextColor(a.termColors().Foreground.Alpha(0.5))
					b := ui.Button(c, locales.GridChoose()).Label(locales.GridChoose() + " " + paneNumber(index+1))
					b.PopoverMenuButton(func(m *ui.Menu) { a.gridChooseMenu(m, index) }, ui.PopoverMenuButtonOptions{})
				})
			} else if s.isNewTab() {
				ui.Column(c).Grow(1).Center().Children(func() { widgets.Muted(c, locales.GridPending()) })
			} else {
				a.sessionTerminal(c.Key(s.ID), s, false)
			}
		})
		if !fixed && show {
			a.gridCellHeader(c.Key("header"), index, true, compact)
		}
		a.gridCellCorner(c.Key("corner"), index)
	})
}

// A permanent marker overlays the cell, so hidden titles do not make
// cells hard to identify. It takes no pointer input or terminal space.
func (a *App) gridCellCorner(c *ui.Context, index int) {
	colors := a.termColors()
	fg, bg, border := colors.Foreground.Alpha(0.8), colors.Background.Alpha(0.9), colors.Foreground.Alpha(0.3)
	if a.grid.focus == index {
		fg, bg, border = theme.AccentText, theme.Accent, theme.Accent
	}
	ui.Text(c, locales.GridCellBadge(index+1)).Label(locales.GridCellCorner(index+1)).
		SingleLine().Bold().FontSize(10.5).TextAlign(ui.Center).Padding(2, 6).
		Width(gridCornerWidth).Height(gridCornerHeight).Radius(5).
		Background(bg).BorderWidth(1).BorderColor(border).TextColor(fg).
		Absolute().Top(gridCornerInset).Right(gridCornerInset).ZIndex(3).PassThrough()
}

func (a *App) gridCellHeader(c *ui.Context, index int, floating, compact bool) {
	g := &a.grid
	s := g.cells[index]
	row := ui.Row(c.Key("cell-header")).Gap(4).Padding(2, 6).Height(gridHeaderHeight).AlignItems(ui.Center).Background(theme.Surface).Shrink(0)
	if floating {
		row.Absolute().Top(1).Left(1).Right(gridCornerWidth + gridCornerInset*2).ZIndex(1)
	} else {
		row.PaddingRight(gridCornerWidth + gridCornerInset*2)
	}
	row.Children(func() {
		if !compact {
			ui.Text(c, paneNumber(index+1)).FontSize(10).TextColor(theme.TextMuted).Shrink(0)
		}
		if s != nil {
			title := locales.GridPending()
			if !s.isNewTab() {
				title = s.label()
			}
			name := ui.Text(c, title).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).FontSize(12)
			name.ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					a.focusGridCell(index, true)
				}
			})
			if !s.isNewTab() {
				name.Tooltip(s.target()).Drag(sessionDrag{s})
				_, held := name.PressedButton()
				if held || name.Dragging() {
					g.headerDrag = s
				} else if g.headerDrag == s {
					g.headerDrag = nil
				}
				if at, ok := name.DragMissed(); ok {
					w, h := c.Size()
					win := a.mainWin
					g.after = func() { a.dropOutside(win, s, at, w, h) }
				}
				sessionMark(c, s, g.focus == index)
			}
			zoom := locales.GridZoom()
			zoomIcon := "maximize-2"
			if g.zoomed {
				zoom = locales.GridRestore()
				zoomIcon = "minimize-2"
			}
			if !compact {
				a.gridIcon(c, zoomIcon, zoom, func() { a.zoomGridCell(index) })
			}
		} else {
			widgets.Muted(c, locales.GridCell(index+1)).FontSize(11).Grow(1)
		}
		choose := ui.Button(c, "▾").Label(locales.GridReplace()+" "+paneNumber(index+1)).Tooltip(locales.GridReplace()).Padding(3, 5).Shrink(0)
		choose.PopoverMenuButton(func(m *ui.Menu) {
			if compact {
				a.gridCellMenu(m, index)
			} else {
				a.gridChooseMenu(m, index)
			}
		}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: &g.headerMenu[index]})
		if s != nil && !compact {
			a.gridIcon(c, "x", locales.GridRemove()+" "+paneNumber(index+1), func() { a.removeGridCell(index) })
		}
	})
}
