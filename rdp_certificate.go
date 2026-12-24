package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"finallyshell/internal/app"
	"finallyshell/internal/config"
	"finallyshell/locales"
)

// 只保留启动阶段的输出用于识别证书、登录状态和错误, 不落盘或展示原始日志.
const rdpLogLimit = 32 * 1024

type rdpLog []byte

func (b *rdpLog) Write(p []byte) (int, error) {
	*b = append(*b, p[:min(len(p), rdpLogLimit-len(*b))]...)
	return len(p), nil
}

type rdpOutput struct {
	stdout, stderr rdpLog
	pinned         bool
	ready          func()
	desktop        bool
}

// FreeRDP 3 的 X11 和 Wayland 客户端在 PostConnect 初始化 GDI.
// 标准输出可能分段或延迟到退出才刷新. 没有桌面信号时不持久化重试密码.
func (o *rdpOutput) Write(p []byte) (int, error) {
	n, err := o.stdout.Write(p)
	// 证书字段也会被输出到 stdout, 不能把服务器发来的证书内容当作客户端状态.
	if !o.desktop && bytes.Contains(o.stdout, []byte("[INFO][com.freerdp.gdi] - [gdi_init_ex]: Remote framebuffer format ")) &&
		!bytes.Contains(o.stdout, []byte("Certificate details")) {
		o.desktop = true
		if o.ready != nil {
			o.ready()
		}
	}
	return n, err
}

func (o *rdpOutput) configure(cmd *exec.Cmd, password, pin string) error {
	if password != "" {
		// FreeRDP 按行读取, 512 字节的缓冲区还要容纳换行和结尾的空字符.
		if len(password) > 510 || strings.ContainsAny(password, "\r\n\x00") {
			return errors.New(locales.RdpInvalidPassword())
		}
		cmd.Stdin = strings.NewReader(password + "\n")
	}
	if pin != "" {
		// 单独指定 fingerprint 仍允许 CA 或 known_hosts 通过. 外部校验模式在
		// 指纹不符时没有其他信任来源, 因而重试也只能连接到刚才确认的服务器.
		cmd.Args = append(cmd.Args, "/cert:fingerprint:sha256:"+pin, "/tune:FreeRDP_ExternalCertificateManagement:true")
		o.pinned = true
	}
	cmd.Env = append(cmd.Env, "WLOG_APPENDER=CONSOLE", "WLOG_FILTER=com.freerdp.gdi:INFO")
	cmd.Stdout, cmd.Stderr = o, &o.stderr
	return nil
}

// 指纹只保存在本机, 同一地址和端口的不同账号共享信任. 重新确认的指纹覆盖旧记录.
func rdpPin(address, approved string) (string, error) {
	dir := filepath.Join(config.Dir(), "rdp-certificates")
	path := filepath.Join(dir, fmt.Sprintf("%x.sha256", sha256.Sum256([]byte(strings.ToLower(address)))))
	pin := strings.ToLower(strings.ReplaceAll(approved, ":", ""))
	if approved != "" {
		if b, err := hex.DecodeString(pin); err != nil || len(b) != sha256.Size {
			return "", errors.New(locales.RdpCertificateChanged())
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(pin), 0o600); err != nil {
			return "", err
		}
		return pin, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	stored := string(data)
	if b, err := hex.DecodeString(stored); err != nil || len(b) != sha256.Size {
		return "", errors.New(locales.RdpCertificateChanged())
	}
	return stored, nil
}

var rdpThumbprint = regexp.MustCompile(`(?m)^\tThumbprint:[ \t]+((?:[[:xdigit:]]{2}:){31}[[:xdigit:]]{2})\r?$`)

func (o *rdpOutput) certificateError() error {
	if o.pinRejected() {
		return errors.New(locales.RdpCertificateChanged())
	}
	// 截断的输出可能缺少证书变更提示, 不能据此询问信任.
	if len(o.stdout) == rdpLogLimit || len(o.stderr) == rdpLogLimit {
		return nil
	}
	// 只识别 FreeRDP 明确报告的单个新服务器证书. 未知格式, 重定向和网关均不重试.
	if !o.pinned && bytes.Contains(o.stdout, []byte(" (RDP-Server):")) && bytes.Contains(o.stdout, []byte("The above X.509 certificate could not be verified")) {
		if matches := rdpThumbprint.FindAllSubmatch(o.stdout, 2); len(matches) == 1 {
			return &app.RDPCertificate{SHA256: string(matches[0][1])}
		}
	}
	return nil
}

// pinRejected tells whether FreeRDP refused the server certificate
// against the saved fingerprint.
func (o *rdpOutput) pinRejected() bool {
	return bytes.Contains(o.stdout, []byte("has changed!!!")) || bytes.Contains(o.stderr, []byte("VerifyX509Certificate failed"))
}

// 已保存的指纹与服务器不符时, 不带指纹再连一次, 读出服务器当前证书供用户重新确认.
// 读不到时返回 nil, 保留证书变更的错误.
func reprobeRDPCertificate(c rdpCommand, password string) error {
	ctx, cancel := context.WithTimeout(context.Background(), rdpProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.name, c.args...)
	cmd.Env = rdpEnv()
	var output rdpOutput
	if err := output.configure(cmd, password, ""); err != nil {
		return nil
	}
	_ = cmd.Run()
	var cert *app.RDPCertificate
	if errors.As(output.certificateError(), &cert) {
		return cert
	}
	return nil
}

func (o *rdpOutput) reported(code string) bool {
	return bytes.Contains(o.stderr, []byte(code)) || bytes.Contains(o.stdout, []byte(code))
}

// X11 退出码来自 XF_EXIT_CODE. Wayland 及部分传输错误只能从 FreeRDP 的错误名称判断.
func (o *rdpOutput) passwordError(code int, late bool) error {
	switch {
	case o.reported("ERRCONNECT_ACCOUNT_"), o.reported("ERRCONNECT_PASSWORD_"),
		o.reported("ERRCONNECT_LOGON_TYPE_NOT_GRANTED"), o.reported("ERRCONNECT_ACCESS_DENIED"),
		o.reported("ERRCONNECT_TLS_CONNECT_FAILED"):
		return nil
	case code == 132, code == 134, code == 154, o.reported("ERRCONNECT_AUTHENTICATION_FAILED"),
		o.reported("ERRCONNECT_LOGON_FAILURE"), o.reported("ERRCONNECT_WRONG_PASSWORD"):
		return app.ErrRDPAuthentication
	case code == 159, o.reported("ERRCONNECT_NO_OR_MISSING_CREDENTIALS"),
		code == 145 && !late, o.reported("freerdp_interruptible_get_line returned"):
		// 145 也可能是用户结束了会话. 只对启动阶段的取消提供重新输入的机会.
		return app.ErrRDPPasswordRequired
	}
	return nil
}

// 只处理明确的启动错误. 已建立会话后的用户注销或链路中断也可能返回非零退出码.
func (o *rdpOutput) loginFailed() bool {
	for _, code := range []string{
		"ERRCONNECT_LOGON_", "ERRCONNECT_AUTHENTICATION_FAILED", "ERRCONNECT_WRONG_PASSWORD",
		"ERRCONNECT_ACCOUNT_", "ERRCONNECT_PASSWORD_", "ERRCONNECT_ACCESS_DENIED",
		"ERRCONNECT_DNS_", "ERRCONNECT_CONNECT_FAILED", "ERRCONNECT_TLS_CONNECT_FAILED",
	} {
		if o.reported(code) {
			return true
		}
	}
	return false
}
