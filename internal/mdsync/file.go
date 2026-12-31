package mdsync

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The states of md_files.
const (
	OK          = "ok"
	MarkersBad  = "markers_bad"
	WriteFailed = "write_failed"
)

const (
	maxSize     = 1_000_000
	keptBackups = 30
	tempPrefix  = ".pa-md-"
)

// File is one md file to sync.
type File struct {
	Path    string
	Entries []Entry // the active critical entries of its store, in num order
	Backups string  // the folder of the backups
	Key     string  // the project key in a backup name
	Now     time.Time
	Pause   time.Duration // a test seam, directly before the last check
}

// Result is what one sync did.
type Result struct {
	State    string // "" when there is nothing to manage
	SHA      string // of the file, with State OK
	Wrote    bool
	Lines    int
	Unmarked int // the lines of the section that the owner wrote
	Restored []string
	Before   string // the sha256 of the old file outside its section, with State OK
	After    string // the same of the new file
	Err      error  // why State is WriteFailed
}

// TooBig reports a file over the size limit. Such a file is not read.
func (f File) TooBig() bool {
	info, err := os.Stat(f.Path)
	return err == nil && info.Mode().IsRegular() && info.Size() > maxSize
}

// ReadText gives the bytes of an md file for a save or a start block (10.4). It
// takes only a regular file of at most maxSize bytes and waits for no pipe; an
// absent file gives none and no error.
func ReadText(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	switch {
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular():
		return nil, errors.New("not a regular file")
	case info.Size() > maxSize:
		return nil, errTooBig
	}
	return io.ReadAll(io.LimitReader(f, maxSize))
}

// Idle reports a file with nothing to manage: its store has no entry and the
// file has no marker line.
func (f File) Idle() bool {
	if len(f.Entries) > 0 || f.TooBig() {
		return false
	}
	if info, err := os.Stat(f.Path); err != nil || !info.Mode().IsRegular() {
		return true
	}
	data, err := os.ReadFile(f.Path)
	// markers is not ok only for a file that has a marker line.
	begins, ends, ok := markers(bytes.SplitAfter(data, []byte("\n")))
	return err == nil && ok && len(begins)+len(ends) == 0
}

var (
	errChanged = errors.New("the file changed during the sync")
	errTooBig  = errors.New("over 1 MB")
)

// Sync writes the section of the file. The caller holds the lock of the file.
func (f File) Sync() Result {
	r, err := f.try()
	if errors.Is(err, errChanged) {
		r, err = f.try()
	}
	if err != nil {
		return Result{State: WriteFailed, Err: err}
	}
	return r
}

// read gives the bytes and the mode of the file; info is nil when it is absent.
// It refuses a file that a rename must not replace.
func read(path string) (data []byte, info fs.FileInfo, err error) {
	info, err = os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	stat, _ := info.Sys().(*syscall.Stat_t)
	switch {
	case !info.Mode().IsRegular():
		return nil, nil, errors.New("not a regular file")
	case info.Mode().Perm()&0o200 == 0:
		return nil, nil, errors.New("no write bit for the owner")
	case stat != nil && stat.Nlink > 1:
		return nil, nil, errors.New("more than one hard link")
	case info.Size() > maxSize:
		return nil, nil, errTooBig
	}
	// A file system that ignores letter case finds the file under another name.
	names, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, nil, err
	}
	if !slices.ContainsFunc(names, func(e fs.DirEntry) bool { return e.Name() == filepath.Base(path) }) {
		return nil, nil, errors.New("another letter case")
	}
	data, err = os.ReadFile(path)
	return data, info, err
}

