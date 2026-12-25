package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const f28Ledger = `- D1 [2026-11-01] [rule] No traces in git | why: owner rule
- D2 [2026-11-03] [decision] use port 9090 | why: 8080 is taken
- D3 [2026-11-05] [task] write the README
`

type f28Env struct {
	home, claude, root string
}

// f28Setup makes a temp PA_HOME, claude home and fake HOME with one 0.25 ledger.
func f28Setup(t *testing.T) f28Env {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := f28Env{home: filepath.Join(dir, "pa"), claude: filepath.Join(dir, "claude"), root: filepath.Join(dir, "roots", "r")}
	state := filepath.Join(dir, "home", ".local", "state", "claude-handoffs", "projects", "r-key")
	for _, d := range []string{state, e.root, e.claude} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", "-q", e.root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	ledger := "# Project decisions: " + e.root + "\n" + f28Ledger
	if err := os.WriteFile(filepath.Join(state, "decisions.md"), []byte(ledger), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"PA_HOME": e.home, "PA_CLAUDE_HOME": e.claude, "HOME": filepath.Join(dir, "home"),
		"PA_NOW": "2026-12-02T10:00:00Z", "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1", "PA_EMBED_URL": "http://127.0.0.1:9",
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "CLAUDECODE": ""} {
		t.Setenv(k, v)
	}
	return e
}

// f28Pa runs one pa command in the process and returns its exit code and stdout.
func f28Pa(args ...string) (int, string) {
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return code, stdout.String()
}

// f28Plan runs `pa migrate plan` and returns the plan hash.
func f28Plan(t *testing.T) string {
	t.Helper()
	code, out := f28Pa("migrate", "plan")
	m := regexp.MustCompile(`(?m)^sha256 ([0-9a-f]{64})$`).FindStringSubmatch(out)
	if code != 0 || m == nil {
		t.Fatalf("plan: exit %d: %s", code, out)
	}
	return m[1]
}

// f28Run runs `pa migrate run --plan sha` and returns the exit code and the JSON out.
func f28Run(t *testing.T, sha string) (int, map[string]any) {
	t.Helper()
	code, out := f28Pa("migrate", "run", "--plan", sha)
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("run output %q: %v", out, err)
	}
	return code, got
}

