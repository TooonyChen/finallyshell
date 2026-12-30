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

// TODO(mygo 1.0): ui.OutlineState is gone: ui.Tree and ui.OutlineTable take the items, a key and their children; what is open is .Expanded(set), a *ui.Set of keys
// TODO(mygo 1.0): ui.Selection is gone: a multiple selection is a *ui.Set[K] (ui.NewSet[K]()) given to the collection's .SelectMany, one row a *ui.Signal[K] given to .Select
// managerState is what a tree of the saved hosts keeps while the app
// runs: the manager's, or the main window's Connections page
// (conntree.go), which has neither the filter, the sort nor the deleted
// hosts.
type managerState struct {
	// win is the window the tree is in: WindowManager, or WindowMain for
	// the Connections page. The editor it opens is a child of it.
	win WindowKind

	tree        ui.OutlineState[managerItem]
	selected    ui.Selection[managerItem]
	row         int // the row chosen, -1 for none
	sort        ui.SortOrder
	query       string
	filter      string // the folder shown, "" for all
	showDeleted bool

	opened bool // once opened, with every folder open
	focus  bool // the tree takes the focus in the next frame
	// pick is the item to choose in the next frame, showing it.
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
	over   managerItem // the row a drag was over in the last frame
	// sideW are the folder filter's and the search field's widths last
	// laid out (manager_toolbar.go).
	sideW [2]float32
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

// reveal chooses it in the manager the next time it draws, opening the
// folders it is in.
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
		t.hosts[folder] = sortHosts(hosts, m.sort)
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
	if t.m.sort.Column == "name" {
		folders = slices.Clone(folders)
		slices.SortStableFunc(folders, func(x, y *config.Folder) int {
			return sortDir(strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), t.m.sort)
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

// rowOf is the row showing it, as the folders open now; -1 for none.
func (t *managerTree) rowOf(it managerItem) int {
	row := 0
	var walk func(items []managerItem) bool
	walk = func(items []managerItem) bool {
		for _, x := range items {
			if x == it {
				return true
			}
			row++
			if !x.isHost() && t.m.tree.Open.Has(x) && walk(t.children(x)) {
				return true
			}
		}
		return false
	}
	if walk(t.roots()) {
		return row
	}
	return -1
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
	if m.filter != "" && a.hosts.Folder(m.filter) == nil {
		m.filter = ""
	}
	var later []func() // what changes the tree, once it is built
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.managerToolbar()
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 10)).Children(func() {
			a.managerTable(&later)
		})
		ui.Row().Style(style.Gap(12), style.Padding(8, 12), style.Align(style.Center)).Children(func() {
			closeAfter := !a.settings.KeepManagerOpen
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep closeAfter in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Checkbox(&closeAfter, locales.CloseAfterConnect()).Changed() {
				a.changeSettings(func() { a.settings.KeepManagerOpen = !closeAfter })
			}
			ui.Spacer()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if m.saveErr != nil {
				ui.Text(m.saveErr()).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true), style.MinWidth(0))
			} else if m.notice != nil {
				ui.Text(m.notice()).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0))
			}
		})
	})
	for _, fn := range later {
		fn()
	}
	a.managerPromptView(m)
	a.managerQuestionView(m)
}

