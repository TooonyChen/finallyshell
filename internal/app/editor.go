package app

import (
	"cmp"
	"maps"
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
				here = here || f.page() == ed.nav.Page.Peek()
			}
		}
		if !here {
			ed.nav.Page.Set(first)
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

// editorForm is what the editor's pages make their fields with.
type editorForm struct {
	a    *App
	ed   *connEditor
	errs *ui.Memo[map[editorField]string] // none until OK was pressed
}

// input is a text field of p whose Enter is OK.
func (f editorForm) input(p *string) *ui.TextInputElement {
	return ui.TextInput(f.a.bound(p)).OnSubmit(f.a.on(f.a.saveEditor))
}

// err is what is wrong with a field, for its Error.
func (f editorForm) err(field editorField) func() string {
	return func() string { return f.errs.Get()[field] }
}

// editorView is the connection editor's window: the pages on the left,
// OK and Cancel below. Enter is OK, but in the notes, where it breaks
// the line, and Escape is Cancel.
func (a *App) editorView() {
	ed := a.editor
	if ed == nil {
		return
	}
	save := a.on(func() {
		if a.editor == ed {
			a.saveEditor()
		}
	})
	// Enter where no field takes it; it is the tunnels' dialog's while
	// that shows.
	ui.Shortcut(0, ui.KeyEnter, func() {
		if !ed.tunnels.dialog && ed.proxy.form == nil {
			save()
		}
	})
	f := editorForm{a: a, ed: ed, errs: ui.NewMemoFunc(a.live(func() map[editorField]string {
		if !ed.checked {
			return nil
		}
		return ed.problems()
	}), maps.Equal)}
	pages := []widgets.NavPage{
		{ID: editorSSH, Title: locales.EditorPageSSH, View: f.sshPage},
		{ID: editorTerminal, Title: locales.EditorPageTerminal, View: f.terminalPage},
		{ID: editorProxy, Title: locales.EditorPageProxy, View: f.proxyPage},
		{ID: editorTunnels, Title: locales.EditorPageTunnels, View: func() { a.tunnelsPage(ed) }},
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		widgets.NavPages(&ed.nav, pages).Style(style.Grow(1), style.MinHeight(0))
		ui.Row().Style(style.Gap(8), style.Padding(10, 16), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Text(a.live(func() string {
				if ed.saveErr == nil {
					return ""
				}
				return ed.saveErr()
			})).Style(style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
			ui.Button(locales.Cancel()).OnClick(a.on(func() { a.closeWindow(WindowEditor) }))
			ui.PrimaryButton(locales.Ok()).OnClick(save)
		})
	})
}

// sshPage is the editor's first page: the address, how to log in, and
// options for the session.
func (f editorForm) sshPage() {
	a, ed := f.a, f.ed
	ui.Form(func() {
		ui.Fieldset(locales.SectionGeneral(), func() {
			ui.Field(locales.FieldName(), func() {
				f.input(&ed.name).Placeholder(locales.FieldNamePlaceholder())
			})
			ui.Field(locales.FieldHost(), func() {
				f.input(&ed.addr).Placeholder(locales.FieldHostPlaceholder()).AutoFocus()
			}).Error(f.err(fieldAddr))
			ui.Field(locales.FieldPort(), func() {
				f.input(&ed.port).Style(style.Width(90))
			}).Error(f.err(fieldPort))
			ui.Field(locales.FieldNotes(), func() {
				ui.TextArea(a.bound(&ed.notes)).Lines(2, 4)
			})
		})
		ui.Fieldset(locales.SectionAuth(), func() {
			ui.Field(locales.FieldAuth(), func() {
				a.pick([]config.AuthKind{config.AuthPassword, config.AuthKey, config.AuthAgent}, authName,
					func() config.AuthKind { return ed.auth }, func(k config.AuthKind) { ed.auth = k }).Style(style.Width(160))
			})
			ui.Field(locales.FieldUser(), func() {
				f.input(&ed.user)
			}).Error(f.err(fieldUser))
			ui.DynamicOn(a.live(func() config.AuthKind { return ed.auth }), func(auth config.AuthKind) {
				switch auth {
				case config.AuthAgent:
					a.agentField(ed)
				case config.AuthKey:
					a.keySelectField(ed)
					ui.Show(a.live(func() bool { return ed.key.file() }), func() {
						ui.Field(locales.FieldKeyFile(), func() {
							ui.Row().Style(style.Gap(8)).Children(func() {
								f.input(&ed.keyPath).Placeholder("~/.ssh/id_ed25519").Style(style.Grow(1), style.MinWidth(0))
								ui.Button(locales.Browse()).OnClick(a.browseKey)
							})
						}).Error(f.err(fieldKeyPath))
						ui.Field(locales.FieldPassphrase(), func() {
							f.input(&ed.passphrase).Password(true).Placeholder(locales.PassphrasePlaceholder())
						})
						a.rememberField(&ed.remember, true)
					})
				default:
					ui.Field(locales.FieldPassword(), func() {
						f.input(&ed.password).Password(true)
					})
					a.rememberField(&ed.remember, false)
				}
			})
		})
		ui.Fieldset(locales.SectionAdvanced(), func() {
			a.loginCommandField(ed)
			ui.Field("", func() {
				ui.Checkbox(a.bound(&ed.monitor), locales.MonitorChannel())
			}).Description(locales.MonitorChannelHint())
		}).Style(style.Gap(6))
	})
}

