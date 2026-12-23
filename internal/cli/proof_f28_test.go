package cli

import (
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// F28: a guard block with a malformed ts is refused, with a guard_line job waiting too.
func TestProofF28MalformedTsWithAWaitingJob(t *testing.T) {
	for name, waits := range map[string]bool{"a guard_line job waits": true, "no job waits": false} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			if waits {
				e.exec(`INSERT INTO jobs (id, type, project_id, trigger, status, created_at)
					VALUES ('g', 'guard_line', ?, '["guard_block"]', 'queued', ?)`, e.project, s5Now)
			}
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
			_, err = store.PutGuardBlock(tx, map[string]any{"tool_use_id": "toolu_1", "project_id": e.project,
				"sid": s5Sid, "ts": "not-a-time", "tool": "Bash", "guard": "dcg", "reason": "r", "shape": "s"})
			if err == nil {
				t.Error("a block with a malformed ts was accepted")
			}
		})
	}
}
