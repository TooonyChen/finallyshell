package app

import (
	"errors"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WindowKeys is the key manager: the private keys imported into the
// system's credential store, which connections choose by name. It is
// modal to the connection manager, as the import window is.
const WindowKeys WindowKind = "keys"

var keysSpec = WindowSpec{
	Kind:  WindowKeys,
	Title: locales.KeyManagerTitle,
	Width: 680, Height: 470,
	MinWidth: 560, MinHeight: 400,
	Parent: WindowManager,
	Modal:  true,
}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// keyManagerState is the key manager window's.
type keyManagerState struct {
	list ui.ListState
	row  int    // the row chosen in the list, -1 for none
	sel  string // the ID of the key chosen
	// question asks before deleting the key chosen.
	question *keyQuestion
	// busy is set while a delete waits for the credential store.
	busy bool
	// err says why the last delete failed, in the language shown.
	err func() string
	// dlg is the Import or Edit dialog's state, while it is open
	// (keyimport.go).
	dlg *keyDialog
}

// keyQuestion asks before deleting key, naming the hosts that use it.
type keyQuestion struct {
	key   *config.SSHKey
	users []*config.Host
}

// openKeyManager opens the key manager over the connection manager, or
// brings it to the front.
func (a *App) openKeyManager() {
	if a.windowOpen(WindowKeys) {
		a.plat.FocusWindow(WindowKeys)
		return
	}
	k := &a.keyUI
	k.row, k.question, k.err, k.busy = -1, nil, nil, false
	if a.keys.Key(k.sel) == nil {
		k.sel = ""
	}
	a.checkSecrets() // to say, before Import…, that there is no store
	a.openWindow(keysSpec, a.keyManagerView)
}

func keyColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.KeyColName(), MinWidth: 140},
		{ID: "type", Title: locales.KeyColType(), Width: 110},
		{ID: "bits", Title: locales.KeyColBits(), Width: 80, Align: s.End},
	}
}

// keyBits is a key's length as the list shows it.
func keyBits(k *config.SSHKey) string {
	if k.Bits == 0 {
		return "–"
	}
	return strconv.Itoa(k.Bits)
}

// keyManagerView is the key manager's window: the list of keys with
// Import…, Edit and Delete beside it, the chosen key's details under it,
// and where the keys are kept, with Close, at the bottom.
func (a *App) keyManagerView() {
	k := &a.keyUI
	keys := a.keys.Sorted()
	k.row = -1
	for i, key := range keys {
		if key.ID == k.sel {
			k.row = i
		}
	}
	var chosen *config.SSHKey
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(12), s.Padding(14, 16, 10, 16), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
				k.list.Selected = &k.row
				k.list.Label = func(i int) string { return keys[i].Name }
				// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
				table := ui.Table(&k.list, keyColumns(), len(keys), func(row, col int) {
					key := keys[row]
					switch col {
					case 0:
						ui.Text(key.Name).Style(s.SingleLine(true), s.MinWidth(0))
					case 1:
						ui.Text(key.Type).Style(s.SingleLine(true))
					case 2:
						ui.Spacer()
						ui.Text(keyBits(key)).Style(s.SingleLine(true))
					}
				}).Style(s.Grow(1), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(4))
				table.Children(func() {
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if len(keys) == 0 {
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
							widgets.Muted(locales.KeysEmpty()).Style(s.TextAlign(s.Center), s.Padding(12))
						})
					}
				})
				if k.row >= 0 && k.row < len(keys) {
					k.sel, chosen = keys[k.row].ID, keys[k.row]
				}
				// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
				if table.Submitted() && chosen != nil {
					a.openKeyDialog(chosen)
				}
				a.keyDetail(chosen)
			})
			ui.Column().Style(s.Gap(8), s.Width(110), s.NoShrink(true), s.AlignSelf(s.Start)).Children(func() {
				noStore := a.secretsUnavailable()
				ui.Button(locales.KeyImportButton()).Disabled(noStore || k.busy).OnClick(func() {
					a.openKeyDialog(nil)
				})
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Button(locales.Edit()).Disabled(chosen == nil || k.busy).Clicked() && chosen != nil {
					a.openKeyDialog(chosen)
				}
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Button(locales.Delete()).Disabled(chosen == nil || k.busy).Clicked() && chosen != nil {
					k.question = &keyQuestion{key: chosen, users: a.keyUsers(chosen)}
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if k.busy {
					ui.Spinner().Style(s.AlignSelf(s.Center))
				}
			})
		})
		ui.Row().Style(s.Gap(12), s.Padding(10, 16), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case k.err != nil:
				ui.Text(k.err()).Style(s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0))
			case a.secretsUnavailable():
				ui.Text(locales.KeysNoStore(storeName())).Style(s.TextColor(s.Palette.Danger), s.FontSize(12), s.Grow(1), s.MinWidth(0))
			default:
				widgets.Muted(locales.KeysStoredNote(storeName())).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0))
			}
			ui.Button(locales.Close()).OnClick(func() {
				a.closeWindow(WindowKeys)
			})
		})
	})
	a.keyQuestionView()
}

