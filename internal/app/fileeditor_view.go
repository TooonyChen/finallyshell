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
	c := ui.Current()
	fe := &a.fe
	if title := a.fileEditorTitle(); title != fe.title {
		fe.title = title
		a.plat.RetitleWindow(WindowFileEditor)
	}
	a.fileEditorKeys()
	t := fe.current()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		a.editorTabStrip()
		a.editorToolbar(t)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t == nil {
			ui.Box().Style(style.Grow(1))
			return
		}
		ui.Column().Key(t.id).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			switch t.state {
			case tabReady:
				a.editorBanners(t)
				t.code.SoftWrap = fe.wrap
				t.code.Theme = codeTheme()
				// Keyed, so that a banner coming or going keeps it.
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				code := editor.View(c.Key("code"), t.code).Grow(1).FillWidth().AutoFocus()
				if fe.refocus {
					fe.refocus = false
					code.Focus()
				}
			default:
				a.editorNotice(t)
			}
		})
		a.editorStatusBar(t)
	})
	a.editorQuestions()
}

// fileEditorKeys are the window's keys: Cmd+S (Ctrl+S) saves, Cmd+W
// (Ctrl+W) and the app's key to close a tab close the tab, Ctrl+Tab and
// Ctrl+Shift+Tab go through the tabs. Escape is the editor's alone (it
// closes the find bar and the completions, and takes away extra carets):
// unlike the app's other windows, it never closes this one, as a stray
// Escape, which editing is full of, would lose the window.
func (a *App) fileEditorKeys() {
	c := ui.Current()
	fe := &a.fe
	t := fe.current()
	cmd := ui.Ctrl
	if macOS {
		cmd = ui.Super
	}
	// TODO(mygo 1.0): c.Shortcut is gone: use ui.Shortcut(mods, key, func() { … })
	if c.Shortcut(cmd, ui.KeyS) && t != nil {
		a.saveTab(t, false)
	}
	closeTab := a.shortcut(scCloseTab)
	if c.Shortcut(cmd, ui.KeyW) || !closeTab.none() && c.Shortcut(closeTab.Mods, closeTab.Key) {
		if t != nil {
			a.requestCloseTab(t)
		} else {
			a.requestCloseFileEditor()
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if n := len(fe.tabs); n > 0 {
		// TODO(mygo 1.0): this handler changes fe.sel, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Shortcut(ui.Ctrl, ui.KeyTab, func() {
			fe.sel = (fe.sel + 1) % n
		})
		ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() {
			fe.sel = (fe.sel - 1 + n) % n
		})
	}
}

// editorTabStrip is the row of tabs: a file's name, a dot while it has
// changes, and a button that closes it.
func (a *App) editorTabStrip() {
	fe := &a.fe
	ui.Row().Style(style.Background(colors.sidebar), style.BorderColor(colors.line), style.Padding(0, 4, 0, 4), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		// TODO(mygo 1.0): ui.TabsBase takes a signal in 1.0, not a pointer: keep fe.sel in a *ui.Signal and pass it
		tabs := ui.TabsBase(&fe.sel)
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		tabs.List.Grow(1).MinWidth(0).Clip().Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, t := range fe.tabs {
				// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
				// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Row is an attribute now: put s.Direction(s.Horizontal) in the element's Style, given a signal or a function of the state
				tab := tabs.Tab().Row().Gap(6).AlignItems(style.Center).Padding(7, 6, 6, 12).
					MinWidth(0).Shrink(1).Tooltip(t.title()).BorderWidth(0, 1, 0, 0).BorderColor(colors.line)
				selected := i == fe.sel
				if selected {
					tab.Background(style.Palette.Background).BorderWidth(2, 1, 0, 0).BorderColor(colors.line).
						Padding(5, 6, 6, 12)
				}
				hovered := tab.Hovered()
				tab.Children(func() {
					if selected {
						ui.Box().Style(style.Position(style.Absolute), style.Top(-2), style.Left(0), style.Right(0), style.Height(2), style.Background(style.Palette.Accent))
					}
					ui.Icon(icons.Get("file-text")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					name := ui.Text(t.name()).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					if !selected {
						// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
						name.TextColor(style.Palette.TextMuted)
					}
					a.tabCloseButton(t, hovered || selected)
				})
			}
		})
	})
}

