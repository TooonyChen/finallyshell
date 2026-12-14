package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The connection manager is FinalShell's 连接管理器: a window of its own
// with the saved hosts in a tree of folders, searched as the user types.
// Connecting from it opens a session in the main window, as the start
// page does; deleting moves a host to the deleted ones, which "Show
// deleted" lists to restore or to delete for good.

// WindowManager is the connection manager's window.
const WindowManager WindowKind = "manager"

// managerSpec is how the manager opens: a child of the main window that
// does not block it, and is large enough for the connection editor to be
// a sheet of it on macOS.
var managerSpec = WindowSpec{
	Kind:  WindowManager,
	Title: locales.ManagerTitle,
	// Wide enough for the toolbar's buttons, Keys included, with room to
	// spare for wider fonts (TestManagerToolbarFits): narrower, they go
	// into its overflow menu.
	Width: 1000, Height: 640,
	MinWidth: 680, MinHeight: 420,
}

// managerItem is a row of the manager's tree: a folder, by its ID, or a
// host, by its.
type managerItem struct{ folder, host string }

func (it managerItem) isHost() bool { return it.host != "" }

// managerDrag is what dragging rows of the manager drags.
type managerDrag []managerItem

// managerState is what a tree of the saved hosts keeps while the app
// runs: the manager's, or the main window's Connections page
// (conntree.go), which has neither the filter, the sort nor the deleted
// hosts.
type managerState struct {
	// win is the window the tree is in: WindowManager, or WindowMain for
	// the Connections page. The editor it opens is a child of it.
	win WindowKind

	tree itemTree[managerItem]
	// selected are the rows chosen, and cursor the one the keys move
	// from, the zero item for none.
	selected    *ui.Set[managerItem]
	cursor      *ui.Signal[managerItem]
	sort        *ui.Signal[ui.SortOrder]
	query       string
	filter      string // the folder shown, "" for all
	showDeleted bool

	opened bool // once opened, with every folder open
	focus  bool // the tree takes the focus, once it shows
	// pick is the item to choose, showing it, once its row is there.
	pick *managerItem
	// beforeSearch are the folders open before the search opened those
	// holding what it found, to open again as it is cleared.
	beforeSearch []managerItem
	searching    bool

	prompt   *managerPrompt
	question *managerQuestion
	saveErr  func() string
	// notice says how the last import went, until the manager closes.
	notice func() string
	over   *ui.Signal[managerItem] // the row a drag is over
	place  listPlace
}

// newManagerState is the state of a tree of the saved hosts in the
// window win.
func newManagerState(win WindowKind) managerState {
	return managerState{
		win:      win,
		selected: ui.NewSet[managerItem](),
		cursor:   ui.NewSignal(managerItem{}),
		sort:     ui.NewSignal(ui.SortOrder{}),
		over:     ui.NewSignal(managerItem{}),
	}
}

// link has the tree of m list the hosts of a, once m is where it stays.
func (m *managerState) link(a *App) {
	m.tree = newItemTree(func() []treeLine[managerItem] {
		t := a.newManagerTree(m)
		return treeLines(t.roots(), m.tree.Open, t.children)
	})
}

// managerPrompt asks for a name, of a new folder or for a rename.
type managerPrompt struct {
	title    func() string
	name     string
	optional bool // an empty name will do, as a host's
	ok       func(name string)
}

// managerQuestion asks before deleting.
type managerQuestion struct {
	title, body, ok func() string
	yes             func()
}

// reveal chooses it in the tree, opening the folders it is in, once the
// tree shows.
func (m *managerState) reveal(it managerItem) { m.pick = &it }

// openManager opens the connection manager, or brings it to the front,
// and the connection editor for a new host when there is no host to list.
func (a *App) openManager() { a.showManager(true) }

// showManager opens the connection manager, or brings it to the front.
// With newHost, a manager with no host to list opens the editor for a new
// host too; without, it opens alone, as the empty start page wants it, so
// that its Import is not behind the editor.
func (a *App) showManager(newHost bool) {
	m := &a.manager
	a.managerFrom = a.mainWin // its connections open there
	if a.windowOpen(WindowManager) {
		a.plat.FocusWindow(WindowManager)
		return
	}
	if !m.opened {
		m.opened = true
		for _, f := range a.hosts.Folders {
			m.tree.Open.Add(managerItem{folder: f.ID})
		}
	}
	m.focus, m.prompt, m.question, m.notice = true, nil, nil, nil
	if m.query != "" { // it opens without the last search
		m.query = ""
		a.searchChanged(m)
	}
	a.openWindow(managerSpec, a.managerView)
	if newHost && len(a.hosts.Live()) == 0 {
		a.openEditor(nil, WindowManager)
	}
}

// folderOf is the folder h shows in: "" when its folder is missing.
func (a *App) folderOf(h *config.Host) string {
	if a.hosts.Folder(h.Folder) == nil {
		return ""
	}
	return h.Folder
}

// managerTree is what the tree shows, as the search, the filter and the
// sort have it: the items at its top and those in each folder.
type managerTree struct {
	a       *App
	m       *managerState
	hosts   map[string][]*config.Host // shown, by folder
	matches map[string]bool           // the folders holding a host found
	search  bool
}

