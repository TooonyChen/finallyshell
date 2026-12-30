package app

import (
	"slices"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The panel under the server monitor has two pages, switched in its
// header: the session tabs (sidebar.go), and Connections, the saved hosts
// in their folders, as MobaXterm's session tree and Xshell's Sessions
// pane keep them in the main window. Connections is the connection
// manager's tree (manager.go), with its search, menus and dragging, in
// one column: the names, a dot on the hosts with a session open, and the
// rest in a tooltip. Opening a host there opens a session as the start
// page does, and the page stays, to open the next.
//
// Both trees read a.hosts, so a change in one shows in the other at once.
// Each has its own managerState: what is open, chosen and searched, and
// its questions, which this page asks in the main window. It never shows
// the deleted hosts, so it asks before deleting one, and has neither the
// manager's filter nor its sort.
//
// The page shown and the folders open are kept in the settings
// (leftPanelPage, connectionTreeExpanded), on this device only: the
// folders by their IDs, which stay as they are renamed and moved.

// The pages of the left panel, in its switch's order.
const (
	leftSessions = iota
	leftConnections
)

// leftPanel is the page the left panel shows, and what its Connections
// page keeps besides its tree.
type leftPanel struct {
	page int
	// focusSearch gives the page's search the keyboard in the next frame
	// it shows.
	focusSearch bool
	// saved are the IDs of the folders open, as the settings have them.
	saved []string
}

// connIndent is how far each level of the tree is indented, in DIPs.
const connIndent = 14

// restoreLeftPanel shows the page and opens the folders the settings
// keep: every folder before the user opened or closed any.
func (a *App) restoreLeftPanel() {
	if a.settings.LeftPanelPage == config.LeftPanelConnections {
		a.left.page = leftConnections
	}
	open := &a.connTree.tree.Open
	if ids := a.settings.ConnectionTreeExpanded; ids != nil {
		for _, id := range *ids {
			open.Add(managerItem{folder: id})
		}
	} else {
		for _, f := range a.hosts.Folders {
			open.Add(managerItem{folder: f.ID})
		}
	}
	a.left.saved = a.openFolders()
}

// openFolders are the IDs of the folders open in the page's tree, each
// after the one it is in.
func (a *App) openFolders() []string {
	out := []string{}
	for _, f := range a.allFolders() {
		if a.connTree.tree.Open.Has(managerItem{folder: f.ID}) {
			out = append(out, f.ID)
		}
	}
	return out
}

// keepFoldersOpen saves the folders open in the page's tree as they
// change: not while searching, as the search opens those holding what it
// finds, and closes them again once it is cleared.
func (a *App) keepFoldersOpen() {
	if a.connTree.searching {
		return
	}
	ids := a.openFolders()
	if slices.Equal(ids, a.left.saved) {
		return
	}
	a.left.saved = ids
	a.settings.ConnectionTreeExpanded = &ids
	a.saveSettings(a.settings)
}

// setLeftPage shows page in the left panel, and keeps the choice.
func (a *App) setLeftPage(page int) {
	if page == a.left.page {
		return
	}
	a.left.page = page
	a.settings.LeftPanelPage = ""
	if page == leftConnections {
		a.settings.LeftPanelPage = config.LeftPanelConnections
		a.endRename(false) // its field is in a row no longer shown
	}
	a.saveSettings(a.settings)
}

// switchLeftPanel is the shortcut's: the Connections page with the
// keyboard in its search, or back to the sessions, with the keyboard in
// the terminal.
func (a *App) switchLeftPanel() {
	if a.left.page == leftConnections {
		a.setLeftPage(leftSessions)
		if s := a.current(); s != nil && s.term() != nil {
			s.bar.toTerm = true
		}
		return
	}
	if a.fullScreen.on {
		a.setFullScreen(false) // to show it
	}
	a.setLeftPage(leftConnections)
	a.left.focusSearch = true
}

// leftPanelHeader is the switch between the pages, and the buttons: the
// options, then the connection manager and a new tab, or a new connection
// on the Connections page.
func (a *App) leftPanelHeader() {
	ui.Row().Style(style.Padding(6, 6, 6, 8), style.Gap(2), style.Align(style.Center)).Children(func() {
		page := a.left.page
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if leftPageSwitch(&page, locales.SessionsTitle(a.sessionCount()), locales.ConnectionsPage()).Changed() {
			a.setLeftPage(page)
		}
		ui.Spacer()
		headerButton("settings", locales.Options()).OnClick(func() {
			a.openOptions()
		})
		if a.left.page == leftConnections {
			headerButton("plus", locales.NewConnection()).OnClick(func() {
				m := &a.connTree
				a.newConnectionIn(m, a.treeTarget(m))
			})
			return
		}
		headerButton("server", locales.ConnectionManager()).OnClick(func() {
			a.showManager(false) // alone, as the start page's button opens it
		})
		headerButton("plus", locales.NewTab()).OnClick(func() {
			a.NewTab()
		})
	})
}

// headerButton is a button of the left panel's header: an icon button a
// little narrower than the others, so that the page switch keeps its
// labels beside three of them in a sidebar of the default width.
func headerButton(icon, label string) ui.Element {
	return widgets.IconButton(icon, label).Style(style.Width(20))
}

// leftPageSwitch is the switch between the pages, a segmented control
// with the theme's look in small text, whose segments shrink, cutting
// their labels short, in a sidebar too narrow for them and the buttons.
func leftPageSwitch(page *int, labels ...string) ui.Element {
	parts := ui.SegmentedBase(page)
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
	track := parts.Group.Label(locales.LeftPanelPages()).MinWidth(0).Shrink(1).
		AlignItems(style.Stretch).Padding(space(0.5)).Gap(space(0.5)).
		Radius(theme.Radius).Background(style.Palette.Surface).Border(1, style.Palette.Border)
	track.Children(func() {
		for i, label := range labels {
			// TODO(mygo 1.0): .Segment() takes no index in 1.0: the first call makes segment 0, the next segment 1, so call it in their order (it was i)
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			s := parts.Segment().MinWidth(0).Shrink(1).Padding(space(1), space(2)).
				Radius(max(theme.Radius-space(0.5), 0)).TextColor(style.Palette.Text)
			switch {
			case i == *page && theme.Dark:
				s.Background(style.Palette.SurfacePressed).Shadow(0, 1, 2, 0, style.RGBA(0, 0, 0, 0.12))
			case i == *page:
				s.Background(style.Palette.Background).Shadow(0, 1, 2, 0, style.RGBA(0, 0, 0, 0.12))
			case s.Hovered():
				s.Background(style.Palette.SurfaceHover)
			}
			s.Children(func() { ui.Text(label).Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0)) })
		}
	})
	return track
}

