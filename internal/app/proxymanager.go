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

	"github.com/egoist/mygo/ui"
)

// WindowProxies is the window of the saved proxies: modal to the window
// that opened it, the connection manager or the connection editor.
const WindowProxies WindowKind = "proxies"

// proxyManagerState is the saved proxies' window state.
type proxyManagerState struct {
	list ui.ListState
	row  int    // the row chosen in the list, -1 for none
	sel  string // the ID of the saved proxy chosen
	// question asks before deleting the saved proxy chosen.
	question *proxyQuestion
	// err says why the last change failed, in the language shown.
	err func() string
	// loadErr says why proxies.json could not be read; noSave is set when
	// it could not be copied aside either, so that saving would replace
	// it: nothing is saved this run.
	loadErr error
	noSave  bool
	// form is the Add proxy form, while it is open.
	form *proxyForm
}

// proxyQuestion asks before deleting saved, naming the connections that
// connect through it.
type proxyQuestion struct {
	proxy *config.SavedProxy
	users []*config.Host
}

// proxiesSpec is how the saved proxies' window opens, over parent.
func proxiesSpec(parent WindowKind) WindowSpec {
	return WindowSpec{
		Kind:  WindowProxies,
		Title: locales.ProxyManagerTitle,
		Width: 660, Height: 470,
		MinWidth: 560, MinHeight: 400,
		Parent: parent,
		Modal:  true,
	}
}

// openProxies opens the saved proxies' window over the window of kind
// parent, or brings it to the front.
func (a *App) openProxies(parent WindowKind) {
	if a.windowOpen(WindowProxies) {
		a.plat.FocusWindow(WindowProxies)
		return
	}
	m := &a.proxyUI
	m.row, m.question, m.err, m.form = -1, nil, nil, nil
	if a.proxies.Proxy(m.sel) == nil {
		m.sel = ""
	}
	if parent != WindowManager && parent != WindowEditor {
		parent = a.kind
	}
	a.checkSecrets() // to say, before Add…, where passwords go
	a.openWindow(proxiesSpec(parent), a.proxiesView)
}

// proxyUsers are the connections, not deleted, that connect through the
// saved proxy sp.
func (a *App) proxyUsers(sp *config.SavedProxy) []*config.Host {
	var out []*config.Host
	for _, h := range a.hosts.Live() {
		if p := config.ProxyOf(h); p != nil && p.Saved == sp.ID {
			out = append(out, h)
		}
	}
	return out
}

// saveProxyStore writes proxies.json, and redraws the windows that show
// the saved proxies. It keeps the error for the window to show, and
// returns it.
func (a *App) saveProxyStore() error {
	a.redraw()
	if a.proxyUI.noSave {
		return nil // the banner says so
	}
	return a.saveProxies(a.proxies)
}

// proxyColumns are the saved proxies' columns.
func proxyColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.ProxyColName(), MinWidth: 140},
		{ID: "type", Title: locales.ProxyColType(), Width: 90},
		{ID: "address", Title: locales.ProxyColAddress(), MinWidth: 180},
	}
}

// proxyKindName is a saved proxy's kind as the lists show it.
func proxyKindName(k config.ProxyKind) string {
	if k == config.ProxyHTTP {
		return "HTTP"
	}
	return "SOCKS5"
}

// proxiesView is the saved proxies' window: the list with Add…, Edit and
// Delete beside it, the chosen proxy's details under it, and where the
// passwords are kept, with Close, at the bottom.
func (a *App) proxiesView(c *ui.Context) {
	m := &a.proxyUI
	proxies := a.proxies.Sorted()
	m.row = -1
	for i, sp := range proxies {
		if sp.ID == m.sel {
			m.row = i
		}
	}
	var chosen *config.SavedProxy
	ui.Column(c).Fill().Children(func() {
		a.proxiesBanner(c, m)
		ui.Row(c).Grow(1).MinHeight(0).Gap(12).Padding(14, 16, 10, 16).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				m.list.Selected = &m.row
				m.list.Label = func(i int) string { return proxies[i].Name }
				table := ui.Table(c, &m.list, proxyColumns(), len(proxies), func(row, col int) {
					sp := proxies[row]
					switch col {
					case 0:
						ui.Text(c, sp.Name).SingleLine().MinWidth(0)
					case 1:
						ui.Text(c, proxyKindName(sp.Kind)).SingleLine()
					case 2:
						ui.Text(c, sp.Target()).SingleLine().MinWidth(0)
					}
				}).Grow(1).MinHeight(0).Border(1, theme.Border).Radius(4)
				table.Children(func() {
					if len(proxies) == 0 {
						ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
							widgets.Muted(c, locales.ProxiesEmpty()).TextAlign(ui.Center).Padding(12)
						})
					}
				})
				if m.row >= 0 && m.row < len(proxies) {
					m.sel, chosen = proxies[m.row].ID, proxies[m.row]
				}
				if table.Submitted() && chosen != nil {
					a.editProxy(chosen)
				}
				a.proxyDetail(c, chosen)
			})
			ui.Column(c).Gap(8).Width(110).Shrink(0).AlignSelf(ui.Start).Children(func() {
				if ui.Button(c, locales.ProxyAddButton()).Clicked() {
					a.addProxy()
				}
				if ui.Button(c, locales.Edit()).Disabled(chosen == nil).Clicked() && chosen != nil {
					a.editProxy(chosen)
				}
				if ui.Button(c, locales.Delete()).Disabled(chosen == nil).Clicked() && chosen != nil {
					m.question = &proxyQuestion{proxy: chosen, users: a.proxyUsers(chosen)}
				}
			})
		})
		ui.Row(c).Gap(12).Padding(10, 16).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(theme.Border).Children(func() {
			switch {
			case m.err != nil:
				ui.Text(c, m.err()).TextColor(theme.Danger).Grow(1).MinWidth(0)
			default:
				widgets.Muted(c, a.proxyNote()).FontSize(12).Grow(1).MinWidth(0)
			}
			if ui.Button(c, locales.Close()).Clicked() {
				a.closeWindow(WindowProxies)
			}
		})
	})
	a.proxyQuestionView(c)
	a.proxiesFormDialog(c, m)
}

