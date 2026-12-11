package app

import (
	"slices"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// maxParamHistory 是每个命令参数最多保留的历史值条数。
const maxParamHistory = 10

// quickInspector 保存命令列表下方展开的快捷面板状态。
type quickInspector struct {
	cmdID  string
	params []config.QuickParam
	values []string
}

// sync 根据最新的命令定义同步参数列表，保留同名参数的已输入值，新增参数预填默认值。
func (ins *quickInspector) sync(cmd *config.QuickCommand) {
	resolved := cmd.ResolvedParams()
	if slices.Equal(ins.params, resolved) {
		return
	}
	prev := make(map[string]string, len(ins.params))
	for i, p := range ins.params {
		if i < len(ins.values) {
			prev[p.Name] = ins.values[i]
		}
	}
	vals := make([]string, len(resolved))
	for i, p := range resolved {
		if v, ok := prev[p.Name]; ok {
			vals[i] = v
		} else if hist := paramHistoryFor(cmd, p.Name); len(hist) > 0 {
			vals[i] = hist[0]
		} else {
			vals[i] = p.Default
		}
	}
	ins.params = resolved
	ins.values = vals
}

// expanded 将快捷面板中当前输入的参数值替换进命令模板。
func (ins *quickInspector) expanded(text string) string {
	if len(ins.params) == 0 {
		return text
	}
	vals := make(map[string]string, len(ins.params))
	for i, p := range ins.params {
		if i < len(ins.values) {
			vals[p.Name] = ins.values[i]
		}
	}
	return config.ExpandQuickCommand(text, vals)
}

// initialParamValues 返回参数输入框的初始值：优先使用上次发送到终端执行过的值，
// 若没有历史记录则回退为参数的默认值。
func initialParamValues(cmd *config.QuickCommand, params []config.QuickParam) []string {
	vals := make([]string, len(params))
	for i, p := range params {
		if hist := paramHistoryFor(cmd, p.Name); len(hist) > 0 {
			vals[i] = hist[0]
		} else {
			vals[i] = p.Default
		}
	}
	return vals
}

// toggleQuickInspect 切换某条命令下方快捷面板的展开/收起状态。
func (a *App) toggleQuickInspect(cmd *config.QuickCommand) {
	if a.quickUI.inspect != nil && a.quickUI.inspect.cmdID == cmd.ID {
		a.quickUI.inspect = nil
		return
	}
	params := cmd.ResolvedParams()
	a.quickUI.inspect = &quickInspector{
		cmdID:  cmd.ID,
		params: params,
		values: initialParamValues(cmd, params),
	}
}

// recordParamHistory 记录本次发送到终端执行使用的非空参数值（去重并置顶，最多保留 maxParamHistory 条），
// 并持久化到 quickcommands.json，以便下次再次点击该命令时自动预填。
func (a *App) recordParamHistory(cmd *config.QuickCommand, params []config.QuickParam, values []string) {
	if cmd == nil || len(params) == 0 {
		return
	}
	changed := false
	for i, p := range params {
		if i >= len(values) {
			break
		}
		v := strings.TrimSpace(values[i])
		if v == "" {
			continue
		}
		if cmd.ParamHistory == nil {
			cmd.ParamHistory = map[string][]string{}
		}
		prev := cmd.ParamHistory[p.Name]
		if len(prev) > 0 && prev[0] == v {
			continue
		}
		list := slices.DeleteFunc(slices.Clone(prev), func(x string) bool { return x == v })
		list = append([]string{v}, list...)
		if len(list) > maxParamHistory {
			list = list[:maxParamHistory]
		}
		cmd.ParamHistory[p.Name] = list
		changed = true
	}
	if changed {
		a.saveQuick()
	}
}

// paramHistoryFor 返回指定命令参数的历史值列表（最新值排在最前）。
func paramHistoryFor(cmd *config.QuickCommand, paramName string) []string {
	if cmd == nil || cmd.ParamHistory == nil {
		return nil
	}
	return cmd.ParamHistory[paramName]
}

// quickInspectPanel 渲染命令按钮列表下方的快捷查看与参数输入面板：
// 第 1 行显示命令名称徽章、实时单行预览、编辑按钮与关闭按钮；
// 第 2 行（若命令包含占位符）显示各参数的快速输入框及历史选择按钮；
// 第 3 行居中显示“发送到”目标选择与“发送”按钮。
func (a *App) quickInspectPanel(c *ui.Context, store *config.QuickCommands, s *Session, live bool) {
	ins := a.quickUI.inspect
	if ins == nil {
		return
	}
	cmd := store.Command(ins.cmdID)
	if cmd == nil {
		a.quickUI.inspect = nil
		return
	}
	ins.sync(cmd)
	expanded := ins.expanded(cmd.Text)
	preview := oneLine(expanded)
	submit := false

	ui.Column(c.Key("quick-inspect")).FillWidth().Shrink(0).
		BorderWidth(1, 0, 0, 0).BorderColor(colors.line).
		Background(theme.Surface).Padding(8, 10).Gap(8).Children(func() {
		// 第 1 行：名称徽章 + 命令单行预览 + 编辑按钮 + 关闭按钮
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, cmd.Title()).Bold().FontSize(12).
				TextColor(theme.Background).Background(theme.Accent).
				Padding(2, 8).Radius(4).SingleLine().Shrink(0)
			previewEl := ui.Text(c, preview).Font("monospace").FontSize(12).
				SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			quickCommandTooltip(c, previewEl, expanded)
			if ui.Button(c.Key("inspect-edit"), locales.Edit()).Shrink(0).Clicked() {
				a.editQuickCommand(cmd)
			}
			if widgets.IconButton(c.Key("inspect-close"), "x", locales.Close()).Size(24, 24).Clicked() {
				a.quickUI.inspect = nil
			}
		})

		// 第 2 行：参数快速输入与历史选择（仅含占位符时显示）
		if len(ins.params) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
				for i, p := range ins.params {
					ui.Row(c.Key("inspect-param-" + strconv.Itoa(i))).Gap(6).AlignItems(ui.Center).
						Grow(1).Basis(220).MinWidth(180).Children(func() {
						ui.Text(c, p.Name).FontSize(12).SingleLine().Shrink(0)
						in := ui.TextInput(c.Key("val"), &ins.values[i]).Label(p.Name).Grow(1).MinWidth(80)
						if in.Submitted() {
							submit = true
						}
						hist := paramHistoryFor(cmd, p.Name)
						ui.MenuButton(c.Key("hist"), locales.CmdBarHistory(), func(m *ui.Menu) {
							for idx, h := range hist {
								if m.Item(h).ID("h-" + strconv.Itoa(idx)).Chosen() {
									ins.values[i] = h
								}
							}
						}).Disabled(len(hist) == 0).Shrink(0)
					})
				}
			})
		}

		// 第 3 行：发送到目标选择 + 发送主按钮
		ui.Row(c).FillWidth().Gap(8).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			a.quickTarget(c, "quick-inline")
			if ui.PrimaryButton(c.Key("inspect-send"), locales.QuickSend()).Disabled(!live).Clicked() {
				submit = true
			}
		})
	})

	if submit && live && a.quickUI.inspect == ins {
		a.recordParamHistory(cmd, ins.params, ins.values)
		a.sendQuickText(c, s, expanded, cmd.Enter)
	}
}
