package cli

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// rereadLedger reads a ledger once more after the delta parsed it. A test
// changes it to stand in for a 0.25 write during the read.
var rereadLedger = os.ReadFile

// deltaLine names one line of one ledger; ID is set where it has an entry.
type deltaLine struct {
	Key   string `json:"key"`
	OldID string `json:"old_id"`
	ID    string `json:"id,omitempty"`
}

// deltaOutput is the output of `pa migrate run --delta`.
type deltaOutput struct {
	Status      string         `json:"status"`
	Ledgers     []ledgerResult `json:"ledgers"`
	NewRules    []string       `json:"new_rules"`
	NumberTaken []deltaLine    `json:"number_taken"`
	Changed     []deltaLine    `json:"changed"` // a known line with another hash: nothing is done
	Gone        []deltaLine    `json:"gone"`
}

// migrateDelta is `pa migrate run --delta` (12.5): the lines of each imported
// ledger that have no import become new entries. The latch migrate_done does not
// stop it. A ledger with no import is left alone.
func (a *app) migrateDelta(fromFlag string) error {
	runs, records, err := a.finishedRuns()
	if err != nil {
		return err
	}
	if runs == 0 {
		return a.refuse("wrong_stage", nil)
	}
	from, err := resolveFrom(fromFlag)
	if err != nil {
		return err
	}
	prefixes, err := importedLedgers(records)
	if err != nil {
		return err
	}
	out := deltaOutput{Status: "applied", Ledgers: []ledgerResult{}, NewRules: []string{},
		NumberTaken: []deltaLine{}, Changed: []deltaLine{}, Gone: []deltaLine{}}
	// A ledger whose file is gone is read as one with no line.
	var present plan
	var missing []ledgerImport
	for _, key := range slices.Sorted(maps.Keys(prefixes)) {
		l := &ledger{Key: key, Prefix: prefixes[key], Included: true}
		if _, err := os.Stat(filepath.Join(from, key, "decisions.md")); errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, ledgerImport{planned: l, fresh: &ledger{}})
		} else if err != nil {
			return err
		} else {
			present.Ledgers = append(present.Ledgers, l)
		}
	}
	// Every ledger is read before the first write.
	order, err := a.steadyOrder(present, from)
	if err != nil {
		return err
	}
	for _, in := range append(order, missing...) {
		res, err := a.deltaLedger(in, &out)
		if err != nil {
			return err
		}
		out.Ledgers = append(out.Ledgers, res)
	}
	a.logLedgers(out.Ledgers)
	return a.printJSON(out)
}

// importedLedgers maps the key of each imported ledger to the prefix of its
// project.
func importedLedgers(records []json.RawMessage) (map[string]string, error) {
	prefixes := map[string]string{}
	for _, raw := range records {
		var r ledgerResult
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		if r.Status == "imported" {
			prefixes[r.Key] = r.Prefix
		}
	}
	return prefixes, nil
}

// steadyOrder is importOrder over ledgers that did not change during the read.
// A change gives two more reads, then ledger_busy.
func (a *app) steadyOrder(p plan, from string) ([]ledgerImport, error) {
	for try := 0; ; try++ {
		order, err := a.importOrder(p, from)
		if err != nil {
			return nil, err
		}
		steady := true
		for _, in := range order {
			data, err := rereadLedger(filepath.Join(from, in.planned.Key, "decisions.md"))
			if err != nil {
				return nil, err
			}
			steady = steady && fmt.Sprintf("%x", sha256.Sum256(data)) == in.fresh.SHA
		}
		if steady {
			return order, nil
		}
		if try == 2 {
			return nil, a.refuse("ledger_busy", nil)
		}
	}
}

