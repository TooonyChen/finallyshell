package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// How the views follow the state.
//
// A view runs once: what it makes lasts, and what changes in it is bound.
// The state itself stays plain Go values, in core and mainWin and what
// they hold, as the app's own code, its files and its goroutines' answers
// change them in many places. So one signal, core.rev, stands for all of
// it, as a ui.Store tells its readers of every Update of a type it cannot
// compare: whatever changes the state calls changed, and the bindings the
// views make with live run again, each comparing what it returns with
// what it returned before. Only what differs is laid out and painted, and
// only what a Show, a For or a DynamicOn decides by it is made anew.
//
// What a control edits or keeps itself is in signals of its own instead,
// as MyGo's controls take: the text of an input, whether a menu or a
// dialog is open, the row chosen in a list, a divider's place.
//
// The rules for a view:
//
//   - what reads the state goes in live: a text, a style, the condition of
//     a Show, the items of a For or a List, the key of a DynamicOn;
//   - what changes the state goes in on (or onWith): the handlers;
//   - work that follows the state, as saving what changed, is a follow;
//   - goroutines change the state through App.post alone, which calls
//     changed.

// changed tells the views that the state changed. Handlers made with on
// and work posted with post call it on their own.
func (a *App) changed() { a.rev.Set(struct{}{}) }

// live is fn as a binding: it runs again each time the state changes.
func (a *App) live[T any](fn func() T) func() T {
	return func() T {
		a.rev.Get()
		return fn()
	}
}

// on is fn as a handler, which changes the state.
func (a *App) on(fn func()) func() {
	return func() {
		fn()
		a.changed()
	}
}

// onWith is on for a handler that is told something, as the row it is
// for.
func (a *App) onWith[T any](fn func(v T)) func(T) {
	return func(v T) {
		fn(v)
		a.changed()
	}
}

// follow runs fn now and after each change of the state, for as long as
// the view being made lasts. fn may change the state: it calls changed
// then, and only then, as it runs again after that.
func (a *App) follow(fn func()) {
	ui.WatchFunc(a.live(func() struct{} { return struct{}{} }),
		func(struct{}, struct{}) {
			// Untracked again: what fn reads of the language as the view is
			// made counts as the view's own otherwise, which a change of
			// language then makes anew.
			ui.Untrack(func() struct{} { fn(); return struct{}{} })
		}, nil)
}

// handle is an App of its own on the same state, for the views of the
// main window w: what they bind and handle later finds w in use, whichever
// window is by then.
func (a *App) handle(w *mainWin) *App { return &App{mainWin: w, core: a.core} }

// first is the App of the first main window, for the views of the windows
// that belong to none, as the options.
func (a *App) first() *App { return a.handle(a.wins[0]) }

// bind is a signal for a control that edits what get reads and set
// writes, as the text of an input or whether a dialog is open: it follows
// the state, and what the control sets in it goes to set. Where set keeps
// another value, as a choice it does not take, the signal goes back to
// what get says.
func (a *App) bind[T comparable](get func() T, set func(v T)) *ui.Signal[T] {
	sig := ui.NewSignal(ui.Untrack(get)) // what get says of the language is the watch's to follow
	ui.Watch(a.live(get), func(v, _ T) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ T) {
		if v == ui.Untrack(get) {
			return
		}
		set(v)
		sig.Set(ui.Untrack(get))
		a.changed()
	})
	return sig
}

// bound is bind on a field of the state itself.
func (a *App) bound[T comparable](p *T) *ui.Signal[T] {
	return a.bind(func() T { return *p }, func(v T) { *p = v })
}

// setting is bind on a field of the settings, which saves them.
func (a *App) setting[T comparable](p *T) *ui.Signal[T] {
	return a.bind(func() T { return *p }, func(v T) {
		a.changeSettings(func() { *p = v })
	})
}

// showing makes view for the thing which returns, nil included, and makes
// it anew as which returns another. The key of the DynamicOn is a struct
// around the pointer: MyGo's tests and developer tools print a key, and of
// a bare pointer all it points to, which goroutines may be changing.
func (a *App) showing[T any](which func() *T, view func(v *T)) {
	type key struct{ p *T }
	ui.DynamicOn(a.live(func() key { return key{which()} }), func(k key) { view(k.p) })
}

// dialog shows view in a dialog over the window while get returns
// something, given what it returned; close runs with it as the user
// dismisses the dialog, with Escape or a press outside, and lets it go.
func (a *App) dialog[T comparable](get func() T, close func(v T), view func(v T, panel ui.Element)) {
	item := a.bind(get, func(v T) {
		if was, none := ui.Untrack(get), *new(T); v == none && was != none {
			close(was)
		}
	})
	ui.DialogFor(item, func(v T, panel ui.Element) {
		dialogWidth(panel)
		view(v, panel)
	})
}

