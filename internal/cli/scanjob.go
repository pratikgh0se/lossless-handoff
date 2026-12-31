package cli

// The rows of the tool calls that a scan reads (contract A11, A16, A17).

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// scanner is the inline scan of this run.
func (a *app) scanner() owner.Scanner {
	return owner.Scanner{Home: a.home, Now: a.now, Log: a.logEvent, Calls: a.writeCalls, Fill: a.fillAlternatives}
}

// jobScanner is the inline scan of a job: each write checks the row of j.
func (a *app) jobScanner(j *job) owner.Scanner {
	s := a.scanner()
	s.Fence = func(tx *sql.Tx) error { return j.fence(tx) }
	s.Ask = a.askLink
	return s
}

// askLink puts the link question of a chain for a project into the common file,
// one time for each pair (10.2, 4.10). A chat_projects row is an answered pair.
func (a *app) askLink(tx *sql.Tx, chain string, p store.Project) error {
	reasons := fmt.Sprintf(`["link","project:%d"]`, p.ID)
	var done bool
	err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM chat_projects WHERE chain = ?1 AND project_id = ?2)
		OR EXISTS (SELECT 1 FROM questions WHERE chain = ?1 AND reasons = ?3)`, chain, p.ID, reasons).Scan(&done)
	if err != nil || done {
		return err
	}
	asked, err := a.askedBefore("")
	if err != nil {
		return err
	}
	// The name is a folder name: it is cleaned as other text that code takes.
	name := cut(owner.Clean(owner.Printable(p.Name, false)), nameCut)
	options, _ := json.Marshal([]string{"Link " + name, "Do not link"}) // strings always encode
	now, tag := a.clock(), newTag(asked.tags)
	_, err = tx.Exec(`INSERT INTO questions (id, tag, chain, reasons, strict, text, options, status, asked_at)
		VALUES (?, ?, ?, ?, 0, ?, ?, 'pending', ?)`, store.ULIDAfter(now, asked.newest), tag, chain, reasons,
		"This chat works mostly in "+name+". Link it? [q:"+tag+"]", string(options), now.Format(logx.TimeFormat))
	return err
}

// callRows is what one tool call gives, nil for none.
type callRows struct{ moment, block *store.Record }

// writeCalls makes the key moments and guard blocks of the calls of a session by
// the rules of the hooks; agent is set for the calls of a subagent file. The
// masks of a long command take time, so they run here and not in the
// transaction, which only writes the rows.
func (a *app) writeCalls(sid, agent string, calls []owner.ToolCall) func(*sql.Tx) (func(), error) {
	var rows []callRows
	for _, c := range calls {
		event, in := "post-tool", hookInput{SessionID: sid, AgentID: agent, ToolUseID: c.ID, ToolName: c.Name, ToolInput: c.Input}
		if c.Failed {
			event, in.Error = "post-tool-failure", c.Result
		}
		moment, block := classify(event, in, c.TS.Format(logx.TimeFormat))
		if block != nil && c.Alternative != "" {
			block.Payload["alternative"] = alternativeShape(c.Alternative)
		}
		if moment != nil || block != nil {
			rows = append(rows, callRows{moment, block})
		}
	}
	return func(tx *sql.Tx) (func(), error) { return a.putCalls(tx, sid, rows) }
}

// alternativeShape is a command as the field alternative holds it (8.1).
func alternativeShape(command string) string { return cut(shape(command), 120) }

// fillAlternatives sets the alternative of older guard blocks that have none,
// changes no other column, and queues the guard_line job of each project (A13).
func (a *app) fillAlternatives(sid string, commands map[string]string) func(*sql.Tx) (func(), error) {
	for id, command := range commands {
		commands[id] = alternativeShape(command)
	}
	return func(tx *sql.Tx) (func(), error) {
		var drops []map[string]any
		for _, id := range slices.Sorted(maps.Keys(commands)) {
			var project int64
			err := tx.QueryRow(`UPDATE guard_blocks SET alternative = ?
				WHERE tool_use_id = ? AND COALESCE(alternative, '') = '' RETURNING project_id`, commands[id], id).Scan(&project)
			if errors.Is(err, sql.ErrNoRows) {
				continue // filled since it was read
			}
			if err != nil {
				return nil, err
			}
			drop, err := store.QueueGuardLine(tx, project, sid, a.now)
			if err != nil {
				return nil, err
			}
			if drop != nil {
				drops = append(drops, drop)
			}
		}
		return func() {
			for _, drop := range drops {
				a.logEvent("job_drop", drop)
			}
		}, nil
	}
}

// putCalls writes the rows and queues the distill job that a new key moment
// makes due. A tool use that has its row is not counted again.
func (a *app) putCalls(tx *sql.Tx, sid string, rows []callRows) (func(), error) {
	var logs []func()
	added := false
	for _, c := range rows {
		// The block comes first: a chain with no project is logged once, by the
		// key moment that is not there yet.
		if c.block != nil {
			log, err := a.writeBlock(tx, c.block)
			if err != nil {
				return nil, err
			}
			logs = append(logs, log)
		}
		if c.moment != nil {
			isNew, err := putMoment(tx, c.moment.Payload)
			if err != nil {
				return nil, err
			}
			added = added || isNew
		}
	}
	if added {
		log, err := a.queueMoment(tx, sid)
		if err != nil {
			return nil, err
		}
		logs = append(logs, log)
	}
	return func() {
		for _, log := range logs {
			log()
		}
	}, nil
}

// putMoment writes a key moment and tells if it is new.
func putMoment(tx *sql.Tx, p map[string]any) (bool, error) {
	res, err := tx.Exec(`INSERT INTO key_moments (sid, tool_use_id, ts, type, detail) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (tool_use_id) DO NOTHING`, p["sid"], p["tool_use_id"], p["ts"], p["type"], p["detail"])
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// queueMoment queues the distill job that a new key moment makes due (7.2).
func (a *app) queueMoment(tx *sql.Tx, sid string) (func(), error) {
	live, err := a.live()
	if err != nil {
		return nil, err
	}
	s, err := readDistillSession(tx, sid)
	if err != nil {
		return nil, err
	}
	if !live || s.interactive.Int64 != 1 {
		return func() {}, nil
	}
	// "post-tool" is the key moment rule.
	_, drops, err := a.queueDueDistill(tx, "post-tool", sid, s)
	return func() { a.logDrops(sid, drops) }, err
}

// writeBlock writes a new guard block of a scan and gives what logs it.
func (a *app) writeBlock(tx *sql.Tx, block *store.Record) (func(), error) {
	project, seen, err := blockState(tx, block)
	if err != nil {
		return nil, err
	}
	var drop map[string]any
	if project.Valid {
		// seen is also true for a key moment with no block, which gets one now.
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM guard_blocks WHERE tool_use_id = ?)",
			block.Payload["tool_use_id"]).Scan(&seen); err != nil {
			return nil, err
		}
		block.Payload["project_id"] = project.Int64
		if drop, err = store.PutGuardBlock(tx, block.Payload); err != nil {
			return nil, err
		}
	}
	return func() {
		if drop != nil {
			a.logEvent("job_drop", drop)
		}
		if !seen {
			a.logBlock(block, project)
		}
	}, nil
}
