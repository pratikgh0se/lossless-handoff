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

// lockedSwitch is each run of the switch that writes. Of two runs at the same
// moment one waits here, and reads the state after it has the lock.
func (a *app) lockedSwitch(qid string) error {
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
		return a.repairMode(false)
	}
	return a.confirmSwitch(qid)
}

// resumeSwitch ends a switch that was killed after step (e). It asks nothing and
// refuses nothing: the answer is used up if it was not yet, then the delta, then
// steps (f) to (h).
func (a *app) resumeSwitch() error {
	extra := map[string]any{}
	mode, err := config.Mode(a.home)
	if err != nil {
		return err
	}
	if mode != "live" {
		if extra["config"], err = a.restoreConfig(false); err != nil {
			return err
		}
	}
	if err := a.consumeRecorded(); err != nil {
		return err
	}
	out, reason := a.lateDelta()
	extra["delta"] = out
	if reason != "" {
		extra["delta_not_run"] = reason
	}
	return a.finishSwitch(extra)
}

// consumeRecorded uses up the answer that step (d) recorded. One that is used
// already stays as it is. Its age counts at the time of the answer.
func (a *app) consumeRecorded() error {
	rec, err := a.switchRecord()
	if err != nil {
		return err
	}
	rows, err := query(store.Path(a.home, "common"), "SELECT op, answered_at FROM questions WHERE id = ?", rec.Question)
	if err != nil || len(rows) == 0 {
		return err
	}
	text := rowText(rows[0])
	at, err := time.Parse(logx.TimeFormat, text("answered_at"))
	if err != nil {
		return err
	}
	ok, err := a.consumeOperation(rec.Question, text("op"), at)
	if ok {
		a.logOperation(rec.Question, text("op"), "run")
	}
	return err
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
