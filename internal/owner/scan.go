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
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	scanLimit    = 2 * time.Second  // inline scan (4.3)
	dedupWindow  = 5 * time.Second  // one message
	passedBy     = 60 * time.Second // the cursor is this far past an unconfirmed row
	maxAge       = 24 * time.Hour   // of an unconfirmed row
	searchAge    = 7 * 24 * time.Hour
	searchRows   = 200
	dMarkerKey   = "no_origin:" // meta key: the session's 0 is from rule (d)
	skipMarker   = "skipped:"   // meta key: owner_input_skipped is logged
	popupAskTool = "AskUserQuestion"
)

var qa = regexp.MustCompile(`"([^"]*)"="([^"]*)"`) // QA_RE (B.3)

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

// found is what one read of a transcript gave.
type found struct {
	records []transcriptRecord
	off     int64
	until   time.Time // the newest timestamp that was read
}

// read returns the complete lines after off, until the deadline.
func read(path string, off int64, deadline time.Time) (f found, err error) {
	f.off = off
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return f, err
	}
	if info.Size() < f.off {
		f.off = 0 // the file was rewritten
	}
	if _, err := file.Seek(f.off, io.SeekStart); err != nil {
		return f, err
	}
	lines := bufio.NewReader(file)
	for time.Now().Before(deadline) {
		line, err := lines.ReadBytes('\n')
		if err == io.EOF {
			break // a line with no end is still being written
		}
		if err != nil {
			return f, err
		}
		f.off += int64(len(line))
		r, ok := parse(line)
		if !ok {
			continue
		}
		if ts, err := time.Parse(time.RFC3339Nano, r.Timestamp); err == nil && ts.After(f.until) {
			f.until = ts.UTC()
		}
		if r.Type == "user" || r.Type == "assistant" {
			f.records = append(f.records, r)
		}
	}
	return f, nil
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

