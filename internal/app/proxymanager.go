package app

// The saved proxies' window: the proxies the user keeps to connect
// through (proxies.json), as FinalShell's proxy list. It lists them, with
// Add…, Edit and Delete, and the form that adds and changes one is
// proxyform.go. The connection editor's Proxy page chooses one of them
// (editor_proxy.go).

import (
	"errors"
	"path/filepath"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WindowProxies is the window of the saved proxies: modal to the window
// that opened it, the connection manager or the connection editor.
const WindowProxies WindowKind = "proxies"

// proxyManagerState is the saved proxies' window state.
type proxyManagerState struct {
	sel      string // the ID of the saved proxy chosen
	place    listPlace
	question *proxyQuestion
	err      func() string
	loadErr  error
	noSave   bool
	form     *proxyForm
}

// proxyQuestion asks before deleting saved, naming the connections that connect through it.
type proxyQuestion struct {
	proxy *config.SavedProxy
	users []*config.Host
}

func proxiesSpec(parent WindowKind) WindowSpec {
	return WindowSpec{Kind: WindowProxies, Title: locales.ProxyManagerTitle, Width: 660, Height: 470, MinWidth: 560, MinHeight: 400, Parent: parent, Modal: true}
}

func (a *App) openProxies(parent WindowKind) {
	if a.windowOpen(WindowProxies) {
		a.plat.FocusWindow(WindowProxies)
		return
	}
	m := &a.proxyUI
	m.question, m.err, m.form = nil, nil, nil
	if a.proxies.Proxy(m.sel) == nil {
		m.sel = ""
	}
	if parent != WindowManager && parent != WindowEditor {
		parent = a.kind
	}
	a.checkSecrets()
	a.openWindow(proxiesSpec(parent), a.proxiesView)
}

func (a *App) proxyUsers(sp *config.SavedProxy) []*config.Host {
	var out []*config.Host
	for _, h := range a.hosts.Live() {
		if p := config.ProxyOf(h); p != nil && p.Saved == sp.ID {
			out = append(out, h)
		}
	}
	return out
}

func (a *App) saveProxyStore() error {
	a.redraw()
	if a.proxyUI.noSave {
		return nil
	}
	return a.saveProxies(a.proxies)
}

func proxyColumns() []ui.TableColumn {
	return []ui.TableColumn{{ID: "name", Title: locales.ProxyColName(), MinWidth: 140}, {ID: "type", Title: locales.ProxyColType(), Width: 90}, {ID: "address", Title: locales.ProxyColAddress(), MinWidth: 180}}
}

func proxyKindName(k config.ProxyKind) string {
	if k == config.ProxyHTTP {
		return "HTTP"
	}
	return "SOCKS5"
}

// proxiesView is the saved proxies' window.
func (a *App) proxiesView() {
	m := &a.proxyUI
	proxies := a.live(func() []*config.SavedProxy { return a.proxies.Sorted() })
	chosen := func() *config.SavedProxy { return a.proxies.Proxy(m.sel) }
	none := a.live(func() bool { return chosen() == nil })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.proxiesBanner(m)
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(12), s.Padding(14, 16, 10, 16), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
				table := ui.Table(proxies, func(sp *config.SavedProxy) string { return sp.ID }, proxyColumns(), func(sp *config.SavedProxy, col int) {
					switch col {
					case 0:
						ui.Text(sp.Name).Style(s.SingleLine(true), s.MinWidth(0))
					case 1:
						ui.Text(proxyKindName(sp.Kind)).Style(s.SingleLine(true))
					case 2:
						ui.Text(sp.Target()).Style(s.SingleLine(true), s.MinWidth(0))
					}
				}).RowHeight(0).Select(a.bound(&m.sel)).RowLabel(func(sp *config.SavedProxy) string { return sp.Name }).OnActivate(a.onWith(func(sp *config.SavedProxy) { a.editProxy(sp) })).Style(s.Grow(1), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(4))
				table.Children(func() {
					ui.Show(a.live(func() bool { return len(proxies()) == 0 }), func() {
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center), s.Align(s.Center)).Children(func() { widgets.Muted(locales.ProxiesEmpty()).Style(s.TextAlign(s.Center), s.Padding(12)) })
					})
				})
				keepTable(&m.place, table)
				a.proxyDetail(a.live(chosen))
			})
			ui.Column().Style(s.Gap(8), s.Width(110), s.NoShrink(true), s.AlignSelf(s.Start)).Children(func() {
				ui.Button(locales.ProxyAddButton()).OnClick(a.on(a.addProxy))
				ui.Button(locales.Edit()).Disabled(none).OnClick(a.on(func() {
					if sp := chosen(); sp != nil {
						a.editProxy(sp)
					}
				}))
				ui.Button(locales.Delete()).Disabled(none).OnClick(a.on(func() {
					if sp := chosen(); sp != nil {
						m.question = &proxyQuestion{proxy: sp, users: a.proxyUsers(sp)}
					}
				}))
			})
		})
		ui.Row().Style(s.Gap(12), s.Padding(10, 16), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Show(a.live(func() bool { return m.err != nil }), func() {
				ui.Text(a.live(func() string {
					if m.err == nil {
						return ""
					}
					return m.err()
				})).Style(s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0))
			}, func() {
				widgets.Muted(a.proxyNote()).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0))
			})
			ui.Button(locales.Close()).OnClick(a.on(func() { a.closeWindow(WindowProxies) }))
		})
	})
	a.dialog(func() *proxyQuestion { return m.question }, func(*proxyQuestion) { m.question = nil }, a.proxyQuestionView)
	a.proxyFormView(func() *proxyForm { return m.form }, func() { m.form = nil })
}

