package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// These interaction regressions use a chosen subset with outside sessions
// and a fixed cell order. Initial name ordering and full enrollment are
// exercised separately by sessiongrid_pages_test.go.
func setGridSubsetForTest(a *App, rows, cols int) {
	first := !a.grid.enabled()
	var chosen []*Session
	if first {
		if s := a.current(); s != nil && !s.isNewTab() && !s.isPanelTab() {
			chosen = append(chosen, s)
		}
		for _, s := range a.sessions {
			if len(chosen) == rows*cols {
				break
			}
			if !s.isNewTab() && !s.isPanelTab() && !slices.Contains(chosen, s) {
				chosen = append(chosen, s)
			}
		}
	}
	a.setGridLayout(rows, cols)
	if !first {
		return
	}
	for i, s := range chosen {
		a.putGridSession(i, s)
	}
	for _, s := range a.sessions {
		if !slices.Contains(chosen, s) {
			a.forgetGridSession(s)
		}
	}
	a.focusGridCell(0, true)
}

func revealGridHeader(t *testing.T, tt *ui.Tester, number int) {
	t.Helper()
	r := groupRect(t, tt, locales.GridCell(number))
	tt.Move(r.X+r.W-8, r.Y+6)
	tt.Frame()
}

func openGridSubmenu(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	item, ok := tt.AccessByRole(ui.RoleMenuItem, label)
	if !ok {
		t.Fatalf("no submenu %q; texts %q", label, tt.Texts())
	}
	tt.Move(center(item.Bounds))
	tt.Advance(400 * time.Millisecond)
}

