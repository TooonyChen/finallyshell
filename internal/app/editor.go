package app

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WindowEditor is the connection editor, FinalShell's "New connection"
// window: one at a time, for a new host or an existing one.
const WindowEditor WindowKind = "editor"

// editorSpec is how the connection editor opens, for a new host or, with
// editing, one saved. Opened from the main window, it belongs to it and
// does not block it: a modal window would be a sheet covering the main
// window on macOS, and would block every window of the app on Linux (see
// docs/en/development.md). Opened from the connection manager, openEditor makes it modal
// to the manager, as FinalShell's is.
func editorSpec(editing bool) WindowSpec {
	title := locales.NewConnection
	if editing {
		title = locales.EditConnection
	}
	return WindowSpec{
		Kind:  WindowEditor,
		Title: title,
		Width: 680, Height: 600,
		MinWidth: 600, MinHeight: 440,
	}
}

// The editor's pages.
const (
	editorSSH      = "ssh"
	editorTerminal = "terminal"
	editorProxy    = "proxy"
	editorTunnels  = "tunnels"
)

// editorField names a field of the editor that can be wrong.
type editorField int

const (
	fieldAddr editorField = iota
	fieldPort
	fieldUser
	fieldKeyPath
	fieldTermType
)

// page is the editor's page that shows f.
func (f editorField) page() string {
	switch {
	case f == fieldTermType:
		return editorTerminal
	case slices.Contains(proxyFieldOrder, f):
		return editorProxy
	}
	return editorSSH
}

// connEditor is what the connection editor shows: the fields of a host,
// as typed, until OK saves them into the host.
type connEditor struct {
	id  string           // the host edited; "" for a new one
	nav widgets.NavState // the page shown

	name, addr, port, notes string
	auth                    config.AuthKind
	user                    string
	password                string
	keyPath, passphrase     string
	key                     keyChoice // the key of the key manager, or the key file (editor_keys.go)
	remember                bool      // in the system's credential store
	monitor                 bool
	loginCommandID          string
	termType                string
	backspace               config.BackspaceKey
	delete                  config.DeleteKey
	encoding                config.Encoding
	proxy                   proxyFields  // the Proxy page (editor_proxy.go)
	tunnels                 tunnelEditor // see editor_tunnels.go
	folder                  string       // a new host's, from the manager
	// tree is the tree of hosts that opened the editor, which shows the
	// host once saved: the manager's when nil.
	tree *managerState

	// readingSecret is set while the host's saved password, or
	// passphrase, is read from the credential store into the fields.
	readingSecret bool
	// readingProxySecret is the same of its proxy's password.
	readingProxySecret bool

	// agentCheck is what the SSH agent's Check found (agent.go).
	agentCheck agentCheck

	// checked is set once OK was pressed: from then on the errors show,
	// and follow the fields as they change.
	checked bool
	// saveErr says why saving failed, in the language shown.
	saveErr func() string
}

// newConnection opens the connection editor for a new host, or brings
// the open editor to the front. OK adds the host to the saved ones.
func (a *App) newConnection() {
	a.openEditor(nil, WindowMain)
}

// editConnection opens the connection editor on h, a saved host, or
// brings the open editor to the front, whichever host it edits: there is
// one editor at a time, and what it holds is not thrown away. OK saves
// the changes into h, which sessions open to it use the next time they
// connect.
func (a *App) editConnection(h *config.Host) {
	a.openEditor(h, WindowMain)
}

