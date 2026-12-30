package app

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/importer"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Importing connections: the manager's toolbar opens a window, modal to
// the manager as the editor is, with a choice of source at the top ("Import
// from": FinalShell and the others of importer.Readers, with their texts
// in import_sources.go), the one chosen last in this run. It finds the
// source's file or folder (its Find), or asks for it, reads it off the UI
// thread and lists its connections with check boxes to choose those to
// import. Hosts the store has already, the same address, port and user,
// are listed but not imported. Importing adds the hosts chosen, in folders
// named as the source's, shows them in the manager and says there how
// many were imported, skipped and failed. Passwords of other clients are
// not imported (see the importer package): the first connection asks for
// them, as for any host. Those of a list that has them go in the system's
// credential store, as a remembered password does; the table then has a
// Password column saying which rows have one, without showing it. A
// source the user writes (a server list) has "Save template…", which
// writes a file to fill in (importText.template).

// WindowImport is the import window.
const WindowImport WindowKind = "import"

var importSpec = WindowSpec{
	Kind:  WindowImport,
	Title: locales.ImportTitle,
	Width: 860, Height: 560,
	MinWidth: 640, MinHeight: 400,
	Parent: WindowManager,
	Modal:  true,
}

// importState is the import window's, while it is open.
type importState struct {
	source   importSource // the source chosen
	path     string       // the file or folder read
	busy     bool         // looking for the source's file or folder, or reading it
	notFound bool         // none was found, nor chosen
	err      error        // reading it failed
	src      *importer.Source
	rows     []importRow
	row      int
	reads    int // the readings started, so that an older one's result is dropped

	// The source's template (importText.template): saving it, and where
	// it was saved, or why not.
	saving  bool
	saved   string
	saveErr error
}

// importRow is a connection the window lists.
type importRow struct {
	e       *importer.Entry
	checked bool
}

// importStatus is what keeps a row from being imported: the host the
// store has already, or the row above that is the same, as present says.
type importStatus struct {
	present *config.Host // in the store
	above   *importer.Entry
}

func (s importStatus) skipped() bool { return s.present != nil || s.above != nil }

// statuses are the rows' statuses, as the store is now.
func (st *importState) statuses(hosts *config.Store) []importStatus {
	out := make([]importStatus, len(st.rows))
	for i, r := range st.rows {
		out[i].present = importer.Present(hosts, r.e.Host)
		if out[i].present != nil {
			continue
		}
		for _, above := range st.rows[:i] {
			if importer.SameTarget(above.e.Host, r.e.Host) {
				out[i].above = above.e
				break
			}
		}
	}
	return out
}

// openImport opens the import window, or brings it to the front, and
// starts looking for the source chosen last.
func (a *App) openImport() {
	if a.windowOpen(WindowImport) {
		a.plat.FocusWindow(WindowImport)
		return
	}
	st := &importState{row: -1, source: a.importSource(a.importKind)}
	a.imp = st
	a.openWindow(importSpec, a.importView)
	a.readImport(st, false)
}

// importSource is the source of kind k, or the first when none is.
func (a *App) importSource(k importer.Kind) importSource {
	for _, s := range a.importSources {
		if s.Kind == k {
			return s
		}
	}
	return a.importSources[0]
}

// chooseImportSource makes s the source of st, and of the window the next
// time it opens, and looks for it, as the window does as it opens.
func (a *App) chooseImportSource(st *importState, s importSource) {
	if s.Kind == st.source.Kind {
		return
	}
	a.importKind = s.Kind
	*st = importState{source: s, row: -1, reads: st.reads}
	a.readImport(st, false)
}

// readImport reads the source's file or folder for st, off the UI thread:
// the one its Find finds, unless choose, and the one the user chooses
// when there is none. Canceling the choice keeps what st shows.
func (a *App) readImport(st *importState, choose bool) {
	st.reads++
	read := st.reads
	st.busy = true
	src := st.source
	find, title := src.Find, src.choose()
	fileTypes := ""
	if src.fileTypes != nil {
		fileTypes = src.fileTypes()
	}
	go func() {
		path := ""
		if !choose && find != nil {
			path = find()
		}
		var err error
		switch {
		case path != "":
		case src.Folder:
			path, err = a.plat.OpenFolder(WindowImport, title)
		default:
			path, err = a.plat.OpenFileOfType(WindowImport, title, fileTypes, src.Extensions)
		}
		var got *importer.Source
		if path != "" && err == nil {
			got, err = src.Read(path)
		}
		a.post(func() {
			if a.imp != st || st.reads != read {
				return
			}
			st.busy = false
			if path == "" && err == nil { // canceled
				st.notFound = st.notFound || st.src == nil && st.err == nil
				return
			}
			st.path, st.err, st.notFound = path, err, false
			st.setSource(got, a.hosts)
		})
	}()
}