// authName is what the editor calls a way to log in.
func authName(k config.AuthKind) string {
	switch k {
	case config.AuthKey:
		return locales.AuthKey()
	case config.AuthAgent:
		return locales.AuthAgent()
	}
	return locales.AuthPassword()
}

// loginCommandField keeps a missing reference selected until the user
// explicitly chooses another command or None.
func (a *App) loginCommandField(ed *connEditor) {
	choices := func() (ids, labels []string) { return loginCommandChoices(a.quick(), ed.loginCommandID) }
	selected := a.bind(func() string {
		ids, labels := choices()
		return labels[slices.Index(ids, ed.loginCommandID)]
	}, func(label string) {
		ids, labels := choices()
		if i := slices.Index(labels, label); i >= 0 {
			ed.loginCommandID = ids[i]
		}
	})
	ui.Field(locales.FieldLoginCommand(), func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			none := a.live(func() bool { return len(a.quick().Commands) == 0 })
			ui.Select(selected, a.live(func() []string { _, labels := choices(); return labels })).Label(locales.FieldLoginCommand()).
				Tooltip(func() string {
					if none() {
						return ""
					}
					return locales.LoginCommandHint()
				}).
				Style(style.Dynamic(func() style.Attr {
					if none() {
						return style.Of(style.Width(144))
					}
					return style.Of(style.Width(style.Fill))
				}))
			ui.Show(none, func() {
				ui.Text(locales.LoginCommandEmpty()).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(12), style.Grow(1), style.MinWidth(0))
			})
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
				ui.Button(locales.AgentCheck()).Label(locales.AgentCheckLabel()).Disabled(a.live(func() bool { return ed.agentCheck.running })).OnClick(a.on(func() {
					a.checkAgent(&ed.agentCheck)
				}))
			})
			a.agentCheckView(&ed.agentCheck)
		})
	}).Description(locales.AgentEditorNote())
}

// terminalPage is the editor's page of the terminal's options.
func (f editorForm) terminalPage() {
	a, ed := f.a, f.ed
	ui.Form(func() {
		ui.Field(locales.FieldTermType(), func() {
			ui.Autocomplete(a.bound(&ed.termType), termTypes).OnSubmit(a.on(a.saveEditor)).Placeholder(config.DefaultTermType).Style(style.Width(240))
		}).Error(f.err(fieldTermType))
		ui.Field(locales.FieldEncoding(), func() {
			a.choiceSelect(locales.FieldEncoding(), func() config.Encoding { return ed.encoding }, func(v config.Encoding) { ed.encoding = v }, encodingChoices, a.settings.TermEncodingName)
		}).Description(locales.EncodingHint())
		ui.Field(locales.FieldBackspace(), func() {
			a.choiceSelect(locales.FieldBackspace(), func() config.BackspaceKey { return ed.backspace }, func(v config.BackspaceKey) { ed.backspace = v }, backspaceChoices, a.settings.TermBackspaceKey)
		})
		ui.Field(locales.FieldDelete(), func() {
			a.choiceSelect(locales.FieldDelete(), func() config.DeleteKey { return ed.delete }, func(v config.DeleteKey) { ed.delete = v }, deleteChoices, a.settings.TermDeleteKey)
		})
	})
	widgets.Muted(locales.TerminalNextConnect()).Style(style.FontSize(12))
}
