package cli

import (
	"flag"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// spoolLimit is the spool files one non-hook process replays (2.1).
const spoolLimit = 200

// skippedParts are the nightly parts (G.1) that this stage does not build.
var skippedParts = []string{"chain_repair", "question_normalisation", "missed_distill_jobs", "index_catch_up",
	"deferred_questions", "backup", "delivery_check", "md_sync", "level_sweep", "view_refresh", "purges", "gate2_checker"}

func (a *app) nightly(args []string) error {
	flags := flag.NewFlagSet("nightly", flag.ContinueOnError)
	noBackup := flags.Bool("no-backup", false, "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	// Backups are not built, so a run that expects one is refused.
	if len(rest) > 0 || !*noBackup {
		return usageError("usage: pa nightly --no-backup")
	}
	if err := store.RecoverClaims(a.home, a.files, a.now, a.logEvent); err != nil {
		return err
	}
	if err := store.SweepClaimLocks(a.home); err != nil {
		return err
	}
	if err := store.ReplaySpool(a.home, spoolLimit, store.Wait, a.logEvent); err != nil {
		return err
	}
	for _, part := range skippedParts {
		a.logEvent("nightly_part_skipped", map[string]any{"part": part})
	}
	return nil
}
