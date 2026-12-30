package app

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The session list drags its rows itself rather than with the list's
// Reorder, which tells the app nothing of a row let go past the window's
// edge: a session row drags a sessionDrag (Element.Drag), the list takes
// it (OnDrop) and moves the row where the pointer let it go, showing
// where with a line while it is dragged over the list, and a row let go
// over nothing tells where (OnDragMissed). Let go outside its window,
// a session moves to the main window under the pointer, at the end of its
// list, or to a new window opened there, as a tab dragged out of Chrome
// (dropOutside). MyGo scrolls the list as a drag nears its top or bottom,
// as it does any scroll container.
//
// The row then takes the press from the list, whose rows choose on a
// click no more: the row chooses its session itself (chooseRow).

// sessionDrag is a session row being dragged, or a new tab's.
type sessionDrag struct{ s *Session }

// listDrop is what a window's session list knows of its rows, for the row
// dragged over it.
type listDrop struct {
	a *App
	// rows are the elements of the rows made, those in view.
	rows map[*Session]ui.Element
	// to is the row before which the row dragged over the list would go,
	// the number of rows for the end, -1 while none is dragged over it.
	to int
}

func newListDrop(a *App) *listDrop {
	return &listDrop{a: a, rows: map[*Session]ui.Element{}, to: -1}
}

// dropInset is how far right and down of the new window's content corner
// the pointer is, when a session let go outside every window opens one
// there: about where the left panel's first line is.
const dropInset = 24

// place takes row, the row of s in the list being made, and paints the
// line over it while a row dragged over the list would go before it, or
// after it for the last row.
func (d *listDrop) place(row ui.Element, s *Session) {
	d.rows[s] = row
	ui.OnCleanup(func() {
		if d.rows[s] == row {
			delete(d.rows, s)
		}
	})
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		i, n := slices.Index(d.a.sessions, s), len(d.a.sessions)
		y := r.Y
		switch {
		case d.to < 0 || i < 0:
			return
		case d.to == i:
		case d.to == n && i == n-1:
			y = r.Y + r.H
		default:
			return
		}
		// As the line of MyGo's own lists: a dot at the start.
		p.Fill(ui.Rect{X: r.X + 4, Y: y - 1, W: r.W - 4, H: 2}, style.Palette.Accent, 1)
		p.Fill(ui.Rect{X: r.X, Y: y - 4, W: 8, H: 8}, style.Palette.Accent, 4)
	})
}

// show has the line show before the row to, or no line for -1.
func (d *listDrop) show(to int) {
	if d.to == to {
		return
	}
	d.to = to
	for _, row := range d.rows {
		row.Repaint()
	}
}

