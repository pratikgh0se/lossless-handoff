package cli

// The rest of a project: `pa migrate review --rest`, its answer, and what
// `pa migrate status` and the switch read of the reviews (12.4).

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const (
	restReason = "review_rest"
	restHead   = "Keep the other "
	keepThem   = "Keep them"
)

func init() {
	plainAnswers[restReason] = plainAnswer{apply: (*app).answerRest}
}

// hardWords refuses to keep the rest of an active project: it is the number of
// rules with a hard word that the owner must read first.
type hardWords int

func (hardWords) Error() string { return "hard_words_first" }

// restEntry is an imported rule or decision that Keep them would activate.
type restEntry struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	Why  string `json:"why"`
	rev  int64
}

// restSet is the imported rules and decisions of a file that are still proposed
// and have no review answer, by id. A changed line that waits for its own answer
// is not in set. hard counts the rules with a hard word, also such a line.
// Decisions never block.
func (a *app) restSet(db store.Querier) (set []restEntry, hard int, err error) {
	rows, err := store.Rows(db, `SELECT id, kind, text, why, rev, EXISTS (SELECT 1 FROM questions q
		WHERE q.entry_id = e.id AND q.status = 'pending' AND q.reasons = '["review"]') AS asking
		FROM (SELECT *, `+unreviewedCol+` FROM entries
		WHERE origin = 'migration' AND kind IN ('rule', 'decision') AND status = 'proposed') e
		WHERE unreviewed ORDER BY id`)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range rows {
		e := restEntry{ID: fmt.Sprint(r["id"]), Kind: fmt.Sprint(r["kind"]), Text: fmt.Sprint(r["text"]),
			Why: fmt.Sprint(r["why"]), rev: r["rev"].(int64)}
		if e.Kind == "rule" && (textrules.Hard(e.Text) || textrules.Hard(e.Why)) {
			hard++
		}
		own := false
		if r["asking"] == int64(1) {
			if own, err = a.replacesLive(db, e.ID); err != nil {
				return nil, 0, err
			}
		}
		if !own {
			set = append(set, e)
		}
	}
	return set, hard, nil
}

// replacesLive reports a new entry of a changed line that waits to replace an
// entry that is still active or proposed.
func (a *app) replacesLive(db store.Querier, id string) (bool, error) {
	ids, err := replacedBy(db, id)
	if err != nil {
		return false, err
	}
	for _, old := range ids {
		e, err := a.mappedOf(store.Project{}, old) // it can have moved since
		if err != nil || e.status == "active" || e.status == "proposed" {
			return err == nil, err
		}
	}
	return false, nil
}

func (a *app) readRestSet(path string) ([]restEntry, int, error) {
	db, err := store.OpenRead(path)
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()
	return a.restSet(db)
}

// restHash is the SHA-256 of the sorted ids and revisions of a set.
func restHash(set []restEntry) string {
	var b strings.Builder
	for _, e := range set {
		fmt.Fprintf(&b, "%s %d\n", e.ID, e.rev)
	}
	return sha256Hex([]byte(b.String()))
}

// hardFirst gives hardWords when p is active and n rules with a hard word wait.
func (a *app) hardFirst(p scoped, n int) error {
	active, err := a.reviewScope(p.prefix)
	if err != nil || len(active) == 0 {
		return err
	}
	if n > 0 {
		return hardWords(n)
	}
	return nil
}

// restProject is the project whose file is at path.
func (a *app) restProject(path string) (p scoped, err error) {
	rows, err := query(store.Path(a.home, "common"), "SELECT id, prefix, project_key FROM projects")
	if err != nil {
		return p, err
	}
	for _, r := range rows {
		if key := fmt.Sprint(r["project_key"]); store.Path(a.home, key) == path {
			return scoped{id: r["id"].(int64), prefix: fmt.Sprint(r["prefix"]), key: key}, nil
		}
	}
	return p, fmt.Errorf("review_rest: no project has the file %s", path)
}

// restQuestion is the review_rest question of a set, with no id and tag yet.
func (a *app) restQuestion(p scoped, set []restEntry, chain any) (question, error) {
	info, err := a.projectInfo(p.id)
	if err != nil {
		return question{}, err
	}
	// Cleaned here, so that the pop-up shows the stored text (a strict answer).
	body := fmt.Sprintf("%s%d imported rules and decisions of %s as important, without a review of each one?",
		restHead, len(set), cut(owner.Deliver(info.name), nameCut))
	return question{Text: body, Options: []string{keepThem, "Show me the list", "Not now"},
		Reasons: []string{restReason, restHash(set)}, Strict: true, chain: chain}, nil
}

// reviewRest is `pa migrate review --rest`.
func (a *app) reviewRest(flagged string) error {
	prefix, key, err := a.context(flagged)
	if err != nil {
		return err
	}
	path := store.Path(a.home, key)
	p, err := a.restProject(path)
	if err != nil {
		return err
	}
	var set []restEntry
	n := 0
	if slices.Contains(a.files, path) {
		if set, n, err = a.readRestSet(path); err != nil {
			return err
		}
	}
	if len(set) == 0 {
		return a.printJSON(map[string]any{"count": 0, "ask": nil})
	}
	var hard hardWords
	if err := a.hardFirst(p, n); errors.As(err, &hard) {
		return a.refuse(hard.Error(), map[string]any{"count": int(hard)})
	} else if err != nil {
		return err
	}
	by, err := a.reviewCaller()
	if err != nil {
		return err
	}
	want, err := a.restQuestion(p, set, by.chain)
	if err != nil {
		return err
	}
	q, made, err := a.ensurePlain(path, restHead, want)
	if err != nil {
		return err
	}
	if made {
		line := map[string]any{"chain": "", "project": prefix, "question_id": q.ID, "entry_id": "", "reasons": q.Reasons}
		if by.chain != nil {
			line["chain"] = by.chain
		}
		a.logEvent("question", line)
	}
	q.Text, q.Options = forPopup(q.Text, q.Options)
	return a.printJSON(map[string]any{"count": len(set), "ask": q})
}

