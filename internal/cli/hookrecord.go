package cli

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// hookRun is the state of one record call.
type hookRun struct {
	event string
	in    hookInput
	wait  time.Duration

	chain string
	value sql.NullInt64  // interactive of the stored session
	seen  sql.NullString // last_hook_at of the stored session
	known bool

	now         string
	interactive any
	why         string
	on          bool
	records     []store.Record
	start       *startPlan    // nil unless a session-start decides a chain
	block       *store.Record // the guard block of a post-tool-failure
	project     sql.NullInt64 // the primary project for it
}

// replaySpool puts spooled rows in. It reports a busy store.
func (a *app) replaySpool(wait time.Duration) (busy bool) {
	err := store.ReplaySpool(a.home, hookSpoolLimit, wait, a.logEvent)
	if store.Busy(err) {
		return true
	}
	if err != nil {
		a.logEvent("error", map[string]any{"message": "spool: " + err.Error()})
	}
	return false
}

// storeFault reports an error of the store itself: a lock, or a file that cannot
// be used. A row that the store turns down is none (code 19).
func storeFault(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff != 19
}

func (a *app) logStoreError(err error) {
	a.logEvent("error", map[string]any{"message": "store: " + err.Error()})
}

// recordSpool queues the records of a run that cannot use the store (2.1). A run
// that read no session takes the session as a new one with its own chain.
func (a *app) recordSpool(r *hookRun) (string, error) {
	if r.records == nil {
		r.chain, r.value, r.seen, r.known = r.in.SessionID, sql.NullInt64{}, sql.NullString{}, false
		if err := a.setInteractive(r); err != nil {
			return "", err
		}
		if err := a.build(r); err != nil {
			return "", err
		}
	}
	a.queued = r.records
	// A guard block needs its project; without one the scan finds it later (8.1).
	if r.block != nil && r.project.Valid {
		a.queued = spoolBlock(a.queued, r.block, r.project)
		a.logBlock(r.block, r.project)
	}
	if r.event != "session-start" {
		return "spooled", nil
	}
	// The session can be a known one: then only the mark tells its next prompt.
	if store.Busy(a.storeErr) && (r.on || r.interactive == nil) {
		if err := os.WriteFile(a.startMark(r.in.SessionID), nil, 0o600); err != nil {
			return "", err
		}
	}
	return "deferred", nil
}

// startMark is the file that says that a start block of the session is still to
// print. Its name has no `.json`, so no replay reads it.
func (a *app) startMark(sid string) string {
	return filepath.Join(a.home, "spool", fmt.Sprintf("%x.start", sha256.Sum256([]byte(sid))))
}

// startLost reports a start block of the session that a lock stopped.
func (a *app) startLost(sid string) bool {
	_, err := os.Lstat(a.startMark(sid))
	return err == nil
}

// startPrinted takes the mark away; most sessions have none.
func (a *app) startPrinted(sid string) {
	if err := os.Remove(a.startMark(sid)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		a.logEvent("error", map[string]any{"message": "start mark: " + err.Error()})
	}
}

// load reads the stored session, the time of the run and the interactive decision.
func (a *app) load(r *hookRun) (err error) {
	r.chain, r.value, r.seen, r.known, err = a.session(r.in.SessionID, r.wait)
	if err != nil {
		return err
	}
	return a.setInteractive(r)
}

// setInteractive sets the time of the run and the interactive decision.
func (a *app) setInteractive(r *hookRun) error {
	r.now = a.heartbeatTime(r)
	if r.value.Valid {
		r.interactive = r.value.Int64
		return nil
	}
	rules, err := owner.LoadRules(a.home)
	if err != nil {
		if r.event == "session-start" {
			err = errors.Join(err, a.damagedStart(r.in, r.chain))
		}
		return err
	}
	r.interactive, r.why = rules.Hook(os.Getenv("CLAUDE_CODE_ENTRYPOINT"), r.in.Cwd, r.in.Transcript)
	return nil
}

// afterTool is true for the two events that run after a tool call.
func (r *hookRun) afterTool() bool { return r.event == "post-tool" || r.event == "post-tool-failure" }

// heartbeatTime is last_hook_at: a fresh one stays after a tool call.
func (a *app) heartbeatTime(r *hookRun) string {
	if r.afterTool() && r.seen.String != "" {
		if t, err := time.Parse(time.RFC3339Nano, r.seen.String); err == nil && a.now.Sub(t) <= heartbeat {
			return r.seen.String
		}
	}
	return a.now.Format(logx.TimeFormat)
}

