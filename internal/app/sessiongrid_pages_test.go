package app

import (
	"fmt"
	"slices"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func TestSessionGridPagesSortedContextMenu(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, p, tt := dragApp(t, true, "node-08", "node-03", "node-01", "node-07", "node-02", "node-06", "node-04", "node-05")
			p.SetLocale(lang)
			original := slices.Clone(a.sessions)
			tt.Frame()
			rowMenu(t, tt, "node-08", locales.GridTitle(), locales.GridFour())
			tt.Frame()
			if a.grid.pageCount() != 2 || a.grid.page != 0 || a.grid.peek {
				t.Fatal("opening four cells did not enroll eight sessions on two pages")
			}
			for i, s := range a.grid.slots {
				if s == nil || s.label() != fmt.Sprintf("node-%02d", i+1) {
					t.Fatalf("slot %d is %v; right-clicked session must not override name order", i, s)
				}
			}
			if a.current().label() != "node-01" || !slices.Equal(a.sessions, original) {
				t.Fatal("opening the grid changed the list order or selected a hidden session")
			}
			if info, ok := tt.Access(locales.GridPreviousPage()); !ok || !info.Disabled {
				t.Fatal("previous page must be disabled on the first page")
			}
			if !tt.HasText(locales.GridInPageCell(2, 4)) {
				t.Fatalf("hidden-page sessions have no location badge: %q", tt.Texts())
			}
			clickButton(t, tt, locales.GridNextPage())
			tt.Frame()
			if a.grid.page != 1 || a.current().label() != "node-05" || !tt.HasText(locales.GridPage(2, 2)) {
				t.Fatal("next page did not select and show the second page")
			}
			if info, ok := tt.Access(locales.GridNextPage()); !ok || !info.Disabled {
				t.Fatal("next page must be disabled on the last page")
			}
			tt.ClickAt(rowCenter(t, tt, "node-02"))
			tt.Frame()
			if a.grid.page != 0 || a.grid.focus != 1 || a.grid.peek || a.current().label() != "node-02" {
				t.Fatal("selecting a member on another page did not reveal its cell")
			}
			// A keyboard/list selection must also reveal a hidden member.
			a.active = slices.Index(a.sessions, original[0])
			tt.Frame()
			if a.grid.page != 1 || a.grid.focus != 3 || a.grid.peek {
				t.Fatal("keyboard selection did not switch to the member's page")
			}
			rowMenu(t, tt, "node-08", locales.GridTitle(), locales.GridPreviousPage())
			if a.grid.page != 0 {
				t.Fatal("the session context menu could not turn the page")
			}
		})
	}
}

func TestSessionGridPagesChooserCrossPage(t *testing.T) {
	a, p, _ := dragApp(t, true, "a", "b", "c", "d")
	tt := ui.NewTester(func(c *ui.Context) { c.SetMenuPresentation(ui.PopoverMenus); a.View(c) }, 1280, 820)
	p.tt = tt
	original := slices.Clone(a.sessions)
	a.setGridLayout(1, 2)
	tt.Frame()
	revealGridHeader(t, tt, 1)
	if err := tt.Click(locales.GridReplace() + " " + paneNumber(1)); err != nil {
		t.Fatal(err)
	}
	openGridSubmenu(t, tt, locales.GridExisting())
	label := locales.GridPageCellBadge(2, 2) + " · " + original[3].label() + " · " + original[3].target()
	if err := tt.Click(label); err != nil {
		t.Fatal("could not choose a member on another page:", err)
	}
	tt.Frame()
	if a.grid.cells[0] != original[3] || a.grid.slots[3] != original[0] {
		t.Fatal("choosing a hidden member did not swap it with the current cell")
	}
}

func TestSessionGridPagesStableNamesAndSpecialRows(t *testing.T) {
	a, _, _ := dragApp(t, true, "zeta", "Alpha", "alpha", "beta")
	original := slices.Clone(a.sessions)
	original[3].Host, original[3].local = nil, true
	original[3].setName("Beta")
	a.NewTab()
	a.openPanelWindow(original[0], tabCommands)
	a.setGridLayout(1, 2)
	if !slices.Equal(a.grid.slots, []*Session{original[1], original[2], original[3], original[0]}) {
		t.Fatal("name ordering must ignore case, retain ties, include local terminals and exclude special rows")
	}
}