// answerRest is the effect of an answer to a review_rest question (4.12).
func (a *app) answerRest(q *asked, option string) (effect, error) {
	if option == "Not now" {
		return effect{}, nil
	}
	set, n, err := a.readRestSet(q.path)
	if err != nil {
		return effect{}, err
	}
	if option != keepThem {
		for i := range set {
			set[i].Text, set[i].Why = owner.Deliver(set[i].Text), owner.Deliver(set[i].Why)
		}
		return effect{out: map[string]any{"entries": set}}, nil
	}
	p, err := a.restProject(q.path)
	if err != nil {
		return effect{}, err
	}
	if len(q.reasons) != 2 || restHash(set) != q.reasons[1] {
		return a.restChanged(q, p, set, n)
	}
	if err := a.hardFirst(p, n); err != nil { // p can be active only now
		return effect{}, err
	}
	return effect{write: a.keepRest(q.reasons[1])}, nil
}

// restChanged applies nothing: the question becomes moot, and a new one asks
// about the set of now, if it may be asked.
func (a *app) restChanged(q *asked, p scoped, set []restEntry, n int) (effect, error) {
	eff := effect{out: map[string]any{"status": "asked"}}
	var hard hardWords
	blocked := a.hardFirst(p, n)
	switch {
	case errors.As(blocked, &hard):
		eff.out["reason"], eff.out["count"] = hard.Error(), int(hard)
	case blocked != nil:
		return eff, blocked
	case len(set) > 0:
		want, err := a.restQuestion(p, set, q.chain)
		if err != nil {
			return eff, err
		}
		taken, err := a.askedBefore("")
		if err != nil {
			return eff, err
		}
		next := a.numbered(want, taken)
		eff.next = &next
	}
	eff.write = func(tx *sql.Tx, w write) error {
		if _, err := tx.Exec("UPDATE questions SET status = 'moot', answer = NULL WHERE id = ?", q.id); err != nil {
			return err
		}
		if eff.next == nil {
			return nil
		}
		return insertPlain(tx, *eff.next, w.now)
	}
	return eff, nil
}

// keepRest makes each entry of the set active and important. It reads the set
// again in the transaction: a set with another hash changes nothing.
func (a *app) keepRest(hash string) editFunc {
	return func(tx *sql.Tx, w write) error {
		set, _, err := a.restSet(tx)
		if err != nil {
			return err
		}
		if restHash(set) != hash {
			return refusal("set_changed")
		}
		for _, e := range set {
			lines, err := writeEdge(tx, ownerEdge{id: e.ID, status: "active", priority: "important",
				chain: w.chain, source: "rest:" + w.in.SourceID, at: w.at})
			if err != nil {
				return err
			}
			*w.lines = append(*w.lines, lines...)
			if err := mootAbout(tx, e.ID, w.in.SourceID, w.now); err != nil {
				return err
			}
		}
		return nil
	}
}

// reviewCounts is the imported rules that did not end, those that are reviewed, and
// the active projects that still have a rule or a review question to answer.
func (a *app) reviewCounts() (total, reviewed int64, unreviewed []string, err error) {
	active, err := a.activeRoots(nil)
	if err != nil {
		return 0, 0, nil, err
	}
	projects, err := query(store.Path(a.home, "common"), "SELECT id, prefix, project_key, root FROM projects")
	if err != nil {
		return 0, 0, nil, err
	}
	unreviewed = []string{}
	for _, p := range projects {
		path := store.Path(a.home, fmt.Sprint(p["project_key"]))
		if !slices.Contains(a.files, path) {
			continue
		}
		rows, err := query(path, `SELECT coalesce(sum(status IN ('active', 'proposed')), 0) AS n,
			coalesce(sum(status IN ('active', 'proposed') AND NOT unreviewed), 0) AS done,
			coalesce(sum(EXISTS (SELECT 1 FROM questions q WHERE q.entry_id = e.id AND q.status = 'pending'
				AND q.reasons IN ('["review"]', '["review_level"]'))), 0) AS open
			FROM (SELECT id, status, `+unreviewedCol+` FROM entries WHERE origin = 'migration' AND kind = 'rule') e`)
		if err != nil {
			return 0, 0, nil, err
		}
		n, done := rows[0]["n"].(int64), rows[0]["done"].(int64)
		total, reviewed = total+n, reviewed+done
		isActive := p["id"] != int64(1) && slices.ContainsFunc(active, func(r activeRoot) bool { return r.root == p["root"] })
		if isActive && (n > done || rows[0]["open"].(int64) > 0) {
			unreviewed = append(unreviewed, fmt.Sprint(p["prefix"]))
		}
	}
	slices.Sort(unreviewed)
	return total, reviewed, unreviewed, nil
}

// switchReady is the whole 12.4 switch condition: no new ledger, the capture
// install, one finished import and no active project with a review to do.
func (a *app) switchReady(unreviewed []string) (bool, error) {
	reason, _, err := a.switchCondition() // gives new_ledger
	if err != nil || reason != "" || len(unreviewed) > 0 {
		return false, err
	}
	if _, err := os.Stat(filepath.Join(a.home, "install.json")); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return a.finishedRun()
}
