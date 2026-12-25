package cli

// pa recall: the word search of the chats of one project (LLD 9.2, G.1).

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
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

func (a *app) recall(args []string) error {
	flags := flag.NewFlagSet("recall", flag.ContinueOnError)
	project := flags.String("project", "", "")
	mode := flags.String("mode", "hybrid", "")
	limit := flags.Int("limit", 20, "")
	patterns, err := parse(flags, args)
	if err != nil || len(patterns) == 0 || *limit < 1 || *limit > recallMax ||
		*mode != "hybrid" && *mode != "word" && *mode != "meaning" {
		return recallUsage
	}
	queries := make([]recall.Query, len(patterns))
	for i, p := range patterns {
		var ok bool
		if queries[i], ok = recall.ParseQuery(p); !ok {
			return recallUsage
		}
	}
	_, key, err := a.context(*project)
	if err != nil {
		return err
	}
	loc, err := zone()
	if err != nil {
		return err
	}
	db, err := store.OpenRead(filepath.Join(a.home, "recall", key+".db"))
	if err != nil {
		return err
	}
	defer db.Close()
	hits, err := recall.Search(db, queries, *limit)
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		_, err = fmt.Fprintln(a.stdout, "0 hits")
		return err
	}
	// No meaning search yet: the reason is the mode, or the missing vectors.
	off := "no_vectors"
	if *mode == "word" {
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
