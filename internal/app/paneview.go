package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/icons"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// The panes' limits: a divider's drag leaves each pane at least this
// many DIPs, so that none can be dragged away.
var (
	paneLimitsRight = splitLimits{first: 120, second: 120, percent: true}
	paneLimitsDown  = splitLimits{first: 60, second: 60, vertical: true, percent: true}
)

// paneDim is the veil over the panes without the focus, while a session
// shows several.
var paneDim = style.RGBA(0, 0, 0, 0.22)

// paneBorder is how wide the focused pane's border is.
const paneBorder = 2

// connectionProbeTimeout is how long a pane whose shell ended waits to
// hear that the connection lives, before it takes the connection for
// lost; tests shorten it.
var connectionProbeTimeout = 10 * time.Second

// canSplit tells whether s's focused pane can split: a session whose
// shell runs.
func canSplit(s *Session) bool {
	return s != nil && !s.isNewTab() && s.status == statusConnected && s.term() != nil
}

// splitPane opens a new pane beside s's focused pane, as dir says, and
// focuses it: another shell on the session's connection, with the
// settings of the first, or another run of a local terminal's program.
// The pane comes once the shell is there; a shell the server refuses, as
// past its MaxSessions, adds nothing, and a toast says why.
func (a *App) splitPane(s *Session, dir splitDir) {
	if !canSplit(s) {
		return
	}
	at, p := s.pane(), newPane()
	if s.isLocal() {
		term, err := a.openLocalPane(s, p)
		a.paneOpened(s, at, p, dir, nil, shellSpec{}, term, nil, err)
		return
	}
	client, spec, ctx := s.client, a.shellSpec(s.Host), s.ctx
	go func() {
		term, conn, err := a.openPaneShell(ctx, s, p, client, spec, nil)
		stopDisposal := disposeCanceledTerminals(ctx, []*terminal.Terminal{term})
		a.post(func() {
			if !stopDisposal() || ctx.Err() != nil {
				if term != nil {
					term.Close()
				}
				return
			}
			a.paneOpened(s, at, p, dir, client, spec, term, conn, err)
		})
	}()
}

// paneOpened puts p beside at, as splitPane asked, now that its shell on
// client opened (term) or failed (err). A session that closed or
// reconnected meanwhile does not take it.
func (a *App) paneOpened(s *Session, at, p *pane, dir splitDir, client *ssh.Client, spec shellSpec, term *terminal.Terminal, conn *paneConn, err error) {
	if err != nil {
		a.inWindowOf(s, func() { a.notify(paneError(err)) })
		return
	}
	if !a.isOpen(s) || s.status != statusConnected || s.client != client || s.pane() == nil {
		term.Close()
		return
	}
	if !s.panes.has(at) { // closed meanwhile
		at = s.pane()
	}
	s.panes.insert(at, p, dir, false)
	p.term, p.conn = term, conn
	s.panes.focus, s.panes.zoomed, s.panes.refocus = p, false, true
	s.panes.opened(p)
	if !s.isLocal() {
		a.startPane(s, p, spec, true)
		conn.start()
	}
}

// paneError says why a new pane did not open: the server refused another
// shell, or what else went wrong.
func paneError(err error) string {
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) && refused.Reason == ssh.Prohibited {
		return locales.ErrPaneRefused()
	}
	return describeError(err)
}

// startPane follows the folder and the foreground program of p's shell,
// which just opened on s's connection, as long as both last.
func (a *App) startPane(s *Session, p *pane, spec shellSpec, followInitialDir bool) {
	parent := s.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, stop := context.WithCancel(parent)
	p.stop = stop
	a.startShellDir(ctx, s, p, s.client, p.term, spec.exec, followInitialDir)
	a.updateTerminal(p.term, spec.topts)
}

// stopShell ends the SSH transport and follower, retaining its display.
func (p *pane) stopShell() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	if p.conn != nil {
		p.conn.Close()
		p.conn = nil
	}
}

// end disposes the terminal as well as its shell, when its pane closes.
func (p *pane) end() {
	p.stopShell()
	if p.term != nil {
		p.term.Close()
		p.term = nil
	}
}

