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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// procState is a session's Processes tab: the list, its filter, sort
// and choice, and the processes opened in tabs below it.
type procState struct {
	poll   sessionPoll
	list   []monitor.Process
	loaded bool  // a list was read on this connection
	err    error // why the last read failed

	filter string
	table  ui.ListState
	sort   ui.SortOrder
	row    int
	pid    int // the process chosen, which a refresh keeps; 0 for none

	// The rows shown, the list filtered and sorted, and what they were
	// made from.
	view    []monitor.Process
	viewOf  []monitor.Process
	viewFor string
	viewBy  ui.SortOrder

	tabs []*procTab
	tab  int
}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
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

	env    ui.ListState
	envRow int
}

func (t *procTab) title() string { return strconv.Itoa(t.pid) + "-" + t.name }

// openProcesses shows the Processes tab of the selected row, as a click
// on the side panel's process list does.
func (a *App) openProcesses() { a.openBottomTab(tabProcesses) }

// pollProcesses keeps s's list read while the tab shows it.
func (a *App) pollProcesses(s *Session) {
	ps := &s.procs
	api := a.procAPI()
	polling := a.keepPolling(&ps.poll, s, procRefresh, func() pollRead {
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
	})
	if !polling && s.status == statusConnecting {
		ps.loaded = false
	}
}

// procColumns are the list's columns; their IDs are the sort's.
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
	ui.Column().Key(s.ID).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		if s.status != statusConnected {
			a.statusBanner(s)
		}
		a.procToolbar(s)
		if len(ps.tabs) == 0 {
			a.procList(s)
			return
		}
		// TODO(mygo 1.0): ui.SplitVerticalPercent takes a signal in 1.0, not a pointer: keep a.processes.listPct in a *ui.Signal and pass it
		// TODO(mygo 1.0): SplitReset is a split's .Reset in 1.0, called before Style
		split := ui.SplitVerticalPercent(&a.processes.listPct, func() { a.procList(s) }, func() { a.procDetails(s) }).
			SplitReset(defaultProcListPct).Style(style.Grow(1))
		a.splitMoved(split, &a.processes.listPct, procListLimits)
	})
}

func (a *App) procToolbar(s *Session) {
	ps := &s.procs
	ui.Row().Style(style.Padding(4, 8), style.Gap(8), style.Align(style.Center), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep ps.filter in a *ui.Signal and pass it
		ui.SearchField(&ps.filter).Placeholder(locales.ProcFilter()).Label(locales.ProcFilter()).Style(style.Width(320), style.Shrink(1), style.MinWidth(120))
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case !execAllowed(s.Host):
			widgets.Muted(locales.MonitorOff())
		case errors.Is(ps.err, monitor.ErrNotLinux):
			widgets.Muted(locales.ProcOnlyLinux())
		case ps.err != nil:
			msg := locales.ProcListFailed(describeProcError(ps.err))
			ui.Text(msg).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(msg)
		case s.status == statusConnected && !ps.loaded:
			ui.Spinner().Label(locales.ProcReading())
			// One line, cut short in a narrow column.
			widgets.Muted(locales.ProcReading()).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		case ps.loaded:
			n, shown := len(ps.list), len(ps.shown())
			text := locales.ProcCount(n)
			if shown != n {
				text = locales.ProcCountFiltered(shown, n)
			}
			widgets.Muted(text).Style(style.SingleLine(true), style.NoShrink(true))
		}
		ui.Spacer()
		widgets.IconButton("refresh-cw", locales.Refresh()).OnClick(func() {
			ps.poll.pollNow()
		})
	})
}

