//go:build mygo

package main

import "github.com/egoist/mygo/plugins/terminal"

func probeTerminal(shell *closeShell) (testedTerminal, func([]byte), error) {
	p, err := terminal.New(terminal.Options{Conn: shell})
	if err != nil {
		return nil, nil, err
	}
	return p, p.Send, nil
}
