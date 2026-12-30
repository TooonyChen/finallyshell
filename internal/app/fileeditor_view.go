package app

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"unicode/utf8"

	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// fileEditorView is the editor's window: the tabs, a toolbar, the text
// and a status bar.
func (a *App) fileEditorView() {
	fe := &a.fe
	a.follow(func() {
		if title := a.fileEditorTitle(); title != fe.title {
			fe.title = title
			a.plat.RetitleWindow(WindowFileEditor)
		}
	})
	a.fileEditorKeys()
	// What shows changes with the tab, and as the file of one is read.
	type shown struct {
		t    *editTab
		code *editor.State // nil until the file is in the editor
	}
	at := a.live(func() shown {
		t := fe.current()
		if t == nil || t.state != tabReady {
			return shown{t: t}
		}
		return shown{t, t.code}
	})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		a.editorTabStrip()
		a.editorToolbar()
		ui.DynamicOn(at, func(at shown) {
			t := at.t
			if t == nil {
				ui.Box().Style(style.Grow(1))
				return
			}
			ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				if at.code == nil {
					a.editorNotice(t)
					return
				}
				a.editorBanners(t)
				a.editorText(at.code)
			})
			a.editorStatusBar(t)
		})
	})
	a.editorQuestions()
}

// editorText is the text of a tab.
func (a *App) editorText(code *editor.State) {
	fe := &a.fe
	type look struct {
		wrap  bool
		theme *editor.Theme
	}
	ui.Watch(a.live(func() look { return look{fe.wrap, codeTheme()} }), func(l, _ look) {
		code.SoftWrap, code.Theme = l.wrap, l.theme
		code.Refresh()
	})
	el := editor.View(code).Style(style.Grow(1), style.Width(style.Fill)).AutoFocus()
	a.follow(func() {
		if fe.refocus {
			fe.refocus = false
			el.Focus()
		}
	})
}

// fileEditorKeys are the window's keys: Cmd+S (Ctrl+S) saves, Cmd+W
// (Ctrl+W) and the app's key to close a tab close the tab, Ctrl+Tab and
// Ctrl+Shift+Tab go through the tabs. Escape is the editor's alone (it
// closes the find bar and the completions, and takes away extra carets):
// unlike the app's other windows, it never closes this one, as a stray
// Escape, which editing is full of, would lose the window.
func (a *App) fileEditorKeys() {
	fe := &a.fe
	cmd := ui.Ctrl
	if macOS {
		cmd = ui.Super
	}
	ui.Shortcut(cmd, ui.KeyS, a.on(func() {
		if t := fe.current(); t != nil {
			a.saveTab(t, false)
		}
	}))
	closeTab := a.on(func() {
		if t := fe.current(); t != nil {
			a.requestCloseTab(t)
		} else {
			a.requestCloseFileEditor()
		}
	})
	ui.Shortcut(cmd, ui.KeyW, closeTab)
	ui.DynamicOn(a.live(func() keyCombo { return a.shortcut(scCloseTab) }), func(k keyCombo) {
		if !k.none() && k != (keyCombo{cmd, ui.KeyW}) {
			ui.Shortcut(k.Mods, k.Key, closeTab)
		}
	})
	step := func(by int) func() {
		return a.on(func() {
			if n := len(fe.tabs); n > 0 {
				fe.sel = (fe.sel + by + n) % n
			}
		})
	}
	ui.Shortcut(ui.Ctrl, ui.KeyTab, step(1))
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, step(-1))
}

// editorTabStrip is the row of tabs: a file's name, a dot while it has
// changes, and a button that closes it.
func (a *App) editorTabStrip() {
	fe := &a.fe
	ui.Row().Style(style.Background(colors.sidebar), style.BorderColor(colors.line), style.Padding(0, 4, 0, 4), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		tabs := ui.TabsBase(a.bound(&fe.sel))
		tabs.List.Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
			ui.For(a.live(func() []*editTab { return slices.Clone(fe.tabs) }), func(t *editTab) *editTab { return t }, func(t *editTab) {
				selected := a.live(func() bool { return fe.current() == t })
				hovered := ui.NewSignal(false)
				tabs.Tab().Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.Padding(7, 6, 6, 12),
					style.MinWidth(0), style.Shrink(1), style.BorderWidth(0, 1, 0, 0), style.BorderColor(colors.line),
					style.Checked(style.Background(style.Palette.Background), style.BorderWidth(2, 1, 0, 0), style.Padding(5, 6, 6, 12))).
					Tooltip(t.title()).OnHover(hovered.Set).Children(func() {
					ui.Show(selected, func() {
						ui.Box().Style(style.Position(style.Absolute), style.Top(-2), style.Left(0), style.Right(0), style.Height(2), style.Background(style.Palette.Accent))
					})
					ui.Icon(icons.Get("file-text")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(t.name()).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(func() style.Color {
						if selected() {
							return style.Palette.Text
						}
						return style.Palette.TextMuted
					}))
					a.tabCloseButton(t, func() bool { return hovered.Get() || selected() })
				})
			})
		})
	})
}

