package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	pa15Text = "Run the smoke test before each release"
	// The owner typed these words in the transcript of s5Setup (s5Owner).
	pa15Quote = "run the smoke test before each release"
)

// pa15State is all of one entry that a save must leave alone.
func pa15State(t *testing.T, db, id string) []map[string]any {
	t.Helper()
	return append(f28Rows(t, db, "SELECT * FROM entries WHERE id = '"+id+"'"),
		f28Rows(t, db, "SELECT * FROM sources WHERE entry_id = '"+id+"'")...)
}

// pa15Common writes an imported task into the common file.
func pa15Common(t *testing.T, e s5Env) (db, id string) {
	t.Helper()
	db, id = store.Path(e.home, "common"), "ALL-D7"
	e.exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold, trust,
		origin, imported_unverified, created_at, changed_at, changed_chain, content_hash)
		VALUES (?, 1, 7, 'task', ?, 'old ledger', 'run smoke test before each release', 0, 'important', 'active', 0,
		'imported', 'migration', 1, ?, ?, 'other', ?)`, id, pa15Text, s5Now, s5Now, id)
	return db, id
}

// pa15Save runs one pa save of the entry text and gives the result object.
func pa15Save(t *testing.T, id, quote string) (reason any) {
	t.Helper()
	args := []string{"save", "--kind", "task", "--text", pa15Text, "--why", "owner"}
	if quote != "" {
		args = append(args, "--quote", quote)
	}
	code, out := f28Pa(args...)
	var res struct {
		Status, ID string
		Reason     any
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != 0 || res.Status != "duplicate" || res.ID != id {
		t.Fatalf("save: exit %d %s", code, out)
	}
	return res.Reason
}

func TestR_pa_15_SaveKeepsTheImportMark(t *testing.T) {
	quotes := map[string]string{"verified": pa15Quote, "unverified": "these words were never typed", "none": ""}
	for name, quote := range quotes {
		for _, common := range []bool{false, true} {
			t.Run(name+map[bool]string{false: " project file", true: " common file"}[common], func(t *testing.T) {
				e := s5Setup(t, "")
				t.Setenv("CLAUDE_CODE_SESSION_ID", s5Sid)
				var db, id string
				if common {
					db, id = pa15Common(t, e)
				} else {
					id = if5Seed(t, e, if5Entry{1, "task", pa15Text, "important", "active", "migration", nil})
					db = e.db
				}
				before := pa15State(t, db, id)
				if reason := pa15Save(t, id, quote); reason != "import_review_needed" {
					t.Errorf("reason %v", reason)
				}
				if after := pa15State(t, db, id); !reflect.DeepEqual(after, before) {
					t.Errorf("changed: %v, before %v", after, before)
				}
				if line := if5Start(t, e, id); !strings.Contains(line, if5Mark) {
					t.Errorf("no mark: %q", line)
				}
			})
		}
	}
}

// An entry that the owner acted on has no mark: no reason, and no change.
func TestR_pa_15_ActedEntryHasNoReason(t *testing.T) {
	e := s5Setup(t, "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", s5Sid)
	id := if5Seed(t, e, if5Entry{1, "task", pa15Text, "important", "active", "migration", s5Sid + ":u1"})
	before := pa15State(t, e.db, id)
	if reason := pa15Save(t, id, pa15Quote); reason != nil {
		t.Errorf("reason %v", reason)
	}
	if after := pa15State(t, e.db, id); !reflect.DeepEqual(after, before) {
		t.Errorf("changed: %v, before %v", after, before)
	}
}

func TestR_pa_15_DistillerRepeatKeepsTheImportMark(t *testing.T) {
	e := s5Setup(t, "")
	id := if5Seed(t, e, if5Entry{1, "task", pa15Text, "important", "active", "migration", nil})
	before := pa15State(t, e.db, id)
	e.run(s5Line("task", pa15Text, pa15Quote))
	logs, err := filepath.Glob(filepath.Join(e.home, "logs", "*"))
	if err != nil {
		t.Fatal(err)
	}
	var all []byte
	for _, f := range logs {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, data...)
	}
	if !strings.Contains(string(all), `"status":"duplicate"`) {
		t.Fatalf("the line was not a duplicate: %s", all)
	}
	if after := pa15State(t, e.db, id); !reflect.DeepEqual(after, before) {
		t.Errorf("changed: %v, before %v", after, before)
	}
}
