//go:build linux

// ssh-fixture serves real shell PTYs over SSH on loopback for the Linux
// experiment. It exists for unprivileged test hosts where sshd cannot
// write login records. It is not part of either desktop executable.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"
)

func main() {
	port := flag.Int("port", 39035, "loopback port")
	host := flag.String("host-key", "", "fixture host private key")
	auth := flag.String("authorized-key", "", "disposable fixture client public key")
	flag.Parse()
	if *host == "" || *auth == "" || *port < 1 || *port > 65535 {
		log.Fatal("-host-key, -authorized-key and a valid -port are required")
	}
	raw, err := os.ReadFile(*host)
	if err != nil {
		log.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		log.Fatal(err)
	}
	raw, err = os.ReadFile(*auth)
	if err != nil {
		log.Fatal(err)
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey(raw)
	if err != nil {
		log.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, offered ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() == "fixture" && bytes.Equal(key.Marshal(), offered.Marshal()) {
			return nil, nil
		}
		return nil, fmt.Errorf("fixture public key rejected")
	}}
	cfg.AddHostKey(signer)
	dir, err := os.MkdirTemp("", "finally-ssh-fixture-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("SSH shell fixture listening on %s", ln.Addr())
	for {
		tcp, err := ln.Accept()
		if err != nil {
			log.Print(err)
			return
		}
		go func() {
			defer tcp.Close()
			server, channels, requests, err := ssh.NewServerConn(tcp, cfg)
			if err != nil {
				return
			}
			defer server.Close()
			go ssh.DiscardRequests(requests)
			for c := range channels {
				if c.ChannelType() != "session" {
					_ = c.Reject(ssh.UnknownChannelType, "fixture sessions only")
					continue
				}
				if ch, reqs, err := c.Accept(); err == nil {
					go serve(ch, reqs, dir)
				}
			}
		}()
	}
}

type size struct{ cols, rows uint32 }

func (s size) win() *pty.Winsize {
	return &pty.Winsize{Cols: uint16(min(1000, max(1, s.cols))), Rows: uint16(min(1000, max(1, s.rows)))}
}

func serve(ch ssh.Channel, reqs <-chan *ssh.Request, dir string) {
	defer ch.Close()
	dim := size{80, 24}
	var pt *os.File
	var over sync.Once
	end := func() { over.Do(func() { _ = pt.Close() }) }
	defer func() {
		if pt != nil {
			end()
		}
	}()
	for r := range reqs {
		ok := false
		switch r.Type {
		case "pty-req":
			var req struct {
				Term       string
				Cols, Rows uint32
				W, H       uint32
				Modes      string
			}
			if pt == nil && ssh.Unmarshal(r.Payload, &req) == nil {
				dim, ok = size{req.Cols, req.Rows}, true
			}
		case "window-change":
			var req struct{ Cols, Rows, W, H uint32 }
			if ssh.Unmarshal(r.Payload, &req) == nil {
				dim, ok = size{req.Cols, req.Rows}, true
				if pt != nil {
					ok = pty.Setsize(pt, dim.win()) == nil
				}
			}
		case "shell":
			if pt != nil {
				break
			}
			cmd := exec.Command("/bin/sh", "-i")
			cmd.Dir = dir
			cmd.Env = []string{"PATH=/usr/bin:/bin", "TERM=xterm-256color", "LANG=C.UTF-8", "HOME=" + filepath.Clean(dir), "PS1=fixture$ "}
			file, err := pty.StartWithSize(cmd, dim.win())
			if err != nil {
				log.Printf("start fixture shell: %v", err)
				break
			}
			pt, ok = file, true
			go func() { _, _ = io.Copy(file, ch); end() }()
			go func() {
				_, _ = io.Copy(ch, file)
				_ = cmd.Wait()
				_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{0}))
				_ = ch.Close()
			}()
		}
		_ = r.Reply(ok, nil)
	}
}
