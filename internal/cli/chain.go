package cli

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// headBytes is what session-start reads at most to find a successor (N8).
const headBytes = 1 << 20

// startPlan is what a session-start does to the chain of its session (9.7).
type startPlan struct {
	clear   bool   // a known session: move it to a new chain
	root    string // of the cwd, for a clear
	parent  string // logicalParentUuid of a successor
	unclear bool   // a successor, or a file that may be one
	pred    string // the one predecessor to join, or ""
	off     int64  // where the own records of a joining successor start (N10)

	fresh, joined bool // set while the store is written
}

// transcriptHead holds the fields of a transcript record that 9.7 reads.
type transcriptHead struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	UUID    string `json:"uuid"`
	Parent  string `json:"logicalParentUuid"`

	Timestamp string `json:"timestamp"`
}

// planStart gives the plan of a session-start that may change a chain, else nil.
func (a *app) planStart(r *hookRun) (*startPlan, error) {
	clear := r.in.Source == "clear"
	switch {
	case r.event != "session-start" || r.known && !clear:
		return nil, nil
	case r.known:
		plan := &startPlan{clear: true}
		if root, ok := project.Detect(r.in.Cwd); ok {
			plan.root = root
		}
		return plan, nil
	case clear:
		return &startPlan{}, nil
	}
	plan := &startPlan{}
	var err error
	plan.parent, err = readHead(r.in.Transcript)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// A resumed or compacted chat is almost surely a successor (O3).
		plan.unclear = r.in.Source == "resume" || r.in.Source == "compact"
	case err != nil:
		a.logEvent("error", map[string]any{"message": "transcript: " + err.Error()})
		plan.unclear = true
	case plan.parent != "":
		plan.unclear = true // until the store takes the join
		return plan, a.findPredecessor(r, plan)
	}
	return plan, nil
}

// lineMax is the longest transcript line that is held in memory; a test sets it
// low.
var lineMax = 32 << 20

// records reads the whole lines of a transcript. next gives the offset just
// after each one; record is nil for a line that is not a record, also for one
// over lineMax.
func records(in io.Reader, next func(record *transcriptHead, end int64) (more bool)) error {
	lines := bufio.NewReader(in)
	var line []byte
	long := false
	for end := int64(0); ; {
		part, err := lines.ReadSlice('\n') // at most one buffer of the line
		end += int64(len(part))
		if long = long || len(line)+len(part) > lineMax; long {
			line = nil
		} else {
			line = append(line, part...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			return nil // a line with no end is not a whole record
		}
		if err != nil {
			return err
		}
		if long || len(bytes.TrimSpace(line)) > 0 {
			record := &transcriptHead{}
			if long || json.Unmarshal(line, record) != nil {
				record = nil
			}
			if !next(record, end) {
				return nil
			}
		}
		line, long = line[:0], false
	}
}

// openTranscript opens a transcript. A missing path is fs.ErrNotExist.
func openTranscript(path string) (*os.File, error) {
	// Checked before the open: a pipe would block it.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New(path + " is not a regular file")
	}
	return os.Open(path)
}

