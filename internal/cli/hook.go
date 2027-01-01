package cli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	hookWait       = 40 * time.Millisecond // then the run goes to the spool
	hookSpoolLimit = 5                     // 2.1
	heartbeat      = time.Hour             // post-tool refreshes last_hook_at after this (1.2 rule 5)

	// What pre-compact reads of a transcript (9.7 rule 2).
	markBytes = 16 << 20
	markLimit = 5000
)

// inputMax is the most that is read of the stdin of a hook or of the status line;
// a test sets it low.
var inputMax int64 = 32 << 20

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
	ToolInput    json.RawMessage `json:"tool_input"`
	Error        string          `json:"error"`  // of post-tool-failure
	Source       string          `json:"source"` // of session-start
}

// hook runs `pa hook session-start`, `prompt`, `post-tool`, `post-tool-failure`,
// `pre-compact`, `session-end` or `pre-tool`. Only the first two and the last print.
func (a *app) hook(args []string) error {
	events := []string{"session-start", "prompt", "post-tool", "post-tool-failure", "pre-compact", "session-end", "pre-tool"}
	if len(args) != 1 || !slices.Contains(events, args[0]) {
		return usageError("usage: pa hook " + strings.Join(events, "|"))
	}
	if os.Getenv("PA_DISTILLER") == "1" {
		a.logEvent("distiller_guard_hit", nil)
		return nil
	}
	start := time.Now()
	// No cap for pre-tool: LLD 11.5 lets a call pass after an error, so a cap
	// would turn the guard off for a long input.
	capped := args[0] != "pre-tool"
	var stdin io.Reader = os.Stdin
	if capped {
		stdin = io.LimitReader(stdin, inputMax+1)
	}
	data, err := io.ReadAll(stdin)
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
	if capped && int64(len(data)) > inputMax {
		return errors.New("hook stdin: over the limit")
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return fmt.Errorf("hook stdin: %w", err)
	}
	// The order of these checks is fixed (N1).
	if in.SessionID == "" {
		return errors.New("hook stdin: session_id is missing")
	}
	if args[0] == "pre-tool" { // reads only, also of a subagent event (N16)
		result, err = a.preTool(in)
		return err
	}
	if a.storeErr != nil {
		a.logStoreError(a.storeErr)
	}
	if in.AgentID != "" {
		result = "subagent"
		a.lockWait = hookWait
		// The spool file is written also after an error: it may hold the key moment.
		if err := errors.Join(a.subagent(args[0], in), a.flush(in.SessionID)); err != nil {
			result = "error"
			return err
		}
		return nil
	}
	if in.Transcript == "" || !filepath.IsAbs(in.Cwd) {
		return errors.New("hook stdin: transcript_path or cwd is missing")
	}
	if !paths.InClaudeProjects(in.Transcript) {
		a.logEvent("transcript_outside", nil)
		in.Transcript = "" // missing (4.3)
	}
	result, err = a.handle(args[0], in)
	// Also after an error: the recorded rows of the run must not be lost.
	err = errors.Join(err, a.flush(in.SessionID))
	if err != nil {
		result = "error"
	}
	return err
}

// handle records the event, then runs the part that is its own.
func (a *app) handle(event string, in hookInput) (string, error) {
	result, err := a.record(event, in)
	if a.storeErr != nil { // the records are queued for the spool; no block
		return result, err
	}
	if err == nil && event == "session-start" {
		result, err = a.sessionStart(in)
	}
	if err == nil && event == "prompt" {
		result, err = a.prompt(in, result)
	}
	if err == nil && result != "spooled" {
		a.hookJobs(event, in)
	}
	return result, err
}

// record writes the session and owner-input rows of a main-chat event.
func (a *app) record(event string, in hookInput) (string, error) {
	r := &hookRun{event: event, in: in, wait: eventWait(event)}
	a.lockWait = r.wait
	if a.storeErr == nil {
		result, err := a.recordStore(r)
		if !storeFault(err) {
			return result, err
		}
		a.storeErr = err
		if !store.Busy(err) {
			a.logStoreError(err)
		}
	}
	return a.recordSpool(r)
}

