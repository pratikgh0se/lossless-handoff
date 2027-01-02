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
// out, and returns how many 0.25 entries went back. install.json is a file that
// another program can change, so an entry that the switch cannot have recorded
// refuses install_record_mismatch.
func (a *app) putBack(text string, rec *installRec) (after string, added int, err error) {
	if !rec.switched() {
		return text, 0, nil
	}
	tree, err := parseOrdered([]byte(text))
	if err != nil {
		return "", 0, err
	}
	root := tree.(*omap) // removeHooks made the text of an object
	old, ok := recordedEntries(rec.Old)
	if !ok {
		return "", 0, a.refuse("install_record_mismatch", map[string]any{"fields": []string{"old_entries"}})
	}
	restoreStatusLine(root, rec)
	if added, err = restoreEntries(root, old); err != nil {
		return "", 0, err
	}
	return canonical(root), added, nil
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
		if err != nil || !isObject || e.Event == "" {
			return nil, false
		}
		if command, _ := handler.vals["command"].(string); !isOldHook(command) {
			return nil, false
		}
	}
	return old, true
}

// restoreStatusLine puts the status line of before the switch in place of the
// pa one (11.3); another present line stays. The pa line goes when there was none
// before, or when the record holds no JSON value.
func restoreStatusLine(root *omap, rec *installRec) {
	line, isObject := root.vals["statusLine"].(*omap)
	if !isObject || line.vals["command"] != rec.Pa+" statusline" {
		return
	}
	var before string // the bytes of the whole value, null when there was none
	if json.Unmarshal(rec.LineBefore, &before) == nil && json.Valid([]byte(before)) {
		// canonical writes a Number as it is, so the value keeps its own bytes.
		root.set("statusLine", json.Number(strings.TrimSpace(before)))
		return
	}
	root.delete("statusLine")
}

// restoreEntries adds each entry of old under its event and matcher, if it is not
// there, and returns how many it added.
func restoreEntries(root *omap, old []oldEntry) (added int, err error) {
	if len(old) == 0 {
		return 0, nil
	}
	hooks := newOmap()
	if v, found := root.get("hooks"); !found {
		root.set("hooks", hooks)
	} else if h, ok := v.(*omap); ok {
		hooks = h
	} else {
		return 0, errors.New("settings.json: hooks is not an object")
	}
	for _, e := range old {
		list := []any{}
		if v, found := hooks.get(e.Event); found {
			var ok bool
			if list, ok = v.([]any); !ok {
				return 0, fmt.Errorf("settings.json: hooks.%s is not a list", e.Event)
			}
		}
		handler, err := parseOrdered(e.Handler)
		if err != nil {
			return 0, err
		}
		list, isNew := addHandler(list, e.Matcher, handler.(*omap))
		hooks.set(e.Event, list)
		if isNew {
			added++
		}
	}
	return added, nil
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
