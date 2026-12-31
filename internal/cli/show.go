package cli

import (
	"flag"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

var (
	fullID  = regexp.MustCompile(`^([A-Z][A-Z0-9]*)-D[0-9]+$`)
	shortID = regexp.MustCompile(`^D?[0-9]+$`)
)

// show prints the object of ruling R7.
func (a *app) show(args []string) error {
	flags := flag.NewFlagSet("show", flag.ContinueOnError)
	project := flags.String("project", "", "")
	asJSON := flags.Bool("json", false, "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return usageError("usage: pa show <id> [--project P] [--json]")
	}
	id := rest[0]
	var prefix, key string
	var entry map[string]any
	if m := fullID.FindStringSubmatch(id); m != nil {
		prefix = m[1]
		if key, err = a.projectKey(prefix); err != nil {
			return err
		}
		if key != "" {
			if entry, err = a.entry(key, "id", id); err != nil {
				return err
			}
		}
		if entry == nil {
			return usageError("unknown_id: " + echo(id))
		}
	} else {
		if !shortID.MatchString(id) {
			return usageError("unknown_id: " + echo(id))
		}
		if prefix, key, err = a.context(*project); err != nil {
			return err
		}
		num, numErr := strconv.ParseInt(strings.TrimPrefix(id, "D"), 10, 64)
		if numErr != nil {
			return usageError("unknown_id: " + echo(id))
		}
		if entry, err = a.entry(key, "num", num); err != nil {
			return err
		}
		if entry == nil {
			return a.unknownShort(id, num, key)
		}
		id = fmt.Sprint(entry["id"])
	}
	entry["file"] = prefix
	if err := a.fillEntry(entry, store.Path(a.home, key), id); err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(entry)
	}
	if entry, err = a.movedEntry(entry, id); err != nil {
		return err
	}
	a.printEntry(entry)
	return nil
}

// fillEntry adds the sources, links, conflicts and successor of an entry, and
// cleans each stored string for print.
func (a *app) fillEntry(entry map[string]any, path, id string) (err error) {
	if entry["sources"], err = query(path, "SELECT quote, source_id, source_kind, verified FROM sources WHERE entry_id = ? ORDER BY id", id); err != nil {
		return err
	}
	// A link or conflict is stored in the file of its newer entry, which may
	// not be this entry's file.
	if entry["links"], err = a.queryAll("SELECT from_id, to_id, type FROM links WHERE from_id = ?1 OR to_id = ?1", id); err != nil {
		return err
	}
	if entry["conflicts"], err = a.queryAll("SELECT id, new_id, old_id, type, status FROM conflicts WHERE new_id = ?1 OR old_id = ?1", id); err != nil {
		return err
	}
	if entry["kind"] == "handoff" {
		notes, err := query(path, "SELECT title, done_so_far, next_step, verify, refs, state FROM handoff_notes WHERE entry_id = ?", id)
		if err != nil {
			return err
		}
		for _, n := range notes {
			maps.Copy(entry, n)
		}
	}
	entry["resolved_to"], err = a.resolve(id)
	deliverRow(entry)
	return err
}

// movedEntry gives the entry that show prints as text. For a moved entry it
// prints "<old id> -> <new id>" and gives the newest active successor. With none,
// the new id is the copy that moved_to names and the old entry stays (2.2).
func (a *app) movedEntry(entry map[string]any, id string) (map[string]any, error) {
	if entry["status"] != "archived" || entry["moved_to"] == nil {
		return entry, nil
	}
	if entry["resolved_to"] == nil {
		copyID, err := store.FollowMoved(id, a.queryAll)
		if err != nil {
			return nil, err
		}
		if copyID != id { // a loop names no other entry; resolve logged it
			fmt.Fprintf(a.stdout, "%s -> %s\n", id, copyID)
		}
		return entry, nil
	}
	next := fmt.Sprint(entry["resolved_to"])
	fmt.Fprintf(a.stdout, "%s -> %s\n", id, next)
	prefix, _, _ := strings.Cut(next, "-")
	key, err := a.projectKey(prefix)
	if err != nil {
		return nil, err
	}
	successor, err := a.entry(key, "id", next)
	if err != nil {
		return nil, err
	}
	successor["file"] = prefix
	return successor, a.fillEntry(successor, store.Path(a.home, key), next)
}

// printEntry prints one line for each field, in the order of the names.
func (a *app) printEntry(entry map[string]any) {
	for _, k := range slices.Sorted(maps.Keys(entry)) {
		value := entry[k]
		switch v := value.(type) {
		case nil:
			value = ""
		case []map[string]any:
			parts := make([]string, len(v))
			for i, row := range v {
				parts[i] = fmt.Sprint(row)
			}
			value = strings.Join(parts, " ")
		}
		fmt.Fprintf(a.stdout, "%s: %v\n", k, value)
	}
}

// entry reads one entry of a store file, or nil. A project without a file yet
// has no entry.
func (a *app) entry(key, column string, value any) (map[string]any, error) {
	path := store.Path(a.home, key)
	if !slices.Contains(a.files, path) {
		return nil, nil
	}
	rows, err := query(path, "SELECT * FROM entries WHERE "+column+" = ?", value)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

func query(path, q string, args ...any) ([]map[string]any, error) {
	db, err := store.OpenRead(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return store.Rows(db, q, args...)
}

// readQuery is query with the read wait of the run: the 40 ms of a per-message
// block (1.2), else the default wait of the commands.
func (a *app) readQuery(path, q string, args ...any) ([]map[string]any, error) {
	if a.readWait <= 0 {
		return query(path, q, args...)
	}
	db, err := store.OpenReadWait(path, a.readWait)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return store.Rows(db, q, args...)
}

// queryAll runs a query on every store file.
func (a *app) queryAll(q string, args ...any) ([]map[string]any, error) {
	all := []map[string]any{}
	for _, path := range a.files {
		rows, err := a.readQuery(path, q, args...)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		all = append(all, rows...)
	}
	return all, nil
}

// resolve returns the newest active successor of id through replaces links and
// moved_to (2.2), or nil.
func (a *app) resolve(id string) (any, error) {
	var active any
	seen := map[any]bool{id: true}
	for cur, hop := any(id), 0; hop < store.MaxHops; hop++ {
		next, err := a.queryAll(`SELECT e.id, e.status, e.created_at FROM links l JOIN entries e ON e.id = l.from_id
			WHERE l.type = 'replaces' AND l.to_id = ?1`, cur)
		if err != nil {
			return nil, err
		}
		// moved_to may name an entry of another file.
		moved, err := a.queryAll("SELECT moved_to FROM entries WHERE id = ?1 AND moved_to IS NOT NULL", cur)
		if err != nil {
			return nil, err
		}
		for _, m := range moved {
			rows, err := a.queryAll("SELECT id, status, created_at FROM entries WHERE id = ?1", m["moved_to"])
			if err != nil {
				return nil, err
			}
			next = append(next, rows...)
		}
		if len(next) == 0 {
			break
		}
		newest := slices.MaxFunc(next, func(x, y map[string]any) int {
			return strings.Compare(fmt.Sprint(x["created_at"]), fmt.Sprint(y["created_at"]))
		})
		cur = newest["id"]
		if seen[cur] {
			a.logEvent("error", map[string]any{"message": "successor loop", "id": id})
			break
		}
		seen[cur] = true
		if newest["status"] == "active" {
			active = cur
		}
	}
	return active, nil
}
