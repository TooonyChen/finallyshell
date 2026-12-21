// Package sshx connects to SSH servers: it logs in, checks host keys
// against the app's known_hosts file, and opens the interactive shell the
// terminal shows.
package sshx

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"finallyshell/internal/config"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Errors that say what went wrong, for the app to put in the user's words.
var (
	ErrHostKeyRejected = errors.New("host key rejected")
	ErrHostKeyTimeout  = errors.New("timed out waiting for the host key to be confirmed")
	ErrNeedPassphrase  = errors.New("the private key needs a passphrase")
	ErrNoAuth          = errors.New("no authentication method")
)

// HostKeyChangedError is a host whose key is not the one known_hosts has.
type HostKeyChangedError struct {
	Fingerprint string
	File        string
}

func (e *HostKeyChangedError) Error() string {
	return fmt.Sprintf("host key changed (%s); remove the old entry from %s if the server was reinstalled", e.Fingerprint, e.File)
}

// KeyFileError is a private key that could not be read (Parse false) or
// parsed (Parse true).
type KeyFileError struct {
	Parse bool
	Err   error
}

func (e *KeyFileError) Error() string { return "private key: " + e.Err.Error() }
func (e *KeyFileError) Unwrap() error { return e.Err }

// HostKeyAction 表示用户对未知或与记录不符的主机密钥的处理选择。
type HostKeyAction int

const (
	// HostKeyReject 拒绝该主机密钥并取消连接。
	HostKeyReject HostKeyAction = iota
	// HostKeyAllowOnce 仅允许本次连接，不修改 known_hosts 文件。
	HostKeyAllowOnce
	// HostKeySave 保存新密钥到 known_hosts（如有旧记录则替换）并继续连接。
	HostKeySave
)

// HostKeyQuestion asks the user how to handle a host key that is unknown
// or does not match the saved known_hosts record. The connecting goroutine
// waits for one value on Decision or Answer.
type HostKeyQuestion struct {
	Host           string
	KeyType        string
	Fingerprint    string
	Changed        bool   // 为 true 表示主机密钥与 known_hosts 中已有记录不符
	OldKeyType     string // 旧记录的密钥类型（Changed 为 true 时填充）
	OldFingerprint string // 旧记录的 SHA256 指纹（Changed 为 true 时填充）
	KnownHostsFile string // known_hosts 文件路径
	Answer         chan bool
	Decision       chan HostKeyAction
}

// Reply 向等待中的连接协程发送用户的决策，重复调用不会阻塞。
func (q *HostKeyQuestion) Reply(action HostKeyAction) {
	if q == nil {
		return
	}
	if q.Decision != nil {
		select {
		case q.Decision <- action:
		default:
		}
		return
	}
	if q.Answer != nil {
		select {
		case q.Answer <- action == HostKeySave:
		default:
		}
	}
}

// Options is what Dial needs besides the host.
type Options struct {
	Password   string
	Passphrase string
	// Key is the private key of a host that logs in with one of the key
	// manager's (config.Host.UsesManagedKey), as the credential store
	// keeps it, with Passphrase its passphrase: nil when this device does
	// not have it. A host with a key file reads its file instead.
	Key []byte
	// AskHostKey shows q and returns at once; the answer comes on q.Answer.
	AskHostKey func(q *HostKeyQuestion)
	// KnownHosts is the known_hosts file: <config dir>/known_hosts when
	// empty.
	KnownHosts string

	// ProxyPassword is the password of the host's SOCKS5 or HTTP proxy,
	// for the proxy's user (see proxy.go).
	ProxyPassword string
	// Jump is the jump host of a host whose proxy is one, with what
	// logging in to it takes, its own jump host included.
	Jump *Hop

	// Agent is the address of the SSH agent a host that logs in with one
	// (config.AuthAgent) uses: "" for the default, DefaultAgentAddr.
	Agent string

	// KeepAlive is the keepalive Dial starts on the client it returns,
	// and on the client of each jump host on the way, whose own is not
	// used: each runs as long as its client is open (see KeepAlive).
	KeepAlive KeepAliveConfig
}

var knownHostsMu sync.Mutex

