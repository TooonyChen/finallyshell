package app

// The form that adds a saved proxy or changes one (proxies.json): the
// window of the saved proxies (proxymanager.go) shows it, and so does the
// connection editor's Proxy page, for "Save as a saved proxy…". A saved
// proxy's password is kept in the system's credential store, under
// savedProxyStoreKey (proxy.go), as a key of the key manager's is.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/config"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The form's fields that can be wrong.
const (
	proxyFieldName = "name"
	proxyFieldHost = "host"
	proxyFieldPort = "port"
)

// proxyForm is the Add proxy form's fields, as typed.
type proxyForm struct {
	// editing is the ID of the saved proxy changed; "" to add one.
	editing string
	kind    config.ProxyKind
	name    string
	addr    string
	port    string
	user    string
	// password is the proxy's password: the stored one, read as the form
	// opens for a saved proxy, until the user types another.
	password string
	// reading is set while the stored password is read.
	reading bool
	// keep is the saved proxy edited, whose keys this build does not know
	// are kept.
	keep config.SavedProxy

	// open is set while the form shows.
	open bool
	// checked is set once Save was pressed: from then on the errors show.
	checked bool
	// saveErr says why saving failed, in the language shown.
	saveErr func() string
	// onSaved is what the window that opened the form does with the saved
	// proxy, once it is saved.
	onSaved func(*config.SavedProxy)
}

// openProxyForm opens the form for edit, a saved proxy changed, or for a
// new one made of pre, whose password is typed as password ("" for none).
// onSaved is called once the proxy is saved. It returns the form, which
// the window that asked shows until it closes.
func (a *App) openProxyForm(edit *config.SavedProxy, pre config.SavedProxy, password string, onSaved func(*config.SavedProxy)) *proxyForm {
	f := &proxyForm{kind: config.ProxySOCKS5, password: password, onSaved: onSaved, open: true}
	if edit != nil {
		f.editing, f.keep, pre = edit.ID, *edit, *edit
	}
	if pre.Kind == config.ProxyHTTP {
		f.kind = config.ProxyHTTP
	}
	f.name, f.addr, f.user = pre.Name, pre.Addr, pre.User
	if port := pre.PortOrDefault(); port != 0 {
		f.port = strconv.Itoa(port)
	}
	if f.editing != "" && f.password == "" {
		a.readStoredPassword(f)
	}
	a.checkSecrets()
	return f
}

// readStoredPassword fills the form's password with the one the store
// keeps for the saved proxy, once it is read.
func (a *App) readStoredPassword(f *proxyForm) {
	if v, ok := a.proxySecrets()[savedProxySecretKey(f.editing)]; ok {
		f.password = v
		return
	}
	id := f.editing
	f.reading = true
	a.secret(savedProxyStoreKey(id), func(v string, ok bool) {
		f.reading = false
		if !ok || f.password != "" {
			return
		}
		a.proxySecrets()[savedProxySecretKey(id)] = v
		f.password = v
	})
}

// proxyFormProblems are what is wrong with the form's fields, in the
// language shown.
func (a *App) proxyFormProblems(f *proxyForm) map[string]string {
	errs := map[string]string{}
	name := strings.TrimSpace(f.name)
	switch sp := a.proxies.ByName(name); {
	case name == "":
		if f.checked {
			errs[proxyFieldName] = locales.ErrProxyNameRequired()
		}
	case sp != nil && sp.ID != f.editing:
		errs[proxyFieldName] = locales.ErrProxyNameTaken(name)
	}
	if strings.TrimSpace(f.addr) == "" {
		errs[proxyFieldHost] = locales.ErrHostRequired()
	}
	if _, ok := validPort(f.port); !ok {
		errs[proxyFieldPort] = locales.ErrPortInvalid()
	}
	return errs
}

// savedProxy is the saved proxy the form says, with the keys the one
// edited had that this build does not know.
func (f *proxyForm) savedProxy() config.SavedProxy {
	sp := f.keep
	sp.ID = f.editing
	sp.Kind = f.kind
	sp.Name = strings.TrimSpace(f.name)
	sp.Addr = strings.TrimSpace(f.addr)
	sp.Port, _ = validPort(f.port)
	sp.User = strings.TrimSpace(f.user)
	if sp.CreatedAt.IsZero() {
		sp.CreatedAt = time.Now()
	}
	return sp
}

