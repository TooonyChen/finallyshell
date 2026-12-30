package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/icons"
	"finallyshell/internal/monitor"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// procRefresh is how often the Processes tab reads the list while it
// shows.
const procRefresh = 2 * time.Second

// killWait is how long Kill waits after SIGTERM before it offers SIGKILL.
var killWait = 3 * time.Second // a variable, for tests

// procTimeout is how long a details read or a signal waits for the
// server.
const procTimeout = 20 * time.Second

// Where the dividers of the Processes tab start: the list's share above
// the details, and the fields' share beside the environment.
const (
	defaultProcListPct   = 55
	defaultProcFieldsPct = 50
)

var (
	// The list keeps its filter and a few rows; the details their tabs
	// and a field.
	procListLimits = splitLimits{first: 90, second: 90, vertical: true, percent: true}
	// The fields keep their labels and some of the value; the
	// environment its two columns.
	procFieldsLimits = splitLimits{first: 200, second: 200, percent: true}
)

// processAPI is what the Processes tab asks of the server; tests stand
// in for it.
type processAPI interface {
	// list reads the processes; l keeps the CPU times between reads.
	list(ctx context.Context, client *ssh.Client, l *monitor.ProcessLister) ([]monitor.Process, error)
	details(ctx context.Context, client *ssh.Client, pid int) (monitor.ProcessDetails, error)
	signal(ctx context.Context, client *ssh.Client, pid int, start uint64, sig string) error
	// running tells whether pid, started at start, is still there.
	running(ctx context.Context, client *ssh.Client, pid int, start uint64) (bool, error)
}

// serverProcesses is the processAPI of a real server.
type serverProcesses struct{}

func (serverProcesses) list(ctx context.Context, client *ssh.Client, l *monitor.ProcessLister) ([]monitor.Process, error) {
	return l.List(ctx, client)
}

func (serverProcesses) details(ctx context.Context, client *ssh.Client, pid int) (monitor.ProcessDetails, error) {
	return monitor.ReadProcessDetails(ctx, client, pid)
}

func (serverProcesses) signal(ctx context.Context, client *ssh.Client, pid int, start uint64, sig string) error {
	return monitor.SendSignal(ctx, client, pid, start, sig)
}

func (serverProcesses) running(ctx context.Context, client *ssh.Client, pid int, start uint64) (bool, error) {
	return monitor.ProcessRunning(ctx, client, pid, start)
}

// processesUI is the Processes tab's state shared by the sessions: the
// sizes of its panes, the signal dialog, and what reads the server.
type processesUI struct {
	listPct, fieldsPct float32
	dlg                *signalDialog
	api                processAPI // serverProcesses when nil
}

func (a *App) procAPI() processAPI {
	if a.processes.api == nil {
		return serverProcesses{}
	}
	return a.processes.api
}

// procState is a session's Processes tab: the list, its filter, sort
// and choice, and the processes opened in tabs below it.
type procState struct {
	poll   sessionPoll
	list   []monitor.Process
	loaded bool  // a list was read on this connection
	err    error // why the last read failed

	filter string
	sort   ui.SortOrder
	pid    int // the process chosen, which a refresh keeps; 0 for none

	// The rows shown, the list filtered and sorted, and what they were
	// made from.
	view    []monitor.Process
	viewOf  []monitor.Process
	viewFor string
	viewBy  ui.SortOrder

	tabs []*procTab
	tab  int

	place listPlace
}

// procTab is a process opened below the list.
type procTab struct {
	pid   int
	name  string
	start uint64

	loading bool
	d       monitor.ProcessDetails
	err     error
	gen     int
	cancel  context.CancelFunc

	envPlace listPlace
}

func (t *procTab) title() string { return strconv.Itoa(t.pid) + "-" + t.name }

// openProcesses shows the Processes tab of the selected row, as a click
// on the side panel's process list does.
func (a *App) openProcesses() { a.openBottomTab(tabProcesses) }

