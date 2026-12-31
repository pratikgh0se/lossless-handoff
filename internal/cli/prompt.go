package cli

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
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
	if !started || a.startLost(in.SessionID) {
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
	waiting, err = store.SpooledReceipts(a.home, chain, startWait)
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
	shown, err := a.shownItems(chain, cycle, waiting)
	if err != nil {
		return b, err
	}
	head, err := a.promptHead(&b, prompt, chain, projects, shown)
	if err != nil {
		return b, err
	}
	changes, err := a.changeLines(chain, since, projects, shown, waiting)
	if err != nil {
		return b, err
	}
	b.fitLines(head, changes)
	return b, nil
}

// shownItems is the set of "item content_hash" the chain got in this cycle,
// from the store and from the spooled receipts.
func (a *app) shownItems(chain string, cycle int64, waiting []map[string]any) (map[string]bool, error) {
	shown, err := a.delivered("SELECT item || ' ' || content_hash AS v FROM deliveries WHERE chain = ? AND cycle = ?", chain, cycle)
	if err != nil {
		return nil, err
	}
	for _, d := range spooledDeliveries(waiting) {
		if n, _ := d["cycle"].(float64); int64(n) == cycle {
			shown[fmt.Sprint(d["item"], " ", d["content_hash"])] = true
		}
	}
	return shown, nil
}

// promptHead gives the sections before the change lines: the handoff reminder
// and the open question. A question that is shown joins b.items.
func (a *app) promptHead(b *startBlock, prompt, chain string, projects []scoped, shown map[string]bool) ([]section, error) {
	var head []section
	asks := textrules.HasWord(prompt, "do handoff") || textrules.HasWord(prompt, "plot armor handoff") ||
		strings.HasPrefix(prompt, "/pa handoff")
	if asks && !owner.HoldsHandoffLine(prompt) { // a pasted handoff prompt asks for nothing
		head = append(head, section{text: handoffReminder})
	}
	question, asked, _, err := a.waiting(chain, projects)
	if err != nil {
		return nil, err
	}
	if question != "" && !shown[asked.id+" "+asked.hash] {
		head = append(head, section{text: question})
		b.items = append(b.items, asked)
	}
	return head, nil
}

// fitLines puts head and the change lines in b. Lines are cut from the end until
// the block fits; the count line is part of what has to fit.
func (b *startBlock) fitLines(head []section, changes []changeLine) {
	for n := len(changes); ; n-- {
		text := changeTexts(changes[:n])
		if n < len(changes) {
			text = append(text, moreLine(len(changes)-n))
		}
		sections := slices.Clone(head)
		if len(text) > 0 {
			sections = append(sections, section{text: strings.Join(text, "\n")})
		}
		if n == 0 || b.size(sections) <= promptMax {
			b.take(sections, changes[:n], nil)
			return
		}
		if len(changes[n-1].ids) > 1 && b.fitShort(head, changes, n) {
			return
		}
	}
}

// fitShort is for a normal line that is over the cap beside the lines before
// and the count line: it prints the first m ids of changes[n-1] and leaves the
// rest for the next prompts (F10-3). It reports whether one m fits. The size
// grows with m, so a binary search finds the largest m that fits.
func (b *startBlock) fitShort(head []section, changes []changeLine, n int) bool {
	last := changes[n-1]
	build := func(m int) []section {
		text := append(changeTexts(changes[:n-1]), normalLine(last.ids[:m]).line, moreLine(len(changes)-n+1))
		return append(slices.Clone(head), section{text: strings.Join(text, "\n")})
	}
	// The largest m in [1, len-1] with a size within the cap; 0 if none fits.
	m := sort.Search(len(last.ids)-1, func(i int) bool { return b.size(build(i+1)) > promptMax })
	if m == 0 {
		return false
	}
	b.take(build(m), changes[:n-1], last.items[:m])
	return true
}

// take adds the sections, the items of the kept lines and then the extra items.
func (b *startBlock) take(sections []section, kept []changeLine, extra []startEntry) {
	for _, s := range sections {
		b.sections = append(b.sections, s.text)
	}
	for _, c := range kept {
		b.items = append(b.items, c.items...)
	}
	b.items = append(b.items, extra...)
}

func changeTexts(lines []changeLine) (text []string) {
	for _, c := range lines {
		text = append(text, c.line)
	}
	return text
}

func moreLine(n int) string { return fmt.Sprintf("- %d more changes (pa changes)", n) }

// changeLine is one line of the changes from other chats and what it shows.
type changeLine struct {
	at, id, line string
	items        []startEntry
	ids          []string // the ids of the normal line; empty for any other line
}

// normalLine is the one line of normal entries with these ids.
func normalLine(ids []string) changeLine {
	shown := make([]string, len(ids))
	for i, id := range ids {
		shown[i] = owner.Deliver(id)
	}
	return changeLine{ids: ids, line: fmt.Sprintf("- %d normal entries added by other chats: %s (pa show <id>)",
		len(ids), strings.Join(shown, ", "))}
}

func oldestFirst(x, y changeLine) int {
	return cmp.Or(strings.Compare(x.at, y.at), strings.Compare(x.id, y.id))
}

