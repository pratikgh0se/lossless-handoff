package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// nRoot makes a git repo of this name next to the root of e.
func nRoot(t *testing.T, e f28Env, name string) string {
	t.Helper()
	root := filepath.Join(filepath.Dir(e.root), name)
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	return root
}

// nDelta runs `pa migrate run --delta --plan sha`.
func nDelta(t *testing.T, sha string) (code int, got deltaOutput, raw string) {
	t.Helper()
	code, raw = f28Pa("migrate", "run", "--delta", "--plan", sha)
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("delta output %q: %v", raw, err)
	}
	return code, got, raw
}

// nCondition is the switch condition of the PA_HOME of e.
func nCondition(t *testing.T, e f28Env) (bool, string, []string) {
	t.Helper()
	ready, reason, extra, err := (&app{home: e.home}).switchCondition()
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := extra["keys"].([]string)
	return ready, reason, keys
}

// nHookEntries registers root with prefix, as a hook does, and adds one entry
// per number.
func nHookEntries(t *testing.T, e f28Env, root, prefix string, nums ...int) string {
	t.Helper()
	proj, err := (&app{home: e.home}).registerProject(root, prefix)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenProject(e.home, proj)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, n := range nums {
		if _, err := db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
			trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES (?1 || '-D' || ?2, ?3, ?2, 'task', 'hook', '',
			'hook', 0, 'normal', 'active', 0, 'code', 'guard', 'x', 'x', 'code', 'h')`, prefix, n, proj.ID); err != nil {
			t.Fatal(err)
		}
	}
	return store.Path(e.home, proj.Key)
}

func TestR_pa_32_ANewLedgerIsListedImportedAndBlocksTheSwitch(t *testing.T) {
	e, _, _ := dSetup(t, s9Line(1, "one"))
	s9Ledger(t, "n-key", nRoot(t, e, "newone"), s9Line(1, "new one"))
	sha := f28Plan(t)
	data, err := os.ReadFile(filepath.Join(e.home, "migrate", "plan.json"))
	var p plan
	if err != nil || json.Unmarshal(data, &p) != nil || len(p.Ledgers) != 2 ||
		p.Ledgers[0].Key != "n-key" || p.Ledgers[0].Prefix == "" || !p.Ledgers[0].Included {
		t.Fatalf("plan %s %v", data, err)
	}
	if _, got, raw := dDelta(t); len(got.Ledgers) != 1 { // no plan: left alone
		t.Fatal(raw)
	}
	if ready, reason, _ := nCondition(t, e); ready || reason != "new_ledger" {
		t.Fatal(ready, reason)
	}
	code, got, raw := nDelta(t, sha)
	if code != 0 || len(got.Ledgers) != 2 || got.Ledgers[1].Key != "n-key" || got.Ledgers[1].Imported != 1 {
		t.Fatalf("exit %d %s", code, raw)
	}
	if ready, reason, _ := nCondition(t, e); ready || reason != "" {
		t.Fatal(ready, reason)
	}
	// It is now an imported ledger: a later delta reads its new lines.
	dAppend(t, "n-key", s9Line(2, "later"))
	if _, got, raw := dDelta(t); len(got.Ledgers) != 2 || got.Ledgers[0].Imported != 1 {
		t.Fatal(raw)
	}
	if code, got, raw := nDelta(t, sha); code != 0 || got.Ledgers[0].Imported+got.Ledgers[1].Imported != 0 {
		t.Fatalf("again: exit %d %s", code, raw)
	}
}

func TestR_pa_132_AHookMadeFileGetsTheFloorAndTakenNumbersMove(t *testing.T) {
	e, _, _ := dSetup(t, s9Line(1, "one"))
	root := nRoot(t, e, "newone")
	path := nHookEntries(t, e, root, "NW", 2, 1500)
	s9Ledger(t, "n-key", root, s9Line(1, "keeps"), s9Line(2, "moves"),
		"- D3 [2026-11-01] SUPERSEDED by D2 [2026-11-02]: older | because: x")
	sha := f28Plan(t)
	dAppend(t, "n-key", s9Line(4, "written after the plan")) // content is not plan_stale
	code, got, raw := nDelta(t, sha)
	want := []deltaLine{{"n-key", "D2", "NW-D1501"}}
	if code != 0 || got.Ledgers[1].Imported != 4 || !reflect.DeepEqual(got.NumberTaken, want) {
		t.Fatalf("exit %d %s", code, raw)
	}
	if floor := s9Floor(t, path); floor != "1004" {
		t.Fatalf("floor %#v", floor)
	}
	pairs := []string{"n-key D1 D1 keeps", "n-key D3 D3 older", "n-key D4 D4 written after the plan", "n-key D2 D1501 moves"}
	if got := s9Pairs(t, path, "NW"); !reflect.DeepEqual(got, pairs) {
		t.Fatalf("pairs %v", got)
	}
	links := f28Rows(t, path, "SELECT from_id, to_id FROM links")
	if len(links) != 1 || links[0]["from_id"] != "NW-D1501" || links[0]["to_id"] != "NW-D3" {
		t.Fatalf("links %v", links)
	}
}

func TestR_pa_132_ASecondLedgerOfOneRootGetsNewNumbers(t *testing.T) {
	e, path, prefix := dSetup(t, s9Line(1, "one"))
	s9Ledger(t, "s-key", e.root, s9Line(2, "second"))
	code, got, raw := nDelta(t, f28Plan(t))
	if code != 0 || len(got.NumberTaken) != 1 || got.NumberTaken[0].ID != prefix+"-D1003" {
		t.Fatalf("exit %d %s", code, raw)
	}
	if got := s9Pairs(t, path, prefix); !reflect.DeepEqual(got, []string{"r-key D1 D1 one", "s-key D2 D1003 second"}) {
		t.Fatalf("pairs %v", got)
	}
}

func TestR_pa_132_LeaveOutIsKeptByEachLaterPlan(t *testing.T) {
	e, _, _ := dSetup(t, s9Line(1, "one"))
	s9Ledger(t, "n-key", nRoot(t, e, "newone"), s9Line(1, "new one"))
	old := f28Plan(t)
	if code, out := f28Pa("migrate", "plan", "--leave-out", "n-key"); code != 0 {
		t.Fatal(out)
	}
	if code, _, raw := nDelta(t, old); code != exitRefused || !strings.Contains(raw, `"reason":"plan_stale"`) {
		t.Fatalf("old plan: exit %d %s", code, raw)
	}
	sha := f28Plan(t)
	data, err := os.ReadFile(filepath.Join(e.home, "migrate", "plan.json"))
	var p plan
	if err != nil || json.Unmarshal(data, &p) != nil || p.Ledgers[0].Included || *p.Ledgers[0].Skip != "left_out" {
		t.Fatalf("plan %s %v", data, err)
	}
	if code, got, raw := nDelta(t, sha); code != 0 || len(got.Ledgers) != 1 {
		t.Fatalf("exit %d %s", code, raw)
	}
	for args, want := range map[string]string{"r-key": `"reason":"already_imported"`, "nope": "", "../r-key": ""} {
		code, out := f28Pa("migrate", "plan", "--leave-out", args)
		if code == 0 || !strings.Contains(out, want) {
			t.Fatalf("%s: exit %d %s", args, code, out)
		}
	}
	if keys, err := (&app{home: e.home}).leftOut(); err != nil || !slices.Equal(keys, []string{"n-key"}) {
		t.Fatal(keys, err)
	}
	if code, _ := f28Pa("migrate", "run", "--plan", sha, "--leave-out", "n-key"); code == 0 {
		t.Fatal("run took --leave-out")
	}
}

func TestR_pa_132_PlanStaleOnlyForRootPrefixOrLeftOut(t *testing.T) {
	for name, change := range map[string]func(*testing.T, f28Env, string){
		"root": func(t *testing.T, e f28Env, _ string) { s9Ledger(t, "n-key", nRoot(t, e, "moved"), s9Line(1, "n")) },
		"prefix": func(t *testing.T, e f28Env, prefix string) {
			nHookEntries(t, e, nRoot(t, e, "taker"), prefix)
		},
		"no plan of this sha": func(t *testing.T, e f28Env, _ string) {
			if err := os.WriteFile(filepath.Join(e.home, "migrate", "plan.json"), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, path, _ := dSetup(t, s9Line(1, "one"))
			s9Ledger(t, "n-key", nRoot(t, e, "newone"), s9Line(1, "n"))
			sha := f28Plan(t)
			var p plan
			data, _ := os.ReadFile(filepath.Join(e.home, "migrate", "plan.json"))
			if err := json.Unmarshal(data, &p); err != nil {
				t.Fatal(err)
			}
			change(t, e, p.Ledgers[0].Prefix)
			dAppend(t, "r-key", s9Line(2, "two"))
			before := s9State(t, path)
			code, _, raw := nDelta(t, sha)
			if code != exitRefused || !strings.Contains(raw, `"reason":"plan_stale"`) {
				t.Fatalf("exit %d %s", code, raw)
			}
			if after := s9State(t, path); !reflect.DeepEqual(before, after) {
				t.Fatalf("changed:\n%v\n%v", before, after)
			}
		})
	}
}

func TestR_pa_133_TheSwitchNamesTheNewLedgers(t *testing.T) {
	e, _, _ := dSetup(t, s9Line(1, "one"))
	for _, key := range []string{"b-key", "a-key", "p12-skipped"} {
		s9Ledger(t, key, nRoot(t, e, "root-"+key), s9Line(1, key))
	}
	s9Ledger(t, "c-key", "", s9Line(1, "no root"))
	ready, reason, keys := nCondition(t, e)
	if ready || reason != "new_ledger" || !slices.Equal(keys, []string{"a-key", "b-key", "c-key"}) {
		t.Fatal(ready, reason, keys)
	}
	code, out := f28Pa("migrate", "status")
	if code != 0 || !strings.Contains(out, `"switch_ready":false`) {
		t.Fatalf("status: exit %d %s", code, out)
	}
	// A ledger with no header root cannot be imported: it stays until left out.
	if code, _, raw := nDelta(t, f28Plan(t)); code != 0 || !strings.Contains(raw, `"status":"no_root"`) {
		t.Fatalf("exit %d %s", code, raw)
	}
	if _, _, keys := nCondition(t, e); !slices.Equal(keys, []string{"c-key"}) {
		t.Fatal(keys)
	}
	if code, out := f28Pa("migrate", "plan", "--leave-out", "c-key"); code != 0 {
		t.Fatal(out)
	}
	if ready, reason, _ := nCondition(t, e); ready || reason != "" {
		t.Fatal(ready, reason)
	}
}

func TestR_pa_191_TheOldTextOfAResAndASupLine(t *testing.T) {
	const res, sup = "- D1 [2026-11-01] RESOLVED [2026-11-02]: ", "- D1 [2026-11-01] SUPERSEDED by D2 [2026-11-02]: "
	for line, want := range map[string][4]string{ // kind, text, why, reason
		res + "fixed in PR 12 | was: [task] fix the build | why: it was red": {"task", "fix the build", "it was red", "fixed in PR 12"},
		res + "gone | was: use port 1":                                       {"decision", "use port 1", "", "gone"},
		res + "a | was: b | was: c | why: d | why: e":                        {"decision", "b | was: c", "d | why: e", "a"},
		sup + "[rule] no cache | why: slow | because: y":                     {"rule", "no cache", "slow", ""},
	} {
		l, ok := parseLedgerLine(line)
		if got := [4]string{l.kind, l.text, l.why, l.reason}; !ok || got != want {
			t.Errorf("%s: %v %q", line, ok, got)
		}
	}
	if _, ok := parseLedgerLine(res + "r | was:  | why: w"); ok {
		t.Error("a line with no text parsed")
	}
}

func TestR_pa_191_TheImportAndTheDeltaStoreTheOldText(t *testing.T) {
	_, path, _ := dSetup(t, "- D1 [2026-11-01] RESOLVED [2026-11-02]: shipped | was: [rule] use port 1 | why: free")
	dAppend(t, "r-key", "- D2 [2026-11-01] RESOLVED [2026-11-02]: dropped | was: [task] buy disk")
	if code, _, raw := dDelta(t); code != 0 {
		t.Fatal(raw)
	}
	var got []string
	for _, r := range f28Rows(t, path, "SELECT kind || ';' || text || ';' || why || ';' || status_source AS v FROM entries ORDER BY num") {
		got = append(got, r["v"].(string))
	}
	want := []string{"rule;use port 1;free;import:resolved:shipped", "task;buy disk;;import:resolved:dropped"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %v", got)
	}
}

func TestR_pa_132_NoPlanAnotherFolderAndTheBackup(t *testing.T) {
	e, _, _ := dSetup(t, s9Line(1, "one"))
	s9Ledger(t, "n-key", nRoot(t, e, "newone"), s9Line(1, "new one"))
	plan := filepath.Join(e.home, "migrate", "plan.json")
	if err := os.Remove(plan); err != nil {
		t.Fatal(err)
	}
	if code, _, raw := nDelta(t, "x"); code != exitRefused || !strings.Contains(raw, `"reason":"no_plan"`) {
		t.Fatalf("exit %d %s", code, raw)
	}
	other := t.TempDir()
	code, out := f28Pa("migrate", "plan", "--from", other)
	_, sha, ok := strings.Cut(strings.TrimSpace(out), "sha256 ")
	if code != 0 || !ok {
		t.Fatal(out)
	}
	if code, _, raw := nDelta(t, sha); code != exitRefused || !strings.Contains(raw, `"reason":"bad_from"`) {
		t.Fatalf("exit %d %s", code, raw)
	}
	sha = f28Plan(t)
	if code, _, raw := nDelta(t, sha); code != 0 {
		t.Fatalf("exit %d %s", code, raw)
	}
	data, err := os.ReadFile(filepath.Join(e.home, "migrate", "run.json"))
	var rec struct {
		Runs []struct {
			Plan    string
			Backup  map[string]any
			Ledgers []ledgerResult
		}
	}
	if err != nil || json.Unmarshal(data, &rec) != nil || len(rec.Runs) != 2 || rec.Runs[1].Plan != sha ||
		rec.Runs[1].Backup["tar"] == nil || len(rec.Runs[1].Ledgers) != 1 || rec.Runs[1].Ledgers[0].Key != "n-key" {
		t.Fatalf("run.json %s %v", data, err)
	}
}
