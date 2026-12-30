package app

import (
	"errors"
	"os"
	"slices"

	"finallyshell/internal/config"
	"finallyshell/internal/fileicons"
	"finallyshell/internal/icons"
	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The file panel's icons come from a VS Code file icon theme (package
// fileicons), the one the settings name. Reading a theme, and listing
// the ones installed, reads files: it runs on a goroutine, and the theme
// shows once it is read. Until the first is read the panel shows the
// app's own two icons.

// iconThemeState is the icon theme and the File icon theme page.
type iconThemeState struct {
	theme   *fileicons.Theme // what shows; nil for Minimal or before one is read
	key     string           // the setting theme was read for, once loaded
	loaded  bool
	reading bool   // a theme is being read, for readKey
	readKey string // the setting being read
	gen     int    // counts the reads, so that a stale one is dropped
	// fallback is why the theme of key does not show, so that Material
	// shows in its place: errIconThemeMissing, or what reading it gave.
	fallback error

	// The themes besides the bundled ones (fileicons.Scan), while the
	// page lists them.
	list              []fileicons.Entry
	scanned, scanning bool
	scanGen           int
	installing        bool
	installErr        error
}

// errIconThemeMissing is why a theme the settings name does not show:
// it is installed nowhere any more.
var errIconThemeMissing = errors.New("icon theme not found")

// fileIconTheme returns the theme the file panel shows, and starts
// reading the one the settings name when it is not that one.
func (a *App) fileIconTheme() *fileicons.Theme {
	st := &a.iconThemes
	want := a.settings.FileIconTheme
	if (!st.loaded || st.key != want) && !(st.reading && st.readKey == want) {
		a.readIconTheme(want)
	}
	return st.theme
}

// readIconTheme reads the theme of key on a goroutine, then shows it.
func (a *App) readIconTheme(key string) {
	st := &a.iconThemes
	st.gen++
	gen := st.gen
	if key == fileicons.KeyMinimal {
		st.theme, st.key, st.loaded, st.reading, st.fallback = nil, key, true, false, nil
		return
	}
	st.reading, st.readKey = true, key
	installDir, home := config.IconThemesDir(), a.home()
	go func() {
		th, fallback := loadIconTheme(key, installDir, home)
		a.post(func() {
			if gen != st.gen {
				return
			}
			if th != nil {
				th.RegisterFonts()
			}
			st.theme, st.key, st.loaded, st.reading, st.fallback = th, key, true, false, fallback
		})
	}()
}

// loadIconTheme reads the theme of key: a bundled one, or one Scan
// finds. When it cannot, it reads Material instead and says why.
func loadIconTheme(key, installDir, home string) (*fileicons.Theme, error) {
	e, ok := fileicons.Find(key, nil)
	if !ok {
		e, ok = fileicons.Find(key, fileicons.Scan(installDir, home))
	}
	fallback := errIconThemeMissing
	if ok {
		th, err := e.Load()
		if err == nil {
			return th, nil
		}
		fallback = err
	}
	th, _ := fileicons.BundledThemes()[0].Load()
	return th, fallback
}

// fileIcon shows the icon of a file or folder named name, open or not,
// the tree's root or not, in a box of 16 DIPs as VS Code's explorer.
func (a *App) fileIcon(name string, dir, open, root bool) {
	drawFileIcon(a.iconOf(name, dir, open, root, theme.Dark), dir)
}

// iconOf returns the icon of a file or folder in the file panel's theme,
// as it shows on a dark background or a light one (the theme's light
// section, as VS Code shows it on light themes only), or nil for the
// app's own.
func (a *App) iconOf(name string, dir, open, root, dark bool) *fileicons.Icon {
	th := a.fileIconTheme().Appearance(dark)
	if th == nil {
		return nil
	}
	if dir {
		return th.Folder(name, open, root)
	}
	return th.File(name)
}

// entryIcon shows the icon of an entry of the file panel, with an arrow
// at its corner for a link, as Finder and Windows Explorer show one.
func (a *App) entryIcon(e remotefs.Entry) {
	ui.Box().Style(s.NoShrink(true)).Children(func() {
		a.fileIcon(e.Name, e.IsDir(), false, false)
		if e.Link {
			ui.Box().Style(s.Position(s.Absolute), s.Left(-2), s.Bottom(-1), s.Width(10), s.Height(10), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(2)).Children(func() {
				ui.Icon(icons.Get("arrow-up-right")).Style(s.FontSize(9), s.TextColor(s.Palette.Text))
			})
		}
	})
}

// drawFileIcon shows ic, or the app's own icon of a folder or a file for
// nil.
func drawFileIcon(ic *fileicons.Icon, dir bool) {
	ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case ic == nil && dir:
			ui.Icon(icons.Get("folder")).Style(s.FontSize(14), s.TextColor(folderColor))
		case ic == nil:
			ui.Icon(icons.Get("file")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		case ic.Image != nil:
			ui.Image(ic.Image).Style(s.Width(16), s.Height(16))
		default:
			// TODO(mygo 1.0): .Font(ic.Font) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .FontSize(13 * ic.Scale) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			t := ui.Text(string(ic.Glyph)).Style(s.Font(ic.Font), s.FontSize(13*ic.Scale), s.SingleLine(true), s.LineHeight(1))
			if ic.HasColor {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				t.TextColor(ic.Color)
			}
		}
	})
}

