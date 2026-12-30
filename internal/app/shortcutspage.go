package app

import (
	"cmp"
	"runtime"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shortcutsPage is the state of Options › Terminal › Shortcuts: the
// dialog that takes a new key for an action.
type shortcutsPage struct {
	// capturing shows the dialog for the action of capture.
	capturing bool
	capture   keyCapture
	// row is the action chosen in the table.
	row shortcutID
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
	goos := runtime.GOOS
	if optionAsAltShown {
		ui.Column().Style(s.Gap(4), s.Padding(0, 0, 6, 0)).Children(func() {
			a.settingCheck(locales.OptionAsAlt(), &a.settings.OptionAsAlt)
			widgets.Muted(locales.OptionAsAltNote()).Style(s.FontSize(12), s.PaddingStart(18))
		})
	}
	cols := []ui.TableColumn{
		{Title: locales.ShortcutColAction(), ID: "action"},
		{Title: locales.ShortcutColKey(), ID: "key", Width: 130},
		{Title: locales.ShortcutColDefault(), ID: "default", Width: 130},
	}
	chosen := a.bind(func() shortcutID { return cmp.Or(a.shortcutsUI.row, shortcutActions[0].id) }, func(id shortcutID) { a.shortcutsUI.row = id })
	custom := func(id shortcutID) bool { return *actionOf(id).field(&a.settings.Shortcuts) != "" }
	ids := make([]shortcutID, len(shortcutActions))
	for i := range shortcutActions {
		ids[i] = shortcutActions[i].id
	}
	ui.Table(ids, func(id shortcutID) shortcutID { return id }, cols, func(id shortcutID, col int) {
		act := actionOf(id)
		switch col {
		case 0:
			ui.Text(act.title()).Style(s.SingleLine(true))
		case 1:
			ui.Text(a.live(func() string { return a.shortcutLabel(id) })).Style(s.SingleLine(true), s.FontWeight(a.live(func() s.Weight {
				if custom(id) { // the user's
					return s.Bold
				}
				return s.Regular
			})))
		case 2:
			ui.Text(act.defaultKey(goos).label(goos, act.digits)).Style(s.SingleLine(true), s.TextColor(func() s.Color {
				if chosen.Get() == id {
					return s.Color{} // the chosen row's
				}
				return s.Palette.TextMuted
			}))
		}
	}).RowHeight(0).Select(chosen).RowLabel(func(id shortcutID) string { return actionOf(id).title() }).
		OnActivate(a.onWith(a.startCapture)).Style(s.Height(328))
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Button(locales.ShortcutChange()).OnClick(a.on(func() { a.startCapture(chosen.Peek()) }))
		ui.Button(locales.ShortcutReset()).Disabled(a.live(func() bool { return !custom(chosen.Get()) })).OnClick(a.on(func() {
			act := actionOf(chosen.Peek())
			a.changeSettings(func() { rebind(&a.settings.Shortcuts, goos, act.id, act.defaultKey(goos)) })
		}))
		ui.Box().Style(s.Grow(1))
		ui.Button(locales.ShortcutResetAll()).Disabled(a.live(func() bool { return a.settings.Shortcuts == config.Shortcuts{} })).OnClick(a.on(func() {
			a.changeSettings(func() { a.settings.Shortcuts = config.Shortcuts{} })
		}))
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
	ui.Dialog(a.bound(&p.capturing), func(panel ui.Element) {
		dialogWidth(panel)
		cp := &p.capture
		act := actionOf(cp.id)
		// A press beside the box, or on OK while the key is refused, leaves the
		// box waiting for a key.
		ui.Column().Style(s.Width(420), s.Gap(10)).KeepFocus().Children(func() {
			ui.Text(locales.ShortcutCaptureTitle(act.title())).Style(s.FontSize(15), s.FontWeight(s.Bold))
			prompt := locales.ShortcutCapturePrompt()
			if act.digits {
				prompt = locales.ShortcutCaptureDigits()
			}
			widgets.Muted(prompt)
			ui.Box().Style(s.Height(44), s.Align(s.Center), s.Justify(s.Center), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface),
				s.Focused(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))).
				Focusable().AutoFocus().Label(locales.ShortcutCaptureTitle(act.title())).
				OnKey(func(ev ui.KeyEvent) bool {
					// Escape alone closes the dialog; the modifiers alone
					// wait for a key.
					if ev.Key == ui.KeyUnknown || ev.Key == ui.KeyEscape && ev.Mods == 0 {
						return false
					}
					k := keyCombo{ev.Mods, ev.Key}
					if act.digits && isDigit(k.Key) {
						k.Key = ui.Key1
					}
					cp.key, cp.taken = k, true
					a.changed()
					return true
				}).Children(func() {
				ui.Text(a.live(func() string {
					if cp.taken {
						return cp.key.label(goos, act.digits)
					}
					return locales.ShortcutCaptureWaiting()
				})).Style(s.FontSize(16), s.TextColor(a.live(func() s.Color {
					if cp.taken {
						return s.Palette.Text
					}
					return s.Palette.TextMuted
				})))
			})
			problem := func() shortcutProblem {
				if cp.taken {
					return checkShortcut(goos, cp.id, cp.key)
				}
				return keyOK
			}
			ui.DynamicOn(a.live(func() keyCapture { return *cp }), func(keyCapture) {
				if p := problem(); p != keyOK {
					ui.Text(p.message(goos)).Style(s.TextColor(colors.problemText))
					return
				}
				if !cp.taken {
					return
				}
				for _, id := range shortcutConflicts(&a.settings.Shortcuts, goos, cp.id, cp.key) {
					ui.Text(locales.ShortcutConflict(actionOf(id).title())).Style(s.TextColor(colors.warningText))
				}
				if terminalKeyClash(cp.key, act.digits) {
					ui.Text(locales.ShortcutTerminalKey()).Style(s.TextColor(colors.warningText))
				}
				if altShellKey(goos, cp.id, cp.key) {
					ui.Text(locales.ShortcutShellAltWarn()).Style(s.TextColor(colors.warningText))
				}
			})
			ui.Row().Style(s.Gap(8), s.Padding(6, 0, 0, 0)).Children(func() {
				ui.Button(locales.ShortcutUseDefault()).OnClick(a.on(func() { cp.key, cp.taken = act.defaultKey(goos), true }))
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.Cancel()).OnClick(a.on(func() { p.capturing = false }))
				ui.PrimaryButton(locales.Ok()).Disabled(a.live(func() bool { return !cp.taken || problem() != keyOK })).OnClick(a.on(func() {
					id, k := cp.id, cp.key
					a.changeSettings(func() { rebind(&a.settings.Shortcuts, goos, id, k) })
					p.capturing = false
				}))
			})
		})
	})
}
