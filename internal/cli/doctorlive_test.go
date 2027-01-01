package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The stubs load the planted settings file like the program: they run its hook.
const (
	stubLoads = `sh -c "$(sed 's/.*"command":"\([^"]*\)".*/\1/' "$CLAUDE_CONFIG_DIR/settings.json")"`
	// stubKeeps loads the file only when no --setting-sources is given.
	stubKeeps = `case " $* " in *" --setting-sources "*) exit 1 ;; esac
` + stubLoads
)

// liveFixture is a PA_HOME and a Claude home with a stub as the model program.
func liveFixture(t *testing.T, stub string) *app {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "pa")
	put(t, filepath.Join(home, "tmp", "x"), "")
	put(t, filepath.Join(home, "config.json"), `{"mode":"live","weekly_limit_tokens":1000}`)
	bin := filepath.Join(dir, "claude")
	put(t, bin, "#!/bin/sh\n"+stub+"\n")
	if err := os.Chmod(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_CLAUDE_BIN", bin)
	t.Setenv("PA_CLAUDE_HOME", filepath.Join(dir, "claude-home"))
	t.Setenv("PA_EMBED_URL", "http://127.0.0.1:1")
	return &app{home: home}
}

func named(checks []check, name string) check {
	for _, c := range checks {
		if c["name"] == name {
			return c
		}
	}
	return nil
}

func wantCheck(t *testing.T, c check, status, part string) {
	t.Helper()
	if c == nil || c["status"] != status || !strings.Contains(c["detail"].(string), part) {
		t.Errorf("check %v; want %s with %q", c, status, part)
	}
}

func TestR_pa_143_OllamaSaysIfItAnswers(t *testing.T) {
	a := liveFixture(t, "")
	wantCheck(t, a.checkOllama(), "warn", "no answer: embed_unreachable")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/version" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	t.Setenv("PA_EMBED_URL", server.URL)
	wantCheck(t, a.checkOllama(), "ok", "answers")
	t.Setenv("PA_EMBED_URL", "http://example.com")
	wantCheck(t, a.checkOllama(), "warn", "embed_remote_refused")
}

func TestR_pa_143_FlagsThatKeepApartPass(t *testing.T) {
	a := liveFixture(t, stubKeeps)
	if c := a.checkDistillerFlags(); c["status"] != "ok" || c["detail"] != "" {
		t.Errorf("check %v", c)
	}
	if left, err := filepath.Glob(filepath.Join(a.home, "tmp", "doctor-*")); err != nil || len(left) > 0 {
		t.Errorf("left %v, %v", left, err)
	}
}

func TestR_pa_143_FlagsThatLoadTheSettingsFail(t *testing.T) {
	a := liveFixture(t, stubLoads)
	wantCheck(t, a.checkDistillerFlags(), "fail", "loads the settings of the owner")
}

func TestR_pa_143_AProbeThatProvesNothingWarns(t *testing.T) {
	a := liveFixture(t, "echo '2.1.326 (Claude Code)'")
	wantCheck(t, a.checkDistillerFlags(), "warn", "not proved")
}

// A run with the flags that hangs, or that a signal ends, is no proof that the
// settings stay out.
func TestR_pa_143_ARunWithTheFlagsThatDoesNotEndIsNoProof(t *testing.T) {
	t.Setenv("PA_DOCTOR_TIMEOUT_S", "5")
	for _, end := range []string{"exec sleep 30", "kill -9 $$"} {
		a := liveFixture(t, `case " $* " in *" --setting-sources "*) `+end+` ;; esac
`+stubLoads)
		wantCheck(t, a.checkDistillerFlags(), "warn", "not proved: the run with the flags did not start, or did not end by itself")
	}
}

// A program that is gone before the run with the flags is no proof either. Only
// the `claude` check fails for it.
func TestR_pa_143_AProgramThatDoesNotStartIsNoProof(t *testing.T) {
	a := liveFixture(t, stubLoads+"\nrm -f \"$0\"")
	wantCheck(t, a.checkDistillerFlags(), "warn", "not proved: the run with the flags did not start")
}

func TestR_pa_143_TheProbeGetsNoKeyOfTheOwner(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "owner-key")
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	// The stub loads the settings (a fail) if a value of the owner reaches it.
	a := liveFixture(t, `if [ "$ANTHROPIC_API_KEY" = owner-key ] || [ -n "$CLAUDE_CODE_USE_BEDROCK" ]; then
`+stubLoads+`
exit
fi
case "$ANTHROPIC_BASE_URL" in http://127.0.0.1:*) ;; *) exit 1 ;; esac
`+stubKeeps)
	wantCheck(t, a.checkDistillerFlags(), "ok", "")
}