// setSource lists what src has, nil for nothing, each row chosen unless it
// is skipped.
func (st *importState) setSource(src *importer.Source, hosts *config.Store) {
	st.src, st.rows, st.row = src, nil, -1
	if src == nil {
		return
	}
	for _, e := range src.Entries {
		st.rows = append(st.rows, importRow{e: e})
	}
	for i, s := range st.statuses(hosts) {
		st.rows[i].checked = !s.skipped()
	}
}

// problemCounts count the files of the problems that failed to import,
// and of those skipped on purpose.
func (st *importState) problemCounts() (failed, skipped int) {
	if st.src == nil {
		return 0, 0
	}
	for _, p := range st.src.Problems {
		if p.Reason.Failed() {
			failed++
		} else {
			skipped++
		}
	}
	return failed, skipped
}

// importColumns are the table's columns: with one of passwords for a
// source that has them, which shows which rows do.
func importColumns(passwords bool) []ui.TableColumn {
	cols := []ui.TableColumn{
		{ID: "check", Width: 34, Fixed: true},
		{ID: "name", Title: locales.HostColName(), Width: 190, MinWidth: 100},
		{ID: "host", Title: locales.HostColHost(), Width: 180, MinWidth: 80},
		{ID: "user", Title: locales.HostColUser(), Width: 100, MinWidth: 60},
		{ID: "folder", Title: locales.ImportColFolder(), Width: 150, MinWidth: 60},
		{ID: "status", Title: locales.ImportColStatus(), MinWidth: 80},
	}
	if passwords {
		cols = slices.Insert(cols, 4, ui.TableColumn{ID: "password", Title: locales.ImportColPassword(), Width: 80, MinWidth: 50})
	}
	return cols
}

// importView is the import window.
func (a *App) importView() {
	st := a.imp
	if st == nil {
		return
	}
	statuses := ui.NewMemoFunc(a.live(func() []importStatus { return st.statuses(a.hosts) }), slices.Equal).Get
	chosen := a.live(func() int {
		n := 0
		for i, s := range statuses() {
			if st.rows[i].checked && !s.skipped() {
				n++
			}
		}
		return n
	})
	read := a.live(func() bool { return st.src != nil })
	choose := a.on(func() { a.readImport(st, true) })
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(10), style.Padding(12, 14)).Children(func() {
		a.importSourceRow(st)
		// What shows changes with the source read, or why there is none.
		type look struct {
			src            *importer.Source
			kind           importer.Kind
			busy, notFound bool
			err            string
			chooser        bool // the chooser failed: the top row has no button
		}
		ui.DynamicOn(a.live(func() look {
			l := look{src: st.src, kind: st.source.Kind}
			switch {
			case st.src != nil:
			case st.busy:
				l.busy = true
			case st.err != nil:
				l.err, l.chooser = a.importError(st), st.path == ""
			default:
				l.notFound = st.notFound
			}
			return l
		}), func(l look) {
			if l.src != nil {
				if st.source.note != nil {
					widgets.Muted(st.source.note()).Style(style.FontSize(12))
				}
				a.importTable(st, statuses)
				a.importProblems(st)
				return
			}
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Justify(style.Center), style.Align(style.Center), style.Gap(10)).Children(func() {
				switch {
				case l.busy:
					ui.Spinner()
					widgets.Muted(locales.ImportLooking())
				case l.err != "":
					ui.Text(l.err).Style(style.TextColor(style.Palette.Danger), style.TextAlign(style.Center), style.MaxWidth(520))
					if l.chooser {
						ui.PrimaryButton(st.chooseLabel()).OnClick(choose)
					}
				case l.notFound:
					ui.Text(st.source.notFound()).Style(style.TextAlign(style.Center), style.MaxWidth(520))
					ui.PrimaryButton(st.chooseLabel()).OnClick(choose)
				}
			})
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Show(read, func() {
				ui.Button(locales.SelectAll()).OnClick(a.on(func() { st.checkAll(statuses(), true) }))
				ui.Button(locales.SelectNone()).OnClick(a.on(func() { st.checkAll(statuses(), false) }))
				widgets.Muted(a.live(func() string { return locales.ImportChosen(chosen(), len(st.rows)) })).Style(style.SingleLine(true), style.MinWidth(0))
			})
			ui.Show(a.live(func() bool { return st.source.template != nil }), func() { a.importTemplateButton(st) })
			ui.Spacer()
			ui.Button(locales.Cancel()).OnClick(a.on(func() { a.closeWindow(WindowImport) }))
			ui.PrimaryButton(func() string { return locales.ImportCount(chosen()) }).Disabled(a.live(func() bool { return chosen() == 0 || st.busy })).
				OnClick(a.on(func() { a.importChosen(st, statuses()) }))
		})
	})
}

