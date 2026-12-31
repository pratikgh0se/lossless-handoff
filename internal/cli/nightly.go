package cli

import (
	"flag"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// spoolLimit is the spool files one non-hook process replays (2.1).
const spoolLimit = 200

// markDays is how long a compact_marks row is kept (9.7 rule 2).
const markDays = 30

// skippedParts are the nightly parts (G.1) that this stage does not build.
var skippedParts = []string{"question_normalisation",
	"backup", "delivery_check", "view_refresh", "purges", "gate2_checker"}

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
	// After the replay, so that a mark that waited in the spool is purged too.
	if err := a.purgeMarks(); err != nil {
		return err
	}
	// After the replay, which can make provisional chains.
	if err := a.repairChains(); err != nil {
		return err
	}
	if err := a.missedDistill(); err != nil {
		return err
	}
	if err := a.deferredQuestions(); err != nil {
		return err
	}
	if err := a.syncMD(); err != nil {
		return err
	}
	if err := a.levelSweep(); err != nil {
		return err
	}
	// After the other parts, so that a long index run delays none of them.
	if err := a.indexCatchUp(); err != nil {
		return err
	}
	for _, part := range skippedParts {
		a.logEvent("nightly_part_skipped", map[string]any{"part": part})
	}
	return nil
}

// purgeMarks deletes the compact_marks rows that are more than markDays old. The
// stored time form sorts as text.
func (a *app) purgeMarks() error {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("DELETE FROM compact_marks WHERE ts < ?", a.now.AddDate(0, 0, -markDays).Format(logx.TimeFormat))
	return err
}
