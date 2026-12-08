package app

import (
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// WindowQuickRun 是包含占位符的快捷命令在发送前的参数填写窗口。
const WindowQuickRun WindowKind = "quickRun"

// quickRunner 保存参数填写窗口的当前状态。
type quickRunner struct {
	session  *Session
	cmd      *config.QuickCommand
	params   []config.QuickParam
	values   []string
	putInBar bool // true 表示确认后放入命令输入框，false 表示直接发送到终端
}

// expanded 将用户当前输入的参数值替换进命令模板，生成最终待发送的命令文本。
func (r *quickRunner) expanded() string {
	vals := make(map[string]string, len(r.params))
	for i, p := range r.params {
		vals[p.Name] = r.values[i]
	}
	return config.ExpandQuickCommand(r.cmd.Text, vals)
}

// openQuickRun 打开（或切换）参数填写窗口，优先预填上次发送的参数值，无记录时回退为默认值。
// putInBar 为 true 时，确认后将替换结果放入命令输入框；否则直接发送到终端。
func (a *App) openQuickRun(s *Session, cmd *config.QuickCommand, params []config.QuickParam, putInBar bool) {
	vals := initialParamValues(cmd, params)
	runner := &quickRunner{
		session:  s,
		cmd:      cmd,
		params:   params,
		values:   vals,
		putInBar: putInBar,
	}
	a.quickUI.run = runner
	if a.windowOpen(WindowQuickRun) {
		a.plat.FocusWindow(WindowQuickRun)
		a.redraw()
		return
	}
	a.openWindow(WindowSpec{
		Kind:  WindowQuickRun,
		Title: locales.QuickRunTitle,
		Width: 540, Height: 380,
		MinWidth: 420, MinHeight: 300,
		Closed: func() {
			if a.quickUI.run == runner {
				a.quickUI.run = nil
			}
		},
	}, a.quickRunView)
}

// quickRunView 渲染参数填写与实时命令预览窗口，支持回车直接发送。
func (a *App) quickRunView(c *ui.Context) {
	r := a.quickUI.run
	if r == nil {
		return
	}
	expanded := r.expanded()
	canSubmit := len(a.sendTargets(r.session)) > 0
	actionLabel := locales.QuickSend()
	if r.putInBar {
		canSubmit = r.session != nil && barLive(r.session) && a.commandBarOn()
		actionLabel = locales.QuickPutInBar()
	}
	submit := false

	ui.Column(c).Fill().Children(func() {
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(18, 20, 8, 20).Gap(12).Children(func() {
			ui.Text(c, r.cmd.Title()).Bold().FontSize(14).SingleLine().Ellipsis("…")
			ui.Form(c, func() {
				for i, p := range r.params {
					ui.Field(c, p.Name, func() {
						in := ui.TextInput(c.Key("val-"+strconv.Itoa(i)), &r.values[i]).Label(p.Name).FillWidth()
						if i == 0 {
							in.AutoFocus()
						}
						if in.Submitted() {
							submit = true
						}
					})
				}
			})
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				widgets.Muted(c, locales.QuickRunPreview()).FontSize(12)
				ui.Column(c).FillWidth().Padding(8, 10).Radius(5).Border(1, theme.Border).Background(theme.Surface).Children(func() {
					ui.Text(c, expanded).Font("monospace").FontSize(12)
				})
			})
		})
		ui.Row(c).Gap(8).Padding(10, 20, 16, 20).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, locales.Cancel()).Clicked() {
				a.closeWindow(WindowQuickRun)
			}
			if ui.PrimaryButton(c, actionLabel).Disabled(!canSubmit).Clicked() {
				submit = true
			}
		})
	})
	if submit && canSubmit && a.quickUI.run == r {
		if r.putInBar {
			a.putInBar(c, r.session, strings.TrimRight(expanded, "\r\n"))
		} else {
			a.recordParamHistory(r.cmd, r.params, r.values)
			a.sendQuickText(c, r.session, expanded, r.cmd.Enter)
		}
		a.closeWindow(WindowQuickRun)
	}
}
