package app

import (
	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The Layout page of the options shows the main window as a thumbnail,
// whose proportions follow the window as it was last drawn and whose
// blocks are drawn schematically: the server monitor, the session list
// and the bottom panel, which the user drags to another place, and the
// terminal, fixed in the middle. Under it a select per block lists the
// places it may take, for the keyboard and screen readers; presets set
// a whole arrangement in a click, the one matching the window shown as
// pressed; Restore defaults also puts the column widths and dividers
// back. Every change applies to the main window and is saved at once.
//
// While a block is dragged, the thumbnail shows both columns, an empty
// one included, and the place under the terminal: the places the block
// may take are outlined, the one under the pointer filled, and a line
// above says what dropping there does; the terminal and the places it
// may not take are dimmed. Escape gives the drag up, as MyGo's drags do.

// layoutDrag is a block dragged on the Layout page.
type layoutDrag struct{ b block }

// layoutPageState is the Layout page's drag, as the last frame saw it:
// the block dragged, and the place it is over ("" for none).
type layoutPageState struct {
	dragging bool
	drag     block
	over     config.Slot
	// What this frame sees, which the next frame shows.
	seenDragging bool
	seenDrag     block
	seenOver     config.Slot
}

// The thumbnail's largest width and height, in DIPs, which fit the page
// in the options window at its default size, and the main window's size
// it shows before the window was drawn.
const (
	thumbWidth             = 480
	thumbHeight            = 240
	thumbDefaultW          = 1280
	thumbDefaultH          = 820
	thumbBarHeight float32 = 14
)

// layoutMenuItem is the last entry of the context menus of the blocks
// that move: it opens the Layout page.
func (a *App) layoutMenuItem(m *ui.Menu) {
	m.Item(locales.LayoutMenuItem()).OnClick(func() {
		a.openLayoutPage()
	})
}

// openLayoutPage opens the options window on the Layout page.
func (a *App) openLayoutPage() {
	a.optionsNav.Page = pageLayout
	a.openOptions()
	a.redraw()
}

// layoutPage is the Layout page.
func (a *App) layoutPage() {
	c := ui.Current()
	st := &a.layoutUI
	st.seenDragging, st.seenOver = false, ""
	ui.Column().Style(style.Gap(10)).Children(func() {
		a.layoutHintLine()
		a.layoutThumbnail()
		a.layoutSelects()
		a.layoutPresetRow()
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(4, 0, 0, 0)).Children(func() {
			widgets.Muted(locales.LayoutLocalNote()).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0))
			ui.Button(locales.LayoutRestoreDefaults()).OnClick(func() {
				a.restoreDefaultLayout()
			})
		})
	})
	if !st.seenDragging {
		st.seenOver = ""
	}
	if st.seenDragging != st.dragging || st.seenDrag != st.drag || st.seenOver != st.over {
		st.dragging, st.drag, st.over = st.seenDragging, st.seenDrag, st.seenOver
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
}

// layoutHintLine is the page's hint, or, while a block is dragged, what
// dropping it where the pointer is does.
func (a *App) layoutHintLine() {
	st := &a.layoutUI
	ui.Row().Style(style.Height(24), style.Align(style.Center)).Children(func() {
		if !st.dragging {
			widgets.Muted(locales.LayoutHint())
			return
		}
		text := layoutDropText(a.layout, st.drag, st.over)
		ui.Row().Style(style.Padding(3, 8), style.Radius(4), style.Background(style.Palette.Accent)).Children(func() {
			ui.Text(text).Style(style.TextColor(style.Palette.AccentText), style.FontSize(12.5), style.SingleLine(true))
		}).Role(ui.RoleStatus).Label(text)
	})
}

// layoutDropText says what dropping b on over does in l: over "" is
// over no place b may take.
func layoutDropText(l arrangement, b block, over config.Slot) string {
	switch {
	case over == "" || !allows(b, over):
		return locales.LayoutDragHint()
	case over == l[b]:
		return locales.LayoutDropBack()
	}
	other, to, ok := l.pushed(b, over)
	switch {
	case !ok:
		return locales.LayoutDropTo(slotName(over))
	case to == l[b]:
		return locales.LayoutDropSwap(slotName(over), blockInline(other))
	}
	return locales.LayoutDropPush(slotName(over), blockInline(other), slotName(to))
}

