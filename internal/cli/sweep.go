package cli

import (
	"slices"

	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// levelSweep logs each pair of active V5 duplicates in two store files (4.7). It
// changes no row.
func (a *app) levelSweep() error {
	var earlier []candidate // the active entries of the files before this one
	for _, path := range a.files {
		entries, err := a.candidatesOf(path)
		if err != nil {
			return err
		}
		entries = slices.DeleteFunc(entries, func(c candidate) bool { return c.status != "active" })
		for _, c := range entries {
			for _, e := range earlier {
				if e.kind == c.kind && textrules.Duplicate(e.text, e.tokens, c.text, c.tokens) {
					a.logEvent("level_duplicate", map[string]any{"ids": []string{e.id, c.id}})
				}
			}
		}
		earlier = append(earlier, entries...)
	}
	return nil
}
