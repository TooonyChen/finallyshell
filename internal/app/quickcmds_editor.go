package app

import (
	"fmt"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WindowQuickCommand is the editor of a quick command (quickcmds.go),
// FinalShell's: its name, its group, its text and whether Enter follows
// each line. One at a time, as the connection editor.
const WindowQuickCommand WindowKind = "quickCommand"

// quickEditor is what the editor shows, until Save keeps it.
type quickEditor struct {
	id                string // the command edited; "" for a new one
	name, group, text string
	enter             bool
	checked           bool  // Save was pressed: the error shows
	saveErr           error // why saving failed
}

// newQuickCommand opens the editor on a new command, in the group shown.
func (a *App) newQuickCommand() { a.openQuickEditor(nil) }

// editQuickCommand opens the editor on cmd.
func (a *App) editQuickCommand(cmd *config.QuickCommand) { a.openQuickEditor(cmd) }

// openQuickEditor opens the editor on cmd, nil for a new one, or brings
// the open one to the front, whatever it edits.
func (a *App) openQuickEditor(cmd *config.QuickCommand) {
	if a.windowOpen(WindowQuickCommand) {
		a.plat.FocusWindow(WindowQuickCommand)
		return
	}
	ed := &quickEditor{group: a.quickUI.group, enter: true}
	title := locales.QuickNewCommand
	if cmd != nil {
		ed.id, ed.name, ed.group, ed.text, ed.enter = cmd.ID, cmd.Name, cmd.Group, cmd.Text, cmd.Enter
		title = locales.QuickEditCommand
	}
	a.quickUI.ed = ed
	a.openWindow(WindowSpec{
		Kind:  WindowQuickCommand,
		Title: title,
		Width: 560, Height: 380,
		MinWidth: 460, MinHeight: 360,
		Closed: func() {
			if a.quickUI.ed == ed {
				a.quickUI.ed = nil
			}
		},
	}, a.quickEditorView)
}

// problem is what is wrong with the fields, "" for nothing.
func (ed *quickEditor) problem() string {
	if strings.TrimSpace(ed.text) == "" {
		return locales.QuickErrCommand()
	}
	return ""
}

// saveQuickEditor keeps the editor's command and closes it, unless its
// text is empty or saving fails. A command deleted while the editor was
// open comes back.
func (a *App) saveQuickEditor() {
	ed := a.quickUI.ed
	ed.checked = true
	if ed.problem() != "" {
		return
	}
	store := a.quick()
	cmd := store.Command(ed.id)
	if cmd == nil {
		cmd = &config.QuickCommand{}
		store.AddCommand(cmd, "")
		ed.id = cmd.ID
	}
	cmd.Name = oneLine(ed.name)
	cmd.Group = ""
	if store.Group(ed.group) != nil {
		cmd.Group = ed.group
	}
	// Trailing blanks are kept: a command typed without Enter may end in
	// one, for what the user types after it.
	cmd.Text = strings.TrimRight(ed.text, "\r\n")
	cmd.Enter = ed.enter
	if ed.saveErr = a.saveQuick(); ed.saveErr != nil {
		return
	}
	a.closeWindow(WindowQuickCommand)
}

// quickGroupChoices are the editor's group choices: No group, then the
// groups. The select picks by label, so every label is unique: a name
// already taken, by another group or by a label made before it, gets the
// first " (n)" that no other label has, as Logs, Logs (2) and a group
// named Logs (2), which becomes Logs (2) (2).
func quickGroupChoices(store *config.QuickCommands) (ids, labels []string) {
	ids, labels = []string{""}, []string{locales.QuickNoGroup()}
	used := map[string]bool{labels[0]: true}
	for _, g := range store.Groups {
		ids = append(ids, g.ID)
		labels = append(labels, uniqueQuickLabel(g.Name, used))
	}
	return ids, labels
}

func uniqueQuickLabel(name string, used map[string]bool) string {
	label := name
	for n := 2; used[label]; n++ {
		label = fmt.Sprintf("%s (%d)", name, n)
	}
	used[label] = true
	return label
}

// quickEditorView is the editor's window: Enter in the name saves, and
// Escape cancels.
func (a *App) quickEditorView() {
	ed := a.quickUI.ed
	if ed == nil {
		return
	}
	store := a.quick()
	submit := false
	var problem string
	if ed.checked {
		problem = ed.problem()
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(18, 20, 8, 20)).Children(func() {
			ui.Form(func() {
				ui.Field(locales.FieldName(), func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ed.name in a *ui.Signal and pass it
					in := ui.TextInput(&ed.name).Placeholder(locales.QuickNamePlaceholder()).Style(s.Width(s.Fill))
					if ed.id == "" {
						in.AutoFocus()
					}
					// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
					submit = in.Submitted()
				})
				ui.Field(locales.QuickFieldGroup(), func() {
					ids, labels := quickGroupChoices(store)
					chosen := labels[0]
					for i, id := range ids {
						if id == ed.group {
							chosen = labels[i]
						}
					}
					// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
					// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if ui.Select(&chosen, labels).Style(s.Width(s.Fill)).Changed() {
						for i, l := range labels {
							if l == chosen {
								ed.group = ids[i]
							}
						}
					}
				})
				ui.Field(locales.QuickFieldCommand(), func() {
					// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep ed.text in a *ui.Signal and pass it
					area := ui.TextArea(&ed.text).Lines(5, 9).Style(s.Font("monospace"), s.Width(s.Fill))
					if ed.id != "" {
						area.AutoFocus()
					}
				}).Error(problem)
				hint := locales.QuickEnterOn()
				if !ed.enter {
					hint = locales.QuickEnterOff()
				}
				ui.Field("", func() {
					// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep ed.enter in a *ui.Signal and pass it
					ui.Checkbox(&ed.enter, locales.QuickEnter())
				}).Description(hint)
			})
		})
		ui.Row().Style(s.Gap(8), s.Padding(10, 20, 16, 20), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ed.saveErr != nil {
				ui.Text(locales.ErrSaveFailed(ed.saveErr.Error())).Style(s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0))
			} else {
				ui.Spacer()
			}
			ui.Button(locales.Cancel()).OnClick(func() {
				a.closeWindow(WindowQuickCommand)
			})
			// TODO(mygo 1.0): this handler changes submit, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.PrimaryButton(locales.Save()).OnClick(func() {
				submit = true
			})
		})
	})
	if submit && a.quickUI.ed == ed {
		a.saveQuickEditor()
	}
}