// pollProcesses keeps s's list read while the tab shows it.
func (a *App) pollProcesses(s *Session) {
	ps := &s.procs
	api := a.procAPI()
	a.keepPolling(&ps.poll, s, procRefresh, func() pollRead {
		var lister monitor.ProcessLister
		return func(ctx context.Context, client *ssh.Client) func() {
			list, err := api.list(ctx, client, &lister)
			return func() {
				ps.err = err
				if err == nil {
					ps.list, ps.loaded = list, true
				}
			}
		}
	}, nil)
	a.follow(func() {
		if ps.loaded && s.status == statusConnecting {
			ps.loaded = false
			a.changed()
		}
	})
}

func procColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "pid", Title: locales.ColPID(), Width: 72, Align: style.End, Sortable: true},
		{ID: "user", Title: locales.ColProcUser(), Width: 96, Sortable: true},
		{ID: "mem", Title: locales.ColProcMemory(), Width: 84, Align: style.End, Sortable: true},
		{ID: "cpu", Title: locales.ColProcCPU(), Width: 70, Align: style.End, Sortable: true},
		{ID: "name", Title: locales.ColProcName(), Width: 140, Sortable: true},
		{ID: "args", Title: locales.ColProcCommand(), MinWidth: 220, Sortable: true},
		{ID: "path", Title: locales.ColProcPath(), Width: 200, Sortable: true},
	}
}

// filterProcs is the processes whose name, command line or user holds
// query, without regard to case, sorted as by says.
func filterProcs(list []monitor.Process, query string, by ui.SortOrder) []monitor.Process {
	query = strings.ToLower(strings.TrimSpace(query))
	var out []monitor.Process
	for _, p := range list {
		if query == "" || strings.Contains(strings.ToLower(p.Name), query) ||
			strings.Contains(strings.ToLower(p.Args), query) || strings.Contains(strings.ToLower(p.User), query) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(x, y monitor.Process) int {
		var r int
		switch by.Column {
		case "user":
			r = cmp.Compare(x.User, y.User)
		case "mem":
			r = cmp.Compare(x.RSS, y.RSS)
		case "cpu":
			r = cmp.Compare(x.CPU, y.CPU)
		case "name":
			r = cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		case "args":
			r = cmp.Compare(x.Args, y.Args)
		case "path":
			r = cmp.Compare(x.Path, y.Path)
		}
		if by.Descending {
			r = -r
		}
		if r == 0 { // the PIDs, ascending, under equal values
			r = cmp.Compare(x.PID, y.PID)
			if by.Column == "pid" && by.Descending {
				r = -r
			}
		}
		return r
	})
	return out
}

// shown is the rows the table shows, made again when the list, the
// filter or the sort changed.
func (ps *procState) shown() []monitor.Process {
	if ps.sort.Column == "" {
		ps.sort = ui.SortOrder{Column: "cpu", Descending: true}
	}
	same := len(ps.viewOf) == len(ps.list) && (len(ps.list) == 0 || &ps.viewOf[0] == &ps.list[0])
	if !same || ps.viewFor != ps.filter || ps.viewBy != ps.sort {
		ps.view = filterProcs(ps.list, ps.filter, ps.sort)
		ps.viewOf, ps.viewFor, ps.viewBy = ps.list, ps.filter, ps.sort
	}
	return ps.view
}

// processPanel is the "Processes" tab: the active session's processes,
// and the details of those opened, below them.
func (a *App) processPanel() {
	s := a.connSession()
	if s == nil || s.isNewTab() {
		return
	}
	if s.isLocal() {
		localUnavailable()
		return
	}
	ps := &s.procs
	a.pollProcesses(s)
	ps.shown() // for the order it sorts in at first
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Show(a.live(func() bool { return s.status != statusConnected }), func() { a.statusBanner(s) })
		a.procToolbar(s)
		// The list has all the room while no process is open: the pane
		// that goes is the details', which the size is of here.
		details := a.live(func() bool { return len(ps.tabs) > 0 })
		a.split(splitDivider{
			shown:  func() float32 { return 100 - a.processes.listPct },
			set:    func(v float32) { a.processes.listPct = 100 - v },
			reset:  100 - defaultProcListPct,
			limits: func() splitLimits { return procListLimits },
			end:    true,
		}, func() { a.procList(s) }, func() {
			ui.Show(details, func() { a.procDetails(s) })
		}).Collapsed(func() bool { return !details() }).Style(style.Grow(1))
	})
}

