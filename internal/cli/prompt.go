package cli

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const (
	promptMax = 2000 // bytes of the whole per-message block (5.1)

	handoffReminder = "Owner asked for a handoff: run pa handoff write … now, then reply with the text that pa handoff prompt <id> prints."
)

// prompt prints what a recorded UserPromptSubmit event gets: the per-message
// block (5.4), the deferred start block (5.2) or nothing. result is what record
// made of the event.
func (a *app) prompt(in hookInput, result string) (string, error) {
	chain, interactive, _, _, err := a.session(in.SessionID, startWait)
	// interactive is 0 when it is NULL, also for a session with no row yet.
	if err != nil || interactive.Int64 != 1 {
		return result, err
	}
	if mode, err := config.Mode(a.home); err != nil || mode != "live" {
		return result, err
	}
	started, since, cycle, waiting, err := a.startReceipt(in.SessionID, chain)
	if err != nil {
		return "", err
	}
	if !started {
		in.Source = "deferred"
		return a.printStart("UserPromptSubmit", in, chain)
	}
	if since == "" {
		return result, nil // this cycle has no start block
	}
	a.readWait = hookWait
	block, err := a.promptBlock(in.Prompt, chain, since, cycle, waiting)
	if store.Busy(err) { // a read stays locked: print nothing, the next prompt delivers (F10-1)
		a.logEvent("prompt_skipped", map[string]any{"sid": in.SessionID, "chain": chain, "why": "read_busy",
			"cycle": cycle, "items": []string{}})
		return result, nil
	}
	if err != nil || len(block.sections) == 0 {
		return result, err
	}
	text, made, err := a.receipt(in, chain, "prompt", block)
	if err != nil || made == "deferred" {
		return made, err
	}
	if text == "" {
		return result, nil // lost the race: another hook delivered an item
	}
	return made, a.printBlock("UserPromptSubmit", text)
}

// startReceipt reports whether the session got a start block, and gives the
// current cycle of the chain with the time of its start block, "" with none.
// The spooled receipts of the chain count too; waiting is those receipts (I11).
func (a *app) startReceipt(sid, chain string) (started bool, since string, cycle int64, waiting []map[string]any, err error) {
	// The spool is read before the store: a replay in between shows in the store.
	waiting, err = store.SpooledReceipts(a.home, chain)
	if err != nil {
		return false, "", 0, nil, err
	}
	db, err := store.OpenReadWait(store.Path(a.home, "common"), startWait)
	if err != nil {
		return false, "", 0, nil, err
	}
	defer db.Close()
	err = db.QueryRow(`SELECT EXISTS (SELECT 1 FROM receipts WHERE hook = 'start' AND sid = ?1),
		COALESCE((SELECT ts FROM receipts WHERE hook = 'start' AND chain = c.chain AND cycle = c.cycle), ''), c.cycle
		FROM chains c WHERE c.chain = ?2`, sid, chain).Scan(&started, &since, &cycle)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	for _, r := range waiting {
		started = started || r["hook"] == "start" && r["sid"] == sid
	}
	cycle, since = lastStart(waiting, cycle, since)
	return started, since, cycle, waiting, err
}

// spooledDeliveries are the delivery rows of the spooled receipts.
func spooledDeliveries(waiting []map[string]any) (out []map[string]any) {
	for _, r := range waiting {
		rows, _ := r["deliveries"].([]any)
		for _, row := range rows {
			if d, ok := row.(map[string]any); ok {
				out = append(out, d)
			}
		}
	}
	return out
}