// newManagerTree is what the tree of m shows.
func (a *App) newManagerTree(m *managerState) *managerTree {
	words := strings.Fields(strings.ToLower(m.query))
	t := &managerTree{a: a, m: m, hosts: map[string][]*config.Host{}, matches: map[string]bool{}, search: len(words) > 0}
	for _, h := range a.hosts.Hosts {
		if h.Deleted() && !m.showDeleted || t.search && !hostMatches(h, words) {
			continue
		}
		folder := a.folderOf(h)
		t.hosts[folder] = append(t.hosts[folder], h)
		if t.search {
			for _, f := range a.hosts.FolderPath(folder) {
				t.matches[f.ID] = true
			}
		}
	}
	for folder, hosts := range t.hosts {
		t.hosts[folder] = sortHosts(hosts, m.sort.Get())
	}
	return t
}

// roots are the items at the top: of the folder the filter shows, or of
// the top level.
func (t *managerTree) roots() []managerItem { return t.contents(t.m.filter) }

// children are the items in a folder; nil for a host.
func (t *managerTree) children(it managerItem) []managerItem {
	if it.isHost() {
		return nil
	}
	return t.contents(it.folder)
}

// contents are the folders in the folder, then its hosts. A folder is
// never nil, so that it shows as one when empty.
func (t *managerTree) contents(folder string) []managerItem {
	out := []managerItem{}
	folders := t.a.hosts.Subfolders(folder)
	if order := t.m.sort.Get(); order.Column == "name" {
		folders = slices.Clone(folders)
		slices.SortStableFunc(folders, func(x, y *config.Folder) int {
			return sortDir(strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), order)
		})
	}
	for _, f := range folders {
		if !t.search || t.matches[f.ID] {
			out = append(out, managerItem{folder: f.ID})
		}
	}
	for _, h := range t.hosts[folder] {
		out = append(out, managerItem{host: h.ID})
	}
	return out
}

func sortDir(n int, s ui.SortOrder) int {
	if s.Descending {
		return -n
	}
	return n
}

// sortHosts sorts hosts by the column of s, keeping the user's order
// where they are the same, and for no column.
func sortHosts(hosts []*config.Host, s ui.SortOrder) []*config.Host {
	text := func(h *config.Host) string {
		switch s.Column {
		case "name":
			return h.Title()
		case "host":
			return h.Addr
		case "user":
			return h.User
		case "notes":
			return h.Notes
		}
		return ""
	}
	if s.Column == "" {
		return hosts
	}
	slices.SortStableFunc(hosts, func(x, y *config.Host) int {
		if s.Column == "port" {
			return sortDir(cmp.Compare(x.PortOr22(), y.PortOr22()), s)
		}
		return sortDir(strings.Compare(strings.ToLower(text(x)), strings.ToLower(text(y))), s)
	})
	return hosts
}

func managerColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.HostColName(), Width: 230, MinWidth: 140, Sortable: true},
		{ID: "host", Title: locales.HostColHost(), Width: 160, MinWidth: 80, Sortable: true},
		{ID: "port", Title: locales.HostColPort(), Width: 64, MinWidth: 48, Align: style.End, Sortable: true},
		{ID: "user", Title: locales.HostColUser(), Width: 110, MinWidth: 60, Sortable: true},
		{ID: "notes", Title: locales.HostColNotes(), MinWidth: 80, Sortable: true},
	}
}

// folderLabel is the folder's path, as the filter and the menus show it.
func (a *App) folderLabel(id string) string {
	var names []string
	for _, f := range a.hosts.FolderPath(id) {
		names = append(names, f.Name)
	}
	return strings.Join(names, " / ")
}

// allFolders are the folders, each after the one it is in.
func (a *App) allFolders() []*config.Folder {
	var out []*config.Folder
	var walk func(parent string)
	walk = func(parent string) {
		for _, f := range a.hosts.Subfolders(parent) {
			out = append(out, f)
			walk(f.ID)
		}
	}
	walk("")
	return out
}

// managerView is the manager's window: the toolbar, the tree, and the
// setting under it.
func (a *App) managerView() {
	m := &a.manager
	a.follow(func() {
		if m.filter != "" && a.hosts.Folder(m.filter) == nil {
			m.filter = ""
			a.changed()
		}
	})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.managerToolbar()
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 10)).Children(func() {
			a.managerTable()
		})
		ui.Row().Style(style.Gap(12), style.Padding(8, 12), style.Align(style.Center)).Children(func() {
			ui.Checkbox(a.bind(func() bool { return !a.settings.KeepManagerOpen }, func(on bool) {
				a.changeSettings(func() { a.settings.KeepManagerOpen = !on })
			}), locales.CloseAfterConnect())
			ui.Spacer()
			ui.DynamicOnFunc(a.live(func() func() string { return m.saveErr }), func(err func() string) {
				if err != nil {
					ui.Text(err).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true), style.MinWidth(0))
					return
				}
				ui.Show(a.live(func() bool { return m.notice != nil }), func() {
					ui.Text(a.live(func() string {
						if m.notice == nil {
							return ""
						}
						return m.notice()
					})).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0))
				})
			}, nil)
		})
	})
	a.managerPromptView(m)
	a.managerQuestionView(m)
}