func (a *App) procToolbar(s *Session) {
	ps := &s.procs
	ui.Row().Style(style.Padding(4, 8), style.Gap(8), style.Align(style.Center), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.SearchField(a.bound(&ps.filter)).Placeholder(locales.ProcFilter()).Label(locales.ProcFilter()).Style(style.Width(320), style.Shrink(1), style.MinWidth(120))
		type note struct {
			text            string
			failed, reading bool
			count           bool
		}
		ui.DynamicOn(a.live(func() note {
			switch {
			case !execAllowed(s.Host):
				return note{text: locales.MonitorOff()}
			case errors.Is(ps.err, monitor.ErrNotLinux):
				return note{text: locales.ProcOnlyLinux()}
			case ps.err != nil:
				return note{text: locales.ProcListFailed(describeProcError(ps.err)), failed: true}
			case s.status == statusConnected && !ps.loaded:
				return note{text: locales.ProcReading(), reading: true}
			case ps.loaded:
				n, shown := len(ps.list), len(ps.shown())
				if shown != n {
					return note{text: locales.ProcCountFiltered(shown, n), count: true}
				}
				return note{text: locales.ProcCount(n), count: true}
			}
			return note{}
		}), func(n note) {
			switch {
			case n.text == "":
			case n.failed:
				ui.Text(n.text).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(n.text)
			case n.reading:
				ui.Spinner().Label(n.text)
				// One line, cut short in a narrow column.
				widgets.Muted(n.text).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			case n.count:
				widgets.Muted(n.text).Style(style.SingleLine(true), style.NoShrink(true))
			default:
				widgets.Muted(n.text)
			}
		})
		ui.Spacer()
		widgets.IconButton("refresh-cw", locales.Refresh()).OnClick(func() {
			ps.poll.pollNow()
		})
	})
}

