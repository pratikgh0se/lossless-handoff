package cli

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	hookWait       = 40 * time.Millisecond // then the run goes to the spool
	hookSpoolLimit = 5                     // 2.1
	heartbeat      = time.Hour             // post-tool refreshes last_hook_at after this (1.2 rule 5)
)

// hookInput is the stdin of a hook event (J.2).
type hookInput struct {
	SessionID    string          `json:"session_id"`
	Transcript   string          `json:"transcript_path"`
	Cwd          string          `json:"cwd"`
	AgentID      string          `json:"agent_id"`
	Prompt       string          `json:"prompt"`
	PromptID     string          `json:"prompt_id"`
	ToolName     string          `json:"tool_name"`
	ToolUseID    string          `json:"tool_use_id"`
	ToolResponse json.RawMessage `json:"tool_response"`
	Source       string          `json:"source"` // of session-start
}

// hook runs `pa hook session-start`, `prompt` or `post-tool`. post-tool
// prints nothing.
func (a *app) hook(args []string) error {
	if len(args) != 1 || (args[0] != "session-start" && args[0] != "prompt" && args[0] != "post-tool") {
		return usageError("usage: pa hook session-start|prompt|post-tool")
	}
	if os.Getenv("PA_DISTILLER") == "1" {
		a.logEvent("distiller_guard_hit", nil)
		return nil
	}
	start := time.Now()
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	var in hookInput
	result := "error"
	defer func() {
		fields := map[string]any{"event": args[0], "sid": in.SessionID, "agent_id": in.AgentID,
			"ms": time.Since(start).Milliseconds(), "bytes": len(data), "result": result}
		if args[0] == "session-start" {
			fields["source"] = in.Source
		}
		a.logEvent("hook", fields)
	}()
	if err := json.Unmarshal(data, &in); err != nil {
		return fmt.Errorf("hook stdin: %w", err)
	}
	if in.AgentID != "" {
		result = "subagent"
		return nil
	}
	if in.SessionID == "" || in.Transcript == "" || !filepath.IsAbs(in.Cwd) {
		return errors.New("hook stdin: session_id, transcript_path or cwd is missing")
	}
	if !paths.InClaudeProjects(in.Transcript) {
		a.logEvent("transcript_outside", nil)
		in.Transcript = "" // missing (4.3)
	}
	result, err = a.record(args[0], in)
	if err == nil && args[0] == "session-start" {
		result, err = a.sessionStart(in)
	}
	if err == nil && args[0] == "prompt" {
		result, err = a.prompt(in, result)
	}
	// Also after an error: the recorded rows of the run must not be lost.
	err = errors.Join(err, a.flush(in.SessionID))
	if err != nil {
		result = "error"
	}
	return err
}

// record writes the session and owner-input rows of a main-chat event.
func (a *app) record(event string, in hookInput) (result string, err error) {
	// Spooled rows go in first (2.1). A busy store sends this run to the spool.
	wait, busy := hookWait, false
	if event == "session-start" {
		wait = startWait
	}
	a.lockWait = wait
	if err := store.ReplaySpool(a.home, hookSpoolLimit, wait, a.logEvent); store.Busy(err) {
		busy = true
	} else if err != nil {
		a.logEvent("error", map[string]any{"message": "spool: " + err.Error()})
	}

	chain, value, seen, known, err := a.session(in.SessionID, wait)
	if err != nil {
		return "", err
	}
	now := a.now.Format(logx.TimeFormat)
	if event == "post-tool" && seen.String != "" {
		if t, err := time.Parse(time.RFC3339Nano, seen.String); err == nil && a.now.Sub(t) <= heartbeat {
			now = seen.String
		}
	}
	var interactive any
	var why string
	if value.Valid {
		interactive = value.Int64
	} else {
		rules, err := owner.LoadRules(a.home)
		if err != nil {
			return "", err
		}
		interactive, why = rules.Hook(os.Getenv("CLAUDE_CODE_ENTRYPOINT"), in.Cwd, in.Transcript)
	}
	records := []store.Record{{Type: "session", Payload: map[string]any{
		"sid": in.SessionID, "chain": chain, "transcript": in.Transcript, "cwd": in.Cwd,
		"started_at": a.now.Format(logx.TimeFormat), "last_hook_at": now, "interactive": interactive,
	}}}
	on := interactive == 1 || interactive == int64(1)
	if on {
		switch {
		case event == "prompt":
			if r, ok := owner.Typed(in.SessionID, chain, in.PromptID, in.Prompt, a.now); ok {
				records = append(records, r)
			}
		case event == "post-tool" && in.ToolName == "AskUserQuestion":
			var asked owner.Asked
			if err := json.Unmarshal(in.ToolResponse, &asked); err != nil {
				return "", fmt.Errorf("hook tool_response: %w", err)
			}
			records = append(records, owner.Popup(in.SessionID, chain, in.ToolUseID, asked, a.now)...)
		}
	}
	result = "empty"
	if !on {
		result = "not_interactive"
	}
	// Nothing changes for a known session with a fresh heartbeat.
	if known && len(records) == 1 && now == seen.String && (value.Valid || interactive == nil && event == "post-tool") {
		return result, nil
	}

	if !busy {
		skipped := false
		var more func(*sql.Tx) error
		// A session that is already 0 was logged when it was decided.
		if why != "" && (event == "prompt" || interactive != nil) {
			more = func(tx *sql.Tx) (err error) {
				skipped, err = owner.FirstSkip(tx, in.SessionID)
				return err
			}
		}
		db, err := store.OpenWriteWait(store.Path(a.home, "common"), wait)
		if err != nil {
			return "", err
		}
		defer db.Close()
		switch err := store.Apply(db, records, more, a.logEvent); {
		case err == nil:
			if skipped {
				a.logEvent("owner_input_skipped", map[string]any{"sid": in.SessionID, "chain": chain,
					"entrypoint": os.Getenv("CLAUDE_CODE_ENTRYPOINT"), "why": why})
			}
			for _, r := range records[1:] {
				a.logEvent("owner_input", map[string]any{"sid": in.SessionID, "chain": chain,
					"source_id": r.Payload["source_id"], "kind": r.Payload["kind"]})
			}
			return result, nil
		case !store.Busy(err):
			return "", err
		}
	}
	a.queued = records
	return "spooled", nil
}

// flush writes the queued records of the run to one spool file (2.1).
func (a *app) flush(sid string) error {
	records := a.queued
	a.queued = nil
	if len(records) == 0 {
		return nil
	}
	if err := store.WriteSpool(a.home, records, a.now); err != nil {
		return err
	}
	counts := map[string]int{}
	for _, r := range records {
		counts[r.Type]++
	}
	for typ, n := range counts {
		a.logEvent("spool_write", map[string]any{"sid": sid, "type": typ, "count": n})
	}
	return nil
}

// session reads the row of sid. A session without one starts its own chain (R3).
func (a *app) session(sid string, wait time.Duration) (chain string, interactive sql.NullInt64, lastHook sql.NullString, known bool, err error) {
	db, err := store.OpenReadWait(store.Path(a.home, "common"), wait)
	if err != nil {
		return "", interactive, lastHook, false, err
	}
	defer db.Close()
	err = db.QueryRow("SELECT chain, interactive, last_hook_at FROM sessions WHERE sid = ?", sid).
		Scan(&chain, &interactive, &lastHook)
	if errors.Is(err, sql.ErrNoRows) {
		return sid, interactive, lastHook, false, nil
	}
	return chain, interactive, lastHook, err == nil, err
}