// paneExited takes the end of the shell of p, one of s's panes. While
// the session has other panes, a shell that exited closes its pane;
// one that ended as the connection dropped takes the session down with
// the others, which keep their places for Reconnect: a request on the
// connection tells the two apart. The last pane's end is the session's,
// as with a single terminal.
func (a *App) paneExited(s *Session, p *pane) {
	t := p.term
	if t == nil || !s.panes.has(p) || !a.isOpen(s) || s.status != statusConnected {
		return // ended by the app, or the session is down already
	}
	select {
	case <-t.Done():
	default:
		return // a terminal opened since, in its place
	}
	switch {
	case s.isLocal() && s.split():
		a.closePane(s, p)
	case s.isLocal():
		s.status, s.err = statusClosed, errShellExited
	case s.cancel == nil: // the user disconnected
	case !s.split():
		a.connectionLost(s)
	default:
		client := s.client
		go func() {
			alive := connectionAlive(client)
			a.post(func() {
				if s.client != client || s.status != statusConnected {
					return
				}
				switch {
				case !alive:
					a.connectionLost(s)
				case p.term == t && s.split():
					a.closePane(s, p)
				case p.term == t:
					a.connectionLost(s)
				}
			})
		}()
	}
}

// connectionLost marks s lost: its connection dropped.
func (a *App) connectionLost(s *Session) {
	s.status, s.err = statusClosed, errConnectionLost
	s.stopTunnels()
}

// connectionAlive asks the server for an answer on client's connection:
// any answer, even a refusal, tells that it lives. It blocks.
func connectionAlive(client *ssh.Client) bool {
	if client == nil {
		return false
	}
	answered := make(chan error, 1)
	go func() {
		_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
		answered <- err
	}()
	select {
	case err := <-answered:
		return err == nil
	case <-time.After(connectionProbeTimeout):
		return false
	}
}

// closePane closes p, one of s's panes, ending its shell: the pane
// beside it takes its room, and the focus when p had it. The last pane
// stays: closing it is closing the session.
func (a *App) closePane(s *Session, p *pane) {
	if !s.split() || !s.panes.has(p) {
		return
	}
	focused := p == s.pane()
	s.panes.remove(p)
	s.panes.renumber()
	p.end()
	if focused {
		s.panes.refocus = true
		a.followShellDir(s)
	}
}

// closeCurrent is the Close tab key: it closes the focused pane of the
// session shown while it has several, as Ghostty does, and the session
// with its last.
func (a *App) closeCurrent() {
	s := a.current()
	switch {
	case s == nil:
	case s.split() && a.terminalShown():
		a.closePane(s, s.pane())
	default:
		a.requestCloseSession(s)
	}
}

// focusPane gives p the focus among s's panes; the file panel goes to
// its shell's folder, as it follows the focused pane's. keyboard gives
// its terminal the keyboard too, which a click gives it by itself.
func (a *App) focusPane(s *Session, p *pane, keyboard bool) {
	if p == nil || p == s.pane() || !s.panes.has(p) {
		return
	}
	s.panes.focus = p
	s.panes.refocus = s.panes.refocus || keyboard
	a.followShellDir(s)
}

// movePaneFocus moves the focus of s's panes to the one next to it in
// direction d, out of zoom.
func (a *App) movePaneFocus(s *Session, d paneDir) {
	if s == nil || !s.split() {
		return
	}
	if q := s.panes.neighbor(s.pane(), d); q != nil {
		s.panes.zoomed = false
		a.focusPane(s, q, true)
	}
}

// toggleZoom shows s's focused pane alone, filling the terminal area, or
// all its panes again.
func (a *App) toggleZoom(s *Session) {
	if s == nil || !s.split() {
		return
	}
	s.panes.zoomed = !s.panes.zoomed
	s.panes.refocus = true
}

// notify shows msg in a toast of the window in use: for what goroutines
// report, outside its views.
func (a *App) notify(msg string) {
	a.notices = append(a.notices, msg)
	a.changed()
}

// showNotices shows the toasts notify asked for.
func (a *App) showNotices() {
	c := ui.Current()
	for _, msg := range a.notices {
		c.Toast(msg)
	}
	a.notices = nil
}

