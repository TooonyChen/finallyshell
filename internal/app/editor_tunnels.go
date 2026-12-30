package app

import (
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tunnelEditor is the connection editor's Tunnels page: the host's
// tunnels as edited, saved with the host on OK, and the dialog that adds
// or changes one.
type tunnelEditor struct {
	list []config.Tunnel
	row  int // the row chosen, -1 for none

	dialog  bool
	editing int // the row the dialog changes, -1 for a new tunnel
	form    tunnelForm
}

// tunnelForm is the dialog's fields, as typed.
type tunnelForm struct {
	kind                   config.TunnelKind
	listenPort             string
	public                 bool // listens on listenHost, not the loopback
	listenHost             string
	targetHost, targetPort string
	enabled                bool
	// keep is the tunnel edited, whose keys this build does not know
	// are kept.
	keep config.Tunnel
	// checked is set once OK was pressed, as the editor's.
	checked bool
}

// tunnelField names a field of the dialog that can be wrong.
type tunnelField int

const (
	fieldListenPort tunnelField = iota
	fieldListenHost
	fieldTargetHost
	fieldTargetPort
)

// newTunnelEditor is the page for h's tunnels; nil for a new host.
func newTunnelEditor(h *config.Host) tunnelEditor {
	te := tunnelEditor{row: -1, editing: -1}
	if h != nil {
		te.list = slices.Clone(h.Tunnels)
	}
	return te
}

// result is the tunnels to save: nil for none, as the host had.
func (te *tunnelEditor) result() []config.Tunnel {
	if len(te.list) == 0 {
		return nil
	}
	return slices.Clone(te.list)
}

// tunnelKindLabel is the kind of a tunnel in the language shown.
func tunnelKindLabel(k config.TunnelKind) string {
	switch k {
	case config.TunnelLocal:
		return locales.TunnelKindLocal()
	case config.TunnelRemote:
		return locales.TunnelKindRemote()
	case config.TunnelDynamic:
		return locales.TunnelKindDynamic()
	}
	return string(k)
}

// tunnelTarget is where t forwards to, as the tables show it.
func tunnelTarget(t *config.Tunnel) string {
	if t.Kind == config.TunnelDynamic {
		return locales.TunnelSocks()
	}
	return t.TargetAddr()
}

func tunnelColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "type", Title: locales.ColTunnelType(), Width: 110},
		{ID: "listen", Title: locales.ColTunnelListen(), MinWidth: 120},
		{ID: "target", Title: locales.ColTunnelTarget(), MinWidth: 120},
		{ID: "enabled", Title: locales.ColTunnelEnabled(), Width: 64, Align: style.Center},
	}
}

// tunnelsPage is the editor's Tunnels page: a table of the host's
// tunnels, with buttons to add, change and remove them.
func (a *App) tunnelsPage(ed *connEditor) {
	te := &ed.tunnels
	widgets.Muted(locales.TunnelsIntro()).Style(style.FontSize(12))
	count := func() int { return len(te.list) }
	tunnel := func(row int) *config.Tunnel { t := at(te.list, row); return &t }
	chosen := a.bound(&te.row)
	ui.Table(a.live(func() []int { return places(count()) }), func(row int) int { return row }, tunnelColumns(), func(row, col int) {
		switch col {
		case 0:
			ui.Text(a.live(func() string { return tunnelKindLabel(tunnel(row).Kind) })).Style(style.SingleLine(true))
		case 1:
			ui.Row().Style(style.Gap(6)).Children(func() {
				ui.Text(a.live(func() string { return tunnel(row).ListenAddr() })).Style(style.SingleLine(true))
				ui.Show(a.live(func() bool { return !config.IsLoopback(tunnel(row).ListenHost) }), func() {
					ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(13), style.TextColor(style.Palette.Warning)).
						Tooltip(a.live(func() string { return publicWarning(tunnel(row).Kind) }))
				})
			})
		case 2:
			ui.Text(a.live(func() string { return tunnelTarget(tunnel(row)) })).Style(style.SingleLine(true), style.TextColor(a.live(func() style.Color {
				switch {
				case tunnel(row).Kind != config.TunnelDynamic:
					return style.Color{} // the row's
				case chosen.Get() == row:
					return style.Palette.AccentText.Alpha(0.8)
				}
				return style.Palette.TextMuted
			})))
		case 3:
			a.check("", func() bool { return tunnel(row).Enabled() }, func(on bool) {
				if row < count() {
					te.list[row].Disabled = !on
				}
			}).Label(locales.TunnelStartWithSession())
		}
	}).RowHeight(0).Select(chosen).RowLabel(func(row int) string { return tunnelKindLabel(tunnel(row).Kind) + " " + tunnel(row).ListenAddr() }).
		OnActivate(a.onWith(te.open)).
		Style(style.Height(220), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).Children(func() {
		ui.Show(a.live(func() bool { return count() == 0 }), func() {
			widgets.Muted(locales.TunnelsEmpty()).Style(style.Padding(36, 12))
		})
	})
	none := a.live(func() bool { return te.row < 0 || te.row >= count() })
	ui.Row().Style(style.Gap(8)).Children(func() {
		ui.Button(locales.TunnelAdd()).OnClick(a.on(func() { te.open(-1) }))
		ui.Button(locales.TunnelEdit()).Disabled(none).OnClick(a.on(func() { te.open(te.row) }))
		ui.Button(locales.TunnelRemove()).Disabled(none).OnClick(a.on(func() {
			te.list = slices.Delete(te.list, te.row, te.row+1)
			te.row = min(te.row, len(te.list)-1)
		}))
	})
	widgets.Muted(locales.TerminalNextConnect()).Style(style.FontSize(12))
	ui.Dialog(a.bound(&te.dialog), func(panel ui.Element) {
		dialogWidth(panel)
		a.tunnelDialog(te)
	})
}

