package cli

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const (
	ledgerHeader = "# Project decisions: "
	staleTask    = 14 * 24 * time.Hour
	passBatch    = 100  // entries per Fable-pass call
	callBound    = 0.50 // USD per call
)

// skippedKeys are the 12.1 key prefixes that a plan leaves out.
var skippedKeys = []string{"p12-", "hook-probe-", "lh-live-test-", "agent-a"}

// The grammar G1 of B.4.
const (
	lineStart = `^- D(\d+) \[(\d{4}-\d{2}-\d{2})\] `
	edgeDate  = ` \[(\d{4}-\d{2}-\d{2})\]: `
)

var (
	resolved   = regexp.MustCompile(lineStart + `RESOLVED` + edgeDate + `(.+?) \| was: (.+)$`)
	superseded = regexp.MustCompile(lineStart + `SUPERSEDED by D(\d+)` + edgeDate + `(.+?) \| because: .+$`)
	withWhy    = regexp.MustCompile(lineStart + `(.+?) \| why: (.+)$`)
	noWhy      = regexp.MustCompile(lineStart + `(.+)$`)
	tagged     = regexp.MustCompile(`^\[(rule|decision|task)\] `)
	notAText   = regexp.MustCompile(`^(?:SUPERSEDED|RESOLVED|[A-Z]{2,}(?: \[|:| \d{4}-\d{2}-\d{2}))`)
)

type ledgerLine struct {
	num              int
	form, kind, text string
	date             string
	why, reason      string // why: of the old text too; reason: res, the text before "| was: "
	changed          string // sup, res: the second date
	by               int    // sup: the D number that replaces this one
	quote            string // the user: suffix
	hasQuote         bool
}

// maxLedgerNum is the highest number of a ledger line that counts as a number. A
// number near the end of the integer range leaves no number for the next entry.
const maxLedgerNum = 1_000_000_000

// parseLedgerLine reads one trimmed line by G1. A `user:` suffix is split off
// first (12.3).
func parseLedgerLine(line string) (l ledgerLine, ok bool) {
	line = l.splitQuote(line)
	m, form := matchLedgerForm(line)
	if m == nil {
		return l, false
	}
	l.form = form
	num, err := strconv.Atoi(m[1])
	if err != nil || num < 1 || num > maxLedgerNum {
		return l, false
	}
	l.num, l.date, l.kind = num, m[2], "decision"
	switch l.form {
	case "sup":
		l.by, _ = strconv.Atoi(m[3])
		l.changed, l.text = m[4], m[5]
	case "res":
		l.changed, l.reason, l.text = m[3], m[4], m[5]
	}
	if l.form == "act" || l.form == "nowhy" {
		return l, l.fillActive(m)
	}
	// The old text of a sup or res line reads as an act line holds it (12.3).
	l.takeTag()
	l.text, l.why, _ = strings.Cut(l.text, " | why: ")
	return l, l.text != ""
}

// takeTag takes a tag at the start of the text off and makes it the kind.
func (l *ledgerLine) takeTag() {
	if tag := tagged.FindStringSubmatch(l.text); tag != nil {
		l.kind, l.text = tag[1], l.text[len(tag[0]):]
	}
}

// splitQuote removes a `user:` suffix from line and keeps it in l.
func (l *ledgerLine) splitQuote(line string) string {
	if i := strings.LastIndex(line, ` | user: "`); i >= 0 && strings.HasSuffix(line[i+len(` | user: "`):], `"`) {
		l.quote, l.hasQuote = strings.TrimSuffix(line[i+len(` | user: "`):], `"`), true
		line = line[:i]
	}
	return line
}

// matchLedgerForm returns the match of the first form that fits, or nil.
func matchLedgerForm(line string) (m []string, form string) {
	switch {
	case resolved.MatchString(line):
		return resolved.FindStringSubmatch(line), "res"
	case superseded.MatchString(line):
		return superseded.FindStringSubmatch(line), "sup"
	case withWhy.MatchString(line):
		return withWhy.FindStringSubmatch(line), "act"
	case noWhy.MatchString(line):
		return noWhy.FindStringSubmatch(line), "nowhy"
	}
	return nil, ""
}

// fillActive sets the fields of an act or nowhy line. It reports false when the
// text is not a text.
func (l *ledgerLine) fillActive(m []string) bool {
	l.text = m[3]
	l.changed = l.date
	if l.form == "act" {
		l.why = m[4]
	}
	l.takeTag()
	return !notAText.MatchString(l.text)
}

