package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func TestR_pa_7_QuestionNamesTheMdFileOfTheProject(t *testing.T) {
	for _, c := range []struct{ name, row, column, want string }{
		{name: "row", row: "CLAUDE.md", want: "CLAUDE.md"},
		{name: "row before md_file", row: localMD, column: "CLAUDE.md", want: localMD},
		{name: "no row", want: localMD},
		{name: "md_file and no row", column: "CLAUDE.md", want: "CLAUDE.md"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, root := afterFixture(t)
			if c.row != "" {
				mdExec(t, home, "INSERT INTO md_files (path, project_id, synced_at, state) VALUES (?, 2, 'then', 'ok')",
					filepath.Join(root, c.row))
			}
			if c.column != "" {
				mdExec(t, home, "UPDATE projects SET md_file = ? WHERE id = 2", c.column)
			}
			var out, errs strings.Builder
			code := Run([]string{"save", "--kind", "task", "--project", "AB", "--priority", "critical",
				"--text", "check the build"}, &out, &errs)
			if want := "section of " + c.want + " for every chat"; code != 0 || !strings.Contains(out.String(), want) {
				t.Fatalf("exit %d, want %q: %s%s", code, want, out.String(), errs.String())
			}
		})
	}
}

func TestR_pa_7_NoCriticalOptionForUnsafeText(t *testing.T) {
	critical, both := []string{"critical"}, []string{"critical", "all"}
	for _, c := range []struct {
		name, text, why string
		reasons, want   []string
	}{
		{"text", "ask @bob", "", critical, []string{"Save as important", "Do not save"}},
		{"why", "ask him", "see @notes", critical, []string{"Save as important", "Do not save"}},
		{"all projects", "ask @bob", "", both, []string{"All projects, important", "Do not save"}},
		// Each half is safe in a line of its own; the built line pairs the backticks.
		{"built line", "a ` b", "`run @x`", critical, []string{"Save as important", "Do not save"}},
		{"backticks", "ask `@bob`", "", critical, []string{"Save as critical", "Save as important", "Do not save"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := questionParts{id: "AB-D1", name: "ab", md: localMD, text: c.text, why: c.why}
			text, options, strict := p.build(c.reasons, "00000000")
			if !slices.Equal(options, c.want) || !strict {
				t.Errorf("options %q, strict %v", options, strict)
			}
			safe := len(c.want) == 3
			if strings.Contains(text, "cannot be critical") == safe || !strings.Contains(text, `"`+c.text+`"`) {
				t.Errorf("text %q", text)
			}
		})
	}
}

// unsafeQuestion is the stored question of the one entry of a store file.
func unsafeQuestion(t *testing.T, path, entry string) (text, options string) {
	t.Helper()
	rows, err := query(path, "SELECT text, options FROM questions WHERE entry_id = ?", entry)
	if err != nil || len(rows) != 1 {
		t.Fatalf("questions of %s: %v %v", entry, rows, err)
	}
	return rowText(rows[0])("text"), rowText(rows[0])("options")
}

func wantNoCritical(t *testing.T, path, entry string) {
	t.Helper()
	text, options := unsafeQuestion(t, path, entry)
	if options != `["Save as important","Do not save"]` || !strings.Contains(text, "It cannot be critical") {
		t.Errorf("options %s, text %q", options, text)
	}
}

func TestR_pa_63_DistillerQuestionHasNoCriticalOption(t *testing.T) {
	home, _ := afterFixture(t)
	mdExec(t, home, "INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('c', 2, 'primary', 'link', 'then')")
	mdExec(t, home, `INSERT INTO jobs (id, type, sid, trigger, status, pid, attempts, created_at)
		VALUES ('j', 'distill', 's', '[]', 'running', 1, 1, 'then')`)
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &app{home: home, now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), files: []string{store.Path(home, "common"), store.Path(home, "ab")},
		logEvent: func(string, map[string]any) {}}
	line := resultLine{Kind: "task", Text: "ask @bob about the build", Priority: "critical"}
	if err := a.distillSave(db, &job{id: "j", sid: "s", pid: 1, attempts: 1}, piece{}, line); err != nil {
		t.Fatal(err)
	}
	wantNoCritical(t, store.Path(home, "ab"), "AB-D2")
}

func TestR_pa_63_NightlyQuestionHasNoCriticalOption(t *testing.T) {
	home, _ := mdFixture(t)
	abExec(t, home, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, hold, trust,
		origin, created_at, changed_at, changed_chain, content_hash) VALUES ('AB-D2', 2, 2, 'task', 'ask @bob', '', 0,
		'critical', 'proposed', 1, 'claude', 'distiller', 'then', 'then', 'distiller', 'h')`)
	mdRun(t, "nightly", "--no-backup")
	wantNoCritical(t, store.Path(home, "ab"), "AB-D2")
}
