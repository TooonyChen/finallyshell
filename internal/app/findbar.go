package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// findState is a pane's find bar: whether it shows, what it looks for,
// and the match chosen, which the terminal's search keeps.
type findState struct {
	open  bool
	query string
	// opened counts the times the bar was asked to open, so that the key
	// focuses its field again while it shows.
	opened int
	// box is the bar's box, while it shows.
	box ui.Element
}

// openFind shows the find bar of the selected session's focused pane,
// over its terminal, its field focused with the last text selected.
func (a *App) openFind() {
	if s := a.current(); s != nil && s.term() != nil {
		s.pane().find.show()
	}
}

// show shows the bar, its field focused.
func (f *findState) show() {
	f.open = true
	f.opened++
}

// findText shows p's find bar looking for the first line of text that is
// not blank.
func (a *App) findText(p *pane, text string) {
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" {
			p.find.query = line
			p.find.show()
			p.term.Search(line)
			return
		}
	}
}

// findBar shows p's find bar over its terminal at the top right, as
// Ghostty's: MyGo's find bar, driving the terminal's search, which
// highlights the matches and counts them. Enter goes to the next match,
// up into the scrollback, Shift+Enter back down, as do F3 and Shift+F3
// (Cmd+G and Shift+Cmd+G on macOS); Escape and Done close it and give the
// keyboard back to the terminal, view.
func (a *App) findBar(p *pane, view ui.Element) {
	f, term := &p.find, p.term
	open := a.bind(func() bool { return f.open }, func(on bool) {
		f.open = on
		if !on {
			term.EndSearch()
			view.Focus()
		}
	})
	query := a.bind(func() string { return f.query }, func(q string) {
		f.query = q
		term.Search(q) // "" ends it
	})
	// The match chosen, 0 the newest: the terminal's search keeps it.
	chosen := func() int { return max(term.SearchStatus().Selected-1, 0) }
	match := a.bind(chosen, func(v int) {
		total := term.SearchStatus().Total
		if total < 2 {
			return
		}
		// The bar steps round the matches by one: forward is the
		// terminal's next, toward older output.
		if (v-chosen()+total)%total == 1 {
			term.SearchNext()
		} else {
			term.SearchPrevious()
		}
	})
	ui.Show(open, func() {
		if f.query != term.SearchStatus().Text {
			term.Search(f.query) // the last text, looked for again
		}
		var bar *ui.FindBarElement
		f.box = ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Right(16), style.Width(460), style.MaxWidth(style.Percent(92)), style.ZIndex(2), style.Overflow(style.Clip), style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: style.RGBA(0, 0, 0, 0.35)}), style.Radius(0, 0, 6, 6))
		f.box.Children(func() {
			bar = ui.FindBar(open, query, a.live(func() int { return term.SearchStatus().Total }), match)
		})
		// The key of finding again, while the bar shows.
		first := f.opened
		ui.Watch(a.live(func() int { return f.opened }), func(n, _ int) {
			if n != first {
				bar.Focus()
			}
		})
	})
}
