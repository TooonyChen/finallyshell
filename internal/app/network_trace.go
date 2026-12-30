package app

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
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
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// traceRun is a route traced on the server, in a tab of the Network
// tab: with NextTrace, or traceroute or tracepath when it is not there.
type traceRun struct {
	target  string
	r       monitor.TraceResult
	running bool
	gen     int
	cancel  context.CancelFunc

	table ui.ListState
	row   int
}

func (t *traceRun) stop() {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	t.gen++
	t.running = false
}

// startTrace traces the route to target in a tab of its own, or runs
// the tab's trace again when it has one.
func (a *App) startTrace(s *Session, target string) {
	ns := &s.net
	i := slices.IndexFunc(ns.tabs, func(t *netTab) bool { return t.trace != nil && t.trace.target == target })
	if i < 0 {
		ns.tabs = append(ns.tabs, &netTab{trace: &traceRun{target: target, row: -1}})
		i = len(ns.tabs) - 1
	}
	ns.tab = i
	a.runTrace(s, ns.tabs[i].trace)
}

// runTrace traces t's route on a goroutine, the hops shown as they
// arrive.
func (a *App) runTrace(s *Session, t *traceRun) {
	t.stop()
	t.r = monitor.TraceResult{}
	if s.status != statusConnected {
		t.r = monitor.TraceResult{Done: true, Err: errNoClient}
		return
	}
	if !execAllowed(s.Host) {
		// The host asks for no extra exec channels.
		t.r = monitor.TraceResult{Done: true, Err: errMonitorOff}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	gen, client, api, lang := t.gen, s.client, a.netAPI(), traceLang()
	t.running, t.cancel = true, cancel
	go func() {
		defer cancel()
		api.trace(ctx, client, t.target, lang, func(r monitor.TraceResult) {
			r.Hops = slices.Clone(r.Hops)
			a.post(func() {
				if t.gen != gen {
					return
				}
				t.r = r
				if r.Done {
					t.running, t.cancel = false, nil
				}
			})
		})
	}()
}

// traceTools are the state of the chosen trace and its buttons, at the
// end of the tab strip: copying the route, and tracing it again.
func (a *App) traceTools(s *Session, t *netTab) {
	c := ui.Current()
	tr := t.trace
	ui.Row().Key(t).Style(style.Gap(4), style.Align(style.Center), style.Padding(0, 4, 0, 4), style.NoShrink(true)).Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case tr.running:
			ui.Spinner().Label(locales.Tracing())
			widgets.Muted(traceToolText(tr.r)).Style(style.FontSize(12), style.SingleLine(true))
		case tr.r.Tool != "":
			widgets.Muted(traceToolText(tr.r)).Style(style.FontSize(12), style.SingleLine(true))
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if widgets.IconButton("copy", locales.Copy()).Clicked() && len(tr.r.Hops) > 0 {
			c.WriteClipboard(a.traceText(tr))
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if widgets.IconButton("refresh-cw", locales.TraceAgain()).Clicked() && canTrace(s) {
			a.runTrace(s, tr)
		}
	})
}

// traceToolText names what traces the route, while it runs.
func traceToolText(r monitor.TraceResult) string {
	switch r.Tool {
	case monitor.ToolNextTrace:
		return "NextTrace"
	case monitor.ToolTraceroute, monitor.ToolTracepath:
		return r.Tool
	}
	return locales.Tracing()
}

// traceColumns are the columns of a route: the Location column when
// NextTrace locates the hops, or the location data is on; ASN with
// NextTrace.
func (a *App) traceColumns(r monitor.TraceResult) []ui.TableColumn {
	cols := []ui.TableColumn{
		{ID: "hop", Title: locales.ColTraceHop(), Width: 52, Align: style.End},
		{ID: "ip", Title: locales.ColNetIP(), Width: 160},
		{ID: "rtt", Title: locales.ColTraceRTT(), Width: 90, Align: style.End},
	}
	nt := r.Tool == monitor.ToolNextTrace
	if nt || a.locationsShown() {
		cols = append(cols, ui.TableColumn{ID: "loc", Title: locales.ColNetLocation(), MinWidth: 220})
	}
	if nt {
		// NextTrace looks the hops up; traceroute -n and tracepath -n
		// do not.
		cols = append(cols, ui.TableColumn{ID: "asn", Title: locales.ColTraceASN(), Width: 80},
			ui.TableColumn{ID: "host", Title: locales.ColTraceHost(), MinWidth: 160})
	}
	return cols
}