func (a *App) managerToolbar() {
	c := ui.Current()
	m := &a.manager
	row := ui.Row().Style(style.Gap(10), style.Padding(8, 10), style.Align(style.Center))
	filterW, searchW := managerSideWidths(row.Bounds().W)
	if filterW != m.sideW[0] || searchW != m.sideW[1] {
		m.sideW = [2]float32{filterW, searchW}
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate() // laid out again with them
	}
	row.Children(func() {
		ui.Toolbar(func() {
			// A tool shows its icon, and short when it is not "".
			toolText := func(icon, label, short string) ui.Element {
				b := ui.Button("").Label(label).Tooltip(label)
				return b.Children(func() {
					ui.Icon(icons.Get(icon)).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
					if short != "" {
						ui.Text(short).Style(style.SingleLine(true))
					}
				})
			}
			tool := func(icon, label string, text bool) ui.Element {
				if text {
					return toolText(icon, label, label)
				}
				return toolText(icon, label, "")
			}
			if tool("plus", locales.NewConnection(), true).Clicked() {
				a.newConnectionIn(m, a.treeTarget(m))
			}
			if tool("folder-plus", locales.NewFolder(), true).Clicked() {
				a.newFolderIn(m, a.treeTarget(m))
			}
			if tool("chevrons-down-up", locales.CollapseAll(), false).Clicked() {
				m.tree.Open.Clear()
			}
			if tool("chevrons-up-down", locales.ExpandAll(), false).Clicked() {
				for _, f := range a.hosts.Folders {
					m.tree.Open.Add(managerItem{folder: f.ID})
				}
			}
			// Short, as the toolbar has little room at the manager's size.
			if toolText("import", locales.ImportTitle(), locales.Import()).Clicked() {
				a.openImport()
			}
			if toolText("key-round", locales.KeyManagerTitle(), locales.KeyManagerShort()).Clicked() {
				a.openKeyManager()
			}
		}).Label(locales.ManagerTitle()).Style(style.Grow(1), style.MinWidth(0))
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep m.showDeleted in a *ui.Signal and pass it
		ui.Checkbox(&m.showDeleted, locales.ShowDeleted())
		labels, ids := []string{locales.FilterAll()}, []string{""}
		chosen := labels[0]
		for _, f := range a.allFolders() {
			label := a.folderLabel(f.ID)
			for n := 2; slices.Contains(labels, label); n++ {
				label = a.folderLabel(f.ID) + " (" + strconv.Itoa(n) + ")"
			}
			labels, ids = append(labels, label), append(ids, f.ID)
			if f.ID == m.filter {
				chosen = label
			}
		}
		// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
		// TODO(mygo 1.0): .Width(filterW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Select(&chosen, labels).Label(locales.FolderFilter()).Style(style.Width(filterW)).Changed() {
			m.filter = ids[max(slices.Index(labels, chosen), 0)]
		}
		// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep m.query in a *ui.Signal and pass it
		// TODO(mygo 1.0): .Width(searchW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		search := ui.SearchField(&m.query).Placeholder(locales.SearchHosts()).Label(locales.SearchHosts()).Style(style.Width(searchW))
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
	})
}

// searchChanged opens the folders of m holding what its search finds,
// and those open before it once it is cleared.
func (a *App) searchChanged(m *managerState) {
	t := a.newManagerTree(m)
	if !t.search {
		if m.searching {
			m.tree.Open.Clear()
			for _, it := range m.beforeSearch {
				m.tree.Open.Add(it)
			}
		}
		m.searching, m.beforeSearch = false, nil
		return
	}
	if !m.searching {
		m.searching, m.beforeSearch = true, slices.Collect(m.tree.Open.All())
	}
	for id := range t.matches {
		m.tree.Open.Add(managerItem{folder: id})
	}
	for _, it := range flatItems(t) {
		if it.isHost() {
			m.reveal(it)
			break
		}
	}
}