type duplicateID struct {
	ID    string `json:"id"`
	Kept  int    `json:"kept_line"`
	Other []int  `json:"other_lines"`
}

type ledger struct {
	Key      string  `json:"key"`
	Path     string  `json:"path"`
	SHA      string  `json:"sha256"`
	Root     *string `json:"root"`
	Prefix   string  `json:"prefix"`
	Included bool    `json:"included"`
	Skip     *string `json:"skip_reason"`
	Counts   struct {
		Form map[string]int `json:"form"`
		Kind map[string]int `json:"kind"`
	} `json:"counts"`
	Unparsed   []int          `json:"unparsed"`
	Duplicates []*duplicateID `json:"duplicate_ids"`
	Stale      []string       `json:"stale_tasks"`

	root  string       // unmasked
	rules []ledgerLine // the active rules

	lines, parsed int        // P10
	accepted      []fileLine // the first line of each D number, in file order
	extra         int        // the duplicate lines
}

// fileLine is a ledger line that G1 accepts.
type fileLine struct {
	no  int
	raw string
	ledgerLine
}

type duplicateRule struct {
	IDs []string `json:"ids"`
}

type fablePass struct {
	Entries int     `json:"entries"`
	Calls   int     `json:"calls"`
	Cost    float64 `json:"cost_bound_usd"`
}

type plan struct {
	Version int             `json:"version"`
	From    string          `json:"from"`
	Ledgers []*ledger       `json:"ledgers"`
	Rules   []duplicateRule `json:"duplicate_rules"`
	Active  []string        `json:"active_projects"` // 12.4
	Fable   fablePass       `json:"fable_pass"`
}

// readLedger parses one decisions.md. active counts its active entries.
func readLedger(key, path string, now time.Time) (l *ledger, active int, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	l = newLedger(key, path, data)
	first := map[int]int{} // D number to its line
	again := map[int]*duplicateID{}
	pieces := strings.Split(string(data), "\n")
	if l.lines = len(pieces); pieces[l.lines-1] == "" {
		l.lines--
	}
	for i, line := range pieces {
		line = strings.TrimSpace(line)
		if root, ok := strings.CutPrefix(line, ledgerHeader); ok && l.root == "" {
			l.root = strings.TrimSpace(root)
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "<!--") {
			continue
		}
		l.parsed++
		e, ok := parseLedgerLine(line)
		if !ok {
			l.Unparsed = append(l.Unparsed, i+1)
			continue
		}
		if l.noteDuplicate(e, i+1, first, again) {
			continue
		}
		l.accepted = append(l.accepted, fileLine{i + 1, line, e})
		l.Counts.Form[e.form]++
		l.Counts.Kind[e.kind]++
		if e.form == "act" || e.form == "nowhy" {
			active++
			l.noteActive(e, now)
		}
	}
	if l.root != "" {
		masked := owner.Mask(l.root)
		l.Root = &masked
	}
	return l, active, nil
}

// newLedger makes an empty ledger for the file data.
func newLedger(key, path string, data []byte) *ledger {
	l := &ledger{Key: owner.Mask(key), Path: owner.Mask(path), SHA: fmt.Sprintf("%x", sha256.Sum256(data)),
		Unparsed: []int{}, Duplicates: []*duplicateID{}, Stale: []string{}}
	l.Counts.Form = map[string]int{"act": 0, "nowhy": 0, "sup": 0, "res": 0}
	l.Counts.Kind = map[string]int{"rule": 0, "decision": 0, "task": 0}
	return l
}

// noteDuplicate records a repeated D number and reports true. For a new D number
// it records the line in first and reports false.
func (l *ledger) noteDuplicate(e ledgerLine, line int, first map[int]int, again map[int]*duplicateID) bool {
	kept, seen := first[e.num]
	if !seen {
		first[e.num] = line
		return false
	}
	if again[e.num] == nil {
		again[e.num] = &duplicateID{ID: fmt.Sprintf("D%d", e.num), Kept: kept}
		l.Duplicates = append(l.Duplicates, again[e.num])
	}
	again[e.num].Other = append(again[e.num].Other, line)
	l.extra++
	return true
}

