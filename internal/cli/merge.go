package cli

// A merge (10.3): the answer also archives the project duplicates that its
// question lists.

import (
	"database/sql"
	"maps"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// shownIDs are the ids that the "Also replaces" list of a question shows in
// full. In a cut list, the part after the last comma can be a part of an id.
func shownIDs(text string) []string {
	list := strings.TrimPrefix(alsoReplaces.FindString(text), `") Also replaces: `)
	return listIDs(list[:max(strings.LastIndex(list, " [q:"), 0)])
}

// listIDs are the ids of a list of a question, which can be cut.
func listIDs(list string) (ids []string) {
	parts := strings.Split(list, ",")
	if strings.HasSuffix(list, ellipsis) {
		parts = parts[:len(parts)-1]
	}
	for _, p := range parts {
		ids = append(ids, strings.TrimSpace(p))
	}
	return ids
}

// filesOf groups ids by the store file of their prefix. An id with no file is
// left out.
func (a *app) filesOf(ids []string) (map[string][]string, error) {
	files := map[string][]string{}
	for _, id := range ids {
		prefix, _, _ := strings.Cut(id, "-")
		key, err := a.projectKey(prefix)
		if err != nil {
			return nil, err
		}
		if path := store.Path(a.home, key); key != "" && slices.Contains(a.files, path) {
			files[path] = append(files[path], id)
		}
	}
	return files, nil
}

// merged is the listed duplicates that the entry newID replaces.
type merged struct {
	newID, priority string
	proposed        bool                // a proposed entry is replaced too
	files           map[string][]string // the listed ids by file
	live            map[string]string   // those that are replaced, with their file
}

// canReplace is true for an active entry that the new one can take the place of.
// A critical entry does not leave its level without the leave_critical question
// (3.2), so it stays active.
func (m *merged) canReplace(db store.Querier, id string) (bool, error) {
	rows, err := store.Rows(db, `SELECT 1 FROM entries WHERE id = ? AND (status = 'active' OR ? AND status = 'proposed')
		AND (status <> 'active' OR priority <> 'critical' OR ? = 'critical')`, id, m.proposed, m.priority)
	return len(rows) > 0, err
}

// mergeEffect makes the common entry of q active with priority and archives the
// listed project entries. The write of the common file holds one links row for
// each, which recovery reads after a stop (2.1).
func (a *app) mergeEffect(q *asked, option, priority string) (effect, error) {
	files, err := a.filesOf(shownIDs(q.text))
	if err != nil {
		return effect{}, err
	}
	e := effect{status: "active", priority: priority}
	entry := writeEntry(q, e, option, false)
	m := &merged{newID: q.entryID, priority: priority, files: files, live: map[string]string{}}
	e.write = func(tx *sql.Tx, w write) error {
		if err := entry(tx, w); err != nil {
			return err
		}
		return m.link(tx, w)
	}
	e.after = m.targets()
	e.done = func(w write) { a.logMerged(m, w) }
	return e, nil
}

// link writes the links row of each listed entry that the new one can replace
// and adds it to live.
func (m *merged) link(tx *sql.Tx, w write) error {
	for path, ids := range m.files {
		db, err := store.OpenRead(path)
		if err != nil {
			return err
		}
		defer db.Close()
		for _, id := range ids {
			ok, err := m.canReplace(db, id)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if _, err := tx.Exec("INSERT INTO links (from_id, to_id, type, created_at, source) VALUES (?, ?, 'replaces', ?, ?)",
				m.newID, id, w.at.Format(logx.TimeFormat), "move:"+w.claim); err != nil {
				return err
			}
			m.live[id] = path
		}
	}
	return nil
}

// targets archive, in each file, the listed entries of that file.
func (m *merged) targets() (out []target) {
	for _, path := range slices.Sorted(maps.Keys(m.files)) {
		ids := m.files[path]
		out = append(out, target{path, func(tx *sql.Tx, w write) error { return m.archive(tx, ids, w) }})
	}
	return out
}

// archive archives each live entry of ids with moved_to = newID. Its pending
// question becomes moot.
func (m *merged) archive(tx *sql.Tx, ids []string, w write) error {
	for _, id := range ids {
		if _, ok := m.live[id]; !ok {
			continue
		}
		ok, err := m.canReplace(tx, id)
		if err != nil {
			return err
		}
		if !ok { // another command was first
			continue
		}
		move := store.Move{Old: id, Claim: w.claim, Chain: w.chain, Source: w.in.SourceID, Now: w.at}
		if err := store.ArchiveOld(tx, move, m.newID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ?
			WHERE entry_id = ? AND status = 'pending'`, w.at.Format(logx.TimeFormat), w.in.SourceID, id); err != nil {
			return err
		}
	}
	return nil
}

// logMerged logs each replaced entry.
func (a *app) logMerged(m *merged, w write) {
	for _, id := range slices.Sorted(maps.Keys(m.live)) {
		a.logMoved(w, id, m.newID)
	}
}

// logMoved writes the two log lines of one moved entry.
func (a *app) logMoved(w write, old, id string) {
	to, _, _ := strings.Cut(id, "-")
	from, _, _ := strings.Cut(old, "-")
	a.logEvent("move", map[string]any{"chain": w.chain, "project": to, "old_id": old, "new_id": id})
	a.logEvent("status", map[string]any{"chain": w.chain, "project": from, "id": old, "field": "moved_to",
		"from": "", "to": id, "actor": "owner", "source": w.in.SourceID})
}
