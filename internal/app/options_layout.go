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

// layoutPageState is the Layout page's drag: the block dragged, and the
// place it is over ("" for none).
type layoutPageState struct {
	dragging bool
	drag     block
	over     config.Slot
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
	m.Item(locales.LayoutMenuItem()).OnClick(a.on(a.openLayoutPage))
}

// openLayoutPage opens the options window on the Layout page.
func (a *App) openLayoutPage() {
	a.optionsNav.Page.Set(pageLayout)
	a.openOptions()
	a.redraw()
}

// layoutPage is the Layout page.
func (a *App) layoutPage() {
	ui.OnCleanup(func() { a.layoutUI = layoutPageState{} })
	ui.Column().Style(style.Gap(10)).Children(func() {
		a.layoutHintLine()
		a.layoutThumbnail()
		a.layoutSelects()
		a.layoutPresetRow()
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(4, 0, 0, 0)).Children(func() {
			widgets.Muted(locales.LayoutLocalNote()).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0))
			ui.Button(locales.LayoutRestoreDefaults()).OnClick(a.on(a.restoreDefaultLayout))
		})
	})
}

// layoutHintLine is the page's hint, or, while a block is dragged, what
// dropping it where the pointer is does.
func (a *App) layoutHintLine() {
	st := &a.layoutUI
	ui.Row().Style(style.Height(24), style.Align(style.Center)).Children(func() {
		ui.Show(a.live(func() bool { return st.dragging }), func() {
			text := a.live(func() string { return layoutDropText(a.layout, st.drag, st.over) })
			ui.Row().Style(style.Padding(3, 8), style.Radius(4), style.Background(style.Palette.Accent)).Children(func() {
				ui.Text(text).Style(style.TextColor(style.Palette.AccentText), style.FontSize(12.5), style.SingleLine(true))
			}).Role(ui.RoleStatus).Label(text)
		}, func() { widgets.Muted(locales.LayoutHint()) })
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
// a window's title bar, then the columns and the terminal. The blocks
// stay the elements they are as a drag starts, so that a block dragged
// stays the source of its drag as the empty places appear.
func (a *App) layoutThumbnail() {
	st := &a.layoutUI
	g := ui.NewMemo(a.live(func() thumbGeometry { return a.thumbGeometryFor(a.layout, st.dragging) }))
	size := func(of func(g thumbGeometry) float32) func() float32 {
		return func() float32 { return of(g.Get()) }
	}
	ui.Column().Style(style.Width(size(func(g thumbGeometry) float32 { return g.w })), style.NoShrink(true), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Overflow(style.Clip), style.Background(style.Palette.Background)).
		Role(ui.RoleGroup).Label(locales.OptionsLayout()).Children(func() {
		ui.Row().Style(style.Height(thumbBarHeight), style.Gap(3), style.Padding(0, 6, 0, 6), style.Align(style.Center), style.Background(colors.sidebar), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			for range 3 {
				ui.Box().Style(style.Width(5), style.Height(5), style.Radius(2.5), style.Background(style.Palette.TextMuted.Alpha(0.5)))
			}
		})
		ui.Row().Style(style.Height(size(func(g thumbGeometry) float32 { return g.h })), style.Align(style.Stretch)).Children(func() {
			ui.Show(func() bool { return g.Get().left > 0 }, func() {
				ui.Column().Style(style.Width(size(func(g thumbGeometry) float32 { return g.left })), style.NoShrink(true), style.Background(colors.sidebar), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 1, 0, 0)).Children(func() {
					a.thumbColumn(slotLeftTop, slotLeftBottom, size(func(g thumbGeometry) float32 { return g.h * g.leftPct / 100 }))
				})
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				under := a.live(func() bool { return a.layout[blockPanel] == slotUnderTerminal || st.dragging })
				ui.Box().Style(style.Dynamic(func() style.Attr {
					if under() {
						g := g.Get()
						return style.Of(style.Height(g.h*g.under/100), style.Shrink(0))
					}
					return style.Of(style.Grow(1))
				})).Children(a.thumbTerminal)
				ui.Show(under, func() {
					a.thumbCell(slotUnderTerminal).Style(style.Grow(1), style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border))
				})
			})
			ui.Show(func() bool { return g.Get().right > 0 }, func() {
				ui.Column().Style(style.Width(size(func(g thumbGeometry) float32 { return g.right })), style.NoShrink(true), style.Background(colors.sidebar), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 0, 1)).Children(func() {
					a.thumbColumn(slotRightTop, slotRightBottom, size(func(g thumbGeometry) float32 { return g.h * g.rightPct / 100 }))
				})
			})
		})
	})
}

