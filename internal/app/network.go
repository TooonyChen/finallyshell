package app

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/geo"
	"finallyshell/internal/monitor"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// netRefresh is how often the Network tab reads the sockets while it
// shows.
const netRefresh = 2 * time.Second

// netConnLimit is the most connections a row's tab shows.
const netConnLimit = 5000

// Where the divider of the Network tab starts: the table's share above
// the tabs.
const defaultNetListPct = 55

var netListLimits = splitLimits{first: 90, second: 90, vertical: true, percent: true}

// networkAPI is what the Network tab asks of the server; tests stand in
// for it.
type networkAPI interface {
	list(ctx context.Context, client *ssh.Client, l *monitor.NetLister) (monitor.NetSnapshot, error)
	trace(ctx context.Context, client *ssh.Client, target, lang string, update func(monitor.TraceResult)) monitor.TraceResult
}

// serverNetwork is the networkAPI of a real server.
type serverNetwork struct{}

func (serverNetwork) list(ctx context.Context, client *ssh.Client, l *monitor.NetLister) (monitor.NetSnapshot, error) {
	return l.List(ctx, client)
}

func (serverNetwork) trace(ctx context.Context, client *ssh.Client, target, lang string, update func(monitor.TraceResult)) monitor.TraceResult {
	return monitor.Trace(ctx, client, target, lang, update)
}

// networkUI is the Network tab's state shared by the sessions: the size
// of its panes, the trace dialog, and what reads the server.
type networkUI struct {
	listPct float32
	dlg     *traceDialog
	api     networkAPI // serverNetwork when nil
}

func (a *App) netAPI() networkAPI {
	if a.network.api == nil {
		return serverNetwork{}
	}
	return a.network.api
}

// netState is a session's Network tab: the sockets, the table's filter,
// sort and choice, and the tabs opened below it.
type netState struct {
	poll   sessionPoll
	snap   monitor.NetSnapshot
	loaded bool
	err    error

	filter string
	sort   ui.SortOrder
	key    string // the row chosen, which a refresh keeps

	view    []monitor.NetGroup
	viewOf  []monitor.NetGroup
	viewFor string
	viewBy  ui.SortOrder

	tabs []*netTab
	tab  int

	place listPlace
}

// netTab is a tab below the table: a row's connections, or a trace.
type netTab struct {
	key   string // the row's, for connections
	title string
	trace *traceRun // for a trace

	sort ui.SortOrder
	sel  connKey // the connection chosen

	view    []monitor.Socket
	viewOf  []monitor.Socket
	viewBy  ui.SortOrder
	viewLoc bool

	place listPlace
}

// connKey tells a connection from the others of its row.
type connKey struct{ local, remote netip.AddrPort }

func keyOf(x monitor.Socket) connKey { return connKey{x.Local, x.Remote} }

// label names the tab: the row's title, or the trace's target.
func (t *netTab) label() string {
	if t.trace != nil {
		return locales.TraceTab(t.trace.target)
	}
	return t.title
}

// pollNetwork keeps s's sockets read while the tab shows them.
func (a *App) pollNetwork(s *Session) {
	ns := &s.net
	api := a.netAPI()
	a.keepPolling(&ns.poll, s, netRefresh, func() pollRead {
		var lister monitor.NetLister
		return func(ctx context.Context, client *ssh.Client) func() {
			snap, err := api.list(ctx, client, &lister)
			return func() {
				ns.err = err
				if err == nil {
					ns.snap, ns.loaded = snap, true
					a.noteIPv6(snap)
				}
			}
		}
	}, nil)
	a.follow(func() {
		if s.status == statusConnecting && ns.loaded {
			ns.loaded = false
			a.changed()
		}
	})
}

