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