func traceRTT(h monitor.TraceHop) string {
	if len(h.RTTs) == 0 {
		return "*"
	}
	var sum time.Duration
	for _, d := range h.RTTs {
		sum += d
	}
	return fmt.Sprintf("%.2f ms", float64(sum)/float64(len(h.RTTs))/float64(time.Millisecond))
}

// hopPlace is where a hop is: NextTrace's answer, else the location
// data's.
func (a *App) hopPlace(r monitor.TraceResult, h monitor.TraceHop) string {
	if r.Tool == monitor.ToolNextTrace {
		return strings.Join(h.Where, " ")
	}
	if ip, err := netip.ParseAddr(h.IP); err == nil && a.locationsShown() {
		return a.placeOf(ip, true)
	}
	return ""
}

func (a *App) traceView(s *Session, t *netTab) {
	c := ui.Current()
	tr := t.trace
	r := tr.r
	ui.Column().Key(t).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		if r.NoNextTrace {
			nextTraceMissing(r)
		}
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case r.Done && r.Err != nil:
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8, 10)).Children(func() {
				ui.Text(traceErrorText(r.Err)).Style(style.TextColor(style.Palette.Danger), style.Shrink(1), style.MinWidth(0))
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				if canTrace(s) && !errors.Is(r.Err, monitor.ErrNoTraceTool) && ui.Button(locales.Retry()).Clicked() {
					a.runTrace(s, tr)
				}
			})
			if len(r.Hops) == 0 {
				return
			}
		case tr.running && len(r.Hops) == 0:
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10)).Children(func() {
				ui.Spinner().Label(locales.Tracing())
				widgets.Muted(locales.TracingTo(tr.target))
			})
			return
		}
		cols := a.traceColumns(r)
		hops := r.Hops
		tr.table.Selected = &tr.row
		tr.table.Label = func(i int) string { return strconv.Itoa(hops[i].TTL) + " " + hops[i].IP }
		tr.table.CellMenu = func(m *ui.Menu, row, col int) {
			if row < 0 || row >= len(hops) || hops[row].IP == "" {
				return
			}
			m.Item(locales.NetCopyIP()).OnClick(func() {
				c.WriteClipboard(hops[row].IP)
			})
			m.Separator()
			// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
			if m.Item(locales.TraceRoute()).Disabled(!canTrace(s)).Chosen() && canTrace(s) {
				a.startTrace(s, hops[row].IP)
			}
		}
		// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
		ui.Table(&tr.table, cols, len(hops), func(row, col int) {
			h := hops[row]
			var text string
			switch cols[col].ID {
			case "hop":
				text = strconv.Itoa(h.TTL)
			case "ip":
				text = h.IP
				if text == "" {
					text = "*"
				}
			case "rtt":
				text = traceRTT(h)
			case "loc":
				text = a.hopPlace(r, h)
			case "asn":
				text = h.ASN
				if text != "" {
					text = "AS" + strings.TrimPrefix(strings.ToUpper(text), "AS")
				}
			case "host":
				text = h.Host
			}
			ui.Text(text).Style(style.SingleLine(true)).Tooltip(text)
		}).Style(style.Grow(1)).Label(tr.target)
	})
}

