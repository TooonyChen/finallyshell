package app

import (
	"os"
	"runtime"
	"slices"
	"time"

	"finallyshell/internal/icons"
	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// downloadsPopover is the Downloads popover at the top right of the file
// panel, as FinalShell's: the download folder, and the transfers of the
// queue, newest first. The Transfers tab shows the same jobs, oldest
// first, with the same rows (transferRow).
type downloadsPopover struct {
	open     bool
	choosing bool // the folder dialog is open
}

// taskbarState is what the app's icon shows of the transfers
// (Platform.ShowTransfers), and when it last changed.
type taskbarState struct {
	count    int
	progress float64
	at       time.Time
}

// taskbarEvery is how often at most the app's icon shows new progress; a
// new count shows at once.
const taskbarEvery = 250 * time.Millisecond

// popoverWidth is the width of the Downloads popover.
const popoverWidth = 480

// downloadDir is where downloads go unless the user chooses: the folder
// of the settings, else the system's downloads folder.
func (a *App) downloadDir() string {
	if dir := a.settings.DownloadDir; dir != "" {
		return dir
	}
	return a.plat.DownloadsDir()
}

// setDownloadDir makes dir the download folder, kept as "" when it is the
// system's, the default.
func (a *App) setDownloadDir(dir string) {
	if dir == a.plat.DownloadsDir() {
		dir = ""
	}
	a.changeSettings(func() { a.settings.DownloadDir = dir })
}

// chooseDownloadDir asks for a new download folder over the window of
// parent.
func (a *App) chooseDownloadDir(parent WindowKind) {
	p := &a.transfers.popover
	if p.choosing {
		return
	}
	p.choosing = true
	title := locales.ChooseDefaultDownloadFolder()
	go func() {
		dir, err := a.plat.ChooseFolder(parent, title)
		a.post(func() {
			p.choosing = false
			if err == nil && dir != "" {
				a.setDownloadDir(dir)
			}
		})
	}()
}

// showDownloadDir opens the download folder in the file manager, making
// it first when it is not there yet.
func (a *App) showDownloadDir() {
	dir := a.downloadDir()
	os.MkdirAll(dir, 0o755)
	a.plat.OpenPath(dir)
}

// showFolderLabel names the file manager's command on goos.
func showFolderLabel(goos string) string {
	switch goos {
	case "darwin":
		return locales.ShowInFinder()
	case "windows":
		return locales.ShowInExplorer()
	}
	return locales.ShowInFolder()
}

// overall tells how many transfers wait or run, and the fraction done of
// the bytes of those running that know their size: -1 when none does.
func (q *transferQueue) overall() (count int, progress float64) {
	var done, total int64
	known := false
	for _, t := range q.jobs {
		if t.finished() {
			continue
		}
		count++
		if t.state == transferRunning && t.total >= 0 {
			known = true
			done += min(t.done, t.total)
			total += t.total
		}
	}
	switch {
	case count == 0:
		return 0, 0
	case !known:
		return count, -1
	case total == 0: // empty files
		return count, 1
	}
	return count, float64(done) / float64(total)
}

// showTransfers shows the transfers under way on the app's icon, as the
// queue changes: a new count at once, new progress every taskbarEvery
// at most.
func (a *App) showTransfers() { a.showTransfersAt(time.Now()) }

func (a *App) showTransfersAt(now time.Time) {
	shown := &a.transfers.shown
	count, progress := a.transfers.overall()
	if count == shown.count && (progress == shown.progress || now.Sub(shown.at) < taskbarEvery) {
		return
	}
	*shown = taskbarState{count, progress, now}
	a.plat.ShowTransfers(count, progress)
}

// cancelTransfer stops t, waiting or running.
func (a *App) cancelTransfer(t *transferJob) {
	a.transfers.stop(t)
	a.showTransfers()
}

// canRetry tells whether t failed or was canceled, and its session is
// still open and connected, to run it again.
func (a *App) canRetry(t *transferJob) bool {
	s := t.sess
	return (t.state == transferFailed || t.state == transferCanceled) &&
		a.isOpen(s) && s.status == statusConnected && s.sftp != nil &&
		(!t.archive || s.client != nil) &&
		(t.sourceDir == "" || a.transfers.clipboardRefs[t.sourceDir] > 0)
}

// retry queues t again, the same files to the same place, over its
// session's connection as it is now (a new one after a reconnect). It
// moves to the end of the queue, the newest.
func (a *App) retry(t *transferJob) {
	q := &a.transfers
	i := slices.Index(q.jobs, t)
	if i < 0 || !a.canRetry(t) {
		return
	}
	q.jobs = slices.Delete(q.jobs, i, i+1)
	t.sftp, t.ssh = t.sess.sftp, t.sess.client
	t.state, t.err, t.local, t.cancel, t.current = transferWaiting, nil, "", nil, ""
	t.skipped = remotefs.SkippedLinks{}
	t.done, t.total, t.speed, t.sampleDone = 0, -1, 0, 0
	if t.copyID != 0 {
		t.copyID = q.nextClipboardCopy()
	}
	q.retainClipboardDir(t.sourceDir)
	q.jobs = append(q.jobs, t)
	a.pump()
	a.showTransfers()
}

// openDownload opens a finished download with the system's app for it,
// or shows it in its folder when there is none.
func (a *App) openDownload(t *transferJob) {
	if t.local == "" {
		return
	}
	if err := a.plat.OpenPath(t.local); err != nil {
		a.plat.ShowInFolder(t.local)
	}
}

// downloadsButton is the Downloads button of the file panel's toolbar,
// with the count of transfers under way on it, and its popover.
func (a *App) downloadsButton() {
	p := &a.transfers.popover
	b := widgets.IconButtonBadge("circle-arrow-down", locales.DownloadsButton(), a.live(a.transfers.active)).
		OnClick(a.on(func() { p.open = !p.open }))
	ui.Popover(b, a.bound(&p.open), func(ui.Element) { a.downloadsBody() })
}

// downloadsBody is the popover: the download folder on top, the
// transfers below it, newest first.
func (a *App) downloadsBody() {
	q := &a.transfers
	ui.Column().Style(style.Width(popoverWidth)).Children(func() {
		a.downloadFolderLine()
		ui.ScrollView().Style(style.MaxHeight(330)).Children(func() {
			ui.Show(a.live(func() bool { return len(q.jobs) == 0 }), func() {
				widgets.Muted(locales.TransfersEmpty()).Style(style.Padding(14, 12))
			})
			ui.For(a.live(func() []*transferJob {
				jobs := slices.Clone(q.jobs)
				slices.Reverse(jobs)
				return jobs
			}), func(t *transferJob) int64 { return t.id }, a.transferRow)
		})
		ui.Row().Style(style.Padding(6, 10), style.Gap(8), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Show(a.live(func() bool { return q.active() > 0 }), func() {
				widgets.Muted(a.live(func() string { return locales.TransfersUnderWay(q.active()) })).Style(style.FontSize(12))
			})
			ui.Spacer()
			smallButton(locales.ClearFinished()).Disabled(a.live(func() bool { return len(q.jobs) == q.active() })).OnClick(a.on(a.clearFinished))
		})
	})
}

