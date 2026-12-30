package app

import (
	"strings"

	"finallyshell/internal/cloudsync"
	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// gistTokenURL opens GitHub's page for a new token with the gist scope.
const gistTokenURL = "https://github.com/settings/tokens/new?scopes=gist&description=Finallyshell%20sync"

// syncProviders are the Sync page's choices of where to sync.
var syncProviders = []choice[config.SyncProvider]{
	{config.SyncOff, locales.SyncOff},
	{config.SyncGist, locales.SyncGist},
	{config.SyncWebDAV, locales.SyncWebDAV},
	{config.SyncS3, locales.SyncS3},
}

// syncIntervals are the minutes automatic sync can wait between syncs.
var syncIntervals = []int{5, 15, 30, 60}

// syncPage is Options › Sync: where to sync, its credentials, the sync
// password, what to include, when to sync, and syncing now.
func (a *App) syncPage() {
	c := ui.Current()
	s := &a.settings.Sync
	provider := a.live(func() config.SyncProvider { return s.Provider })
	ui.Column().Style(style.Gap(8)).Children(func() {
		widgets.Muted(locales.SyncIntro()).Style(style.FontSize(12))
	})
	a.follow(func() {
		if s.Provider == config.SyncOff {
			return
		}
		a.loadSyncSecrets()
		if !a.sync.stateLoaded {
			a.sync.state, a.sync.stateLoaded = config.LoadSyncState(), true
			a.changed()
		}
	})
	ui.Form(func() {
		ui.Field(locales.SyncService(), func() {
			a.choiceSelect(locales.SyncService(), func() config.SyncProvider { return s.Provider }, func(p config.SyncProvider) {
				a.changeSettings(func() { s.Provider = p })
				a.sync.err, a.sync.done, a.sync.confirmReplace = nil, nil, false
			}, syncProviders, nil)
		})
		ui.DynamicOn(provider, func(p config.SyncProvider) {
			switch p {
			case config.SyncGist:
				a.syncCredentialField(locales.SyncGistToken(), locales.SyncGistTokenHint())
				ui.Field("", func() { ui.Link(locales.SyncGistNewToken(), gistTokenURL) })
				a.syncTextField(locales.SyncGistID(), locales.SyncGistIDPlaceholder(), &s.GistID).Description(locales.SyncGistIDHint())
			case config.SyncWebDAV:
				a.syncTextField(locales.SyncWebDAVURL(), "https://dav.jianguoyun.com/dav/finallyshell/", &s.WebDAVURL)
				a.syncTextField(locales.SyncUser(), "", &s.WebDAVUser)
				a.syncCredentialField(locales.SyncWebDAVPassword(), locales.SyncWebDAVPasswordHint())
			case config.SyncS3:
				a.syncTextField(locales.SyncS3Endpoint(), "https://<account>.r2.cloudflarestorage.com", &s.S3Endpoint).Description(locales.SyncS3EndpointHint())
				a.syncTextField(locales.SyncS3Region(), "us-east-1", &s.S3Region)
				a.syncTextField(locales.SyncS3Bucket(), "", &s.S3Bucket)
				a.syncTextField(locales.SyncS3Key(), cloudsync.FileName, &s.S3Key)
				a.syncTextField(locales.SyncS3AccessKey(), "", &s.S3AccessKeyID)
				a.syncCredentialField(locales.SyncS3SecretKey(), "")
			}
			if p != config.SyncOff {
				ui.Field(locales.SyncPassword(), func() {
					ui.TextInput(a.bind(func() string { return a.sync.password }, a.setSyncPassword)).Password(true).
						Label(locales.SyncPassword()).Style(style.Width(260))
				}).Description(locales.SyncPasswordHint())
			}
		})
	})

	ui.Show(func() bool { return provider() != config.SyncOff }, func() {
		ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
			a.settingCheck(locales.SyncIncludePasswords(), &s.Passwords)
			widgets.Muted(locales.SyncIncludePasswordsHint()).Style(style.FontSize(12), style.PaddingStart(18))
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				a.check(locales.SyncAutomatically(), func() bool { return s.Auto }, func(on bool) {
					a.changeSettings(func() { s.Auto = on })
					a.sync.nextCheck = a.sync.lastTry // check at once
				})
				a.pick(syncIntervals, func(m int) string { return locales.SyncEveryMinutes(m) }, func() int { return s.IntervalOrDefault() }, func(m int) {
					a.changeSettings(func() { s.Interval = m })
				}).Style(style.Width(160)).Label(locales.SyncAutomatically()).Disabled(a.live(func() bool { return !s.Auto }))
			})
			widgets.Muted(locales.SyncAutomaticallyHint()).Style(style.FontSize(12), style.PaddingStart(18))
		})

		ui.Column().Style(style.Gap(8), style.Padding(12, 0, 0, 0)).Children(func() {
			blocked := a.live(func() bool { return !a.syncReady() || a.sync.running })
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.PrimaryButton(locales.SyncNow()).Disabled(blocked).OnClick(a.on(func() { a.startSync(false, c.Now()) }))
				a.syncStatus()
			})
			ui.Show(a.live(func() bool { return !a.sync.confirmReplace }), func() {
				ui.Row().Children(func() {
					ui.Button(locales.SyncReplaceRemote()).Disabled(blocked).OnClick(a.on(func() { a.sync.confirmReplace = true }))
				})
			}, func() {
				widgets.Muted(locales.SyncReplaceRemoteConfirm())
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Button(locales.SyncReplaceRemoteYes()).OnClick(a.on(func() { a.startSync(true, c.Now()) }))
					ui.Button(locales.Cancel()).OnClick(a.on(func() { a.sync.confirmReplace = false }))
				})
			})
		})
	})
}