// paneArea shows s's panes: its terminal alone while it has one, or
// while one is zoomed; else the tree of its splits.
func (a *App) paneArea(s *Session) {
	t := &s.panes
	a.follow(func() {
		if a.moving != nil && (!t.has(a.moving) || !s.split() || t.zoomed) {
			a.moving = nil // closed, or another session shows, while it dragged
			a.changed()
		}
	})
	ui.Show(a.live(func() bool { return !s.split() || t.zoomed }), func() {
		a.terminalBackdrop(0).Style(style.Grow(1), style.Padding(4, 0, 0, 6)).Children(func() {
			a.showing(func() *pane { return t.focus }, func(p *pane) { a.paneTerminal(s, p, nil) })
		})
	}, func() {
		ui.Themed(a.dividerTheme()).Style(style.Grow(1), style.Background(style.Transparent)).Children(func() {
			a.showing(func() *paneNode { return t.root }, func(n *paneNode) { a.paneNode(s, n) })
		})
	})
}

// dividerTheme is the window's theme with its dividers in the terminal's
// colors, a faint line between the panes rather than the window's border
// color across a dark terminal.
func (a *App) dividerTheme() func() *ui.Theme {
	var made *ui.Theme
	var of ui.Theme
	return a.live(func() *ui.Theme {
		th := *lightTheme
		if isDark() {
			th = *darkTheme
		}
		th.Border = a.termColors().Foreground.Alpha(0.16)
		if made == nil || th != of {
			of, made = th, &th // the same theme while nothing changes it
		}
		return made
	})
}

// paneNode shows n of s's pane tree: a pane, or a split of its two
// children whose divider drags, and equalizes them on a double click. A
// change of the tree makes anew what is under the node that changed.
func (a *App) paneNode(s *Session, n *paneNode) {
	if n == nil {
		return
	}
	type shown struct {
		pane          *pane
		dir           splitDir
		first, second *paneNode
	}
	ui.DynamicOn(a.live(func() shown { return shown{n.pane, n.dir, n.first, n.second} }), func(at shown) {
		if at.pane != nil {
			a.paneBox(s, at.pane)
			return
		}
		limits := paneLimitsRight
		if at.dir != splitRight {
			limits = paneLimitsDown
		}
		a.split(splitDivider{
			shown:  func() float32 { return n.pct },
			set:    func(v float32) { n.pct = v },
			reset:  50,
			limits: func() splitLimits { return limits },
			kept:   true,
		}, func() { a.paneNode(s, at.first) }, func() { a.paneNode(s, at.second) })
	})
}

// paneBox is p, one of the panes s shows side by side: the focused one
// with a border in the accent color, the others under a veil. Both are
// painted over the terminal and take no input: a press anywhere in the
// pane reaches the terminal, selection and mouse reports included, and
// focuses the pane on its way. Its grip, at the middle of its top edge,
// shows while the pointer is near it, and drags the pane onto another,
// which shows the four sides it can go to.
func (a *App) paneBox(s *Session, p *pane) {
	box := a.terminalBackdrop(0).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(4, paneBorder, paneBorder, 6))
	box.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && p != s.panes.focus {
			a.focusPane(s, p, false)
			a.changed()
		}
	})
	// Where the pointer is over the pane, which the terminal inside takes
	// the input of: for the grip's strip, and the side a pane dragged
	// over it goes to.
	pointer, hover := ui.NewSignal(ui.Point{}), ui.NewSignal(false)
	box.OnPointerMove(func(x, y float32) { pointer.Set(ui.Point{X: x, Y: y}) }).OnHover(hover.Set)
	side := func(at ui.Point) paneDir {
		r := box.Bounds()
		return dropSide(at.X, at.Y, r.W, r.H)
	}
	local := func(at ui.Point) ui.Point {
		x, y, _ := box.WindowToLocal(at.X, at.Y)
		return ui.Point{X: x, Y: y}
	}
	takes := func(d paneDrag) bool { return d.s == s && d.p != p && s.panes.has(d.p) }
	over := ui.NewSignal[*pane](nil) // another of s's panes, dragged over p
	box.OnDragMove(func(d paneDrag, at ui.Point) {
		if takes(d) {
			over.Set(d.p)
			pointer.Set(local(at))
			box.Repaint()
		}
	}).OnDragOver(func(d paneDrag, in bool) {
		if !in {
			over.Set(nil)
		}
	}).OnDrop(func(d paneDrag, at ui.Point) {
		over.Set(nil)
		if takes(d) {
			a.movePane(s, d.p, p, side(local(at)))
			a.changed()
		}
	})
	// dragging is set while p's grip drags it.
	dragging := ui.NewSignal(false)
	box.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		accent := style.Palette.Accent
		switch {
		case dragging.Peek():
			pt.Fill(r, paneMovingDim, 0)
		case p != s.panes.focus:
			pt.Fill(r, paneDim, 0)
		default:
			h := float32(paneBorder) / 2
			pt.Border(ui.Rect{X: r.X + h, Y: r.Y + h, W: r.W - paneBorder, H: r.H - paneBorder}, accent, paneBorder, 0)
		}
		if d := over.Peek(); d != nil {
			at, colors := pointer.Peek(), a.termColors()
			card := ui.Rect{X: r.X + at.X - paneCardHotspot, Y: r.Y + at.Y - paneCardHotspot, W: paneCardW + 2*paneCardHotspot, H: 72}
			drawDropZones(pt, r, side(at), !s.panes.stays(d, p, side(at)), card, accent, colors.Background, colors.Foreground)
		}
	})
	ui.Watch(a.live(func() [3]bool { return [3]bool{p == s.panes.focus, dragging.Get(), over.Get() != nil} }), func(_, _ [3]bool) { box.Repaint() })
	near := func() bool {
		at := pointer.Get()
		return hover.Get() && at.Y < gripStripH && abs32(at.X-box.Bounds().W/2) < gripStripW/2
	}
	box.Children(func() {
		// Only the innermost element following the pointer hears it move,
		// which the terminal does: so the pane hears it through its view.
		a.paneTerminal(s, p, func(view ui.Element, x, y float32) {
			from, to := view.Bounds(), box.Bounds()
			pointer.Set(ui.Point{X: from.X - to.X + x, Y: from.Y - to.Y + y})
		})
		ui.Show(a.live(func() bool {
			return a.moving == p || near() && over.Get() == nil && a.moving == nil && !p.find.open
		}), func() { a.paneGrip(s, p, dragging) })
	})
}

