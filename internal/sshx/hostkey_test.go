package sshx

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func genTestPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return sshPub
}

func TestHostKeyChangedActions(t *testing.T) {
	dir := t.TempDir()
	khPath := filepath.Join(dir, "known_hosts")
	oldKey := genTestPublicKey(t)
	newKey := genTestPublicKey(t)
	otherKey := genTestPublicKey(t)

	host := "server.example.com:2222"
	otherHost := "other.example.com:22"
	remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 2222}

	initial := strings.Join([]string{
		"# preserved comment",
		knownhosts.Line([]string{knownhosts.Normalize(host)}, oldKey),
		knownhosts.Line([]string{knownhosts.Normalize(otherHost)}, otherKey),
	}, "\n") + "\n"
	if err := os.WriteFile(khPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	// 无交互回调时，仍应返回 HostKeyChangedError。
	cbNoAsk, err := hostKeyCallback(Options{KnownHosts: khPath})
	if err != nil {
		t.Fatal(err)
	}
	var changedErr *HostKeyChangedError
	if err := cbNoAsk(host, remote, newKey); !errors.As(err, &changedErr) {
		t.Fatalf("无回调时应返回 HostKeyChangedError，实际: %v", err)
	}

	// 1. 选择「取消」：拒绝连接，known_hosts 保持原样。
	var gotQ *HostKeyQuestion
	cbReject, err := hostKeyCallback(Options{
		KnownHosts: khPath,
		AskHostKey: func(q *HostKeyQuestion) {
			gotQ = q
			q.Reply(HostKeyReject)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cbReject(host, remote, newKey); !errors.Is(err, ErrHostKeyRejected) {
		t.Fatalf("取消时应返回 ErrHostKeyRejected，实际: %v", err)
	}
	if gotQ == nil || !gotQ.Changed || gotQ.Host != host ||
		gotQ.KeyType != newKey.Type() || gotQ.Fingerprint != ssh.FingerprintSHA256(newKey) ||
		gotQ.OldKeyType != oldKey.Type() || gotQ.OldFingerprint != ssh.FingerprintSHA256(oldKey) {
		t.Fatalf("弹窗问题内容不符: %+v", gotQ)
	}
	if data, _ := os.ReadFile(khPath); string(data) != initial {
		t.Fatalf("取消操作不应修改 known_hosts:\n%s", data)
	}

	// 2. 选择「仅允许本次」：本次允许连接，不修改 known_hosts，下次仍会提示不符。
	askCount := 0
	cbOnce, err := hostKeyCallback(Options{
		KnownHosts: khPath,
		AskHostKey: func(q *HostKeyQuestion) {
			askCount++
			q.Reply(HostKeyAllowOnce)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cbOnce(host, remote, newKey); err != nil {
		t.Fatalf("仅允许本次应放行连接，实际错误: %v", err)
	}
	if data, _ := os.ReadFile(khPath); string(data) != initial {
		t.Fatalf("仅允许本次不应修改 known_hosts:\n%s", data)
	}
	cbCheckAgain, err := hostKeyCallback(Options{
		KnownHosts: khPath,
		AskHostKey: func(q *HostKeyQuestion) {
			askCount++
			if !q.Changed {
				t.Errorf("再次连接应仍然提示密钥不符")
			}
			q.Reply(HostKeyReject)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cbCheckAgain(host, remote, newKey); !errors.Is(err, ErrHostKeyRejected) {
		t.Fatalf("仅允许本次后再次连接应再次校验，实际: %v", err)
	}
	if askCount != 2 {
		t.Fatalf("期望询问 2 次，实际 %d 次", askCount)
	}

	// 3. 选择「保存新密钥」：替换旧记录、保留注释与其他主机；下次新密钥直接放行，旧密钥被拒绝。
	cbSave, err := hostKeyCallback(Options{
		KnownHosts: khPath,
		AskHostKey: func(q *HostKeyQuestion) {
			q.Reply(HostKeySave)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cbSave(host, remote, newKey); err != nil {
		t.Fatalf("保存新密钥失败: %v", err)
	}

	savedBytes, err := os.ReadFile(khPath)
	if err != nil {
		t.Fatal(err)
	}
	savedText := string(savedBytes)
	if !strings.Contains(savedText, "# preserved comment") {
		t.Errorf("应保留注释行:\n%s", savedText)
	}
	if !strings.Contains(savedText, knownhosts.Line([]string{knownhosts.Normalize(otherHost)}, otherKey)) {
		t.Errorf("应保留其他主机记录:\n%s", savedText)
	}
	if strings.Contains(savedText, knownhosts.Line([]string{knownhosts.Normalize(host)}, oldKey)) {
		t.Errorf("旧密钥记录应已被移除:\n%s", savedText)
	}

	// 重新加载 known_hosts：新密钥直接通过且不再弹窗；旧密钥触发变更；其他主机正常通过。
	cbAfter, err := hostKeyCallback(Options{
		KnownHosts: khPath,
		AskHostKey: func(q *HostKeyQuestion) {
			t.Fatalf("已保存的新密钥不应再次弹窗: %+v", q)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cbAfter(host, remote, newKey); err != nil {
		t.Fatalf("保存后校验新密钥应通过，实际: %v", err)
	}
	if err := cbAfter(otherHost, &net.TCPAddr{IP: net.ParseIP("192.0.2.20"), Port: 22}, otherKey); err != nil {
		t.Fatalf("其他主机校验应继续通过，实际: %v", err)
	}
	cbOldAgain, err := hostKeyCallback(Options{KnownHosts: khPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := cbOldAgain(host, remote, oldKey); !errors.As(err, &changedErr) {
		t.Fatalf("旧密钥应已失效并报错，实际: %v", err)
	}
}

func TestHostKeyReplaceSpecialFormats(t *testing.T) {
	t.Run("comma-separated multi-host line keeps sibling host", func(t *testing.T) {
		dir := t.TempDir()
		khPath := filepath.Join(dir, "known_hosts")
		oldKey := genTestPublicKey(t)
		newKey := genTestPublicKey(t)

		line := knownhosts.Line([]string{"a.example.com", "b.example.com"}, oldKey) + "\n"
		if err := os.WriteFile(khPath, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		cb, err := hostKeyCallback(Options{
			KnownHosts: khPath,
			AskHostKey: func(q *HostKeyQuestion) { q.Reply(HostKeySave) },
		})
		if err != nil {
			t.Fatal(err)
		}
		remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 22}
		if err := cb("a.example.com:22", remote, newKey); err != nil {
			t.Fatal(err)
		}
		// a.example.com 使用新密钥，b.example.com 仍保留旧密钥。
		check, err := knownhosts.New(khPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := check("a.example.com:22", remote, newKey); err != nil {
			t.Fatalf("a.example.com 新密钥未生效: %v", err)
		}
		if err := check("a.example.com:22", remote, oldKey); err == nil {
			t.Fatalf("a.example.com 旧密钥应被移除")
		}
		if err := check("b.example.com:22", remote, oldKey); err != nil {
			t.Fatalf("b.example.com 原有记录不应被破坏: %v", err)
		}
	})

	t.Run("hashed hostname entry is replaced", func(t *testing.T) {
		dir := t.TempDir()
		khPath := filepath.Join(dir, "known_hosts")
		oldKey := genTestPublicKey(t)
		newKey := genTestPublicKey(t)

		hashed := knownhosts.HashHostname("hashed.example.com")
		line := knownhosts.Line([]string{hashed}, oldKey) + "\n"
		if err := os.WriteFile(khPath, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		cb, err := hostKeyCallback(Options{
			KnownHosts: khPath,
			AskHostKey: func(q *HostKeyQuestion) { q.Reply(HostKeySave) },
		})
		if err != nil {
			t.Fatal(err)
		}
		remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.2"), Port: 22}
		if err := cb("hashed.example.com:22", remote, newKey); err != nil {
			t.Fatal(err)
		}
		check, err := knownhosts.New(khPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := check("hashed.example.com:22", remote, newKey); err != nil {
			t.Fatalf("替换 hashed 记录后新密钥应通过: %v", err)
		}
		if err := check("hashed.example.com:22", remote, oldKey); err == nil {
			t.Fatalf("旧的 hashed 记录应已被删除")
		}
	})

	t.Run("revoked key is never bypassed", func(t *testing.T) {
		dir := t.TempDir()
		khPath := filepath.Join(dir, "known_hosts")
		revokedKey := genTestPublicKey(t)

		line := "@revoked * " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(revokedKey))) + "\n"
		if err := os.WriteFile(khPath, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		cb, err := hostKeyCallback(Options{
			KnownHosts: khPath,
			AskHostKey: func(q *HostKeyQuestion) {
				t.Fatalf("已吊销的密钥不应触发信任弹窗")
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.3"), Port: 22}
		var revErr *knownhosts.RevokedError
		if err := cb("revoked.example.com:22", remote, revokedKey); !errors.As(err, &revErr) {
			t.Fatalf("已吊销密钥应返回 RevokedError，实际: %v", err)
		}
	})

	t.Run("first connection supports legacy Answer channel", func(t *testing.T) {
		dir := t.TempDir()
		khPath := filepath.Join(dir, "known_hosts")
		key := genTestPublicKey(t)
		cb, err := hostKeyCallback(Options{
			KnownHosts: khPath,
			AskHostKey: func(q *HostKeyQuestion) {
				if q.Changed {
					t.Errorf("首次连接 Changed 应为 false")
				}
				q.Answer <- true
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.4"), Port: 22}
		if err := cb("first.example.com:22", remote, key); err != nil {
			t.Fatal(err)
		}
		check, err := knownhosts.New(khPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := check("first.example.com:22", remote, key); err != nil {
			t.Fatalf("首次通过 Answer 信任后应已写入 known_hosts: %v", err)
		}
	})
}