// askedBefore notes the AskUserQuestion tool uses in the first end bytes of a
// transcript. It has no deadline: a missed one drops a real answer.
func askedBefore(asked map[string]json.RawMessage, path string, end int64) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	lines := bufio.NewReader(io.LimitReader(file, end))
	for {
		line, err := lines.ReadBytes('\n')
		if bytes.Contains(line, []byte(popupAskTool)) { // parse only these
			if r, ok := parse(line); ok {
				addAsked(asked, r)
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// Scan reads the main transcripts of a chain from their cursors, writes the
// owner inputs that the hooks missed, and confirms or revokes the hook rows.
func Scan(home, chain string, now time.Time, logEvent func(string, map[string]any)) error {
	rules, err := LoadRules(home)
	if err != nil {
		return err
	}
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	sessions, err := chainSessions(db, chain)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(scanLimit)
	for _, s := range sessions {
		if err := rules.scan(db, chain, s, now, deadline, logEvent); err != nil {
			return err
		}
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

func (u Rules) scan(db *sql.DB, chain string, s session, now, deadline time.Time,
	logEvent func(string, map[string]any)) error {
	// A session is its own transcript file; a subagent file has another name.
	path := s.transcript
	if path != "" && !paths.InClaudeProjects(path) {
		logEvent("transcript_outside", map[string]any{"sid": s.sid, "chain": chain})
		path = "" // read as empty
	}
	if filepath.Base(path) != s.sid+".jsonl" {
		path = ""
	}
	var off int64
	err := db.QueryRow("SELECT off FROM scan_cursors WHERE path = ?", path).Scan(&off)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// The transcript and git are read before the write lock is taken.
	var got found
	var why, entrypoint string
	asked := map[string]json.RawMessage{} // tool_use id to the pop-up input
	if path != "" {
		if got, err = read(path, off, deadline); err != nil {
			return err
		}
		if first, ok := firstUser(path); ok {
			entrypoint = first.Entrypoint
		}
		why = u.final(entrypoint, s.cwd, path)
		if off > 0 && len(got.records) > 0 {
			if err := askedBefore(asked, path, off); err != nil {
				return err
			}
		}
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	interactive, skipped, err := decide(tx, s.sid, why, got.records)
	if err != nil {
		return err
	}
	if interactive {
		if err := write(tx, chain, s.sid, got.records, asked); err != nil {
			return err
		}
	}
	revoked, err := revoke(tx, chain, s.sid, got, now)
	if err != nil {
		return err
	}
	if path != "" {
		if _, err := tx.Exec(`INSERT INTO scan_cursors (path, sid, off) VALUES (?, ?, ?)
			ON CONFLICT (path) DO UPDATE SET off = excluded.off`, path, s.sid, got.off); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if skipped != "" {
		logEvent("owner_input_skipped", map[string]any{"sid": s.sid, "chain": chain,
			"entrypoint": entrypoint, "why": skipped})
	}
	for _, r := range revoked {
		logEvent("owner_input_revoked", map[string]any{"sid": s.sid, "chain": chain,
			"source_id": r[0], "why": r[1]})
	}
	return nil
}

// decide applies the scan's rules (a), (b) and (d) of 4.3 and reports whether
// the session is interactive. skipped is the why to log.
func decide(tx *sql.Tx, sid, why string, records []transcriptRecord) (interactive bool, skipped string, err error) {
	var value sql.NullInt64
	var fromD bool
	err = tx.QueryRow("SELECT interactive, EXISTS (SELECT 1 FROM meta WHERE k = ?) FROM sessions WHERE sid = ?",
		dMarkerKey+sid, sid).Scan(&value, &fromD)
	if err != nil {
		return false, "", err
	}
	if value.Valid && (value.Int64 == 1 || !fromD) {
		return value.Int64 == 1, "", nil // never from 1 to 0; a 0 from (a) is final
	}
	var first *transcriptRecord // the first typed record
	human := false
	for _, r := range records {
		s, ok := r.userText()
		if !ok {
			continue
		}
		if words, _ := typed(s); words != "" {
			if first == nil {
				first = &r
			}
			human = human || r.human()
		}
	}
	var next any
	switch {
	case why != "":
		next, skipped = 0, why
	case human:
		next = 1
	case !value.Valid && first != nil && first.Origin == nil:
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
					confirmed = 1 WHERE chain = excluded.chain`, named(row)...); err != nil {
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
// It returns their source ids with the why.
func revoke(tx *sql.Tx, chain, sid string, got found, now time.Time) (out [][2]string, err error) {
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
	for _, r := range got.records {
		s, ok := r.userText()
		ts, err := time.Parse(time.RFC3339Nano, r.Timestamp)
		if !ok || r.human() || err != nil {
			continue
		}
		if words, _ := typed(s); words != "" {
			from, to := window(ts.UTC())
			if err := remove("no_origin", sameMessage, chain, textSHA(words), from, to); err != nil {
				return nil, err
			}
		}
	}
	passed := ""
	if !got.until.IsZero() {
		passed = got.until.Add(-passedBy).Format(logx.TimeFormat)
	}
	err = remove("no_record", "chain = ? AND sid = ? AND (ts <= ? OR ts <= ?)",
		chain, sid, passed, now.Add(-maxAge).Format(logx.TimeFormat))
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
func Lookup(home, chain, quote string, now time.Time, logEvent func(string, map[string]any)) (Match, bool, error) {
	want := Norm(quote)
	if want == "" {
		return Match{}, false, nil
	}
	m, ok, pending, err := search(home, chain, want, now)
	if err != nil || (ok && !pending) {
		return m, ok, err
	}
	if err := Scan(home, chain, now, logEvent); err != nil {
		return Match{}, false, err
	}
	m, ok, _, err = search(home, chain, want, now)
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
// text an escape hides a secret: the n of \n is a letter before the token.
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
