package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/app"
	"finallyshell/internal/config"
)

func TestRDPFileContent(t *testing.T) {
	h := &config.Host{Addr: "10.0.0.5", User: "Administrator", Protocol: config.ProtocolRDP}
	got := string(rdpFileContent(h, ""))
	if !strings.Contains(got, "full address:s:10.0.0.5:3389\r\n") ||
		!strings.Contains(got, "username:s:Administrator\r\n") ||
		!strings.Contains(got, "prompt for credentials:i:1\r\n") {
		t.Errorf("session file %q", got)
	}
	h.Port = 3390
	h.User = ""
	got = string(rdpFileContent(h, ""))
	if !strings.Contains(got, "full address:s:10.0.0.5:3390\r\n") || strings.Contains(got, "username:") {
		t.Errorf("session file %q", got)
	}
	if strings.Contains(strings.ToLower(got), "password:s:") {
		t.Errorf("a plaintext password is in the session file: %q", got)
	}
	got = string(rdpFileContent(h, "s3cret"))
	if strings.Contains(got, "s3cret") {
		t.Errorf("the password is in the session file in clear: %q", got)
	}
	if runtime.GOOS != "windows" && !strings.Contains(got, "prompt for credentials:i:1\r\n") {
		t.Errorf("off Windows the client asks for the password: %q", got)
	}
}

func TestRDPCommands(t *testing.T) {
	t.Setenv("FINALLYSHELL_DIR", t.TempDir())
	lookNone := func(string) (string, error) { return "", errors.New("none") }
	lookX := func(name string) (string, error) {
		if name == "xfreerdp" {
			return "/usr/bin/xfreerdp", nil
		}
		return "", errors.New("none")
	}
	if cmds := rdpCommands("windows", "f.rdp", false, false, false, nil, lookNone); len(cmds) != 1 || cmds[0].name != "mstsc" || cmds[0].args[0] != "f.rdp" {
		t.Errorf("windows commands %+v", cmds)
	}
	if cmds := rdpCommands("windows", "f.rdp", false, true, false, nil, lookNone); len(cmds) != 1 || !slices.Equal(cmds[0].args, []string{"f.rdp", "/admin"}) {
		t.Errorf("windows admin commands %+v", cmds)
	}
	if cmds := rdpCommands("darwin", "f.rdp", false, false, false, nil, lookX); len(cmds) != 3 || cmds[0].name != "open" || cmds[0].args[1] != "Windows App" ||
		cmds[1].args[1] != "Microsoft Remote Desktop" || cmds[2].name != "xfreerdp" {
		t.Errorf("darwin commands %+v", cmds)
	}
	for _, pw := range []bool{false, true} {
		cmds := rdpCommands("linux", "f.rdp", pw, false, false, nil, lookX)
		if len(cmds) != 1 || cmds[0].name != "xfreerdp" || !cmds[0].freeRDP ||
			!slices.Contains(cmds[0].args, "+dynamic-resolution") || slices.Contains(cmds[0].args, "/from-stdin:force") != pw {
			t.Errorf("Linux commands %+v", cmds)
		}
	}
	if cmds := rdpCommands("linux", "f.rdp", false, true, false, nil, lookX); len(cmds) != 1 || !slices.Contains(cmds[0].args, "+admin") {
		t.Errorf("linux admin commands %+v", cmds)
	}
	if cmds := rdpCommands("linux", "f.rdp", true, false, true, nil, lookX); len(cmds) != 1 || !slices.Contains(cmds[0].args, "/sec:rdp") || slices.Contains(cmds[0].args, "/tune:FreeRDP_RdpSecurity:false") {
		t.Errorf("linux legacy commands %+v", cmds)
	}
	if cmds := rdpCommands("linux", "f.rdp", false, false, false, nil, lookNone); len(cmds) != 0 {
		t.Errorf("linux commands without clients %+v", cmds)
	}
	if err := startRDPClient(nil, "win:3389", "", "", func() {}, nil); err == nil {
		t.Error("no client started without an error")
	}
}

func TestWriteRDPSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", dir)
	h := &config.Host{Addr: "10.0.0.5", User: "admin", Protocol: config.ProtocolRDP}
	path, err := writeRDPSession(h, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filepath.Base(path), "rdp-") || !strings.HasSuffix(path, ".rdp") {
		t.Errorf("path %q", path)
	}
	if filepath.Dir(path) != filepath.Join(dir, "rdp-sessions") {
		t.Errorf("unexpected session directory %q", path)
	}
	for name, perm := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != perm {
			t.Errorf("mode %o, want %o", info.Mode().Perm(), perm)
		}
	}
	if other, err := writeRDPSession(h, ""); err != nil || other == path {
		t.Fatalf("second file %q, %v", other, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(rdpFileContent(h, "")) {
		t.Errorf("file %q %v", data, err)
	}
	old := filepath.Join(filepath.Dir(path), "rdp-1.rdp")
	if err := os.WriteFile(old, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	pruneOldRDP(filepath.Dir(path), 24*time.Hour)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old session file kept: %v", err)
	}
}

func TestStartRDPClientLinux(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake client")
	}
	bin := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", bin)
	t.Setenv("PATH", bin)
	script := `#!/bin/sh
IFS= read -r pw
[ "$pw" = ' test password ' ] || exit 1
[ "$2" = '+dynamic-resolution' ] || exit 2
[ "$4" = '/from-stdin:force' ] || exit 3
[ "$#" = 4 ] || exit 4
`
	if err := os.WriteFile(filepath.Join(bin, "xfreerdp"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	clients := rdpCommands("linux", "session.rdp", true, false, false, nil, exec.LookPath)
	if err := startRDPClient(clients, "win:3389", " test password ", "", func() {}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRDPClientEarlyExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake client")
	}
	bin := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", bin)
	t.Setenv("PATH", bin)
	for _, name := range []string{"xdg-open", "xfreerdp3"} {
		script := "#!/bin/sh\nexit 7\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		clients := rdpCommands("linux", "session.rdp", true, false, false, nil, exec.LookPath)
		err := startRDPClient(clients, "win:3389", "example", "", func() { t.Error("reported a failed client as running") }, nil)
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "7") {
			t.Errorf("%s: unexpected result %v", name, err)
		}
	}
}

func TestRDPPinRequiresFreeRDP(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake client")
	}
	bin := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", bin)
	t.Setenv("PATH", bin)
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rdpPin("win:3389", strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"linux", "darwin"} {
		clients := rdpCommands(platform, "session.rdp", true, false, false, nil, exec.LookPath)
		clients = append([]rdpCommand{{name: "missing-client", freeRDP: true}}, clients...)
		if err := startRDPClient(clients, "win:3389", "example", "", func() {}, nil); err == nil {
			t.Errorf("%s ignored a saved fingerprint", platform)
		}
	}

	// 传统安全层没有 TLS 握手. 即使客户端接受了指纹参数, 也不能验证服务器.
	if err := os.WriteFile(filepath.Join(bin, "xfreerdp3"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	clients := rdpCommands("linux", "session.rdp", true, false, true, nil, exec.LookPath)
	if err := startRDPClient(clients, "win:3389", "example", "", func() {}, nil); err == nil {
		t.Fatal("legacy RDP ignored a saved fingerprint")
	}
	if err := startRDPClient(clients, "other:3389", "example", "", func() {}, nil); err != nil {
		t.Fatalf("legacy RDP without a saved fingerprint: %v", err)
	}
}

func TestRDPPasswordFailures(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake client")
	}
	dir := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", dir)
	client := filepath.Join(dir, "xfreerdp3")
	for _, tc := range []struct {
		script string
		want   error
	}{
		{"exit 132", app.ErrRDPAuthentication},
		{"exit 134", app.ErrRDPAuthentication},
		{"exit 154", app.ErrRDPAuthentication},
		{"exit 145", app.ErrRDPPasswordRequired},
		{"exit 159", app.ErrRDPPasswordRequired},
		{"printf 'ERRCONNECT_LOGON_FAILURE [0x00020014]' >&2; exit 147", app.ErrRDPAuthentication},
		{"printf 'ERRCONNECT_WRONG_PASSWORD'; exit 255", app.ErrRDPAuthentication},
		{"printf 'ERRCONNECT_ACCOUNT_LOCKED_OUT' >&2; exit 135", nil},
		{"printf 'ERRCONNECT_LOGON_TYPE_NOT_GRANTED' >&2; exit 158", nil},
		{"printf 'ERRCONNECT_PASSWORD_EXPIRED' >&2; exit 148", nil},
		{"printf 'ERRCONNECT_TLS_CONNECT_FAILED' >&2; exit 143", nil},
		{"printf 'VerifyX509Certificate failed' >&2; exit 154", nil},
		{"exit 147", nil},
	} {
		if err := os.WriteFile(client, []byte("#!/bin/sh\n"+tc.script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		err := startRDPClient([]rdpCommand{{name: client, freeRDP: true}}, "win:3389", "example", "", func() {}, nil)
		if tc.want != nil && !errors.Is(err, tc.want) || tc.want == nil && (err == nil ||
			errors.Is(err, app.ErrRDPAuthentication) || errors.Is(err, app.ErrRDPPasswordRequired)) {
			t.Errorf("%s: got %v, want retry reason %v", tc.script, err, tc.want)
		}
	}
}

func TestRDPPasswordRequestBeforeLaunch(t *testing.T) {
	t.Setenv("FINALLYSHELL_DIR", t.TempDir())
	client := rdpCommand{name: "missing-client", freeRDP: true}
	err := startRDPClient([]rdpCommand{client}, "win:3389", "", "", func() {}, nil)
	if !errors.Is(err, app.ErrRDPPasswordRequired) {
		t.Fatalf("missing password launched an unattended client: %v", err)
	}
	client.freeRDP = false
	err = startRDPClient([]rdpCommand{client}, "win:3389", "", "", func() {}, nil)
	if err == nil || errors.Is(err, app.ErrRDPPasswordRequired) {
		t.Fatal("intercepted a native client")
	}
}

func TestRDPReachable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		if c, err := l.Accept(); err == nil {
			c.Close()
		}
	}()
	if err := rdpReachable(l.Addr().String(), time.Second); err != nil {
		t.Errorf("listening port: %v", err)
	}
	<-accepted
	l.Close()
	if err := rdpReachable(l.Addr().String(), time.Second); err == nil {
		t.Error("closed port accepted")
	}
}

func TestRDPLateExitWithoutDesktop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake client")
	}
	bin := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", bin)
	client := filepath.Join(bin, "xfreerdp3")
	if err := os.WriteFile(client, []byte("#!/bin/sh\n/bin/sleep 1.2\nexit 7\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	err := startRDPClient([]rdpCommand{{name: client, freeRDP: true}}, "win:3389", "example", "", func() {}, nil)
	if err == nil || !strings.Contains(err.Error(), "7") {
		t.Fatalf("late exit without a desktop: %v", err)
	}
	ready := 0
	script := "#!/bin/sh\nprintf '[INFO][com.freerdp.gdi] - [gdi_init_ex]: Remote framebuffer format PIXEL_FORMAT_BGRA32\\n'\n/bin/sleep 1.2\nexit 7\n"
	if err := os.WriteFile(client, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := startRDPClient([]rdpCommand{{name: client, freeRDP: true}}, "win:3389", "example", "", func() {}, func() { ready++ }); err != nil {
		t.Fatalf("session that opened a desktop: %v", err)
	}
	if ready == 0 {
		t.Error("desktop not reported")
	}
}

func TestRDPDesktopReady(t *testing.T) {
	const marker = "[INFO][com.freerdp.gdi] - [gdi_init_ex]: Remote framebuffer format PIXEL_FORMAT_BGRA32"
	ready := 0
	output := rdpOutput{ready: func() { ready++ }}
	output.Write([]byte("Certificate details for win:3389 (RDP-Server):\n\tSubject: CN=" + marker + "\n"))
	if ready != 0 {
		t.Fatal("a certificate subject was mistaken for a desktop")
	}
	output = rdpOutput{ready: func() { ready++ }}
	output.Write([]byte("Password: [16:42:58:305] [1455952:00163750] " + marker[:25]))
	if ready != 0 {
		t.Fatal("started saving too early")
	}
	output.Write([]byte(marker[25:] + "\n"))
	output.Write([]byte(marker + "\n"))
	if ready != 1 || !output.desktop {
		t.Fatalf("desktop notification count %d", ready)
	}
}

func TestRDPLateAuthenticationFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake client")
	}
	bin := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", bin)
	script := "#!/bin/sh\n/bin/sleep 1.2\nprintf 'ERRCONNECT_LOGON_FAILURE [0x00020014]\\n' >&2\nexit 147\n"
	client := filepath.Join(bin, "xfreerdp3")
	if err := os.WriteFile(client, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	var running bool
	err := startRDPClient([]rdpCommand{{name: client, freeRDP: true}}, "win:3389", "example", "", func() { running = true }, nil)
	if !running || !errors.Is(err, app.ErrRDPAuthentication) || !strings.Contains(err.Error(), "147") {
		t.Fatalf("running %v, delayed authentication error %v", running, err)
	}
}

func TestRDPEnvStripsProxy(t *testing.T) {
	t.Setenv("http_proxy", "http://127.0.0.1:7897")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7897")
	t.Setenv("ALL_PROXY", "socks5://127.0.0.1:7897")
	for _, kv := range rdpEnv() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToLower(k) {
		case "http_proxy", "https_proxy", "all_proxy", "socks_proxy":
			t.Errorf("proxy setting kept: %q", kv)
		}
	}
}

