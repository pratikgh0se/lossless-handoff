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
func shownIDs(text string) (ids []string) {
	list := strings.TrimPrefix(alsoReplaces.FindString(text), `") Also replaces: `)
	list = list[:max(strings.LastIndex(list, " [q:"), 0)]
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

// canReplace is true for an active entry that an entry with priority can take
// the place of. A critical entry does not leave its level without the
// leave_critical question (3.2), so it stays active.
func canReplace(db store.Querier, id, priority string) (bool, error) {
	rows, err := store.Rows(db, `SELECT 1 FROM entries WHERE id = ? AND status = 'active'
		AND (priority <> 'critical' OR ? = 'critical')`, id, priority)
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
	live := map[string]string{} // the listed ids that are active now, with their file
	e.write = func(tx *sql.Tx, w write) error {
		if err := entry(tx, w); err != nil {
			return err
		}
		return linkActive(tx, q.entryID, priority, files, live, w)
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		ids := files[path]
		e.after = append(e.after, target{path, func(tx *sql.Tx, w write) error {
			return archiveMerged(tx, q.entryID, priority, ids, live, w)
		}})
	}
	e.done = func(w write) {
		for _, ids := range files {
			for _, id := range ids {
				if _, ok := live[id]; ok {
					a.logMoved(w, id, q.entryID)
				}
			}
		}
	}
	return e, nil
}

// linkActive writes the links row of each listed entry that the new one can
// replace and adds it to live.
func linkActive(tx *sql.Tx, newID, priority string, files map[string][]string, live map[string]string, w write) error {
	for path, ids := range files {
		db, err := store.OpenRead(path)
		if err != nil {
			return err
		}
		defer db.Close()
		for _, id := range ids {
			active, err := canReplace(db, id, priority)
			if err != nil {
				return err
			}
			if !active {
				continue
			}
			if _, err := tx.Exec("INSERT INTO links (from_id, to_id, type, created_at, source) VALUES (?, ?, 'replaces', ?, ?)",
				newID, id, w.at.Format(logx.TimeFormat), "move:"+w.claim); err != nil {
				return err
			}
			live[id] = path
		}
	}
	return nil
}

// archiveMerged archives each live entry of ids with moved_to = newID. Its
// pending question becomes moot.
func archiveMerged(tx *sql.Tx, newID, priority string, ids []string, live map[string]string, w write) error {
	for _, id := range ids {
		if _, ok := live[id]; !ok {
			continue
		}
		active, err := canReplace(tx, id, priority)
		if err != nil {
			return err
		}
		if !active { // another command was first
			continue
		}
		move := store.Move{Old: id, Claim: w.claim, Chain: w.chain, Source: w.in.SourceID, Now: w.at}
		if err := store.ArchiveOld(tx, move, newID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ?
			WHERE entry_id = ? AND status = 'pending'`, w.at.Format(logx.TimeFormat), w.in.SourceID, id); err != nil {
			return err
		}
	}
	return nil
}

// logMoved writes the two log lines of one moved entry.
func (a *app) logMoved(w write, old, id string) {
	to, _, _ := strings.Cut(id, "-")
	from, _, _ := strings.Cut(old, "-")
	a.logEvent("move", map[string]any{"chain": w.chain, "project": to, "old_id": old, "new_id": id})
	a.logEvent("status", map[string]any{"chain": w.chain, "project": from, "id": old, "field": "moved_to",
		"from": "", "to": id, "actor": "owner", "source": w.in.SourceID})
}
