package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func dExec(t *testing.T, path, q string) {
	t.Helper()
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(err)
	}
}

// dAsk adds a question about the entry with this number.
func dAsk(t *testing.T, path, id, num, reason, status string) {
	t.Helper()
	dExec(t, path, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		SELECT '`+id+`', '`+id+`', id, '["`+reason+`"]', 0, 't', '["a","b"]', '`+status+`', 'x'
		FROM entries WHERE num = `+num)
}

// dChange rewrites the ledger, runs the delta and checks that a second run
// changes nothing.
func dChange(t *testing.T, e f28Env, path string, lines ...string) deltaOutput {
	t.Helper()
	s9Ledger(t, "r-key", e.root, lines...)
	code, got, raw := dDelta(t)
	if code != 0 {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	before := s9State(t, path)
	if code, again, raw := dDelta(t); code != 0 || again.Changed != got.Changed {
		t.Fatalf("second delta: exit %d %s", code, raw)
	}
	if after := s9State(t, path); !reflect.DeepEqual(before, after) {
		t.Fatalf("second run changed:\n%v\n%v", before, after)
	}
	return got
}

// dEntries lists "num status source" of the entries of the file.
func dEntries(t *testing.T, path string) (out []string) {
	t.Helper()
	for _, r := range f28Rows(t, path, `SELECT num || ' ' || status || ' ' || COALESCE(status_source, '-') AS s
		FROM entries ORDER BY num`) {
		out = append(out, r["s"].(string))
	}
	return out
}

const (
	dRule = "- D1 [2026-11-01] [rule] use port 1 | why: w"
	dSup  = "- D1 [2026-11-01] SUPERSEDED by D9 [2026-11-03]: use port 1 | because: x"
	dRes  = "- D1 [2026-11-01] RESOLVED [2026-11-03]: shipped | was: use port 1"
)

func TestR_pa_129_SameAfterTheMappingStoresOnlyHashAndRawLine(t *testing.T) {
	e, path, _ := dSetup(t, dRule)
	// Only the date and the user: suffix differ; the owner act does not matter.
	dExec(t, path, "UPDATE entries SET status_source = 'typed:owner'")
	before := s9State(t, path)
	line := `- D1 [2026-11-02] [rule] use port 1 | why: w | user: "use port one"`
	got := dChange(t, e, path, line)
	after := s9State(t, path)
	// meta, entries, import_map, sources, links
	for _, i := range []int{1, 2, 4, 5} {
		if !reflect.DeepEqual(before[i], after[i]) {
			t.Fatalf("table %d changed:\n%v\n%v", i, before[i], after[i])
		}
	}
	if got.Changed != 0 || after[3][0]["line_sha"] != lineSHA(line) ||
		len(after[6]) != 1 || after[6][0]["raw"] != line {
		t.Fatalf("changed %v, seen %v, raw %v", got.Changed, after[3], after[6])
	}
}

func TestR_pa_129_ASupersededOrResolvedLineArchivesTheEntry(t *testing.T) {
	for line, source := range map[string]string{dSup: "import:superseded", dRes: "import:resolved:use port 1"} {
		t.Run(source, func(t *testing.T) {
			e, path, _ := dSetup(t, dRule)
			dAsk(t, path, "Q1", "1", "review", "pending")
			got := dChange(t, e, path, line)
			if want := []string{"1 archived " + source}; !reflect.DeepEqual(dEntries(t, path), want) {
				t.Fatalf("entries %v, want %v", dEntries(t, path), want)
			}
			q := f28Rows(t, path, "SELECT status, answer_source FROM questions")
			raw := f28Rows(t, path, "SELECT raw FROM import_lines")
			if got.Changed != 0 || q[0]["status"] != "moot" || q[0]["answer_source"] != source ||
				len(raw) != 1 || raw[0]["raw"] != line {
				t.Fatalf("changed %v, question %v, raw %v", got.Changed, q, raw)
			}
		})
	}
}

// dActs are the ways that show an act of the owner on D1.
var dActs = map[string]func(t *testing.T, path string){
	"command": func(t *testing.T, path string) {
		dExec(t, path, "UPDATE entries SET status = 'archived', status_source = 'typed:owner'")
	},
	"review":       func(t *testing.T, path string) { dAsk(t, path, "Q1", "1", "review", "answered") },
	"review_level": func(t *testing.T, path string) { dAsk(t, path, "Q1", "1", "review_level", "answered") },
}

func TestR_pa_131_AnEntryWithAnOwnerActIsNotArchived(t *testing.T) {
	for name, act := range dActs {
		for _, line := range []string{dSup, dRes} {
			t.Run(name+line, func(t *testing.T) {
				e, path, _ := dSetup(t, dRule)
				act(t, path)
				before := s9State(t, path)
				got := dChange(t, e, path, line)
				after := s9State(t, path)
				// The command act has archived the entry: there is nothing to ask.
				if name == "command" {
					if got.Changed != 1 || !reflect.DeepEqual(before, after) || len(daPending(t, path)) != 0 {
						t.Fatalf("changed %v:\n%v\n%v", got.Changed, before, after)
					}
					return
				}
				// meta, entries, import_map, sources, links
				for _, i := range []int{0, 1, 2, 4, 5} {
					if !reflect.DeepEqual(before[i], after[i]) {
						t.Fatalf("table %d changed:\n%v\n%v", i, before[i], after[i])
					}
				}
				if p := daPending(t, path); got.Changed != 0 || !slices.Equal(p, []string{`1 ["review"]`}) ||
					after[3][0]["line_sha"] != lineSHA(line) || len(after[6]) != 1 || after[6][0]["raw"] != line {
					t.Fatalf("changed %v, pending %v, seen %v, raw %v", got.Changed, p, after[3], after[6])
				}
			})
		}
	}
}

func TestR_pa_31_AChangedLineOfAnActedEntryAsksAboutTheNewText(t *testing.T) {
	for name, act := range dActs {
		t.Run(name, func(t *testing.T) {
			e, path, prefix := dSetup(t, dRule)
			act(t, path)
			old := "SELECT * FROM entries WHERE id = '" + prefix + "-D1'"
			before := f28Rows(t, path, old)
			got := dChange(t, e, path, "- D1 [2026-11-01] [rule] use port 2 | why: w")
			id := daNew(t, path)
			q := f28Rows(t, path, "SELECT text, strict, chain FROM questions WHERE status = 'pending' AND entry_id = '"+id+"'")
			if id == prefix+"-D1" || len(q) != 1 || q[0]["strict"] != int64(1) || q[0]["chain"] != nil ||
				!strings.Contains(q[0]["text"].(string), `"use port 2"`) {
				t.Fatalf("new %s, question %v", id, q)
			}
			if !reflect.DeepEqual(before, f28Rows(t, path, old)) || got.Changed != 0 ||
				!reflect.DeepEqual(got.NewRules, []string{id}) {
				t.Fatalf("old %v, output %+v", f28Rows(t, path, old), got)
			}
		})
	}
}

func TestR_pa_130_AChangedLineMakesANewEntryInPlaceOfTheOld(t *testing.T) {
	for name, line := range map[string]string{
		"text": `- D1 [2026-11-01] [rule] use port 2 | why: w | user: "use port two"`,
		"why":  "- D1 [2026-11-01] [rule] use port 1 | why: other",
		"kind": "- D1 [2026-11-01] [task] use port 1 | why: w",
	} {
		t.Run(name, func(t *testing.T) {
			e, path, prefix := dSetup(t, dRule)
			// A review_rest answer is no owner act.
			dExec(t, path, "UPDATE entries SET status = 'active', status_source = 'rest:x'")
			got := dChange(t, e, path, line)
			rows := f28Rows(t, path, "SELECT num, status, id FROM entries ORDER BY num")
			if len(rows) != 2 || rows[0]["status"] != "archived" || rows[1]["num"].(int64) <= 1000 {
				t.Fatalf("entries %v", rows)
			}
			id := rows[1]["id"]
			links := f28Rows(t, path, "SELECT from_id, to_id, type FROM links")
			m := f28Rows(t, path, "SELECT new_id FROM import_map")
			if len(links) != 1 || links[0]["from_id"] != id || links[0]["to_id"] != prefix+"-D1" ||
				links[0]["type"] != "replaces" || len(m) != 1 || m[0]["new_id"] != id || got.Changed != 0 {
				t.Fatalf("links %v, map %v, changed %v", links, m, got.Changed)
			}
			if isRule := name != "kind"; isRule != reflect.DeepEqual(got.NewRules, []string{id.(string)}) {
				t.Fatalf("new rules %v", got.NewRules)
			}
			if n := len(f28Rows(t, path, "SELECT 1 FROM sources")); name == "text" && n != 1 {
				t.Fatalf("%d sources", n)
			}
		})
	}
}

func TestR_pa_130_TheMappedEntryFollowsReplaces(t *testing.T) {
	e, path, prefix := dSetup(t, dRule, "- D2 [2026-11-01] [rule] use port 7 | why: w")
	dExec(t, path, `INSERT INTO links (from_id, to_id, type, created_at, source)
		VALUES ('`+prefix+`-D2', '`+prefix+`-D1', 'replaces', 'x', 'typed:owner')`)
	before := dEntries(t, path)
	// D1 now reads as its successor D2 does: nothing but the hash is new.
	got := dChange(t, e, path, "- D1 [2026-11-01] [rule] use port 7 | why: w", "- D2 [2026-11-01] [rule] use port 7 | why: w")
	if got.Changed != 0 || !reflect.DeepEqual(before, dEntries(t, path)) {
		t.Fatalf("changed %v, entries %v", got.Changed, dEntries(t, path))
	}
}

func TestR_pa_129_TheLinkOfASupLineIsNotFollowed(t *testing.T) {
	newer := "- D2 [2026-11-01] [rule] use port 2 | why: w"
	old := "- D1 [2026-11-01] SUPERSEDED by D2 [2026-11-03]: use port 1 | because: "
	e, path, _ := dSetup(t, old+"x", newer)
	before := dEntries(t, path)
	got := dChange(t, e, path, old+"y", newer)
	if got.Changed != 0 || !reflect.DeepEqual(before, dEntries(t, path)) {
		t.Fatalf("changed %v, entries %v", got.Changed, dEntries(t, path))
	}
}

// dKill fails the last write of a changed line, as a kill would, and wants no
// half state; the next run does the whole line.
func dKill(t *testing.T, table, line string) {
	e, path, _ := dSetup(t, dRule)
	dExec(t, path, "CREATE TRIGGER kill BEFORE INSERT ON "+table+" BEGIN SELECT RAISE(ABORT, 'kill'); END")
	before := s9State(t, path)
	s9Ledger(t, "r-key", e.root, line)
	if code, out := f28Pa("migrate", "run", "--delta"); code == 0 {
		t.Fatalf("delta: %s", out)
	}
	if after := s9State(t, path); !reflect.DeepEqual(before[1:], after[1:]) { // but the floor in meta
		t.Fatalf("half state:\n%v\n%v", before, after)
	}
	dExec(t, path, "DROP TRIGGER kill")
	if got := dChange(t, e, path, line); got.Changed != 0 || !strings.Contains(dEntries(t, path)[0], "archived") {
		t.Fatalf("changed %v, entries %v", got.Changed, dEntries(t, path))
	}
}

func TestR_pa_129_AKillLeavesNoHalfState(t *testing.T) { dKill(t, "import_lines", dSup) }

func TestR_pa_130_AKillLeavesNoHalfState(t *testing.T) {
	dKill(t, "import_seen", "- D1 [2026-11-01] [rule] use port 2 | why: w")
}

// dHeld adds a held save num that contradicts entry old, with its open conflict
// and its pending question.
func dHeld(t *testing.T, path, prefix, num, old, priority, reasons string) {
	t.Helper()
	id := prefix + "-D" + num
	dExec(t, path, `INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, labels, created_at, changed_at, changed_chain, content_hash)
		SELECT '`+id+`', project_id, `+num+`, 'rule', 'never use port `+num+`', '', '', 0, '`+priority+`', 'proposed', 1,
		trust, origin, '', 'x', 'x', 'c', 'h' FROM entries WHERE num = 1`)
	dExec(t, path, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C`+num+`', '`+id+`', '`+prefix+`-D`+old+`', 'contradiction', 0.5, 'polarity', 'open', 'x')`)
	dExec(t, path, `INSERT INTO questions (id, tag, entry_id, conflict_id, chain, reasons, strict, text, options,
		status, asked_at) VALUES ('Q`+num+`', 'Q`+num+`', '`+id+`', 'C`+num+`', 'c', '`+reasons+`', 0, 't',
		'["a","b"]', 'pending', 'x')`)
}

