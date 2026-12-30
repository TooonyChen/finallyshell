package app

import (
	"runtime"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The lines a notch of the mouse wheel scrolls a terminal, as the Mouse
// page offers them; the terminal's own is 3.
const (
	defaultWheelLines = 3
	maxWheelLines     = 20
)

// mouseGOOS is the system whose keys the Mouse page names; tests set it.
var mouseGOOS = runtime.GOOS

// rightClicks are the choices of what a right click does, in the order the
// Mouse page lists them.
var rightClicks = []struct {
	value  config.RightClick
	action terminal.RightClickAction
	label  func() string
}{
	{config.RightClickMenu, terminal.RightClickContextMenu, locales.RightClickMenu},
	{config.RightClickPaste, terminal.RightClickPaste, locales.RightClickPaste},
	{config.RightClickCopy, terminal.RightClickCopy, locales.RightClickCopy},
	{config.RightClickCopyOrPaste, terminal.RightClickCopyOrPaste, locales.RightClickCopyOrPaste},
	{config.RightClickIgnore, terminal.RightClickIgnore, locales.RightClickIgnore},
}

// rightClickAction is the terminal's action for r: the context menu for a
// value it does not know, as a newer version may have written.
func rightClickAction(r config.RightClick) terminal.RightClickAction {
	for _, c := range rightClicks {
		if c.value == r {
			return c.action
		}
	}
	return terminal.RightClickContextMenu
}

// wheelLines is how many lines a notch of the wheel scrolls, as the
// settings say, kept in the range the Mouse page offers.
func wheelLines(s config.Settings) int {
	if s.WheelLines <= 0 {
		return defaultWheelLines
	}
	return min(s.WheelLines, maxWheelLines)
}

func copyOnSelect(s config.Settings) terminal.CopyOnSelect {
	if s.CopyOnSelect {
		return terminal.CopyOnSelectClipboard
	}
	return terminal.CopyOnSelectNone
}

func scrollMultiplier(s config.Settings) terminal.ScrollMultiplier {
	return terminal.ScrollMultiplier{Discrete: float32(wheelLines(s))}
}

// mouseOptions sets the options of a new terminal that the Mouse page
// sets.
func (a *App) mouseOptions(o *terminal.Options) {
	s := a.settings
	o.CopyOnSelect = copyOnSelect(s)
	o.ScrollMultiplier = scrollMultiplier(s)
	o.RightClick = rightClickAction(s.RightClick)
	if s.NoLinkClick {
		// Every link taken, and none opened: the terminal has no option
		// that turns Ctrl+click off, and opens what OpenLink leaves.
		o.OpenLink = func(string) bool { return true }
	}
}

// applyMouse gives an open terminal the Mouse page's settings that it can
// change as it runs: copy on select and the wheel. A right click and
// Ctrl+click keep what they did until the session connects again, as the
// terminal takes them only as it starts.
func (a *App) applyMouse(t *terminal.Terminal) {
	t.SetCopyOnSelect(copyOnSelect(a.settings))
	t.SetScrollMultiplier(scrollMultiplier(a.settings))
}

// changeTerminalSettings changes the settings with fn, as changeSettings
// does, and gives the open terminals the change.
func (a *App) changeTerminalSettings(fn func()) {
	a.changeSettings(fn)
	a.applyTerminalSettings()
}

// mousePage is the Mouse page of the terminal's options: selecting, the
// right click, links and the wheel.
func (a *App) mousePage() {
	ui.Column().Style(style.Gap(8)).Children(func() {
		ui.Text(locales.MouseSelection()).Style(style.FontWeight(style.Bold))
		on := a.settings.CopyOnSelect
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&on, locales.OptionCopyOnSelect()).Changed() {
			a.changeTerminalSettings(func() { a.settings.CopyOnSelect = on })
		}
		widgets.Muted(locales.OptionCopyOnSelectNote()).Style(style.FontSize(12), style.PaddingStart(18))
	})

	ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.MouseRightClick()).Style(style.FontWeight(style.Bold))
		labels := make([]string, len(rightClicks))
		chosen := rightClicks[0].label()
		for i, rc := range rightClicks {
			labels[i] = rc.label()
			if rc.value == a.settings.RightClick {
				chosen = labels[i]
			}
		}
		// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Select(&chosen, labels).Style(style.Width(320)).Label(locales.MouseRightClick()).Changed() {
			for i, rc := range rightClicks {
				if labels[i] == chosen {
					a.changeTerminalSettings(func() { a.settings.RightClick = rc.value })
				}
			}
		}
		widgets.Muted(locales.MouseNextConnect()).Style(style.FontSize(12))
	})

	ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.MouseLinks()).Style(style.FontWeight(style.Bold))
		key := "Ctrl"
		if mouseGOOS == "darwin" {
			key = "Cmd"
		}
		on := !a.settings.NoLinkClick
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Checkbox(&on, locales.OptionOpenLinks(key)).Changed() {
			a.changeTerminalSettings(func() { a.settings.NoLinkClick = !on })
		}
		widgets.Muted(locales.OptionOpenLinksNote()).Style(style.FontSize(12), style.PaddingStart(18))
	})

	ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.MouseScrolling()).Style(style.FontWeight(style.Bold))
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Text(locales.OptionWheelLines())
			lines := float64(wheelLines(a.settings))
			// TODO(mygo 1.0): ui.NumberInput takes a signal in 1.0, not a pointer: keep lines in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.NumberInput(&lines, 1, maxWheelLines, 1).Style(style.Width(90)).Label(locales.OptionWheelLines()).Changed() {
				a.changeTerminalSettings(func() {
					a.settings.WheelLines = int(lines)
					if a.settings.WheelLines == defaultWheelLines {
						a.settings.WheelLines = 0 // the default, written as nothing
					}
				})
			}
		})
		if mouseGOOS == "windows" {
			widgets.Muted(locales.OptionWheelLinesWindows()).Style(style.FontSize(12))
		}
	})
}