func chooseGridCommandTarget(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(locales.GridCommandScope()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestSessionGridExistingMarksAndSidebarExit(t *testing.T) {
	a, p, tt := dragApp(t, true, "web-1", "db-1", "outside")
	native := tt
	tt = ui.NewTester(func(c *ui.Context) { c.SetMenuPresentation(ui.PopoverMenus); a.View(c) }, 1280, 820)
	p.tt = tt
	p.SetLocale("zh-Hans")
	original := slices.Clone(a.sessions)
	setGridSubsetForTest(a, 1, 2)
	tt.Frame()
	revealGridHeader(t, tt, 1)
	if err := tt.Click(locales.GridReplace() + " " + paneNumber(1)); err != nil {
		t.Fatal(err)
	}
	openGridSubmenu(t, tt, locales.GridExisting())
	for i, s := range original {
		label := s.label() + " · " + s.target()
		if i < 2 {
			label = locales.GridCellBadge(i+1) + " · " + label
		}
		if !tt.HasText(label) {
			t.Fatalf("missing membership mark %q; texts %q", label, tt.Texts())
		}
		if info, found := tt.Access(label); !found || info.Checked != (i == 0) {
			t.Fatalf("current destination's check does not match membership label %q", label)
		}
	}
	saveShot(t, tt, "session-grid-existing-marks-zh-Hans.png")
	if err := tt.Click(locales.GridCellBadge(2) + " · " + original[1].label() + " · " + original[1].target()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.grid.cells[0] != original[1] || a.grid.cells[1] != original[0] {
		t.Fatal("marked session did not swap into the chosen cell")
	}
	// The empty-cell entry uses the same badges, and choosing a member
	// transfers its view rather than duplicating the connection.
	setGridSubsetForTest(a, 2, 2)
	tt.Frame()
	if err := tt.Click(locales.GridChoose() + " " + paneNumber(4)); err != nil {
		t.Fatal(err)
	}
	openGridSubmenu(t, tt, locales.GridExisting())
	for i := range 2 {
		if !tt.HasText(locales.GridCellBadge(i+1)) || strings.Contains(strings.Join(tt.Texts(), "\n"), "▦") {
			t.Fatal("empty-cell menu did not use the shared cell badge")
		}
	}
	saveShot(t, tt, "session-grid-empty-existing-badges-zh-Hans.png")
	if err := tt.Click(locales.GridCellBadge(1) + " · " + original[1].label() + " · " + original[1].target()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.grid.cells[3] != original[1] || a.grid.cells[0] != nil || len(a.sessions) != len(original) {
		t.Fatal("choosing a grid member from an empty cell duplicated its view or connection")
	}
	a.grid.commandScope = gridSendPage
	tt.RightClickAt(rowCenter(t, tt, "web-1"))
	openGridSubmenu(t, tt, locales.GridTitle())
	saveShot(t, tt, "session-grid-sidebar-exit-zh-Hans.png")
	if err := tt.Click(locales.GridExit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.grid.enabled() || a.grid.commandScope != gridSendCurrent || !slices.Equal(a.sessions, original) {
		t.Fatal("closing the grid lost sessions or retained the broadcast target")
	}
	for _, s := range original {
		if s.status != statusConnected {
			t.Fatal("closing the grid disconnected a session")
		}
	}
	// The native Windows context-menu path must apply the deferred action too.
	setGridSubsetForTest(a, 1, 2)
	p.tt = native
	native.Frame()
	rowMenu(t, native, "web-1", locales.GridTitle(), locales.GridExit())
	if a.grid.enabled() || !slices.Equal(a.sessions, original) {
		t.Fatal("native context menu did not close only the grid")
	}
}

func TestSessionGridCommandBarStableAndBroadcast(t *testing.T) {
	f := newSendFarm(t)
	a, tt := f.a, f.tt
	f.p.SetLocale("zh-Hans")
	outside, outsideConn := addTerm(t, a, "outside", "10.0.0.99", false)
	otherWin := a.openMainWindow(a.mainWin)
	var other *Session
	var otherConn *keyConn
	a.in(otherWin, func() { other, otherConn = addTerm(t, a, "other-window", "10.0.1.99", false) })
	setGridSubsetForTest(a, 2, 2) // web-1, web-2, disconnected db-1, outside
	a.removeGridCell(3)
	a.focusGridCell(0, true)
	tt.Frame()
	input, ok := tt.Find(locales.CmdBarLabel())
	if !ok {
		t.Fatal("no command input")
	}
	cell := groupRect(t, tt, locales.GridCell(1))
	cols, rows := f.web1.term().Size()
	for _, index := range []int{3, 2, 1, 0} {
		a.focusGridCell(index, false)
		tt.Frame()
		r, found := tt.Find(locales.CmdBarLabel())
		c, h := f.web1.term().Size()
		if !found || r != input || groupRect(t, tt, locales.GridCell(1)) != cell || c != cols || h != rows {
			t.Fatalf("cell %d changed command bar, grid or terminal size", index+1)
		}
		info, _ := tt.Access(locales.CmdBarLabel())
		if info.Disabled != (index == 3 || index == 2) {
			t.Fatalf("cell %d input disabled=%v", index+1, info.Disabled)
		}
	}
	// A credential placeholder also retains the exact same command row.
	for _, s := range a.sessions {
		if !s.isNewTab() {
			continue
		}
		a.grid.cells[3] = s
		a.focusGridCell(3, false)
		tt.Frame()
		r, found := tt.Find(locales.CmdBarLabel())
		if !found || r != input || groupRect(t, tt, locales.GridCell(1)) != cell {
			t.Fatal("pending credential placeholder changed the command bar or grid")
		}
		if info, _ := tt.Access(locales.CmdBarLabel()); !info.Disabled {
			t.Fatal("pending credential placeholder can send in current-session mode")
		}
		a.grid.cells[3] = nil
		break
	}
	a.focusGridCell(0, true)
	tt.Frame()
	a.sendTo.mode = targetAll // the Commands tab's setting must stay independent
	typeInBar(t, tt, "default-current")
	f.want(t, "default", "default-current\r", "", "")
	chooseGridCommandTarget(t, tt, locales.GridCommandAll())
	typeInBar(t, tt, "both")
	f.want(t, "broadcast", "both\r", "both\r", "")
	if outsideConn.sent(t, outside.term()) != "" || otherConn.sent(t, other.term()) != "" {
		t.Fatal("broadcast reached an outside session or another window")
	}
	a.focusGridCell(3, false)
	tt.Frame()
	if info, _ := tt.Access(locales.CmdBarLabel()); info.Disabled {
		t.Fatal("broadcast from an empty cell is disabled")
	}
	typeInBar(t, tt, "from-empty")
	f.want(t, "empty cell", "from-empty\r", "from-empty\r", "")
	if a.grid.emptyBar.text != "" {
		t.Fatal("empty-cell command was not cleared")
	}
	saveShot(t, tt, "session-grid-empty-broadcast-zh-Hans.png")
	a.focusGridCell(2, false)
	tt.Frame()
	typeInBar(t, tt, "from-disconnected")
	f.want(t, "disconnected selection", "from-disconnected\r", "from-disconnected\r", "")
	a.zoomGridCell(0)
	tt.Frame()
	typeInBar(t, tt, "zoom-only")
	f.want(t, "zoom", "zoom-only\r", "", "")
	a.zoomGridCell(0)
	a.active = slices.Index(a.sessions, outside)
	tt.Frame()
	typeInBar(t, tt, "peek-only")
	f.want(t, "peek", "", "", "")
	if outsideConn.sent(t, outside.term()) != "peek-only\r" {
		t.Fatal("single-session peek did not send to its own session")
	}
	a.focusGridCell(0, true)
	a.moveToWindow(f.web2, otherWin)
	tt.Frame()
	typeInBar(t, tt, "after-move")
	f.want(t, "moved member", "after-move\r", "", "")
	// No live visible destination: keep the same row but disable typing.
	a.removeGridCell(0)
	a.focusGridCell(3, false)
	tt.Frame()
	if info, found := tt.Access(locales.CmdBarLabel()); !found || !info.Disabled {
		t.Fatal("no-target broadcast input must remain visible and disabled")
	}
	a.putGridSession(0, f.web1)
	a.focusGridCell(0, true)
	tt.Frame()
	chooseGridCommandTarget(t, tt, locales.GridCommandCurrent())
	if a.grid.commandScope != gridSendCurrent || a.sendTo.mode != targetAll {
		t.Fatal("command bar target changed the Commands tab target")
	}
	a.exitSessionGrid()
	tt.Frame()
	typeInBar(t, tt, "after-exit")
	f.want(t, "exit", "after-exit\r", "", "")
	a.history.pending.Wait()
	list, _ := config.LoadHistory(f.web1.historyID())
	if !slices.Contains(list, "both") || !slices.Contains(list, "from-empty") {
		t.Fatalf("broadcast history missing: %q", list)
	}
	list, _ = config.LoadHistory(f.web2.historyID())
	if !slices.Contains(list, "both") || slices.Contains(list, "zoom-only") || slices.Contains(list, "after-move") {
		t.Fatalf("second session history contains incorrect sends: %q", list)
	}
}

func TestSessionGridBroadcastMixedShellsAndFocusedPane(t *testing.T) {
	a, p, ssh, tt, srv := paneHost(t, followHome(t), false)
	a.settings.LocalShell = testShell
	a.openLocal(nil)
	regular := a.current()
	untilScreen(t, p, regular, "ready")
	a.openLocal(nil)
	secondary := a.current()
	untilScreen(t, p, secondary, "ready")
	a.splitPane(secondary, splitRight)
	untilPanes(t, p, secondary, 2)
	unfocused := secondary.panes.panes()[0]
	focused := secondary.pane()
	setGridSubsetForTest(a, 2, 2)
	tt.Frame()
	chooseGridCommandTarget(t, tt, locales.GridCommandAll())
	typeInBar(t, tt, "mixed-all")
	untilInput(t, p, srv, "mixed-all\r")
	untilScreen(t, p, regular, "mixed-all")
	p.until(t, "focused local output", func() bool { return strings.Contains(focused.term.Text(), "mixed-all") })
	if strings.Contains(unfocused.term.Text(), "mixed-all") || ssh.status != statusConnected {
		t.Fatal("broadcast duplicated a session's panes or changed its connection")
	}
}

func TestSessionGridSavedHostFolders(t *testing.T) {
	a, p, tt := dragApp(t, true, "web-1", "db-1")
	p.SetLocale("zh-Hans")
	prod := a.hosts.AddFolder("生产环境", "")
	inside := a.hosts.AddFolder("数据库", prod.ID)
	a.hosts.AddFolder("空文件夹", "")
	broken := a.hosts.AddFolder("归档", "missing-folder")
	cycle := a.hosts.AddFolder("Cycle", "")
	cycle.Parent = cycle.ID
	h := &config.Host{ID: config.NewHostID(), Name: "postgres", Addr: "127.0.0.1", Port: 1, User: "u", Folder: inside.ID, Auth: config.AuthPassword, NoMonitor: true}
	a.hosts.Add(h)
	a.passwords[h.ID] = "secret"
	a.hosts.Add(&config.Host{ID: config.NewHostID(), Name: "removed", Folder: prod.ID, DeletedAt: time.Now()})
	a.hosts.Add(&config.Host{ID: config.NewHostID(), Name: "orphan-host", Addr: "127.0.0.1", Folder: "gone"})
	setGridSubsetForTest(a, 1, 2)
	tt.Frame()
	revealGridHeader(t, tt, 1)
	if err := tt.Click(locales.GridReplace() + " " + paneNumber(1)); err != nil {
		t.Fatal(err)
	}
	openGridSubmenu(t, tt, locales.GridNewConnection())
	if !tt.HasText(prod.Name) || !tt.HasText("空文件夹") || !tt.HasText(broken.Name) || !tt.HasText(cycle.Name) || !tt.HasText("orphan-host · @127.0.0.1") {
		t.Fatalf("missing root folders or unfiled host: %q", tt.Texts())
	}
	if tt.HasText(inside.Name) || tt.HasText(h.Title()+" · "+h.Target()) {
		t.Fatal("nested connections were flattened into the root menu")
	}
	openGridSubmenu(t, tt, "空文件夹")
	if !tt.HasText(locales.GridNoSavedHosts()) {
		t.Fatal("empty folder has no explanation")
	}
	openGridSubmenu(t, tt, prod.Name)
	if !tt.HasText(inside.Name) || tt.HasText("removed · @") {
		t.Fatal("nested folder missing or deleted host shown")
	}
	openGridSubmenu(t, tt, inside.Name)
	if !a.grid.headerMenu[0] {
		t.Fatal("floating title disappeared while navigating its menu")
	}
	saveShot(t, tt, "session-grid-folder-menu-zh-Hans.png")
	if err := tt.Click(h.Title() + " · " + h.Target()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.grid.cells[0] == nil || a.grid.cells[0].Host != h || a.current() != a.grid.cells[0] {
		t.Fatal("nested host did not open in the chosen cell")
	}
}

func TestSessionGridFloatingTitlesKeepTerminalSizeAndFocus(t *testing.T) {
	a, p, tt := localApp(t, testShell)
	a.openLocal(nil)
	first := a.current()
	first.setName("first")
	untilScreen(t, p, first, "ready")
	a.openLocal(nil)
	second := a.current()
	second.setName("second")
	untilScreen(t, p, second, "ready")
	setGridSubsetForTest(a, 1, 2)
	tt.Move(700, 500)
	tt.Frame()
	cols, rows := first.term().Size()
	if a.grid.titles {
		t.Fatal("titles should start collapsed")
	}
	if _, visible := tt.AccessByRole(ui.RoleButton, locales.GridZoom()); visible {
		t.Fatal("a hidden title still reserves controls")
	}
	revealGridHeader(t, tt, 2)
	if _, visible := tt.AccessByRole(ui.RoleButton, locales.GridZoom()); !visible {
		t.Fatal("hover did not reveal the floating title")
	}
	if c, r := first.term().Size(); c != cols || r != rows {
		t.Fatal("hovering a title resized the terminal")
	}
	r := groupRect(t, tt, locales.GridCell(2))
	tt.ClickAt(r.X+60, r.Y+14)
	tt.Type("via-title")
	tt.Key(0, ui.KeyEnter)
	untilScreen(t, p, first, "via-title")
	if strings.Contains(second.term().Text(), "via-title") || a.current() != first {
		t.Fatal("title selection and terminal keyboard focus disagree")
	}
	tt.Move(700, 500)
	tt.Frame()
	if _, visible := tt.AccessByRole(ui.RoleButton, locales.GridZoom()); visible {
		t.Fatal("title stayed after the pointer left")
	}
	if err := tt.Click(locales.GridSettings()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.GridPinTitles()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	_, pinnedRows := first.term().Size()
	if !a.grid.titles || pinnedRows >= rows {
		t.Fatal("pinning did not switch to an explicit title row")
	}
	if err := tt.Click(locales.GridSettings()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.GridPinTitles()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if c, r := first.term().Size(); a.grid.titles || c != cols || r != rows || !strings.Contains(first.term().Text(), "via-title") {
		t.Fatal("unpinning lost the terminal size or output")
	}
}

func TestSessionGridLayoutAndOwnership(t *testing.T) {
	a, _, tt := dragApp(t, true, "web-1", "db-1", "cache-1", "logs-1", "extra")
	original := slices.Clone(a.sessions)
	setGridSubsetForTest(a, 2, 2)
	if !slices.Equal(a.grid.cells, original[:4]) {
		t.Fatalf("initial cells %v", a.grid.cells)
	}
	setGridSubsetForTest(a, 2, 3)
	if !slices.Equal(a.grid.cells[:4], original[:4]) || a.grid.cells[4] != nil || a.grid.cells[5] != nil {
		t.Fatal("expanding replaces sessions or fills new cells")
	}
	a.putGridSession(5, original[1])
	if a.grid.cells[1] != nil || a.grid.cells[5] != original[1] {
		t.Fatal("moving a member did not swap with the empty cell")
	}
	a.putGridSession(0, original[2])
	if a.grid.cells[0] != original[2] || a.grid.cells[2] != original[0] {
		t.Fatal("existing members did not swap")
	}
	a.putGridSession(0, original[4])
	if a.grid.index(original[2]) != -1 || a.grid.cells[0] != original[4] || !a.isOpen(original[2]) {
		t.Fatal("replacement did not preserve the old session")
	}
	setGridSubsetForTest(a, 1, 2)
	if !slices.Equal(a.sessions, original) || original[1].status != statusConnected || original[0].status != statusConnected {
		t.Fatal("shrinking owns or closes a session")
	}
	a.removeGridCell(0)
	if !a.isOpen(original[4]) || original[4].status != statusConnected || a.grid.cells[0] != nil {
		t.Fatal("removing a view closes its session")
	}
	for _, shape := range [][2]int{{1, 2}, {2, 1}, {2, 2}, {2, 3}, {3, 2}, {2, 4}, {4, 2}} {
		setGridSubsetForTest(a, shape[0], shape[1])
		tt.Frame()
		for i := range a.grid.cells {
			r := groupRect(t, tt, locales.GridCell(i+1))
			if r.W < 1 || r.H < 1 {
				t.Fatalf("%v cell %d has no area: %v", shape, i, r)
			}
		}
	}
}

func TestSessionGridListPeekDragAndReturn(t *testing.T) {
	a, _, tt := dragApp(t, true, "web-1", "db-1", "cache-1")
	web, db, cache := a.sessions[0], a.sessions[1], a.sessions[2]
	setGridSubsetForTest(a, 1, 2)
	tt.Frame()
	tt.ClickAt(rowCenter(t, tt, "cache-1"))
	tt.Frame()
	if !a.grid.peek || a.current() != cache || !slices.Equal(a.grid.cells, []*Session{web, db}) {
		t.Fatal("an outside session should be viewed alone, retaining the grid")
	}
	clickButton(t, tt, locales.GridReturn())
	tt.Frame()
	if a.grid.peek || a.current() != web {
		t.Fatal("return did not restore the selected cell")
	}
	tt.ClickAt(rowCenter(t, tt, "db-1"))
	tt.Frame()
	if a.grid.focus != 1 || a.current() != db || a.connSession() != db {
		t.Fatal("list selection and panel target disagree")
	}
	x, y := center(groupRect(t, tt, locales.GridCell(1)))
	dragRowTo(t, tt, "db-1", x, y)
	if !slices.Equal(a.grid.cells, []*Session{db, web}) || a.current() != db {
		t.Fatal("dragging an existing member did not swap")
	}
	x, y = center(groupRect(t, tt, locales.GridCell(2)))
	dragRowTo(t, tt, "cache-1", x, y)
	if !slices.Equal(a.grid.cells, []*Session{db, cache}) || !a.isOpen(web) {
		t.Fatal("drag replacement did not preserve the old session")
	}
	a.NewTab()
	tt.Frame()
	if !a.grid.peek || !tt.HasText(locales.GridReturn()) {
		t.Fatal("new tab should retain a return path")
	}
	clickButton(t, tt, locales.GridReturn())
	tt.Frame()
	if a.current() != cache || a.grid.peek {
		t.Fatal("return from the new tab lost the grid selection")
	}
	// A header can drag its session, just like its list row.
	r := groupRect(t, tt, locales.GridCell(1))
	tt.Move(r.X+r.W-8, r.Y+6)
	tt.Frame()
	x0, y0 := r.X+50, r.Y+16
	x, y = center(groupRect(t, tt, locales.GridCell(2)))
	tt.Press(x0, y0)
	tt.Move(x0+10, y0)
	tt.Frame()
	tt.Move(x, y)
	tt.Frame()
	tt.Release(x, y)
	for range 3 {
		tt.Frame()
	}
	if !slices.Equal(a.grid.cells, []*Session{cache, db}) {
		t.Fatal("header drag did not swap its session")
	}
	// Closing an invisible grid member during a peek must not change
	// the unrelated session the user is currently viewing.
	a.active = slices.Index(a.sessions, web)
	tt.Frame()
	a.closeSession(db)
	tt.Frame()
	if a.current() != web || !a.grid.peek {
		t.Fatal("closing a hidden member stole the single-view selection")
	}
}

func TestSessionGridActualTerminalFocusAndCommands(t *testing.T) {
	a, p, tt := localApp(t, testShell)
	a.openLocal(nil)
	regular := a.current()
	regular.setName("regular")
	untilScreen(t, p, regular, "ready")
	a.openLocal(nil)
	secondary := a.current()
	untilScreen(t, p, secondary, "ready")
	secondary.setName("secondary")
	setGridSubsetForTest(a, 1, 2)
	tt.Frame()
	// The inactive session asks for focus; it must not take the keyboard.
	regular.panes.refocus = true
	tt.ClickAt(center(groupRect(t, tt, locales.GridCell(1))))
	tt.Type("only-secondary")
	tt.Key(0, ui.KeyEnter)
	untilScreen(t, p, secondary, "only-secondary")
	if strings.Contains(regular.term().Text(), "only-secondary") || a.current() != secondary {
		t.Fatal("inactive cell took keyboard input")
	}
	tt.ClickAt(center(groupRect(t, tt, locales.GridCell(2))))
	tt.Type("only-regular")
	tt.Key(0, ui.KeyEnter)
	untilScreen(t, p, regular, "only-regular")
	if strings.Contains(secondary.term().Text(), "only-regular") || a.current() != regular || a.connSession() != regular {
		t.Fatal("click focus and keyboard/panel target disagree")
	}
	typeInBar(t, tt, "bar-regular")
	untilScreen(t, p, regular, "bar-regular")
	if strings.Contains(secondary.term().Text(), "bar-regular") {
		t.Fatal("shared command bar sent to the wrong session")
	}
	// Within-session panes remain independent; the focus key crosses the
	// session boundary only after reaching the edge of the pane tree.
	a.focusGridCell(0, true)
	first := secondary.pane()
	a.splitPane(secondary, splitRight)
	untilPanes(t, p, secondary, 2)
	second := secondary.pane()
	press(tt, a, scFocusPaneLeft)
	if secondary.pane() != first || a.current() != secondary {
		t.Fatal("within-session focus was lost")
	}
	press(tt, a, scFocusPaneRight)
	if secondary.pane() != second || a.current() != secondary {
		t.Fatal("within-session focus should precede grid movement")
	}
	press(tt, a, scFocusPaneRight)
	if a.current() != regular || a.grid.focus != 1 {
		t.Fatal("focus did not cross to the neighboring session")
	}
	setGridSubsetForTest(a, 2, 4)
	setGridSubsetForTest(a, 2, 1)
	if secondary.pane() != second {
		t.Fatal("changing layouts rebuilt local terminal panes")
	}
	a.removeGridCell(0)
	if secondary.term() == nil || !a.isOpen(secondary) {
		t.Fatal("removing the local terminal view closed its connection")
	}
	if !strings.Contains(regular.term().Text(), "only-regular") || !strings.Contains(first.term.Text(), "only-secondary") {
		t.Fatal("layout changes discarded terminal output")
	}
}

func TestSessionGridWindowMoveAndClose(t *testing.T) {
	a, p, tt := dragApp(t, true, "web-1", "db-1", "cache-1")
	first := a.mainWin
	web, db := a.sessions[0], a.sessions[1]
	setGridSubsetForTest(a, 1, 2)
	second := a.openMainWindow(first)
	a.in(second, func() {
		demoSession(a, "other-1", "10.0.1.1")
		a.active = 0
		setGridSubsetForTest(a, 1, 2)
		a.putGridSession(1, db)
	})
	if first.grid.cells[1] != nil || second.grid.cells[1] != db || a.winOf(db) != second || db.status != statusConnected {
		t.Fatal("cross-window move broke ownership or left a stale grid reference")
	}
	a.in(second, func() {
		a.closeSession(db)
		if a.grid.cells[1] != nil || a.isOpen(db) {
			t.Fatal("closing a session left a stale view")
		}
	})
	p.tt = tt
	tt.Frame()
	if first.grid.cells[0] != web || a.current() != web {
		t.Fatal("another window changed the first window's grid")
	}
}

func TestSessionGridKeyboardSwitchMovesInput(t *testing.T) {
	for _, action := range []string{"next", "previous", "digit", "empty", "right-click"} {
		t.Run(action, func(t *testing.T) {
			f := newSendFarm(t)
			a, tt := f.a, f.tt
			setGridSubsetForTest(a, 1, 2)
			if action == "empty" {
				a.removeGridCell(1)
			}
			tt.Frame()
			start, want := 1, 2
			if action == "previous" || action == "right-click" {
				want = 1
			}
			if action == "previous" {
				start = 2
			}
			tt.ClickAt(center(groupRect(t, tt, locales.GridCell(start))))
			switch action {
			case "next":
				press(tt, a, scNextTab)
			case "previous":
				press(tt, a, scPreviousTab)
			case "digit":
				tt.Key(a.shortcut(scSwitchTab).Mods, digitKeys[a.grid.index(f.web2)])
			case "empty":
				press(tt, a, scFocusPaneRight)
			case "right-click":
				tt.RightClickAt(center(groupRect(t, tt, locales.GridCell(2))))
				tt.CloseMenu()
			}
			tt.Frame()
			tt.Type("typed")
			tt.Key(0, ui.KeyEnter)
			switch action {
			case "empty":
				if a.current() != nil || a.grid.focus != 1 {
					t.Fatal("direction key did not select the empty cell")
				}
				f.want(t, action, "", "", "")
			default:
				if a.grid.focus != want-1 || a.current() != a.grid.cells[want-1] {
					t.Fatalf("expected the selection in cell %d", want)
				}
				if want == 1 {
					f.want(t, action, "typed\r", "", "")
				} else {
					f.want(t, action, "", "typed\r", "")
				}
			}
		})
	}
}

// With an empty cell focused no session is selected: the tab keys take
// the first session going forward and the last going back.
func TestSessionGridTabKeysFromEmptyCell(t *testing.T) {
	a, _, tt := dragApp(t, true, "web-1", "db-1", "cache-1")
	web, cache := a.sessions[0], a.sessions[2]
	setGridSubsetForTest(a, 1, 2)
	a.removeGridCell(1)
	a.focusGridCell(1, false)
	if a.current() != nil {
		t.Fatal("setup: a session is selected")
	}
	press(tt, a, scPreviousTab)
	if a.current() != cache {
		t.Errorf("Previous Tab selected %v, want the last session", a.current())
	}
	a.focusGridCell(1, false)
	press(tt, a, scNextTab)
	if a.current() != web {
		t.Errorf("Next Tab selected %v, want the first session", a.current())
	}
}

func TestSessionGridIndependentSSHAndFiles(t *testing.T) {
	home := followHome(t)
	a, p, first, tt, srv := paneHost(t, home, false)
	first.setName("ssh-a")
	a.openSession(first.Host)
	second := a.current()
	second.setName("ssh-b")
	p.until(t, "the second connection's files", func() bool {
		if second.hostKeyQ != nil {
			second.hostKeyQ.Answer <- true
			second.hostKeyQ = nil
		}
		return second.status == statusConnected && second.files.cwd == home && !second.files.loading
	})
	if srv.Logins() != 2 || first.term() == second.term() {
		t.Fatal("grid members must be independent SSH sessions")
	}
	first.pane().shell.dir, second.pane().shell.dir = home+"/a", home+"/b"
	setGridSubsetForTest(a, 1, 2)
	tt.Frame()
	typeInBar(t, tt, "second-ssh")
	untilInput(t, p, srv, "", "second-ssh\r")
	tt.ClickAt(center(groupRect(t, tt, locales.GridCell(2))))
	p.until(t, "the first session's file panel", func() bool { return first.files.cwd == home+"/a" && !first.files.loading })
	if a.current() != first || a.connSession() != first {
		t.Fatal("SSH file panel target did not follow the selected cell")
	}
	typeInBar(t, tt, "first-ssh")
	untilInput(t, p, srv, "first-ssh\r", "second-ssh\r")
	if second.files.cwd != home+"/b" {
		t.Fatal("another session's file navigation state was overwritten")
	}
}

func TestSessionGridLateCredentialStoreReturn(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprintf("replace=%v", replace), func(t *testing.T) {
			a, p, _ := dragApp(t, true, "web-1", "db-1")
			web, db := a.sessions[0], a.sessions[1]
			setGridSubsetForTest(a, 1, 2)
			h := &config.Host{ID: config.NewHostID(), Name: "late-secret", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true}
			a.hosts.Add(h)
			p.put(hostSecretKey(h.ID, secretPassword), "secret")
			gate := make(chan struct{})
			p.gate = gate
			released := false
			t.Cleanup(func() {
				if !released {
					close(gate)
				}
			})
			a.openGridHost(1, h)
			tab := a.grid.cells[1]
			p.until(t, "the credential store call", func() bool { return p.atGate() > 0 })
			if replace {
				a.putGridSession(1, db)
			}
			a.focusGridCell(0, true)
			close(gate)
			released = true
			p.until(t, "the credential return", func() bool { return !a.unread(loginNeed(h, h)) })
			if replace {
				if a.isOpen(tab) || tab.Host != nil || a.grid.cells[1] != db {
					t.Fatal("late credentials created a connection after replacement")
				}
			} else if tab.Host != h || a.grid.cells[1] != tab {
				t.Fatal("late credentials did not fill their original destination")
			}
			if a.current() != web || a.grid.focus != 0 || a.grid.peek {
				t.Fatal("late connection stole the user's later selection")
			}
		})
	}
}

func TestSessionGridPendingCredentialsDoNotCreateStrays(t *testing.T) {
	a, p, _ := dragApp(t, true, "web-1", "db-1")
	setGridSubsetForTest(a, 1, 2)
	h := &config.Host{ID: config.NewHostID(), Name: "password-needed", Addr: "127.0.0.1", User: "test", Auth: config.AuthPassword}
	a.hosts.Add(h)
	a.openGridHost(1, h)
	tab := a.grid.cells[1]
	p.until(t, "the grid's credential prompt", func() bool { return a.pwOpen })
	if !a.pwOpen || !tab.isNewTab() || a.pwThen == nil {
		t.Fatal("expected a pending credential prompt")
	}
	then := a.pwThen
	a.removeGridCell(1)
	then()
	if !tab.isNewTab() || tab.term() != nil {
		t.Fatal("late credentials connected a removed placeholder")
	}
	if a.pwCancel != nil {
		a.pwCancel()
	}
	if a.isOpen(tab) {
		t.Fatal("cancel left a placeholder session")
	}
	if a.pwOpen || a.pwNeed != nil {
		t.Fatal("removing the cell left its password prompt active")
	}
}

func TestSessionGridCredentialReturnKeepsItsDestination(t *testing.T) {
	for _, action := range []string{"ordinary-connection", "deleted-host", "deleted-prompt", "ordinary-prompt"} {
		t.Run(action, func(t *testing.T) {
			a, p, tt := dragApp(t, true, "web", "db")
			setGridSubsetForTest(a, 1, 2)
			gridHost := &config.Host{Name: "grid host", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true}
			other := &config.Host{Name: "ordinary host", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true}
			a.hosts.Add(gridHost)
			a.hosts.Add(other)
			gate := make(chan struct{})
			p.gate = gate
			released := false
			t.Cleanup(func() {
				if !released {
					close(gate)
				}
			})
			a.openGridHost(1, gridHost)
			tab := a.grid.cells[1]
			p.until(t, "the blocked credential read", func() bool { return p.atGate() > 0 })
			switch action {
			case "ordinary-connection":
				a.passwords[other.ID] = "known"
				a.openSession(other)
				if tab.Host != nil || a.current().Host != other {
					t.Fatal("opening another host consumed the pending grid cell")
				}
			case "deleted-host":
				a.hosts.SoftDelete(gridHost.ID, time.Now())
			case "ordinary-prompt":
				a.openSession(other)
			}
			close(gate)
			released = true
			p.until(t, "the credential returns", func() bool {
				return !a.unread(loginNeed(gridHost, gridHost)) && (action != "ordinary-prompt" || !a.unread(loginNeed(other, other)))
			})
			if action == "deleted-prompt" {
				p.until(t, "the grid prompt", func() bool { return a.pwOpen && a.pwNeed.host == gridHost })
				a.hosts.SoftDelete(gridHost.ID, time.Now())
				a.pwText = "unused-password"
				a.passwordEntered()
			}
			if action == "deleted-host" || action == "deleted-prompt" {
				if _, cached := a.passwords[gridHost.ID]; a.pwOpen || a.isOpen(tab) || a.grid.cells[1] != nil || cached {
					t.Fatal("a deleted host kept its placeholder or opened a password prompt")
				}
				return
			}
			if action == "ordinary-prompt" {
				if !a.pwOpen || a.pwNeed.host != gridHost {
					t.Fatal("the ordinary credential return replaced the grid prompt")
				}
			}
			p.until(t, "the grid prompt", func() bool { return a.pwOpen && a.pwNeed.host == gridHost })
			a.pwText = "grid-password"
			a.passwordEntered()
			tt.Frame()
			if tab.Host != gridHost || a.grid.cells[1] != tab {
				t.Fatal("grid credentials did not connect their destination")
			}
			if action == "ordinary-prompt" {
				p.until(t, "the ordinary prompt", func() bool { return a.pwOpen && a.pwNeed.host == other })
			}
		})
	}
}

func TestSessionGridReplacingPendingHost(t *testing.T) {
	a, p, _ := dragApp(t, true, "web-1", "db-1")
	web, db := a.sessions[0], a.sessions[1]
	setGridSubsetForTest(a, 1, 2)
	h := &config.Host{ID: config.NewHostID(), Name: "late-secret", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true}
	a.hosts.Add(h)
	p.put(hostSecretKey(h.ID, secretPassword), "secret")
	gate := make(chan struct{})
	p.gate = gate
	released := false
	t.Cleanup(func() {
		if !released {
			close(gate)
		}
	})
	a.openGridHost(1, h)
	first := a.grid.cells[1]
	p.until(t, "the blocked credential read", func() bool { return p.atGate() > 0 })
	a.openGridHost(1, h)
	second := a.grid.cells[1]
	if a.isOpen(first) || len(a.sessions) != 3 {
		t.Errorf("replacing a pending host left an abandoned tab: open=%v, rows=%d", a.isOpen(first), len(a.sessions))
	}
	a.focusGridCell(0, true)
	close(gate)
	released = true
	p.until(t, "the replacement connection", func() bool { return second.Host == h })
	if first.Host != nil || a.isOpen(first) || !a.isOpen(db) || a.current() != web || a.grid.cells[1] != second {
		t.Fatal("late credentials revived the old tab, removed the retained session or changed selection")
	}
}

func TestSessionGridConcurrentCredentialPrompts(t *testing.T) {
	for _, finish := range []string{"enter", "cancel", "remove", "replace", "shrink", "exit"} {
		t.Run(finish, func(t *testing.T) {
			a, p, tt := dragApp(t, true, "web-1", "db-1")
			retained := a.sessions[0]
			setGridSubsetForTest(a, 2, 2)
			hosts := []*config.Host{
				{ID: config.NewHostID(), Name: "first", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true},
				{ID: config.NewHostID(), Name: "second", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true},
			}
			gate := make(chan struct{})
			p.gate = gate
			released := false
			t.Cleanup(func() {
				if !released {
					close(gate)
				}
			})
			for i, h := range hosts {
				a.hosts.Add(h)
				a.openGridHost(i*3, h)
			}
			first, second := a.grid.cells[0], a.grid.cells[3]
			close(gate)
			released = true
			p.until(t, "both credential reads", func() bool {
				return !a.unread(loginNeed(hosts[0], hosts[0])) && !a.unread(loginNeed(hosts[1], hosts[1]))
			})
			if !a.pwOpen || a.pwNeed.host != hosts[0] {
				t.Fatal("the second credential return overwrote the first prompt")
			}
			switch finish {
			case "enter":
				a.pwText = "first-password"
				a.passwordEntered()
			case "cancel":
				a.pwOpen = false
				a.passwordCancelled()
			case "remove":
				a.removeGridCell(3)
				a.pwText = "first-password"
				a.passwordEntered()
			case "replace":
				a.putGridSession(3, retained)
				a.pwText = "first-password"
				a.passwordEntered()
			case "shrink":
				setGridSubsetForTest(a, 1, 2)
				a.pwText = "first-password"
				a.passwordEntered()
			case "exit":
				a.exitSessionGrid()
				a.pwText = "first-password"
				a.passwordEntered()
			}
			tt.Frame()
			if finish != "enter" && finish != "cancel" && finish != "shrink" {
				if a.isOpen(second) || second.Host != nil || a.pwOpen {
					t.Fatal("a discarded credential request revived its session or prompt")
				}
				return
			}
			p.until(t, "the queued prompt", func() bool { return a.pwOpen && a.pwNeed.host == hosts[1] })
			a.pwText = "second-password"
			a.passwordEntered()
			if second.Host != hosts[1] || a.pwOpen {
				t.Fatal("the second prompt did not complete its own connection")
			}
			if (finish == "enter" || finish == "shrink") && first.Host != hosts[0] || finish == "cancel" && a.isOpen(first) {
				t.Fatal("finishing the first prompt changed the wrong session")
			}
		})
	}
}

func TestSessionGridClosingSessionKeepsEmptySelection(t *testing.T) {
	for _, index := range []int{0, 2} {
		t.Run(fmt.Sprintf("row=%d", index), func(t *testing.T) {
			a, _, tt := dragApp(t, true, "web-1", "db-1", "outside")
			closing := a.sessions[index]
			setGridSubsetForTest(a, 1, 2)
			setGridSubsetForTest(a, 2, 2)
			a.focusGridCell(3, false)
			a.grid.commandScope = gridSendPage
			a.grid.emptyBar.text = "draft-from-empty"
			a.closeSession(closing)
			tt.Frame()
			if a.current() != nil || a.grid.focus != 3 || a.grid.peek || a.grid.emptyBar.text != "draft-from-empty" {
				t.Fatal("closing an unrelated row changed the empty selection or command draft")
			}
			if _, ok := tt.Find(locales.CmdBarLabel()); !ok {
				t.Fatal("closing an unrelated row hid the shared command bar")
			}
		})
	}
}

func TestSessionGridHiddenByMaximizedPanel(t *testing.T) {
	for _, action := range []string{"broadcast", "focus"} {
		t.Run(action, func(t *testing.T) {
			f := newSendFarm(t)
			a, tt := f.a, f.tt
			setGridSubsetForTest(a, 1, 2)
			a.focusGridCell(0, true)
			a.grid.commandScope = gridSendPage
			a.setPanelMaximized(f.web1, true)
			tt.Frame()
			if _, ok := tt.Find(locales.CmdBarLabel()); ok {
				t.Fatal("expected the maximized panel to hide the terminals")
			}
			if action == "broadcast" {
				if len(a.gridCommandTargets()) != 0 {
					t.Error("hidden grid still exposes broadcast targets")
				}
				a.sendBar(f.web1, barEdit{text: "hidden-send", set: func(string) {}})
				f.want(t, "hidden grid", "", "", "")
			} else {
				press(tt, a, scFocusPaneRight)
				if a.current() != f.web1 || a.grid.focus != 0 || !f.web1.panelMax {
					t.Fatal("a hidden grid consumed navigation and switched the panel's session")
				}
			}
			// Full screen and concentration bypass the maximized panel.
			// Their visible terminals must still accept grid commands and keys.
			for _, mode := range []string{"fullscreen", "concentration"} {
				a.focusGridCell(0, true)
				a.setPanelMaximized(f.web1, true)
				a.fullScreen.on, a.grid.concentrated = mode == "fullscreen", mode == "concentration"
				tt.Frame()
				if _, ok := tt.Find(locales.CmdBarLabel()); !ok || len(a.gridCommandTargets()) != 2 {
					t.Fatalf("%s lost its visible grid targets", mode)
				}
				if action == "broadcast" {
					typeInBar(t, tt, mode)
					f.want(t, mode, mode+"\r", mode+"\r", "")
				} else {
					press(tt, a, scFocusPaneRight)
					if a.current() != f.web2 || a.grid.focus != 1 {
						t.Fatalf("%s lost grid navigation", mode)
					}
				}
			}
		})
	}
}

func TestSessionGridClosePaneWhilePanelIsCovered(t *testing.T) {
	for _, mode := range []string{"fullscreen", "concentration"} {
		t.Run(mode, func(t *testing.T) {
			a, p, s, tt, _ := paneHost(t, followHome(t), false)
			setGridSubsetForTest(a, 1, 2)
			a.splitPane(s, splitRight)
			untilPanes(t, p, s, 2)
			a.setPanelMaximized(s, true)
			a.setFullScreen(mode == "fullscreen")
			a.grid.concentrated = mode == "concentration"
			tt.Frame()
			press(tt, a, scFocusPaneLeft)
			if s.pane() != s.panes.panes()[0] {
				t.Fatal("navigation skipped the visible inner pane")
			}
			press(tt, a, scCloseTab)
			if !a.isOpen(s) || s.panes.count() != 1 || a.askingCloseSession {
				t.Fatal("closing the visible pane targeted the entire session")
			}
		})
	}
}

func TestSessionGridScreenshotsAndControls(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, p := testApp(t)
			p.SetLocale(lang)
			names := []string{"web-1", "db-1", "cache-1", "logs", locales.LocalTerminal(), "tools", "backup", "staging"}
			for i, name := range names {
				s := demoSession(a, name, fmt.Sprintf("10.0.0.%d", i+11))
				if i == 4 || i == 5 {
					s.Host, s.local = nil, true
					s.setName(name)
				}
				done := make(chan struct{})
				opts := a.terminalOptions(s.Host)
				opts.Conn = idleConn{done}
				term, err := terminal.New(opts)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { term.Close(); close(done) })
				s.setTerm(term)
				term.Feed([]byte(fmt.Sprintf("\x1b[1;32m%s\x1b[0m\r\n$ uptime\r\n 10:32:41 up 18 days, load: 0.12, 0.09, 0.06\r\n$ ", name)))
			}
			a.active = 0
			tt := ui.NewTester(a.View, 1440, 900)
			tt.SetLocale(lang)
			tt.SetScale(2)
			tt.SetDark(true)
			p.tt = tt
			tt.Frame()
			// The ordinary session's command-bar entry opens a real grid.
			if err := tt.Click(locales.GridTitle()); err != nil {
				t.Fatal(err)
			}
			if err := tt.ChooseMenuItem(locales.GridFour()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.grid.enabled() || len(a.grid.cells) != 4 {
				t.Fatal("grid entry failed")
			}
			for _, n := range []int{4, 6, 8} {
				setGridSubsetForTest(a, 2, n/2)
				for i := range n {
					a.putGridSession(i, a.sessions[i])
				}
				a.focusGridCell(0, true)
				tt.Frame()
				saveShot(t, tt, fmt.Sprintf("session-grid-%d-%s.png", n, lang))
			}
			revealGridHeader(t, tt, 6)
			saveShot(t, tt, "session-grid-8-hover-"+lang+".png")
			a.grid.titles = true
			tt.Frame()
			saveShot(t, tt, "session-grid-8-titles-"+lang+".png")
			a.grid.titles = false
			tt.Move(500, 850)
			tt.Frame()
			clickButton(t, tt, locales.GridFocusMode())
			tt.Frame()
			if !a.grid.concentrated || tt.HasText(locales.SessionsTitle(8)) {
				t.Fatal("focus mode did not hide the surrounding panels")
			}
			saveShot(t, tt, "session-grid-8-focus-"+lang+".png")
			// Test the real divider gesture and double-click reset.
			r1, r2 := groupRect(t, tt, locales.GridCell(1)), groupRect(t, tt, locales.GridCell(2))
			x, y := (r1.X+r1.W+r2.X)/2, r1.Y+r1.H/2
			tt.Press(x, y)
			tt.Move(x+40, y)
			tt.Frame()
			tt.Release(x+40, y)
			tt.Frame()
			if a.grid.colSize[0] == 25 {
				t.Fatal("divider did not move")
			}
			r1, r2 = groupRect(t, tt, locales.GridCell(1)), groupRect(t, tt, locales.GridCell(2))
			x = (r1.X + r1.W + r2.X) / 2
			tt.ClickAt(x, y)
			tt.ClickAt(x, y)
			tt.Frame()
			if a.grid.colSize[0] != 25 {
				t.Fatalf("double-click reset: %v", a.grid.colSize)
			}
			r := groupRect(t, tt, locales.GridCell(1))
			tt.Move(r.X+r.W-8, r.Y+6)
			tt.Frame()
			clickButton(t, tt, locales.GridZoom())
			tt.Frame()
			if !a.grid.zoomed {
				t.Fatal("zoom button failed")
			}
			r = groupRect(t, tt, locales.GridCell(1))
			tt.Move(r.X+r.W-8, r.Y+6)
			tt.Frame()
			clickButton(t, tt, locales.GridRestore())
			tt.Frame()
			if a.grid.zoomed {
				t.Fatal("restore button failed")
			}
			clickButton(t, tt, locales.GridShowPanels())
			tt.Frame()
			if a.grid.concentrated || !tt.HasText(locales.SessionsTitle(8)) {
				t.Fatal("restoring panels failed")
			}
			// Dense layouts retain usable controls in a smaller window too.
			small := ui.NewTester(a.View, 1000, 700)
			small.SetLocale(lang)
			small.SetDark(true)
			p.tt = small
			small.Frame()
			for i := range 8 {
				r := groupRect(t, small, locales.GridCell(i+1))
				if r.W < 100 || r.H < 100 {
					t.Fatalf("small-window cell %d is unusable: %v", i, r)
				}
			}
			if err := small.Click(locales.GridSettings()); err != nil {
				t.Fatal(err)
			}
			if err := small.ChooseMenuItem(locales.GridExit()); err != nil {
				t.Fatal(err)
			}
			small.Frame()
			if a.grid.enabled() || len(a.sessions) != 8 || a.current() == nil || a.current().term() == nil {
				t.Fatal("exiting the grid closed sessions")
			}
		})
	}
}
