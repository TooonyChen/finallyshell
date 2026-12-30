package sshx

import (
	"context"
	"net"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

// KeepAliveConfig is how a connection is kept alive while it is quiet,
// as OpenSSH's ServerAliveInterval and ServerAliveCountMax do. The zero
// value sends none.
type KeepAliveConfig struct {
	// Interval is the time between keepalives; 0 sends none.
	Interval time.Duration
	// Timeout is how long each one waits for its answer before it counts
	// as missed: Interval when 0.
	Timeout time.Duration
	// MaxMissed is how many missed in a row close the connection: 3 when
	// 0.
	MaxMissed int

	received *atomic.Bool // set by Dial, separate for each hop
}

// A successful read is evidence that the peer is still sending data.
// Writes can succeed locally even after the connection has gone quiet.
type keepAliveConn struct {
	net.Conn
	received *atomic.Bool
}

func (c keepAliveConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.received.Store(true)
	}
	return n, err
}

// KeepAlive sends a keepalive@openssh.com request on client every
// interval until ctx ends or client closes. Any answer, success or
// failure, says the server is there. On connections opened by Dial,
// receiving data also clears the missed count. After MaxMissed timeouts
// in a row with no traffic from the server, it closes client.
//
// The traffic also keeps NAT routers, firewalls, proxies and jump hosts
// from dropping a connection that carries nothing for minutes, as one
// whose program prints nothing does.
func KeepAlive(ctx context.Context, client *ssh.Client, cfg KeepAliveConfig) {
	if cfg.Interval <= 0 {
		return
	}
	timeout, maxMissed := cfg.Timeout, cfg.MaxMissed
	if timeout <= 0 {
		timeout = cfg.Interval
	}
	if maxMissed <= 0 {
		maxMissed = 3
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		client.Wait() // the connection closed, by anyone
		cancel()
	}()

	tick := time.NewTicker(cfg.Interval)
	defer tick.Stop()
	// pending is the answer of the request sent last, while it has not
	// come: requests wait for their answers one at a time, so a new one
	// would only queue behind it.
	var pending chan error
	missed := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if pending == nil {
			if cfg.received != nil {
				cfg.received.Store(false)
			}
			pending = make(chan error, 1)
			go func(answer chan<- error) {
				_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
				answer <- err
			}(pending)
		}
		wait := time.NewTimer(timeout)
		select {
		case <-ctx.Done():
			wait.Stop()
			return
		case err := <-pending:
			wait.Stop()
			if err != nil { // closed
				return
			}
			pending, missed = nil, 0
		case <-wait.C:
			// Keep the same request pending. A download may still be
			// making progress while its keepalive reply is delayed.
			if cfg.received != nil && cfg.received.Swap(false) {
				missed = 0
				continue
			}
			if missed++; missed >= maxMissed {
				client.Close()
				return
			}
		}
	}
}