func TestXftScale(t *testing.T) {
	for q, want := range map[string]int{
		"Xft.dpi:\t144\n": 150,
		"Xft.dpi: 96\n":   100,
		"Xft.dpi: 192\n":  200,
		"other: 1\n":      0,
		"":                0,
	} {
		if got := xftScale(q); got != want {
			t.Errorf("%q: %d, want %d", q, got, want)
		}
	}
	look := func(name string) (string, error) {
		if name == "xfreerdp3" {
			return "/usr/bin/xfreerdp3", nil
		}
		return "", errors.New("none")
	}
	if cmds := rdpCommands("linux", "f.rdp", true, false, false, []string{"/scale-desktop:150"}, look); len(cmds) != 1 ||
		!slices.Equal(cmds[0].args, []string{"f.rdp", "+dynamic-resolution", "/tune:FreeRDP_RdpSecurity:false", "/scale-desktop:150", "/from-stdin:force"}) {
		t.Errorf("scaled commands %+v", cmds)
	}
}

func TestRDPSessionRejectsUnsafeFields(t *testing.T) {
	t.Setenv("FINALLYSHELL_DIR", t.TempDir())
	for _, bad := range []string{"a\rb", "a\nb", "a\x00b", "a\tb", "a\u0085b"} {
		for _, h := range []*config.Host{{Addr: bad}, {Addr: "win", User: bad}} {
			if _, err := writeRDPSession(h, ""); err == nil {
				t.Errorf("accepted invalid RDP field %q", bad)
			}
		}
	}
}

