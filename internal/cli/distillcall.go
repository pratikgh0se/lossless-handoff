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

// callModel runs one call in a new empty folder under PA_HOME/tmp, removed after.
// It returns the envelope, zero when there is none; ok is false when the call
// failed (R13), and over is true when it wrote more than maxCallOut.
func (a *app) callModel(j *job, p piece) (env envelope, ok, over bool, err error) {
	dir := filepath.Join(a.home, "tmp", "distill-"+j.id)
	if err = os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return env, false, false, err
	}
	if err = os.RemoveAll(dir); err == nil {
		err = os.Mkdir(dir, 0o700)
	}
	if err != nil {
		return env, false, false, err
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
	cmd := exec.CommandContext(ctx, modelProgram(), modelArgs...)
	cmd.Dir, cmd.Stdin, cmd.Stdout = dir, strings.NewReader(in.String()), out
	cmd.Env = append(os.Environ(), "PA_DISTILLER=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) } // the whole group
	cmd.WaitDelay = time.Second
	runErr := cmd.Run() // exit not 0, timeout or no program
	if out.over {
		return env, false, true, nil
	}
	// The stdout decides the class, also after a failed end.
	body := bytes.TrimSpace(out.Bytes())
	if len(body) == 0 || body[0] != '{' || !json.Valid(body) {
		return env, false, false, nil
	}
	decodeErr := json.Unmarshal(body, &env)
	return env, runErr == nil && decodeErr == nil && !env.IsError, false, nil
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
		env, ok, over, err := a.callModel(j, p)
		if err != nil {
			return err
		}
		// The tokens are spent, also when the job has lost its row.
		if _, err := db.Exec("UPDATE cap_days SET tokens = tokens + ? + ? WHERE day = ?",
			env.tokensIn(), env.Usage.Out, day); err != nil {
			return err
		}
		var results []string
		if ok {
			results, ok = resultLines(env.Result) // a non-JSON result is a failed call
		}
		class := callOK
		if !ok {
			class = noAnswer
			if over || env.Usage.Out > 0 {
				class = badAnswer
			}
		}
		if ok {
			// Before distill_off moves: a job that stops here reads the piece again.
			if err := a.distillLines(db, j, p, results); err != nil {
				return err
			}
		}
		rest := j.more || i < len(j.pieces)-1
		if err := a.finishCall(db, j, project, p, env, class, rest); err != nil {
			return err
		}
		if class != callOK {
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

// finishCall counts a call in the row of j and, in the same fenced transaction,
// moves distill_off over a good call's piece, records a bad answer (R13), or for
// no answer puts the job back or gives the piece up. rest is true when the window
// has bytes after the piece. A job that went back gives errNoAnswer.
func (a *app) finishCall(db *sql.DB, j *job, project sql.NullInt64, p piece, env envelope, class callClass, rest bool) error {
	at := j.clock().UTC() // the end of the call
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return err
	}
	u := env.Usage
	if _, err := tx.Exec(`UPDATE jobs SET calls = calls + 1, tokens_in = COALESCE(tokens_in, 0) + ?1,
		tokens_out = COALESCE(tokens_out, 0) + ?2, cost_usd = COALESCE(cost_usd, 0) + ?3 WHERE id = ?4`,
		env.tokensIn(), u.Out, env.TotalCost, j.id); err != nil {
		return err
	}
	var off int64
	var failOff sql.NullInt64
	var fails int64
	if err := tx.QueryRow("SELECT distill_off, distill_fail_off, distill_fails FROM sessions WHERE sid = ?", j.sid).Scan(&off, &failOff, &fails); err != nil {
		return err
	}
	var skip, retry map[string]any // the lines to log after the commit
	var drops []map[string]any
	moved := false // distill_off moved: the count of no answers ends
	switch class {
	case callOK:
		moved = true
		_, err = tx.Exec("UPDATE sessions SET distill_off = ?, distill_fails = 0 WHERE sid = ?", p.end, j.sid)
	case badAnswer:
		if failOff.Valid && failOff.Int64 == off {
			fails++
		} else {
			fails = 1
		}
		if moved = fails >= 2; moved {
			skip = map[string]any{"sid": j.sid, "window": fmt.Sprintf("%d-%d", j.windowFrom, j.windowTo), "why": "bad_answer"}
			_, err = tx.Exec("UPDATE sessions SET distill_off = ?, distill_fail_off = ?, distill_fails = 0 WHERE sid = ?", j.windowTo, off, j.sid)
		} else {
			_, err = tx.Exec("UPDATE sessions SET distill_fail_off = ?, distill_fails = ? WHERE sid = ?", off, fails, j.sid)
		}
	case noAnswer:
		var result sql.NullString
		if err := tx.QueryRow("SELECT result FROM jobs WHERE id = ?", j.id).Scan(&result); err != nil {
			return err
		}
		n, first := noAnswers(result.String)
		if n == 0 {
			first = at
		}
		if moved = n+1 >= giveUpTries && at.Sub(first) >= giveUpAfter; !moved {
			var notBefore string
			notBefore, err = a.requeueNoAnswer(tx, j, n+1, first, at)
			retry = map[string]any{"job_id": j.id, "sid": j.sid, "n": n + 1, "not_before": notBefore}
			break
		}
		skip = map[string]any{"sid": j.sid, "window": fmt.Sprintf("%d-%d", off, p.end), "why": "no_answer"}
		_, err = tx.Exec("UPDATE sessions SET distill_off = ?, distill_fails = 0 WHERE sid = ?", p.end, j.sid)
		if err == nil && rest {
			_, drops, err = queueDistill(tx, project, j.sid, "continue", a.now)
		}
	}
	if err == nil && moved {
		_, err = tx.Exec("UPDATE jobs SET result = NULL WHERE id = ?", j.id)
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	j.noAnswer = class == noAnswer
	a.logDrops(j.sid, drops)
	if skip != nil {
		a.logEvent("distill_skip", skip)
	}
	if retry != nil {
		a.logEvent("distill_retry", retry)
		return errNoAnswer
	}
	return nil
}