// eventWait is the lock wait of a hook event (1.2).
func eventWait(event string) time.Duration {
	if event == "session-start" || event == "pre-compact" || event == "session-end" {
		return startWait
	}
	return hookWait
}

// recordStore is record on a store that can be opened.
func (a *app) recordStore(r *hookRun) (string, error) {
	// Spooled rows go in first (2.1). A busy store sends this run to the spool.
	busy := a.replaySpool(r.wait)
	if err := a.load(r); err != nil {
		return "", err
	}
	if err := a.build(r); err != nil {
		return "", err
	}
	seen, err := a.readRunBlock(r)
	if err != nil {
		return "", err
	}
	result := "empty"
	if !r.on {
		result = "not_interactive"
	}
	if !busy { // a busy store never joins and never clears (N8 case 4)
		if r.start, err = a.planStart(r); err != nil {
			return "", err
		}
	}
	if r.unchanged() {
		return result, nil
	}
	return a.keep(r, busy, seen, result)
}

// readRunBlock finds the project of the guard block of a run; seen is true when
// its log line was written before.
func (a *app) readRunBlock(r *hookRun) (seen bool, err error) {
	if r.block == nil {
		return false, nil
	}
	r.project, seen, err = a.readBlock(r.block, r.wait)
	return seen, err
}

// keep writes the rows of a run, or spools them when the store is busy or turns
// them down, and logs a guard block once.
func (a *app) keep(r *hookRun, busy, seen bool, result string) (string, error) {
	if !busy {
		spooled, err := a.writeRun(r)
		if err != nil {
			return "", err
		}
		if !spooled {
			if r.block != nil && !seen {
				a.logBlock(r.block, r.project)
			}
			return result, nil
		}
	}
	a.queued = r.records
	if r.block != nil {
		a.queued = spoolBlock(a.queued, r.block, r.project)
		if !seen {
			a.logBlock(r.block, r.project)
		}
	}
	return "spooled", nil
}

// compactUUIDs gives the last markLimit top-level uuid values of the last
// markBytes of the transcript (N7). A nested "uuid" member (a model-written tool
// input) gives none. A file that cannot be read gives none: the hook goes on.
func (a *app) compactUUIDs(path string) (uuids []any) {
	data, partial, err := tail(path, markBytes)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			a.logEvent("error", map[string]any{"message": "transcript: " + err.Error()})
		}
		return nil
	}
	if _, rest, ok := bytes.Cut(data, []byte("\n")); partial {
		data = rest // the first line may be cut
		if !ok {
			return nil
		}
	}
	// A ring keeps the last markLimit values, so memory stays bounded.
	var ring [markLimit]string
	n := 0
	for _, line := range bytes.Split(data, []byte("\n")) {
		var head struct {
			UUID string `json:"uuid"`
		}
		// Invalid UTF-8 would grow past 64 bytes in a spool file.
		if !utf8.Valid(line) || json.Unmarshal(line, &head) != nil ||
			len(head.UUID) < 1 || len(head.UUID) > 64 || strings.ContainsAny(head.UUID, "\"\\\n") {
			continue
		}
		ring[n%markLimit] = head.UUID
		n++
	}
	for i := max(0, n-markLimit); i < n; i++ {
		uuids = append(uuids, ring[i%markLimit])
	}
	return uuids
}

// tail reads the last n bytes of a regular file, the whole of a smaller one;
// partial is true when the bytes start after the file start.
func tail(path string, n int64) (data []byte, partial bool, err error) {
	// Checked before the open: a pipe would block it.
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	data, err = io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-n), n))
	return data, info.Size() > n, err
}

// flush writes the queued records of the run to one spool file (2.1).
func (a *app) flush(sid string) error {
	records := a.queued
	a.queued = nil
	if len(records) == 0 {
		return nil
	}
	counts := map[string]int{}
	for _, r := range records {
		counts[r.Type]++
	}
	err := store.WriteSpool(a.home, records, a.now, func(file string, r store.Record) {
		counts[r.Type]--
		a.logEvent("spool_bad", map[string]any{"file": file, "why": "too_big", "type": r.Type, "sid": sid})
	})
	if err != nil {
		return err
	}
	for typ, n := range counts {
		if n > 0 {
			a.logEvent("spool_write", map[string]any{"sid": sid, "type": typ, "count": n})
		}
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