func (a *App) procList(s *Session) {
	ps := &s.procs
	view := ps.shown()
	if errors.Is(ps.err, monitor.ErrNotLinux) {
		view = nil
	}
	// The choice follows its process as the rows move.
	ps.row = slices.IndexFunc(view, func(p monitor.Process) bool { return p.PID == ps.pid })
	ps.table.Selected = &ps.row
	ps.table.Sort = &ps.sort
	ps.table.KeepOffset = true
	ps.table.Key = func(i int) any { return view[i].PID }
	ps.table.Label = func(i int) string { return strconv.Itoa(view[i].PID) + " " + view[i].Name }
	ps.table.CellMenu = func(m *ui.Menu, row, col int) {
		if row >= 0 && row < len(view) {
			ps.pid = view[row].PID
			a.procMenu(m, s, view[row])
		}
	}
	connected := s.status == statusConnected
	// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
	t := ui.Table(&ps.table, procColumns(), len(view), func(row, col int) {
		p := view[row]
		switch col {
		case 0:
			ui.Text(strconv.Itoa(p.PID)).Style(style.SingleLine(true))
		case 1:
			ui.Text(p.User).Style(style.SingleLine(true))
		case 2:
			ui.Text(formatSize(int64(p.RSS))).Style(style.SingleLine(true))
		case 3:
			ui.Textf("%.1f", p.CPU).Style(style.SingleLine(true))
		case 4:
			ui.Text(p.Name).Style(style.SingleLine(true))
		case 5:
			ui.Text(p.Args).Style(style.SingleLine(true)).Tooltip(p.Args)
		case 6:
			ui.Text(orDash(p.Path)).Style(style.SingleLine(true))
		}
	}).Style(style.Grow(1)).Label(locales.TabProcesses())
	if !connected {
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		t.Style(ui.LiveOpacity(0.5)) // the last list, from before the connection ended
	}
	if ps.row >= 0 && ps.row < len(view) {
		ps.pid = view[ps.row].PID
	}
	// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
	if t.Submitted() && ps.row >= 0 && ps.row < len(view) {
		a.openProcTab(s, view[ps.row])
	}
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
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if m.Item(locales.ProcOpenDetails()).Disabled(!connected).Chosen() && connected {
		a.openProcTab(s, p)
	}
	m.Separator()
	m.Submenu(locales.ProcSendSignal(), func(m *ui.Menu) {
		for _, sig := range monitor.Signals {
			// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
			if m.Item("SIG"+sig).ID(sig).Subtitle(signalText(sig)).Disabled(!connected).Chosen() && connected {
				a.askSignal(s, p, sig, false)
			}
		}
	})
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if m.Item(locales.ProcKill()).Danger().Disabled(!connected).Chosen() && connected {
		a.askSignal(s, p, "TERM", true)
	}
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
	t := &procTab{pid: p.PID, name: p.Name, start: p.Start, envRow: -1}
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
	ps.tab = min(max(ps.tab, 0), len(ps.tabs)-1)
	closed := -1
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Background(colors.sidebar), style.BorderColor(colors.line), style.Padding(0, 4, 0, 4), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			// TODO(mygo 1.0): ui.TabsBase takes a signal in 1.0, not a pointer: keep ps.tab in a *ui.Signal and pass it
			tabs := ui.TabsBase(&ps.tab)
			// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
			tabs.List.Grow(1).MinWidth(0).Clip().Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, t := range ps.tabs {
					// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
					// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Row is an attribute now: put s.Direction(s.Horizontal) in the element's Style, given a signal or a function of the state
					tab := tabs.Tab().Row().Gap(6).AlignItems(style.Center).Padding(5, 6, 4, 10).
						MinWidth(0).Shrink(1).Tooltip(t.title()).BorderWidth(0, 1, 0, 0).BorderColor(colors.line)
					selected := i == ps.tab
					if selected {
						tab.Background(style.Palette.Background)
					}
					hovered := tab.Hovered()
					tab.Children(func() {
						if selected {
							ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(2), style.Background(style.Palette.Accent))
						}
						name := ui.Text(t.title()).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.FontSize(12.5))
						if !selected {
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							name.TextColor(style.Palette.TextMuted)
						}
						if procTabClose(hovered || selected) {
							closed = i
						}
					})
				}
			})
			if t := ps.tabs[ps.tab]; t != nil {
				a.procTabTools(s, t)
			}
		})
		if t := ps.tabs[ps.tab]; t != nil {
			a.procTabView(s, t)
		}
	})
	if closed >= 0 {
		a.closeProcTab(s, closed)
	}
}

// procTabClose is the × of a process's tab, shown while the pointer is
// over the tab or it is chosen; it tells whether it was clicked.
func procTabClose(show bool) bool {
	label := locales.Close()
	b := ui.Box().Key("close").Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center), style.Radius(4), style.NoShrink(true)).Role(ui.RoleButton).Label(label).Tooltip(label)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	over := b.Hovered()
	if over {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.Text.Alpha(0.08))
	}
	b.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if show || over {
			ui.Icon(icons.Get("x")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return b.Clicked()
}

func (a *App) procTabView(s *Session, t *procTab) {
	connected := s.status == statusConnected
	ui.Column().Key(t).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case t.loading && t.d.PID == 0:
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10)).Children(func() {
				ui.Spinner().Label(locales.ReadingServerInfo())
				widgets.Muted(locales.ReadingServerInfo())
			})
			return
		case t.err != nil && t.d.PID == 0:
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8, 10)).Children(func() {
				ui.Text(procDetailsError(t)).Style(style.TextColor(style.Palette.Danger), style.Shrink(1), style.MinWidth(0))
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				if connected && ui.Button(locales.Retry()).Clicked() {
					a.readProcTab(s, t)
				}
			})
			return
		}
		// TODO(mygo 1.0): ui.SplitPercent takes a signal in 1.0, not a pointer: keep a.processes.fieldsPct in a *ui.Signal and pass it
		// TODO(mygo 1.0): SplitReset is a split's .Reset in 1.0, called before Style
		split := ui.SplitPercent(&a.processes.fieldsPct, func() { a.procFields(t) }, func() { a.procEnv(t) }).
			SplitReset(defaultProcFieldsPct).Style(style.Grow(1))
		a.splitMoved(split, &a.processes.fieldsPct, procFieldsLimits)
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
	ui.Row().Key(t).Style(style.Gap(4), style.Align(style.Center), style.Padding(0, 4, 0, 4), style.NoShrink(true)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t.loading {
			ui.Spinner().Label(locales.ReadingServerInfo())
		} else if t.err != nil && t.d.PID != 0 {
			// Read before: the details stay, with why they are not new.
			msg := procDetailsError(t)
			ui.Text(msg).Style(style.TextColor(style.Palette.Danger), style.FontSize(12), style.SingleLine(true), style.MaxWidth(320)).Tooltip(msg)
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if widgets.IconButton("copy", locales.Copy()).Clicked() && t.d.PID != 0 {
			c.WriteClipboard(procDetailsSummary(t))
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if widgets.IconButton("refresh-cw", locales.Refresh()).Clicked() && s.status == statusConnected {
			a.readProcTab(s, t)
		}
	})
}