// open shows the dialog for the tunnel in row, or a new one for -1.
func (te *tunnelEditor) open(row int) {
	t := config.Tunnel{Kind: config.TunnelLocal, TargetHost: config.LoopbackHost}
	if row >= 0 {
		t = te.list[row]
	}
	f := tunnelForm{kind: t.Kind, keep: t, enabled: t.Enabled(), targetHost: t.TargetHost, listenHost: t.ListenHost}
	if t.ListenPort != 0 {
		f.listenPort = strconv.Itoa(t.ListenPort)
	}
	if t.TargetPort != 0 {
		f.targetPort = strconv.Itoa(t.TargetPort)
	}
	if !config.IsLoopback(t.ListenHost) {
		f.public = true
	} else {
		f.listenHost = ""
	}
	te.form, te.editing, te.dialog = f, row, true
}

// validPort reads a port from 1 to 65535.
func validPort(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n >= 1 && n <= 65535
}

// validHost tells whether s can be an address or a host name.
func validHost(s string) bool {
	if s == "" {
		return false
	}
	if net.ParseIP(s) != nil {
		return true
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_')
	})
}

// tunnel is the tunnel the form says, with the keys the one edited had
// that this build does not know.
func (f *tunnelForm) tunnel() config.Tunnel {
	t := f.keep
	t.Kind = f.kind
	t.ListenPort, _ = strconv.Atoi(strings.TrimSpace(f.listenPort))
	t.ListenHost = ""
	if f.public {
		t.ListenHost = strings.TrimSpace(f.listenHost)
	}
	if remoteSide(f.kind) && strings.EqualFold(t.ListenHost, "localhost") {
		t.ListenHost = "" // the server's 127.0.0.1
	}
	t.TargetHost, t.TargetPort = "", 0
	if f.kind != config.TunnelDynamic {
		t.TargetHost = strings.TrimSpace(f.targetHost)
		t.TargetPort, _ = strconv.Atoi(strings.TrimSpace(f.targetPort))
	}
	t.Disabled = !f.enabled
	return t
}

// remoteSide tells whether a tunnel of kind listens on the server.
func remoteSide(k config.TunnelKind) bool { return k == config.TunnelRemote }

// sameListener tells whether a and b would listen on the same port of
// the same machine.
func sameListener(a, b *config.Tunnel) bool {
	if remoteSide(a.Kind) != remoteSide(b.Kind) || a.ListenPort != b.ListenPort {
		return false
	}
	ha, hb := a.ListenHostOrLoopback(), b.ListenHostOrLoopback()
	wildcard := func(h string) bool { ip := net.ParseIP(h); return ip != nil && ip.IsUnspecified() }
	return ha == hb || wildcard(ha) || wildcard(hb)
}

// problems are what is wrong with the dialog's fields, in the language
// shown.
func (te *tunnelEditor) problems() map[tunnelField]string {
	f := &te.form
	errs := map[tunnelField]string{}
	if _, ok := validPort(f.listenPort); !ok {
		errs[fieldListenPort] = locales.ErrPortInvalid()
	}
	if host := strings.TrimSpace(f.listenHost); f.public && !validHost(host) {
		errs[fieldListenHost] = locales.ErrListenAddrInvalid()
	} else if f.public && remoteSide(f.kind) && !strings.EqualFold(host, "localhost") && net.ParseIP(host) == nil {
		// Sent to the server as an IP address: x/crypto would look a
		// name up on this computer.
		errs[fieldListenHost] = locales.ErrRemoteListenAddrIP()
	}
	if f.kind != config.TunnelDynamic {
		if strings.TrimSpace(f.targetHost) == "" {
			errs[fieldTargetHost] = locales.ErrTargetHostRequired()
		} else if !validHost(strings.TrimSpace(f.targetHost)) {
			errs[fieldTargetHost] = locales.ErrListenAddrInvalid()
		}
		if _, ok := validPort(f.targetPort); !ok {
			errs[fieldTargetPort] = locales.ErrPortInvalid()
		}
	}
	if errs[fieldListenPort] == "" && errs[fieldListenHost] == "" {
		t := f.tunnel()
		for i := range te.list {
			if i != te.editing && sameListener(&t, &te.list[i]) {
				errs[fieldListenPort] = locales.ErrTunnelDuplicate()
				break
			}
		}
	}
	return errs
}

