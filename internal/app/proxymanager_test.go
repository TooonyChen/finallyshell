package app

// Tests of the saved proxies: the window that lists them, the form that
// adds and changes one, and the connection editor's Proxy page choosing
// one.

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// proxiesWindow opens the saved proxies' window over the connection
// manager and shows it.
func proxiesWindow(t *testing.T, a *App, p *fakePlatform) *ui.Tester {
	t.Helper()
	if !a.windowOpen(WindowManager) {
		a.openManager()
	}
	a.openProxies(WindowManager)
	tt := p.show(t, WindowProxies)
	untilIn(t, p, tt, "the store's probe", a.secrets.queue.idle)
	return tt
}

// addProxy opens the form in the window, fills it in and saves it.
func addProxy(t *testing.T, a *App, p *fakePlatform, tt *ui.Tester, name, kind, addr, port, user, password string) *config.SavedProxy {
	t.Helper()
	if err := tt.Click(locales.ProxyAddButton()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.proxyUI.form == nil {
		t.Fatalf("the form did not open; texts %q", tt.Texts())
	}
	if kind != "" {
		choose(t, tt, locales.FieldProxyType(), kind)
	}
	typeInto(t, tt, locales.FieldProxyName(), name)
	typeInto(t, tt, locales.FieldHost(), addr)
	typeInto(t, tt, locales.FieldPort(), port)
	if user != "" {
		typeInto(t, tt, locales.FieldUser(), user)
		tt.Frame()
	}
	if password != "" {
		typeInto(t, tt, locales.FieldPassword(), password)
	}
	before := len(a.proxies.Proxies)
	if err := tt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	untilIn(t, p, tt, "the save", func() bool { return !a.windowOpen(WindowProxies) || len(a.proxies.Proxies) == before+1 })
	if len(a.proxies.Proxies) != before+1 {
		t.Fatalf("not saved; texts %q", tt.Texts())
	}
	return a.proxies.Proxy(a.proxies.Sorted()[max(len(a.proxies.Proxies)-1, 0)].ID)
}

// TestProxyManagerButton checks that the connection manager's toolbar has
// Proxies, after Keys, which opens the window.
func TestProxyManagerButton(t *testing.T) {
	a, _, tt := openTestManager(t)
	km, ok1 := tt.AccessByRole(ui.RoleButton, locales.KeyManagerTitle())
	pm, ok2 := tt.AccessByRole(ui.RoleButton, locales.ProxyManagerTitle())
	if !ok1 || !ok2 || pm.Bounds.X <= km.Bounds.X || !tt.HasText(locales.ProxyManagerShort()) {
		t.Fatalf("buttons %v %v", ok1, ok2)
	}
	saveShot(t, tt, "proxies-manager-button-en.png")
	if err := tt.Click(locales.ProxyManagerTitle()); err != nil {
		t.Fatal(err)
	}
	if !a.windowOpen(WindowProxies) {
		t.Fatal("the window did not open")
	}
	_ = a
}

// TestProxyManagerList adds saved proxies, changes one, and deletes one,
// keeping the passwords in the credential store.
func TestProxyManagerList(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, p := testApp(t)
			p.SetLocale(lang)
			tt := proxiesWindow(t, a, p)
			if !tt.HasText(locales.ProxiesEmpty()) {
				t.Errorf("empty; texts %q", tt.Texts())
			}
			saveShot(t, tt, "proxies-empty-"+lang+".png")

			office := addProxy(t, a, p, tt, "office", "SOCKS5", "10.0.0.1", "1080", "alice", "pa55")
			if office == nil || office.Name != "office" || office.Kind != config.ProxySOCKS5 || office.Addr != "10.0.0.1" ||
				office.PortOrDefault() != 1080 || office.User != "alice" {
				t.Fatalf("added %+v", office)
			}
			if got := a.proxySecrets()[savedProxySecretKey(office.ID)]; got != "pa55" {
				t.Errorf("password %q", got)
			}
			if v, ok, _ := p.SecretGet(savedProxyStoreKey(office.ID)); !ok || v != "pa55" {
				t.Errorf("stored %q %v", v, ok)
			}
			// The file has neither the password, nor a wrong version.
			data, err := os.ReadFile(filepath.Join(config.Dir(), "proxies.json"))
			if err != nil || strings.Contains(string(data), "pa55") || !strings.Contains(string(data), `"version": 1`) {
				t.Fatalf("saved %s (%v)", data, err)
			}
			tt.Frame()
			if !tt.HasText("office") || !tt.HasText(office.Target()) {
				t.Errorf("list; texts %q", tt.Texts())
			}
			saveShot(t, tt, "proxies-list-"+lang+".png")

			// A second one, HTTP, which the list sorts by name.
			addProxy(t, a, p, tt, "gateway", "HTTP", "gw.example.com", "3128", "", "")
			tt.Frame()
			names := []string{}
			for _, sp := range a.proxies.Sorted() {
				names = append(names, sp.Name)
			}
			if !reflect.DeepEqual(names, []string{"gateway", "office"}) {
				t.Errorf("order %v", names)
			}

			// Edit: the name changes, and the password typed replaces it.
			if err := tt.Click("office"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(locales.Edit()); err != nil {
				t.Fatal(err)
			}
			untilIn(t, p, tt, "the stored password", func() bool { return a.proxyUI.form != nil && !a.proxyUI.form.reading })
			if a.proxyUI.form.password != "pa55" {
				t.Fatalf("password in the form %q", a.proxyUI.form.password)
			}
			typeInto(t, tt, locales.FieldProxyName(), "office-2")
			typeInto(t, tt, locales.FieldPassword(), "pa66")
			if err := tt.Click(locales.Save()); err != nil {
				t.Fatal(err)
			}
			untilIn(t, p, tt, "the edit", func() bool { return a.proxyUI.form == nil })
			edited := a.proxies.Proxy(office.ID)
			if edited == nil || edited.Name != "office-2" || len(a.proxies.Proxies) != 2 {
				t.Fatalf("edited %+v", a.proxies.Proxies)
			}
			if a.proxySecrets()[savedProxySecretKey(office.ID)] != "pa66" {
				t.Errorf("password %q", a.proxySecrets()[savedProxySecretKey(office.ID)])
			}

			// Delete asks, then deletes the password with the proxy.
			tt.Frame()
			if err := tt.Click("office-2"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(locales.Delete()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText(locales.DeleteProxyTitle("office-2")) {
				t.Fatalf("no question; texts %q", tt.Texts())
			}
			saveShot(t, tt, "proxies-delete-"+lang+".png")
			if err := tt.Click(locales.Delete()); err != nil {
				t.Fatal(err)
			}
			untilIn(t, p, tt, "the delete", func() bool { return a.proxies.Proxy(office.ID) == nil })
			if _, kept := a.proxySecrets()[savedProxySecretKey(office.ID)]; kept {
				t.Error("the password outlived the proxy")
			}
			if v, ok, _ := p.SecretGet(savedProxyStoreKey(office.ID)); ok {
				t.Errorf("stored %q", v)
			}
			if len(a.proxies.Proxies) != 1 {
				t.Errorf("left %+v", a.proxies.Proxies)
			}
		})
	}
}

// TestProxyFormErrors keeps the form open for what is wrong with it: no
// name, a name another saved proxy has, no host, and a port out of range.
func TestProxyFormErrors(t *testing.T) {
	a, p := testApp(t)
	tt := proxiesWindow(t, a, p)
	office := addProxy(t, a, p, tt, "office", "SOCKS5", "10.0.0.1", "1080", "", "")
	tt.Frame()

	if err := tt.Click(locales.ProxyAddButton()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.ErrProxyNameRequired()) || !tt.HasText(locales.ErrHostRequired()) {
		t.Fatalf("noSave %v; texts %q", a.proxyUI.noSave, tt.Texts())
	}
	typeInto(t, tt, locales.FieldProxyName(), "OFFICE")
	typeInto(t, tt, locales.FieldHost(), "p")
	typeInto(t, tt, locales.FieldPort(), "70000")
	tt.Frame()
	if !tt.HasText(locales.ErrProxyNameTaken("OFFICE")) || !tt.HasText(locales.ErrPortInvalid()) {
		t.Errorf("texts %q", tt.Texts())
	}
	saveShot(t, tt, "proxies-errors-en.png")
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	if a.proxyUI.form != nil || len(a.proxies.Proxies) != 1 || a.proxies.Proxy(office.ID) == nil {
		t.Errorf("cancel: form %v, proxies %+v", a.proxyUI.form, a.proxies.Proxies)
	}
}

// TestProxyManagerBrokenFile shows why proxies.json could not be read, and
// keeps a broken file from being written over.
func TestProxyManagerBrokenFile(t *testing.T) {
	a, p := testApp(t)
	dir := config.Dir()
	saved := a.saveProxies
	wrote := false
	a.saveProxies = func(s *config.ProxyStore) error {
		wrote = true
		return saved(s)
	}
	path := filepath.Join(dir, "proxies.json")
	bad := []byte(`{"proxies": [`)
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	// As New reads it, when the app starts with such a file.
	a.proxies, a.proxyUI.loadErr = config.LoadProxies()
	a.proxyUI.noSave = strings.Contains(a.proxyUI.loadErr.Error(), "copied to")
	tt := proxiesWindow(t, a, p)
	if !tt.HasText(locales.ProxiesCopied(filepath.Base(a.proxyUI.loadErr.(*config.BrokenFileError).Copy))) || !a.proxyUI.noSave {
		t.Fatalf("noSave %v; texts %q", a.proxyUI.noSave, tt.Texts())
	}
	saveShot(t, tt, "proxies-broken-en.png")
	addProxy(t, a, p, tt, "office", "SOCKS5", "10.0.0.1", "1080", "", "")
	if wrote {
		t.Error("the broken file was written over")
	}
	if data, _ := os.ReadFile(path); string(data) != string(bad) {
		t.Errorf("file changed: %q", data)
	}
}