// blockInline is the name of b inside a sentence.
func blockInline(b block) string {
	switch b {
	case blockMonitor:
		return locales.LayoutBlockMonitorInline()
	case blockSessions:
		return locales.LayoutBlockSessionsInline()
	}
	return locales.LayoutBlockPanelInline()
}

// thumbGeometry is the thumbnail's sizes for l: the body's size under
// its bar, the columns' widths (0 for none) and the dividers' shares.
type thumbGeometry struct {
	w, h                     float32
	left, right              float32
	leftPct, rightPct, under float32
}

// thumbGeometryFor works out the thumbnail of l, with both columns and
// the place under the terminal while a block is dragged.
func (a *App) thumbGeometryFor(l arrangement, dragging bool) thumbGeometry {
	ww, wh := a.mainW, a.mainH
	if ww <= 0 || wh <= 0 {
		ww, wh = thumbDefaultW, thumbDefaultH
	}
	hasLeft, hasRight := l.inColumn(-1) || dragging, l.inColumn(1) || dragging
	rightMin, centerMin := float32(columnMinWidth), float32(terminalMinWidth)
	if column(l[blockPanel]) == 1 {
		rightMin = panelColumnMinWidth
	}
	if l[blockPanel] == slotUnderTerminal {
		centerMin = centerMinWidth
	}
	left, right := fitWidths(ww, hasLeft, hasRight, a.sideWidth, max(a.rightWidth, rightMin), columnMinWidth, rightMin, centerMin)
	k := min(thumbWidth/ww, thumbHeight/wh)
	g := thumbGeometry{w: ww * k, h: wh * k}
	if hasLeft {
		g.left = max(left*k, thumbColumnMin)
	}
	if hasRight {
		g.right = max(right*k, thumbColumnMin)
	}
	top := func(s config.Slot) block { b, _ := l.at(s); return b }
	g.leftPct = fitPercent(a.monitorPct, wh, splitLimits{first: blockMinHeight(top(slotLeftTop)), second: blockMinHeight(top(slotLeftBottom))})
	g.rightPct = fitPercent(a.rightMonitorPct, wh, splitLimits{first: blockMinHeight(top(slotRightTop)), second: blockMinHeight(top(slotRightBottom))})
	g.under = fitPercent(a.terminalPct, wh, terminalLimits)
	return g
}

// layoutThumbnail is the thumbnail of the main window: a bar on top, as
// a window's title bar, then the columns and the terminal. The places
// keep their keys whatever the frame shows, so that a block dragged
// stays the source of its drag as the empty places appear.
func (a *App) layoutThumbnail() {
	st := &a.layoutUI
	l := a.layout
	g := a.thumbGeometryFor(l, st.dragging)
	// TODO(mygo 1.0): .Width(g.w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(g.w), style.NoShrink(true), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Overflow(style.Clip), style.Background(style.Palette.Background)).
		Role(ui.RoleGroup).Label(locales.OptionsLayout()).Children(func() {
		ui.Row().Style(style.Height(thumbBarHeight), style.Gap(3), style.Padding(0, 6, 0, 6), style.Align(style.Center), style.Background(colors.sidebar), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			for range 3 {
				// TODO(mygo 1.0): .Background(style.Palette.TextMuted.Alpha(0.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(5), style.Height(5), style.Radius(2.5), style.Background(style.Palette.TextMuted.Alpha(0.5)))
			}
		})
		// TODO(mygo 1.0): .Height(g.h) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(g.h), style.Align(style.Stretch)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if g.left > 0 {
				// TODO(mygo 1.0): .Width(g.left) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Key("left").Style(style.Width(g.left), style.NoShrink(true), style.Background(colors.sidebar), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 1, 0, 0)).Children(func() {
					a.thumbColumn(l, slotLeftTop, slotLeftBottom, g.leftPct, g.h)
				})
			}
			ui.Column().Key("center").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				under := l[blockPanel] == slotUnderTerminal || st.dragging
				term := ui.Box().Key("terminal")
				if under {
					// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
					term.Height(g.h * g.under / 100).Shrink(0)
				} else {
					// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
					term.Grow(1)
				}
				term.Children(func() { a.thumbTerminal() })
				if under {
					a.thumbCell(l, slotUnderTerminal, func(e ui.Element) {
						// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
						e.Grow(1).BorderWidth(1, 0, 0, 0).BorderColor(style.Palette.Border)
					})
				}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if g.right > 0 {
				// TODO(mygo 1.0): .Width(g.right) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Key("right").Style(style.Width(g.right), style.NoShrink(true), style.Background(colors.sidebar), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 0, 1)).Children(func() {
					a.thumbColumn(l, slotRightTop, slotRightBottom, g.rightPct, g.h)
				})
			}
		})
	})
}

