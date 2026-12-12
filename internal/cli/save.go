package cli

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"math"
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

const (
	liveFor = 24 * time.Hour // of last_hook_at (4.3 session trust)
	maxList = 5              // --depends-on and --labels
)

var label = regexp.MustCompile(`^[a-z0-9-]{1,24}$`)

// saveArgs is the cleaned command line of 4.1.
type saveArgs struct {
	kind, text, why, quote, priority, scope, project, source string
	labels, dependsOn                                        []string
}

type support struct {
	CoverQ     float64 `json:"cover_q"`
	NovelT     float64 `json:"novel_t"`
	Polarity   string  `json:"polarity"`
	QuoteTerms int     `json:"quote_terms"`
}

type verifier struct {
	QuoteFound   bool     `json:"quote_found"`
	SourceID     any      `json:"source_id"`
	SourceKind   any      `json:"source_kind"`
	PasteSuspect bool     `json:"paste_suspect"`
	Support      *support `json:"support"`
	Flags        []string `json:"flags"`
	DuplicateOf  any      `json:"duplicate_of"`
	Meaning      string   `json:"meaning"`
}

// saveResult is the G.2 object. A nil field prints as null.
type saveResult struct {
	Status    string   `json:"status"`
	ID        any      `json:"id"`
	Kind      string   `json:"kind"`
	Priority  string   `json:"priority"`
	File      any      `json:"file"`
	Hold      any      `json:"hold"`
	Delivered string   `json:"delivered"`
	Ask       any      `json:"ask"`
	Conflict  any      `json:"conflict"`
	Verifier  verifier `json:"verifier"`
	Reason    any      `json:"reason"`
}

