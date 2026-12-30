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
	open := a.connTree.tree.Open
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
		leftPageSwitch(a.bind(func() int { return a.left.page }, a.setLeftPage),
			a.live(func() string { return locales.SessionsTitle(a.sessionCount()) }), locales.ConnectionsPage)
		ui.Spacer()
		headerButton("settings", locales.Options()).OnClick(a.on(a.openOptions))
		ui.DynamicOn(a.live(func() int { return a.left.page }), func(page int) {
			if page == leftConnections {
				headerButton("plus", locales.NewConnection()).OnClick(a.on(func() {
					m := &a.connTree
					a.newConnectionIn(m, a.treeTarget(m))
				}))
				return
			}
			headerButton("server", locales.ConnectionManager()).OnClick(a.on(func() {
				a.showManager(false) // alone, as the start page's button opens it
			}))
			headerButton("plus", locales.NewTab()).OnClick(a.on(a.NewTab))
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
func leftPageSwitch(page *ui.Signal[int], labels ...func() string) ui.Element {
	parts := ui.SegmentedBase(page)
	radius := lightTheme.Radius // the same in both themes
	track := parts.Group.Label(locales.LeftPanelPages()).Style(style.MinWidth(0), style.Shrink(1),
		style.Align(style.Stretch), style.Padding(space(0.5)), style.Gap(space(0.5)),
		style.Radius(radius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	shown := style.LightDark(lightTheme.Background, darkTheme.SurfacePressed)
	track.Children(func() {
		for i, label := range labels {
			parts.Segment().Style(style.MinWidth(0), style.Shrink(1), style.Padding(space(1), space(2)),
				style.Radius(max(radius-space(0.5), 0)), style.TextColor(style.Palette.Text),
				style.Dynamic(func() style.Attr {
					if i == page.Get() {
						return style.Of(style.Background(shown), style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: style.RGBA(0, 0, 0, 0.12)}))
					}
					return style.Of(style.Hover(style.Background(style.Palette.SurfaceHover)))
				})).Children(func() {
				// As wide as 12 was before MyGo 1.0 measured text unrounded.
				ui.Text(label).Style(style.FontSize(11.5), style.SingleLine(true), style.MinWidth(0))
			})
		}
	})
	return track
}

// connectionPage is the Connections page: the search over the tree.
func (a *App) connectionPage() {
	m := &a.connTree
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(4), style.Padding(0, 4, 4, 4)).Children(func() {
		search := ui.SearchField(a.bind(func() string { return m.query }, func(q string) {
			m.query = q
			a.searchChanged(m)
		})).Placeholder(locales.SearchConnections()).OnSubmit(a.on(func() { a.connectFound(m) })).OnTextKey(a.toTree(m))
		search.Label(locales.SearchConnections()).Style(style.Width(style.Fill), style.Margin(0, 2))
		a.follow(func() {
			if a.left.focusSearch {
				a.left.focusSearch = false
				search.Focus()
			}
		})
		a.connTreeView(m)
		ui.Show(a.live(func() bool { return m.saveErr != nil }), func() {
			ui.Text(a.live(func() string {
				if m.saveErr == nil {
					return ""
				}
				return m.saveErr()
			})).Style(style.TextColor(style.Palette.Danger), style.FontSize(12), style.Padding(0, 6))
		})
	})
	// The user opens and closes the folders in the tree's own set.
	ui.WatchFunc(a.live(func() []string {
		m.tree.Open.Keys()
		return a.openFolders()
	}), func(_, _ []string) { a.keepFoldersOpen() }, slices.Equal)
}

// connTreeView is the page's tree: one column, as the rows of the
// session list are, with its own arrows (the Prefix of its rows), so
// that the whole row takes the menu and the drops.
func (a *App) connTreeView(m *managerState) {
	var prefix ui.TreeRow // of the row being made
	tree := ui.Tree(a.live(func() []managerItem { return a.newManagerTree(m).roots() }), func(it managerItem) managerItem { return it },
		func(it managerItem) []managerItem {
			a.rev.Get()
			return a.newManagerTree(m).children(it)
		}, func(it managerItem, _ ui.TreeRow) {
			ui.DynamicOn(a.live(func() bool { return a.shownItem(it) }), func(shown bool) {
				if shown {
					a.connTreeRow(m, it, prefix)
				}
			})
		}).Expanded(m.tree.Open).Prefix(func(r ui.TreeRow) { prefix = r }).
		RowLabel(a.managerTitle).OnActivate(func(managerItem) { a.openChosen(m)() }).
		Style(style.Grow(1), style.MinHeight(0))
	tree.KeepAccent() // the sidebar's choice stays as clear without the keyboard
	a.treeList(m, tree.ListElement)
	keepList(&m.place, tree.ListElement)
	a.treeDrop(m, tree.Element, managerItem{}, func() string { return "" })
	a.treeEmpty(tree.Element, m, 8, func() bool { return len(a.hosts.Live()) == 0 && len(a.hosts.Folders) == 0 }, locales.ConnTreeEmpty)
	a.newItemsMenu(tree.Element, m, func() string { return "" })
}

// connTreeRow is the row of it, a folder or a host, as deep and open as
// r says.
func (a *App) connTreeRow(m *managerState, it managerItem, r ui.TreeRow) {
	row := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.AlignSelf(style.Stretch), style.Gap(5), style.Align(style.Center), style.Padding(4, 8, 4, 4), style.Radius(4),
		style.Background(func() style.Color {
			if m.over.Get() == it {
				return style.Palette.Accent.Alpha(0.14)
			}
			return style.Transparent
		}))
	a.treeDrop(m, row, it, func() string { return a.itemFolder(it) })
	row.ContextMenu(func(menu *ui.Menu) { a.managerItemMenu(m, menu, it) })
	host := func() *config.Host {
		if h := a.hosts.Host(it.host); h != nil {
			return h
		}
		return &config.Host{}
	}
	if it.isHost() {
		row.Tooltip(a.live(func() string { return hostTooltip(host()) }))
	}
	row.Children(func() {
		if r.Depth() > 0 {
			ui.Box().Style(style.Width(float32(r.Depth())*connIndent), style.NoShrink(true))
		}
		arrow := r.Arrow().Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center))
		if r.HasChildren() {
			treeArrow(arrow, r.Expanded)
		}
		if !it.isHost() {
			ui.Icon(icons.Get("folder")).Style(style.FontSize(15), style.TextColor(folderColor))
		} else {
			ui.Icon(icons.Get("server")).Style(style.FontSize(14), style.Opacity(0.75))
		}
		ui.Text(a.live(func() string { return a.managerTitle(it) })).Style(style.SingleLine(true), style.MinWidth(0))
		if it.isHost() {
			// dot is the color of the row's dot, if it has one.
			type dot struct {
				color style.Color
				ok    bool
			}
			ui.DynamicOn(a.live(func() dot { c, ok := a.sessionDot(host()); return dot{c, ok} }), func(d dot) {
				if d.ok {
					widgets.StatusDot(d.color)
				}
			})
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
			return s.statusColor(), true
		case statusConnecting:
			color, ok = s.statusColor(), true
		}
	}
	return color, ok
}
