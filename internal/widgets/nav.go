package widgets

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// NavPage is a page of NavPages: an entry in its tree, and what it shows.
type NavPage struct {
	// ID names the page, unique among the pages.
	ID string
	// Parent is the ID of the page whose entry this one's sits under, ""
	// at the top. A parent comes before its children in the list.
	Parent string
	// Title is the entry's text and the page's heading, from locales, so
	// that it follows the language.
	Title func() string
	// View makes the page, below its heading; nil shows nothing.
	View func()
}

// NavState is the state of NavPages, which the caller keeps.
type NavState struct {
	// Page is the ID of the page shown: "", or an ID no page has, is the
	// first page. Setting it shows that page.
	Page ui.Signal[string]

	open *ui.Set[string] // the entries opened, all of those with children at first
}

// NavWidth is the width of the tree of NavPages, in DIPs.
const NavWidth = 168

// NavPages is a window of pages, as a preferences window's: a tree of
// their titles on the left, the page chosen on the right, under its
// title. Every entry with children starts open.
func NavPages(s *NavState, pages []NavPage) ui.Element {
	byID := make(map[string]*NavPage, len(pages))
	children := map[string][]string{}
	var roots []string
	for i := range pages {
		p := &pages[i]
		byID[p.ID] = p
		if p.Parent == "" {
			roots = append(roots, p.ID)
		} else {
			children[p.Parent] = append(children[p.Parent], p.ID)
		}
	}
	if s.open == nil {
		s.open = ui.NewSet[string]()
		for id := range children {
			s.open.Add(id)
		}
	}
	// The tree's choice, which starts at the first page and follows Page.
	chosen := ui.NewSignal("")
	ui.Watch(func() string {
		if id := s.Page.Get(); byID[id] != nil || len(pages) == 0 {
			return id
		}
		return pages[0].ID
	}, func(id, _ string) { chosen.Set(id) })
	ui.Watch(chosen.Get, func(id, _ string) {
		if byID[id] != nil && s.Page.Peek() != id {
			s.Page.Set(id)
		}
	})

	return ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		ui.Tree(roots, func(id string) string { return id }, func(id string) []string {
			return children[id]
		}, func(id string, _ ui.TreeRow) {
			ui.Text(byID[id].Title()).Style(style.SingleLine(true))
		}).Expanded(s.open).Select(chosen).RowLabel(func(id string) string { return byID[id].Title() }).
			Style(style.Width(NavWidth), style.NoShrink(true), style.Padding(6, 4), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 1, 0, 0))
		ui.DynamicOn(chosen.Get, func(id string) {
			page := byID[id]
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				if page == nil {
					return
				}
				ui.Text(page.Title()).Style(style.FontSize(15), style.FontWeight(style.Bold), style.Padding(14, 18, 8, 18))
				ui.ScrollView().Style(style.Grow(1)).Children(func() {
					ui.Column().Style(style.Padding(4, 18, 14, 18), style.Gap(10)).Children(func() {
						if page.View != nil {
							page.View()
						}
					})
				})
			})
		})
	})
}