// paneMovingDim is the veil over the pane its grip drags, darker than
// paneDim.
var paneMovingDim = style.RGBA(0, 0, 0, 0.45)

// The strip at the middle of a pane's top edge that shows its grip while
// the pointer is in it, and the grip, in DIPs: the grip alone takes the
// pointer, so that the terminal takes it in the rest of the strip, as a
// full-screen program's mouse reports.
const (
	gripStripW, gripStripH = 160, 24
	gripW, gripH           = 40, 10
)

// paneCardW is how wide the copy of a dragged pane is (paneCard), and
// paneCardHotspot about how far its corner is from the pointer, which
// pressed the grip.
const paneCardW, paneCardHotspot = 260, 24

// paneDrag is a pane dragged by its grip onto another of its session's.
type paneDrag struct {
	s *Session
	p *pane
}

// paneGrip is the grip of p, one of s's panes, which shows while the
// pointer is near it or it is pressed (App.moving): a pill a press drags
// p by, which follows the pointer as a card of p (paneCard) until it is
// dropped on another pane (paneBox), or Esc gives it up. It sets dragging
// while it drags p.
func (a *App) paneGrip(s *Session, p *pane, dragging *ui.Signal[bool]) {
	// The grip stays while it is pressed, after Esc too: the press ends
	// with the element, and the drag with the press.
	held := ui.NewSignal(false)
	ui.Watch(func() bool { return held.Get() || dragging.Get() }, func(on, _ bool) {
		switch {
		case on && a.moving != p:
			a.moving, a.movingLine = p, ""
			if p.term != nil {
				a.movingLine = lastLine(p.term.Text())
			}
			a.changed()
		case !on && a.moving == p:
			a.moving, a.movingLine = nil, ""
			a.changed()
		}
	})
	ui.OnCleanup(func() { dragging.Set(false) })
	ui.Row().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Justify(style.Center)).PassThrough(true).Children(func() {
		hover := ui.NewSignal(false)
		g := ui.Box().Drag(paneDrag{s, p}).DragLook(style.Opacity(1)).KeepFocus().Label(locales.PaneGrip()).
			OnPress(held.Set).OnDragging(dragging.Set).OnHover(hover.Set)
		// While it drags p only its copy shows, under the pointer.
		g.Style(style.Dynamic(func() style.Attr {
			if dragging.Get() {
				return style.Of(style.Opacity(0), style.Cursor(style.CursorGrabbing))
			}
			return style.Of(style.Width(gripW), style.Height(gripH), style.Cursor(style.CursorGrab))
		}))
		g.Tooltip(func() string {
			if dragging.Get() {
				return ""
			}
			return locales.PaneGrip()
		})
		g.Draw(func(pt *ui.Painter, r ui.Rect) {
			if dragging.Peek() {
				return
			}
			bg := style.Palette.Accent
			if !hover.Peek() {
				bg = bg.Alpha(0.6)
			}
			pt.Fill(r, bg, r.H/2)
			// Two rows of three dots.
			dot := style.RGBA(255, 255, 255, 0.9)
			for i := range 3 {
				for j := range 2 {
					x := r.X + r.W/2 + float32(i-1)*4
					y := r.Y + r.H/2 + float32(j)*4 - 2
					pt.Fill(ui.Rect{X: x - 1, Y: y - 1, W: 2, H: 2}, dot, 1)
				}
			}
		})
		ui.Watch(func() [2]bool { return [2]bool{hover.Get(), dragging.Get()} }, func(_, _ [2]bool) { g.Repaint() })
		g.Children(func() {
			ui.Show(dragging, func() { a.paneCard(s, p) })
		})
	})
}