func (a *App) managerToolbar() {
	m := &a.manager
	row := ui.Row().Style(style.Gap(10), style.Padding(8, 10), style.Align(style.Center))
	// What the row has room for, once it is laid out.
	filterW := func() float32 { w, _ := managerSideWidths(row.Size().Get().Width); return w }
	searchW := func() float32 { _, w := managerSideWidths(row.Size().Get().Width); return w }
	row.Children(func() {
		ui.Toolbar(func() {
			// A tool shows its icon, and short when it is not "".
			toolText := func(icon, label, short string, do func()) {
				ui.Button("").Label(label).Tooltip(label).OnClick(a.on(do)).Children(func() {
					ui.Icon(icons.Get(icon)).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
					if short != "" {
						ui.Text(short).Style(style.SingleLine(true))
					}
				})
			}
			newConn, newFolder := locales.NewConnection(), locales.NewFolder()
			toolText("plus", newConn, newConn, func() { a.newConnectionIn(m, a.treeTarget(m)) })
			toolText("folder-plus", newFolder, newFolder, func() { a.newFolderIn(m, a.treeTarget(m)) })
			toolText("chevrons-down-up", locales.CollapseAll(), "", func() { m.tree.Open.Clear() })
			toolText("chevrons-up-down", locales.ExpandAll(), "", func() {
				for _, f := range a.hosts.Folders {
					m.tree.Open.Add(managerItem{folder: f.ID})
				}
			})
			// Short, as the toolbar has little room at the manager's size.
			toolText("import", locales.ImportTitle(), locales.Import(), a.openImport)
			toolText("key-round", locales.KeyManagerTitle(), locales.KeyManagerShort(), a.openKeyManager)
			toolText("route", locales.ProxyManagerTitle(), locales.ProxyManagerShort(), func() { a.openProxies(WindowManager) })
		}).Label(locales.ManagerTitle()).Style(style.Grow(1), style.MinWidth(0))
		ui.Checkbox(a.bound(&m.showDeleted), locales.ShowDeleted())
		ui.Select(a.bind(func() string {
			labels, ids := a.filterLabels()
			return labels[max(slices.Index(ids, m.filter), 0)]
		}, func(label string) {
			labels, ids := a.filterLabels()
			m.filter = ids[max(slices.Index(labels, label), 0)]
		}), a.live(func() []string { labels, _ := a.filterLabels(); return labels })).
			Label(locales.FolderFilter()).Style(style.Width(filterW))
		ui.SearchField(a.bind(func() string { return m.query }, func(q string) {
			m.query = q
			a.searchChanged(m)
		})).Placeholder(locales.SearchHosts()).OnSubmit(a.on(func() { a.connectFound(m) })).
			OnTextKey(a.toTree(m)).
			Label(locales.SearchHosts()).Style(style.Width(searchW))
	})
}

// toTree is the keys of the search field over the tree of m: Down goes to
// the tree.
func (a *App) toTree(m *managerState) func(ui.TextKey) bool {
	return func(k ui.TextKey) bool {
		if k.Mods != 0 || k.Key != ui.KeyDown {
			return false
		}
		m.focus = true
		a.changed()
		return true
	}
}

// filterLabels are the choices of the folder filter, every folder first,
// told apart where two have the same path, and their IDs.
func (a *App) filterLabels() (labels, ids []string) {
	labels, ids = []string{locales.FilterAll()}, []string{""}
	for _, f := range a.allFolders() {
		label := a.folderLabel(f.ID)
		for n := 2; slices.Contains(labels, label); n++ {
			label = a.folderLabel(f.ID) + " (" + strconv.Itoa(n) + ")"
		}
		labels, ids = append(labels, label), append(ids, f.ID)
	}
	return labels, ids
}

// searchChanged opens the folders of m holding what its search finds,
// and those open before it once it is cleared.
func (a *App) searchChanged(m *managerState) {
	t := a.newManagerTree(m)
	if !t.search {
		if m.searching {
			m.tree.Open.Replace(m.beforeSearch...)
		}
		m.searching, m.beforeSearch = false, nil
		return
	}
	if !m.searching {
		m.searching, m.beforeSearch = true, slices.Clone(m.tree.Open.PeekKeys())
	}
	for id := range t.matches {
		m.tree.Open.Add(managerItem{folder: id})
	}
	for _, l := range m.tree.lines() {
		if l.it.isHost() {
			m.reveal(l.it)
			break
		}
	}
}

// connectFound connects the visible selection, as Enter in the search
// does. The keyboard cursor may be on a row that is no longer selected.
func (a *App) connectFound(m *managerState) {
	items := m.selectedItems()
	if len(items) > 1 {
		a.connectSelected(m)
	} else if len(items) == 1 && items[0].isHost() {
		a.connectFrom(m, a.hosts.Host(items[0].host))
	}
}

// chosen is the item of the row the keys move from, while it shows.
func (m *managerState) chosen() (managerItem, bool) {
	it := m.cursor.Get()
	if it == (managerItem{}) || m.tree.rowOf(it) < 0 {
		return managerItem{}, false
	}
	return it, true
}

// selectedItems are the selected rows still visible, in tree order.
// Selection keeps keys of collapsed or removed rows, so its Len cannot
// decide which actions are available for the current tree.
func (m *managerState) selectedItems() []managerItem {
	var items []managerItem
	for _, l := range m.tree.lines() {
		if m.selected.Has(l.it) {
			items = append(items, l.it)
		}
	}
	return items
}

// treeTarget is the folder new hosts and folders go in: the folder
// chosen in m, the one of the host chosen, else the folder shown.
func (a *App) treeTarget(m *managerState) string {
	if it, ok := m.chosen(); ok {
		if !it.isHost() {
			return it.folder
		}
		if h := a.hosts.Host(it.host); h != nil {
			return a.folderOf(h)
		}
	}
	return m.filter
}