// parseSave checks the schema and limits of 4.1 (V1); each failure is exit 2.
func parseSave(args []string) (s saveArgs, err error) {
	fs := flag.NewFlagSet("save", flag.ContinueOnError)
	fs.StringVar(&s.kind, "kind", "", "")
	fs.StringVar(&s.text, "text", "", "")
	fs.StringVar(&s.why, "why", "", "")
	fs.StringVar(&s.quote, "quote", "", "")
	fs.StringVar(&s.priority, "priority", "", "")
	fs.StringVar(&s.scope, "scope", "project", "")
	fs.StringVar(&s.project, "project", "", "")
	fs.StringVar(&s.source, "source", "claude", "")
	labels := fs.String("labels", "", "")
	fs.Func("depends-on", "", func(v string) error { s.dependsOn = append(s.dependsOn, v); return nil })
	// Accepting it without the conflict check would drop what the caller asked.
	fs.Func("replaces", "", func(string) error { return errors.New("replaces_not_built") })
	rest, err := parse(fs, args)
	if err != nil {
		return s, err
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for _, v := range []*string{&s.text, &s.why, &s.quote} {
		if !utf8.ValidString(*v) {
			return s, usageError("usage: a value is not UTF-8")
		}
		*v = owner.Flatten(*v)
	}
	if *labels != "" {
		s.labels = strings.Split(*labels, ",")
	}
	owned := s.kind == "rule" || s.kind == "decision" // needs the owner's words
	var bad string
	switch {
	case len(rest) > 0:
		bad = "unexpected argument " + rest[0]
	case !owned && s.kind != "task" && s.kind != "dead_end":
		bad = "--kind rule|decision|task|dead_end"
	case len(s.text) < 1 || len(s.text) > 300:
		bad = "--text holds 1 to 300 bytes"
	case len(s.why) > 300 || owned && s.why == "":
		bad = "--why holds 1 to 300 bytes for a rule or decision, else at most 300"
	case (owned || given["quote"]) && (len(s.quote) < 8 || len(s.quote) > 300):
		bad = "--quote holds 8 to 300 bytes"
	case given["priority"] && !slices.Contains([]string{"critical", "important", "normal"}, s.priority):
		bad = "--priority critical|important|normal"
	case s.scope != "project" && s.scope != "all":
		bad = "--scope project|all"
	case s.scope == "all" && (given["project"] || !owned):
		bad = "--scope all takes a rule or decision and no --project"
	case given["project"] && (s.project == "" || s.project == "ALL"):
		bad = "--project names one project; the common file is --scope all"
	case s.source != "claude" && s.source != "tool":
		bad = "--source claude|tool"
	case len(s.dependsOn) > maxList:
		bad = "at most 5 --depends-on"
	case len(s.labels) > maxList || slices.ContainsFunc(s.labels, func(l string) bool { return !label.MatchString(l) }):
		bad = "--labels holds at most 5 of [a-z0-9-]{1,24}"
	}
	if bad != "" {
		return s, usageError("usage: " + bad)
	}
	return s, nil
}

// save stores one proposed entry after the checks V1 to V4 of 4.4.
func (a *app) save(args []string) error {
	s, err := parseSave(args)
	if err != nil {
		return err
	}
	sid := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if sid == "" {
		return usageError("no_session: CLAUDE_CODE_SESSION_ID is not set")
	}
	// Claim recovery and the spool go before the command's own work (2.1).
	if err := store.RecoverClaims(a.home, a.files, a.now, a.logEvent); err != nil {
		return err
	}
	if err := store.ReplaySpool(a.home, spoolLimit, store.Wait, a.logEvent); err != nil {
		return err
	}

	res := saveResult{Kind: s.kind, Priority: s.priority, Delivered: "never",
		Verifier: verifier{Flags: []string{}, Meaning: "off"}}
	if res.Priority == "" {
		switch {
		case s.kind == "rule" && textrules.Hard(s.quote):
			res.Priority = "critical"
		case s.kind == "rule" || s.kind == "decision":
			res.Priority = "important"
		default:
			res.Priority = "normal"
		}
	}
	chain := ""
	// finish logs the one save line and prints the object. The log holds no text.
	finish := func(reason, sourceKind string) error {
		res.Status = "proposed"
		if reason != "" {
			res.Status, res.Reason = "refused", reason
		}
		project, _ := res.File.(string)
		a.logEvent("save", map[string]any{"chain": chain, "project": project, "id": res.ID, "status": res.Status,
			"kind": res.Kind, "priority": res.Priority, "origin": "pa_save", "flags": res.Verifier.Flags,
			"reason": res.Reason, "source_kind": sourceKind,
			"lens": map[string]int{"text": len(s.text), "why": len(s.why), "quote": len(s.quote)}})
		if err := a.printJSON(res); err != nil {
			return err
		}
		if reason != "" {
			return errRefused
		}
		return nil
	}

	var lastHook string
	var live bool
	if chain, lastHook, err = a.liveSession(sid); err != nil {
		return err
	}
	if t, err := time.Parse(time.RFC3339Nano, lastHook); err == nil {
		live = a.now.Sub(t) <= liveFor
	}
	if !live {
		return finish("session_not_live", "")
	}
	target, err := a.target(s, chain)
	if err != nil {
		return err
	}
	res.File = target.Prefix
	depends, err := a.dependencies(s.dependsOn, chain)
	if err != nil {
		return err
	}

	// V1: reserved text.
	fields := append([]string{s.text, s.why, s.quote}, s.labels...)
	if slices.ContainsFunc(fields, owner.HasReserved) {
		return finish("reserved_text", "")
	}

	// V2: the quote in the owner's words.
	trust, sourceKind, sourceID, verified := s.source, s.source, sid, false
	if s.quote != "" {
		m, found, err := owner.Lookup(a.home, chain, s.quote, a.now, a.logEvent)
		if err != nil {
			return err
		}
		if found {
			res.Verifier.QuoteFound, res.Verifier.PasteSuspect = true, m.Paste
			res.Verifier.SourceID, res.Verifier.SourceKind = m.SourceID, m.Kind
			sourceID = m.SourceID
			if m.Paste {
				trust, sourceKind = "tool", "tool"
			} else {
				trust, sourceKind, verified = "owner", m.Kind, true
			}
		}
	}
	if (s.kind == "rule" || s.kind == "decision") && !verified {
		if res.Verifier.PasteSuspect {
			return finish("quote_in_paste", "")
		}
		return finish("quote_not_found", "")
	}

	// V3: the text follows from the quote.
	tokens := textrules.Tokens(s.text)
	if s.quote != "" {
		res.Verifier.Support, res.Verifier.Flags = follows(s.quote, s.text, tokens)
	}

	// V4: secrets.
	for _, f := range fields {
		if kind := owner.SecretKind(f); kind != "" {
			res.Verifier.Flags = []string{}
			return finish("secret:"+kind, "")
		}
	}

	hold := 0
	res.Delivered = "now"
	if res.Priority == "critical" || s.scope == "all" || len(res.Verifier.Flags) > 0 {
		hold, res.Delivered = 1, "after_answer"
	}
	res.Hold = hold

	var db *sql.DB
	if s.scope == "all" {
		db, err = store.OpenWrite(store.Path(a.home, target.Key))
	} else {
		db, err = store.OpenProject(a.home, target)
	}
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, num, err := store.NextEntryID(tx)
	if err != nil {
		return err
	}
	now := a.now.Format(logx.TimeFormat)
	hash := sha256.Sum256([]byte(strings.Join([]string{s.kind, s.text, s.why, res.Priority, "proposed",
		strconv.Itoa(hold), "1"}, "|")))
	if _, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status,
		hold, trust, origin, labels, created_at, created_sid, created_chain, changed_at, changed_chain, content_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'proposed', ?, ?, 'pa_save', ?, ?, ?, ?, ?, ?, ?)`,
		id, target.ID, num, s.kind, s.text, s.why, strings.Join(tokens, " "), textrules.Negative(s.text), res.Priority,
		hold, trust, strings.Join(s.labels, ","), now, sid, chain, now, chain, fmt.Sprintf("%x", hash)); err != nil {
		return err
	}
	if s.quote != "" {
		if _, err := tx.Exec(`INSERT INTO sources (entry_id, quote, source_id, source_kind, verified, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`, id, s.quote, sourceID, sourceKind, verified, now); err != nil {
			return err
		}
	} else {
		sourceKind = ""
	}
	for _, to := range depends {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO links (from_id, to_id, type, created_at, source)
			VALUES (?, ?, 'depends_on', ?, 'pa_save')`, id, to, now); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	res.ID = id
	return finish("", sourceKind)
}

