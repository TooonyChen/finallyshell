package app

import (
	"finallyshell/internal/config"
	"finallyshell/internal/termenc"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// choice is an option on the Terminal page or in the connection editor.
type choice[K ~string] struct {
	value K
	label func() string
}

var backspaceChoices = []choice[config.BackspaceKey]{
	{config.BackspaceDEL, locales.KeySeqDEL},
	{config.BackspaceCtrlH, locales.KeySeqCtrlH},
}

var encodingChoices = func() []choice[config.Encoding] {
	cs := make([]choice[config.Encoding], len(config.Encodings))
	for i, e := range config.Encodings {
		cs[i] = choice[config.Encoding]{e, func() string { return termenc.Label(e) }}
	}
	return cs
}()

var deleteChoices = []choice[config.DeleteKey]{
	{config.DeleteVT220, locales.KeySeqVT220},
	{config.DeleteDEL, locales.KeySeqDEL},
	{config.DeleteCtrlH, locales.KeySeqCtrlH},
}

var cursorStyleChoices = []choice[config.CursorStyle]{
	{config.CursorBlock, locales.CursorStyleBlock},
	{config.CursorBar, locales.CursorStyleBar},
	{config.CursorUnderline, locales.CursorStyleUnderline},
}

// choiceSelect is a select of choices showing what get says, named name
// for screen readers; set takes the user's choice. With def, the first
// choice is "Default: <def>", which stands for the zero value: a host's
// choice to follow the settings. A value not among the choices, as a newer
// version may have written, shows the first.
func (a *App) choiceSelect[K ~string](name string, get func() K, set func(K), choices []choice[K], def func() K) ui.Element {
	values := make([]K, 0, len(choices)+1)
	if def != nil {
		values = append(values, "")
	}
	for _, ch := range choices {
		values = append(values, ch.value)
	}
	label := func(v K) string {
		if v == "" && def != nil {
			for _, ch := range choices {
				if ch.value == def() {
					return locales.KeySeqDefault(ch.label())
				}
			}
		}
		for _, ch := range choices {
			if ch.value == v {
				return ch.label()
			}
		}
		return ""
	}
	return a.pick(values, label, get, set).Style(s.Width(240)).Label(name)
}

// terminalDefaultsPage is the Terminal page of the options: the encoding
// and key sequences for hosts that use the defaults, the cursor shape,
// the coding agents' icons on session tabs, and the local shell.
func (a *App) terminalDefaultsPage() {
	ui.Form(func() {
		ui.Field(locales.FieldEncoding(), func() {
			a.choiceSelect(locales.FieldEncoding(), func() config.Encoding { return a.settings.TermEncodingName() }, func(e config.Encoding) {
				// The default is written as nothing.
				a.changeSettings(func() { a.settings.TermEncoding = orZero(e, config.EncodingUTF8) })
			}, encodingChoices, nil)
		}).Description(locales.EncodingHint())
		ui.Field(locales.FieldBackspace(), func() {
			a.choiceSelect(locales.FieldBackspace(), func() config.BackspaceKey { return a.settings.TermBackspaceKey() }, func(bs config.BackspaceKey) {
				a.changeSettings(func() { a.settings.TermBackspace = orZero(bs, config.BackspaceDEL) })
			}, backspaceChoices, nil)
		})
		ui.Field(locales.FieldDelete(), func() {
			a.choiceSelect(locales.FieldDelete(), func() config.DeleteKey { return a.settings.TermDeleteKey() }, func(del config.DeleteKey) {
				a.changeSettings(func() { a.settings.TermDelete = orZero(del, config.DeleteVT220) })
			}, deleteChoices, nil)
		})
		ui.Field(locales.FieldCursorStyle(), func() {
			a.choiceSelect(locales.FieldCursorStyle(), func() config.CursorStyle { return a.settings.TermCursorStyle.Normal() }, func(style config.CursorStyle) {
				a.changeSettings(func() { a.settings.TermCursorStyle = orZero(style, config.CursorBlock) })
			}, cursorStyleChoices, nil)
		}).Description(locales.CursorStyleHint())
	})
	defaults := func() bool {
		return a.settings.TermEncodingName() == config.EncodingUTF8 &&
			a.settings.TermBackspaceKey() == config.BackspaceDEL && a.settings.TermDeleteKey() == config.DeleteVT220 &&
			a.settings.TermCursorStyle == ""
	}
	a.lookFooter(locales.KeySequencesNote(), func() {
		a.settings.TermEncoding, a.settings.TermBackspace, a.settings.TermDelete = "", "", ""
		a.settings.TermCursorStyle = ""
	}, defaults)
	a.agentIconsOption()
	a.localShellOption()
}

// eraseChar is the character Backspace sends with bs, which the server's
// pseudo-terminal is told is its erase character.
func eraseChar(bs config.BackspaceKey) byte {
	if bs == config.BackspaceCtrlH {
		return 0x08
	}
	return 0x7f
}

// keySequences is the terminal's Options.OnKey for a host whose
// Backspace sends bs and Delete del, as Settings.HostBackspace and
// HostDelete give them: nil for ^? and ESC [ 3 ~, which the terminal
// sends itself. With ^H, Backspace sends it, and Alt+Backspace Esc and
// ^H, as xterm does with backarrowKey off. Delete with ^? or ^H sends
// that byte; with a modifier it is left to the terminal, which sends
// ESC [ 3 ; <mods> ~ that programs read as a modified Delete. term is
// the terminal the key goes to: the handler asks it as it runs, on the
// UI thread.
func keySequences(bs config.BackspaceKey, del config.DeleteKey, term func() *terminal.Terminal) func(ui.Modifiers, ui.Key) bool {
	if bs != config.BackspaceCtrlH && del == config.DeleteVT220 {
		return nil
	}
	return func(mods ui.Modifiers, key ui.Key) bool {
		t := term()
		if t == nil {
			return false
		}
		switch {
		case key == ui.KeyBackspace && bs == config.BackspaceCtrlH:
			switch mods {
			case 0:
				t.Send([]byte{0x08})
			case ui.Alt:
				t.Send([]byte{0x1b, 0x08})
			default:
				return false
			}
			return true
		case key == ui.KeyDelete && del != config.DeleteVT220 && mods == 0:
			b := byte(0x7f)
			if del == config.DeleteCtrlH {
				b = 0x08
			}
			t.Send([]byte{b})
			return true
		}
		return false
	}
}
