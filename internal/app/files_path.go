package app

import (
	"path"
	"slices"
	"strings"

	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) filePathBar(s *Session) {
	ui.DynamicOn(a.live(func() bool { return a.settings.FilePathBreadcrumbs }), func(breadcrumbs bool) {
		if breadcrumbs {
			a.breadcrumbBar(s)
			return
		}
		f := &s.files
		ui.TextInput(a.bound(&f.pathEdit)).OnSubmit(a.on(func() { a.openDir(s, f.pathEdit) })).
			Style(style.Grow(filePathGrow), style.MinWidth(80)).Label(locales.EditRemotePath())
	})
}

// breadcrumbBar is the path bar as breadcrumbs, whose pencil edits the
// path in their place.
func (a *App) breadcrumbBar(s *Session) {
	f := &s.files
	editing := a.live(func() bool { return f.pathEditing })
	bar := ui.Row().Style(style.Grow(filePathGrow), style.MinWidth(0), style.Height(30), style.Align(style.Center), style.Padding(0, 3, 0, 3), style.Radius(5), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(func() style.Color {
		if editing() {
			return style.Palette.Accent
		}
		return style.Palette.Border
	}))
	leave := func() { f.pathEditing, f.pathEdit = false, f.cwd }
	bar.OnPressOutside(func() {
		if f.pathEditing {
			leave()
			a.changed()
		}
	})
	bar.OnFocusLeave(func() {
		// Not as the user switches apps, see renameField.
		if f.pathEditing && !bar.FocusWithin() {
			leave()
			a.changed()
		}
	})
	bar.Children(func() {
		var edit ui.Element
		ui.Show(editing, func() {
			ui.TextInputBase(a.bound(&f.pathEdit)).OnSubmit(a.on(func() {
				dir := f.pathEdit
				edit.Focus()
				leave()
				if dir != "" {
					a.openDir(s, dir)
				}
			})).OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape || k.Mods != 0 {
					return false
				}
				edit.Focus()
				leave()
				a.changed()
				return true
			}).Style(style.Grow(1), style.MinWidth(0), style.Padding(0, 5, 0, 5), style.TextColor(style.Palette.Text)).Label(locales.EditRemotePath()).AutoFocus()
		}, func() { a.fileBreadcrumbs(s) })
		edit = widgets.ToggleIconButton("pencil", locales.EditRemotePath(), editing).
			Focusable().Disabled(a.live(func() bool { return s.sftp == nil && f.cwd == "" })).
			OnClick(a.on(func() { f.pathEditing, f.pathEdit = !f.pathEditing, f.cwd }))
	})
}

// resetFilePathEdits keeps a draft from one style from appearing in the other.
func (a *App) resetFilePathEdits() {
	for _, s := range a.everySession() {
		s.files.pathEditing, s.files.pathEdit = false, s.files.cwd
	}
}

// The breadcrumbs' sizes.
const (
	crumbFontSize = 12.5
	crumbPad      = 3
	crumbMaxWidth = 156
	crumbChevron  = 12
	crumbOverflow = 27
)

// crumb is a folder of the path, and how wide it shows.
type crumb struct {
	name, dir string
	width     float32
}

// crumbsOf are the crumbs of the folder dir, from the root.
func crumbsOf(dir string) []crumb {
	if dir == "" {
		return nil
	}
	crumbs := []crumb{{name: "/", dir: "/"}}
	at := "/"
	for name := range strings.SplitSeq(strings.TrimPrefix(dir, "/"), "/") {
		if name != "" {
			at = path.Join(at, name)
			crumbs = append(crumbs, crumb{name: name, dir: at})
		}
	}
	for i := range crumbs {
		w := ui.ShapeText(crumbs[i].name, style.FontSize(crumbFontSize), 0).Width
		crumbs[i].width = min(crumbMaxWidth, w+2*crumbPad+1)
	}
	return crumbs
}

// firstCrumb is the first of crumbs that shows in the room available:
// those before it go in a menu.
func firstCrumb(crumbs []crumb, available float32) int {
	width := float32(crumbChevron * (len(crumbs) - 1))
	for _, c := range crumbs {
		width += c.width
	}
	first := 0
	if available > 0 && width > available {
		width += crumbOverflow + crumbChevron
		for first < len(crumbs)-1 && width > available {
			width -= crumbs[first].width + crumbChevron
			first++
		}
	}
	return first
}

func (a *App) fileBreadcrumbs(s *Session) {
	row := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(26), style.Align(style.Center), style.Overflow(style.Clip))
	crumbs := ui.NewMemoFunc(a.live(func() []crumb { return crumbsOf(s.files.cwd) }), slices.Equal)
	type look struct {
		cwd   string
		first int
	}
	row.Children(func() {
		ui.DynamicOn(func() look {
			crumbs := crumbs.Get()
			if len(crumbs) == 0 {
				return look{}
			}
			return look{crumbs[len(crumbs)-1].dir, firstCrumb(crumbs, row.Size().Get().Width)}
		}, func(l look) { a.breadcrumbs(s, crumbs.Peek(), l.first) })
	})
}

// breadcrumbs are the crumbs from first, after a menu of those before it.
func (a *App) breadcrumbs(s *Session, crumbs []crumb, first int) {
	if len(crumbs) == 0 {
		return
	}
	separator := func() {
		ui.Icon(icons.Get("chevron-right")).Style(style.FontSize(crumbChevron), style.Width(crumbChevron), style.NoShrink(true), style.TextColor(style.Palette.TextMuted)).AccessHidden(true)
	}
	hover := style.Hover(style.Background(style.Palette.Text.Alpha(0.07)))
	if first > 0 {
		ui.ButtonBase().Style(style.Width(crumbOverflow), style.Height(24), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(4), hover).
			Label(locales.MoreParentFolders()).Tooltip(locales.MoreParentFolders()).
			Children(func() { widgets.Muted("…").Style(style.FontSize(crumbFontSize)) }).
			PopoverMenuButton(func(m *ui.Menu) {
				m.MaxWidth(360)
				for _, item := range crumbs[:first] {
					m.Item(item.name).ID(item.dir).Tooltip(item.dir).OnClick(a.on(func() { a.openDir(s, item.dir) }))
				}
			})
		separator()
	}
	for i, item := range crumbs[first:] {
		if i > 0 {
			separator()
		}
		label := func(color style.Color) {
			ui.Text(item.name).Style(style.FontSize(crumbFontSize), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1), style.TextColor(color))
		}
		if first+i == len(crumbs)-1 {
			ui.Row().Style(style.Width(item.width), style.MinWidth(0), style.Shrink(1), style.Padding(0, crumbPad, 0, crumbPad)).
				Children(func() { label(style.Palette.Text) })
			continue
		}
		b := ui.ButtonBase().Style(style.Width(item.width), style.Height(24), style.NoShrink(true), style.Padding(0, crumbPad, 0, crumbPad), style.Align(style.Center), style.Justify(style.Center), style.Radius(4), hover).
			Label(item.dir).Children(func() { label(style.Palette.TextMuted) }).OnClick(a.on(func() { a.openDir(s, item.dir) }))
		moveHighlight(b, a.moveTarget(b, s, func() string { return item.dir }).Get)
	}
}