func TestSessionGridPagesLayoutRetainsEverySession(t *testing.T) {
	for _, count := range []int{0, 1, 3, 8, 9, 17} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			a, _ := testApp(t)
			t.Cleanup(a.CloseAll)
			for i := range count {
				demoSession(a, fmt.Sprintf("node-%02d", i), fmt.Sprintf("10.0.0.%d", i+1))
			}
			a.active = 0
			original := slices.Clone(a.sessions)
			for _, layout := range [][2]int{{2, 2}, {1, 2}, {2, 4}, {4, 2}, {2, 3}, {3, 2}, {2, 1}} {
				selected := a.current()
				a.setGridLayout(layout[0], layout[1])
				pages := max(1, (count+len(a.grid.cells)-1)/len(a.grid.cells))
				if a.grid.pageCount() != pages || !slices.Equal(a.grid.slots[:count], original) {
					t.Fatalf("layout %v dropped or reordered sessions", layout)
				}
				if selected != nil && a.current() != selected {
					t.Fatal("changing page size lost the selected session")
				}
				for page := range pages {
					a.changeGridPage(page)
					for i, s := range a.grid.cells {
						slot := page*len(a.grid.cells) + i
						if slot < count && s != original[slot] || slot >= count && s != nil {
							t.Fatalf("layout %v page %d cell %d has the wrong session", layout, page, i)
						}
					}
				}
			}
			if !slices.Equal(a.sessions, original) {
				t.Fatal("layouts or page changes modified the session list")
			}
		})
	}
}

func TestSessionGridPagesHiddenCloseDuringPeek(t *testing.T) {
	a, _, tt := dragApp(t, true, "a", "b", "c")
	hidden := a.sessions[2]
	a.setGridLayout(1, 2)
	outside := demoSession(a, "outside", "10.0.1.1")
	a.active = slices.Index(a.sessions, outside)
	tt.Frame()
	a.closeSession(hidden)
	tt.Frame()
	if !a.grid.peek || a.current() != outside || a.grid.pageCount() != 1 {
		t.Fatal("closing the last hidden page stole the unrelated single-session view")
	}
}

func TestSessionGridPagesInputAndBroadcast(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, p := testApp(t)
			p.SetLocale(lang)
			t.Cleanup(a.CloseAll)
			var sessions []*Session
			var conns []*keyConn
			for i := range 8 {
				s, conn := addTerm(t, a, fmt.Sprintf("node-%02d", i+1), fmt.Sprintf("10.0.0.%d", i+1), false)
				s.term().Feed([]byte(fmt.Sprintf("\x1b[1;32mDEMO SESSION: node-%02d\x1b[0m\r\nUbuntu 24.04 LTS  |  10.0.0.%d\r\n\r\n\x1b[1;36mroot@node-%02d:~#\x1b[0m uptime\r\n 10:32:41 up 18 days, load average: 0.12, 0.09, 0.06\r\n\x1b[1;36mroot@node-%02d:~#\x1b[0m df -h /\r\nFilesystem      Size  Used Avail Use%% Mounted on\r\n/dev/vda1        40G   12G   26G  32%% /\r\n\x1b[1;36mroot@node-%02d:~#\x1b[0m ", i+1, i+1, i+1, i+1, i+1)))
				sessions, conns = append(sessions, s), append(conns, conn)
			}
			a.active = 0
			tt := ui.NewTester(a.View, 1440, 900)
			p.tt = tt
			tt.SetLocale(lang)
			tt.SetScale(2)
			tt.SetDark(true)
			a.setGridLayout(2, 2)
			tt.Frame()
			chooseGridCommandTarget(t, tt, locales.GridCommandAll())
			wantInput := func(what, text string, first, end int) {
				t.Helper()
				for i, conn := range conns {
					want := ""
					if i >= first && i < end {
						want = text
					}
					if got := conn.sent(t, sessions[i].term()); got != want {
						t.Fatalf("%s: session %d received %q, want %q", what, i+1, got, want)
					}
				}
			}
			typeInBar(t, tt, "first-page")
			wantInput("first-page broadcast", "first-page\r", 0, 4)
			saveShot(t, tt, "session-grid-pages-1-"+lang+".png")
			chooseGridCommandTarget(t, tt, locales.GridCommandAllPages())
			if !tt.HasText(locales.GridCommandAllPagesCount(8)) {
				t.Fatal("all-pages scope does not show the full target count")
			}
			saveShot(t, tt, "session-grid-all-pages-"+lang+".png")
			if err := tt.Click(locales.GridCommandScope()); err != nil {
				t.Fatal(err)
			}
			saveShot(t, tt, "session-grid-command-scopes-"+lang+".png")
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			typeInBar(t, tt, "all-pages")
			wantInput("all-pages broadcast", "all-pages\r", 0, 8)
			a.zoomGridCell(0)
			tt.Frame()
			typeInBar(t, tt, "all-pages-zoom")
			wantInput("all-pages while zoomed", "all-pages-zoom\r", 0, 8)
			chooseGridCommandTarget(t, tt, locales.GridCommandAll())
			typeInBar(t, tt, "page-zoom")
			wantInput("visible page while zoomed", "page-zoom\r", 0, 1)
			a.zoomGridCell(0)
			tt.Frame()
			clickButton(t, tt, locales.GridNextPage())
			tt.Frame()
			if a.current() != sessions[4] || a.connSession() != sessions[4] || a.grid.commandScope != gridSendPage {
				t.Fatal("turning the page lost the active session, panel target or command scope")
			}
			tt.Type("page-keyboard")
			tt.Key(0, ui.KeyEnter)
			wantInput("keyboard after next page", "page-keyboard\r", 4, 5)
			typeInBar(t, tt, "second-page")
			wantInput("second-page broadcast", "second-page\r", 4, 8)
			saveShot(t, tt, "session-grid-pages-2-"+lang+".png")
			a.zoomGridCell(2)
			tt.Frame()
			clickButton(t, tt, locales.GridPreviousPage())
			tt.Frame()
			if a.grid.zoomed || a.grid.focus != 2 || a.current() != sessions[2] {
				t.Fatal("turning the page from zoom did not restore the grid and matching cell")
			}
			tt.Type("back-keyboard")
			tt.Key(0, ui.KeyEnter)
			wantInput("keyboard after previous page", "back-keyboard\r", 2, 3)
			for _, s := range sessions {
				if s.term() == nil || s.status != statusConnected || s.term().Text() == "" {
					t.Fatal("turning the page discarded a terminal, connection or output")
				}
			}
		})
	}
}