// downloadFolderLine is the popover's top line: the download folder,
// shortened in the middle to fit, to change and to open.
func (a *App) downloadFolderLine() {
	dir := a.live(a.downloadDir)
	ui.Row().Style(style.Padding(8, 10), style.Gap(6), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Icon(icons.Get("folder")).Style(style.FontSize(14), style.TextColor(folderColor), style.NoShrink(true))
		widgets.MiddleText(dir, 12.5, 0).Tooltip(dir)
		smallButton(locales.ChangeFolder()).Disabled(a.choosingDownloadDir()).OnClick(a.on(func() { a.chooseDownloadDir(a.here()) }))
		smallButton(showFolderLabel(runtime.GOOS)).OnClick(a.showDownloadDir)
	})
}

// choosingDownloadDir tells whether the dialog for another download
// folder is open.
func (a *App) choosingDownloadDir() func() bool {
	return a.live(func() bool { return a.transfers.popover.choosing })
}

// smallButton is a button of the popover, smaller than the window's.
func smallButton(label string) ui.Element {
	return ui.Button(label).Style(style.FontSize(12), style.Padding(2, 8), style.NoShrink(true))
}

// transfersPage is the Transfers page of the options: where downloads go.
func (a *App) transfersPage() {
	ui.Column().Style(style.Gap(8)).Children(func() {
		ui.Text(locales.OptionsDownloads()).Style(style.FontWeight(style.Bold))
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.DownloadFolder()).Style(style.NoShrink(true))
			dir := a.live(a.downloadDir)
			widgets.MiddleText(dir, lightTheme.FontSize, 8).Style(style.Padding(4, 0, 4, 0), style.Radius(4), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(colors.sidebar)).Tooltip(dir)
			ui.Button(locales.ChangeFolder()).Disabled(a.choosingDownloadDir()).OnClick(a.on(func() { a.chooseDownloadDir(WindowOptions) }))
			ui.Button(locales.DownloadFolderDefault()).Disabled(a.live(func() bool { return a.settings.DownloadDir == "" })).OnClick(a.on(func() { a.setDownloadDir("") }))
		})
		widgets.Muted(locales.DownloadFolderNote()).Style(style.FontSize(12))
		a.settingCheck(locales.OptionAskDownloadDir(), &a.settings.AskDownloadDir)
	})
}
