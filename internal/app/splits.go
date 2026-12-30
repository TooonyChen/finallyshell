package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The pane sizes when none are saved, and where a double click on a
// divider puts it back.
const (
	defaultSideWidth   = 240 // DIPs
	defaultMonitorPct  = 62
	defaultTerminalPct = 64
	defaultTreeWidth   = 200 // DIPs
	// The monitor's share of the right column above the bottom panel,
	// when both are there.
	defaultRightMonitorPct = 45
)

// splitLimits are the smallest sizes, in DIPs, a divider's drag leaves to
// the pane before it (first) and the one after it (second). MyGo's own
// limit is 40 DIPs: too little for a sidebar or a terminal to show
// anything.
type splitLimits struct {
	first, second float32
	vertical      bool // the panes are stacked, the size their height
	percent       bool // the size is first's percentage of the room
}

// swapped is l with the panes the other way round.
func (l splitLimits) swapped() splitLimits {
	l.first, l.second = l.second, l.first
	return l
}

var (
	// The left column's divider and the monitor's over the session list
	// in the default layout; layoutview.go works out each divider's
	// limits from the blocks beside it, which are these in that layout.
	// The sidebar keeps the monitor's tables readable; the main area keeps
	// the file table's columns.
	sidebarLimits = splitLimits{first: columnMinWidth, second: centerMinWidth}
	// The monitor keeps its IP line; the session list its title and a row.
	monitorLimits = splitLimits{first: 60, second: 90, vertical: true, percent: true}
	// The terminal keeps a few rows above its command bar; the bottom
	// panel its tabs, path bar and a row of the table.
	terminalLimits = splitLimits{first: terminalMinHeight, second: 120, vertical: true, percent: true}
	// The tree keeps a short folder name; the table its name column.
	treeLimits = splitLimits{first: 100, second: 240}
)

// maxSavedWidth is the widest a saved sidebar, tree or right column may
// be: more is not a size a divider was dragged to, and is ignored.
const maxSavedWidth = 1600

// layoutSaveDelay is how long the dividers rest before their sizes are
// saved, so that a drag writes the settings once, not at each move.
const layoutSaveDelay = 400 * time.Millisecond

// restoreLayout takes the pane sizes saved in the settings, keeping the
// defaults for those missing or out of range.
func (a *App) restoreLayout() {
	s := a.settings
	if s.SidebarWidth >= sidebarLimits.first && s.SidebarWidth <= maxSavedWidth {
		a.sideWidth = s.SidebarWidth
	}
	if s.TreeWidth >= treeLimits.first && s.TreeWidth <= maxSavedWidth {
		a.treeWidth = s.TreeWidth
	}
	if s.MonitorPercent > 0 && s.MonitorPercent < 100 {
		a.monitorPct = s.MonitorPercent
	}
	if s.TerminalPercent > 0 && s.TerminalPercent < 100 {
		a.terminalPct = s.TerminalPercent
	}
	a.bottomHidden = s.BottomPanelHidden
	a.layout = arrangementOf(s)
	// The right column may be narrower than the panel needs while the
	// panel is not in it; it widens to that as the panel comes in.
	if s.RightPanelWidth >= columnMinWidth && s.RightPanelWidth <= maxSavedWidth {
		a.rightWidth = s.RightPanelWidth
	}
	if s.RightMonitorPercent > 0 && s.RightMonitorPercent < 100 {
		a.rightMonitorPct = s.RightMonitorPercent
	}
	a.restoreCmdEditor()
	// The Processes and Network tabs' sizes, which the sessions share.
	if s.ProcListPercent > 0 && s.ProcListPercent < 100 {
		a.processes.listPct = s.ProcListPercent
	}
	if s.ProcFieldsPercent > 0 && s.ProcFieldsPercent < 100 {
		a.processes.fieldsPct = s.ProcFieldsPercent
	}
	if s.NetListPercent > 0 && s.NetListPercent < 100 {
		a.network.listPct = s.NetListPercent
	}
}

// divider is a divider between two panes, first and second, side by side
// or stacked as its limits say. The size it changes is one of the app's,
// which shown reads and set writes.
type splitDivider struct {
	shown func() float32
	set   func(v float32)
	// reset is the size a double click puts back.
	reset  float32
	limits func() splitLimits
	// end has the size be the second pane's, kept from the end edge: more
	// room goes to the first.
	end bool
	// kept leaves the size to its owner, as a pane's: it is not saved
	// with the layout.
	kept bool
}

// split lays out first and second with the divider d between them. The
// panes keep their least sizes as it moves; a window too small for the
// size the user chose shows less, and gives it back when there is room
// again. The size is saved once the divider rests.
func (a *App) split(d splitDivider, first, second func()) *ui.SplitElement {
	size := a.bind(d.shown, func(v float32) {
		d.set(v)
		if !d.kept {
			a.layoutMoved()
		}
	})
	// The kind of split the limits are of stays; the Watch below follows
	// the rest.
	l := ui.Untrack(d.limits)
	var sp *ui.SplitElement
	switch {
	case l.vertical && l.percent:
		sp = ui.SplitVerticalPercent(size, first, second)
	case l.vertical:
		sp = ui.SplitVertical(size, first, second)
	case l.percent:
		sp = ui.SplitPercent(size, first, second)
	default:
		sp = ui.Split(size, first, second)
	}
	if d.end {
		sp.Second()
	}
	ui.Watch(a.live(d.limits), func(l, _ splitLimits) {
		sp.Limits(ui.SplitLimits{FirstMin: l.first, SecondMin: l.second})
	})
	sp.Reset(d.reset).Style(style.Width(style.Fill), style.Height(style.Fill))
	return sp
}

// layoutMoved has the pane sizes saved once they rest.
func (a *App) layoutMoved() {
	a.layoutDirty = true
	if a.layoutTimer != nil {
		a.layoutTimer()
	}
	a.layoutTimer = ui.Current().After(layoutSaveDelay, a.on(func() {
		if a.layoutDirty {
			a.saveLayout()
		}
	}))
}

func (a *App) saveLayout() {
	a.layoutDirty = false
	if a.layoutTimer != nil {
		a.layoutTimer()
		a.layoutTimer = nil
	}
	a.settings.SidebarWidth = a.sideWidth
	a.settings.MonitorPercent = a.monitorPct
	a.settings.TerminalPercent = a.terminalPct
	a.settings.BottomPanelHidden = a.bottomHidden
	a.layout.store(&a.settings)
	a.settings.RightPanelWidth = a.rightWidth
	a.settings.RightMonitorPercent = a.rightMonitorPct
	a.settings.TreeWidth = a.treeWidth
	a.settings.ProcListPercent = a.processes.listPct
	a.settings.ProcFieldsPercent = a.processes.fieldsPct
	a.settings.NetListPercent = a.network.listPct
	a.keepCmdEditorLayout()
	a.saveSettings(a.settings)
}
