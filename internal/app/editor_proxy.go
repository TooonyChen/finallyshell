package app

// The connection editor's Proxy page: connect directly, through a SOCKS5
// or HTTP proxy, or through another saved host, a jump host. Connecting
// through them is in proxy.go and internal/sshx/proxy.go.

import (
	"errors"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// The Proxy page's fields that can be wrong.
const (
	fieldProxyAddr editorField = 100 + iota
	fieldProxyPort
	fieldJumpHost
	fieldSavedProxy
)

// proxyFieldOrder are the Proxy page's fields, in the order they show.
var proxyFieldOrder = []editorField{fieldSavedProxy, fieldProxyAddr, fieldProxyPort, fieldJumpHost}

// proxySaved is the Proxy page's Type choice that connects through a
// saved proxy (proxies.json). It is not a config.ProxyKind: the kind
// saved is the saved proxy's own.
const proxySaved config.ProxyKind = "saved"

// proxyFields are the Proxy page's fields, as typed. Those of a kind not
// chosen are kept while the editor is open, and not saved.
type proxyFields struct {
	kind                       config.ProxyKind
	addr, port, user, password string
	jump                       string // the jump host's ID
	// entry is the ID of the saved proxy chosen, "" for none: with it the
	// page shows the saved proxy, and the fields above are the values
	// saved with the host, for a computer without the proxy.
	entry string

	// saved is the host's proxy as the editor opened, whose JSON keys
	// this build does not know saving keeps; nil for none.
	saved *config.ProxyConfig
	// hosts are the saved hosts, which the jump host is one of, and
	// proxies the saved proxies, which the saved proxy is one of.
	hosts   *config.Store
	proxies *config.ProxyStore
	// form is the Add proxy form the page shows, while it is open.
	form *proxyForm
}

// proxyFieldsOf are the Proxy page's fields for h, nil for a new host.
func (a *App) proxyFieldsOf(h *config.Host) proxyFields {
	pf := proxyFields{hosts: a.hosts, proxies: a.proxies}
	if h == nil || h.Proxy == nil {
		return pf
	}
	p := h.Proxy
	pf.saved = p
	pf.kind, pf.addr, pf.user, pf.jump, pf.entry = p.Kind, p.Addr, p.User, p.JumpHost, p.Saved
	if port := p.PortOrDefault(); port != 0 {
		pf.port = strconv.Itoa(port)
	}
	pf.password = a.proxySecrets()[proxySecretKey(h.ID)]
	return pf
}

// setKind chooses the kind, with its usual port while the port is empty
// or the last kind's. A saved proxy chosen fills the fields with what it
// has, for the connection to keep; another kind leaves the saved proxy,
// keeping its values as typed.
func (pf *proxyFields) setKind(k config.ProxyKind) {
	if p := strings.TrimSpace(pf.port); p == "" || p == strconv.Itoa(config.DefaultProxyPort(pf.kind)) {
		pf.port = ""
		if port := config.DefaultProxyPort(k); port != 0 {
			pf.port = strconv.Itoa(port)
		}
	}
	if k != proxySaved {
		pf.entry = ""
	}
	pf.kind = k
}

// chooseEntry chooses the saved proxy with the ID, filling the fields
// with what it has; "" for none.
func (pf *proxyFields) chooseEntry(id string) {
	pf.entry = id
	sp := pf.proxies.Proxy(id)
	if sp == nil {
		return
	}
	pf.addr, pf.port, pf.user, pf.password = sp.Addr, strconv.Itoa(sp.PortOrDefault()), sp.User, ""
	pf.kind = sp.Kind
}

// typeValue is the Type the page shows: the saved proxy, or the kind.
func (pf *proxyFields) typeValue() config.ProxyKind {
	if pf.entry != "" {
		return proxySaved
	}
	return pf.kind
}

// proxyProblems adds to errs what is wrong with the Proxy page.
func (ed *connEditor) proxyProblems(errs map[editorField]string) {
	pf := &ed.proxy
	switch pf.typeValue() {
	case proxySaved:
		if pf.entry == "" {
			errs[fieldSavedProxy] = locales.ErrSavedProxyRequired()
		}
	case config.ProxySOCKS5, config.ProxyHTTP:
		if strings.TrimSpace(pf.addr) == "" {
			errs[fieldProxyAddr] = locales.ErrHostRequired()
		}
		if port, err := strconv.Atoi(strings.TrimSpace(pf.port)); err != nil || port < 1 || port > 65535 {
			errs[fieldProxyPort] = locales.ErrPortInvalid()
		}
	case config.ProxyJump:
		j := pf.hosts.Host(pf.jump)
		if j == nil || j.Deleted() || j.ID == ed.id {
			errs[fieldJumpHost] = locales.ErrJumpHostRequired()
			return
		}
		// The chain from here, as this host would be saved.
		self := &config.Host{ID: ed.id, Name: strings.TrimSpace(ed.name), Addr: strings.TrimSpace(ed.addr),
			Proxy: &config.ProxyConfig{Kind: config.ProxyJump, JumpHost: pf.jump}}
		if self.Title() == "" {
			self.Name = locales.NewConnection()
		}
		_, err := pf.hosts.JumpHosts(self)
		var loop *config.JumpLoopError
		var missing *config.JumpError
		switch {
		case errors.As(err, &loop):
			errs[fieldJumpHost] = locales.ErrJumpLoop(strings.Join(loop.Names, " → "))
		case errors.As(err, &missing):
			errs[fieldJumpHost] = locales.ErrJumpHostMissing(missing.From)
		}
	}
}

// saveProxy saves the Proxy page into h, and keeps the proxy's password
// as the host's: in proxySecrets, not in hosts.json. A proxy with a user
// and no password asks for it as the host connects. A saved proxy is
// named by its ID, with the values it has as a copy, for a computer that
// does not have it; its password is kept with the proxy.
func (a *App) saveProxy(h *config.Host, pf *proxyFields) {
	key := proxySecretKey(h.ID)
	delete(a.proxySecrets(), key)
	if pf.typeValue() == config.ProxyNone {
		h.Proxy = nil
		return
	}
	// A new value, not the saved one changed: a session connecting
	// reads its copy of the host's.
	var p config.ProxyConfig
	if pf.saved != nil {
		p = *pf.saved
	}
	p.Kind, p.Addr, p.Port, p.User, p.JumpHost, p.Saved = pf.kind, "", 0, "", "", ""
	switch pf.typeValue() {
	case proxySaved:
		p.Saved = pf.entry
		if sp := pf.proxies.Proxy(pf.entry); sp != nil {
			p.Kind, p.Addr, p.Port, p.User = sp.Kind, sp.Addr, sp.PortOrDefault(), sp.User
		} else {
			// A saved proxy this computer does not have: the values
			// saved with the host stay, and the reference with them.
			p.Addr, p.User = strings.TrimSpace(pf.addr), strings.TrimSpace(pf.user)
			p.Port, _ = strconv.Atoi(strings.TrimSpace(pf.port))
		}
	case config.ProxyJump:
		p.JumpHost = pf.jump
	default:
		p.Addr, p.User = strings.TrimSpace(pf.addr), strings.TrimSpace(pf.user)
		p.Port, _ = strconv.Atoi(strings.TrimSpace(pf.port))
		if p.User != "" && pf.password != "" {
			a.proxySecrets()[key] = pf.password
		}
	}
	h.Proxy = &p
	pf.saved = &p
}

// jumpChoice is a host the Proxy page offers as the jump host.
type jumpChoice struct {
	id, label string
}

// jumpChoices are the hosts that can be the jump host of the host with
// the ID: the others not deleted, in order, each labeled with its name
// and user@host, told apart when two read the same.
func jumpChoices(hosts *config.Store, id string) []jumpChoice {
	var out []jumpChoice
	seen := map[string]int{}
	for _, h := range hosts.Live() {
		if h.ID == id {
			continue
		}
		label := h.Target()
		if h.Name != "" {
			label = h.Name + " (" + label + ")"
		}
		if seen[label]++; seen[label] > 1 {
			label += " #" + strconv.Itoa(seen[label])
		}
		out = append(out, jumpChoice{h.ID, label})
	}
	return out
}

// savedProxyChoice is a saved proxy the Proxy page offers.
type savedProxyChoice struct {
	id, label string
}

// savedProxyChoices are the saved proxies, by name, labeled with what
// they are, and told apart when two read the same. With id set and not
// among them, the saved proxy the page had is first, marked missing.
func savedProxyChoices(proxies *config.ProxyStore, id string) []savedProxyChoice {
	var out []savedProxyChoice
	if id != "" && proxies.Proxy(id) == nil {
		out = append(out, savedProxyChoice{id, locales.SavedProxyMissingLabel()})
	}
	seen := map[string]int{}
	for _, sp := range proxies.Sorted() {
		label := sp.Target()
		if sp.Name != "" {
			label = sp.Name + " (" + label + ")"
		}
		if seen[label]++; seen[label] > 1 {
			label += " #" + strconv.Itoa(seen[label])
		}
		out = append(out, savedProxyChoice{sp.ID, label})
	}
	return out
}

// proxyKinds are the kinds the Proxy page offers, in order, with their
// labels. The saved proxy comes before the others when proxies has any,
// or when the page already has one.
func proxyKinds(proxies *config.ProxyStore, hasEntry bool) ([]config.ProxyKind, []string) {
	kinds := []config.ProxyKind{config.ProxyNone}
	labels := []string{locales.ProxyNone()}
	if len(proxies.Proxies) > 0 || hasEntry {
		kinds = append(kinds, proxySaved)
		labels = append(labels, locales.ProxyKindSaved())
	}
	return append(kinds, config.ProxySOCKS5, config.ProxyHTTP, config.ProxyJump),
		append(labels, "SOCKS5", "HTTP", locales.ProxyJumpHost())
}

// proxyPage is the editor's Proxy page. input marks a text input whose
// Enter is OK.
func (a *App) proxyPage(c *ui.Context, ed *connEditor, errs map[editorField]string, input func(ui.Element) ui.Element) {
	pf := &ed.proxy
	ui.Form(c, func() {
		ui.Field(c, locales.FieldProxyType(), func() {
			kinds, labels := proxyKinds(pf.proxies, pf.entry != "")
			chosen := labels[0]
			for i, k := range kinds {
				if k == pf.typeValue() {
					chosen = labels[i]
				}
			}
			if ui.Select(c, &chosen, labels).Width(220).Changed() {
				for i, l := range labels {
					if l == chosen {
						pf.setKind(kinds[i])
						if kinds[i] == proxySaved && pf.entry == "" {
							if first := pf.proxies.Sorted(); len(first) > 0 {
								pf.chooseEntry(first[0].ID)
							}
						}
					}
				}
			}
		}).Description(proxyKindHint(pf.typeValue()))
		switch pf.typeValue() {
		case proxySaved:
			a.savedProxyPage(c, pf, errs)
		case config.ProxySOCKS5, config.ProxyHTTP:
			ui.Field(c, locales.FieldHost(), func() {
				input(ui.TextInput(c, &pf.addr).Placeholder(locales.FieldHostPlaceholder()))
			}).Error(errs[fieldProxyAddr])
			ui.Field(c, locales.FieldPort(), func() {
				input(ui.TextInput(c, &pf.port).Width(90))
			}).Error(errs[fieldProxyPort])
			ui.Field(c, locales.FieldUser(), func() {
				input(ui.TextInput(c, &pf.user).Placeholder(locales.ProxyUserPlaceholder()))
			})
			if strings.TrimSpace(pf.user) != "" {
				ui.Field(c, locales.FieldPassword(), func() {
					input(ui.TextInput(c, &pf.password).Password())
				}).Description(a.rememberNote(ed.remember))
			}
			ui.Row(c).Children(func() {
				if ui.Button(c, locales.SaveAsProxy()).Disabled(pf.proxies == nil).Clicked() {
					a.saveAsProxy(pf)
				}
			})
		case config.ProxyJump:
			choices := jumpChoices(pf.hosts, ed.id)
			if len(choices) == 0 {
				ui.Field(c, locales.FieldJumpHost(), func() {
					widgets.Muted(c, locales.NoJumpHosts())
				}).Error(errs[fieldJumpHost])
				break
			}
			labels := make([]string, len(choices))
			chosen := ""
			for i, ch := range choices {
				labels[i] = ch.label
				if ch.id == pf.jump {
					chosen = ch.label
				}
			}
			ui.Field(c, locales.FieldJumpHost(), func() {
				if ui.Select(c, &chosen, labels).Width(320).Changed() {
					for _, ch := range choices {
						if ch.label == chosen {
							pf.jump = ch.id
						}
					}
				}
			}).Error(errs[fieldJumpHost]).Description(locales.JumpHostNote())
		}
	})
	a.editorProxyFormDialog(c, pf)
}

// savedProxyPage is the Proxy page's rows for a saved proxy: the select of
// the saved proxies, and the proxy manager. A saved proxy this computer
// does not have is said in red, as the key manager says a key it does not
// have: OK still saves the connection, with the values saved with it.
func (a *App) savedProxyPage(c *ui.Context, pf *proxyFields, errs map[editorField]string) {
	choices := savedProxyChoices(pf.proxies, pf.entry)
	if len(choices) == 0 {
		ui.Field(c, locales.FieldSavedProxy(), func() {
			widgets.Muted(c, locales.NoSavedProxies())
		}).Error(errs[fieldSavedProxy])
		ui.Row(c).Children(func() {
			if ui.Button(c, locales.ManageProxies()).Clicked() {
				a.openProxies(WindowEditor)
			}
		})
		return
	}
	labels := make([]string, len(choices))
	chosen := ""
	for i, ch := range choices {
		labels[i] = ch.label
		if ch.id == pf.entry {
			chosen = ch.label
		}
	}
	field := ui.Field(c, locales.FieldSavedProxy(), func() {
		if ui.Select(c, &chosen, labels).Width(320).Changed() {
			for _, ch := range choices {
				if ch.label == chosen {
					pf.chooseEntry(ch.id)
				}
			}
		}
	}).Error(errs[fieldSavedProxy])
	switch {
	case pf.proxies.Proxy(pf.entry) == nil && pf.entry != "":
		field.Error(locales.ErrSavedProxyMissing())
	case pf.entry != "":
		note := locales.SavedProxyNote()
		if sp := pf.proxies.Proxy(pf.entry); sp != nil && sp.User != "" {
			note += " " + locales.SavedProxyPasswordNote()
		}
		field.Description(note)
	}
	ui.Row(c).Children(func() {
		if ui.Button(c, locales.ManageProxies()).Clicked() {
			a.openProxies(WindowEditor)
		}
	})
}

// saveAsProxy opens the Add proxy form for the proxy the page has, and
// chooses the saved proxy it makes.
func (a *App) saveAsProxy(pf *proxyFields) {
	port, _ := strconv.Atoi(strings.TrimSpace(pf.port))
	pf.form = a.openProxyForm(nil, config.SavedProxy{Kind: pf.kind, Addr: strings.TrimSpace(pf.addr), Port: port, User: strings.TrimSpace(pf.user)},
		pf.password, func(sp *config.SavedProxy) {
			pf.chooseEntry(sp.ID)
		})
}

// editorProxyFormDialog shows the editor's Add proxy form, while it is
// open.
func (a *App) editorProxyFormDialog(c *ui.Context, pf *proxyFields) {
	f := pf.form
	if f == nil {
		return
	}
	a.proxyFormView(c, f)
	if !f.open {
		pf.form = nil
	}
}

// proxyKindHint says what the kind of proxy does.
func proxyKindHint(k config.ProxyKind) string {
	switch k {
	case proxySaved:
		return locales.ProxyKindSavedHint()
	case config.ProxySOCKS5:
		return locales.ProxySOCKS5Hint()
	case config.ProxyHTTP:
		return locales.ProxyHTTPHint()
	case config.ProxyJump:
		return locales.ProxyJumpHint()
	}
	return locales.ProxyNoneHint()
}