// delivered runs a query on the deliveries and gives the set of its values.
func (a *app) delivered(q string, args ...any) (map[string]bool, error) {
	db, err := store.OpenReadWait(store.Path(a.home, "common"), a.wait())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := store.Rows(db, q, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range rows {
		out[fmt.Sprint(r["v"])] = true
	}
	return out, nil
}

// promptBlock is the per-message block without its marker (5.4). It has no
// section when there is nothing to say.
func (a *app) promptBlock(prompt, chain, since string, cycle int64, waiting []map[string]any) (b startBlock, err error) {
	b = startBlock{title: "[Plot Armor] changes from other chats", md: []int64{}}
	projects, err := a.scopeOf(chain)
	if err != nil {
		return b, err
	}
	for _, p := range projects {
		b.scope = append(b.scope, p.id)
		if p.role == "primary" {
			b.primaryID = p.id
		}
	}
	slices.Sort(b.scope)
	shown, err := a.delivered("SELECT item || ' ' || content_hash AS v FROM deliveries WHERE chain = ? AND cycle = ?", chain, cycle)
	if err != nil {
		return b, err
	}
	for _, d := range spooledDeliveries(waiting) {
		if n, _ := d["cycle"].(float64); int64(n) == cycle {
			shown[fmt.Sprint(d["item"], " ", d["content_hash"])] = true
		}
	}

	var head []section
	if textrules.HasWord(prompt, "do handoff") || textrules.HasWord(prompt, "plot armor handoff") ||
		strings.HasPrefix(prompt, "/pa handoff") {
		head = append(head, section{text: handoffReminder})
	}
	question, asked, _, err := a.waiting(chain, projects)
	if err != nil {
		return b, err
	}
	if question != "" && !shown[asked.id+" "+asked.hash] {
		head = append(head, section{text: question})
		b.items = append(b.items, asked)
	}
	changes, err := a.changeLines(chain, since, projects, shown, waiting)
	if err != nil {
		return b, err
	}

	// Lines are cut from the end until the block fits; the count line is part
	// of what has to fit.
	for n := len(changes); ; n-- {
		var text []string
		for _, c := range changes[:n] {
			text = append(text, c.line)
		}
		if n < len(changes) {
			text = append(text, fmt.Sprintf("- %d more changes (pa changes)", len(changes)-n))
		}
		sections := slices.Clone(head)
		if len(text) > 0 {
			sections = append(sections, section{text: strings.Join(text, "\n")})
		}
		if n == 0 || b.size(sections) <= promptMax {
			for _, s := range sections {
				b.sections = append(b.sections, s.text)
			}
			for _, c := range changes[:n] {
				b.items = append(b.items, c.items...)
			}
			return b, nil
		}
		// The normal line is over the cap beside the lines before and the count line:
		// print its first m ids and leave the rest for the next prompts (F10-3).
		if last := changes[n-1]; len(last.ids) > 1 {
			for m := len(last.ids) - 1; m >= 1; m-- {
				var text []string
				for _, c := range changes[:n-1] {
					text = append(text, c.line)
				}
				text = append(text, normalLine(last.ids[:m]).line,
					fmt.Sprintf("- %d more changes (pa changes)", len(changes)-n+1))
				sections := append(slices.Clone(head), section{text: strings.Join(text, "\n")})
				if b.size(sections) <= promptMax {
					for _, s := range sections {
						b.sections = append(b.sections, s.text)
					}
					for _, c := range changes[:n-1] {
						b.items = append(b.items, c.items...)
					}
					b.items = append(b.items, last.items[:m]...)
					return b, nil
				}
			}
		}
	}
}

// changeLine is one line of the changes from other chats and what it shows.
type changeLine struct {
	at, id, line string
	items        []startEntry
	ids          []string // the ids of the normal line; empty for any other line
}

// normalLine is the one line of normal entries with these ids.
func normalLine(ids []string) changeLine {
	return changeLine{ids: ids, line: fmt.Sprintf("- %d normal entries added by other chats: %s (pa show <id>)",
		len(ids), strings.Join(ids, ", "))}
}

func oldestFirst(x, y changeLine) int {
	return cmp.Or(strings.Compare(x.at, y.at), strings.Compare(x.id, y.id))
}

// changeLines gives the lines of 5.4 item 3 for what other chats changed after
// since. An item in shown, keyed "id content_hash", is left out.
func (a *app) changeLines(chain, since string, projects []scoped, shown map[string]bool,
	waiting []map[string]any) ([]changeLine, error) {
	// An archived or rejected entry is news only to a chat that was shown it.
	known, err := a.delivered("SELECT item AS v FROM deliveries WHERE chain = ? AND form IN ('full', 'line')", chain)
	if err != nil {
		return nil, err
	}
	for _, d := range spooledDeliveries(waiting) {
		if d["form"] == "full" || d["form"] == "line" {
			known[fmt.Sprint(d["item"])] = true
		}
	}
	var critical, important, normal, notices, notes []changeLine
	for _, p := range projects {
		rows, err := a.fileRows(p, `SELECT id, kind, text, why, priority, status, trust, hold, content_hash, changed_at
			FROM entries WHERE changed_chain <> ? AND changed_at > ?`, chain, since)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			text := rowText(r)
			e := startEntry{id: text("id"), kind: text("kind"), text: text("text"), why: text("why"),
				priority: text("priority"), status: text("status"), trust: text("trust"),
				hash: text("content_hash"), form: "full", project: p.id}
			if shown[e.id+" "+e.hash] {
				continue
			}
			c := changeLine{at: text("changed_at"), id: e.id}
			switch {
			case e.status == "archived" || e.status == "rejected":
				if !known[e.id] {
					continue
				}
				c.line = fmt.Sprintf("- %s %s", e.id, e.status)
				successor, err := a.resolve(e.id)
				if err != nil {
					return nil, err
				}
				if successor != nil {
					c.line += fmt.Sprintf(" (replaced by %s)", successor)
				}
				e.form = "notice"
				c.items = []startEntry{e}
				notices = append(notices, c)
			case e.kind == "handoff" || e.status == "proposed" && r["hold"] != int64(0):
			case e.priority == "normal":
				e.form = "line"
				c.items = []startEntry{e}
				normal = append(normal, c)
			default:
				c.line = fmt.Sprintf("- %s [%s, %s] %s", e.id, e.kind, e.priority, owner.Deliver(e.text))
				if why := owner.Deliver(e.why); e.status != "proposed" && why != "" { // a proposed line has no why
					c.line += " | why: " + why
				}
				if e.status == "proposed" {
					c.line += " (proposed)"
				}
				c.line += trustMark(e.trust)
				c.items = []startEntry{e}
				if e.priority == "critical" {
					critical = append(critical, c)
				} else {
					important = append(important, c)
				}
			}
		}
		if p.role != "primary" {
			continue
		}
		rows, err = a.fileRows(p, `SELECT e.id, e.priority, e.status, e.content_hash, e.changed_at,
				h.title, h.next_step, h.verify, h.refs, h.author_chain
			FROM handoff_notes h JOIN entries e ON e.id = h.entry_id
			WHERE h.state = 'open' AND h.author_chain <> ? AND e.status = 'active' AND e.changed_at > ?`, chain, since)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			item := noteItem(r, p.id)
			if shown[item.id+" "+item.hash] {
				continue
			}
			line, _ := a.noteLine(r)
			notes = append(notes, changeLine{at: fmt.Sprint(r["changed_at"]), id: item.id, line: line, items: []startEntry{item}})
		}
	}
	for _, group := range [][]changeLine{critical, important, normal, notices, notes} {
		slices.SortFunc(group, oldestFirst)
	}
	out := append(critical, important...)
	if len(normal) > 0 {
		var ids []string
		var items []startEntry
		for _, c := range normal {
			ids = append(ids, c.id)
			items = append(items, c.items...)
		}
		one := normalLine(ids)
		one.items = items
		out = append(out, one)
	}
	return append(append(out, notices...), notes...), nil
}

// changes prints the changes from other chats of this cycle, with no cap and no
// delivery row (G.1).
func (a *app) changes(args []string) error {
	if len(args) != 0 {
		return usageError("usage: pa changes")
	}
	sid := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if sid == "" {
		return usageError("no_session: CLAUDE_CODE_SESSION_ID is not set")
	}
	chain, lastHook, err := a.liveSession(sid)
	if err != nil {
		return err
	}
	if t, err := time.Parse(time.RFC3339Nano, lastHook); err != nil || a.now.Sub(t) > liveFor {
		if err := a.printJSON(map[string]string{"status": "refused", "reason": "session_not_live"}); err != nil {
			return err
		}
		return errRefused
	}
	_, since, _, waiting, err := a.startReceipt(sid, chain)
	if err != nil || since == "" {
		return err
	}
	projects, err := a.scopeOf(chain)
	if err != nil {
		return err
	}
	lines, err := a.changeLines(chain, since, projects, nil, waiting)
	if err != nil {
		return err
	}
	for _, c := range lines {
		fmt.Fprintln(a.stdout, c.line)
	}
	return nil
}