// importSourceRow is the choice of source, the file or folder read, once
// one was found or chosen, and the button choosing another.
func (a *App) importSourceRow(st *importState) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text(locales.ImportFrom()).Style(style.SingleLine(true), style.NoShrink(true))
		kinds := make([]importer.Kind, len(a.importSources))
		for i, s := range a.importSources {
			kinds[i] = s.Kind
		}
		a.pick(kinds, func(k importer.Kind) string { return a.importSource(k).name() }, func() importer.Kind { return st.source.Kind },
			func(k importer.Kind) { a.chooseImportSource(st, a.importSource(k)) }).Label(locales.ImportFrom()).Style(style.Width(200))
		path := a.live(func() string {
			if st.src != nil {
				return st.src.Path
			}
			return st.path
		})
		// Without one, the button is in the middle of the window.
		ui.Show(func() bool { return path() != "" }, func() {
			folder := a.live(func() bool { return st.source.Folder })
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Grow(1), style.MinWidth(0), style.Padding(0, 0, 0, 4)).Children(func() {
				ui.Show(folder, func() {
					ui.Icon(icons.Get("folder")).Style(style.FontSize(15), style.TextColor(folderColor))
				}, func() {
					ui.Icon(icons.Get("file-text")).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
				})
				ui.Text(func() string { return tildePath(path(), a.home(), runtime.GOOS) }).Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1)).Tooltip(path)
			})
			ui.Show(a.live(func() bool { return st.busy && st.src != nil }), func() { ui.Spinner() })
			ui.Button(a.live(st.chooseLabel)).Disabled(a.live(func() bool { return st.busy })).OnClick(a.on(func() { a.readImport(st, true) }))
		})
	})
}

// tildePath is path with the home folder home written "~", as shells
// write it, on goos where they do: path itself on Windows, or out of
// home.
func tildePath(path, home, goos string) string {
	if goos == "windows" || home == "" || home == "/" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, strings.TrimSuffix(home, "/")+"/"); ok {
		return "~/" + rest
	}
	return path
}

// chooseLabel is the label of the button choosing the source's file or
// folder.
func (st *importState) chooseLabel() string {
	if st.source.Folder {
		return locales.ChooseFolder()
	}
	return locales.ChooseFile()
}

// importError says why reading the file or folder failed.
func (a *App) importError(st *importState) string {
	if st.source.errorText != nil {
		if s := st.source.errorText(st.err); s != "" {
			return s
		}
	}
	if errors.Is(st.err, importer.ErrNoConnections) {
		return locales.ImportNoConnections(st.path)
	}
	return locales.ImportReadFailed(st.err.Error())
}

// checkAll chooses every row that is not skipped, or none.
func (st *importState) checkAll(statuses []importStatus, on bool) {
	for i := range st.rows {
		st.rows[i].checked = on && !statuses[i].skipped()
	}
}