func (a *App) procList(s *Session) {
	ps := &s.procs
	view := a.live(func() []monitor.Process {
		if errors.Is(ps.err, monitor.ErrNotLinux) {
			return nil
		}
		return ps.shown()
	})
	t := ui.Table(view, func(p monitor.Process) int { return p.PID }, procColumns(), func(p monitor.Process, col int) {
		switch col {
		case 0:
			ui.Text(strconv.Itoa(p.PID)).Style(style.SingleLine(true))
		case 1:
			ui.Text(p.User).Style(style.SingleLine(true))
		case 2:
			ui.Text(formatSize(int64(p.RSS))).Style(style.SingleLine(true))
		case 3:
			ui.Text(fmt.Sprintf("%.1f", p.CPU)).Style(style.SingleLine(true))
		case 4:
			ui.Text(p.Name).Style(style.SingleLine(true))
		case 5:
			ui.Text(p.Args).Style(style.SingleLine(true)).Tooltip(p.Args)
		case 6:
			ui.Text(orDash(p.Path)).Style(style.SingleLine(true))
		}
	}).RowHeight(0).Select(a.bound(&ps.pid)).Sort(a.bound(&ps.sort)).
		RowLabel(func(p monitor.Process) string { return strconv.Itoa(p.PID) + " " + p.Name }).
		CellMenu(func(m *ui.Menu, p monitor.Process, _ int) {
			ps.pid = p.PID
			a.changed()
			a.procMenu(m, s, p)
		}).
		OnActivate(a.onWith(func(p monitor.Process) { a.openProcTab(s, p) })).
		Label(locales.TabProcesses()).Style(style.Grow(1), style.Opacity(a.live(func() float32 {
		if s.status != statusConnected {
			return 0.5 // the last list, from before the connection ended
		}
		return 1
	})))
	t.Rows.KeepOffset(true)
	keepTable(&ps.place, t)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// procMenu is the context menu of p's row.
func (a *App) procMenu(m *ui.Menu, s *Session, p monitor.Process) {
	c := ui.Current()
	connected := s.status == statusConnected
	m.Item(locales.ProcCopyPID()).OnClick(func() {
		c.WriteClipboard(strconv.Itoa(p.PID))
	})
	m.Item(locales.ProcCopyCommand()).OnClick(func() {
		c.WriteClipboard(p.Args)
	})
	m.Separator()
	m.Item(locales.ProcOpenDetails()).Disabled(!connected).OnClick(a.on(func() { a.openProcTab(s, p) }))
	m.Separator()
	m.Submenu(locales.ProcSendSignal(), func(m *ui.Menu) {
		for _, sig := range monitor.Signals {
			m.Item("SIG" + sig).ID(sig).Subtitle(signalText(sig)).Disabled(!connected).OnClick(a.on(func() { a.askSignal(s, p, sig, false) }))
		}
	})
	m.Item(locales.ProcKill()).Danger().Disabled(!connected).OnClick(a.on(func() { a.askSignal(s, p, "TERM", true) }))
	m.Separator()
	m.Item(locales.Refresh()).OnClick(func() {
		s.procs.poll.pollNow()
	})
}

// signalText says what sig does, for the menu and the dialog.
func signalText(sig string) string {
	switch sig {
	case "TERM":
		return locales.SigTERM()
	case "KILL":
		return locales.SigKILL()
	case "HUP":
		return locales.SigHUP()
	case "INT":
		return locales.SigINT()
	case "STOP":
		return locales.SigSTOP()
	case "CONT":
		return locales.SigCONT()
	}
	return sig
}

// describeProcError says why the list or the details could not be read.
func describeProcError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return locales.SysInfoTimeout()
	case errors.Is(err, monitor.ErrScriptOutput):
		return locales.SysInfoNoShell()
	case errors.Is(err, monitor.ErrNotLinux):
		return locales.ProcOnlyLinux()
	case errors.Is(err, errNoClient):
		return locales.NotConnected()
	}
	return describeError(err)
}

// openProcTab opens p's details below the list, or chooses its tab when
// it is open, and reads them.
func (a *App) openProcTab(s *Session, p monitor.Process) {
	ps := &s.procs
	if i := slices.IndexFunc(ps.tabs, func(t *procTab) bool { return t.pid == p.PID && t.start == p.Start }); i >= 0 {
		ps.tab = i
		return
	}
	t := &procTab{pid: p.PID, name: p.Name, start: p.Start}
	ps.tabs = append(ps.tabs, t)
	ps.tab = len(ps.tabs) - 1
	a.readProcTab(s, t)
}

// readProcTab reads t's details on a goroutine.
func (a *App) readProcTab(s *Session, t *procTab) {
	if t.cancel != nil {
		t.cancel()
	}
	t.gen++
	if s.status != statusConnected {
		t.loading, t.err, t.cancel = false, errNoClient, nil
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), procTimeout)
	gen, client, api := t.gen, s.client, a.procAPI()
	t.loading, t.err, t.cancel = true, nil, cancel
	go func() {
		d, err := api.details(ctx, client, t.pid)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = context.DeadlineExceeded
		}
		cancel()
		a.post(func() {
			if t.gen != gen {
				return
			}
			t.loading, t.cancel = false, nil
			// Another process with the PID since it was opened.
			if err == nil && t.start != 0 && d.Start != 0 && d.Start != t.start {
				err = monitor.ErrNoProcess
			}
			t.err = err
			if err == nil {
				t.d = d
				if d.Name != "" {
					t.name = d.Name
				}
			}
		})
	}()
}

func (a *App) closeProcTab(s *Session, i int) {
	ps := &s.procs
	if i < 0 || i >= len(ps.tabs) {
		return
	}
	if t := ps.tabs[i]; t.cancel != nil {
		t.cancel()
	}
	ps.tabs = slices.Delete(ps.tabs, i, i+1)
	if ps.tab > i || ps.tab >= len(ps.tabs) {
		ps.tab--
	}
	ps.tab = max(ps.tab, 0)
}

