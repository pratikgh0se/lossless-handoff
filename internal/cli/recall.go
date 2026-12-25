package cli

// pa recall: the word search of the chats of one project (LLD 9.2, G.1).

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	recallMax = 50     // --limit
	recallCap = 12_000 // bytes of the output
	recallCut = "[output cut at 12,000 bytes; narrow the search]\n"

	recallUsage = usageError(`usage: pa recall "<words>" ["<words>" …] [--limit 1..50] [--mode hybrid|word|meaning] [--project P]`)
)

// errNotBuilt means the index of the project was not built in time (G.1).
var errNotBuilt = errors.New("index_not_built")

// recallNotes is where the notes beside the hits go.
var recallNotes io.Writer = os.Stderr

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
	common, project, db, err := a.searched(r.project)
	if err != nil {
		return err
	}
	defer common.Close()
	defer db.Close()
	// Read before the search: a job that ends during it may add rows too late.
	var building bool
	if err := common.QueryRow(`SELECT EXISTS (SELECT 1 FROM jobs j, json_each(j.trigger) t WHERE `+indexWaits+`
		AND t.value = 'continue')`, project).Scan(&building); err != nil {
		return err
	}
	chats, err := projectChats(common, project)
	if err != nil {
		return err
	}
	hits, err := recall.Search(db, r.queries, r.limit, chats)
	if err != nil {
		return err
	}
	if building {
		fmt.Fprintln(recallNotes, "note: the index of this project is still being built")
	}
	return a.printHits(hits, r.mode)
}

// searched opens what a search reads: the common file, and the index file of the
// project of the context. The caller closes both.
func (a *app) searched(flagged string) (common *sql.DB, project int64, index *sql.DB, err error) {
	_, key, err := a.context(flagged)
	if err != nil {
		return nil, 0, nil, err
	}
	if common, err = store.OpenRead(store.Path(a.home, "common")); err != nil {
		return nil, 0, nil, err
	}
	err = common.QueryRow("SELECT id FROM projects WHERE project_key = ?", key).Scan(&project)
	if err == nil && project == 1 { // the common file: it has no chat
		err = usageError("no_project: " + flagged)
	}
	if err == nil {
		index, err = a.openIndex(common, project, key)
	}
	if err != nil {
		common.Close()
		return nil, 0, nil, err
	}
	return common, project, index, nil
}

// indexWaits is true of a jobs row j that is an index job of project ?1 that has
// not ended.
const indexWaits = `j.type = 'index_words' AND j.status IN ('queued', 'running') AND j.project_id IS ?1 AND j.sid IS NULL`

// openIndex opens the index file of a project. When there is none, it queues the
// job that builds it, starts a drain and waits.
func (a *app) openIndex(common *sql.DB, project int64, key string) (*sql.DB, error) {
	path := filepath.Join(a.home, "recall", key+".db")
	db, err := openMade(path)
	if db != nil || err != nil {
		return db, err
	}
	if err := a.queueRecall(project); err != nil {
		return nil, err
	}
	for end := time.Now().Add(a.recallWait()); ; time.Sleep(100 * time.Millisecond) {
		var waits bool
		if err := common.QueryRow("SELECT EXISTS (SELECT 1 FROM jobs j WHERE "+indexWaits+")", project).Scan(&waits); err != nil {
			return nil, err
		}
		if !waits {
			if db, err := openMade(path); db != nil || err != nil {
				return db, err
			}
		}
		if !time.Now().Before(end) {
			return nil, errNotBuilt
		}
	}
}

// openMade opens the index file at path, or gives nil when it is missing or its
// job has not made the tables yet.
func openMade(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	db, err := store.OpenRead(path)
	if err != nil {
		return nil, err
	}
	var made bool
	err = db.QueryRow("SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE name = 'meta')").Scan(&made)
	if err != nil || !made {
		db.Close()
		return nil, err
	}
	return db, nil
}

// queueRecall queues the index job of the project and starts a drain.
func (a *app) queueRecall(project int64) error {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, drops, err := queueIndex(tx, project, "recall", a.now)
	if err := errors.Join(err, tx.Commit()); err != nil {
		return err
	}
	a.logDrops("", drops)
	a.spawnDrain(db)
	return nil
}

// recallWait is how long a search waits for a missing index. PA_RECALL_WAIT_S
// sets the seconds in a test, so it counts only under a scratch root.
func (a *app) recallWait() time.Duration {
	if s, err := strconv.Atoi(os.Getenv("PA_RECALL_WAIT_S")); err == nil && s >= 1 && paths.Scratch(a.home) {
		return time.Duration(s) * time.Second
	}
	return 30 * time.Second
}

// projectChats reads what the search of a project needs to know about its chats.
func projectChats(common *sql.DB, project int64) (chats recall.Chats, err error) {
	chats = recall.Chats{Declined: map[string]bool{}, Started: map[string]string{}, Chain: map[string]string{}}
	// A row with no start is a declined chain; sessions.started_at is never empty.
	rows, err := common.Query(`SELECT '', chain, '' FROM chat_projects WHERE project_id = ? AND role = 'declined'
		UNION ALL SELECT sid, chain, started_at FROM sessions`, project)
	if err != nil {
		return chats, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid, chain, started string
		if err := rows.Scan(&sid, &chain, &started); err != nil {
			return chats, err
		}
		if started == "" {
			chats.Declined[chain] = true
		} else {
			chats.Started[sid], chats.Chain[sid] = started, chain
		}
	}
	return chats, rows.Err()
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
		lines = append(lines, fmt.Sprintf("%s %s %s [word]: %s\n", h.ID, stamp(h.TS, loc), h.Role, h.Snippet))
	}
	_, err = fmt.Fprint(a.stdout, capLines(lines, recallCap, recallCut))
	return err
}

// stamp is the time of a message in a hit or heading line.
func stamp(ts string, loc *time.Location) string {
	at, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return "0000-00-00 00:00"
	}
	return at.In(loc).Format("2006-01-02 15:04")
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