// openEditor opens the editor on h, nil for a new host, from the window of
// kind from: modal to the connection manager when from is it.
func (a *App) openEditor(h *config.Host, from WindowKind) {
	if a.windowOpen(WindowEditor) {
		a.plat.FocusWindow(WindowEditor)
		return
	}
	ed := &connEditor{port: "22", user: "root", auth: config.AuthPassword, remember: true, monitor: true}
	if h != nil {
		ed.id = h.ID
		ed.name, ed.addr, ed.notes = h.Name, h.Addr, h.Notes
		ed.port = strconv.Itoa(h.PortOr22())
		ed.auth, ed.user, ed.keyPath = h.Auth, h.User, h.KeyPath
		switch ed.auth {
		case config.AuthAgent:
		case config.AuthKey:
			ed.passphrase = a.passwords[h.ID]
		default:
			ed.auth = config.AuthPassword
			ed.password = a.passwords[h.ID]
		}
		ed.key = a.keyChoiceOf(h)
		ed.remember = h.RemembersPassword()
		ed.monitor = h.MonitorEnabled()
		ed.loginCommandID = h.LoginCommandID
		ed.termType, ed.backspace, ed.delete, ed.encoding = h.TermType, h.Backspace, h.Delete, h.Encoding
	}
	if h == nil || h.Auth != config.AuthKey {
		ed.key = a.defaultKeyChoice()
	}
	ed.proxy = a.proxyFieldsOf(h)
	ed.tunnels = newTunnelEditor(h)
	a.editor = ed
	a.readEditorSecret(ed, h)
	spec := editorSpec(h != nil)
	if from == WindowManager && a.windowOpen(WindowManager) {
		// A sheet of the manager on macOS, showing its title inside;
		// on Linux GTK blocks the main window too while it is open, as
		// FinalShell's own dialogs do. Saving shows in the manager.
		spec.Parent, spec.Modal = WindowManager, true
	}
	a.openWindow(spec, a.editorView)
}

// validTermType tells whether s can be a terminal type, a terminfo
// name: letters, digits and a few signs.
func validTermType(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-.+_", r))
	})
}

// problems are what is wrong with the fields, said in the language shown.
func (ed *connEditor) problems() map[editorField]string {
	errs := map[editorField]string{}
	if strings.TrimSpace(ed.addr) == "" {
		errs[fieldAddr] = locales.ErrHostRequired()
	}
	if port, err := strconv.Atoi(strings.TrimSpace(ed.port)); err != nil || port < 1 || port > 65535 {
		errs[fieldPort] = locales.ErrPortInvalid()
	}
	if strings.TrimSpace(ed.user) == "" {
		errs[fieldUser] = locales.ErrUserRequired()
	}
	if ed.auth == config.AuthKey && ed.key.file() && strings.TrimSpace(ed.keyPath) == "" {
		errs[fieldKeyPath] = locales.ErrKeyFileRequired()
	}
	if !validTermType(strings.TrimSpace(ed.termType)) {
		errs[fieldTermType] = locales.ErrTermTypeInvalid()
	}
	ed.proxyProblems(errs)
	return errs
}

