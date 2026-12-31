package cli

// `pa install --switch --confirm <qid>` (LLD 15.2 step 5 a to e): the checks,
// the delta, the backups, the record and the mode live. The rest is in
// switchfinish.go.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// switchStop follows each write of a switch; a test changes it to stand in for a
// kill.
var switchStop = func(after string) error { return nil }

// switchRun is one confirmed run.
type switchRun struct {
	qid, op string
	asOf    time.Time // the age of the answer counts at this time, also at its end
}

// switchBackup holds the paths of the backups of a switch.
type switchBackup struct {
	Settings any    `json:"settings"` // null when there was no settings.json
	Config   string `json:"config"`
	Stores   string `json:"stores"`
}

// confirmSwitch is a confirmed run from step (a). lockedSwitch holds the lock.
func (a *app) confirmSwitch(qid string) error {
	run := &switchRun{qid: qid, asOf: a.clock()}
	if err := a.switchChecks(run, nil); err != nil {
		return a.backToCapture(err)
	}
	news, delta, err := a.switchDelta()
	if err != nil {
		return a.backToCapture(err)
	}
	if err := a.switchChecks(run, news); err != nil {
		return a.backToCapture(err)
	}
	if _, err := a.goLive(run.qid); err != nil {
		return err
	}
	if ok, err := a.consumeOperation(run.qid, run.op, run.asOf); err != nil {
		return err
	} else if !ok {
		return errors.New("the answer of the switch is used")
	}
	a.logOperation(run.qid, run.op, "run")
	return a.finishSwitch(map[string]any{"delta": delta})
}

// backToCapture is a refusal of a run that found the state `switching` of a
// killed run: the state goes back to `capture` (15.2). err stays as it is.
func (a *app) backToCapture(err error) error {
	if errors.Is(err, errRefused) && installState(a.home) == "switching" {
		if failed := a.setRecord("state", "capture"); failed != nil {
			return failed
		}
	}
	return err
}

// switchChecks is one round of 15.2 step 5 (a). It changes nothing.
func (a *app) switchChecks(run *switchRun, news []string) error {
	if err := a.checkSwitchReady(true, news); err != nil {
		return err
	}
	op, _, _, err := a.switchOp()
	if err != nil {
		return err
	}
	_, ok, err := a.permits(run.qid, op, run.asOf)
	if err != nil {
		return err
	}
	if !ok {
		a.logOperation(echo(run.qid), op, "refused")
		return a.refuse("op_not_confirmed", nil)
	}
	run.op = op
	// A killed run leaves `switching`, and this run is its repair.
	_, _, err = a.checkDoctor("switch_open")
	return err
}

// permits is operationAnswer on the common file.
func (a *app) permits(qid, op string, at time.Time) (source string, ok bool, err error) {
	db, err := store.OpenRead(store.Path(a.home, "common"))
	if err != nil {
		return "", false, err
	}
	defer db.Close()
	return operationAnswer(db, qid, op, at)
}

// switchDelta runs the delta (12.5) and returns the prefixes of the active
// projects that got a new rule or a new `review` question by it.
func (a *app) switchDelta() (news []string, out deltaOutput, err error) {
	active, err := a.activeFiles()
	if err != nil {
		return nil, out, err
	}
	before, err := pendingReviews(active)
	if err != nil {
		return nil, out, err
	}
	if out, err = a.runDelta(""); err != nil {
		return nil, out, err
	}
	after, err := pendingReviews(active)
	if err != nil {
		return nil, out, err
	}
	for id, prefix := range after {
		if before[id] == "" {
			news = append(news, prefix)
		}
	}
	for _, id := range out.NewRules {
		prefix := id[:max(0, strings.LastIndex(id, "-D"))]
		if active[prefix] != "" {
			news = append(news, prefix)
		}
	}
	return news, out, nil
}

// activeFiles maps the prefix of each active project (12.4) to its store file.
func (a *app) activeFiles() (map[string]string, error) {
	active, err := a.activeRoots(nil)
	if err != nil {
		return nil, err
	}
	rows, err := query(store.Path(a.home, "common"), "SELECT prefix, project_key, root FROM projects WHERE id <> 1")
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, p := range rows {
		path := store.Path(a.home, fmt.Sprint(p["project_key"]))
		if slices.Contains(a.files, path) &&
			slices.ContainsFunc(active, func(r activeRoot) bool { return r.root == p["root"] }) {
			files[fmt.Sprint(p["prefix"])] = path
		}
	}
	return files, nil
}

// pendingReviews maps each pending `review` question of the files to the prefix
// of its project.
func pendingReviews(files map[string]string) (map[string]string, error) {
	pending := map[string]string{}
	for prefix, path := range files {
		rows, err := query(path, `SELECT id FROM questions WHERE status = 'pending' AND reasons = '["review"]'`)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			pending[fmt.Sprint(r["id"])] = prefix
		}
	}
	return pending, nil
}

// goLive is 15.2 step 5 (c) to (e) without the answer: the backups, the record
// and the mode. The record holds the question qid, for a resume.
func (a *app) goLive(qid string) (b switchBackup, err error) {
	path, settings, err := readSettings()
	if err != nil {
		return b, err
	}
	if _, err := os.Stat(path); err == nil {
		if b.Settings, err = a.backupSettings(settings); err != nil {
			return b, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return b, err
	}
	cfg, err := os.ReadFile(filepath.Join(a.home, "config.json"))
	if err != nil {
		return b, err
	}
	if b.Config, err = a.backupFile("config", cfg); err != nil {
		return b, err
	}
	if b.Stores, err = a.backupSet(); err != nil {
		return b, err
	}
	if err := switchStop("backups"); err != nil {
		return b, err
	}
	if err := a.writeSwitching(b, settings, qid); err != nil {
		return b, err
	}
	if err := switchStop("record"); err != nil {
		return b, err
	}
	if err := config.SetLive(a.home); err != nil {
		return b, err
	}
	return b, switchStop("mode")
}

// writeSwitching puts install.json with the state `switching` in place of the
// capture record, whose keys stay.
func (a *app) writeSwitching(b switchBackup, settings []byte, qid string) error {
	p, err := switchSettings(settings, "")
	if err != nil {
		return err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(settings, &top); err != nil {
		return fmt.Errorf("settings.json: %w", err)
	}
	var statusLine any // null when there is no key
	if v, ok := top["statusLine"]; ok {
		statusLine = string(v) // a string keeps the bytes
	}
	path := filepath.Join(a.home, "install.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var old map[string]json.RawMessage
	if err := json.Unmarshal(data, &old); err != nil {
		return fmt.Errorf("install.json: %w", err)
	}
	if old["pa"] == nil { // the status line command needs it, also in a later run
		return errors.New("install.json: no pa")
	}
	record := map[string]any{}
	for k, v := range old {
		record[k] = v
	}
	record["state"], record["switched_at"] = "switching", a.now.Format(logx.TimeFormat)
	record["switch_backups"], record["old_entries"], record["status_line_before"] = b, p.removed, statusLine
	record["question"] = qid
	if data, err = json.MarshalIndent(record, "", "  "); err != nil {
		return err
	}
	return a.writeFile(path, append(data, '\n'))
}
