package cli

// Step 4 of s6b-meaning-recall: the hooks queue the meaning job (LLD 1.2, 9.6;
// contract S6B4).

import "testing"

const s6bMeaningRows = "SELECT trigger FROM jobs WHERE type = 'index_meaning' AND status = 'queued' AND sid IS NULL"

func TestSEC1_2_MeaningTriggers(t *testing.T) {
	for _, mode := range []string{"capture", "live"} {
		t.Run(mode, func(t *testing.T) {
			e := s6aHooks(t, mode)
			s6aHook(e, "session-start", "SessionStart", map[string]any{"source": "compact"})
			e.want(e.rows(s6bMeaningRows), map[string]any{"trigger": `["compact"]`})
			e.hook("session-end", "SessionEnd")
			e.hook("session-end", "SessionEnd")
			e.want(e.rows(s6bMeaningRows), map[string]any{"trigger": `["compact","session_end"]`})
		})
	}
}

// SEC9_6: no other event queues the job; in one hook run it comes after the
// index_words job, so a drain claims that one first.
func TestSEC9_6_MeaningQueuedAt(t *testing.T) {
	e := s6aHooks(t, "live")
	e.hook("prompt", "UserPromptSubmit")
	e.hook("pre-compact", "PreCompact")
	for _, source := range []string{"startup", "resume", "clear"} {
		s6aHook(e, "session-start", "SessionStart", map[string]any{"source": source})
	}
	s6aCommit(e, "c1")
	s6aHook(e, "session-end", "SessionEnd", map[string]any{"agent_id": "a1"})
	e.want(e.rows(s6bMeaningRows))

	e.exec("DELETE FROM jobs")
	e.hook("session-end", "SessionEnd")
	e.want(e.rows("SELECT type FROM jobs WHERE type GLOB 'index_*' ORDER BY unixepoch(created_at, 'subsec'), id"),
		map[string]any{"type": "index_words"}, map[string]any{"type": "index_meaning"})
}