func (a *App) proxiesBanner(m *proxyManagerState) {
	ui.Show(a.live(func() bool { return m.loadErr != nil }), func() {
		var broken *config.BrokenFileError
		text := locales.ProxiesUnreadable(m.loadErr.Error())
		if errors.As(m.loadErr, &broken) {
			text = locales.ProxiesCopied(filepath.Base(broken.Copy))
		}
		ui.Row().Style(s.Gap(8), s.Padding(8, 16), s.Align(s.Center), s.Background(s.Palette.Warning.Alpha(0.12))).Children(func() {
			widgets.Muted(text).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0))
			ui.Button(locales.Dismiss()).OnClick(a.on(func() { m.loadErr = nil }))
		})
	})
}

func (a *App) proxyDetail(get func() *config.SavedProxy) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinHeight(20)).Children(func() {
		type detail struct {
			proxy  *config.SavedProxy
			target string
			kept   bool
			users  int
		}
		ui.DynamicOn(a.live(func() detail {
			sp := get()
			if sp == nil {
				return detail{}
			}
			return detail{proxy: sp, target: sp.Target(), kept: a.proxySecrets()[savedProxySecretKey(sp.ID)] != "", users: len(a.proxyUsers(sp))}
		}), func(d detail) {
			sp := d.proxy
			if sp == nil {
				return
			}
			muted := s.Palette.TextMuted
			ui.Text(proxyKindName(sp.Kind)).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true))
			ui.Text("·").Style(s.TextColor(muted))
			ui.Text(d.target).Style(s.Font(monoFamily), s.FontSize(12), s.TextColor(muted), s.SingleLine(true)).Tooltip(d.target)
			if sp.User != "" {
				ui.Text("·").Style(s.TextColor(muted))
				if d.kept {
					ui.Text(locales.ProxyKept()).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true))
				} else {
					ui.Text(locales.ProxyNoPassword()).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true))
				}
			}
			ui.Text("·").Style(s.TextColor(muted))
			ui.Text(locales.ProxyUsedBy(d.users)).Style(s.FontSize(12), s.TextColor(muted), s.SingleLine(true), s.MinWidth(0))
		})
	})
}

func (a *App) addProxy() {
	m := &a.proxyUI
	m.form = a.openProxyForm(nil, config.SavedProxy{Kind: config.ProxySOCKS5}, "", func(sp *config.SavedProxy) { m.sel = sp.ID })
}
func (a *App) editProxy(sp *config.SavedProxy) {
	m := &a.proxyUI
	m.form = a.openProxyForm(sp, config.SavedProxy{}, "", func(saved *config.SavedProxy) { m.sel = saved.ID })
}

func (a *App) proxyQuestionView(q *proxyQuestion, _ ui.Element) {
	ui.Column().Style(s.Width(440), s.Gap(12)).Children(func() {
		ui.Text(locales.DeleteProxyTitle(q.proxy.Name)).Style(s.FontSize(15), s.FontWeight(s.Bold))
		if len(q.users) > 0 {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text(locales.DeleteProxyInUse(len(q.users)))
				var names []string
				for _, h := range q.users {
					names = append(names, h.Title())
				}
				ui.Text(strings.Join(names, locales.ListSeparator())).Style(s.Font(monoFamily), s.FontSize(12))
			})
		}
		widgets.Muted(locales.DeleteProxyBody(storeName()))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button(locales.Cancel()).OnClick(a.on(func() { a.proxyUI.question = nil }))
			ui.PrimaryButton(locales.Delete()).OnClick(a.on(func() { a.proxyUI.question = nil; a.deleteProxy(q.proxy) }))
		})
	})
}

func (a *App) deleteProxy(sp *config.SavedProxy) {
	m := &a.proxyUI
	before := a.proxies.Clone()
	a.proxies.Remove(sp.ID)
	if err := a.saveProxyStore(); err != nil {
		a.proxies = before
		m.err = func() string { return locales.ErrSaveFailed(err.Error()) }
		return
	}
	m.err = nil
	delete(a.proxySecrets(), savedProxySecretKey(sp.ID))
	delete(a.secrets.untried, savedProxySecretKey(sp.ID))
	a.deleteSecret(savedProxyStoreKey(sp.ID))
	if m.sel == sp.ID {
		m.sel = ""
	}
	a.redraw()
}
