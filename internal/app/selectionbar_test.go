package app

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// barButtons are the names of the selection toolbar's buttons.
func barButtons() []string {
	return []string{locales.Copy(), locales.SelectionPaste(), locales.SelectionFind()}
}

// barBox is the selection toolbar the window shows, if any.
func barBox(tt *ui.Tester) (ui.Rect, bool) {
	info, ok := tt.AccessByRole(ui.RoleToolbar, locales.SelectionToolbar())
	return info.Bounds, ok
}

// wantBar fails unless the toolbar shows, or does not, as want says.
func wantBar(t *testing.T, tt *ui.Tester, want bool, when string) {
	t.Helper()
	tt.Frame() // what the terminal's refresh told shows with the next frame
	if _, ok := barBox(tt); ok != want {
		t.Fatalf("%s: the toolbar shows %v, want %v", when, ok, want)
	}
}

// clickBar clicks the toolbar's button named name.
func clickBar(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	bar, ok := barBox(tt)
	if !ok {
		t.Fatal("no toolbar")
	}
	for _, info := range tt.AccessAll() {
		r := info.Bounds
		if info.Name == name && info.Role == ui.RoleButton && r.X >= bar.X && r.Y >= bar.Y && r.X+r.W <= bar.X+bar.W && r.Y+r.H <= bar.Y+bar.H {
			tt.ClickAt(pt(r.X+r.W/2, r.Y+r.H/2))
			return
		}
	}
	t.Fatalf("no button %q", name)
}

// cellPoint is where on the window the cell (col, row) of p's terminal
// is, at fx of its width.
func cellPoint(p *pane, col, row int, fx float32) ui.Point {
	view := p.selection.box.Bounds()
	end := p.selection.last.End // some cell, once something was selected
	if end.W == 0 {
		cols, rows := p.term.Size()
		end = ui.Rect{W: view.W / (float32(cols) + 0.5), H: view.H / (float32(rows) + 0.5)}
	}
	ox, oy := math.Mod(float64(end.X), float64(end.W)), math.Mod(float64(end.Y), float64(end.H))
	return pt(view.X+float32(ox)+(float32(col)+fx)*end.W, view.Y+float32(oy)+(float32(row)+0.5)*end.H)
}

// selectCells drags over the cells from (c0, r0) to (c1, r1) of p's
// terminal, both selected, as a slow hand does: the terminal takes two
// presses in a row at one place for a double click.
func selectCells(t *testing.T, tt *ui.Tester, p *pane, c0, r0, c1, r1 int) {
	t.Helper()
	// Once to learn the size of a cell, and once for good.
	for range 2 {
		from, to := cellPoint(p, c0, r0, 0.1), cellPoint(p, c1, r1, 0.9)
		if c1 < c0 && r1 == r0 || r1 < r0 {
			from, to = cellPoint(p, c0, r0, 0.9), cellPoint(p, c1, r1, 0.1)
		}
		tt.ClickAt(cellPoint(p, 0, max(r0, r1)+3, 0.5)) // elsewhere
		tt.Press(from, 0)
		tt.MoveTo(to)
		tt.Release(to)
		tt.Frame()
	}
}

// selectShown selects what as it shows on the last line of p's screen
// holding it, dragging back from its end with back.
func selectShown(t *testing.T, tt *ui.Tester, p *pane, what string, back bool) {
	t.Helper()
	lines := strings.Split(p.term.Text(), "\n")
	if _, rows := p.term.Size(); len(lines) > rows {
		lines = lines[len(lines)-rows:] // without the scrollback
	}
	for row := len(lines) - 1; row >= 0; row-- {
		if col := strings.Index(lines[row], what); col >= 0 {
			c0, c1 := col, col+len(what)-1
			if back {
				c0, c1 = c1, c0
			}
			selectCells(t, tt, p, c0, row, c1, row)
			if got := p.term.Selection().Text; got != what {
				t.Fatalf("selected %q, want %q", got, what)
			}
			return
		}
	}
	t.Fatalf("no %q on the screen", what)
}

