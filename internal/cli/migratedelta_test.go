package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// dLedger is the ledger file of key in the 0.25 folder of f28Setup.
func dLedger(key string) string {
	return filepath.Join(os.Getenv("HOME"), ".local", "state", "claude-handoffs", "projects", key, "decisions.md")
}

func dAppend(t *testing.T, key string, lines ...string) {
	t.Helper()
	data, err := os.ReadFile(dLedger(key))
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, strings.Join(lines, "\n")+"\n"...)
	if err := os.WriteFile(dLedger(key), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// dDelta runs the delta and decodes its output.
func dDelta(t *testing.T) (code int, got deltaOutput, raw string) {
	t.Helper()
	code, raw = f28Pa("migrate", "run", "--delta")
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("delta output %q: %v", raw, err)
	}
	return code, got, raw
}

// dSetup imports one ledger with these lines.
func dSetup(t *testing.T, lines ...string) (e f28Env, path, prefix string) {
	t.Helper()
	e = f28Setup(t)
	s9Ledger(t, "r-key", e.root, lines...)
	s9Apply(t)
	path, prefix = s9File(t, e)
	return e, path, prefix
}

func TestR_pa_127_InAChatTheDeltaIsRefused(t *testing.T) {
	_, path, _ := dSetup(t, s9Line(1, "one"))
	dAppend(t, "r-key", s9Line(2, "two"))
	before := s9State(t, path)
	t.Setenv("CLAUDECODE", "1")
	for _, args := range [][]string{{"migrate", "run", "--delta"}, {"migrate", "--delta", "run"}} {
		code, out := f28Pa(args...)
		if code != exitRefused || !strings.Contains(out, `"reason":"in_chat"`) {
			t.Fatalf("%v: exit %d %s", args, code, out)
		}
	}
	if after := s9State(t, path); !reflect.DeepEqual(before, after) {
		t.Fatalf("changed:\n%v\n%v", before, after)
	}
}

func TestR_pa_127_WithNoFinishedImportTheStageIsWrong(t *testing.T) {
	e := f28Setup(t)
	f28Plan(t)
	code, out := f28Pa("migrate", "run", "--delta")
	if code != exitRefused || !strings.Contains(out, `"reason":"wrong_stage"`) {
		t.Fatalf("exit %d %s", code, out)
	}
	if rows := f28Rows(t, store.Path(e.home, "common"), "SELECT 1 FROM projects WHERE id <> 1"); len(rows) != 0 {
		t.Fatalf("projects %v", rows)
	}
}

func TestR_pa_127_SeenLinesAndASecondRunChangeNothing(t *testing.T) {
	// A line with a secret: the hash is over the masked line.
	_, path, _ := dSetup(t, s9Line(1, "one"), s9Line(2, "token sk-ant-api03-"+strings.Repeat("a1B2", 12)))
	before := s9State(t, path)
	for _, added := range []int{0, 1, 0} {
		if added == 1 {
			dAppend(t, "r-key", s9Line(3, "three"))
		}
		code, got, raw := dDelta(t) // the latch migrate_done is set
		if code != 0 || got.Status != "applied" || got.Ledgers[0].Imported != added || got.Changed+len(got.Gone) != 0 {
			t.Fatalf("delta: exit %d %s", code, raw)
		}
		after := s9State(t, path)
		if added == 0 && !reflect.DeepEqual(before, after) {
			t.Fatalf("changed:\n%v\n%v", before, after)
		}
		before = after
	}
}