// saveProxyForm saves the form's proxy into proxies.json and its password
// into the store, then goes on with what opened the form. A failure keeps
// the form open, with the error.
func (a *App) saveProxyForm(f *proxyForm) {
	f.checked, f.saveErr = true, nil
	if len(a.proxyFormProblems(f)) > 0 {
		return
	}
	sp := f.savedProxy()
	if sp.ID == "" {
		sp.ID = config.NewProxyID()
	}
	// The proxy as it was, to put back when the file cannot be saved.
	before := a.proxies.Clone()
	at := -1
	for i, p := range a.proxies.Proxies {
		if p.ID == sp.ID {
			at = i
		}
	}
	if at >= 0 {
		a.proxies.Proxies[at] = &sp
	} else {
		a.proxies.Proxies = append(a.proxies.Proxies, &sp)
	}
	if err := a.saveProxyStore(); err != nil {
		a.proxies = before
		f.saveErr = func() string { return locales.ErrSaveFailed(err.Error()) }
		return
	}
	key, mem := savedProxyStoreKey(sp.ID), savedProxySecretKey(sp.ID)
	delete(a.secrets.untried, mem)
	if f.password != "" {
		a.proxySecrets()[mem] = f.password
		a.setSecret(key, f.password)
	} else {
		delete(a.proxySecrets(), mem)
		a.deleteSecret(key)
	}
	saved := a.proxies.Proxy(sp.ID)
	f.open = false
	if f.onSaved != nil {
		f.onSaved(saved)
	}
	a.redraw()
}

// proxyFormView is the form: its name, type, host, port, user and
// password, and Save and Cancel. Enter is Save; Escape closes it, as a
// click outside does. The form closes itself: open is false once it does.
func (a *App) proxyFormView(get func() *proxyForm, clear func()) {
	a.dialog(func() *proxyForm {
		f := get()
		if f != nil && f.open {
			return f
		}
		return nil
	}, func(f *proxyForm) {
		f.open = false
		clear()
	}, func(f *proxyForm, _ ui.Element) {
		save := a.on(func() {
			a.saveProxyForm(f)
			if !f.open {
				clear()
			}
		})
		input := func(p *string) *ui.TextInputElement { return ui.TextInput(a.bound(p)).OnSubmit(save) }
		err := func(field string) func() string {
			return a.live(func() string { return a.proxyFormProblems(f)[field] })
		}
		title := locales.AddProxyTitle()
		if f.editing != "" {
			title = locales.EditProxyTitle()
		}
		ui.Column().Style(s.Width(460), s.Gap(10)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Form(func() {
				ui.Field(locales.FieldProxyName(), func() {
					input(&f.name).AutoFocus()
				}).Error(err(proxyFieldName)).Description(locales.ProxyNameHint())
				ui.Field(locales.FieldProxyType(), func() {
					kinds := []config.ProxyKind{config.ProxySOCKS5, config.ProxyHTTP}
					labels := []string{"SOCKS5", "HTTP"}
					selected := a.bind(func() string { return labels[max(slices.Index(kinds, f.kind), 0)] }, func(label string) {
						if i := slices.Index(labels, label); i >= 0 {
							f.kind = kinds[i]
						}
					})
					ui.Select(selected, a.live(func() []string { return labels })).Style(s.Width(200))
				}).Description(a.live(func() string { return proxyKindHint(f.kind) }))
				ui.Field(locales.FieldHost(), func() {
					input(&f.addr).Placeholder(locales.FieldHostPlaceholder())
				}).Error(err(proxyFieldHost))
				ui.Field(locales.FieldPort(), func() {
					input(&f.port).Style(s.Width(90))
				}).Error(err(proxyFieldPort))
				ui.Field(locales.FieldUser(), func() {
					input(&f.user).Placeholder(locales.ProxyUserPlaceholder())
				})
				ui.Show(a.live(func() bool { return strings.TrimSpace(f.user) != "" }), func() {
					ui.Field(locales.FieldPassword(), func() {
						input(&f.password).Password(true)
					}).Description(a.proxyPasswordNote())
				})
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Show(a.live(func() bool { return f.saveErr != nil }), func() {
					ui.Text(a.live(func() string {
						if f.saveErr == nil {
							return ""
						}
						return f.saveErr()
					})).Style(s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0))
				})
				ui.Button(locales.Cancel()).OnClick(a.on(func() {
					f.open = false
					clear()
				}))
				ui.PrimaryButton(locales.Save()).OnClick(save)
			})
		})
	})
}

// proxyPasswordNote says where a saved proxy's password goes.
func (a *App) proxyPasswordNote() string {
	if a.secretsUnavailable() {
		return locales.ProxiesNoStore(storeName())
	}
	return locales.ProxyPasswordHint()
}

// proxyNote says where saved proxies are kept, and their passwords.
func (a *App) proxyNote() string {
	if a.secretsUnavailable() {
		return locales.ProxiesNoStore(storeName())
	}
	return locales.ProxyStoredNote(storeName())
}