// thumbColumn is a column of the thumbnail: the blocks of its places,
// top, topH high, over bottom, or the one there is filling it; both
// places while a block is dragged.
func (a *App) thumbColumn(top, bottom config.Slot, topH func() float32) {
	has := func(s config.Slot) bool {
		_, ok := a.layout.at(s)
		return ok || a.layoutUI.dragging
	}
	hasTop, hasBottom := a.live(func() bool { return has(top) }), a.live(func() bool { return has(bottom) })
	ui.Show(hasTop, func() {
		a.thumbCell(top).Style(style.Dynamic(func() style.Attr {
			if hasBottom() {
				return style.Of(style.Height(topH()), style.Shrink(0), style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border))
			}
			return style.Of(style.Grow(1))
		}))
	})
	ui.Show(hasBottom, func() { a.thumbCell(bottom).Style(style.Grow(1)) })
}

// thumbCell is the place s of the thumbnail: its block, and while a block
// is dragged, the outline showing whether that block may go there, which
// takes it.
func (a *App) thumbCell(s config.Slot) ui.Element {
	st := &a.layoutUI
	type held struct {
		b  block
		ok bool
	}
	return ui.Column().Style(style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
		ui.DynamicOn(a.live(func() held { b, ok := a.layout.at(s); return held{b, ok} }), func(h held) {
			if h.ok {
				a.thumbBlock(h.b)
			}
		})
		ui.DynamicOn(a.live(func() held { return held{st.drag, st.dragging} }), func(h held) {
			if h.ok {
				a.thumbOutline(s, h.b)
			}
		})
	})
}

