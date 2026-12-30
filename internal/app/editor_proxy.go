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

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The Proxy page's fields that can be wrong.
const (
	fieldProxyAddr editorField = 100 + iota
	fieldProxyPort
	fieldJumpHost
)

// proxyFieldOrder are the Proxy page's fields, in the order they show.
var proxyFieldOrder = []editorField{fieldProxyAddr, fieldProxyPort, fieldJumpHost}

// proxyFields are the Proxy page's fields, as typed. Those of a kind not
// chosen are kept while the editor is open, and not saved.
type proxyFields struct {
	kind                       config.ProxyKind
	addr, port, user, password string
	jump                       string // the jump host's ID

	// saved is the host's proxy as the editor opened, whose JSON keys
	// this build does not know saving keeps; nil for none.
	saved *config.ProxyConfig
	// hosts are the saved hosts, which the jump host is one of.
	hosts *config.Store
}

// proxyFieldsOf are the Proxy page's fields for h, nil for a new host.
func (a *App) proxyFieldsOf(h *config.Host) proxyFields {
	pf := proxyFields{hosts: a.hosts}
	if h == nil || h.Proxy == nil {
		return pf
	}
	p := h.Proxy
	pf.saved = p
	pf.kind, pf.addr, pf.user, pf.jump = p.Kind, p.Addr, p.User, p.JumpHost
	if port := p.PortOrDefault(); port != 0 {
		pf.port = strconv.Itoa(port)
	}
	pf.password = a.proxySecrets()[proxySecretKey(h.ID)]
	return pf
}

// setKind chooses the kind, with its usual port while the port is empty
// or the last kind's.
func (pf *proxyFields) setKind(k config.ProxyKind) {
	if p := strings.TrimSpace(pf.port); p == "" || p == strconv.Itoa(config.DefaultProxyPort(pf.kind)) {
		pf.port = ""
		if port := config.DefaultProxyPort(k); port != 0 {
			pf.port = strconv.Itoa(port)
		}
	}
	pf.kind = k
}

// proxyProblems adds to errs what is wrong with the Proxy page.
func (ed *connEditor) proxyProblems(errs map[editorField]string) {
	pf := &ed.proxy
	switch pf.kind {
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
// and no password asks for it as the host connects.
func (a *App) saveProxy(h *config.Host, pf *proxyFields) {
	key := proxySecretKey(h.ID)
	delete(a.proxySecrets(), key)
	if pf.kind == config.ProxyNone {
		h.Proxy = nil
		return
	}
	// A new value, not the saved one changed: a session connecting
	// reads its copy of the host's.
	var p config.ProxyConfig
	if pf.saved != nil {
		p = *pf.saved
	}
	p.Kind, p.Addr, p.Port, p.User, p.JumpHost = pf.kind, "", 0, "", ""
	switch pf.kind {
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

// proxyKinds are the kinds the Proxy page offers, in order.
var proxyKinds = []config.ProxyKind{config.ProxyNone, config.ProxySOCKS5, config.ProxyHTTP, config.ProxyJump}

// proxyKindName is what the Proxy page calls the kind k.
func proxyKindName(k config.ProxyKind) string {
	switch k {
	case config.ProxySOCKS5:
		return "SOCKS5"
	case config.ProxyHTTP:
		return "HTTP"
	case config.ProxyJump:
		return locales.ProxyJumpHost()
	}
	return locales.ProxyNone()
}

// proxyPage is the editor's Proxy page.
func (f editorForm) proxyPage() {
	a, ed, pf := f.a, f.ed, &f.ed.proxy
	kind := a.live(func() config.ProxyKind { return pf.kind })
	ui.Form(func() {
		ui.Field(locales.FieldProxyType(), func() {
			a.pick(proxyKinds, proxyKindName, kind, pf.setKind).Style(s.Width(220))
		}).Description(func() string { return proxyKindHint(kind()) })
		ui.Show(func() bool { return kind() == config.ProxySOCKS5 || kind() == config.ProxyHTTP }, func() {
			ui.Field(locales.FieldHost(), func() {
				f.input(&pf.addr).Placeholder(locales.FieldHostPlaceholder())
			}).Error(f.err(fieldProxyAddr))
			ui.Field(locales.FieldPort(), func() {
				f.input(&pf.port).Style(s.Width(90))
			}).Error(f.err(fieldProxyPort))
			ui.Field(locales.FieldUser(), func() {
				f.input(&pf.user).Placeholder(locales.ProxyUserPlaceholder())
			})
			ui.Show(a.live(func() bool { return strings.TrimSpace(pf.user) != "" }), func() {
				ui.Field(locales.FieldPassword(), func() {
					f.input(&pf.password).Password(true)
				}).Description(a.live(func() string { return a.rememberNote(ed.remember) }))
			})
		})
		ui.Show(func() bool { return kind() == config.ProxyJump }, func() {
			choices := func() []jumpChoice { return jumpChoices(pf.hosts, ed.id) }
			ui.Show(a.live(func() bool { return len(choices()) == 0 }), func() {
				ui.Field(locales.FieldJumpHost(), func() {
					widgets.Muted(locales.NoJumpHosts())
				}).Error(f.err(fieldJumpHost))
			}, func() {
				ui.Field(locales.FieldJumpHost(), func() {
					ui.Select(a.bind(func() string {
						for _, ch := range choices() {
							if ch.id == pf.jump {
								return ch.label
							}
						}
						return ""
					}, func(label string) {
						for _, ch := range choices() {
							if ch.label == label {
								pf.jump = ch.id
							}
						}
					}), a.live(func() []string {
						var labels []string
						for _, ch := range choices() {
							labels = append(labels, ch.label)
						}
						return labels
					})).Style(s.Width(320))
				}).Error(f.err(fieldJumpHost)).Description(locales.JumpHostNote())
			})
		})
	})
}

// proxyKindHint says what the kind of proxy does.
func proxyKindHint(k config.ProxyKind) string {
	switch k {
	case config.ProxySOCKS5:
		return locales.ProxySOCKS5Hint()
	case config.ProxyHTTP:
		return locales.ProxyHTTPHint()
	case config.ProxyJump:
		return locales.ProxyJumpHint()
	}
	return locales.ProxyNoneHint()
}
