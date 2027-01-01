package owner

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	scanLimit    = 2 * time.Second  // inline scan (4.3)
	partBytes    = 4 << 20          // of one transaction of a scan job
	dedupWindow  = 5 * time.Second  // one message
	passedBy     = 60 * time.Second // the cursor is this far past an unconfirmed row
	maxAge       = 24 * time.Hour   // of an unconfirmed row
	searchAge    = 7 * 24 * time.Hour
	searchRows   = 200
	dMarkerKey   = "no_origin:" // meta key: the session's 0 is from rule (d)
	skipMarker   = "skipped:"   // meta key: owner_input_skipped is logged
	popupAskTool = "AskUserQuestion"
)

var (
	qa           = regexp.MustCompile(`"([^"]*)"="([^"]*)"`) // QA_RE (B.3)
	subagentName = regexp.MustCompile(`^agent-([A-Za-z0-9_-]{1,64})\.jsonl$`)
)

// FirstSkip reports the first skipped owner input of a session; tx is a write
// transaction on the common file.
func FirstSkip(tx *sql.Tx, sid string) (bool, error) {
	res, err := tx.Exec("INSERT OR IGNORE INTO meta (k, v) VALUES (?, '1')", skipMarker+sid)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

type session struct{ sid, transcript, cwd string }

// Scanner reads the transcripts of a chain from their cursors.
type Scanner struct {
	Home string
	Now  time.Time
	Log  func(string, map[string]any)
	// Calls makes the rows of the tool calls of one read, with no lock held. The
	// func that it returns writes them in the transaction of the cursor and gives
	// what logs them after the commit.
	Calls func(sid, agent string, calls []ToolCall) func(*sql.Tx) (func(), error)
	// Fill is used by a scan job. It gets the commands that worked after older
	// blocked calls of a session, by tool use id; the func that it returns is as
	// that of Calls.
	Fill func(sid string, commands map[string]string) func(*sql.Tx) (func(), error)
	// Expired stops an inline scan; nil is the limit of 2 s.
	Expired func() bool
	// Whole is set for a scan job: the scan has no time limit, commits in parts
	// and reads the subagent files too.
	Whole bool
	// Fence is set for each scan of a job and checks its row in each write.
	Fence func(*sql.Tx) error
	// Ask makes the link question of a chain for a project (10.2). Only a scan
	// with Whole calls it.
	Ask func(tx *sql.Tx, chain string, p store.Project) error
}

// found is what one read of a transcript gave.
type found struct {
	records   []transcriptRecord
	from, off int64     // the bytes that were read
	until     time.Time // the newest timestamp that was read
	more      bool      // the part is full and the file goes on
}

// openAt opens a transcript at off, or at 0 when the file is shorter: it was
// rewritten. from is the offset that it took. Only a regular file is read; the
// open does not wait for the writer of a FIFO.
func openAt(path string, off int64) (file *os.File, from int64, err error) {
	if file, err = os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0); err != nil {
		return nil, off, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = &fs.PathError{Op: "read", Path: path, Err: errors.New("not a regular file")}
	}
	if err == nil && info.Size() >= off {
		from = off
	}
	if err == nil {
		_, err = file.Seek(from, io.SeekStart)
	}
	if err != nil {
		file.Close()
		return nil, off, err
	}
	return file, from, nil
}

// read returns the complete lines after off, until expired is true. With a
// limit it stops before the line that would pass it; a longer line is alone.
func read(path string, off int64, expired func() bool, limit int64) (f found, err error) {
	file, from, err := openAt(path, off)
	f.from, f.off = from, from
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	defer file.Close()
	lines := bufio.NewReader(file)
	for !expired() {
		line, err := lines.ReadBytes('\n')
		if err == io.EOF {
			break // a line with no end is still being written
		}
		if err != nil {
			return f, err
		}
		if limit > 0 && f.off > f.from && f.off-f.from+int64(len(line)) > limit {
			f.more = true
			break
		}
		f.add(line)
	}
	return f, nil
}

// add takes the next line of a read.
func (f *found) add(line []byte) {
	f.off += int64(len(line))
	r, ok := parse(line)
	if !ok {
		return
	}
	if ts, err := time.Parse(time.RFC3339Nano, r.Timestamp); err == nil && ts.After(f.until) {
		f.until = ts.UTC()
	}
	if r.Type == "user" || r.Type == "assistant" {
		f.records = append(f.records, r)
	}
}

