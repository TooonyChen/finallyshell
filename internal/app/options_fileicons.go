package app

import (
	"errors"
	"reflect"

	"finallyshell/internal/fileicons"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// previewNames are the files and folders the File icon theme page shows
// its preview with: a folder open, folders, then files.
var previewNames = []struct {
	name      string
	dir, open bool
}{
	{"src", true, true},
	{".github", true, false},
	{"docs", true, false},
	{"main.go", false, false},
	{"docker-compose.yml", false, false},
	{"package.json", false, false},
	{"README.md", false, false},
	{".gitignore", false, false},
	{"Makefile", false, false},
	{"nginx.conf", false, false},
	{"deploy.sh", false, false},
	{"photo.png", false, false},
}

// fileIconsPage is the File icon theme page: a preview, and the themes to
// choose from, the bundled ones, those installed from a VSIX, and those
// of editors such as VS Code.
func (a *App) fileIconsPage() {
	st := &a.iconThemes
	if !st.scanned && !st.scanning {
		a.scanIconThemes()
	}

	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Text(locales.FileIconsPreview()).Style(s.FontWeight(s.Bold))
		a.fileIconsPreview()
		ui.Show(a.live(func() bool { return st.loaded && st.key == a.settings.FileIconTheme && st.fallback != nil }), func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(icons.Get("triangle-alert")).Style(s.FontSize(13), s.TextColor(s.Palette.Warning))
				widgets.Muted(a.live(a.iconThemeFallbackText)).Style(s.FontSize(12))
			})
		})
	})

	ui.Column().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(locales.FileIconsThemes()).Style(s.FontWeight(s.Bold))
		chosen := a.setting(&a.settings.FileIconTheme)
		ui.RadioGroup(func() {
			group := func(title string) {
				widgets.Muted(title).Style(s.FontSize(12), s.Padding(4, 0, 0, 0))
			}
			group(locales.FileIconsBundled())
			for _, e := range fileicons.BundledThemes() {
				detail := ""
				if e.Key == fileicons.KeyMaterial {
					detail = locales.ThemeDefault()
				}
				a.iconThemeRow(chosen, e.Key, e.Label, detail, nil)
			}
			a.iconThemeRow(chosen, fileicons.KeyMinimal, locales.FileIconsMinimal(), locales.FileIconsMinimalNote(), nil)

			ui.DynamicOnFunc(a.live(func() []fileicons.Entry { return st.list }), func(list []fileicons.Entry) {
				var installed, detected []fileicons.Entry
				for _, e := range list {
					if e.Source == fileicons.Installed {
						installed = append(installed, e)
					} else {
						detected = append(detected, e)
					}
				}
				if len(installed) > 0 {
					group(locales.FileIconsInstalled())
					for _, e := range installed {
						a.iconThemeRow(chosen, e.Key, e.Label, e.Version, func() { a.removeIconTheme(e) })
					}
				}
				if len(detected) > 0 {
					group(locales.FileIconsDetected())
					for _, e := range detected {
						a.iconThemeRow(chosen, e.Key, e.Label, e.Editor+" · "+e.Version, nil)
					}
				}
			}, func(x, y []fileicons.Entry) bool { return reflect.DeepEqual(x, y) })
		}).Style(s.Gap(4)).Label(locales.OptionsFileIcons())

		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 0, 0, 0)).Children(func() {
			ui.Button(locales.InstallVSIX()).Disabled(a.live(func() bool { return st.installing })).OnClick(a.on(a.installIconTheme))
			ui.Button(locales.Refresh()).Disabled(a.live(func() bool { return st.scanning })).OnClick(a.on(a.scanIconThemes))
			ui.Show(a.live(func() bool { return st.installing || st.scanning }), func() { ui.Spinner() })
		})
		ui.Show(a.live(func() bool { return st.installErr != nil }), func() {
			ui.Text(a.live(func() string {
				if st.installErr == nil {
					return ""
				}
				return installErrorText(st.installErr)
			})).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
		widgets.Muted(locales.FileIconsNote()).Style(s.FontSize(12))
	})
}

// iconThemeRow is a theme to choose: its radio, a detail after it, and a
// button that removes it when remove is not nil.
func (a *App) iconThemeRow(chosen *ui.Signal[string], key, label, detail string, remove func()) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinHeight(24)).Children(func() {
		ui.Radio(chosen, key, label)
		if detail != "" {
			widgets.Muted(detail).Style(s.FontSize(12), s.SingleLine(true))
		}
		if remove != nil {
			widgets.IconButton("trash-2", locales.RemoveNamedIconTheme(label)).OnClick(a.on(remove))
		}
	})
}

// fileIconsPreview shows the icons of previewNames in the chosen theme,
// as the file panel does.
func (a *App) fileIconsPreview() {
	ui.Row().Style(s.Wrap(true), s.GapX(14), s.GapY(6), s.Padding(10, 12), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
		for _, p := range previewNames {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				a.fileIcon(p.name, p.dir, p.open, false)
				ui.Text(p.name).Style(s.SingleLine(true))
			})
		}
	})
}

// iconThemeFallbackText says why the chosen theme does not show.
func (a *App) iconThemeFallbackText() string {
	if errors.Is(a.iconThemes.fallback, errIconThemeMissing) {
		return locales.IconThemeMissing()
	}
	return locales.IconThemeUnreadable(a.iconThemes.fallback.Error())
}

// installErrorText says why a VSIX did not install.
func installErrorText(err error) string {
	switch {
	case errors.Is(err, fileicons.ErrNotVSIX):
		return locales.VsixNotPackage()
	case errors.Is(err, fileicons.ErrNoIconThemes):
		return locales.VsixNoIconTheme()
	case errors.Is(err, fileicons.ErrTooLarge):
		return locales.VsixTooLarge()
	}
	return locales.VsixInstallFailed(err.Error())
}
