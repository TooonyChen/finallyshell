package remotefs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync"

	"github.com/pkg/sftp"
)

// ErrBadName is a name that cannot be a file's: empty, "." or "..", or
// one with a slash or a NUL in it.
var ErrBadName = errors.New("bad file name")

// ExistsError is a name already taken in its folder.
type ExistsError struct {
	Name string
	// Folders is set by Move when the item and what has its name are
	// both folders, which it can merge.
	Folders bool
}

func (e *ExistsError) Error() string { return fmt.Sprintf("%q already exists", e.Name) }

// ValidName reports whether name can be a file's name in a folder.
func ValidName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

// free returns an error unless name is a valid name not taken in dir.
func free(c *sftp.Client, dir, name string) error {
	if !ValidName(name) {
		return ErrBadName
	}
	_, err := c.Lstat(path.Join(dir, name))
	switch {
	case err == nil:
		return &ExistsError{Name: name}
	case errors.Is(err, fs.ErrNotExist):
		return nil
	}
	return err
}

// Rename gives the file, link or folder at p the name name in its folder,
// and returns its new path. It does not replace what has that name: the
// SFTP rename of OpenSSH refuses to, but other servers may not, so it
// looks first.
func Rename(c *sftp.Client, p, name string) (string, error) {
	dir := path.Dir(p)
	np := path.Join(dir, name)
	if name == path.Base(p) {
		return np, nil
	}
	if err := free(c, dir, name); err != nil {
		return "", err
	}
	return np, c.Rename(p, np)
}

// ErrSymlinkPermissions reports that SFTP cannot edit a link's own
// permissions with Chmod.
var ErrSymlinkPermissions = errors.New("cannot change a symbolic link's permissions")

// FilePermissions reads the permissions of the entry itself.
func FilePermissions(c *sftp.Client, p string) (fs.FileMode, error) {
	fi, err := c.Lstat(p)
	if err != nil {
		return 0, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return 0, ErrSymlinkPermissions
	}
	return fi.Mode() & (fs.ModePerm | specialBits), nil
}

// Chmod changes the read, write and execute bits and keeps the current
// set-ID and sticky bits.
func Chmod(c *sftp.Client, p string, mode fs.FileMode) error {
	current, err := FilePermissions(c, p)
	if err != nil {
		return err
	}
	return c.Chmod(p, current&specialBits|mode.Perm())
}

// Mkdir creates the folder name in dir, and returns its path.
func Mkdir(c *sftp.Client, dir, name string) (string, error) {
	if err := free(c, dir, name); err != nil {
		return "", err
	}
	p := path.Join(dir, name)
	return p, c.Mkdir(p)
}

// CreateFile creates the empty file name in dir, and returns its path.
// It never truncates a file that is there.
func CreateFile(c *sftp.Client, dir, name string) (string, error) {
	if err := free(c, dir, name); err != nil {
		return "", err
	}
	p := path.Join(dir, name)
	f, err := c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return "", err
	}
	return p, f.Close()
}

// removeWorkers is how many files of a folder RemoveAll removes at once:
// each is a round trip, which SFTP answers in parallel.
const removeWorkers = 16

// RemoveAll deletes the file or link at p, or the folder with all it
// holds. It never follows links: a link to a folder goes, the folder it
// points to stays. It stops at the first error, or when ctx ends, and
// removes nothing once ctx has ended.
func RemoveAll(ctx context.Context, c *sftp.Client, p string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fi, err := c.Lstat(p)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return c.Remove(p)
	}
	return removeDir(ctx, c, p)
}