// revealPick opens the folders holding the item m.pick reveals, and
// chooses it. It returns its row, -1 for none.
func (a *App) revealPick(m *managerState) int {
	it := *m.pick
	m.pick = nil
	folder := it.folder
	if h := a.hosts.Host(it.host); it.isHost() && h != nil {
		folder = a.folderOf(h)
	} else if f := a.hosts.Folder(it.folder); f != nil {
		folder = f.Parent
	}
	path := a.hosts.FolderPath(folder)
	for _, f := range path {
		m.tree.Open.Add(managerItem{folder: f.ID})
	}
	if m.filter != "" && !slices.ContainsFunc(path, func(f *config.Folder) bool { return f.ID == m.filter }) {
		m.filter = ""
	}
	row := m.tree.rowOf(it)
	if row >= 0 {
		m.cursor.Set(it)
		m.selected.Replace(it)
	}
	return row
}

// dragRows is what dragging the rows of the tree drags.
func (m *managerState) dragRows(rows []int) any {
	lines := m.tree.lines()
	var items managerDrag
	for _, r := range rows {
		items = append(items, lines[r].it)
	}
	return items
}

// treeList has list, the rows of the tree of m, choose, drag and follow
// what m asks: the item to reveal, and the focus.
func (a *App) treeList[T any](m *managerState, list *ui.ListElement[T, managerItem]) {
	list.Select(m.cursor).SelectMany(m.selected).DragRows(m.dragRows)
	a.follow(func() {
		if m.pick != nil {
			if row := a.revealPick(m); row >= 0 {
				list.ScrollTo(row, 0)
			}
			a.changed()
		}
		if m.focus {
			m.focus = false
			list.Focus()
		}
	})
	list.OnKey(func(k ui.KeyEvent) bool {
		// The keyboard cursor can move without selecting its row, or stay
		// on a row just deselected. Single-row editing must not act on it.
		it, ok := m.chosen()
		if !ok || !m.selected.Has(it) {
			return false
		}
		switch {
		case k.Mods == 0 && k.Key == ui.KeyDelete, k.Mods == ui.Cmd && k.Key == ui.KeyBackspace:
			a.deleteItem(m, it)
		case k.Mods == 0 && k.Key == ui.KeyF2:
			a.renameItem(m, it)
		default:
			return false
		}
		a.changed()
		return true
	})
}

// openChosen does what Enter and a double click do on the rows chosen in
// the tree of m: it connects the hosts, and opens or closes a folder.
func (a *App) openChosen(m *managerState) func() {
	c := ui.Current()
	return a.on(func() {
		// Modified double-clicks belong to selecting rows, even when the
		// underlying list reports them as a submission.
		if c.Modifiers() != 0 {
			return
		}
		items := m.selectedItems()
		if len(items) > 1 {
			a.connectSelected(m)
		} else if len(items) == 1 {
			if it := items[0]; it.isHost() {
				a.connectFrom(m, a.hosts.Host(it.host))
			} else {
				m.tree.Open.Toggle(it)
			}
		}
	})
}

// treeDrop makes e take the rows of a tree dropped on it into the folder
// into names, and be the item the drag is over meanwhile.
func (a *App) treeDrop(m *managerState, e ui.Element, it managerItem, into func() string) {
	e.OnDrop(func(items managerDrag, _ ui.Point) {
		m.over.Set(managerItem{})
		a.moveItems(m, items, into())
		a.changed()
	})
	e.OnDragOver(func(_ managerDrag, over bool) {
		if over {
			m.over.Set(it)
		} else if m.over.Peek() == it {
			m.over.Set(managerItem{})
		}
	})
}

// itemFolder is the folder a drop on it goes into: the folder itself, or
// the one the host is in.
func (a *App) itemFolder(it managerItem) string {
	if h := a.hosts.Host(it.host); it.isHost() && h != nil {
		return a.folderOf(h)
	}
	return it.folder
}

// managerTable is the tree in the columns of a table.
func (a *App) managerTable() {
	m := &a.manager
	table := ui.Table(a.live(m.tree.lines), func(l treeLine[managerItem]) managerItem { return l.it }, managerColumns(), func(l treeLine[managerItem], col int) {
		// The cell's padding included, for drops to land on the row.
		padY, padX := space(1.5), space(2.5)
		cell := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.AlignSelf(style.Stretch), style.Margin(-padY, -padX), style.Padding(padY, padX),
			style.Background(func() style.Color {
				if m.over.Get() == l.it {
					return style.Palette.Accent.Alpha(0.14)
				}
				return style.Transparent
			}))
		// A drop on a folder's row goes into the folder, on a host's into
		// its folder.
		a.treeDrop(m, cell, l.it, func() string { return a.itemFolder(l.it) })
		if col == 0 {
			cell.Style(style.Gap(4))
		}
		cell.Children(func() {
			if col == 0 {
				if l.depth > 0 {
					ui.Box().Style(style.Width(float32(l.depth)*managerIndent), style.NoShrink(true))
				}
				arrow := ui.Row().Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center))
				if l.branch {
					arrow.OnClick(func() { m.tree.Open.Toggle(l.it) })
					treeArrow(arrow, func() bool { return m.tree.Open.Has(l.it) })
				}
			}
			ui.DynamicOn(a.live(func() bool { return a.shownItem(l.it) }), func(shown bool) {
				if shown {
					a.managerCell(m, l.it, col)
				}
			})
		})
	}).RowHeight(0).Sort(m.sort).RowLabel(func(l treeLine[managerItem]) string { return a.managerTitle(l.it) }).
		OnActivate(func(treeLine[managerItem]) { a.openChosen(m)() }).
		CellMenu(func(menu *ui.Menu, l treeLine[managerItem], _ int) { a.managerItemMenu(m, menu, l.it) }).
		Style(style.Grow(1), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(4))
	a.treeList(m, table.Rows)
	keepTable(&m.place, table)
	table.OnKey(func(k ui.KeyEvent) bool {
		return m.tree.treeKey(k, m.cursor.Peek(), func(it managerItem) {
			m.cursor.Set(it)
			m.selected.Replace(it)
		})
	})
	// Past the rows, a drop goes to the top of what the tree shows.
	a.treeDrop(m, table.Element, managerItem{}, func() string { return m.filter })
	a.treeEmpty(table.Element, m, 12, func() bool { return len(a.hosts.Hosts) == 0 && len(a.hosts.Folders) == 0 }, locales.ManagerEmpty)
	a.newItemsMenu(table.Element, m, func() string { return m.filter })
}

