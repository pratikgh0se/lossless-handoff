package cli

// The review question of a changed 0.25 line of an entry that the owner acted on,
// and what its answer archives (12.5).

import (
	"database/sql"
	"maps"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// replacedBy lists the entries that the new entry id of the file of db waits to
// take the place of.
func replacedBy(db store.Querier, id string) (out []string, err error) {
	rows, err := store.Rows(db, "SELECT to_id FROM links WHERE from_id = ? AND source = ?", id, waitingLink)
	for _, r := range rows {
		out = append(out, r["to_id"].(string))
	}
	return out, err
}

// replacedNow lists the open entries that an answer that keeps the entry id
// would archive now, in the order of their ids. An entry can have moved since.
func (a *app) replacedNow(db store.Querier, id string) (out []mappedEntry, err error) {
	ids, err := replacedBy(db, id)
	if err != nil {
		return nil, err
	}
	for _, old := range ids {
		e, err := a.mappedOf(store.Project{}, old)
		if err != nil {
			return nil, err
		}
		if e.status == "active" || e.status == "proposed" {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(x, y mappedEntry) int { return strings.Compare(x.id, y.id) })
	return slices.CompactFunc(out, func(x, y mappedEntry) bool { return x.id == y.id }), nil
}

// pathOf is the store file of the entry id, or "" for an unknown prefix.
func (a *app) pathOf(id string) (string, error) {
	prefix, _, _ := strings.Cut(id, "-")
	key, err := a.projectKey(prefix)
	if err != nil || key == "" {
		return "", err
	}
	return store.Path(a.home, key), nil
}

// askNew asks the review question of the new entry of a changed line, when an
// entry waits for its answer.
func (a *app) askNew(tx *sql.Tx, id string) (logs []func(), err error) {
	waiting, err := replacedBy(tx, id)
	if err != nil || len(waiting) == 0 {
		return nil, err
	}
	q, made, err := a.addReview(tx, id, nil, false)
	if made {
		logs = append(logs, func() { a.logReview(q, id, nil) })
	}
	return logs, err
}

// askEnded asks about a line that is now SUPERSEDED or RESOLVED: a review
// question for each open entry that the owner acted on and that the line stands
// for, which is old or one that old waits to replace. left is true when the line
// must stay unseen: another question is pending on such an entry, or old has an
// act of the owner and no question could be asked.
func (a *app) askEnded(tx *sql.Tx, proj store.Project, old mappedEntry) (logs []func(), left bool, err error) {
	ids, err := replacedBy(tx, old.id)
	if err != nil {
		return nil, false, err
	}
	if old.acted {
		ids = append(ids, old.id)
	}
	asked, blocked := false, false
	for _, id := range ids {
		e, err := a.mappedOf(proj, id)
		if err != nil {
			return nil, false, err
		}
		path, err := a.pathOf(e.id)
		if err != nil {
			return nil, false, err
		}
		var q *question
		var made bool
		switch path {
		case "":
			continue
		case store.Path(a.home, proj.Key):
			if q, made, err = a.addReview(tx, e.id, nil, true); made {
				logs = append(logs, func() { a.logReview(q, e.id, nil) })
			}
		default: // another file: it commits alone, and a rerun finds it pending
			q, _, err = a.reviewIn(path, e.id, nil, true)
		}
		if err != nil {
			return nil, false, err
		}
		if q != nil {
			review := slices.Contains(q.Reasons, "review")
			asked, blocked = asked || review, blocked || !review
		}
	}
	return logs, blocked || old.acted && !asked, nil
}

// archiveReplaced adds to a review answer that keeps the new entry of a changed
// line the archive of each entry that it replaces. When the question does not
// name the entries of now, nothing is applied and a new one asks (R-pa-198).
func (a *app) archiveReplaced(q *asked, eff *effect) error {
	read := func() ([]mappedEntry, error) {
		db, err := store.OpenRead(q.path)
		if err != nil {
			return nil, err
		}
		defer db.Close()
		return a.replacedNow(db, q.entryID)
	}
	old, err := read()
	if err != nil {
		return err
	}
	if len(old) > 0 && q.text != popupText(reviewBody(q.entryID, q.kind, q.body, q.why, q.tag, old)) {
		next, err := a.newReview(q.entryID, q.kind, q.body, q.why, old)
		if err != nil {
			return err
		}
		next.Options, next.Reasons = q.options, q.reasons
		*eff = a.askInstead(q, next)
		return nil
	}
	// Another answer can have replaced or moved one since the read.
	eff.still = func() error {
		now, err := read()
		if err != nil {
			return err
		}
		if !slices.Equal(now, old) {
			return refusal("question_closed")
		}
		for _, e := range old {
			stopped, err := store.StoppedWrite(a.home, a.files, e.id)
			if err != nil {
				return err
			}
			if stopped {
				return refusal("question_closed")
			}
		}
		return nil
	}
	files := map[string][]string{}
	for _, e := range old {
		path, err := a.pathOf(e.id)
		if err != nil {
			return err
		}
		if path != "" {
			files[path] = append(files[path], e.id)
		}
	}
	// The answer keeps the new entry, so it is active when the others are archived.
	kept := entryRow{id: q.entryID, kind: q.kind, text: q.body, why: q.why, status: "active"}
	var logs []func()
	eff.done = func(write) {
		for _, log := range logs {
			log()
		}
	}
	if own, asked := files[q.path], eff.write; own != nil {
		eff.write = func(tx *sql.Tx, w write) error {
			if err := asked(tx, w); err != nil {
				return err
			}
			return a.archive(tx, w, own, kept, &logs)
		}
		delete(files, q.path)
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		eff.after = append(eff.after, target{path, func(tx *sql.Tx, w write) error {
			return a.archive(tx, w, files[path], kept, &logs)
		}})
	}
	return nil
}

// archive archives each open entry of ids by the answer and frees the held saves
// that waited on a conflict with it. next is the entry that the answer keeps.
// logs gets the events to write later.
func (a *app) archive(tx *sql.Tx, w write, ids []string, next entryRow, logs *[]func()) error {
	for _, id := range ids {
		rows, err := store.Rows(tx, "SELECT priority FROM entries WHERE id = ? AND status IN ('active', 'proposed')", id)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			continue
		}
		lines, err := writeEdge(tx, ownerEdge{id: id, status: "archived", priority: rows[0]["priority"].(string),
			chain: w.chain, source: w.in.SourceID, at: w.at})
		if err != nil {
			return err
		}
		*w.lines = append(*w.lines, lines...)
		at := w.at.Format(logx.TimeFormat)
		if err := mootAbout(tx, id, w.in.SourceID, at); err != nil {
			return err
		}
		prefix, _, _ := strings.Cut(id, "-")
		proj, err := a.projectOf(prefix)
		if err != nil {
			return err
		}
		released, err := a.releaseHeld(tx, proj, id, next, at)
		if err != nil {
			return err
		}
		*logs = append(*logs, released...)
	}
	return nil
}
