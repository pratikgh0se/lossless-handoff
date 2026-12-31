package cli

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

// leftOutReason is the skip_reason of a ledger that the owner left out.
const leftOutReason = "left_out"

func (a *app) leftOutPath() string { return filepath.Join(a.home, "migrate", "leftout.json") }

// leftOut is the keys of the ledgers that the owner left out.
func (a *app) leftOut() (keys []string, err error) {
	data, err := os.ReadFile(a.leftOutPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	err = json.Unmarshal(data, &keys)
	return keys, err
}

// leaveOut is `pa migrate plan --leave-out <key>`: it keeps the key for each
// later plan (12.5). A ledger with an import cannot be left out.
func (a *app) leaveOut(from, key string) error {
	info, err := os.Stat(filepath.Join(from, key, "decisions.md"))
	if key != filepath.Base(key) || key == "." || key == ".." || err != nil || !info.Mode().IsRegular() {
		return usageError("usage: --leave-out: no ledger " + owner.Mask(key))
	}
	_, records, err := a.finishedRuns()
	if err != nil {
		return err
	}
	imported, err := importedLedgers(records)
	if err != nil {
		return err
	}
	key = owner.Mask(key) // as the plan lists it
	if prefix, ok := imported[key]; ok {
		return a.refuse("already_imported", map[string]any{"prefixes": []string{prefix}})
	}
	keys, err := a.leftOut()
	if err != nil || slices.Contains(keys, key) {
		return err
	}
	data, err := json.Marshal(append(keys, key))
	if err != nil {
		return err
	}
	return a.writeFile(a.leftOutPath(), data)
}

// currentPlan is the plan of from as `pa migrate plan` shows it: the ledgers and
// the active projects.
func (a *app) currentPlan(from string) (p plan, err error) {
	if p, err = a.ledgerPlan(from); err != nil {
		return p, err
	}
	roots, err := a.activeRoots(p.Ledgers)
	for _, root := range roots {
		p.Active = append(p.Active, owner.Mask(root))
	}
	return p, err
}

// ledgerPlan is the ledgers of from as they are now, each with its prefix.
func (a *app) ledgerPlan(from string) (p plan, err error) {
	entries, err := os.ReadDir(from) // sorted by name, so by key
	if err != nil {
		return p, err
	}
	p = plan{Version: 1, From: owner.Mask(from), Ledgers: []*ledger{}, Active: []string{}}
	if err := a.collectLedgers(&p, from, entries); err != nil {
		return p, err
	}
	slices.SortFunc(p.Ledgers, func(x, y *ledger) int { return cmp.Compare(x.Key, y.Key) })
	return p, a.prefixes(p.Ledgers)
}

// newInPlan returns the ledgers of the plan sha that have no import and are not
// left out. plan_stale looks only at root, prefix and included (12.5).
func (a *app) newInPlan(sha, from string, imported map[string]string) ([]*ledger, error) {
	data, err := os.ReadFile(filepath.Join(a.home, "migrate", "plan.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, a.refuse("no_plan", nil)
	} else if err != nil {
		return nil, err
	}
	var p plan
	if fmt.Sprintf("%x", sha256.Sum256(data)) != sha || json.Unmarshal(data, &p) != nil {
		return nil, a.refuse("plan_stale", nil) // the plan of this sha is gone
	}
	bad, err := a.badFrom(filepath.Dir(from)) // the tar root of the backup
	if err != nil {
		return nil, err
	}
	// The delta reads the default folder only.
	if bad || p.From != owner.Mask(from) {
		return nil, a.refuse("bad_from", nil)
	}
	now, err := a.ledgerPlan(from)
	if err != nil {
		return nil, err
	}
	out, stale := plannedNew(p, now, imported)
	if stale {
		return nil, a.refuse("plan_stale", nil)
	}
	return out, nil
}

// plannedNew returns the included ledgers of p with no import. stale is true
// when the root, the prefix or included of a ledger with no import is now other.
func plannedNew(p, now plan, imported map[string]string) (out []*ledger, stale bool) {
	current := map[string]*ledger{}
	for _, l := range now.Ledgers {
		current[l.Key] = l
	}
	for _, l := range p.Ledgers {
		c := current[l.Key]
		if _, done := imported[l.Key]; done || c == nil {
			continue
		}
		if rootOf(c) != rootOf(l) || c.Prefix != l.Prefix || c.Included != l.Included {
			return nil, true
		}
		if l.Included {
			out = append(out, l)
		}
	}
	return out, false
}

// rootOf is the masked header root of a planned ledger, or "".
func rootOf(l *ledger) string {
	if l.Root == nil {
		return ""
	}
	return *l.Root
}

// newLedgers is the keys of the ledgers of the default folder that have no
// import and are not left out (12.5).
func (a *app) newLedgers() ([]string, error) {
	dir, err := defaultFrom()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil // this machine has no 0.25 state
	}
	from, err := resolveFrom("")
	if err != nil {
		return nil, err
	}
	_, records, err := a.finishedRuns()
	if err != nil {
		return nil, err
	}
	imported, err := importedLedgers(records)
	if err != nil {
		return nil, err
	}
	now, err := a.ledgerPlan(from)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, l := range includedLedgers(now) {
		if _, done := imported[l.Key]; !done {
			keys = append(keys, l.Key)
		}
	}
	return keys, nil
}

// switchCondition is the 12.4 switch condition. reason and extra are those of a
// refusal for it. The review rules of 12.4 are not built, so it is never true.
func (a *app) switchCondition() (ready bool, reason string, extra map[string]any, err error) {
	keys, err := a.newLedgers()
	if err != nil || len(keys) == 0 {
		return false, "", nil, err
	}
	return false, "new_ledger", map[string]any{"keys": keys}, nil
}
