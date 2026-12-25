package cli

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// R15 (join, insert, drop in a full queue, one job for each project) and the
// held lock of S6A1-D.
func TestSEC7_7_IndexJobKeyAndLock(t *testing.T) {
	t.Setenv("PA_CLAUDE_HOME", t.TempDir()) // never the chats of the user
	home := t.TempDir()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	for _, step := range []error{paths.Ensure(home), store.EnsureCommon(home, now)} {
		if step != nil {
			t.Fatal(step)
		}
	}
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for id := 2; id <= 4; id++ {
		exec("INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (?, ?, ?, 'p', ?, ?)",
			id, fmt.Sprint("/r", id), fmt.Sprint("P", id), fmt.Sprint("p", id), now.Format(logx.TimeFormat))
	}
	queue := func(project int64, name string, queued bool, drops int) {
		t.Helper()
		var gotQueued bool
		var gotDrops []map[string]any
		err := inTx(db, func(tx *sql.Tx) (err error) {
			gotQueued, gotDrops, err = queueIndex(tx, project, name, now)
			return err
		})
		if err != nil || gotQueued != queued || len(gotDrops) != drops {
			t.Fatalf("queueIndex(%d, %s) = %v, %v, %v", project, name, gotQueued, gotDrops, err)
		}
	}
	triggers := func() (s string) {
		t.Helper()
		if err := db.QueryRow(`SELECT group_concat(project_id || trigger, ' ') FROM (SELECT project_id, trigger FROM jobs
			WHERE type = 'index_words' AND sid IS NULL ORDER BY project_id)`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	queue(2, "pre_compact", true, 0)
	queue(3, "pre_compact", true, 0)
	queue(2, "session_end", true, 0)
	for i := 0; i < indexQueueLimit-2; i++ {
		exec(`INSERT INTO jobs (id, type, sid, trigger, status, created_at) VALUES (?, 'distill', 's', '["key_moment"]', 'queued', ?)`,
			fmt.Sprint("D", i), now.Format(logx.TimeFormat))
	}
	queue(4, "pre_compact", false, 1) // full: dropped, and no other job pushed out
	queue(3, "session_end", true, 0)  // full: still joins
	want := `2["pre_compact","session_end"] 3["pre_compact","session_end"]`
	if got := triggers(); got != want {
		t.Fatalf("index jobs %s, want %s", got, want)
	}
	var dropped int
	if err := db.QueryRow("SELECT COUNT(*) FROM jobs WHERE status <> 'queued'").Scan(&dropped); err != nil || dropped != 0 {
		t.Fatalf("%d jobs pushed out, %v", dropped, err)
	}

	// A held lock sends the job back with no counted claim; a free one lets it end.
	exec("DELETE FROM jobs WHERE type = 'distill' OR project_id = 3")
	a := &app{home: home, now: now, logEvent: func(string, map[string]any) {}}
	clock := func() time.Time { return now }
	run := func(at time.Time) (status string, attempts int, err error) {
		t.Helper()
		j, err := a.claim(db, at, distillMax)
		if err != nil || j == nil {
			t.Fatalf("claim: %v, %v", j, err)
		}
		j.clock = clock
		err = a.runJob(db, j, a.work, lease{clock: clock, every: time.Hour})
		if e := db.QueryRow("SELECT status, attempts FROM jobs WHERE id = ?", j.id).Scan(&status, &attempts); e != nil {
			t.Fatal(e)
		}
		return status, attempts, err
	}
	if err := os.MkdirAll(filepath.Join(home, "recall"), 0o700); err != nil {
		t.Fatal(err)
	}
	held, err := recall.OpenPrivate(filepath.Join(home, "recall", "p2.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if status, attempts, err := run(now); !errors.Is(err, errLocked) || status != "queued" || attempts != 0 {
		t.Fatalf("held lock: %s, %d, %v", status, attempts, err)
	}
	held.Close()
	if status, attempts, err := run(now.Add(time.Minute)); err != nil || status != "done" || attempts != 1 {
		t.Fatalf("free lock: %s, %d, %v", status, attempts, err)
	}
}

func inTx(db *sql.DB, do func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := do(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// The index file has the objects of LLD 2.4, and a second Make keeps its rows.
func TestSEC2_4_IndexFileShape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	if err := recall.Make(path); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for table, want := range map[string]string{
		"files":  "path,sid,chain,agent,off,size,mtime,meaning_off",
		"msgs":   "id,path,line,uuid,ts,role,text",
		"chunks": "msg_id,chunk,vec",
		"meta":   "k,v",
	} {
		var got string
		if err := db.QueryRow("SELECT group_concat(name) FROM (SELECT name FROM pragma_table_info(?) ORDER BY cid)", table).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", table, got, err, want)
		}
	}
	if _, err := db.Exec(`INSERT INTO msgs (id, path, line, role, text) VALUES (7, 'f', 1, 'user', 'Café plan');
		INSERT INTO msgs_fts (rowid, text) SELECT id, text FROM msgs`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO msgs (path, line, role, text) VALUES ('f', 2, 'system', 'x')"); err == nil {
		t.Error("a role outside user, assistant and tool was stored")
	}
	if err := recall.Make(path); err != nil {
		t.Fatal(err)
	}
	var id int
	var version string
	if err := db.QueryRow("SELECT rowid FROM msgs_fts WHERE msgs_fts MATCH 'cafe'").Scan(&id); err != nil || id != 7 {
		t.Errorf("match = %d, %v, want 7", id, err)
	}
	if err := db.QueryRow("SELECT v FROM meta WHERE k = 'schema_version'").Scan(&version); err != nil || version != "1" {
		t.Errorf("schema_version = %q, %v", version, err)
	}
}

// indexedHome runs one index job in a home whose recall folder and files exist
// with modes that are too wide, and gives the recall folder.
func indexedHome(t *testing.T) string {
	t.Helper()
	t.Setenv("PA_CLAUDE_HOME", t.TempDir()) // never the chats of the user
	home := t.TempDir()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := errors.Join(paths.Ensure(home), store.EnsureCommon(home, now)); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (2, '/r', 'P2', 'p', 'p2', ?)",
		now.Format(logx.TimeFormat)); err != nil {
		t.Fatal(err)
	}
	if err := inTx(db, func(tx *sql.Tx) error {
		_, _, err := queueIndex(tx, 2, "pre_compact", now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "recall")
	if err := errors.Join(os.MkdirAll(dir, 0o755), os.Chmod(dir, 0o755)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"p2.db", "p2.lock"} {
		if err := errors.Join(os.WriteFile(filepath.Join(dir, name), nil, 0o644), os.Chmod(filepath.Join(dir, name), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{home: home, now: now, logEvent: func(string, map[string]any) {}}
	clock := func() time.Time { return now }
	j, err := a.claim(db, now, distillMax)
	if err != nil || j == nil {
		t.Fatalf("claim: %v, %v", j, err)
	}
	j.clock = clock
	if err := a.runJob(db, j, a.work, lease{clock: clock, every: time.Hour}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The job makes the recall folder 0700, also when it exists with a wider mode.
func TestSEC1_3_RecallFileModes(t *testing.T) {
	dir := indexedHome(t)
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("recall folder: %v, %v", info.Mode(), err)
	}
}

// Each file of the recall folder is 0600 after a job, also one that was 0644.
func TestI14_RecallFilesPrivate(t *testing.T) {
	dir := indexedHome(t)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) < 2 {
		t.Fatalf("recall files: %v, %v", files, err)
	}
	for _, file := range files {
		if info, err := file.Info(); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", file.Name(), info.Mode(), err)
		}
	}
}