// build makes the records of the run: the session row, then those of the event.
func (a *app) build(r *hookRun) error {
	r.on = r.interactive == 1 || r.interactive == int64(1)
	session := map[string]any{
		"sid": r.in.SessionID, "chain": r.chain, "transcript": r.in.Transcript, "cwd": r.in.Cwd,
		"started_at": a.now.Format(logx.TimeFormat), "last_hook_at": r.now, "interactive": r.interactive,
	}
	if r.event == "session-end" {
		session["ended_at"] = r.now
	}
	r.records = []store.Record{{Type: "session", Payload: session}}
	// Key moments and guard blocks do not depend on interactive (7.1, 8.1).
	moment, block := classify(r.event, r.in, a.now.Format(logx.TimeFormat))
	r.block = block
	if moment != nil {
		r.records = append(r.records, *moment)
	}
	more, err := a.eventRecords(r)
	r.records = append(r.records, more...)
	return err
}

// eventRecords gives the records that belong to the event of the run.
func (a *app) eventRecords(r *hookRun) ([]store.Record, error) {
	switch {
	case r.event == "pre-compact":
		return a.compactRecords(r), nil // marks do not depend on interactive (N7)
	case !r.on:
		return nil, nil
	case r.event == "prompt":
		if rec, ok := owner.Typed(r.in.SessionID, r.chain, r.in.PromptID, r.in.Prompt, a.now); ok {
			return []store.Record{rec}, nil
		}
	case r.event == "post-tool" && r.in.ToolName == "AskUserQuestion":
		var asked owner.Asked
		if err := json.Unmarshal(r.in.ToolResponse, &asked); err != nil {
			return nil, fmt.Errorf("hook tool_response: %w", err)
		}
		return owner.Popup(r.in.SessionID, r.chain, r.in.ToolUseID, asked, a.now), nil
	}
	return nil, nil
}

// compactRecords gives the compact_marks record of a pre-compact event.
func (a *app) compactRecords(r *hookRun) []store.Record {
	uuids := a.compactUUIDs(r.in.Transcript)
	if len(uuids) == 0 {
		return nil
	}
	return []store.Record{{Type: "compact_marks", Payload: map[string]any{
		"sid": r.in.SessionID, "ts": r.now, "uuids": uuids,
	}}}
}

// unchanged is true for a known session with a fresh heartbeat: nothing changes.
func (r *hookRun) unchanged() bool {
	if !r.known || r.start != nil || r.block != nil || len(r.records) != 1 || r.event == "session-end" || r.now != r.seen.String {
		return false
	}
	return r.value.Valid || r.interactive == nil && r.afterTool()
}

// writeRun writes the records to the store. It reports a busy store, so the caller spools.
func (a *app) writeRun(r *hookRun) (spooled bool, err error) {
	skipped := false
	var project sql.NullInt64
	var drop map[string]any
	more := func(tx *sql.Tx) (err error) {
		// A session that is already 0 was logged when it was decided.
		if r.why != "" && (r.event == "prompt" || r.interactive != nil) {
			skipped, err = owner.FirstSkip(tx, r.in.SessionID)
		}
		// Here, so that an unknown session has its chain and project already.
		if err == nil && r.block != nil {
			if project, _, err = blockState(tx, r.block); err == nil && project.Valid {
				r.block.Payload["project_id"] = project.Int64
				drop, err = store.PutGuardBlock(tx, r.block.Payload)
			}
		}
		return err
	}
	db, err := store.OpenWriteWait(store.Path(a.home, "common"), r.wait)
	if err != nil {
		return false, err
	}
	defer db.Close()
	if r.start != nil {
		err = a.applyStart(db, r, more)
	} else {
		err = store.Apply(db, r.records, more, a.logEvent)
	}
	if err == nil {
		r.project = project
		if drop != nil {
			a.logEvent("job_drop", drop)
		}
		a.logWritten(r, skipped)
		return false, nil
	}
	if store.Busy(err) {
		return true, nil
	}
	return false, err
}

// logWritten logs what a direct write did.
func (a *app) logWritten(r *hookRun, skipped bool) {
	if skipped {
		a.logEvent("owner_input_skipped", map[string]any{"sid": r.in.SessionID, "chain": r.chain,
			"entrypoint": os.Getenv("CLAUDE_CODE_ENTRYPOINT"), "why": r.why})
	}
	for _, rec := range r.records[1:] {
		if rec.Type != "owner_input" {
			continue
		}
		a.logEvent("owner_input", map[string]any{"sid": r.in.SessionID, "chain": r.chain,
			"source_id": rec.Payload["source_id"], "kind": rec.Payload["kind"]})
	}
}
