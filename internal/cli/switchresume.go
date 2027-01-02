package cli

// The next run of `pa install --switch` after a switch that was killed (LLD
// 15.2): what the run has to do, and the end of a switch that was killed after
// the mode live was set. The repair of a lost mode is in moderepair.go.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// switchPhase is what `pa install --switch` has to do.
type switchPhase int

const (
	phaseStart  switchPhase = iota // the question, the dry run or a confirmed run from step (a)
	phaseResume                    // finish a switch that was killed after the mode live
	phaseRepair                    // the switch is done, but the mode is lost
	phaseDone                      // already_live
)

// switchPhase reads the state of install.json and the mode. In state `switching`
// a mode that is not live can be a config.json that was lost after step (e); the
// recorded 0.25 entries are then gone from settings.json, and only the resume
// gives a memory system again.
func (a *app) switchPhase() (switchPhase, error) {
	data, err := os.ReadFile(filepath.Join(a.home, "install.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return phaseStart, nil
	} else if err != nil {
		return phaseStart, err
	}
	var rec struct {
		State string     `json:"state"`
		Old   []oldEntry `json:"old_entries"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return phaseStart, fmt.Errorf("install.json: %w", err)
	}
	mode, err := config.Mode(a.home)
	if err != nil {
		return phaseStart, err
	}
	switch {
	case rec.State == "live" && mode == "live":
		return phaseDone, nil
	case rec.State == "live":
		return phaseRepair, nil
	case rec.State == "switching" && (mode == "live" || len(rec.Old) > 0 && oldHooksGone()):
		return phaseResume, nil
	}
	return phaseStart, nil
}

// oldHooksGone is true if settings.json can be read and holds no 0.25 entry.
func oldHooksGone() bool {
	_, data, err := readSettings()
	if err != nil {
		return false
	}
	p, err := switchSettings(data, "")
	return err == nil && len(p.removed) == 0
}

// chatRefusal refuses the resume and the repair in a chat: the delta reads
// ledger lines that a model can write (11.5).
func (a *app) chatRefusal(phase switchPhase) error {
	if phase != phaseResume && phase != phaseRepair || !inChat() {
		return nil
	}
	a.logEvent("guard_deny", map[string]any{"rule": "migrate_in_chat"})
	return a.refuse("in_chat", nil)
}

func inChat() bool {
	return os.Getenv("CLAUDECODE") == "1" || os.Getenv("CLAUDE_CODE_SESSION_ID") != ""
}

// lockedSwitch is each run of the switch that can write a file of the install,
// also a question that is refused after a killed run (backToCapture). Of two runs
// at the same moment one waits here, and reads the state after it has the lock.
func (a *app) lockedSwitch(qid string, confirm bool) error {
	unlock, err := paths.Lock(filepath.Join(a.home, "migrate"))
	if err != nil {
		return err
	}
	defer unlock()
	phase, err := a.switchPhase()
	if err != nil {
		return err
	}
	if err := a.chatRefusal(phase); err != nil {
		return err
	}
	switch phase {
	case phaseResume:
		return a.resumeSwitch()
	case phaseRepair:
		return a.repairMode()
	}
	if !confirm {
		return a.backToCapture(a.askSwitch())
	}
	return a.confirmSwitch(qid)
}

// resumeSwitch ends a switch that was killed after step (e). It asks nothing and
// refuses nothing: the answer is used up if it was not yet, then the delta, then
// steps (f) to (h).
func (a *app) resumeSwitch() error {
	mode, err := config.Mode(a.home)
	if err != nil {
		return err
	}
	if mode != "live" {
		done, err := a.restoreConfig()
		if err != nil {
			return err
		}
		a.logEvent("install", map[string]any{"mode": "live", "status": "repaired", "state": "switching",
			"moved": done["moved"], "backup": done["backup"]})
	}
	if err := a.consumeSwitchAnswers(); err != nil {
		return err
	}
	out, reason := a.lateDelta()
	extra := map[string]any{"delta": out}
	if reason != "" {
		extra["delta_not_run"] = reason
	}
	return a.finishSwitch(extra)
}

// consumeSwitchAnswers uses up each answer of a switch question: the killed run
// had one of them, and after the switch none may allow a run. One that is used
// already stays as it is. The age counts at the time of the answer.
func (a *app) consumeSwitchAnswers() error {
	rows, err := query(store.Path(a.home, "common"), `SELECT id, op, answered_at FROM questions
		WHERE reasons = '["operation"]' AND status = 'answered' AND op LIKE 'switch %' ORDER BY id`)
	if err != nil {
		return err
	}
	for _, row := range rows {
		text := rowText(row)
		at, err := time.Parse(logx.TimeFormat, text("answered_at"))
		if err != nil {
			return err
		}
		ok, err := a.consumeOperation(text("id"), text("op"), at)
		if err != nil {
			return err
		}
		if ok {
			a.logOperation(text("id"), text("op"), "run")
		}
	}
	return nil
}

// lateDelta runs the delta (12.5). Nothing that goes wrong in it stops the finish,
// because a stop here can leave both systems on for ever: a refusal (a busy
// ledger) is not printed, and the reason of a refusal or an error is returned.
func (a *app) lateDelta() (out deltaOutput, reason string) {
	stdout := a.stdout
	var printed bytes.Buffer
	a.stdout = &printed
	out, err := a.runDelta("")
	a.stdout = stdout
	if err == nil {
		return out, ""
	}
	var refused struct {
		Reason string `json:"reason"`
	}
	if errors.Is(err, errRefused) && json.Unmarshal(printed.Bytes(), &refused) == nil {
		return out, refused.Reason
	}
	a.logEvent("error", map[string]any{"message": "delta of the switch: " + err.Error()})
	return out, err.Error()
}
