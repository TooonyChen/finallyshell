package app

// The connection editor's "Key" select, for a host that logs in with a
// private key: the keys of the key manager by name and, last, "Key
// file", which shows the key file's row and its passphrase as before.

import (
	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// keyChoice is what the editor's Key select holds: a key of the key
// manager, a key file, or the host's key that this device does not have.
type keyChoice struct {
	id      string // the key chosen, by its ID here; "" for none
	missing bool   // the host's key, which this device does not have
	// fingerprint is the key's, of the one chosen or the one missing.
	fingerprint string
	// refID is the key's ID as the host saved it, which may be another
	// device's: saving keeps it while the choice is the host's own key.
	refID string
}

// file says the choice is the key file.
func (k keyChoice) file() bool { return k.id == "" && !k.missing }

// The select's values that are not keys.
const (
	keyValueFile    = "\x00file"
	keyValueMissing = "\x00missing"
)

// keyChoiceOf is the choice of h, a saved host that logs in with a key.
func (a *App) keyChoiceOf(h *config.Host) keyChoice {
	if !h.UsesManagedKey() {
		return keyChoice{}
	}
	ch := keyChoice{refID: h.KeyID, fingerprint: h.KeyFingerprint}
	if k := a.keys.Resolve(h); k != nil {
		ch.id, ch.fingerprint = k.ID, k.Fingerprint
	} else {
		ch.missing = true
	}
	return ch
}

// defaultKeyChoice is the choice of a host that did not log in with a
// key: the first key by name, the key file when there is none.
func (a *App) defaultKeyChoice() keyChoice {
	if keys := a.keys.Sorted(); len(keys) > 0 {
		return keyChoice{id: keys[0].ID, fingerprint: keys[0].Fingerprint}
	}
	return keyChoice{}
}

// refreshKeyChoice follows the key manager while the editor is open: a
// key chosen that was deleted is missing, and one missing that was
// imported, as one with its fingerprint, is chosen again.
func (a *App) refreshKeyChoice(ed *connEditor) {
	ch := &ed.key
	switch {
	case ch.id != "" && a.keys.Key(ch.id) == nil:
		ch.id, ch.missing = "", true
	case ch.missing:
		if k := a.keys.ByFingerprint(ch.fingerprint); k != nil {
			ch.id, ch.missing = k.ID, false
		} else if k := a.keys.Key(ch.refID); k != nil {
			ch.id, ch.missing, ch.fingerprint = k.ID, false, k.Fingerprint
		}
	}
}

// saveKeyChoice saves the editor's key into h, which it saves: the key's
// ID and fingerprint, none for a key file or another way to log in. The
// host's own key, chosen as it was, keeps the reference it had, which
// may be another device's ID; so does a key this computer does not have.
func (a *App) saveKeyChoice(h *config.Host, ed *connEditor) {
	if h.Auth != config.AuthKey || ed.key.file() {
		h.KeyID, h.KeyFingerprint = "", ""
		return
	}
	k := a.keys.Key(ed.key.id)
	if k == nil || h.UsesManagedKey() && a.keys.Resolve(h) == k {
		return
	}
	h.KeyID, h.KeyFingerprint = k.ID, k.Fingerprint
}

// keySelectField is the Key row: the select, and what it means. A key
// this computer does not have is a warning, not an error that keeps OK
// from saving: on a device the host was synced to, the rest of the host
// can still be edited, and saving keeps its reference (saveKeyChoice).
func (a *App) keySelectField(ed *connEditor) {
	a.refreshKeyChoice(ed)
	f := ui.Field(locales.FieldKey(), func() { a.keySelect(ed) })
	switch {
	case ed.key.missing:
		f.Error(locales.ErrKeyNotHereEditor(shortFingerprint(ed.key.fingerprint)))
	case !ed.key.file():
		f.Description(locales.KeyPassphraseSaved())
	}
}

// keySelect is the select of the keys by name, then "Key file".
func (a *App) keySelect(ed *connEditor) {
	keys := a.keyChoices()
	cur := ed.key.id
	switch {
	case ed.key.missing:
		cur = keyValueMissing
	case cur == "":
		cur = keyValueFile
	}
	// TODO(mygo 1.0): ui.SelectBase takes a signal in 1.0, not a pointer: keep cur in a *ui.Signal and pass it
	sel := ui.SelectBase(&cur)
	border := s.Palette.Border
	if ed.key.missing {
		border = s.Palette.Danger
	}
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
	trig := sel.Trigger.Label(locales.FieldKey()).Width(300).Padding(space(1.5), space(2.5)).Gap(space(1.5)).
		Radius(theme.Radius).Background(s.Palette.Surface).Border(1, border).AlignItems(s.Center)
	chosen := a.keys.Key(ed.key.id)
	trig.Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case ed.key.missing:
			ui.Icon(icons.Get("triangle-alert")).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
			ui.Text(locales.KeyNotFound()).Style(s.TextColor(s.Palette.Danger), s.SingleLine(true), s.MinWidth(0))
		case chosen != nil:
			ui.Text(chosen.Name).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			ui.Text(chosen.Type).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
		default:
			ui.Text(locales.KeyFileChoice()).Style(s.SingleLine(true), s.MinWidth(0))
		}
		ui.Spacer()
		ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
	sel.Popup(func(panel ui.Element) {
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(space(1), 0, 0, 0).Padding(space(1)).Radius(theme.Radius+2).Background(s.Palette.Background).
			Border(1, s.Palette.Border).Shadow(0, 6, 20, 0, s.RGBA(0, 0, 0, 0.18)).Width(300)
		item := func(value string, fill func(fg, muted s.Color)) {
			// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			it := sel.Item(value).Padding(space(1.5), space(2.5)).Radius(theme.Radius).Gap(8).AlignItems(s.Center)
			fg, muted := s.Palette.Text, s.Palette.TextMuted
			switch {
			case it.Highlighted():
				it.Background(s.Palette.Accent)
				fg, muted = s.Palette.AccentText, s.Palette.AccentText.Alpha(0.8)
			case value == cur:
				it.Background(s.Palette.Surface)
			}
			it.Children(func() { fill(fg, muted) })
		}
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, k := range keys {
			item(k.ID, func(fg, muted s.Color) {
				ui.Text(k.Name).Style(s.TextColor(fg), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				ui.Spacer()
				ui.Text(k.Type+" "+keyBits(k)).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true), s.NoShrink(true))
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(keys) > 0 {
			ui.Divider().Style(s.Margin(space(1), space(2)))
		}
		item(keyValueFile, func(fg, _ s.Color) {
			ui.Text(locales.KeyFileChoice()).Style(s.TextColor(fg), s.SingleLine(true))
		})
	})
	if !trig.Changed() {
		return
	}
	switch k := a.keys.Key(cur); {
	case cur == keyValueFile:
		ed.key.id, ed.key.missing = "", false
	case k != nil:
		ed.key.id, ed.key.missing, ed.key.fingerprint = k.ID, false, k.Fingerprint
	}
}