// readHead gives the logicalParentUuid of the leading boundary of a successor,
// "" for a file that is none. A head of more than headBytes is an error.
func readHead(path string) (parent string, err error) {
	f, err := openTranscript(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	in := &io.LimitedReader{R: f, N: headBytes}
	found, bad := false, false
	err = records(in, func(r *transcriptHead, _ int64) bool {
		switch {
		case r == nil:
			bad = true
		case r.Type == "system" && r.Subtype == "compact_boundary":
			found, parent = true, r.Parent
		case r.Type == "user" || r.Type == "assistant" || r.Type == "system":
			found = true
		}
		return !found && !bad
	})
	if err != nil || found {
		return parent, err
	}
	if bad {
		return "", errors.New("a line of the head is not a record")
	}
	if in.N == 0 {
		if info, err := f.Stat(); err != nil || info.Size() > headBytes {
			return "", errors.Join(err, errors.New("the head is over the limit"))
		}
	}
	return "", nil
}

// runOffset gives the run of a successor against uuids, counted from the leading
// boundary, and the offset just after its last record (N10).
func runOffset(path string, uuids map[string]bool) (run int, off int64, err error) {
	f, err := openTranscript(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	boundary := false
	err = records(f, func(r *transcriptHead, end int64) bool {
		if r == nil {
			return true
		}
		if !boundary {
			if r.Type != "system" || r.Subtype != "compact_boundary" {
				return true
			}
			boundary, off = true, end
		}
		if r.UUID == "" {
			return true
		}
		if !uuids[r.UUID] {
			return false
		}
		run, off = run+1, end
		return true
	})
	return run, off, err
}

// predecessor gives the one session that sid can join by the marks of parent,
// with its chain and interactive; pred is "" when there is no such one.
func predecessor(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, parent, sid string) (pred, chain string, interactive sql.NullInt64, err error) {
	// One row for each sid with a mark; the joined columns are NULL for a sid
	// with no session.
	rows, err := q.Query(`SELECT m.sid, COALESCE(s.chain, ''), s.interactive,
			EXISTS (SELECT 1 FROM sessions WHERE pred_sid = m.sid)
		FROM compact_marks m LEFT JOIN sessions s ON s.sid = m.sid
		WHERE m.uuid = ? AND m.sid <> ? LIMIT 2`, parent, sid)
	if err != nil {
		return "", "", interactive, err
	}
	defer rows.Close()
	n, taken := 0, false
	for rows.Next() {
		if err := rows.Scan(&pred, &chain, &interactive, &taken); err != nil {
			return "", "", interactive, err
		}
		n++
	}
	if n != 1 || chain == "" || taken {
		pred = ""
	}
	return pred, chain, interactive, rows.Err()
}

// findPredecessor sets the predecessor of the plan and the offset of the run.
// The transcript is read here, before the write lock is taken.
func (a *app) findPredecessor(r *hookRun, plan *startPlan) error {
	db, err := store.OpenReadWait(store.Path(a.home, "common"), r.wait)
	if err != nil {
		return err
	}
	defer db.Close()
	pred, _, _, err := predecessor(db, plan.parent, r.in.SessionID)
	if err != nil || pred == "" {
		return err
	}
	rows, err := store.Rows(db, "SELECT uuid FROM compact_marks WHERE sid = ?", pred)
	if err != nil {
		return err
	}
	uuids := map[string]bool{}
	for _, row := range rows {
		uuid, _ := row["uuid"].(string)
		uuids[uuid] = true
	}
	if _, plan.off, err = runOffset(r.in.Transcript, uuids); err != nil {
		a.logEvent("error", map[string]any{"message": "transcript: " + err.Error()})
		return nil // stays unclear
	}
	plan.pred = pred
	return nil
}

// applyStart writes the session record of a session-start with its chain.
func (a *app) applyStart(db *sql.DB, r *hookRun, more func(*sql.Tx) error) error {
	plan, sid := r.start, r.in.SessionID
	// A copy: a run that goes to the spool must keep the chain sid.
	session := maps.Clone(r.records[0].Payload)
	place := func(tx *sql.Tx, _ store.Record) error {
		var known bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM sessions WHERE sid = ?)", sid).Scan(&known); err != nil {
			return err
		}
		plan.fresh = !known
		if known || plan.pred == "" {
			return nil
		}
		// Checked again under the lock: another successor may have joined.
		pred, chain, interactive, err := predecessor(tx, plan.parent, sid)
		if err != nil || pred != plan.pred {
			return err
		}
		plan.joined, r.chain = true, chain
		session["chain"], session["pred_sid"], session["distill_off"] = chain, pred, plan.off
		if r.interactive == nil && interactive.Valid { // 4.3 (e)
			r.interactive, session["interactive"] = interactive.Int64, interactive.Int64
			if interactive.Int64 == 1 {
				r.why = ""
			}
		}
		return nil
	}
	after := func(tx *sql.Tx) (err error) {
		switch {
		case plan.clear:
			err = store.ClearChain(tx, sid, plan.root, a.now.Format(logx.TimeFormat))
		case !plan.fresh:
		case plan.joined:
			_, err = tx.Exec(`INSERT INTO scan_cursors (path, sid, off) VALUES (?, ?, ?)
				ON CONFLICT (path) DO UPDATE SET sid = excluded.sid, off = excluded.off`, r.in.Transcript, sid, plan.off)
		case plan.unclear:
			err = queueRepair(tx, sid, `["session-start"]`, a.now)
		default:
			_, err = tx.Exec("UPDATE chains SET provisional = 0 WHERE chain = ?", sid)
		}
		if err != nil {
			return err
		}
		return more(tx)
	}
	logEvent := func(name string, fields map[string]any) {
		if name != "chain_provisional" || plan.unclear {
			a.logEvent(name, fields)
		}
	}
	return store.ApplyStart(db, []store.Record{{Type: "session", Payload: session}},
		store.StartSteps{Place: place, More: after, LogEvent: logEvent})
}
