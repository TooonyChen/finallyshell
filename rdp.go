package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/app"
	"finallyshell/internal/config"
	"finallyshell/locales"
)

func (p *platform) LaunchRDP(h *config.Host, password, approved string, running, ready func(), done func(error)) {
	target := *h
	go func() {
		send := func(err error) { p.Post(func() { done(err) }) }
		address := rdpAddress(&target)
		file, err := writeRDPSession(&target, password)
		if err != nil {
			send(err)
			return
		}
		// mstsc 等本机客户端不把连接失败报告给 Finallyshell, 先确认端口可达.
		if err := rdpReachable(address, rdpProbeTimeout); err != nil {
			os.Remove(file)
			send(&app.RDPConnectError{Address: address, Err: err})
			return
		}
		var scale []string
		if runtime.GOOS == "linux" {
			scale = rdpScaleArgs()
		}
		clients := rdpCommands(runtime.GOOS, file, password != "", target.RDPAdmin, target.RDPLegacySecurity, scale, exec.LookPath)
		send(startRDPClient(clients, address, password, approved,
			func() { p.Post(running) }, func() { p.Post(ready) }))
	}()
}

func rdpAddress(h *config.Host) string {
	return net.JoinHostPort(strings.TrimSpace(h.Addr), strconv.Itoa(h.PortOrDefault()))
}

// rdpProbeTimeout bounds the TCP check before opening an RDP client.
const rdpProbeTimeout = 5 * time.Second

// rdpReachable checks that the host's RDP port accepts a TCP connection:
// a client like mstsc fails without reporting back when the address is
// unreachable.
func rdpReachable(address string, timeout time.Duration) error {
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return err
	}
	return conn.Close()
}

// rdpFileContent is the .rdp session file of h: the address and port,
// the user name when one is set, and the password on Windows, encrypted
// for the user (rdpPasswordLine); otherwise the client asks for it.
func rdpFileContent(h *config.Host, password string) []byte {
	if strings.TrimSpace(h.Addr) == "" || !config.ValidRDPField(h.Addr) || !config.ValidRDPField(h.User) {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "full address:s:%s\r\n", rdpAddress(h))
	if user := strings.TrimSpace(h.User); user != "" {
		fmt.Fprintf(&b, "username:s:%s\r\n", user)
	}
	if line := rdpPasswordLine(password); line != "" {
		b.WriteString(line)
		b.WriteString("prompt for credentials:i:0\r\n")
	} else {
		b.WriteString("prompt for credentials:i:1\r\n")
	}
	return []byte(b.String())
}

// 用户目录避免多人共用系统临时目录. 外部客户端可能在启动器退出后才读文件.
func writeRDPSession(h *config.Host, password string) (string, error) {
	data := rdpFileContent(h, password)
	if data == nil {
		return "", errors.New(locales.RdpInvalidField())
	}
	dir := filepath.Join(config.Dir(), "rdp-sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return "", os.ErrPermission
	}
	pruneOldRDP(dir, 24*time.Hour)
	f, err := os.CreateTemp(dir, "rdp-*.rdp")
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// pruneOldRDP removes the session files in dir older than age.
func pruneOldRDP(dir string, age time.Duration) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if fi, err := e.Info(); err == nil && !fi.IsDir() &&
			strings.HasPrefix(name, "rdp-") && strings.HasSuffix(name, ".rdp") &&
			time.Since(fi.ModTime()) > age {
			os.Remove(filepath.Join(dir, name))
		}
	}
}

// rdpEnv is the client's environment: the app's own, without the proxy
// settings, which xfreerdp would otherwise send RDP through (the app has
// no RDP proxy setting; a connection goes directly).
func rdpEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToLower(k) {
		case "http_proxy", "https_proxy", "all_proxy", "socks_proxy":
			continue
		}
		out = append(out, kv)
	}
	return out
}

// rdpScaleArgs passes the desktop's Xft.dpi scaling to FreeRDP as
// /scale-desktop, so the Windows session's text and icons come out the
// size the rest of the desktop shows. nil at 100% or when xrdb has no DPI.
func rdpScaleArgs() []string {
	out, err := exec.Command("xrdb", "-query").Output()
	if err != nil {
		return nil
	}
	scale := xftScale(string(out))
	if scale <= 100 {
		return nil
	}
	return []string{fmt.Sprintf("/scale-desktop:%d", scale)}
}

// xftScale is the percentage scale of the Xft.dpi line in a xrdb query,
// 100 for 96 dpi; 0 when there is none.
func xftScale(query string) int {
	for line := range strings.Lines(query) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Xft.dpi:"); ok {
			dpi, err := strconv.Atoi(strings.TrimSpace(rest))
			if err == nil && dpi > 0 {
				return min(max((dpi*100+48)/96, 100), 500)
			}
		}
	}
	return 0
}

type rdpCommand struct {
	name    string
	args    []string
	freeRDP bool
	legacy  bool
}

