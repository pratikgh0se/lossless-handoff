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
	var skips []map[string]any
	for _, guard := range slices.Sorted(maps.Keys(texts)) {
		skipped, err := a.putGuardLine(ftx, p.ID, guard, texts[guard])
		if err != nil {
			return err
		}
		if skipped != "" {
			skips = append(skips, map[string]any{"project": p.Prefix, "guard": guard, "entry_id": skipped})
		}
	}
	if err := ftx.Commit(); err != nil {
		return err
	}
	for _, skip := range skips {
		a.logEvent("guard_line_skip", skip)
	}
	return nil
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
		guard := owner.Clean(field("guard"))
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
	head := "Guard " + guard + " blocks here: "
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

// putGuardLine writes the line of one guard into its project file. An entry
// changes only when its text does. skipped is the id of an archived entry, which
// is not changed and not replaced.
func (a *app) putGuardLine(tx *sql.Tx, project int64, guard, text string) (skipped string, err error) {
	var id, old, kind, why, priority, status string
	var hold, rev int
	head := "Guard " + guard + " blocks here: "
	err = tx.QueryRow(`SELECT id, text, kind, why, priority, status, hold, rev FROM entries
		WHERE origin = 'guard' AND instr(text, ?) = 1`, head).Scan(&id, &old, &kind, &why, &priority, &status, &hold, &rev)
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if found && status == "archived" {
		return id, nil
	}
	if found && old == text {
		return "", nil
	}
	now := a.clock().Format(logx.TimeFormat)
	tokens, neg := strings.Join(textrules.Tokens(text), " "), textrules.Negative(text)
	if found {
		_, err = tx.Exec(`UPDATE entries SET text = ?, tokens = ?, neg = ?, rev = ?, changed_at = ?, changed_chain = 'code',
			content_hash = ? WHERE id = ?`, text, tokens, neg, rev+1, now,
			store.ContentHash(kind, text, why, priority, status, hold, rev+1), id)
		return "", err
	}
	id, num, err := store.NextEntryID(tx)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, created_at, changed_at, changed_chain, status_source, content_hash)
		VALUES (?, ?, ?, 'dead_end', ?, ?, ?, ?, 'normal', 'active', 0, 'code', 'guard', ?, ?, 'code', 'code', ?)`,
		id, project, num, text, guardLineWhy, tokens, neg, now, now,
		store.ContentHash("dead_end", text, guardLineWhy, "normal", "active", 0, 1))
	return "", err
}
