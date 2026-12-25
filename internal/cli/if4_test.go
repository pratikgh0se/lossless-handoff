package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// if4Stores gives every row of every store file as one text.
func if4Stores(t *testing.T, home string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(home, "stores", "*.db"))
	if err != nil || len(files) == 0 {
		t.Fatalf("store files: %v %v", files, err)
	}
	var out strings.Builder
	for _, f := range files {
		for _, table := range f28Rows(t, f, "SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name") {
			fmt.Fprintln(&out, f, table["name"], f28Rows(t, f, fmt.Sprintf(`SELECT * FROM "%s"`, table["name"])))
		}
	}
	return out.String()
}

// if4Denies counts the guard_deny log lines of the rule migrate_in_chat.
func if4Denies(t *testing.T, home string) (n int) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "logs", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `"guard_deny"`) && strings.Contains(line, `"migrate_in_chat"`) {
			n++
		}
	}
	return n
}

// A chat cannot run the import: the binary refuses it and the guard denies it.
func TestSEC11_5_ImportInChat(t *testing.T) {
	e := f28Setup(t)
	sha := f28Plan(t)
	before := if4Stores(t, e.home)
	t.Setenv("CLAUDECODE", "1")
	runs := [][]string{
		{"migrate", "run", "--plan", sha},
		{"migrate", "--plan", sha, "run"},
		{"migrate", "--plan=" + sha, "run"},
		{"migrate", "run"},
		{"migrate", "run", "--no-such-flag"},
	}
	for _, args := range runs {
		if code, out := f28Pa(args...); code != 1 || !strings.Contains(out, `"in_chat"`) {
			t.Errorf("%v: exit %d %s", args, code, out)
		}
	}
	if got := if4Stores(t, e.home); got != before {
		t.Errorf("a refused run changed a store:\n%s\nwas:\n%s", got, before)
	}
	if n := if4Denies(t, e.home); n != len(runs) {
		t.Errorf("%d guard_deny lines, want %d", n, len(runs))
	}
	if code, out := f28Pa("migrate", "status"); code != 0 || strings.Contains(out, "in_chat") {
		t.Errorf("status: exit %d %s", code, out)
	}
	a := &app{home: e.home}
	for command, want := range map[string]string{"pa migrate run --plan abc": "pa_command",
		"PA_HOME=/tmp/x pa migrate run": "pa_command", "pa migrate plan": ""} {
		if got, err := a.guardRule("Bash", map[string]any{"command": command}); err != nil || got != want {
			t.Errorf("guard %q: rule %q %v, want %q", command, got, err, want)
		}
	}
	t.Setenv("CLAUDECODE", "")
	if _, out := f28Pa("migrate", "run", "--plan", sha); strings.Contains(out, "in_chat") {
		t.Errorf("run outside a chat: %s", out)
	}
}