// saveEditor checks the editor's fields and saves them, closing the
// editor; when something is wrong it shows the first page with an error,
// and keeps the editor open.
func (a *App) saveEditor() {
	ed := a.editor
	ed.checked = true
	a.refreshKeyChoice(ed)
	if errs := ed.problems(); len(errs) > 0 {
		first, here := "", false
		for _, f := range append([]editorField{fieldAddr, fieldPort, fieldUser, fieldKeyPath, fieldTermType}, proxyFieldOrder...) {
			if errs[f] != "" {
				first = cmp.Or(first, f.page())
				here = here || f.page() == ed.nav.Page
			}
		}
		if !here {
			ed.nav.Page = first
		}
		return
	}
	var h *config.Host
	if ed.id != "" {
		// Deleted in the manager while the editor was open: not saved back.
		if h = a.hosts.Host(ed.id); h == nil || h.Deleted() {
			ed.saveErr = locales.ErrHostDeleted
			return
		}
	} else {
		h = &config.Host{Folder: ed.folder, CreatedAt: time.Now()}
		a.hosts.Add(h)
		ed.id = h.ID
	}
	port, _ := strconv.Atoi(strings.TrimSpace(ed.port))
	h.Name, h.Addr, h.Port, h.Notes = strings.TrimSpace(ed.name), strings.TrimSpace(ed.addr), port, ed.notes
	h.User, h.Auth = strings.TrimSpace(ed.user), ed.auth
	secret := ed.password
	h.KeyPath = ""
	switch ed.auth {
	case config.AuthKey:
		h.KeyPath, secret = strings.TrimSpace(ed.keyPath), ed.passphrase
		if !ed.key.file() { // the passphrase is kept with the key
			h.KeyPath, secret = "", ""
		}
	case config.AuthAgent:
		secret = ""
	}
	a.saveKeyChoice(h, ed)
	a.keepLogin(h, secret, ed.remember, ed.readingSecret)
	h.NoMonitor = !ed.monitor
	h.LoginCommandID = ed.loginCommandID
	h.TermType, h.Backspace, h.Delete, h.Encoding = strings.TrimSpace(ed.termType), ed.backspace, ed.delete, ed.encoding
	if h.TermType == config.DefaultTermType {
		h.TermType = ""
	}
	a.saveProxy(h, &ed.proxy)
	h.Tunnels = ed.tunnels.result()
	a.keepProxySecret(h, ed.remember, ed.readingProxySecret)
	tree := ed.tree
	if tree == nil {
		tree = &a.manager
	}
	tree.reveal(managerItem{host: h.ID})
	a.redraw() // the manager, the Connections page and the sessions show the host

	if err := a.saveHosts(a.hosts); err != nil {
		ed.saveErr = func() string { return locales.ErrSaveFailed(err.Error()) }
		return
	}
	ed.saveErr = nil
	a.closeWindow(WindowEditor)
}

// browseKey asks for the private key file, starting where the one typed
// is, else in ~/.ssh.
func (a *App) browseKey() {
	ed := a.editor
	dir := ""
	if p := strings.TrimSpace(ed.keyPath); p != "" {
		dir = filepath.Dir(sshx.ExpandHome(p))
	} else if home, err := os.UserHomeDir(); err == nil {
		if fi, err := os.Stat(filepath.Join(home, ".ssh")); err == nil && fi.IsDir() {
			dir = filepath.Join(home, ".ssh")
		}
	}
	title := locales.ChooseKeyFile()
	go func() {
		path, err := a.plat.OpenFile(WindowEditor, title, dir)
		if err != nil || path == "" {
			return
		}
		a.post(func() {
			if a.editor == ed {
				ed.keyPath = path
			}
		})
	}()
}

// termTypes are the terminal types the editor suggests.
var termTypes = []string{"xterm-256color", "xterm", "xterm-color", "vt100", "vt220", "linux", "screen-256color", "tmux-256color", "ansi"}

// editorView is the connection editor's window: the pages on the left,
// OK and Cancel below. Enter is OK, but in the notes, where it breaks
// the line, and Escape is Cancel.
func (a *App) editorView() {
	c := ui.Current()
	ed := a.editor
	if ed == nil {
		return
	}
	// Enter where no field takes it, and Enter in a text input, which
	// takes it as submitting.
	// TODO(mygo 1.0): c.Shortcut is gone: use ui.Shortcut(mods, key, func() { … })
	submit := c.Shortcut(0, ui.KeyEnter)
	input := func(e ui.Element) ui.Element {
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		submit = e.Submitted() || submit
		return e
	}
	var errs map[editorField]string
	if ed.checked {
		errs = ed.problems()
	}
	pages := []widgets.NavPage{
		{ID: editorSSH, Title: locales.EditorPageSSH, View: func() { a.sshPage(ed, errs, input) }},
		{ID: editorTerminal, Title: locales.EditorPageTerminal, View: func() { a.terminalPage(ed, errs, input) }},
		{ID: editorProxy, Title: locales.EditorPageProxy, View: func() { a.proxyPage(ed, errs, input) }},
		{ID: editorTunnels, Title: locales.EditorPageTunnels, View: func() { a.tunnelsPage(ed) }},
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		widgets.NavPages(&ed.nav, pages).Style(style.Grow(1), style.MinHeight(0))
		ui.Row().Style(style.Gap(8), style.Padding(10, 16), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ed.saveErr != nil {
				ui.Text(ed.saveErr()).Style(style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
			} else {
				ui.Spacer()
			}
			ui.Button(locales.Cancel()).OnClick(func() {
				a.closeWindow(WindowEditor)
			})
			// TODO(mygo 1.0): this handler changes submit, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.PrimaryButton(locales.Ok()).OnClick(func() {
				submit = true
			})
		})
	})
	if submit && a.editor == ed {
		a.saveEditor()
	}
}