// connectionPage is the Connections page: the search over the tree.
func (a *App) connectionPage() {
	m := &a.connTree
	var later []func() // what changes the tree, once it is built
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(4), style.Padding(0, 4, 4, 4)).Children(func() {
		// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep m.query in a *ui.Signal and pass it
		search := ui.SearchField(&m.query).Placeholder(locales.SearchConnections()).Label(locales.SearchConnections()).
			Style(style.Width(style.Fill), style.Margin(0, 2))
		if a.left.focusSearch {
			// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
			search.Focus()
			a.left.focusSearch = false
		}
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if search.Changed() {
			a.searchChanged(m)
		}
		// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
		if search.Shortcut(0, ui.KeyDown) {
			m.focus = true
		}
		search.OnSubmit(func() {
			a.connectFound(m)
		})
		a.connTreeView(m, &later)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if m.saveErr != nil {
			ui.Text(m.saveErr()).Style(style.TextColor(style.Palette.Danger), style.FontSize(12), style.Padding(0, 6))
		}
	})
	for _, fn := range later {
		fn()
	}
	a.keepFoldersOpen()
}

// connTreeView is the page's tree: one column, as the rows of the
// session list are, with its own arrows (the Prefix of its rows), so
// that the whole row takes the menu and the drops.
func (a *App) connTreeView(m *managerState, later *[]func()) {
	t := a.newManagerTree(m)
	// Retain the sidebar's chosen connections without keyboard focus.
	m.tree.List.KeepAccent = true
	choose := a.treeFrame(m, t)
	over := managerItem{}
	drop := a.treeDropZone(m, later, &over)
	// TODO(mygo 1.0): ui.OutlineRow is ui.TreeRow in 1.0, the row function's second argument
	var prefix ui.OutlineRow
	m.tree.Prefix = func(r ui.OutlineRow) { prefix = r }
	// TODO(mygo 1.0): ui.Outline is ui.Tree in 1.0: ui.Tree(roots, key, children, func(it T, r ui.TreeRow) { … }); what is open is .Expanded(set), a *ui.Set of keys
	tree := ui.Outline(&m.tree, t.roots(), t.children, func(it managerItem) {
		a.connTreeRow(m, it, prefix, drop, later)
	}).Style(style.Grow(1), style.MinHeight(0))
	drop(tree, managerItem{}, "")
	m.over = over
	tree.Children(func() {
		if t.search && len(t.roots()) == 0 {
			widgets.Muted(locales.NoMatchingHosts()).Style(style.Padding(8, 10))
		} else if len(a.hosts.Live()) == 0 && len(a.hosts.Folders) == 0 {
			widgets.Muted(locales.ConnTreeEmpty()).Style(style.Padding(8, 10))
		}
	})
	a.newItemsMenu(tree, m, "", later)
	a.finishTree(m, tree, choose, later)
}

