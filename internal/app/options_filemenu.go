package app

import (
	"slices"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fileMenuOptionRow struct {
	id        string
	index     int // index in the order, including unknown keys
	separator int // distinguishes separator rows from one another
}

// fileMenuRows are the rows of the page for order: those of the actions
// this version knows, and the separators.
func fileMenuRows(order []string) []fileMenuOptionRow {
	rows := make([]fileMenuOptionRow, 0, len(order))
	separators := 0
	for i, id := range order {
		switch {
		case id == fileMenuSeparator:
			separators++
			rows = append(rows, fileMenuOptionRow{id, i, separators})
		case fileActions[id].label != nil:
			rows = append(rows, fileMenuOptionRow{id, i, 0})
		}
	}
	return rows
}

func (r fileMenuOptionRow) label() string {
	if r.id == fileMenuSeparator {
		return locales.SftpMenuSeparator()
	}
	return fileActions[r.id].label()
}

func (a *App) fileMenusPage() {
	order := func() []string { return resolveFileMenuOrder(a.settings.SFTPMenuOrder) }
	type rowKey struct {
		id        string
		separator int
	}
	var list *ui.ListElement[fileMenuOptionRow, rowKey]
	ui.Column().Style(s.Height(320), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Overflow(s.Clip)).Children(func() {
		list = ui.List(a.live(func() []fileMenuOptionRow { return fileMenuRows(order()) }), func(r fileMenuOptionRow) rowKey { return rowKey{r.id, r.separator} }, a.fileMenuRow).
			RowLabel(fileMenuOptionRow.label).
			Reorder(func(from []int, to int) {
				order := order()
				rows := fileMenuRows(order)
				before := len(order)
				if to < len(rows) {
					before = rows[to].index
				}
				a.moveFileMenuItem(order, rows[from[0]].index, before)
			}).
			Style(s.Grow(1))
		list.Label(locales.OptionsSftpMenus())
	})
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Button(locales.SftpMenuAddSeparator()).OnClick(a.on(func() {
			a.saveFileMenuOrder(append(order(), fileMenuSeparator))
			list.ScrollToEnd()
		}))
		ui.Button(locales.LayoutRestoreDefaults()).
			Disabled(a.live(func() bool { return a.settings.SFTPMenuOrder == "" && a.settings.SFTPMenuHidden == "" })).OnClick(a.on(func() {
			a.changeSettings(func() {
				a.settings.SFTPMenuOrder = ""
				a.settings.SFTPMenuHidden = ""
			})
			list.ScrollTo(0, s.Start)
		}))
	})
}

// fileMenuRow is a row of the page: an action, with a check box to show
// it, or a separator. It drags to another place, as its menu moves it.
func (a *App) fileMenuRow(row fileMenuOptionRow, at ui.ListRow) {
	line := ui.Row().Style(s.Padding(5, 9), s.Gap(8), s.Align(s.Center))
	line.ContextMenu(func(m *ui.Menu) {
		order := resolveFileMenuOrder(a.settings.SFTPMenuOrder)
		rows, i := fileMenuRows(order), at.Index()
		m.Item(locales.SftpMenuMoveUp()).Disabled(i == 0).OnClick(a.on(func() {
			a.moveFileMenuItem(order, rows[i].index, rows[i-1].index)
		}))
		m.Item(locales.SftpMenuMoveDown()).Disabled(i+1 == len(rows)).OnClick(a.on(func() {
			a.moveFileMenuItem(order, rows[i].index, rows[i+1].index+1)
		}))
		if row.id == fileMenuSeparator {
			m.Item(locales.SftpMenuRemoveSeparator()).OnClick(a.on(func() {
				a.saveFileMenuOrder(slices.Delete(slices.Clone(order), rows[i].index, rows[i].index+1))
			}))
		}
	})
	line.Children(func() {
		ui.Icon(icons.Get("grip-vertical")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		if row.id == fileMenuSeparator {
			line.Focusable().Label(locales.SftpMenuSeparator())
			widgets.Muted(locales.SftpMenuSeparator())
			ui.Box().Style(s.Height(1), s.Grow(1), s.Background(s.Palette.Border))
			return
		}
		action := fileActions[row.id]
		a.check(action.label(), func() bool { return !a.settings.SFTPMenuHidden.Has(row.id) }, func(bool) {
			a.changeSettings(func() {
				a.settings.SFTPMenuHidden = a.settings.SFTPMenuHidden.Toggle(row.id)
			})
		}).Style(s.Grow(1))
		widgets.Muted(fileMenuPlaceLabel(action.places)).Style(s.FontSize(12))
	})
}

func fileMenuPlaceLabel(place fileMenuPlace) string {
	switch place {
	case fileMenuTable:
		return locales.SftpMenuFileList()
	case fileMenuTree:
		return locales.SftpMenuFolderTree()
	default:
		return locales.SftpMenuBothPlaces()
	}
}

func (a *App) moveFileMenuItem(order []string, from, before int) {
	id := order[from]
	order = slices.Delete(slices.Clone(order), from, from+1)
	if before > from {
		before--
	}
	a.saveFileMenuOrder(slices.Insert(order, before, id))
}

func (a *App) saveFileMenuOrder(order []string) {
	a.changeSettings(func() { a.settings.SFTPMenuOrder = config.NewNames(order...) })
}