// sshPage is the editor's first page: the address, how to log in, and
// options for the session. input marks a text input whose Enter is OK.
func (a *App) sshPage(ed *connEditor, errs map[editorField]string, input func(ui.Element) ui.Element) {
	ui.Form(func() {
		ui.Fieldset(locales.SectionGeneral(), func() {
			ui.Field(locales.FieldName(), func() {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ed.name in a *ui.Signal and pass it
				input(ui.TextInput(&ed.name).Placeholder(locales.FieldNamePlaceholder()))
			})
			ui.Field(locales.FieldHost(), func() {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ed.addr in a *ui.Signal and pass it
				input(ui.TextInput(&ed.addr).Placeholder(locales.FieldHostPlaceholder()).AutoFocus())
			}).Error(errs[fieldAddr])
			ui.Field(locales.FieldPort(), func() {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ed.port in a *ui.Signal and pass it
				input(ui.TextInput(&ed.port).Style(style.Width(90)))
			}).Error(errs[fieldPort])
			ui.Field(locales.FieldNotes(), func() {
				// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep ed.notes in a *ui.Signal and pass it
				ui.TextArea(&ed.notes).Lines(2, 4)
			})
		})
		ui.Fieldset(locales.SectionAuth(), func() {
			ui.Field(locales.FieldAuth(), func() {
				kinds := []config.AuthKind{config.AuthPassword, config.AuthKey, config.AuthAgent}
				names := []string{locales.AuthPassword(), locales.AuthKey(), locales.AuthAgent()}
				chosen := names[max(slices.Index(kinds, ed.auth), 0)]
				// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Select(&chosen, names).Style(style.Width(160)).Changed() {
					ed.auth = kinds[slices.Index(names, chosen)]
				}
			})
			ui.Field(locales.FieldUser(), func() {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ed.user in a *ui.Signal and pass it
				input(ui.TextInput(&ed.user))
			}).Error(errs[fieldUser])
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch ed.auth {
			case config.AuthAgent:
				a.agentField(ed)
			case config.AuthKey:
				a.keySelectField(ed)
				if !ed.key.file() {
					break
				}
				ui.Field(locales.FieldKeyFile(), func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ed.keyPath in a *ui.Signal and pass it
						input(ui.TextInput(&ed.keyPath).Placeholder("~/.ssh/id_ed25519").Style(style.Grow(1), style.MinWidth(0)))
						ui.Button(locales.Browse()).OnClick(func() {
							a.browseKey()
						})
					})
				}).Error(errs[fieldKeyPath])
				ui.Field(locales.FieldPassphrase(), func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ed.passphrase in a *ui.Signal and pass it
					input(ui.TextInput(&ed.passphrase).Password(true).Placeholder(locales.PassphrasePlaceholder()))
				})
			default:
				ui.Field(locales.FieldPassword(), func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ed.password in a *ui.Signal and pass it
					input(ui.TextInput(&ed.password).Password(true))
				})
			}
			if ed.auth == config.AuthPassword || ed.auth == config.AuthKey && ed.key.file() {
				a.rememberField(&ed.remember, ed.auth == config.AuthKey)
			}
		})
		ui.Fieldset(locales.SectionAdvanced(), func() {
			a.loginCommandField(ed)
			ui.Field("", func() {
				// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep ed.monitor in a *ui.Signal and pass it
				ui.Checkbox(&ed.monitor, locales.MonitorChannel())
			}).Description(locales.MonitorChannelHint())
		}).Style(style.Gap(6))
	})
}