// managerIndent is how far each level of the manager's tree is indented.
const managerIndent = 16

// treeEmpty says over e, the tree of m, why it shows nothing: the search
// found nothing, or there is none, as empty tells and text says.
func (a *App) treeEmpty(e ui.Element, m *managerState, pad float32, empty func() bool, text func() string) {
	e.Children(func() {
		ui.DynamicOn(a.live(func() int {
			switch {
			case strings.TrimSpace(m.query) != "" && m.tree.Rows() == 0:
				return 1
			case empty():
				return 2
			}
			return 0
		}), func(what int) {
			if what == 0 {
				return
			}
			say := text
			if what == 1 {
				say = locales.NoMatchingHosts
			}
			widgets.Muted(say).Style(style.Padding(pad))
		})
	})
}

// shownItem tells whether it is still a folder or a host.
func (a *App) shownItem(it managerItem) bool {
	if it.isHost() {
		return a.hosts.Host(it.host) != nil
	}
	return a.hosts.Folder(it.folder) != nil
}

// managerCell is what the column col shows of it.
func (a *App) managerCell(m *managerState, it managerItem, col int) {
	if !it.isHost() {
		if col == 0 {
			ui.Icon(icons.Get("folder")).Style(style.FontSize(15), style.TextColor(folderColor))
			ui.Text(a.live(func() string { return a.managerTitle(it) })).Style(style.SingleLine(true), style.MinWidth(0))
		}
		return
	}
	host := func() *config.Host {
		if h := a.hosts.Host(it.host); h != nil {
			return h
		}
		return &config.Host{}
	}
	deleted := a.live(func() bool { return host().Deleted() })
	// A deleted host is muted, and one chosen in the color of the choice.
	muted := func() style.Color {
		if m.selected.Has(it) {
			return style.Palette.AccentText.Alpha(0.75)
		}
		return style.Palette.TextMuted
	}
	text := func(s func(h *config.Host) string) {
		ui.DynamicOn(deleted, func(deleted bool) {
			t := ui.Text(a.live(func() string { return s(host()) })).Style(style.SingleLine(true), style.MinWidth(0))
			if deleted {
				t.Style(style.TextColor(muted)).Tooltip(locales.DeletedAt(host().DeletedAt.Local().Format("2006-01-02 15:04")))
			}
		})
	}
	switch col {
	case 0:
		ui.DynamicOn(deleted, func(deleted bool) {
			if deleted {
				ui.Icon(icons.Get("trash-2")).Style(style.FontSize(14), style.TextColor(muted), style.Opacity(0.75))
				return
			}
			ui.Icon(icons.Get("server")).Style(style.FontSize(14), style.Opacity(0.75))
		})
		text(func(h *config.Host) string { return h.Title() })
	case 1:
		text(func(h *config.Host) string { return h.Addr })
	case 2:
		ui.Spacer()
		text(func(h *config.Host) string { return strconv.Itoa(h.PortOr22()) })
	case 3:
		text(func(h *config.Host) string { return h.User })
	case 4:
		text(func(h *config.Host) string { notes, _, _ := strings.Cut(h.Notes, "\n"); return notes })
	}
}

// newItemsMenu is the context menu of the room past a tree's rows: a new
// host or folder in folder.
func (a *App) newItemsMenu(e ui.Element, m *managerState, folder func() string) {
	e.ContextMenu(func(menu *ui.Menu) {
		menu.Item(locales.NewConnection()).OnClick(a.on(func() { a.newConnectionIn(m, folder()) }))
		menu.Item(locales.NewFolder()).OnClick(a.on(func() { a.newFolderIn(m, folder()) }))
	})
}

// managerTitle is the name the row of it shows.
func (a *App) managerTitle(it managerItem) string {
	if h := a.hosts.Host(it.host); it.isHost() && h != nil {
		return h.Title()
	}
	if f := a.hosts.Folder(it.folder); f != nil {
		return f.Name
	}
	return ""
}

