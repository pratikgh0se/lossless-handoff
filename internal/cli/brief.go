package cli

// pa brief: the entries that the caller pastes into the brief of a subagent
// (LLD 9.8, 9.5; contract S6B9). It only reads.

import (
	"cmp"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	briefCap   = 4000 // bytes of the output
	briefOther = 20   // entries that are not critical
	briefNear  = 50   // entries of the meaning list

	briefUsage = usageError(`usage: pa brief "<words>" [--project P]`)
)

// briefEntry is an entry that pa brief can print.
type briefEntry struct {
	startEntry
	vec        []float32 // of the embed model, or nil
	word, near float64   // bm25 and dot product with the words
	score      float64   // of the merge of the two lists
}

func (a *app) brief(args []string) error {
	flags := flag.NewFlagSet("brief", flag.ContinueOnError)
	project := flags.String("project", "", "")
	rest, err := parse(flags, args)
	if err != nil || len(rest) != 1 {
		return briefUsage
	}
	tokens := recall.Tokens(rest[0])
	if len(tokens) == 0 {
		return briefUsage
	}
	_, key, err := a.context(*project)
	if err != nil {
		return err
	}

	var lists briefLists
	// The project file first; a file is made at its first write.
	for _, key := range slices.Compact([]string{key, "common"}) {
		path := store.Path(a.home, key)
		if !slices.Contains(a.files, path) {
			continue
		}
		if err := a.readBrief(path, tokens, &lists); err != nil {
			return err
		}
	}
	vec, off := a.briefVec(rest[0], lists.vectors)
	mode := "mode: hybrid\n"
	if off != "" {
		mode = "mode: word only (meaning off: " + off + ")\n"
	}
	_, err = io.WriteString(a.stdout, briefText(mode, lists.critical, lists.best(vec)))
	return err
}

// briefLists is what the store files give to a brief.
type briefLists struct {
	critical, others []*briefEntry
	words            []*briefEntry // those of others that hold any of the words
	vectors          bool          // a file has a vector of the embed model
}

// readBrief adds the entries of one store file to the lists.
func (a *app) readBrief(path string, tokens []string, lists *briefLists) error {
	db, err := store.OpenRead(path)
	if err != nil {
		return err
	}
	defer db.Close()
	var has bool
	if err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM entry_vecs WHERE model = ?)", a.embedModel()).Scan(&has); err != nil {
		return err
	}
	lists.vectors = lists.vectors || has
	entries, err := a.briefEntries(db)
	if err != nil {
		return err
	}
	others := map[string]*briefEntry{}
	for _, e := range entries {
		if e.priority == "critical" {
			lists.critical = append(lists.critical, e)
		} else {
			lists.others, others[e.id] = append(lists.others, e), e
		}
	}
	words, err := wordMatches(db, tokens, others)
	lists.words = append(lists.words, words...)
	return err
}

// best merges the word list and, with a vector of the words, the meaning list.
func (l *briefLists) best(vec []float32) []*briefEntry {
	// bm25 is lower for a better match.
	rankBrief(l.words, len(l.words), func(x, y *briefEntry) int { return cmp.Compare(x.word, y.word) })
	if vec != nil {
		var near []*briefEntry
		for _, e := range l.others {
			if e.vec != nil {
				e.near = dot(vec, e.vec)
				near = append(near, e)
			}
		}
		rankBrief(near, briefNear, func(x, y *briefEntry) int { return cmp.Compare(y.near, x.near) })
	}
	out := slices.DeleteFunc(l.others, func(e *briefEntry) bool { return e.score == 0 })
	slices.SortStableFunc(out, func(x, y *briefEntry) int {
		return cmp.Or(cmp.Compare(y.score, x.score), strings.Compare(y.changed, x.changed))
	})
	return out[:min(len(out), briefOther)]
}

const briefSQL = `SELECT id, kind, text, why, priority, trust, changed_at, ` + unreviewedCol + `, v.vec
	FROM entries e LEFT JOIN entry_vecs v ON v.entry_id = e.id AND v.model = ?
	WHERE status = 'active' AND hold = 0 ORDER BY num`