// noteIPv6 notes an IPv6 address to locate, for the question about the
// IPv6 data.
func (a *App) noteIPv6(snap monitor.NetSnapshot) {
	if a.geo.sawV6 || !a.locationsShown() || a.geo.db[1] != nil {
		return
	}
	for _, g := range snap.Groups {
		for _, c := range g.Conns {
			if ip := c.Remote.Addr(); ip.Is6() && !ip.Is4In6() && !geo.IsLAN(ip) {
				a.geo.sawV6 = true
				return
			}
		}
	}
}

// netColumns are the table's columns; their IDs are the sort's.
func netColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "pid", Title: locales.ColPID(), Width: 70, Align: style.End, Sortable: true},
		{ID: "name", Title: locales.ColProcName(), Width: 130, Sortable: true},
		{ID: "listen", Title: locales.ColNetListen(), Width: 130, Sortable: true},
		{ID: "port", Title: locales.ColNetPort(), Width: 64, Align: style.End, Sortable: true},
		{ID: "proto", Title: locales.ColNetProto(), Width: 70, Sortable: true},
		{ID: "ips", Title: locales.ColNetRemoteIPs(), Width: 84, Align: style.End, Sortable: true},
		{ID: "conns", Title: locales.ColNetConns(), Width: 96, Align: style.End, Sortable: true},
		{ID: "uprate", Title: locales.ColNetUpRate(), Width: 92, Align: style.End, Sortable: true},
		{ID: "downrate", Title: locales.ColNetDownRate(), Width: 92, Align: style.End, Sortable: true},
		{ID: "up", Title: locales.ColNetUp(), Width: 92, Align: style.End, Sortable: true},
		{ID: "down", Title: locales.ColNetDown(), Width: 92, Align: style.End, Sortable: true},
	}
}

// filterNet is the rows whose name, PID, address or port, or one of
// whose connections' remote addresses, holds query, sorted as by says.
func filterNet(groups []monitor.NetGroup, query string, by ui.SortOrder) []monitor.NetGroup {
	query = strings.ToLower(strings.TrimSpace(query))
	var out []monitor.NetGroup
	for _, g := range groups {
		if query == "" || netGroupMatches(g, query) {
			out = append(out, g)
		}
	}
	slices.SortStableFunc(out, func(x, y monitor.NetGroup) int {
		var r int
		switch by.Column {
		case "pid":
			r = cmp.Compare(x.PID, y.PID)
		case "name":
			r = cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		case "listen":
			r = cmp.Compare(netListen(x), netListen(y))
		case "port":
			r = cmp.Compare(netPort(x), netPort(y))
		case "proto":
			r = cmp.Compare(x.Proto, y.Proto)
		case "ips":
			r = cmp.Compare(x.RemoteIPs, y.RemoteIPs)
		case "conns":
			r = cmp.Compare(len(x.Conns), len(y.Conns))
		case "uprate":
			r = cmp.Compare(x.SendRate, y.SendRate)
		case "downrate":
			r = cmp.Compare(x.RecvRate, y.RecvRate)
		case "up":
			r = cmp.Compare(x.Sent, y.Sent)
		case "down":
			r = cmp.Compare(x.Received, y.Received)
		}
		if by.Descending {
			r = -r
		}
		return r // equal rows keep the server's order: by port, then PID
	})
	return out
}

func netGroupMatches(g monitor.NetGroup, q string) bool {
	if strings.Contains(strings.ToLower(g.Name), q) || strings.Contains(strconv.Itoa(g.PID), q) ||
		g.Listen && strings.Contains(g.Local.String(), q) {
		return true
	}
	for _, c := range g.Conns {
		if strings.Contains(c.Remote.String(), q) {
			return true
		}
	}
	return false
}

func netListen(g monitor.NetGroup) string {
	if !g.Listen {
		return ""
	}
	return g.Local.Addr().String()
}

func netPort(g monitor.NetGroup) int {
	if !g.Listen {
		return -1
	}
	return int(g.Local.Port())
}

func netProto(p string) string { return strings.ToUpper(strings.ReplaceAll(p, "+", "/")) }

