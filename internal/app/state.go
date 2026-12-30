package app

import (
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
		func(struct{}, struct{}) { fn() }, nil)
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
	sig := ui.NewSignal(get())
	ui.Watch(a.live(get), func(v, _ T) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ T) {
		if v == get() {
			return
		}
		set(v)
		sig.Set(get())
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

// dialog shows view in a dialog over the window while get returns
// something, given what it returned; close runs with it as the user
// dismisses the dialog, with Escape or a press outside, and lets it go.
func (a *App) dialog[T comparable](get func() T, close func(v T), view func(v T, panel ui.Element)) {
	item := a.bind(get, func(v T) {
		if was, none := get(), *new(T); v == none && was != none {
			close(was)
		}
	})
	ui.DialogFor(item, view)
}

// repaint has el paint again as the state changes, for one drawn from it.
func (a *App) repaint(el ui.Element) { a.follow(el.Repaint) }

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
	ui.For(a.live(func() []int {
		places := make([]int, n())
		for i := range places {
			places[i] = i
		}
		return places
	}), func(i int) int { return i }, row)
}

// at is items[i], or none past the end, as for the rows about to go once
// there are fewer items.
func at[T any](items []T, i int) T {
	if i < len(items) {
		return items[i]
	}
	return *new(T)
}