func TestR_pa_130_AHeldSaveOfAClosedConflictIsReleasedOrAskedAgain(t *testing.T) {
	for name, line := range map[string]string{"archive": dSup, "replace": "- D1 [2026-11-01] [rule] keep logs short | why: w"} {
		t.Run(name, func(t *testing.T) {
			e, path, prefix := dSetup(t, dRule, "- D2 [2026-11-01] [rule] use port 7 | why: w")
			dHeld(t, path, prefix, "500", "1", "important", `["conflict"]`)
			dHeld(t, path, prefix, "501", "1", "critical", `["conflict","critical"]`)
			dHeld(t, path, prefix, "502", "2", "important", `["conflict"]`)
			dChange(t, e, path, line, "- D2 [2026-11-01] [rule] use port 7 | why: w")

			rows := f28Rows(t, path, `SELECT num, status, hold, COALESCE(status_source, '') AS source, content_hash, text
				FROM entries WHERE num BETWEEN 500 AND 502 ORDER BY num`)
			hash := store.ContentHash("rule", "never use port 500", "", "important", "proposed", 0, 1)
			if rows[0]["hold"] != int64(0) || rows[0]["status"] != "proposed" || rows[0]["source"] != "code" ||
				rows[0]["content_hash"] != hash || rows[1]["hold"] != int64(1) || rows[2]["hold"] != int64(1) {
				t.Fatalf("entries %v", rows)
			}
			q := f28Rows(t, path, `SELECT entry_id, status, reasons, COALESCE(chain, '') AS chain FROM questions
				WHERE status = 'pending' ORDER BY entry_id`)
			if len(q) != 2 || q[0]["entry_id"] != prefix+"-D501" || q[0]["reasons"] != `["critical"]` ||
				q[0]["chain"] != "c" || q[1]["entry_id"] != prefix+"-D502" || q[1]["reasons"] != `["conflict"]` {
				t.Fatalf("questions %v", q)
			}
		})
	}
}