func TestSessionGridAllPagesTargetsFollowMembership(t *testing.T) {
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	var sessions []*Session
	var conns []*keyConn
	for i := range 4 {
		s, conn := addTerm(t, a, fmt.Sprintf("node-%d", i), fmt.Sprintf("10.0.0.%d", i+1), false)
		sessions, conns = append(sessions, s), append(conns, conn)
	}
	a.active = 0
	a.setGridLayout(1, 2)
	outside, outsideConn := addTerm(t, a, "outside", "10.0.1.1", false)
	other := a.openMainWindow(a.mainWin)
	var otherSession *Session
	var otherConn *keyConn
	a.in(other, func() { otherSession, otherConn = addTerm(t, a, "other", "10.0.2.1", false) })
	tt := ui.NewTester(a.View, 1440, 900)
	p.tt = tt
	tt.Frame()
	if a.grid.commandScope != gridSendCurrent {
		t.Fatal("a new grid must default to current-session sending")
	}
	chooseGridCommandTarget(t, tt, locales.GridCommandAllPages())
	a.sendTo.mode = targetAll
	a.active = slices.Index(a.sessions, outside)
	tt.Frame()
	typeInBar(t, tt, "peek-only")
	if !a.grid.peek || outsideConn.sent(t, outside.term()) != "peek-only\r" {
		t.Fatal("single-session viewing did not keep its own command target")
	}
	for i, conn := range conns {
		if got := conn.sent(t, sessions[i].term()); got != "" {
			t.Fatal("single-session viewing broadcast to grid members")
		}
	}
	a.changeGridPage(1)
	a.removeGridCell(0)
	a.moveToWindow(sessions[3], other)
	tt.Frame()
	if !tt.HasText(locales.GridCommandAllPagesCount(2)) || a.grid.commandScope != gridSendAllPages {
		t.Fatal("closing a page did not retain scope or update the target count")
	}
	typeInBar(t, tt, "remaining")
	for i, conn := range conns {
		want := ""
		if i < 2 {
			want = "remaining\r"
		}
		if got := conn.sent(t, sessions[i].term()); got != want {
			t.Fatalf("session %d received %q, want %q", i, got, want)
		}
	}
	if outsideConn.sent(t, outside.term()) != "" || otherConn.sent(t, otherSession.term()) != "" {
		t.Fatal("all-pages broadcast reached a non-member or another window")
	}
	// Keep live members on a later page while this page is disconnected/empty.
	a.putGridSession(1, sessions[2])
	a.setGridLayout(2, 2)
	a.putGridSession(3, sessions[1])
	a.setGridLayout(1, 2)
	a.changeGridPage(0)
	sessions[0].status, sessions[2].status = statusClosed, statusClosed
	a.focusGridCell(0, false)
	tt.Frame()
	if info, found := tt.Access(locales.CmdBarLabel()); !found || info.Disabled {
		t.Fatal("an all-pages broadcast cannot send to live members on a hidden page")
	}
	typeInBar(t, tt, "hidden-only")
	for i, conn := range conns {
		want := ""
		if i == 1 {
			want = "hidden-only\r"
		}
		if got := conn.sent(t, sessions[i].term()); got != want {
			t.Fatalf("hidden-page send: session %d received %q, want %q", i, got, want)
		}
	}
	chooseGridCommandTarget(t, tt, locales.GridCommandAll())
	if info, found := tt.Access(locales.CmdBarLabel()); !found || !info.Disabled {
		t.Fatal("visible-page sending must be disabled when only hidden pages are live")
	}
	chooseGridCommandTarget(t, tt, locales.GridCommandAllPages())
	a.closeSession(sessions[1])
	tt.Frame()
	if info, found := tt.Access(locales.CmdBarLabel()); !found || !info.Disabled {
		t.Fatal("all-pages sending is enabled with no connected members")
	}
	if a.sendTo.mode != targetAll {
		t.Fatal("grid sending changed the Commands tab's send target")
	}
	a.exitSessionGrid()
	if a.grid.commandScope != gridSendCurrent {
		t.Fatal("closing the grid did not reset the command scope")
	}
}

