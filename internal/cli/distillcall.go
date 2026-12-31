package cli

// The model call of a distill job and its failure rules (LLD 7.4, 7.7, J.3, Appendix I;
// contract S5-4A to S5-4G, R13).

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const distillTimeout = 120 * time.Second

// maxCallOut caps the stdout kept from one model call. A J.3 envelope of at most
// 10 short lines is far smaller; a program that writes more is a failed call.
const maxCallOut = 1 << 20

// capBuffer keeps at most max bytes and marks the overflow. It drops the rest and
// never fails the write, so the program is not killed by a broken pipe. The buffer
// is a named field: an embedded one gives its ReadFrom to capBuffer, and io.Copy
// then uses that and goes around the limit of Write.
type capBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if room := c.max - c.Len(); len(p) > room {
		c.over = true
		if room > 0 {
			c.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return c.buf.Write(p)
}

func (c *capBuffer) Len() int      { return c.buf.Len() }
func (c *capBuffer) Bytes() []byte { return c.buf.Bytes() }

// distillPrompt is Appendix I, byte for byte.
const distillPrompt = `PA-DISTILLER v1
You read part of a chat between an owner and an AI coding agent. Find what the agent should remember that the owner decided or stated and that is NOT already in the KNOWN ENTRIES list.
Output only JSON lines, at most 10, no other text. Each line:
{"kind":"rule|decision|task|dead_end","text":"...","why":"...","quote":"...","seg":"S<n>","priority":"critical|important|normal","scope":"project|all"}
Rules:
- rule = a standing instruction that should hold beyond this task; write it in general words. decision = a choice the owner made or approved. task = open work the owner asked for. dead_end = an approach that failed or was abandoned.
- For rule and decision, "quote" MUST be copied exactly from one OWNER segment, and "seg" MUST name that segment. Never quote CLAUDE or TOOL segments.
- Use priority critical only when the owner's words say never, always, must, or a hard rule. scope all only when the owner says a rule or decision applies to all projects.
- text and why: at most 300 characters each, one line, no headings.
- If nothing new is worth keeping, output nothing.
KNOWN ENTRIES and SEGMENTS follow.
`

// modelArgs are the arguments of LLD 7.4 after the program name.
var modelArgs = []string{"-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05",
	"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--tools", "", "--setting-sources", "", "--no-session-persistence"}

// errCallFailed ends the job failed (R13); the failure is already recorded.
var errCallFailed = errors.New("distill call failed")

// errNoAnswer says that the job went back to the queue for no answer; its row is
// already written.
var errNoAnswer = errors.New("distill_retry")

// callClass is what a call gave (LLD 7.7).
type callClass int

const (
	callOK    callClass = iota
	badAnswer           // the model answered, but the call failed
	noAnswer            // the model was not reached
)

// envelope is the J.3 answer of the model program.
type envelope struct {
	IsError   bool    `json:"is_error"`
	Result    string  `json:"result"`
	TotalCost float64 `json:"total_cost_usd"`
	Usage     struct {
		In        int64 `json:"input_tokens"`
		CacheNew  int64 `json:"cache_creation_input_tokens"`
		CacheRead int64 `json:"cache_read_input_tokens"`
		Out       int64 `json:"output_tokens"`
	} `json:"usage"`
}

// tokensIn is all the input tokens of a call, cached or not.
func (e envelope) tokensIn() int64 { return e.Usage.In + e.Usage.CacheNew + e.Usage.CacheRead }

// modelProgram is the program of a call: PA_CLAUDE_BIN, or claude on PATH.
func modelProgram() string {
	if bin := os.Getenv("PA_CLAUDE_BIN"); bin != "" {
		return bin
	}
	return "claude"
}

// modelCommand is the one place that prepares a start of the model program: in dir,
// with stdin as its input. The end of ctx kills the whole process group.
func modelCommand(ctx context.Context, dir, stdin string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, modelProgram(), args...)
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(stdin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	return cmd
}

// call is one finished model call: the piece that it read and what came back.
type call struct {
	piece   piece
	rest    bool     // the window has bytes after the piece
	env     envelope // zero when the stdout held none
	class   callClass
	results []string // the lines of a good call
}

// callModel runs one call in a new empty folder under PA_HOME/tmp, removed after,
// and sorts what came back (LLD 7.7).
func (a *app) callModel(j *job, p piece) (c call, err error) {
	c = call{piece: p, class: noAnswer}
	dir := filepath.Join(a.home, "tmp", "distill-"+j.id)
	if err = os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return c, err
	}
	if err = os.RemoveAll(dir); err == nil {
		err = os.Mkdir(dir, 0o700)
	}
	if err != nil {
		return c, err
	}
	defer os.RemoveAll(dir)

	var in strings.Builder
	in.WriteString(distillPrompt + "SEGMENTS\n")
	for _, l := range p.lines {
		in.WriteString(l + "\n")
	}
	in.WriteString("KNOWN ENTRIES\n")
	for _, l := range j.context {
		in.WriteString(l + "\n")
	}

	ctx, cancel := context.WithTimeout(context.Background(), a.seam("PA_DISTILL_TIMEOUT_S", distillTimeout))
	defer cancel()
	out := &capBuffer{max: maxCallOut}
	cmd := modelCommand(ctx, dir, in.String(), modelArgs)
	cmd.Stdout, cmd.Env = out, append(os.Environ(), "PA_DISTILLER=1")
	runErr := cmd.Run() // exit not 0, timeout or no program
	if out.over {
		c.class = badAnswer
		return c, nil
	}
	// The stdout decides the class, also after a failed end.
	body := bytes.TrimSpace(out.Bytes())
	if len(body) == 0 || body[0] != '{' || !json.Valid(body) {
		return c, nil
	}
	decodeErr := json.Unmarshal(body, &c.env)
	if c.env.Usage.Out > 0 {
		c.class = badAnswer
	}
	if runErr == nil && decodeErr == nil && !c.env.IsError {
		if lines, ok := resultLines(c.env.Result); ok { // a non-JSON result is a failed call
			c.class, c.results = callOK, lines
		}
	}
	return c, nil
}

