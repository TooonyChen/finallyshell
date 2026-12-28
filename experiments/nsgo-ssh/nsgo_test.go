//go:build !mygo

package main

import "github.com/nsgo-dev/nsgo/base/terminal"

func probeTerminal(shell *closeShell) (testedTerminal, func([]byte), error) {
	p, err := terminal.New(terminal.Options{Conn: shell})
	if err != nil {
		return nil, nil, err
	}
	return p, func(b []byte) { p.Send(b) }, nil
}
