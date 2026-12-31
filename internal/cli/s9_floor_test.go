package cli

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// s9Ledger writes the ledger of key with this header root into the 0.25 folder
// of f28Setup.
func s9Ledger(t *testing.T, key, root string, lines ...string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("HOME"), ".local", "state", "claude-handoffs", "projects", key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := "# Project decisions: " + root + "\n" + strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "decisions.md"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func s9Git(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// s9Worktree adds a worktree of the repo of e.
func s9Worktree(t *testing.T, e f28Env) string {
	t.Helper()
	wt := filepath.Join(filepath.Dir(e.root), "wt")
	s9Git(t, e.root, "commit", "-q", "--allow-empty", "-m", "first")
	s9Git(t, e.root, "worktree", "add", "-q", "--detach", wt)
	return wt
}

// s9Apply plans and runs the import and gives the ledger results.
func s9Apply(t *testing.T) (sha string, ledgers []map[string]any) {
	t.Helper()
	sha = f28Plan(t)
	code, got := f28Run(t, sha)
	if code != 0 || got["status"] != "applied" {
		t.Fatalf("run: exit %d %v", code, got)
	}
	data, _ := json.Marshal(got["ledgers"])
	if err := json.Unmarshal(data, &ledgers); err != nil {
		t.Fatal(err)
	}
	return sha, ledgers
}

// s9File is the store file of the only project.
func s9File(t *testing.T, e f28Env) (path, prefix string) {
	t.Helper()
	rows := f28Rows(t, store.Path(e.home, "common"), "SELECT root, prefix, project_key FROM projects WHERE id <> 1")
	if len(rows) != 1 || rows[0]["root"] != e.root {
		t.Fatalf("projects %v, want one of %s", rows, e.root)
	}
	return store.Path(e.home, rows[0]["project_key"].(string)), rows[0]["prefix"].(string)
}

// s9State is all that an import writes into a project file.
func s9State(t *testing.T, path string) (out [][]map[string]any) {
	t.Helper()
	for _, table := range []string{"meta", "entries", "import_map", "import_seen", "sources", "links", "import_lines"} {
		out = append(out, f28Rows(t, path, "SELECT * FROM "+table+" ORDER BY 1, 2"))
	}
	return out
}

// s9Pairs lists "key old new text" of import_map.
func s9Pairs(t *testing.T, path, prefix string) (out []string) {
	t.Helper()
	for _, r := range f28Rows(t, path, `SELECT m.ledger_key, m.old_id, m.new_id, e.text FROM import_map m
		JOIN entries e ON e.id = m.new_id ORDER BY e.num`) {
		out = append(out, fmt.Sprintf("%v %v %v %v", r["ledger_key"], r["old_id"],
			strings.TrimPrefix(r["new_id"].(string), prefix+"-"), r["text"]))
	}
	return out
}

func s9Floor(t *testing.T, path string) any {
	t.Helper()
	rows := f28Rows(t, path, "SELECT v FROM meta WHERE k = 'num_floor'")
	if len(rows) == 0 {
		return nil
	}
	return rows[0]["v"]
}

// s9Common makes the folders and the common file of a PA_HOME with no import.
func s9Common(t *testing.T, e f28Env) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(e.home, "stores"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureCommon(e.home, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func s9Line(n int, text string) string {
	return fmt.Sprintf("- D%d [2026-11-01] [decision] %s | why: w", n, text)
}

func TestR_pa_124_NextNumberIsAboveEachNumberAndTheFloor(t *testing.T) {
	e := f28Setup(t)
	s9Common(t, e)
	db, err := store.OpenProject(e.home, store.Project{ID: 2, Prefix: "AB", Key: "ab"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	next := func(want string) {
		t.Helper()
		if id, _, err := store.NextEntryID(db); err != nil || id != want {
			t.Fatalf("next %s %v, want %s", id, err, want)
		}
	}
	next("AB-D1") // no import: no floor
	for _, floor := range []int{1003, 1001} {
		if err := store.RaiseFloor(db, floor); err != nil {
			t.Fatal(err)
		}
	}
	next("AB-D1004") // never lower than before
	if _, err := db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES ('AB-D2000', 2, 2000, 'task', 't', '', 't', 0,
		'normal', 'active', 0, 'code', 'guard', 'x', 'x', 'code', 'h')`); err != nil {
		t.Fatal(err)
	}
	next("AB-D2001")
	if got := s9Floor(t, store.Path(e.home, "common")); got != nil {
		t.Fatalf("common floor %v", got)
	}
}

func TestR_pa_124_ANumberWithNoRoomAboveItIsNoLedgerNumber(t *testing.T) {
	const rest = " [2026-12-01] [task] buy more disk | why: owner"
	for num, want := range map[string]bool{"1": true, "1000000000": true, "1000000001": false,
		"9223372036854774807": false, "9223372036854775807": false} {
		if _, ok := parseLedgerLine("- D" + num + rest); ok != want {
			t.Errorf("D%s: %v, want %v", num, ok, want)
		}
	}
}

func TestR_pa_30_SaveHandoffAndGuardLineStayAboveTheFloor(t *testing.T) {
	e := f28Setup(t)
	s9Apply(t)
	path, prefix := s9File(t, e)
	if got := s9Floor(t, path); got != "1003" {
		t.Fatalf("floor %v", got)
	}
	mdExec(t, e.home, "INSERT INTO chains (chain, created_at) VALUES ('c1', 'then')")
	mdExec(t, e.home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s1', 'c1', 'x', 'x', 'then', '2026-12-02T10:00:00.000Z', 1)`)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	var out, errs strings.Builder
	code := Run([]string{"save", "--kind", "task", "--project", prefix, "--text", "buy more disk", "--why", "owner"},
		&out, &errs)
	if code != 0 || !strings.Contains(out.String(), `"`+prefix+`-D1004"`) {
		t.Fatalf("save: exit %d %s %s", code, out.String(), errs.String())
	}
	a := &app{home: e.home, now: time.Now(), stdout: io.Discard}
	row := f28Rows(t, store.Path(e.home, "common"), "SELECT id, root, name, project_key FROM projects WHERE id <> 1")[0]
	proj := store.Project{ID: row["id"].(int64), Root: e.root, Prefix: prefix, Key: row["project_key"].(string)}
	id, _, _, err := a.storeNote(proj, "c1", "s1", note{title: "Finish it", next: "Test it"})
	if err != nil || id != prefix+"-D1005" {
		t.Fatalf("note %s %v", id, err)
	}
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := a.putGuardLine(tx, proj.ID, nil, "Guard x blocks here: y"); err != nil {
		t.Fatal(err)
	}
	var num int
	if err := tx.QueryRow("SELECT num FROM entries WHERE origin = 'guard'").Scan(&num); err != nil || num != 1006 {
		t.Fatalf("guard line %d %v", num, err)
	}
}

// s9Pair sets the ledger of the repo (key z-main) and of its worktree (a-wt),
// so that the key order is not the order of the import.
func s9Pair(t *testing.T) (e f28Env, wt string) {
	t.Helper()
	e = f28Setup(t)
	wt = s9Worktree(t, e)
	// The ledger of f28Setup is not part.
	if err := os.RemoveAll(filepath.Join(os.Getenv("HOME"), ".local", "state", "claude-handoffs", "projects", "r-key")); err != nil {
		t.Fatal(err)
	}
	s9Ledger(t, "z-main", e.root, s9Line(1, "alpha"), s9Line(2, "beta"))
	s9Ledger(t, "a-wt", wt, "- D1 [2026-11-02] SUPERSEDED by D7 [2026-11-03]: gamma | because: x", s9Line(7, "delta"))
	return e, wt
}

func TestR_pa_30_WorktreeLedgerGoesIntoTheProjectOfItsRepo(t *testing.T) {
	e, _ := s9Pair(t)
	_, ledgers := s9Apply(t)
	path, prefix := s9File(t, e)
	for _, l := range ledgers {
		if l["prefix"] != prefix || l["status"] != "imported" || l["imported"] != float64(2) {
			t.Fatalf("ledgers %v", ledgers)
		}
	}
	if len(ledgers) != 2 || ledgers[0]["key"] != "a-wt" { // plan order
		t.Fatalf("ledgers %v", ledgers)
	}
	if got := s9Floor(t, path); got != "1007" {
		t.Fatalf("floor %v", got)
	}
}

func TestR_pa_125_TheLedgerOfTheRootKeepsItsNumbers(t *testing.T) {
	e, _ := s9Pair(t)
	s9Apply(t)
	path, prefix := s9File(t, e)
	want := []string{"z-main D1 D1 alpha", "z-main D2 D2 beta", "a-wt D1 D1008 gamma", "a-wt D7 D1009 delta"}
	if got := s9Pairs(t, path, prefix); !reflect.DeepEqual(got, want) {
		t.Fatalf("pairs %v", got)
	}
	links := f28Rows(t, path, "SELECT from_id, to_id FROM links")
	if len(links) != 1 || links[0]["from_id"] != prefix+"-D1009" || links[0]["to_id"] != prefix+"-D1008" {
		t.Fatalf("links %v", links)
	}
}

func TestR_pa_125_TwoLedgersWithTheSameHeaderRootGoByKey(t *testing.T) {
	e := f28Setup(t)
	s9Ledger(t, "s-key", e.root, s9Line(1, "other"))
	s9Apply(t)
	path, prefix := s9File(t, e)
	got := s9Pairs(t, path, prefix)
	if len(got) != 4 || got[0] != "r-key D1 D1 No traces in git" || got[3] != "s-key D1 D1004 other" {
		t.Fatalf("pairs %v", got)
	}
}

func TestR_pa_125_AWorktreeLedgerAloneKeepsItsNumbers(t *testing.T) {
	e := f28Setup(t)
	s9Ledger(t, "r-key", s9Worktree(t, e), s9Line(4, "alone"))
	s9Apply(t)
	path, prefix := s9File(t, e)
	if got := s9Pairs(t, path, prefix); !reflect.DeepEqual(got, []string{"r-key D4 D4 alone"}) {
		t.Fatalf("pairs %v", got)
	}
}

func TestR_pa_30_ASecondRunChangesNothing(t *testing.T) {
	e, _ := s9Pair(t)
	sha, _ := s9Apply(t)
	path, _ := s9File(t, e)
	before := s9State(t, path)
	for _, hash := range []string{sha, f28Plan(t)} {
		code, got := f28Run(t, hash)
		if code == 0 || got["reason"] != "already_imported" {
			t.Fatalf("second run: exit %d %v", code, got)
		}
	}
	if after := s9State(t, path); !reflect.DeepEqual(before, after) {
		t.Fatalf("changed:\n%v\n%v", before, after)
	}
}

// A project that hooks made for the repo holds entries: the ledger of a worktree
// must not be imported over them.
func TestR_pa_30_WorktreeLedgerSeesTheEntriesOfItsRepo(t *testing.T) {
	e := f28Setup(t)
	s9Ledger(t, "r-key", s9Worktree(t, e), s9Line(1, "x"))
	a := &app{home: e.home, now: time.Now()}
	s9Common(t, e)
	proj, err := a.registerProject(e.root, "ZZ")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenProject(e.home, proj)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES ('ZZ-D1', ?, 1, 'task', 't', '', 't', 0,
		'normal', 'active', 0, 'code', 'guard', 'x', 'x', 'code', 'h')`, proj.ID); err != nil {
		t.Fatal(err)
	}
	code, got := f28Run(t, f28Plan(t))
	if code == 0 || got["reason"] != "already_imported" || !reflect.DeepEqual(got["prefixes"], []any{"ZZ"}) {
		t.Fatalf("run: exit %d %v", code, got)
	}
}

func TestR_pa_30_ALinkInTheHeaderRootIsTheSameRoot(t *testing.T) {
	e := f28Setup(t)
	link := filepath.Join(filepath.Dir(e.root), "link")
	if err := os.Symlink(e.root, link); err != nil {
		t.Fatal(err)
	}
	s9Ledger(t, "r-key", link, s9Line(1, "x"))
	sha, _ := s9Apply(t)
	s9File(t, e)
	if code, got := f28Run(t, sha); code == 0 || got["reason"] != "already_imported" {
		t.Fatalf("second run: exit %d %v", code, got)
	}
}

func TestR_pa_126_SeenHoldsTheHashOfEachImportedLine(t *testing.T) {
	e := f28Setup(t)
	secret := s9Line(2, "token sk-ant-api03-"+strings.Repeat("a1B2", 12))
	s9Ledger(t, "r-key", e.root, s9Line(1, "one"), secret, "not a line", s9Line(1, "twice"))
	s9Apply(t)
	path, _ := s9File(t, e)
	var got, want []string
	for _, r := range f28Rows(t, path, "SELECT old_id, line_sha FROM import_seen WHERE ledger_key = 'r-key' ORDER BY old_id") {
		got = append(got, fmt.Sprintf("%v %v", r["old_id"], r["line_sha"]))
	}
	for i, line := range []string{s9Line(1, "one"), owner.Mask(secret)} {
		want = append(want, fmt.Sprintf("D%d %x", i+1, sha256.Sum256([]byte(line))))
	}
	if owner.Mask(secret) == secret || !reflect.DeepEqual(got, want) {
		t.Fatalf("seen %v, want %v", got, want)
	}
}

// TestS9ImportChild is the process that the kill test stops.
func TestS9ImportChild(t *testing.T) {
	if sha := os.Getenv("S9_CHILD_SHA"); sha != "" {
		f28Pa("migrate", "run", "--plan", sha)
	}
}

// s9Stall makes the project file and stalls the import at the line with old id.
func s9Stall(t *testing.T, e f28Env, id string) (path string, db *sql.DB) {
	t.Helper()
	a := &app{home: e.home, now: time.Now()}
	s9Common(t, e)
	proj, err := a.registerProject(e.root, "RX")
	if err != nil {
		t.Fatal(err)
	}
	if db, err = store.OpenProject(e.home, proj); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{store.ImportSeenIfMissing, `CREATE TRIGGER stall AFTER INSERT ON import_seen
		WHEN new.old_id = '` + id + `' BEGIN SELECT count(*) FROM (WITH RECURSIVE c(x) AS
		(SELECT 1 UNION ALL SELECT x + 1 FROM c) SELECT x FROM c LIMIT 100000000000); END`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return store.Path(e.home, proj.Key), db
}

// s9Kill runs the import in a child and kills it when it holds the write lock.
func s9Kill(t *testing.T, path, sha string) {
	t.Helper()
	child := exec.Command(os.Args[0], "-test.run=^TestS9ImportChild$")
	child.Env = append(os.Environ(), "S9_CHILD_SHA="+sha)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { child.Process.Kill(); child.Wait() }()
	probe, err := store.OpenWriteWait(path, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	held := 0
	for end := time.Now().Add(time.Minute); held < 20; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the child never held the lock")
		}
		tx, err := probe.Begin()
		if err == nil {
			tx.Rollback()
			held = 0
		} else if store.Busy(err) {
			held++
		}
	}
}

func TestR_pa_126_AKillInABatchLeavesNoLineHalfImported(t *testing.T) {
	for _, tc := range []struct {
		stall string
		left  int
	}{{"D3", 0}, {"D55", batchSize}} {
		t.Run(tc.stall, func(t *testing.T) {
			e := f28Setup(t)
			var lines []string
			for i := 1; i <= 60; i++ {
				lines = append(lines, s9Line(i, fmt.Sprintf("line %d", i)))
			}
			s9Ledger(t, "r-key", e.root, lines...)
			sha := f28Plan(t)
			path, db := s9Stall(t, e, tc.stall)
			s9Kill(t, path, sha)
			for _, table := range []string{"entries", "import_map", "import_seen"} {
				if n := len(f28Rows(t, path, "SELECT 1 FROM "+table)); n != tc.left {
					t.Fatalf("%s holds %d rows, want %d", table, n, tc.left)
				}
			}
			if got := s9Floor(t, path); got != "1060" {
				t.Fatalf("floor %v", got)
			}
			if _, err := db.Exec("DROP TRIGGER stall"); err != nil {
				t.Fatal(err)
			}
			code, got := f28Run(t, sha)
			if tc.left == 0 && (code != 0 || len(f28Rows(t, path, "SELECT 1 FROM import_seen")) != 60) {
				t.Fatalf("rerun: exit %d %v", code, got)
			}
			if tc.left > 0 && got["reason"] != "already_imported" {
				t.Fatalf("rerun: exit %d %v", code, got)
			}
		})
	}
}