// The toolbar's buttons: Copy leaves the selection and the keyboard where
// they are, Paste types the text at the prompt and not into the
// clipboard, and Find opens the find bar on it.
func TestSelectionToolbar(t *testing.T) {
	_, p, s, conn, tt := findTerm(t)
	term, pane := s.term(), s.pane()
	tt.SetClipboard("untouched")
	wantBar(t, tt, false, "with nothing selected")

	selectShown(t, tt, pane, "needle in a", false)
	wantBar(t, tt, true, "after a drag")
	for _, name := range barButtons() {
		if _, ok := tt.AccessNamed(name); !ok {
			t.Errorf("no button %q", name)
		}
	}
	if tt.Clipboard() != "untouched" {
		t.Errorf("selecting copied %q", tt.Clipboard())
	}
	clickBar(t, tt, locales.Copy())
	wantBar(t, tt, false, "after Copy")
	if tt.Clipboard() != "needle in a" || !term.Selection().Selected {
		t.Errorf("Copy: clipboard %q, selection %+v", tt.Clipboard(), term.Selection())
	}
	if got := conn.sent(t, term); got != "" {
		t.Errorf("Copy sent %q", got)
	}
	tt.Type("x")
	if got := conn.sent(t, term); got != "x" {
		t.Errorf("typing after Copy sent %q: the keyboard left the terminal", got)
	}

	// Backwards too.
	tt.SetClipboard("untouched")
	selectShown(t, tt, pane, "haystack", true)
	clickBar(t, tt, locales.SelectionPaste())
	wantBar(t, tt, false, "after Paste")
	if got := conn.sent(t, term); got != "haystack" {
		t.Errorf("Paste sent %q", got)
	}
	if tt.Clipboard() != "untouched" || term.Selection().Selected {
		t.Errorf("Paste: clipboard %q, selection %+v", tt.Clipboard(), term.Selection())
	}
	tt.Key(0, ui.KeyEnter)
	if got := conn.sent(t, term); got != "\r" {
		t.Errorf("Enter after Paste sent %q", got)
	}

	// Several lines, as one paste to a program that asks for it so, and
	// no Enter after the last.
	term.Feed([]byte("\x1b[?2004h"))
	selectCells(t, tt, pane, 2, 1, 3, 2)
	text := term.Selection().Text
	if !strings.Contains(text, "\n") {
		t.Fatalf("one line selected: %q", text)
	}
	clickBar(t, tt, locales.SelectionPaste())
	if got, want := conn.sent(t, term), "\x1b[200~"+text+"\x1b[201~"; got != want {
		t.Errorf("a paste of lines sent %q, want %q", got, want)
	}
	term.Feed([]byte("\x1b[?2004l"))

	// Find: the first line, looked for at once.
	first, _, _ := strings.Cut(text, "\n")
	selectCells(t, tt, pane, 2, 1, 3, 2)
	clickBar(t, tt, locales.SelectionFind())
	wantBar(t, tt, false, "after Find")
	if !pane.find.open || pane.find.query != first || term.Selection().Selected {
		t.Errorf("Find: %+v, want %q; selection %+v", pane.find, first, term.Selection())
	}
	selectShown(t, tt, pane, "needle", false)
	clickBar(t, tt, locales.SelectionFind()) // with the bar open already
	p.until(t, "the matches", func() bool {
		st := term.SearchStatus()
		return st.Text == "needle" && !st.Searching && st.Total == 4
	})
	tt.Frame()
	if !tt.HasText("1 of 4") {
		t.Errorf("no count; texts %q", tt.Texts())
	}
	if got := conn.sent(t, term); got != "" {
		t.Errorf("Find sent %q", got)
	}
	tt.Type("zz")
	if got := conn.sent(t, term); got != "" || pane.find.query != "zz" {
		t.Errorf("typing after Find: query %q, sent %q", pane.find.query, got)
	}
}