// thumbColumn is a column of the thumbnail: the blocks of its places,
// top over bottom at pct of h, or the one there is filling it; both
// places while a block is dragged.
func (a *App) thumbColumn(l arrangement, top, bottom config.Slot, pct, h float32) {
	_, hasTop := l.at(top)
	_, hasBottom := l.at(bottom)
	both := (hasTop && hasBottom) || a.layoutUI.dragging
	if both || hasTop {
		a.thumbCell(l, top, func(e ui.Element) {
			if both {
				// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				e.Height(h*pct/100).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(style.Palette.Border)
			} else {
				// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
				e.Grow(1)
			}
		})
	}
	if both || hasBottom {
		a.thumbCell(l, bottom, func(e ui.Element) {
			// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
			e.Grow(1)
		})
	}
}

// thumbCell is the place s of the thumbnail, sized by size: its block,
// and while a block is dragged, the outline showing whether that block
// may go there, which takes it.
func (a *App) thumbCell(l arrangement, s config.Slot, size func(e ui.Element)) {
	st := &a.layoutUI
	cell := ui.Column().Key(string(s)).Style(style.MinHeight(0), style.Overflow(style.Clip))
	size(cell)
	cell.Children(func() {
		if b, ok := l.at(s); ok {
			a.thumbBlock(b)
		}
		if !st.dragging {
			return
		}
		d := st.drag
		// The place the block left covers it fully: its copy follows
		// the pointer.
		inset := float32(2)
		if l[d] == s {
			inset = 0
		}
		over := ui.Column().Style(style.Position(style.Absolute), style.Top(inset), style.Left(inset), style.Right(inset), style.Bottom(inset), style.Radius(4), style.Align(style.Center), style.Justify(style.Center)).
			Role(ui.RoleGroup).Label(slotName(s))
		if !allows(d, s) {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			over.Background(dimColor())
			return
		}
		// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if v, ok := ui.Drop[layoutDrag](over); ok {
			a.placeBlock(v.b, s)
		}
		// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if v, ok := ui.DragOver[layoutDrag](over); ok && v.b == d {
			st.seenOver = s
		}
		hovered := st.over == s
		// TODO(mygo 1.0): .BorderStyle is an attribute now: put s.BorderStyle(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		over.Border(2, style.Palette.Accent).BorderStyle(style.Dashed)
		_, taken := l.at(s)
		label := ""
		switch {
		case l[d] == s:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			over.Background(style.Palette.Background)
			label = locales.LayoutOriginalPlace()
		case !taken:
			label = slotName(s)
		}
		if hovered {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .BorderStyle is an attribute now: put s.BorderStyle(…) in the element's Style, given a signal or a function of the state
			over.BorderStyle(style.Solid).Background(style.Palette.Accent.Alpha(0.22))
		}
		over.Children(func() {
			if label != "" {
				ui.Text(label).Style(style.TextColor(style.Palette.Accent), style.FontSize(12), style.SingleLine(true))
			}
		})
	})
}