// shown is the rows the table shows, made again when the sockets, the
// filter or the sort changed.
func (ns *netState) shown() []monitor.NetGroup {
	groups := ns.snap.Groups
	same := len(ns.viewOf) == len(groups) && (len(groups) == 0 || &ns.viewOf[0] == &groups[0])
	if !same || ns.viewFor != ns.filter || ns.viewBy != ns.sort {
		ns.view = filterNet(groups, ns.filter, ns.sort)
		ns.viewOf, ns.viewFor, ns.viewBy = groups, ns.filter, ns.sort
	}
	return ns.view
}

// group is the row of key in the last read, if it is there.
func (ns *netState) group(key string) (monitor.NetGroup, bool) {
	for _, g := range ns.snap.Groups {
		if g.Key() == key {
			return g, true
		}
	}
	return monitor.NetGroup{}, false
}

// networkPanel is the "Network" tab: the active session's listening
// sockets and processes with connections, and the tabs opened below.
func (a *App) networkPanel() {
	s := a.connSession()
	if s == nil || s.isNewTab() {
		return
	}
	if s.isLocal() {
		localUnavailable()
		return
	}
	a.pollNetwork(s)
	a.follow(a.geoTick)
	ns := &s.net
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Show(a.live(func() bool { return s.status != statusConnected }), func() { a.statusBanner(s) })
		a.netToolbar(s)
		a.geoBar()
		// As processPanel's: the list has all the room without tabs.
		opened := a.live(func() bool { return len(ns.tabs) > 0 })
		a.split(splitDivider{
			shown:  func() float32 { return 100 - a.network.listPct },
			set:    func(v float32) { a.network.listPct = 100 - v },
			reset:  100 - defaultNetListPct,
			limits: func() splitLimits { return netListLimits },
			end:    true,
		}, func() { a.netList(s) }, func() {
			ui.Show(opened, func() { a.netTabs(s) })
		}).Collapsed(func() bool { return !opened() }).Style(style.Grow(1))
	})
}

func (a *App) netToolbar(s *Session) {
	ns := &s.net
	ui.Row().Style(style.Padding(4, 8), style.Gap(8), style.Align(style.Center), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.SearchField(a.bound(&ns.filter)).Placeholder(locales.NetFilter()).Label(locales.NetFilter()).Style(style.Width(320), style.Shrink(1), style.MinWidth(120))
		type note struct {
			text                             string
			failed, reading, count, needRoot bool
		}
		ui.DynamicOn(a.live(func() note {
			switch {
			case !execAllowed(s.Host):
				return note{text: locales.MonitorOff()}
			case errors.Is(ns.err, monitor.ErrNotLinux):
				return note{text: locales.ProcOnlyLinux()}
			case ns.err != nil:
				return note{text: locales.NetListFailed(describeProcError(ns.err)), failed: true}
			case s.status == statusConnected && !ns.loaded:
				return note{text: locales.ProcReading(), reading: true}
			case ns.loaded:
				n, shown := len(ns.snap.Groups), len(ns.shown())
				text := locales.NetCount(n)
				if shown != n {
					text = locales.NetCountFiltered(shown, n)
				}
				return note{text: text, count: true, needRoot: ns.snap.Unknown > 0 && !ns.snap.Root}
			}
			return note{}
		}), func(n note) {
			switch {
			case n.text == "":
			case n.failed:
				ui.Text(n.text).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(n.text)
			case n.reading:
				ui.Spinner().Label(n.text)
				widgets.Muted(n.text)
			case n.count:
				widgets.Muted(n.text).Style(style.SingleLine(true))
				if n.needRoot {
					widgets.Muted(func() string { return "· " + locales.NetNeedsRoot() }).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				}
			default:
				widgets.Muted(n.text)
			}
		})
		ui.Spacer()
		ui.Show(a.live(func() bool { return execAllowed(s.Host) }), func() {
			widgets.IconButton("route", locales.TraceRouteTo()).OnClick(a.on(func() {
				if canTrace(s) {
					a.openTraceDialog(s, "")
				}
			}))
		})
		widgets.IconButton("refresh-cw", locales.Refresh()).OnClick(func() { ns.poll.pollNow() })
	})
}