// The toolbar leaves at whatever the user does next, and as the selection
// changes; only another selection by the pointer brings it back.
func TestSelectionToolbarHides(t *testing.T) {
	a, _, s, conn, tt := findTerm(t)
	term, pane := s.term(), s.pane()
	fill := strings.Repeat("filler\r\n", 60)
	term.Feed([]byte(fill + "path /etc/nginx here\r\n" + strings.Repeat("filler\r\n", 12) + "$ "))
	tt.Frame()
	middle := func() ui.Point { return cellPoint(pane, 40, 5, 0.5) }
	cases := []struct {
		name string
		do   func()
		sent string
		// gone says that the selection goes as well.
		gone bool
	}{
		{"typing", func() { tt.Type("a") }, "a", true},
		{"Enter", func() { tt.Key(0, ui.KeyEnter) }, "\r", true},
		{"Escape", func() { tt.Key(0, ui.KeyEscape) }, "\x1b", true},
		{"the copy key", func() { tt.Key(terminalCopyKey(a)) }, "", false},
		{"a click in the terminal", func() { tt.ClickAt(middle()) }, "", true},
		{"a click in the sidebar", func() { tt.ClickAt(pt(100, 700)) }, "", false},
		{"a click on the command bar", func() { focusBar(t, tt) }, "", false},
		{"a right click", func() { tt.RightClickAt(middle()); tt.CloseMenu() }, "", false},
		{"the wheel", func() { tt.Wheel(middle(), 0, -120, false, 0) }, "", false},
		{"the wheel on the toolbar", func() {
			bar, _ := barBox(tt)
			tt.Wheel(pt(bar.X+20, bar.Y+10), 0, -120, false, 0)
		}, "", false},
		{"output that scrolls", func() { term.Feed([]byte(strings.Repeat("new\r\n", 5))) }, "", false},
		{"a full-screen program", func() { term.Feed([]byte("\x1b[?1049h")) }, "", true},
		{"the selection let go of", func() { term.ClearSelection() }, "", true},
		{"Select All", func() { tt.Key(terminalSelectAllModifier(), ui.KeyA) }, "", false},
		{"the window made smaller", func() { tt.Resize(700, 500) }, "", false},
		{"another session", func() { a.active = 1; a.changed(); tt.Frame(); a.active = 0; a.changed() }, "", false},
		{"full screen", func() { a.setFullScreen(true); a.changed(); tt.Frame(); a.setFullScreen(false); a.changed() }, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tt.Resize(1280, 820)
			term.Feed([]byte("\r\n" + fill + "path /etc/nginx here\r\n" + strings.Repeat("filler\r\n", 12) + "$ "))
			tt.ClickAt(middle())
			tt.Key(0, ui.KeyEnter) // down to the prompt
			tt.Frame()
			selectShown(t, tt, pane, "/etc/nginx", false)
			wantBar(t, tt, true, "before")
			conn.sent(t, term)
			tc.do()
			tt.Frame()
			tt.Frame()
			wantBar(t, tt, false, "after")
			if got := conn.sent(t, term); got != tc.sent {
				t.Errorf("sent %q, want %q", got, tc.sent)
			}
			if got := !term.Selection().Selected; got != tc.gone {
				t.Errorf("the selection gone %v, want %v", got, tc.gone)
			}
			// Going back to it does not bring the toolbar back.
			tt.Wheel(middle(), 0, 120, false, 0)
			tt.Frame()
			wantBar(t, tt, false, "scrolling back")
		})
	}
}

// Select All, blanks and a click select nothing the toolbar is for; a
// double click does.
func TestSelectionToolbarShowsForPointer(t *testing.T) {
	_, _, s, _, tt := findTerm(t)
	pane := s.pane()
	tt.Key(terminalSelectAllModifier(), ui.KeyA)
	tt.Frame()
	if !s.term().Selection().Selected {
		t.Fatal("Select All selected nothing")
	}
	wantBar(t, tt, false, "after Select All")
	selectCells(t, tt, pane, 50, 8, 60, 8)
	wantBar(t, tt, false, "after selecting blanks")

	at := cellPoint(pane, 5, 1, 0.5)
	tt.Press(at, 0)
	wantBar(t, tt, false, "at a press")
	tt.Release(at)
	wantBar(t, tt, false, "after a click")
	tt.Press(at, 0)
	wantBar(t, tt, false, "while a double click is held")
	tt.Release(at)
	tt.Frame()
	if got := s.term().Selection().Text; got != "needle" {
		t.Fatalf("a double click selected %q", got)
	}
	wantBar(t, tt, true, "after a double click")

	// Not while the drag goes on.
	from, to := cellPoint(pane, 1, 4, 0.1), cellPoint(pane, 8, 4, 0.9)
	tt.Press(from, 0)
	tt.MoveTo(to)
	tt.Frame()
	wantBar(t, tt, false, "in a drag")
	tt.Release(to)
	tt.Frame()
	wantBar(t, tt, true, "at its end")
}

