package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// unreadHome has one chat for each state of a transcript, each with words of 29,
// 31, 89 and 91 days. distill_off is 500 in every session.
func unreadHome(t *testing.T) string {
	t.Helper()
	t.Setenv("PA_NO_LAUNCHD", "1")
	t.Setenv("PA_NO_SPAWN", "1")
	home := nightHome(t)
	dir := t.TempDir()
	file := func(name string, size int) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	unread, read, gone := file("unread", 1500), file("read", 1499), filepath.Join(dir, "gone")
	now := nightApp(t, home).now
	for chain, sessions := range map[string][]struct {
		transcript  string
		interactive int
	}{
		"unread": {{unread, 1}},
		"read":   {{read, 1}},
		"gone":   {{gone, 1}},
		"both":   {{gone, 1}, {unread, 1}},
		"mixed":  {{read, 1}, {unread, 1}},
		"agent":  {{unread, 0}, {gone, 0}},
		"none":   nil,
	} {
		mdExec(t, home, "INSERT INTO chains (chain, created_at) VALUES (?, 'then')", chain)
		for n, s := range sessions {
			mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, interactive, distill_off)
				VALUES (?, ?, ?, '/x', 'then', ?, 500)`, fmt.Sprint(chain, n), chain, s.transcript, s.interactive)
		}
		for _, days := range []int{29, 31, 89, 91} {
			mdExec(t, home, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
				VALUES (?, 's', ?, 'typed', 'w', 'h', ?)`, fmt.Sprintf("%s-%d", chain, days), chain,
				now.AddDate(0, 0, -days).Format(logx.TimeFormat))
		}
	}
	return home
}

// kept are the rows of unreadHome that still hold words.
func kept(t *testing.T, home string) (ids []string) {
	t.Helper()
	for _, r := range f28Rows(t, store.Path(home, "common"),
		"SELECT source_id FROM owner_inputs WHERE words = 'w' ORDER BY source_id") {
		ids = append(ids, fmt.Sprint(r["source_id"]))
	}
	return ids
}

func TestR_pa_192_UnreadWordsStayUpTo90Days(t *testing.T) {
	home := unreadHome(t)
	mdRun(t, "nightly")
	want := []string{"agent-29", "both-29", "both-31", "both-89", "gone-29", "mixed-29", "mixed-31", "mixed-89",
		"none-29", "read-29", "unread-29", "unread-31", "unread-89"}
	if got := kept(t, home); !slices.Equal(got, want) {
		t.Errorf("kept %v", got)
	}
	// unread-91, mixed-91, both-91 and gone-31, -89, -91.
	mdRun(t, "nightly")
	lines := sweepLines(t, home, "owner_words_unread")
	if len(lines) != 1 || lines[0]["rows"] != float64(6) {
		t.Errorf("owner_words_unread: %v", lines)
	}
}

func TestR_pa_192_NoLineForNoUnreadWords(t *testing.T) {
	t.Setenv("PA_NO_LAUNCHD", "1")
	t.Setenv("PA_NO_SPAWN", "1")
	home := nightHome(t)
	mdRun(t, "nightly")
	if got := sweepLines(t, home, "owner_words_unread"); got != nil {
		t.Errorf("owner_words_unread: %v", got)
	}
}

func TestR_pa_192_AFailedBackupKeepsEveryWord(t *testing.T) {
	home := unreadHome(t)
	want := kept(t, home)
	a := nightApp(t, home)
	damage(t, home)
	if err := a.nightly(nil); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("error %v", err)
	}
	if got := kept(t, home); !slices.Equal(got, want) {
		t.Errorf("kept %v", got)
	}
}
