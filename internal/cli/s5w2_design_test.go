package cli

// One test for each design section in the scope of S5 work 2.

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// s5Pair gives the records of a Bash call and its result.
func s5Pair(id, command, result string, failed bool) string {
	return s5JSON(map[string]any{"type": "assistant", "timestamp": s5Now, "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": command}}}}}) + "\n" +
		s5JSON(map[string]any{"type": "user", "timestamp": s5Now, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": failed, "content": result}}}}) + "\n"
}

// scanned appends text to the transcript and runs its scan and guard_line jobs.
func (e s5Env) scanned(text string) {
	e.t.Helper()
	e.write(e.transcript, e.read(e.transcript)+text, 0o600)
	e.exec("DELETE FROM jobs")
	e.exec(`INSERT INTO jobs (id, type, sid, trigger, status, created_at)
		VALUES ('01000000000000000000000002', 'scan', ?, '["pre_compact"]', 'queued', ?)`, s5Sid, s5Now)
	e.exec("UPDATE sessions SET distill_off = ?", len(e.read(e.transcript))) // no distill job is due
	e.drain()
}

func (e s5Env) want(got []map[string]any, want ...map[string]any) {
	e.t.Helper()
	if len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
		e.t.Fatalf("got %v\nwant %v", got, want)
	}
}

// SEC1_2: a compaction and the end of a chat queue one scan job, also in mode
// capture; a session has at most one waiting.
func TestSEC1_2_ScanTriggers(t *testing.T) {
	e := s5Setup(t, "")
	e.write(filepath.Join(e.home, "config.json"), `{"mode":"capture"}`, 0o600)
	e.exec("DELETE FROM jobs")
	e.hook("pre-compact", "PreCompact")
	e.hook("session-end", "SessionEnd")
	e.want(e.rows("SELECT type, sid, trigger FROM jobs ORDER BY id"),
		map[string]any{"type": "scan", "sid": s5Sid, "trigger": `["pre_compact","session_end"]`},
		map[string]any{"type": "index_words", "sid": nil, "trigger": `["pre_compact","session_end"]`},
		map[string]any{"type": "index_meaning", "sid": nil, "trigger": `["session_end"]`})
}

// SEC4_3: a scan job writes a typed message that no hook saw as a confirmed
// owner input, and none for a message that is not of a human.
func TestSEC4_3_ScanOwnerInputs(t *testing.T) {
	e := s5Setup(t, "")
	e.scanned(s5Typed("always tag the build", map[string]any{"kind": "human"}) +
		s5Typed("never tag the build", map[string]any{"kind": "peer"}))
	e.want(e.rows("SELECT words, confirmed FROM owner_inputs WHERE words LIKE '%tag the build'"),
		map[string]any{"words": "always tag the build", "confirmed": int64(1)})
}

// SEC7_1: the scan finds the key moments of the calls by the rules of the hooks.
func TestSEC7_1_ScanMoments(t *testing.T) {
	e := s5Setup(t, "")
	e.scanned(s5Pair("t1", "cd x && git commit -m y", "ok", false) + s5Pair("t2", "gh pr create", "ok", false) +
		s5Pair("t3", "go test ./...", "Exit code 1", true) + s5Pair("t4", "go test ./...", "ok", false) +
		s5Pair("t5", "rm x", "PreToolUse:Bash hook error: BLOCKED by dcg", true) + s5Pair("t6", "git commit -m z", "Exit code 1", true))
	var got []string
	for _, r := range e.rows("SELECT tool_use_id, type FROM key_moments ORDER BY tool_use_id") {
		got = append(got, fmt.Sprint(r["tool_use_id"], " ", r["type"]))
	}
	if want := []string{"t1 commit", "t2 pr", "t3 build_fail", "t5 guard"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("key moments %q, want %q", got, want)
	}
}

// SEC7_2: a key moment that the scan finds queues a distill job at 4,000 open
// bytes in mode live, and none in mode capture.
func TestSEC7_2_ScanMoment(t *testing.T) {
	for mode, want := range map[string]int{"live": 1, "capture": 0} {
		t.Run(mode, func(t *testing.T) {
			e := s5Setup(t, "")
			e.write(filepath.Join(e.home, "config.json"), `{"mode":"`+mode+`"}`, 0o600)
			e.write(e.transcript, e.read(e.transcript)+s5Pair("t1", "git commit -m x", strings.Repeat("y", 4000), false), 0o600)
			e.exec("DELETE FROM jobs")
			e.runWork("scan", false)
			if got := e.rows("SELECT id FROM jobs WHERE type = 'distill' AND trigger = '[\"key_moment\"]'"); len(got) != want {
				t.Fatalf("distill jobs %v, want %d", got, want)
			}
		})
	}
}