// TODO(mygo 1.0): ui.OutlineRow is ui.TreeRow in 1.0, the row function's second argument
// connTreeRow is the row of it, a folder or a host, as deep and open as
// r says.
func (a *App) connTreeRow(m *managerState, it managerItem, r ui.OutlineRow, drop func(ui.Element, managerItem, string), later *[]func()) {
	var f *config.Folder
	var h *config.Host
	into := ""
	if it.isHost() {
		if h = a.hosts.Host(it.host); h == nil {
			return
		}
		into = a.folderOf(h)
	} else {
		if f = a.hosts.Folder(it.folder); f == nil {
			return
		}
		into = f.ID
	}
	color, muted := style.Palette.Text, style.Palette.TextMuted
	if m.isChosen(it) {
		color, muted = style.Palette.AccentText, style.Palette.AccentText.Alpha(0.75)
	}
	row := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.AlignSelf(style.Stretch), style.Gap(5), style.Align(style.Center), style.Padding(4, 8, 4, 4), style.Radius(4))
	if it == m.over {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(style.Palette.Accent.Alpha(0.14))
	}
	drop(row, it, into)
	// A list choosing one row does not choose it on a right-click: the
	// menu acts on the row it was opened on, chosen for it.
	row.ContextMenu(func(menu *ui.Menu) {
		*later = append(*later, func() {
			if i := m.rowOfItem(it); i >= 0 {
				m.row = i
			}
		})
		a.managerItemMenu(m, menu, it, later)
	})
	if h != nil {
		row.Tooltip(hostTooltip(h))
	}
	row.Children(func() {
		if r.Depth > 0 {
			// TODO(mygo 1.0): .Width(float32(r.Depth) * connIndent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(float32(r.Depth)*connIndent), style.NoShrink(true))
		}
		arrow := r.Arrow().Size(16, 16).Center()
		if r.Branch {
			icon := "chevron-right"
			if r.Open {
				icon = "chevron-down"
			}
			arrow.Children(func() {
				ui.Icon(icons.Get(icon)).Style(style.FontSize(13), style.TextColor(muted))
			})
		}
		if f != nil {
			ui.Icon(icons.Get("folder")).Style(style.FontSize(15), style.TextColor(folderColor))
			ui.Text(f.Name).Style(style.SingleLine(true), style.MinWidth(0), style.TextColor(color))
			return
		}
		// TODO(mygo 1.0): .TextColor(color.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icons.Get("server")).Style(style.FontSize(14), style.TextColor(color.Alpha(0.75)))
		ui.Text(h.Title()).Style(style.SingleLine(true), style.MinWidth(0), style.TextColor(color))
		if dot, ok := a.sessionDot(h); ok {
			widgets.StatusDot(dot)
		}
	})
}

// hostTooltip is the tooltip of a host's row: where it connects, and the
// first line of its notes.
func hostTooltip(h *config.Host) string {
	s := h.User + "@" + h.Addr + ":" + strconv.Itoa(h.PortOr22())
	if notes, _, _ := strings.Cut(h.Notes, "\n"); strings.TrimSpace(notes) != "" {
		s += "\n" + notes
	}
	return s
}

// sessionDot is the color of the dot of h's row: the color of its
// sessions' dots in the session list, of one connected, else of one
// connecting. ok is false when none is.
func (a *App) sessionDot(h *config.Host) (color style.Color, ok bool) {
	for _, s := range a.everySession() {
		if s.Host == nil || s.Host.ID != h.ID { // a new tab, a local terminal
			continue
		}
		switch s.status {
		case statusConnected:
			return s.statusColor(theme), true
		case statusConnecting:
			color, ok = s.statusColor(theme), true
		}
	}
	return color, ok
}
