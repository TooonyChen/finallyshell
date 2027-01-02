package clicmd

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// StatusOf tells whether the folder of the command target is in the
// user's PATH.
func StatusOf(target string) Status {
	dir := filepath.Dir(target)
	path, _, err := userPath()
	return Status{Installed: err == nil && hasDir(path, dir), Path: dir}
}

// Install adds the folder of the command target to the user's PATH,
// which terminals opened from then on have.
func Install(target string) error {
	if _, err := os.Stat(target); err != nil {
		return err
	}
	return changePath(func(path string) string { return addDir(path, filepath.Dir(target)) })
}

// Remove takes the folder out of the user's PATH.
func Remove(target string) error {
	return changePath(func(path string) string { return removeDir(path, filepath.Dir(target)) })
}

// userPath is the user's PATH as it is kept, its variables not expanded,
// and the type of the value: a missing one is empty.
func userPath() (string, uint32, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE)
	if err != nil {
		return "", 0, err
	}
	defer k.Close()
	path, typ, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return "", registry.EXPAND_SZ, nil
	}
	return path, typ, err
}

func changePath(change func(string) string) error {
	path, typ, err := userPath()
	if err != nil {
		return err // never written over when it cannot be read
	}
	to := change(path)
	if to == path {
		return nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if typ == registry.EXPAND_SZ {
		err = k.SetExpandStringValue("Path", to)
	} else {
		err = k.SetStringValue("Path", to)
	}
	if err != nil {
		return err
	}
	tellEnvironmentChanged()
	return nil
}

// tellEnvironmentChanged has Explorer read the variables again, for the
// programs it starts next.
func tellEnvironmentChanged() {
	const (
		broadcast       = 0xffff // HWND_BROADCAST
		settingChange   = 0x001a // WM_SETTINGCHANGE
		abortIfHung     = 0x0002 // SMTO_ABORTIFHUNG
		timeoutInMillis = 2000
	)
	name, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		broadcast, settingChange, 0, uintptr(unsafe.Pointer(name)), abortIfHung, timeoutInMillis, 0)
}