// loginCommandField keeps a missing reference selected until the user
// explicitly chooses another command or None.
func (a *App) loginCommandField(ed *connEditor) {
	store := a.quick()
	ids, labels := loginCommandChoices(store, ed.loginCommandID)
	ui.Field(locales.FieldLoginCommand(), func() {
		selected := labels[slices.Index(ids, ed.loginCommandID)]
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep selected in a *ui.Signal and pass it
			selectCommand := ui.Select(&selected, labels).Label(locales.FieldLoginCommand())
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(store.Commands) == 0 {
				// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
				selectCommand.Width(144)
				ui.Text(locales.LoginCommandEmpty()).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(12), style.Grow(1), style.MinWidth(0))
			} else {
				// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
				selectCommand.FillWidth().Tooltip(locales.LoginCommandHint())
			}
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if selectCommand.Changed() {
				ed.loginCommandID = ids[slices.Index(labels, selected)]
			}
		})
	})
}

// loginCommandChoices follows the Commands panel's group and command order.
func loginCommandChoices(store *config.QuickCommands, current string) (ids, labels []string) {
	ids, labels = []string{""}, []string{locales.LoginCommandNone()}
	if current != "" && store.Command(current) == nil {
		ids = append(ids, current)
		labels = append(labels, locales.LoginCommandMissing())
	}
	used := make(map[string]bool)
	for _, label := range labels {
		used[label] = true
	}
	groupIDs, groupLabels := quickGroupChoices(store)
	for i, groupID := range groupIDs {
		for _, cmd := range store.InGroup(groupID) {
			label := cmd.Title()
			if groupID != "" {
				label = groupLabels[i] + " / " + label
			} else if store.Group(cmd.Group) != nil {
				continue // shown under its group
			}
			ids = append(ids, cmd.ID)
			labels = append(labels, uniqueQuickLabel(label, used))
		}
	}
	return ids, labels
}

// agentField is the SSH agent's line of the editor, for a host that logs
// in with one: the address is the options', and Check lists its keys.
func (a *App) agentField(ed *connEditor) {
	ui.Field(locales.FieldAgent(), func() {
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text(locales.AgentUsesOptions())
				ui.Button(locales.AgentCheck()).Label(locales.AgentCheckLabel()).Disabled(ed.agentCheck.running).OnClick(func() {
					a.checkAgent(&ed.agentCheck)
				})
			})
			agentCheckView(&ed.agentCheck)
		})
	}).Description(locales.AgentEditorNote())
}

// terminalPage is the editor's page of the terminal's options.
func (a *App) terminalPage(ed *connEditor, errs map[editorField]string, input func(ui.Element) ui.Element) {
	ui.Form(func() {
		ui.Field(locales.FieldTermType(), func() {
			// TODO(mygo 1.0): ui.Autocomplete takes a signal in 1.0, not a pointer: keep ed.termType in a *ui.Signal and pass it
			input(ui.Autocomplete(&ed.termType, termTypes).Placeholder(config.DefaultTermType).Style(style.Width(240)))
		}).Error(errs[fieldTermType])
		ui.Field(locales.FieldEncoding(), func() {
			def := a.settings.TermEncodingName()
			choiceSelect(locales.FieldEncoding(), &ed.encoding, encodingChoices, &def)
		}).Description(locales.EncodingHint())
		ui.Field(locales.FieldBackspace(), func() {
			def := a.settings.TermBackspaceKey()
			choiceSelect(locales.FieldBackspace(), &ed.backspace, backspaceChoices, &def)
		})
		ui.Field(locales.FieldDelete(), func() {
			def := a.settings.TermDeleteKey()
			choiceSelect(locales.FieldDelete(), &ed.delete, deleteChoices, &def)
		})
	})
	widgets.Muted(locales.TerminalNextConnect()).Style(style.FontSize(12))
}
