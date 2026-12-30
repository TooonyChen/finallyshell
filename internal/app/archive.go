package app

import (
	"errors"
	"slices"
	"strings"

	"finallyshell/internal/icons"
	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Archive transfers: a selection packed with tar and gzip, sent over one
// exec channel as a single transfer of the queue (remotefs/archive.go).
// Much faster than SFTP for folders of many small files.

// archivable tells whether the names chosen in the file table gain from
// an archive transfer: more than one, or a folder; not a single file.
func (f *fileState) archivable(names []string) bool {
	if len(names) > 1 {
		return true
	}
	e, ok := f.entry(names)
	return ok && e.IsDir() && !e.Link
}

// pickAndUploadArchive uploads folders the user chooses into the remote
// folder dir, as one archive transfer.
func (a *App) pickAndUploadArchive(s *Session, dir string) {
	if s.sftp == nil || dir == "" {
		return
	}
	title, parent := locales.ChooseArchiveUpload(), a.here()
	go func() {
		paths, err := a.plat.OpenFiles(parent, title, true)
		if err != nil || len(paths) == 0 {
			return
		}
		a.post(func() { a.uploadAs(s, paths, dir, true) })
	}()
}

// directionLabel is the direction of a transfer, in its row.
func (t *transferJob) directionLabel() string {
	switch {
	case t.archive && t.dir == upload:
		return locales.UploadArchiveDirection()
	case t.archive:
		return locales.DownloadArchiveDirection()
	case t.dir == download:
		return locales.DownloadDirection()
	}
	return locales.UploadDirection()
}

// currentLine is the file a running archive transfer packs or unpacks,
// shortened in the middle to fit, so the file's name shows.
func (a *App) currentLine(t *transferJob) {
	const size = 11.5
	label := a.live(func() string {
		if t.dir == upload {
			return locales.ArchivePacking(t.current)
		}
		return locales.ArchiveUnpacking(t.current)
	})
	ui.Row().Style(style.MinWidth(0)).Children(func() {
		box := ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip))
		width := box.Size()
		box.Children(func() {
			widgets.Muted(func() string {
				if w := width.Get().Width - 1; w > 0 {
					return widgets.MiddleEllipsis(label(), w, size)
				}
				return label()
			}).Style(style.FontSize(size), style.SingleLine(true))
		})
	})
}

// transferErrorText is why a transfer failed, in the app's words where
// it has them.
func transferErrorText(err error) string {
	var bad *remotefs.WindowsNameError
	var damaged *remotefs.DamagedArchiveError
	var unsupported *remotefs.UnsupportedFileError
	var unsafeName *remotefs.UnsafeClipboardNameError
	var nameConflict *remotefs.ClipboardNameConflictError
	var clipboard clipboardWriteError
	switch {
	case errors.As(err, &clipboard):
		return locales.FileCopyClipboardError(clipboard.err.Error())
	case errors.As(err, &unsupported):
		return locales.FileCopyUnsupported(unsupported.Path)
	case errors.As(err, &unsafeName):
		return locales.FileCopyUnsafeName(unsafeName.Name)
	case errors.As(err, &nameConflict):
		return locales.FileCopyNameConflict(nameConflict.Path)
	case errors.As(err, &damaged):
		return locales.ArchiveDamaged(damaged.Err.Error())
	case errors.As(err, &bad):
		return locales.ArchiveWindowsName(bad.Name)
	case errors.Is(err, remotefs.ErrTarCannotSkip):
		return locales.ArchiveCannotSkip()
	case errors.Is(err, remotefs.ErrNoShell):
		return locales.ArchiveNoShell()
	}
	return err.Error()
}

// maxTooltipNames is how many names the tooltip of skipped links lists.
const maxTooltipNames = 20

// skippedLinesOf warns, in a finished archive download's row, of the
// links it did not make, with their names in the tooltip. The rest of
// the download is there, so it is done, not failed.
func skippedLinesOf(s remotefs.SkippedLinks) {
	line := func(text func(n int) string, names []string) {
		if len(names) == 0 {
			return
		}
		tip := names
		if len(tip) > maxTooltipNames {
			tip = append(slices.Clip(tip[:maxTooltipNames]), "…")
		}
		ui.Row().Style(style.Gap(5), style.Align(style.Center)).Tooltip(strings.Join(tip, "\n")).Children(func() {
			ui.Icon(icons.Get("triangle-alert")).Style(style.FontSize(12), style.TextColor(style.Palette.Warning), style.NoShrink(true))
			ui.Text(func() string { return text(len(names)) }).Style(style.FontSize(11.5), style.TextColor(style.Palette.Warning), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
	}
	line(locales.ArchiveLinksOutside, s.Outside)
	line(locales.ArchiveLinksNotAllowed, s.NotAllowed)
}

// canRetryOverSFTP tells whether t is a failed archive transfer whose
// session can still send its files over SFTP.
func (a *App) canRetryOverSFTP(t *transferJob) bool {
	s := t.sess
	return t.archive && t.state == transferFailed &&
		a.isOpen(s) && s.status == statusConnected && s.sftp != nil
}

// retryOverSFTP replaces the failed archive transfer t with plain SFTP
// transfers of the same files to the same place, at the end of the
// queue, replacing or skipping the files there as the user chose for t.
func (a *App) retryOverSFTP(t *transferJob) {
	q := &a.transfers
	i := slices.Index(q.jobs, t)
	if i < 0 || !a.canRetryOverSFTP(t) {
		return
	}
	q.jobs = slices.Delete(q.jobs, i, i+1)
	for _, src := range t.srcs {
		a.enqueue(&transferJob{sess: t.sess, sftp: t.sess.sftp, dir: t.dir, src: src, dstDir: t.dstDir, conflict: t.conflict})
	}
}
