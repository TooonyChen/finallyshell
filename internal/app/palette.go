package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// The app has a light and a dark look, and shows the one of the system's
// appearance, or the one the user chose in Options › General, which
// forces the app's appearance (options_appearance.go). Each window picks
// its look as it opens (useTheme), and follows the appearance MyGo gives it.

// newTheme is MyGo's theme t made compact, with fonts that cover Chinese.
func newTheme(t *ui.Theme) *ui.Theme {
	t.Spacing = 3
	t.FontSize = 13
	t.Font = "Microsoft YaHei UI, PingFang SC, Noto Sans CJK SC, WenQuanYi Zen Hei, system-ui"
	return t
}

// The app's two themes, made once: the light one and the dark one.
var (
	lightTheme = newTheme(ui.LightTheme())
	darkTheme  = newTheme(ui.DarkTheme())
)

// theme is the theme of the appearance the windows show: every window
// follows the same one. It is for what is not a view, as the colors a
// program in a terminal is told. Views take their colors from
// style.Palette and colors, which follow the window's theme as they
// paint, and ask isDark for the rest.
var theme = lightTheme

// shownDark tells whether theme is the dark one, for bindings that follow
// the appearance through the app's state, as the terminal's colors.
var shownDark = ui.NewSignal(false)

// useTheme gives the window being made the app's themes, and has theme
// follow its appearance.
func useTheme() {
	c := ui.Current()
	c.SetThemes(lightTheme, darkTheme)
	ui.Watch(isDark, func(dark, _ bool) {
		theme = lightTheme
		if dark {
			theme = darkTheme
		}
		shownDark.Set(dark)
	})
}

// isDark tells whether the window shows the dark theme, followed where a
// binding asks.
func isDark() bool { return ui.Current().Theme().Dark }

// space is n units of the themes' spacing, the same in both.
func space(n float32) float32 { return lightTheme.Space(n) }

// palette is the app's colors besides its theme's, for one appearance.
type palette struct {
	// sidebar is the gray of the side panel, as FinalShell's, and of the
	// bars around the file editor's text.
	sidebar s.Color
	// line divides parts of a window: under tab strips and toolbars,
	// between toolbar groups, around the file editor's text.
	line s.Color
	// rowLine is the fainter line between the rows of a list.
	rowLine s.Color
	// frame outlines the side panel's tables and divides its halves.
	frame s.Color
	// procTable and diskTable fill the side panel's tables; procHead
	// and procHeadText are the process table's header.
	procTable, diskTable   s.Color
	procHead, procHeadText s.Color
	// cpu, mem and swap fill the side panel's usage bars, with the
	// theme's text over them.
	cpu, mem, swap s.Color
	// tx and rx are the upload and download speeds.
	tx, rx s.Color
	// tableHead is the header row of the start page's table; note is the
	// box of details in a dialog.
	tableHead, note s.Color
	// dangerBanner and warningBanner fill the file editor's notes above
	// the text.
	dangerBanner, warningBanner s.Color
	// problemText and warningText are the shortcuts page's notes on a
	// key: one that cannot be used, and a conflict.
	problemText, warningText s.Color
	// activeLine is the line with the caret in the file editor, and
	// lineNumber its line numbers.
	activeLine, lineNumber s.Color
}

// colors are the app's colors in the window's appearance, each picked as
// it paints.
var colors = pairPalettes(&lightColors, &darkColors)

func pairPalettes(l, d *palette) *palette {
	return &palette{
		sidebar:       s.LightDark(l.sidebar, d.sidebar),
		line:          s.LightDark(l.line, d.line),
		rowLine:       s.LightDark(l.rowLine, d.rowLine),
		frame:         s.LightDark(l.frame, d.frame),
		procTable:     s.LightDark(l.procTable, d.procTable),
		diskTable:     s.LightDark(l.diskTable, d.diskTable),
		procHead:      s.LightDark(l.procHead, d.procHead),
		procHeadText:  s.LightDark(l.procHeadText, d.procHeadText),
		cpu:           s.LightDark(l.cpu, d.cpu),
		mem:           s.LightDark(l.mem, d.mem),
		swap:          s.LightDark(l.swap, d.swap),
		tx:            s.LightDark(l.tx, d.tx),
		rx:            s.LightDark(l.rx, d.rx),
		tableHead:     s.LightDark(l.tableHead, d.tableHead),
		note:          s.LightDark(l.note, d.note),
		dangerBanner:  s.LightDark(l.dangerBanner, d.dangerBanner),
		warningBanner: s.LightDark(l.warningBanner, d.warningBanner),
		problemText:   s.LightDark(l.problemText, d.problemText),
		warningText:   s.LightDark(l.warningText, d.warningText),
		activeLine:    s.LightDark(l.activeLine, d.activeLine),
		lineNumber:    s.LightDark(l.lineNumber, d.lineNumber),
	}
}

