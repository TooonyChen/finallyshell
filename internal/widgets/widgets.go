// Package widgets holds small controls the app's views share. They keep
// no state of their own and take their colors from the window's theme.
package widgets

import (
	"math"
	"strconv"

	"finallyshell/internal/icons"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// IconButton is a small square button showing an icon, named by label,
// which is also its tooltip. Ask Clicked on what it returns.
func IconButton(icon, label string) ui.Element {
	return IconButtonBadge(icon, label, 0)
}

// ToggleIconButton is an IconButton that stays pressed while on, as a
// toggle button: tinted with the accent then. Ask Clicked on what it
// returns, and flip the value.
func ToggleIconButton(icon, label string, on bool) ui.Element {
	b := ui.Box().Key(icon+"|"+label).Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(5), style.NoShrink(true)).Role(ui.RoleToggleButton).Checked(on).Label(label).Tooltip(label)
	color := style.Palette.TextMuted
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case on:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.Accent.Alpha(0.16))
		color = style.Palette.Accent
	case b.Hovered():
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.Text.Alpha(0.07))
	}
	b.Children(func() {
		ui.Icon(icons.Get(icon)).Style(style.FontSize(15), style.TextColor(color))
	})
	return b
}

// IconButtonBadge is an IconButton with count in a small badge at its
// top right corner, none for 0.
func IconButtonBadge(icon, label string, count int) ui.Element {
	b := ui.Box().Key(icon+"|"+label).Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(5), style.NoShrink(true)).Role(ui.RoleButton).Label(label).Tooltip(label)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.Text.Alpha(0.07))
	}
	b.Children(func() {
		ui.Icon(icons.Get(icon)).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
		if count > 0 {
			text := strconv.Itoa(count)
			if count > 99 {
				text = "99+"
			}
			ui.Text(text).Style(style.FontSize(9), style.FontWeight(style.Bold), style.TextColor(style.Palette.AccentText), style.Background(style.Palette.Accent), style.MinWidth(13), style.Height(13), style.Radius(6.5), style.Padding(0, 3, 0, 3), style.TextAlign(style.Center), style.Position(style.Absolute), style.Top(-3), style.Right(-4), style.ZIndex(1)).AccessHidden(true)
		}
	})
	return b
}

// Muted is text in the theme's secondary color.
func Muted(s string) ui.Element {
	return ui.Text(s).Style(style.TextColor(style.Palette.TextMuted))
}

// chartColors are the colors of the bars and charts around what they
// show, for the window's theme: the track and the outline of a bar, and
// the outline of a chart, which is filled with the theme's background.
func chartColors(t *ui.Theme) (track, barBorder, chartBorder style.Color) {
	if t.Dark {
		return style.Hex("#2a2a2f"), style.Hex("#3f3f46"), style.Hex("#2e2e33")
	}
	return style.Hex("#e5e7eb"), style.Hex("#d1d5db"), style.Hex("#e5e7eb")
}

// UsageBar is a labeled bar filled to frac, from 0 to 1, with text over
// it, as FinalShell's CPU and memory bars.
func UsageBar(label string, frac float64, text string, fill style.Color) {
	c := ui.Current()
	frac = math.Max(0, math.Min(1, frac))
	track, border, _ := chartColors(c.Theme())
	ui.Row().Style(style.Gap(6)).Children(func() {
		ui.Text(label).Style(style.Width(34), style.NoShrink(true), style.SingleLine(true))
		// TODO(mygo 1.0): .Background(track) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Grow(1), style.Height(18), style.Background(track), style.BorderWidth(1), style.BorderColor(border), style.Overflow(style.Clip)).Children(func() {
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Bottom(0), style.Width(style.Percent(float32(frac*100))), style.Background(fill))
			ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, 6, 0, 6), style.Align(style.Center), style.ZIndex(1)).Children(func() {
				ui.Text(text).Style(style.FontSize(12), style.SingleLine(true))
			})
		})
	})
}

// Sparkline draws series as bars side by side, the newest on the right,
// in a box room for n samples wide, labeled with the largest value.
func Sparkline(n int, series [][]float64, colors []style.Color, format func(float64) string) {
	c := ui.Current()
	peak := 0.0
	for _, s := range series {
		for _, v := range s {
			peak = math.Max(peak, v)
		}
	}
	t := c.Theme()
	_, _, border := chartColors(t)
	// TODO(mygo 1.0): .Border(border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Height(46), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(border)).Draw(func(p *ui.Painter, r ui.Rect) {
		if peak <= 0 {
			return
		}
		step := (r.W - 2) / float32(n)
		for si, s := range series {
			for i, v := range s {
				x := r.X + 1 + float32(n-len(s)+i)*step
				h := float32(v/peak) * (r.H - 4)
				w := max(step*0.6, 1)
				if len(series) > 1 {
					w = max(step*0.4, 1)
					x += float32(si) * step * 0.45
				}
				p.Fill(ui.Rect{X: x, Y: r.Y + r.H - 2 - h, W: w, H: h}, colors[si], 0)
			}
		}
	}).Children(func() {
		// TODO(mygo 1.0): .Background(style.Palette.Background.Alpha(0.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(format(peak)).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.Position(style.Absolute), style.Top(1), style.Left(1), style.Padding(0, 3), style.Radius(3), style.Background(style.Palette.
			Background.Alpha(0.85)), style.ZIndex(1))
	})
}

// Field is a form row: a label, then what fn builds.
func Field(label string, fn func()) {
	ui.Row().Style(style.Gap(10)).Children(func() {
		ui.Text(label).Style(style.Width(84), style.NoShrink(true))
		ui.Row().Style(style.Grow(1), style.Gap(8)).Children(fn)
	})
}

// StatusDot is a small colored circle.
func StatusDot(color style.Color) ui.Element {
	return ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(color), style.NoShrink(true))
}

// MiddleEllipsis shortens s by its middle, with an ellipsis, to fit in
// width DIPs at the font size size, as a long path keeps its start and
// its last folder.
func MiddleEllipsis(s string, width, size float32) string {
	c := ui.Current()
	fits := func(t string) bool {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		w, _ := c.MeasureText(0, ui.Span{Text: t, Style: style.FontSize(size)})
		return w <= width
	}
	if fits(s) {
		return s
	}
	r := []rune(s)
	cut := func(keep int) string {
		head := (keep + 1) / 2
		return string(r[:head]) + "…" + string(r[len(r)-(keep-head):])
	}
	lo, hi := 0, len(r)-1 // the runes kept
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fits(cut(mid)) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return cut(lo)
}

// MiddleText is s on one line, in a box that grows to the room its row
// leaves, shortened by its middle (MiddleEllipsis) to the width the box
// had in the last frame. Style the box with what it returns; padding
// goes on the text, as pad DIPs on each side.
func MiddleText(s string, size, pad float32) ui.Element {
	box := ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip))
	text := s
	if w := box.Bounds().W - 2*pad - 1; w > 0 {
		text = MiddleEllipsis(s, w, size)
	}
	box.Children(func() {
		ui.Text(text).Style(style.FontSize(size), style.SingleLine(true), style.Padding(0, pad, 0, pad))
	})
	return box
}