// managerItemMenu is the context menu of a row of the tree of m.
func (a *App) managerItemMenu(m *managerState, menu *ui.Menu, it managerItem) {
	c := ui.Current()
	if len(m.selectedItems()) > 1 && m.selected.Has(it) {
		menu.Item(locales.ConnectSelected()).Disabled(len(a.selectedHosts(m)) == 0).OnClick(a.on(func() { a.connectSelected(m) }))
		menu.Separator()
	}
	if !it.isHost() {
		f := a.hosts.Folder(it.folder)
		if f == nil {
			return
		}
		menu.Item(locales.ConnectAll()).Disabled(len(a.folderHosts(m, f.ID)) == 0).OnClick(a.on(func() { a.connectAll(m, f.ID) }))
		menu.Separator()
		menu.Item(locales.NewConnection()).OnClick(a.on(func() { a.newConnectionIn(m, f.ID) }))
		menu.Item(locales.NewSubfolder()).OnClick(a.on(func() { a.newFolderIn(m, f.ID) }))
		menu.Separator()
		menu.Item(locales.Rename()).Shortcut(0, ui.KeyF2).OnClick(a.on(func() { a.renameItem(m, it) }))
		a.moveMenu(m, menu, it)
		menu.Separator()
		menu.Item(locales.Delete()).Shortcut(0, ui.KeyDelete).OnClick(a.on(func() { a.deleteItem(m, it) }))
		return
	}
	h := a.hosts.Host(it.host)
	if h == nil {
		return
	}
	if h.Deleted() {
		menu.Item(locales.Restore()).OnClick(a.on(func() { a.restoreHost(m, h) }))
		menu.Item(locales.DeleteForever()).OnClick(a.on(func() { a.deleteItem(m, it) }))
		menu.Separator()
		menu.Item(locales.CopyHost()).OnClick(func() {
			c.WriteClipboard(h.Addr)
		})
		return
	}
	menu.Item(locales.Connect()).OnClick(a.on(func() { a.connectFrom(m, h) }))
	// The connections chosen, when the row is one of them, all in the
	// one new window.
	menu.Item(locales.OpenInNewWindow()).OnClick(a.on(func() {
		hosts := []*config.Host{h}
		if len(m.selectedItems()) > 1 && m.selected.Has(it) {
			hosts = a.selectedHosts(m)
		}
		a.openFromTree(m, hosts)
	}))
	menu.Item(locales.Edit()).OnClick(a.on(func() { a.editFrom(m, h) }))
	menu.Item(locales.Duplicate()).OnClick(a.on(func() { a.duplicateHost(m, h) }))
	menu.Item(locales.Rename()).Shortcut(0, ui.KeyF2).OnClick(a.on(func() { a.renameItem(m, it) }))
	a.moveMenu(m, menu, it)
	menu.Separator()
	menu.Item(locales.CopyHost()).OnClick(func() {
		c.WriteClipboard(h.Addr)
	})
	menu.Separator()
	menu.Item(locales.Delete()).Shortcut(0, ui.KeyDelete).OnClick(a.on(func() { a.deleteItem(m, it) }))
}

// moveMenu is the submenu moving it to another folder, in the tree of m.
func (a *App) moveMenu(m *managerState, menu *ui.Menu, it managerItem) {
	here := ""
	if h := a.hosts.Host(it.host); it.isHost() && h != nil {
		here = a.folderOf(h)
	} else if f := a.hosts.Folder(it.folder); f != nil {
		here = f.Parent
		if a.hosts.Folder(here) == nil {
			here = ""
		}
	}
	menu.Submenu(locales.MoveToFolder(), func(menu *ui.Menu) {
		menu.Item(locales.TopLevel()).ID("").Disabled(here == "").OnClick(a.on(func() { a.moveItems(m, managerDrag{it}, "") }))
		for _, f := range a.allFolders() {
			inside := !it.isHost() && slices.ContainsFunc(a.hosts.FolderPath(f.ID), func(g *config.Folder) bool { return g.ID == it.folder })
			menu.Item(a.folderLabel(f.ID)).ID(f.ID).Disabled(f.ID == here || inside).OnClick(a.on(func() { a.moveItems(m, managerDrag{it}, f.ID) }))
		}
	})
}

// saveFromManager saves the hosts the manager changed, saying so in the
// manager when it fails, and shows the change in every window.
func (a *App) saveFromManager() { a.saveFromTree(&a.manager) }

// saveFromTree saves the hosts the tree of m changed, saying so under it
// when it fails, and shows the change in every window: the manager and
// the Connections page read the same hosts.
func (a *App) saveFromTree(m *managerState) {
	m.saveErr = nil
	if err := a.saveHosts(a.hosts); err != nil {
		m.saveErr = func() string { return locales.ErrSaveFailed(err.Error()) }
	}
	a.redraw()
}

// connectFrom opens a session to h from the tree of m: from the manager
// as connectFromManager does; from the Connections page as the start
// page does, in the new tab selected, the page staying where it is.
func (a *App) connectFrom(m *managerState, h *config.Host) {
	if m.win == WindowManager {
		a.connectFromManager(h)
		return
	}
	if h == nil || h.Deleted() {
		return
	}
	a.openSession(h)
	a.redraw()
}

// editFrom opens the connection editor on h from the tree of m: modal to
// the manager, or a child of the main window from the Connections page.
// Saving shows the host in that tree.
func (a *App) editFrom(m *managerState, h *config.Host) {
	open := a.windowOpen(WindowEditor)
	a.openEditor(h, m.win)
	if !open && a.editor != nil {
		a.editor.tree = a.editorTree(m)
	}
}

// editorTree is m as the editor's tree: nil for the manager's, its
// default.
func (a *App) editorTree(m *managerState) *managerState {
	if m == &a.manager {
		return nil
	}
	return m
}

// connectFromManager opens a session to h in the main window the manager
// was opened from (connectTarget), in its new tab when one is selected,
// and brings that window forward, closing the manager unless the user
// keeps it open.
func (a *App) connectFromManager(h *config.Host) {
	if h == nil || h.Deleted() {
		return
	}
	if !a.settings.KeepManagerOpen {
		a.closeWindow(WindowManager)
	}
	w := a.connectTarget()
	a.in(w, func() { a.openSession(h) })
	a.plat.FocusWindow(w.kind)
	a.redraw()
}

