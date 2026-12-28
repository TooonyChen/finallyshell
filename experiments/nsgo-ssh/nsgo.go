//go:build !mygo

package main

import (
	"context"
	"fmt"
	"runtime"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/terminal"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

type nsPane struct {
	term  *terminal.Terminal
	ref   terminal.Ref
	alive *core.Signal[bool]
	find  *core.Signal[bool]
	query *core.Signal[string]
	count *core.Signal[terminal.SearchStatus]
}

func newNSPane(cx *core.Scope, shell *closeShell) (*nsPane, error) {
	p := &nsPane{
		alive: core.NewSignal(cx, true), find: core.NewSignal(cx, false),
		query: core.NewSignal(cx, ""), count: core.NewSignal(cx, terminal.SearchStatus{}),
	}
	term, err := terminal.New(terminal.Options{
		Conn:     shell,
		OnExit:   func(int) { cx.Post(func() { p.alive.Set(false) }) },
		OnSearch: p.count.Set,
	})
	if err != nil {
		shell.Close()
		return nil, err
	}
	p.term = term
	return p, nil
}

func showSession(c *connection, shell *closeShell, lang string) error {
	if err := terminal.Load(); err != nil {
		return err
	}
	nsgo.Run(func(cx *core.Scope) core.Node {
		desktop.SetTitle(cx, "FinallyShell · NSGo")
		cx.SetLocale(lang)
		return nsSession(cx, c, shell)
	}, nsgo.WindowSize(windowWidth, windowHeight), nsgo.LaunchFiles(nil))
	return nil
}

func nsSession(cx *core.Scope, c *connection, shell *closeShell) core.Node {
	first, err := newNSPane(cx, shell)
	if err != nil {
		return core.Text{Content: err.Error()}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cx.Cleanup(cancel)
	cx.Cleanup(func() { first.term.Close() })
	second := core.NewSignal[*nsPane](cx, nil)
	active := core.NewSignal(cx, first)
	axis := core.NewSignal(cx, base.Horizontal)
	pending := core.NewSignal(cx, false)
	status := core.NewSignal(cx, "")
	cx.Cleanup(func() {
		if p := second.GetUntracked(); p != nil {
			p.term.Close()
		}
	})
	split := func(a base.Axis) {
		if pending.GetUntracked() || second.GetUntracked() != nil || !first.alive.GetUntracked() {
			return
		}
		pending.Set(true)
		status.Set("")
		go func() {
			sh, err := c.shell()
			if err != nil {
				cx.Post(func() { pending.Set(false); status.Set(err.Error()) })
				return
			}
			owned := &closeShell{Shell: sh}
			stop := context.AfterFunc(ctx, func() { owned.Close() })
			cx.Post(func() {
				pending.Set(false)
				if !stop() || ctx.Err() != nil {
					owned.Close()
					return
				}
				pane, err := newNSPane(cx, owned)
				if err != nil {
					status.Set(err.Error())
					return
				}
				axis.Set(a)
				active.Set(pane)
				second.Set(pane)
			})
		}()
	}
	closeSplit := func() {
		if p := second.GetUntracked(); p != nil {
			second.Set(nil)
			active.Set(first)
			p.term.Close()
			first.ref.Focus()
		}
	}
	find := func() { active.GetUntracked().find.Set(true) }
	right, down := shortcutModifier()+"+d", shortcutModifier()+"+shift+d"
	cx.OnKey(right, func() { split(base.Horizontal) })
	cx.OnKey(down, func() { split(base.Vertical) })
	cx.OnKey("mod+f", find)
	button := func(id, label string, disabled func() bool, act func()) core.Node {
		return ui.Button{Text: label, TestID: id, Variant: ui.ButtonSecondary, Disabled: disabled, OnPress: act}
	}
	disableSplit := func() bool { return pending.Get() || second.Get() != nil || !first.alive.Get() }
	pass := []string{right, down, "mod+f"}
	if runtime.GOOS == "linux" {
		// Let GTK start Unicode composition instead of sending Ctrl+Shift+U to SSH.
		pass = append(pass, "ctrl+shift+u")
	}
	render := func(p *nsPane, id string, autoFocus bool) core.Node {
		return nsPaneView(p, id, autoFocus, pass, c, func() { active.Set(p) })
	}
	fill := core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinHeight: core.Pt(0), MinWidth: core.Pt(0)}
	paneGroup := core.Dynamic(func(cx *core.Scope) core.Node {
		layout := axis.Get()
		minSize := core.Points(110)
		if layout == base.Vertical {
			minSize = 60
		}
		return ui.ResizablePanelGroup{
			TestID: "panes", Axis: layout, Style: fill, HandleLabel: c.msg.PaneGrip(),
			Panels: []base.ResizablePanel{
				{MinSize: minSize, Children: []core.Node{render(first, "left", true)}},
				{MinSize: minSize, Visible: func() bool { return second.Get() != nil },
					Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
						if p := second.Get(); p != nil {
							return render(p, "right", true)
						}
						return nil
					})}},
			},
		}
	})
	toolbar := core.View{Style: core.Style{
		Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Padding: core.Symmetric(9, 6),
		Background: core.RGB(chrome), Borders: core.Edges{Bottom: 1}, BorderColor: core.RGB(lineColor),
	}, Children: []core.Node{
		button("split-right", c.msg.SplitRight(), disableSplit, func() { split(base.Horizontal) }),
		button("split-down", c.msg.SplitDown(), disableSplit, func() { split(base.Vertical) }),
		button("close-pane", c.msg.ClosePane(), func() bool { return second.Get() == nil }, closeSplit),
		button("find", c.msg.Find(), nil, find),
		core.Text{ContentFunc: status.Get, Style: core.Style{Color: core.RGB(muted), FontSize: 12, FlexShrink: core.Shrink(1)}},
	}}
	sidebar := core.View{Style: core.Style{
		Width: core.Pt(sidebarWidth), Gap: 8, Padding: core.All(10), Background: core.RGB(chrome),
		Borders: core.Edges{Right: 1}, BorderColor: core.RGB(lineColor),
	}, Children: []core.Node{
		core.Text{Content: c.msg.SessionsTitle(1), Style: core.Style{Color: core.RGB(ink), FontSize: 13}},
		core.View{Style: core.Style{Background: core.RGB(activeColor), CornerRadius: 6, Padding: core.All(9)}, Children: []core.Node{
			core.Text{Content: c.target, MaxLines: 1, Style: core.Style{Color: core.RGB(0xffffff), FontSize: 13}},
		}},
		core.Text{ContentFunc: func() string {
			if !first.alive.Get() && (second.Get() == nil || !second.Get().alive.Get()) {
				return c.msg.NotConnected()
			}
			return "SSH"
		}, Style: core.Style{Color: core.RGB(muted), FontSize: 12}},
	}}
	return core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1, Background: core.RGB(chrome)}, Children: []core.Node{
		sidebar, core.View{Style: fill, Children: []core.Node{toolbar, paneGroup}},
	}}
}