// tabCloseButton closes the tab; a tab with changes shows a dot in its
// place until the pointer is over it.
func (a *App) tabCloseButton(t *editTab, show func() bool) {
	over := ui.NewSignal(false)
	modified := a.live(t.modified)
	ui.Box().Style(style.Width(18), style.Height(18), style.Align(style.Center), style.Justify(style.Center), style.Radius(4), style.NoShrink(true), style.Hover(style.Background(style.Palette.Text.Alpha(0.08)))).
		Role(ui.RoleButton).Label(locales.ScCloseTab()).OnHover(over.Set).
		OnClick(a.on(func() { a.requestCloseTab(t) })).Children(func() {
		ui.Show(func() bool { return modified() && !over.Get() }, func() {
			ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(style.Palette.Text.Alpha(0.6)))
		}, func() {
			ui.Show(func() bool { return show() || over.Get() }, func() {
				ui.Icon(icons.Get("x")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		})
	})
}

// editorToolbar is FinalShell's row of buttons above the text.
func (a *App) editorToolbar() {
	fe := &a.fe
	button := func(icon, label string, enabled func(t *editTab) bool, act func(t *editTab)) {
		able := a.live(func() bool {
			t := fe.current()
			return t != nil && t.state == tabReady && (enabled == nil || enabled(t))
		})
		widgets.IconButton(icon, label).Style(style.Opacity(func() float32 {
			if able() {
				return 1
			}
			return 0.35
		})).OnClick(a.on(func() {
			if !able() {
				return
			}
			act(fe.current())
			// The keyboard back to the text, but for the bars these open.
			fe.refocus = icon != "search" && icon != "replace" && icon != "hash"
		}))
	}
	run := func(cmd editor.Command) func(t *editTab) { return func(t *editTab) { t.code.Run(cmd) } }
	online := func(t *editTab) bool { return !t.saving && a.sftpFor(t) != nil }
	ui.Row().Style(style.Gap(2), style.Padding(3, 8), style.Align(style.Center), style.BorderColor(colors.line), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		button("save", locales.Save(), online, func(t *editTab) { a.saveTab(t, false) })
		sep := func() {
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(colors.line), style.Margin(0, 4))
		}
		sep()
		button("undo-2", locales.Undo(), func(t *editTab) bool { t.code.Version(); return t.code.Buffer.CanUndo() }, run(editor.Undo))
		button("redo-2", locales.Redo(), func(t *editTab) bool { t.code.Version(); return t.code.Buffer.CanRedo() }, run(editor.Redo))
		sep()
		button("search", locales.Find(), nil, run(editor.Find))
		button("replace", locales.EditorReplace(), nil, run(editor.FindReplace))
		button("hash", locales.EditorGoToLine(), nil, run(editor.GoToLine))
		sep()
		widgets.IconButton("wrap-text", locales.EditorSoftWrap()).Style(style.Dynamic(a.live(func() style.Attr {
			if fe.wrap {
				return style.Of(style.Background(style.Palette.Accent.Alpha(0.14)))
			}
			return style.Of()
		}))).OnClick(a.on(func() { fe.wrap, fe.refocus = !fe.wrap, true }))
		button("refresh-cw", locales.EditorReloadFromServer(), online, func(t *editTab) {
			if t.modified() {
				t.conflict, t.conflictGone = true, false // asks: reload or overwrite
				return
			}
			a.reloadTab(t)
		})
		ui.Box().Style(style.Grow(1))
		ui.Show(a.live(func() bool {
			t := fe.current()
			return t != nil && (t.saving || t.state == tabLoading)
		}), func() { ui.Spinner() })
	})
}