// Where the toolbar goes: by the end of the selection, in the view
// whatever its size, and off the find bar.
func TestPlaceSelectionBar(t *testing.T) {
	const w, h, bw, bh, off = 800, 400, selectionBarW, selectionBarH, selectionBarOff
	cell := func(x, y float32) selectionSpot { return selectionSpot{end: ui.Rect{X: x, Y: y, W: 8, H: 18}} }
	up := func(s selectionSpot) selectionSpot { s.up = true; return s }
	find := ui.Rect{X: 324, Y: 0, W: 460, H: 40}
	for _, tc := range []struct {
		name string
		w, h float32
		at   selectionSpot
		find ui.Rect
		x, y float32
		ok   bool
	}{
		{"under the end", w, h, cell(400, 100), ui.Rect{}, 408 - bw, 118 + off, true},
		{"at the left edge", w, h, cell(0, 100), ui.Rect{}, 0, 118 + off, true},
		{"at the right edge", w, h, cell(792, 100), ui.Rect{}, w - bw, 118 + off, true},
		{"at the bottom", w, h, cell(400, 380), ui.Rect{}, 408 - bw, 380 - off - bh, true},
		{"dragged up", w, h, up(cell(400, 100)), ui.Rect{}, 408 - bw, 100 - off - bh, true},
		{"dragged up to the top", w, h, up(cell(400, 0)), ui.Rect{}, 408 - bw, 18 + off, true},
		{"by the find bar", w, h, cell(600, 0), find, 608 - bw, find.H + off, true},
		{"over the find bar, dragged up", w, h, up(cell(600, 54)), find, 608 - bw, 72 + off, true},
		{"left of the find bar", w, h, cell(200, 0), find, 208 - bw, 18 + off, true},
		{"a low view", 300, 50, cell(100, 18), ui.Rect{}, 108 - bw, 6, true},
		{"a low view with the find bar", 800, 50, cell(600, 18), find, find.X - off - bw, 0, false},
		{"a view as large as the toolbar", bw, bh, cell(0, 0), ui.Rect{}, 0, 0, true},
		{"a view too narrow", bw - 1, 200, cell(0, 0), ui.Rect{}, 0, 0, false},
	} {
		x, y, ok := placeSelectionBar(tc.w, tc.h, tc.at, tc.find)
		if ok != tc.ok || ok && (x != tc.x || y != tc.y) {
			t.Errorf("%s: %v, %v, %v; want %v, %v, %v", tc.name, x, y, ok, tc.x, tc.y, tc.ok)
		}
	}
	// Anywhere a selection can end, it stays inside and off the find bar.
	for x := float32(0); x < w; x += 8 {
		for y := float32(0); y+18 <= h; y += 18 {
			for _, spot := range []selectionSpot{cell(x, y), up(cell(x, y))} {
				bx, by, ok := placeSelectionBar(w, h, spot, find)
				if !ok || bx < 0 || by < 0 || bx+bw > w || by+bh > h || by < find.H && bx+bw > find.X && bx < find.X+find.W {
					t.Fatalf("%+v: at %v, %v, %v", spot, bx, by, ok)
				}
			}
		}
	}
}