func removeDir(ctx context.Context, c *sftp.Client, dir string) error {
	// READDIR's attributes are the entries' own, as lstat's, so a link to
	// a folder is not a folder here.
	infos, err := c.ReadDir(dir)
	if err != nil {
		return err
	}
	var files []string
	for _, fi := range infos {
		p := path.Join(dir, fi.Name())
		if !fi.IsDir() {
			files = append(files, p)
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := removeDir(ctx, c, p); err != nil {
			return err
		}
	}
	if err := removeFiles(ctx, c, files); err != nil {
		return err
	}
	return c.RemoveDirectory(dir)
}

// removeFiles removes the files at paths, several at once.
func removeFiles(ctx context.Context, c *sftp.Client, paths []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu    sync.Mutex
		first error
		wg    sync.WaitGroup
	)
	jobs := make(chan string)
	for range min(removeWorkers, len(paths)) {
		wg.Go(func() {
			for p := range jobs {
				if err := c.Remove(p); err != nil {
					mu.Lock()
					if first == nil {
						first = err
					}
					mu.Unlock()
					cancel()
				}
			}
		})
	}
send:
	for _, p := range paths {
		select {
		case jobs <- p:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	if first != nil {
		return first
	}
	return ctx.Err()
}

// ErrMoveIntoItself is a folder moved into itself or a folder inside it.
var ErrMoveIntoItself = errors.New("cannot move a folder into itself")

// FolderExistsError is an item a move left where it was because what
// has its name where it goes is not the same kind: a folder and a file,
// or a link, never replace each other, and are never merged. Name is the
// item's, or, inside a folder merged, its path from that folder.
type FolderExistsError struct{ Name string }

func (e *FolderExistsError) Error() string {
	return fmt.Sprintf("%q already exists, and a folder and a file never replace each other", e.Name)
}

// Conflict is what a move or a transfer does where an item's name is
// taken already.
type Conflict int

const (
	// ConflictAsk leaves the item where it is and reports the name taken,
	// as an ExistsError, for the user to be asked. Transfers are asked
	// about before they start, and replace, as ConflictReplace.
	ConflictAsk Conflict = iota
	// ConflictReplace merges a folder into the folder of the same name,
	// and replaces a file with a file, also inside the folders merged.
	ConflictReplace
	// ConflictSkip merges folders as ConflictReplace does, and leaves the
	// files whose names are taken where they are, on both sides.
	ConflictSkip
)

// Taken is an item whose name is taken where it goes.
type Taken struct {
	Name string
	// Folder is set when the item is a folder.
	Folder bool
	// FolderThere is set when what has its name there is a folder.
	FolderThere bool
}

// Merges reports whether the item and what has its name are both
// folders, which are merged.
func (t Taken) Merges() bool { return t.Folder && t.FolderThere }

// MoveResult is what Move did with an item.
type MoveResult struct {
	// Err is why the item did not move, or, for a folder merged, the
	// first thing in it that did not, with its path.
	Err error
	// Merged is a folder that went into the folder of the same name.
	Merged bool
	// Kept is an item still where it was without an error: a file
	// skipped, or a folder merged that still holds the files skipped.
	Kept bool
}

// Gone reports whether the item is no longer where it was.
func (r MoveResult) Gone() bool { return r.Err == nil && !r.Kept }

// Moved reports whether the item moved, wholly or, for a folder merged,
// in part.
func (r MoveResult) Moved() bool { return r.Err == nil && (r.Merged || !r.Kept) }

// inside reports whether p is dir or inside it.
func inside(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// maxLinkHops is how many links resolve follows before it gives up, as
// Linux's path lookup does.
const maxLinkHops = 40

// resolve returns the path p names with the links in it followed, as the
// server's realpath would; not every server's resolves links. It gives
// the cleaned p when a part of it cannot be read.
func resolve(c *sftp.Client, p string) string {
	p = path.Clean(p)
	done, rest, hops := "/", strings.Split(p, "/"), 0
	for len(rest) > 0 {
		name := rest[0]
		rest = rest[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			done = path.Dir(done)
			continue
		}
		next := path.Join(done, name)
		fi, err := c.Lstat(next)
		if err != nil {
			return p
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			done = next
			continue
		}
		target, err := c.ReadLink(next)
		if hops++; err != nil || hops > maxLinkHops {
			return p
		}
		if !path.IsAbs(target) {
			target = path.Join(done, target)
		}
		done, rest = "/", append(strings.Split(path.Clean(target), "/"), rest...)
	}
	return done
}

// Move moves the files, links and folders names of the folder from into
// the folder to, keeping their names, and returns what it did with each;
// into the folder they are in already, it does nothing. A link moves as
// a link, and to may be a link to a folder, which they go into. A folder
// never goes into itself or a folder inside it. As Rename, it looks
// before it moves. Where a name is taken by the same kind of item, mode
// says what happens: ConflictAsk reports an ExistsError; ConflictReplace
// and ConflictSkip merge a folder into the folder there (see merge), and
// a file, or a link, replaces the one there (with OpenSSH's
// posix-rename, as SFTP's own rename refuses to) or stays. A folder and
// a file or a link of the same name are a FolderExistsError whatever the
// mode. A link to a folder is not a folder: nothing merges into or from
// it.
func Move(c *sftp.Client, from string, names []string, to string, mode Conflict) []MoveResult {
	res := make([]MoveResult, len(names))
	from, to = path.Clean(from), path.Clean(to)
	// Where the two are on the server, through links: to may be a link
	// into a folder moved, or to from itself.
	realFrom, realTo := from, to
	if from != to {
		realFrom, realTo = resolve(c, from), resolve(c, to)
	}
	if from == to || realFrom == realTo {
		return res
	}
	for i, name := range names {
		res[i] = move(c, from, name, to, realFrom, realTo, mode)
	}
	return res
}

func move(c *sftp.Client, from, name, to, realFrom, realTo string, mode Conflict) MoveResult {
	if !ValidName(name) {
		return MoveResult{Err: ErrBadName}
	}
	p, np := path.Join(from, name), path.Join(to, name)
	fi, err := c.Lstat(p)
	if err != nil {
		return MoveResult{Err: err}
	}
	// Before any merge too: the folder of the same name may be inside
	// this one through links.
	if fi.IsDir() && (inside(to, p) || inside(realTo, path.Join(realFrom, name))) {
		return MoveResult{Err: ErrMoveIntoItself}
	}
	there, err := c.Lstat(np)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return MoveResult{Err: c.Rename(p, np)}
	case err != nil:
		return MoveResult{Err: err}
	case fi.IsDir() != there.IsDir():
		return MoveResult{Err: &FolderExistsError{name}}
	case mode == ConflictAsk:
		return MoveResult{Err: &ExistsError{Name: name, Folders: fi.IsDir()}}
	case fi.IsDir():
		kept, err := merge(c, p, np, name, mode)
		return MoveResult{Err: err, Merged: true, Kept: kept && err == nil}
	case mode == ConflictSkip:
		return MoveResult{Kept: true}
	}
	return MoveResult{Err: c.PosixRename(p, np)}
}

// merge moves what the folder src holds into the folder dst, as move
// does with a name taken: an entry whose name is free there goes with
// one rename, whatever it holds; a folder onto a folder merges in turn;
// a file or link onto a file or link replaces it, or stays for
// ConflictSkip. It goes on past an error, and returns the first. src is
// then removed when it is empty, and never anything in it. rel is src's
// path from the folder moved, which errors name. kept reports files
// skipped, left in src.
func merge(c *sftp.Client, src, dst, rel string, mode Conflict) (kept bool, first error) {
	infos, err := c.ReadDir(src)
	if err != nil {
		return false, fmt.Errorf("%s: %w", src, err)
	}
	for _, fi := range infos {
		name := fi.Name()
		if !ValidName(name) {
			continue // "." and "..", or what a server should not send
		}
		k, err := mergeEntry(c, fi, path.Join(src, name), path.Join(dst, name), path.Join(rel, name), mode)
		kept = kept || k
		if err != nil && first == nil {
			first = err
		}
	}
	if kept || first != nil {
		return kept, first
	}
	if err := c.RemoveDirectory(src); err != nil {
		return false, fmt.Errorf("%s: %w", src, err)
	}
	return false, nil
}

// mergeEntry moves the entry p of a folder merged to np. fi is p's as
// READDIR gives it: its own, as lstat's.
func mergeEntry(c *sftp.Client, fi fs.FileInfo, p, np, rel string, mode Conflict) (kept bool, err error) {
	there, err := c.Lstat(np)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := c.Rename(p, np); err != nil {
			return false, fmt.Errorf("%s: %w", p, err)
		}
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%s: %w", np, err)
	case fi.IsDir() != there.IsDir():
		return false, &FolderExistsError{rel}
	case fi.IsDir():
		return merge(c, p, np, rel, mode)
	case mode == ConflictSkip:
		return true, nil
	}
	if err := c.PosixRename(p, np); err != nil {
		return false, fmt.Errorf("%s: %w", p, err)
	}
	return false, nil
}