// dragRow makes the row of s, a session or a new tab, drag it. While
// it is dragged, where it was shows faintly, and its copy following the
// pointer has the row's background. Let go over nothing, it moves to
// another window (dropOutside). The row being renamed does not drag: a
// press in its field selects text.
func (a *App) dragRow(row ui.Element, s *Session, active func() bool) {
	c := ui.Current()
	dragged := ui.NewSignal(false)
	row.DragFrom(func() any {
		if a.renaming(s) {
			return nil
		}
		return sessionDrag{s}
	}).OnDragging(dragged.Set).
		OnDragMissed(a.onWith(func(at ui.Point) {
			size := c.Size().Peek()
			a.dropOutside(a.mainWin, s, at, size.Width, size.Height)
		}))
	row.Style(style.Opacity(func() float32 {
		if dragged.Get() {
			return 0.4
		}
		return 1
	}))
	ui.Watch(active, func(on, _ bool) {
		if on {
			row.DragLook(style.Opacity(1), style.Background(style.Palette.Accent))
		} else {
			row.DragLook(style.Opacity(1), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		}
	})
}

// onto has list, the session list, take the rows dragged over it: a row
// dropped goes to the place the pointer let it go, which a line shows
// meanwhile.
func (d *listDrop) onto(list ui.Element) {
	a := d.a
	list.OnDragMove(func(v sessionDrag, at ui.Point) {
		if slices.Contains(a.sessions, v.s) {
			d.show(d.at(at.Y))
		}
	}).OnDragOver(func(v sessionDrag, over bool) {
		if !over {
			d.show(-1)
		}
	}).OnDrop(func(v sessionDrag, at ui.Point) {
		d.show(-1)
		if i := slices.Index(a.sessions, v.s); i >= 0 {
			a.moveSessions([]int{i}, d.at(at.Y))
			a.changed()
		}
	})
}

// at is the row before which a row let go at y in the window goes: the
// first row whose middle is below y, else the one after the last row
// above it, as MyGo's lists have it; and below a panel row rather than
// between it and its session, as moveSessions moves it.
func (d *listDrop) at(y float32) int {
	sessions := d.a.sessions
	n := len(sessions)
	to, below := -1, -1
	for s, row := range d.rows {
		i, r := slices.Index(sessions, s), row.Bounds()
		if r.H <= 0 || i < 0 {
			continue
		}
		if y < r.Y+r.H/2 {
			if to < 0 || i < to {
				to = i
			}
		} else if i > below {
			below = i
		}
	}
	if to < 0 {
		to = min(below+1, n)
		if below < 0 {
			to = n
		}
	}
	if to < n && sessions[to].isPanelTab() {
		to++
	}
	return to
}

// dropOutside moves s, whose row in the main window win was let go over
// no element taking it at the point at of win, of size w by h, to
// another window: the main window under the pointer, at the end of its
// list, or a new one with its content's corner near the pointer. A row
// let go inside win, its title bar included, moves nothing, nor does a
// new tab's, which does not leave its window, nor the only session of a
// window after the first let go over no window: it would only make that
// window again. Where the system does not tell where windows are
// (Wayland), a row let go outside win makes a new window, which the
// system places.
func (a *App) dropOutside(win *mainWin, s *Session, at ui.Point, w, h float32) {
	if a.winOf(s) != win || !canMoveToWindow(s) {
		return
	}
	frame, content, ok := a.plat.WindowBounds(win.kind)
	if !ok {
		if at.X >= 0 && at.Y >= 0 && at.X < w && at.Y < h || a.onlyRowOf(win, s) {
			return
		}
		a.moveToWindow(s, nil)
		return
	}
	p := ui.Point{X: content.X + at.X, Y: content.Y + at.Y}
	if rectHas(frame, p) {
		return
	}
	// The main windows front to back: the first under the pointer takes
	// it. Other windows, as the options or a panel's, take nothing.
	for _, k := range a.plat.WindowOrder() {
		to := a.mainWinOfKind(k)
		if to == nil {
			continue
		}
		if f, _, ok := a.plat.WindowBounds(k); ok && rectHas(f, p) {
			if to != win {
				a.moveToWindow(s, to)
			}
			return
		}
	}
	if a.onlyRowOf(win, s) {
		return
	}
	a.moveToWindowAt(s, nil, &ui.Point{X: p.X - dropInset, Y: p.Y - dropInset})
}

// onlyRowOf tells whether s, with its panel row, is all the main window
// w has, w not being the first.
func (a *App) onlyRowOf(w *mainWin, s *Session) bool {
	if w == a.wins[0] {
		return false
	}
	p := a.panelRowOf(s)
	return !slices.ContainsFunc(w.sessions, func(r *Session) bool { return r != s && r != p })
}

// mainWinOfKind is the open main window of kind, nil for none.
func (a *App) mainWinOfKind(kind WindowKind) *mainWin {
	for _, w := range a.wins {
		if w.kind == kind {
			return w
		}
	}
	return nil
}

// rectHas tells whether p is in r.
func rectHas(r ui.Rect, p ui.Point) bool {
	return p.X >= r.X && p.Y >= r.Y && p.X < r.X+r.W && p.Y < r.Y+r.H
}

// chooseRow chooses the row of s in the session list, as a click on it
// does, and gives the list the keyboard: the row drags its session, so
// the press is the row's, not the list's (dragRow).
func (a *App) chooseRow(s *Session) {
	i := slices.Index(a.sessions, s)
	if i < 0 {
		return
	}
	a.active = i
	if a.sessList != nil && !a.sessList.FocusWithin() {
		a.sessList.Focus()
	}
}