// In the window the toolbar stays inside the terminal at its corners, and
// under the find bar.
func TestSelectionToolbarInView(t *testing.T) {
	a, _, s, _, tt := findTerm(t)
	term, pane := s.term(), s.pane()
	cols, rows := term.Size()
	term.Feed([]byte("\x1b[2J\x1b[H" + strings.Repeat("m", cols*rows-1)))
	tt.Frame()
	inside := func(when string) ui.Rect {
		t.Helper()
		wantBar(t, tt, true, when)
		bar, ok := barBox(tt)
		view := pane.selection.box.Bounds()
		if !ok || bar.X < view.X || bar.Y < view.Y || bar.X+bar.W > view.X+view.W+0.01 || bar.Y+bar.H > view.Y+view.H+0.01 {
			t.Fatalf("%s: toolbar %+v %v, view %+v", when, bar, ok, view)
		}
		if bar.W != selectionBarW || bar.H != selectionBarH {
			t.Errorf("%s: %v×%v, want %v×%v", when, bar.W, bar.H, selectionBarW, selectionBarH)
		}
		return bar
	}
	drag := func(c0, r0, c1, r1 int) {
		t.Helper()
		from, to := cellPoint(pane, c0, r0, 0.1), cellPoint(pane, c1, r1, 0.9)
		if c1 < c0 {
			from, to = cellPoint(pane, c0, r0, 0.9), cellPoint(pane, c1, r1, 0.1)
		}
		tt.Press(from, 0)
		tt.MoveTo(to)
		tt.Release(to)
		tt.Frame()
	}
	drag(20, 5, 30, 5)
	first := inside("in the middle")
	if end := pane.selection.last.End; first.Y != pane.selection.box.Bounds().Y+end.Y+end.H+selectionBarOff {
		t.Errorf("at %+v, the selection ends at %+v", first, end)
	}
	drag(5, 0, 0, 0)
	inside("at the top left")
	drag(cols-6, 0, cols-1, 0)
	inside("at the top right")
	drag(5, rows-1, 0, rows-1)
	inside("at the bottom left")
	drag(cols-6, rows-1, cols-1, rows-1)
	inside("at the bottom right")

	press(tt, a, scFind)
	find := pane.find.box.Bounds()
	at := pt(find.X+find.W/2, find.Y+find.H+1)
	tt.Press(at, 0)
	tt.MoveTo(pt(at.X+60, at.Y))
	tt.Release(pt(at.X+60, at.Y))
	tt.Frame()
	if bar := inside("by the find bar"); bar.Y < find.Y+find.H && bar.X+bar.W > find.X {
		t.Errorf("toolbar %+v over the find bar %+v", bar, find)
	}
}