// dimColor is what covers a place a dragged block may not take, and the
// terminal.
func dimColor() style.Color { return style.RGB(120, 120, 120).Alpha(0.45) }

// The thumbnail's columns are at least thumbColumnMin wide, whatever the
// window's proportions, so that a block's short name, after its padding
// and grip, fits with room to spare for a wider font.
const (
	thumbColumnMin float32 = 84
	thumbPadX      float32 = 4
	thumbGripSize  float32 = 10
	thumbGripGap   float32 = 2
	thumbNameSize  float32 = 11.5
)

// blockShortName is the name of b in the thumbnail, where a column is
// narrow: the full name is its tooltip and accessible name.
func blockShortName(b block) string {
	switch b {
	case blockMonitor:
		return locales.LayoutBlockMonitorShort()
	case blockSessions:
		return locales.LayoutBlockSessionsShort()
	}
	return locales.LayoutBlockPanelShort()
}

// thumbBlock is b drawn schematically, the source of its drag: a grip
// and its name, and lines that suggest what it shows.
func (a *App) thumbBlock(b block) {
	st := &a.layoutUI
	bg := colors.sidebar
	if b == blockPanel {
		bg = style.Palette.Background
	}
	el := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Padding(5, thumbPadX), style.Gap(4), style.Background(bg), style.Overflow(style.Clip), style.Cursor(style.CursorGrab)).Drag(layoutDrag{b}).Role(ui.RoleGroup).Label(blockName(b)).Tooltip(blockName(b))
	// TODO(mygo 1.0): Dragging() is gone: use .OnDragging(func(bool) { … })
	if el.Dragging() {
		st.seenDragging, st.seenDrag = true, b
		// Its copy follows the pointer lifted, as the place it left
		// shows under the outline on top of it.
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		el.Rotate(-2).Shadow(0, 4, 14, 0, style.RGB(0, 0, 0).Alpha(0.25)).Border(1, style.Palette.Accent)
	}
	el.Children(func() {
		ui.Row().Style(style.Gap(thumbGripGap), style.Align(style.Center)).Children(func() {
			ui.Icon(icons.Get("grip-vertical")).Style(style.FontSize(thumbGripSize), style.Width(thumbGripSize), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
			ui.Text(blockShortName(b)).Style(style.FontSize(thumbNameSize), style.SingleLine(true))
		})
		bar := func(w float32, color style.Color, h float32) {
			// TODO(mygo 1.0): .Background(style.Palette.TextMuted.Alpha(0.15)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Width(style.Fill), style.Height(h), style.Radius(h/2), style.Background(style.Palette.TextMuted.Alpha(0.15))).Children(func() {
				ui.Box().Style(style.Width(w), style.Height(h), style.Radius(h/2), style.Background(color))
			})
		}
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch b {
		case blockMonitor:
			bar(14, colors.cpu, 4)
			bar(46, colors.mem, 4)
			bar(6, colors.swap, 4)
			// TODO(mygo 1.0): .Background(colors.cpu.Alpha(0.35)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(style.Fill), style.Height(16), style.Radius(2), style.Background(colors.cpu.Alpha(0.35)))
		case blockSessions:
			ui.Box().Style(style.Width(style.Fill), style.Height(8), style.Radius(2), style.Background(style.Palette.Accent))
			for range 3 {
				// TODO(mygo 1.0): .Background(style.Palette.TextMuted.Alpha(0.15)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(style.Fill), style.Height(6), style.Radius(2), style.Background(style.Palette.TextMuted.Alpha(0.15)))
			}
		case blockPanel:
			ui.Row().Style(style.Gap(6), style.Overflow(style.Clip)).Children(func() {
				for i, name := range panelTabNames {
					t := ui.Text(name()).Style(style.FontSize(10), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
					if i == 0 {
						// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
						t.TextColor(style.Palette.Accent)
					}
				}
			})
			for range 2 {
				// TODO(mygo 1.0): .Background(style.Palette.TextMuted.Alpha(0.15)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(style.Fill), style.Height(5), style.Radius(2), style.Background(style.Palette.TextMuted.Alpha(0.15)))
			}
		}
	})
}