// procDetails is the tabs of the processes opened, and the details of
// the one chosen.
func (a *App) procDetails(s *Session) {
	ps := &s.procs
	a.detailTabs(&ps.tab, func() []*procTab { return ps.tabs }, (*procTab).title,
		func(t *procTab) { a.closeProcTab(s, slices.Index(ps.tabs, t)) },
		func(t *procTab) { a.procTabTools(s, t) },
		func(t *procTab) { a.procTabView(s, t) })
}

// detailTabs is the strip of the tabs opened below a panel's list, each
// named by title and closed with close, sel the place of the one chosen:
// its tools at the end of the strip, and its view below.
func (a *App) detailTabs[T comparable](sel *int, tabs func() []T, title func(T) string, close, tools, view func(T)) {
	var none T
	chosen := a.live(func() T { return at(tabs(), min(max(*sel, 0), len(tabs())-1)) })
	ofChosen := func(show func(T)) {
		ui.DynamicOn(chosen, func(t T) {
			if t != none {
				show(t)
			}
		})
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Background(colors.sidebar), style.BorderColor(colors.line), style.Padding(0, 4, 0, 4), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			strip := ui.TabsBase(a.bound(sel))
			strip.List.Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
				ui.For(a.live(func() []T { return slices.Clone(tabs()) }), func(t T) T { return t }, func(t T) {
					title := a.live(func() string { return title(t) })
					tab := strip.Tab().Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.Padding(5, 6, 4, 10),
						style.MinWidth(0), style.Shrink(1), style.BorderWidth(0, 1, 0, 0), style.BorderColor(colors.line), style.Checked(style.Background(style.Palette.Background))).Tooltip(title).Group()
					selected := func() bool { return chosen() == t }
					tab.Children(func() {
						ui.Show(selected, func() {
							ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(2), style.Background(style.Palette.Accent))
						})
						ui.Text(title).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.FontSize(12.5), style.TextColor(func() style.Color {
							if selected() {
								return style.Palette.Text
							}
							return style.Palette.TextMuted
						}))
						procTabClose(selected).OnClick(a.on(func() { close(t) }))
					})
				})
			})
			ofChosen(tools)
		})
		ofChosen(view)
	})
}

// procTabClose is the × of a process's tab, shown while the pointer is
// over the tab, or the tab is chosen.
func procTabClose(chosen func() bool) ui.Element {
	label := locales.Close()
	return ui.Box().Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center), style.Radius(4), style.NoShrink(true), style.Hover(style.Background(style.Palette.Text.Alpha(0.08)))).
		Role(ui.RoleButton).Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get("x")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Opacity(func() float32 {
			if chosen() {
				return 1
			}
			return 0
		}), style.GroupHover(style.Opacity(1)))
	})
}

func (a *App) procTabView(s *Session, t *procTab) {
	type look struct{ loading, failed bool }
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.DynamicOn(a.live(func() look {
			none := t.d.PID == 0
			return look{none && t.loading, none && t.err != nil}
		}), func(l look) {
			switch {
			case l.loading:
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10)).Children(func() {
					ui.Spinner().Label(locales.ReadingServerInfo())
					widgets.Muted(locales.ReadingServerInfo())
				})
				return
			case l.failed:
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8, 10)).Children(func() {
					ui.Text(a.live(func() string { return procDetailsError(t) })).Style(style.TextColor(style.Palette.Danger), style.Shrink(1), style.MinWidth(0))
					ui.Show(a.live(func() bool { return s.status == statusConnected }), func() {
						ui.Button(locales.Retry()).OnClick(a.on(func() { a.readProcTab(s, t) }))
					})
				})
				return
			}
			a.split(splitDivider{
				shown:  func() float32 { return a.processes.fieldsPct },
				set:    func(v float32) { a.processes.fieldsPct = v },
				reset:  defaultProcFieldsPct,
				limits: func() splitLimits { return procFieldsLimits },
			}, func() { a.procFields(t) }, func() { a.procEnv(t) }).Style(style.Grow(1))
		})
	})
}