var lightColors = palette{
	sidebar:       s.Hex("#f3f4f6"),
	line:          s.Hex("#e5e7eb"),
	rowLine:       s.Hex("#f1f5f9"),
	frame:         s.Hex("#d1d5db"),
	procTable:     s.Hex("#fafafa"),
	diskTable:     s.Hex("#ffffff"),
	procHead:      s.Hex("#60a5fa"),
	procHeadText:  s.Hex("#ffffff"),
	cpu:           s.Hex("#86efac"),
	mem:           s.Hex("#fdba74"),
	swap:          s.Hex("#93c5fd"),
	tx:            s.Hex("#ea580c"),
	rx:            s.Hex("#16a34a"),
	tableHead:     s.Hex("#f9fafb"),
	note:          s.Hex("#f3f4f6"),
	dangerBanner:  s.Hex("#fef2f2"),
	warningBanner: s.Hex("#fffbeb"),
	problemText:   s.Hex("#b91c1c"),
	warningText:   s.Hex("#a16207"),
	activeLine:    s.Hex("#f6f7f9"),
	lineNumber:    s.Hex("#9ca3af"),
}

// darkColors are lightColors for the dark theme's background (#18181b):
// the panels a little lighter than it, the tables in them darker, and
// the fills under text deep enough for the theme's light text.
var darkColors = palette{
	sidebar:       s.Hex("#202024"),
	line:          s.Hex("#2e2e33"),
	rowLine:       s.Hex("#232327"),
	frame:         s.Hex("#3f3f46"),
	procTable:     s.Hex("#1b1b1e"),
	diskTable:     s.Hex("#18181b"),
	procHead:      s.Hex("#1d4ed8"),
	procHeadText:  s.Hex("#ffffff"),
	cpu:           s.Hex("#166534"),
	mem:           s.Hex("#9a3412"),
	swap:          s.Hex("#1e40af"),
	tx:            s.Hex("#fb923c"),
	rx:            s.Hex("#4ade80"),
	tableHead:     s.Hex("#202024"),
	note:          s.Hex("#27272a"),
	dangerBanner:  s.Hex("#3b1d1f"),
	warningBanner: s.Hex("#3a2c12"),
	problemText:   s.Hex("#f87171"),
	warningText:   s.Hex("#facc15"),
	activeLine:    s.RGBA(255, 255, 255, 0.045),
	lineNumber:    s.Hex("#71717a"),
}

// Colors that read on both backgrounds.
var (
	// folderColor is the app's own folder icon.
	folderColor = s.Hex("#eab308")
	// The side panel's charts: upload and download, and latency.
	txChart, rxChart, latencyChart = s.Hex("#fb923c"), s.Hex("#4ade80"), s.Hex("#60a5fa")
)

// codeThemes are the file editor's colors on each theme: the editor's
// own, with the app's accent, and the line with the caret faint.
var codeThemes = [2]*editor.Theme{newCodeTheme(lightTheme, &lightColors), newCodeTheme(darkTheme, &darkColors)}

func newCodeTheme(t *ui.Theme, p *palette) *editor.Theme {
	th := editor.DefaultTheme(t)
	th.ActiveLine = p.activeLine
	th.LineNumber = p.lineNumber
	sel := float32(0.18)
	if t.Dark {
		sel = 0.35
	}
	th.Selection = t.Accent.Alpha(sel)
	th.InactiveSelection = t.Accent.Alpha(sel * 0.55)
	return th
}

// codeTheme is the file editor's colors in the window's appearance.
func codeTheme() *editor.Theme {
	if isDark() {
		return codeThemes[1]
	}
	return codeThemes[0]
}
