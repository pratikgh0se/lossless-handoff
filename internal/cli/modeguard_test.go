package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// modeEnv is a live chat whose install.json has the state and whose config.json
// holds config; an empty config removes the file.
func modeEnv(t *testing.T, state, config string) s5Env {
	t.Helper()
	e := s5Setup(t, "")
	e.write(filepath.Join(e.home, "install.json"), `{"state":"`+state+`"}`, 0o600)
	path := filepath.Join(e.home, "config.json")
	if config == "" {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		return e
	}
	e.write(path, config, 0o600)
	return e
}

func modeLog(t *testing.T, e s5Env) (all string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(e.home, "log*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		all += string(data)
	}
	return all
}

const modeCapture, modeLive = `{"mode":"capture"}`, `{"mode":"live"}`

func TestR_pa_145_ModeLost(t *testing.T) {
	for name, config := range map[string]string{"missing": "", "capture": modeCapture, "wrong value": `{"mode":5}`} {
		t.Run(name, func(t *testing.T) {
			e := modeEnv(t, "live", config)
			if got := if5Hook(t, e, "session-start", "SessionStart"); got != modeLostLine {
				t.Fatalf("block %q", got)
			}
			if !strings.Contains(modeLog(t, e), "mode_mismatch") {
				t.Fatal("no mode_mismatch in the log")
			}
		})
	}
}

// A damaged config.json of a session that the store already knows as interactive.
func TestR_pa_145_DamagedConfigKnownSession(t *testing.T) {
	e := modeEnv(t, "live", `{"mode":`)
	if got := if5Hook(t, e, "session-start", "SessionStart"); got != modeLostLine {
		t.Fatalf("block %q", got)
	}
}

// A new chat with a damaged config.json: the store has no row of it.
func TestR_pa_145_DamagedConfigNewSession(t *testing.T) {
	for entrypoint, want := range map[string]string{"cli": modeLostLine, "sdk-py": ""} {
		t.Run(entrypoint, func(t *testing.T) {
			e := modeEnv(t, "live", `{"mode":`)
			e.exec("DELETE FROM sessions")
			t.Setenv("CLAUDE_CODE_ENTRYPOINT", entrypoint)
			if got := if5Hook(t, e, "session-start", "SessionStart"); got != want {
				t.Fatalf("block %q", got)
			}
		})
	}
}

func TestR_pa_145_NoLineWithoutTheCase(t *testing.T) {
	for name, state := range map[string]string{"no state": "", "switching": "switching"} {
		t.Run(name, func(t *testing.T) {
			e := modeEnv(t, state, modeCapture)
			if got := if5Hook(t, e, "session-start", "SessionStart"); got != "" {
				t.Fatalf("block %q", got)
			}
			if strings.Contains(modeLog(t, e), "mode_mismatch") {
				t.Fatal("mode_mismatch in the log")
			}
		})
	}
	t.Run("not interactive", func(t *testing.T) {
		e := modeEnv(t, "live", modeCapture)
		e.exec("UPDATE sessions SET interactive = 0")
		if got := if5Hook(t, e, "session-start", "SessionStart"); got != "" {
			t.Fatalf("block %q", got)
		}
	})
}

func TestR_pa_146_SwitchingLive(t *testing.T) {
	for state, want := range map[string]bool{"switching": true, "live": false} {
		t.Run(state, func(t *testing.T) {
			e := modeEnv(t, state, modeLive)
			lines := strings.Split(if5Hook(t, e, "session-start", "SessionStart"), "\n")
			if len(lines) < 3 || !strings.HasPrefix(lines[0], "[Plot Armor] ") || !strings.Contains(lines[0], " · PA-R") {
				t.Fatalf("block %q", lines)
			}
			if got := lines[1] == switchLine; got != want {
				t.Fatalf("second line %q", lines[1])
			}
		})
	}
}

// The line counts in the size of the block: the refill of important lines stops
// inside blockMax with the line in it.
func TestR_pa_146_CountsInSize(t *testing.T) {
	e := modeEnv(t, "switching", modeLive)
	for n := 1; n <= 90; n++ {
		if5Seed(t, e, if5Entry{n, "rule", strings.Repeat("y", 100), "important", "active", "pa_save", nil})
	}
	got := if5Hook(t, e, "session-start", "SessionStart")
	if len(got) > blockMax || len(got) < blockMax-len(switchLine) || !strings.Contains(got, switchLine) {
		t.Fatalf("%d bytes, max %d", len(got), blockMax)
	}
}

func TestR_pa_146_SwitchingCapturePrintsNothing(t *testing.T) {
	e := modeEnv(t, "switching", modeCapture)
	if got := if5Hook(t, e, "session-start", "SessionStart"); got != "" {
		t.Fatalf("block %q", got)
	}
}