func f28Rows(t *testing.T, db, q string) []map[string]any {
	t.Helper()
	rows, err := query(db, q)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// f28Imported runs the whole import and returns the project file and the prefix.
func f28Imported(t *testing.T, e f28Env) (db, prefix string) {
	t.Helper()
	code, got := f28Run(t, f28Plan(t))
	ledgers, _ := got["ledgers"].([]any)
	if code != 0 || got["status"] != "applied" || len(ledgers) != 1 {
		t.Fatalf("run: exit %d %v", code, got)
	}
	prefix, _ = ledgers[0].(map[string]any)["prefix"].(string)
	rows := f28Rows(t, store.Path(e.home, "common"), "SELECT project_key, prefix FROM projects WHERE root = '"+e.root+"'")
	if len(rows) != 1 || prefix == "" || rows[0]["prefix"] != prefix {
		t.Fatalf("project rows %v, prefix %q", rows, prefix)
	}
	return store.Path(e.home, rows[0]["project_key"].(string)), prefix
}

// SEC12.3: import mapping. A rule and a decision are written as proposed, a task as
// active, every row as hold 0 and trust imported, and the prefix is bound to the root.
func TestSEC12_3(t *testing.T) {
	e := f28Setup(t)
	db, prefix := f28Imported(t, e)
	rows := f28Rows(t, db, "SELECT id, kind, status, hold, trust FROM entries ORDER BY num")
	want := []map[string]any{
		{"id": prefix + "-D1", "kind": "rule", "status": "proposed", "hold": int64(0), "trust": "imported"},
		{"id": prefix + "-D2", "kind": "decision", "status": "proposed", "hold": int64(0), "trust": "imported"},
		{"id": prefix + "-D3", "kind": "task", "status": "active", "hold": int64(0), "trust": "imported"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows %v, want %v", rows, want)
	}
}

// SEC12.4: owner review. Imported rules and decisions wait as proposed with
// imported_unverified 1; none of them is active.
func TestSEC12_4(t *testing.T) {
	e := f28Setup(t)
	db, _ := f28Imported(t, e)
	waiting := f28Rows(t, db, "SELECT id FROM entries WHERE kind IN ('rule','decision') AND status = 'proposed' AND imported_unverified = 1")
	if len(waiting) != 2 {
		t.Fatalf("waiting rows: %v", waiting)
	}
	if active := f28Rows(t, db, "SELECT id FROM entries WHERE kind IN ('rule','decision') AND status = 'active'"); len(active) != 0 {
		t.Fatalf("active imported rows: %v", active)
	}
}

// I4: an active rule or decision needs a verified source unless imported_unverified = 1.
// After an import, no rule or decision is active, and every imported row has imported_unverified 1.
func TestI4(t *testing.T) {
	e := f28Setup(t)
	db, _ := f28Imported(t, e)
	if bad := f28Rows(t, db, `SELECT e.id FROM entries e WHERE e.kind IN ('rule','decision') AND e.status = 'active'
		AND e.imported_unverified = 0 AND NOT EXISTS (SELECT 1 FROM sources s WHERE s.entry_id = e.id AND s.verified = 1)`); len(bad) != 0 {
		t.Fatalf("active rows with no verified source: %v", bad)
	}
	if bad := f28Rows(t, db, "SELECT id FROM entries WHERE imported_unverified != 1 OR (status = 'active' AND kind != 'task')"); len(bad) != 0 {
		t.Fatalf("imported rows break I4: %v", bad)
	}
	if all := f28Rows(t, db, "SELECT id FROM entries"); len(all) != 3 {
		t.Fatalf("entries: %v", all)
	}
}

// f28Install writes an install record and the files it names under the temp claude home.
// Of uninstall, only checkRecord and the refusal run: the full flow needs a live install.
func f28Install(t *testing.T, e f28Env, mod func(rec map[string]any)) (*app, string) {
	t.Helper()
	settings := filepath.Join(e.claude, "settings.json")
	command := filepath.Join(e.claude, "commands", "pa.md")
	if err := os.MkdirAll(filepath.Join(e.claude, "commands"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.home, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{settings, command} {
		if _, err := os.Lstat(p); err == nil {
			continue
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rec := map[string]any{"settings": settings, "command_file": command, "backup": nil}
	mod(rec)
	data, _ := json.Marshal(rec)
	if err := os.WriteFile(filepath.Join(e.home, "install.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return &app{home: e.home, stdout: &bytes.Buffer{}, logEvent: func(string, map[string]any) {}}, settings
}

// f28Check runs checkRecord on the written record and returns its error and the refused fields.
func f28Check(t *testing.T, a *app, fromBackup bool) (error, []string) {
	t.Helper()
	rec, err := a.loadInstall()
	if err != nil {
		t.Fatal(err)
	}
	out := a.stdout.(*bytes.Buffer)
	out.Reset()
	err = a.checkRecord(&rec, fromBackup)
	var got struct {
		Reason string
		Fields []string
	}
	if out.Len() > 0 {
		if jerr := json.Unmarshal(out.Bytes(), &got); jerr != nil || got.Reason != "install_record_mismatch" {
			t.Fatalf("refusal %q: %v", out, jerr)
		}
	}
	return err, got.Fields
}

// SEC15.2: uninstall refuses a forged install record: a settings path that is not the
// computed one, and a backup that lies outside PA_HOME/backups. A true record passes.
func TestSEC15_2(t *testing.T) {
	e := f28Setup(t)
	a, _ := f28Install(t, e, func(map[string]any) {})
	if err, _ := f28Check(t, a, true); err != nil {
		t.Fatalf("true record refused: %v", err)
	}
	other := filepath.Join(filepath.Dir(e.home), "other.json")
	a, _ = f28Install(t, e, func(rec map[string]any) { rec["settings"] = other })
	if err, fields := f28Check(t, a, false); err == nil || !reflect.DeepEqual(fields, []string{"settings"}) {
		t.Fatalf("forged settings: err %v fields %v", err, fields)
	}
	outside := filepath.Join(filepath.Dir(e.home), "elsewhere.json")
	if err := os.WriteFile(outside, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, _ = f28Install(t, e, func(rec map[string]any) { rec["backup"] = outside })
	if err, fields := f28Check(t, a, true); err == nil || !reflect.DeepEqual(fields, []string{"backup"}) {
		t.Fatalf("backup outside backups: err %v fields %v", err, fields)
	}
	if err := a.uninstall([]string{"--from-backup"}); err == nil {
		t.Fatal("uninstall ran with a backup outside backups")
	}
}

// SEC15.3: owner binding of operations. A second `pa migrate run` refuses migrate_done
// (the one-shot latch), and uninstall refuses a settings.json that is a link.
func TestSEC15_3(t *testing.T) {
	e := f28Setup(t)
	sha := f28Plan(t)
	if code, got := f28Run(t, sha); code != 0 || got["status"] != "applied" {
		t.Fatalf("first run: exit %d %v", code, got)
	}
	if latch := f28Rows(t, store.Path(e.home, "common"), "SELECT v FROM meta WHERE k = 'migrate_done'"); len(latch) != 1 {
		t.Fatalf("latch rows: %v", latch)
	}
	// Remove the project file so already_imported does not fire first; the latch must refuse.
	rows := f28Rows(t, store.Path(e.home, "common"), "SELECT project_key FROM projects WHERE root = '"+e.root+"'")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(store.Path(e.home, rows[0]["project_key"].(string)) + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if code, got := f28Run(t, f28Plan(t)); code == 0 || got["status"] != "refused" || got["reason"] != "migrate_done" {
		t.Fatalf("second run: exit %d %v", code, got)
	}

	a, settings := f28Install(t, e, func(map[string]any) {})
	target := filepath.Join(filepath.Dir(e.home), "real-settings.json")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(settings); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, settings); err != nil {
		t.Fatal(err)
	}
	if err, fields := f28Check(t, a, false); err == nil || !reflect.DeepEqual(fields, []string{"settings"}) {
		t.Fatalf("linked settings: err %v fields %v", err, fields)
	}
	if err := a.uninstall(nil); err == nil {
		t.Fatal("uninstall ran on a linked settings.json")
	}
	if _, err := os.Stat(filepath.Join(e.home, "install.json")); err != nil {
		t.Fatalf("install.json removed: %v", err)
	}
}
