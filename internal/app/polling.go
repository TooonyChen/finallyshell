package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// sessionPoll reads something of a session's server again and again,
// over its connection, while a view shows it: the Processes tab's list,
// and the next tabs that show the server as it changes. The view calls
// a.keepPolling as it is made; the poll starts then, or once the session
// connects, starts again on a new connection, and stops as the view goes,
// as the user goes to another tab or session, or when the session
// disconnects or its host allows no exec channels. One read runs at a
// time, the next every interval after the last ended, so a slow server is
// not asked again before it answered.
//
// Its zero value is stopped.
type sessionPoll struct {
	run *pollRun // while it polls
	// views counts the views that show it: two for a moment, as the panel
	// goes from a window to another.
	views int
}

// pollRun is one start of a poll, on one connection.
type pollRun struct {
	client *ssh.Client
	cancel context.CancelFunc
	wake   chan struct{} // reads at once, as after a change the user made
}

// pollRead reads once, on the poll's goroutine, and returns what to do
// with what it read on the UI thread; that is dropped when the poll has
// stopped or started again meanwhile.
type pollRead func(ctx context.Context, client *ssh.Client) (apply func())

// pollSet is the polls that run.
type pollSet map[*sessionPoll]bool

// keepPolling polls with read every interval while the view being made
// lasts, s is connected and its host allows exec channels: it starts p if
// it does not run, or runs on an older connection. newRead makes the read
// of each start, which may keep what it read between reads (as the CPU
// times for their deltas): a start has its own, as the one before may
// still be reading. on, when not nil, says whether the view wants it now.
func (a *App) keepPolling(p *sessionPoll, s *Session, every time.Duration, newRead func() pollRead, on func() bool) {
	p.views++
	a.follow(func() {
		if s.status != statusConnected || s.Host == nil || !execAllowed(s.Host) || on != nil && !on() {
			a.stopPoll(p)
			return
		}
		if p.run != nil && p.run.client != s.client {
			a.stopPoll(p)
		}
		if p.run == nil {
			a.startPoll(p, s.client, every, newRead())
		}
	})
	ui.OnCleanup(func() {
		if p.views--; p.views == 0 {
			a.stopPoll(p)
		}
	})
}

func (a *App) startPoll(p *sessionPoll, client *ssh.Client, every time.Duration, read pollRead) {
	ctx, cancel := context.WithCancel(context.Background())
	run := &pollRun{client: client, cancel: cancel, wake: make(chan struct{}, 1)}
	p.run = run
	if a.polls == nil {
		a.polls = pollSet{}
	}
	a.polls[p] = true
	go func() {
		for {
			apply := read(ctx, client)
			if ctx.Err() != nil {
				return
			}
			a.post(func() {
				if p.run == run && apply != nil {
					apply()
				}
			})
			select {
			case <-ctx.Done():
				return
			case <-run.wake:
			case <-time.After(every):
			}
		}
	}()
}

// pollNow makes p read at once, rather than at the end of its interval,
// when it runs.
func (p *sessionPoll) pollNow() {
	if p.run != nil {
		select {
		case p.run.wake <- struct{}{}:
		default:
		}
	}
}

func (a *App) stopPoll(p *sessionPoll) {
	if p.run != nil {
		p.run.cancel()
		p.run = nil
	}
	delete(a.polls, p)
}
