package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// The claimer of a cross-file write holds a flock on tmp/claims/<claim>.lock
// from before its claimed row until its finish or refusal. A free or missing
// lock file means that no live process has the claim.

func claimDir(home string) string { return filepath.Join(home, "tmp", "claims") }

func claimPath(home, claim string) string { return filepath.Join(claimDir(home), claim+".lock") }

// LockClaim makes the lock file of a new claim and locks it. release removes the
// file; close only unlocks it, so that recovery can act on the claim.
func LockClaim(home, claim string) (release, close func(), err error) {
	if err := os.MkdirAll(claimDir(home), 0o700); err != nil {
		return nil, nil, err
	}
	path := claimPath(home, claim)
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, nil, err
		}
		if err := errors.Join(f.Chmod(0o600), syscall.Flock(int(f.Fd()), syscall.LOCK_EX)); err != nil {
			f.Close()
			return nil, nil, err
		}
		// The nightly sweep can remove a file that is not locked yet.
		mine, err1 := f.Stat()
		named, err2 := os.Stat(path)
		if err1 == nil && err2 == nil && os.SameFile(mine, named) {
			return func() { os.Remove(path); f.Close() }, func() { f.Close() }, nil
		}
		f.Close()
		if err := errors.Join(err1, err2); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, err
		}
	}
}

// tryClaim takes the lock of a claim without waiting. free is false when another
// process holds it. f is nil when there is no lock file.
func tryClaim(home, claim string) (f *os.File, free bool, err error) {
	f, err = os.OpenFile(claimPath(home, claim), os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = nil
		}
		return nil, false, err
	}
	return f, true, nil
}

// SweepClaimLocks removes each free lock file whose claim has no claimed row.
func SweepClaimLocks(home string) error {
	entries, err := os.ReadDir(claimDir(home))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	db, err := OpenRead(Path(home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	sweep := func(claim string) error {
		f, free, err := tryClaim(home, claim)
		if err != nil || !free || f == nil {
			return err
		}
		defer f.Close()
		rows, err := column(db, "SELECT claim FROM consumed WHERE claim = ? AND state = 'claimed'", claim)
		if err != nil || len(rows) > 0 {
			return err
		}
		return os.Remove(claimPath(home, claim))
	}
	for _, e := range entries {
		if claim, ok := strings.CutSuffix(e.Name(), ".lock"); ok {
			if err := sweep(claim); err != nil {
				return err
			}
		}
	}
	return nil
}