// keyDetail is the line under the list for the key chosen: its
// fingerprint, whether it has a passphrase, how many hosts use it.
func (a *App) keyDetail(key *config.SSHKey) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinHeight(20)).Children(func() {
		if key == nil {
			return
		}
		muted := s.Palette.TextMuted
		ui.Text(shortFingerprint(key.Fingerprint)).Style(s.Font(monoFamily), s.FontSize(12), s.TextColor(muted), s.SingleLine(true)).
			Tooltip(key.Fingerprint)
		dot := func() { ui.Text("·").Style(s.TextColor(muted)) }
		dot()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if key.Encrypted {
			ui.Icon(icons.Get("lock")).Style(s.FontSize(12), s.TextColor(muted))
			ui.Text(locales.KeyHasPassphrase()).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true))
		} else {
			ui.Text(locales.KeyNoPassphrase()).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true))
		}
		dot()
		ui.Text(locales.KeyUsedBy(len(a.keyUsers(key)))).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true), s.MinWidth(0))
	})
}

// monoFamily is the font of fingerprints and host names in lists.
const monoFamily = config.DefaultTermFontFamily

// keyQuestionView asks before deleting a key, naming the hosts that use
// it, which cannot log in without it.
func (a *App) keyQuestionView() {
	k := &a.keyUI
	q := k.question
	if q == nil {
		return
	}
	open := true
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&open, func() {
		ui.Column().Style(s.Width(420), s.Gap(12)).Children(func() {
			ui.Text(locales.DeleteKeyTitle(q.key.Name)).Style(s.FontSize(15), s.FontWeight(s.Bold))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(q.users) > 0 {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(locales.DeleteKeyInUse(len(q.users)))
					var names []string
					for _, h := range q.users {
						names = append(names, h.Title())
					}
					ui.Text(strings.Join(names, locales.ListSeparator())).Style(s.Font(monoFamily), s.FontSize(12))
				})
			}
			widgets.Muted(locales.DeleteKeyBody(storeName()))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(locales.Cancel()).OnClick(func() {
					open = false
				})
				ui.PrimaryButton(locales.Delete()).OnClick(func() {
					open = false
					a.deleteKey(q.key)
				})
			})
		})
	})
	if !open && k.question == q {
		k.question = nil
	}
}

// deleteKey deletes key from the credential store, then from keys.json.
// The hosts that use it keep their reference, and show that this device
// does not have the key, until one with its fingerprint is imported.
func (a *App) deleteKey(key *config.SSHKey) {
	k := &a.keyUI
	k.busy, k.err = true, nil
	a.deleteKeySecret(key.ID, func(err error) {
		k.busy = false
		// Without a store there is nothing to delete there.
		if err != nil && !errors.Is(err, errors.ErrUnsupported) {
			k.err = func() string { return locales.ErrDeleteKey(err.Error()) }
			return
		}
		before := a.keys.Clone()
		a.keys.Remove(key.ID)
		if err := a.saveKeyRing(); err != nil {
			a.keys = before
			k.err = func() string { return locales.ErrSaveFailed(err.Error()) }
			return
		}
		if k.sel == key.ID {
			k.sel = ""
		}
		a.redraw() // the editor's select shows the key missing
	})
}

// keyChoices are the keys a select offers, by name.
func (a *App) keyChoices() []*config.SSHKey { return a.keys.Sorted() }

// uniqueKeyName is base, or base with a number after it, that no key
// but the one with the ID except has.
func (a *App) uniqueKeyName(base, except string) string {
	taken := func(name string) bool {
		k := a.keys.ByName(name)
		return k != nil && k.ID != except
	}
	name := base
	for n := 2; taken(name); n++ {
		name = base + "-" + strconv.Itoa(n)
	}
	return name
}
