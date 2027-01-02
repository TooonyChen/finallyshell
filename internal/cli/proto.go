// Package cli is the finallyshell command: a small program that lists the
// connections saved in the app and runs commands on their servers. It
// holds no credentials and makes no connection itself: it asks the
// running app over a Unix socket only the user can open, and the app logs
// in, once the user allows it there.
//
// main.go is the command (Main), server.go the app's side (Listen), and
// this file what both speak.
package cli

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"finallyshell/internal/config"
)

// Version is the protocol's: the app refuses a command of another.
const Version = 1

// The protocol is frames both ways: a type, the payload's length in four
// bytes, big endian, and the payload. The command sends one request
// first; the app ends its answer with one result.
const (
	frameRequest = 'q' // command: a Request, in JSON
	frameStdin   = 'i' // command: a piece of its stdin, empty at its end
	frameAck     = 'k' // app: the last piece of stdin is written, send the next
	frameStdout  = 'o' // app: the remote command's stdout
	frameStderr  = 'e' // app: the remote command's stderr
	frameNotice  = 'n' // app: what it waits for, a Notice
	frameResult  = 'r' // app: a Result, in JSON, the last frame
)

// maxFrame bounds a frame's payload, and chunk is the most either side
// puts in one of a stream's.
const (
	maxFrame = 16 << 20
	chunk    = 32 << 10
)

// The operations of a Request.
const (
	opHosts = "hosts"
	opExec  = "exec"
)

// Request is what a command asks of the app.
type Request struct {
	Version int    `json:"version"`
	Op      string `json:"op"`
	// Host is the connection exec runs Command on: its ID, or its name.
	Host    string `json:"host,omitempty"`
	Command string `json:"command,omitempty"`
}

// Host is a saved connection as the command lists it: nothing secret,
// and not the user's notes, which may hold secrets.
type Host struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	Auth    string `json:"auth"` // password, key or agent
}

// Code says why the app did not run a command.
type Code string

const (
	CodeVersion   Code = "version"   // the command is of another version than the app
	CodeNotFound  Code = "notFound"  // no such connection
	CodeAmbiguous Code = "ambiguous" // several connections of that name: Hosts
	CodeDenied    Code = "denied"    // the user said no
	CodeTimeout   Code = "timeout"   // the user did not answer
	CodeChanged   Code = "changed"   // the connection was edited while the user was asked
	CodeConnect   Code = "connect"   // connecting failed: Message
	CodeLost      Code = "lost"      // the connection ended before the command did
	CodeFailed    Code = "failed"    // anything else: Message
)

// Result ends the app's answer.
type Result struct {
	// Status is the remote command's exit status, when Code is "".
	Status  int    `json:"status"`
	Code    Code   `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Hosts   []Host `json:"hosts,omitempty"`
}

// Notice is what the app waits for before it goes on, for the command to
// tell.
type Notice string

const (
	NoticeApproval Notice = "approval" // the user to allow the command
	NoticeInput    Notice = "input"    // the user to enter a password or trust a host key
)

// SocketPath is where the app listens: in a folder of its own, which only
// the user can open, in the app's config folder.
func SocketPath() string { return filepath.Join(config.Dir(), "cli", "app.sock") }

func writeFrame(w io.Writer, typ byte, payload []byte) error {
	buf := make([]byte, 5+len(payload))
	buf[0] = typ
	binary.BigEndian.PutUint32(buf[1:], uint32(len(payload)))
	copy(buf[5:], payload)
	_, err := w.Write(buf)
	return err
}

func writeJSON(w io.Writer, typ byte, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFrame(w, typ, data)
}

func readFrame(r io.Reader) (typ byte, payload []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > maxFrame {
		return 0, nil, fmt.Errorf("a frame of %d bytes", n)
	}
	payload = make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return head[0], payload, nil
}