func TestRDPCommandPrivacy(t *testing.T) {
	look := func(name string) (string, error) { return name, nil }
	for _, osName := range []string{"linux", "darwin", "windows"} {
		for _, cmd := range rdpCommands(osName, "session.rdp", true, false, false, nil, look) {
			for _, arg := range cmd.args {
				if strings.HasPrefix(arg, "/p:") || arg == "/cert:ignore" || arg == "/cert:tofu" {
					t.Errorf("%s passes an unsafe argument", cmd.name)
				}
			}
		}
	}
}

func TestRDPCertificatePin(t *testing.T) {
	t.Setenv("FINALLYSHELL_DIR", t.TempDir())
	fp := strings.Repeat("ab:", 31) + "ab"
	msg := "Password: Certificate details for win:3389 (RDP-Server):\n\tThumbprint:  " + fp + "\nThe above X.509 certificate could not be verified\n"
	o := rdpOutput{stdout: rdpLog(msg)}
	var cert *app.RDPCertificate
	if !errors.As(o.certificateError(), &cert) || cert.SHA256 != fp {
		t.Fatal("missing or incorrect fingerprint")
	}
	for _, bad := range []string{msg + msg, msg + "has changed!!!", strings.ReplaceAll(msg, fp, "ab:cd"), strings.ReplaceAll(msg, "RDP-Server", "RDP-Gateway")} {
		o.stdout = rdpLog(bad)
		if errors.As(o.certificateError(), &cert) {
			t.Fatal("offered to trust an ambiguous, changed or invalid certificate")
		}
	}
	o.stdout = nil
	o.stdout.Write([]byte(msg + strings.Repeat(" ", 33*1024) + "has changed!!!"))
	if errors.As(o.certificateError(), &cert) {
		t.Fatal("offered to trust a truncated certificate report")
	}
	if _, err := rdpPin("win:3389", "/cert:ignore"); err == nil {
		t.Fatal("accepted invalid fingerprint")
	}
	for _, approve := range []string{fp, ""} {
		cmd := exec.Command("xfreerdp3")
		var output rdpOutput
		pin, err := rdpPin("win:3389", approve)
		if err != nil {
			t.Fatal(err)
		}
		if err := output.configure(cmd, "sample", pin); err != nil ||
			!slices.Contains(cmd.Args, "/cert:fingerprint:sha256:"+strings.Repeat("ab", 32)) ||
			!slices.Contains(cmd.Args, "/tune:FreeRDP_ExternalCertificateManagement:true") ||
			strings.Contains(strings.Join(cmd.Args, " "), "sample") {
			t.Fatalf("incorrect pin or unsafe arguments, error %v", err)
		}
	}
	if got, err := rdpPin("WIN:3389", strings.Repeat("cd", 32)); err != nil || got != strings.Repeat("cd", 32) {
		t.Fatal("refused a newly approved certificate")
	}
	if got, err := rdpPin("win:3389", ""); err != nil || got != strings.Repeat("cd", 32) {
		t.Fatal("newly approved fingerprint was not saved")
	}
	if got, err := rdpPin("win:3390", ""); got != "" || err != nil {
		t.Fatal("trust leaked across ports")
	}
	for _, pw := range []string{"bad\ninput", "bad\rinput", "bad\x00input", strings.Repeat("a", 511)} {
		if err := o.configure(exec.Command("xfreerdp3"), pw, ""); err == nil {
			t.Error("unsafe password accepted")
		}
	}
}

// 服务器换证书后, 旧指纹校验失败时应重新读出当前指纹, 交给用户重新确认.
func TestRDPChangedCertificateReasks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake client")
	}
	dir := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", dir)
	t.Setenv("PATH", dir)
	fp := strings.Repeat("cd:", 31) + "cd"
	script := `#!/bin/sh
IFS= read -r pw
case "$*" in
*/cert:fingerprint:*) printf 'VerifyX509Certificate failed\n' >&2; exit 1;;
esac
printf 'Certificate details for win:3389 (RDP-Server):\n\tThumbprint:  ` + fp + `\nThe above X.509 certificate could not be verified\n'
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "xfreerdp3"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := rdpPin("win:3389", strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	clients := rdpCommands("linux", "session.rdp", true, false, false, nil, exec.LookPath)
	err := startRDPClient(clients, "win:3389", "example", "", func() {}, nil)
	var cert *app.RDPCertificate
	if !errors.As(err, &cert) || cert.SHA256 != fp {
		t.Fatalf("changed certificate did not ask again: %v", err)
	}
}
