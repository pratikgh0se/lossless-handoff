package cli

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// spoolLimit is the spool files one non-hook process replays (2.1).
const spoolLimit = 200

// purgeDays is how long the words of an owner input and a compact_marks row are
// kept (G.1, 9.7 rule 2).
const purgeDays = 30

// skippedParts are the nightly parts (G.1) that this stage does not build.
var skippedParts = []string{"question_normalisation", "delivery_check", "view_refresh", "gate2_checker"}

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
	skipped := skippedParts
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

// nightSteps are the built steps of G.1 in their order. The backup step sets
// backedUp.
func (a *app) nightSteps(backup bool, backedUp *bool) []nightStep {
	return []nightStep{
		{"claim_recovery", a.recoverClaims},
		{"claim_locks", func() error { return errors.Join(store.SweepClaimLocks(a.home), a.sweepLeftovers()) }},
		{"spool_replay", func() error { return store.ReplaySpool(a.home, spoolLimit, store.Wait, a.logEvent) }},
		// After the replay, which can make provisional chains.
		{"chain_repair", a.repairChains},
		{"missed_distill", a.missedDistill},
		{"deferred_questions", a.deferredQuestions},
		{"backup", func() (err error) {
			if backup {
				*backedUp, err = a.backupStores()
			}
			return err
		}},
		{"md_sync", a.syncMD},
		{"level_sweep", a.levelSweep},
		// After the replay, so that a record that waited in the spool is purged too.
		{"purges", func() error {
			if !*backedUp {
				return nil
			}
			return a.purge()
		}},
		// After the other parts, so that a long index run delays none of them.
		{"index_catch_up", a.indexCatchUp},
	}
}

// briefMark is the name of a mark of the brief check (9.8).
var briefMark = regexp.MustCompile(`-[0-9a-f]{64}$`)

// sweepLeftovers removes the spool temp files of runs that died and the brief
// marks, each older than 24 hours. A link is neither followed nor removed.
func (a *app) sweepLeftovers() error {
	tmp := filepath.Join(a.home, "tmp")
	var failed []error
	for _, s := range []struct {
		dir   string
		match func(string) bool
	}{
		{tmp, func(name string) bool { return strings.HasPrefix(name, "spool-") }},
		{filepath.Join(tmp, "brief"), briefMark.MatchString},
	} {
		info, err := os.Lstat(s.dir)
		if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(s.dir)
		failed = append(failed, err)
		for _, e := range entries {
			if !e.Type().IsRegular() || !s.match(e.Name()) {
				continue
			}
			info, err := e.Info()
			if err == nil && a.now.Sub(info.ModTime()) > 24*time.Hour {
				err = os.Remove(filepath.Join(s.dir, e.Name()))
			}
			if !errors.Is(err, fs.ErrNotExist) {
				failed = append(failed, err)
			}
		}
	}
	return errors.Join(failed...)
}

// purge empties the words of the owner inputs and deletes the compact_marks rows
// that are more than purgeDays old. The stored time form sorts as text.
func (a *app) purge() error {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	limit := a.now.AddDate(0, 0, -purgeDays).Format(logx.TimeFormat)
	if _, err := db.Exec("UPDATE owner_inputs SET words = '' WHERE ts < ? AND words <> ''", limit); err != nil {
		return err
	}
	_, err = db.Exec("DELETE FROM compact_marks WHERE ts < ?", limit)
	return err
}