func (a *App) importTable(st *importState, statuses func() []importStatus) {
	cols := importColumns(slices.ContainsFunc(st.rows, func(r importRow) bool { return r.e.Password != "" }))
	// The rows are the entries' places, from 1, as 0 is none.
	items := places(len(st.rows))
	for i := range items {
		items[i]++
	}
	entry := func(i int) *importer.Entry { return at(st.rows, i-1).e }
	status := func(i int) importStatus { return at(statuses(), i-1) }
	toggle := a.on(func() {
		if st.row >= 0 && st.row < len(st.rows) && !statuses()[st.row].skipped() {
			st.rows[st.row].checked = !st.rows[st.row].checked
		}
	})
	table := ui.Table(items, func(i int) int { return i }, cols, func(i, col int) {
		e := entry(i)
		h := e.Host
		color := a.live(func() style.Color {
			switch {
			case i-1 == st.row:
				return style.Palette.AccentText
			case status(i).skipped():
				return style.Palette.TextMuted
			}
			return style.Palette.Text
		})
		text := func(v string) ui.Element {
			return ui.Text(v).Style(style.SingleLine(true), style.TextColor(color), style.MinWidth(0))
		}
		switch cols[col].ID {
		case "check":
			a.check("", func() bool { return at(st.rows, i-1).checked && !status(i).skipped() }, func(on bool) { st.rows[i-1].checked = on }).
				Label(h.Title()).Disabled(func() bool { return status(i).skipped() })
		case "name":
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				ui.Icon(icons.Get("server")).Style(style.FontSize(14), style.TextColor(func() style.Color { return color().Alpha(0.75) }))
				text(h.Title())
			})
		case "host":
			addr := h.Addr
			if h.PortOr22() != 22 {
				addr = net.JoinHostPort(addr, strconv.Itoa(h.PortOr22())) // [2001:db8::1]:2200
			}
			text(addr)
		case "user":
			text(h.User)
		case "password": // never the password itself
			if e.Password != "" {
				text("••••")
			}
		case "folder":
			text(e.FolderLabel())
		case "status":
			notes := func(sep func() string) func() string {
				return a.live(func() string { return strings.Join(a.importNotes(st, e, status(i), statuses()), sep()) })
			}
			ui.Text(notes(locales.ListSeparator)).Style(style.SingleLine(true), style.TextColor(color), style.MinWidth(0)).Tooltip(notes(func() string { return "\n" }))
		}
	}).RowHeight(0).Select(a.bind(func() int { return st.row + 1 }, func(i int) { st.row = i - 1 })).
		RowLabel(func(i int) string { return entry(i).Host.Title() }).
		// Enter, a double click or Space checks the row chosen, or unchecks it.
		OnActivate(func(int) { toggle() }).
		Style(style.Grow(1), style.MinHeight(0), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(4))
	if len(st.rows) == 0 { // under the header
		table.Children(func() { widgets.Muted(locales.ImportNothing()).Style(style.Padding(12)) })
	}
	table.OnShortcut(0, ui.KeySpace, toggle)
}

// importNotes are what the window says of the entry e, whose status is s,
// one of statuses.
func (a *App) importNotes(st *importState, e *importer.Entry, s importStatus, statuses []importStatus) []string {
	var notes []string
	switch {
	case s.present != nil:
		notes = append(notes, locales.ImportPresent(s.present.Title()))
	case s.above != nil:
		notes = append(notes, locales.ImportSameAs(s.above.Host.Title()))
	}
	if e.NeedsKey {
		notes = append(notes, locales.ImportNeedsKey())
	}
	if j := e.Jump; j != nil {
		if st.jumpImported(j, statuses, a.hosts) {
			notes = append(notes, locales.ImportJumpHost(j.Host.Title()))
		} else {
			notes = append(notes, importNoteText(importer.JumpHostNotImported))
		}
	}
	if e.Note != "" {
		notes = append(notes, importNoteText(e.Note))
	}
	return notes
}

// jumpImported tells whether j, the Jump of an entry, will be a host of
// hosts once the rows chosen are imported, as importer.Import has it: one
// present already, or a row chosen that reaches the same target.
func (st *importState) jumpImported(j *importer.Entry, statuses []importStatus, hosts *config.Store) bool {
	if importer.Present(hosts, j.Host) != nil {
		return true
	}
	for i, r := range st.rows {
		if r.checked && !statuses[i].skipped() && importer.SameTarget(r.e.Host, j.Host) {
			return true
		}
	}
	return false
}