// changeGroups are the change lines by kind, in the order they print.
type changeGroups struct {
	critical, important, normal, notices, notes []changeLine
	shown, known                                map[string]bool // what the chain was shown; what it knows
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
	// A save that began just before the start block read the file can commit after
	// it, so the compare starts 1 s before the start receipt (F10-4).
	if t, err := time.Parse(logx.TimeFormat, since); err == nil {
		since = t.Add(-time.Second).Format(logx.TimeFormat)
	}
	g := changeGroups{shown: shown, known: known}
	for _, p := range projects {
		if err := a.entryChanges(&g, p, chain, since); err != nil {
			return nil, err
		}
		if p.role == "primary" {
			if err := a.noteChanges(&g, p, chain, since); err != nil {
				return nil, err
			}
		}
	}
	return g.lines(), nil
}

// lines sorts each group, oldest first, and joins them. The normal entries
// are one line.
func (g *changeGroups) lines() []changeLine {
	for _, group := range [][]changeLine{g.critical, g.important, g.normal, g.notices, g.notes} {
		slices.SortFunc(group, oldestFirst)
	}
	out := append(g.critical, g.important...)
	if len(g.normal) > 0 {
		var ids []string
		var items []startEntry
		for _, c := range g.normal {
			ids = append(ids, c.id)
			items = append(items, c.items...)
		}
		one := normalLine(ids)
		one.items = items
		out = append(out, one)
	}
	return append(append(out, g.notices...), g.notes...)
}

// entryChanges adds the lines of the entries of p that other chats changed.
func (a *app) entryChanges(g *changeGroups, p scoped, chain, since string) error {
	rows, err := a.fileRows(p, `SELECT id, kind, text, why, priority, status, trust, hold, content_hash, changed_at, `+unreviewedCol+", "+keptCol+`
		FROM entries WHERE changed_chain <> ? AND changed_at > ?`, chain, since)
	if err != nil {
		return err
	}
	for _, r := range rows {
		text := rowText(r)
		e := startEntry{id: text("id"), kind: text("kind"), text: text("text"), why: text("why"),
			priority: text("priority"), status: text("status"), trust: text("trust"),
			hash: text("content_hash"), form: "full", project: p.id, unreviewed: r["unreviewed"] == int64(1),
			kept: r["kept"] == int64(1)}
		if g.shown[e.id+" "+e.hash] {
			continue
		}
		c := changeLine{at: text("changed_at"), id: e.id}
		switch {
		case e.status == "archived" || e.status == "rejected":
			if !g.known[e.id] {
				continue
			}
			if c.line, err = a.noticeLine(e); err != nil {
				return err
			}
			e.form = "notice"
			c.items = []startEntry{e}
			g.notices = append(g.notices, c)
		case e.kind == "handoff" || e.status == "proposed" && r["hold"] != int64(0):
		case e.priority == "normal":
			e.form = "line"
			c.items = []startEntry{e}
			g.normal = append(g.normal, c)
		default:
			c.line = fullLine(e)
			c.items = []startEntry{e}
			if e.priority == "critical" {
				g.critical = append(g.critical, c)
			} else {
				g.important = append(g.important, c)
			}
		}
	}
	return nil
}

// noticeLine is the line of an archived or rejected entry.
func (a *app) noticeLine(e startEntry) (string, error) {
	line := fmt.Sprintf("- %s %s", owner.Deliver(e.id), e.status)
	successor, err := a.resolve(e.id)
	if err != nil {
		return "", err
	}
	if successor != nil {
		line += fmt.Sprintf(" (replaced by %s)", owner.Deliver(fmt.Sprint(successor)))
	}
	return line, nil
}

// fullLine is the line of a critical or important entry.
func fullLine(e startEntry) string {
	line := fmt.Sprintf("- %s [%s, %s] %s", owner.Deliver(e.id), e.kind, e.priority, owner.Deliver(e.text))
	if why := owner.Deliver(e.why); e.status != "proposed" && why != "" { // a proposed line has no why
		line += " | why: " + why
	}
	if e.status == "proposed" {
		line += " (proposed)"
	}
	return line + marks(e)
}

// noteChanges adds the lines of the open handoff notes of p from other chats.
func (a *app) noteChanges(g *changeGroups, p scoped, chain, since string) error {
	rows, err := a.fileRows(p, `SELECT e.id, e.priority, e.status, e.content_hash, e.changed_at,
			h.title, h.next_step, h.verify, h.refs, h.author_chain
		FROM handoff_notes h JOIN entries e ON e.id = h.entry_id
		WHERE h.state = 'open' AND h.author_chain <> ? AND e.status = 'active' AND e.changed_at > ?`, chain, since)
	if err != nil {
		return err
	}
	for _, r := range rows {
		item := noteItem(r, p.id)
		if g.shown[item.id+" "+item.hash] {
			continue
		}
		line, age := a.noteLine(r)
		if age > noteFresh { // 6.4: an older note is not shown in full
			continue
		}
		g.notes = append(g.notes, changeLine{at: fmt.Sprint(r["changed_at"]), id: item.id, line: line, items: []startEntry{item}})
	}
	return nil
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
