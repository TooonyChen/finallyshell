package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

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
	params            []config.QuickParam // 独立参数列表（名称与默认值）
	// textAnchor、textCaret 记录命令输入框最近一次的光标/选区位置（rune 偏移），
	// 用于在点击“插入”按钮时将占位符插入到光标所在位置（或替换当前选区）。
	textAnchor, textCaret int
	hasTextCursor         bool
	setTextCursor         bool
	checked               bool  // Save was pressed: the error shows
	saveErr               error // why saving failed
}

// insertPlaceholder 将 {{name}} 插入到命令输入框当前记录的光标位置（若存在选区则替换选区），
// 若尚未记录过光标位置则追加到文本末尾，并安排下一帧将光标移到新插入的占位符后方。
func (ed *quickEditor) insertPlaceholder(name string) {
	placeholder := "{{" + name + "}}"
	runes := []rune(ed.text)
	n := len(runes)
	start, end := n, n
	if ed.hasTextCursor {
		a := max(0, min(ed.textAnchor, n))
		b := max(0, min(ed.textCaret, n))
		start, end = min(a, b), max(a, b)
	}
	ins := []rune(placeholder)
	out := make([]rune, 0, n-(end-start)+len(ins))
	out = append(out, runes[:start]...)
	out = append(out, ins...)
	out = append(out, runes[end:]...)
	ed.text = string(out)
	pos := start + utf8.RuneCountInString(placeholder)
	ed.textAnchor, ed.textCaret = pos, pos
	ed.hasTextCursor = true
	ed.setTextCursor = true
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
		ed.params = slices.Clone(cmd.Params)
		title = locales.QuickEditCommand
	}
	a.quickUI.ed = ed
	a.openWindow(WindowSpec{
		Kind:  WindowQuickCommand,
		Title: title,
		Width: 580, Height: 480,
		MinWidth: 480, MinHeight: 420,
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

// paramProblem 校验参数列表：参数名不能为空、不能包含花括号或换行符，且不能重复。
func (ed *quickEditor) paramProblem() string {
	seen := map[string]bool{}
	for _, p := range ed.params {
		name := strings.TrimSpace(p.Name)
		if name == "" || strings.ContainsAny(name, "{}\r\n") {
			return locales.QuickErrParamName()
		}
		if seen[name] {
			return locales.QuickErrParamDup(name)
		}
		seen[name] = true
	}
	return ""
}

// saveQuickEditor keeps the editor's command and closes it, unless its
// text is empty or saving fails. A command deleted while the editor was
// open comes back.
func (a *App) saveQuickEditor() {
	ed := a.quickUI.ed
	ed.checked = true
	if ed.problem() != "" || ed.paramProblem() != "" {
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
	if len(ed.params) > 0 {
		params := make([]config.QuickParam, len(ed.params))
		for i, p := range ed.params {
			params[i] = config.QuickParam{
				Name:    strings.TrimSpace(p.Name),
				Default: p.Default,
			}
		}
		cmd.Params = params
	} else {
		cmd.Params = nil
	}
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
func (a *App) quickEditorView(c *ui.Context) {
	ed := a.quickUI.ed
	if ed == nil {
		return
	}
	store := a.quick()
	submit := false
	var problem, paramProblem string
	if ed.checked {
		problem = ed.problem()
		paramProblem = ed.paramProblem()
	}
	ui.Column(c).Fill().Children(func() {
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(18, 20, 8, 20).Children(func() {
			ui.Form(c, func() {
				ui.Field(c, locales.FieldName(), func() {
					in := ui.TextInput(c, &ed.name).Placeholder(locales.QuickNamePlaceholder()).FillWidth()
					if ed.id == "" {
						in.AutoFocus()
					}
					submit = in.Submitted()
				})
				ui.Field(c, locales.QuickFieldGroup(), func() {
					ids, labels := quickGroupChoices(store)
					chosen := labels[0]
					for i, id := range ids {
						if id == ed.group {
							chosen = labels[i]
						}
					}
					if ui.Select(c, &chosen, labels).FillWidth().Changed() {
						for i, l := range labels {
							if l == chosen {
								ed.group = ids[i]
							}
						}
					}
				})
				ui.Field(c, locales.QuickFieldCommand(), func() {
					area := ui.TextArea(c, &ed.text).Font("monospace").Lines(5, 9).FillWidth()
					if ed.id != "" && !ed.setTextCursor {
						area.AutoFocus()
					}
					if ed.setTextCursor {
						area.Focus().SetTextSelection(ed.textCaret, ed.textCaret)
						ed.setTextCursor = false
					} else if area.Focused() {
						ed.textAnchor, ed.textCaret = area.TextAnchorCaret()
						ed.hasTextCursor = true
					}
				}).Error(problem)
				ui.Field(c, locales.QuickFieldParams(), func() {
					removeIdx := -1
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						for i := range ed.params {
							p := &ed.params[i]
							ui.Row(c.Key("param-" + strconv.Itoa(i))).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
								ui.TextInput(c.Key("name"), &p.Name).Placeholder(locales.QuickParamName()).Grow(1).MinWidth(0)
								ui.TextInput(c.Key("default"), &p.Default).Placeholder(locales.QuickParamDefault()).Grow(1).MinWidth(0)
								paramName := strings.TrimSpace(p.Name)
								canInsert := paramName != "" && !strings.ContainsAny(paramName, "{}\r\n")
								ins := ui.Button(c.Key("insert"), locales.QuickParamInsert()).Disabled(!canInsert).Shrink(0)
								if ins.Clicked() && canInsert {
									ed.insertPlaceholder(paramName)
									c.Invalidate()
								}
								if widgets.IconButton(c.Key("remove"), "trash-2", locales.Delete()).Size(26, 26).Clicked() {
									removeIdx = i
								}
							})
						}
						ui.Row(c).AlignItems(ui.Center).Children(func() {
							add := ui.Button(c.Key("add-param"), "").Label(locales.QuickParamAdd()).Shrink(0).Children(func() {
								ui.Icon(c, icons.Get("plus")).FontSize(13)
								ui.Text(c, locales.QuickParamAdd()).SingleLine()
							})
							if add.Clicked() {
								ed.params = append(ed.params, config.QuickParam{})
							}
						})
					})
					if removeIdx >= 0 {
						ed.params = slices.Delete(ed.params, removeIdx, removeIdx+1)
					}
				}).Description(locales.QuickParamHint()).Error(paramProblem)
				hint := locales.QuickEnterOn()
				if !ed.enter {
					hint = locales.QuickEnterOff()
				}
				ui.Field(c, "", func() {
					ui.Checkbox(c, &ed.enter, locales.QuickEnter())
				}).Description(hint)
			})
		})
		ui.Row(c).Gap(8).Padding(10, 20, 16, 20).AlignItems(ui.Center).Children(func() {
			if ed.saveErr != nil {
				ui.Text(c, locales.ErrSaveFailed(ed.saveErr.Error())).TextColor(theme.Danger).Grow(1).MinWidth(0)
			} else {
				ui.Spacer(c)
			}
			if ui.Button(c, locales.Cancel()).Clicked() {
				a.closeWindow(WindowQuickCommand)
			}
			if ui.PrimaryButton(c, locales.Save()).Clicked() {
				submit = true
			}
		})
	})
	if submit && a.quickUI.ed == ed {
		a.saveQuickEditor()
	}
}