// tabCloseButton closes the tab; a tab with changes shows a dot in its
// place until the pointer is over it.
func (a *App) tabCloseButton(t *editTab, show bool) {
	label := locales.ScCloseTab()
	b := ui.Box().Key("close").Style(style.Width(18), style.Height(18), style.Align(style.Center), style.Justify(style.Center), style.Radius(4), style.NoShrink(true)).Role(ui.RoleButton).Label(label)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	over := b.Hovered()
	if over {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.Text.Alpha(0.08))
	}
	b.Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case t.modified() && !over:
			// TODO(mygo 1.0): .Background(style.Palette.Text.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(style.Palette.Text.Alpha(0.6)))
		case show || over:
			ui.Icon(icons.Get("x")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}
	})
	b.OnClick(func() {
		a.requestCloseTab(t)
	})
}

// editorToolbar is FinalShell's row of buttons above the text.
func (a *App) editorToolbar(t *editTab) {
	ready := t != nil && t.state == tabReady
	button := func(icon, label string, enabled bool, act func()) {
		b := widgets.IconButton(icon, label)
		if !enabled {
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			b.Style(ui.LiveOpacity(0.35))
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if b.Clicked() && enabled {
			act()
			// The keyboard back to the text, but for the bars these open.
			a.fe.refocus = icon != "search" && icon != "replace" && icon != "hash"
		}
	}
	run := func(cmd editor.Command) func() { return func() { t.code.Run(cmd) } }
	ui.Row().Style(style.Gap(2), style.Padding(3, 8), style.Align(style.Center), style.BorderColor(colors.line), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		button("save", locales.Save(), ready && !t.saving && a.sftpFor(t) != nil, func() { a.saveTab(t, false) })
		sep := func() {
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(colors.line), style.Margin(0, 4))
		}
		sep()
		button("undo-2", locales.Undo(), ready && t.code.Buffer.CanUndo(), run(editor.Undo))
		button("redo-2", locales.Redo(), ready && t.code.Buffer.CanRedo(), run(editor.Redo))
		sep()
		button("search", locales.Find(), ready, run(editor.Find))
		button("replace", locales.EditorReplace(), ready, run(editor.FindReplace))
		button("hash", locales.EditorGoToLine(), ready, run(editor.GoToLine))
		sep()
		wrap := widgets.IconButton("wrap-text", locales.EditorSoftWrap())
		if a.fe.wrap {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			wrap.Background(style.Palette.Accent.Alpha(0.14))
		}
		// TODO(mygo 1.0): this handler changes a.fe.wrap, a.fe.refocus, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		wrap.OnClick(func() {
			a.fe.wrap, a.fe.refocus = !a.fe.wrap, true
		})
		button("refresh-cw", locales.EditorReloadFromServer(), ready && !t.saving && a.sftpFor(t) != nil, func() {
			if t.modified() {
				t.conflict, t.conflictGone = true, false // asks: reload or overwrite
				return
			}
			a.reloadTab(t)
		})
		ui.Box().Style(style.Grow(1))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t != nil && (t.saving || t.state == tabLoading) {
			ui.Spinner()
		}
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
	if a.sftpFor(t) == nil {
		banner(colors.dangerBanner, style.Palette.Danger, "unplug", locales.EditorDisconnected(t.host), nil)
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if t.notUTF8 && t.enc == encUTF8 {
		banner(colors.warningBanner, style.Palette.Warning, "triangle-alert", locales.EditorNotUTF8(), func() {
			// TODO(mygo 1.0): this handler changes a.fe.refocus, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(locales.EditorReopenAs(string(encGB18030))).OnClick(func() {
				a.setEncoding(t, encGB18030)
				a.fe.refocus = true
			})
			// TODO(mygo 1.0): this handler changes t.notUTF8, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			widgets.IconButton("x", locales.Close()).OnClick(func() {
				t.notUTF8, a.fe.refocus = false, true
			})
		})
	}
}

