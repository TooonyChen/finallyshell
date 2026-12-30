package app

import (
	"slices"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The start page is what a new tab shows, as FinalShell's "New tab": the
// hosts connected to last, to connect to again with a click, and under
// them the other hosts, the last added first, so that a host just added
// is there before it has ever connected.
//
// A new tab is a Session without a Host. It is a row of the session list
// as any session is, so it is selected, cycled with Ctrl+Tab, dragged and
// closed the same way; connecting from its page gives it the host, and
// the same row becomes the session. With no row selected, as once the
// last one is closed, the terminal area shows the page too, and
// connecting there opens a tab.

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// startState is what a start page keeps: its search and the row chosen.
type startState struct {
	query string
	row   int // in the rows listed, a host's, -1 for none
	list  ui.ListState
}

// recentLimit is how many hosts the start page lists as recent; those
// connected to before them are among the other hosts.
const recentLimit = 30

// isNewTab tells whether s is a new tab, with no host yet: a local
// terminal has none either, and is no new tab.
func (s *Session) isNewTab() bool { return s.Host == nil && !s.local }

// NewTab adds a new tab at the end of the session list and selects it,
// as the "+" button does; the app starts with one.
func (a *App) NewTab() {
	// Closed rather than connecting, the zero status: quitting ends nothing.
	s := newSession(nil)
	s.status = statusClosed
	a.sessions = append(a.sessions, s)
	a.active = len(a.sessions) - 1
}

// selectedNewTab is the selected row when it is a new tab, else nil.
func (a *App) selectedNewTab() *Session {
	if s := a.current(); s != nil && s.isNewTab() && !s.isPanelTab() {
		return s
	}
	return nil
}

// fillTab turns the new tab into h's session, connecting it with the
// password or passphrase, and selects it.
func (a *App) fillTab(tab *Session, h *config.Host, secret string) {
	tab.Host = h
	a.active = slices.Index(a.sessions, tab)
	a.connect(tab, secret)
}

// startNewConnection opens the connection editor for a new host.
func (a *App) startNewConnection() { a.newConnection() }

// clearRecents empties the recent list, keeping the hosts.
func (a *App) clearRecents() {
	a.hosts.ClearRecents()
	a.saveHosts(a.hosts)
	a.redraw()
}

// quickHosts are the hosts the start page lists, while searching those
// that match: first the recent ones, the last connected first, then the
// other hosts that are not deleted, the last added first, and after them
// those saved before the time a host is added was kept, in the order
// they are kept. recent is how many of them are recent.
func quickHosts(store *config.Store, query string) (hosts []*config.Host, recent int) {
	words := strings.Fields(strings.ToLower(query))
	recents := store.Recent(recentLimit)
	others := slices.DeleteFunc(store.Live(), func(h *config.Host) bool { return slices.Contains(recents, h) })
	// A zero time is the earliest: those hosts go last, in their order.
	slices.SortStableFunc(others, func(a, b *config.Host) int { return b.CreatedAt.Compare(a.CreatedAt) })
	unmatched := func(h *config.Host) bool { return !hostMatches(h, words) }
	recents = slices.DeleteFunc(recents, unmatched)
	others = slices.DeleteFunc(others, unmatched)
	return append(recents, others...), len(recents)
}

// quickHeader is the header of a part of the quick connect list, and its
// key there.
type quickHeader int

const (
	headerRecent quickHeader = iota
	headerOther
)

func (h quickHeader) String() string {
	if h == headerRecent {
		return locales.RecentHosts()
	}
	return locales.OtherHosts()
}

// quickRow is a row of the quick connect list: a host, or for none the
// header of the part under it.
type quickRow struct {
	host   *config.Host
	header quickHeader
}

// quickRows are the rows listing hosts, of which the first recent are
// recent: with a header over each part when there are both.
func quickRows(hosts []*config.Host, recent int) []quickRow {
	headers := recent > 0 && recent < len(hosts)
	rows := make([]quickRow, 0, len(hosts)+2)
	for i, h := range hosts {
		switch {
		case headers && i == 0:
			rows = append(rows, quickRow{header: headerRecent})
		case headers && i == recent:
			rows = append(rows, quickRow{header: headerOther})
		}
		rows = append(rows, quickRow{host: h})
	}
	return rows
}

// hostRows are the indexes of the rows of hosts, past the headers.
func hostRows(rows []quickRow) []int {
	var out []int
	for i, r := range rows {
		if r.host != nil {
			out = append(out, i)
		}
	}
	return out
}

// hostMatches tells whether each of the words, in lower case, is in the
// host's name, address, user or notes.
func hostMatches(h *config.Host, words []string) bool {
	text := strings.ToLower(strings.Join([]string{h.Name, h.Target(), h.Notes}, "\n"))
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// startKey keys the start page of a tab, apart from its terminal.
type startKey struct{ id int64 }

// startPage is the page of the new tab tab, or of no tab for nil.
func (a *App) startPage(tab *Session) {
	st, key := &a.start, startKey{}
	if tab != nil {
		st, key = &tab.start, startKey{tab.ID}
	}
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		if len(a.hosts.Live()) == 0 {
			a.startEmpty(tab)
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MaxWidth(820), style.AlignSelf(style.Center), style.Padding(24, 28, 16, 28), style.Gap(12)).Children(func() {
			a.quickConnect(tab, st)
		})
	})
}

