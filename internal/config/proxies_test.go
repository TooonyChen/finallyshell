package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestSavedProxyJSON reads and writes a saved proxy, keeping the keys this
// build does not know.
func TestSavedProxyJSON(t *testing.T) {
	in := `{"id": "p1", "name": "office", "kind": "http", "addr": "10.0.0.1", "port": 3128,
		"user": "alice", "createdAt": "2026-12-01T09:00:00Z", "note": "vpn only"}`
	var sp SavedProxy
	if err := json.Unmarshal([]byte(in), &sp); err != nil {
		t.Fatal(err)
	}
	want := SavedProxy{ID: "p1", Name: "office", Kind: ProxyHTTP, Addr: "10.0.0.1", Port: 3128, User: "alice",
		CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	got := sp
	got.extra = nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("proxy %+v, want %+v", got, want)
	}
	if sp.Target() != "alice@10.0.0.1:3128" {
		t.Errorf("target %q", sp.Target())
	}
	data, err := json.Marshal(sp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"note":"vpn only"`) {
		t.Errorf("written %s", data)
	}
	// A proxy with no port writes none, and the usual one of its kind is
	// used.
	data, _ = json.Marshal(SavedProxy{ID: "p2", Kind: ProxySOCKS5, Addr: "p"})
	if strings.Contains(string(data), `"port"`) {
		t.Errorf("written %s", data)
	}
	if (&SavedProxy{Kind: ProxySOCKS5}).PortOrDefault() != 1080 || (&SavedProxy{Kind: ProxyHTTP, Port: 9}).PortOrDefault() != 9 {
		t.Error("ports")
	}
}

// TestProxyStoreRoundTrip saves and loads the file, and keeps its version
// when a newer build wrote it.
func TestProxyStoreRoundTrip(t *testing.T) {
	t.Setenv("FINALLYSHELL_DIR", t.TempDir())
	if s, err := LoadProxies(); err != nil || len(s.Proxies) != 0 || s.Version != ProxiesVersion {
		t.Fatalf("no file: %+v (%v)", s, err)
	}
	s := NewProxyStore()
	s.Add(&SavedProxy{Name: "office", Kind: ProxySOCKS5, Addr: "10.0.0.1", Port: 1080, User: "alice"})
	s.Add(&SavedProxy{Name: "gateway", Kind: ProxyHTTP, Addr: "gw.example.com", User: "bob"})
	if err := SaveProxies(s); err != nil {
		t.Fatal(err)
	}
	got, err := LoadProxies()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, s) {
		t.Errorf("loaded\n%+v\nwant\n%+v", got, s)
	}
	data, _ := os.ReadFile(filepath.Join(Dir(), "proxies.json"))
	if !strings.Contains(string(data), `"version": 1`) || strings.Contains(string(data), "password") {
		t.Errorf("written %s", data)
	}
	// An entry without an ID gets one, and the nulls go.
	s2, err := ParseProxies([]byte(`{"version": 2, "proxies": [null, {"name": "a", "addr": "x"}, {"id": "dup"}, {"id": "dup"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s2.Version != 2 || len(s2.Proxies) != 3 {
		t.Fatalf("parsed %+v", s2)
	}
	ids := map[string]bool{}
	for _, p := range s2.Proxies {
		if p.ID == "" || ids[p.ID] {
			t.Errorf("IDs %v", ids)
		}
		ids[p.ID] = true
	}
}

// TestProxyStoreBroken copies a file it cannot read aside, and says so.
func TestProxyStoreBroken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", dir)
	bad := []byte(`{"proxies": [`)
	os.WriteFile(filepath.Join(dir, "proxies.json"), bad, 0o600)
	s, err := LoadProxies()
	var broken *BrokenFileError
	if !errors.As(err, &broken) || s == nil || len(s.Proxies) != 0 {
		t.Fatalf("loaded %+v (%v)", s, err)
	}
	if copy, _ := os.ReadFile(broken.Copy); string(copy) != string(bad) || !strings.Contains(filepath.Base(broken.Copy), "proxies.json.broken-") {
		t.Errorf("copy %q", copy)
	}
}

// TestProxyStoreLookup finds entries by ID and by name, sorted, and
// removes them.
func TestProxyStoreLookup(t *testing.T) {
	s := NewProxyStore()
	office := &SavedProxy{Name: "office", Kind: ProxySOCKS5, Addr: "10.0.0.1"}
	gateway := &SavedProxy{Name: "Gateway", Kind: ProxyHTTP, Addr: "gw"}
	s.Add(office)
	s.Add(gateway)
	if s.Proxy(office.ID) != office || s.Proxy("") != nil || s.Proxy("gone") != nil {
		t.Error("by ID")
	}
	if s.ByName(" GATEWAY ") != gateway || s.ByName("") != nil || s.ByName("nope") != nil {
		t.Error("by name")
	}
	var names []string
	for _, p := range s.Sorted() {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, []string{"Gateway", "office"}) {
		t.Errorf("sorted %v", names)
	}
	if !s.Remove(office.ID) || s.Remove(office.ID) || len(s.Proxies) != 1 {
		t.Errorf("removed %+v", s.Proxies)
	}
	// A nil store has nothing, and resolves nothing.
	var nilStore *ProxyStore
	if nilStore.Proxy("p1") != nil || nilStore.ByName("x") != nil || nilStore.Sorted() != nil || nilStore.Clone() != nil {
		t.Error("nil store")
	}
}

// TestResolveProxy is the proxy connecting uses: the saved one it names,
// else the host's own values.
func TestResolveProxy(t *testing.T) {
	s := NewProxyStore()
	office := &SavedProxy{ID: "p1", Name: "office", Kind: ProxySOCKS5, Addr: "10.0.0.1", Port: 1080, User: "alice"}
	s.Add(office)
	if s.Resolve(nil) != nil || s.Resolve(&ProxyConfig{Kind: ProxyNone}) != nil {
		t.Error("a host without a proxy has one")
	}
	// The host's own proxy, as it is.
	own := &ProxyConfig{Kind: ProxyHTTP, Addr: "p", Port: 3128, User: "bob"}
	if got := s.Resolve(own); got == own || !reflect.DeepEqual(got, own) {
		t.Errorf("own %+v", got)
	}
	// A saved proxy: its values, with the host's saved one kept.
	got := s.Resolve(&ProxyConfig{Kind: ProxyHTTP, Addr: "old", Port: 1, User: "old", Saved: "p1"})
	if got.Saved != "p1" || got.Kind != ProxySOCKS5 || got.Addr != "10.0.0.1" || got.Port != 1080 || got.User != "alice" {
		t.Errorf("saved %+v", got)
	}
	// One this computer does not have: the host's own values, and no
	// reference, so that its own password is used.
	missing := &ProxyConfig{Kind: ProxyHTTP, Addr: "old", Port: 3128, User: "old", Saved: "gone"}
	if got := s.Resolve(missing); got.Saved != "" || got.Addr != "old" || got.Port != 3128 || got.User != "old" {
		t.Errorf("missing %+v", got)
	}
}

// A host's proxy that names a saved one keeps its JSON keys.
func TestProxySavedKeyJSON(t *testing.T) {
	var h Host
	if err := json.Unmarshal([]byte(`{"id": "h1", "addr": "x", "proxy": {"kind": "http", "addr": "p", "saved": "p1"}}`), &h); err != nil {
		t.Fatal(err)
	}
	if h.Proxy.Saved != "p1" || h.Proxy.Kind != ProxyHTTP {
		t.Fatalf("proxy %+v", h.Proxy)
	}
	data, _ := json.Marshal(h)
	var back struct {
		Proxy map[string]any `json:"proxy"`
	}
	json.Unmarshal(data, &back)
	if back.Proxy["saved"] != "p1" {
		t.Errorf("written %s", data)
	}
}