func hostKeyCallback(opts Options) (ssh.HostKeyCallback, error) {
	path := opts.KnownHosts
	if path == "" {
		path = filepath.Join(config.Dir(), "known_hosts")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	check, err := knownhosts.New(path)
	if err != nil {
		return nil, err
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := check(hostname, remote, key)
		var keyErr *knownhosts.KeyError
		if err == nil || !errors.As(err, &keyErr) {
			return err
		}
		changed := len(keyErr.Want) > 0
		if opts.AskHostKey == nil {
			if changed {
				return &HostKeyChangedError{Fingerprint: ssh.FingerprintSHA256(key), File: path}
			}
			return ErrHostKeyRejected
		}
		q := &HostKeyQuestion{
			Host:           hostname,
			KeyType:        key.Type(),
			Fingerprint:    ssh.FingerprintSHA256(key),
			Changed:        changed,
			KnownHostsFile: path,
			Answer:         make(chan bool, 1),
			Decision:       make(chan HostKeyAction, 1),
		}
		if changed {
			q.OldKeyType, q.OldFingerprint = summarizeKnownKeys(keyErr.Want)
		}
		opts.AskHostKey(q)
		var action HostKeyAction
		select {
		case action = <-q.Decision:
		case ok := <-q.Answer:
			if ok {
				action = HostKeySave
			} else {
				action = HostKeyReject
			}
		case <-time.After(5 * time.Minute):
			return ErrHostKeyTimeout
		}
		switch action {
		case HostKeyAllowOnce:
			return nil
		case HostKeySave:
			if changed {
				return replaceKnownHostKey(path, hostname, remote, key)
			}
			return appendKnownHostKey(path, hostname, key)
		default:
			return ErrHostKeyRejected
		}
	}, nil
}

// summarizeKnownKeys 从 knownhosts.KeyError.Want 中提取去重后的旧密钥类型与指纹。
func summarizeKnownKeys(want []knownhosts.KnownKey) (keyType, fingerprint string) {
	var types, fps []string
	seenType := make(map[string]bool)
	seenFP := make(map[string]bool)
	for _, w := range want {
		if w.Key == nil {
			continue
		}
		if t := w.Key.Type(); !seenType[t] {
			seenType[t] = true
			types = append(types, t)
		}
		if fp := ssh.FingerprintSHA256(w.Key); !seenFP[fp] {
			seenFP[fp] = true
			fps = append(fps, fp)
		}
	}
	return strings.Join(types, ", "), strings.Join(fps, "\n")
}

// appendKnownHostKey 将首次信任的主机密钥追加写入 known_hosts。
func appendKnownHostKey(path, hostname string, key ssh.PublicKey) error {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = fmt.Fprintln(out, knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key))
	return err
}

// replaceKnownHostKey 在锁保护下重新定位 known_hosts 中与当前主机冲突的旧记录，
// 移除或缩减旧条目后写入新密钥，并以原子替换方式落盘。
func replaceKnownHostKey(path, hostname string, remote net.Addr, key ssh.PublicKey) error {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()

	conflictLines := make(map[int]bool)
	if freshCheck, err := knownhosts.New(path); err == nil {
		err = freshCheck(hostname, remote, key)
		if err == nil {
			// 等待用户确认期间，该新密钥已被其他会话保存。
			return nil
		}
		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) {
			return err
		}
		for _, w := range keyErr.Want {
			if w.Line > 0 {
				conflictLines[w.Line] = true
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	var kept []string
	if f, err := os.Open(path); err == nil {
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			line := scanner.Text()
			if !conflictLines[lineNum] {
				kept = append(kept, line)
				continue
			}
			if updated, keep := stripHostFromKnownHostsLine(line, hostname, remote); keep {
				kept = append(kept, updated)
			}
		}
		scanErr := scanner.Err()
		f.Close()
		if scanErr != nil {
			return scanErr
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	kept = append(kept, knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key))
	data := []byte(strings.Join(kept, "\n") + "\n")
	return writeFileAtomic(path, data)
}

// stripHostFromKnownHostsLine 处理 known_hosts 中的一条冲突记录：
// - 保留 @cert-authority / @revoked 与通配符规则，避免误删证书或影响其他主机；
// - 多主机逗号列表仅剔除当前主机，保留其余主机；
// - 单主机或哈希主机（|1|...）直接删除整行。
func stripHostFromKnownHostsLine(line, hostname string, remote net.Addr) (string, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return line, true
	}
	lead := line[:len(line)-len(trimmed)]
	sep := strings.IndexAny(trimmed, " \t")
	if sep < 0 {
		return line, true
	}
	first := trimmed[:sep]
	if first == "@cert-authority" || first == "@revoked" {
		return line, true
	}
	rest := trimmed[sep:]

	if strings.Contains(first, ",") {
		target := knownhosts.Normalize(hostname)
		if hostname == "" && remote != nil {
			target = knownhosts.Normalize(remote.String())
		}
		var remain []string
		for _, tok := range strings.Split(first, ",") {
			if tok == "" {
				continue
			}
			if !strings.HasPrefix(tok, "!") && !strings.ContainsAny(tok, "*?") && knownhosts.Normalize(tok) == target {
				continue
			}
			remain = append(remain, tok)
		}
		if len(remain) == 0 {
			return "", false
		}
		return lead + strings.Join(remain, ",") + rest, true
	}

	// 单主机模式：保留通配符记录，删除精确主机或 hashed host（|1|...）记录。
	if !strings.HasPrefix(first, "|") && strings.ContainsAny(first, "*?") {
		return line, true
	}
	return "", false
}

// writeFileAtomic 将数据写入同目录临时文件（0600 权限）并原子替换目标路径。
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// authMethods are the ways h logs in. With an agent, the agent's
// connection is open until the caller closes the agentLogin's.
func authMethods(h *config.Host, opts Options) ([]ssh.AuthMethod, *agentLogin, error) {
	if h.Auth == config.AuthAgent {
		method, login, err := agentAuth(opts.Agent)
		if err != nil {
			return nil, nil, err
		}
		return []ssh.AuthMethod{method}, login, nil
	}
	var methods []ssh.AuthMethod
	if h.Auth == config.AuthKey {
		var data []byte
		if h.UsesManagedKey() {
			if opts.Key == nil {
				return nil, nil, ErrKeyMissing
			}
			data = opts.Key
		} else {
			var err error
			if data, err = os.ReadFile(ExpandHome(h.KeyPath)); err != nil {
				return nil, nil, &KeyFileError{Err: err}
			}
		}
		signer, err := ssh.ParsePrivateKey(data)
		var missing *ssh.PassphraseMissingError
		if errors.As(err, &missing) {
			if opts.Passphrase == "" {
				return nil, nil, ErrNeedPassphrase
			}
			signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(opts.Passphrase))
		}
		if err != nil {
			return nil, nil, &KeyFileError{Parse: true, Err: err}
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if opts.Password != "" {
		pw := opts.Password
		methods = append(methods, ssh.Password(pw),
			// Many servers only offer keyboard-interactive for passwords.
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = pw
				}
				return answers, nil
			}))
	}
	if len(methods) == 0 {
		return nil, nil, ErrNoAuth
	}
	return methods, nil, nil
}