func TestSessionGridPagesSwapCloseAndWindowMove(t *testing.T) {
	a, _, tt := dragApp(t, true, "a", "b", "c", "d", "e")
	original := slices.Clone(a.sessions)
	a.setGridLayout(1, 2)
	a.putGridSession(0, original[4])
	if a.grid.slots[4] != original[0] || a.grid.cells[0] != original[4] {
		t.Fatal("bringing a hidden-page member into a cell did not swap across pages")
	}
	a.closeSession(original[0])
	if a.grid.pageCount() != 2 || a.grid.slot(original[0]) >= 0 || a.current() != original[4] {
		t.Fatal("closing the last hidden-page member left an empty page or stole selection")
	}
	other := a.openMainWindow(a.mainWin)
	a.moveToWindow(original[2], other)
	if a.grid.slot(original[2]) >= 0 || a.winOf(original[2]) != other || original[2].status != statusConnected {
		t.Fatal("moving a hidden-page member left a stale reference or disconnected it")
	}
	a.changeGridPage(1)
	a.closeSession(original[3])
	tt.Frame()
	if a.grid.pageCount() != 1 || a.grid.page != 0 || a.current() == nil || a.grid.peek {
		t.Fatal("closing the last member on the current page did not return to a surviving page")
	}
}

func TestSessionGridPagesLateCredentials(t *testing.T) {
	for _, finish := range []string{"return", "close", "exit"} {
		t.Run(finish, func(t *testing.T) {
			a, p, _ := dragApp(t, true, "a", "b", "c", "d")
			a.setGridLayout(2, 2)
			h := &config.Host{ID: config.NewHostID(), Name: "late-page-secret", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthPassword, NoMonitor: true}
			a.hosts.Add(h)
			p.put(loginSecretKey(h), "stored")
			gate := make(chan struct{})
			p.gate = gate
			released := false
			t.Cleanup(func() {
				if !released {
					close(gate)
				}
			})
			a.openGridHost(3, h)
			tab := a.current()
			p.until(t, "blocked credentials", func() bool { return p.atGate() > 0 })
			a.setGridLayout(1, 2)
			if a.grid.page != 1 || a.grid.slot(tab) != 3 || !a.isOpen(tab) {
				t.Fatal("shrinking the grid discarded a pending connection")
			}
			a.changeGridPage(0)
			selected := a.current()
			switch finish {
			case "close":
				a.closeSession(tab)
			case "exit":
				a.exitSessionGrid()
			}
			close(gate)
			released = true
			p.until(t, "returned credentials", func() bool { return !a.unread(loginNeed(h, h)) })
			if finish == "return" {
				if tab.Host != h || a.grid.slot(tab) != 3 || a.grid.page != 0 || a.grid.peek {
					t.Fatal("late credentials did not fill the retained hidden page")
				}
			} else if a.isOpen(tab) || tab.Host != nil {
				t.Fatal("late credentials revived an abandoned hidden-page connection")
			}
			if a.current() != selected {
				t.Fatal("hidden-page credentials stole the user's newer selection")
			}
		})
	}
}