// follows is the check of 4.5. textTokens are the content tokens of text.
func follows(quote, text string, textTokens []string) (*support, []string) {
	q := textrules.Tokens(quote)
	shared := 0
	for _, t := range textTokens {
		if slices.Contains(q, t) {
			shared++
		}
	}
	ratio := func(n, of int) float64 {
		if of == 0 {
			return 0
		}
		return float64(n) / float64(of)
	}
	cover, novel := ratio(shared, len(q)), ratio(len(textTokens)-shared, len(textTokens))
	round := func(f float64) float64 { return math.Round(f*100) / 100 }
	out := &support{CoverQ: round(cover), NovelT: round(novel), Polarity: "match", QuoteTerms: len(q)}
	flags := []string{}
	if len(q) < 2 {
		flags = append(flags, "short_quote")
	}
	if len(textTokens) == 0 || len(q) > 0 && cover < 0.50 || novel > 0.70 {
		flags = append(flags, "weak_support")
	}
	if textrules.Negative(quote) != textrules.Negative(text) {
		out.Polarity = "mismatch"
		flags = append(flags, "polarity_mismatch")
	}
	return out, flags
}

// liveSession gives the chain and last_hook_at of sid; both are "" without a row.
func (a *app) liveSession(sid string) (chain, lastHook string, err error) {
	db, err := store.OpenRead(store.Path(a.home, "common"))
	if err != nil {
		return "", "", err
	}
	defer db.Close()
	err = db.QueryRow("SELECT chain, COALESCE(last_hook_at, '') FROM sessions WHERE sid = ?", sid).
		Scan(&chain, &lastHook)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return chain, lastHook, err
}

// primary is the primary project of a chain; its Key is "" when there is none.
const primary = `SELECT p.prefix, p.project_key FROM chat_projects c JOIN projects p ON p.id = c.project_id
	WHERE c.chain = ? AND c.role = 'primary'`

// target is the file of a save (4.7).
func (a *app) target(s saveArgs, chain string) (p store.Project, err error) {
	if s.scope == "all" {
		return store.Project{ID: 1, Prefix: "ALL", Key: "common"}, nil
	}
	prefix := s.project
	if prefix == "" {
		if prefix, _, err = a.lookup(primary, chain); err != nil {
			return p, err
		}
	}
	db, err := store.OpenRead(store.Path(a.home, "common"))
	if err != nil {
		return p, err
	}
	defer db.Close()
	err = db.QueryRow("SELECT id, prefix, project_key FROM projects WHERE prefix = ? AND id <> 1", prefix).
		Scan(&p.ID, &p.Prefix, &p.Key)
	if errors.Is(err, sql.ErrNoRows) {
		err = usageError("no_project: " + prefix)
	}
	return p, err
}

// dependencies turns each --depends-on value into the full id of an entry. A
// short id is in the file of the chain's primary project (2.2).
func (a *app) dependencies(ids []string, chain string) ([]string, error) {
	var out []string
	for _, id := range ids {
		var key, column string
		var value any = id
		var err error
		if m := fullID.FindStringSubmatch(id); m != nil {
			column = "id"
			key, err = a.projectKey(m[1])
		} else if shortID.MatchString(id) {
			column = "num"
			if value, err = strconv.ParseInt(strings.TrimPrefix(id, "D"), 10, 64); err != nil {
				return nil, usageError("unknown_id: " + id)
			}
			_, key, err = a.lookup(primary, chain)
		}
		if err != nil {
			return nil, err
		}
		var entry map[string]any
		if key != "" {
			if entry, err = a.entry(key, column, value); err != nil {
				return nil, err
			}
		}
		if entry == nil {
			return nil, usageError("unknown_id: " + id)
		}
		out = append(out, fmt.Sprint(entry["id"]))
	}
	return out, nil
}
