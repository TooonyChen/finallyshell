//go:build !windows

package clicmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// linkAt tells what is at link: ours, a link to target or to the command
// of a copy of the app that was there before, or taken by another file.
func linkAt(link, target string) (ours, current bool, err error) {
	info, err := os.Lstat(link)
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return false, false, &PathError{link, ErrTaken}
	}
	to, err := os.Readlink(link)
	if err != nil {
		return false, false, err
	}
	if to == target {
		return true, true, nil
	}
	if wasOurs(to) {
		return true, false, nil
	}
	return false, false, &PathError{link, ErrTaken}
}

// StatusOf tells whether the command target is installed.
func StatusOf(target string) Status {
	link := linkPath()
	_, current, _ := linkAt(link, target)
	return Status{Installed: current, Path: link, OffPath: !inPath(filepath.Dir(link))}
}

// Install links the command target into PATH.
func Install(target string) error {
	if temporary(target) {
		return ErrMoved
	}
	if _, err := os.Stat(target); err != nil {
		return err
	}
	link := linkPath()
	ours, current, err := linkAt(link, target)
	if err != nil || current {
		return err
	}
	return makeLink(link, target, ours)
}

// Remove deletes the link to target that Install made.
func Remove(target string) error {
	link := linkPath()
	ours, _, err := linkAt(link, target)
	if err != nil || !ours {
		return err
	}
	return deleteLink(link)
}

// replaceLink makes link point to target, in place of the one there when
// replace is set.
func replaceLink(link, target string, replace bool) error {
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	if replace {
		if err := os.Remove(link); err != nil {
			return err
		}
	}
	return os.Symlink(target, link)
}

// hasSuffixPath tells whether path ends with suffix, the command's place
// in a copy of the app, wherever that is.
func hasSuffixPath(path, suffix string) bool {
	return strings.HasSuffix(filepath.ToSlash(path), suffix)
}

func inPath(dir string) bool {
	return slices.Contains(filepath.SplitList(os.Getenv("PATH")), dir)
}
