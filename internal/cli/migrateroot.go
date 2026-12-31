package cli

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"

	"github.com/pratikgh0se/lossless-handoff/internal/project"
)

// floorGap is the count of numbers above the ledgers that stay free for new 0.25
// lines (2.2).
const floorGap = 1000

// ledgerRoot is the project root of a ledger with this header root: resolved by
// 10.1 if the folder exists, so a git worktree goes to its repo (12.5).
func ledgerRoot(header string) string {
	if info, err := os.Stat(header); !filepath.IsAbs(header) || err != nil || !info.IsDir() {
		return header
	}
	root, _ := project.Detect(header) // a ledger needs a project also in a parent folder
	return root
}

// ledgerImport is one included ledger of a run.
type ledgerImport struct {
	at             int // its place in the plan
	planned, fresh *ledger
	root           string // the project root; "" with no header
	own            bool   // the header root is that root
	floor          int    // of the project file
	renumber       bool   // not the first ledger of its root
}

// importOrder reads the included ledgers again and puts them in the order of the
// import (12.5): by root, and in a root first the ledger whose header root is
// that root, then the others by key. It sets the floor of each root (2.2).
func (a *app) importOrder(p plan, from string) ([]ledgerImport, error) {
	var all []ledgerImport
	highest := map[string]int{}
	for i, l := range includedLedgers(p) {
		fresh, _, err := readLedger(l.Key, filepath.Join(from, l.Key, "decisions.md"), a.now)
		if err != nil {
			return nil, err
		}
		header := fresh.root
		if real, err := filepath.EvalSymlinks(header); err == nil {
			header = real
		}
		in := ledgerImport{at: i, planned: l, fresh: fresh, root: ledgerRoot(fresh.root)}
		in.own = header == in.root
		for _, line := range fresh.accepted {
			highest[in.root] = max(highest[in.root], line.num)
		}
		all = append(all, in)
	}
	// The plan is in key order, and the sort keeps it.
	slices.SortStableFunc(all, func(x, y ledgerImport) int {
		return cmp.Or(cmp.Compare(x.root, y.root), cmp.Compare(btoi(y.own), btoi(x.own)))
	})
	for i := range all {
		all[i].floor = highest[all[i].root] + floorGap
		all[i].renumber = i > 0 && all[i-1].root == all[i].root
	}
	return all, nil
}
