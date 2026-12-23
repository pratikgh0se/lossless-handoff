package cli

// The five Go tests of contract ruling A18.

import (
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// scanPairs appends n Bash pairs to the transcript. A blocked pair gives a guard
// block, another a commit; pad makes each result longer.
func (e s5Env) scanPairs(n, pad int, blocked bool) {
	e.t.Helper()
	command, result := "git commit -m x", "ok"
	if blocked {
		command, result = "deploy now", "PreToolUse:Bash hook error: BLOCKED by dcg"
	}
	var lines strings.Builder
	for i := range n {
		id := fmt.Sprintf("toolu_%04d", i)
		lines.WriteString(s5JSON(map[string]any{"type": "assistant", "timestamp": s5Now, "message": map[string]any{
			"content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": command}}}}}) + "\n")
		lines.WriteString(s5JSON(map[string]any{"type": "user", "timestamp": s5Now, "message": map[string]any{
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": blocked,
				"content": result + "\n" + strings.Repeat("y", pad)}}}}) + "\n")
	}
	e.write(e.transcript, e.read(e.transcript)+lines.String(), 0o600)
}

func (e s5Env) scanApp(log func(string, map[string]any)) *app {
	e.t.Helper()
	now, err := time.Parse(time.RFC3339, s5Now)
	if err != nil {
		e.t.Fatal(err)
	}
	if log == nil {
		log = func(string, map[string]any) {}
	}
	return &app{home: e.home, now: now, logEvent: log}
}

func (e s5Env) cursor() (off int64) {
	e.t.Helper()
	for _, r := range e.rows("SELECT off FROM scan_cursors WHERE path = '" + e.transcript + "'") {
		off = r["off"].(int64)
	}
	return off
}

func (e s5Env) moments() (ids []string) {
	e.t.Helper()
	for _, r := range e.rows("SELECT tool_use_id FROM key_moments ORDER BY tool_use_id") {
		ids = append(ids, r["tool_use_id"].(string))
	}
	return ids
}

func wantIDs(n int) (ids []string) {
	for i := range n {
		ids = append(ids, fmt.Sprintf("toolu_%04d", i))
	}
	return ids
}

// afterLines is the offset after the first n lines.
func afterLines(text string, n int) int64 {
	return int64(len(strings.Join(strings.SplitAfter(text, "\n")[:n], "")))
}

func TestS5W2InlineScanLimit(t *testing.T) {
	e := s5Setup(t, "")
	before := strings.Count(e.read(e.transcript), "\n")
	e.scanPairs(10, 0, false)
	// The limit passes after 4 whole pairs and the tool use of the 5th.
	lines, asked := before+9, 0
	s := e.scanApp(nil).scanner()
	s.Expired = func() bool { asked++; return asked > lines }
	if err := s.Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	if got, want := e.cursor(), afterLines(e.read(e.transcript), lines); got != want {
		t.Fatalf("cursor %d, want %d", got, want)
	}
	if got := e.moments(); !slices.Equal(got, wantIDs(4)) {
		t.Fatalf("rows before the cursor: %v", got)
	}
	// The next scan goes on, and finds the 5th tool use before its cursor. It does
	// not read the first pair again.
	e.exec("DELETE FROM key_moments WHERE tool_use_id = 'toolu_0000'")
	if err := e.scanApp(nil).scanner().Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	if got := e.moments(); !slices.Equal(got, wantIDs(10)[1:]) || e.cursor() != int64(len(e.read(e.transcript))) {
		t.Fatalf("after the next scan: cursor %d, rows %v", e.cursor(), got)
	}
}

func TestS5W2ScanJobNoLimit(t *testing.T) {
	e := s5Setup(t, "")
	e.scanPairs(10, 0, false)
	s := e.scanApp(nil).scanner()
	s.Expired = func() bool { return true }
	if err := s.Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	if e.cursor() != 0 || len(e.moments()) != 0 {
		t.Fatalf("the inline scan read past its limit: cursor %d, rows %v", e.cursor(), e.moments())
	}
	s.Whole = true // the scan of a scan job
	if err := s.Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	if got := e.moments(); !slices.Equal(got, wantIDs(10)) || e.cursor() != int64(len(e.read(e.transcript))) {
		t.Fatalf("scan job: cursor %d, rows %v", e.cursor(), got)
	}
}

func TestS5W2ScanParts(t *testing.T) {
	e := s5Setup(t, "")
	e.scanPairs(100, 100_000, false)
	text := e.read(e.transcript)
	if len(text) <= 8_388_608 {
		t.Fatal("the file is too small:", len(text))
	}
	var offs []int64 // the committed cursor at the start of each write
	s := e.scanApp(nil).scanner()
	s.Whole = true
	s.Fence = func(*sql.Tx) error {
		offs = append(offs, e.cursor())
		return nil
	}
	if err := s.Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	offs = append(offs, e.cursor())
	if len(offs) < 4 || offs[0] != 0 || offs[len(offs)-1] != int64(len(text)) {
		t.Fatal("commits", offs)
	}
	for i, off := range offs[1:] {
		if off <= offs[i] || off-offs[i] > 4_194_304 || text[off-1] != '\n' {
			t.Errorf("commit %d moved the cursor from %d to %d", i+1, offs[i], off)
		}
	}
	if got := e.moments(); !slices.Equal(got, wantIDs(100)) {
		t.Fatalf("%d rows", len(got))
	}
}

