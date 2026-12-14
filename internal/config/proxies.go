package config

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Saved proxies are the proxies the user keeps to connect through, as
// FinalShell's proxy list: the same for every host, in proxies.json in
// Dir(), in the order the user keeps them. A host connects through one by
// naming it in its proxy (ProxyConfig.Saved). Their passwords are not
// saved here: the app keeps them in the system's credential store, as it
// keeps the hosts'.
//
// internal/app/proxymanager.go is the window that lists them, and
// internal/app/proxyform.go the form that adds and changes one.

// ProxiesVersion is the version of proxies.json this build writes.
const ProxiesVersion = 1

// SavedProxy is a proxy hosts can connect through.
type SavedProxy struct {
	ID string `json:"id"`
	// Name is what the lists show, and how a host's Proxy page chooses it.
	Name string `json:"name"`
	// Kind is ProxySOCKS5 or ProxyHTTP: a jump host is a saved host.
	Kind ProxyKind `json:"kind"`
	Addr string    `json:"addr"`
	// Port is the proxy's port: 0 for the usual one of its kind.
	Port int `json:"port,omitempty"`
	// User is the proxy's user, "" for a proxy that asks for none.
	User string `json:"user,omitempty"`
	// CreatedAt is when the proxy was saved.
	CreatedAt time.Time `json:"createdAt,omitzero"`

	extra extras
}

// PortOrDefault is the proxy's port, the usual one for its kind when
// unset.
func (p *SavedProxy) PortOrDefault() int {
	if p.Port == 0 {
		return DefaultProxyPort(p.Kind)
	}
	return p.Port
}

// Target is user@host:port, as the lists show the proxy.
func (p *SavedProxy) Target() string {
	addr := net.JoinHostPort(p.Addr, strconv.Itoa(p.PortOrDefault()))
	if p.User == "" {
		return addr
	}
	return p.User + "@" + addr
}

// ProxyConfig is the proxy as a host's proxy config, for dialing through
// it.
func (p *SavedProxy) ProxyConfig() *ProxyConfig {
	return &ProxyConfig{Kind: p.Kind, Addr: p.Addr, Port: p.PortOrDefault(), User: p.User, Saved: p.ID}
}

type savedProxyJSON SavedProxy

var savedProxyKeys = knownKeys(reflect.TypeFor[savedProxyJSON]())

func (p SavedProxy) MarshalJSON() ([]byte, error) { return encodeObject(savedProxyJSON(p), p.extra) }

func (p *SavedProxy) UnmarshalJSON(data []byte) error {
	var v savedProxyJSON
	ex, err := decodeObject(data, &v, savedProxyKeys)
	if err != nil {
		return err
	}
	*p = SavedProxy(v)
	p.extra = ex
	return nil
}

// ProxyStore is the content of proxies.json.
type ProxyStore struct {
	// Version is the file's version: ProxiesVersion, or more for a file a
	// newer build wrote, which saving keeps.
	Version int           `json:"version"`
	Proxies []*SavedProxy `json:"proxies"`

	extra extras
}

type proxyStoreJSON ProxyStore

var proxyStoreKeys = knownKeys(reflect.TypeFor[proxyStoreJSON]())

func (s ProxyStore) MarshalJSON() ([]byte, error) {
	v := proxyStoreJSON(s)
	v.Version = max(v.Version, ProxiesVersion)
	if v.Proxies == nil {
		v.Proxies = []*SavedProxy{}
	}
	return encodeObject(v, s.extra)
}

func (s *ProxyStore) UnmarshalJSON(data []byte) error {
	var v proxyStoreJSON
	ex, err := decodeObject(data, &v, proxyStoreKeys)
	if err != nil {
		return err
	}
	*s = ProxyStore(v)
	s.extra = ex
	s.Proxies = dropNil(s.Proxies)
	if s.Version == 0 {
		s.Version = ProxiesVersion
	}
	return nil
}

// NewProxyStore is an empty store.
func NewProxyStore() *ProxyStore { return &ProxyStore{Version: ProxiesVersion} }

// NewProxyID returns a random ID for a new saved proxy: "p" and 16 hex
// digits.
func NewProxyID() string {
	var b [8]byte
	rand.Read(b[:])
	return "p" + hex.EncodeToString(b[:])
}

