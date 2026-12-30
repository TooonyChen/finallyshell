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

// traceRun is a route traced on the server, in a tab of the Network
// tab: with NextTrace, or traceroute or tracepath when it is not there.
type traceRun struct {
	target  string
	r       monitor.TraceResult
	running bool
	gen     int
	cancel  context.CancelFunc

	row   int // the place of the hop chosen, -1 for none
	place listPlace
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
	ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Padding(0, 4, 0, 4), style.NoShrink(true)).Children(func() {
		running := a.live(func() bool { return tr.running })
		ui.Show(running, func() { ui.Spinner().Label(locales.Tracing()) })
		ui.Show(a.live(func() bool { return tr.running || tr.r.Tool != "" }), func() {
			widgets.Muted(a.live(func() string { return traceToolText(tr.r) })).Style(style.FontSize(12), style.SingleLine(true))
		})
		widgets.IconButton("copy", locales.Copy()).OnClick(func() {
			if len(tr.r.Hops) > 0 {
				c.WriteClipboard(a.traceText(tr))
			}
		})
		widgets.IconButton("refresh-cw", locales.TraceAgain()).OnClick(a.on(func() {
			if canTrace(s) {
				a.runTrace(s, tr)
			}
		}))
	})
}

// traceMenuItem is the item of a menu that traces the route to target.
func (a *App) traceMenuItem(m *ui.Menu, s *Session, target string) {
	m.Item(locales.TraceRoute()).Disabled(!canTrace(s)).OnClick(a.on(func() {
		if canTrace(s) {
			a.startTrace(s, target)
		}
	}))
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
	tr := t.trace
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		type missing struct {
			it   bool
			tool string
		}
		ui.DynamicOn(a.live(func() missing { return missing{tr.r.NoNextTrace, tr.r.Tool} }), func(m missing) {
			if m.it {
				nextTraceMissing(m.tool)
			}
		})
		failed := a.live(func() bool { return tr.r.Done && tr.r.Err != nil })
		ui.Show(failed, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8, 10)).Children(func() {
				ui.Text(a.live(func() string {
					if tr.r.Err == nil {
						return ""
					}
					return traceErrorText(tr.r.Err)
				})).Style(style.TextColor(style.Palette.Danger), style.Shrink(1), style.MinWidth(0))
				ui.Show(a.live(func() bool { return canTrace(s) && !errors.Is(tr.r.Err, monitor.ErrNoTraceTool) }), func() {
					ui.Button(locales.Retry()).OnClick(a.on(func() { a.runTrace(s, tr) }))
				})
			})
		})
		type look struct{ waiting, none, nt, located bool }
		ui.DynamicOn(a.live(func() look {
			r := tr.r
			none := len(r.Hops) == 0
			return look{none && tr.running, none && r.Done && r.Err != nil, r.Tool == monitor.ToolNextTrace, a.locationsShown()}
		}), func(l look) {
			switch {
			case l.none:
			case l.waiting:
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10)).Children(func() {
					ui.Spinner().Label(locales.Tracing())
					widgets.Muted(locales.TracingTo(tr.target))
				})
			default:
				a.traceHops(s, tr)
			}
		})
	})
}

// traceHops is the table of the route's hops.
func (a *App) traceHops(s *Session, tr *traceRun) {
	c := ui.Current()
	cols := a.traceColumns(tr.r)
	// The rows are the hops' places, from 1, as 0 is none.
	hop := func(i int) monitor.TraceHop { return at(tr.r.Hops, i-1) }
	row := a.bind(func() int { return tr.row + 1 }, func(i int) { tr.row = i - 1 })
	t := ui.Table(a.live(func() []int {
		rows := places(len(tr.r.Hops))
		for i := range rows {
			rows[i]++
		}
		return rows
	}), func(i int) int { return i }, cols, func(i, col int) {
		text := a.live(func() string {
			h := hop(i)
			switch cols[col].ID {
			case "hop":
				return strconv.Itoa(h.TTL)
			case "ip":
				if h.IP == "" {
					return "*"
				}
				return h.IP
			case "rtt":
				return traceRTT(h)
			case "loc":
				return a.hopPlace(tr.r, h)
			case "asn":
				if h.ASN != "" {
					return "AS" + strings.TrimPrefix(strings.ToUpper(h.ASN), "AS")
				}
			case "host":
				return h.Host
			}
			return ""
		})
		ui.Text(text).Style(style.SingleLine(true)).Tooltip(text)
	}).RowHeight(0).Select(row).
		RowLabel(func(i int) string { return strconv.Itoa(hop(i).TTL) + " " + hop(i).IP }).
		CellMenu(func(m *ui.Menu, i, _ int) {
			ip := hop(i).IP
			if ip == "" {
				return
			}
			m.Item(locales.NetCopyIP()).OnClick(func() { c.WriteClipboard(ip) })
			m.Separator()
			a.traceMenuItem(m, s, ip)
		}).
		Label(tr.target).Style(style.Grow(1))
	keepTable(&tr.place, t)
}

// nextTraceMissing says that NextTrace is not on the server, with the
// command of its README that installs it, which the app never runs, and
// the tool that traces in its place, if any.
func nextTraceMissing(tool string) {
	c := ui.Current()
	ui.Row().Style(style.Padding(5, 8, 5, 10), style.Gap(8), style.Align(style.Center), style.Background(colors.note), style.BorderColor(colors.line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		text := locales.NextTraceMissing()
		if tool != "" {
			text = locales.NextTraceMissingFallback(tool)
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
	done := func(d *traceDialog) {
		if a.network.dlg == d {
			a.network.dlg = nil
		}
	}
	// Its session is gone.
	a.follow(func() {
		if d := a.network.dlg; d != nil && !a.isOpen(d.s) {
			done(d)
			a.changed()
		}
	})
	a.dialog(func() *traceDialog {
		if d := a.network.dlg; d != nil && a.dialogHere(d.s) {
			return d
		}
		return nil
	}, done, func(d *traceDialog, _ ui.Element) {
		trace := a.on(func() {
			target := strings.TrimSpace(d.target)
			if !monitor.ValidTraceTarget(target) {
				d.bad = true
				return
			}
			done(d)
			if canTrace(d.s) && a.isOpen(d.s) {
				a.startTrace(d.s, target)
			}
		})
		ui.Column().Style(style.Width(380), style.Gap(12)).Children(func() {
			ui.Text(locales.TraceRouteTo()).Style(style.FontSize(16), style.FontWeight(style.Bold))
			ui.TextInput(a.bind(func() string { return d.target }, func(v string) { d.target, d.bad = v, false })).
				Placeholder(locales.TracePlaceholder()).OnSubmit(trace).Label(locales.TracePlaceholder()).AutoFocus()
			ui.Show(a.live(func() bool { return d.bad }), func() {
				ui.Text(locales.TraceInvalid()).Style(style.TextColor(style.Palette.Danger))
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				ui.Button(locales.Cancel()).OnClick(a.on(func() { done(d) }))
				ui.PrimaryButton(locales.TraceRoute()).OnClick(trace)
			})
		})
	})
}
