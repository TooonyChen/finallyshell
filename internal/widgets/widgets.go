// Package widgets holds small controls the app's views share. They keep
// no state of their own and take their colors from the window's theme.
// What changes in them is given as a function, which they follow.
package widgets

import (
	"math"
	"strconv"

	"finallyshell/internal/icons"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// iconBox is the box of an IconButton, tinted while the pointer is on it.
var iconBox = style.Of(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center),
	style.Radius(5), style.NoShrink(true), style.Hover(style.Background(style.Palette.Text.Alpha(0.07))))

// IconButton is a small square button showing an icon, named by label,
// which is also its tooltip.
func IconButton[V ui.StringValue](icon string, label V) ui.Element {
	return IconButtonBadge(icon, label, nil)
}

// ToggleIconButton is an IconButton that stays pressed while on, as a
// toggle button: tinted with the accent then. Its handler flips the value.
func ToggleIconButton[V ui.StringValue](icon string, label V, on func() bool) ui.Element {
	return ui.Box().Key(icon).Role(ui.RoleToggleButton).Checked(on).Label(label).Tooltip(label).
		Style(iconBox, style.Dynamic(func() style.Attr {
			if on() {
				tint := style.Background(style.Palette.Accent.Alpha(0.16))
				return style.Of(tint, style.Hover(tint))
			}
			return style.Of()
		})).Children(func() {
		ui.Icon(icons.Get(icon)).Style(style.FontSize(15), style.TextColor(func() style.Color {
			if on() {
				return style.Palette.Accent
			}
			return style.Palette.TextMuted
		}))
	})
}

// IconButtonBadge is an IconButton with what count returns in a small
// badge at its top right corner, none for 0 or a nil count.
func IconButtonBadge[V ui.StringValue](icon string, label V, count func() int) ui.Element {
	return ui.Box().Key(icon).Style(iconBox).Role(ui.RoleButton).Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
		if count == nil {
			return
		}
		ui.Show(func() bool { return count() > 0 }, func() {
			ui.Text(func() string {
				if n := count(); n <= 99 {
					return strconv.Itoa(n)
				}
				return "99+"
			}).Style(style.FontSize(9), style.FontWeight(style.Bold), style.TextColor(style.Palette.AccentText), style.Background(style.Palette.Accent), style.MinWidth(13), style.Height(13), style.Radius(6.5), style.Padding(0, 3, 0, 3), style.TextAlign(style.Center), style.Position(style.Absolute), style.Top(-3), style.Right(-4), style.ZIndex(1)).AccessHidden(true)
		})
	})
}

// Muted is text in the theme's secondary color.
func Muted[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.TextColor(style.Palette.TextMuted))
}

// The colors of the bars and charts around what they show: the track and
// the outline of a bar, and the outline of a chart, which is filled with
// the theme's background.
var (
	barTrack    = style.LightDark(style.Hex("#e5e7eb"), style.Hex("#2a2a2f"))
	barBorder   = style.LightDark(style.Hex("#d1d5db"), style.Hex("#3f3f46"))
	chartBorder = style.LightDark(style.Hex("#e5e7eb"), style.Hex("#2e2e33"))
)

// UsageBar is a labeled bar filled to frac, from 0 to 1, with text over
// it, as FinalShell's CPU and memory bars.
func UsageBar(label string, frac func() float64, text func() string, fill style.Color) {
	ui.Row().Style(style.Gap(6)).Children(func() {
		ui.Text(label).Style(style.Width(34), style.NoShrink(true), style.SingleLine(true))
		ui.Box().Style(style.Grow(1), style.Height(18), style.Background(barTrack), style.BorderWidth(1), style.BorderColor(barBorder), style.Overflow(style.Clip)).Children(func() {
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Bottom(0), style.Width(func() style.Length {
				return style.Percent(float32(math.Max(0, math.Min(1, frac())) * 100))
			}), style.Background(fill))
			ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, 6, 0, 6), style.Align(style.Center), style.ZIndex(1)).Children(func() {
				ui.Text(text).Style(style.FontSize(12), style.SingleLine(true))
			})
		})
	})
}

// Sparkline draws what series returns as bars side by side, the newest on
// the right, in a box with room for n samples, labeled with the largest
// value. With a nil series it is an empty box, which stays so.
func Sparkline(n int, series func() [][]float64, colors []style.Color, format func(float64) string) {
	peakOf := func(series [][]float64) float64 {
		peak := 0.0
		for _, s := range series {
			for _, v := range s {
				peak = math.Max(peak, v)
			}
		}
		return peak
	}
	var shown [][]float64
	chart := ui.Box().Style(style.Height(46), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(chartBorder)).Draw(func(p *ui.Painter, r ui.Rect) {
		peak := peakOf(shown)
		if peak <= 0 {
			return
		}
		step := (r.W - 2) / float32(n)
		for si, s := range shown {
			for i, v := range s {
				x := r.X + 1 + float32(n-len(s)+i)*step
				h := float32(v/peak) * (r.H - 4)
				w := max(step*0.6, 1)
				if len(shown) > 1 {
					w = max(step*0.4, 1)
					x += float32(si) * step * 0.45
				}
				p.Fill(ui.Rect{X: x, Y: r.Y + r.H - 2 - h, W: w, H: h}, colors[si], 0)
			}
		}
	}).Children(func() {
		peak := func() string { return format(0) }
		if series != nil {
			peak = func() string { return format(peakOf(series())) }
		}
		ui.Text(peak).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.Position(style.Absolute), style.Top(1), style.Left(1), style.Padding(0, 3), style.Radius(3), style.Background(style.Palette.Background.Alpha(0.85)), style.ZIndex(1))
	})
	if series == nil {
		return
	}
	ui.Effect(func() {
		shown = series()
		chart.Repaint()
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
func StatusDot[V style.ColorValue](color V) ui.Element {
	return ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(color), style.NoShrink(true))
}

// MiddleEllipsis shortens s by its middle, with an ellipsis, to fit in
// width DIPs at the font size size, as a long path keeps its start and
// its last folder.
func MiddleEllipsis(s string, width, size float32) string {
	c := ui.Current()
	fits := func(t string) bool { return c.ShapeText(t, style.FontSize(size), 0).Width <= width }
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
func MiddleText(s func() string, size, pad float32) ui.Element {
	box := ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip))
	width := box.Size()
	return box.Children(func() {
		ui.Text(func() string {
			text := s()
			if w := width.Get().Width - 2*pad - 1; w > 0 {
				return MiddleEllipsis(text, w, size)
			}
			return text
		}).Style(style.FontSize(size), style.SingleLine(true), style.Padding(0, pad, 0, pad))
	})
}
