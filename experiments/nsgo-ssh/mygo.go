//go:build mygo

package main

import (
	"context"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

type myPane struct {
	term       *terminal.Terminal
	open       bool
	query      string
	focus      bool
	focusQuery uint64
}

func newMyPane(shell *closeShell) (*myPane, error) {
	th := terminal.DarkTheme()
	th.Background, th.Foreground = myColor(terminalBackground), myColor(terminalForeground)
	t, err := terminal.New(terminal.Options{
		Conn: shell, Font: terminal.Font{Family: "monospace", Size: 13},
		Theme: th, DarkTheme: th, NoBlink: true,
		OpenLink: func(string) bool { return true },
	})
	if err != nil {
		shell.Close()
		return nil, err
	}
	return &myPane{term: t, focus: true}, nil
}

func showSession(c *connection, shell *closeShell, lang string) error {
	first, err := newMyPane(shell)
	if err != nil {
		return err
	}
	defer first.term.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var second *myPane
	defer func() {
		if second != nil {
			second.term.Close()
		}
	}()
	active := first
	var win *mygo.Window
	vertical, pending, status := false, false, ""
	ratio := float32(50)
	split := func(down bool) {
		if pending || second != nil || !myAlive(first) {
			return
		}
		pending, status = true, ""
		go func() {
			sh, err := c.shell()
			if err != nil {
				win.Update(func() { pending, status = false, err.Error() })
				return
			}
			owned := &closeShell{Shell: sh}
			stop := context.AfterFunc(ctx, func() { owned.Close() })
			win.Update(func() {
				pending = false
				if !stop() || ctx.Err() != nil {
					owned.Close()
					return
				}
				pane, err := newMyPane(owned)
				if err != nil {
					status = err.Error()
					return
				}
				second, active, vertical, ratio = pane, pane, down, 50
			})
		}()
	}
	find := func() { active.open = true; active.focusQuery++ }
	view := func(cx *ui.Context) {
		d := ui.Alt
		mod := ui.Ctrl
		if runtime.GOOS == "darwin" {
			d, mod = ui.Cmd, ui.Cmd
		}
		if cx.Shortcut(d, ui.KeyD) {
			split(false)
		}
		if cx.Shortcut(d|ui.Shift, ui.KeyD) {
			split(true)
		}
		if cx.Shortcut(mod, ui.KeyF) {
			find()
		}
		ui.Row(cx).Fill().Background(myColor(chrome)).Children(func() {
			ui.Column(cx.Key("sidebar")).Width(sidebarWidth).FillHeight().Padding(10).Gap(8).Children(func() {
				ui.Text(cx, c.msg.SessionsTitle(1)).FontSize(13).TextColor(myColor(ink))
				ui.Column(cx).Background(myColor(activeColor)).Radius(6).Padding(9).Children(func() {
					ui.Text(cx, c.target).FontSize(13).TextColor(myColor(0xffffff))
				})
				text := "SSH"
				if !myAlive(first) && (second == nil || !myAlive(second)) {
					text = c.msg.NotConnected()
				}
				ui.Text(cx, text).FontSize(12).TextColor(myColor(muted))
			})
			ui.Column(cx.Key("session")).Fill().MinWidth(0).Children(func() {
				ui.Row(cx.Key("toolbar")).Padding(6).Gap(6).Children(func() {
					disabled := pending || second != nil || !myAlive(first)
					if ui.Button(cx.Key("split-right"), c.msg.SplitRight()).Disabled(disabled).Clicked() {
						split(false)
					}
					if ui.Button(cx.Key("split-down"), c.msg.SplitDown()).Disabled(disabled).Clicked() {
						split(true)
					}
					if ui.Button(cx.Key("close-pane"), c.msg.ClosePane()).Disabled(second == nil).Clicked() {
						p := second
						second, active, first.focus = nil, first, true
						p.term.Close()
					}
					if ui.Button(cx.Key("find"), c.msg.Find()).Clicked() {
						find()
					}
					if status != "" {
						ui.Text(cx, status).FontSize(12).TextColor(myColor(muted))
					}
				})
				a := func() { renderMyPane(cx.Key("left"), first, &active) }
				b := func() { renderMyPane(cx.Key("right"), second, &active) }
				switch {
				case second == nil:
					a()
				case vertical:
					ui.SplitVerticalPercent(cx.Key("vertical"), &ratio, a, b).Fill().SplitReset(50)
				default:
					ui.SplitPercent(cx.Key("horizontal"), &ratio, a, b).Fill().SplitReset(50)
				}
			})
		})
	}
	mygo.App.SetLocale(lang)
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{Title: "FinallyShell · MyGo", Width: windowWidth, Height: windowHeight, Content: ui.View(view), Page: mygo.PageOptions{DevTools: mygo.DevToolsDisabled}})
		win.OnClosed(func() { cancel(); mygo.App.Quit() })
	})
	return mygo.App.Run()
}

func myAlive(p *myPane) bool {
	select {
	case <-p.term.Done():
		return false
	default:
		return true
	}
}

func renderMyPane(cx *ui.Context, p *myPane, active **myPane) {
	ui.Box(cx).Fill().MinWidth(0).MinHeight(0).Clip().Children(func() {
		term := terminal.View(cx.Key("terminal"), p.term).Fill()
		if p.focus {
			term.Focus()
			p.focus = false
		}
		if term.Focused() {
			*active = p
		}
		if p.open {
			s := p.term.SearchStatus()
			n, before := max(0, s.Selected-1), max(0, s.Selected-1)
			ui.Box(cx.Key(p.focusQuery)).Absolute().Top(0).Right(10).Width(280).MaxWidthPercent(94).
				Radius(0, 0, 6, 6).Clip().Children(func() {
				bar := ui.FindBar(cx, &p.open, &p.query, s.Total, &n)
				switch {
				case !p.open:
					p.term.EndSearch()
					term.Focus()
				case p.query != s.Text:
					p.term.Search(p.query)
				case bar.Changed() && n != before && s.Total > 1:
					if (n-before+s.Total)%s.Total == 1 {
						p.term.SearchNext()
					} else {
						p.term.SearchPrevious()
					}
				}
			})
		}
	})
}

func myColor(rgb uint32) ui.Color { return ui.RGB(uint8(rgb>>16), uint8(rgb>>8), uint8(rgb)) }