// netLine is a row of the table as it shows, made anew only when a read
// changes it.
type netLine struct {
	key, title string
	cells      [11]string // by the columns of netColumns
}

func netLineOf(g monitor.NetGroup) netLine {
	listen, port := "-", "-"
	if g.Listen {
		listen, port = g.Local.Addr().String(), strconv.Itoa(int(g.Local.Port()))
	}
	return netLine{g.Key(), g.Title(), [...]string{
		netPID(g.PID),
		orDash(g.Name),
		listen,
		port,
		netProto(g.Proto),
		netCount(g, g.RemoteIPs),
		netCount(g, len(g.Conns)),
		netRate(g.HasBytes, g.SendRate),
		netRate(g.HasBytes, g.RecvRate),
		netBytes(g.HasBytes, g.Sent),
		netBytes(g.HasBytes, g.Received),
	}}
}

func (a *App) netList(s *Session) {
	ns := &s.net
	lines := a.live(func() []netLine {
		if errors.Is(ns.err, monitor.ErrNotLinux) {
			return nil
		}
		view := ns.shown()
		out := make([]netLine, len(view))
		for i, g := range view {
			out[i] = netLineOf(g)
		}
		return out
	})
	t := ui.Table(lines, func(l netLine) string { return l.key }, netColumns(), func(l netLine, col int) {
		ui.Text(l.cells[col]).Style(style.SingleLine(true))
	}).RowHeight(0).Select(a.bound(&ns.key)).Sort(a.bound(&ns.sort)).
		RowLabel(func(l netLine) string { return l.title }).
		CellMenu(func(m *ui.Menu, l netLine, _ int) {
			if g, ok := ns.group(l.key); ok {
				ns.key = l.key
				a.changed()
				a.netMenu(m, s, g)
			}
		}).
		OnActivate(a.onWith(func(l netLine) {
			if g, ok := ns.group(l.key); ok {
				a.openNetTab(s, g)
			}
		})).
		Label(locales.TabNetwork()).Style(style.Grow(1), style.Opacity(a.lastRead(s)))
	t.Rows.KeepOffset(true)
	keepTable(&ns.place, t)
}

// lastRead is the opacity of what was read from s: fainter once the
// connection ended, as it is from before that.
func (a *App) lastRead(s *Session) func() float32 {
	return a.live(func() float32 {
		if s.status != statusConnected {
			return 0.5
		}
		return 1
	})
}

func netPID(pid int) string {
	if pid == 0 {
		return "-"
	}
	return strconv.Itoa(pid)
}

// netCount is a count of a row's: "-" for a UDP socket, which has no
// connections.
func netCount(g monitor.NetGroup, n int) string {
	if g.Listen && g.Proto == "udp" {
		return "-"
	}
	return strconv.Itoa(n)
}

func netRate(known bool, r float64) string {
	if !known {
		return "-"
	}
	return formatSize(int64(r)) + "/s"
}

func netBytes(known bool, n uint64) string {
	if !known {
		return "-"
	}
	return formatSize(int64(n))
}

// netMenu is the context menu of a row of the table.
func (a *App) netMenu(m *ui.Menu, s *Session, g monitor.NetGroup) {
	c := ui.Current()
	m.Item(locales.NetOpenConns()).OnClick(a.on(func() { a.openNetTab(s, g) }))
	m.Separator()
	if g.PID != 0 {
		m.Item(locales.ProcCopyPID()).OnClick(func() { c.WriteClipboard(strconv.Itoa(g.PID)) })
	}
	if g.Listen {
		m.Item(locales.NetCopyAddress()).OnClick(func() { c.WriteClipboard(g.Local.String()) })
	}
	m.Separator()
	m.Item(locales.Refresh()).OnClick(func() { s.net.poll.pollNow() })
}