// importProblems lists the files, or lines, not imported from, and why.
func (a *App) importProblems(st *importState) {
	failed, skipped := st.problemCounts()
	if failed+skipped == 0 {
		return
	}
	ui.Column().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
			widgets.Muted(locales.ImportProblems(failed, skipped)).Style(style.SingleLine(true), style.MinWidth(0))
		})
		ui.ScrollView().Style(style.MaxHeight(78)).Children(func() {
			ui.Column().Style(style.Gap(2), style.Padding(0, 0, 0, 19)).Children(func() {
				for _, p := range st.src.Problems {
					source := st.source.name
					widgets.Muted(func() string { return locales.ProblemLine(p.File, importProblemText(p, source())) }).Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0)).Tooltip(p.Detail)
				}
			})
		})
	})
}

// importTemplateButton is "Save template…", for a source with a template,
// and where it was saved, or why not.
func (a *App) importTemplateButton(st *importState) {
	ui.Button(locales.SaveTemplate()).Disabled(a.live(func() bool { return st.saving })).OnClick(a.on(func() { a.saveImportTemplate(st) }))
	type result struct{ failed, saved string }
	ui.DynamicOn(a.live(func() result {
		if st.saveErr != nil {
			return result{failed: st.saveErr.Error()}
		}
		return result{saved: st.saved}
	}), func(r result) {
		switch {
		case r.failed != "":
			ui.Text(locales.TemplateSaveFailed(r.failed)).Style(style.TextColor(style.Palette.Danger), style.FontSize(12), style.SingleLine(true), style.MinWidth(0)).Tooltip(r.failed)
		case r.saved != "":
			widgets.Muted(locales.TemplateSaved(tildePath(r.saved, a.home(), runtime.GOOS))).Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0)).Tooltip(r.saved)
		}
	})
}

// saveImportTemplate asks where to save the template of st's source, in
// the downloads folder to begin with, and writes it there, off the UI
// thread. The window says where it went.
func (a *App) saveImportTemplate(st *importState) {
	tmpl, kind := st.source.template(), st.source.Kind
	st.saving, st.saved, st.saveErr = true, "", nil
	title, start := locales.SaveTemplateTitle(), filepath.Join(a.plat.DownloadsDir(), tmpl.name)
	go func() {
		path, err := a.plat.SaveFile(WindowImport, title, start, tmpl.typeName, []string{strings.TrimPrefix(filepath.Ext(tmpl.name), ".")})
		if path != "" && err == nil {
			err = os.WriteFile(path, tmpl.data, 0o644)
		}
		a.post(func() {
			if a.imp != st || st.source.Kind != kind {
				return
			}
			st.saving = false
			if err != nil {
				st.saveErr = err
			} else {
				st.saved = path
			}
		})
	}()
}

// importChosen imports the rows chosen, closes the window and shows the
// hosts imported in the manager, saying there how many were imported,
// skipped and failed.
func (a *App) importChosen(st *importState, statuses []importStatus) {
	var entries []*importer.Entry
	for i, r := range st.rows {
		if r.checked && !statuses[i].skipped() {
			entries = append(entries, r.e)
		}
	}
	added := importer.Import(a.hosts, entries, time.Now())
	failed, skipped := st.problemCounts()
	imported, skipped := len(added), skipped+len(st.rows)-len(added)
	keys := 0
	m := &a.manager
	for _, h := range added {
		if h.Auth == config.AuthKey && h.KeyPath == "" {
			keys++
		}
		// A list's password, as the editor keeps a remembered one.
		if e := entryOf(entries, h); e != nil && e.Password != "" && h.Auth == config.AuthPassword {
			a.keepLogin(h, e.Password, true, false)
		}
		for _, f := range a.hosts.FolderPath(h.Folder) {
			m.tree.Open.Add(managerItem{folder: f.ID})
		}
	}
	if m.query != "" {
		m.query = ""
		a.searchChanged(m)
	}
	if len(added) > 0 {
		m.reveal(managerItem{host: added[0].ID})
	}
	m.notice = func() string {
		s := locales.ImportResult(imported, skipped, failed)
		if keys > 0 {
			s += " " + locales.ImportKeysNote(keys)
		}
		return s
	}
	a.imp = nil
	a.closeWindow(WindowImport)
	a.saveFromManager()
}

// entryOf is the entry of entries that Import added as h: the first to
// reach the same target, as Import skips the others.
func entryOf(entries []*importer.Entry, h *config.Host) *importer.Entry {
	for _, e := range entries {
		if importer.SameTarget(e.Host, h) {
			return e
		}
	}
	return nil
}