func TestS5W2ScanFence(t *testing.T) {
	for name, change := range map[string]string{"attempts": "attempts = attempts + 1", "pid": "pid = pid + 1",
		"status": "status = 'queued'"} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			e.scanPairs(50, 100_000, true) // two parts
			e.exec(`INSERT INTO jobs (id, type, sid, trigger, status, pid, attempts, created_at, lease_until)
				VALUES ('j', 'scan', ?, '["pre_compact"]', 'running', ?, 1, ?, ?)`, s5Sid, os.Getpid(), s5Now, s5Now)
			const row = "SELECT * FROM jobs WHERE id = 'j'"
			var changed, events string
			var first int64 // the cursor after the first part
			a := e.scanApp(func(ev string, _ map[string]any) {
				events += ev + " "
				if ev == "guard_block" && changed == "" { // logged after the first commit
					e.exec("UPDATE jobs SET " + change + " WHERE id = 'j'")
					changed, first = fmt.Sprint(e.rows(row)), e.cursor()
				}
			})
			db, err := store.OpenWrite(store.Path(e.home, "common"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			j := &job{id: "j", typ: "scan", sid: s5Sid, trigger: `["pre_compact"]`, pid: os.Getpid(), attempts: 1}
			clock := func() time.Time { return a.now }
			if err := a.runJob(db, j, a.work, lease{clock: clock, every: time.Hour}); err != nil {
				t.Fatal(err)
			}
			blocks := len(e.rows("SELECT tool_use_id FROM guard_blocks"))
			if first <= 0 || first >= int64(len(e.read(e.transcript))) || e.cursor() != first {
				t.Errorf("cursor %d, after the first part %d", e.cursor(), first)
			}
			if blocks == 0 || blocks >= 50 || blocks != strings.Count(events, "guard_block ") {
				t.Errorf("%d blocks; log %q", blocks, events)
			}
			if got := e.moments(); !slices.Equal(got, wantIDs(blocks)) { // one for each block
				t.Errorf("%d blocks, but key_moments %v", blocks, got)
			}
			if !strings.Contains(events, "lease_lost") || fmt.Sprint(e.rows(row)) != changed {
				t.Errorf("job row %v, want %s; log %q", e.rows(row), changed, events)
			}
		})
	}
	t.Run("one transaction", scanInOneTransaction)
}

func TestS5W2GuardLineFence(t *testing.T) {
	for name, change := range map[string]string{"attempts": "attempts = attempts + 1", "pid": "pid = pid + 1",
		"status": "status = 'queued'"} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			block := func(id, reason string) {
				e.exec(`INSERT INTO guard_blocks (tool_use_id, project_id, tool, guard, reason, shape, sid, ts)
					SELECT ?, project_id, 'Bash', 'dcg', ?, 'deploy', ?, ? FROM chat_projects WHERE chain = ? AND role = 'primary'`,
					id, reason, s5Sid, s5Now, s5Sid)
			}
			var events string
			a := e.scanApp(func(ev string, _ map[string]any) { events += ev + " " })
			db, err := store.OpenWrite(store.Path(a.home, "common"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			// run runs one guard_line job; before changes its row ahead of the work.
			run := func(id, before string) string {
				events = ""
				e.exec(`INSERT INTO jobs (id, type, project_id, trigger, status, pid, attempts, created_at, lease_until)
					SELECT ?, 'guard_line', project_id, '["guard_block"]', 'running', ?, 1, ?, ?
					FROM chat_projects WHERE chain = ? AND role = 'primary'`, id, os.Getpid(), s5Now, s5Now, s5Sid)
				j := &job{id: id, typ: "guard_line", trigger: `["guard_block"]`, pid: os.Getpid(), attempts: 1}
				var changed string
				work := func(db *sql.DB, j *job) error {
					if before != "" {
						e.exec("UPDATE jobs SET " + before + " WHERE id = '" + id + "'")
					}
					changed = fmt.Sprint(e.rows("SELECT * FROM jobs WHERE id = '" + id + "'"))
					return a.work(db, j)
				}
				if err := a.runJob(db, j, work, lease{clock: func() time.Time { return a.now }, every: time.Hour}); err != nil {
					t.Fatal(err)
				}
				if got := fmt.Sprint(e.rows("SELECT * FROM jobs WHERE id = '" + id + "'")); before != "" && got != changed {
					t.Errorf("job row %s, want %s", got, changed)
				}
				return events
			}
			var key string
			for _, r := range e.rows("SELECT p.project_key FROM chat_projects c JOIN projects p ON p.id = c.project_id WHERE c.chain = '" + s5Sid + "'") {
				key = r["project_key"].(string)
			}
			entries := func() string {
				path := store.Path(e.home, key)
				if _, err := os.Stat(path); os.IsNotExist(err) {
					return "[]"
				}
				return fmt.Sprint(f28Rows(t, path, "SELECT * FROM entries WHERE origin = 'guard'"))
			}

			block("toolu_1", "first reason")
			if log := run("j1", change); !strings.Contains(log, "lease_lost") || entries() != "[]" {
				t.Fatalf("insert: log %q, entries %s", log, entries())
			}
			e.exec("DELETE FROM jobs")
			run("j2", "")
			made := entries()
			if !strings.Contains(made, "first reason") {
				t.Fatal("no entry to change:", made)
			}
			block("toolu_2", "second reason")
			if log := run("j3", change); !strings.Contains(log, "lease_lost") || entries() != made {
				t.Errorf("change: log %q, entries %s, want %s", log, entries(), made)
			}
		})
	}
	t.Run("one transaction", guardLineInOneTransaction)
}

