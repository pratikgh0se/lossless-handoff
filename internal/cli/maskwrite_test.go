package cli

// I6: delivery does not mask, so each writer must mask a secret before it stores
// it. These tests hold that for the import of the 0.25 ledgers, the import of new
// and changed lines, and the distiller.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// i6Secret is a made-up secret of one of 4 kinds of B.1. Each n gives another
// body. The source holds each prefix in 2 parts, so that no scanner takes this
// file for a leak.
func i6Secret(n int) string {
	body := fmt.Sprintf("ZQ%02dWX8YK3LM5N%02d", n, n) // 16 chars, as an AWS key needs
	switch n % 4 {
	case 0:
		return "AK" + "IA" + body
	case 1:
		return "gh" + "p_" + body + "PR46"
	case 2:
		return "sk-" + "ant-" + body
	}
	return "sk_" + "live_" + body
}

// i6Check fails for each secret 1 to count that data holds. It looks for the
// body in any letter case, so that a token list or a search index counts too.
func i6Check(t *testing.T, where string, data []byte, count int) {
	t.Helper()
	low := bytes.ToLower(data)
	for n := 1; n <= count; n++ {
		if bytes.Contains(low, []byte(strings.ToLower(fmt.Sprintf("ZQ%02dWX8YK3LM5N%02d", n, n)))) {
			t.Errorf("secret %d (%s) is in %s", n, i6Secret(n)[:4], where)
		}
	}
}

// i6Columns reads every column of every table of one database. It returns all
// the text that it read.
func i6Columns(t *testing.T, path string, count int) string {
	t.Helper()
	var all strings.Builder
	cols := f28Rows(t, path, `SELECT m.name AS tbl, p.name AS col FROM sqlite_master m, pragma_table_info(m.name) p
		WHERE m.type IN ('table', 'view')`)
	if len(cols) == 0 {
		t.Fatalf("no column in %s", path)
	}
	for _, c := range cols {
		q := fmt.Sprintf(`SELECT "%s" AS v FROM "%s" WHERE typeof("%s") = 'text'`, c["col"], c["tbl"], c["col"])
		for _, r := range f28Rows(t, path, q) {
			v := fmt.Sprint(r["v"])
			i6Check(t, fmt.Sprintf("%s: %s.%s", filepath.Base(path), c["tbl"], c["col"]), []byte(v), count)
			all.WriteString(v + "\n")
		}
	}
	return all.String()
}

// i6Stores checks every database and every file under home. It returns the text
// of all database columns.
//
// Two backups are left out: backups/*.tar (the 0.25 folder with the user's own
// ledgers) and backups/*.settings.json (the user's own settings.json). Both are
// exact copies, so they hold the user's own text by design.
func i6Stores(t *testing.T, home string, count int) string {
	t.Helper()
	var columns strings.Builder
	dbs := 0
	err := filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		if filepath.Dir(path) == filepath.Join(home, "backups") &&
			(strings.HasSuffix(path, ".tar") || strings.HasSuffix(path, ".settings.json")) {
			return nil
		}
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) { // a database journal can go away
			return nil
		} else if err != nil {
			return err
		}
		rel, _ := filepath.Rel(home, path)
		i6Check(t, rel, data, count)
		if bytes.HasPrefix(data, []byte("SQLite format 3\x00")) {
			dbs++
			columns.WriteString(i6Columns(t, path, count))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if dbs < 2 { // the common file and the project file
		t.Fatalf("%d databases under %s", dbs, home)
	}
	return columns.String()
}

// i6Long makes a text longer than 300 bytes, so that the raw line is kept too.
var i6Long = strings.Repeat(" word", 70)

// i6Ledger is one line of each form, with the secrets first+0 to first+11 and
// the D numbers num to num+4. The last line is one that G1 does not parse.
func i6Ledger(num, first int) []string {
	s := func(i int) string { return i6Secret(first + i) }
	return []string{
		fmt.Sprintf(`- D%d [2026-11-01] [decision] use %s here | why: it is %s | user: "please use %s today"`,
			num, s(0), s(1), s(2)),
		fmt.Sprintf("- D%d [2026-11-01] [rule] keep %s safe%s | why: or %s leaks", num+1, s(3), i6Long, s(4)),
		fmt.Sprintf(`- D%d [2026-11-01] SUPERSEDED by D%d [2026-11-02]: old %s | because: %s | user: "drop %s now"`,
			num+2, num, s(5), s(6), s(7)),
		fmt.Sprintf("- D%d [2026-11-01] RESOLVED [2026-11-02]: done with %s | was: we set %s", num+3, s(8), s(9)),
		fmt.Sprintf("- D%d [2026-11-01] [task] rotate %s", num+4, s(10)),
		fmt.Sprintf("a note that has no form, with %s", s(11)),
	}
}

// i6Redacted checks that the stores hold the masked form of each of the 4 kinds,
// so that the checks did read the stored text.
func i6Redacted(t *testing.T, columns string) {
	t.Helper()
	for _, kind := range []string{"aws", "github", "anthropic", "stripe"} {
		if !strings.Contains(columns, "[REDACTED:"+kind+"]") {
			t.Errorf("no [REDACTED:%s] in the stores", kind)
		}
	}
}