// openFromTree opens sessions to hosts in a new main window, from the
// tree of m, as its rows' "Open in new window" asks: beside the window
// the tree is in, or the manager was opened from; the manager closes
// unless the user keeps it open.
func (a *App) openFromTree(m *managerState, hosts []*config.Host) {
	hosts = slices.DeleteFunc(slices.Clone(hosts), (*config.Host).Deleted)
	if len(hosts) == 0 {
		return
	}
	from := a.mainWin
	if m.win == WindowManager {
		from = a.connectTarget()
		if !a.settings.KeepManagerOpen {
			a.closeWindow(WindowManager)
		}
	}
	a.openInNewWindow(from, hosts)
	a.redraw()
}

// newConnectionIn opens the editor for a new host in folder, from the
// tree of m: modal to the manager, or a child of the main window.
func (a *App) newConnectionIn(m *managerState, folder string) {
	open := a.windowOpen(WindowEditor)
	a.openEditor(nil, m.win)
	if !open && a.editor != nil {
		a.editor.folder, a.editor.tree = folder, a.editorTree(m)
	}
}

// newFolderIn asks for the name of a folder to make in parent, in the
// window of the tree of m.
func (a *App) newFolderIn(m *managerState, parent string) {
	m.prompt = &managerPrompt{title: locales.NewFolder, name: locales.NewFolder(), ok: func(name string) {
		f := a.hosts.AddFolder(name, parent)
		m.reveal(managerItem{folder: f.ID})
		a.saveFromTree(m)
	}}
}

// renameItem asks for a new name of the folder or host, in the window of
// the tree of m.
func (a *App) renameItem(m *managerState, it managerItem) {
	if h := a.hosts.Host(it.host); it.isHost() && h != nil {
		m.prompt = &managerPrompt{title: locales.RenameConnection, name: h.Name, optional: true, ok: func(name string) {
			h.Name = name
			a.saveFromTree(m)
		}}
		return
	}
	if f := a.hosts.Folder(it.folder); f != nil {
		m.prompt = &managerPrompt{title: locales.RenameFolder, name: f.Name, ok: func(name string) {
			f.Name = name
			a.saveFromTree(m)
		}}
	}
}

// deleteItem deletes a folder, asking first, as its contents move to the
// folder it is in; moves a host to the deleted ones; and deletes a
// deleted host for good, asking first. It asks in the window of the
// tree of m. The Connections page asks before a host goes to the deleted
// ones too, as it does not list them to restore.
func (a *App) deleteItem(m *managerState, it managerItem) {
	if !it.isHost() {
		f := a.hosts.Folder(it.folder)
		if f == nil {
			return
		}
		body := locales.DeleteFolderBodyTop
		if path := a.hosts.FolderPath(f.ID); len(path) > 1 {
			parent := path[len(path)-2]
			body = func() string { return locales.DeleteFolderBody(parent.Name) }
		}
		title := func() string { return locales.DeleteFolderTitle(f.Name) }
		m.question = &managerQuestion{title: title, body: body, ok: locales.Delete, yes: func() {
			a.hosts.RemoveFolder(f.ID)
			a.saveFromTree(m)
		}}
		return
	}
	h := a.hosts.Host(it.host)
	if h == nil {
		return
	}
	// The hosts h is the jump host of cannot connect without it.
	users := a.jumpUsers(h)
	switch {
	case h.Deleted():
		title := func() string { return locales.DeleteForeverTitle(h.Title()) }
		body := func() string {
			if len(users) > 0 {
				return locales.DeleteForeverBody() + " " + locales.JumpHostInUseForever(a.hostTitles(users))
			}
			return locales.DeleteForeverBody()
		}
		m.question = &managerQuestion{title: title, body: body, ok: locales.DeleteForever, yes: func() {
			a.deleteHostForever(h)
		}}
	case len(users) > 0 || m.win != WindowManager:
		title := func() string { return locales.DeleteHostTitle(h.Title()) }
		body := func() string {
			var parts []string
			if m.win != WindowManager {
				parts = append(parts, locales.DeleteHostBody())
			}
			if len(users) > 0 {
				parts = append(parts, locales.JumpHostInUse(a.hostTitles(users)))
			}
			return strings.Join(parts, " ")
		}
		m.question = &managerQuestion{title: title, body: body, ok: locales.Delete, yes: func() {
			a.hosts.SoftDelete(h.ID, time.Now())
			a.saveFromTree(m)
		}}
	default:
		a.hosts.SoftDelete(h.ID, time.Now())
		a.saveFromTree(m)
	}
}

// jumpUsers are the hosts, not deleted, whose jump host is h, as the
// Proxy page of the editor sets it.
func (a *App) jumpUsers(h *config.Host) []*config.Host {
	var out []*config.Host
	for _, x := range a.hosts.Live() {
		if p := config.ProxyOf(x); x != h && p != nil && p.Kind == config.ProxyJump && p.JumpHost == h.ID {
			out = append(out, x)
		}
	}
	return out
}

// hostTitles names hosts in a list, in the language shown.
func (a *App) hostTitles(hosts []*config.Host) string {
	var names []string
	for _, h := range hosts {
		names = append(names, "“"+h.Title()+"”")
	}
	return strings.Join(names, locales.ListSeparator())
}

