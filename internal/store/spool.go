package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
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
	// A known session keeps its row; its spooled heartbeat and end still count
	// (1.2 rule 5), and interactive only moves away from NULL (4.3).
	"session": {"sessions", []string{"sid", "chain", "pred_sid", "transcript", "cwd", "started_at", "ended_at",
		"last_hook_at", "interactive", "distill_off", "distill_fail_off", "distill_fails", "last_key_moment_distill"},
		`(sid) DO UPDATE SET interactive = COALESCE(interactive, excluded.interactive),
			ended_at = COALESCE(excluded.ended_at, ended_at),
		last_hook_at = max(COALESCE(last_hook_at, excluded.last_hook_at), COALESCE(excluded.last_hook_at, last_hook_at))`},
	"owner_input": {"owner_inputs", []string{"source_id", "sid", "chain", "kind", "words", "question", "labels",
		"paste_suspect", "text_sha", "ts", "confirmed"},
		"(source_id) DO NOTHING"},
	"key_moment": {"key_moments", []string{"sid", "tool_use_id", "ts", "type", "detail"}, "(tool_use_id) DO NOTHING"},
	"guard_block": {"guard_blocks", []string{"tool_use_id", "project_id", "tool", "guard", "reason", "shape",
		"alternative", "sid", "agent_id", "ts"}, "(tool_use_id) DO NOTHING"},
	// The payload has a list of uuids; each is one row.
	"compact_marks": {"compact_marks", []string{"uuid", "sid", "ts"}, "(uuid, sid) DO NOTHING"},
}

// ReplaySpool writes the records of at most limit spool files into the common
// file, oldest ULID first, and deletes each file after its commit (2.1). A bad
// file moves to spool/bad/ (N6). A file that fails for another reason stays and
// is logged. Neither counts.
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
		var why refused
		if errors.As(err, &why) {
			quarantine(dir, e.Name(), why, logEvent)
			continue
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
	err = apply(db, records, applyOpts{check: check, vet: true, logEvent: logEvent})
	if constraint(err) {
		err = badRecord
	}
	return records, err
}

