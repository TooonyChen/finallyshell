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
	if len(f.chosen.PeekKeys()) > 0 {
		shown := make(map[string]bool, len(f.shown))
		for _, e := range f.shown {
			shown[e.Name] = true
		}
		for _, name := range f.chosen.PeekKeys() {
			if !shown[name] {
				f.chosen.Delete(name)
			}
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
	fs := &s.files.search
	ui.Show(a.live(func() bool { return fs.open }), func() { a.openFileSearch(s) }, func() {
		widgets.IconButton("search", locales.SearchFiles()).OnClick(a.on(func() { fs.open, fs.focus = true, true }))
	})
}

func (a *App) openFileSearch(s *Session) {
	f := &s.files
	fs := &f.search
	leave := a.on(func() {
		f.closeSearch()
		f.focusTable = true
	})
	// As MyGo's SearchField looks, whose own Escape and × empty the field
	// but keep it.
	// Its padding and gaps are a little tighter than a text input's, for
	// the room it has in a narrow panel.
	hover := style.LightDark(lightTheme.Border.Mix(lightTheme.Text, 0.25), darkTheme.Border.Mix(darkTheme.Text, 0.25))
	box := ui.Row().Style(style.Align(style.Center), style.Gap(4), style.Padding(space(1.5), 6), style.Radius(lightTheme.Radius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Cursor(style.CursorText), style.Grow(fileSearchGrow), style.MaxWidth(fileSearchWidth), style.MinWidth(fileSearchMinWidth),
		style.Hover(style.BorderColor(hover)), style.FocusWithin(style.BorderColor(style.Palette.Accent)))
	box.Children(func() {
		ui.Icon(icons.Get("search")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		in := ui.TextInputBase(a.bind(func() string { return fs.text }, func(v string) {
			fs.text = v
			a.searchFiles(s)
		})).Placeholder(locales.SearchFiles()).
			// Enter filters without waiting.
			OnSubmit(a.on(func() {
				fs.stopTimer()
				fs.filter = fs.text
			})).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape || k.Mods != 0 {
					return false
				}
				leave()
				return true
			}).
			Style(style.Grow(1), style.MinWidth(0)).Label(locales.SearchFiles())
		in.OnFocusLeave(func() {
			if fs.open && fs.text == "" && !in.FocusWithin() { // not as the user switches apps
				f.closeSearch()
				a.changed()
			}
		})
		if fs.focus {
			fs.focus = false
			in.AutoFocus()
		}
		box.OnClick(func() { in.Focus() })
		ui.Show(a.live(func() bool { return fs.text != "" }), func() {
			ui.Box().Style(style.Width(14), style.Height(14), style.Align(style.Center), style.Justify(style.Center), style.Radius(7), style.NoShrink(true), style.Cursor(style.CursorDefault), style.Hover(style.Background(style.Palette.Text.Alpha(0.07)))).
				Role(ui.RoleButton).Label(locales.ClearFileSearch()).Tooltip(locales.ClearFileSearch()).OnClick(leave).
				Children(func() { ui.Icon(icons.Get("x")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)) })
		})
	})
}

// fileSearchInputInset is how far the open field's input is from the
// field's start: its padding, the magnifier and the gap after it.
const fileSearchInputInset = 6 + 13 + 4