// saveDialog puts the dialog's tunnel in the list, unless something is
// wrong with it.
func (te *tunnelEditor) saveDialog() {
	te.form.checked = true
	if len(te.problems()) > 0 {
		return
	}
	t := te.form.tunnel()
	if te.editing >= 0 && te.editing < len(te.list) {
		te.list[te.editing] = t
		te.row = te.editing
	} else {
		te.list = append(te.list, t)
		te.row = len(te.list) - 1
	}
	te.dialog = false
}

// publicWarning says who else can use a tunnel of kind that listens on
// an address other than the loopback.
func publicWarning(k config.TunnelKind) string {
	if remoteSide(k) {
		return locales.TunnelPublicWarnRemote()
	}
	return locales.TunnelPublicWarnLocal()
}

// tunnelDialog is the dialog that adds or changes a tunnel. Enter is OK,
// and Escape, as a click outside, Cancel.
func (a *App) tunnelDialog(te *tunnelEditor) {
	f := &te.form
	save := a.on(te.saveDialog)
	// Enter where no field takes it.
	ui.Shortcut(0, ui.KeyEnter, save)
	input := func(p *string) *ui.TextInputElement { return ui.TextInput(a.bound(p)).OnSubmit(save) }
	errs := ui.NewMemoFunc(a.live(func() map[tunnelField]string {
		if !f.checked {
			return nil
		}
		return te.problems()
	}), maps.Equal)
	err := func(field tunnelField) func() string {
		return func() string { return errs.Get()[field] }
	}
	kind := a.live(func() config.TunnelKind { return f.kind })
	title := locales.TunnelNew
	if te.editing >= 0 {
		title = locales.TunnelChange
	}
	ui.Column().Style(style.Width(460), style.Gap(10)).Children(func() {
		ui.Text(title).Style(style.FontSize(15), style.FontWeight(style.Bold))
		ui.Form(func() {
			ui.Field(locales.FieldTunnelType(), func() {
				a.pick([]config.TunnelKind{config.TunnelLocal, config.TunnelRemote, config.TunnelDynamic}, tunnelKindLabel, kind,
					func(k config.TunnelKind) { f.kind = k }).Style(style.Width(200))
			}).Description(func() string { return kindHint(kind()) })
			ui.Field(locales.FieldListenPort(), func() {
				input(&f.listenPort).Style(style.Width(90)).AutoFocus()
			}).Error(err(fieldListenPort))
			ui.Field("", func() {
				a.check(locales.TunnelOtherHosts(), func() bool { return f.public }, func(on bool) {
					if f.public = on; on && strings.TrimSpace(f.listenHost) == "" {
						f.listenHost = "0.0.0.0"
					}
				})
			}).Description(a.live(func() string {
				switch {
				case f.public:
					return ""
				case remoteSide(f.kind):
					return locales.TunnelLoopbackNoteRemote()
				}
				return locales.TunnelLoopbackNote()
			}))
			ui.Show(a.live(func() bool { return f.public }), func() {
				ui.Field(locales.FieldListenAddr(), func() {
					input(&f.listenHost).Style(style.Width(200))
				}).Error(err(fieldListenHost))
				ui.Row().Style(style.Gap(8), style.Padding(8, 10), style.Radius(6), style.Background(style.Palette.Warning.Alpha(0.12))).Children(func() {
					ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(15), style.TextColor(style.Palette.Warning))
					ui.Text(func() string { return publicWarning(kind()) }).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0))
				})
			})
			ui.Show(func() bool { return kind() != config.TunnelDynamic }, func() {
				ui.Field(locales.FieldTargetHost(), func() {
					input(&f.targetHost).Placeholder(func() string {
						if remoteSide(kind()) {
							return locales.TargetHostPlaceholderRemote()
						}
						return locales.TargetHostPlaceholderLocal()
					})
				}).Error(err(fieldTargetHost))
				ui.Field(locales.FieldTargetPort(), func() {
					input(&f.targetPort).Style(style.Width(90))
				}).Error(err(fieldTargetPort))
			})
			ui.Field("", func() {
				ui.Checkbox(a.bound(&f.enabled), locales.TunnelStartWithSession())
			})
		})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			ui.Button(locales.Cancel()).OnClick(a.on(func() { te.dialog = false }))
			ui.PrimaryButton(locales.Ok()).OnClick(save)
		})
	})
}

// kindHint says what a tunnel of kind does.
func kindHint(k config.TunnelKind) string {
	switch k {
	case config.TunnelRemote:
		return locales.TunnelHintRemote()
	case config.TunnelDynamic:
		return locales.TunnelHintDynamic()
	}
	return locales.TunnelHintLocal()
}
