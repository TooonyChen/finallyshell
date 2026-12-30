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

func (a *App) fileMenusPage() {
	order := resolveFileMenuOrder(a.settings.SFTPMenuOrder)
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

	list := &a.fileMenuOptions
	list.Key = func(i int) any {
		row := rows[i]
		if row.id == fileMenuSeparator {
			return row.separator
		}
		return row.id
	}
	list.Label = func(i int) string {
		if id := rows[i].id; id != fileMenuSeparator {
			return fileActions[id].label()
		}
		return locales.SftpMenuSeparator()
	}
	list.Reorder = func(from []int, to int) {
		before := len(order)
		if to < len(rows) {
			before = rows[to].index
		}
		a.moveFileMenuItem(order, rows[from[0]].index, before)
	}
	ui.Column().Style(s.Height(320), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Overflow(s.Clip)).Children(func() {
		ui.List(list, len(rows), func(i int) {
			row := rows[i]
			line := ui.Row().Style(s.Padding(5, 9), s.Gap(8), s.Align(s.Center))
			line.ContextMenu(func(m *ui.Menu) {
				m.Item(locales.SftpMenuMoveUp()).Disabled(i == 0).OnClick(func() {
					a.moveFileMenuItem(order, row.index, rows[i-1].index)
				})
				m.Item(locales.SftpMenuMoveDown()).Disabled(i+1 == len(rows)).OnClick(func() {
					a.moveFileMenuItem(order, row.index, rows[i+1].index+1)
				})
				// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
				if row.id == fileMenuSeparator && m.Item(locales.SftpMenuRemoveSeparator()).Chosen() {
					a.saveFileMenuOrder(slices.Delete(slices.Clone(order), row.index, row.index+1))
				}
			})
			line.Children(func() {
				ui.Icon(icons.Get("grip-vertical")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if row.id == fileMenuSeparator {
					line.Focusable().Label(locales.SftpMenuSeparator())
					widgets.Muted(locales.SftpMenuSeparator())
					ui.Box().Style(s.Height(1), s.Grow(1), s.Background(s.Palette.Border))
					return
				}
				action := fileActions[row.id]
				show := !a.settings.SFTPMenuHidden.Has(row.id)
				// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep show in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Checkbox(&show, action.label()).Style(s.Grow(1)).Changed() {
					a.changeSettings(func() {
						a.settings.SFTPMenuHidden = a.settings.SFTPMenuHidden.Toggle(row.id)
					})
				}
				widgets.Muted(fileMenuPlaceLabel(action.places)).Style(s.FontSize(12))
			})
		}).Style(s.Grow(1)).Label(locales.OptionsSftpMenus())
	})
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Button(locales.SftpMenuAddSeparator()).OnClick(func() {
			a.saveFileMenuOrder(append(order, fileMenuSeparator))
			list.ScrollTo(len(rows), s.End)
		})
		ui.Button(locales.LayoutRestoreDefaults()).
			Disabled(a.settings.SFTPMenuOrder == "" && a.settings.SFTPMenuHidden == "").OnClick(func() {
			a.changeSettings(func() {
				a.settings.SFTPMenuOrder = ""
				a.settings.SFTPMenuHidden = ""
			})
			list.ScrollTo(0, s.Start)
		})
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
