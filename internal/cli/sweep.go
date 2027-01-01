package cli

import (
	"slices"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// levelSweep logs each pair of active V5 duplicates in two store files, then the
// number of pairs (4.7). It changes no row.
func (a *app) levelSweep() error {
	common := store.Path(a.home, "common")
	var earlier []candidate // the active entries of the files before this one
	pairs := 0
	for _, path := range a.files {
		entries, err := a.candidatesOf(path)
		if err != nil {
			return err
		}
		entries = slices.DeleteFunc(entries, func(c candidate) bool { return c.status != "active" })
		for _, c := range entries {
			for _, e := range earlier {
				if e.kind != c.kind || !textrules.Duplicate(e.text, e.tokens, c.text, c.tokens) {
					continue
				}
				line := map[string]any{"ids": []string{e.id, c.id}}
				if keptCritical(e, c, common) || keptCritical(c, e, common) {
					line["kept_critical"] = true
				} else {
					pairs++
				}
				a.logEvent("level_duplicate", line)
			}
		}
		earlier = append(earlier, entries...)
	}
	a.logEvent("level_sweep", map[string]any{"pairs": pairs})
	return nil
}

// keptCritical reports the wanted pair of 10.3: p is a critical entry of a
// project, and c is an entry of the common file that is not critical.
func keptCritical(p, c candidate, common string) bool {
	return p.path != common && p.priority == "critical" && c.path == common && c.priority != "critical"
}
