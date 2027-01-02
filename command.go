package main

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
)

// CommandPath is the finallyshell command (cmd/finallyshell), a helper
// that the builds of .github/workflows/build.yml ship among the app's
// resources.
func (p *platform) CommandPath() string {
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return ""
	}
	name := "finallyshell"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, "bin", name)
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}