// editorBanners are the notes above the text: the session is not
// connected, or the file is not UTF-8.
func (a *App) editorBanners(t *editTab) {
	banner := func(bg, fg style.Color, icon, text string, actions func()) {
		ui.Row().Style(style.Gap(8), style.Padding(5, 10), style.Align(style.Center), style.Background(bg), style.BorderColor(colors.line), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Icon(icons.Get(icon)).Style(style.FontSize(14), style.TextColor(fg))
			ui.Text(text).Style(style.Grow(1), style.Shrink(1))
			if actions != nil {
				actions()
			}
		})
	}
	ui.Show(a.live(func() bool { return a.sftpFor(t) == nil }), func() {
		banner(colors.dangerBanner, style.Palette.Danger, "unplug", locales.EditorDisconnected(t.host), nil)
	})
	ui.Show(a.live(func() bool { return t.notUTF8 && t.enc == encUTF8 }), func() {
		banner(colors.warningBanner, style.Palette.Warning, "triangle-alert", locales.EditorNotUTF8(), func() {
			ui.Button(locales.EditorReopenAs(string(encGB18030))).OnClick(a.on(func() {
				a.setEncoding(t, encGB18030)
				a.fe.refocus = true
			}))
			widgets.IconButton("x", locales.Close()).OnClick(a.on(func() {
				t.notUTF8, a.fe.refocus = false, true
			}))
		})
	})
}

// editorNotice fills the tab of a file not in the editor: reading it, too
// big, binary, or failed.
func (a *App) editorNotice(t *editTab) {
	closeButton := func() { ui.Button(locales.ScCloseTab()).OnClick(a.on(func() { a.closeTab(t) })) }
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12), style.Padding(24)).Children(func() {
		ui.DynamicOn(a.live(func() editTabState { return t.state }), func(state editTabState) {
			switch state {
			case tabLoading:
				ui.Text(locales.EditorReading(t.name())).Style(style.FontSize(15))
				ui.ProgressBar(a.live(func() float64 {
					if t.total > 0 {
						return float64(t.done) / float64(t.total)
					}
					return -1
				})).Style(style.Width(320)).Label(locales.EditorReading(t.name()))
				ui.Show(a.live(func() bool { return t.total > 0 }), func() {
					widgets.Muted(a.live(func() string { return locales.EditorProgress(formatSize(t.done), formatSize(t.total)) })).Style(style.FontSize(12))
				})
			case tabTooLarge:
				ui.Icon(icons.Get("file-text")).Style(style.FontSize(40), style.TextColor(style.Palette.TextMuted))
				ui.Text(locales.EditorTooLarge(t.name(), formatSize(t.total))).Style(style.FontSize(15), style.FontWeight(style.Bold))
				widgets.Muted(locales.EditorTooLargeBody(formatSize(maxEditSize)))
				ui.Row().Style(style.Gap(8)).Children(func() {
					closeButton()
					a.openWithAppButton(t, false)
					ui.PrimaryButton(locales.EditorOpenAnyway()).OnClick(a.on(func() { a.loadTab(t, true) }))
				})
			case tabBinary:
				ui.Icon(icons.Get("file")).Style(style.FontSize(40), style.TextColor(style.Palette.TextMuted))
				ui.Text(locales.EditorBinary(t.name())).Style(style.FontSize(15), style.FontWeight(style.Bold))
				widgets.Muted(locales.EditorBinaryBody())
				ui.Row().Style(style.Gap(8)).Children(func() {
					closeButton()
					a.openWithAppButton(t, true)
				})
			case tabFailed:
				ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(36), style.TextColor(style.Palette.Danger))
				ui.Text(locales.EditorCannotOpen(t.name(), fileErrText(t.err, t.host))).Style(style.FontSize(15), style.TextAlign(style.Center))
				ui.Row().Style(style.Gap(8)).Children(func() {
					closeButton()
					ui.PrimaryButton(locales.Retry()).OnClick(a.on(func() { a.loadTab(t, false) }))
				})
			}
		})
		type opened struct {
			opening bool
			failed  error
			with    string
		}
		ui.DynamicOn(a.live(func() opened { return opened{t.opening, t.openErr, t.openedWith} }), func(o opened) {
			switch {
			case o.opening:
				ui.Row().Style(style.Gap(6)).Children(func() {
					ui.Spinner()
					widgets.Muted(locales.EditorOpeningWithApp())
				})
			case o.failed != nil:
				ui.Text(locales.EditorOpenWithAppFailed(fileErrText(o.failed, t.host))).Style(style.TextColor(style.Palette.Danger))
			case o.with != "":
				widgets.Muted(locales.EditorOpenedWithApp(o.with)).Style(style.FontSize(12)).Selectable()
			}
		})
	})
}

