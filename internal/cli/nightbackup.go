package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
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
// not be removed. While a kept set holds a lost store file, it is not done: no
// old set goes and nothing is purged.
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
	// No old set goes after an error: one can hold what the new one lacks.
	_, made := a.newSet(dir)
	if err := errors.Join(made, a.lostStores(dir, old)); err != nil {
		return false, err
	}
	// old does not hold the new set, so that one stays also when the clock was set back.
	for _, name := range old[:max(0, len(old)-(setsKept-1))] {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return true, err
		}
	}
	return true, nil
}

// backupSet makes one set outside the night run and returns its folder. No old
// set goes.
func (a *app) backupSet() (string, error) {
	dir := filepath.Join(a.home, "backups")
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.Chmod(dir, 0o700)); err != nil {
		return "", err
	}
	unlock, err := paths.Lock(dir) // nightSets removes a partial set under it
	if err != nil {
		return "", err
	}
	defer unlock()
	return a.newSet(dir)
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
// that was cut to 0 bytes, gives an error after the set is made. made is the set.
func (a *app) newSet(dir string) (made string, err error) {
	// Before the store files, so that one that a hook makes now is not missed below.
	all, err := os.ReadDir(filepath.Join(a.home, "stores"))
	if err != nil {
		return "", err
	}
	// Listed again: a hook can have made a store file during this run.
	files, err := store.Files(a.home, a.logEvent)
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(dir, partial+"*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp) // nothing is left there after the rename
	for _, path := range files {
		copied := filepath.Join(tmp, filepath.Base(path))
		if err := errors.Join(copyStore(path, copied), syncPath(copied)); err != nil {
			return "", err
		}
	}
	if err := syncPath(tmp); err != nil {
		return "", err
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
			return name, errors.Join(os.Rename(tmp, name), syncPath(dir), damaged)
		} else if err != nil {
			return "", err
		}
		name = filepath.Join(dir, ts+"-"+strconv.Itoa(n))
	}
}

// lostStores names each store file of the sets that is not in stores/, or was
// made again after its copy, with the newest set that holds it. sets are oldest
// first.
func (a *app) lostStores(dir string, sets []string) error {
	newest := map[string]string{} // lost file -> set
	var errs []error
	for _, set := range sets {
		files, err := os.ReadDir(filepath.Join(dir, set))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, file := range files {
			name := file.Name()
			if filepath.Ext(name) != ".db" {
				continue
			}
			copied := filepath.Join(dir, set, name)
			lost, err := lostStore(filepath.Join(a.home, "stores", name), copied)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s in backups/%s: %w", name, set, err))
			} else if lost {
				newest[name] = set
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(newest)) {
		errs = append(errs, fmt.Errorf("the store file %s is lost: put it back from backups/%s, or move each set that holds it out of backups/", name, newest[name]))
	}
	return errors.Join(errs...)
}

// lostStore is true when the store file is gone, or has a later made_at than
// its copy.
func lostStore(file, copied string) (bool, error) {
	if _, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	now, err := madeAt(file)
	if err != nil {
		return false, err
	}
	then, err := madeAt(copied)
	return now > then, err
}

// madeAt is the time at which a store file was made, "" for a file with no such
// row, which counts as older than each file with one (2.1).
func madeAt(path string) (string, error) {
	rows, err := query(path, "SELECT v FROM meta WHERE k = 'made_at'")
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rowText(rows[0])("v"), nil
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
