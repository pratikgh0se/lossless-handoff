package cli

// The guard_line job: one dead-end entry for each (project, guard) with the text
// of 8.2 (contract W10, A15).

import (
	"cmp"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const (
	guardLineMax = 300 // bytes of the text of an entry
	guardLineWhy = "Code-recorded guard blocks."
)

// reasonBlocks are the blocks of one guard with one reason.
type reasonBlocks struct {
	reason, shape, alt, newest string
	count                      int
}

// guardLine rebuilds the line of each guard of the project of j. The common
// transaction holds its lock over the write of the project file, so the row of j
// cannot change between the fence and that write. It writes nothing itself.
func (a *app) guardLine(db *sql.DB, j *job) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return err
	}
	var p store.Project
	err = tx.QueryRow("SELECT p.id, p.prefix, p.project_key FROM jobs j JOIN projects p ON p.id = j.project_id WHERE j.id = ?",
		j.id).Scan(&p.ID, &p.Prefix, &p.Key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	texts, err := guardTexts(tx, p.ID)
	if err != nil || len(texts) == 0 {
		return err // no block: no project file is made
	}

	file, err := store.OpenProject(a.home, p)
	if err != nil {
		return err
	}
	defer file.Close()
	ftx, err := file.Begin()
	if err != nil {
		return err
	}
	defer ftx.Rollback()
	skips, err := a.putGuardLines(ftx, p, texts)
	if err != nil {
		return err
	}
	if err := ftx.Commit(); err != nil {
		return err
	}
	for _, skip := range skips {
		a.logEvent("guard_line_skip", skip)
	}
	return nil
}

// putGuardLines writes the line of each guard of texts. It gives the
// guard_line_skip fields of each guard whose entry is archived.
func (a *app) putGuardLines(ftx *sql.Tx, p store.Project, texts map[string]string) (skips []map[string]any, err error) {
	entries, err := guardEntries(ftx)
	if err != nil {
		return nil, err
	}
	for _, guard := range slices.Sorted(maps.Keys(texts)) {
		var entry *guardEntry
		if e, ok := entries[guard]; ok {
			entry = &e
			if e.status == "archived" {
				skips = append(skips, map[string]any{"project": p.Prefix, "guard": guard, "entry_id": e.id})
			}
		}
		if err := a.putGuardLine(ftx, p.ID, entry, texts[guard]); err != nil {
			return nil, err
		}
	}
	return skips, nil
}

// guardTexts gives the text of the line of each guard that has a block.
func guardTexts(tx *sql.Tx, project int64) (map[string]string, error) {
	rows, err := store.Rows(tx, `SELECT guard, reason, shape, COALESCE(alternative, '') AS alternative, ts
		FROM guard_blocks WHERE project_id = ? ORDER BY ts, tool_use_id`, project)
	if err != nil {
		return nil, err
	}
	guards := map[string][]*reasonBlocks{}
	seen := map[[2]string]*reasonBlocks{}
	for _, row := range rows { // the oldest first
		field := func(name string) string { s, _ := row[name].(string); return s }
		guard := guardWord(field("guard"))
		key := [2]string{guard, field("reason")}
		g := seen[key]
		if g == nil {
			g = &reasonBlocks{reason: field("reason"), shape: field("shape")}
			seen[key], guards[guard] = g, append(guards[guard], g)
		}
		g.count++
		g.newest = field("ts")
		// The example is the oldest block with an alternative, else the oldest block.
		if g.alt == "" && field("alternative") != "" {
			g.shape, g.alt = field("shape"), field("alternative")
		}
	}
	texts := map[string]string{}
	for guard, groups := range guards {
		texts[guard] = guardText(guard, groups)
	}
	return texts, nil
}