func procDetailsError(t *procTab) string {
	if errors.Is(t.err, monitor.ErrNoProcess) {
		return locales.ProcGone(strconv.Itoa(t.pid))
	}
	return locales.ProcDetailsFailed(describeProcError(t.err))
}

// procField is a line of a process's details.
type procField struct {
	label, value string
	denied       bool // needs root to read
}

func procFields(t *procTab) []procField {
	d := t.d
	return []procField{
		{label: locales.ColPID(), value: strconv.Itoa(t.pid)},
		{label: locales.ColProcName(), value: orDash(d.Name)},
		{label: locales.ColProcUser(), value: orDash(d.User)},
		{label: locales.ColProcCommand(), value: orDash(strings.Join(d.Args, " "))},
		{label: locales.ColProcPath(), value: orDash(d.Path), denied: d.PathDenied},
		{label: locales.ProcCwd(), value: orDash(d.Cwd), denied: d.CwdDenied},
	}
}

// procTabTools are the buttons of the chosen process's tab, at the end
// of the tab strip: copying its details, and reading them again.
func (a *App) procTabTools(s *Session, t *procTab) {
	c := ui.Current()
	ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Padding(0, 4, 0, 4), style.NoShrink(true)).Children(func() {
		type look struct {
			loading bool
			err     string
		}
		ui.DynamicOn(a.live(func() look {
			switch {
			case t.loading:
				return look{loading: true}
			case t.err != nil && t.d.PID != 0:
				// Read before: the details stay, with why they are not new.
				return look{err: procDetailsError(t)}
			}
			return look{}
		}), func(l look) {
			switch {
			case l.loading:
				ui.Spinner().Label(locales.ReadingServerInfo())
			case l.err != "":
				ui.Text(l.err).Style(style.TextColor(style.Palette.Danger), style.FontSize(12), style.SingleLine(true), style.MaxWidth(320)).Tooltip(l.err)
			}
		})
		widgets.IconButton("copy", locales.Copy()).OnClick(func() {
			if t.d.PID != 0 {
				c.WriteClipboard(procDetailsSummary(t))
			}
		})
		widgets.IconButton("refresh-cw", locales.Refresh()).OnClick(a.on(func() {
			if s.status == statusConnected {
				a.readProcTab(s, t)
			}
		}))
	})
}

func (a *App) procFields(t *procTab) {
	ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(8, 10, 8, 10), style.Gap(6)).Children(func() {
			fields := func() []procField { return procFields(t) }
			a.rows(func() int { return len(fields()) }, func(i int) {
				f := a.live(func() procField { return at(fields(), i) })
				ui.Row().Style(style.Gap(10), style.Align(style.Start)).Children(func() {
					widgets.Muted(func() string { return f().label }).Style(style.Width(120), style.NoShrink(true))
					ui.Row().Style(style.Gap(8), style.Grow(1), style.MinWidth(0), style.Wrap(true)).Children(func() {
						ui.Text(func() string { return f().value }).Selectable()
						ui.Show(func() bool { return f().denied }, func() {
							widgets.Muted(locales.ProcNeedsRoot()).Style(style.FontSize(11.5))
						})
					})
				})
			})
		})
	})
}

// procDetailsSummary is what Copy puts on the clipboard: the fields and
// the environment, as text.
func procDetailsSummary(t *procTab) string {
	var b strings.Builder
	for _, f := range procFields(t) {
		fmt.Fprintf(&b, "%s: %s\n", f.label, f.value)
	}
	if len(t.d.Env) > 0 {
		fmt.Fprintf(&b, "%s:\n", locales.ProcEnvironment())
		for _, v := range t.d.Env {
			fmt.Fprintf(&b, "  %s=%s\n", v.Name, v.Value)
		}
	}
	return b.String()
}

func envColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.EnvName(), Width: 170},
		{ID: "value", Title: locales.EnvValue(), MinWidth: 160},
	}
}

func (a *App) procEnv(t *procTab) {
	c := ui.Current()
	env := func() []monitor.EnvVar { return t.d.Env }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Padding(4, 8, 4, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ProcEnvironment()).Style(style.FontWeight(style.Bold))
			widgets.Muted(a.live(func() string {
				if t.d.EnvDenied {
					return "- " + locales.ProcNeedsRoot()
				}
				return strconv.Itoa(len(env()))
			}))
			ui.Spacer()
			widgets.IconButton("copy", locales.EnvCopyAll()).OnClick(func() {
				if len(env()) > 0 {
					c.WriteClipboard(envText(env()))
				}
			})
		})
		// By place: a name may be there twice.
		tbl := ui.Table(a.live(func() []int { return places(len(env())) }), func(i int) int { return i }, envColumns(), func(i, col int) {
			v := a.live(func() monitor.EnvVar { return at(env(), i) })
			if col == 0 {
				ui.Text(func() string { return v().Name }).Style(style.SingleLine(true))
			} else {
				value := func() string { return v().Value }
				ui.Text(value).Style(style.SingleLine(true)).Tooltip(value)
			}
		}).RowHeight(0).Select(ui.NewSignal(-1)).RowLabel(func(i int) string { return at(env(), i).Name }).
			CellMenu(func(m *ui.Menu, i, _ int) {
				v := at(env(), i)
				m.Item(locales.EnvCopyValue()).OnClick(func() { c.WriteClipboard(v.Value) })
				m.Item(locales.EnvCopyPair()).OnClick(func() { c.WriteClipboard(v.Name + "=" + v.Value) })
				m.Separator()
				m.Item(locales.EnvCopyAll()).OnClick(func() { c.WriteClipboard(envText(env())) })
			}).Label(locales.ProcEnvironment()).Style(style.Grow(1))
		keepTable(&t.envPlace, tbl)
	})
}

func envText(env []monitor.EnvVar) string {
	var b strings.Builder
	for _, v := range env {
		b.WriteString(v.Name + "=" + v.Value + "\n")
	}
	return b.String()
}

// signalDialog asks before sending a signal, sends it, and shows how it
// went. Kill sends TERM, waits, and offers KILL when the process is
// still there.
type signalDialog struct {
	s     *Session
	pid   int
	name  string
	start uint64
	sig   string
	kill  bool // the Kill command: TERM, then the offer of KILL

	busy    bool
	waiting bool // after Kill's TERM, for the process to go
	still   bool // still running after Kill's TERM: offering KILL
	gone    bool // ended before a signal was sent: nothing left to do
	err     error
	cancel  context.CancelFunc
}

// askSignal opens the dialog asking whether to send sig to p; kill for
// the Kill command.
func (a *App) askSignal(s *Session, p monitor.Process, sig string, kill bool) {
	a.closeSignalDialog()
	a.processes.dlg = &signalDialog{s: s, pid: p.PID, name: p.Name, start: p.Start, sig: sig, kill: kill}
}

func (a *App) closeSignalDialog() {
	if d := a.processes.dlg; d != nil && d.cancel != nil {
		d.cancel()
	}
	a.processes.dlg = nil
}

