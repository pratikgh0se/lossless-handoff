package cli

import (
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// s6bSave stores a task with `pa save` in the chat of e.
func s6bSave(t *testing.T, e s5Env, text string) {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", s5Sid)
	if code, out := f28Pa("save", "--kind", "task", "--text", text); code != 0 {
		t.Fatalf("save: exit %d, %q", code, out)
	}
}

// s6bIndexed fails unless word finds one entry and the index has a row for each entry.
func s6bIndexed(t *testing.T, e s5Env, word string) {
	t.Helper()
	got := f28Rows(t, e.db, `SELECT e.text FROM entries_fts f JOIN entries e ON e.rowid = f.rowid
		WHERE entries_fts MATCH '`+word+`'`)
	if len(got) != 1 {
		t.Errorf("%s finds %v", word, got)
	}
	n := f28Rows(t, e.db, `SELECT (SELECT COUNT(*) FROM entries_fts_docsize) AS indexed,
		(SELECT COUNT(*) FROM entries) AS entries`)[0]
	if n["indexed"] != n["entries"] {
		t.Errorf("index rows %v", n)
	}
}

func s6bDropIndex(t *testing.T, e s5Env) {
	t.Helper()
	db, err := store.OpenWrite(e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("DROP TABLE entries_fts"); err != nil {
		t.Fatal(err)
	}
}

// SEC4_4: a save and a write of a guard line put their entry into the word index.
func TestSEC4_4_SaveIndexRow(t *testing.T) {
	e := s5Setup(t, "")
	s6bSave(t, e, "Rotate the staging certificate each quarter")
	s6bSave(t, e, "Measure the dashboard latency after the migration")
	s6bIndexed(t, e, "certificate")
	s6bIndexed(t, e, "dashboard")

	blocked := func(id, reason string) string {
		return s5Pair(id, "deploy", "PreToolUse:Bash hook error: BLOCKED by dcg\nReason: "+reason, true)
	}
	e.scanned(blocked("t1", "harbour"))
	s6bIndexed(t, e, "harbour")
	e.scanned(blocked("t2", "orchard") + blocked("t3", "orchard"))
	s6bIndexed(t, e, "orchard")
}

// SEC2_3: a save and a guard line make a missing table and build it for all entries.
func TestSEC2_3_MissingTable(t *testing.T) {
	e := s5Setup(t, "")
	s6bSave(t, e, "Rotate the staging certificate each quarter")
	s6bDropIndex(t, e)
	s6bSave(t, e, "Measure the dashboard latency after the migration")
	s6bIndexed(t, e, "certificate")
	s6bIndexed(t, e, "dashboard")

	s6bDropIndex(t, e)
	e.scanned(s5Pair("t1", "deploy", "PreToolUse:Bash hook error: BLOCKED by dcg\nReason: harbour", true))
	s6bIndexed(t, e, "harbour")
	s6bIndexed(t, e, "certificate")
}
