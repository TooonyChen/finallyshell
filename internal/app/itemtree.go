package app

import (
	"slices"

	"finallyshell/internal/icons"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// itemTree is a tree of items the app shows in a list: which of its
// branches are open, and the rows that show, for the code that looks them
// up besides the list itself.
type itemTree[K comparable] struct {
	Open *ui.Set[K]
	// lines are the rows, the children of an item open after it.
	lines func() []treeLine[K]
}

// treeLine is a row of an itemTree: an item, how deep it is, and whether
// it is a branch, as a folder, empty or not.
type treeLine[K comparable] struct {
	it     K
	depth  int
	branch bool
}

func newItemTree[K comparable](lines func() []treeLine[K]) itemTree[K] {
	return itemTree[K]{Open: ui.NewSet[K](), lines: lines}
}

// treeLines are the rows of the tree of roots, with the branches in open
// open. children gives nil for an item that is no branch.
func treeLines[K comparable](roots []K, open *ui.Set[K], children func(K) []K) []treeLine[K] {
	var out []treeLine[K]
	var walk func(items []K, depth int)
	walk = func(items []K, depth int) {
		for _, it := range items {
			kids := children(it)
			out = append(out, treeLine[K]{it, depth, kids != nil})
			if kids != nil && open.Has(it) {
				walk(kids, depth+1)
			}
		}
	}
	walk(roots, 0)
	return out
}

// Rows is how many rows the tree shows.
func (t *itemTree[K]) Rows() int { return len(t.lines()) }

// Item is the item of a row.
func (t *itemTree[K]) Item(row int) K { return at(t.lines(), row).it }

// Depth is how deep the item of a row is, 0 for the roots.
func (t *itemTree[K]) Depth(row int) int { return at(t.lines(), row).depth }

// rowOf is the row showing it, -1 for none.
func (t *itemTree[K]) rowOf(it K) int {
	return slices.IndexFunc(t.lines(), func(l treeLine[K]) bool { return l.it == it })
}

// treeKey does what Left and Right do in a tree shown as a plain table
// (MyGo's OutlineTable has no rows to drag, no menus of its cells and no
// scrolling to a row): Right opens the item at cursor or goes to its
// first child, Left closes it or goes to its parent.
func (t *itemTree[K]) treeKey(k ui.KeyEvent, cursor K, choose func(K)) bool {
	if k.Mods != 0 || k.Key != ui.KeyLeft && k.Key != ui.KeyRight {
		return false
	}
	lines := t.lines()
	i := slices.IndexFunc(lines, func(l treeLine[K]) bool { return l.it == cursor })
	if i < 0 {
		return false
	}
	l, open := lines[i], t.Open.PeekHas(cursor)
	switch {
	case k.Key == ui.KeyRight && l.branch && !open:
		t.Open.Add(cursor)
	case k.Key == ui.KeyRight && l.branch:
		if i+1 < len(lines) && lines[i+1].depth > l.depth {
			choose(lines[i+1].it)
		}
	case k.Key == ui.KeyLeft && l.branch && open:
		t.Open.Delete(cursor)
	case k.Key == ui.KeyLeft:
		for j := i - 1; j >= 0; j-- {
			if lines[j].depth < l.depth {
				choose(lines[j].it)
				break
			}
		}
	}
	return true
}

// treeArrow draws the arrow of a branch in el: right, or down while it is
// open.
func treeArrow(el ui.Element, open func() bool) {
	el.Children(func() {
		ui.DynamicOn(open, func(open bool) {
			icon := "chevron-right"
			if open {
				icon = "chevron-down"
			}
			ui.Icon(icons.Get(icon)).Style(style.FontSize(13), style.Opacity(0.75))
		})
	})
}