// nextTraceMissing says that NextTrace is not on the server, with the
// command of its README that installs it, which the app never runs.
func nextTraceMissing(r monitor.TraceResult) {
	c := ui.Current()
	ui.Row().Key("nexttrace").Style(style.Padding(5, 8, 5, 10), style.Gap(8), style.Align(style.Center), style.Background(colors.note), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		text := locales.NextTraceMissing()
		if r.Tool != "" {
			text = locales.NextTraceMissingFallback(r.Tool)
		}
		ui.Text(text).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(text)
		ui.Text(monitor.NextTraceInstall).Style(style.Font("monospace"), style.FontSize(12), style.SingleLine(true), style.Padding(2, 6), style.Radius(4), style.Background(style.Palette.Background), style.Shrink(1), style.MinWidth(0)).Selectable()

		widgets.IconButton("copy", locales.Copy()).OnClick(func() {
			c.WriteClipboard(monitor.NextTraceInstall)
		})
	})
}

func traceErrorText(err error) string {
	var te *monitor.TraceError
	switch {
	case errors.Is(err, monitor.ErrNoTraceTool):
		return locales.TraceNoTool()
	case errors.As(err, &te):
		return locales.TraceFailed(te.Msg)
	case errors.Is(err, errMonitorOff):
		return locales.MonitorOff()
	}
	return locales.TraceFailed(describeProcError(err))
}

// traceText is the route as text, for Copy.
func (a *App) traceText(t *traceRun) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s)\n", locales.TraceTab(t.target), traceToolText(t.r))
	for _, h := range t.r.Hops {
		ip := h.IP
		if ip == "" {
			ip = "*"
		}
		line := []string{strconv.Itoa(h.TTL), ip, traceRTT(h)}
		for _, s := range []string{a.hopPlace(t.r, h), h.ASN, h.Host} {
			if s != "" {
				line = append(line, s)
			}
		}
		b.WriteString(strings.Join(line, "\t") + "\n")
	}
	return b.String()
}

// errMonitorOff is a trace on a host whose server monitor is off, which
// opens no exec channels.
var errMonitorOff = errors.New("the server monitor is off for this host")

// canTrace says whether s can trace a route now.
func canTrace(s *Session) bool { return s.status == statusConnected && execAllowed(s.Host) }

// traceDialog asks for the address or host to trace the route to.
type traceDialog struct {
	s      *Session
	target string
	bad    bool // what was typed cannot be traced
}

func (a *App) openTraceDialog(s *Session, target string) {
	a.network.dlg = &traceDialog{s: s, target: target}
}

// traceDialogs draws the trace dialog while it is open, as a modal of
// the main window: dialogs calls it.
func (a *App) traceDialogs() {
	d := a.network.dlg
	if d == nil || !a.dialogHere(d.s) {
		return
	}
	open := true
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&open, func() {
		ui.Column().Style(style.Width(380), style.Gap(12)).Children(func() {
			ui.Text(locales.TraceRouteTo()).Style(style.FontSize(16), style.FontWeight(style.Bold))
			go1 := false
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.target in a *ui.Signal and pass it
			f := ui.TextInput(&d.target).Placeholder(locales.TracePlaceholder()).Label(locales.TracePlaceholder()).AutoFocus()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if f.Changed() {
				d.bad = false
			}
			// TODO(mygo 1.0): this handler changes go1, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			f.OnSubmit(func() {
				go1 = true
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if d.bad {
				ui.Text(locales.TraceInvalid()).Style(style.TextColor(style.Palette.Danger))
			}
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(locales.Cancel()).OnClick(func() {
					open = false
				})
				ui.PrimaryButton(locales.TraceRoute()).OnClick(func() {
					go1 = true
				})
			})
			if go1 {
				target := strings.TrimSpace(d.target)
				if !monitor.ValidTraceTarget(target) {
					d.bad = true
					return
				}
				open = false
				if canTrace(d.s) && a.isOpen(d.s) {
					a.startTrace(d.s, target)
				}
			}
		})
	})
	if !open || !a.isOpen(d.s) {
		if a.network.dlg == d {
			a.network.dlg = nil
		}
	}
}
