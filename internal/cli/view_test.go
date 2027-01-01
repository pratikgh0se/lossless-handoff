package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// viewHome is mdFixture (AB-D1 "run the tests" in ab) with no spawned jobs.
func viewHome(t *testing.T) (home, root string) {
	t.Helper()
	t.Setenv("PA_NO_LAUNCHD", "1")
	t.Setenv("PA_NO_SPAWN", "1")
	home, root = mdFixture(t)
	viewExec(t, home, "UPDATE entries SET created_at = '2026-11-01T00:00:00.000Z', changed_at = '2026-11-02T00:00:00.000Z'")
	return home, root
}

func viewExec(t *testing.T, home, q string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, "ab"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

type viewEntry struct {
	num                                  int
	kind, status, text, why, source, mov string
	hold                                 int
}

func viewAdd(t *testing.T, home string, entries ...viewEntry) {
	t.Helper()
	for _, e := range entries {
		viewExec(t, home, `INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold, trust,
			origin, created_at, changed_at, changed_chain, content_hash, status_source, moved_to)
			VALUES (?1, 2, ?2, ?3, ?4, ?5, '', 0, 'normal', ?6, ?7, 'owner', 'pa_save', '2026-11-03T00:00:00.000Z',
			'2026-11-04T00:00:00.000Z', 'c', 'h', NULLIF(?8, ''), NULLIF(?9, ''))`,
			fmt.Sprintf("AB-D%d", e.num), e.num, e.kind, e.text, e.why, e.status, e.hold, e.source, e.mov)
	}
}

func viewReplaces(t *testing.T, home string, newer, older int) {
	t.Helper()
	viewExec(t, home, "INSERT INTO links (from_id, to_id, type, created_at, source) VALUES (?, ?, 'replaces', 'then', 's')",
		fmt.Sprintf("AB-D%d", newer), fmt.Sprintf("AB-D%d", older))
}

func viewFile(home string) string { return filepath.Join(home, "views", "ab", "decisions.md") }

func viewRead(t *testing.T, home string) []string {
	t.Helper()
	data, err := os.ReadFile(viewFile(home))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// viewParsed reads the view with the G1 parser of 0.25 and gives each line that
// is no comment.
func viewParsed(t *testing.T, path string) (out []map[string]any) {
	t.Helper()
	const script = `import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("g", sys.argv[1])
g = importlib.util.module_from_spec(spec)
spec.loader.exec_module(g)
text = open(sys.argv[2], encoding="utf-8").read()
print(json.dumps([p for _, _, p in g.scan_decisions(text)]))`
	grammar, err := filepath.Abs("../../hooks/lossless_handoff/grammar.py")
	if err != nil {
		t.Fatal(err)
	}
	data, err := exec.Command("python3", "-I", "-B", "-c", script, grammar, path).Output()
	if err != nil {
		t.Fatal(err)
	}
	var all []map[string]any
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p == nil {
			t.Fatal("malformed line for the 0.25 reader")
		}
		if p["form"] != "skip" {
			delete(p, "line")
			out = append(out, p)
		}
	}
	return out
}

func TestR_pa_152_HeaderModeAndEachForm(t *testing.T) {
	home, root := viewHome(t)
	viewAdd(t, home,
		viewEntry{num: 2, kind: "decision", status: "proposed", text: "use port 9090", why: "8080 is taken"},
		viewEntry{num: 3, kind: "task", status: "active", text: "write the README"},
		viewEntry{num: 4, kind: "decision", status: "archived", text: "use port 8080", source: "popup:t:0"},
		viewEntry{num: 5, kind: "task", status: "archived", text: "fix the build", why: "it was red", source: "model:fixed in PR 12"},
		viewEntry{num: 6, kind: "rule", status: "archived", text: "old rule", source: "popup:t:1", mov: "ALL-D1"},
		viewEntry{num: 7, kind: "decision", status: "archived", text: "drop the cache", source: "import:resolved:no cache now"},
		// status_source and moved_to do not change the old part.
		viewEntry{num: 8, kind: "rule", status: "archived", text: "ended rule", source: "popup:t:2"},
		viewEntry{num: 9, kind: "decision", status: "proposed", hold: 1, text: "held"},
		viewEntry{num: 10, kind: "decision", status: "rejected", text: "rejected"},
		viewEntry{num: 11, kind: "dead_end", status: "active", text: "dead end"},
		viewEntry{num: 12, kind: "handoff", status: "active", text: "handoff note"})
	viewReplaces(t, home, 2, 4)
	sweepAdd(t, home, "common", "ALL-D1", "rule", "active", "a common rule")
	mdRun(t, "nightly", "--no-backup")

	lines := viewRead(t, home)
	if len(lines) < 2 || lines[0] != "# Project decisions: "+root || lines[1] != viewNote {
		t.Fatalf("header: %q", lines)
	}
	if info, err := os.Stat(viewFile(home)); err != nil || info.Mode().Perm() != 0o400 {
		t.Fatal(info.Mode(), err)
	}
	want := []string{
		"- D1 [2026-11-01] [rule] run the tests",
		"- D2 [2026-11-03] [decision] use port 9090 | why: 8080 is taken",
		"- D3 [2026-11-03] [task] write the README",
		"- D4 [2026-11-03] SUPERSEDED by D2 [2026-11-04]: use port 8080 | because: 8080 is taken",
		"- D5 [2026-11-03] RESOLVED [2026-11-04]: fixed in PR 12 | was: [task] fix the build | why: it was red",
		"- D6 [2026-11-03] RESOLVED [2026-11-04]: moved to another list | was: [rule] old rule",
		"- D7 [2026-11-03] RESOLVED [2026-11-04]: no cache now | was: [decision] drop the cache",
		"- D8 [2026-11-03] RESOLVED [2026-11-04]: ended | was: [rule] ended rule",
	}
	if !slices.Equal(lines[2:], want) {
		t.Errorf("lines:\n%s", strings.Join(lines[2:], "\n"))
	}
	if got := sweepLines(t, home, "view_skipped"); got != nil {
		t.Errorf("view_skipped: %v", got)
	}
	viewReadBack(t, viewFile(home))
}

// viewReadBack compares what the 0.25 parser reads with the entries of the
// test above.
func viewReadBack(t *testing.T, path string) {
	t.Helper()
	act := func(id int, date, tag, text string, why any) string {
		form := "act"
		if why == nil {
			form = "nowhy"
		}
		return fmt.Sprint(map[string]any{"form": form, "id": id, "date": date, "tag": tag, "text": "[" + tag + "] " + text, "why": why})
	}
	res := func(id int, reason, was string) string {
		return fmt.Sprint(map[string]any{"form": "res", "id": id, "date": "2026-11-03", "rdate": "2026-11-04", "reason": reason, "was": was})
	}
	want := []string{
		act(1, "2026-11-01", "rule", "run the tests", nil),
		act(2, "2026-11-03", "decision", "use port 9090", "8080 is taken"),
		act(3, "2026-11-03", "task", "write the README", nil),
		fmt.Sprint(map[string]any{"form": "sup", "id": 4, "date": "2026-11-03", "by": 2, "bdate": "2026-11-04",
			"text": "use port 8080", "why": "8080 is taken"}),
		res(5, "fixed in PR 12", "[task] fix the build | why: it was red"),
		res(6, "moved to another list", "[rule] old rule"),
		res(7, "no cache now", "[decision] drop the cache"),
		res(8, "ended", "[rule] ended rule"),
	}
	var got []string
	for _, p := range viewParsed(t, path) {
		got = append(got, fmt.Sprint(p))
	}
	if !slices.Equal(got, want) {
		t.Errorf("read back:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestR_pa_152_ATextThatNoLineCanHoldIsSkippedAndLogged(t *testing.T) {
	home, _ := viewHome(t)
	viewAdd(t, home,
		viewEntry{num: 2, kind: "rule", status: "active", text: "RESOLVED as text"}, // malformed for G1
		viewEntry{num: 3, kind: "rule", status: "active", text: "DONE: the thing", why: "w"},
		viewEntry{num: 4, kind: "rule", status: "active", text: "two\u0085lines", why: "w"},
		viewEntry{num: 5, kind: "rule", status: "active", text: "a | why: b"}, // read back as another text
		viewEntry{num: 6, kind: "task", status: "archived", text: "x", source: "model:a | was: b"},
		viewEntry{num: 7, kind: "rule", status: "active", text: "kept", why: "a | why: b"},
		viewEntry{num: 8, kind: "task", status: "archived", text: "DONE: is fine after was"},
		viewEntry{num: 9, kind: "task", status: "archived", text: "a | why: b"})
	mdRun(t, "nightly", "--no-backup")
	got := sweepLines(t, home, "view_skipped")
	if len(got) != 1 || fmt.Sprint(got[0]["ids"]) != "[AB-D2 AB-D3 AB-D4 AB-D5 AB-D6 AB-D9]" {
		t.Fatalf("view_skipped: %v", got)
	}
	var ids []any
	for _, p := range viewParsed(t, viewFile(home)) {
		ids = append(ids, p["id"])
	}
	if fmt.Sprint(ids) != "[1 7 8]" {
		t.Errorf("ids %v", ids)
	}
}

func TestR_pa_39_EveryProjectGetsAViewAndAnUndeliveredReceiptIsReported(t *testing.T) {
	home, _ := viewHome(t)
	// cd is registered and has no store file yet.
	mdExec(t, home, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (3, '/no/cd', 'CD', 'cd', 'cd', 'then')`)
	mdExec(t, home, "INSERT INTO chains (chain, created_at) VALUES ('c', 'then')")
	deliveryReceipt(t, home, "lost", "2026-12-02T09:00:00.000Z", "c")
	mdRun(t, "nightly", "--no-backup")
	cd := filepath.Join(home, "views", "cd", "decisions.md")
	if data, err := os.ReadFile(cd); err != nil || string(data) != "# Project decisions: /no/cd\n"+viewNote+"\n" {
		t.Errorf("cd: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(home, "views", "common")); !os.IsNotExist(err) {
		t.Error("a view of the common file", err)
	}
	got := sweepLines(t, home, "delivery_check")
	if len(got) != 1 || got[0]["receipt"] != "lost" || got[0]["delivered"] != false {
		t.Errorf("delivery_check: %v", got)
	}
	// The next night replaces the read-only file.
	viewAdd(t, home, viewEntry{num: 2, kind: "task", status: "active", text: "new task"})
	mdRun(t, "nightly", "--no-backup")
	if lines := viewRead(t, home); len(lines) != 4 {
		t.Errorf("second night: %q", lines)
	}
}

func TestR_pa_39_ALostStoreFileKeepsItsView(t *testing.T) {
	home, _ := viewHome(t)
	mdRun(t, "nightly", "--no-backup")
	before := viewRead(t, home)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(store.Path(home, "ab") + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	mdRun(t, "nightly", "--no-backup")
	if got := viewRead(t, home); !slices.Equal(got, before) {
		t.Errorf("view: %q", got)
	}
}

func TestR_pa_35_StepsAreInTheOrderOfG1(t *testing.T) {
	var backedUp bool
	var got []string
	for _, step := range (&app{}).nightSteps(true, &backedUp) {
		got = append(got, step.name)
	}
	want := []string{"claim_recovery", "claim_locks", "spool_replay", "chain_repair", "question_normalisation",
		"missed_distill", "deferred_questions", "backup", "delivery_check", "md_sync", "level_sweep", "view_refresh",
		"purges", "index_catch_up", "gate2_checker"}
	if !slices.Equal(got, want) {
		t.Errorf("steps %v", got)
	}
}

func TestR_pa_35_NoPartOfG1IsSkippedAndAGoodBackupPurges(t *testing.T) {
	t.Setenv("PA_NO_LAUNCHD", "1")
	t.Setenv("PA_NO_SPAWN", "1")
	home := nightHome(t)
	mdRun(t, "nightly")
	if got := sweepLines(t, home, "nightly_part_skipped"); got != nil {
		t.Errorf("skipped: %v", got)
	}
	if got := nightWords(t, store.Path(home, "common")); got != nightPurged {
		t.Errorf("store: %s", got)
	}
}

func TestR_pa_35_AFailedBackupPurgesNothing(t *testing.T) {
	t.Setenv("PA_NO_LAUNCHD", "1")
	t.Setenv("PA_NO_SPAWN", "1")
	home := nightHome(t)
	a := nightApp(t, home)
	a.stdout = io.Discard
	damage(t, home)
	a.files = append(a.files, store.Path(home, "zz"))
	if err := a.nightly(nil); err == nil {
		t.Error("no error with a failed backup")
	}
	if got := nightWords(t, store.Path(home, "common")); got != nightAll {
		t.Errorf("store: %s", got)
	}
}