// openNetTab opens g's connections in a tab below the table, or chooses
// its tab when it is open.
func (a *App) openNetTab(s *Session, g monitor.NetGroup) {
	ns := &s.net
	key := g.Key()
	if i := slices.IndexFunc(ns.tabs, func(t *netTab) bool { return t.trace == nil && t.key == key }); i >= 0 {
		ns.tab = i
		return
	}
	ns.tabs = append(ns.tabs, &netTab{key: key, title: g.Title()})
	ns.tab = len(ns.tabs) - 1
}

func (a *App) closeNetTab(s *Session, i int) {
	ns := &s.net
	if i < 0 || i >= len(ns.tabs) {
		return
	}
	if t := ns.tabs[i]; t.trace != nil {
		t.trace.stop()
	}
	ns.tabs = slices.Delete(ns.tabs, i, i+1)
	if ns.tab > i || ns.tab >= len(ns.tabs) {
		ns.tab--
	}
	ns.tab = max(ns.tab, 0)
}

// netTabs is the strip of the tabs opened, and the chosen one.
func (a *App) netTabs(s *Session) {
	ns := &s.net
	a.detailTabs(&ns.tab, func() []*netTab { return ns.tabs }, (*netTab).label,
		func(t *netTab) { a.closeNetTab(s, slices.Index(ns.tabs, t)) },
		func(t *netTab) {
			if t.trace != nil {
				a.traceTools(s, t)
			} else {
				a.connTools(s, t)
			}
		},
		func(t *netTab) {
			if t.trace != nil {
				a.traceView(s, t)
			} else {
				a.connView(s, t)
			}
		})
}

// connColumns are the columns of a row's connections; the Location
// column only while the location data is on.
func (a *App) connColumns() []ui.TableColumn {
	var cols []ui.TableColumn
	if a.locationsShown() {
		cols = append(cols, ui.TableColumn{ID: "loc", Title: locales.ColNetLocation(), Width: 220, Sortable: true})
	}
	return append(cols,
		ui.TableColumn{ID: "ip", Title: locales.ColNetIP(), Width: 170, Sortable: true},
		ui.TableColumn{ID: "port", Title: locales.ColNetPort(), Width: 64, Align: style.End, Sortable: true},
		ui.TableColumn{ID: "state", Title: locales.ColNetState(), Width: 92, Sortable: true},
		ui.TableColumn{ID: "uprate", Title: locales.ColNetUpRate(), Width: 92, Align: style.End, Sortable: true},
		ui.TableColumn{ID: "downrate", Title: locales.ColNetDownRate(), Width: 92, Align: style.End, Sortable: true},
		ui.TableColumn{ID: "up", Title: locales.ColNetUp(), Width: 92, Align: style.End, Sortable: true},
		ui.TableColumn{ID: "down", Title: locales.ColNetDown(), Width: 92, Align: style.End, Sortable: true},
	)
}

// conns is the tab's connections, sorted, made again when they or the
// sort changed.
func (a *App) conns(t *netTab, g monitor.NetGroup) []monitor.Socket {
	loc := a.locationsShown()
	same := len(t.viewOf) == len(g.Conns) && (len(g.Conns) == 0 || &t.viewOf[0] == &g.Conns[0])
	if same && t.viewBy == t.sort && t.viewLoc == loc {
		return t.view
	}
	view := slices.Clone(g.Conns)
	by := t.sort
	places := map[netip.Addr]string{}
	place := func(ip netip.Addr) string {
		p, ok := places[ip]
		if !ok {
			p = a.placeOf(ip, false)
			places[ip] = p
		}
		return p
	}
	slices.SortStableFunc(view, func(x, y monitor.Socket) int {
		var r int
		switch by.Column {
		case "loc":
			r = cmp.Compare(place(x.Remote.Addr()), place(y.Remote.Addr()))
		case "ip":
			r = x.Remote.Addr().Compare(y.Remote.Addr())
		case "port":
			r = cmp.Compare(x.Remote.Port(), y.Remote.Port())
		case "state":
			r = cmp.Compare(x.State, y.State)
		case "uprate":
			r = cmp.Compare(x.SendRate, y.SendRate)
		case "downrate":
			r = cmp.Compare(x.RecvRate, y.RecvRate)
		case "up":
			r = cmp.Compare(x.Sent, y.Sent)
		case "down":
			r = cmp.Compare(x.Received, y.Received)
		}
		if by.Descending {
			r = -r
		}
		return r
	})
	t.view, t.viewOf, t.viewBy, t.viewLoc = view, g.Conns, by, loc
	return view
}