// SpooledReceipts gives the payloads of the receipts of chain that wait in the
// spool files that the replay would accept, held in file order against the
// store as the files and records before them leave it. It writes nothing: the
// replay runs on a memory copy of the chains and sessions. A file that cannot
// be read or that the replay would refuse is left to the replay, which moves it.
func SpooledReceipts(home, chain string, wait time.Duration) ([]map[string]any, error) {
	dir := filepath.Join(home, "spool")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files [][]Record
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if records, err := readSpool(filepath.Join(dir, e.Name())); err == nil {
			files = append(files, records)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	mem, err := openCopy(Path(home, "common"), wait)
	if err != nil {
		return nil, err
	}
	defer mem.Close()
	var out []map[string]any
	for _, records := range files {
		if !accepted(mem, records) {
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

// openCopy gives a memory database with the tables of the common file and its
// chains and sessions, the rows that the check of a spooled record reads.
func openCopy(path string, wait time.Duration) (*sql.DB, error) {
	mem, err := sql.Open("sqlite", fmt.Sprintf("file::memory:?_pragma=busy_timeout(%d)&_pragma=foreign_keys(ON)", wait.Milliseconds()))
	if err != nil {
		return nil, err
	}
	mem.SetMaxOpenConns(1) // a second connection would be another empty database
	src := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	if _, err = mem.Exec("ATTACH ? AS src", src.String()); err == nil {
		err = copyFrom(mem)
	}
	if err != nil {
		mem.Close()
		return nil, err
	}
	return mem, nil
}

// copyFrom makes the tables of src in mem and copies its chains and sessions.
// One transaction reads src at one snapshot, so a session that a writer adds
// between two reads cannot lack its chain in the copy.
func copyFrom(mem *sql.DB) error {
	tx, err := mem.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tables, err := Rows(tx, `SELECT sql FROM src.sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'
		AND name NOT LIKE 'entries_fts%' AND sql NOT LIKE 'CREATE VIRTUAL%'`)
	if err != nil {
		return err
	}
	for _, t := range tables {
		if _, err := tx.Exec(t["sql"].(string)); err != nil {
			return err
		}
	}
	for _, copyRows := range []string{"INSERT INTO chains SELECT * FROM src.chains", "INSERT INTO sessions SELECT * FROM src.sessions"} {
		if _, err := tx.Exec(copyRows); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// accepted runs the replay of one file on the memory copy and keeps its rows
// only when the replay would accept the file (N5).
func accepted(mem *sql.DB, records []Record) bool {
	tx, err := mem.Begin()
	if err != nil {
		return false
	}
	defer tx.Rollback()
	// A session of its own chain gets the provisional chain, without a project.
	roots := map[string]string{}
	for _, r := range records {
		sid, _ := r.Payload["sid"].(string)
		if cwd, _ := r.Payload["cwd"].(string); r.Type == "session" && sid != "" && cwd != "" && r.Payload["chain"] == sid {
			roots[sid] = ""
		}
	}
	if _, _, err := writeRecords(tx, records, roots, applyOpts{check: check}); err != nil {
		return false
	}
	return tx.Commit() == nil
}

// Apply writes records into the common file in one transaction; more, when
// given, runs in it after them. A session whose own chain is missing gets a
// provisional chain and the project of its cwd (R3).
func Apply(db *sql.DB, records []Record, more func(*sql.Tx) error, logEvent func(string, map[string]any)) error {
	return apply(db, records, applyOpts{more: more, logEvent: logEvent})
}

// StartSteps holds the steps of a session-start write: Place runs before each
// record and may put its new session into another chain (N8), More runs after
// the records, LogEvent reports the chains made.
type StartSteps struct {
	Place    func(*sql.Tx, Record) error
	More     func(*sql.Tx) error
	LogEvent func(string, map[string]any)
}

// ApplyStart is Apply for a session-start, with the steps of s.
func ApplyStart(db *sql.DB, records []Record, s StartSteps) error {
	return apply(db, records, applyOpts{check: s.Place, more: s.More, logEvent: s.LogEvent})
}

// applyOpts holds the optional steps of apply: check can turn down a record
// before its write, more runs after the records, logEvent reports the chains made.
type applyOpts struct {
	check    func(*sql.Tx, Record) error
	vet      bool // check a session record before git runs in its cwd (spool replay)
	more     func(*sql.Tx) error
	logEvent func(string, map[string]any)
}

// apply is Apply; o.check, when given, can turn down a record before its write.
func apply(db *sql.DB, records []Record, o applyOpts) error {
	roots, err := newSessionRoots(db, records, o)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	created, drops, err := writeRecords(tx, records, roots, o)
	if err != nil {
		return err
	}
	if o.more != nil {
		if err := o.more(tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, sid := range created {
		o.logEvent("chain_provisional", map[string]any{"sid": sid, "chain": sid})
	}
	for _, drop := range drops {
		o.logEvent("job_drop", drop)
	}
	return nil
}

// newSessionRoots gives, for each session record of an unknown session that
// has its own chain, the project root of its cwd ("" for none). git runs here,
// before the write lock is taken.
func newSessionRoots(db *sql.DB, records []Record, o applyOpts) (map[string]string, error) {
	roots := map[string]string{}
	for _, r := range records {
		sid, _ := r.Payload["sid"].(string)
		cwd, _ := r.Payload["cwd"].(string)
		if r.Type != "session" || sid == "" || cwd == "" || r.Payload["chain"] != sid {
			continue
		}
		var known bool
		// A known session keeps its chain, so it needs no new one.
		if err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM chains WHERE chain = ?1) OR EXISTS (SELECT 1 FROM sessions WHERE sid = ?1)",
			sid).Scan(&known); err != nil {
			return nil, err
		}
		if known {
			continue
		}
		roots[sid] = ""
		// A record that the replay will refuse does not get git run in its cwd.
		if o.vet {
			ok, err := passes(db, o.check, r)
			if err != nil {
				return nil, err // a busy store: the run waits, it is not refused
			}
			if !ok {
				continue
			}
		}
		if root, ok := detect(cwd); ok {
			roots[sid] = root
		}
	}
	return roots, nil
}

// detect finds the project root of a folder; a test can replace it.
var detect = project.Detect

// passes holds one record against the store in a transaction that is rolled
// back, so it writes nothing. ok is false only for a refused record; a store
// error (busy) comes back as err.
func passes(db *sql.DB, check func(*sql.Tx, Record) error, r Record) (bool, error) {
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	err = check(tx, r)
	var why refused
	if errors.As(err, &why) {
		return false, nil
	}
	return err == nil, err
}

// writeRecords checks and replays the records in tx. It gives the sessions
// that got a provisional chain.
func writeRecords(tx *sql.Tx, records []Record, roots map[string]string, o applyOpts) (created []string, drops []map[string]any, err error) {
	for _, r := range records {
		if o.check != nil {
			if err := o.check(tx, r); err != nil {
				return nil, nil, err
			}
		}
		if sid, _ := r.Payload["sid"].(string); r.Type == "session" {
			// A session that joined another chain needs none of its own.
			if root, missing := roots[sid]; missing && r.Payload["chain"] == sid {
				added, err := provisionalChain(tx, sid, root, fmt.Sprint(r.Payload["started_at"]))
				if err != nil {
					return nil, nil, err
				}
				if added {
					created = append(created, sid)
				}
			}
		}
		if r.Type == "guard_block" {
			drop, err := PutGuardBlock(tx, r.Payload)
			if err != nil {
				return nil, nil, err
			}
			if drop != nil {
				drops = append(drops, drop)
			}
		} else if err := replay(tx, r); err != nil {
			return nil, nil, err
		}
	}
	return created, drops, nil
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

// ClearChain moves the session of sid to the new chain <sid>:<n> with the
// project of root (9.7 rule 7, N9).
func ClearChain(tx *sql.Tx, sid, root, at string) error {
	for n := 2; ; n++ {
		chain := fmt.Sprintf("%s:%d", sid, n)
		added, err := provisionalChain(tx, chain, root, at)
		if err != nil {
			return err
		}
		if !added {
			continue // the number is taken
		}
		if _, err := tx.Exec("UPDATE chains SET provisional = 0 WHERE chain = ?", chain); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE sessions SET chain = ? WHERE sid = ?", chain, sid)
		return err
	}
}

// WriteSpool writes the records of a run that found the store busy to one spool
// file (2.1). The replay refuses a file over spoolMax, so the largest records are
// left out until it fits; the session record stays. leftOut, when given, gets each
// of them with the name of the file.
func WriteSpool(home string, records []Record, now time.Time, leftOut ...func(file string, r Record)) error {
	data, err := json.Marshal(records)
	var left []Record
	for err == nil && len(data) > spoolMax {
		i := largest(records)
		if i < 0 {
			break
		}
		left = append(left, records[i])
		records = slices.Delete(slices.Clone(records), i, i+1)
		data, err = json.Marshal(records)
	}
	if err != nil {
		return err
	}
	name := NewULID(now) + ".json"
	defer func() {
		for _, log := range leftOut {
			for _, r := range left {
				log(name, r)
			}
		}
	}()
	if len(records) == 0 {
		return nil // an empty file is a bad one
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
	return os.Rename(f.Name(), filepath.Join(home, "spool", name))
}

// largest gives the index of the largest record that is no session, -1 for none.
func largest(records []Record) int {
	at, size := -1, 0
	for i, r := range records {
		if one, err := json.Marshal(r); err == nil && r.Type != "session" && len(one) > size {
			at, size = i, len(one)
		}
	}
	return at
}

func replay(tx *sql.Tx, r Record) error {
	to, ok := spooled[r.Type]
	if !ok {
		return fmt.Errorf("unknown record type %q", r.Type)
	}
	if r.Type == "receipt" {
		return PutReceipt(tx, r.Payload)
	}
	if r.Type == "owner_input" {
		// The hook that spooled it could not read the stored value, and a stored 0
		// is final (4.3). With no value the session record before it gave 1.
		var agent bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM sessions WHERE sid = ? AND interactive = 0)",
			r.Payload["sid"]).Scan(&agent); err != nil || agent {
			return err
		}
		// A merge can run between the read of the chain and this write.
		if chain, ok := r.Payload["chain"].(string); ok {
			into, err := MergedChain(tx, chain)
			if err != nil {
				return err
			}
			r.Payload["chain"] = into
		}
	}
	if r.Type == "owner_input" && r.Payload["kind"] == "typed" {
		if seen, err := typedSeen(tx, r.Payload); err != nil || seen {
			return err
		}
	}
	if r.Type == "compact_marks" {
		uuids, _ := r.Payload["uuids"].([]any)
		for _, uuid := range uuids {
			if err := insert(tx, to, map[string]any{"uuid": uuid, "sid": r.Payload["sid"], "ts": r.Payload["ts"]}); err != nil {
				return err
			}
		}
		return nil
	}
	return insert(tx, to, r.Payload)
}

const queueLimit = 200 // queued jobs (7.6)

// MakeRoom applies the queue limit before a new job (7.6). In a full queue it
// drops the oldest job that only key moments queued; with no such job there is no
// room. A replayed record can be older than the job it drops: ended_at is never
// before created_at. drop holds the fields of the job_drop line, nil when nothing is dropped.
func MakeRoom(tx *sql.Tx, now time.Time) (drop map[string]any, room bool, err error) {
	var queued int
	if err := tx.QueryRow("SELECT COUNT(*) FROM jobs WHERE status = 'queued'").Scan(&queued); err != nil {
		return nil, false, err
	}
	if queued < queueLimit {
		return nil, true, nil
	}
	var id string
	err = tx.QueryRow(`SELECT id FROM jobs WHERE type = 'distill' AND status = 'queued'
		AND NOT EXISTS (SELECT 1 FROM json_each(trigger) WHERE value <> 'key_moment')
		ORDER BY unixepoch(created_at, 'subsec'), id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]any{}, false, nil // the new job is dropped
	} else if err != nil {
		return nil, false, err
	}
	if _, err := tx.Exec("UPDATE jobs SET status = 'dropped', ended_at = MAX(?, created_at) WHERE id = ?", now.Format(logx.TimeFormat), id); err != nil {
		return nil, false, err
	}
	return map[string]any{"job_id": id}, true, nil
}

// PutGuardBlock writes a guard block row. A new one queues the guard_line job of
// its project unless one waits (7.7, 8.1), within the queue limit (7.6). drop is
// as of MakeRoom; the caller logs it after its commit.
func PutGuardBlock(tx *sql.Tx, payload map[string]any) (drop map[string]any, err error) {
	var known bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM guard_blocks WHERE tool_use_id = ?)",
		payload["tool_use_id"]).Scan(&known); err != nil || known {
		return nil, err
	}
	if err := insert(tx, spooled["guard_block"], payload); err != nil {
		return nil, err
	}
	at, err := time.Parse(logx.TimeFormat, fmt.Sprint(payload["ts"]))
	if err != nil {
		return nil, err
	}
	return QueueGuardLine(tx, payload["project_id"], payload["sid"], at)
}

// QueueGuardLine queues the guard_line job of a project unless one waits, within
// the queue limit. drop is as of PutGuardBlock; sid is of the block.
func QueueGuardLine(tx *sql.Tx, project, sid any, at time.Time) (drop map[string]any, err error) {
	var waits bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM jobs WHERE type = 'guard_line' AND project_id = ? AND status = 'queued')",
		project).Scan(&waits); err != nil || waits {
		return nil, err
	}
	drop, room, err := MakeRoom(tx, at)
	if drop != nil {
		drop["sid"] = sid
	}
	if err != nil || !room {
		return drop, err
	}
	_, err = tx.Exec(`INSERT INTO jobs (id, type, project_id, trigger, status, created_at)
		VALUES (?, 'guard_line', ?, '["guard_block"]', 'queued', ?)`,
		NewULID(at), project, at.Format(logx.TimeFormat))
	return drop, err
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
