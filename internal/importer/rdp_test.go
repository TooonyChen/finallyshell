package importer

import (
	"os"
	"path/filepath"
	"testing"

	"finallyshell/internal/config"
)

// Xshell's RDP sessions import as RDP hosts without keys or proxies.
func TestReadXshellRDP(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("win-desk.xsh", "[CONNECTION]\r\nHost=192.0.2.50\r\nPort=3389\r\nProtocol=RDP\r\nDescription=desktop\r\n[CONNECTION:AUTHENTICATION]\r\nUsername=Administrator\r\nMethod=1\r\nUserKey=somekey\r\n")
	write("win-port.xsh", "[CONNECTION]\r\nHost=192.0.2.51\r\nPort=3390\r\nProtocol=RDP\r\n")
	src, err := ReadXshell(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Problems) != 0 {
		t.Fatalf("problems %+v", src.Problems)
	}
	desk := byName(t, src, "win-desk")
	if h := desk.Host; h.Protocol != config.ProtocolRDP || !h.IsRDP() || h.Addr != "192.0.2.50" || h.Port != 0 ||
		h.User != "Administrator" || h.Auth != config.AuthPassword || h.Notes != "desktop" ||
		desk.NeedsKey || desk.KeyFile != "" || desk.Note != "" || desk.File != "win-desk.xsh" {
		t.Errorf("win-desk %+v %+v", desk, h)
	}
	if h := byName(t, src, "win-port").Host; h.Protocol != config.ProtocolRDP || h.Port != 3390 {
		t.Errorf("win-port %+v", h)
	}
}

// SecureCRT's RDP sessions import as RDP hosts, using [RDP] Port or Port.
func TestReadSecureCRTRDP(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("desktop.ini", "S:\"Hostname\"=192.0.2.55\nS:\"Username\"=Administrator\nS:\"Protocol Name\"=RDP\nD:\"[RDP] Port\"=00000d3d\nS:\"Firewall Name\"=None\n")
	write("win-port.ini", "S:\"Hostname\"=192.0.2.56\nS:\"Protocol Name\"=RDP\nD:\"Port\"=00000d3e\n")
	src, err := ReadSecureCRT(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Problems) != 0 {
		t.Fatalf("problems %+v", src.Problems)
	}
	desk := crtEntry(t, src, "desktop")
	if h := desk.Host; h.Protocol != config.ProtocolRDP || !h.IsRDP() || h.Addr != "192.0.2.55" || h.Port != 0 ||
		h.User != "Administrator" || h.Auth != config.AuthPassword || desk.KeyFile != "" || desk.NeedsKey || desk.Note != "" {
		t.Errorf("desktop %+v %+v", desk, h)
	}
	if h := crtEntry(t, src, "win-port").Host; h.Protocol != config.ProtocolRDP || h.Port != 3390 {
		t.Errorf("win-port %+v", h)
	}
}

// RDP 表格保留密码, 忽略私钥, 拒绝未知协议.
func TestReadTableRDP(t *testing.T) {
	src, err := csvSource(t, "host,protocol,port,user,password,key\n192.0.2.9,rdp,,Administrator,pw,~/.ssh/id_rsa\n192.0.2.10,RDP,3390,u,,\n192.0.2.11,ssh,22,root,pw,\n")
	if err != nil {
		t.Fatal(err)
	}
	checkTable(t, "rdp", src, []string{
		"list.csv:2||192.0.2.9:3389|Administrator||pw pw",
		"list.csv:3||192.0.2.10:3390|u|",
		"list.csv:4||192.0.2.11:22|root||pw pw",
	}, nil)
	for i, e := range src.Entries[:2] {
		wantPW := []string{"pw", ""}[i]
		if !e.Host.IsRDP() || e.Host.Auth != config.AuthPassword || e.Password != wantPW || e.KeyFile != "" {
			t.Errorf("RDP entry %+v %+v", e, e.Host)
		}
	}
	src, err = csvSource(t, "host,protocol\n192.0.2.1,ftp\n")
	if err != nil {
		t.Fatal(err)
	}
	checkTable(t, "bad protocol", src, nil, []string{"list.csv:2 bad-protocol ftp"})
}

func TestTableExplicitProtocolBeforeType(t *testing.T) {
	for _, header := range []string{"host,type,protocol", "主机,类型,协议"} {
		src, err := csvSource(t, header+"\ndesktop,,rdp\n")
		if err != nil || len(src.Entries) != 1 || !src.Entries[0].Host.IsRDP() {
			t.Errorf("the Type column hid the explicit RDP protocol for %q", header)
		}
	}
}

func TestRDPTableRejectsControlCharacters(t *testing.T) {
	src, err := csvSource(t, "host,protocol,user\nwin,rdp,\"u\nredirectdrives:i:1\"\n\"bad\nhost\",rdp,user\nvalid,rdp,admin\n")
	if err != nil || len(src.Entries) != 1 || src.Entries[0].Host.Addr != "valid" || len(src.Problems) != 2 {
		t.Fatalf("unexpected import result %v, %v", src, err)
	}
	for _, p := range src.Problems {
		if p.Reason != BadRDPField {
			t.Errorf("reason %v", p.Reason)
		}
	}
}

// RDP hosts are compared with the RDP default port and only with RDP hosts.
func TestSameTargetRDP(t *testing.T) {
	rdp := &config.Host{Addr: "host.example.com", User: "root", Protocol: config.ProtocolRDP}
	if !SameTarget(rdp, &config.Host{Addr: "host.example.com", Port: 3389, User: "root", Protocol: config.ProtocolRDP}) {
		t.Error("RDP default port is not the same as an explicit 3389")
	}
	if SameTarget(rdp, &config.Host{Addr: "host.example.com", Port: 3389, User: "root"}) {
		t.Error("an SSH host and an RDP host are the same target")
	}
}
