package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// s9Home makes a PA_HOME with an install record that uninstall accepts.
func s9Home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	home, claude := filepath.Join(dir, "pa"), filepath.Join(dir, "claude")
	t.Setenv("HOME", dir)
	t.Setenv("PA_HOME", home)
	t.Setenv("PA_CLAUDE_HOME", claude)
	t.Setenv("PA_NO_LAUNCHD", "1")
	t.Setenv("PA_NO_SPAWN", "1")
	rec, err := json.Marshal(map[string]any{"settings": filepath.Join(claude, "settings.json"),
		"command_file": filepath.Join(claude, "commands", "pa.md")})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Join(home, "stores"), claude} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s9Write(t, filepath.Join(home, "install.json"), string(rec))
	return home
}

func s9Write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func s9Uninstall(t *testing.T, args ...string) {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := Run(append([]string{"uninstall"}, args...), &out, &errOut); code != exitOK {
		t.Fatalf("exit %d: %s %s", code, &out, &errOut)
	}
}

func s9Config(t *testing.T, home string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]any
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatalf("config.json %q: %v", data, err)
	}
	return all
}

func TestR_pa_136_NoStoreFileOpened(t *testing.T) {
	home := s9Home(t)
	// Not a database: an open gives an error. The mode 0644 shows a mode repair.
	bad := filepath.Join(home, "stores", "bad.db")
	s9Write(t, bad, "not a database, and long enough to be read as a damaged header")
	if err := os.Chmod(bad, 0o644); err != nil {
		t.Fatal(err)
	}
	s9Uninstall(t)
	info, err := os.Stat(bad)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("store file touched: %v %v", info, err)
	}
	entries, err := os.ReadDir(filepath.Join(home, "stores"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("stores: %v %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(home, "install.json")); !os.IsNotExist(err) {
		t.Fatalf("install.json: %v", err)
	}
}

func TestR_pa_136_CaptureOverDamagedConfig(t *testing.T) {
	for name, text := range map[string]string{"cut": `{"mode":"live"`, "empty": "", "null": "null",
		"list": "[1]", "text": "live"} {
		t.Run(name, func(t *testing.T) {
			home := s9Home(t)
			s9Write(t, filepath.Join(home, "config.json"), text)
			s9Uninstall(t)
			if all := s9Config(t, home); all["mode"] != "capture" || all["distill_daily_cap"] != float64(100) {
				t.Fatalf("config: %v", all)
			}
		})
	}
}

func TestR_pa_136_CaptureKeepsTheOtherKeys(t *testing.T) {
	for name, args := range map[string][]string{"plain": nil, "from_backup": {"--from-backup"}} {
		t.Run(name, func(t *testing.T) {
			home := s9Home(t)
			s9Write(t, filepath.Join(home, "config.json"), `{"mode":"live","distill_daily_cap":7,"mine":9007199254740993}`)
			if args != nil {
				s9Backup(t, home)
			}
			s9Uninstall(t, args...)
			data, err := os.ReadFile(filepath.Join(home, "config.json"))
			if err != nil || !bytes.Contains(data, []byte("9007199254740993")) {
				t.Fatalf("config %s: %v", data, err)
			}
			got := s9Config(t, home)
			delete(got, "mine")
			if want := map[string]any{"mode": "capture", "distill_daily_cap": float64(7)}; !reflect.DeepEqual(got, want) {
				t.Fatalf("config: %v", got)
			}
		})
	}
}

// s9Backup gives the record of home a backup that --from-backup accepts.
func s9Backup(t *testing.T, home string) {
	t.Helper()
	claude := os.Getenv("PA_CLAUDE_HOME")
	settings, backup := filepath.Join(claude, "settings.json"), filepath.Join(home, "backups", "settings.json")
	if err := os.MkdirAll(filepath.Dir(backup), 0o700); err != nil {
		t.Fatal(err)
	}
	s9Write(t, settings, "{}\n")
	s9Write(t, backup, "{}\n")
	rec, err := json.Marshal(map[string]any{"settings": settings, "backup": backup,
		"command_file": filepath.Join(claude, "commands", "pa.md"), "settings_sha256_after": sha256Hex([]byte("{}\n"))})
	if err != nil {
		t.Fatal(err)
	}
	s9Write(t, filepath.Join(home, "install.json"), string(rec))
}

// A refused uninstall changes nothing, the mode included.
func TestR_pa_136_RefusalKeepsTheConfig(t *testing.T) {
	home := s9Home(t)
	s9Write(t, filepath.Join(home, "config.json"), `{"mode":"live"}`)
	var out, errOut bytes.Buffer
	if code := Run([]string{"uninstall", "--from-backup"}, &out, &errOut); code != exitRefused {
		t.Fatalf("exit %d: %s %s", code, &out, &errOut)
	}
	if all := s9Config(t, home); all["mode"] != "live" {
		t.Fatalf("config: %v", all)
	}
}