// distillPieces makes the calls of j, one per piece, and moves distill_off over
// each finished piece (LLD 7.3). A bad answer ends the job failed; no answer
// (7.7) and the daily cap (7.6) put it back in the queue.
func (a *app) distillPieces(db *sql.DB, j *job, project sql.NullInt64) error {
	full := "" // the end of the cap day, once a call reached the cap
	for i, p := range j.pieces {
		day, until, err := a.takeCall(db, j, i == 0, full)
		if err != nil {
			return err
		}
		full = until
		c, err := a.callModel(j, p)
		if err != nil {
			return err
		}
		c.rest = j.more || i < len(j.pieces)-1
		j.noAnswer = c.class == noAnswer // also when the job has lost its row
		// The tokens are spent, also when the job has lost its row.
		if _, err := db.Exec("UPDATE cap_days SET tokens = tokens + ? + ? WHERE day = ?",
			c.env.tokensIn(), c.env.Usage.Out, day); err != nil {
			return err
		}
		if c.class == callOK {
			// Before distill_off moves: a job that stops here reads the piece again.
			if err := a.distillLines(db, j, p, c.results); err != nil {
				return err
			}
		}
		if err := a.finishCall(db, j, project, c); err != nil {
			return err
		}
		if c.class != callOK {
			return errCallFailed
		}
	}
	if !j.more {
		return nil
	}
	// The window has more pieces than one job runs: a continue job takes the rest.
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return err
	}
	_, drops, err := queueDistill(tx, project, j.sid, "continue", a.now)
	if err = errors.Join(err, tx.Commit()); err != nil {
		return err
	}
	a.logDrops(j.sid, drops)
	return nil
}

// callEnd is what a call changed: moved says that distill_off moved, waits that
// the job is back in the queue. ev and fields are the line to log, if any.
type callEnd struct {
	moved, waits bool
	ev           string
	fields       map[string]any
	drops        []map[string]any
}

// finishCall counts a call in the row of j and, in the same fenced transaction,
// records its class. A job that went back to the queue gives errNoAnswer.
func (a *app) finishCall(db *sql.DB, j *job, project sql.NullInt64, c call) error {
	at := j.clock().UTC() // the end of the call
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE jobs SET calls = calls + 1, tokens_in = COALESCE(tokens_in, 0) + ?1,
		tokens_out = COALESCE(tokens_out, 0) + ?2, cost_usd = COALESCE(cost_usd, 0) + ?3 WHERE id = ?4`,
		c.env.tokensIn(), c.env.Usage.Out, c.env.TotalCost, j.id); err != nil {
		return err
	}
	var end callEnd
	switch c.class {
	case callOK:
		end.moved = true
		_, err = tx.Exec("UPDATE sessions SET distill_off = ?, distill_fails = 0 WHERE sid = ?", c.piece.end, j.sid)
	case badAnswer:
		end, err = failOrSkip(tx, j)
	case noAnswer:
		end, err = a.waitOrGiveUp(tx, j, project, c, at)
	}
	if err == nil && end.moved {
		err = clearNoAnswers(tx, j.sid)
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.logDrops(j.sid, end.drops)
	if end.ev != "" {
		a.logEvent(end.ev, end.fields)
	}
	if end.waits {
		return errNoAnswer
	}
	return nil
}

// failOrSkip counts a bad answer at this distill_off. The second one skips the
// whole window (R13).
func failOrSkip(tx *sql.Tx, j *job) (end callEnd, err error) {
	var off, fails int64
	var failOff sql.NullInt64
	if err := tx.QueryRow("SELECT distill_off, distill_fail_off, distill_fails FROM sessions WHERE sid = ?", j.sid).Scan(&off, &failOff, &fails); err != nil {
		return end, err
	}
	if !failOff.Valid || failOff.Int64 != off {
		fails = 0
	}
	if fails++; fails < 2 {
		_, err = tx.Exec("UPDATE sessions SET distill_fail_off = ?, distill_fails = ? WHERE sid = ?", off, fails, j.sid)
		return end, err
	}
	_, err = tx.Exec("UPDATE sessions SET distill_off = ?, distill_fail_off = ?, distill_fails = 0 WHERE sid = ?", j.windowTo, off, j.sid)
	return callEnd{moved: true, ev: "distill_skip", fields: map[string]any{"sid": j.sid,
		"window": fmt.Sprintf("%d-%d", j.windowFrom, j.windowTo), "why": "bad_answer"}}, err
}