// rdpCommands are the clients that may open file on goos, in the order
// tried: mstsc on Windows; Windows App or Microsoft Remote Desktop, then
// FreeRDP, on macOS; FreeRDP (xfreerdp3, xfreerdp or wlfreerdp3) or the
// desktop's handler on Linux.
func rdpCommands(goos, file string, hasPassword, admin, legacy bool, scale []string, lookPath func(string) (string, error)) []rdpCommand {
	freeRDP := func(name string) rdpCommand {
		// 仅在主机明确启用兼容选项时使用传统安全层, TLS 失败时不自动降级.
		args := []string{file, "+dynamic-resolution"}
		if legacy {
			args = append(args, "/sec:rdp")
		} else {
			args = append(args, "/tune:FreeRDP_RdpSecurity:false")
		}
		args = append(args, scale...)
		if admin {
			args = append(args, "+admin")
		}
		if hasPassword {
			args = append(args, "/from-stdin:force")
		}
		return rdpCommand{name: name, args: args, freeRDP: true, legacy: legacy}
	}
	switch goos {
	case "windows":
		args := []string{file}
		if admin {
			args = append(args, "/admin")
		}
		return []rdpCommand{{name: "mstsc", args: args}}
	case "darwin":
		cmds := []rdpCommand{
			{name: "open", args: []string{"-a", "Windows App", file}},
			{name: "open", args: []string{"-a", "Microsoft Remote Desktop", file}},
		}
		for _, name := range []string{"xfreerdp", "xfreerdp3", "wlfreerdp3"} {
			if _, err := lookPath(name); err == nil {
				cmds = append(cmds, freeRDP(name))
			}
		}
		return cmds
	default:
		var cmds []rdpCommand
		for _, name := range []string{"xfreerdp3", "xfreerdp", "wlfreerdp3"} {
			if _, err := lookPath(name); err == nil {
				cmds = append(cmds, freeRDP(name))
			}
		}
		if _, err := lookPath("xdg-open"); err == nil {
			cmds = append(cmds, rdpCommand{name: "xdg-open", args: []string{file}})
		}
		return cmds
	}
}

// macOS 的 open 只负责投递文件. 其他客户端一旦启动就不再尝试别的客户端,
// 避免在证书或认证失败时绕过校验, 也避免重复打开桌面.
func startRDPClient(clients []rdpCommand, address, password, approved string, running, ready func()) error {
	pin, err := rdpPin(address, approved)
	if err != nil {
		return err
	}
	var startErr error
	for _, c := range clients {
		// 已确认的指纹只交给能强制校验的客户端, 包括首次确认后的重试.
		if pin != "" && !c.freeRDP {
			continue
		}
		// 传统安全层不会发送 TLS 证书, FreeRDP 收到指纹参数也无法校验.
		if pin != "" && c.legacy {
			return errors.New(locales.RdpLegacyPinned())
		}
		cmd := exec.Command(c.name, c.args...)
		cmd.Env = rdpEnv()
		if c.name == "open" {
			if cmd.Run() != nil {
				continue
			}
			return nil
		}
		var output rdpOutput
		if c.freeRDP {
			if password == "" {
				// 从桌面启动没有可用的终端. 交给发起连接的窗口收集密码.
				return app.ErrRDPPasswordRequired
			}
			output.ready = ready
			if err := output.configure(cmd, password, pin); err != nil {
				return err
			}
		}
		if err := cmd.Start(); err != nil {
			startErr = err
			continue
		}
		wait := make(chan error, 1)
		go func() { wait <- cmd.Wait() }()
		// 长会话先报告进程已启动. 等 Wait 收齐输出后再判断是否为延迟的登录错误.
		late := false
		select {
		case err = <-wait:
		case <-time.After(time.Second):
			late = true
			running()
			err = <-wait
		}
		if err == nil {
			return nil
		}
		if certErr := output.certificateError(); certErr != nil {
			if output.pinned && output.pinRejected() {
				if cert := reprobeRDPCertificate(c, password); cert != nil {
					return cert
				}
			}
			return certErr
		}
		code := cmd.ProcessState.ExitCode()
		if c.freeRDP && !output.desktop {
			if retry := output.passwordError(code, late); retry != nil {
				return fmt.Errorf("%w: %s", retry, locales.RdpClientExit(c.name, strconv.Itoa(code)))
			}
		}
		// 已打开桌面的会话在注销或断网后可能返回非零退出码; FreeRDP 还没
		// 打开桌面就退出, 说明连接没有建立, 不能静默当作成功.
		if late && !output.loginFailed() && (output.desktop || !c.freeRDP) {
			return nil
		}
		if code >= 0 {
			return errors.New(locales.RdpClientExit(c.name, strconv.Itoa(code)))
		}
		return err
	}
	if pin != "" {
		return errors.New(locales.RdpFreeRDPRequired())
	}
	if startErr != nil {
		return startErr
	}
	return errors.New(locales.RdpClientNotFound())
}
