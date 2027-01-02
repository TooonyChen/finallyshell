package clicmd

import "strings"

// The list of folders in a Windows PATH, apart from the registry so that
// every system tests it: the other entries stay as they are, whatever
// they hold.

// sameDir compares two folders of PATH as Windows does, without regard to
// case, quotes or a backslash at the end.
func sameDir(a, b string) bool {
	clean := func(s string) string { return strings.TrimRight(strings.Trim(strings.TrimSpace(s), `"`), `\/`) }
	return strings.EqualFold(clean(a), clean(b))
}

func hasDir(path, dir string) bool {
	for _, d := range strings.Split(path, ";") {
		if sameDir(d, dir) {
			return true
		}
	}
	return false
}

func addDir(path, dir string) string {
	switch {
	case hasDir(path, dir):
		return path
	case path == "" || strings.HasSuffix(path, ";"):
		return path + dir
	}
	return path + ";" + dir
}

func removeDir(path, dir string) string {
	if !hasDir(path, dir) {
		return path
	}
	var keep []string
	for _, d := range strings.Split(path, ";") {
		if !sameDir(d, dir) {
			keep = append(keep, d)
		}
	}
	return strings.Join(keep, ";")
}
