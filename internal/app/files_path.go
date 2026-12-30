package app

import (
	"path"
	"strings"

	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) filePathBar(s *Session) {
	c := ui.Current()
	f := &s.files
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !a.settings.FilePathBreadcrumbs {
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep f.pathEdit in a *ui.Signal and pass it
		ui.TextInput(&f.pathEdit).OnSubmit(func() {
			a.openDir(s, f.pathEdit)
		}).Style(style.Grow(filePathGrow), style.MinWidth(80)).Label(locales.EditRemotePath())

		return
	}

	editing := f.pathEditing
	border := style.Palette.Border
	if editing {
		border = style.Palette.Accent
	}
	bar := ui.Row().Key("file-path").Style(style.Grow(filePathGrow), style.MinWidth(0), style.Height(30), style.Align(style.Center), style.Padding(0, 3, 0, 3), style.Radius(5), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(border))
	bar.Children(func() {
		var restoreFocus bool
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if editing {
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep f.pathEdit in a *ui.Signal and pass it
			in := ui.TextInputBase(&f.pathEdit).Key("path-input").Style(style.Grow(1), style.MinWidth(0), style.Padding(0, 5, 0, 5), style.TextColor(style.Palette.Text)).Label(locales.EditRemotePath()).AutoFocus()
			// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
			// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
			// TODO(mygo 1.0): PressedOutside() is gone: run the code in .OnPressOutside(func() { … })
			// TODO(mygo 1.0): FocusLeft() is gone: run the code in .OnFocusLeave(func() { … })
			switch {
			case in.Submitted():
				dir := f.pathEdit
				f.pathEditing, f.pathEdit = false, f.cwd
				if dir != "" {
					a.openDir(s, dir)
				}
				restoreFocus = true
			case in.Shortcut(0, ui.KeyEscape):
				f.pathEditing, f.pathEdit = false, f.cwd
				restoreFocus = true
			case bar.PressedOutside() || in.FocusLeft() && !bar.FocusWithin():
				f.pathEditing, f.pathEdit = false, f.cwd
			}
		} else {
			a.fileBreadcrumbs(s)
		}
		edit := widgets.ToggleIconButton("pencil", locales.EditRemotePath(), editing).
			Focusable().Disabled(s.sftp == nil && f.cwd == "")
		// TODO(mygo 1.0): this handler changes f.pathEditing, f.pathEdit, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		edit.OnClick(func() {
			f.pathEditing, f.pathEdit = !editing, f.cwd
		})
		if restoreFocus {
			// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
			edit.Focus()
		}
		if f.pathEditing != editing {
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
	})
}

// resetFilePathEdits keeps a draft from one style from appearing in the other.
func (a *App) resetFilePathEdits() {
	for _, s := range a.everySession() {
		s.files.pathEditing, s.files.pathEdit = false, s.files.cwd
	}
}

func (a *App) fileBreadcrumbs(s *Session) {
	c := ui.Current()
	const (
		fontSize = 12.5
		pad      = 3
		maxWidth = 156
		chevron  = 12
		overflow = 27
	)
	row := ui.Row().Key("breadcrumbs").Style(style.Grow(1), style.MinWidth(0), style.Height(26), style.Align(style.Center), style.Overflow(style.Clip))
	if s.files.cwd == "" {
		return
	}
	type crumb struct {
		name, dir string
		width     float32
	}
	crumbs := []crumb{{name: "/", dir: "/"}}
	dir := "/"
	for name := range strings.SplitSeq(strings.TrimPrefix(s.files.cwd, "/"), "/") {
		if name != "" {
			dir = path.Join(dir, name)
			crumbs = append(crumbs, crumb{name: name, dir: dir})
		}
	}
	width := float32(chevron * (len(crumbs) - 1))
	for i := range crumbs {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		w, _ := c.MeasureText(0, ui.Span{Text: crumbs[i].name, Style: style.FontSize(fontSize)})
		crumbs[i].width = min(maxWidth, w+2*pad+1)
		width += crumbs[i].width
	}
	first := 0
	available := row.LayoutBounds().W
	// Build the overflow menu again when this frame lays out a new width.
	row.DrawOver(func(_ *ui.Painter, r ui.Rect) {
		if r.W != available {
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
	})
	if available > 0 && width > available {
		width += overflow + chevron
		for first < len(crumbs)-1 && width > available {
			width -= crumbs[first].width + chevron
			first++
		}
	}
	row.Children(func() {
		separator := func() {
			ui.Icon(icons.Get("chevron-right")).Style(style.FontSize(chevron), style.Width(chevron), style.NoShrink(true), style.TextColor(style.Palette.TextMuted)).AccessHidden(true)
		}
		if first > 0 {
			more := ui.ButtonBase().Key("more-folders").Style(style.Width(overflow), style.Height(24), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(4)).
				Label(locales.MoreParentFolders()).Tooltip(locales.MoreParentFolders())
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if more.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				more.Background(style.Palette.Text.Alpha(0.07))
			}
			more.Children(func() { widgets.Muted("…").Style(style.FontSize(fontSize)) })
			more.PopoverMenuButton(func(m *ui.Menu) {
				m.MaxWidth(360)
				for _, item := range crumbs[:first] {
					m.Item(item.name).ID(item.dir).Tooltip(item.dir).OnClick(func() {
						a.openDir(s, item.dir)
					})
				}
			})
			separator()
		}
		for i, item := range crumbs[first:] {
			if i > 0 {
				separator()
			}
			label := func() ui.Element {
				return ui.Text(item.name).Style(style.FontSize(fontSize), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if item.dir == s.files.cwd {
				// TODO(mygo 1.0): .Width(item.width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Key(item.dir).Style(style.Width(item.width), style.MinWidth(0), style.Shrink(1), style.Padding(0, pad, 0, pad)).
					Children(func() { label().TextColor(style.Palette.Text) })
				continue
			}
			// TODO(mygo 1.0): .Size(item.width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			b := ui.ButtonBase().Key(item.dir).Style(style.Width(item.width), style.Height(24), style.NoShrink(true), style.Padding(0, pad, 0, pad), style.Align(style.Center), style.Justify(style.Center), style.Radius(4)).
				Label(item.dir)
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if b.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				b.Background(style.Palette.Text.Alpha(0.07))
			}
			if a.moveTarget(b, s, item.dir) {
				moveHighlight(b)
			}
			b.Children(func() { label().TextColor(style.Palette.TextMuted) })
			b.OnClick(func() {
				a.openDir(s, item.dir)
			})
		}
	})
}