// thumbOutline covers the place s while the block d is dragged.
func (a *App) thumbOutline(s config.Slot, d block) {
	st := &a.layoutUI
	l := a.layout
	// The place the block left covers it fully: its copy follows the
	// pointer.
	inset := float32(2)
	if l[d] == s {
		inset = 0
	}
	over := ui.Column().Style(style.Position(style.Absolute), style.Top(inset), style.Left(inset), style.Right(inset), style.Bottom(inset), style.Radius(4), style.Align(style.Center), style.Justify(style.Center)).
		Role(ui.RoleGroup).Label(slotName(s))
	if !allows(d, s) {
		over.Style(style.Background(dimColor()))
		return
	}
	over.OnDragOver(func(v layoutDrag, on bool) {
		if on && v.b == d {
			st.over = s
		} else if !on && st.over == s {
			st.over = ""
		}
		a.changed()
	}).OnDrop(func(v layoutDrag, _ ui.Point) {
		a.placeBlock(v.b, s)
		a.changed()
	})
	_, taken := l.at(s)
	label := ""
	bg := style.Color(style.Transparent)
	switch {
	case l[d] == s:
		bg = style.Palette.Background
		label = locales.LayoutOriginalPlace()
	case !taken:
		label = slotName(s)
	}
	over.Style(style.BorderWidth(2), style.BorderColor(style.Palette.Accent), style.Dynamic(a.live(func() style.Attr {
		if st.over == s {
			return style.Of(style.BorderStyle(style.Solid), style.Background(style.Palette.Accent.Alpha(0.22)))
		}
		return style.Of(style.BorderStyle(style.Dashed), style.Background(bg))
	})))
	if label != "" {
		over.Children(func() {
			ui.Text(label).Style(style.TextColor(style.Palette.Accent), style.FontSize(12), style.SingleLine(true))
		})
	}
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
	// Its copy follows the pointer lifted, as the place it left shows
	// under the outline on top of it.
	el.OnDragging(func(on bool) {
		*st = layoutPageState{}
		if on {
			st.dragging, st.drag = true, b
		}
		a.changed()
	}).DragLook(style.Rotate(-2), style.Shadow(style.BoxShadow{Y: 4, Blur: 14, Color: style.RGB(0, 0, 0).Alpha(0.25)}), style.BorderWidth(1), style.BorderColor(style.Palette.Accent))
	el.Children(func() {
		ui.Row().Style(style.Gap(thumbGripGap), style.Align(style.Center)).Children(func() {
			ui.Icon(icons.Get("grip-vertical")).Style(style.FontSize(thumbGripSize), style.Width(thumbGripSize), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
			ui.Text(blockShortName(b)).Style(style.FontSize(thumbNameSize), style.SingleLine(true))
		})
		bar := func(w float32, color style.Color, h float32) {
			ui.Row().Style(style.Width(style.Fill), style.Height(h), style.Radius(h/2), style.Background(style.Palette.TextMuted.Alpha(0.15))).Children(func() {
				ui.Box().Style(style.Width(w), style.Height(h), style.Radius(h/2), style.Background(color))
			})
		}
		switch b {
		case blockMonitor:
			bar(14, colors.cpu, 4)
			bar(46, colors.mem, 4)
			bar(6, colors.swap, 4)
			ui.Box().Style(style.Width(style.Fill), style.Height(16), style.Radius(2), style.Background(colors.cpu.Alpha(0.35)))
		case blockSessions:
			ui.Box().Style(style.Width(style.Fill), style.Height(8), style.Radius(2), style.Background(style.Palette.Accent))
			for range 3 {
				ui.Box().Style(style.Width(style.Fill), style.Height(6), style.Radius(2), style.Background(style.Palette.TextMuted.Alpha(0.15)))
			}
		case blockPanel:
			ui.Row().Style(style.Gap(6), style.Overflow(style.Clip)).Children(func() {
				for i, name := range panelTabNames {
					t := ui.Text(name()).Style(style.FontSize(10), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
					if i == 0 {
						t.Style(style.TextColor(style.Palette.Accent))
					}
				}
			})
			for range 2 {
				ui.Box().Style(style.Width(style.Fill), style.Height(5), style.Radius(2), style.Background(style.Palette.TextMuted.Alpha(0.15)))
			}
		}
	})
}

// thumbTerminal is the terminal in the thumbnail: dark, with a lock and
// "Fixed", taking no drag; dimmed while a block is dragged.
func (a *App) thumbTerminal() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(5, 6), style.Gap(3), style.Background(style.RGB(36, 36, 36)), style.Overflow(style.Clip)).
		Role(ui.RoleGroup).Label(func() string { return locales.LayoutTerminal() + ", " + locales.LayoutFixed() }).Children(func() {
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
			ui.Box().Style(style.Width(style.Fill), style.Height(5), style.Radius(2), style.Background(color), style.MaxWidth(w*300))
		}
		ui.Show(a.live(func() bool { return a.layoutUI.dragging }), func() {
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Background(dimColor()))
		})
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
				label.Style(style.Width(layoutLabelWidth))
			}
			a.pick(blockSlots[b], slotName, func() config.Slot { return a.layout[b] }, func(s config.Slot) { a.placeBlock(b, s) }).
				Style(style.Width(170)).Label(locales.LayoutPositionOf(blockName(b)))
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
		for _, p := range layoutPresets {
			on := a.bind(func() bool { return a.layout.shown() == p.l.shown() }, func(bool) { a.setLayout(p.l) })
			ui.Toggle(on, "").Style(style.Padding(5, 9), style.Dynamic(func() style.Attr {
				if on.Get() {
					return style.Of(style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.Background(style.Palette.Accent.Alpha(0.08)))
				}
				return style.Of()
			})).Label(p.name()).Children(func() {
				ui.Text(p.name()).Style(style.FontSize(layoutPresetSize), style.SingleLine(true), style.TextColor(func() style.Color {
					if on.Get() {
						return style.Palette.Accent
					}
					return style.Palette.Text
				}))
			})
		}
	})
}