func (f File) try() (Result, error) {
	old, info, err := read(f.Path)
	if err != nil {
		return Result{}, err
	}
	b, ok := rebuild(old, f.Entries)
	if !ok {
		return Result{State: MarkersBad}, nil
	}
	if len(b.data) > maxSize {
		return Result{}, errTooBig
	}
	f.Sweep()                // after each refusal of the file, before its write
	made, _ := split(b.data) // rebuild has checked it
	r := Result{State: OK, SHA: fmt.Sprintf("%x", sha256.Sum256(b.data)), Lines: b.lines,
		Unmarked: len(made.lines) - 1 - b.lines, // 1 is the heading
		Restored: b.restored, Before: fmt.Sprintf("%x", sha256.Sum256(b.before)), After: fmt.Sprintf("%x", sha256.Sum256(b.after))}
	if info != nil && bytes.Equal(old, b.data) {
		return r, nil
	}
	r.Wrote = true
	return r, f.replace(old, info, b.data)
}

// Sweep removes each temp file that a killed run left in the folder of the file:
// a regular file of the temp name that is older than 1 hour. A failure waits for
// the next run.
func (f File) Sweep() {
	dir := filepath.Dir(f.Path)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), tempPrefix) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && f.Now.Sub(info.ModTime()) > time.Hour {
			os.Remove(path)
		}
	}
}

// replace renames a temp file with data over the file, after a backup of old.
// The temp file comes first: a folder that takes none gets no backup.
func (f File) replace(old []byte, info fs.FileInfo, data []byte) error {
	mode := fs.FileMode(0o644)
	if info != nil {
		mode = info.Mode().Perm()
	}
	temp, err := os.CreateTemp(filepath.Dir(f.Path), tempPrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // nothing to remove after the rename
	_, err = temp.Write(data)
	if err := errors.Join(err, temp.Chmod(mode), temp.Sync(), temp.Close()); err != nil {
		return err
	}
	if info != nil {
		if err := f.backup(old); err != nil {
			return err
		}
	}
	time.Sleep(f.Pause)
	now, nowInfo, err := read(f.Path)
	if err != nil {
		return err
	}
	if (info == nil) != (nowInfo == nil) || !bytes.Equal(old, now) {
		return errChanged
	}
	return os.Rename(temp.Name(), f.Path)
}

// backup stores data under a new name. Of the file it keeps that backup and the
// newest others, keptBackups in all, also when the clock was set back.
func (f File) backup(data []byte) error {
	if err := os.Mkdir(f.Backups, 0o700); err == nil {
		if err := os.Chmod(f.Backups, 0o700); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	head := "claude-md-" + f.Key + "-" + filepath.Base(f.Path) + "-"
	names, err := backupsOf(f.Backups, head)
	if err != nil {
		return err
	}
	ts := f.Now.Format("20060102T150405Z")
	next := 1
	for _, n := range names {
		if n.ts == ts {
			next = max(next, n.n+1)
		}
	}
	name := head + ts + ".md"
	if next > 1 {
		name = head + ts + "-" + strconv.Itoa(next) + ".md"
	}
	out, err := os.OpenFile(filepath.Join(f.Backups, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	if err := errors.Join(err, out.Chmod(0o600), out.Sync(), out.Close()); err != nil {
		os.Remove(out.Name())
		return err
	}
	// names holds the older backups only, so the new one is never removed.
	slices.SortFunc(names, func(x, y backupName) int { return cmp.Or(strings.Compare(x.ts, y.ts), cmp.Compare(x.n, y.n)) })
	for _, n := range names[:max(0, len(names)-(keptBackups-1))] {
		if err := os.Remove(filepath.Join(f.Backups, n.name)); err != nil {
			return err
		}
	}
	return nil
}

type backupName struct {
	name, ts string
	n        int // 1 with no suffix
}

var backupRest = regexp.MustCompile(`^([0-9]{8}T[0-9]{6}Z)(?:-([0-9]+))?\.md$`)

func backupsOf(dir, head string) (out []backupName, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), head)
		if m := backupRest.FindStringSubmatch(rest); ok && m != nil {
			n, err := strconv.Atoi(cmp.Or(m[2], "1"))
			if err != nil {
				return nil, err
			}
			out = append(out, backupName{e.Name(), m[1], n})
		}
	}
	return out, nil
}