// A newer run stores its line between the read and the write of this one.
func TestR_pa_130_ALineThatAnotherRunStoredIsLeft(t *testing.T) {
	e, path, _ := dSetup(t, dRule)
	dExec(t, path, `CREATE TRIGGER other AFTER INSERT ON entries
		BEGIN UPDATE import_seen SET line_sha = 'newer' WHERE old_id = 'D1'; END`)
	s9Ledger(t, "r-key", e.root, "- D1 [2026-11-01] [rule] use port 2 | why: w", "- D2 [2026-11-01] [rule] use port 7 | why: w")
	code, got, raw := dDelta(t)
	if code != 0 || got.Changed != 1 {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	if rows := f28Rows(t, path, "SELECT 1 FROM entries WHERE text = 'use port 2'"); len(rows) != 0 {
		t.Fatalf("the older line was written")
	}
}

func TestR_pa_127_APipeForALedgerIsNotRead(t *testing.T) {
	dSetup(t, s9Line(1, "one"))
	if err := os.Remove(dLedger("r-key")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(dLedger("r-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := f28Pa("migrate", "run", "--delta"); code == 0 || strings.Contains(out, "applied") {
		t.Fatalf("delta: exit %d %s", code, out)
	}
}

func TestR_pa_127_AKeyThatIsNoFolderNameIsRefused(t *testing.T) {
	e, _, _ := dSetup(t, s9Line(1, "one"))
	run := filepath.Join(e.home, "migrate", "run.json")
	data, err := os.ReadFile(run)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"../r-key"`, `"/"`} {
		if err := os.WriteFile(run, []byte(strings.Replace(string(data), `"r-key"`, key, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out := f28Pa("migrate", "run", "--delta"); code == 0 || strings.Contains(out, "applied") {
			t.Fatalf("delta %s: exit %d %s", key, code, out)
		}
	}
}

const (
	dHit  = "- D1 [2026-11-01] [rule] use port 2 | why: w"
	dMiss = "- D1 [2026-11-01] [rule] keep logs short | why: w"
)

// dHeldState lists "num status hold" of the held saves, their pending questions
// and the conflicts of the file.
func dHeldState(t *testing.T, path string) (entries, pending, conflicts []string) {
	t.Helper()
	list := func(q string) (out []string) {
		for _, r := range f28Rows(t, path, q) {
			out = append(out, r["s"].(string))
		}
		return out
	}
	return list("SELECT num || ' ' || status || ' ' || hold AS s FROM entries WHERE num BETWEEN 500 AND 502 ORDER BY num"),
		daPending(t, path),
		list(`SELECT e.num || ' ' || c.status || ' ' || o.num AS s FROM conflicts c JOIN entries e ON e.id = c.new_id
			JOIN entries o ON o.id = c.old_id ORDER BY e.num, c.status`)
}

// dWantNew checks the new conflict question of the held save num.
func dWantNew(t *testing.T, path, num, newID, chain string) {
	t.Helper()
	q := f28Rows(t, path, `SELECT q.id, q.tag, q.text, q.options, q.conflict_id, COALESCE(q.chain, '') AS chain,
		c.old_id, c.type, c.reason FROM questions q JOIN conflicts c ON c.id = q.conflict_id
		JOIN entries e ON e.id = q.entry_id WHERE q.status = 'pending' AND e.num = `+num)
	if len(q) != 1 || q[0]["old_id"] != newID || q[0]["chain"] != chain || q[0]["type"] != "contradiction" ||
		q[0]["reason"] != "polarity" || q[0]["options"] != `["Use new","Keep old","Keep both"]` ||
		q[0]["conflict_id"] == "C"+num || !strings.Contains(q[0]["text"].(string), "conflicts with "+newID+`. Old: "use port 2"`) ||
		!strings.Contains(q[0]["text"].(string), "[q:"+q[0]["tag"].(string)+"]") {
		t.Fatalf("question %v", q)
	}
}

func TestR_pa_197_AHeldSaveThatContradictsTheNewEntryGetsANewConflict(t *testing.T) {
	e, path, prefix := dSetup(t, dRule)
	dHeld(t, path, prefix, "500", "1", "important", `["conflict"]`)
	dHeld(t, path, prefix, "501", "1", "important", `["conflict","flag"]`)
	dChange(t, e, path, dHit)
	entries, pending, conflicts := dHeldState(t, path)
	id := daNew(t, path)
	num := strings.TrimPrefix(id, prefix+"-D")
	if !slices.Equal(entries, []string{"500 proposed 1", "501 proposed 1"}) ||
		!slices.Equal(pending, []string{`500 ["conflict"]`, `501 ["conflict","flag"]`}) ||
		!slices.Equal(conflicts, []string{"500 moot 1", "500 open " + num, "501 moot 1", "501 open " + num}) {
		t.Fatalf("entries %v, pending %v, conflicts %v", entries, pending, conflicts)
	}
	dWantNew(t, path, "500", id, "c")
	dWantNew(t, path, "501", id, "c")
	ids := f28Rows(t, path, "SELECT COUNT(DISTINCT id) AS n, COUNT(DISTINCT tag) AS m FROM questions")
	if ids[0]["n"] != int64(4) || ids[0]["m"] != int64(4) {
		t.Fatalf("ids %v", ids)
	}
}

func TestR_pa_197_WithNoHitTheReasonsThatStayApply(t *testing.T) {
	for name, line := range map[string]string{"rule": dMiss,
		"task":       "- D1 [2026-11-01] [task] use port 2 | why: w",
		"superseded": dSup} {
		t.Run(name, func(t *testing.T) {
			e, path, prefix := dSetup(t, dRule)
			dHeld(t, path, prefix, "500", "1", "important", `["conflict"]`)
			dHeld(t, path, prefix, "501", "1", "important", `["conflict","flag"]`)
			dChange(t, e, path, line)
			entries, pending, conflicts := dHeldState(t, path)
			if !slices.Equal(entries, []string{"500 proposed 0", "501 proposed 1"}) ||
				!slices.Equal(pending, []string{`501 ["flag"]`}) ||
				!slices.Equal(conflicts, []string{"500 moot 1", "501 moot 1"}) {
				t.Fatalf("entries %v, pending %v, conflicts %v", entries, pending, conflicts)
			}
		})
	}
}

func TestR_pa_197_AHeldSaveWithNoQuestionGetsTheConflictOnly(t *testing.T) {
	e, path, prefix := dSetup(t, dRule)
	dHeld(t, path, prefix, "500", "1", "important", `["conflict"]`)
	dExec(t, path, "DELETE FROM questions")
	dChange(t, e, path, dHit)
	entries, pending, conflicts := dHeldState(t, path)
	num := strings.TrimPrefix(daNew(t, path), prefix+"-D")
	if !slices.Equal(entries, []string{"500 proposed 1"}) || len(pending) != 0 ||
		!slices.Equal(conflicts, []string{"500 moot 1", "500 open " + num}) {
		t.Fatalf("entries %v, pending %v, conflicts %v", entries, pending, conflicts)
	}
}

func TestR_pa_197_AKillLeavesNoHalfState(t *testing.T) {
	e, path, prefix := dSetup(t, dRule)
	dHeld(t, path, prefix, "500", "1", "important", `["conflict"]`)
	dExec(t, path, "CREATE TRIGGER kill BEFORE INSERT ON conflicts BEGIN SELECT RAISE(ABORT, 'kill'); END")
	before := s9State(t, path)
	_, _, conflicts := dHeldState(t, path)
	s9Ledger(t, "r-key", e.root, dHit)
	if code, out := f28Pa("migrate", "run", "--delta"); code == 0 {
		t.Fatalf("delta: %s", out)
	}
	_, pending, after := dHeldState(t, path)
	if !reflect.DeepEqual(before[1:], s9State(t, path)[1:]) || !slices.Equal(conflicts, after) ||
		!slices.Equal(pending, []string{`500 ["conflict"]`}) {
		t.Fatalf("half state: pending %v, conflicts %v", pending, after)
	}
	dExec(t, path, "DROP TRIGGER kill")
	dChange(t, e, path, dHit)
	dWantNew(t, path, "500", daNew(t, path), "c")
}