func (a *App) openWithAppButton(t *editTab, primary bool) {
	label := locales.EditorOpenWithApp()
	var b ui.Element
	if primary {
		b = ui.PrimaryButton(label)
	} else {
		b = ui.Button(label)
	}
	b.Disabled(a.live(func() bool { return t.opening || a.sftpFor(t) == nil })).OnClick(a.on(func() { a.openWithSystem(t) }))
}

// fileErrText says why a file could not be read or saved.
func fileErrText(err error, host string) string {
	switch {
	case errors.Is(err, errNotConnected):
		return locales.EditorDisconnected(host)
	case errors.Is(err, fs.ErrPermission):
		return locales.EditorPermissionDenied()
	case errors.Is(err, fs.ErrNotExist):
		return locales.EditorNoSuchFile()
	}
	return err.Error()
}

// editorStatusBar shows how the save went on the left, and the language,
// the caret's line and column, the encoding and the line endings on the
// right; the last two are menus.
func (a *App) editorStatusBar(t *editTab) {
	ui.Row().Style(style.Gap(4), style.Padding(2, 10), style.Align(style.Center), style.Background(colors.sidebar), style.BorderColor(colors.line), style.NoShrink(true), style.Height(26), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		type status struct {
			text                      string
			failed, offline, finished bool
		}
		ui.Row().Style(style.Gap(5), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Align(style.Center)).Children(func() {
			ui.DynamicOn(a.live(func() status {
				switch {
				case t.saving:
					return status{text: locales.EditorSaving()}
				case t.saveErr != nil:
					return status{text: locales.EditorSaveFailed(fileErrText(t.saveErr, t.host)), failed: true}
				case t.state == tabReady && a.sftpFor(t) == nil:
					return status{text: locales.EditorNotConnected(), offline: true}
				case !t.savedAt.IsZero() && !t.modified():
					return status{text: locales.EditorSaved(), finished: true}
				}
				return status{}
			}), func(st status) {
				if st.text == "" {
					return
				}
				color := style.Palette.TextMuted
				switch {
				case st.failed, st.offline:
					color = style.Palette.Danger
				case st.finished:
					color = style.Palette.Success
				}
				if st.failed {
					ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(12), style.TextColor(color))
				}
				text := ui.Text(st.text).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(color))
				if st.failed {
					text.Selectable()
				}
			})
		})
		if t.state != tabReady {
			return
		}
		item := func(text func() string, label string) ui.Element {
			return ui.Text(text).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(style.Palette.TextMuted), style.Padding(1, 6)).Tooltip(label)
		}
		code := t.code
		item(a.live(func() string {
			if l := code.Buffer.Language(); l != nil {
				return l.Name
			}
			return locales.EditorPlainText()
		}), locales.EditorLanguage())
		item(a.live(func() string {
			code.Version()
			pos := code.CursorPos()
			line := code.Buffer.Line(pos.Line)
			return locales.EditorLineCol(pos.Line+1, utf8.RuneCountInString(line[:min(pos.Col, len(line))])+1)
		}), locales.EditorGoToLine()).Role(ui.RoleButton).OnClick(func() { code.Run(editor.GoToLine) })
		menu := func(text func() string, label string, build func(m *ui.Menu)) {
			item(text, label).Role(ui.RoleButton).Style(style.Radius(4), style.Hover(style.Background(style.Palette.Text.Alpha(0.07)))).Menu(build)
		}
		menu(a.live(func() string {
			if t.bom {
				return string(t.enc) + " BOM"
			}
			return string(t.enc)
		}), locales.EditorEncoding(), func(m *ui.Menu) {
			for _, e := range textEncodings {
				m.Item(string(e)).Checked(t.enc == e).OnClick(a.on(func() {
					a.setEncoding(t, e)
					a.fe.refocus = true
				}))
			}
		})
		// The ending all lines have (CR too, which the menu does not
		// offer), or mixed; choosing one converts every line.
		menu(a.live(func() string { return endingName(t.lineEnding()) }), locales.EditorLineEndings(), func(m *ui.Menu) {
			ending := t.lineEnding()
			for _, e := range []string{"\n", "\r\n"} {
				m.Item(endingName(e)).Checked(ending == e).OnClick(a.on(func() {
					code.Buffer.SetLineEnding(e)
					t.modKnown = false // Modified compares endings, and the version stays
					a.fe.refocus = true
				}))
			}
		})
	})
}

