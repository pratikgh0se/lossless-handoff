package cli

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// spoolLimit is the spool files one non-hook process replays (2.1).
const spoolLimit = 200

// purgeDays is how long the words of an owner input and a compact_marks row are
// kept (G.1, 9.7 rule 2). Words that the distiller has not read stay up to
// unreadDays.
const (
	purgeDays  = 30
	unreadDays = 90
)

type nightStep struct {
	name string
	run  func() error
}

// nightly runs each step, also after a step with an error. It logs each error
// and returns all of them.
func (a *app) nightly(args []string) error {
	flags := flag.NewFlagSet("nightly", flag.ContinueOnError)
	noBackup := flags.Bool("no-backup", false, "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError("usage: pa nightly [--no-backup]")
	}
	backedUp := false // a complete set of this run; only then the purges run
	var failed []error
	for _, step := range a.nightSteps(!*noBackup, &backedUp) {
		if err := step.run(); err != nil {
			a.logEvent("error", map[string]any{"step": step.name, "message": err.Error()})
			failed = append(failed, fmt.Errorf("%s: %w", step.name, err))
		}
	}
	var skipped []string
	if *noBackup {
		skipped = append(skipped, "backup")
	}
	if !backedUp {
		skipped = append(skipped, "purges")
	}
	for _, part := range skipped {
		a.logEvent("nightly_part_skipped", map[string]any{"part": part})
	}
	return errors.Join(failed...)
}

// nightSteps are the steps of G.1 in their order. The backup step sets
// backedUp.
func (a *app) nightSteps(backup bool, backedUp *bool) []nightStep {
	return []nightStep{
		{"claim_recovery", a.recoverClaims},
		{"claim_locks", func() error { return errors.Join(store.SweepClaimLocks(a.home), a.sweepSpoolTemps()) }},
		{"spool_replay", func() error { return store.ReplaySpool(a.home, spoolLimit, store.Wait, a.logEvent) }},
		// After the replay, which can make provisional chains.
		{"chain_repair", a.repairChains},
		{"question_normalisation", a.cleanQuestions},
		{"missed_distill", a.missedDistill},
		{"deferred_questions", a.deferredQuestions},
		{"backup", func() (err error) {
			if backup {
				*backedUp, err = a.backupStores()
			}
			return err
		}},
		// After the replay, so that a receipt that waited in the spool is checked too.
		{"delivery_check", a.deliveryCheck},
		{"md_sync", a.syncMD},
		{"level_sweep", a.levelSweep},
		// After the steps that change entries, so that a view holds their result.
		{"view_refresh", a.writeViews},
		// After the replay, so that a record that waited in the spool is purged too.
		{"purges", func() error {
			if !*backedUp {
				return nil
			}
			return a.purge()
		}},
		// After the other parts, so that a long index run delays none of them.
		{"index_catch_up", a.indexCatchUp},
		{"gate2_checker", a.startChecker},
	}
}

// sweepSpoolTemps deletes the spool temp files of hooks that died, when they are
// older than 24 hours: one can hold words of the owner past their purge. A link
// is neither followed nor deleted. The brief marks of tmp/brief stay (9.8).
func (a *app) sweepSpoolTemps() error {
	tmp := filepath.Join(a.home, "tmp")
	if info, err := os.Lstat(tmp); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return nil // a linked folder can hold files of others
	}
	entries, err := os.ReadDir(tmp)
	failed := []error{err}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), "spool-") {
			continue
		}
		info, err := e.Info()
		if err == nil && a.now.Sub(info.ModTime()) > 24*time.Hour {
			err = os.Remove(filepath.Join(tmp, e.Name()))
		}
		if !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// purge empties the words of the owner inputs that are more than purgeDays old
// and deletes the compact_marks rows of that age. The words of a chat with an
// unread transcript stay up to unreadDays. The stored time form sorts as text.
func (a *app) purge() error {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	unread, gone, err := unreadChains(db)
	if err != nil {
		return err
	}
	limit := a.now.AddDate(0, 0, -purgeDays).Format(logx.TimeFormat)
	last := a.now.AddDate(0, 0, -unreadDays).Format(logx.TimeFormat)
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	missed, err := emptyWords(tx, limit, last, unread, gone)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM compact_marks WHERE ts < ?", limit); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if missed > 0 {
		a.logEvent("owner_words_unread", map[string]any{"rows": missed})
	}
	return nil
}

// emptyWords empties the words older than limit, but those of an unread chain
// only when they are older than last. missed counts the emptied words that the
// distiller perhaps did not read.
func emptyWords(tx *sql.Tx, limit, last string, unread, gone map[string]bool) (missed int, err error) {
	rows, err := store.Rows(tx, "SELECT source_id, chain, ts FROM owner_inputs WHERE ts < ? AND words <> ''", limit)
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		text := rowText(row)
		chain := text("chain")
		if unread[chain] && text("ts") >= last {
			continue
		}
		if _, err := tx.Exec("UPDATE owner_inputs SET words = '' WHERE source_id = ?", text("source_id")); err != nil {
			return 0, err
		}
		if unread[chain] || gone[chain] {
			missed++
		}
	}
	return missed, nil
}

// unreadChains looks at the transcript of each interactive session. unread are
// the chains with closeBytes or more after distill_off, gone the chains with a
// transcript that is not there. A transcript that cannot be looked at counts as
// unread, so that its words are not emptied early.
func unreadChains(db *sql.DB) (unread, gone map[string]bool, err error) {
	rows, err := store.Rows(db, "SELECT chain, transcript, distill_off FROM sessions WHERE interactive = 1")
	if err != nil {
		return nil, nil, err
	}
	unread, gone = map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		text := rowText(row)
		off, _ := row["distill_off"].(int64)
		info, err := os.Stat(text("transcript"))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			gone[text("chain")] = true
		case err != nil || info.Size()-off >= closeBytes:
			unread[text("chain")] = true
		}
	}
	return unread, gone, nil
}
