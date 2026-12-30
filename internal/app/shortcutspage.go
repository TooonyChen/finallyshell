package app

import (
	"runtime"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// shortcutsPage is the state of Options › Terminal › Shortcuts: the row
// chosen, and the dialog that takes a new key for it.
type shortcutsPage struct {
	list ui.ListState
	row  int
	// capturing shows the dialog for the action of capture.
	capturing bool
	capture   keyCapture
}

// keyCapture is what the dialog took: the key pressed last, for the
// action id.
type keyCapture struct {
	id    shortcutID
	key   keyCombo
	taken bool // a key was pressed
}

// optionAsAltShown tells whether the page has Option as Alt, which only
// macOS has.
var optionAsAltShown = runtime.GOOS == "darwin"

// shortcutsPageView is the Shortcuts page: the actions and their keys,
// as FinalShell's, with Change, Reset and Reset all, and Option as Alt on
// macOS.
func (a *App) shortcutsPageView() {
	p := &a.shortcutsUI
	goos := runtime.GOOS
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if optionAsAltShown {
		ui.Column().Style(s.Gap(4), s.Padding(0, 0, 6, 0)).Children(func() {
			on := a.settings.OptionAsAlt
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if ui.Checkbox(&on, locales.OptionAsAlt()).Changed() {
				a.changeSettings(func() { a.settings.OptionAsAlt = on })
			}
			widgets.Muted(locales.OptionAsAltNote()).Style(s.FontSize(12), s.PaddingStart(18))
		})
	}
	cols := []ui.TableColumn{
		{Title: locales.ShortcutColAction(), ID: "action"},
		{Title: locales.ShortcutColKey(), ID: "key", Width: 130},
		{Title: locales.ShortcutColDefault(), ID: "default", Width: 130},
	}
	p.list.Selected = &p.row
	p.list.Label = func(i int) string { return shortcutActions[i].title() }
	// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
	table := ui.Table(&p.list, cols, len(shortcutActions), func(row, col int) {
		act := &shortcutActions[row]
		switch col {
		case 0:
			ui.Text(act.title()).Style(s.SingleLine(true))
		case 1:
			t := ui.Text(a.shortcutLabel(act.id)).Style(s.SingleLine(true))
			if *act.field(&a.settings.Shortcuts) != "" {
				// TODO(mygo 1.0): .Bold is an attribute now: put s.FontWeight(s.Bold) in the element's Style, given a signal or a function of the state
				t.Bold() // the user's
			}
		case 2:
			t := ui.Text(act.defaultKey(goos).label(goos, act.digits)).Style(s.SingleLine(true))
			if row != p.row {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				t.TextColor(s.Palette.TextMuted)
			}
		}
	}).Style(s.Height(328))
	chosen := p.row >= 0 && p.row < len(shortcutActions)
	// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
	if table.Submitted() && chosen {
		a.startCapture(shortcutActions[p.row].id)
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Button(locales.ShortcutChange()).Disabled(!chosen).OnClick(func() {
			a.startCapture(shortcutActions[p.row].id)
		})
		ui.Button(locales.ShortcutReset()).Disabled(!chosen || *shortcutActions[max(p.row, 0)].field(&a.settings.Shortcuts) == "").OnClick(func() {
			act := &shortcutActions[p.row]
			a.changeSettings(func() { rebind(&a.settings.Shortcuts, goos, act.id, act.defaultKey(goos)) })
		})
		ui.Box().Style(s.Grow(1))
		ui.Button(locales.ShortcutResetAll()).Disabled(a.settings.Shortcuts == config.Shortcuts{}).OnClick(func() {
			a.changeSettings(func() { a.settings.Shortcuts = config.Shortcuts{} })
		})
	})
	widgets.Muted(locales.ShortcutsNote()).Style(s.FontSize(12))
	a.captureDialog()
}

// startCapture opens the dialog that takes a new key for id.
func (a *App) startCapture(id shortcutID) {
	a.shortcutsUI.capturing = true
	a.shortcutsUI.capture = keyCapture{id: id}
}

// captureDialog takes a key for an action: the key pressed shows, with
// why it cannot be the action's (a key the shell or the system needs) or
// what it clashes with, and OK binds it.
func (a *App) captureDialog() {
	p := &a.shortcutsUI
	goos := runtime.GOOS
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep p.capturing in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&p.capturing, func() {
		cp := &p.capture
		act := actionOf(cp.id)
		ui.Column().Style(s.Width(420), s.Gap(10)).Children(func() {
			ui.Text(locales.ShortcutCaptureTitle(act.title())).Style(s.FontSize(15), s.FontWeight(s.Bold))
			prompt := locales.ShortcutCapturePrompt()
			if act.digits {
				prompt = locales.ShortcutCaptureDigits()
			}
			widgets.Muted(prompt)
			text := locales.ShortcutCaptureWaiting()
			if cp.taken {
				text = cp.key.label(goos, act.digits)
			}
			// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
			field := ui.Box().Style(s.Height(44), s.Align(s.Center), s.Justify(s.Center), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface)).
				Focusable().AutoFocus().Label(locales.ShortcutCaptureTitle(act.title())).
				HandleInput(func(ev ui.InputEvent) bool {
					// Escape alone closes the dialog; the modifiers alone
					// wait for a key.
					if ev.Kind != ui.InputKeyDown || ev.Key == ui.KeyUnknown || ev.Key == ui.KeyEscape && ev.Mods == 0 {
						return false
					}
					k := keyCombo{ev.Mods, ev.Key}
					if act.digits && isDigit(k.Key) {
						k.Key = ui.Key1
					}
					cp.key, cp.taken = k, true
					return true
				})
			if field.Focused() {
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				field.Border(2, s.Palette.Accent)
			}
			field.Children(func() {
				t := ui.Text(text).Style(s.FontSize(16))
				if !cp.taken {
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					t.TextColor(s.Palette.TextMuted)
				}
			})
			problem := keyOK
			if cp.taken {
				problem = checkShortcut(goos, cp.id, cp.key)
			}
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case problem != keyOK:
				ui.Text(problem.message(goos)).Style(s.TextColor(colors.problemText))
			case cp.taken:
				for _, id := range shortcutConflicts(&a.settings.Shortcuts, goos, cp.id, cp.key) {
					ui.Text(locales.ShortcutConflict(actionOf(id).title())).Style(s.TextColor(colors.warningText))
				}
				if terminalKeyClash(cp.key, act.digits) {
					ui.Text(locales.ShortcutTerminalKey()).Style(s.TextColor(colors.warningText))
				}
				if altShellKey(goos, cp.id, cp.key) {
					ui.Text(locales.ShortcutShellAltWarn()).Style(s.TextColor(colors.warningText))
				}
			}
			ui.Row().Style(s.Gap(8), s.Padding(6, 0, 0, 0)).Children(func() {
				// TODO(mygo 1.0): this handler changes cp.key, cp.taken, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(locales.ShortcutUseDefault()).OnClick(func() {
					cp.key, cp.taken = act.defaultKey(goos), true
				})
				ui.Box().Style(s.Grow(1))
				// TODO(mygo 1.0): this handler changes p.capturing, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(locales.Cancel()).OnClick(func() {
					p.capturing = false
				})
				ui.PrimaryButton(locales.Ok()).Disabled(!cp.taken || problem != keyOK).OnClick(func() {
					id, k := cp.id, cp.key
					a.changeSettings(func() { rebind(&a.settings.Shortcuts, goos, id, k) })
					p.capturing = false
				})
			})
		})
	})
}