// connTools are the count of a row's connections, at the end of the tab
// strip.
func (a *App) connTools(s *Session, t *netTab) {
	ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Padding(0, 6, 0, 6), style.NoShrink(true)).Children(func() {
		widgets.Muted(a.live(func() string {
			g, _ := s.net.group(t.key)
			n := len(g.Conns)
			if n > netConnLimit {
				return locales.NetConnCountLimited(netConnLimit, n)
			}
			return locales.NetConnCount(n)
		})).Style(style.FontSize(12), style.SingleLine(true))
	})
}

// connView is the connections of a row: those to a listening socket, or
// those a process opened.
func (a *App) connView(s *Session, t *netTab) {
	// Whether the location data is on decides the columns.
	ui.DynamicOn(a.live(a.locationsShown), func(bool) {
		cols := a.connColumns()
		tbl := ui.Table(a.live(func() []monitor.Socket {
			g, _ := s.net.group(t.key)
			view := a.conns(t, g)
			return view[:min(len(view), netConnLimit)]
		}), keyOf, cols, func(x monitor.Socket, col int) {
			var text string
			switch cols[col].ID {
			case "loc":
				place := a.live(func() string { return orDash(a.placeOf(x.Remote.Addr(), true)) })
				ui.Text(place).Style(style.SingleLine(true)).Tooltip(place)
				return
			case "ip":
				text = x.Remote.Addr().String()
			case "port":
				text = strconv.Itoa(int(x.Remote.Port()))
			case "state":
				text = x.State
			case "uprate":
				text = netRate(x.HasBytes, x.SendRate)
			case "downrate":
				text = netRate(x.HasBytes, x.RecvRate)
			case "up":
				text = netBytes(x.HasBytes, x.Sent)
			case "down":
				text = netBytes(x.HasBytes, x.Received)
			}
			ui.Text(text).Style(style.SingleLine(true)).Tooltip(text)
		}).RowHeight(0).Select(a.bound(&t.sel)).Sort(a.bound(&t.sort)).
			RowLabel(func(x monitor.Socket) string { return x.Remote.String() }).
			CellMenu(func(m *ui.Menu, x monitor.Socket, _ int) {
				t.sel = keyOf(x)
				a.changed()
				a.connMenu(m, s, x)
			}).
			Label(t.title).Style(style.Grow(1), style.Opacity(a.lastRead(s)))
		tbl.Rows.KeepOffset(true)
		keepTable(&t.place, tbl)
	})
}

// connMenu is the context menu of a connection.
func (a *App) connMenu(m *ui.Menu, s *Session, x monitor.Socket) {
	c := ui.Current()
	ip := x.Remote.Addr()
	m.Item(locales.NetCopyIP()).OnClick(func() {
		c.WriteClipboard(ip.String())
	})
	m.Item(locales.NetCopyAddress()).OnClick(func() {
		c.WriteClipboard(x.Remote.String())
	})
	m.Separator()
	a.traceMenuItem(m, s, ip.String())
	if a.settings.GeoOnline && a.locationsShown() && !geo.IsLAN(ip) {
		m.Item(locales.GeoLookUpOnline()).OnClick(a.on(func() { a.lookUpOnline(ip) }))
	}
}

// traceLang is the language of NextTrace's locations for the app's.
func traceLang() string {
	if strings.HasPrefix(i18n.Locale(), "zh") {
		return "cn"
	}
	return "en"
}
