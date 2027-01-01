package cli

// Key moments (LLD 7.1) and guard blocks (8.1) of a tool event.

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

var (
	commitCommand = regexp.MustCompile(`(^|[;&|(]\s*)git\s+(-C\s+\S+\s+)?commit\b`)
	prCommand     = regexp.MustCompile(`\bgh\s+pr\s+(create|merge)\b|\bglab\s+mr\s+(create|merge)\b`)
	buildCommand  = regexp.MustCompile(`\b(make|go\s+(build|test|vet)|(npm|pnpm|yarn|bun)\s+(run\s+)?(build|test)|` +
		`cargo\s+(build|test)|pytest|python3?\s+-m\s+pytest|gradle|mvn|swift\s+(build|test)|xcodebuild|tsc)\b`)

	blockedBy  = regexp.MustCompile(`BLOCKED by (\S+)`)
	afterError = regexp.MustCompile(`hook error: *(\S+)`)
	reasonLine = regexp.MustCompile(`(?i)^(reason|rule|pattern|why)\s*:\s*(.+)`)

	quoted       = regexp.MustCompile(`"(\\.|[^"\\])*"|'[^']*'`)
	number       = regexp.MustCompile(`\b[0-9]+\b`)
	hexRun       = regexp.MustCompile(`\b[0-9a-fA-F]{7,}\b`)
	absolutePath = regexp.MustCompile(`(^|[\s=<>(;|&])(/[^\s;|&<>()"']+)`)
)

// classify gives the key moment and the guard block of a post-tool or
// post-tool-failure event, nil for none. The block has no project_id yet.
func classify(event string, in hookInput, ts string) (moment, block *store.Record) {
	if in.ToolUseID == "" || event != "post-tool" && event != "post-tool-failure" {
		return nil, nil
	}
	// The replay refuses a whole spool file for a longer id. A cut id would not
	// match the scan of the same call, so there is no record.
	if max(len(in.SessionID), len(in.ToolUseID), len(in.AgentID)) > store.SpoolIDMax {
		return nil, nil
	}
	var input struct {
		Command any `json:"command"`
	}
	_ = json.Unmarshal(in.ToolInput, &input) // no object: no command
	command, isText := input.Command.(string)
	bash := in.ToolName == "Bash" && isText

	kind := momentKind(event, in.Error, bash, command)
	if kind == "guard" {
		block = guardBlock(in, command, ts)
	}
	if kind != "" && bash {
		moment = &store.Record{Type: "key_moment", Payload: map[string]any{"sid": in.SessionID,
			"tool_use_id": in.ToolUseID, "ts": ts, "type": kind, "detail": cut(owner.Mask(owner.Flatten(command)), 300)}}
	}
	return moment, block
}

// momentKind gives the key moment type of an event (LLD 7.1, 8.1), "" for none.
func momentKind(event, errText string, bash bool, command string) string {
	switch {
	case event == "post-tool":
		if bash && commitCommand.MatchString(command) {
			return "commit"
		}
		if bash && prCommand.MatchString(command) {
			return "pr"
		}
		return ""
	case strings.HasPrefix(errText, "PreToolUse:") && strings.Contains(errText, " hook error"):
		return "guard"
	case bash && buildCommand.MatchString(command):
		return "build_fail"
	}
	return ""
}

// guardBlock reads the fields of 8.1 from the error of a blocked call.
func guardBlock(in hookInput, command, ts string) *store.Record {
	tool, _, _ := strings.Cut(strings.TrimPrefix(in.Error, "PreToolUse:"), " hook error")
	guard := "hook"
	if m := blockedBy.FindStringSubmatch(in.Error); m != nil {
		guard = m[1]
	} else if m := afterError.FindStringSubmatch(in.Error); m != nil {
		guard = m[1]
	}
	var reason, second string
	filled := 0
	for _, line := range strings.Split(in.Error, "\n") {
		if m := reasonLine.FindStringSubmatch(line); m != nil {
			reason = m[2]
			break
		}
		if strings.TrimSpace(line) != "" {
			if filled++; filled == 2 {
				second = line
			}
		}
	}
	payload := map[string]any{"tool_use_id": in.ToolUseID, "tool": cut(owner.Clean(tool), 64), "guard": cut(owner.Clean(guard), 24),
		"reason": cut(owner.Clean(cmp.Or(reason, second)), 120), "shape": cut(shape(command), 120),
		"sid": in.SessionID, "ts": ts}
	if in.AgentID != "" {
		payload["agent_id"] = in.AgentID
	}
	return &store.Record{Type: "guard_block", Payload: payload}
}

// shape is the command of a blocked call without its values (8.1). Secrets are
// masked first: a changed token would no longer be found.
func shape(command string) string {
	s := owner.Clean(command)
	s = quoted.ReplaceAllString(s, `"…"`)
	s = number.ReplaceAllString(s, "N")
	s = hexRun.ReplaceAllString(s, "H")
	return absolutePath.ReplaceAllStringFunc(s, func(m string) string {
		at := strings.IndexByte(m, '/')
		return m[:at] + "/…/" + path.Base(m[at:])
	})
}

// blockState gives the primary project of the chain of the block's session, and
// whether its tool use already has a row.
func blockState(db interface {
	QueryRow(string, ...any) *sql.Row
}, block *store.Record) (project sql.NullInt64, seen bool, err error) {
	err = db.QueryRow(`SELECT (SELECT p.project_id FROM sessions s JOIN chat_projects p
			ON p.chain = s.chain AND p.role = 'primary' WHERE s.sid = ?1),
		EXISTS (SELECT 1 FROM guard_blocks WHERE tool_use_id = ?2) OR EXISTS (SELECT 1 FROM key_moments WHERE tool_use_id = ?2)`,
		block.Payload["sid"], block.Payload["tool_use_id"]).Scan(&project, &seen)
	return project, seen, err
}

// readBlock is blockState on the store as it is now.
func (a *app) readBlock(block *store.Record, wait time.Duration) (project sql.NullInt64, seen bool, err error) {
	db, err := store.OpenReadWait(store.Path(a.home, "common"), wait)
	if err != nil {
		return project, false, err
	}
	defer db.Close()
	return blockState(db, block)
}

// spoolBlock gives records with the block, when its project is known (N15).
func spoolBlock(records []store.Record, block *store.Record, project sql.NullInt64) []store.Record {
	if !project.Valid {
		return records
	}
	block.Payload["project_id"] = project.Int64
	return append(records, *block)
}

// logBlock logs a new guard block.
func (a *app) logBlock(block *store.Record, project sql.NullInt64) {
	agent, _ := block.Payload["agent_id"].(string)
	fields := map[string]any{"sid": block.Payload["sid"], "guard": block.Payload["guard"], "agent_id": agent,
		"has_alternative": block.Payload["alternative"] != nil && block.Payload["alternative"] != ""}
	if !project.Valid {
		fields["project"] = nil
	}
	a.logEvent("guard_block", fields)
}

// subagent queues the matches of a subagent event for the spool; it writes no
// row and no session (1.2 rule 2, N15).
func (a *app) subagent(event string, in hookInput) error {
	moment, block := classify(event, in, a.now.Format(logx.TimeFormat))
	if moment != nil {
		a.queued = append(a.queued, *moment)
	}
	if block == nil {
		return nil
	}
	project, seen, err := a.readBlock(block, hookWait)
	if err != nil {
		return err
	}
	a.queued = spoolBlock(a.queued, block, project)
	if !seen {
		a.logBlock(block, project)
	}
	return nil
}
