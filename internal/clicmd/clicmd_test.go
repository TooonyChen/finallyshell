package clicmd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInstall(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("it would change this computer")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	target := filepath.Join(home, "opt", "finallyshell", "bin", "finallyshell")
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755)
	link := filepath.Join(home, ".local", "bin", "finallyshell")

	if st := StatusOf(target); st.Installed || st.Path != link {
		t.Errorf("before: %+v", st)
	}
	for range 2 { // again changes nothing
		if err := Install(target); err != nil {
			t.Fatal(err)
		}
	}
	if st := StatusOf(target); !st.Installed {
		t.Errorf("after: %+v", st)
	}
	if err := Remove(target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}

	// A link of a copy of the app that was elsewhere is replaced.
	os.Symlink("/gone/finallyshell/bin/finallyshell", link)
	if err := Install(target); err != nil || !StatusOf(target).Installed {
		t.Errorf("over an old link: %v", err)
	}
	os.Remove(link)

	// Another program of the name is left alone.
	for _, make := range []func(){
		func() { os.WriteFile(link, []byte("mine"), 0o755) },
		func() { os.Symlink("/usr/bin/true", link) },
	} {
		os.Remove(link)
		make()
		if err := Install(target); !errors.Is(err, ErrTaken) {
			t.Errorf("Install: %v", err)
		}
		if err := Remove(target); !errors.Is(err, ErrTaken) {
			t.Errorf("Remove: %v", err)
		}
		if _, err := os.Lstat(link); err != nil {
			t.Error("it was deleted")
		}
	}
}

func TestPathList(t *testing.T) {
	const dir = `C:\Apps\Finallyshell\bin`
	for _, c := range []struct{ path, added, removed string }{
		{``, dir, ``},
		{`%USERPROFILE%\bin`, `%USERPROFILE%\bin;` + dir, `%USERPROFILE%\bin`},
		{`C:\a;`, `C:\a;` + dir, `C:\a;`},
		{`C:\a;c:\apps\finallyshell\BIN\;C:\b`, `C:\a;c:\apps\finallyshell\BIN\;C:\b`, `C:\a;C:\b`},
	} {
		if got := addDir(c.path, dir); got != c.added {
			t.Errorf("addDir(%q) = %q, want %q", c.path, got, c.added)
		}
		if got := removeDir(c.path, dir); got != c.removed {
			t.Errorf("removeDir(%q) = %q, want %q", c.path, got, c.removed)
		}
	}
}
