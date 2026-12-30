package app

import (
	"slices"
	"strings"
	"time"

	"finallyshell/internal/icons"
	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fileSearchDelay is how long typing in the file panel's search waits
// before the rows are filtered.
const fileSearchDelay = 250 * time.Millisecond

// fileSearch is the file panel's search of the current folder.
type fileSearch struct {
	open  bool // the field shows, rather than the magnifier button
	focus bool // give the field the keyboard focus as it is built
	// text is what the field holds; filter is the text the rows show,
	// once typing has paused.
	text, filter string
	timer        *time.Timer

	// shownFrom and shownFilter are the entries and the filter the rows
	// were derived from.
	shownFrom   []remotefs.Entry
	shownFilter string
}

// rows are the rows the table shows: f.entries, sorted, less those whose
// name does not hold the filter, without case. They are derived here
// alone, again whenever the sort, the filter or the entries changed, as
// when a test sets f.entries itself; the cursor stays on its name, and
// rows the filter hides are no longer chosen.
func (f *fileState) rows() []remotefs.Entry {
	switch {
	case f.needsSort():
		f.sortEntries()
	case f.search.shownFilter != f.search.filter || !sameEntries(f.search.shownFrom, f.entries):
		f.deriveRows(f.cursorName())
	}
	return f.shown
}

// deriveRows makes f.shown from f.entries and the filter, and puts the
// cursor on the row named cursor, if it shows.
func (f *fileState) deriveRows(cursor string) {
	f.shown = f.entries
	if q := strings.ToLower(f.search.filter); q != "" {
		f.shown = make([]remotefs.Entry, 0, len(f.entries))
		for _, e := range f.entries {
			if strings.Contains(strings.ToLower(e.Name), q) {
				f.shown = append(f.shown, e)
			}
		}
	}
	f.search.shownFrom, f.search.shownFilter = f.entries, f.search.filter
	f.row = slices.IndexFunc(f.shown, func(e remotefs.Entry) bool { return cursor != "" && e.Name == cursor })
	// What is chosen is what shows chosen: Delete or Download never acts
	// on a row the search hides, nor does it come back chosen.
	if f.chosen.Len() > 0 {
		shown := make(map[string]bool, len(f.shown))
		for _, e := range f.shown {
			shown[e.Name] = true
		}
		var hidden []string
		for name := range f.chosen.All() {
			if !shown[name] {
				hidden = append(hidden, name)
			}
		}
		for _, name := range hidden {
			f.chosen.Remove(name)
		}
	}
}

// sameEntries tells whether x and y are the same slice, not merely equal.
func sameEntries(x, y []remotefs.Entry) bool {
	return len(x) == len(y) && (len(x) == 0 || &x[0] == &y[0])
}

// searchFiles filters the table once typing in the search field pauses,
// at once when it is emptied.
func (a *App) searchFiles(s *Session) {
	f := &s.files
	f.search.stopTimer()
	if f.search.text == "" {
		f.search.filter = ""
		return
	}
	dir := f.cwd
	f.search.timer = time.AfterFunc(fileSearchDelay, func() {
		a.post(func() {
			// The panel may have moved to another folder meanwhile.
			if f.cwd == dir {
				f.search.filter = f.search.text
			}
		})
	})
}

func (fs *fileSearch) stopTimer() {
	if fs.timer != nil {
		fs.timer.Stop()
		fs.timer = nil
	}
}

// closeSearch empties the search and folds the field back into the
// magnifier button; every row shows again once they are derived.
func (f *fileState) closeSearch() {
	f.search.stopTimer()
	f.search.open, f.search.focus = false, false
	f.search.text, f.search.filter = "", ""
}

// The open search field shares the toolbar's room with the path bar,
// which takes four parts to its three, up to fileSearchWidth: the path
// bar keeps most of its width in a narrow panel, as in the right column.
const (
	fileSearchWidth    = 200
	fileSearchMinWidth = 56
	fileSearchGrow     = 3
	filePathGrow       = 4
)

// fileSearchField is the search in the file panel's toolbar: a magnifier
// button, which opens the field in its place. Escape or the field's ×
// empties it and folds it again, as the focus leaving it empty does;
// while it filters the rows it stays open, showing that they are.
func (a *App) fileSearchField(s *Session) {
	c := ui.Current()
	f := &s.files
	fs := &f.search
	if !fs.open {
		// TODO(mygo 1.0): this handler changes fs.open, fs.focus, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		widgets.IconButton("search", locales.SearchFiles()).OnClick(func() {
			fs.open, fs.focus = true, true
		})
		return
	}
	t := c.Theme()
	// As MyGo's SearchField looks, whose own Escape and × empty the field
	// but keep it.
	// Its padding and gaps are a little tighter than a text input's, for
	// the room it has in a narrow panel.
	// TODO(mygo 1.0): .Padding(t.Space(1.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	box := ui.Row().Key("file-search").Style(style.Align(style.Center), style.Gap(4), style.Padding(t.Space(1.5), 6), style.Radius(t.Radius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Cursor(style.CursorText), style.Grow(fileSearchGrow), style.MaxWidth(fileSearchWidth), style.MinWidth(fileSearchMinWidth))
	var in ui.Element
	clear := false
	box.Children(func() {
		ui.Icon(icons.Get("search")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep fs.text in a *ui.Signal and pass it
		in = ui.TextInputBase(&fs.text).
			Placeholder(locales.SearchFiles()).Style(style.Grow(1), style.MinWidth(0)).
			Label(locales.SearchFiles())
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if fs.text != "" {
			x := ui.Box().Style(style.Width(14), style.Height(14), style.Align(style.Center), style.Justify(style.Center), style.Radius(7), style.NoShrink(true), style.Cursor(style.CursorDefault)).
				Role(ui.RoleButton).Label(locales.ClearFileSearch()).Tooltip(locales.ClearFileSearch())
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if x.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				x.Background(style.Palette.Text.Alpha(0.07))
			}
			x.Children(func() { ui.Icon(icons.Get("x")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)) })
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			clear = x.Clicked()
		}
	})
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case in.Focused():
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		box.Border(1, style.Palette.Accent)
	case box.Hovered():
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		box.Border(1, style.Palette.Border.Mix(style.Palette.Text, 0.25))
	}
	if fs.focus {
		// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
		in.Focus()
		fs.focus = false
	}
	box.OnClick(func() {
		in.Focus()
	})
	// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
	// TODO(mygo 1.0): FocusLeft() is gone: run the code in .OnFocusLeave(func() { … })
	switch {
	case clear || in.Shortcut(0, ui.KeyEscape):
		f.closeSearch()
		f.focusTable = true
	case in.Changed():
		a.searchFiles(s)
	case in.Submitted():
		// Enter filters without waiting.
		fs.stopTimer()
		fs.filter = fs.text
	case fs.text == "" && in.FocusLeft() && !in.FocusWithin():
		f.closeSearch()
	}
}

// fileSearchInputInset is how far the open field's input is from the
// field's start: its padding, the magnifier and the gap after it.
const fileSearchInputInset = 6 + 13 + 4