// thumbTerminal is the terminal in the thumbnail: dark, with a lock and
// "Fixed", taking no drag; dimmed while a block is dragged.
func (a *App) thumbTerminal() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(5, 6), style.Gap(3), style.Background(style.RGB(36, 36, 36)), style.Overflow(style.Clip)).
		Role(ui.RoleGroup).Label(locales.LayoutTerminal() + ", " + locales.LayoutFixed()).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(locales.LayoutTerminal()).Style(style.FontSize(12), style.TextColor(style.RGB(230, 230, 230)), style.SingleLine(true))
			ui.Row().Style(style.Gap(2), style.Padding(1, 4), style.Radius(3), style.BorderWidth(1), style.BorderColor(style.RGB(110, 110, 110)), style.Align(style.Center)).Children(func() {
				ui.Icon(icons.Get("lock")).Style(style.FontSize(10), style.TextColor(style.RGB(170, 170, 170)))
				ui.Text(locales.LayoutFixed()).Style(style.FontSize(10), style.TextColor(style.RGB(170, 170, 170)), style.SingleLine(true))
			})
		})
		for i, w := range []float32{0.55, 0.4, 0.3} {
			color := style.RGB(150, 150, 150).Alpha(0.5)
			if i == 0 {
				color = style.RGB(110, 190, 120).Alpha(0.7)
			}
			// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .MaxWidth(w * 300) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(style.Fill), style.Height(5), style.Radius(2), style.Background(color), style.MaxWidth(w*300))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.layoutUI.dragging {
			// TODO(mygo 1.0): .Background(dimColor()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Background(dimColor()))
		}
	})
}

// layoutLabelWidth is the width of the labels before the first select
// of a row, which lines the selects up.
const layoutLabelWidth = 96

// layoutPresetSize is the presets' font size.
const layoutPresetSize float32 = 12.5

// layoutSelects are the selects of the blocks' places, each listing the
// places its block may take; choosing a taken one moves the block there
// as a drop does.
func (a *App) layoutSelects() {
	sel := func(b block, first bool) {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			label := ui.Text(blockName(b)).Style(style.SingleLine(true))
			if first {
				// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
				label.Width(layoutLabelWidth)
			}
			slots := blockSlots[b]
			names := make([]string, len(slots))
			chosen := ""
			for i, s := range slots {
				names[i] = slotName(s)
				if s == a.layout[b] {
					chosen = names[i]
				}
			}
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if ui.Select(&chosen, names).Style(style.Width(170)).Label(locales.LayoutPositionOf(blockName(b))).Changed() {
				for i, n := range names {
					if n == chosen {
						a.placeBlock(b, slots[i])
					}
				}
			}
		})
	}
	ui.Row().Style(style.Gap(20), style.Wrap(true)).Children(func() {
		sel(blockMonitor, true)
		sel(blockSessions, false)
	})
	sel(blockPanel, true)
}

// layoutPresetRow is the presets, the one the window matches pressed.
func (a *App) layoutPresetRow() {
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
		// A little smaller than the selects, so that the four fit beside
		// their label in the window at its default width.
		ui.Text(locales.LayoutPresets()).Style(style.SingleLine(true), style.Margin(0, 4, 0, 0))
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, p := range layoutPresets {
			on := a.layout.shown() == p.l.shown()
			// TODO(mygo 1.0): ui.Toggle takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
			b := ui.Toggle(&on, "").Style(style.Padding(5, 9)).Label(p.name())
			if on {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				b.Border(1, style.Palette.Accent).Background(style.Palette.Accent.Alpha(0.08))
			}
			b.Children(func() {
				t := ui.Text(p.name()).Style(style.FontSize(layoutPresetSize), style.SingleLine(true))
				if on {
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					t.TextColor(style.Palette.Accent)
				}
			})
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if b.Changed() {
				a.setLayout(p.l)
			}
		}
	})
}
