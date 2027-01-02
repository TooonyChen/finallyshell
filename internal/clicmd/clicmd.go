// Package clicmd puts the finallyshell command that the app ships with in
// the user's PATH, and takes it out again. The command stays in the app,
// so that an update of the app updates it: macOS and Linux get a symbolic
// link to it, and Windows its folder in the user's PATH.
package clicmd

import (
	"errors"
	"fmt"
)

var (
	// ErrTaken is another program with the command's name, which Install
	// does not replace nor Remove delete.
	ErrTaken = errors.New("another file is there")
	// ErrMoved is the app running from a place that does not last, as a
	// disk image or where macOS runs a downloaded app that was not moved.
	ErrMoved = errors.New("the app runs from a temporary place")
	// ErrCanceled is the user not giving their password.
	ErrCanceled = errors.New("canceled")
)

// PathError is an error about the file at Path.
type PathError struct {
	Path string
	Err  error
}

func (e *PathError) Error() string { return fmt.Sprintf("%s: %v", e.Path, e.Err) }
func (e *PathError) Unwrap() error { return e.Err }

// Status is whether the command is installed.
type Status struct {
	Installed bool
	// Path is where it is, or would be: the link, or the folder in PATH.
	Path string
	// OffPath is set when the folder of Path does not look to be in PATH,
	// as ~/.local/bin on some systems.
	OffPath bool
}