func nsPaneView(p *nsPane, id string, autoFocus bool, pass []string, c *connection, focus func()) core.Node {
	th := terminal.DarkTheme()
	th.Background, th.Foreground = core.RGB(terminalBackground), core.RGB(terminalForeground)
	hide := func() {
		p.find.Set(false)
		p.term.EndSearch()
		p.ref.Focus()
	}
	grow := core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinHeight: core.Pt(0), MinWidth: core.Pt(0)}
	return core.View{Style: grow, Children: []core.Node{
		terminal.View{Terminal: p.term, Ref: &p.ref, TestID: "terminal-" + id, AutoFocus: autoFocus,
			Theme: th, DarkTheme: th, Font: core.Font{Family: "monospace", Size: 13},
			NoKeyBar: true, OnFocus: focus, PassKeys: pass, Style: grow,
			// Display shell output, but don't offer local file/URL activation or remote clipboard access in the trial.
			OnOpenLink: func(terminal.Link) bool { return true },
		},
		core.Show{When: p.find.Get, Then: func(cx *core.Scope) core.Node {
			cx.OnKey("escape", hide)
			cx.OnKey("shift+enter", p.term.SearchPrevious)
			return core.View{TestID: "find-" + id, Style: core.Style{
				Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(10), MaxWidth: core.Pct(94),
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, Padding: core.All(4),
				Background: core.RGB(chrome), BorderColor: core.RGB(lineColor), BorderWidth: 1, CornerRadius: 6,
			}, Children: []core.Node{
				core.Input{TestID: "query-" + id, Style: core.Style{Width: core.Pt(125), Height: core.Pt(26), Padding: core.All(4)},
					Value: p.query.Get, Label: c.msg.Find(), Placeholder: c.msg.Find(), AutoFocus: true,
					OnChange: func(v string) { p.query.Set(v); p.term.Search(v) },
					OnSubmit: func(string) { p.term.SearchNext() }},
				core.Text{ContentFunc: func() string {
					s := p.count.Get()
					return fmt.Sprintf("%d/%d", s.Selected, s.Total)
				}, Style: core.Style{Color: core.RGB(muted), FontSize: 12}},
				ui.Button{Text: "↑", Label: c.msg.Find(), Variant: ui.ButtonGhost, OnPress: p.term.SearchPrevious},
				ui.Button{Text: "↓", Label: c.msg.Find(), Variant: ui.ButtonGhost, OnPress: p.term.SearchNext},
				ui.Button{Text: "×", Label: c.msg.Close(), Variant: ui.ButtonGhost, OnPress: hide},
			}}
		}},
	}}
}