// editorNotice fills the tab of a file not in the editor: reading it, too
// big, binary, or failed.
func (a *App) editorNotice(t *editTab) {
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12), style.Padding(24)).Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch t.state {
		case tabLoading:
			ui.Text(locales.EditorReading(t.name())).Style(style.FontSize(15))
			frac := -1.0
			if t.total > 0 {
				frac = float64(t.done) / float64(t.total)
			}
			ui.ProgressBar(frac).Style(style.Width(320)).Label(locales.EditorReading(t.name()))
			if t.total > 0 {
				widgets.Muted(locales.EditorProgress(formatSize(t.done), formatSize(t.total))).Style(style.FontSize(12))
			}
		case tabTooLarge:
			ui.Icon(icons.Get("file-text")).Style(style.FontSize(40), style.TextColor(style.Palette.TextMuted))
			ui.Text(locales.EditorTooLarge(t.name(), formatSize(t.total))).Style(style.FontSize(15), style.FontWeight(style.Bold))
			widgets.Muted(locales.EditorTooLargeBody(formatSize(maxEditSize)))
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Button(locales.ScCloseTab()).OnClick(func() {
					a.closeTab(t)
				})
				a.openWithAppButton(t, false)
				ui.PrimaryButton(locales.EditorOpenAnyway()).OnClick(func() {
					a.loadTab(t, true)
				})
			})
		case tabBinary:
			ui.Icon(icons.Get("file")).Style(style.FontSize(40), style.TextColor(style.Palette.TextMuted))
			ui.Text(locales.EditorBinary(t.name())).Style(style.FontSize(15), style.FontWeight(style.Bold))
			widgets.Muted(locales.EditorBinaryBody())
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Button(locales.ScCloseTab()).OnClick(func() {
					a.closeTab(t)
				})
				a.openWithAppButton(t, true)
			})
		case tabFailed:
			ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(36), style.TextColor(style.Palette.Danger))
			ui.Text(locales.EditorCannotOpen(t.name(), fileErrText(t.err, t.host))).Style(style.FontSize(15), style.TextAlign(style.Center))
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Button(locales.ScCloseTab()).OnClick(func() {
					a.closeTab(t)
				})
				ui.PrimaryButton(locales.Retry()).OnClick(func() {
					a.loadTab(t, false)
				})
			})
		}
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case t.opening:
			ui.Row().Style(style.Gap(6)).Children(func() {
				ui.Spinner()
				widgets.Muted(locales.EditorOpeningWithApp())
			})
		case t.openErr != nil:
			ui.Text(locales.EditorOpenWithAppFailed(fileErrText(t.openErr, t.host))).Style(style.TextColor(style.Palette.Danger))
		case t.openedWith != "":
			widgets.Muted(locales.EditorOpenedWithApp(t.openedWith)).Style(style.FontSize(12)).Selectable()
		}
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
	ok := !t.opening && a.sftpFor(t) != nil
	b.Disabled(!ok)
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if b.Clicked() && ok {
		a.openWithSystem(t)
	}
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
		small := func(s string) ui.Element { return ui.Text(s).Style(style.FontSize(12), style.SingleLine(true)) }
		status := ui.Row().Style(style.Gap(5), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Align(style.Center))
		status.Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case t.saving:
				small(locales.EditorSaving()).TextColor(style.Palette.TextMuted)
			case t.saveErr != nil:
				ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
				small(locales.EditorSaveFailed(fileErrText(t.saveErr, t.host))).TextColor(style.Palette.Danger).Selectable()
			case t.state == tabReady && a.sftpFor(t) == nil:
				small(locales.EditorNotConnected()).TextColor(style.Palette.Danger)
			case !t.savedAt.IsZero() && !t.modified():
				small(locales.EditorSaved()).TextColor(style.Palette.Success)
			}
		})
		if t.state != tabReady {
			return
		}
		item := func(s, label string) ui.Element {
			return small(s).TextColor(style.Palette.TextMuted).Padding(1, 6).Tooltip(label)
		}
		lang := locales.EditorPlainText()
		if l := t.code.Buffer.Language(); l != nil {
			lang = l.Name
		}
		item(lang, locales.EditorLanguage())
		pos := t.code.CursorPos()
		line := t.code.Buffer.Line(pos.Line)
		col := utf8.RuneCountInString(line[:min(pos.Col, len(line))]) + 1
		if item(locales.EditorLineCol(pos.Line+1, col), locales.EditorGoToLine()).Role(ui.RoleButton).Clicked() {
			t.code.Run(editor.GoToLine)
		}
		menu := func(s, label string, build func(m *ui.Menu)) {
			b := item(s, label).Role(ui.RoleButton).Radius(4)
			if b.Hovered() {
				b.Background(style.Palette.Text.Alpha(0.07))
			}
			b.Menu(build)
		}
		enc := string(t.enc)
		if t.bom {
			enc += " BOM"
		}
		menu(enc, locales.EditorEncoding(), func(m *ui.Menu) {
			for _, e := range textEncodings {
				// TODO(mygo 1.0): this handler changes a.fe.refocus, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				m.Item(string(e)).Checked(t.enc == e).OnClick(func() {
					a.setEncoding(t, e)
					a.fe.refocus = true
				})
			}
		})
		// The ending all lines have (CR too, which the menu does not
		// offer), or mixed; choosing one converts every line.
		ending := t.lineEndings().only()
		menu(endingName(ending), locales.EditorLineEndings(), func(m *ui.Menu) {
			for _, e := range []string{"\n", "\r\n"} {
				// TODO(mygo 1.0): this handler changes t.modKnown, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				m.Item(endingName(e)).Checked(ending == e).OnClick(func() {
					t.code.Buffer.SetLineEnding(e)
					t.modKnown = false // Modified compares endings, and the version stays
					a.fe.refocus = true
				})
			}
		})
	})
}