// deltaLedger writes the lines of one ledger that have no import, and adds what
// it finds to out. The counts of the result are those of the new lines, but for
// lines, parsed, unparsed and duplicates, which are those of the file.
func (a *app) deltaLedger(in ledgerImport, out *deltaOutput) (ledgerResult, error) {
	key, fresh := in.planned.Key, in.fresh
	res := ledgerResult{Key: key, Prefix: in.planned.Prefix, Status: "imported", SHA: fresh.SHA, Lines: fresh.lines}
	proj, err := a.projectOf(in.planned.Prefix)
	if err != nil {
		return res, err
	}
	db, err := a.openImport(proj)
	if err != nil {
		return res, err
	}
	defer db.Close()

	added, err := compareLines(db, key, fresh, out)
	if err != nil {
		return res, err
	}
	only := *fresh
	only.accepted, only.parsed = added, fresh.parsed-(len(fresh.accepted)-len(added))
	rows := a.rowsOf(proj, key, &only, &res)
	res.Parsed, res.Imported = fresh.parsed, len(rows)
	if len(rows) == 0 {
		return res, nil
	}
	// Before the first entry, as in the first import.
	if err := store.RaiseFloor(db, in.floor); err != nil {
		return res, err
	}
	if err := numberRawLines(db, key, rows); err != nil {
		return res, err
	}
	if err := writeBatches(db, key, rows, false); err != nil {
		return res, err
	}
	if res.NoLink, err = writeLinks(db, key, rows); err != nil {
		return res, err
	}
	for _, r := range rows {
		if r.kind == "rule" {
			out.NewRules = append(out.NewRules, r.id)
		}
		if r.id != fmt.Sprintf("%s-D%d", proj.Prefix, r.num) {
			out.NumberTaken = append(out.NumberTaken, deltaLine{key, fmt.Sprintf("D%d", r.num), r.id})
		}
	}
	return res, nil
}

// compareLines returns the lines of fresh with no import. It lists in out the
// lines with another hash than the seen one, and the imported lines that are gone.
func compareLines(db *sql.DB, key string, fresh *ledger, out *deltaOutput) (added []fileLine, err error) {
	rows, err := db.Query(`SELECT m.old_id, m.new_id, COALESCE(s.line_sha, '') FROM import_map m
		LEFT JOIN import_seen s ON s.ledger_key = m.ledger_key AND s.old_id = m.old_id
		WHERE m.ledger_key = ? ORDER BY CAST(substr(m.old_id, 2) AS INTEGER)`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var known []deltaLine
	seen := map[string]string{}
	for rows.Next() {
		l, sha := deltaLine{Key: key}, ""
		if err := rows.Scan(&l.OldID, &l.ID, &sha); err != nil {
			return nil, err
		}
		known = append(known, l)
		seen[l.OldID] = sha
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	inFile := map[string]bool{}
	for _, line := range fresh.accepted {
		old := fmt.Sprintf("D%d", line.num)
		inFile[old] = true
		sha, ok := seen[old]
		if !ok {
			added = append(added, line)
		} else if sha != lineSHA(owner.Mask(line.raw)) {
			i := slices.IndexFunc(known, func(l deltaLine) bool { return l.OldID == old })
			out.Changed = append(out.Changed, known[i])
		}
	}
	for _, l := range known {
		if !inFile[l.OldID] {
			out.Gone = append(out.Gone, l)
		}
	}
	return added, nil
}

// numberRawLines gives each cut row the next free line_no of its ledger in
// import_lines: after the first import it is a running number (12.5).
func numberRawLines(db *sql.DB, key string, rows []entryRow) error {
	var last int
	if err := db.QueryRow("SELECT COALESCE(MAX(line_no), 0) FROM import_lines WHERE ledger = ?", key).Scan(&last); err != nil {
		return err
	}
	for i := range rows {
		if rows[i].cut {
			last++
			rows[i].line = last
		}
	}
	return nil
}

// projectOf is the registered project with this prefix.
func (a *app) projectOf(prefix string) (store.Project, error) {
	rows, err := query(store.Path(a.home, "common"),
		"SELECT id, root, name, project_key FROM projects WHERE prefix = ?", prefix)
	if err != nil {
		return store.Project{}, err
	}
	if len(rows) != 1 {
		return store.Project{}, fmt.Errorf("no project for the imported prefix %s", prefix)
	}
	r := rows[0]
	return store.Project{ID: r["id"].(int64), Prefix: prefix, Root: fmt.Sprint(r["root"]),
		Name: fmt.Sprint(r["name"]), Key: fmt.Sprint(r["project_key"])}, nil
}
