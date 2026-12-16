package app

import (
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/config"
	"finallyshell/locales"
)

// openRDP opens h's Windows desktop with the system's RDP client. It
// makes no session or tab: the client's window is the desktop.
func (a *App) openRDP(h *config.Host) {
	if h == nil || !h.IsRDP() || h.Deleted() || a.hosts.Host(h.ID) != h {
		return
	}
	// 在读取、排队和重试期间, 只允许使用原请求的主机、账户和端口.
	addr, port, user := h.Addr, h.PortOrDefault(), h.User
	need := loginNeed(h, h)
	// 新请求取代同一主机上还未确认的重试, 不能借用上一次输入.
	delete(a.secrets.untried, need.key)
	need.valid = func() bool {
		return a.hosts.Host(h.ID) == h && !h.Deleted() && h.IsRDP() &&
			h.Addr == addr && h.PortOrDefault() == port && h.User == user
	}
	launch := a.resumeIn(a.mainWin, func() {
		if need.current() {
			a.launchRDP(need, a.passwords[h.ID], "")
		}
	})
	if !a.readSecret(need, launch) {
		launch()
	}
}

// 将需要用户补充凭据的情况与普通启动错误分开. 取消登录本身不能证明密码错误.
var (
	ErrRDPAuthentication   = errors.New("RDP authentication failed")
	ErrRDPPasswordRequired = errors.New("RDP credentials required")
)

// RDPCertificate 只携带客户端报告的未受信任证书指纹, 不转发远端提供的文本.
type RDPCertificate struct{ SHA256 string }

func (c *RDPCertificate) Error() string { return "untrusted RDP certificate" }

// RDPConnectError 是启动 RDP 客户端前连不上主机的端口, 文本可直接展示.
type RDPConnectError struct {
	Address string
	Err     error
}

func (e *RDPConnectError) Error() string { return locales.RdpConnectFailed(e.Address, e.Err.Error()) }

func (e *RDPConnectError) Unwrap() error { return e.Err }

// 进程已运行但仍可能报告登录失败. 同一主机可同时启动多个客户端.
type rdpRecent struct {
	host               *config.Host
	previous, recorded time.Time
}

func (a *App) finishRDP(r *rdpRecent, failed bool) {
	a.rdpPending = slices.DeleteFunc(a.rdpPending, func(x *rdpRecent) bool { return x == r })
	if !failed {
		return
	}
	// 之后的连接也可能失败. 回退时要跳过所有已失败的记录.
	for _, later := range a.rdpPending {
		if later.host == r.host && later.previous.Equal(r.recorded) {
			later.previous = r.previous
		}
	}
	if r.host.LastConnectedAt.Equal(r.recorded) && a.hosts.Host(r.host.ID) == r.host {
		r.host.LastConnectedAt = r.previous
		a.saveHosts(a.hosts)
		a.redraw()
	}
}

func (a *App) launchRDP(need *secretNeed, password, approved string) {
	w, h := a.mainWin, need.host
	current := need.current
	// 重输的密码只属于本次连接. 配置被编辑或另一次重试接手后, 旧回调失效.
	sameLogin := func() bool {
		if !current() {
			return false
		}
		if pending, ok := a.secrets.untried[need.key]; ok {
			return pending == password
		}
		return a.passwords[h.ID] == password
	}
	r := &rdpRecent{host: h}
	running := a.resumeIn(w, func() {
		if current() {
			r.previous = h.LastConnectedAt
			a.noteConnected(h)
			r.recorded = h.LastConnectedAt
			a.rdpPending = append(a.rdpPending, r)
			a.redraw()
		}
	})
	ready := func() {
		// 外部桌面可独立于原窗口存活. 认证结果更新共享凭据, 弹窗仍归发起窗口.
		if sameLogin() && password != "" && a.secrets.untried[need.key] == password {
			a.keepSecret(need, password)
			a.acceptSecret(need)
		}
	}
	discard := func() {
		if current() && a.secrets.untried[need.key] == password {
			delete(a.secrets.untried, need.key)
		}
	}
	a.plat.LaunchRDP(h, password, approved, running, ready, func(err error) {
		// 启动窗口关闭后仍要清理记录, 但不能在别的窗口弹出确认框.
		if !r.recorded.IsZero() {
			a.finishRDP(r, err != nil)
		}
		var cert *RDPCertificate
		var connectErr *RDPConnectError
		switch {
		case !current():
			return
		case errors.Is(err, ErrRDPAuthentication), errors.Is(err, ErrRDPPasswordRequired):
			if !sameLogin() {
				return
			}
			discard()
			a.forgetSecret(need)
			a.secrets.markRead(need.store)
			a.resumeIn(w, func() { a.retryRDP(need, approved, err) })()
		case approved == "" && errors.As(err, &cert) && sameLogin() && slices.Contains(a.wins, w):
			host := net.JoinHostPort(strings.TrimSpace(h.Addr), strconv.Itoa(h.PortOrDefault()))
			q := Confirmation{
				Parent: w.kind, Title: locales.HostKeyTitle(), Message: locales.RdpCertificate(host),
				Detail: cert.SHA256, OK: locales.TrustAndConnect(), Cancel: locales.Reject(), Explicit: true,
			}
			// 批量连接时逐个确认. 拒绝证书或关闭窗口时清除待验证的密码.
			a.rdpPrompts.do(func() {
				accept := a.plat.Confirm(q)
				a.post(func() {
					if !accept || !slices.Contains(a.wins, w) || !sameLogin() {
						discard()
						return
					}
					a.in(w, func() { a.launchRDP(need, password, cert.SHA256) })
				})
			})
		case errors.As(err, &connectErr):
			discard()
			a.resumeIn(w, func() { a.notify(connectErr.Error()) })()
		default:
			discard()
			a.resumeIn(w, func() {
				if err != nil {
					a.notify(locales.RdpLaunchFailed(err.Error()))
				} else if r.recorded.IsZero() {
					a.noteConnected(h)
					a.redraw()
				}
			})()
		}
	})
}

func (a *App) retryRDP(need *secretNeed, approved string, err error) {
	if strings.TrimSpace(need.host.User) == "" {
		a.notify(locales.RdpLaunchFailed(locales.ErrUserRequired()))
		return
	}
	// 同一主机并发连接时, 已有新密码就跳过队列中的旧请求.
	prompt := *need
	prompt.valid = func() bool {
		return need.current() && a.passwords[need.key] == "" && a.secrets.untried[need.key] == ""
	}
	var failure error
	if errors.Is(err, ErrRDPAuthentication) {
		failure = ErrRDPAuthentication
	}
	a.askSecret(&prompt, func() {
		a.launchRDP(need, a.secrets.untried[need.key], approved)
	}, nil, failure)
}

// hostIcon is the icon of a host's row: a screen for an RDP host, a
// server for an SSH host.
func hostIcon(h *config.Host) string {
	if h.IsRDP() {
		return "monitor"
	}
	return "server"
}

// allRDP says whether every host in hosts is an RDP host.
func allRDP(hosts []*config.Host) bool {
	if len(hosts) == 0 {
		return false
	}
	for _, h := range hosts {
		if h == nil || !h.IsRDP() {
			return false
		}
	}
	return true
}