// flatItems are the items of the rows the tree shows.
func flatItems(t *managerTree) []managerItem {
	var out []managerItem
	var walk func(items []managerItem)
	walk = func(items []managerItem) {
		for _, x := range items {
			out = append(out, x)
			if !x.isHost() && t.m.tree.Open.Has(x) {
				walk(t.children(x))
			}
		}
	}
	walk(t.roots())
	return out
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

// chosen is the item of the row chosen.
func (m *managerState) chosen() (managerItem, bool) {
	if m.row < 0 || m.row >= m.tree.Rows() {
		return managerItem{}, false
	}
	return m.tree.Item(m.row), true
}

// isChosen tells whether it is the item of the row chosen.
func (m *managerState) isChosen(it managerItem) bool {
	return m.selected.Has(it)
}

// selectedItems are the selected rows still visible, in tree order.
// Selection keeps keys of collapsed or removed rows, so its Len cannot
// decide which actions are available for the current tree.
func (m *managerState) selectedItems() []managerItem {
	var items []managerItem
	for row := range m.tree.Rows() {
		if it := m.tree.Item(row); m.selected.Has(it) {
			items = append(items, it)
		}
	}
	return items
}

// rowOfItem is the row showing it in the last frame, -1 for none.
func (m *managerState) rowOfItem(it managerItem) int {
	for i := range m.tree.Rows() {
		if m.tree.Item(i) == it {
			return i
		}
	}
	return -1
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

// treeFrame readies the tree of m for a frame, before it is built: it
// opens the folders holding the item m.pick reveals, and sets the list's
// choice, labels and dragging. It returns the row to choose, and scroll
// to, once the tree is built (finishTree), -1 for none.
func (a *App) treeFrame(m *managerState, t *managerTree) (choose int) {
	c := ui.Current()
	choose = -1
	if m.pick != nil {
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
		if row := t.rowOf(it); row >= 0 {
			// The list keeps the item it had chosen, where it goes, unless
			// the app chooses another row: none for this frame, then the
			// row, so that its choice is the app's however the rows moved.
			m.row, choose = -1, row
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
	}
	m.tree.List.Selected = &m.row
	m.tree.List.Selection = &m.selected
	m.tree.List.Label = func(row int) string { return a.managerTitle(m.tree.Item(row)) }
	m.tree.List.DragRows = func(rows []int) any {
		var items managerDrag
		for _, r := range rows {
			items = append(items, m.tree.Item(r))
		}
		return items
	}
	return choose
}

// treeDropZone makes the elements it is given take the rows of a tree
// dropped on them into folder, once the tree of m is built; over is set
// to the item of the element a drag is over.
func (a *App) treeDropZone(m *managerState, later *[]func(), over *managerItem) func(e ui.Element, it managerItem, folder string) {
	return func(e ui.Element, it managerItem, folder string) {
		// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
		if items, ok := ui.Drop[managerDrag](e); ok {
			*later = append(*later, func() { a.moveItems(m, items, folder) })
		}
		// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
		if _, ok := ui.DragOver[managerDrag](e); ok {
			*over = it
		}
	}
}

// finishTree ends the frame of the tree of m, once tree is built: it
// chooses the row treeFrame returned, gives the tree the focus m asked
// for, and does what Enter, a double click, Delete and F2 do on the row
// chosen.
func (a *App) finishTree(m *managerState, tree ui.Element, choose int, later *[]func()) {
	c := ui.Current()
	if choose >= 0 {
		m.row = choose
		m.selected.Clear()
		m.selected.Add(m.tree.Item(choose))
		m.tree.List.ScrollIntoView(choose)
	}
	if m.focus && m.tree.List.Focus() {
		m.focus = false
	}
	// Modified double-clicks belong to selecting rows, even when the
	// underlying list reports them as a submission.
	// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
	if tree.Submitted() && c.Modifiers() == 0 {
		items := m.selectedItems()
		if len(items) > 1 {
			*later = append(*later, func() { a.connectSelected(m) })
		} else if len(items) == 1 {
			it := items[0]
			if it.isHost() {
				h := a.hosts.Host(it.host)
				*later = append(*later, func() { a.connectFrom(m, h) })
			} else if m.tree.Open.Has(it) {
				m.tree.Open.Remove(it)
			} else {
				m.tree.Open.Add(it)
			}
		}
		return
	}
	// The keyboard cursor can move without selecting its row, or stay
	// on a row just deselected. Single-row editing must not act on it.
	it, ok := m.chosen()
	if !ok || !m.selected.Has(it) {
		return
	}
	switch {
	case m.tree.List.Shortcut(0, ui.KeyDelete), m.tree.List.Shortcut(ui.Cmd, ui.KeyBackspace):
		*later = append(*later, func() { a.deleteItem(m, it) })
	case m.tree.List.Shortcut(0, ui.KeyF2):
		*later = append(*later, func() { a.renameItem(m, it) })
	}
}

func (a *App) managerTable(later *[]func()) {
	m := &a.manager
	t := a.newManagerTree(m)
	choose := a.treeFrame(m, t)
	over := managerItem{}
	m.tree.List.Sort = &m.sort
	m.tree.List.CellMenu = func(menu *ui.Menu, row, _ int) {
		if row < 0 || row >= m.tree.Rows() {
			return
		}
		*later = append(*later, func() { m.row = row })
		a.managerItemMenu(m, menu, m.tree.Item(row), later)
	}
	// A drop on a folder's row goes into the folder, on a host's into its
	// folder, and past the rows to the top of what the tree shows.
	dropZone := a.treeDropZone(m, later, &over)
	// TODO(mygo 1.0): ui.OutlineTable takes the items, a key and their children in 1.0, not an *OutlineState: ui.OutlineTable(items, key, children, columns, func(it T, col int) { … }); what is open is .Expanded(set)
	table := ui.OutlineTable(&m.tree, managerColumns(), t.roots(), t.children, func(it managerItem, col int) {
		chosen := m.isChosen(it)
		// The cell's padding included, for drops to land on the row.
		padY, padX := space(1.5), space(2.5)
		cell := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.AlignSelf(style.Stretch), style.Margin(-padY, -padX, -padY, 0), style.Padding(padY, padX, padY, 0))
		if col > 0 {
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
			cell.Margin(-padY, -padX).Padding(padY, padX)
		}
		if it == m.over && it != (managerItem{}) {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			cell.Background(style.Palette.Accent.Alpha(0.14))
		}
		if !it.isHost() {
			f := a.hosts.Folder(it.folder)
			if f == nil {
				return
			}
			dropZone(cell, it, f.ID)
			cell.Children(func() {
				if col == 0 {
					ui.Icon(icons.Get("folder")).Style(style.FontSize(15), style.TextColor(folderColor))
					ui.Text(f.Name).Style(style.SingleLine(true), style.MinWidth(0))
				}
			})
			return
		}
		h := a.hosts.Host(it.host)
		if h == nil {
			return
		}
		dropZone(cell, it, a.folderOf(h))
		color := style.Palette.Text
		if h.Deleted() {
			color = style.Palette.TextMuted
			if chosen {
				color = style.Palette.AccentText.Alpha(0.75)
			}
		} else if chosen {
			color = style.Palette.AccentText
		}
		cell.Children(func() {
			text := func(s string) {
				ui.Text(s).Style(style.SingleLine(true), style.TextColor(color), style.MinWidth(0))
			}
			switch col {
			case 0:
				icon := "server"
				if h.Deleted() {
					icon = "trash-2"
				}
				// TODO(mygo 1.0): .TextColor(color.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(icons.Get(icon)).Style(style.FontSize(14), style.TextColor(color.Alpha(0.75)))
				text(h.Title())
			case 1:
				text(h.Addr)
			case 2:
				ui.Spacer()
				text(strconv.Itoa(h.PortOr22()))
			case 3:
				text(h.User)
			case 4:
				notes, _, _ := strings.Cut(h.Notes, "\n")
				text(notes)
			}
		})
		if h.Deleted() {
			cell.Tooltip(locales.DeletedAt(h.DeletedAt.Local().Format("2006-01-02 15:04")))
		}
	}).Style(style.Grow(1), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(4))
	dropZone(table, managerItem{}, m.filter)
	m.over = over
	table.Children(func() {
		if t.search && len(t.roots()) == 0 {
			widgets.Muted(locales.NoMatchingHosts()).Style(style.Padding(12))
		} else if len(a.hosts.Hosts) == 0 && len(a.hosts.Folders) == 0 {
			widgets.Muted(locales.ManagerEmpty()).Style(style.Padding(12))
		}
	})
	a.newItemsMenu(table, m, m.filter, later)
	a.finishTree(m, table, choose, later)
}

// newItemsMenu is the context menu of the room past a tree's rows: a new
// host or folder in folder.
func (a *App) newItemsMenu(e ui.Element, m *managerState, folder string, later *[]func()) {
	e.ContextMenu(func(menu *ui.Menu) {
		// TODO(mygo 1.0): this handler changes *later, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		menu.Item(locales.NewConnection()).OnClick(func() {
			*later = append(*later, func() { a.newConnectionIn(m, folder) })
		})
		menu.Item(locales.NewFolder()).OnClick(func() {
			*later = append(*later, func() { a.newFolderIn(m, folder) })
		})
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
func (a *App) managerItemMenu(m *managerState, menu *ui.Menu, it managerItem, later *[]func()) {
	c := ui.Current()
	do := func(fn func()) { *later = append(*later, fn) }
	if len(m.selectedItems()) > 1 && m.selected.Has(it) {
		menu.Item(locales.ConnectSelected()).Disabled(len(a.selectedHosts(m)) == 0).OnClick(func() {
			do(func() { a.connectSelected(m) })
		})
		menu.Separator()
	}
	if !it.isHost() {
		f := a.hosts.Folder(it.folder)
		if f == nil {
			return
		}
		menu.Item(locales.ConnectAll()).Disabled(len(a.folderHosts(m, f.ID)) == 0).OnClick(func() {
			do(func() { a.connectAll(m, f.ID) })
		})
		menu.Separator()
		menu.Item(locales.NewConnection()).OnClick(func() {
			do(func() { a.newConnectionIn(m, f.ID) })
		})
		menu.Item(locales.NewSubfolder()).OnClick(func() {
			do(func() { a.newFolderIn(m, f.ID) })
		})
		menu.Separator()
		menu.Item(locales.Rename()).Shortcut(0, ui.KeyF2).OnClick(func() {
			do(func() { a.renameItem(m, it) })
		})
		a.moveMenu(m, menu, it, do)
		menu.Separator()
		menu.Item(locales.Delete()).Shortcut(0, ui.KeyDelete).OnClick(func() {
			do(func() { a.deleteItem(m, it) })
		})
		return
	}
	h := a.hosts.Host(it.host)
	if h == nil {
		return
	}
	if h.Deleted() {
		menu.Item(locales.Restore()).OnClick(func() {
			do(func() { a.restoreHost(m, h) })
		})
		menu.Item(locales.DeleteForever()).OnClick(func() {
			do(func() { a.deleteItem(m, it) })
		})
		menu.Separator()
		menu.Item(locales.CopyHost()).OnClick(func() {
			c.WriteClipboard(h.Addr)
		})
		return
	}
	menu.Item(locales.Connect()).OnClick(func() {
		do(func() { a.connectFrom(m, h) })
	})
	// The connections chosen, when the row is one of them, all in the
	// one new window.
	menu.Item(locales.OpenInNewWindow()).OnClick(func() {
		hosts := []*config.Host{h}
		if len(m.selectedItems()) > 1 && m.selected.Has(it) {
			hosts = a.selectedHosts(m)
		}
		do(func() { a.openFromTree(m, hosts) })
	})
	menu.Item(locales.Edit()).OnClick(func() {
		do(func() { a.editFrom(m, h) })
	})
	menu.Item(locales.Duplicate()).OnClick(func() {
		do(func() { a.duplicateHost(m, h) })
	})
	menu.Item(locales.Rename()).Shortcut(0, ui.KeyF2).OnClick(func() {
		do(func() { a.renameItem(m, it) })
	})
	a.moveMenu(m, menu, it, do)
	menu.Separator()
	menu.Item(locales.CopyHost()).OnClick(func() {
		c.WriteClipboard(h.Addr)
	})
	menu.Separator()
	menu.Item(locales.Delete()).Shortcut(0, ui.KeyDelete).OnClick(func() {
		do(func() { a.deleteItem(m, it) })
	})
}

// moveMenu is the submenu moving it to another folder, in the tree of m.
func (a *App) moveMenu(m *managerState, menu *ui.Menu, it managerItem, do func(func())) {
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
		menu.Item(locales.TopLevel()).ID("").Disabled(here == "").OnClick(func() {
			do(func() { a.moveItems(m, managerDrag{it}, "") })
		})
		for _, f := range a.allFolders() {
			inside := !it.isHost() && slices.ContainsFunc(a.hosts.FolderPath(f.ID), func(g *config.Folder) bool { return g.ID == it.folder })
			menu.Item(a.folderLabel(f.ID)).ID(f.ID).Disabled(f.ID == here || inside).OnClick(func() {
				do(func() { a.moveItems(m, managerDrag{it}, f.ID) })
			})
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
	p := m.prompt
	if p == nil {
		return
	}
	open := true
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&open, func() {
		ui.Column().Style(style.Width(360), style.Gap(12)).Children(func() {
			ui.Text(p.title()).Style(style.FontSize(15), style.FontWeight(style.Bold))
			name := strings.TrimSpace(p.name)
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep p.name in a *ui.Signal and pass it
			// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
			submit := ui.TextInput(&p.name).Label(locales.FolderName()).AutoFocus().Submitted()
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(locales.Cancel()).OnClick(func() {
					open = false
				})
				// TODO(mygo 1.0): this handler changes submit, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.PrimaryButton(locales.Ok()).Disabled(name == "" && !p.optional).OnClick(func() {
					submit = true
				})
			})
			if submit && (name != "" || p.optional) {
				open = false
				p.ok(name)
			}
		})
	})
	if !open && m.prompt == p {
		m.prompt = nil
	}
}

// managerQuestionView asks before deleting, in the window of the tree of
// m.
func (a *App) managerQuestionView(m *managerState) {
	q := m.question
	if q == nil {
		return
	}
	open := true
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&open, func() {
		ui.Column().Style(style.Width(400), style.Gap(12)).Children(func() {
			ui.Text(q.title()).Style(style.FontSize(15), style.FontWeight(style.Bold))
			ui.Text(q.body())
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(locales.Cancel()).OnClick(func() {
					open = false
				})
				ui.PrimaryButton(q.ok()).OnClick(func() {
					open = false
					q.yes()
				})
			})
		})
	})
	if !open && m.question == q {
		m.question = nil
	}
}