func (a *App) procFields(t *procTab) {
	ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(8, 10, 8, 10), style.Gap(6)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, f := range procFields(t) {
				ui.Row().Key(i).Style(style.Gap(10), style.Align(style.Start)).Children(func() {
					widgets.Muted(f.label).Style(style.Width(120), style.NoShrink(true))
					ui.Row().Style(style.Gap(8), style.Grow(1), style.MinWidth(0), style.Wrap(true)).Children(func() {
						ui.Text(f.value).Selectable()
						if f.denied {
							widgets.Muted(locales.ProcNeedsRoot()).Style(style.FontSize(11.5))
						}
					})
				})
			}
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
	env := t.d.Env
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Padding(4, 8, 4, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ProcEnvironment()).Style(style.FontWeight(style.Bold))
			if t.d.EnvDenied {
				widgets.Muted("- " + locales.ProcNeedsRoot())
			} else {
				widgets.Muted(strconv.Itoa(len(env)))
			}
			ui.Spacer()
			cp := widgets.IconButton("copy", locales.EnvCopyAll())
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if cp.Clicked() && len(env) > 0 {
				c.WriteClipboard(envText(env))
			}
		})
		t.env.Selected = &t.envRow
		t.env.Label = func(i int) string { return env[i].Name }
		t.env.CellMenu = func(m *ui.Menu, row, col int) {
			if row < 0 || row >= len(env) {
				return
			}
			v := env[row]
			m.Item(locales.EnvCopyValue()).OnClick(func() {
				c.WriteClipboard(v.Value)
			})
			m.Item(locales.EnvCopyPair()).OnClick(func() {
				c.WriteClipboard(v.Name + "=" + v.Value)
			})
			m.Separator()
			m.Item(locales.EnvCopyAll()).OnClick(func() {
				c.WriteClipboard(envText(env))
			})
		}
		// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
		ui.Table(&t.env, envColumns(), len(env), func(row, col int) {
			v := env[row]
			if col == 0 {
				ui.Text(v.Name).Style(style.SingleLine(true))
			} else {
				ui.Text(v.Value).Style(style.SingleLine(true)).Tooltip(v.Value)
			}
		}).Style(style.Grow(1)).Label(locales.ProcEnvironment())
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
	d := a.processes.dlg
	if d == nil || !a.dialogHere(d.s) && a.isOpen(d.s) {
		return
	}
	open := true
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&open, func() { a.signalDialogView(d) })
	// Closed, or its session is gone.
	if !open || d.s.status != statusConnected || !a.isOpen(d.s) {
		if a.processes.dlg == d {
			a.closeSignalDialog()
		}
	}
}

func (a *App) signalDialogView(d *signalDialog) {
	ui.Column().Style(style.Width(420), style.Gap(12)).Children(func() {
		var title, body, ok string
		switch {
		case d.gone:
			title, body = d.name+" ("+strconv.Itoa(d.pid)+")", locales.ProcAlreadyEnded()
		case d.still:
			title, body, ok = locales.KillStillTitle(d.name, strconv.Itoa(d.pid)), locales.KillStillBody(), locales.ForceKill()
		case d.kill:
			title, body, ok = locales.KillTitle(d.name, strconv.Itoa(d.pid)), locales.KillBody(int(killWait/time.Second)), locales.ProcKillButton()
		default:
			title, body, ok = locales.SignalTitle("SIG"+d.sig, d.name, strconv.Itoa(d.pid)), signalText(d.sig), locales.SignalSend()
		}
		ui.Text(title).Style(style.FontSize(16), style.FontWeight(style.Bold))
		ui.Text(body)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.err != nil && !d.gone {
			ui.Text(signalErrorText(d.err)).Style(style.TextColor(style.Palette.Danger), style.MaxLines(3))
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if d.busy {
				ui.Spinner()
				if d.waiting {
					widgets.Muted(locales.KillWaiting())
				}
			}
			ui.Spacer()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if d.gone {
				ui.PrimaryButton(locales.Close()).OnClick(func() {
					a.closeSignalDialog()
				})
				return
			}
			ui.Button(locales.Cancel()).OnClick(func() {
				a.closeSignalDialog()
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.PrimaryButton(ok).Disabled(d.busy).Clicked() && a.processes.dlg == d {
				a.sendSignal(d)
			}
		})
	})
}