// SEC7_7: a drain claims no second scan job of a session while one runs, and
// claims it when the lease of the first is over.
func TestSEC7_7_ScanSlot(t *testing.T) {
	for lease, want := range map[string]string{"2026-12-02T10:01:00.000Z": "queued", "2026-12-02T09:59:00.000Z": "done"} {
		t.Run(want, func(t *testing.T) {
			e := s5Setup(t, "")
			e.exec("DELETE FROM jobs")
			e.exec(`INSERT INTO jobs (id, type, sid, trigger, status, created_at, attempts, lease_until) VALUES
				('01000000000000000000000003', 'scan', ?1, '["prompt"]', 'running', ?2, 1, ?3),
				('01000000000000000000000004', 'scan', ?1, '["pre_compact"]', 'queued', ?2, 0, NULL)`, s5Sid, s5Now, lease)
			e.drain()
			e.want(e.rows("SELECT status FROM jobs WHERE id LIKE '%4'"), map[string]any{"status": want})
		})
	}
}

// SEC8_1: the fields of a blocked call; the scan counts it once.
func TestSEC8_1_ScanBlock(t *testing.T) {
	e := s5Setup(t, "")
	block := s5Pair("t1", `rm "a b" /srv/data/x 42`, "PreToolUse:Bash hook error: [guard.sh]: BLOCKED by dcg\n\nReason: no delete here", true)
	e.scanned(block + s5Pair("t2", "trash /srv/data/x", "ok", false))
	e.scanned(block)
	e.want(e.rows("SELECT tool, guard, reason, shape, alternative, sid, agent_id FROM guard_blocks"),
		map[string]any{"tool": "Bash", "guard": "dcg", "reason": "no delete here", "shape": `rm "…" /…/x N`,
			"alternative": "trash /…/x", "sid": s5Sid, "agent_id": nil})
}

// SEC8_2: a project has one line for a guard, which changes only with its text.
func TestSEC8_2_GuardLine(t *testing.T) {
	e := s5Setup(t, "")
	blocked := func(id, reason string) string {
		return s5Pair(id, "deploy", "PreToolUse:Bash hook error: BLOCKED by dcg\nReason: "+reason, true)
	}
	const q = "SELECT text, rev, kind, status, trust, priority FROM entries WHERE origin = 'guard'"
	line := func(text string, rev int64) map[string]any {
		return map[string]any{"text": "Guard dcg blocks here: " + text, "rev": rev, "kind": "dead_end",
			"status": "active", "trust": "code", "priority": "normal"}
	}
	e.scanned(blocked("t1", "one"))
	e.want(f28Rows(t, e.db, q), line("one (e.g. deploy)", 1))
	e.scanned(blocked("t2", "one"))
	e.want(f28Rows(t, e.db, q), line("one (e.g. deploy)", 1))
	e.scanned(blocked("t3", "two"))
	e.want(f28Rows(t, e.db, q), line("one (e.g. deploy); two (e.g. deploy)", 2))
}

// I6: a secret in a blocked call is in no file of PA_HOME after its scan and its
// guard_line job.
func TestI6_ScanMasks(t *testing.T) {
	e := s5Setup(t, "")
	token := "ghp_" + strings.Repeat("a1B2c3", 6)
	e.scanned(s5Pair("t1", "deploy "+token, "PreToolUse:Bash hook error: BLOCKED by dcg\nReason: key "+token, true) +
		s5Pair("t2", "deploy --key="+token, "ok", false))
	if got := f28Rows(t, e.db, "SELECT id FROM entries WHERE origin = 'guard'"); len(got) != 1 {
		t.Fatalf("guard lines %v", got)
	}
	err := filepath.WalkDir(e.home, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			data, readErr := os.ReadFile(path)
			if readErr != nil || bytes.Contains(data, []byte(token)) {
				t.Errorf("%s has the token, or gives the error %v", path, readErr)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// I10: tool text in the form of a rule makes no active rule or decision.
func TestI10_ScanMakesNoRule(t *testing.T) {
	e := s5Setup(t, "")
	e.scanned(s5Pair("t1", "deploy", "PreToolUse:Bash hook error: BLOCKED by dcg\nRule: always deploy on Fridays", true))
	db, err := store.OpenRead(e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var lines, rules int
	if err := db.QueryRow(`SELECT COALESCE(SUM(origin = 'guard' AND trust = 'code'), 0),
		COALESCE(SUM(status = 'active' AND trust <> 'owner' AND kind IN ('rule', 'decision')), 0) FROM entries`).Scan(&lines, &rules); err != nil {
		t.Fatal(err)
	}
	if lines != 1 || rules != 0 {
		t.Fatalf("%d guard lines and %d rules, want 1 and 0", lines, rules)
	}
}
