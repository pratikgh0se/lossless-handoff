package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoverAndReplay(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	db := recoverStore(t, home, now)
	defer db.Close()
	logged := map[string]int{}
	logEvent := func(ev string, _ map[string]any) { logged[ev]++ }
	if err := RecoverClaims(home, []string{Path(home, "common")}, now, logEvent); err != nil {
		t.Fatal(err)
	}
	writeReplayFiles(t, home)
	if err := ReplaySpool(home, 3, Wait, logEvent); err != nil {
		t.Fatal(err)
	}
	checkReplayed(t, db, home, logged)
}

// recoverStore makes the home and the common file with the claims to recover.
func recoverStore(t *testing.T, home string, now time.Time) *sql.DB {
	for _, d := range []string{"stores", "spool"} {
		if err := os.Mkdir(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := EnsureCommon(home, now); err != nil {
		t.Fatal(err)
	}
	db, err := OpenWrite(Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO chains (chain, created_at) VALUES ('c', 'now');
		INSERT INTO sessions (sid, chain, transcript, cwd, started_at) VALUES ('s', 'c', 't', '/', '2026-12-02T09:00:00.000Z');
		INSERT INTO applied VALUES ('applied', 'now');
		INSERT INTO consumed VALUES ('a', 'answer', '*', '2026-12-02T09:59:00.000Z', 'claimed', 'applied'),
			('b', 'answer', '*', '2026-12-02T09:59:00.000Z', 'claimed', 'lost'),
			('c', 'answer', '*', '2026-12-02T09:59:30.000Z', 'claimed', 'young')`); err != nil {
		t.Fatal(err)
	}
	return db
}

// writeReplayFiles puts the five spool files of the test in home.
func writeReplayFiles(t *testing.T, home string) {
	input := func(id, ts string) string {
		return `{"type":"owner_input","payload":{"source_id":"` + id + `","sid":"s","chain":"c",` +
			`"kind":"typed","words":"w","text_sha":"h","ts":"` + ts + `"}}`
	}
	session := `{"type":"session","payload":{"sid":"s","chain":"c","transcript":"t","cwd":"/","started_at":"2026-12-02T09:00:00.000Z","last_hook_at":"2026-12-02T09:00:0`
	files := map[string]string{
		"0.json": `[{"type":"receipt","payload":{}}]`, // refused; does not use up the limit
		"1.json": `[` + session + `2.000Z"}},` + input("p1", "2026-12-02T10:00:00.000Z") + `]`,
		"2.json": `[` + session + `1.000Z"}},` + input("p2", "2026-12-02T10:00:05.000Z") + `]`,
		"3.json": `[` + input("p3", "2026-12-02T10:00:05.001Z") + `]`,
		"4.json": `[` + input("p4", "2026-12-02T11:00:00.000Z") + `]`, // over the limit
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(home, "spool", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// checkReplayed checks the store, the spool folder and the log after the replay.
func checkReplayed(t *testing.T, db *sql.DB, home string, logged map[string]int) {
	for query, want := range map[string]string{
		"SELECT group_concat(claim || '=' || state, ' ' ORDER BY claim) v FROM consumed": "applied=done young=claimed",
		"SELECT group_concat(source_id, ' ' ORDER BY source_id) v FROM owner_inputs":     "p1 p3",
		"SELECT group_concat(sid || '=' || last_hook_at, ' ') v FROM sessions":           "s=2026-12-02T09:00:02.000Z",
	} {
		rows, err := Rows(db, query)
		if err != nil || rows[0]["v"] != want {
			t.Errorf("%s: %v %v, want %q", query, rows, err, want)
		}
	}
	left, _ := filepath.Glob(filepath.Join(home, "spool", "*"))
	if len(left) != 2 || filepath.Base(left[0]) != "4.json" || filepath.Base(left[1]) != "bad" {
		t.Errorf("spool left: %v", left)
	}
	if logged["claim_released"] != 1 || logged["error"] != 1 || logged["spool_replay"] != 2 || logged["spool_bad"] != 1 {
		t.Errorf("logged: %v", logged)
	}
}
