package cli

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// strictOptions make an entry critical or put it into the common file, take a
// critical one out of its level, or are the options of a review question (4.11).
// replacesMarked and replacesCritical add "Use new".
var strictOptions = []string{"Save as critical", "Save for all projects", "All projects, critical",
	"All projects, important", "Only this project, critical", "Critical", "Important", "Normal", "End",
	"All projects", "Proceed", changeIt, keepThem}

var (
	conflictRef = regexp.MustCompile(`^(?:([A-Z][A-Z0-9]*)-)?(C[0-9]+)$`)
	writtenID   = regexp.MustCompile(`(?i)(?:\b([a-z][a-z0-9]*)-|\b)d([0-9]+)\b`)
	// alsoReplaces ends a question whose answer also archives project entries.
	alsoReplaces = regexp.MustCompile(`"\) Also replaces: [^"]*\[q:[0-9a-f]{8}\]$`)
)

// asked is a question with the entry it asks about and the file of both.
type asked struct {
	path                           string
	id, tag, text, status          string
	chain, conflictID, oldID       any
	reasons, options               []string
	entryID, kind, priority, state string
	body, why                      string
	num, projectID                 int64
	hold, rev                      int
	from                           *asked // the old entry, while a move has not committed the new one
}

// byIDOrTag matches the questions that a question id or a tag names.
const byIDOrTag = "id = ?1 OR tag = ?1"

// firstQuestion reads the question of the first file of paths with a row that
// where matches: of several rows the pending one, then the highest id. nil when
// no file has one.
func (a *app) firstQuestion(paths []string, where string, value any) (*asked, error) {
	const order = " ORDER BY status = 'pending' DESC, id DESC LIMIT 1"
	for _, path := range paths {
		if !slices.Contains(a.files, path) {
			continue
		}
		rows, err := query(path, "SELECT id, entry_id FROM questions WHERE "+where+order, value)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 && rows[0]["entry_id"] == nil {
			return readPlain(path, rows[0]["id"])
		}
		if len(rows) > 0 {
			return a.movedQuestion(path, rows[0]["id"])
		}
	}
	return nil, nil
}

// closed reports a question that takes no answer: it is not open, or its entry
// is neither proposed nor active. A question of `pa restore` also takes one for
// an archived entry.
func (a *app) closed(q *asked) (bool, error) {
	if q.plain() {
		return q.status != "pending", nil
	}
	open, err := a.isOpen(q.status, q.oldID)
	live := q.state == "proposed" || q.state == "active" || q.state == "archived" && q.restores()
	return !open || !live, err
}

// findQuestion reads the question that ref names: a question id, a tag, an entry
// id or a conflict id (G.1). Of several, the pending one.
func (a *app) findQuestion(ref, chain string) (*asked, error) {
	q, err := a.firstQuestion(a.files, byIDOrTag, ref)
	if err != nil || q != nil {
		return q, err
	}
	if m := conflictRef.FindStringSubmatch(ref); m != nil {
		key := ""
		if m[1] != "" {
			key, err = a.projectKey(m[1])
		} else {
			_, key, err = a.lookup(primary, chain)
		}
		if err != nil {
			return nil, err
		}
		q, err = a.firstQuestion([]string{store.Path(a.home, key)}, "conflict_id = ?", m[2])
	} else if fullID.MatchString(ref) || shortID.MatchString(ref) {
		ids, err := a.dependencies([]string{ref}, chain)
		if err != nil {
			return nil, err
		}
		if q, err = a.firstQuestion(a.files, "entry_id = ?", ids[0]); err != nil {
			return nil, err
		}
		if q == nil {
			return &asked{entryID: ids[0]}, nil // never asked: closed
		}
	}
	if err == nil && q == nil {
		err = usageError("unknown_id: " + echo(ref))
	}
	return q, err
}

// movedQuestion reads a question; the old entry of its conflict is the one that
// moved_to names (4.10).
func (a *app) movedQuestion(path string, id any) (*asked, error) {
	q, err := readQuestion(path, id)
	if err != nil || q.oldID == nil {
		return q, err
	}
	q.oldID, err = store.FollowMoved(fmt.Sprint(q.oldID), a.queryAll)
	return q, err
}

