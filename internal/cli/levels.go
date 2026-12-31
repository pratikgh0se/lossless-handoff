package cli

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// Level caps in bytes (3.3).
const (
	projectMDMax = 5200
	userMDMax    = 2000
	commonMax    = 1500
)

// level is a capped set of one file: its active critical entries (their md
// lines) or its active other entries (their start block lines).
type level struct {
	name     string // the level field of a refusal
	word     string // {level} of the level_full question
	max      int
	critical bool
}

func levelsOf(common bool) []level {
	if common {
		return []level{{"user", "critical", userMDMax, true}, {"common", "common", commonMax, false}}
	}
	return []level{{"project", "critical", projectMDMax, true}}
}

// levelFull is a change that would put a level above its cap.
type levelFull struct {
	level level
	used  int    // bytes of the set before the change
	path  string // the file of the level
}

func (f *levelFull) Error() string { return "level_full" }

// members gives the entries of a level, oldest first, and their bytes.
func members(db store.Querier, l level) (rows []map[string]any, size int, err error) {
	rows, err = store.Rows(db, "SELECT id, kind, text, why, trust, "+unreviewedCol+", "+keptCol+`
		FROM entries WHERE status = 'active' AND (priority = 'critical') = ? ORDER BY created_at, num`, l.critical)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range rows {
		text := rowText(r)
		line := commonLine(startEntry{id: text("id"), kind: text("kind"), text: text("text"), trust: text("trust"),
			unreviewed: r["unreviewed"] == int64(1), kept: r["kept"] == int64(1)})
		if l.critical {
			var ok bool
			if line, ok = mdsync.Line(mdsync.Entry{ID: text("id"), Text: text("text"), Why: text("why")}); !ok {
				continue // it gets no md line
			}
		}
		size += len(line) + 1
	}
	return rows, size, nil
}

// guardLevels runs edit in the transaction of one file. It gives *levelFull, and
// the caller rolls back, when edit adds an entry to a level that is then above
// its cap. So a level that is above its cap takes removals only.
func guardLevels(tx *sql.Tx, common bool, edit func() error) error {
	levels := levelsOf(common)
	had := make([]map[any]bool, len(levels))
	used := make([]int, len(levels))
	for i, l := range levels {
		rows, size, err := members(tx, l)
		if err != nil {
			return err
		}
		had[i], used[i] = map[any]bool{}, size
		for _, r := range rows {
			had[i][r["id"]] = true
		}
	}
	if err := edit(); err != nil {
		return err
	}
	for i, l := range levels {
		rows, size, err := members(tx, l)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if size > l.max && !had[i][r["id"]] {
				return &levelFull{level: l, used: used[i]}
			}
		}
	}
	return nil
}

// askLevelFull gives the pending level_full question of a full level, or makes
// it. entryID is the entry that could not be added.
func (a *app) askLevelFull(full *levelFull, entryID string) (*question, error) {
	prefix, name := "ALL", "all your projects"
	if full.path != store.Path(a.home, "common") {
		var err error
		key := strings.TrimSuffix(filepath.Base(full.path), ".db")
		if prefix, name, err = a.lookup("SELECT prefix, name FROM projects WHERE project_key = ?", key); err != nil {
			return nil, err
		}
		name = cut(owner.Clean(name), nameCut)
	}
	head := "The " + full.level.word + " list of "
	q, made, err := a.ensurePlain(full.path, head, question{Reasons: []string{"level_full"},
		Options: []string{"Show me the list", "Not now"},
		Text: fmt.Sprintf("%s%s is full (%d of %d bytes). Demote or end an entry before %s can be added?",
			head, name, full.used, full.level.max, entryID)})
	if err != nil {
		return nil, err
	}
	if made {
		a.logEvent("question", map[string]any{"chain": "", "project": prefix, "question_id": q.ID,
			"entry_id": "", "reasons": q.Reasons})
	}
	q.Text, q.Options = forPopup(q.Text, q.Options)
	return q, nil
}

// levelList is the answer of a level_full question (4.12): "Show me the list"
// gives the entries of the full level and the open tasks of its file that did
// not change for 14 days, both oldest first.
func (a *app) levelList(q *asked, option string) (effect, error) {
	if option != "Show me the list" {
		return effect{}, nil
	}
	db, err := store.OpenRead(q.path)
	if err != nil {
		return effect{}, err
	}
	defer db.Close()
	list := []map[string]any{}
	for _, l := range levelsOf(q.path == store.Path(a.home, "common")) {
		if !strings.HasPrefix(q.text, "The "+l.word+" list of ") {
			continue
		}
		rows, _, err := members(db, l)
		if err != nil {
			return effect{}, err
		}
		for _, r := range rows {
			item := map[string]any{"id": r["id"], "kind": r["kind"], "text": r["text"]}
			deliverRow(item)
			list = append(list, item)
		}
	}
	stale, err := store.Rows(db, `SELECT id, kind, text FROM entries
		WHERE status = 'active' AND kind = 'task' AND changed_at <= ? ORDER BY created_at, num`,
		a.now.Add(-staleTask).Format(logx.TimeFormat))
	if err != nil {
		return effect{}, err
	}
	tasks := append([]map[string]any{}, stale...) // [] when there is none
	for _, r := range tasks {
		deliverRow(r)
	}
	return effect{out: map[string]any{"list": list, "tasks": tasks}}, nil
}
