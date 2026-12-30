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

// startState is what a start page keeps: its search and the host chosen,
// by its ID, "" for none.
type startState struct {
	query string
	host  *ui.Signal[string]
	place listPlace
}

func newStartState() startState { return startState{host: ui.NewSignal("")} }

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

// key is the key of the row in the list: the host's ID, or none a host
// has.
func (r quickRow) key() string {
	if r.host == nil {
		return "header/" + strconv.Itoa(int(r.header))
	}
	return r.host.ID
}

func (r quickRow) label() string {
	if r.host == nil {
		return r.header.String()
	}
	return r.host.Title()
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

// startPage is the page of the new tab tab, or of no tab for nil.
func (a *App) startPage(tab *Session) {
	st := &a.start
	if tab != nil {
		st = &tab.start
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		ui.Show(a.live(func() bool { return len(a.hosts.Live()) == 0 }), func() { a.startEmpty(tab) }, func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MaxWidth(820), style.AlignSelf(style.Center), style.Padding(24, 28, 16, 28), style.Gap(12)).Children(func() {
				a.quickConnect(tab, st)
			})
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
			ui.PrimaryButton(locales.NewConnection()).AutoFocus().OnClick(a.on(a.startNewConnection))
			ui.Button(locales.ConnectionManager()).OnClick(a.on(func() { a.showManager(false) }))
			localButton().OnClick(a.on(func() { a.openLocal(tab) }))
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
	hosts := func() []*config.Host {
		out, _ := quickHosts(a.hosts, st.query)
		return out
	}
	connect := a.onWith(func(h *config.Host) { a.openSessionIn(tab, h) })
	// The host chosen goes as it is deleted, or as the search leaves it
	// out: the last one listed is chosen then.
	a.follow(func() {
		id := st.host.Peek()
		if hosts := hosts(); id != "" && !slices.ContainsFunc(hosts, func(h *config.Host) bool { return h.ID == id }) {
			id = ""
			if len(hosts) > 0 {
				id = hosts[len(hosts)-1].ID
			}
			st.host.Set(id)
		}
	})
	rows := a.live(func() []quickRow { return quickRows(quickHosts(a.hosts, st.query)) })
	var list *ui.ListElement[quickRow, string]
	ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Text(locales.QuickConnect()).Style(style.FontSize(16), style.FontWeight(style.Bold), style.Grow(1))
		ui.SearchField(a.bind(func() string { return st.query }, func(q string) {
			st.query = q
			id := ""
			if hosts := hosts(); q != "" && len(hosts) > 0 {
				id = hosts[0].ID
			}
			st.host.Set(id)
		})).Placeholder(locales.SearchHosts()).OnTextKey(func(k ui.TextKey) bool {
			// Up and Down choose a host from the search, past the headers;
			// Enter connects it, or the first.
			hosts := hosts()
			if len(hosts) == 0 || k.Mods != 0 {
				return false
			}
			at := slices.IndexFunc(hosts, func(h *config.Host) bool { return h.ID == st.host.Peek() })
			switch k.Key {
			case ui.KeyDown:
				at = min(at+1, len(hosts)-1)
			case ui.KeyUp:
				at = max(at-1, 0)
			default:
				return false
			}
			st.host.Set(hosts[at].ID)
			if row := slices.IndexFunc(quickRows(quickHosts(a.hosts, st.query)), func(r quickRow) bool { return r.host == hosts[at] }); list != nil && row >= 0 {
				list.ScrollTo(row, 0)
			}
			return true
		}).OnSubmit(func() {
			if hosts := hosts(); len(hosts) > 0 {
				connect(hosts[max(slices.IndexFunc(hosts, func(h *config.Host) bool { return h.ID == st.host.Peek() }), 0)])
			}
		}).Label(locales.SearchHosts()).Style(style.Width(300)).AutoFocus()
	})
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Overflow(style.Clip)).Children(func() {
		// The list pads its rows by 4 more.
		ui.Row().Style(style.Gap(12), style.Padding(6, 16), style.Background(colors.tableHead), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0), style.TextColor(style.Palette.TextMuted)).Children(func() {
			quickColumns(locales.HostColName, locales.HostColHost, locales.HostColUser)
		})
		list = ui.List(rows, quickRow.key, func(r quickRow, _ ui.ListRow) { a.quickRow(r, connect) }).
			Select(st.host).KeepAccent().RowLabel(quickRow.label).Header(func(r quickRow) bool { return r.host == nil }).
			OnActivate(func(r quickRow) {
				if r.host != nil {
					connect(r.host)
				}
			}).Style(style.Grow(1), style.Padding(4))
		keepList(&st.place, list)
		list.Children(func() {
			// Only a search lists nothing: with no hosts, the page is
			// startEmpty.
			ui.Show(func() bool { return len(rows()) == 0 }, func() {
				widgets.Muted(locales.NoMatchingHosts()).Style(style.Padding(12, 10))
			})
		})
	})
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Button(locales.ClearRecents()).Disabled(a.live(func() bool { return len(a.hosts.Recent(1)) == 0 })).OnClick(a.on(a.clearRecents))
		widgets.Muted(a.live(func() string { return locales.WelcomeHint(a.shortcutLabel(scManager)) })).Style(style.FontSize(12), style.Grow(1), style.TextAlign(style.End))
		localButton().OnClick(a.on(func() { a.openLocal(tab) }))
		ui.Button(locales.ConnectionManager()).OnClick(a.on(a.openManager))
	})
}

// quickRow is a row of the quick connect list: a click on a host connects
// it.
func (a *App) quickRow(r quickRow, connect func(*config.Host)) {
	h := r.host
	if h == nil {
		ui.Text(r.header.String()).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted), style.Padding(8, 12, 4, 12), style.Background(style.Palette.Background))
		return
	}
	ui.Row().Style(style.Gap(12), style.Padding(7, 12), style.Cursor(style.CursorPointer), style.Align(style.Center)).OnClick(func() { connect(h) }).Children(func() {
		ui.Row().Style(style.Gap(8), style.Grow(3), style.Basis(0), style.MinWidth(0), style.Align(style.Center)).Children(func() {
			ui.Icon(icons.Get("server")).Style(style.FontSize(14), style.Opacity(0.7))
			ui.Text(a.live(h.Title)).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		})
		quickColumns(nil, a.live(func() string {
			if h.PortOr22() != 22 {
				return h.Addr + ":" + strconv.Itoa(h.PortOr22())
			}
			return h.Addr
		}), a.live(func() string { return h.User }))
	})
}

// quickColumns lays out the columns of a quick connect row, past the
// first for a nil name: the name, the host and the user.
func quickColumns(name, host, user func() string) {
	if name != nil {
		ui.Text(name).Style(style.SingleLine(true), style.Grow(3), style.Basis(0), style.MinWidth(0))
	}
	ui.Text(host).Style(style.SingleLine(true), style.Grow(3), style.Basis(0), style.MinWidth(0))
	ui.Text(user).Style(style.SingleLine(true), style.Grow(2), style.Basis(0), style.MinWidth(0))
}
