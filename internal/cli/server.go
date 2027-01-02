package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Handler answers a request on a goroutine of its own. ctx ends when the
// command goes away, or the server closes.
type Handler func(ctx context.Context, req Request, c *Conn) Result

// ErrRunning is Listen finding another copy of the app listening.
var ErrRunning = errors.New("another copy of the app is listening")

// Server is the app's side: it listens until Close.
type Server struct {
	ln     net.Listener
	handle Handler
	cancel context.CancelFunc
	ctx    context.Context
	wg     sync.WaitGroup
}

// Listen starts answering commands at the socket path, whose folder it
// makes the user's alone: that is what keeps other users out, on every
// system. On Windows the folder inherits the rights of the config
// folder, in the user's profile.
func Listen(path string, handle Handler) (*Server, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return nil, ErrRunning
	}
	// Left by a crash: nothing answers it.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	s := &Server{ln: ln, handle: handle}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.wg.Add(1)
	go s.accept()
	return s, nil
}

// Stop stops listening and ends the commands running, without waiting
// for them, as the UI thread stops it, which they may be waiting for.
func (s *Server) Stop() {
	s.cancel()
	s.ln.Close()
}

// Close is Stop, and waits until every command has ended.
func (s *Server) Close() {
	s.Stop()
	s.wg.Wait()
}

func (s *Server) accept() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			if s.ctx.Err() != nil {
				return
			}
			select { // out of files, say
			case <-time.After(100 * time.Millisecond):
				continue
			case <-s.ctx.Done():
				return
			}
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.serve(c)
		}()
	}
}

// requestTimeout is how long a command has to send its request.
const requestTimeout = 10 * time.Second

func (s *Server) serve(nc net.Conn) {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer nc.Close()
	defer stop()

	nc.SetReadDeadline(time.Now().Add(requestTimeout))
	typ, data, err := readFrame(nc)
	if err != nil || typ != frameRequest {
		return
	}
	nc.SetReadDeadline(time.Time{})
	var req Request
	c := &Conn{nc: nc, stdin: make(chan []byte, 1), ctx: ctx}
	if err := json.Unmarshal(data, &req); err != nil {
		c.result(Result{Code: CodeFailed, Message: "bad request"})
		return
	}
	if req.Version != Version {
		c.result(Result{Code: CodeVersion})
		return
	}

	// The reader never waits for the remote command, so that it always
	// hears of the command going away: the command sends a piece of stdin
	// only once the one before is written.
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		for {
			typ, data, err := readFrame(nc)
			if err != nil || typ != frameStdin {
				return
			}
			select {
			case c.stdin <- data:
			default:
				return // it did not wait
			}
		}
	}()
	res := s.handle(ctx, req, c)
	c.result(res)
}

// Conn is a command waiting for its answer, for a Handler.
type Conn struct {
	nc    net.Conn
	ctx   context.Context
	stdin chan []byte
	mu    sync.Mutex // the frames written
}

func (c *Conn) write(typ byte, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return writeFrame(c.nc, typ, data)
}

func (c *Conn) result(r Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	writeJSON(c.nc, frameResult, r) // it may have gone away
}

// Notify tells the command what the app waits for.
func (c *Conn) Notify(n Notice) { c.write(frameNotice, []byte(n)) }

// CopyStdin writes the command's stdin to w, and closes w at its end. It
// returns when it is over, w fails or the command goes away.
func (c *Conn) CopyStdin(w io.WriteCloser) {
	defer w.Close()
	for {
		select {
		case data := <-c.stdin:
			if len(data) == 0 {
				return
			}
			if _, err := w.Write(data); err != nil {
				return // the remote command reads no more: nor does the app
			}
			if c.write(frameAck, nil) != nil {
				return
			}
		case <-c.ctx.Done():
			return
		}
	}
}

// Stdout and Stderr write to those of the command.
func (c *Conn) Stdout() io.Writer { return &stream{c, frameStdout} }
func (c *Conn) Stderr() io.Writer { return &stream{c, frameStderr} }

type stream struct {
	c   *Conn
	typ byte
}

func (s *stream) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		part := p[:min(len(p), chunk)]
		if err := s.c.write(s.typ, part); err != nil {
			return n, fmt.Errorf("the command went away: %w", err)
		}
		n += len(part)
		p = p[len(part):]
	}
	return n, nil
}