// paneCard is the copy of p, one of s's panes, that follows the pointer
// while p is dragged: its number among the panes, the title its program
// set or the session's name, and the last line on its screen.
func (a *App) paneCard(s *Session, p *pane) {
	colors := ui.Untrack(a.termColors) // as the drag starts
	title := s.label()
	if p.term != nil {
		if t := p.term.Title(); t != "" {
			title = t
		}
	}
	n := slices.Index(s.panes.panes(), p) + 1
	ui.Column().Style(style.Width(paneCardW), style.Gap(4), style.Padding(8, 12), style.Radius(6), style.Background(colors.Background), style.BorderWidth(2), style.BorderColor(style.Palette.Accent), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: style.RGBA(0, 0, 0, 0.35)})).Children(func() {
		ui.Text(paneNumber(n)+"  "+title).Style(style.FontSize(13), style.TextColor(colors.Foreground), style.SingleLine(true), style.Ellipsis("…"))
		if a.movingLine != "" {
			ui.Text(a.movingLine).Style(style.Font("monospace"), style.FontSize(12.5), style.TextColor(colors.Foreground.Alpha(0.8)), style.SingleLine(true), style.Ellipsis("…"))
		}
	})
}

// paneNumber is n as a circled digit, ① to ⑳, or the number past them.
func paneNumber(n int) string {
	if n >= 1 && n <= 20 {
		return string(rune('①' + n - 1))
	}
	return strconv.Itoa(n)
}

// lastLine is the last line of text with more than spaces, without the
// spaces at its end.
func lastLine(text string) string {
	for text != "" {
		i := strings.LastIndexByte(text, '\n')
		line := strings.TrimRight(text[i+1:], " \t\r")
		if strings.TrimSpace(line) != "" {
			return line
		}
		if i < 0 {
			break
		}
		text = text[:i]
	}
	return ""
}

// dropSide is the side of a pane w by h DIPs that (x, y) in it is
// nearest to: the pane split by its diagonals, so that every point picks
// one side.
func dropSide(x, y, w, h float32) paneDir {
	if w <= 0 || h <= 0 {
		return paneRight
	}
	u, v := x/w, y/h
	switch m := min(u, 1-u, v, 1-v); m {
	case u:
		return paneLeft
	case 1 - u:
		return paneRight
	case v:
		return paneUp
	}
	return paneDown
}

