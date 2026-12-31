package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// setsKept is how many night backup sets stay (1.3).
const setsKept = 14

// setName is the name of a night set: <ts>, or <ts>-<n> for a later run in the
// same second. The other folders in backups/ are not night sets.
var setName = regexp.MustCompile(`^([0-9]{8}T[0-9]{6}Z)(?:-([0-9]+))?$`)

// partial starts the name of a set that is not complete yet.
const partial = "partial-"

// backupStores copies every store file into a new set backups/<ts>/ and then
// keeps setsKept sets. done reports a complete set, also when an old set could
// not be removed.
func (a *app) backupStores() (done bool, err error) {
	dir := filepath.Join(a.home, "backups")
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.Chmod(dir, 0o700)); err != nil {
		return false, err
	}
	unlock, err := paths.Lock(dir) // one night backup at a time
	if err != nil {
		return false, err
	}
	defer unlock()
	old, err := nightSets(dir)
	if err != nil {
		return false, err
	}
	if err := a.newSet(dir); err != nil {
		return false, err // no old set goes: one can hold what the new one lacks
	}
	// old does not hold the new set, so that one stays also when the clock was set back.
	for _, name := range old[:max(0, len(old)-(setsKept-1))] {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return true, err
		}
	}
	return true, nil
}

// nightSets returns the names of the sets in dir, oldest first. It removes each
// partial folder: under the lock it is the rest of a run that died, and it holds
// owner words that no purge or count would ever reach.
func nightSets(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var sets []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), partial) {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return nil, err
			}
		} else if setName.MatchString(e.Name()) {
			sets = append(sets, e.Name())
		}
	}
	slices.SortFunc(sets, func(x, y string) int {
		a, b := setName.FindStringSubmatch(x), setName.FindStringSubmatch(y)
		n, _ := strconv.Atoi(a[2])
		m, _ := strconv.Atoi(b[2])
		return cmp.Or(strings.Compare(a[1], b[1]), cmp.Compare(n, m))
	})
	return sets, nil
}

// newSet writes the set under a partial name and renames it when it holds a copy
// of each store file that can be read. A store file with no schema, such as one
// that was cut to 0 bytes, gives an error after the set is made.
func (a *app) newSet(dir string) error {
	// Before the store files, so that one that a hook makes now is not missed below.
	all, err := os.ReadDir(filepath.Join(a.home, "stores"))
	if err != nil {
		return err
	}
	// Listed again: a hook can have made a store file during this run.
	files, err := store.Files(a.home, a.logEvent)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, partial+"*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // nothing is left there after the rename
	for _, path := range files {
		copied := filepath.Join(tmp, filepath.Base(path))
		if err := errors.Join(copyStore(path, copied), syncPath(copied)); err != nil {
			return err
		}
	}
	if err := syncPath(tmp); err != nil {
		return err
	}
	var damaged error
	for _, e := range all {
		if filepath.Ext(e.Name()) == ".db" && !slices.Contains(files, filepath.Join(a.home, "stores", e.Name())) {
			damaged = errors.Join(damaged, fmt.Errorf("%s holds no schema", e.Name()))
		}
	}
	ts := a.now.Format("20060102T150405Z")
	name := filepath.Join(dir, ts)
	for n := 2; ; n++ {
		if _, err := os.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			return errors.Join(os.Rename(tmp, name), syncPath(dir), damaged)
		} else if err != nil {
			return err
		}
		name = filepath.Join(dir, ts+"-"+strconv.Itoa(n))
	}
}

// syncPath puts a file or a folder on the disk: the purges that follow a backup
// remove words that then stand only in its set.
func syncPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
