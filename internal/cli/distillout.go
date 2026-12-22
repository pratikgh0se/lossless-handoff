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

// The bytes that the sources table takes as a quote (2.1).
const minLineQuote, maxLineQuote = 2, 300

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
	return r, r.fieldsValid() && (!r.owned() || r.quotes(owners[r.Seg]))
}

// owned tells if the kind needs the words of the owner (I10).
func (r resultLine) owned() bool { return r.Kind == "rule" || r.Kind == "decision" }

// fieldsValid checks the fields of the 7.5 format, without the quote.
func (r resultLine) fieldsValid() bool {
	return slices.Contains([]string{"rule", "decision", "task", "dead_end"}, r.Kind) &&
		len(r.Text) >= 1 && len(r.Text) <= 300 && len(r.Why) <= 300 &&
		slices.Contains([]string{"critical", "important", "normal"}, r.Priority) &&
		(r.Scope == "project" || r.Scope == "all" && r.owned())
}

// quotes tells if the quote is a norm substring of the segment. The zero segment
// holds no quote.
func (r resultLine) quotes(seg ownerSegment) bool {
	want := owner.Norm(r.Quote)
	return len(r.Quote) >= minLineQuote && want != "" && strings.Contains(owner.Norm(seg.content), want)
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
	logSave := func(reason string) { a.logLine(in, &res, reason) }

	// V1.
	if reason := r.refused(); reason != "" {
		logSave(reason)
		return nil
	}

	if s.quote != "" {
		if err := a.findQuote(db, in, &res, r, p.owners[r.Seg]); err != nil {
			return err
		}
	}
	if r.owned() && !in.verified { // I10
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

// refused gives the V1 refusal of a line, or "". A quote that the store cannot
// hold refuses its line, not the whole job.
func (r resultLine) refused() string {
	switch n := len(r.Quote); {
	case slices.ContainsFunc([]string{r.Text, r.Why, r.Quote}, owner.HasReserved):
		return "reserved_text"
	case n > 0 && n < minLineQuote, n > maxLineQuote:
		return "quote_size"
	}
	return ""
}

// findQuote runs V2: the owner input of the named segment holds the quote. A task
// or dead end may also quote another owner input of the chain.
func (a *app) findQuote(db *sql.DB, in *stored, res *saveResult, r resultLine, seg ownerSegment) error {
	var m owner.Match
	var found bool
	var err error
	if want := owner.Norm(r.Quote); want != "" && strings.Contains(owner.Norm(seg.content), want) {
		m.SourceID = seg.source
		err = db.QueryRow(`SELECT kind, paste_suspect, ts FROM owner_inputs
			WHERE chain = ? AND source_id = ? AND confirmed = 1`, in.chain, seg.source).Scan(&m.Kind, &m.Paste, &m.TS)
		if found = err == nil; errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
	} else if !r.owned() {
		m, found, err = owner.Lookup(a.home, in.chain, r.Quote, a.now, a.logEvent)
	}
	if err != nil || !found {
		return err
	}
	res.Verifier.QuoteFound, res.Verifier.PasteSuspect = true, m.Paste
	res.Verifier.SourceID, res.Verifier.SourceKind = m.SourceID, m.Kind
	in.sourceID, in.quoteTS = m.SourceID, m.TS
	if m.Paste {
		in.trust, in.sourceKind = "tool", "tool"
	} else {
		in.trust, in.sourceKind, in.verified = "owner", m.Kind, true
	}
	return nil
}

// logLine logs the save event of one line. reason is set for a refused line.
func (a *app) logLine(in *stored, res *saveResult, reason string) {
	s, status, sourceKind := in.args, res.Status, ""
	switch {
	case reason != "":
		status = "refused"
	case status == "":
		status = "proposed"
	}
	if reason == "" && s.quote != "" {
		sourceKind = in.sourceKind
	}
	project, _ := res.File.(string)
	a.logEvent("save", map[string]any{"sid": in.sid, "chain": in.chain, "project": project, "id": res.ID, "status": status,
		"kind": res.Kind, "priority": res.Priority, "origin": "distiller", "flags": res.Verifier.Flags,
		"reason": reason, "source_kind": sourceKind,
		"lens": map[string]int{"text": len(s.text), "why": len(s.why), "quote": len(s.quote)}})
}