func readQuestion(path string, id any) (*asked, error) {
	db, err := store.OpenRead(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	q := &asked{path: path}
	var reasons, options string
	err = db.QueryRow(`SELECT q.id, q.tag, q.text, q.status, q.chain, q.conflict_id, c.old_id, q.reasons, q.options,
		e.id, e.kind, e.priority, e.status, e.text, e.why, e.num, e.project_id, e.hold, e.rev
		FROM questions q JOIN entries e ON e.id = q.entry_id LEFT JOIN conflicts c ON c.id = q.conflict_id
		WHERE q.id = ?`, id).Scan(&q.id, &q.tag, &q.text, &q.status, &q.chain, &q.conflictID, &q.oldID, &reasons,
		&options, &q.entryID, &q.kind, &q.priority, &q.state, &q.body, &q.why, &q.num, &q.projectID, &q.hold, &q.rev)
	if err != nil {
		return nil, fmt.Errorf("question %v: %w", id, err)
	}
	if err := json.Unmarshal([]byte(reasons), &q.reasons); err != nil {
		return nil, err
	}
	return q, json.Unmarshal([]byte(options), &q.options)
}

// deadChain reports a chain with no open session of the last 24 hours (4.10).
func (a *app) deadChain(chain any) (bool, error) {
	rows, err := a.readQuery(store.Path(a.home, "common"),
		"SELECT 1 FROM sessions WHERE chain = ? AND ended_at IS NULL AND last_hook_at >= ?",
		chain, a.now.Add(-liveFor).Format(logx.TimeFormat))
	return len(rows) == 0, err
}

// holds reports a text that carries the tag and the full entry text, as it is
// stored or as build shows it.
func (q *asked) holds(s string) bool {
	shown := owner.Norm(s)
	return strings.Contains(s, "[q:"+q.tag+"]") &&
		(strings.Contains(shown, owner.Norm(q.body)) || strings.Contains(shown, owner.Norm(unlabel(q.body))))
}

// popupShows reports a pop-up question that is a shown record of q (4.11). A
// strict choice needs the stored question and options as they are.
func (q *asked) popupShows(call owner.Asked, i int, strict bool) bool {
	if i < 0 || i >= len(call.Questions) {
		return false
	}
	shown := call.Questions[i]
	var labels []string
	for _, o := range shown.Options {
		labels = append(labels, owner.Flatten(o.Label))
	}
	same := slices.Equal(labels, q.options)
	if !strict { // a question with no entry needs its labels too
		return q.holds(shown.Question) && (same || !q.plain())
	}
	return owner.Flatten(shown.Question) == owner.Flatten(q.text) && same
}

// shown is step 5 of 4.11, and for a typed answer the first half of step 6:
// bound reports that the newest tagged record before the input shows q.
func (a *app) shown(q *asked, chain string, in owner.Input, strict bool) (seen, bound bool, err error) {
	said, at, err := owner.History(a.home, chain, in)
	if err != nil {
		return false, false, err
	}
	if in.Kind == "popup" { // only its own pop-up counts
		parts := strings.Split(in.SourceID, ":")
		i, err := strconv.Atoi(parts[len(parts)-1])
		if err != nil {
			return false, false, nil
		}
		for _, s := range said {
			for _, c := range s.Calls {
				if "popup:"+c.ID+":"+strconv.Itoa(i) == in.SourceID && q.popupShows(c.Asked, i, strict) {
					return true, true, nil
				}
			}
		}
		return false, false, nil
	}
	if strict { // typed text never applies a strict option
		return false, false, nil
	}
	for _, s := range said {
		if !s.At.Before(at) {
			break
		}
		tagged, here := strings.Contains(s.Text, "[q:"), q.holds(s.Text)
		for _, c := range s.Calls {
			for i, p := range c.Asked.Questions {
				tagged = tagged || strings.Contains(p.Question, "[q:")
				here = here || q.popupShows(c.Asked, i, false)
			}
		}
		seen = seen || here
		if tagged {
			bound = here
		}
	}
	return seen, bound, nil
}

// names reports owner words that name the entry as D<n> or PREFIX-D<n>.
func (q *asked) names(words string) bool {
	prefix, _, _ := strings.Cut(q.entryID, "-")
	for _, m := range writtenID.FindAllStringSubmatch(words, -1) {
		if n, err := strconv.ParseInt(m[2], 10, 64); err == nil && n == q.num &&
			(m[1] == "" || strings.EqualFold(m[1], prefix)) {
			return true
		}
	}
	return false
}

// effect is what an applied option does (4.12).
type effect struct {
	status, priority string
	conflict         string    // how the conflict of the question closes, or ""
	rest             []string  // the reasons still open
	next             *question // and the question that asks them

	// A level handler or a plain answer sets these.
	before []target       // run before the file of the question: the target of a move (2.1)
	write  editFunc       // the write in the file of the question; nil: entryWrites sets it
	after  []target       // run after it: entries that the write archives in other files
	out    map[string]any // more fields of the result
	done   func(write)    // logs more after the answer is applied
	still  func() error   // under the answer lock: refuses an effect that is out of date
}

// levelHandler gives the effect of an option that builtEffect does not do. It
// starts from effect{status: q.state, priority: q.priority}. built false keeps
// the refusal level_move_not_built.
type levelHandler func(a *app, q *asked, option string) (e effect, built bool, err error)

// levelEffects are the handlers by option label. Each file adds its own in init.
var levelEffects = map[string]levelHandler{}

// effectOf gives the effect of an option.
func (a *app) effectOf(q *asked, option string) (effect, bool, error) {
	switch firstReason(q) {
	case "review":
		e, built, err := reviewEffect(q, option)
		if err == nil && e.status == "active" {
			e.next, err = a.levelAsk(q)
		}
		return e, built, err
	case levelReason:
		e, err := a.levelAnswer(q, option)
		return e, true, err
	}
	e, built, err := a.builtEffect(q, option)
	if h := levelEffects[option]; h != nil && !built && err == nil {
		return h(a, q, option)
	}
	return e, built, err
}

// builtEffect is the effect of an option. built is false for one that moves the
// entry to another level (rulings R8, R12).
func (a *app) builtEffect(q *asked, option string) (e effect, built bool, err error) {
	common := q.path == store.Path(a.home, "common")
	e = effect{status: q.state, priority: q.priority}
	switch option {
	case "Save as critical", "All projects, critical", "Only this project, critical", changeIt:
		return e, false, nil
	case "Only this project":
		e.status = "active"
		return e, !common, nil
	case "Save for all projects", "All projects, important":
		// A project entry would move, and "Also replaces" is a merge (10.3).
		if option == "All projects, important" {
			e.priority = "important"
		}
		e.status = "active"
		return e, common && !alsoReplaces.MatchString(q.text), nil
	case "Save as important":
		e.priority = "important"
		// Not a strict option, so it does not settle flag (4.10).
		if slices.Contains(q.reasons, "flag") {
			e.rest = []string{"flag"}
		} else {
			e.status = "active"
		}
	case "Save":
		e.status = "active"
	case "Do not save":
		e.status = "rejected"
	case "Keep as it is":
	case "Keep old":
		e.status, e.conflict = "rejected", "keep_old"
	case "Use new", "Keep both":
		e = keepNew(q, e, option, common)
	default:
		return e, false, fmt.Errorf("option %q has no effect in this stage", option)
	}
	return e, true, nil
}

// keepNew is the effect of a conflict answer that keeps the new entry: the
// reasons that stay are asked next.
func keepNew(q *asked, e effect, option string, common bool) effect {
	e.conflict = "keep_both"
	if option == "Use new" {
		e.conflict = "use_new"
	}
	if q.priority == "critical" {
		e.rest = append(e.rest, "critical")
	}
	if common {
		e.rest = append(e.rest, "all")
	}
	if slices.Contains(q.reasons, "flag") {
		e.rest = append(e.rest, "flag")
	}
	if len(e.rest) == 0 {
		e.status = "active"
	}
	return e
}

// reask builds the question for the reasons that stay after a conflict answer,
// from the stored entry. It reads other files, so it runs before the lock.
func (a *app) reask(q *asked, reasons []string, chain string) (*question, error) {
	if reasons[0] == leaveReason {
		return a.leaveQuestion(q, reasons)
	}
	p, err := a.storedParts(q, slices.Contains(reasons, "flag"))
	if err != nil {
		return nil, err
	}
	if slices.Contains(reasons, "conflict") {
		if p.conflict, err = a.conflictOf(q); err != nil {
			return nil, err
		}
	}
	taken, err := a.askedBefore("")
	if err != nil {
		return nil, err
	}
	out := &question{ID: store.ULIDAfter(a.now, taken.newest), Tag: newTag(taken.tags), Reasons: reasons}
	out.Text, out.Options, out.Strict = p.build(reasons, out.Tag)
	if out.Strict && (q.state == "active" || q.restores()) { // 4.10: the options of an active entry
		out.Options = []string{out.Options[0], "Keep as it is"}
	}
	return out, nil
}

// conflictOf is openConflict of the entry of q.
func (a *app) conflictOf(q *asked) (*conflict, error) {
	db, err := store.OpenRead(q.path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return a.openConflict(db, q.entryID)
}

// storedParts reads what a question shows of a stored entry. With flagged it
// runs the checks of 4.5 and 4.7 again and gives their flags.
func (a *app) storedParts(q *asked, flagged bool) (p questionParts, err error) {
	quote, verified := "", false
	src := cmp.Or(q.from, q)
	rows, err := query(src.path, "SELECT quote, verified FROM sources WHERE entry_id = ? ORDER BY verified DESC, id DESC LIMIT 1", src.entryID)
	if err != nil {
		return p, err
	}
	if len(rows) > 0 {
		quote, verified = fmt.Sprint(rows[0]["quote"]), rows[0]["verified"] == int64(1)
	}
	in := &stored{args: saveArgs{kind: q.kind, text: q.body, why: q.why}, tokens: textrules.Tokens(q.body)}

	cands, vec, also, err := a.othersOf(q, in.tokens)
	if err != nil {
		return p, err
	}
	info, err := a.projectInfo(q.projectID)
	if err != nil {
		return p, err
	}
	if q.restores() || q.state == "active" {
		also = nil // an answer on such an entry merges no project duplicate
	}
	p = questionParts{id: q.entryID, name: info.name, md: info.mdName(), text: q.body, why: q.why, verified: verified, also: also}
	if quote != "" {
		p.quote = owner.Clean(quote)
	}
	if !flagged {
		return p, nil
	}
	var flags []string
	if quote != "" {
		_, flags = follows(quote, q.body, in.tokens)
	}
	dup, against, err := a.mdLines(in, info, q.path == store.Path(a.home, "common"), os.ReadFile)
	if err != nil {
		return p, err
	}
	flags, details, ok := textFlags(in, flags, cands, vec, dup, against)
	if !ok {
		flags = nil // the other text cannot be shown
	}
	for _, f := range flags {
		p.flags = append(p.flags, cmp.Or(details[f], f))
	}
	return p, nil
}

// othersOf reads the entries that a stored entry is compared with, its own vector,
// and the project entries that a common entry replaces.
func (a *app) othersOf(q *asked, tokens []string) (cands []candidate, vec []float32, also []string, err error) {
	commonPath := store.Path(a.home, "common")
	common := q.path == commonPath
	var dups []candidate // the entries of also
	for _, path := range a.files {
		if !common && path != q.path && path != commonPath {
			continue
		}
		list, err := a.candidatesOf(path)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, c := range list {
			switch {
			case c.id == q.entryID || q.from != nil && c.id == q.from.entryID:
				vec = c.vec
			case c.id == q.oldID: // the conflict is answered
			case common && path != q.path && c.status == "active" && c.kind == q.kind &&
				textrules.Duplicate(q.body, tokens, c.text, c.tokens):
				also, dups = append(also, c.id), append(dups, c)
			default:
				cands = append(cands, c)
			}
		}
	}
	slices.Sort(also)
	return cands, vec, replaceable(also, dups, q.priority), nil
}

// answer binds the owner's words to one option (4.11) and applies it (4.12).
// choiceMatches: the choice is one stored label and is the option the words gave.
func choiceMatches(option, choice string, options []string) bool {
	return strings.EqualFold(option, choice) && slices.Contains(options, choice)
}

func (a *app) answer(args []string) error {
	fs := flag.NewFlagSet("answer", flag.ContinueOnError)
	choice := fs.String("choice", "", "")
	quote := fs.String("quote", "", "")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	if !utf8.ValidString(*quote) {
		return usageError("usage: a value is not UTF-8")
	}
	*quote = owner.Flatten(*quote)
	if len(rest) != 1 || *choice == "" || len(*quote) < 2 || len(*quote) > 300 {
		return usageError(`usage: pa answer <question_id|tag|id|Cn> --choice "<label>" --quote "<2-300 bytes>"`)
	}
	sid := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if sid == "" {
		return usageError("no_session: CLAUDE_CODE_SESSION_ID is not set")
	}
	if err := a.recoverClaims(); err != nil {
		return err
	}
	if err := store.ReplaySpool(a.home, spoolLimit, store.Wait, a.logEvent); err != nil {
		return err
	}

	// The log holds a choice only when it is one of the labels, never the words.
	log := map[string]any{"chain": "", "question_id": "", "entry_id": "", "choice": "", "answer_source": ""}
	refuse := func(reason string, more ...map[string]any) error {
		log["reason"] = reason
		a.logEvent("answer", log)
		out := map[string]any{"status": "refused", "reason": reason}
		for _, m := range more {
			maps.Copy(out, m)
		}
		if err := a.printJSON(out); err != nil {
			return err
		}
		return errRefused
	}
	chain, lastHook, err := a.liveSession(sid)
	if err != nil {
		return err
	}
	log["chain"] = chain
	if t, err := time.Parse(time.RFC3339Nano, lastHook); err != nil || a.now.Sub(t) > liveFor {
		return refuse("session_not_live")
	}

	q, err := a.findQuestion(rest[0], chain)
	if err != nil {
		return err
	}
	log["question_id"], log["entry_id"], log["reasons"] = q.id, q.entryID, q.reasons
	for _, o := range q.options {
		if strings.EqualFold(o, *choice) {
			log["choice"] = o
		}
	}
	var no refusal
	// 1 and 2: question_closed, wrong_chain.
	if err := a.takesAnswer(q, chain); errors.As(err, &no) {
		return refuse(string(no))
	} else if err != nil {
		return err
	}
	// 3: quote_not_found.
	match, found, err := a.scanner().Lookup(chain, *quote)
	if err != nil {
		return err
	}
	if !found {
		return refuse("quote_not_found")
	}
	log["answer_source"] = match.SourceID
	if match.Paste { // pasted text answers no question
		return refuse("quote_in_paste")
	}
	in, err := a.ownerInput(match.SourceID)
	if err != nil {
		return err
	}
	option, eff, w, err := a.answerWith(q, chain, *choice, *quote, in)
	var full *levelFull
	var hard hardWords
	switch {
	case errors.As(err, &hard):
		return refuse(hard.Error(), map[string]any{"count": int(hard)})
	case errors.As(err, &full):
		ask, err := a.askLevelFull(full, q.entryID)
		if err != nil {
			return err
		}
		log["level"] = full.level.name
		return refuse("level_full", map[string]any{"level": full.level.name, "ask": ask})
	case errors.As(err, &no):
		return refuse(string(no))
	case err != nil:
		return err
	}
	log["choice"] = option
	out, err := a.applied(q, eff, w, log)
	if err != nil {
		return err
	}
	return a.printJSON(out)
}

// takesAnswer is steps 1 and 2 of 4.11: the question is open and this chain may
// answer it.
func (a *app) takesAnswer(q *asked, chain string) error {
	closed, err := a.closed(q)
	if err != nil {
		return err
	}
	if closed {
		return refusal("question_closed")
	}
	if q.chain != nil && q.chain != chain {
		dead, err := a.goneChain(q.chain)
		if err != nil {
			return err
		}
		if !dead {
			return refusal("wrong_chain")
		}
	}
	return nil
}

// ownerInput reads the stored owner input of a source id.
func (a *app) ownerInput(sourceID string) (in owner.Input, err error) {
	db, err := store.OpenRead(store.Path(a.home, "common"))
	if err != nil {
		return in, err
	}
	defer db.Close()
	in.SourceID = sourceID
	err = db.QueryRow("SELECT kind, words, labels, text_sha, ts FROM owner_inputs WHERE source_id = ?",
		sourceID).Scan(&in.Kind, &in.Words, &in.Labels, &in.TextSHA, &in.TS)
	return in, err
}

// strictChoice reports a choice that only a pop-up answer applies (4.11).
func (a *app) strictChoice(q *asked, choice string) (bool, error) {
	if slices.ContainsFunc(strictOptions, func(o string) bool { return strings.EqualFold(o, choice) }) {
		return true, nil
	}
	if !strings.EqualFold(choice, "Use new") {
		return false, nil
	}
	if marked, err := a.replacesMarked(q); err != nil || marked {
		return marked, err
	}
	return a.replacesCritical(q)
}

// strictStays tests step 5 of 4.11 again under the answer lock.
func (a *app) strictStays(q *asked, option string, w write) error {
	strict, err := a.strictChoice(q, option)
	if err != nil || !strict {
		return err
	}
	seen, _, err := a.shown(q, w.chain, w.in, true)
	if err == nil && !seen {
		err = refusal("question_not_shown")
	}
	return err
}

// boundOption is steps 4 to 8 of 4.11: the option that the owner input in gives,
// which must be choice.
func (a *app) boundOption(q *asked, chain, choice string, in owner.Input) (string, error) {
	// 4: quote_used.
	used, err := query(store.Path(a.home, "common"),
		"SELECT 1 FROM consumed WHERE source_id = ? AND command = 'answer' AND target = '*'", in.SourceID)
	if err != nil {
		return "", err
	}
	if len(used) > 0 {
		return "", refusal("quote_used")
	}
	// 5: question_not_shown.
	strict, err := a.strictChoice(q, choice)
	if err != nil {
		return "", err
	}
	seen, bound, err := a.shown(q, chain, in, strict)
	if err != nil {
		return "", err
	}
	if !seen {
		return "", refusal("question_not_shown")
	}
	// 6 and 7: answer_not_bound, ambiguous_owner_words.
	var labels []string
	if in.Labels != "" {
		if err := json.Unmarshal([]byte(in.Labels), &labels); err != nil {
			return "", err
		}
	}
	var option string
	var numbered bool
	switch len(labels) {
	case 0:
		if q.plain() || firstReason(q) == leaveReason || firstReason(q) == levelReason { // labels only (4.11)
			option = choosePlain(in.Words, q)
		} else {
			option, numbered = textrules.Choose(in.Words, q.options, q.num)
		}
	case 1:
		option = labels[0]
	}
	if !bound && !q.names(in.Words) && !numbered {
		return "", refusal("answer_not_bound")
	}
	if option == "" {
		return "", refusal("ambiguous_owner_words")
	}
	// 8: answer_mismatch.
	if !choiceMatches(option, choice, q.options) {
		return "", refusal("answer_mismatch")
	}
	return option, nil
}

// answerWith binds the owner input in to choice and applies that option (4.11,
// 4.12). A refusal or a *levelFull changed nothing.
func (a *app) answerWith(q *asked, chain, choice, quote string, in owner.Input) (option string, eff effect, w write, err error) {
	if option, err = a.boundOption(q, chain, choice, in); err != nil {
		return option, eff, w, err
	}
	built := true
	if q.plain() {
		eff, err = a.plainEffect(q, option)
	} else {
		eff, built, err = a.effectOf(q, option)
	}
	switch {
	case err != nil:
		return option, eff, w, err
	case !built:
		return option, eff, w, refusal("level_move_not_built")
	}
	if len(eff.rest) > 0 {
		if eff.next, err = a.reask(q, eff.rest, chain); err != nil {
			return option, eff, w, err
		}
	}
	if !q.plain() {
		if err := a.entryWrites(q, &eff, option); err != nil {
			return option, eff, w, err
		}
	}
	w = write{claim: store.NewULID(a.now), chain: chain, quote: quote, now: a.now.Format(logx.TimeFormat), in: in}
	return option, eff, w, a.apply(q, eff, option, w)
}

// applied logs an applied answer and gives its result.
func (a *app) applied(q *asked, eff effect, w write, log map[string]any) (map[string]any, error) {
	prefix, _, _ := strings.Cut(q.entryID, "-")
	log["project"] = prefix
	a.logEvent("answer", log)
	if eff.done != nil {
		eff.done(w)
	}
	if eff.conflict != "" {
		a.logEvent("conflict_close", map[string]any{"chain": w.chain, "project": prefix, "conflict_id": q.conflictID,
			"new_id": q.entryID, "old_id": q.oldID, "close_source": w.in.SourceID})
	}
	var next any
	if eff.next != nil {
		next = eff.next
		a.logEvent("question", map[string]any{"chain": w.chain, "project": prefix, "question_id": eff.next.ID,
			"entry_id": q.entryID, "reasons": eff.next.Reasons})
	}
	out := map[string]any{"status": "applied", "question_id": q.id, "entry_id": q.entryID,
		"transition": []string{q.state, eff.status}, "next_ask": next}
	if q.plain() {
		out["entry_id"] = nil
		delete(out, "transition")
	}
	if !q.plain() {
		moved, err := query(q.path, `SELECT moved_to FROM entries WHERE id = ? AND status = 'archived'
			AND status_source = ? AND moved_to IS NOT NULL`, q.entryID, w.in.SourceID)
		if err != nil {
			return nil, err
		}
		if len(moved) > 0 {
			out["new_id"] = moved[0]["moved_to"]
		}
	}
	maps.Copy(out, eff.out)
	return out, nil
}

// refusal is the reason word of a refused answer. A handler or a target edit
// returns it; nothing is consumed.
type refusal string

func (r refusal) Error() string { return string(r) }

// write is what each edit of one applied answer gets.
type write struct {
	claim, chain, quote, now string    // now: the time of the claim
	at                       time.Time // read after the lock of the file (F10-5)
	in                       owner.Input
	lines                    *[]map[string]any // `status` log lines of one file, written after its commit
}

// editFunc writes in the transaction of one file.
type editFunc func(*sql.Tx, write) error

// target is the edit of one file. An answer has at most one for each file.
type target struct {
	path string
	edit editFunc
}

// entryWrites sets the writes of an answer about an entry that no handler set.
func (a *app) entryWrites(q *asked, eff *effect, option string) error {
	if eff.write != nil {
		return nil
	}
	if q.restores() && option != "Keep as it is" { // the checks of the command, now
		eff.write = a.restoreEdit(q.entryID, q.path)
		return nil
	}
	// The file of the old entry of a "Use new", when it is another one.
	oldPath := ""
	if eff.conflict == "use_new" {
		prefix, _, _ := strings.Cut(fmt.Sprint(q.oldID), "-")
		key, err := a.projectKey(prefix)
		if err != nil {
			return err
		}
		if key != "" {
			oldPath = store.Path(a.home, key)
		}
	}
	eff.write = writeEntry(q, *eff, option, oldPath == q.path)
	if oldPath != "" && oldPath != q.path {
		eff.after = append(eff.after, target{oldPath, func(tx *sql.Tx, w write) error {
			return w.retire(tx, fmt.Sprint(q.oldID))
		}})
	}
	if firstReason(q) == "review" && eff.status == "active" {
		return a.archiveReplaced(q, eff)
	}
	return nil
}

// retire takes the replaced entry id out of use and keeps its log line.
func (w write) retire(tx *sql.Tx, id string) error {
	lines, err := retireEdge(tx, id, w.at, w.chain, w.in.SourceID)
	*w.lines = append(*w.lines, lines...)
	return err
}

// writeEntry writes the effect on the asked entry, its conflict and the old
// entry of the same file (4.12).
func writeEntry(q *asked, eff effect, option string, retireHere bool) editFunc {
	return func(tx *sql.Tx, w write) error {
		if option != "Keep as it is" {
			hold := 0
			if len(eff.rest) > 0 { // a review_level question holds nothing
				hold = 1
			}
			lines, err := writeEdge(tx, ownerEdge{id: q.entryID, status: eff.status, priority: eff.priority,
				chain: w.chain, source: w.in.SourceID, hold: hold, at: w.at})
			if err != nil {
				return err
			}
			*w.lines = append(*w.lines, lines...)
		}
		// An accepted flagged entry has the owner's answer as a source (4.4).
		if eff.status == "active" && option != "Keep as it is" && slices.Contains(q.reasons, "flag") {
			if err := addSource(tx, q.entryID, w.quote, w.in.SourceID, w.in.Kind, true, w.now); err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE entries SET trust = 'owner' WHERE id = ?", q.entryID); err != nil {
				return err
			}
		}
		if err := closeConflict(tx, q, eff.conflict, w); err != nil {
			return err
		}
		if eff.conflict == "use_new" && retireHere {
			if err := w.retire(tx, fmt.Sprint(q.oldID)); err != nil {
				return err
			}
		}
		if eff.next != nil {
			return insertQuestion(tx, eff.next, q.entryID, nil, q.chain, w.now)
		}
		return nil
	}
}

// closeConflict closes the conflict of the question, with the link of a "Use new".
func closeConflict(tx *sql.Tx, q *asked, how string, w write) error {
	if how == "" {
		return nil
	}
	if _, err := tx.Exec("UPDATE conflicts SET status = ?, closed_at = ?, close_source = ? WHERE id = ?",
		how, w.now, w.in.SourceID, q.conflictID); err != nil {
		return err
	}
	if how != "use_new" {
		return nil
	}
	_, err := tx.Exec(`INSERT OR IGNORE INTO links (from_id, to_id, type, created_at, source)
		VALUES (?, ?, 'replaces', ?, ?)`, q.entryID, q.oldID, w.now, w.in.SourceID)
	return err
}

// apply is the cross-file write of 2.1: claim the owner input, apply in each
// target file, finish. After a refusal or a full level nothing changed.
func (a *app) apply(q *asked, eff effect, option string, w write) error {
	common, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer common.Close()
	// The lock tells recovery that this process still works on the claim (2.1).
	release, unlock, err := store.LockClaim(a.home, w.claim)
	if err != nil {
		return err
	}
	defer unlock() // after an error the file stays, for recovery
	res, err := common.Exec(`INSERT OR IGNORE INTO consumed (source_id, command, target, ts, state, claim)
		VALUES (?, 'answer', '*', ?, 'claimed', ?)`, w.in.SourceID, w.now, w.claim)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		release()
		return refusal("quote_used")
	}

	if done, err := a.applyFiles(q, eff, option, w); err != nil {
		if done > 0 { // no refusal: something changed
			return fmt.Errorf("recovery finishes the claim: %v", err)
		}
		var full *levelFull
		var no refusal
		if errors.As(err, &full) || errors.As(err, &no) {
			if _, err := common.Exec("DELETE FROM consumed WHERE claim = ?", w.claim); err != nil {
				return err
			}
			release()
		}
		return err // else recovery releases the claim
	}
	res, err = common.Exec("UPDATE consumed SET state = 'done' WHERE claim = ?", w.claim)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	release()
	if n == 0 {
		a.logEvent("claim_lost", map[string]any{"claim": w.claim})
		return errors.New("the claim was lost before the finish step")
	}
	return nil
}