// restoreHost brings a deleted host back, and chooses it in the tree of
// m.
func (a *App) restoreHost(m *managerState, h *config.Host) {
	a.hosts.Restore(h.ID)
	m.reveal(managerItem{host: h.ID})
	a.saveFromTree(m)
}

// deleteHostForever deletes h for good, with what the app keeps for it:
// every deletion for good goes through here, so that what is kept
// elsewhere for the host, as its password in the system's keychain, goes
// with it. Sessions open to h keep it until they close.
func (a *App) deleteHostForever(h *config.Host) {
	a.hosts.Remove(h.ID)
	delete(a.passwords, h.ID)
	delete(a.passwords, proxySecretKey(h.ID))
	a.deleteHostSecrets(h.ID)
	a.deleteHostHistory(h.ID)
	a.saveFromManager()
}

// duplicateHost adds a copy of h after it, with its proxy or jump host,
// its tunnels and the passwords remembered for it, and chooses it in the
// tree of m.
func (a *App) duplicateHost(m *managerState, h *config.Host) {
	dup := h.Clone()
	dup.ID = config.NewHostID()
	for a.hosts.Host(dup.ID) != nil {
		dup.ID += "-"
	}
	dup.Name = locales.CopyOfName(h.Title())
	dup.LastConnectedAt, dup.DeletedAt, dup.CreatedAt = time.Time{}, time.Time{}, time.Now()
	i := slices.Index(a.hosts.Hosts, h)
	a.hosts.Hosts = slices.Insert(a.hosts.Hosts, i+1, dup)
	a.copyHostSecrets(h, dup)
	for from, to := range map[string]string{h.ID: dup.ID, proxySecretKey(h.ID): proxySecretKey(dup.ID)} {
		if pw, ok := a.passwords[from]; ok {
			a.passwords[to] = pw
		}
	}
	m.reveal(managerItem{host: dup.ID})
	a.saveFromTree(m)
}

// moveItems moves hosts and folders into folder, "" for the top level,
// showing them in the tree of m. A folder does not go into itself, or
// into a folder inside it. Selected descendants travel with a selected
// parent rather than being moved out of it separately.
func (a *App) moveItems(m *managerState, items managerDrag, folder string) {
	if folder != "" && a.hosts.Folder(folder) == nil {
		return
	}
	items = a.topLevelItems(items)
	path := a.hosts.FolderPath(folder)
	moved := false
	for _, it := range items {
		if h := a.hosts.Host(it.host); it.isHost() {
			if h != nil && a.folderOf(h) != folder {
				h.Folder, moved = folder, true
			}
			continue
		}
		f := a.hosts.Folder(it.folder)
		if f == nil || f.Parent == folder || slices.Contains(path, f) {
			continue
		}
		f.Parent, moved = folder, true
	}
	if !moved {
		return
	}
	if folder != "" {
		m.tree.Open.Add(managerItem{folder: folder})
	}
	if len(items) > 0 {
		m.reveal(items[0])
	}
	a.saveFromTree(m)
}

// topLevelItems removes descendants of selected folders before any move
// changes their paths, retaining the order of the independent items.
func (a *App) topLevelItems(items managerDrag) managerDrag {
	folders := map[string]bool{}
	for _, it := range items {
		if !it.isHost() && a.hosts.Folder(it.folder) != nil {
			folders[it.folder] = true
		}
	}
	var out managerDrag
	for _, it := range items {
		parent := ""
		if h := a.hosts.Host(it.host); it.isHost() && h != nil {
			parent = a.folderOf(h)
		} else if f := a.hosts.Folder(it.folder); f != nil {
			parent = f.Parent
		}
		inside := false
		for _, f := range a.hosts.FolderPath(parent) {
			if folders[f.ID] {
				inside = true
				break
			}
		}
		if !inside {
			out = append(out, it)
		}
	}
	return out
}

// managerPromptView asks for a name in the window of the tree of m.
func (a *App) managerPromptView(m *managerState) {
	a.dialog(func() *managerPrompt { return m.prompt }, func(*managerPrompt) { m.prompt = nil }, func(p *managerPrompt, _ ui.Element) {
		ui.Column().Style(style.Width(360), style.Gap(12)).Children(func() {
			ui.Text(p.title).Style(style.FontSize(15), style.FontWeight(style.Bold))
			unnamed := a.live(func() bool { return strings.TrimSpace(p.name) == "" && !p.optional })
			submit := a.on(func() {
				if !unnamed() {
					m.prompt = nil
					p.ok(strings.TrimSpace(p.name))
				}
			})
			ui.TextInput(a.bound(&p.name)).OnSubmit(submit).Label(locales.FolderName()).AutoFocus()
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				ui.Button(locales.Cancel()).OnClick(a.on(func() { m.prompt = nil }))
				ui.PrimaryButton(locales.Ok()).Disabled(unnamed).OnClick(submit)
			})
		})
	})
}

// managerQuestionView asks before deleting, in the window of the tree of
// m.
func (a *App) managerQuestionView(m *managerState) {
	a.dialog(func() *managerQuestion { return m.question }, func(*managerQuestion) { m.question = nil }, func(q *managerQuestion, _ ui.Element) {
		ui.Column().Style(style.Width(400), style.Gap(12)).Children(func() {
			ui.Text(q.title).Style(style.FontSize(15), style.FontWeight(style.Bold))
			ui.Text(q.body)
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				ui.Button(locales.Cancel()).OnClick(a.on(func() { m.question = nil }))
				ui.PrimaryButton(q.ok()).OnClick(a.on(func() {
					m.question = nil
					q.yes()
				}))
			})
		})
	})
}