// noteActive keeps an active rule and lists an active task that is stale.
func (l *ledger) noteActive(e ledgerLine, now time.Time) {
	switch e.kind {
	case "rule":
		l.rules = append(l.rules, e)
	case "task":
		if date, err := time.Parse(time.DateOnly, e.date); err == nil && now.Sub(date) > staleTask {
			l.Stale = append(l.Stale, fmt.Sprintf("D%d", e.num))
		}
	}
}

// duplicateRules groups the active rules that two or more included ledgers hold
// (Jaccard 0.80 or more).
func duplicateRules(ledgers []*ledger) []duplicateRule {
	type rule struct {
		ledger int
		id     string
		tokens []string
	}
	var rules []rule
	for i, l := range ledgers {
		for _, r := range l.rules {
			if l.Included {
				rules = append(rules, rule{i, fmt.Sprintf("%s-D%d", l.Prefix, r.num), textrules.Tokens(r.text)})
			}
		}
	}
	group := make([]int, len(rules))
	for i := range group {
		group[i] = i
	}
	for i := range rules {
		for j := range i {
			if rules[i].ledger != rules[j].ledger && group[i] != group[j] &&
				textrules.Jaccard(rules[i].tokens, rules[j].tokens) >= 0.80 {
				from, to := group[i], group[j]
				for k := range group {
					if group[k] == from {
						group[k] = to
					}
				}
			}
		}
	}
	members := make([][]string, len(rules))
	for i, g := range group {
		members[g] = append(members[g], rules[i].id)
	}
	out := []duplicateRule{}
	for _, ids := range members {
		if len(ids) > 1 {
			out = append(out, duplicateRule{ids})
		}
	}
	return out
}

// prefixes gives each ledger a prefix, in key order (10.1). A registered project
// keeps its own.
func (a *app) prefixes(ledgers []*ledger) error {
	rows, err := query(store.Path(a.home, "common"), "SELECT root, prefix FROM projects")
	if err != nil {
		return err
	}
	registered, taken := map[string]string{}, map[string]bool{}
	for _, r := range rows {
		registered[fmt.Sprint(r["root"])] = fmt.Sprint(r["prefix"])
		taken[fmt.Sprint(r["prefix"])] = true
	}
	for _, l := range ledgers {
		if p := registered[l.root]; l.root != "" && p != "" {
			l.Prefix = p
			continue
		}
		name := l.Key
		if l.root != "" {
			name = filepath.Base(l.root)
		}
		if l.Prefix, err = project.Prefix(name, func(s string) bool { return taken[s] }); err != nil {
			return err
		}
		taken[l.Prefix] = true
	}
	return nil
}

func (p plan) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Migration plan\n\nFrom: %s\n\n## Active projects\n\n", p.From)
	for _, root := range p.Active {
		fmt.Fprintf(&b, "- %s\n", root)
	}
	fmt.Fprintln(&b)
	for _, l := range p.Ledgers {
		state := "included"
		if !l.Included {
			state = "left out: " + *l.Skip
		}
		root := "unknown"
		if l.Root != nil {
			root = *l.Root
		}
		fmt.Fprintf(&b, "## %s (%s)\n\n- ledger: %s\n- root: %s\n- forms: %v\n- kinds: %v\n- unparsed lines: %v\n",
			l.Prefix, state, l.Path, root, l.Counts.Form, l.Counts.Kind, l.Unparsed)
		for _, d := range l.Duplicates {
			fmt.Fprintf(&b, "- %s twice: line %d kept, lines %v left out\n", d.ID, d.Kept, d.Other)
		}
		fmt.Fprintf(&b, "- stale tasks: %v\n\n", l.Stale)
	}
	fmt.Fprintln(&b, "## Duplicate rules")
	for _, r := range p.Rules {
		fmt.Fprintf(&b, "- %s\n", strings.Join(r.IDs, ", "))
	}
	fmt.Fprintf(&b, "\n## Fable pass\n\n%d entries, %d calls, at most $%.2f\n", p.Fable.Entries, p.Fable.Calls, p.Fable.Cost)
	return b.String()
}

// writeFile puts data in place of path with mode 0600, never half of it.
func (a *app) writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Join(a.home, "tmp"), "plan-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone after the rename
	_, err = f.Write(data)
	if err = errors.Join(err, f.Chmod(0o600), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// defaultFrom is the 0.25 projects folder under HOME.
func defaultFrom() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "claude-handoffs", "projects"), err
}

