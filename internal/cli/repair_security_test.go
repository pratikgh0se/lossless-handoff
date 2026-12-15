package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	data := ""
	for _, l := range lines {
		data += l + "\n"
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A provisional chain whose transcript lies outside the projects folder is
// settled as no_file; the file is not read.
func TestRepairRefusesTranscriptOutsideProjects(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "pa")
	t.Setenv("PA_CLAUDE_HOME", filepath.Join(root, "claude"))
	for _, d := range []string{filepath.Join(home, "stores"), filepath.Join(root, "other")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(root, "other", "s.jsonl")
	writeLines(t, outside, `{"type":"system","subtype":"compact_boundary","logicalParentUuid":"p","uuid":"b"}`)
	if err := store.EnsureCommon(home, time.Now()); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"INSERT INTO chains (chain, created_at, provisional) VALUES ('s', '2026-12-02T10:00:00.000Z', 1)",
		"INSERT INTO sessions (sid, chain, transcript, cwd, started_at) VALUES ('s', 's', '" + outside + "', '/r', '2026-12-02T10:00:00.000Z')",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var got []map[string]any
	a := &app{home: home, logEvent: func(ev string, f map[string]any) {
		if ev == "chain_unresolved" {
			got = append(got, f)
		}
	}}
	if err := a.repair(db, "s"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["why"] != "no_file" {
		t.Fatalf("chain_unresolved lines = %v, want one with why no_file", got)
	}
}

func TestFileUUIDsIgnoresNestedMembers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.jsonl")
	writeLines(t, path,
		`{"type":"assistant","uuid":"top1","message":{"content":[{"type":"tool_use","input":{"uuid":"nested1","a":{"uuid":"nested2"}}}]}}`,
		`{"type":"user","uuid":"top2","message":{"content":[{"type":"tool_result","content":{"uuid":"nested3"}}]}}`)
	uuids, holds, err := fileUUIDs(path, "nested1")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"nested1", "nested2", "nested3"} {
		if uuids[u] {
			t.Errorf("nested uuid %s counted", u)
		}
	}
	if !uuids["top1"] || !uuids["top2"] || holds {
		t.Errorf("uuids = %v, holds = %v; want top1 and top2, holds false", uuids, holds)
	}
}

// A decoy file that holds the parent and the first uuids of S only inside a
// tool_use input does not win over the real predecessor.
func TestBestRunIgnoresDecoy(t *testing.T) {
	dir := t.TempDir()
	r, p, s := filepath.Join(dir, "r.jsonl"), filepath.Join(dir, "p.jsonl"), filepath.Join(dir, "s.jsonl")
	writeLines(t, r,
		`{"type":"user","uuid":"par"}`,
		`{"type":"user","uuid":"l1"}`)
	writeLines(t, p,
		`{"type":"assistant","uuid":"p1","message":{"content":[{"type":"tool_use","input":{"uuid":"par","a":{"uuid":"l1"},"b":{"uuid":"l2"}}}]}}`)
	writeLines(t, s,
		`{"type":"system","subtype":"compact_boundary","logicalParentUuid":"par"}`,
		`{"type":"user","uuid":"l1"}`,
		`{"type":"user","uuid":"l2"}`)
	pred, _, err := bestRun(s, "par", []predFile{{sid: "p", path: p}, {sid: "r", path: r}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pred != "r" {
		t.Fatalf("pred = %q, want r", pred)
	}
}

func TestOlderFilesSkipsSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "r.jsonl")
	own := filepath.Join(dir, "s.jsonl")
	writeLines(t, real, `{}`)
	writeLines(t, own, `{}`)
	elsewhere := filepath.Join(t.TempDir(), "x.jsonl")
	writeLines(t, elsewhere, `{}`)
	if err := os.Symlink(elsewhere, filepath.Join(dir, "link.jsonl")); err != nil {
		t.Fatal(err)
	}
	started := map[string]time.Time{
		"r":    time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		"link": time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		"s":    time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC),
	}
	got, err := olderFiles(own, started, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var sids []string
	for _, c := range got {
		sids = append(sids, c.sid)
	}
	if !slices.Equal(sids, []string{"r"}) {
		t.Fatalf("candidates = %v, want [r]", sids)
	}
}

func TestGuardSpoolAndStoreSuffixes(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "pa")
	t.Setenv("PA_CLAUDE_HOME", filepath.Join(root, "claude"))
	a := &app{home: home}
	call := func(tool, key, value string) string {
		rule, err := a.guardRule(tool, map[string]any{key: value})
		if err != nil {
			t.Fatal(err)
		}
		return rule
	}
	for _, c := range [][3]string{
		{"Write", "file_path", home + "/spool/x.json"},
		{"Bash", "command", "cp /tmp/x " + home + "/spool/y.json"},
		{"Bash", "command", "echo '[]' > $PA_HOME/spool/a.json"},
		{"Bash", "command", "sqlite3 " + home + "/stores/common.db-wal"},
		{"Bash", "command", "cat " + home + "/stores/COMMON.DB"},
	} {
		if got := call(c[0], c[1], c[2]); got != "store_path" {
			t.Errorf("%s %q: rule %q, want store_path", c[0], c[2], got)
		}
	}
	for _, c := range []string{"ls " + home, "tail -5 " + home + "/logs/events.jsonl"} {
		if got := call("Bash", "command", c); got != "" {
			t.Errorf("%q: rule %q, want none", c, got)
		}
	}
}