func TestR_pa_143_NoWeeklyLimitWarns(t *testing.T) {
	a := liveFixture(t, stubKeeps)
	for _, cfg := range []string{`{}`, `{"weekly_limit_tokens":null}`, `not json`} {
		put(t, filepath.Join(a.home, "config.json"), cfg)
		wantCheck(t, a.checkDistillerFlags(), "warn", "weekly_limit_tokens is not set")
	}
}

func TestR_pa_143_DoctorRunsTheChecksAndShowsNoPane(t *testing.T) {
	a := liveFixture(t, stubKeeps)
	checks, _ := a.runChecks()
	for _, name := range []string{"ollama", "distiller_flags"} {
		if c := named(checks, name); c == nil || c["status"] == "skipped" {
			t.Errorf("%s: %v", name, c)
		}
	}
	wantCheck(t, named(checks, "pane"), "not available", "")
	if len(checks) != 12 {
		t.Errorf("%d checks", len(checks))
	}
}

const oldSettings = `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"python3 /h/postcompact-inject.py"}]}]}}`

// state writes install.json, config.json and settings.json, runs `pa doctor`
// and gives its checks and the names of those that failed.
func state(t *testing.T, rec, cfg, settings string) (checks []check, failed []string) {
	t.Helper()
	a := liveFixture(t, "[ \"$1\" = --version ] && echo 2.1.326 && exit\n"+stubKeeps)
	t.Setenv("PA_HOME", a.home)
	put(t, filepath.Join(a.home, "install.json"), `{"state":"`+rec+`"}`)
	if cfg == "" {
		if err := os.Remove(filepath.Join(a.home, "config.json")); err != nil {
			t.Fatal(err)
		}
	} else {
		put(t, filepath.Join(a.home, "config.json"), cfg)
	}
	put(t, filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "settings.json"), settings)
	var out, errs bytes.Buffer
	code := Run([]string{"doctor", "--json"}, &out, &errs)
	var got struct{ Checks []check }
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("exit %d, %v: %s", code, err, errs.String())
	}
	for _, c := range got.Checks {
		if c["status"] == "fail" {
			failed = append(failed, c["name"].(string))
		}
	}
	if (code == 0) != (len(failed) == 0) {
		t.Errorf("exit %d, failed %v", code, failed)
	}
	return got.Checks, failed
}

func TestR_pa_144_LiveWithALostModeFails(t *testing.T) {
	for _, cfg := range []string{"", "not json", `{"mode":"capture"}`, `{}`} {
		checks, failed := state(t, "live", cfg, `{}`)
		wantCheck(t, named(checks, "mode_mismatch"), "fail", "run in a terminal: pa install --switch")
		if strings.Join(failed, ",") != "mode_mismatch" {
			t.Errorf("config %q: failed %v", cfg, failed)
		}
	}
}

func TestR_pa_144_EachSwitchingStateFails(t *testing.T) {
	for _, cfg := range []string{"", `{"mode":"capture"}`, `{"mode":"live"}`} {
		checks, failed := state(t, "switching", cfg, oldSettings)
		wantCheck(t, named(checks, "switch_open"), "fail", "run in a terminal: pa install --switch")
		if strings.Join(failed, ",") != "switch_open" {
			t.Errorf("config %q: failed %v", cfg, failed)
		}
	}
}

func TestR_pa_144_AnOldEntryInLiveFails(t *testing.T) {
	checks, failed := state(t, "live", `{"mode":"live"}`, oldSettings)
	wantCheck(t, named(checks, "old_entries"), "fail", "pa uninstall, then pa install --capture")
	if strings.Join(failed, ",") != "old_entries" {
		t.Errorf("failed %v", failed)
	}
}

func TestR_pa_36_TwoSystemsAndALostModeAreBothNamed(t *testing.T) {
	_, failed := state(t, "live", `{"mode":"capture"}`, oldSettings)
	if strings.Join(failed, ",") != "mode_mismatch,old_entries" {
		t.Errorf("failed %v", failed)
	}
}

func TestR_pa_36_CaptureWithOldEntriesPasses(t *testing.T) {
	_, failed := state(t, "capture", `{"mode":"capture"}`, oldSettings)
	if len(failed) > 0 {
		t.Errorf("failed %v", failed)
	}
}