// briefEntries reads the active entries of a store file that are not held, in
// the order of num.
func (a *app) briefEntries(db *sql.DB) (out []*briefEntry, err error) {
	rows, err := db.Query(briefSQL, a.embedModel())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e := &briefEntry{}
		var vec []byte
		if err := rows.Scan(&e.id, &e.kind, &e.text, &e.why, &e.priority, &e.trust, &e.changed, &e.unreviewed, &vec); err != nil {
			return nil, err
		}
		e.vec = decodeVec(vec)
		out = append(out, e)
	}
	return out, rows.Err()
}

// wordMatches gives the candidates of one file that hold any of the tokens, with
// their bm25 value. A file with no word index has none.
func wordMatches(db *sql.DB, tokens []string, candidates map[string]*briefEntry) (out []*briefEntry, err error) {
	var made bool
	if err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE name = 'entries_fts')").Scan(&made); err != nil || !made {
		return nil, err
	}
	match := `"` + strings.Join(tokens, `" OR "`) + `"` // a token holds no quote
	rows, err := db.Query(`SELECT e.id, bm25(entries_fts) FROM entries_fts JOIN entries e ON e.rowid = entries_fts.rowid
		WHERE entries_fts MATCH ?`, match)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var value float64
		if err := rows.Scan(&id, &value); err != nil {
			return nil, err
		}
		if e := candidates[id]; e != nil {
			e.word = value
			out = append(out, e)
		}
	}
	return out, rows.Err()
}

// briefVec gives the vector of the words, or the reason word for why the meaning
// part is off. It makes at most one call.
func (a *app) briefVec(words string, vectors bool) (vec []float32, off string) {
	// As in pa recall: a config that cannot be read sends no text.
	if on, err := config.MeaningSearch(a.home); !errors.Is(err, fs.ErrNotExist) && (err != nil || !on) {
		return nil, "config_off"
	}
	if !vectors {
		return nil, "no_vectors"
	}
	got, err := a.requestVecs([]string{owner.Mask(words)}, queryTimeout)
	if err != nil {
		reason := embedReason(err)
		a.logEvent("embed_fail", map[string]any{"reason": reason})
		return nil, reason
	}
	return got[0], ""
}

// rankBrief adds to the first top entries of a list the score of their place
// (9.5). A newer entry comes first among equal ones.
func rankBrief(list []*briefEntry, top int, order func(x, y *briefEntry) int) {
	slices.SortStableFunc(list, func(x, y *briefEntry) int {
		return cmp.Or(order(x, y), strings.Compare(y.changed, x.changed))
	})
	for i, e := range list[:min(len(list), top)] {
		e.score += 1 / float64(rrfK+i+1)
	}
}

// briefText is the output of at most briefCap bytes, in whole lines: the mode
// line, the critical entries, then the others. When not all critical entries
// fit, a count of the rest ends it.
func briefText(mode string, critical, others []*briefEntry) string {
	lines, size := []string{mode}, len(mode)
	add := func(e *briefEntry) bool {
		line := fmt.Sprintf("- %s [%s] %s", e.id, e.kind, owner.Deliver(e.text))
		if why := owner.Deliver(e.why); why != "" {
			line += " | why: " + why
		}
		line += marks(e.startEntry) + "\n"
		if size+len(line) > briefCap {
			return false
		}
		lines, size = append(lines, line), size+len(line)
		return true
	}
	for i, e := range critical {
		if add(e) {
			continue
		}
		for left := len(critical) - i; ; left++ {
			count := fmt.Sprintf("[%d more critical entries: pa list --priority critical]\n", left)
			if size+len(count) <= briefCap || len(lines) == 1 {
				return strings.Join(lines, "") + count
			}
			size -= len(lines[len(lines)-1])
			lines = lines[:len(lines)-1]
		}
	}
	for _, e := range others {
		if !add(e) {
			break
		}
	}
	return strings.Join(lines, "")
}
