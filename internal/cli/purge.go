package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// purgeAnswer is the question of op with a `Proceed` answer that is not old and
// not used, or "".
func (a *app) purgeAnswer(op string) (string, error) {
	rows, err := query(store.Path(a.home, "common"), `SELECT id FROM questions q
		WHERE reasons = '["operation"]' AND op = ? AND status = 'answered' AND answer = ? AND answered_at > ?
		AND NOT EXISTS (SELECT 1 FROM consumed c WHERE c.source_id = q.answer_source AND c.command = 'op'
			AND c.target = q.op)
		ORDER BY answered_at DESC LIMIT 1`, op, proceed, a.now.Add(-confirmFor).Format(logx.TimeFormat))
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rowText(rows[0])("id"), nil
}

// purgeStores moves each night set to backups/purged-<ts>/ and then deletes the
// store files. It follows no link: a linked folder stops it before any change.
func (a *app) purgeStores() error {
	stores, backups := filepath.Join(a.home, "stores"), filepath.Join(a.home, "backups")
	if err := os.MkdirAll(backups, 0o700); err != nil {
		return err
	}
	for _, dir := range []string{stores, backups} {
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("purge: %s is not a folder, nothing is deleted", dir)
		}
	}
	unlock, err := paths.Lock(backups) // no night backup at the same time
	if err != nil {
		return err
	}
	defer unlock()
	if err := a.moveNightSets(backups); err != nil {
		return err
	}
	entries, err := os.ReadDir(stores)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := strings.TrimSuffix(strings.TrimSuffix(e.Name(), "-wal"), "-shm")
		if !e.Type().IsRegular() || filepath.Ext(name) != ".db" {
			continue
		}
		if err := os.Remove(filepath.Join(stores, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) moveNightSets(dir string) error {
	sets, err := nightSets(dir)
	if err != nil || len(sets) == 0 {
		return err
	}
	to := filepath.Join(dir, "purged-"+a.now.Format("20060102T150405Z"))
	if err := os.Mkdir(to, 0o700); err != nil {
		return err
	}
	for _, name := range sets {
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(to, name)); err != nil {
			return err
		}
	}
	return nil
}
