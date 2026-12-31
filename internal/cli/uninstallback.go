package cli

// The way back of `pa uninstall` after a switch (LLD 15.2): the recorded 0.25
// entries and the status line of before go into the new text of settings.json,
// so that one write takes the pa hooks out and puts 0.25 back.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

// What happened to the status line.
const (
	lineLeft     = "left"     // not the pa one, or no switch: not touched
	lineRestored = "restored" // the value of before the switch is back
	lineRemoved  = "removed"  // there was none before the switch
)

// hookEvents are the events that a recorded 0.25 entry can have.
var hookEvents = []string{"Notification", "PermissionDenied", "PermissionRequest", "PostCompact", "PostToolBatch",
	"PostToolUse", "PostToolUseFailure", "PreCompact", "PreToolUse", "SessionEnd", "SessionStart", "Setup", "Stop",
	"StopFailure", "SubagentStart", "SubagentStop", "UserPromptSubmit"}

// wayBack is what the way back did.
type wayBack struct {
	restored, kept []oldEntry // the 0.25 entries that went back, and that were there
	statusLine     string
}

// switched reports a record of a switch that got to its step (d).
func (r *installRec) switched() bool { return r.State == "switching" || r.State == "live" }

// lockSwitch takes the lock of the switch, so that no switch runs at the same time.
func (a *app) lockSwitch() (func(), error) {
	dir := filepath.Join(a.home, "migrate")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return paths.Lock(dir)
}

// putBack adds to text, the settings without the pa hooks, what the switch took
// out. install.json is a file that another program can change, so a value that
// the switch cannot have recorded refuses install_record_mismatch.
func (a *app) putBack(text string, rec *installRec) (string, wayBack, error) {
	back := wayBack{restored: []oldEntry{}, kept: []oldEntry{}, statusLine: lineLeft}
	if !rec.switched() {
		return text, back, nil
	}
	tree, err := parseOrdered([]byte(text))
	if err != nil {
		return "", back, err
	}
	root := tree.(*omap) // removeHooks made the text of an object
	old, ok := recordedEntries(rec.Old)
	if !ok {
		return "", back, a.refuse("install_record_mismatch", map[string]any{"fields": []string{"old_entries"}})
	}
	back.statusLine = restoreStatusLine(root, rec)
	if err := back.restore(root, old); err != nil {
		return "", back, err
	}
	return canonical(root), back, nil
}

// recordedEntries reads old_entries. ok is false for an entry that the switch
// cannot have recorded.
func recordedEntries(raw json.RawMessage) (old []oldEntry, ok bool) {
	if len(raw) > 0 && json.Unmarshal(raw, &old) != nil {
		return nil, false
	}
	for _, e := range old {
		if _, isText := e.Matcher.(string); !isText && e.Matcher != nil {
			return nil, false
		}
		v, err := parseOrdered(e.Handler)
		handler, isObject := v.(*omap)
		if err != nil || !isObject || !slices.Contains(hookEvents, e.Event) {
			return nil, false
		}
		if command, _ := handler.vals["command"].(string); !isOldHook(command) {
			return nil, false
		}
	}
	return old, true
}

// restoreStatusLine puts the status line of before the switch in place of the
// pa one. The switch writes the pa one only when there is none or when it is
// there already. With another value of before, the owner took a foreign line out
// between steps (d) and (f), or the record is forged: the pa line goes, and
// nothing comes back.
func restoreStatusLine(root *omap, rec *installRec) string {
	command := rec.Pa + " statusline"
	if line, isObject := root.vals["statusLine"].(*omap); !isObject || line.vals["command"] != command {
		return lineLeft
	}
	var before string // the bytes of the whole value, null when there was none
	if json.Unmarshal(rec.LineBefore, &before) == nil {
		v, err := parseOrdered([]byte(before))
		if line, isObject := v.(*omap); err == nil && isObject && line.vals["command"] == command {
			// canonical writes a Number as it is, so the value keeps its own bytes.
			root.set("statusLine", json.Number(strings.TrimSpace(before)))
			return lineRestored
		}
	}
	root.delete("statusLine")
	return lineRemoved
}

// restore adds each entry of old under its event and matcher, if it is not there.
func (b *wayBack) restore(root *omap, old []oldEntry) error {
	if len(old) == 0 {
		return nil
	}
	hooks := newOmap()
	if v, found := root.get("hooks"); !found {
		root.set("hooks", hooks)
	} else if h, ok := v.(*omap); ok {
		hooks = h
	} else {
		return errors.New("settings.json: hooks is not an object")
	}
	for _, e := range old {
		list := []any{}
		if v, found := hooks.get(e.Event); found {
			var ok bool
			if list, ok = v.([]any); !ok {
				return fmt.Errorf("settings.json: hooks.%s is not a list", e.Event)
			}
		}
		handler, err := parseOrdered(e.Handler)
		if err != nil {
			return err
		}
		list, added := addHandler(list, e.Matcher, handler.(*omap))
		hooks.set(e.Event, list)
		if added {
			b.restored = append(b.restored, e)
		} else {
			b.kept = append(b.kept, e)
		}
	}
	return nil
}

// addHandler puts handler into the first group of list with this matcher, else
// into a new group. It adds nothing if such a group has its command.
func addHandler(list []any, matcher any, handler *omap) ([]any, bool) {
	sameCommand := func(v any) bool {
		h, ok := v.(*omap)
		return ok && h.vals["command"] == handler.vals["command"]
	}
	var into *omap
	for _, v := range list {
		group, ok := v.(*omap)
		if !ok || group.vals["matcher"] != matcher {
			continue
		}
		handlers, ok := group.vals["hooks"].([]any)
		if !ok {
			continue
		}
		if slices.ContainsFunc(handlers, sameCommand) {
			return list, false
		}
		if into == nil {
			into = group
		}
	}
	if into != nil {
		into.set("hooks", append(into.vals["hooks"].([]any), handler))
		return list, true
	}
	group := newOmap()
	if matcher != nil {
		group.set("matcher", matcher)
	}
	group.set("hooks", []any{handler})
	return append(list, group), true
}

// losesOld reports a backup with no 0.25 entry after a switch that recorded
// some: a restore of it would leave no memory system.
func losesOld(rec *installRec, backup []byte) bool {
	var old []any
	if !rec.switched() || json.Unmarshal(rec.Old, &old) != nil || len(old) == 0 {
		return false
	}
	p, err := switchSettings(backup, "")
	return err != nil || len(p.removed) == 0
}
