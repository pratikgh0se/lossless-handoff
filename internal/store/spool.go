package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
)

// dedupWindow is how close two typed rows of one message are (4.3).
const dedupWindow = 5 * time.Second

// Record is one row that a hook writes, directly or through the spool (2.1, R6).
type Record struct {
	Type    string         `json:"type"`
	Payload map[string]any `json:"payload"`
}

// target is where the payload of a record goes.
type target struct {
	table    string
	columns  []string
	conflict string // what an existing natural key does
}

// deliveries takes the rows under the key deliveries of a receipt payload.
var deliveries = target{"deliveries", []string{"chain", "cycle", "item", "content_hash", "form", "hook", "receipt", "ts"},
	"(chain, cycle, item, content_hash) DO NOTHING"}

// spooled is, per record type, the table and the columns a payload may set (R6).
var spooled = map[string]target{
	"receipt": {"receipts", []string{"id", "ts", "hook", "source", "sid", "chain", "cycle", "project_id", "bytes", "step",
		"items", "scope", "md", "sha256", "marker"}, "(id) DO NOTHING"},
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
func ReplaySpool(home string, limit int, wait time.Duration, logEvent func(string, map[string]any)) error {
	dir := filepath.Join(home, "spool")
	entries, err := os.ReadDir(dir) // sorted by name, so by ULID
	if err != nil {
		return err
	}
	db, err := OpenWriteWait(Path(home, "common"), wait)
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
		records, err := replayFile(db, path, logEvent)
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
func replayFile(db *sql.DB, path string, logEvent func(string, map[string]any)) ([]Record, error) {
	records, err := readSpool(path)
	if err != nil {
		return nil, err
	}
	return records, Apply(db, records, nil, logEvent)
}

func readSpool(path string) (records []Record, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return records, json.Unmarshal(data, &records)
}

// SpooledReceipts gives the payloads of the receipts of chain that wait in the
// spool. A file that cannot be read is left to the replay, which logs it.
func SpooledReceipts(home, chain string) ([]map[string]any, error) {
	dir := filepath.Join(home, "spool")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		records, err := readSpool(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		for _, r := range records {
			if r.Type == "receipt" && r.Payload["chain"] == chain {
				out = append(out, r.Payload)
			}
		}
	}
	return out, nil
}

// Apply writes records into the common file in one transaction; more, when
// given, runs in it after them. A session whose own chain is missing gets a
// provisional chain and the project of its cwd (R3).
func Apply(db *sql.DB, records []Record, more func(*sql.Tx) error, logEvent func(string, map[string]any)) error {
	// git runs before the write lock is taken.
	roots := map[string]string{}
	for _, r := range records {
		sid, _ := r.Payload["sid"].(string)
		cwd, _ := r.Payload["cwd"].(string)
		if r.Type != "session" || sid == "" || cwd == "" || r.Payload["chain"] != sid {
			continue
		}
		var known bool
		if err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM chains WHERE chain = ?)", sid).Scan(&known); err != nil {
			return err
		}
		if known {
			continue
		}
		if root, ok := project.Detect(cwd); ok {
			roots[sid] = root
		} else {
			roots[sid] = ""
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var created []string
	for _, r := range records {
		if sid, _ := r.Payload["sid"].(string); r.Type == "session" {
			if root, missing := roots[sid]; missing {
				added, err := provisionalChain(tx, sid, root, fmt.Sprint(r.Payload["started_at"]))
				if err != nil {
					return err
				}
				if added {
					created = append(created, sid)
				}
			}
		}
		if err := replay(tx, r); err != nil {
			return err
		}
	}
	if more != nil {
		if err := more(tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, sid := range created {
		logEvent("chain_provisional", map[string]any{"sid": sid, "chain": sid})
	}
	return nil
}

// provisionalChain makes the chain of an unknown session and gives it the
// project of root; root "" means no project.
func provisionalChain(tx *sql.Tx, chain, root, at string) (bool, error) {
	res, err := tx.Exec("INSERT OR IGNORE INTO chains (chain, created_at, provisional) VALUES (?, ?, 1)", chain, at)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	if root == "" {
		return true, nil
	}
	now, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return false, err
	}
	p, err := Register(tx, root, now.UTC())
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(`INSERT OR IGNORE INTO chat_projects (chain, project_id, role, source, created_at)
		VALUES (?, ?, 'primary', 'hook', ?)`, chain, p.ID, at)
	return true, err
}

// WriteSpool writes the records of a run that found the store busy to one spool
// file (2.1).
func WriteSpool(home string, records []Record, now time.Time) error {
	data, err := json.Marshal(records)
	if err != nil {
		return err
	}
	// A temp file (mode 0600) and a rename: no reader sees half a file.
	f, err := os.CreateTemp(filepath.Join(home, "tmp"), "spool-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone after the rename
	_, err = f.Write(data)
	if err = errors.Join(err, f.Chmod(0o600), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(home, "spool", NewULID(now)+".json"))
}

func replay(tx *sql.Tx, r Record) error {
	to, ok := spooled[r.Type]
	if !ok {
		return fmt.Errorf("unknown record type %q", r.Type)
	}
	if r.Type == "receipt" {
		return PutReceipt(tx, r.Payload)
	}
	if r.Type == "owner_input" && r.Payload["kind"] == "typed" {
		if seen, err := typedSeen(tx, r.Payload); err != nil || seen {
			return err
		}
	}
	return insert(tx, to, r.Payload)
}

// PutReceipt writes a receipt with its delivery rows and moves the cycle of its
// chain up to the cycle of the receipt (2.1). A row that exists stays.
func PutReceipt(tx *sql.Tx, payload map[string]any) error {
	row := maps.Clone(payload)
	rows, _ := row["deliveries"].([]any)
	delete(row, "deliveries")
	if err := insert(tx, spooled["receipt"], row); err != nil {
		return err
	}
	for _, d := range rows {
		delivery, ok := d.(map[string]any)
		if !ok {
			return errors.New("a delivery of a receipt is not an object")
		}
		if err := insert(tx, deliveries, delivery); err != nil {
			return err
		}
	}
	_, err := tx.Exec("UPDATE chains SET cycle = max(cycle, ?) WHERE chain = ?", row["cycle"], row["chain"])
	return err
}

func insert(tx *sql.Tx, to target, payload map[string]any) error {
	// Only the listed names reach the SQL text; the values are parameters.
	var columns []string
	var values []any
	for k, v := range payload {
		if !slices.Contains(to.columns, k) {
			return fmt.Errorf("unknown %s column %q", to.table, k)
		}
		columns, values = append(columns, k), append(values, v)
	}
	if len(columns) == 0 {
		return fmt.Errorf("empty %s payload", to.table)
	}
	_, err := tx.Exec(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) ON CONFLICT %s", to.table,
		strings.Join(columns, ", "), strings.TrimSuffix(strings.Repeat("?, ", len(columns)), ", "), to.conflict),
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
