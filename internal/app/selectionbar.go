package app

import (
	"strings"

	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The toolbar next to the text the pointer selected in a terminal: copy,
// paste into the terminal and find. It shows as the button is let go, by
// the end of the selection, and leaves at the next thing the user does: a
// press anywhere in the window but on it, a key, a scroll; or once the
// selection is gone or elsewhere, as output moves it. It shows again only
// for another selection.
//
// It never has the keyboard: every key goes on to the shell, Escape too,
// which both hides it and reaches the program. The toolbar comes up
// unasked, so a key it kept would be one the user meant for the program,
// as the Escape that leaves vim's insert mode.

// selectionBar is a pane's toolbar.
type selectionBar struct {
	// at is where it shows, the zero value while it does not.
	at ui.Signal[selectionSpot]
	// box is the box of the terminal's view, which it is placed in, and el
	// the toolbar itself, while it shows.
	box, el ui.Element
	// last is the selection as the terminal last told it, and from where
	// the drag making it began.
	last terminal.SelectionState
	from ui.Rect
}

// selectionSpot is what the toolbar shows by.
type selectionSpot struct {
	// end is the cell the pointer let go of the selection at, in the
	// terminal's view.
	end ui.Rect
	// up says that the pointer went up, so that the text selected is
	// under end.
	up bool
}

func (b *selectionBar) hide() { b.at.Set(selectionSpot{}) }

func (b *selectionBar) shown() bool { return b.at.Peek() != selectionSpot{} }

// paneOptions sets the options of a new terminal of p that its find bar
// and its selection toolbar follow.
func (a *App) paneOptions(p *pane, o *terminal.Options) {
	o.OnSearch = func(terminal.SearchStatus) { a.changed() }
	o.OnSelectionChange = func(sel terminal.SelectionState) { a.selectionChanged(p, sel) }
}

// selectionChanged shows p's toolbar once the pointer let go of a
// selection, and hides it as the selection changes in any way after.
func (a *App) selectionChanged(p *pane, sel terminal.SelectionState) {
	b := &p.selection
	last := b.last
	b.last = sel
	if sel.Selecting {
		if !last.Selecting {
			b.from = ui.Rect{}
		}
		if b.from == (ui.Rect{}) {
			b.from = sel.End
		}
		b.hide()
		return
	}
	// The pointer selected it since the last time: a selection only moved,
	// or scrolled away and back, was one the pointer had made then too.
	made := last.Selecting || !last.Selected || !last.FromPointer
	if made && sel.Selected && sel.FromPointer && sel.End != (ui.Rect{}) &&
		!bool(a.settings.NoSelectionToolbar) && strings.TrimSpace(p.term.Selection().Text) != "" {
		b.at.Set(selectionSpot{end: sel.End, up: sel.End.Y < b.from.Y})
		return
	}
	b.hide()
}

// hideSelectionBars hides the toolbars of the window at input that is not
// on them: a press elsewhere or a key. A modifier key alone hides
// nothing.
func (a *App) hideSelectionBars(ev ui.InputEvent) {
	s := a.current()
	if s == nil {
		return
	}
	for _, p := range s.panes.panes() {
		b := &p.selection
		if !b.shown() {
			continue
		}
		switch ev.Kind {
		case ui.InputPointerDown:
			if r := b.el.Bounds(); ev.X >= r.X && ev.X < r.X+r.W && ev.Y >= r.Y && ev.Y < r.Y+r.H {
				continue
			}
		case ui.InputKeyDown:
			if ev.Key == ui.KeyUnknown {
				continue
			}
		case ui.InputText, ui.InputCompose, ui.InputCommand:
		default:
			continue
		}
		b.hide()
	}
}

// The toolbar's size, that of its buttons, and how far it is from the
// text selected and from the find bar, in DIPs.
const (
	selectionButtonW, selectionButtonH = 28, 26
	selectionBarGap, selectionBarPad   = 2, 3 // between the buttons, and around them, inside a border of 1
	selectionBarW                      = 3*selectionButtonW + 2*selectionBarGap + 2*(selectionBarPad+1)
	selectionBarH                      = selectionButtonH + 2*(selectionBarPad+1)
	selectionBarOff                    = 6
)

// placeSelectionBar returns where the toolbar goes in a view w×h, as at
// says: its right edge at that of the selection's last cell, moved to
// stay in the view; under the cell, or over it when there is no room, or
// when the pointer went up. It is not over find, the find bar's box in
// the view, empty for none, but under it or left of it. It reports false
// where there is no room for it.
func placeSelectionBar(w, h float32, at selectionSpot, find ui.Rect) (x, y float32, ok bool) {
	if w < selectionBarW || h < selectionBarH {
		return 0, 0, false
	}
	end := at.end
	x = min(max(end.X+end.W-selectionBarW, 0), w-selectionBarW)
	under, over := end.Y+end.H+selectionBarOff, end.Y-selectionBarOff-selectionBarH
	if at.up {
		under, over = over, under
	}
	fits := func(x, y float32) bool {
		if x < 0 || y < 0 || y+selectionBarH > h {
			return false
		}
		return find.W == 0 || x >= find.X+find.W || x+selectionBarW <= find.X || y >= find.Y+find.H || y+selectionBarH <= find.Y
	}
	below, left := find.Y+find.H+selectionBarOff, find.X-selectionBarOff-selectionBarW
	for _, p := range [][2]float32{{x, under}, {x, over}, {x, below}, {left, under}, {left, over}} {
		if fits(p[0], p[1]) {
			return p[0], p[1], true
		}
	}
	// A view too low for it over or under the text: over a part of it.
	y = h - selectionBarH
	return x, y, fits(x, y)
}

// selectionBar is p's toolbar over its terminal, which fills box.
func (a *App) selectionBar(p *pane, box ui.Element) {
	b, term := &p.selection, p.term
	b.box = box
	ui.OnCleanup(b.hide)
	// Where it goes, while there is room for it.
	type place struct {
		x, y float32
		ok   bool
	}
	room := box.Size() // followed from now on: it is known when it is first read
	at := ui.NewMemo(a.live(func() place {
		spot := b.at.Get()
		if spot == (selectionSpot{}) || bool(a.settings.NoSelectionToolbar) {
			return place{}
		}
		var find ui.Rect
		if p.find.open {
			p.find.box.Size().Get() // moves the toolbar as the bar is laid out
			in, view := p.find.box.Bounds(), box.Bounds()
			find = ui.Rect{X: in.X - view.X, Y: in.Y - view.Y, W: in.W, H: in.H}
		}
		size := room.Get()
		x, y, ok := placeSelectionBar(size.Width, size.Height, spot, find)
		return place{x, y, ok}
	}))
	ui.Show(func() bool { return at.Get().ok }, func() {
		c := ui.Current()
		// The names show beside the toolbar, off the text selected.
		right := float32(selectionBarW + selectionBarOff - selectionBarPad - 1)
		button := func(icon string, label func() string, do func(text string)) {
			right -= selectionButtonW
			tip := ui.Placement{Side: ui.SideRight, Align: style.Center, Offset: right}
			right -= selectionBarGap
			widgets.IconButton(icon, label).KeepFocus().TooltipPlacement(tip).Style(style.Width(selectionButtonW), style.Height(selectionButtonH)).
				OnClick(a.on(func() {
					text := term.Selection().Text // as it is now, as the terminal copies it
					b.hide()
					if text != "" {
						do(text)
					}
				}))
		}
		b.el = ui.Row().Role(ui.RoleToolbar).Label(locales.SelectionToolbar()).KeepFocus().
			OnScroll(func(ui.ScrollEvent) bool { b.hide(); return false }).
			Style(style.Position(style.Absolute), style.Width(selectionBarW), style.Height(selectionBarH), style.ZIndex(1),
				style.Gap(selectionBarGap), style.Padding(selectionBarPad), style.Radius(6), style.Cursor(style.CursorDefault),
				style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
				style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: style.RGBA(0, 0, 0, 0.35)}),
				style.Dynamic(func() style.Attr { return style.Of(style.Left(at.Get().x), style.Top(at.Get().y)) }))
		b.el.Children(func() {
			button("copy", locales.Copy, c.WriteClipboard)
			button("clipboard", locales.SelectionPaste, func(text string) {
				term.ClearSelection()
				// Without the line's end, which would be an Enter.
				term.Paste(strings.TrimRight(text, "\r\n"))
			})
			button("search", locales.SelectionFind, func(text string) {
				term.ClearSelection()
				a.findText(p, text)
			})
		})
	})
}