// Dial connects and logs in to h, through its proxy or jump host if it
// has one (see proxy.go), and starts opts.KeepAlive on the connection.
//
// A host that logs in with an SSH agent keeps the agent's connection open
// until it is logged in, and no longer. Its errors are *AgentError: the
// agent missing, without keys, not signing, or every key refused.
func Dial(h *config.Host, opts Options) (*ssh.Client, error) {
	auth, agentLogin, err := authMethods(h, opts)
	if err != nil {
		return nil, err
	}
	if agentLogin != nil {
		defer agentLogin.conn.Close()
	}
	hk, err := hostKeyCallback(opts)
	if err != nil {
		return nil, err
	}
	// Timeout is the TCP connection's: logging in has none, as an agent
	// may wait for the user to approve each signature.
	cfg := &ssh.ClientConfig{User: h.User, Auth: auth, HostKeyCallback: hk, Timeout: 15 * time.Second}
	client, err := dialRoute(h, opts, cfg)
	if agentLogin != nil {
		err = agentLogin.refused(err)
	}
	if err == nil && opts.KeepAlive.Interval > 0 {
		go KeepAlive(context.Background(), client, opts.KeepAlive)
	}
	return client, err
}

// Shell is an interactive shell on an SSH connection, which the terminal
// view reads and writes.
type Shell struct {
	sess   *ssh.Session
	stdin  io.WriteCloser
	stdout io.Reader
}

// PTY is the pseudo-terminal a shell runs in.
type PTY struct {
	// Term is its type, the shell's TERM: config.DefaultTermType when
	// empty.
	Term string
	// Erase is the character the terminal's Backspace sends, which the
	// server's line editing then erases with (VERASE): DEL (0x7f) when 0.
	Erase byte
}

// OpenShell starts a login shell in a pseudo-terminal as pty says.
func OpenShell(client *ssh.Client, pty PTY) (*Shell, error) {
	term, erase := pty.Term, pty.Erase
	if term == "" {
		term = config.DefaultTermType
	}
	if erase == 0 {
		erase = 0x7f
	}
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		sess.Close()
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		sess.Close()
		return nil, err
	}
	sess.Stderr = sess.Stdout
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.VERASE: uint32(erase), ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400}
	if err := sess.RequestPty(term, 24, 80, modes); err != nil {
		sess.Close()
		return nil, err
	}
	sess.Setenv("COLORTERM", "truecolor") // most servers refuse it; harmless
	if err := sess.Shell(); err != nil {
		sess.Close()
		return nil, err
	}
	return &Shell{sess: sess, stdin: stdin, stdout: stdout}, nil
}

func (s *Shell) Read(p []byte) (int, error)  { return s.stdout.Read(p) }
func (s *Shell) Write(p []byte) (int, error) { return s.stdin.Write(p) }
func (s *Shell) Close() error                { return s.sess.Close() }

// Resize is called by the terminal view as its size in cells changes.
func (s *Shell) Resize(cols, rows int) error { return s.sess.WindowChange(rows, cols) }

// Classify names the network failure behind a Dial error, for errors
// that are not this package's: "auth", "refused", "timeout", "nohost", or
// "" for any other.
func Classify(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "unable to authenticate"):
		return "auth"
	case strings.Contains(msg, "connection refused"):
		return "refused"
	case strings.Contains(msg, "i/o timeout"):
		return "timeout"
	case strings.Contains(msg, "no such host"):
		return "nohost"
	}
	return ""
}

// ExpandHome replaces a leading ~ with the user's home directory.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}