// startEmpty is the page while there are no hosts at all. The connection
// manager's button is there too, as it is where a new user imports the
// hosts of another client. A local terminal opens from it too, in tab.
func (a *App) startEmpty(tab *Session) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
		ui.Icon(icons.Get("server")).Style(style.FontSize(40), style.TextColor(style.Palette.TextMuted))
		ui.Text(locales.NoHostsTitle()).Style(style.FontSize(16))
		widgets.Muted(locales.NoHostsBody()).Style(style.TextAlign(style.Center), style.MaxWidth(480))
		ui.Column().Style(style.Gap(8), style.Width(200)).Children(func() {
			ui.PrimaryButton(locales.NewConnection()).AutoFocus().OnClick(func() {
				a.startNewConnection()
			})
			ui.Button(locales.ConnectionManager()).OnClick(func() {
				a.showManager(false)
			})
			localButton().OnClick(func() {
				a.openLocal(tab)
			})
		})
	})
}

// localButton is the start page's button that opens a local terminal.
func localButton() ui.Element {
	b := ui.Button("").Label(locales.LocalTerminal()).Tooltip(locales.LocalTerminalTip()).Style(style.Gap(6), style.NoShrink(true))
	b.Children(func() {
		ui.Icon(icons.Get("square-terminal")).Style(style.FontSize(14))
		ui.Text(locales.LocalTerminal()).Style(style.SingleLine(true))
	})
	return b
}

