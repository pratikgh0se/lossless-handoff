package cli

// The lines of a model result and the entries that they become (LLD 7.5, 4.4;
// contract S5-5A to S5-5K, R14, R15).

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const maxResultLines = 10

// resultLine is one line of the 7.5 format.
type resultLine struct {
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Why      string `json:"why"`
	Quote    string `json:"quote"`
	Seg      string `json:"seg"`
	Priority string `json:"priority"`
	Scope    string `json:"scope"`
}

func jsonObject(line string) bool {
	return strings.HasPrefix(line, "{") && json.Valid([]byte(line))
}

// resultLines gives the counted lines of a result (R14). ok is false for a
// non-JSON result: it has counted lines and none is a JSON object.
func resultLines(result string) (lines []string, ok bool) {
	for _, l := range strings.Split(result, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "```") {
			lines = append(lines, l)
		}
	}
	return lines, len(lines) == 0 || slices.ContainsFunc(lines, jsonObject)
}

// parseLine cleans and masks the stored fields of a line (R15) and checks it
// against the call that it answers (R14). ok is false for an invalid line.
func parseLine(line string, owners map[string]ownerSegment) (r resultLine, ok bool) {
	if !jsonObject(line) || json.Unmarshal([]byte(line), &r) != nil {
		return r, false
	}
	for _, v := range []*string{&r.Text, &r.Why, &r.Quote} {
		*v = owner.Mask(owner.Flatten(*v))
	}
	owned := r.Kind == "rule" || r.Kind == "decision"
	switch {
	case !owned && r.Kind != "task" && r.Kind != "dead_end",
		len(r.Text) < 1 || len(r.Text) > 300,
		len(r.Why) > 300,
		!slices.Contains([]string{"critical", "important", "normal"}, r.Priority),
		r.Scope != "project" && r.Scope != "all",
		r.Scope == "all" && !owned:
		return r, false
	}
	if owned {
		seg, found := owners[r.Seg]
		want := owner.Norm(r.Quote)
		if len(r.Quote) < 2 || !found || want == "" || !strings.Contains(owner.Norm(seg.content), want) {
			return r, false
		}
	}
	return r, true
}

// distillLines counts the lines of one call and verifies each valid one.
func (a *app) distillLines(db *sql.DB, j *job, p piece, lines []string) error {
	for i, line := range lines {
		r, ok := parseLine(line, p.owners)
		if !ok || i >= maxResultLines {
			j.linesInvalid++
			continue
		}
		j.linesValid++
		if err := a.distillSave(db, j, p, r); err != nil {
			return err
		}
	}
	return nil
}

// distillSave runs V1 to V6 on a valid line with origin distiller. A refused
// line stores nothing.
func (a *app) distillSave(db *sql.DB, j *job, p piece, r resultLine) error {
	s := saveArgs{kind: r.Kind, text: r.Text, why: r.Why, quote: r.Quote, priority: r.Priority, scope: r.Scope}
	res := saveResult{Kind: s.kind, Priority: s.priority, Delivered: "never",
		Verifier: verifier{Flags: []string{}, Meaning: "off"}}
	var chain string
	if err := db.QueryRow("SELECT chain FROM sessions WHERE sid = ?", j.sid).Scan(&chain); err != nil {
		return err
	}
	in := &stored{args: s, chain: chain, sid: j.sid, trust: "claude", sourceKind: "claude", sourceID: j.sid,
		fence: func() error { return j.fence(db) }}
	logSave := func(reason string) {
		status := res.Status
		if reason != "" {
			status = "refused"
		} else if status == "" {
			status = "proposed"
		}
		sourceKind := ""
		if reason == "" && s.quote != "" {
			sourceKind = in.sourceKind
		}
		project, _ := res.File.(string)
		a.logEvent("save", map[string]any{"sid": j.sid, "chain": chain, "project": project, "id": res.ID, "status": status,
			"kind": res.Kind, "priority": res.Priority, "origin": "distiller", "flags": res.Verifier.Flags,
			"reason": reason, "source_kind": sourceKind,
			"lens": map[string]int{"text": len(s.text), "why": len(s.why), "quote": len(s.quote)}})
	}

	// V1: reserved text.
	if slices.ContainsFunc([]string{s.text, s.why, s.quote}, owner.HasReserved) {
		logSave("reserved_text")
		return nil
	}

	// V2: the owner input of the named segment holds the quote. A task or dead
	// end may also quote another owner input of the chain.
	if s.quote != "" {
		var m owner.Match
		var found bool
		var err error
		seg, ok := p.owners[r.Seg]
		if want := owner.Norm(s.quote); ok && want != "" && strings.Contains(owner.Norm(seg.content), want) {
			m.SourceID = seg.source
			err = db.QueryRow(`SELECT kind, paste_suspect, ts FROM owner_inputs
				WHERE chain = ? AND source_id = ? AND confirmed = 1`, chain, seg.source).Scan(&m.Kind, &m.Paste, &m.TS)
			if found = err == nil; errors.Is(err, sql.ErrNoRows) {
				err = nil
			}
		} else if s.kind == "task" || s.kind == "dead_end" {
			m, found, err = owner.Lookup(a.home, chain, s.quote, a.now, a.logEvent)
		}
		if err != nil {
			return err
		}
		if found {
			res.Verifier.QuoteFound, res.Verifier.PasteSuspect = true, m.Paste
			res.Verifier.SourceID, res.Verifier.SourceKind = m.SourceID, m.Kind
			in.sourceID, in.quoteTS = m.SourceID, m.TS
			if m.Paste {
				in.trust, in.sourceKind = "tool", "tool"
			} else {
				in.trust, in.sourceKind, in.verified = "owner", m.Kind, true
			}
		}
	}
	if (s.kind == "rule" || s.kind == "decision") && !in.verified { // I10
		reason := "quote_not_found"
		if res.Verifier.PasteSuspect {
			reason = "quote_in_paste"
		}
		logSave(reason)
		return nil
	}

	// V3: the text follows from the quote. V4 has nothing to refuse (R15).
	in.tokens = textrules.Tokens(s.text)
	if s.quote != "" {
		res.Verifier.Support, res.Verifier.Flags = follows(s.quote, s.text, in.tokens)
	}

	var err error
	if in.target, err = a.target(s, chain); errors.As(err, new(usageError)) {
		logSave("no_project") // the session has no primary project
		return nil
	} else if err != nil {
		return err
	}
	res.File = in.target.Prefix
	reason, err := a.store(in, &res)
	if err != nil {
		return err
	}
	if res.Status != "dropped" { // a dropped line has its own distill_drop line
		logSave(reason)
	}
	return nil
}
