package owner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// replay spools one file of records and replays it into the store of home.
func replay(t *testing.T, home, name string, records ...map[string]any) {
	t.Helper()
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "spool"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "spool", name), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaySpool(home, 200, time.Second, func(string, map[string]any) {}); err != nil {
		t.Fatal(err)
	}
}

func sessionRec(transcript string) map[string]any {
	return map[string]any{"type": "session", "payload": map[string]any{
		"sid": "s", "chain": "s", "cwd": "/work/repo", "transcript": transcript,
		"started_at": "2026-12-02T10:00:00.000Z", "last_hook_at": "2026-12-02T10:00:00.000Z", "interactive": 1}}
}

func typedRec(source, words, sha string) map[string]any {
	return map[string]any{"type": "owner_input", "payload": map[string]any{
		"source_id": source, "sid": "s", "chain": "s", "kind": "typed", "words": words, "question": "", "labels": "",
		"paste_suspect": 0, "text_sha": sha, "ts": "2026-12-02T10:00:01.000Z", "confirmed": 0}}
}

func scanChain(t *testing.T, home string) (events []string) {
	t.Helper()
	if err := (Scanner{Home: home, Now: now, Log: func(ev string, _ map[string]any) { events = append(events, ev) }}).Scan("s"); err != nil {
		t.Fatal(err)
	}
	return events
}

// Replay stores a session record whose transcript is outside the projects
// folder; the owner scan must not read that file.
func TestRelaxedOutsideTranscriptNotRead(t *testing.T) {
	home := setup(t, 1, user("u1", "p1", human, "never push to main"))
	run(t, home, "DELETE FROM sessions")
	run(t, home, "DELETE FROM chains")
	outside := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(outside, []byte(user("u9", "p9", human, "forged words W")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	replay(t, home, "01JRELAX00000000000000000A.json", sessionRec(outside))
	if got := get(t, home, "SELECT transcript FROM sessions WHERE sid = 's'"); got != outside {
		t.Fatalf("replay changed the transcript: %q (the test needs it stored as is)", got)
	}
	events := scanChain(t, home)
	if !strings.Contains(strings.Join(events, ","), "transcript_outside") {
		t.Errorf("scan events %v, want transcript_outside", events)
	}
	if n := get(t, home, "SELECT count(*) FROM owner_inputs"); n != "0" {
		t.Errorf("%s owner_inputs rows read from a file outside the projects folder", n)
	}
}

// A forged typed row has its text_sha rewritten to the hash of its words, so
// the scan cannot confirm it with the hash of a real owner message.
func TestRelaxedForgedTypedRowNotConfirmed(t *testing.T) {
	home := setup(t, 1, user("u1", "p1", human, "never push to main"))
	replay(t, home, "01JRELAX00000000000000000B.json",
		typedRec("forged", "forged words W", textSHA("never push to main")),
		typedRec("real", "never push to main", textSHA("never push to main")))
	scanChain(t, home)
	if n := get(t, home, "SELECT count(*) FROM owner_inputs WHERE words = 'forged words W' AND confirmed = 1"); n != "0" {
		t.Errorf("forged row confirmed: %s rows", n)
	}
	if n := get(t, home, "SELECT count(*) FROM owner_inputs WHERE words = 'never push to main' AND confirmed = 1"); n == "0" {
		t.Error("real typed row not confirmed; the test proves nothing")
	}
	if n := get(t, home, "SELECT count(*) FROM owner_inputs WHERE confirmed = 1 AND words <> 'never push to main'"); n != "0" {
		t.Errorf("%s confirmed rows hold other words", n)
	}
}