// quickConnect is the list of hosts to connect to from tab, with its
// search, and the buttons under it: a local terminal opens from it too.
func (a *App) quickConnect(tab *Session, st *startState) {
	rows := quickRows(quickHosts(a.hosts, st.query))
	hostAt := hostRows(rows)
	if st.row >= len(rows) {
		st.row = -1
		if len(hostAt) > 0 {
			st.row = hostAt[len(hostAt)-1]
		}
	}
	if st.row >= 0 && rows[st.row].host == nil {
		st.row++ // a header: the host under it
	}
	var connect *config.Host
	var local bool // Local terminal clicked
	ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Text(locales.QuickConnect()).Style(style.FontSize(16), style.FontWeight(style.Bold), style.Grow(1))
		// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep st.query in a *ui.Signal and pass it
		search := ui.SearchField(&st.query).Placeholder(locales.SearchHosts()).Label(locales.SearchHosts()).Style(style.Width(300)).AutoFocus()
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if search.Changed() {
			rows = quickRows(quickHosts(a.hosts, st.query))
			hostAt = hostRows(rows)
			st.row = -1
			if st.query != "" && len(hostAt) > 0 {
				st.row = hostAt[0]
			}
		}
		if len(hostAt) == 0 {
			return
		}
		// Up and Down choose a host from the search, past the headers;
		// Enter connects it, or the first.
		at := slices.Index(hostAt, st.row)
		// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
		switch {
		case search.Shortcut(0, ui.KeyDown):
			st.row = hostAt[min(at+1, len(hostAt)-1)]
		case search.Shortcut(0, ui.KeyUp):
			st.row = hostAt[max(at-1, 0)]
		}
		// TODO(mygo 1.0): this handler changes connect, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		search.OnSubmit(func() {
			connect = rows[hostAt[max(slices.Index(hostAt, st.row), 0)]].host
		})
	})
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Overflow(style.Clip)).Children(func() {
		// The list pads its rows by 4 more.
		ui.Row().Style(style.Gap(12), style.Padding(6, 16), style.Background(colors.tableHead), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			quickColumns(style.Palette.TextMuted, locales.HostColName(), locales.HostColHost(), locales.HostColUser())
		})
		st.list.Selected = &st.row
		st.list.Key = func(i int) any {
			if rows[i].host == nil {
				return rows[i].header
			}
			return rows[i].host.ID
		}
		st.list.Label = func(i int) string {
			if rows[i].host == nil {
				return rows[i].header.String()
			}
			return rows[i].host.Title()
		}
		st.list.Header = func(i int) bool { return rows[i].host == nil }
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		list := ui.List(&st.list, len(rows), func(i int) {
			h := rows[i].host
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if h == nil {
				ui.Text(rows[i].header.String()).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted), style.Padding(8, 12, 4, 12), style.Background(style.Palette.Background))
				return
			}
			color := style.Palette.Text
			if i == st.row {
				color = style.Palette.AccentText
			}
			row := ui.Row().Style(style.Gap(12), style.Padding(7, 12), style.Cursor(style.CursorPointer), style.Align(style.Center))
			row.OnClick(func() {
				connect = h
			})
			row.Children(func() {
				ui.Row().Style(style.Gap(8), style.Grow(3), style.Basis(0), style.MinWidth(0), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(color.Alpha(0.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(icons.Get("server")).Style(style.FontSize(14), style.TextColor(color.Alpha(0.7)))
					ui.Text(h.Title()).Style(style.SingleLine(true), style.TextColor(color), style.Grow(1), style.MinWidth(0))
				})
				addr := h.Addr
				if h.PortOr22() != 22 {
					addr += ":" + strconv.Itoa(h.PortOr22())
				}
				quickColumns(color, "", addr, h.User)
			})
		}).Style(style.Grow(1), style.Padding(4)).Children(func() {
			// Only a search lists nothing: with no hosts, the page is
			// startEmpty.
			if len(rows) == 0 {
				widgets.Muted(locales.NoMatchingHosts()).Style(style.Padding(12, 10))
			}
		})
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		if list.Submitted() && st.row >= 0 && st.row < len(rows) && rows[st.row].host != nil {
			connect = rows[st.row].host
		}
	})
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Button(locales.ClearRecents()).Disabled(len(a.hosts.Recent(1)) == 0).OnClick(func() {
			a.clearRecents()
		})
		widgets.Muted(locales.WelcomeHint(a.shortcutLabel(scManager))).Style(style.FontSize(12), style.Grow(1), style.TextAlign(style.End))
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		local = localButton().Clicked()
		ui.Button(locales.ConnectionManager()).OnClick(func() {
			a.openManager()
		})
	})
	switch {
	case connect != nil:
		a.openSessionIn(tab, connect)
	case local:
		a.openLocal(tab)
	}
}

// quickColumns lays out the columns of a quick connect row, past the
// first for name == "": the name, the host and the user.
func quickColumns(color style.Color, name, host, user string) {
	if name != "" {
		ui.Text(name).Style(style.SingleLine(true), style.TextColor(color), style.Grow(3), style.Basis(0), style.MinWidth(0))
	}
	ui.Text(host).Style(style.SingleLine(true), style.TextColor(color), style.Grow(3), style.Basis(0), style.MinWidth(0))
	ui.Text(user).Style(style.SingleLine(true), style.TextColor(color), style.Grow(2), style.Basis(0), style.MinWidth(0))
}