// sendSignal sends d's signal on a goroutine.
func (a *App) sendSignal(d *signalDialog) {
	s := d.s
	if d.busy || d.gone || s.status != statusConnected {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.busy, d.err, d.cancel = true, nil, cancel
	client, api, sig, kill := s.client, a.procAPI(), d.sig, d.kill && !d.still
	if d.still {
		sig = "KILL"
	}
	go func() {
		defer cancel()
		sctx, scancel := context.WithTimeout(ctx, procTimeout)
		err := api.signal(sctx, client, d.pid, d.start, sig)
		scancel()
		if err != nil || !kill {
			a.post(func() { a.signalSent(d, err, false) })
			return
		}
		a.post(func() {
			if a.processes.dlg == d {
				d.waiting = true
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(killWait):
		}
		rctx, rcancel := context.WithTimeout(ctx, procTimeout)
		running, err := api.running(rctx, client, d.pid, d.start)
		rcancel()
		a.post(func() { a.signalSent(d, err, running) })
	}()
}

// signalSent is the end of sendSignal: the dialog closes, or shows the
// error, or offers KILL for a process TERM did not end.
func (a *App) signalSent(d *signalDialog, err error, running bool) {
	if a.processes.dlg != d {
		return
	}
	d.busy, d.waiting, d.cancel = false, false, nil
	if errors.Is(err, monitor.ErrNoProcess) {
		// Ended, maybe with its PID another process's now: nothing was
		// sent, and there is nothing left to send to.
		d.err, d.gone = err, true
		d.s.procs.poll.pollNow()
		return
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		d.err = err
		return
	}
	d.s.procs.poll.pollNow()
	if running {
		d.still = true
		return
	}
	a.processes.dlg = nil
}

func signalErrorText(err error) string {
	var se *monitor.SignalError
	if errors.As(err, &se) {
		return locales.SignalRefused(se.Msg)
	}
	if errors.Is(err, monitor.ErrNoProcess) {
		return locales.ProcAlreadyEnded()
	}
	return locales.SignalFailed(describeProcError(err))
}

// signalDialogs draws the signal dialog while it is open, as a modal of
// the main window: dialogs calls it.
func (a *App) signalDialogs() {
	// Its session is gone.
	a.follow(func() {
		if d := a.processes.dlg; d != nil && (d.s.status != statusConnected || !a.isOpen(d.s)) {
			a.closeSignalDialog()
			a.changed()
		}
	})
	a.dialog(func() *signalDialog {
		if d := a.processes.dlg; d != nil && a.dialogHere(d.s) {
			return d
		}
		return nil
	}, func(*signalDialog) { a.closeSignalDialog() }, a.signalDialogView)
}

func (a *App) signalDialogView(d *signalDialog, _ ui.Element) {
	type look struct {
		title, body, ok, err string
		gone                 bool
	}
	ui.Column().Style(style.Width(420), style.Gap(12)).Children(func() {
		ui.DynamicOn(a.live(func() look {
			var l look
			pid := strconv.Itoa(d.pid)
			switch {
			case d.gone:
				return look{title: d.name + " (" + pid + ")", body: locales.ProcAlreadyEnded(), gone: true}
			case d.still:
				l = look{title: locales.KillStillTitle(d.name, pid), body: locales.KillStillBody(), ok: locales.ForceKill()}
			case d.kill:
				l = look{title: locales.KillTitle(d.name, pid), body: locales.KillBody(int(killWait / time.Second)), ok: locales.ProcKillButton()}
			default:
				l = look{title: locales.SignalTitle("SIG"+d.sig, d.name, pid), body: signalText(d.sig), ok: locales.SignalSend()}
			}
			if d.err != nil {
				l.err = signalErrorText(d.err)
			}
			return l
		}), func(l look) {
			ui.Text(l.title).Style(style.FontSize(16), style.FontWeight(style.Bold))
			ui.Text(l.body)
			if l.err != "" {
				ui.Text(l.err).Style(style.TextColor(style.Palette.Danger), style.MaxLines(3))
			}
			busy := a.live(func() bool { return d.busy })
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Show(busy, func() { ui.Spinner() })
				ui.Show(a.live(func() bool { return d.busy && d.waiting }), func() { widgets.Muted(locales.KillWaiting()) })
				ui.Spacer()
				if l.gone {
					ui.PrimaryButton(locales.Close()).OnClick(a.on(a.closeSignalDialog))
					return
				}
				ui.Button(locales.Cancel()).OnClick(a.on(a.closeSignalDialog))
				ui.PrimaryButton(l.ok).Disabled(busy).OnClick(a.on(func() {
					if a.processes.dlg == d {
						a.sendSignal(d)
					}
				}))
			})
		})
	})
}
