package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const if5Mark = " [imported, not reviewed]"

// if5Entry is a row that a test puts into the project file of e.
type if5Entry struct {
	num                                  int
	kind, text, priority, status, origin string
	source                               any // status_source
}

// if5Seed writes the row, imported_unverified 1, and gives its full id.
func if5Seed(t *testing.T, e s5Env, x if5Entry) string {
	t.Helper()
	p := e.rows(fmt.Sprintf("SELECT prefix, project_key FROM projects WHERE id = %v", e.project))[0]
	id := fmt.Sprintf("%v-D%d", p["prefix"], x.num)
	// The project file is made at the first write to it.
	db, err := store.OpenProject(e.home, store.Project{ID: e.project.(int64), Prefix: p["prefix"].(string), Key: p["project_key"].(string)})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, imported_unverified, status_source, created_at, changed_at, changed_chain, content_hash)
		VALUES (?, ?, ?, ?, ?, 'old ledger', ?, 0, ?, ?, 0, 'imported', ?, 1, ?, ?, ?, 'other', ?)`,
		id, e.project, x.num, x.kind, x.text, strings.Join(textrules.Tokens(x.text), " "), x.priority, x.status,
		x.origin, x.source, s5Now, s5Now, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// if5Hook runs one hook and gives the text of the block that it prints.
func if5Hook(t *testing.T, e s5Env, event, name string) string {
	t.Helper()
	path := filepath.Join(e.stub, "hook.json")
	e.write(path, s5JSON(map[string]any{"session_id": s5Sid, "transcript_path": e.transcript, "cwd": e.root,
		"hook_event_name": name, "source": "startup", "prompt": s5Owner, "prompt_id": "p1"}), 0o600)
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = old; in.Close() }()
	_, out := f28Pa("hook", event)
	var got struct {
		Specific struct {
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if out != "" {
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("hook output %q: %v", out, err)
		}
	}
	return got.Specific.Context
}

// if5Line is the line of the block that starts with "- id ", "" with none.
func if5Line(block, id string) string {
	for _, line := range strings.Split(block, "\n") {
		if strings.HasPrefix(line, "- "+id+" ") {
			return line
		}
	}
	return ""
}

// if5Start is the line of id in a new start block.
func if5Start(t *testing.T, e s5Env, id string) string {
	t.Helper()
	line := if5Line(if5Hook(t, e, "session-start", "SessionStart"), id)
	if line == "" {
		t.Fatalf("no start line of %s", id)
	}
	return line
}

// An imported entry that the owner did not act on carries the mark at its end.
func TestSEC5_2_ImportMark(t *testing.T) {
	e := s5Setup(t, "")
	plain := if5Seed(t, e, if5Entry{1, "rule", "Keep the port open", "important", "active", "migration", nil})
	byImport := if5Seed(t, e, if5Entry{2, "rule", "Write short notes", "important", "active", "migration", "import:x"})
	proposed := if5Seed(t, e, if5Entry{3, "rule", "Sign every tag", "important", "proposed", "migration", nil})
	saved := if5Seed(t, e, if5Entry{4, "rule", "Read the changelog", "important", "active", "pa_save", nil})
	block := if5Hook(t, e, "session-start", "SessionStart")
	for id, end := range map[string]string{plain: "open" + if5Mark, byImport: "notes" + if5Mark,
		proposed: " (proposed)" + if5Mark, saved: "changelog"} {
		if line := if5Line(block, id); !strings.HasSuffix(line, end) {
			t.Errorf("%s: line %q does not end with %q", id, line, end)
		}
	}
}

// The per-message block carries the same mark on an entry another chat changed.
func TestSEC5_4_ImportMarkInPrompt(t *testing.T) {
	e := s5Setup(t, "")
	if5Hook(t, e, "session-start", "SessionStart")
	t.Setenv("PA_NOW", "2026-12-02T10:05:00.000Z")
	id := if5Seed(t, e, if5Entry{1, "rule", "Keep the port open", "important", "active", "migration", nil})
	db, err := store.OpenWrite(e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE entries SET changed_at = '2026-12-02T10:04:00.000Z' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	block := if5Hook(t, e, "prompt", "UserPromptSubmit")
	if line := if5Line(block, id); !strings.HasSuffix(line, if5Mark) {
		t.Fatalf("line %q in block %q", line, block)
	}
}

// An owner source id in status_source ends the mark.
func TestSEC3_1_OwnerActEndsMark(t *testing.T) {
	e := s5Setup(t, "")
	id := if5Seed(t, e, if5Entry{1, "rule", "Keep the port open", "important", "active", "migration", s5Sid + ":u1"})
	if line := if5Start(t, e, id); strings.Contains(line, if5Mark) {
		t.Fatalf("after an owner act: %q", line)
	}
}

// A repeat save ends the mark only when its quote is the owner's words.
func TestSEC4_7_VerifiedRepeatEndsMark(t *testing.T) {
	for _, c := range []struct {
		quote    string
		verified bool
	}{{"run the smoke test before each release", true}, {"these words were never typed", false}} {
		e := s5Setup(t, "")
		t.Setenv("CLAUDE_CODE_SESSION_ID", s5Sid)
		const text = "Run the smoke test before each release"
		id := if5Seed(t, e, if5Entry{1, "task", text, "important", "active", "migration", nil})
		code, out := f28Pa("save", "--kind", "task", "--text", text, "--why", "owner", "--quote", c.quote)
		if code != 0 || !strings.Contains(out, `"duplicate"`) {
			t.Fatalf("save: exit %d %s", code, out)
		}
		got := f28Rows(t, e.db, "SELECT imported_unverified AS u FROM entries")
		if marked := strings.Contains(if5Start(t, e, id), if5Mark); len(got) != 1 || (got[0]["u"] == int64(0)) != c.verified ||
			marked == c.verified {
			t.Errorf("verified %v: rows %v, mark %v", c.verified, got, marked)
		}
	}
}

// A critical entry that no CLAUDE.md delivers is in section 4 in full, with no mark.
func TestI19_CriticalInFull(t *testing.T) {
	e := s5Setup(t, "")
	text := "Never push to the release branch " + strings.Repeat("without a second review ", 8) + "at all"
	id := if5Seed(t, e, if5Entry{1, "rule", text, "critical", "active", "migration", nil})
	block := if5Hook(t, e, "session-start", "SessionStart")
	_, section, found := strings.Cut(block, "Critical (always follow):\n")
	section, _, _ = strings.Cut(section, "\n\n")
	want := "- " + id + " [rule] " + text + " | why: old ledger"
	if !found || if5Line(section, id) != want {
		t.Fatalf("section 4 %q, want line %q\nblock %q", section, want, block)
	}
	got := e.rows("SELECT form FROM deliveries WHERE item = '" + id + "'")
	if len(got) != 1 || got[0]["form"] != "full" {
		t.Fatalf("deliveries: %v", got)
	}
}