// ParseProxies reads the content of proxies.json. Nulls in the list are
// dropped, and entries without an ID, or with one another entry has, get
// one of their own.
func ParseProxies(data []byte) (*ProxyStore, error) {
	data = []byte(strings.TrimSpace(string(data)))
	if len(data) == 0 || string(data) == "null" {
		return NewProxyStore(), nil
	}
	s := &ProxyStore{}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	if s.Version == 0 {
		s.Version = ProxiesVersion
	}
	seen := map[string]bool{}
	for _, p := range s.Proxies {
		if p.ID == "" || seen[p.ID] {
			p.ID = NewProxyID()
		}
		seen[p.ID] = true
	}
	return s, nil
}

func proxiesPath() string { return filepath.Join(Dir(), "proxies.json") }

// ProxiesBrokenName is the copy LoadProxies makes, next to proxies.json,
// of one it cannot parse, at t: proxies.json.broken-20061231-235959.
func ProxiesBrokenName(t time.Time) string {
	return "proxies.json.broken-" + t.Format("20060102-150405")
}

// LoadProxies reads proxies.json: an empty store when there is no file
// yet, or with an error. A file that does not parse is copied to
// ProxiesBrokenName first, since the next save replaces it; the error then
// names the copy.
func LoadProxies() (*ProxyStore, error) {
	data, err := os.ReadFile(proxiesPath())
	if os.IsNotExist(err) {
		return NewProxyStore(), nil
	}
	if err != nil {
		return NewProxyStore(), err
	}
	s, err := ParseProxies(data)
	if err != nil {
		broken := filepath.Join(Dir(), ProxiesBrokenName(now()))
		if werr := writeFileAtomic(broken, data); werr != nil { // best effort
			return NewProxyStore(), fmt.Errorf("%s: %w", proxiesPath(), err)
		}
		return NewProxyStore(), &BrokenFileError{Path: proxiesPath(), Copy: broken, Err: err}
	}
	return s, nil
}

// SaveProxies writes s as proxies.json, replacing the file at once.
func SaveProxies(s *ProxyStore) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(proxiesPath(), append(data, '\n'))
}

// Proxy is the saved proxy with the ID; nil when there is none, as for "".
func (s *ProxyStore) Proxy(id string) *SavedProxy {
	if s == nil || id == "" {
		return nil
	}
	for _, p := range s.Proxies {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// ByName is the saved proxy named name, ignoring case and the spaces
// around it; nil when there is none.
func (s *ProxyStore) ByName(name string) *SavedProxy {
	name = strings.TrimSpace(name)
	if s == nil || name == "" {
		return nil
	}
	for _, p := range s.Proxies {
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			return p
		}
	}
	return nil
}

// Sorted are the saved proxies by name, as the lists show them.
func (s *ProxyStore) Sorted() []*SavedProxy {
	if s == nil {
		return nil
	}
	out := slices.Clone(s.Proxies)
	slices.SortStableFunc(out, func(a, b *SavedProxy) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// Add appends p, giving it an ID when it has none.
func (s *ProxyStore) Add(p *SavedProxy) {
	if p.ID == "" {
		p.ID = NewProxyID()
	}
	s.Proxies = append(s.Proxies, p)
}

// Remove deletes the saved proxy with the ID for good. It reports whether
// there was one.
func (s *ProxyStore) Remove(id string) bool {
	n := len(s.Proxies)
	s.Proxies = slices.DeleteFunc(s.Proxies, func(p *SavedProxy) bool { return p.ID == id })
	return len(s.Proxies) < n
}

// Clone is a copy of s sharing nothing with it, the keys this build does
// not know included.
func (s *ProxyStore) Clone() *ProxyStore {
	if s == nil {
		return nil
	}
	c := &ProxyStore{Version: s.Version, extra: map[string]json.RawMessage{}}
	for k, v := range s.extra {
		c.extra[k] = slices.Clone(v)
	}
	for _, p := range s.Proxies {
		pc := *p
		pc.extra = map[string]json.RawMessage{}
		for k, v := range p.extra {
			pc.extra[k] = slices.Clone(v)
		}
		c.Proxies = append(c.Proxies, &pc)
	}
	return c
}
