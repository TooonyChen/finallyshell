package app

import (
	"slices"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/monitor"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// netPicker is the side panel's choice of network interfaces for a
// session's host: those its graph shows, and what choosing others does.
// The zero netPicker, as the skeleton has, shows no menu.
type netPicker struct {
	chosen []string
	choose func(names []string)
}

func (a *App) netPicker(s *Session) netPicker {
	if s == nil || s.Host == nil {
		return netPicker{}
	}
	h := s.Host
	return netPicker{chosen: h.MonitorIfaces, choose: func(names []string) { a.setMonitorIfaces(h, names) }}
}

// setMonitorIfaces makes the graph of h's sessions show names, none for
// the busiest interface, and saves it with the host.
func (a *App) setMonitorIfaces(h *config.Host, names []string) {
	if len(names) == 0 {
		names = nil
	}
	h.MonitorIfaces = names
	if saved := a.hosts.Host(h.ID); saved != nil {
		if saved != h {
			saved.MonitorIfaces = slices.Clone(names)
		}
		a.saveHosts(a.hosts)
	}
}

// netGraph is the network row of the side panel, its speeds and the
// interfaces' menu, and its graph: of the interfaces chosen for the host
// of s, summed, or of the busiest.
func (a *App) netGraph(st *monitor.Stats, s *Session) {
	view := func() monitor.NetView { return st.Net(a.netPicker(s).chosen) }
	a.netRow(view, func() {
		label := a.live(func() string { l, _ := netLabel(view()); return l })
		tip := a.live(func() string {
			l, tip := netLabel(view())
			if tip == "" {
				return l
			}
			return tip
		})
		a.netLabelButton(label, tip, func(m *ui.Menu) { a.netIfaceMenu(m, st, view(), a.netPicker(s)) })
	})
	widgets.Sparkline(monitor.HistoryLen, a.live(func() [][]float64 {
		v := view()
		return [][]float64{v.TxHist, v.RxHist}
	}), []style.Color{txChart, rxChart}, formatBytes)
}

// netLabel is what the graph's top right says it shows, and its tooltip:
// the interfaces, joined with "+", and those chosen that are missing.
func netLabel(v monitor.NetView) (label, tip string) {
	label = strings.Join(v.Names, " + ")
	switch {
	case v.Auto && len(v.Missing) > 0:
		if label == "" {
			label = locales.NetIfaceAuto()
		} else {
			label = locales.NetIfaceFallback(label)
		}
		tip = locales.NetIfacesMissing(strings.Join(v.Missing, ", "))
	case len(v.Missing) > 0:
		tip = locales.NetIfacesPartlyMissing(strings.Join(v.Missing, ", "))
	case label == "":
		label = locales.NetIfaceAuto()
	}
	return label, tip
}

// netIfaceMenu is the interfaces' menu: Automatic, every interface with its
// speeds, then those chosen that the server does not have, so that they
// can be unchecked.
func (a *App) netIfaceMenu(m *ui.Menu, st *monitor.Stats, v monitor.NetView, p netPicker) {
	choose := func(names []string) func() { return a.on(func() { p.choose(names) }) }
	m.MaxWidth(320)
	auto := m.Item(locales.NetIfaceAutomatic()).ID("auto").Checked(len(p.chosen) == 0).OnClick(choose(nil))
	if st.Iface != "" {
		auto.Trailing(st.Iface)
	}
	m.Separator()
	for _, it := range st.Ifaces {
		m.Item(it.Name).ID("if:" + it.Name).Checked(slices.Contains(p.chosen, it.Name)).
			Trailing("↑" + formatBytes(it.TxRate) + "  ↓" + formatBytes(it.RxRate)).
			OnClick(choose(toggleIface(p.chosen, it.Name)))
	}
	for _, name := range v.Missing {
		m.Item(name).ID("if:" + name).Checked(true).Trailing(locales.NetIfaceNotFound()).
			OnClick(choose(toggleIface(p.chosen, name)))
	}
}

// toggleIface is chosen with name added, or taken out when it is there.
func toggleIface(chosen []string, name string) []string {
	if slices.Contains(chosen, name) {
		return slices.DeleteFunc(slices.Clone(chosen), func(n string) bool { return n == name })
	}
	return append(slices.Clone(chosen), name)
}

// netLabelButton is the label at the graph's top right as the button
// that opens the interfaces' menu.
func (a *App) netLabelButton(label, tip func() string, menu func(m *ui.Menu)) {
	ui.ButtonBase().Label(locales.NetIfaces()).Tooltip(tip).
		Style(style.Gap(2), style.Padding(0, 4, 0, 4), style.Radius(4), style.Shrink(1), style.MinWidth(0), style.Hover(style.Background(colors.line))).
		Children(func() {
			widgets.Muted(label).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			ui.Icon(icons.Get("chevron-down")).Style(style.FontSize(12), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
		}).
		PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Align: style.End}})
}