// drawDropZones paints the four sides of r, a pane's box, that a pane
// dragged over it can go to, over its terminal, muted: side, the one
// under the pointer, lit up with what dropping does, unless it would
// change nothing (moves false); the others outlined, with their names.
// The names keep out of card, where the dragged pane's copy is.
func drawDropZones(pt *ui.Painter, r ui.Rect, side paneDir, moves bool, card ui.Rect, accent, bg, fg style.Color) {
	const gap = 8
	in := ui.Rect{X: r.X + gap, Y: r.Y + gap, W: r.W - 2*gap, H: r.H - 2*gap}
	sw, th := in.W*0.22, in.H*0.22
	mid := ui.Rect{X: in.X + sw + gap, W: in.W - 2*sw - 2*gap, H: th}
	zones := [...]ui.Rect{
		paneLeft:  {X: in.X, Y: in.Y, W: sw, H: in.H},
		paneRight: {X: in.X + in.W - sw, Y: in.Y, W: sw, H: in.H},
		paneUp:    {X: mid.X, Y: in.Y, W: mid.W, H: th},
		paneDown:  {X: mid.X, Y: in.Y + in.H - th, W: mid.W, H: th},
	}
	names := [...]func() string{paneLeft: locales.DropZoneLeft, paneRight: locales.DropZoneRight, paneUp: locales.DropZoneUp, paneDown: locales.DropZoneDown}
	drops := [...]func() string{paneLeft: locales.DropOnLeft, paneRight: locales.DropOnRight, paneUp: locales.DropOnUp, paneDown: locales.DropOnDown}
	pt.Fill(r, bg.Alpha(0.8), 0)
	pt.Fill(r, accent.Alpha(0.06), 0)
	for d, z := range zones {
		if z.W <= 0 || z.H <= 0 {
			continue
		}
		label, color := names[d](), fg.Alpha(0.75)
		if paneDir(d) == side && moves {
			pt.Fill(z, accent.Alpha(0.7), 6)
			pt.Border(z, accent, 2, 6)
			label, color = drops[d](), style.RGB(255, 255, 255)
		} else {
			pt.Fill(z, accent.Alpha(0.12), 6)
			pt.StrokeDashed(z, accent.Alpha(0.9), 6, 1.5)
		}
		span := ui.Span{Text: label, Style: style.Of(style.FontSize(13), style.TextColor(color))}
		text := ui.ShapeText(label, span.Style, z.W-12)
		at := labelSpot(z, text.Width, text.Height, card)
		pt.RichText(at.X, at.Y, z.W-12, span)
	}
}

// labelSpot is where a label w by h goes in zone z: its middle, else a
// quarter of the way from an end, the first spot clear of card.
func labelSpot(z ui.Rect, w, h float32, card ui.Rect) ui.Rect {
	place := func(fx, fy float32) ui.Rect {
		return ui.Rect{X: z.X + z.W*fx - w/2, Y: z.Y + z.H*fy - h/2, W: w, H: h}
	}
	spots := []ui.Rect{place(0.5, 0.5)}
	if z.H > z.W {
		spots = append(spots, place(0.5, 0.2), place(0.5, 0.8))
	} else {
		spots = append(spots, place(0.2, 0.5), place(0.8, 0.5))
	}
	for _, s := range spots {
		if s.X+s.W <= card.X || card.X+card.W <= s.X || s.Y+s.H <= card.Y || card.Y+card.H <= s.Y {
			return s
		}
	}
	return spots[0]
}

// movePane moves p, one of s's panes, to side d of at, another, as
// dropping its grip there does: p takes the focus, and the file panel
// goes to its shell's folder.
func (a *App) movePane(s *Session, p, at *pane, d paneDir) {
	if s.split() && s.panes.move(p, at, d) {
		a.followShellDir(s)
	}
}

// swapPane trades the place of s's focused pane with the pane next to it
// in direction d, as the Move pane keys do.
func (a *App) swapPane(s *Session, d paneDir) {
	if s != nil && s.split() {
		s.panes.swap(s.pane(), d)
	}
}

// paneTerminal is the terminal of p, one of s's panes, with its find
// bar; the focused one's takes the keyboard as the panes or the command
// bar ask.
func (a *App) paneTerminal(s *Session, p *pane, onMove func(view ui.Element, x, y float32)) {
	if p == nil {
		return
	}
	// Reconnecting puts another terminal in the pane.
	a.showing(func() *terminal.Terminal { return p.term }, func(term *terminal.Terminal) {
		if term == nil {
			return
		}
		// The toolbar of the text selected is placed in the view's own box.
		var view ui.Element
		box := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		box.Children(func() {
			view = terminal.View(term).Style(style.Width(style.Fill), style.Height(style.Fill))
			a.selectionBar(p, box)
		})
		if p == s.panes.focus {
			view.AutoFocus()
		}
		if onMove != nil {
			view.OnPointerMove(func(x, y float32) { onMove(view, x, y) })
		}
		a.findBar(p, view)
		a.follow(func() {
			if p == s.panes.focus && (s.panes.refocus || s.bar.toTerm) {
				s.panes.refocus, s.bar.toTerm = false, false
				view.Focus()
			}
			if p != s.panes.focus {
				p.selection.hide()
			}
		})
	})
}

