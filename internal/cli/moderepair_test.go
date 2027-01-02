package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// mrOutput is the output of a repair.
type mrOutput struct {
	Status  string
	Backup  *string
	Moved   *string
	Default []string `json:"default_keys"`
}

// mrSetup is a finished switch with no config backup but the named ones.
func mrSetup(t *testing.T, backups map[string]string) xwEnv {
	t.Helper()
	x := sfSetup(t, sfSettings, false)
	sfRun(t, x, 0)
	old, err := filepath.Glob(filepath.Join(x.home, "backups", "config-*.json"))
	if err != nil || len(old) != 1 {
		t.Fatal(old, err)
	}
	if err := os.Remove(old[0]); err != nil {
		t.Fatal(err)
	}
	for name, text := range backups {
		s9Write(t, filepath.Join(x.home, "backups", name), text)
	}
	return x
}

func mrConfig(x xwEnv) string { return filepath.Join(x.home, "config.json") }

func mrRun(t *testing.T, args ...string) (o mrOutput) {
	t.Helper()
	code, out := f28Pa(append([]string{"install", "--switch"}, args...)...)
	if err := json.Unmarshal([]byte(out), &o); err != nil || code != 0 {
		t.Fatalf("exit %d %s %v", code, out, err)
	}
	return o
}

func mrValues(t *testing.T, x xwEnv) (all map[string]any) {
	t.Helper()
	if err := json.Unmarshal([]byte(sfRead(t, mrConfig(x))), &all); err != nil {
		t.Fatal(err)
	}
	return all
}

var mrBackups = map[string]string{
	"config-20260101T000000Z.json":   `{"mode":"capture","distill_daily_cap":1}`,
	"config-20260201T000000Z.json":   `{"mode":"capture","distill_daily_cap":2}`,
	"config-20260201T000000Z-2.json": `{"mode":"capture","distill_daily_cap":3}`,
	"config-20260201T000000Z-10.json": `{"mode":"capture","distill_daily_cap":10,"export_vault":true,
		"mine":"kept"}`,
	"config-20260301T000000Z.json": `not json`,
	"config-20260302T000000Z.json": `[1]`,
}

// The real command makes a missing config.json with the defaults before the
// repair; the repair still takes the values of the backup.
func TestR_pa_167_AMissingFileGetsTheNewestBackup(t *testing.T) {
	x := mrSetup(t, mrBackups)
	if err := os.Remove(mrConfig(x)); err != nil {
		t.Fatal(err)
	}
	questions := len(swQuestions(t, x.f28Env))
	o := mrRun(t)
	all := mrValues(t, x)
	if o.Status != "repaired" || o.Moved != nil || o.Backup == nil ||
		filepath.Base(*o.Backup) != "config-20260201T000000Z-10.json" {
		t.Fatalf("%+v", o)
	}
	if all["mode"] != "live" || all["distill_daily_cap"] != 10.0 || all["export_vault"] != true || all["mine"] != "kept" ||
		all["usage_alert_share"] != 0.02 {
		t.Fatal(all)
	}
	if !slices.Contains(o.Default, "usage_alert_share") || slices.Contains(o.Default, "distill_daily_cap") ||
		slices.Contains(o.Default, "mode") || len(swQuestions(t, x.f28Env)) != questions {
		t.Fatal(o.Default)
	}
}

func TestR_pa_167_ADamagedFileIsMovedAside(t *testing.T) {
	x := mrSetup(t, mrBackups)
	s9Write(t, mrConfig(x), "{damaged")
	o := mrRun(t, "--confirm", "01JX")
	if o.Status != "repaired" || o.Moved == nil || o.Backup == nil || filepath.Dir(*o.Moved) != filepath.Join(x.home, "backups") ||
		sfRead(t, *o.Moved) != "{damaged" || mrValues(t, x)["distill_daily_cap"] != 10.0 {
		t.Fatalf("%+v", o)
	}
	// A second damaged file of the same second does not replace the first.
	s9Write(t, mrConfig(x), "[]")
	p := mrRun(t)
	if p.Moved == nil || *p.Moved == *o.Moved || sfRead(t, *o.Moved) != "{damaged" || sfRead(t, *p.Moved) != "[]" {
		t.Fatalf("%+v", p)
	}
}

// A file in mode capture gets the values of the newest backup, as a lost one.
func TestR_pa_167_AFileInCaptureModeGetsTheNewestBackup(t *testing.T) {
	x := mrSetup(t, mrBackups)
	s9Write(t, mrConfig(x), `{"mode":"capture","distill_daily_cap":7}`)
	o := mrRun(t)
	all := mrValues(t, x)
	if o.Status != "repaired" || o.Backup == nil || o.Moved != nil || all["mode"] != "live" ||
		all["distill_daily_cap"] != 10.0 || all["export_vault"] != true || all["mine"] != "kept" {
		t.Fatal(o, all)
	}
}

func TestR_pa_167_WithNoBackupAFileInCaptureModeKeepsItsKeys(t *testing.T) {
	x := mrSetup(t, nil)
	s9Write(t, mrConfig(x), `{"mode":"capture","distill_daily_cap":7}`)
	o := mrRun(t)
	all := mrValues(t, x)
	if o.Status != "repaired" || o.Backup != nil || o.Moved != nil || all["mode"] != "live" ||
		all["distill_daily_cap"] != 7.0 || all["export_vault"] != false || all["mine"] != nil ||
		!slices.Contains(o.Default, "export_vault") || slices.Contains(o.Default, "distill_daily_cap") {
		t.Fatal(o, all)
	}
}

func TestR_pa_167_WithNoBackupEachKeyIsADefault(t *testing.T) {
	x := mrSetup(t, nil)
	s9Write(t, mrConfig(x), "{damaged")
	o := mrRun(t)
	all := mrValues(t, x)
	if o.Status != "repaired" || o.Backup != nil || all["mode"] != "live" || len(o.Default) != len(all)-1 {
		t.Fatal(o, all)
	}
}

// The file that the command made with the defaults counts as missing.
func TestR_pa_167_AMissingFileWithNoBackupListsEachKey(t *testing.T) {
	x := mrSetup(t, nil)
	if err := os.Remove(mrConfig(x)); err != nil {
		t.Fatal(err)
	}
	o := mrRun(t)
	if o.Backup != nil || o.Moved != nil || len(o.Default) != len(mrValues(t, x))-1 {
		t.Fatal(o)
	}
}

func TestR_pa_167_DryRunWritesNothing(t *testing.T) {
	x := mrSetup(t, mrBackups)
	s9Write(t, mrConfig(x), "{damaged")
	before := xwFiles(x)
	code, out := f28Pa("install", "--switch", "--dry-run")
	if code != exitRefused || !strings.Contains(out, `"already_live"`) || !slices.Equal(before, xwFiles(x)) {
		t.Fatal(code, out)
	}
}

func TestR_pa_167_RefusedInAChatAndWhenLive(t *testing.T) {
	x := mrSetup(t, mrBackups)
	refused := func(reason string) {
		t.Helper()
		before := xwFiles(x)
		for _, args := range [][]string{nil, {"--dry-run"}, {"--confirm", "01JX"}} {
			code, out := f28Pa(append([]string{"install", "--switch"}, args...)...)
			if code != exitRefused || !strings.Contains(out, `"reason":"`+reason+`"`) {
				t.Fatal(args, code, out)
			}
		}
		if !slices.Equal(before, xwFiles(x)) {
			t.Fatal("changed", xwFiles(x))
		}
	}
	refused("already_live")
	s9Write(t, mrConfig(x), "{damaged")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	refused("in_chat")
}
