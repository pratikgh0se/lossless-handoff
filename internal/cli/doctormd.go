package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// checkMD is the `md_files` check (10.4, G.1). It runs no sync. A file that is
// not private warns only, so it does not stop the switch.
func (a *app) checkMD() check {
	fails, warns, err := a.mdFileFaults()
	if err != nil {
		return newCheck("md_files", "fail", "unreadable")
	}
	notes, unsafe, err := a.mdLeftOut()
	if err != nil {
		return newCheck("md_files", "fail", "unreadable")
	}
	status := "ok"
	switch {
	case len(fails) > 0:
		status = "fail"
	case len(warns) > 0:
		status = "warn"
	}
	return newCheck("md_files", status, strings.Join(slices.Concat(fails, warns, notes), "; "), "unsafe_at", unsafe)
}

// mdFileFaults names each known md file that fails the check or warns.
func (a *app) mdFileFaults() (fails, warns []string, err error) {
	rows, err := a.readQuery(store.Path(a.home, "common"), "SELECT path, state FROM md_files ORDER BY path")
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rows {
		path, state := rowText(r)("path"), rowText(r)("state")
		switch {
		case state == mdsync.MarkersBad:
			fails = append(fails, path+": damaged markers")
		case !private(path):
			warns = append(warns, path+": git does not ignore it or the git test failed, so md sync writes no rules there; "+
				"a commit made before can still hold the lines")
		case state != mdsync.OK:
			fails = append(fails, path+": state "+state)
		}
	}
	return fails, warns, nil
}

// mdLeftOut names the critical entries that no md file holds: those with an
// unsafe "@", which it counts, and those of a root where an AGENTS.md stopped
// the file.
func (a *app) mdLeftOut() (notes []string, unsafe int, err error) {
	targets, err := a.mdTargets()
	if err != nil {
		return nil, 0, err
	}
	for _, t := range targets {
		path := store.Path(a.home, t.key)
		if !slices.Contains(a.files, path) {
			continue
		}
		entries, err := criticalEntries(path)
		if err != nil {
			continue // the stores check reports a bad store file
		}
		n := 0
		for _, e := range entries {
			if mdsync.AtUnsafe(e) {
				n++
			}
		}
		if n > 0 {
			notes = append(notes, fmt.Sprintf("%s: %d critical entries have no md line because of an @", t.path, n))
		}
		if t.root != "" && len(entries) > 0 && shadowsAgents(t) {
			notes = append(notes, t.root+": AGENTS.md stopped the md file")
		}
		unsafe += n
	}
	return notes, unsafe, nil
}