// proxiesBanner says why proxies.json could not be read, and what that
// means for saving, above the list.
func (a *App) proxiesBanner(c *ui.Context, m *proxyManagerState) {
	if m.loadErr == nil {
		return
	}
	var broken *config.BrokenFileError
	text := locales.ProxiesUnreadable(m.loadErr.Error())
	if errors.As(m.loadErr, &broken) {
		text = locales.ProxiesCopied(filepath.Base(broken.Copy))
	}
	ui.Row(c).Gap(8).Padding(8, 16).AlignItems(ui.Center).Background(theme.Warning.Alpha(0.12)).Children(func() {
		widgets.Muted(c, text).FontSize(12).Grow(1).MinWidth(0)
		if ui.Button(c, locales.Dismiss()).Clicked() {
			m.loadErr = nil
		}
	})
}

// proxyDetail is the line under the list for the saved proxy chosen: what
// it is, and whether the app has its password.
func (a *App) proxyDetail(c *ui.Context, sp *config.SavedProxy) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(20).Children(func() {
		if sp == nil {
			return
		}
		muted := theme.TextMuted
		ui.Text(c, proxyKindName(sp.Kind)).FontSize(12).TextColor(muted).SingleLine()
		ui.Text(c, "·").TextColor(muted)
		ui.Text(c, sp.Target()).Font(monoFamily).FontSize(12).TextColor(muted).SingleLine().
			Tooltip(sp.Target())
		if sp.User != "" {
			ui.Text(c, "·").TextColor(muted)
			if a.proxySecrets()[savedProxySecretKey(sp.ID)] != "" {
				ui.Text(c, locales.ProxyKept()).FontSize(12).TextColor(muted).SingleLine()
			} else {
				ui.Text(c, locales.ProxyNoPassword()).FontSize(12).TextColor(muted).SingleLine()
			}
		}
		ui.Text(c, "·").TextColor(muted)
		ui.Text(c, locales.ProxyUsedBy(len(a.proxyUsers(sp)))).FontSize(12).TextColor(muted).SingleLine().MinWidth(0)
	})
}

// addProxy opens the form for a new saved proxy.
func (a *App) addProxy() {
	m := &a.proxyUI
	m.form = a.openProxyForm(nil, config.SavedProxy{Kind: config.ProxySOCKS5}, "", func(sp *config.SavedProxy) {
		m.sel = sp.ID
	})
}

// editProxy opens the form for the saved proxy sp.
func (a *App) editProxy(sp *config.SavedProxy) {
	m := &a.proxyUI
	m.form = a.openProxyForm(sp, config.SavedProxy{}, "", func(saved *config.SavedProxy) {
		m.sel = saved.ID
	})
}

// proxiesFormDialog shows the window's Add proxy form, while it is open.
func (a *App) proxiesFormDialog(c *ui.Context, m *proxyManagerState) {
	f := m.form
	if f == nil {
		return
	}
	a.proxyFormView(c, f)
	if !f.open {
		m.form = nil
	}
}

// proxyQuestionView asks before deleting a saved proxy, naming the
// connections that connect through it, which keep connecting with its
// address.
func (a *App) proxyQuestionView(c *ui.Context) {
	m := &a.proxyUI
	q := m.question
	if q == nil {
		return
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(440).Gap(12).Children(func() {
			ui.Text(c, locales.DeleteProxyTitle(q.proxy.Name)).FontSize(15).Bold()
			if len(q.users) > 0 {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, locales.DeleteProxyInUse(len(q.users)))
					var names []string
					for _, h := range q.users {
						names = append(names, h.Title())
					}
					ui.Text(c, strings.Join(names, locales.ListSeparator())).Font(monoFamily).FontSize(12)
				})
			}
			widgets.Muted(c, locales.DeleteProxyBody(storeName()))
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, locales.Cancel()).Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, locales.Delete()).Clicked() {
					open = false
					a.deleteProxy(q.proxy)
				}
			})
		})
	})
	if !open && m.question == q {
		m.question = nil
	}
}

// deleteProxy deletes sp from proxies.json, and its password from the
// credential store. The connections that used it keep connecting with its
// address, which they saved.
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
	a.redraw() // the editor's select shows it gone
}