// scanIconThemes lists the installed themes again, for the page.
func (a *App) scanIconThemes() {
	st := &a.iconThemes
	st.scanning = true
	st.scanGen++
	gen := st.scanGen
	installDir, home := config.IconThemesDir(), a.home()
	go func() {
		list := fileicons.Scan(installDir, home)
		a.post(func() {
			if gen != st.scanGen {
				return
			}
			st.list, st.scanned, st.scanning = list, true, false
		})
	}()
}

// installIconTheme asks for a VSIX, installs it and shows its first
// theme.
func (a *App) installIconTheme() {
	st := &a.iconThemes
	if st.installing {
		return
	}
	st.installing, st.installErr = true, nil
	title := locales.InstallVSIXTitle()
	dir := config.IconThemesDir()
	go func() {
		path, err := a.plat.OpenVSIX(WindowOptions, title)
		if err != nil || path == "" {
			a.post(func() { st.installing = false })
			return
		}
		ext, err := fileicons.Install(path, dir)
		a.post(func() {
			st.installing = false
			if err != nil {
				st.installErr = err
				return
			}
			key := ext.ID + "/" + ext.Themes[0].ID
			// A theme of the same key read before is read again.
			if a.iconThemes.key == key {
				a.iconThemes.loaded = false
			}
			a.changeSettings(func() { a.settings.FileIconTheme = key })
			a.scanIconThemes()
		})
	}()
}

// removeIconTheme asks, then deletes the VSIX of an installed theme. The
// default shows in place of its themes.
func (a *App) removeIconTheme(e fileicons.Entry) {
	q := Confirmation{
		Title:   locales.AppTitle(),
		Message: locales.RemoveIconThemeTitle(e.Label),
		Detail:  locales.RemoveIconThemeDetail(),
		OK:      locales.RemoveIconTheme(),
		Cancel:  locales.Cancel(),
	}
	go func() {
		if !a.plat.Confirm(q) {
			return
		}
		err := os.Remove(e.Path)
		a.post(func() {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				a.iconThemes.installErr = err
				return
			}
			gone := func(x fileicons.Entry) bool { return x.Path == e.Path }
			if i := slices.IndexFunc(a.iconThemes.list, func(x fileicons.Entry) bool {
				return x.Key == a.settings.FileIconTheme
			}); i >= 0 && gone(a.iconThemes.list[i]) {
				a.changeSettings(func() { a.settings.FileIconTheme = fileicons.KeyMaterial })
			}
			a.iconThemes.list = slices.DeleteFunc(a.iconThemes.list, gone)
			a.scanIconThemes()
		})
	}()
}

// homeDir is the user's home folder, where editors keep their
// extensions, or "".
func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}
