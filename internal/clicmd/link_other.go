//go:build !windows && !darwin

package clicmd

import (
	"os"
	"path/filepath"
)

// linkPath is in ~/.local/bin, which most distributions have in PATH
// once it is there.
func linkPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin", "finallyshell")
}

func wasOurs(to string) bool { return hasSuffixPath(to, "/finallyshell/bin/finallyshell") }

func temporary(string) bool { return false }

func makeLink(link, target string, replace bool) error { return replaceLink(link, target, replace) }

func deleteLink(link string) error { return os.Remove(link) }
