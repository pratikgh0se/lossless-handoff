package cli

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

// The two lines of 5.2 for an install.json state that does not fit the mode.
const (
	modeLostLine = "Plot Armor is off: its config file is missing or damaged. Tell the owner to run in a terminal: pa install --switch"
	switchLine   = "The switch is not finished: the old and the new system both give rules. Tell the owner to run in a terminal: pa install --switch"
)

// installState is the "state" of install.json, "" for a file that is missing or
// cannot be read: a hook goes on without it.
func installState(home string) string {
	var rec struct {
		State string `json:"state"`
	}
	data, err := os.ReadFile(filepath.Join(home, "install.json"))
	if err != nil || json.Unmarshal(data, &rec) != nil {
		return ""
	}
	return rec.State
}

// notLive is the SessionStart of an interactive chat in mode capture. After a
// finished switch that mode means a lost config, so the chat is told (5.2).
func (a *app) notLive(sid, chain string) (string, error) {
	if installState(a.home) != "live" {
		return "empty", nil
	}
	a.logEvent("mode_mismatch", map[string]any{"sid": sid, "chain": chain, "state": "live", "mode": "capture"})
	return "printed", a.printBlock("SessionStart", modeLostLine)
}

// damagedStart is notLive for a session that the store does not know, when the
// damaged config.json gives no rules to record it.
func (a *app) damagedStart(in hookInput, chain string) error {
	value, _ := owner.TerminalRules(a.home).Hook(os.Getenv("CLAUDE_CODE_ENTRYPOINT"), in.Cwd, in.Transcript)
	if value != 1 {
		return nil
	}
	_, err := a.notLive(in.SessionID, chain)
	return err
}

// switchNotice is what follows the header of a start block (mode live) while
// the switch is not finished.
func switchNotice(home string) string {
	if installState(home) != "switching" {
		return ""
	}
	return "\n" + switchLine
}
