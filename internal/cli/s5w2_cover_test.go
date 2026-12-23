package cli

import (
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func (e s5Env) scans() int {
	e.t.Helper()
	return len(e.rows("SELECT id FROM jobs WHERE type = 'scan'"))
}

// A prompt hook counts every byte of a transcript that is shorter than its
// cursor: the file was rewritten (contract of S5 work 2, section 1).
func TestS5W2PromptScanOfRewrittenFile(t *testing.T) {
	for _, c := range []struct{ size, off, want int }{
		{70000, 100000, 1}, {65535, 100000, 0}, {65536, 100000, 1}, {70000, 70000, 0}, {70000, 4464, 1}, {70000, 4465, 0},
	} {
		e := s5Setup(t, "")
		line := `{"type":"ai-title","aiTitle":"` + strings.Repeat("t", c.size) + `"}` + "\n"
		e.write(e.transcript, line, 0o600)
		if err := os.Truncate(e.transcript, int64(c.size)); err != nil {
			t.Fatal(err)
		}
		e.exec("DELETE FROM scan_cursors")
		e.exec("INSERT INTO scan_cursors (path, sid, off) VALUES (?, ?, ?)", e.transcript, s5Sid, c.off)
		e.hook("prompt", "UserPromptSubmit")
		if got := e.scans(); got != c.want {
			t.Errorf("size %d, cursor %d: %d scan jobs, want %d", c.size, c.off, got, c.want)
		}
	}
}

// A replayed guard block can be older than the job that it drops: ended_at of
// the dropped job is not before its created_at.
func TestS5W2DropOfAReplayedBlock(t *testing.T) {
	e := s5Setup(t, "")
	e.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 200)
		INSERT INTO jobs (id, type, sid, trigger, status, created_at)
		SELECT printf('01%024d', i), 'distill', 'fill-' || i, '["key_moment"]', 'queued', ? FROM n`, s5Now)
	db, err := store.OpenWrite(store.Path(e.home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	drop, err := store.PutGuardBlock(tx, map[string]any{"tool_use_id": "toolu_1", "project_id": e.project,
		"sid": s5Sid, "ts": "2026-12-01T10:00:00.000Z", "tool": "Bash", "guard": "dcg", "reason": "r", "shape": "s"})
	if err != nil || drop["job_id"] == nil {
		t.Fatalf("drop %v, error %v", drop, err)
	}
	var early int
	if err := tx.QueryRow("SELECT COUNT(*) FROM jobs WHERE status = 'dropped' AND ended_at < created_at").Scan(&early); err != nil || early != 0 {
		t.Errorf("%d dropped jobs end before they start (error %v)", early, err)
	}
}

// The records of a transcript that has a pop-up.
var (
	s5Question = map[string]any{"questions": []any{map[string]any{"question": "Which?",
		"options": []any{map[string]any{"label": "Blue one"}}}}}
	s5PopupUse = s5JSON(map[string]any{"type": "assistant", "timestamp": s5Now, "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": "toolu_ask", "name": "AskUserQuestion", "input": s5Question}}}}) + "\n"
	s5PopupAnswer = s5JSON(map[string]any{"type": "user", "uuid": "r1", "timestamp": s5Now,
		"toolUseResult": map[string]any{"questions": s5Question["questions"], "answers": map[string]any{"Which?": "Blue one"}},
		"message": map[string]any{"content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_ask", "content": "ok"}}}}) + "\n"
	// s5FullPart fills a part and is not a user or assistant record.
	s5FullPart = s5JSON(map[string]any{"type": "attachment", "timestamp": s5Now, "data": strings.Repeat("z", 4<<20)}) + "\n"
)

func s5Typed(words string, origin any) string {
	r := map[string]any{"type": "user", "uuid": "h-" + words, "promptId": "p-" + words, "timestamp": s5Now,
		"message": map[string]any{"content": words}}
	if origin != nil {
		r["origin"] = origin
	}
	return s5JSON(r) + "\n"
}

// runWork runs one claimed job of a type as the drain does, and gives its log
// events. With lost its row is another run's before the work starts.
func (e s5Env) runWork(typ string, lost bool) (events string) {
	e.t.Helper()
	e.exec(`INSERT INTO jobs (id, type, sid, trigger, status, pid, attempts, created_at, lease_until)
		VALUES ('j', ?, ?, '["pre_compact"]', 'running', ?, 1, ?, ?)`, typ, s5Sid, os.Getpid(), s5Now, s5Now)
	if lost {
		e.exec("UPDATE jobs SET attempts = 2 WHERE id = 'j'")
	}
	a := e.scanApp(func(ev string, _ map[string]any) { events += ev + " " })
	db, err := store.OpenWrite(store.Path(e.home, "common"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	j := e.claimed(typ)
	if err := a.runJob(db, j, a.work, lease{clock: func() time.Time { return a.now }, every: time.Hour}); err != nil {
		e.t.Fatal(err)
	}
	return events
}

func (e s5Env) claimed(typ string) *job {
	return &job{id: "j", typ: typ, sid: s5Sid, trigger: `["pre_compact"]`, pid: os.Getpid(), attempts: 1,
		windowTo: int64(len(e.read(e.transcript)))}
}

func (e s5Env) popups() int {
	e.t.Helper()
	return len(e.rows("SELECT source_id FROM owner_inputs WHERE kind = 'popup'"))
}

// A scan job finds the pop-up before its cursor when the first part has no user
// or assistant record.
func TestS5W2PopupBeforeAFullPart(t *testing.T) {
	e := s5Setup(t, "")
	e.write(e.transcript, e.read(e.transcript)+s5PopupUse, 0o600)
	if err := e.scanApp(nil).scanner().Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	e.write(e.transcript, e.read(e.transcript)+s5FullPart+s5PopupAnswer, 0o600)
	e.runWork("scan", false)
	if got := e.popups(); got != 1 {
		t.Errorf("%d pop-up answers, want 1", got)
	}
}

// A scan job in parts decides if the session is interactive as a scan of the
// whole file does: the first human record is in the second part.
func TestS5W2DecideOverAllParts(t *testing.T) {
	human := s5Typed("keep the blue one", map[string]any{"kind": "human"})
	for name, c := range map[string]struct {
		text, before           string
		interactive            any
		popups, typed, skipped int
	}{
		"not decided":      {s5PopupUse + s5PopupAnswer + s5FullPart + human, "NULL", int64(1), 1, 1, 0},
		"first has none":   {s5PopupUse + s5PopupAnswer + s5Typed("no origin", nil) + s5FullPart + human, "NULL", int64(1), 1, 1, 0},
		"no human at all":  {s5PopupUse + s5PopupAnswer + s5Typed("no origin", nil) + s5FullPart + s5PopupUse, "NULL", int64(0), 0, 0, 1},
		"origin comes 2nd": {s5PopupUse + s5PopupAnswer + s5FullPart + s5Typed("no origin", nil) + human, "NULL", int64(1), 1, 1, 0},
		"final 0":          {s5PopupUse + s5PopupAnswer + s5FullPart + human, "0", int64(0), 0, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			e.exec("UPDATE sessions SET interactive = " + c.before)
			e.exec("DELETE FROM owner_inputs")
			e.write(e.transcript, c.text, 0o600)
			events := e.runWork("scan", false)
			if got := e.rows("SELECT interactive FROM sessions")[0]["interactive"]; got != c.interactive {
				t.Errorf("interactive %v, want %v", got, c.interactive)
			}
			typed := len(e.rows("SELECT source_id FROM owner_inputs WHERE kind = 'typed'"))
			if e.popups() != c.popups || typed != c.typed {
				t.Errorf("%d pop-up and %d typed rows, want %d and %d", e.popups(), typed, c.popups, c.typed)
			}
			if got := strings.Count(events, "owner_input_skipped "); got != c.skipped {
				t.Errorf("%d owner_input_skipped, want %d; log %q", got, c.skipped, events)
			}
		})
	}
}

// The scans inside a distill job that lost its row write nothing (LLD 7.7).
func TestS5W2DistillScansCheckTheJob(t *testing.T) {
	nothing := func(t *testing.T, e s5Env) {
		t.Helper()
		if e.cursor() != 0 || len(e.moments()) != 0 || len(e.rows("SELECT 1 FROM guard_blocks")) != 0 {
			t.Errorf("a lost job wrote: cursor %d, rows %v", e.cursor(), e.moments())
		}
	}
	t.Run("window", func(t *testing.T) {
		e := s5Setup(t, "")
		e.scanPairs(3, 0, true)
		if events := e.runWork("distill", true); !strings.Contains(events, "lease_lost") {
			t.Errorf("log %q", events)
		}
		nothing(t, e)
	})
	t.Run("quote", func(t *testing.T) {
		e := s5Setup(t, "")
		e.scanPairs(3, 0, true)
		db, err := store.OpenWrite(store.Path(e.home, "common"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		line := resultLine{Kind: "task", Text: "Build the green shed", Quote: "words that no owner input holds"}
		if err := e.scanApp(nil).distillSave(db, e.claimed("distill"), piece{}, line); !errors.Is(err, errLeaseLost) {
			t.Errorf("error %v, want %v", err, errLeaseLost)
		}
		nothing(t, e)
	})
}

// The text work on the calls holds no write lock: another process can write.
func TestS5W2CallsAreMadeBeforeTheLock(t *testing.T) {
	e := s5Setup(t, "")
	e.scanPairs(1, 0, false)
	s := e.scanApp(nil).scanner()
	calls := s.Calls
	s.Calls = func(sid, agent string, list []owner.ToolCall) func(*sql.Tx) (func(), error) {
		e.exec("UPDATE sessions SET cwd = cwd")
		return calls(sid, agent, list)
	}
	if err := s.Scan(s5Sid); err != nil || !slices.Equal(e.moments(), wantIDs(1)) {
		t.Fatalf("error %v, rows %v", err, e.moments())
	}
}

// An inline scan with no limit of its own stops after 2 s, over all the
// sessions of the chain; a scan job does not.
func TestS5W2DefaultScanLimit(t *testing.T) {
	for name, c := range map[string]struct {
		wait  time.Duration
		whole bool
		want  int
	}{"inside the limit": {200 * time.Millisecond, false, 2}, "past the limit": {2 * time.Second, false, 1},
		"scan job": {2 * time.Second, true, 2}} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			e.scanPairs(1, 0, false)
			const sid = "0a0a0a0a-1111-4222-8333-444444444444"
			second := filepath.Join(filepath.Dir(e.transcript), sid+".jsonl")
			e.write(second, strings.ReplaceAll(e.read(e.transcript), "toolu_0000", "toolu_0001"), 0o600)
			e.exec("CREATE TEMP TABLE s AS SELECT * FROM sessions; UPDATE s SET sid = '" + sid + "', transcript = '" + second +
				"', started_at = '2999-01-01T00:00:00.000Z'; INSERT INTO sessions SELECT * FROM s; DROP TABLE s")
			s := e.scanApp(nil).scanner()
			s.Whole = c.whole
			calls, reads := s.Calls, 0
			s.Calls = func(sid, agent string, list []owner.ToolCall) func(*sql.Tx) (func(), error) {
				if reads++; reads == 1 {
					time.Sleep(c.wait)
				}
				return calls(sid, agent, list)
			}
			if err := s.Scan(s5Sid); err != nil {
				t.Fatal(err)
			}
			if got := e.moments(); !slices.Equal(got, wantIDs(c.want)) {
				t.Errorf("rows %v, want %v", got, wantIDs(c.want))
			}
		})
	}
}

// A subagent file that cannot be read stops no other file, and a later scan job
// reads it.
func TestS5W2UnreadableSubagentFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	e := s5Setup(t, "")
	main := e.read(e.transcript)
	e.scanPairs(1, 0, true)
	pair := strings.TrimPrefix(e.read(e.transcript), main)
	e.write(e.transcript, main, 0o600)
	dir := filepath.Join(strings.TrimSuffix(e.transcript, ".jsonl"), "subagents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.write(filepath.Join(dir, "agent-a.jsonl"), pair, 0o000)
	e.write(filepath.Join(dir, "agent-b.jsonl"), strings.ReplaceAll(pair, "toolu_0000", "toolu_0001"), 0o600)
	if events := e.runWork("scan", false); strings.Count(events, "error ") != 1 {
		t.Errorf("log %q", events)
	}
	if got := e.moments(); !slices.Equal(got, []string{"toolu_0001"}) {
		t.Errorf("rows %v", got)
	}
	if err := os.Chmod(filepath.Join(dir, "agent-a.jsonl"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.exec("DELETE FROM jobs WHERE id = 'j'")
	if events := e.runWork("scan", false); strings.Contains(events, "error ") || !slices.Equal(e.moments(), wantIDs(2)) {
		t.Errorf("log %q, rows %v", events, e.moments())
	}
}

// A subagent file that becomes a link to an outside file or a FIFO after the
// list was made is not read, and does not block.
func TestS5W2SwappedSubagentFile(t *testing.T) {
	for name, swap := range map[string]func(path, outside string) error{
		"link": func(path, outside string) error { return os.Symlink(outside, path) },
		"fifo": func(path, _ string) error { return syscall.Mkfifo(path, 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			main := e.read(e.transcript)
			e.scanPairs(1, 0, true)
			pair := strings.TrimPrefix(e.read(e.transcript), main)
			e.write(e.transcript, main, 0o600)
			dir := filepath.Join(strings.TrimSuffix(e.transcript, ".jsonl"), "subagents")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			outside, second := filepath.Join(e.home, "outside.jsonl"), filepath.Join(dir, "agent-b.jsonl")
			e.write(outside, strings.ReplaceAll(pair, "toolu_0000", "toolu_0001"), 0o600)
			e.write(filepath.Join(dir, "agent-a.jsonl"), pair, 0o600)
			e.write(second, "", 0o600)
			s := e.scanApp(nil).scanner()
			s.Whole = true
			calls := s.Calls
			s.Calls = func(sid, agent string, list []owner.ToolCall) func(*sql.Tx) (func(), error) {
				if err := errors.Join(os.Remove(second), swap(second, outside)); err != nil {
					t.Error(err)
				}
				return calls(sid, agent, list)
			}
			done := make(chan error, 1)
			go func() { done <- s.Scan(s5Sid) }()
			select {
			case err := <-done:
				if err != nil || !slices.Equal(e.moments(), wantIDs(1)) {
					t.Errorf("error %v, rows %v", err, e.moments())
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the scan blocks")
			}
		})
	}
}

// A block row with no alternative is filled by the scan of a scan job only,
// which changes no other column and queues the guard_line job (W7, A13).
func TestS5W2FillOfAnOlderBlock(t *testing.T) {
	e := s5Setup(t, "")
	e.scanPairs(1, 0, true)
	if err := e.scanApp(nil).scanner().Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	const row = "SELECT * FROM guard_blocks"
	before := e.rows(row)[0]
	e.exec("DELETE FROM jobs")
	// The pair of e.scanPairs has the ids of the first call: give the next one another.
	e.write(e.transcript, e.read(e.transcript)+s5JSON(map[string]any{"type": "assistant", "timestamp": s5Now,
		"message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "toolu_good", "name": "Bash",
			"input": map[string]any{"command": "deploy --staging /srv/app 7"}}}}})+"\n"+
		s5JSON(map[string]any{"type": "user", "timestamp": s5Now, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_good", "content": "ok"}}}})+"\n", 0o600)

	if err := e.scanApp(nil).scanner().Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	if got := e.rows(row)[0]["alternative"]; got != nil {
		t.Fatalf("the inline scan filled an older row: %v", got)
	}
	s := e.scanApp(nil).scanner()
	s.Whole = true // the scan of a scan job, with no new bytes
	if err := s.Scan(s5Sid); err != nil {
		t.Fatal(err)
	}
	after := e.rows(row)[0]
	if after["alternative"] != "deploy --staging /…/app N" {
		t.Fatalf("alternative %v", after["alternative"])
	}
	after["alternative"] = before["alternative"]
	if !maps.Equal(before, after) {
		t.Errorf("row %v, was %v", after, before)
	}
	if n := len(e.rows("SELECT id FROM jobs WHERE type = 'guard_line'")); n != 1 {
		t.Errorf("%d guard_line jobs", n)
	}
}

// A record that repeats the blocked tool use does not start its window again: a
// complete window with no good call stays empty (W2-5E).
func TestS5W2RepeatedBlockedUse(t *testing.T) {
	e := s5Setup(t, "")
	main := e.read(e.transcript)
	e.scanPairs(1, 0, true)
	blocked := strings.TrimPrefix(e.read(e.transcript), main)
	use, _, _ := strings.Cut(blocked, "\n")
	pair := func(id, name string) string {
		return s5JSON(map[string]any{"type": "assistant", "timestamp": s5Now, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "id": id, "name": name, "input": map[string]any{"command": "deploy " + id}}}}}) + "\n" +
			s5JSON(map[string]any{"type": "user", "timestamp": s5Now, "message": map[string]any{"content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok"}}}}) + "\n"
	}
	text := main + blocked
	for _, id := range []string{"r1", "r2", "r3", "r4", "r5"} {
		text += pair(id, "Read")
	}
	e.write(e.transcript, text+use+"\n"+pair("late", "Bash"), 0o600)
	e.runWork("scan", false)
	rows := e.rows("SELECT alternative FROM guard_blocks")
	if len(rows) != 1 || rows[0]["alternative"] != nil {
		t.Errorf("rows %v, want 1 with no alternative", rows)
	}
}

// A guard word that reads as the start of the line of another guard does not
// take the entry of that guard.
func TestS5W2GuardWordOfAnotherLine(t *testing.T) {
	e := s5Setup(t, "")
	for i, guard := range []string{"a\vblocks\vhere:\vx", "a", "ab"} {
		e.exec(`INSERT INTO guard_blocks (tool_use_id, project_id, tool, guard, reason, shape, sid, ts)
			VALUES (?, ?, 'Bash', ?, ?, 'deploy', ?, ?)`, "toolu_"+string(rune('1'+i)), e.project, guard, "reason", s5Sid, s5Now)
	}
	key := e.rows("SELECT p.project_key FROM projects p JOIN chat_projects c ON c.project_id = p.id")
	lines := func() (out []string) {
		for _, r := range f28Rows(t, store.Path(e.home, key[0]["project_key"].(string)),
			"SELECT text, rev FROM entries WHERE origin = 'guard' ORDER BY text") {
			if r["rev"] != int64(1) {
				t.Errorf("rev %v of %v", r["rev"], r["text"])
			}
			out = append(out, r["text"].(string))
		}
		return out
	}
	want := []string{"Guard a blocks here: reason (e.g. deploy)", "Guard a_blocks_here:_x blocks here: reason (e.g. deploy)",
		"Guard ab blocks here: reason (e.g. deploy)"}
	for range 2 {
		e.exec("DELETE FROM jobs")
		e.exec(`INSERT INTO jobs (id, type, project_id, trigger, status, pid, attempts, created_at, lease_until)
			VALUES ('j', 'guard_line', ?, '["guard_block"]', 'running', ?, 1, ?, ?)`, e.project, os.Getpid(), s5Now, s5Now)
		db, err := store.OpenWrite(store.Path(e.home, "common"))
		if err != nil {
			t.Fatal(err)
		}
		err = e.scanApp(nil).work(db, &job{id: "j", typ: "guard_line", pid: os.Getpid(), attempts: 1})
		db.Close()
		if got := lines(); err != nil || !slices.Equal(got, want) {
			t.Fatalf("error %v, lines %q", err, got)
		}
	}
}

// A prompt queues no scan job for a transcript that the scan does not read: it
// gets no cursor, so each later prompt would queue one again.
func TestS5W2PromptScanOfAFileThatIsNotRead(t *testing.T) {
	for name, path := range map[string]func(e s5Env) string{
		"other name": func(e s5Env) string { return filepath.Join(filepath.Dir(e.transcript), "other.jsonl") },
		"outside":    func(e s5Env) string { return filepath.Join(e.home, filepath.Base(e.transcript)) },
	} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			e.exec("DELETE FROM jobs")
			e.write(e.transcript, e.read(e.transcript)+strings.Repeat(" ", 70000)+"\n", 0o600)
			e.write(path(e), e.read(e.transcript), 0o600)
			own := e.transcript
			e.transcript = path(e)
			e.hook("prompt", "UserPromptSubmit")
			if got := e.scans(); got != 0 {
				t.Errorf("%d scan jobs, want 0", got)
			}
			e.transcript = own
			e.hook("prompt", "UserPromptSubmit")
			if got := e.scans(); got != 1 {
				t.Errorf("%d scan jobs of the own file, want 1", got)
			}
		})
	}
}

// A scan job reads the subagent files of each session of the chain (A14).
func TestS5W2SubagentFilesOfTheChain(t *testing.T) {
	e := s5Setup(t, "")
	const sid = "0a0a0a0a-1111-4222-8333-444444444444"
	dir := filepath.Dir(e.transcript)
	e.exec("CREATE TEMP TABLE s AS SELECT * FROM sessions; UPDATE s SET sid = '" + sid + "', transcript = '" +
		filepath.Join(dir, sid+".jsonl") + "' WHERE sid = '" + s5Sid + "'; INSERT INTO sessions SELECT * FROM s")
	e.write(filepath.Join(dir, sid+".jsonl"), "", 0o600)
	for id, session := range map[string]string{"t1": s5Sid, "t2": sid} {
		sub := filepath.Join(dir, session, "subagents")
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		e.write(filepath.Join(sub, "agent-a.jsonl"), s5Pair(id, "git commit -m x", "ok", false), 0o600)
	}
	e.runWork("scan", false)
	e.want(e.rows("SELECT tool_use_id, sid FROM key_moments ORDER BY tool_use_id"),
		map[string]any{"tool_use_id": "t1", "sid": s5Sid}, map[string]any{"tool_use_id": "t2", "sid": sid})
}