// dialogWidth has panel, a dialog's, be as wide as its content, which
// says how wide it is, up to the window's width: MyGo's own bound is
// narrower than some at the app's spacing.
func dialogWidth(panel ui.Element) {
	size := ui.Current().Size()
	panel.Style(style.MaxWidth(func() float32 { return size.Get().Width - space(10) }))
}

// repaint has el paint again as the state changes, for one drawn from it.
func (a *App) repaint(el ui.Element) { a.follow(el.Repaint) }

// listPlace is where a list or a table was scrolled to, and what the user
// did to the table's columns, while its view is gone, as on another tab.
type listPlace struct {
	first   func() int // the first row in view
	columns *ui.Signal[ui.TableLayout]
}

// keepList has l, made again, go on where p says, and p follow it.
func keepList[T any, K comparable](p *listPlace, l *ui.ListElement[T, K]) {
	if p.first != nil {
		l.ScrollTo(p.first(), style.Start)
	}
	p.first = func() int { first, _ := l.Visible(); return first }
}

// keepTable is keepList for a table, whose columns it keeps too.
func keepTable[T any, K comparable](p *listPlace, t *ui.TableElement[T, K]) {
	if p.columns == nil {
		p.columns = ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)
	}
	t.Columns(p.columns)
	keepList(p, t.Rows)
}

// outside runs fn with the first main window in use and no panel window
// view being made, as for work that comes from outside a view.
func (a *App) outside(fn func()) {
	w, p := a.mainWin, a.drawing
	a.mainWin, a.drawing = a.wins[0], nil
	defer func() { a.mainWin, a.drawing = w, p }()
	fn()
}

// rows makes n rows with row, given their places. A row lasts as long as
// there are that many: what it shows of the item at its place it binds,
// with at.
func (a *App) rows(n func() int, row func(i int)) {
	ui.For(a.live(func() []int { return places(n()) }), func(i int) int { return i }, row)
}

// places are the places of n items, 0 to n-1.
func places(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// at is items[i], or none past the end, as for the rows about to go once
// there are fewer items.
func at[T any](items []T, i int) T {
	if i < len(items) {
		return items[i]
	}
	return *new(T)
}

// dragFade has el show faintly where it was while it is dragged, and with
// the opacity rest otherwise. Its copy under the pointer stays whole.
func dragFade(el ui.Element, rest func() float32) {
	dragged := ui.NewSignal(false)
	el.OnDragging(dragged.Set).DragLook(style.Opacity(1)).Style(style.Opacity(func() float32 {
		if dragged.Get() {
			return 0.4
		}
		return rest()
	}))
}

// whole is the opacity of what is not faded.
func whole() float32 { return 1 }

// check is a check box, named label, that shows what get says and sets
// it with set.
func (a *App) check(label string, get func() bool, set func(on bool)) ui.Element {
	return ui.Checkbox(a.bind(get, set), label)
}

// settingCheck is check on a field of the settings, which saves them.
func (a *App) settingCheck(label string, on *bool) ui.Element {
	return ui.Checkbox(a.setting(on), label)
}

// settingUncheck is settingCheck on a field that says the opposite of the
// check box, as those whose default is on.
func (a *App) settingUncheck(label string, off *bool) ui.Element {
	return a.check(label, func() bool { return !*off }, func(on bool) {
		a.changeSettings(func() { *off = !on })
	})
}

// pick is a drop-down of values, each shown by its name: the one get
// says, or the first when that is none of them. set takes a choice.
func (a *App) pick[T comparable](values []T, name func(T) string, get func() T, set func(T)) ui.Element {
	labels := func() []string {
		out := make([]string, len(values))
		for i, v := range values {
			out[i] = name(v)
		}
		return out
	}
	return ui.Select(a.bind(func() string {
		return name(values[max(slices.Index(values, get()), 0)])
	}, func(label string) {
		if i := slices.Index(labels(), label); i >= 0 {
			set(values[i])
		}
	}), a.live(labels))
}

// trimmed is bind for a text the state keeps without the blanks around
// it, which stay in the field as it is typed in.
func (a *App) trimmed(get func() string, set func(v string)) *ui.Signal[string] {
	sig := ui.NewSignal(ui.Untrack(get)) // what get says of the language is the watch's to follow
	ui.Watch(a.live(get), func(v, _ string) {
		if v != strings.TrimSpace(sig.Peek()) {
			sig.Set(v)
		}
	})
	ui.Watch(sig.Get, func(v, _ string) {
		if v = strings.TrimSpace(v); v != ui.Untrack(get) {
			set(v)
			a.changed()
		}
	})
	return sig
}