// paneMenu is the panes' part of the menu of s's row, and the menu of
// the command bar's Split button: splitting the focused pane, zooming
// it, equalizing them, trading its place with a neighbor's and closing
// it, with the keys that do the same. Each gives the focused pane's
// terminal the keyboard.
//
// They are on the session's row and the bar's button, not in the
// terminal's own context menu, which is MyGo's (Copy, Paste, Select All,
// Clear).
func (a *App) paneMenu(m *ui.Menu, s *Session) {
	item := func(m *ui.Menu, label string, id shortcutID, on bool, do func()) *ui.MenuItem {
		it := m.Item(label).Disabled(!on).OnClick(a.on(do))
		if k := a.shortcut(id); !k.none() {
			it.Shortcut(k.Mods, k.Key)
		}
		return it
	}
	can, split := canSplit(s), s.split()
	item(m, locales.SplitRight(), scSplitRight, can, func() { a.splitPane(s, splitRight) })
	item(m, locales.SplitDown(), scSplitDown, can, func() { a.splitPane(s, splitDown) })
	m.Separator()
	item(m, locales.ZoomPane(), scZoomPane, split, func() { a.toggleZoom(s) }).Checked(split && s.panes.zoomed)
	m.Item(locales.EqualizePanes()).Disabled(!split).OnClick(a.on(func() {
		s.panes.equalize()
		s.panes.refocus = true
	}))
	m.Submenu(locales.MovePane(), func(m *ui.Menu) {
		for _, mv := range []struct {
			label func() string
			id    shortcutID
			d     paneDir
		}{
			{locales.MovePaneLeft, scMovePaneLeft, paneLeft},
			{locales.MovePaneRight, scMovePaneRight, paneRight},
			{locales.MovePaneUp, scMovePaneUp, paneUp},
			{locales.MovePaneDown, scMovePaneDown, paneDown},
		} {
			item(m, mv.label(), mv.id, split && s.panes.neighbor(s.pane(), mv.d) != nil, func() { a.swapPane(s, mv.d) })
		}
	}).Disabled(!split)
	item(m, locales.ClosePane(), scCloseTab, split, func() { a.closePane(s, s.pane()) })
}

// splitButton is the command bar's Split button, at its end: it opens
// paneMenu, for s's focused pane, above the bar, lined up with the
// button's end: drawn in the window, as the system's menu would open
// below the button, over the panel under the bar. The menu takes the
// keyboard as it opens; an item chosen gives it back to the pane's
// terminal.
func (a *App) splitButton(s *Session) {
	label := locales.CmdBarSplit()
	b := ui.Button("").Label(label).Tooltip(label).Style(style.NoShrink(true)).Disabled(a.live(func() bool { return !canSplit(s) }))
	b.Children(func() { ui.Icon(icons.Get("columns-2")).Style(style.FontSize(13)) })
	b.PopoverMenuButton(func(m *ui.Menu) { a.paneMenu(m, s) },
		ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideTop, Align: style.End}})
}

// paneBadge is the mark on s's row of how many panes it has, after its
// name, while it has more than one.
func (a *App) paneBadge(s *Session, active func() bool) {
	count := a.live(func() int { return s.panes.count() })
	ui.Show(a.live(s.split), func() {
		fg := func() style.Color {
			if active() {
				return style.Palette.AccentText
			}
			return style.Palette.TextMuted
		}
		bg := func() style.Color {
			if active() {
				return style.Palette.AccentText.Alpha(0.22)
			}
			return style.Palette.Border.Alpha(0.6)
		}
		label := func() string { return locales.PaneCount(count()) }
		ui.Row().Style(style.Gap(3), style.Align(style.Center), style.Padding(1, 5), style.Radius(8), style.Background(bg), style.NoShrink(true)).
			Label(label).Tooltip(label).Children(func() {
			ui.Icon(icons.Get("layout-grid")).Style(style.FontSize(11), style.TextColor(fg))
			ui.Text(func() string { return strconv.Itoa(count()) }).Style(style.FontSize(11), style.TextColor(fg))
		})
	})
}
