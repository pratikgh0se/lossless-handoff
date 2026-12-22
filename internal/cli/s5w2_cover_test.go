package cli

import (
	"os"
	"strings"
	"testing"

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
