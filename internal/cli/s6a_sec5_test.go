package cli

// Step 5 of s6a-word-recall: pa recall in word mode (LLD 9.2, 9.3, 9.5, J.5;
// contract S6A5).

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

type s6aMsg struct{ sid, ts, text string }

// s6aIndex gives an app and the index file of its project with one file of each
// sid and the rows msgs, at lines 1, 2 and so on.
func s6aIndex(t *testing.T, msgs ...s6aMsg) (*app, *sql.DB, *bytes.Buffer) {
	t.Helper()
	t.Setenv("PA_TZ", "UTC")
	e := s6aSetup(t)
	a, path := e.a, e.index
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), recall.Make(path)); err != nil {
		t.Fatal(err)
	}
	index, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { index.Close() })
	for i, m := range msgs {
		_, err := index.Exec("INSERT OR IGNORE INTO files (path, sid, chain, off, size, mtime) VALUES (?, ?, ?, 0, 0, 0)", m.sid, m.sid, m.sid)
		_, err2 := index.Exec("INSERT INTO msgs (id, path, line, ts, role, text) VALUES (?, ?, ?, ?, 'user', ?)", i+1, m.sid, i+1, m.ts, m.text)
		_, err3 := index.Exec("INSERT INTO msgs_fts (rowid, text) VALUES (?, ?)", i+1, m.text)
		if err := errors.Join(err, err2, err3); err != nil {
			t.Fatal(err)
		}
	}
	out := &bytes.Buffer{}
	a.stdout = out
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	return a, index, out
}

func s6aRecall(t *testing.T, a *app, out *bytes.Buffer, args ...string) string {
	t.Helper()
	out.Reset()
	if err := a.recall(append(args, "--project", "PP")); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestSEC9_2_HitLineAndCut(t *testing.T) {
	long := strings.Repeat("é ", 200) + "needle\u202e\n" + strings.Repeat("ü ", 200)
	msgs := []s6aMsg{{"cccc3333-0000", "2026-12-02T09:15:00.000Z", long}, {"cccc3333-9999", "", "a\x1bneedle"}}
	for range 48 {
		msgs = append(msgs, s6aMsg{"dddd", "2026-12-01T00:00:00.000Z", "filler " + strings.Repeat("x", 290)})
	}
	a, _, out := s6aIndex(t, msgs...)
	lines := strings.Split(s6aRecall(t, a, out, "needle"), "\n")
	if len(lines) != 4 || lines[0] != "mode: word only (meaning off: no_vectors)" ||
		lines[1] != "cccc3333-9:2 0000-00-00 00:00 user [word]: a needle" {
		t.Fatalf("lines: %q", lines)
	}
	snippet, ok := strings.CutPrefix(lines[2], "cccc3333-0:1 2026-12-02 09:15 user [word]: ")
	if !ok || len(snippet) > 300 || !utf8.ValidString(snippet) || !strings.Contains(snippet, "needle  ü") {
		t.Fatalf("snippet: %q", lines[2])
	}
	cut := s6aRecall(t, a, out, "filler", "--limit=50", "--mode", "word")
	if len(cut) > 12000 || len(cut) < 11500 || !strings.HasSuffix(cut, "\n"+recallCut) ||
		!strings.HasPrefix(cut, "mode: word only (meaning off: mode_word)\ndddd:") {
		t.Fatalf("cut output of %d bytes", len(cut))
	}
	if got := s6aRecall(t, a, out, "absent"); got != "0 hits\n" {
		t.Fatalf("no hit: %q", got)
	}

	// The snippet is of the first typed pattern, also when 50 other rows are better for it.
	msgs = []s6aMsg{{"s1", "2026-12-02T09:00:00.000Z", "zebra " + strings.Repeat("filler ", 80) + "yak"}}
	for range 60 {
		msgs = append(msgs, s6aMsg{"s2", "2026-12-01T00:00:00.000Z", "zebra zebra zebra"})
	}
	a, _, out = s6aIndex(t, msgs...)
	for _, line := range strings.Split(s6aRecall(t, a, out, "zebra", "yak", "--limit", "50"), "\n") {
		if snippet, ok := strings.CutPrefix(line, "s1:1 2026-12-02 09:00 user [word]: "); ok && strings.HasPrefix(snippet, "zebra filler") {
			return
		}
	}
	t.Fatalf("no snippet of zebra: %q", out)
}

func TestSEC9_3_QueryTokens(t *testing.T) {
	a, _, out := s6aIndex(t, s6aMsg{"s1", "2026-12-02T09:00:00.000Z", "don’t rename foo_bar in file-name.go at the café"},
		s6aMsg{"s2", "2026-12-02T09:00:00.000Z", "port 9090 and \u0939\u0948 restarts"})
	for pattern, line := range map[string]string{
		"don't": "s1:1", "foo_bar": "s1:1", "file-name.go": "s1:1", "CAFE.": "s1:1", "cafe\u0301": "s1:1",
		"port 9090": "s2:2", "9090 resta": "s2:2", "\u0939\u0948": "s2:2",
		"resta port": "", "is port": "", "port 8080": "",
	} {
		got := s6aRecall(t, a, out, pattern)
		if line == "" && got != "0 hits\n" || line != "" && (strings.Count(got, "\n") != 2 || !strings.Contains(got, "\n"+line+" ")) {
			t.Errorf("%q: %q", pattern, got)
		}
	}
	for _, pattern := range []string{"", "a ?", "c++", "\u093e\u093e"} {
		if _, ok := recall.ParseQuery(pattern); ok {
			t.Errorf("%q has a token", pattern)
		}
		if err := a.recall([]string{"port", pattern}); !errors.Is(err, recallUsage) {
			t.Errorf("%q: %v", pattern, err)
		}
	}
}

func TestSEC9_5_RRFOrder(t *testing.T) {
	// Line 3 is in both lists; lines 1 and 2 are first in one list each.
	a, _, out := s6aIndex(t, s6aMsg{"s1", "2026-12-02T09:00:00.000Z", "alpha"},
		s6aMsg{"s1", "2026-12-02T09:01:00.000Z", "beta"},
		s6aMsg{"s1", "2026-12-02T08:00:00.000Z", "alpha beta and many more words that lower the rank"})
	var ids []string
	for _, line := range strings.Split(s6aRecall(t, a, out, "alpha", "beta"), "\n")[1:] {
		id, _, _ := strings.Cut(line, " ")
		ids = append(ids, id)
	}
	if got := strings.Join(ids, " "); got != "s1:3 s1:2 s1:1 " {
		t.Fatalf("order: %q", got)
	}
}
