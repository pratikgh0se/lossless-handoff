package cli

// pa recall: the word search of the chats of one project (LLD 9.2, G.1).

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	recallMax = 50     // --limit
	recallCap = 12_000 // bytes of the output
	recallCut = "[output cut at 12,000 bytes; narrow the search]\n"

	recallUsage = usageError(`usage: pa recall "<words>" ["<words>" …] [--limit 1..50] [--mode hybrid|word|meaning] [--project P]`)
)

// recallArgs is a parsed pa recall command.
type recallArgs struct {
	queries       []recall.Query
	project, mode string
	limit         int
}

func parseRecall(args []string) (r recallArgs, err error) {
	flags := flag.NewFlagSet("recall", flag.ContinueOnError)
	flags.StringVar(&r.project, "project", "", "")
	flags.StringVar(&r.mode, "mode", "hybrid", "")
	flags.IntVar(&r.limit, "limit", 20, "")
	patterns, err := parse(flags, args)
	if err != nil || len(patterns) == 0 || r.limit < 1 || r.limit > recallMax ||
		!slices.Contains([]string{"hybrid", "word", "meaning"}, r.mode) {
		return r, recallUsage
	}
	for _, p := range patterns {
		q, ok := recall.ParseQuery(p)
		if !ok {
			return r, recallUsage
		}
		r.queries = append(r.queries, q)
	}
	return r, nil
}

func (a *app) recall(args []string) error {
	r, err := parseRecall(args)
	if err != nil {
		return err
	}
	_, key, err := a.context(r.project)
	if err != nil {
		return err
	}
	db, err := store.OpenRead(filepath.Join(a.home, "recall", key+".db"))
	if err != nil {
		return err
	}
	defer db.Close()
	hits, err := recall.Search(db, r.queries, r.limit)
	if err != nil {
		return err
	}
	return a.printHits(hits, r.mode)
}

func (a *app) printHits(hits []recall.Hit, mode string) error {
	if len(hits) == 0 {
		_, err := fmt.Fprintln(a.stdout, "0 hits")
		return err
	}
	loc, err := zone()
	if err != nil {
		return err
	}
	// No meaning search yet: the reason is the mode, or the missing vectors.
	off := "no_vectors"
	if mode == "word" {
		off = "mode_word"
	}
	lines := []string{"mode: word only (meaning off: " + off + ")\n"}
	for _, h := range hits {
		at := "0000-00-00 00:00"
		if ts, err := time.Parse(time.RFC3339Nano, h.TS); err == nil {
			at = ts.In(loc).Format("2006-01-02 15:04")
		}
		lines = append(lines, fmt.Sprintf("%s %s %s [word]: %s\n", h.ID, at, h.Role, h.Snippet))
	}
	_, err = fmt.Fprint(a.stdout, capLines(lines, recallCap, recallCut))
	return err
}

// zone is the time zone of PA_TZ (default: the system zone), as in capState.
func zone() (*time.Location, error) {
	if tz := os.Getenv("PA_TZ"); tz != "" {
		return time.LoadLocation(tz)
	}
	return time.Local, nil
}

// capLines joins lines. When they are over max bytes, it keeps the whole lines
// that fit with the mark, and ends with the mark.
func capLines(lines []string, max int, mark string) string {
	all := strings.Join(lines, "")
	if len(all) <= max {
		return all
	}
	// The last line feed that leaves room for the mark.
	return all[:strings.LastIndexByte(all[:max-len(mark)], '\n')+1] + mark
}
