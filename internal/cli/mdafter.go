package cli

import (
	"slices"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// syncsAfter reports a write command, which runs md sync before it returns
// (10.4). A new write command goes here. pa nightly syncs every file itself.
func syncsAfter(args []string) bool {
	switch args[0] {
	case "save", "answer":
		return true
	case "handoff":
		return len(args) > 1 && args[1] != "prompt" && args[1] != "list"
	}
	return false
}

// syncChanged runs md sync for each file that lacks a change of its store. A
// failure is logged only: the command has its result already.
func (a *app) syncChanged() {
	// The command can have made a store file.
	files, err := store.Files(a.home, a.logEvent)
	if err == nil {
		a.files = files
		err = a.syncFiles(a.stale)
	}
	if err != nil {
		a.logEvent("error", map[string]any{"message": "md sync: " + err.Error()})
	}
}

// stale reports a store file with an entry that changed at or after the last
// sync of its md file, or in this run. A project with no md_files row and no
// change in this run waits for pa nightly.
func (a *app) stale(t mdTarget) (bool, error) {
	path := store.Path(a.home, t.key)
	if !slices.Contains(a.files, path) {
		return false, nil
	}
	changed, err := a.readQuery(path, "SELECT COALESCE(MAX(changed_at), '') AS at FROM entries")
	if err != nil {
		return false, err
	}
	synced, err := a.readQuery(store.Path(a.home, "common"), "SELECT synced_at FROM md_files WHERE path = ?", t.path)
	if err != nil {
		return false, err
	}
	since := a.now.Format(logx.TimeFormat)
	if len(synced) > 0 {
		since = min(since, rowText(synced[0])("synced_at"))
	}
	return rowText(changed[0])("at") >= since, nil
}