// editorQuestions ask before closing a tab or the window with changes,
// and before a save replaces a file that changed on the server.
func (a *App) editorQuestions() {
	fe := &a.fe
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if t := fe.askTab; t != nil {
		open := true
		buttons := []string{locales.DontSave(), locales.Cancel()}
		canSave := a.sftpFor(t) != nil
		if canSave {
			buttons = append(buttons, locales.Save())
		}
		body := locales.EditorUnsavedBody()
		if !canSave {
			body += "\n" + locales.EditorDisconnected(t.host)
		}
		// TODO(mygo 1.0): ui.AlertDialog takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
		// TODO(mygo 1.0): ui.AlertDialog returns nothing in 1.0: each button is a ui.AlertButton{Label, Destructive, OnClick} that runs what it does; Escape closes the alert, running none
		switch ui.AlertDialog(&open, locales.EditorUnsavedTitle(t.name()), body, buttons...) {
		case 0:
			a.closeTab(t)
		case 2:
			t.closeAfterSave = true
			a.saveTab(t, false)
		}
		if !open {
			fe.askTab, fe.refocus = nil, true
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if fe.askWindow {
		var names []string
		for _, t := range fe.tabs {
			if t.modified() {
				names = append(names, t.title())
			}
		}
		if len(names) == 0 {
			fe.askWindow, fe.refocus = false, true
			a.fe.discard = true
			a.closeWindow(WindowFileEditor)
			return
		}
		open := true
		// TODO(mygo 1.0): ui.AlertDialog takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
		// TODO(mygo 1.0): ui.AlertDialog returns nothing in 1.0: each button is a ui.AlertButton{Label, Destructive, OnClick} that runs what it does; Escape closes the alert, running none
		switch ui.AlertDialog(&open, locales.EditorUnsavedFiles(len(names)), strings.Join(names, "\n")+"\n\n"+locales.EditorUnsavedBody(),
			locales.DontSave(), locales.Cancel(), locales.SaveAll()) {
		case 0:
			fe.discard = true
			a.closeWindow(WindowFileEditor)
		case 2:
			a.saveAllAndClose()
		}
		if !open {
			fe.askWindow, fe.refocus = false, true
		}
	}
	i := slices.IndexFunc(fe.tabs, func(t *editTab) bool { return t.conflict })
	if i < 0 {
		return
	}
	t := fe.tabs[i]
	open := true
	title := locales.EditorConflict(t.name())
	if t.conflictGone {
		title = locales.EditorConflictGone(t.name())
	}
	// TODO(mygo 1.0): ui.AlertDialog takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.AlertDialog returns nothing in 1.0: each button is a ui.AlertButton{Label, Destructive, OnClick} that runs what it does; Escape closes the alert, running none
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch ui.AlertDialog(&open, title, locales.EditorConflictBody(), locales.Cancel(), locales.EditorReload(), locales.Overwrite()) {
	case 1:
		a.reloadTab(t)
	case 2:
		t.conflict, fe.refocus = false, true
		a.saveTab(t, true)
	}
	if !open {
		t.conflict, fe.refocus = false, true
		if !t.saving { // canceled: the tab stays
			t.closeAfterSave = false
		}
	}
}