func TestI6_TheImportStoresNoSecret(t *testing.T) {
	e := f28Setup(t)
	s9Ledger(t, "r-key", e.root, i6Ledger(1, 1)...)
	code, planOut := f28Pa("migrate", "plan")
	if code != 0 {
		t.Fatalf("plan: exit %d %s", code, planOut)
	}
	_, ledgers := s9Apply(t)
	if l := ledgers[0]; l["imported"] != 5.0 || l["unparsed"] != 1.0 || l["cut"] != 1.0 {
		t.Fatalf("ledger %v", l)
	}
	i6Check(t, "the output", []byte(planOut+s5JSON(ledgers)), 12)
	i6Redacted(t, i6Stores(t, e.home, 12))
	path, _ := s9File(t, e)
	if rows := f28Rows(t, path, "SELECT 1 FROM import_lines"); len(rows) != 1 {
		t.Fatalf("raw lines %v, want the one of the cut line", rows)
	}
}

// The delta stores new lines and changed lines: one whose text changed and one
// that became resolved.
func TestI6_TheDeltaStoresNoSecret(t *testing.T) {
	e, path, _ := dSetup(t, s9Line(1, "one"), s9Line(2, "two"))
	changed := []string{
		fmt.Sprintf(`- D1 [2026-11-01] [decision] one with %s%s | why: %s | user: "take %s for it"`,
			i6Secret(13), i6Long, i6Secret(14), i6Secret(15)),
		fmt.Sprintf("- D2 [2026-11-01] RESOLVED [2026-11-02]: two by %s | was: then %s", i6Secret(16), i6Secret(17)),
	}
	s9Ledger(t, "r-key", e.root, append(changed, i6Ledger(3, 1)...)...)
	code, got, raw := dDelta(t)
	if code != 0 || got.Ledgers[0].Imported != 5 || got.Ledgers[0].Unparsed != 1 || got.Changed != 0 {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	i6Check(t, "the output", []byte(raw), 17)
	i6Redacted(t, i6Stores(t, e.home, 17))
	// Both changed lines were applied, and their raw lines are kept.
	rows := f28Rows(t, path, "SELECT raw FROM import_lines WHERE raw LIKE '- D1 %' OR raw LIKE '- D2 %'")
	if len(rows) != 2 {
		t.Fatalf("raw lines of the changed lines: %v", rows)
	}
}

func TestI6_TheDistillerStoresNoSecret(t *testing.T) {
	e := s5Setup(t, "")
	text, why, quote := i6Secret(1), i6Secret(2), i6Secret(3)
	words := "always upload the release with " + quote + " from now on"

	// A second owner message, with the secret that the model quotes.
	f, err := os.OpenFile(e.transcript, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(s5JSON(map[string]any{"type": "user", "uuid": "u2", "sessionId": s5Sid, "timestamp": s5Now,
		"cwd": e.root, "promptId": "p2", "entrypoint": "cli", "promptSource": "typed",
		"origin":  map[string]any{"kind": "human"},
		"message": map[string]any{"role": "user", "content": words}}) + "\n")
	if err != nil || f.Close() != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(e.stub, "hook2.json")
	e.write(hook, s5JSON(map[string]any{"session_id": s5Sid, "transcript_path": e.transcript, "cwd": e.root,
		"hook_event_name": "UserPromptSubmit", "prompt": words, "prompt_id": "p2"}), 0o600)
	in, err := os.Open(hook)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = in
	f28Pa("hook", "prompt")
	os.Stdin = old
	in.Close()

	line := func(kind, text, why, quote, seg string) string {
		return s5JSON(map[string]any{"kind": kind, "text": text, "why": why, "quote": quote,
			"seg": seg, "priority": "important", "scope": "project"})
	}
	e.run(
		// Stored: the quote is in the owner message, which is segment 8.
		line("decision", "Upload the release with "+text, "The owner gave "+why, "upload the release with "+quote, "S8"),
		// Stored with no quote.
		line("task", "Rotate "+i6Secret(4), "It is "+i6Secret(5), "", "S1"),
		// Refused: no owner message holds the quote. Only the log gets this line.
		line("rule", "Never print "+i6Secret(6), "See "+i6Secret(7), "never print "+i6Secret(8), "S1"),
		// Invalid lines.
		line("note", "A note on "+i6Secret(9), "", "", "S1"),
		`{"kind":"task","text":"`+i6Secret(10),
	)
	got := f28Rows(t, e.db, "SELECT e.kind, s.verified FROM entries e LEFT JOIN sources s ON s.entry_id = e.id ORDER BY e.num")
	want := `[{"kind":"decision","verified":1},{"kind":"task","verified":null}]`
	if data, _ := json.Marshal(got); string(data) != want {
		t.Errorf("entries %s, want %s", data, want) // go on, to name each leak
	}
	columns := i6Stores(t, e.home, 10)
	for _, masked := range []string{"Upload the release with [REDACTED:github]", "The owner gave [REDACTED:anthropic]",
		"upload the release with [REDACTED:stripe]"} {
		if !strings.Contains(columns, masked) {
			t.Errorf("the stores do not hold %q", masked)
		}
	}
	// The job row and the common file are among the checked databases.
	if jobs := e.rows("SELECT status FROM jobs"); len(jobs) != 1 {
		t.Fatalf("jobs %v", jobs)
	}
	if _, err := os.Stat(store.Path(e.home, "common")); err != nil {
		t.Fatal(err)
	}
}
