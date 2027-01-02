package cli

// `pa migrate review`: one batch of review questions of one project (12.4).
// Its --rest form is in reviewrest.go.

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const batchMax = 10

type reviewItem struct {
	QID      string   `json:"qid"`
	Tag      string   `json:"tag"`
	Entry    string   `json:"entry"`
	Kind     string   `json:"kind"`
	Text     string   `json:"text"`
	Why      string   `json:"why"`
	Proposed *string  `json:"proposed"`
	Options  []string `json:"options"`
}

type reviewBatch struct {
	Batch     int          `json:"batch"`
	Total     int          `json:"total"`
	Meter     string       `json:"meter"`
	Questions []reviewItem `json:"questions"`
}

// reviewer is the caller of a review: its chain, or nil, and what it can see.
type reviewer struct {
	chain any
	chat  bool
}

// migrateReview is `pa migrate review [--project P]`. A batch holds one project,
// the first in the 12.4 order that has a question to show, so the meter is true.
func (a *app) migrateReview(args []string) error {
	flags := flag.NewFlagSet("migrate review", flag.ContinueOnError)
	flagged := flags.String("project", "", "")
	others := flags.Bool("rest", false, "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if len(rest) != 0 {
		return usageError("usage: pa migrate review [--rest] [--project P]")
	}
	if *others {
		return a.reviewRest(*flagged)
	}
	projects, err := a.reviewScope(*flagged)
	if err != nil {
		return err
	}
	by, err := a.reviewCaller()
	if err != nil {
		return err
	}
	waiting := make([][]string, len(projects))
	out := reviewBatch{Questions: []reviewItem{}}
	for i, p := range projects {
		if waiting[i], err = a.waitingRules(p); err != nil {
			return err
		}
		out.Total += len(waiting[i])
	}
	if out.Batch, err = a.batchNumber(by.chain); err != nil {
		return err
	}
	for i, p := range projects {
		if out.Questions, err = a.reviewQuestions(p, waiting[i], by); err != nil {
			return err
		}
		if len(out.Questions) > 0 || *flagged != "" {
			if out.Meter, err = a.meter(p); err != nil {
				return err
			}
			break
		}
	}
	return a.printJSON(out)
}

// reviewScope is the active projects, by their number of chats, most first.
// flagged narrows it to one project; a project that is not active gives none.
func (a *app) reviewScope(flagged string) ([]scoped, error) {
	if flagged != "" {
		if _, _, err := a.context(flagged); err != nil {
			return nil, err
		}
	}
	active, err := a.activeRoots(nil)
	if err != nil {
		return nil, err
	}
	chats := map[string]int{}
	for _, r := range active {
		chats[r.root] = r.chats
	}
	rows, err := query(store.Path(a.home, "common"), "SELECT prefix, project_key, root FROM projects WHERE id <> 1 ORDER BY prefix")
	if err != nil {
		return nil, err
	}
	var out []scoped
	for _, r := range rows {
		p := scoped{prefix: fmt.Sprint(r["prefix"]), key: fmt.Sprint(r["project_key"]), root: fmt.Sprint(r["root"])}
		if chats[p.root] > 0 && (flagged == "" || flagged == p.prefix) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(x, y scoped) int { return cmp.Compare(chats[y.root], chats[x.root]) })
	return out, nil
}

// reviewCaller is the chain of this chat. A terminal has none: it sees the
// questions of every chain, as `pa ask` does.
func (a *app) reviewCaller() (by reviewer, err error) {
	sid := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if sid == "" {
		return by, nil
	}
	by.chat = true
	rows, err := a.readQuery(store.Path(a.home, "common"), "SELECT chain FROM sessions WHERE sid = ?", sid)
	if err == nil && len(rows) > 0 {
		by.chain = fmt.Sprint(rows[0]["chain"])
	}
	return by, err
}

// waitingRules is the ids of the imported rules of p that wait for a review:
// those with a hard word first, then newest first. An answer of a review or a
// review_rest ends the import mark, or the entry.
func (a *app) waitingRules(p scoped) ([]string, error) {
	rows, err := a.fileRows(p, `SELECT id, text, why FROM (SELECT id, text, why, created_at, num, `+unreviewedCol+`
		FROM entries WHERE origin = 'migration' AND kind = 'rule' AND status IN ('active', 'proposed'))
		WHERE unreviewed ORDER BY created_at DESC, num DESC`)
	if err != nil {
		return nil, err
	}
	hard := func(r map[string]any) int {
		if textrules.Hard(fmt.Sprint(r["text"])) || textrules.Hard(fmt.Sprint(r["why"])) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(rows, func(x, y map[string]any) int { return cmp.Compare(hard(x), hard(y)) })
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = fmt.Sprint(r["id"])
	}
	return ids, nil
}