// guardText is the text of 8.2: the top 3 reasons, their parts cut evenly.
func guardText(guard string, groups []*reasonBlocks) string {
	slices.SortStableFunc(groups, func(x, y *reasonBlocks) int {
		return cmp.Or(y.count-x.count, strings.Compare(y.newest, x.newest))
	})
	var parts []string
	for _, g := range groups[:min(len(groups), 3)] {
		part := owner.Clean(g.reason) + " (e.g. " + owner.Clean(g.shape)
		if alt := owner.Clean(g.alt); alt != "" {
			part += "; worked instead: " + alt
		}
		parts = append(parts, part+")")
	}
	head := guardHead(guard)
	room := guardLineMax - len(head) - len("; ")*(len(parts)-1)
	// limit is the largest length of a part with which all parts fit.
	limit := room
	for ; limit > 0; limit-- {
		sum := 0
		for _, part := range parts {
			sum += min(len(part), limit)
		}
		if sum <= room {
			break
		}
	}
	for i, part := range parts {
		if len(part) > limit { // a character that the cut splits goes as a whole
			parts[i] = strings.ToValidUTF8(part[:limit], "")
		}
	}
	return head + strings.Join(parts, "; ")
}

// guardHead starts the text of an entry. A guard is one word with no space
// (guardWord), so the text of each entry names one guard.
func guardHead(guard string) string { return "Guard " + guard + " blocks here: " }

// guardWord is a stored guard as the text shows it. The cleaning can make a space
// of a control character; a space could make a guard pass for another one.
func guardWord(stored string) string { return strings.ReplaceAll(owner.Clean(stored), " ", "_") }

// guardEntry is the entry of a guard, in any status.
type guardEntry struct {
	id, text, kind, why, priority, status string
	hold, rev                             int
}

// guardEntries gives the entries of origin guard of a project file by guard.
func guardEntries(tx *sql.Tx) (map[string]guardEntry, error) {
	rows, err := tx.Query(`SELECT id, text, kind, why, priority, status, hold, rev FROM entries
		WHERE origin = 'guard' ORDER BY num DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]guardEntry{}
	for rows.Next() {
		var e guardEntry
		if err := rows.Scan(&e.id, &e.text, &e.kind, &e.why, &e.priority, &e.status, &e.hold, &e.rev); err != nil {
			return nil, err
		}
		guard, _, ok := strings.Cut(strings.TrimPrefix(e.text, "Guard "), " blocks here: ")
		if ok && strings.HasPrefix(e.text, guardHead(guard)) {
			out[guard] = e
		}
	}
	return out, rows.Err()
}

// putGuardLine writes the line of one guard into its project file. e is its
// entry, nil for none. An entry changes only when its text does, and an archived
// one never.
func (a *app) putGuardLine(tx *sql.Tx, project int64, e *guardEntry, text string) error {
	if e != nil && (e.status == "archived" || e.text == text) {
		return nil
	}
	now := a.clock().Format(logx.TimeFormat)
	tokens, neg := strings.Join(textrules.Tokens(text), " "), textrules.Negative(text)
	if e != nil {
		_, err := tx.Exec(`UPDATE entries SET text = ?, tokens = ?, neg = ?, rev = ?, changed_at = ?, changed_chain = 'code',
			content_hash = ? WHERE id = ?`, text, tokens, neg, e.rev+1, now,
			store.ContentHash(e.kind, text, e.why, e.priority, e.status, e.hold, e.rev+1), e.id)
		if err != nil {
			return err
		}
		// The vector is of the old text: an embed_entries job makes the new one.
		if _, err := tx.Exec("DELETE FROM entry_vecs WHERE entry_id = ?", e.id); err != nil {
			return err
		}
		return rebuildFTS(tx) // the index drops the words of the old text only by a rebuild
	}
	id, num, err := store.NextEntryID(tx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, created_at, changed_at, changed_chain, status_source, content_hash)
		VALUES (?, ?, ?, 'dead_end', ?, ?, ?, ?, 'normal', 'active', 0, 'code', 'guard', ?, ?, 'code', 'code', ?)`,
		id, project, num, text, guardLineWhy, tokens, neg, now, now,
		store.ContentHash("dead_end", text, guardLineWhy, "normal", "active", 0, 1))
	if err != nil {
		return err
	}
	return rebuildFTS(tx)
}