func TestR_pa_31_AChangedLineOfAnActedEntryImportsNoOtherLine(t *testing.T) {
	e, path, prefix := dSetup(t, s9Line(1, "one"), s9Line(2, "two"))
	dExec(t, path, "UPDATE entries SET status_source = 'typed:owner' WHERE num = 2") // the owner acted
	rows := "SELECT * FROM entries WHERE num <= 2 ORDER BY num"
	before := f28Rows(t, path, rows)
	s9Ledger(t, "r-key", e.root, s9Line(1, "one"), s9Line(2, "two, changed"))
	code, got, raw := dDelta(t)
	if code != 0 || got.Ledgers[0].Imported != 0 || got.Changed != 0 {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	if after := f28Rows(t, path, rows); !reflect.DeepEqual(before, after) {
		t.Fatalf("changed:\n%v\n%v", before, after)
	}
	if n := f28Rows(t, path, "SELECT 1 FROM questions WHERE status = 'pending' AND entry_id <> '"+prefix+"-D2'"); len(n) != 1 {
		t.Fatalf("%d questions about the new entry", len(n))
	}
}

// dBusy makes the ledger change after each of the first n reads of the delta.
func dBusy(t *testing.T, n int) (reads *int) {
	t.Helper()
	reads = new(int)
	rereadLedger = func(path string) ([]byte, error) {
		if *reads++; *reads <= n {
			dAppend(t, "r-key", s9Line(10+*reads, fmt.Sprintf("late %d", *reads)))
		}
		return os.ReadFile(path)
	}
	t.Cleanup(func() { rereadLedger = os.ReadFile })
	return reads
}

func TestR_pa_127_ALedgerThatChangesIsReadAgain(t *testing.T) {
	dSetup(t, s9Line(1, "one"))
	reads := dBusy(t, 2)
	code, got, raw := dDelta(t)
	if code != 0 || *reads != 3 || got.Ledgers[0].Imported != 2 {
		t.Fatalf("delta: exit %d, %d reads, %s", code, *reads, raw)
	}
}

func TestR_pa_127_ALedgerThatKeepsChangingIsBusy(t *testing.T) {
	_, path, _ := dSetup(t, s9Line(1, "one"))
	before := s9State(t, path)
	reads := dBusy(t, 100)
	code, out := f28Pa("migrate", "run", "--delta")
	if code != exitRefused || *reads != 3 || !strings.Contains(out, `"reason":"ledger_busy"`) {
		t.Fatalf("delta: exit %d, %d reads, %s", code, *reads, out)
	}
	if after := s9State(t, path); !reflect.DeepEqual(before, after) {
		t.Fatalf("changed:\n%v\n%v", before, after)
	}
}

func TestR_pa_128_ANewLineKeepsItsNumberAndHasTheMark(t *testing.T) {
	_, path, prefix := dSetup(t, s9Line(1, "one"))
	dAppend(t, "r-key", "- D5 [2026-12-01] [rule] never force push | why: owner", "not a line", s9Line(5, "twice"))
	code, got, raw := dDelta(t)
	l := got.Ledgers[0]
	if code != 0 || l.Parsed != 4 || l.Imported != 1 || l.Unparsed != 1 || l.Duplicates != 1 ||
		!reflect.DeepEqual(got.NewRules, []string{prefix + "-D5"}) || len(got.NumberTaken) != 0 {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	want := []string{"r-key D1 D1 one", "r-key D5 D5 never force push"}
	if pairs := s9Pairs(t, path, prefix); !reflect.DeepEqual(pairs, want) {
		t.Fatalf("pairs %v", pairs)
	}
	var out, errs bytes.Buffer
	if code := Run([]string{"list", "--project", prefix, "--status", "proposed"}, &out, &errs); code != 0 {
		t.Fatalf("list: exit %d %s", code, errs.String())
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, prefix+"-D5") && strings.Contains(line, importMark) {
			return
		}
	}
	t.Fatalf("no mark on %s-D5:\n%s", prefix, out.String())
}

func TestR_pa_128_ATakenNumberGetsTheNextOne(t *testing.T) {
	e, _ := s9Pair(t) // the file holds D1, D2, D1008, D1009; the floor is 1007
	s9Apply(t)
	path, prefix := s9File(t, e)
	dAppend(t, "a-wt", s9Line(2, "epsilon"), "- D3 [2026-11-04] SUPERSEDED by D7 [2026-11-05]: zeta | because: x")
	code, got, raw := dDelta(t)
	want := []deltaLine{{"a-wt", "D2", prefix + "-D1010"}}
	if code != 0 || !reflect.DeepEqual(got.NumberTaken, want) {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	pairs := []string{"z-main D1 D1 alpha", "z-main D2 D2 beta", "a-wt D3 D3 zeta", "a-wt D1 D1008 gamma",
		"a-wt D7 D1009 delta", "a-wt D2 D1010 epsilon"}
	if now := s9Pairs(t, path, prefix); !reflect.DeepEqual(now, pairs) {
		t.Fatalf("pairs %v", now)
	}
	// D7 of the new sup line is found through import_map, not by its number.
	links := f28Rows(t, path, "SELECT from_id FROM links WHERE to_id = '"+prefix+"-D3'")
	if len(links) != 1 || links[0]["from_id"] != prefix+"-D1009" {
		t.Fatalf("links %v", links)
	}
}

func TestR_pa_128_GoneLinesAreListed(t *testing.T) {
	e, path, prefix := dSetup(t, s9Line(1, "one"), s9Line(2, "two"))
	before := s9State(t, path)
	want := []deltaLine{{"r-key", "D2", prefix + "-D2"}}
	s9Ledger(t, "r-key", e.root, s9Line(1, "one"))
	code, got, raw := dDelta(t)
	if code != 0 || !reflect.DeepEqual(got.Gone, want) {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	if err := os.Remove(dLedger("r-key")); err != nil {
		t.Fatal(err)
	}
	code, got, raw = dDelta(t)
	want = append([]deltaLine{{"r-key", "D1", prefix + "-D1"}}, want...)
	if code != 0 || !reflect.DeepEqual(got.Gone, want) {
		t.Fatalf("delta with no file: exit %d %s", code, raw)
	}
	if after := s9State(t, path); !reflect.DeepEqual(before, after) {
		t.Fatalf("changed:\n%v\n%v", before, after)
	}
}

func TestR_pa_128_ACutLineGetsTheNextFreeRawNumber(t *testing.T) {
	long := strings.Repeat("word ", 80)
	_, path, _ := dSetup(t, s9Line(1, long))
	dAppend(t, "r-key", s9Line(2, long)) // line 3 of the file; 2 is the line of D1
	code, got, raw := dDelta(t)
	if code != 0 || got.Ledgers[0].Cut != 1 {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	rows := f28Rows(t, path, "SELECT line_no FROM import_lines ORDER BY line_no")
	if len(rows) != 2 || rows[1]["line_no"] != int64(3) {
		t.Fatalf("raw lines %v", rows)
	}
}