// addAsked notes the input of each AskUserQuestion tool use of a record.
func addAsked(asked map[string]json.RawMessage, r transcriptRecord) {
	if r.Type != "assistant" || r.IsSidechain || r.Message == nil {
		return
	}
	for _, b := range blocks(r.Message.Content) {
		if b.Type == "tool_use" && b.Name == popupAskTool {
			asked[b.ID] = b.Input
		}
	}
}

// earlier gives add each record in the first end bytes of a transcript whose
// line want accepts. It has no deadline: a missed one drops a real answer.
func earlier(path string, end int64, want func([]byte) bool, add func(transcriptRecord)) error {
	return between(path, 0, end, want, add)
}

// between is earlier for the complete lines from from to to.
func between(path string, from, to int64, want func([]byte) bool, add func(transcriptRecord)) error {
	file, from, err := openAt(path, from)
	if err != nil {
		return err
	}
	defer file.Close()
	lines := bufio.NewReader(io.LimitReader(file, to-from))
	for {
		line, err := lines.ReadBytes('\n')
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if want(line) { // parse only these
			if r, ok := parse(line); ok {
				add(r)
			}
		}
	}
}

// Scan reads the main transcripts of a chain from their cursors, writes the
// owner inputs that the hooks missed, confirms or revokes the hook rows and
// gives the tool calls to s.Calls. A scan job also gives the tool calls of the
// subagent files; these give no owner input.
func (s Scanner) Scan(chain string) error {
	rules, err := LoadRules(s.Home)
	if err != nil {
		return err
	}
	db, err := store.OpenWrite(store.Path(s.Home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	sessions, err := chainSessions(db, chain)
	if err != nil {
		return err
	}
	var limit int64
	if s.Whole {
		s.Expired, limit = func() bool { return false }, partBytes
	} else if s.Expired == nil {
		deadline := time.Now().Add(scanLimit)
		s.Expired = func() bool { return !time.Now().Before(deadline) }
	}
	for _, one := range sessions {
		if err := s.scan(db, rules, chain, one, limit); err != nil {
			return err
		}
	}
	if s.Whole && s.Ask != nil {
		return s.linkAsk(db, chain, sessions)
	}
	return nil
}

func chainSessions(db *sql.DB, chain string) (out []session, err error) {
	rows, err := db.Query("SELECT sid, transcript, cwd FROM sessions WHERE chain = ? ORDER BY started_at", chain)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s session
		if err := rows.Scan(&s.sid, &s.transcript, &s.cwd); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// reading is what the parts of one transcript share.
type reading struct {
	chain, path, entrypoint, why string
	session
	agent           string                     // of a subagent file, "" for a main transcript
	from            int64                      // where the first part starts
	started, looked bool                       // the first part is read; asked has the pop-ups before it
	distiller       bool                       // a distiller chat gives no tool call
	asked           map[string]json.RawMessage // tool_use id to the pop-up input
	uses            map[string]block           // tool uses with no result yet
	until           time.Time
	typed           typedFacts
}

// typedFacts is what the typed records of a scan say about its session.
type typedFacts struct{ any, noOrigin, human bool }

func (f *typedFacts) add(r transcriptRecord) {
	s, ok := r.userText()
	if !ok {
		return
	}
	if words, _ := typed(s); words == "" {
		return
	}
	if !f.any {
		f.any, f.noOrigin = true, r.Origin == nil // of the first typed record
	}
	f.human = f.human || r.human()
}

// OwnFile reports a transcript path with the name of the session. A subagent file
// has another name.
func OwnFile(path, sid string) bool { return filepath.Base(path) == sid+".jsonl" }

func (s Scanner) scan(db *sql.DB, u Rules, chain string, one session, limit int64) error {
	path := one.transcript
	if path != "" && !paths.InClaudeProjects(path) {
		s.Log("transcript_outside", map[string]any{"sid": one.sid, "chain": chain})
		path = "" // read as empty
	}
	if !OwnFile(path, one.sid) {
		path = ""
	}
	r := newReading(chain, path, one)
	if err := s.parts(db, u, r, limit); err != nil || !s.Whole || path == "" {
		return err
	}
	files, err := subagentFiles(filepath.Join(filepath.Dir(path), one.sid, "subagents"))
	if err != nil {
		return err
	}
	for _, f := range files {
		sub := newReading(chain, f.path, one)
		sub.agent, sub.distiller = f.agent, r.distiller
		err := s.parts(db, u, sub, limit)
		if errors.As(err, new(*fs.PathError)) { // the next scan job tries this file again
			s.Log("error", map[string]any{"message": "subagent file: " + err.Error()})
		} else if err != nil {
			return err
		}
	}
	return nil
}

func newReading(chain, path string, one session) *reading {
	return &reading{chain: chain, path: path, session: one,
		asked: map[string]json.RawMessage{}, uses: map[string]block{}}
}

type subagentFile struct{ path, agent string }

// subagentFiles gives the files of a subagents folder that a scan reads: regular
// files with an agent name, inside the projects folder after links are resolved
// (ruling W3). Nothing else is opened: the open of a FIFO would block.
func subagentFiles(dir string) (out []subagentFile, err error) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, nil // most sessions have none
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		m := subagentName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && paths.InClaudeProjects(path) {
			out = append(out, subagentFile{path, m[1]})
		}
	}
	return out, nil
}

// parts reads one file from its cursor and commits each part.
func (s Scanner) parts(db *sql.DB, u Rules, r *reading, limit int64) (err error) {
	var off int64
	err = db.QueryRow("SELECT off FROM scan_cursors WHERE path = ?", r.path).Scan(&off)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	for {
		// The transcript and git are read before the write lock is taken.
		var got found
		if r.agent != "" && !paths.InClaudeProjects(r.path) {
			return nil // a link took its place after the list was made
		}
		if r.path != "" {
			if got, err = read(r.path, off, s.Expired, limit); err != nil {
				return err
			}
			if r.agent == "" {
				if err := r.prepare(db, u, got); err != nil {
					return err
				}
			}
		}
		if err := s.commit(db, r, got); err != nil {
			return err
		}
		if !got.more {
			return s.fill(db, r)
		}
		off = got.off
	}
}

// prepare reads what the rows of a part need from other parts of the transcript.
func (r *reading) prepare(db *sql.DB, u Rules, got found) error {
	first := !r.started
	if first {
		r.started, r.from = true, got.from
		if record, ok := firstUser(r.path); ok {
			r.entrypoint = record.Entrypoint
		}
		r.why = u.final(r.entrypoint, r.cwd, r.path)
		r.distiller = distillerChat(r.path)
	}
	for _, t := range got.records {
		r.typed.add(t)
	}
	if first && got.more {
		if err := r.readAhead(db, got.off); err != nil {
			return err
		}
	}
	if r.looked || r.from == 0 || len(got.records) == 0 {
		return nil
	}
	r.looked = true
	ask := func(line []byte) bool { return bytes.Contains(line, []byte(popupAskTool)) }
	return earlier(r.path, r.from, ask, func(t transcriptRecord) { addAsked(r.asked, t) })
}

// readAhead adds the typed records after off to r.typed when the session is not
// decided yet: a scan in parts decides as a scan of the whole file does.
func (r *reading) readAhead(db *sql.DB, off int64) error {
	_, final, err := decided(db, r.sid)
	if err != nil || final || r.why != "" {
		return err
	}
	user := func(line []byte) bool { return !r.typed.human && bytes.Contains(line, []byte(`"user"`)) }
	return between(r.path, off, math.MaxInt64, user, r.typed.add)
}

// commit writes the rows of one read and moves the cursor, in one transaction.
func (s Scanner) commit(db *sql.DB, r *reading, got found) error {
	// The text work on the calls is done before the write lock is taken.
	putCalls := func(*sql.Tx) (func(), error) { return func() {}, nil }
	if s.Calls != nil && !r.distiller {
		calls, err := pairs(r.uses, r.path, got, s.Now)
		if err != nil {
			return err
		}
		if len(calls) > 0 {
			if err := setAlternatives(r.path, got, calls); err != nil {
				return err
			}
			putCalls = s.Calls(r.sid, r.agent, calls)
		}
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.Fence != nil {
		if err := s.Fence(tx); err != nil {
			return err
		}
	}
	logInputs := func() {}
	if r.agent == "" { // a subagent file gives no owner input (ruling W3)
		if logInputs, err = s.putInputs(tx, r, got); err != nil {
			return err
		}
	}
	logCalls, err := putCalls(tx)
	if err != nil {
		return err
	}
	if r.path != "" {
		if _, err := tx.Exec(`INSERT INTO scan_cursors (path, sid, off) VALUES (?, ?, ?)
			ON CONFLICT (path) DO UPDATE SET off = excluded.off`, r.path, r.sid, got.off); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	logInputs()
	logCalls()
	return nil
}

// putInputs decides the session and writes, confirms and revokes its owner
// inputs. It gives what logs them after the commit.
func (s Scanner) putInputs(tx *sql.Tx, r *reading, got found) (func(), error) {
	// A merge can run between the read of the chain and this write.
	chain, err := store.MergedChain(tx, r.chain)
	if err != nil {
		return nil, err
	}
	r.chain = chain
	interactive, skipped, err := decide(tx, r.sid, r.why, r.typed)
	if err != nil {
		return nil, err
	}
	if interactive {
		if err := write(tx, r.chain, r.sid, got.records, r.asked); err != nil {
			return nil, err
		}
	}
	for _, t := range got.records {
		addAsked(r.asked, t) // for the answers of a later part
	}
	if got.until.After(r.until) {
		r.until = got.until
	}
	revoked, err := revoke(tx, r, got, s.Now)
	if err != nil {
		return nil, err
	}
	return func() {
		if skipped != "" {
			s.Log("owner_input_skipped", map[string]any{"sid": r.sid, "chain": r.chain,
				"entrypoint": r.entrypoint, "why": skipped})
		}
		for _, row := range revoked {
			s.Log("owner_input_revoked", map[string]any{"sid": r.sid, "chain": r.chain,
				"source_id": row[0], "why": row[1]})
		}
	}, nil
}

// decided gives the interactive value of a session. final is false when the
// typed records of a scan can still set it.
func decided(q interface {
	QueryRow(string, ...any) *sql.Row
}, sid string) (value sql.NullInt64, final bool, err error) {
	var fromD bool
	err = q.QueryRow("SELECT interactive, EXISTS (SELECT 1 FROM meta WHERE k = ?) FROM sessions WHERE sid = ?",
		dMarkerKey+sid, sid).Scan(&value, &fromD)
	// Never from 1 to 0; a 0 from (a) is final.
	return value, value.Valid && (value.Int64 == 1 || !fromD), err
}

// decide applies the scan's rules (a), (b) and (d) of 4.3 and reports whether
// the session is interactive. skipped is the why to log.
func decide(tx *sql.Tx, sid, why string, seen typedFacts) (interactive bool, skipped string, err error) {
	value, final, err := decided(tx, sid)
	if err != nil {
		return false, "", err
	}
	if final {
		return value.Int64 == 1, "", nil
	}
	var next any
	switch {
	case why != "":
		next, skipped = 0, why
	case seen.human:
		next = 1
	case !value.Valid && seen.noOrigin:
		next, skipped = 0, "no_origin"
		if _, err := tx.Exec("INSERT OR IGNORE INTO meta (k, v) VALUES (?, '1')", dMarkerKey+sid); err != nil {
			return false, "", err
		}
	default:
		return false, "", nil
	}
	if _, err := tx.Exec("UPDATE sessions SET interactive = ? WHERE sid = ?", next, sid); err != nil {
		return false, "", err
	}
	if skipped != "" {
		if first, err := FirstSkip(tx, sid); err != nil || !first {
			return false, "", err
		}
	}
	return next == 1, skipped, nil
}

// window is the dedup range of the time of a typed message.
func window(ts time.Time) (string, string) {
	return ts.Add(-dedupWindow).Format(logx.TimeFormat), ts.Add(dedupWindow).Format(logx.TimeFormat)
}

const sameMessage = "kind = 'typed' AND chain = ? AND text_sha = ? AND ts BETWEEN ? AND ?"

const insert = `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, question, labels, paste_suspect,
	text_sha, ts, confirmed) VALUES (:source_id, :sid, :chain, :kind, :words, :question, :labels, :paste_suspect,
	:text_sha, :ts, 1)`

func named(r store.Record) (args []any) {
	for k, v := range r.Payload {
		if k != "confirmed" {
			args = append(args, sql.Named(k, v))
		}
	}
	return args
}

// write confirms the hook rows that the records show and adds the missed ones.
// asked holds the AskUserQuestion tool uses that came before the records.
func write(tx *sql.Tx, chain, sid string, records []transcriptRecord, asked map[string]json.RawMessage) error {
	for _, r := range records {
		if r.IsSidechain || r.Message == nil {
			continue
		}
		if r.Type == "assistant" {
			addAsked(asked, r)
			continue
		}
		list := blocks(r.Message.Content)
		ts, err := time.Parse(time.RFC3339Nano, r.Timestamp)
		if err != nil {
			continue
		}
		ts = ts.UTC()
		if s, ok := r.userText(); ok {
			if r.human() {
				if err := writeTyped(tx, chain, sid, r, s, ts); err != nil {
					return err
				}
			}
			continue
		}
		for _, b := range list {
			input, ok := asked[b.ToolUseID]
			if b.Type != "tool_result" || !ok {
				continue // not the answer to a pop-up
			}
			var call Asked
			if len(r.ToolUseResult) > 0 {
				if json.Unmarshal(r.ToolUseResult, &call) != nil {
					continue // the result of another tool
				}
			} else if json.Unmarshal(input, &call) == nil {
				// The last resort of 4.3: the answers from the result text.
				call.Answers = map[string]string{}
				for _, m := range qa.FindAllStringSubmatch(text(blocks(b.Content)), -1) {
					call.Answers[m[1]] = m[2]
				}
			}
			for _, row := range Popup(sid, chain, b.ToolUseID, call, ts) {
				// The record is the source: it replaces what the hook wrote.
				if _, err := tx.Exec(insert+` ON CONFLICT (source_id) DO UPDATE SET words = excluded.words,
					question = excluded.question, labels = excluded.labels, text_sha = excluded.text_sha,
					paste_suspect = MAX(paste_suspect, excluded.paste_suspect), confirmed = 1
						WHERE chain = excluded.chain`, named(row)...); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func writeTyped(tx *sql.Tx, chain, sid string, r transcriptRecord, message string, ts time.Time) error {
	words, paste := typed(message)
	id := "prompt:" + r.PromptID
	if r.PromptID == "" {
		id = "tx:" + r.UUID
	}
	if words == "" || id == "tx:" {
		return nil
	}
	from, to := window(ts)
	res, err := tx.Exec("UPDATE owner_inputs SET confirmed = 1 WHERE "+sameMessage, chain, textSHA(words), from, to)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	row := input(id, sid, chain, "typed", words, ts)
	if paste {
		row.Payload["paste_suspect"] = 1
	}
	_, err = tx.Exec(insert+" ON CONFLICT (source_id) DO NOTHING", named(row)...)
	return err
}

// revoke deletes the unconfirmed rows that the transcript does not back (4.3).
// It returns their source ids with the why. A row with no record is judged after
// the last part only.
func revoke(tx *sql.Tx, r *reading, got found, now time.Time) (out [][2]string, err error) {
	remove := func(why, where string, args ...any) error {
		rows, err := tx.Query("DELETE FROM owner_inputs WHERE confirmed = 0 AND "+where+" RETURNING source_id", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, [2]string{id, why})
		}
		return rows.Err()
	}
	for _, t := range got.records {
		s, ok := t.userText()
		ts, err := time.Parse(time.RFC3339Nano, t.Timestamp)
		if !ok || t.human() || err != nil {
			continue
		}
		if words, _ := typed(s); words != "" {
			from, to := window(ts.UTC())
			if err := remove("no_origin", sameMessage, r.chain, textSHA(words), from, to); err != nil {
				return nil, err
			}
		}
	}
	if got.more {
		return out, nil
	}
	passed := ""
	if !r.until.IsZero() {
		passed = r.until.Add(-passedBy).Format(logx.TimeFormat)
	}
	err = remove("no_record", "chain = ? AND sid = ? AND (ts <= ? OR ts <= ?)",
		r.chain, r.sid, passed, now.Add(-maxAge).Format(logx.TimeFormat))
	return out, err
}

// Match is the owner input that holds a quote.
type Match struct {
	SourceID, Kind string
	Paste          bool // only a paste-suspect message holds it
	TS             string
}

// search looks for a quote in the newest rows of a chain. pending reports an
// unconfirmed row that would match.
func search(home, chain, want string, now time.Time) (m Match, ok, pending bool, err error) {
	db, err := store.OpenRead(store.Path(home, "common"))
	if err != nil {
		return m, false, false, err
	}
	defer db.Close()
	for _, confirmed := range []int{1, 0} {
		rows, err := db.Query(`SELECT source_id, kind, words, paste_suspect, ts FROM owner_inputs
			WHERE chain = ? AND confirmed = ? AND ts >= ? ORDER BY ts DESC, rowid DESC LIMIT ?`,
			chain, confirmed, now.Add(-searchAge).Format(logx.TimeFormat), searchRows)
		if err != nil {
			return m, false, false, err
		}
		defer rows.Close()
		for rows.Next() {
			var row Match
			var words string
			if err := rows.Scan(&row.SourceID, &row.Kind, &words, &row.Paste, &row.TS); err != nil {
				return m, false, false, err
			}
			if !strings.Contains(Norm(words), want) {
				continue
			}
			if confirmed == 0 {
				pending = true
			} else if !ok || (m.Paste && !row.Paste) { // else the newer one stays
				m, ok = row, true
			}
		}
		if err := rows.Err(); err != nil {
			return m, false, false, err
		}
	}
	return m, ok, pending, nil
}

// Lookup finds the confirmed owner input of a chain that holds quote (4.3). It
// scans the transcripts on a miss or when an unconfirmed row would match.
func (s Scanner) Lookup(chain, quote string) (Match, bool, error) {
	want := Norm(quote)
	if want == "" {
		return Match{}, false, nil
	}
	m, ok, pending, err := search(s.Home, chain, want, s.Now)
	if err != nil || (ok && !pending) {
		return m, ok, err
	}
	if err := s.Scan(chain); err != nil {
		return Match{}, false, err
	}
	m, ok, _, err = search(s.Home, chain, want, s.Now)
	return m, ok, err
}

// Byte caps of a segment line (LLD 7.3; contract R10).
const (
	capOwner  = 2000
	capClaude = 1500
	capTool   = 200
	capError  = 300
	capName   = 128 // of a tool name
)

// Cap cuts s to at most n bytes at a character boundary. It adds no mark.
func Cap(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// segment is a model-written or owner text as a segment content: control
// characters replaced, spaces collapsed, masked (B.1), then cut.
func segment(s string, n int) string { return Cap(mask(Flatten(s)), n) }

// SegmentRecord is a transcript record of a window that gives segment lines.
// Each line is "label: content"; the caller adds the number.
type SegmentRecord struct {
	Off     int64 // byte offset of the start of the record in the transcript
	Lines   []string
	Sources []string // per line, the source id of its owner input; "" for another line
}

// Segments reads the records of the window [from, to) of a transcript and
// gives those that make segment lines (contract R10). words maps the source id
// of each confirmed owner input of the chain to its words. end is the offset after
// the last complete line of the window: a last line with no newline is still being
// written, so it is left for the next window (as the owner scan does).
func Segments(path string, from, to int64, words map[string]string) (recs []SegmentRecord, end int64, err error) {
	all, offs, end, err := windowRecords(path, from, to)
	if err != nil {
		return nil, 0, err
	}
	failed := toolErrors(all)
	popups := popupSources(words)
	for i, r := range all {
		var lines, sources []string
		switch r.Type {
		case "assistant":
			lines = assistantLines(r, failed)
			sources = make([]string, len(lines))
		default:
			lines, sources = ownerLines(r, words, popups)
		}
		if len(lines) > 0 {
			recs = append(recs, SegmentRecord{Off: offs[i], Lines: lines, Sources: sources})
		}
	}
	return recs, end, nil
}

// windowRecords reads the main-chat user and assistant records of the window
// [from, to) of a transcript, with the byte offset of each, and the offset after
// the last complete line.
func windowRecords(path string, from, to int64) ([]transcriptRecord, []int64, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, 0, err
	}
	defer f.Close()
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil, nil, 0, err
	}
	var recs []transcriptRecord
	var offs []int64
	lines, off := bufio.NewReader(io.LimitReader(f, to-from)), from
	for {
		line, err := lines.ReadBytes('\n')
		if !bytes.HasSuffix(line, []byte("\n")) {
			if err == nil || err == io.EOF {
				return recs, offs, off, nil // a last line with no newline is still being written
			}
			return nil, nil, 0, err
		}
		if r, ok := parse(line); ok && !r.IsSidechain && r.Message != nil && (r.Type == "user" || r.Type == "assistant") {
			recs, offs = append(recs, r), append(offs, off)
		}
		off += int64(len(line))
		if err != nil {
			return nil, nil, 0, err
		}
	}
}

// toolErrors maps the id of each tool use of the window that failed to its
// error text, for its TOOL line.
func toolErrors(recs []transcriptRecord) map[string]string {
	failed := map[string]string{}
	for _, r := range recs {
		if r.Type != "user" {
			continue
		}
		for _, b := range blocks(r.Message.Content) {
			if b.Type == "tool_result" && b.IsError {
				failed[b.ToolUseID] = segment(text(blocks(b.Content)), capError)
			}
		}
	}
	return failed
}

// jsonString is one string of a JSON text.
var jsonString = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// maskStrings masks the decoded value of each string of a JSON text. In the raw
// text an escape can hide a secret: the a of \u000a is a letter before the
// token, and a written \" ends an unquoted password.
func maskStrings(in string) string {
	return jsonString.ReplaceAllStringFunc(in, func(raw string) string {
		var s string
		if json.Unmarshal([]byte(raw), &s) != nil {
			return raw
		}
		masked := mask(s)
		if masked == s {
			return raw
		}
		out, err := json.Marshal(masked)
		if err != nil {
			return raw
		}
		return string(out)
	})
}

func assistantLines(r transcriptRecord, failed map[string]string) (lines []string) {
	var texts []string
	var tools []block
	for _, b := range blocks(r.Message.Content) {
		switch b.Type {
		case "text":
			texts = append(texts, b.Text)
		case "tool_use":
			tools = append(tools, b)
		}
	}
	if t := segment(strings.Join(texts, " "), capClaude); t != "" {
		lines = append(lines, "CLAUDE: "+t)
	}
	for _, b := range tools {
		in := maskStrings(string(b.Input))
		var bash struct {
			Command string `json:"command"`
		}
		if b.Name == "Bash" && json.Unmarshal(b.Input, &bash) == nil {
			in = bash.Command
		}
		line := fmt.Sprintf("TOOL %s: %s", segment(b.Name, capName), segment(in, capTool))
		if e, ok := failed[b.ID]; ok {
			line += " ERROR: " + e
		}
		lines = append(lines, line)
	}
	return lines
}

// ownerLines gives the OWNER lines of a user record: its typed row, or the pop-up
// rows of each answer that it holds, with the source id of each. Only a confirmed
// row makes a line.
func ownerLines(r transcriptRecord, words map[string]string, popups map[string][]string) (lines, sources []string) {
	if _, ok := r.userText(); ok {
		id := "prompt:" + r.PromptID
		if r.PromptID == "" {
			id = "tx:" + r.UUID
		}
		if w, ok := words[id]; ok && r.human() && segment(w, capOwner) != "" {
			lines, sources = append(lines, "OWNER typed: "+segment(w, capOwner)), append(sources, id)
		}
		return lines, sources
	}
	for _, b := range blocks(r.Message.Content) {
		if b.Type != "tool_result" {
			continue
		}
		for _, id := range popups[b.ToolUseID] {
			if s := segment(words[id], capOwner); s != "" {
				lines, sources = append(lines, "OWNER popup: "+s), append(sources, id)
			}
		}
	}
	return lines, sources
}

// popupSources groups the source ids of the pop-up rows by tool use id, in the
// order of their index.
func popupSources(words map[string]string) map[string][]string {
	type row struct {
		i  int
		id string
	}
	rows := map[string][]row{}
	for id := range words {
		rest, ok := strings.CutPrefix(id, "popup:")
		if !ok {
			continue
		}
		cut := strings.LastIndexByte(rest, ':')
		i, err := strconv.Atoi(rest[cut+1:])
		if cut < 0 || err != nil {
			continue
		}
		rows[rest[:cut]] = append(rows[rest[:cut]], row{i, id})
	}
	out := map[string][]string{}
	for tool, list := range rows {
		slices.SortFunc(list, func(a, b row) int { return a.i - b.i })
		for _, r := range list {
			out[tool] = append(out[tool], r.id)
		}
	}
	return out
}