// beforeAnswerLock is where a test runs another answer.
var beforeAnswerLock = func() {}

// applyFiles runs the edits in their order and gives how many of them committed.
func (a *app) applyFiles(q *asked, eff effect, option string, w write) (done int, err error) {
	answered := target{q.path, func(tx *sql.Tx, w write) error {
		res, err := tx.Exec(`UPDATE questions SET status = 'answered', answered_at = ?, answer = ?, answer_source = ?
			WHERE id = ? AND status = 'pending'`, w.now, option, w.in.SourceID, q.id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, refusal("question_closed")) // another process was first
		}
		if eff.write == nil {
			return nil
		}
		return eff.write(tx, w)
	}}
	// A lost race must not leave a new entry with no owner, so one answer at a
	// time tests the question and writes its files.
	beforeAnswerLock()
	unlock, err := a.lockMD("answer")
	if err != nil {
		return 0, err
	}
	defer unlock()
	rows, err := query(q.path, "SELECT 1 FROM questions WHERE id = ? AND status = 'pending'", q.id)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, refusal("question_closed")
	}
	if err := a.entriesStay(q, eff.conflict); err != nil {
		return 0, err
	}
	if eff.conflict == "use_new" { // the old entry can have become critical since step 5
		if err := a.strictStays(q, option, w); err != nil {
			return 0, err
		}
	}
	if eff.still != nil {
		if err := eff.still(); err != nil {
			return 0, err
		}
	}
	for _, t := range slices.Concat(eff.before, []target{answered}, eff.after) {
		if err := a.inFile(t, w); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// entriesStay refuses an answer about an entry that moves. Still pending with a
// move of its entry: a move stopped between its writes. The first answer wins and
// recovery finishes it.
func (a *app) entriesStay(q *asked, conflict string) error {
	files, err := store.Files(a.home, a.logEvent) // a stopped move can have made a file
	if err != nil {
		return err
	}
	a.files = files // the checks after this one see that file too
	touched := []any{q.entryID}
	if conflict == "use_new" { // the old entry too: its copy must not stay live
		touched = append(touched, q.oldID)
	}
	for _, id := range touched {
		stopped, err := store.StoppedWrite(a.home, files, fmt.Sprint(id))
		if err != nil {
			return err
		}
		if stopped {
			return refusal("question_closed")
		}
	}
	if conflict != "use_new" {
		return nil
	}
	// A move that ended since q was read left no claim: follow again, and after the
	// claims, because recovery can finish a move at any time.
	id, err := store.FollowMoved(fmt.Sprint(q.oldID), a.queryAll)
	if err != nil {
		return err
	}
	if id != fmt.Sprint(q.oldID) {
		return refusal("question_closed")
	}
	return nil
}

// inFile runs one target transaction with its cap check and its applied row.
func (a *app) inFile(t target, w write) error {
	db, err := store.OpenWrite(t.path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	w.at = a.clock() // read after the lock (F10-5)
	w.lines = new([]map[string]any)
	err = guardLevels(tx, t.path == store.Path(a.home, "common"), func() error { return t.edit(tx, w) })
	var full *levelFull
	if errors.As(err, &full) {
		full.path = t.path
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO applied (claim, ts) VALUES (?, ?)", w.claim, w.now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, line := range *w.lines {
		a.logEvent("status", line)
	}
	return nil
}
