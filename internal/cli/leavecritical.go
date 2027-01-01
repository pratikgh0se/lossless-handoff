package cli

// The `leave_critical` question (3.2, 4.10 to 4.12): an active critical entry is
// demoted, ended or moved out of the common file only by a pop-up answer.

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// The reasons of the question are leaveReason and the change that the order
// asked: "important", "normal", leaveEnd, or moveTo and the prefix of the target.
const (
	leaveReason = "leave_critical"
	leaveEnd    = "end"
	moveTo      = "move:"
	changeIt    = "Yes, change it"
)

func init() { levelEffects[changeIt] = (*app).leaveCritical }

// activeCritical reports an entry that only a pop-up answer takes out of its
// level (3.2).
func (q *asked) activeCritical() bool { return q.state == "active" && q.priority == "critical" }

// askLeaveMove asks before an active critical entry of the common file moves
// into a project (10.3). It makes no store file: nothing changes before the answer.
func (a *app) askLeaveMove(o ownerOrder, e *asked, field, to string) (*question, error) {
	if err := noPendingConflict(e); err != nil {
		return nil, err
	}
	from, arg := moveFrom(o, field, to)
	rows, err := query(store.Path(a.home, "common"), "SELECT p.prefix FROM "+from, arg)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, refusal("no_project")
	}
	return a.askStrict(e, []string{leaveReason, moveTo + rowText(rows[0])("prefix")}, o.chain)
}

// prefixInfo is projectInfo of the project with prefix.
func (a *app) prefixInfo(prefix string) (projectInfo, error) {
	rows, err := query(store.Path(a.home, "common"), "SELECT id FROM projects WHERE prefix = ?", prefix)
	if err != nil || len(rows) == 0 {
		return projectInfo{}, fmt.Errorf("project %s: not found: %v", prefix, err)
	}
	id, _ := rows[0]["id"].(int64)
	return a.projectInfo(id)
}

// leaveQuestion builds the strict question of 4.10 for the entry e. It is never
// cut; only a long one gets shorter project names.
func (a *app) leaveQuestion(e *asked, reasons []string) (*question, error) {
	name, md := "all your projects", "~/.claude/CLAUDE.md"
	if e.path != store.Path(a.home, "common") {
		info, err := a.projectInfo(e.projectID)
		if err != nil {
			return nil, err
		}
		name, md = info.name, info.mdName()
	}
	var target projectInfo
	prefix, moves := strings.CutPrefix(reasons[1], moveTo)
	if moves {
		var err error
		if target, err = a.prefixInfo(prefix); err != nil {
			return nil, err
		}
	}
	taken, err := a.askedBefore("")
	if err != nil {
		return nil, err
	}
	q := &question{ID: store.ULIDAfter(a.now, taken.newest), Tag: newTag(taken.tags), Reasons: reasons,
		Options: []string{changeIt, "Keep as it is"}, Strict: true}
	render := func() string {
		change, into := reasons[1], ""
		switch {
		case moves:
			change, into = "only for "+target.name, " and goes into the one of "+target.mdName()
		case change == leaveEnd:
			change = "archived"
		}
		return fmt.Sprintf(`%s is a critical rule of %s. Make it %s? Then it leaves the Plot Armor section of %s%s. "%s" (why: %s) [q:%s]`,
			e.entryID, name, change, md, into, unlabel(e.body), unlabel(e.why), q.Tag)
	}
	if q.Text = render(); len(q.Text) > strictMax {
		name, target.name = cut(name, nameCut), cut(target.name, nameCut)
		q.Text = render()
	}
	return q, nil
}

// leaveCritical is the effect of changeIt: the change that the question keeps.
// The cap checks of 3.3 run with the write.
func (a *app) leaveCritical(q *asked, _ string) (effect, bool, error) {
	if firstReason(q) != leaveReason || len(q.reasons) < 2 {
		return effect{}, false, nil
	}
	change := q.reasons[1]
	if prefix, moves := strings.CutPrefix(change, moveTo); moves {
		p, err := a.openTarget(q.path, "projects p WHERE p.prefix = ?", prefix)
		if err != nil {
			return effect{}, false, err
		}
		return a.moveEffect(q, p, q.priority), true, nil
	}
	if change == leaveEnd { // as `pa end`: it also closes the conflicts of the entry
		return effect{status: "archived", priority: q.priority,
			write: func(tx *sql.Tx, w write) error { return w.retire(tx, q.entryID) }}, true, nil
	}
	return effect{status: "active", priority: change}, true, nil
}

// replacesCritical reports a conflict whose old entry is an active critical one:
// its "Use new" is strict (4.11).
func (a *app) replacesCritical(q *asked) (bool, error) {
	if q.oldID == nil {
		return false, nil
	}
	rows, err := a.queryAll("SELECT 1 FROM entries WHERE id = ? AND status = 'active' AND priority = 'critical'", q.oldID)
	return len(rows) > 0, err
}
