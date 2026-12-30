package app

import (
	"fmt"
	"testing"

	"finallyshell/internal/monitor"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// A list is where it was scrolled to when its tab comes back, though its
// view was made again.
func TestListKeepsPlace(t *testing.T) {
	a, p, s, _, tt := processesApp(t)
	s.procs.poll.pollNow()
	a.changed()
	p.until(t, "the processes", func() bool { return s.procs.loaded })
	for i := range 200 {
		s.procs.list = append(s.procs.list, monitor.Process{PID: 90000 + i, Name: fmt.Sprintf("many-%03d", i)})
	}
	s.procs.sort = ui.SortOrder{Column: "pid"}
	a.changed()
	tt.Frame()
	r, ok := tt.Find(locales.TabProcesses())
	if !ok {
		t.Fatal("no table")
	}
	tt.Wheel(pt(r.X+200, r.Y+120), 0, 2000, true, 0)
	tt.Frame()
	was := s.procs.place.first()
	if was < 20 {
		t.Fatalf("scrolled to row %d", was)
	}
	a.bottomTab = tabTunnels
	a.changed()
	tt.Frame()
	a.bottomTab = tabProcesses
	a.changed()
	tt.Frame()
	tt.Frame()
	if now := s.procs.place.first(); now < was-1 || now > was+1 {
		t.Errorf("back at row %d, was at %d", now, was)
	}
}
