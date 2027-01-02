package mdsync

// The removal of the section (LLD 15.2, `pa uninstall --remove-md`). It has the
// file safety of md sync.

import (
	"bytes"
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var errMarkers = errors.New("damaged markers")

// HasSection reports a file whose section Remove can take out.
func (f File) HasSection() bool {
	data, _, err := read(f.Path)
	p, ok := split(data)
	return err == nil && ok && p.found
}

// Remove takes the two markers, the heading and the marked lines out of the
// file. The lines that the owner wrote in the section stay. found is false, with
// no error, for an absent file and for one with no marker. An error means that
// the file is as it was. The caller holds the lock of the file.
func (f File) Remove() (found bool, err error) {
	found, err = f.remove()
	if errors.Is(err, errChanged) {
		found, err = f.remove()
	}
	return found, err
}

func (f File) remove() (bool, error) {
	old, info, err := read(f.Path)
	if err != nil || info == nil {
		return false, err
	}
	p, ok := split(old)
	if !ok {
		return false, errMarkers
	}
	if !p.found {
		return false, nil
	}
	var own []byte
	for _, line := range p.lines {
		if line != heading && !marked.MatchString(line) {
			own = append(append(own, line...), '\n')
		}
	}
	before := p.before
	// With text after the section, a removed line end could join two lines.
	if len(own) == 0 && len(p.after) == 0 {
		before = f.unpadded(before)
	}
	return true, f.replace(old, info, slices.Concat(before, own, p.after))
}

// unpadded takes out what md sync put between the text and an appended section.
// Only a backup proves it: the newest one with no marker is the file that md sync
// appended to. Without that proof the bytes stay.
func (f File) unpadded(before []byte) []byte {
	names, err := backupsOf(f.Backups, "claude-md-"+f.Key+"-"+filepath.Base(f.Path)+"-")
	if err != nil {
		return before
	}
	slices.SortFunc(names, func(x, y backupName) int { return cmp.Or(strings.Compare(y.ts, x.ts), cmp.Compare(y.n, x.n)) })
	for _, n := range names {
		old, err := os.ReadFile(filepath.Join(f.Backups, n.name))
		if err != nil {
			break
		}
		if p, ok := split(old); !ok || p.found {
			continue
		}
		if b, ok := rebuild(old, nil); ok && bytes.Equal(b.before, before) {
			return old
		}
		break
	}
	return before
}