// resolveFrom makes the --from folder absolute and resolves its links (P7). The
// default is the 0.25 projects folder under HOME.
func resolveFrom(from string) (string, error) {
	if from == "" {
		var err error
		if from, err = defaultFrom(); err != nil {
			return "", err
		}
	}
	abs, err := filepath.Abs(from)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err == nil {
		var info os.FileInfo
		if info, err = os.Stat(abs); err == nil && !info.IsDir() {
			err = errors.New("not a folder")
		}
	}
	if err != nil {
		return "", usageError("usage: --from: " + err.Error())
	}
	return abs, nil
}

// migrate runs `pa migrate plan` (12.2), `pa migrate run` or `run --delta`. The plan reads the
// ledgers and writes only migrate/plan.json and plan.md.
func (a *app) migrate(args []string) error {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	from := flags.String("from", "", "")
	planSHA := flags.String("plan", "", "")
	delta := flags.Bool("delta", false, "")
	leaveOut := flags.String("leave-out", "", "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if *leaveOut != "" && (*delta || len(rest) != 1 || rest[0] != "plan") {
		return usageError("usage: pa migrate plan --leave-out <key>")
	}
	if *delta {
		if len(rest) != 1 || rest[0] != "run" || *from != "" {
			return usageError("usage: pa migrate run --delta [--plan <sha>]")
		}
		return a.migrateDelta(*planSHA)
	}
	if len(rest) == 1 && rest[0] == "run" {
		if *planSHA == "" {
			return usageError("usage: pa migrate run --plan <sha> [--from <folder>]")
		}
		return a.migrateRun(*planSHA, *from)
	}
	if len(rest) != 1 || rest[0] != "plan" {
		return usageError("usage: pa migrate plan|run [--from <folder>]")
	}
	return a.migratePlan(*from, *leaveOut)
}

// migratePlan is `pa migrate plan [--from <folder>] [--leave-out <key>]`.
func (a *app) migratePlan(fromFlag, leaveOut string) error {
	from, err := resolveFrom(fromFlag)
	if err != nil {
		return err
	}
	if leaveOut != "" {
		if err := a.leaveOut(from, leaveOut); err != nil {
			return err
		}
	}
	p, err := a.currentPlan(from)
	if err != nil {
		return err
	}
	p.Rules = duplicateRules(p.Ledgers)
	p.Fable.Calls = int(math.Ceil(float64(p.Fable.Entries) / passBatch))
	p.Fable.Cost = callBound * float64(p.Fable.Calls)

	return a.writePlan(&p)
}

// collectLedgers reads each ledger folder of from into p, in entry order.
func (a *app) collectLedgers(p *plan, from string, entries []os.DirEntry) error {
	left, err := a.leftOut()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		key := entry.Name()
		path := filepath.Join(from, key, "decisions.md")
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) || !entry.IsDir() {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		l, active, err := readLedger(key, path, a.now)
		if err != nil {
			return err
		}
		skip := a.skipReason(key, l)
		if slices.Contains(left, l.Key) {
			skip = leftOutReason
		}
		if l.Included = skip == ""; !l.Included {
			l.Skip = &skip
		} else {
			p.Fable.Entries += active
		}
		p.Ledgers = append(p.Ledgers, l)
	}
	return nil
}

// skipReason is why a ledger is left out of the plan, or "" when it is in.
func (a *app) skipReason(key string, l *ledger) string {
	switch {
	case slices.ContainsFunc(skippedKeys, func(s string) bool { return strings.HasPrefix(key, s) }):
		return "key_prefix"
	// A scratch PA_HOME skips nothing (B.5).
	case l.root != "" && !paths.Scratch(a.home) && paths.Scratch(l.root):
		return "scratch_root"
	}
	return ""
}

// writePlan writes plan.json and plan.md and prints the plan sha.
func (a *app) writePlan(p *plan) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Join(a.home, "migrate")
	if err := a.writeFile(filepath.Join(dir, "plan.json"), data); err != nil {
		return err
	}
	if err := a.writeFile(filepath.Join(dir, "plan.md"), []byte(p.markdown())); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "%s: %d ledgers\nsha256 %x\n", filepath.Join(dir, "plan.json"), len(p.Ledgers), sha256.Sum256(data))
	return nil
}
