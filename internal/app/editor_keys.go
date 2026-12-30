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
	a.follow(func() {
		was := ed.key
		if a.refreshKeyChoice(ed); ed.key != was {
			a.changed()
		}
	})
	ui.Field(locales.FieldKey(), func() { a.keySelect(ed) }).Error(a.live(func() string {
		if ed.key.missing {
			return locales.ErrKeyNotHereEditor(shortFingerprint(ed.key.fingerprint))
		}
		return ""
	})).Description(a.live(func() string {
		if ed.key.missing || ed.key.file() {
			return ""
		}
		return locales.KeyPassphraseSaved()
	}))
}

// keySelect is the select of the keys by name, then "Key file".
func (a *App) keySelect(ed *connEditor) {
	missing := a.live(func() bool { return ed.key.missing })
	sel := ui.SelectBase(a.bind(func() string {
		switch {
		case ed.key.missing:
			return keyValueMissing
		case ed.key.id == "":
			return keyValueFile
		}
		return ed.key.id
	}, func(value string) {
		if value == keyValueFile {
			ed.key.id, ed.key.missing = "", false
		} else if k := a.keys.Key(value); k != nil {
			ed.key.id, ed.key.missing, ed.key.fingerprint = k.ID, false, k.Fingerprint
		}
	}))
	radius := lightTheme.Radius
	sel.Trigger.Label(locales.FieldKey()).Style(s.Width(300), s.Padding(space(1.5), space(2.5)), s.Gap(space(1.5)),
		s.Radius(radius), s.Background(s.Palette.Surface), s.BorderWidth(1), s.Align(s.Center), s.BorderColor(func() s.Color {
			if missing() {
				return s.Palette.Danger
			}
			return s.Palette.Border
		})).Children(func() {
		type shown struct {
			missing    bool
			name, kind string
		}
		ui.DynamicOn(a.live(func() shown {
			at := shown{missing: ed.key.missing}
			if k := a.keys.Key(ed.key.id); k != nil {
				at.name, at.kind = k.Name, k.Type
			}
			return at
		}), func(at shown) {
			switch {
			case at.missing:
				ui.Icon(icons.Get("triangle-alert")).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
				ui.Text(locales.KeyNotFound()).Style(s.TextColor(s.Palette.Danger), s.SingleLine(true), s.MinWidth(0))
			case at.name != "":
				ui.Text(at.name).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				ui.Text(at.kind).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
			default:
				ui.Text(locales.KeyFileChoice()).Style(s.SingleLine(true), s.MinWidth(0))
			}
		})
		ui.Spacer()
		ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(s.Padding(space(1)), s.Radius(radius+2), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.18)}), s.Width(300), s.Overflow(s.Scroll))
		item := func(value, label string, fill func(muted func() s.Color)) {
			it := sel.Item(value).Label(label).Style(s.Direction(s.Horizontal), s.Padding(space(1.5), space(2.5)), s.Radius(radius), s.Gap(8), s.Align(s.Center),
				s.Checked(s.Background(s.Palette.Surface)), s.Focused(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)))
			it.Children(func() {
				fill(func() s.Color {
					if it.Focused() {
						return s.Palette.AccentText.Alpha(0.8)
					}
					return s.Palette.TextMuted
				})
			})
		}
		keys := ui.Untrack(a.keyChoices)
		for _, k := range keys {
			item(k.ID, k.Name, func(muted func() s.Color) {
				ui.Text(k.Name).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				ui.Spacer()
				ui.Text(k.Type+" "+keyBits(k)).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true), s.NoShrink(true))
			})
		}
		if len(keys) > 0 {
			ui.Divider().Style(s.Margin(space(1), space(2)))
		}
		item(keyValueFile, locales.KeyFileChoice(), func(func() s.Color) {
			ui.Text(locales.KeyFileChoice()).Style(s.SingleLine(true))
		})
	}, ui.Placement{Offset: space(1)})
}