// syncStatus says what sync is doing, did last, or lacks.
func (a *App) syncStatus() {
	st := &a.sync
	type status struct {
		text   string
		failed bool
	}
	ui.DynamicOn(a.live(func() status {
		switch {
		case st.running:
			return status{locales.SyncRunning(), false}
		case st.err != nil:
			return status{syncErrorText(st.err), true}
		case !a.syncReady() && st.loaded:
			return status{locales.SyncIncomplete(), false}
		case st.done != nil || !st.state.At.IsZero():
			return status{a.syncDoneText(), false}
		}
		return status{}
	}), func(s status) {
		if s.text == "" {
			return
		}
		color := style.Palette.TextMuted
		if s.failed {
			color = style.Palette.Danger
		}
		ui.Text(s.text).Style(style.TextColor(color), style.FontSize(12), style.Grow(1), style.MinWidth(0))
	})
}

// syncDoneText is what the last sync did, and when.
func (a *App) syncDoneText() string {
	st := &a.sync
	at := st.state.At.Local().Format("2006-01-02 15:04")
	var parts []string
	if r := st.done; r != nil {
		switch {
		case r.Created:
			parts = append(parts, locales.SyncCreated())
		case r.Changed && r.Uploaded:
			parts = append(parts, locales.SyncMerged())
		case r.Changed:
			parts = append(parts, locales.SyncDownloaded())
		case r.Uploaded:
			parts = append(parts, locales.SyncUploaded())
		default:
			parts = append(parts, locales.SyncUpToDate())
		}
		if r.Conflicts > 0 {
			parts = append(parts, locales.SyncConflicts(r.Conflicts))
		}
	}
	return strings.Join(append([]string{locales.SyncLastSynced(at)}, parts...), " · ")
}

// syncTextField is the field of the Sync page's settings that value is,
// set as it is typed.
func (a *App) syncTextField(label, placeholder string, value *string) *ui.FieldElement {
	return ui.Field(label, func() {
		ui.TextInput(a.trimmed(func() string { return *value }, func(v string) {
			a.changeSettings(func() { *value = v })
		})).Placeholder(placeholder).Label(label).Style(style.Width(360))
	})
}

// syncCredentialField is the provider's credential, kept in the
// credential store as it is typed.
func (a *App) syncCredentialField(label, hint string) {
	f := ui.Field(label, func() {
		ui.TextInput(a.trimmed(func() string {
			if a.sync.credFor != a.settings.Sync.Provider {
				return ""
			}
			return a.sync.credential
		}, a.setSyncCredential)).Password(true).Label(label).Style(style.Width(360))
	})
	if hint != "" {
		f.Description(hint)
	}
}
