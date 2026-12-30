package app

import (
	"fmt"
	"slices"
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
	save := a.on(func() {
		if a.quickUI.ed == ed {
			a.saveQuickEditor()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(18, 20, 8, 20)).Children(func() {
			ui.Form(func() {
				ui.Field(locales.FieldName(), func() {
					in := ui.TextInput(a.bound(&ed.name)).Placeholder(locales.QuickNamePlaceholder()).OnSubmit(save).Style(s.Width(s.Fill))
					if ed.id == "" {
						in.AutoFocus()
					}
				})
				ui.Field(locales.QuickFieldGroup(), func() {
					ui.Select(a.bind(func() string {
						ids, labels := quickGroupChoices(store)
						return labels[max(slices.Index(ids, ed.group), 0)]
					}, func(label string) {
						ids, labels := quickGroupChoices(store)
						if i := slices.Index(labels, label); i >= 0 {
							ed.group = ids[i]
						}
					}), a.live(func() []string {
						_, labels := quickGroupChoices(store)
						return labels
					})).Style(s.Width(s.Fill))
				})
				ui.Field(locales.QuickFieldCommand(), func() {
					area := ui.TextArea(a.bound(&ed.text)).Lines(5, 9).Style(s.Font("monospace"), s.Width(s.Fill))
					if ed.id != "" {
						area.AutoFocus()
					}
				}).Error(a.live(func() string {
					if ed.checked {
						return ed.problem()
					}
					return ""
				}))
				ui.Field("", func() {
					ui.Checkbox(a.bound(&ed.enter), locales.QuickEnter())
				}).Description(a.live(func() string {
					if ed.enter {
						return locales.QuickEnterOn()
					}
					return locales.QuickEnterOff()
				}))
			})
		})
		ui.Row().Style(s.Gap(8), s.Padding(10, 20, 16, 20), s.Align(s.Center)).Children(func() {
			ui.Text(a.live(func() string {
				if ed.saveErr == nil {
					return ""
				}
				return locales.ErrSaveFailed(ed.saveErr.Error())
			})).Style(s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0))
			ui.Button(locales.Cancel()).OnClick(a.on(func() { a.closeWindow(WindowQuickCommand) }))
			ui.PrimaryButton(locales.Save()).OnClick(save)
		})
	})
}