// ask shows an alert over the window while the view being made lasts,
// and runs done as it closes, after what the button chosen does.
func (a *App) ask(title, body func() string, done func(), buttons ...ui.AlertButton) {
	for i := range buttons {
		if act := buttons[i].OnClick; act != nil {
			buttons[i].OnClick = a.on(act)
		}
	}
	open := ui.NewSignal(true)
	ui.AlertDialog(open, title, body, buttons...)
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			done()
			a.changed()
		}
	})
}

// editorQuestions ask before closing a tab or the window with changes,
// and before a save replaces a file that changed on the server.
func (a *App) editorQuestions() {
	fe := &a.fe
	type tabQuestion struct {
		t       *editTab
		canSave bool
	}
	ui.DynamicOn(a.live(func() tabQuestion {
		if fe.askTab == nil {
			return tabQuestion{}
		}
		return tabQuestion{fe.askTab, a.sftpFor(fe.askTab) != nil}
	}), func(q tabQuestion) {
		t := q.t
		if t == nil {
			return
		}
		buttons := []ui.AlertButton{{Label: locales.DontSave(), OnClick: func() { a.closeTab(t) }}, {Label: locales.Cancel()}}
		if q.canSave {
			buttons = append(buttons, ui.AlertButton{Label: locales.Save(), OnClick: func() {
				t.closeAfterSave = true
				a.saveTab(t, false)
			}})
		}
		a.ask(func() string { return locales.EditorUnsavedTitle(t.name()) }, func() string {
			if q.canSave {
				return locales.EditorUnsavedBody()
			}
			return locales.EditorUnsavedBody() + "\n" + locales.EditorDisconnected(t.host)
		}, func() {
			if fe.askTab == t {
				fe.askTab = nil
			}
			fe.refocus = true
		}, buttons...)
	})

	// The names of the files with changes, while asking of the window.
	unsaved := func() string {
		if !fe.askWindow {
			return ""
		}
		var names []string
		for _, t := range fe.tabs {
			if t.modified() {
				names = append(names, t.title())
			}
		}
		return strings.Join(names, "\n")
	}
	a.follow(func() {
		if fe.askWindow && unsaved() == "" {
			fe.askWindow, fe.refocus, fe.discard = false, true, true
			a.closeWindow(WindowFileEditor)
			a.changed()
		}
	})
	ui.DynamicOn(a.live(unsaved), func(names string) {
		if names == "" {
			return
		}
		a.ask(func() string { return locales.EditorUnsavedFiles(strings.Count(names, "\n") + 1) }, func() string { return names + "\n\n" + locales.EditorUnsavedBody() }, func() {
			fe.askWindow, fe.refocus = false, true
		}, ui.AlertButton{Label: locales.DontSave(), OnClick: func() {
			fe.discard = true
			a.closeWindow(WindowFileEditor)
		}}, ui.AlertButton{Label: locales.Cancel()}, ui.AlertButton{Label: locales.SaveAll(), OnClick: a.saveAllAndClose})
	})

	ui.DynamicOn(a.live(func() *editTab {
		if i := slices.IndexFunc(fe.tabs, func(t *editTab) bool { return t.conflict }); i >= 0 {
			return fe.tabs[i]
		}
		return nil
	}), func(t *editTab) {
		if t == nil {
			return
		}
		a.ask(func() string {
			if t.conflictGone {
				return locales.EditorConflictGone(t.name())
			}
			return locales.EditorConflict(t.name())
		}, func() string { return locales.EditorConflictBody() }, func() {
			t.conflict, fe.refocus = false, true
			if !t.saving { // canceled: the tab stays
				t.closeAfterSave = false
			}
		}, ui.AlertButton{Label: locales.Cancel()}, ui.AlertButton{Label: locales.EditorReload(), OnClick: func() { a.reloadTab(t) }},
			ui.AlertButton{Label: locales.Overwrite(), OnClick: func() {
				t.conflict = false
				a.saveTab(t, true)
			}})
	})
}
