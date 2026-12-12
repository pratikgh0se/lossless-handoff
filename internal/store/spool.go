package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
)

// dedupWindow is how close two typed rows of one message are (4.3).
const dedupWindow = 5 * time.Second

type record struct {
	Type    string         `json:"type"`
	Payload map[string]any `json:"payload"`
}

// spooled is, per record type, the table and the columns a payload may set (R6).
var spooled = map[string]struct {
	table    string
	columns  []string
	conflict string // what an existing natural key does
}{
	// A known session keeps its row; its spooled heartbeat still counts (1.2
	// rule 5), and interactive only moves away from NULL (4.3).
	"session": {"sessions", []string{"sid", "chain", "pred_sid", "transcript", "cwd", "started_at", "ended_at",
		"last_hook_at", "interactive", "distill_off", "distill_fail_off", "distill_fails", "last_key_moment_distill"},
		`(sid) DO UPDATE SET interactive = COALESCE(interactive, excluded.interactive),
		last_hook_at = max(COALESCE(last_hook_at, excluded.last_hook_at), COALESCE(excluded.last_hook_at, last_hook_at))`},
	"owner_input": {"owner_inputs", []string{"source_id", "sid", "chain", "kind", "words", "question", "labels",
		"paste_suspect", "text_sha", "ts", "confirmed"},
		"(source_id) DO NOTHING"},
}

// ReplaySpool writes the records of at most limit spool files into the common
// file, oldest ULID first, and deletes each file after its commit (2.1). A file
// that cannot be replayed stays, is logged and does not count.
func ReplaySpool(home string, limit int, logEvent func(string, map[string]any)) error {
	dir := filepath.Join(home, "spool")
	entries, err := os.ReadDir(dir) // sorted by name, so by ULID
	if err != nil {
		return err
	}
	db, err := OpenWrite(Path(home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()

	counts := map[string]int{}
	defer func() {
		for typ, n := range counts {
			logEvent("spool_replay", map[string]any{"type": typ, "count": n})
		}
	}()
	done := 0
	for _, e := range entries {
		if done == limit {
			break
		}
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		records, err := replayFile(db, path)
		if errors.Is(err, fs.ErrNotExist) {
			continue // another process replayed it
		}
		if Busy(err) {
			return err
		}
		if err != nil {
			logEvent("error", map[string]any{"message": "spool " + e.Name() + ": " + err.Error()})
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		done++
		for _, r := range records {
			counts[r.Type]++
		}
	}
	return nil
}

// replayFile writes all records of one file in one transaction.
func replayFile(db *sql.DB, path string) ([]record, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var records []record
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, r := range records {
		if err := replay(tx, r); err != nil {
			return nil, err
		}
	}
	return records, tx.Commit()
}

func replay(tx *sql.Tx, r record) error {
	target, ok := spooled[r.Type]
	if !ok {
		return fmt.Errorf("unknown record type %q", r.Type)
	}
	// Only the listed names reach the SQL text; the values are parameters.
	var columns []string
	var values []any
	for k, v := range r.Payload {
		if !slices.Contains(target.columns, k) {
			return fmt.Errorf("unknown %s column %q", r.Type, k)
		}
		columns, values = append(columns, k), append(values, v)
	}
	if len(columns) == 0 {
		return fmt.Errorf("empty %s payload", r.Type)
	}
	if r.Type == "owner_input" && r.Payload["kind"] == "typed" {
		if seen, err := typedSeen(tx, r.Payload); err != nil || seen {
			return err
		}
	}
	_, err := tx.Exec(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) ON CONFLICT %s", target.table,
		strings.Join(columns, ", "), strings.TrimSuffix(strings.Repeat("?, ", len(columns)), ", "), target.conflict),
		values...)
	return err
}

// typedSeen reports a typed row of the same message: same chain and text within
// the dedup window, also under another source_id (4.3).
func typedSeen(tx *sql.Tx, payload map[string]any) (seen bool, err error) {
	ts, err := time.Parse(time.RFC3339Nano, fmt.Sprint(payload["ts"]))
	if err != nil {
		return false, err
	}
	ts = ts.UTC()
	err = tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM owner_inputs
		WHERE kind = 'typed' AND chain = ? AND text_sha = ? AND ts BETWEEN ? AND ?)`,
		payload["chain"], payload["text_sha"],
		ts.Add(-dedupWindow).Format(logx.TimeFormat), ts.Add(dedupWindow).Format(logx.TimeFormat)).Scan(&seen)
	return seen, err
}