// The check and the write are in one transaction, also for the fill of an
// older row: no other process can take the job between them.
func scanInOneTransaction(t *testing.T) {
	e := s5Setup(t, "")
	main := e.read(e.transcript)
	e.scanPairs(1, 0, false)
	good := strings.ReplaceAll(strings.TrimPrefix(e.read(e.transcript), main), "toolu_0000", "toolu_good")
	e.write(e.transcript, main, 0o600)
	e.scanPairs(1, 0, true)
	if err := e.scanApp(nil).scanner().Scan(s5Sid); err != nil { // the row to fill
		t.Fatal(err)
	}
	e.write(e.transcript, e.read(e.transcript)+good, 0o600)
	s := e.scanApp(nil).scanner()
	s.Whole = true
	var checked *sql.Tx
	s.Fence = func(tx *sql.Tx) error { checked = tx; return nil }
	wrote := map[string]bool{}
	same := func(name string, put func(*sql.Tx) (func(), error)) func(*sql.Tx) (func(), error) {
		return func(tx *sql.Tx) (func(), error) {
			if wrote[name] = true; tx != checked {
				t.Errorf("%s: the check was not in the transaction of the write", name)
			}
			return put(tx)
		}
	}
	calls, fill := s.Calls, s.Fill
	s.Calls = func(sid, agent string, list []owner.ToolCall) func(*sql.Tx) (func(), error) {
		return same("calls", calls(sid, agent, list))
	}
	s.Fill = func(sid string, commands map[string]string) func(*sql.Tx) (func(), error) {
		return same("fill", fill(sid, commands))
	}
	if err := s.Scan(s5Sid); err != nil || !wrote["calls"] || !wrote["fill"] {
		t.Errorf("error %v, writes %v", err, wrote)
	}
}

// The job row stays locked from the check to the write of the project file.
func guardLineInOneTransaction(t *testing.T) {
	e := s5Setup(t, "")
	e.exec(`INSERT INTO guard_blocks (tool_use_id, project_id, tool, guard, reason, shape, sid, ts)
		VALUES ('toolu_1', ?, 'Bash', 'dcg', 'r', 'deploy', ?, ?)`, e.project, s5Sid, s5Now)
	e.exec(`INSERT INTO jobs (id, type, project_id, trigger, status, pid, attempts, created_at, lease_until)
		VALUES ('j', 'guard_line', ?, '["guard_block"]', 'running', ?, 1, ?, ?)`, e.project, os.Getpid(), s5Now, s5Now)
	key := e.rows("SELECT project_key FROM projects WHERE id = " + fmt.Sprint(e.project))[0]["project_key"].(string)
	p := store.Project{ID: e.project.(int64), Key: key}
	file, err := store.OpenProject(e.home, p)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	held, err := file.Begin() // the job waits at its write of the project file
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback()
	a := e.scanApp(nil)
	db, err := store.OpenWrite(store.Path(e.home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	done := make(chan error, 1)
	go func() {
		done <- a.work(db, &job{id: "j", typ: "guard_line", pid: os.Getpid(), attempts: 1})
	}()
	other, err := sql.Open("sqlite", "file:"+store.Path(e.home, "common")+"?_txlock=immediate&_pragma=busy_timeout(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	locked := func() bool {
		tx, err := other.Begin()
		if err == nil {
			_ = tx.Rollback()
		}
		return err != nil
	}
	for start := time.Now(); !locked(); time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("the job does not lock its row before it writes")
		}
	}
	for range 20 {
		time.Sleep(20 * time.Millisecond)
		if !locked() {
			t.Fatal("another process can take the job before the write")
		}
	}
	_ = held.Rollback()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := len(f28Rows(t, store.Path(e.home, key), "SELECT id FROM entries WHERE origin = 'guard'")); n != 1 {
		t.Errorf("%d entries", n)
	}
}
