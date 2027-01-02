package clicmd

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strings"
)

// linkPath is in /usr/local/bin, which macOS has in PATH for everyone,
// whether the folder is there or not.
func linkPath() string { return "/usr/local/bin/finallyshell" }

func wasOurs(to string) bool {
	return hasSuffixPath(to, "/Finallyshell.app/Contents/Resources/bin/finallyshell")
}

// temporary tells whether the app runs from a disk image, or from where
// macOS runs an app opened where it was downloaded (App Translocation).
func temporary(target string) bool {
	return strings.Contains(target, "/AppTranslocation/") || strings.HasPrefix(target, "/Volumes/")
}

// The folder is the administrator's on most Macs: the system then asks
// for the password. The paths are arguments of the script, never part of
// it, and the shell gets them quoted.
const (
	linkScript = `on run argv
do shell script "mkdir -p /usr/local/bin && ln -sfn " & quoted form of (item 1 of argv) & " " & quoted form of (item 2 of argv) with administrator privileges
end run`
	deleteScript = `on run argv
do shell script "rm -f " & quoted form of (item 1 of argv) with administrator privileges
end run`
)

func makeLink(link, target string, replace bool) error {
	err := replaceLink(link, target, replace)
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	return asAdministrator(linkScript, target, link)
}

func deleteLink(link string) error {
	err := os.Remove(link)
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	return asAdministrator(deleteScript, link)
}

func asAdministrator(script string, args ...string) error {
	out, err := exec.Command("/usr/bin/osascript", append([]string{"-e", script}, args...)...).CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if strings.Contains(msg, "-128") { // userCanceledErr
		return ErrCanceled
	}
	return errors.New(msg)
}