// The setting, on unless settings.json says false, takes effect in open
// terminals at once, and with copy on select on the toolbar still shows.
func TestSelectionToolbarSetting(t *testing.T) {
	a, p, s, _, tt := findTerm(t)
	pane := s.pane()
	page := openMousePage(t, a, p)
	selectShown(t, tt, pane, "haystack", false)
	wantBar(t, tt, true, "by default")
	if err := page.Click(locales.OptionSelectionToolbar()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wantBar(t, tt, false, "as it is turned off")
	if got := config.LoadSettings(); !bool(got.NoSelectionToolbar) {
		t.Error("turning it off was not saved")
	}
	selectShown(t, tt, pane, "needle", false)
	wantBar(t, tt, false, "turned off")
	if err := page.Click(locales.OptionSelectionToolbar()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wantBar(t, tt, false, "turned on, for the selection there")
	if err := page.Click(locales.OptionCopyOnSelect()); err != nil {
		t.Fatal(err)
	}
	selectShown(t, tt, pane, "haystack", false)
	wantBar(t, tt, true, "with copy on select")
	if tt.Clipboard() != "haystack" {
		t.Errorf("copied %q", tt.Clipboard())
	}
}

// Each pane of a split has a toolbar of its own, one at a time in the
// window, and the panes still drag by their grips.
func TestSelectionToolbarInPanes(t *testing.T) {
	a, p, s, tt, srv := paneHost(t, followHome(t), false)
	press(tt, a, scSplitRight)
	untilPanes(t, p, s, 2)
	ps := s.panes.panes()
	for i, q := range ps {
		q.term.Feed([]byte("\r\nselect-" + string(rune('a'+i)) + " this\r\n"))
	}
	tt.Frame()
	selectShown(t, tt, ps[0], "select-a", false)
	wantBar(t, tt, true, "in the first pane")
	bar, ok := barBox(tt)
	view := ps[0].selection.box.Bounds()
	if !ok || bar.X < view.X || bar.X+bar.W > view.X+view.W {
		t.Fatalf("toolbar %+v %v, pane %+v", bar, ok, view)
	}
	selectShown(t, tt, ps[1], "select-b", false)
	if ps[0].selection.shown() || !ps[1].selection.shown() || s.panes.focus != ps[1] {
		t.Fatal("the toolbar did not go to the pane selected in")
	}
	press(tt, a, scFocusPaneLeft)
	wantBar(t, tt, false, "with another pane focused")
	if s.panes.focus != ps[0] {
		t.Fatal("the pane key did not reach the window")
	}
	selectShown(t, tt, ps[1], "select-b", false)
	clickBar(t, tt, locales.SelectionPaste())
	untilInput(t, p, srv, "", "select-b")

	// The grip, with the toolbar shown.
	selectShown(t, tt, ps[1], "select-b", false)
	wantBar(t, tt, true, "again")
	x, y := paneSpot(t, a, tt, s, ps[0], 0.1, 0.5)
	dragGrip(t, a, tt, s, ps[1], x, y)
	tt.Release(pt(x, y))
	tt.Frame()
	names := map[*pane]string{ps[0]: "1", ps[1]: "2"}
	if got := shape(s.panes.root, names); got != "r(2,1)" {
		t.Errorf("dragging the pane made %s", got)
	}
	wantBar(t, tt, false, "after dragging the pane")

	// Reconnecting puts other terminals in the panes.
	selectShown(t, tt, ps[1], "select-b", false)
	a.reconnect(s)
	a.changed()
	p.until(t, "the reconnection", func() bool { return s.status == statusConnected })
	tt.Frame()
	wantBar(t, tt, false, "after reconnecting")
}

// A terminal on this computer has the toolbar too.
func TestSelectionToolbarLocal(t *testing.T) {
	a, p, tt := localApp(t, `sh -c 'echo; echo pick-this one; exec cat'`)
	a.openLocal(nil)
	a.changed()
	s := a.current()
	untilScreen(t, p, s, "pick-this")
	tt.Frame()
	selectShown(t, tt, s.pane(), "pick-this", false)
	tt.SetClipboard("")
	clickBar(t, tt, locales.Copy())
	if tt.Clipboard() != "pick-this" {
		t.Errorf("copied %q", tt.Clipboard())
	}
}

func TestSelectionToolbarScreenshots(t *testing.T) {
	dir := os.Getenv("SHOT_DIR")
	if dir == "" {
		t.Skip("SHOT_DIR is not set")
	}
	a, p, s, _, tt := findTerm(t)
	s.term().Feed([]byte("\x1b[2J\x1b[H\x1b[32mroot@debian13\x1b[0m:~# systemctl status nginx\r\n" +
		"● nginx.service - A high performance web server\r\n" +
		"     Loaded: loaded (/usr/lib/systemd/system/nginx.service; enabled)\r\n" +
		"     Active: active (running) since Thu 2026-12-10 09:12:44 CST\r\n" +
		"       Docs: man:nginx(8)\r\n   Main PID: 812 (nginx)\r\n\x1b[32mroot@debian13\x1b[0m:~# "))
	page := openMousePage(t, a, p)
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, look := range []config.Appearance{config.AppearanceLight, config.AppearanceDark} {
			name := lang + "-" + string(look) + ".png"
			a.setLanguage(lang)
			a.setAppearance(look)
			tt.SetDark(look == config.AppearanceDark)
			page.SetDark(look == config.AppearanceDark)
			a.changed()
			selectShown(t, tt, s.pane(), "/usr/lib/systemd/system/nginx.service", false)
			bar, ok := barBox(tt)
			if !ok {
				t.Fatal("no toolbar")
			}
			tt.MoveTo(pt(bar.X+18, bar.Y+17))
			tt.Advance(2e9) // its tooltip
			tt.Frame()
			saveShot(t, tt, "toolbar-"+name)
			view := s.pane().selection.box.Bounds()
			cropShot(t, filepath.Join(dir, "toolbar-"+name), filepath.Join(dir, "toolbar-close-"+name), view.X-6, view.Y-4, 640, 190, 1280)
			page.Frame()
			saveShot(t, page, "options-mouse-"+name)
		}
	}
}

// cropShot writes the part of the window at (x, y), w×h, of the picture
// from, of a window width DIPs wide, to a file of its own.
func cropShot(t *testing.T, from, to string, x, y, w, h, width float32) {
	t.Helper()
	f, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	k := float32(img.Bounds().Dx()) / width
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	part := img.(interface {
		SubImage(r image.Rectangle) image.Image
	}).SubImage(image.Rect(int(x*k), int(y*k), int((x+w)*k), int((y+h)*k)))
	if err := png.Encode(out, part); err != nil {
		t.Fatal(err)
	}
}

// terminalCopyKey is the key that copies in a terminal.
func terminalCopyKey(a *App) (ui.Modifiers, ui.Key) {
	k := a.shortcut(scCopy)
	return k.Mods, k.Key
}