// batchNumber is one more than the batches that the review answers of this
// chain (or of no chain) fill. No batch is stored.
func (a *app) batchNumber(chain any) (int, error) {
	rows, err := a.queryAll(`SELECT count(*) AS n FROM questions
		WHERE status = 'answered' AND reasons = '["review"]' AND chain IS ?`, chain)
	if err != nil {
		return 0, err
	}
	answered := 0
	for _, r := range rows {
		answered += int(r["n"].(int64))
	}
	return (answered+batchMax-1)/batchMax + 1, nil
}

// reviewQuestions is the pending review questions of p that the caller sees,
// then new ones for the waiting rules, up to batchMax in all.
func (a *app) reviewQuestions(p scoped, waiting []string, by reviewer) ([]reviewItem, error) {
	out, err := a.pendingReviews(p, by)
	if err != nil {
		return nil, err
	}
	for _, id := range waiting {
		if len(out) >= batchMax {
			break
		}
		// made is false for an entry with a pending question: a review one that
		// the caller sees is in out, and no other one is shown.
		q, made, err := a.reviewIn(store.Path(a.home, p.key), id, by.chain, false)
		if err != nil {
			return nil, err
		}
		if !made {
			continue
		}
		item, err := a.reviewItem(p, q, id)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out[:min(len(out), batchMax)], nil
}

// pendingReviews is the pending review and review_level questions of p that the
// caller sees (4.10), oldest first.
func (a *app) pendingReviews(p scoped, by reviewer) ([]reviewItem, error) {
	chain, _ := by.chain.(string)
	visible, err := a.visibleQuestions(chain, by.chat, []scoped{p})
	if err != nil {
		return nil, err
	}
	rows, err := a.fileRows(p, `SELECT id, entry_id, reasons FROM questions
		WHERE status = 'pending' AND reasons IN ('["review"]', '["review_level"]')`)
	if err != nil {
		return nil, err
	}
	reviews := map[any]map[string]any{}
	for _, r := range rows {
		reviews[r["id"]] = r
	}
	out := []reviewItem{}
	for _, v := range visible {
		r := reviews[v["id"]]
		if r == nil {
			continue
		}
		q := &question{ID: fmt.Sprint(v["id"]), Tag: fmt.Sprint(v["tag"]), Reasons: []string{"review"}}
		if r["reasons"] == `["review_level"]` {
			q.Reasons = []string{"review_level"}
		}
		if err := json.Unmarshal([]byte(fmt.Sprint(v["options"])), &q.Options); err != nil {
			return nil, err
		}
		item, err := a.reviewItem(p, q, fmt.Sprint(r["entry_id"]))
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// reviewItem is one question of the batch, with its entry, cleaned for print.
// A review_level question asks no priority, so it proposes none.
func (a *app) reviewItem(p scoped, q *question, id string) (item reviewItem, err error) {
	rows, err := a.fileRows(p, `SELECT kind, text, why, COALESCE((SELECT quote FROM sources WHERE entry_id = e.id
		ORDER BY verified DESC, id DESC LIMIT 1), '') AS quote FROM entries e WHERE id = ?`, id)
	if err != nil || len(rows) != 1 {
		return item, cmp.Or(err, fmt.Errorf("review: no entry %s", id))
	}
	text := func(c string) string { return fmt.Sprint(rows[0][c]) }
	_, options := forPopup("", q.Options)
	item = reviewItem{QID: q.ID, Tag: q.Tag, Entry: id, Kind: text("kind"),
		Text: owner.Deliver(text("text")), Why: owner.Deliver(text("why")), Options: options}
	if slices.Equal(q.Reasons, []string{"review"}) {
		proposed := defaultPriority(item.Kind, text("quote"))
		if proposed == "critical" && !mdSafe(text("text"), text("why")) {
			proposed = "important"
		}
		item.Proposed = &proposed
	}
	return item, nil
}

// defaultPriority is the 4.9 default of an entry with this quote.
func defaultPriority(kind, quote string) string {
	switch {
	case kind == "rule" && textrules.Hard(quote):
		return "critical"
	case kind == "rule" || kind == "decision":
		return "important"
	}
	return "normal"
}

// meter is the size of the md section of p against its cap (3.3).
func (a *app) meter(p scoped) (string, error) {
	size := 0
	db, err := a.openFile(p)
	if err != nil {
		return "", err
	}
	if db != nil {
		defer db.Close()
		if _, size, err = members(db, levelsOf(false)[0]); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("project md: %s of %s bytes", thousands(size), thousands(projectMDMax)), nil
}

// thousands writes n, at least 0, with a comma before each group of 3 digits.
func thousands(n int) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}
