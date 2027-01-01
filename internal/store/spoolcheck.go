package store

// The spool write contract: what replay accepts (contract N5, N6).

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
)

// spoolMax is the largest spool file that is read (N5 rule 1).
const spoolMax = 1 << 20

// SpoolIDMax is the longest id of a spooled key moment or guard block; the hook
// makes no such record with a longer one.
const SpoolIDMax = 200

// refused is a bad spool file; its text is the why of the spool_bad line (N6).
type refused string

func (r refused) Error() string { return "refused: " + string(r) }

const (
	tooBig       refused = "too_big"
	notJSON      refused = "not_json"
	badRecord    refused = "bad_record"
	receiptChain refused = "receipt_chain"
	receiptCycle refused = "receipt_cycle"
)

// readSpool reads a spool file and checks the shape of its records.
func readSpool(path string) ([]Record, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, badRecord
	}
	if info.Size() > spoolMax {
		return nil, tooBig
	}
	data, err := readLimited(path)
	if err != nil {
		return nil, err
	}
	if !json.Valid(data) {
		return nil, notJSON
	}
	var list []map[string]json.RawMessage
	if json.Unmarshal(data, &list) != nil || len(list) == 0 {
		return nil, badRecord
	}
	records := make([]Record, len(list))
	for i, item := range list {
		r := &records[i]
		if len(item) != 2 || json.Unmarshal(item["type"], &r.Type) != nil ||
			json.Unmarshal(item["payload"], &r.Payload) != nil || r.Payload == nil || spooled[r.Type].table == "" {
			return nil, badRecord
		}
	}
	return records, nil
}

// readLimited reads a spool file but not more than spoolMax bytes; a file that
// grew after the Lstat is too big.
func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		var data []byte
		if data, err = io.ReadAll(io.LimitReader(f, spoolMax+1)); err == nil {
			if len(data) > spoolMax {
				return nil, tooBig
			}
			return data, nil
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return nil, badRecord
}

// check holds one spooled record against the store, as the records before it
// in the same file have left it.
func check(tx *sql.Tx, r Record) error {
	p := r.Payload
	switch r.Type {
	case "compact_marks":
		return checkMarks(p)
	case "receipt":
		p = maps.Clone(p)
		delete(p, "deliveries")
	}
	if err := checkColumns(tx, spooled[r.Type].table, p); err != nil {
		return err
	}
	switch r.Type {
	case "session":
		return checkSession(tx, p)
	case "owner_input":
		return checkInput(tx, p)
	case "receipt":
		return checkReceipt(tx, p, r.Payload)
	case "key_moment":
		// No session is asked for: a subagent event of a chat with no row spools one.
		return checkBytes(p, map[string]int{"detail": 300, "sid": SpoolIDMax, "tool_use_id": SpoolIDMax})
	case "guard_block":
		if err := checkBytes(p, map[string]int{"guard": 24, "reason": 120, "shape": 120, "alternative": 120,
			"tool": 64, "sid": SpoolIDMax, "agent_id": SpoolIDMax, "tool_use_id": SpoolIDMax}); err != nil {
			return err
		}
		return bindBlock(tx, p)
	}
	return nil
}

// bindBlock gives a spooled block the primary project of its chat (8.1). The one of
// the payload can be forged, or older than a merge or a clear. The project of a
// provisional chat is itself only a guess from the spool, so its block keeps the
// one that the hook read (contract C1-F).
func bindBlock(tx *sql.Tx, p map[string]any) error {
	var chain string
	err := tx.QueryRow("SELECT chain FROM sessions WHERE sid = ?", p["sid"]).Scan(&chain)
	if errors.Is(err, sql.ErrNoRows) {
		return badRecord // a hook spools a block only for a session that it read
	}
	if err != nil {
		return err
	}
	if chain, err = MergedChain(tx, chain); err != nil {
		return err
	}
	var project int64
	err = tx.QueryRow(`SELECT p.project_id FROM chat_projects p JOIN chains c ON c.chain = p.chain
		WHERE p.chain = ? AND p.role = 'primary' AND c.provisional = 0`, chain).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil {
		p["project_id"] = project
	}
	return err
}

// checkSession holds a spooled session record against the sessions and chains
// that exist (N5 rule 4).
func checkSession(tx *sql.Tx, p map[string]any) error {
	var known bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM sessions WHERE sid = ?)", p["sid"]).Scan(&known); err != nil {
		return err
	}
	// A spool record never puts a new session into another chain.
	if !known && (p["chain"] != p["sid"] || p["pred_sid"] != nil) {
		return badRecord
	}
	if sid, _ := p["sid"].(string); !known && clearForm(sid) {
		// A clear chain <x>:<n> of another chat has that name.
		var taken bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM chains WHERE chain = ?)", p["sid"]).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return badRecord
		}
	}
	// The hook path writes only an absolute cwd; the upsert keeps it for a known sid.
	if cwd, _ := p["cwd"].(string); cwd != "" && !filepath.IsAbs(cwd) {
		return badRecord
	}
	return nil
}

// checkColumns holds a payload against the columns of its table.
func checkColumns(tx *sql.Tx, table string, p map[string]any) error {
	// A key column is required too, though SQLite lets a TEXT key be NULL.
	columns, err := Rows(tx, `SELECT name, type, "notnull" OR pk > 0 AS required, dflt_value IS NOT NULL AS defaulted
		FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	known := 0
	for _, c := range columns {
		name, required := c["name"].(string), c["required"] == int64(1)
		v, present := p[name]
		if !present {
			if required && c["defaulted"] != int64(1) {
				return badRecord
			}
			continue
		}
		known++
		var ok bool
		switch {
		case v == nil:
			ok = !required
		case c["type"] == "INTEGER":
			n, number := v.(float64)
			ok = number && n == math.Trunc(n) && math.Abs(n) <= 1<<53
		default:
			var s string
			s, ok = v.(string)
			switch name {
			case "ts", "started_at", "ended_at", "last_hook_at":
				t, err := time.Parse(logx.TimeFormat, s)
				ok = ok && err == nil && t.Format(logx.TimeFormat) == s
			}
		}
		if !ok {
			return badRecord
		}
	}
	if known != len(p) {
		return badRecord // a key that is no column
	}
	return nil
}

// checkInput keeps spooled owner words out of another session's chain.
func checkInput(tx *sql.Tx, p map[string]any) error {
	if p["kind"] != "typed" && p["kind"] != "popup" {
		return badRecord
	}
	if v, present := p["confirmed"]; present && v != float64(0) {
		return badRecord
	}
	// The scan confirms a typed row by its hash, so the hash is the one of its words.
	if p["kind"] == "typed" {
		words, _ := p["words"].(string)
		p["text_sha"] = TextSHA(words)
	}
	var chain string
	err := tx.QueryRow("SELECT chain FROM sessions WHERE sid = ?", p["sid"]).Scan(&chain)
	if errors.Is(err, sql.ErrNoRows) {
		return checkUnknownInput(tx, p)
	} else if err != nil {
		return err
	}
	return checkKnownInput(tx, p, chain)
}

// checkUnknownInput lets an unknown session have only its own chain, if no
// session is in it.
func checkUnknownInput(tx *sql.Tx, p map[string]any) error {
	var taken bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM sessions WHERE chain = ?)", p["sid"]).Scan(&taken); err != nil {
		return err
	}
	if taken || p["chain"] != p["sid"] {
		return badRecord
	}
	return nil
}

// checkKnownInput moves words spooled before a merge to the merged chain, and
// keeps words spooled before a clear with the old chat. chain is the chain of
// the session now.
func checkKnownInput(tx *sql.Tx, p map[string]any, chain string) error {
	// Words spooled before a merge go to the merged chain (N5 rule 5a).
	sid, _ := p["sid"].(string)
	old, _ := p["chain"].(string)
	target, err := MergedChain(tx, old)
	if err != nil {
		return err
	}
	present, err := MergedChain(tx, chain)
	if err != nil {
		return err
	}
	p["chain"] = target
	if target == present {
		return nil
	}
	if old == sid && clearNumber(chain, sid) > 1 {
		// A clear kept the sid, so words spooled after it are of the new chat.
		var after bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM chains WHERE chain = ? AND created_at <= ?)", chain, p["ts"]).Scan(&after); err != nil {
			return err
		}
		if after {
			p["chain"] = present
			return nil
		}
	}
	if old == sid {
		// A hook that could not read its session names the sid as the chain. If no
		// chain has that name, the words belong to the chain of the session.
		var own bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM chains WHERE chain = ?)", old).Scan(&own); err != nil {
			return err
		}
		if !own {
			p["chain"] = present
			return nil
		}
	}
	// Words spooled before a clear stay with the old chat.
	if k := clearNumber(old, sid); k == 0 || k >= clearNumber(chain, sid) {
		return badRecord
	}
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM chains WHERE chain = ?)", old).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return badRecord
	}
	return nil
}

// MergedChain follows merged_into from chain, at most 10 hops (N5 rule 5a).
func MergedChain(tx *sql.Tx, chain string) (string, error) {
	for hop := 0; ; hop++ {
		var into sql.NullString
		err := tx.QueryRow("SELECT merged_into FROM chains WHERE chain = ?", chain).Scan(&into)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !into.Valid {
			return chain, nil
		}
		if err != nil {
			return "", err
		}
		if hop == 10 {
			return "", badRecord
		}
		chain = into.String
	}
}

// clearForm is true for a sid of the form <x>:<n>, the name of a clear chain.
func clearForm(sid string) bool {
	i := strings.LastIndex(sid, ":")
	return i > 0 && clearNumber(sid, sid[:i]) > 0
}

// clearNumber is n of the chain <sid>:<n>, 1 for the chain sid and 0 for a
// chain of no clear of sid.
func clearNumber(chain, sid string) int {
	if chain == sid {
		return 1
	}
	rest, ok := strings.CutPrefix(chain, sid+":")
	if n, err := strconv.Atoi(rest); ok && err == nil && n > 1 && strconv.Itoa(n) == rest {
		return n
	}
	return 0
}

// checkReceipt holds a receipt to the cycle of its chain and its deliveries to
// the receipt. row is the payload without the deliveries.
func checkReceipt(tx *sql.Tx, row, payload map[string]any) error {
	var cycle int64
	err := tx.QueryRow("SELECT cycle FROM chains WHERE chain = ?", row["chain"]).Scan(&cycle)
	if errors.Is(err, sql.ErrNoRows) {
		return receiptChain
	}
	if err != nil {
		return err
	}
	if n, _ := row["cycle"].(float64); n < 1 || n > float64(cycle+1) {
		return receiptCycle
	}
	v, present := payload["deliveries"]
	if !present {
		return nil
	}
	list, ok := v.([]any)
	if !ok {
		return badRecord
	}
	for _, item := range list {
		d, ok := item.(map[string]any)
		if !ok {
			return badRecord
		}
		if err := checkColumns(tx, deliveries.table, d); err != nil {
			return err
		}
		if d["chain"] != row["chain"] || d["cycle"] != row["cycle"] || d["receipt"] != row["id"] || d["hook"] != row["hook"] {
			return receiptChain
		}
	}
	return nil
}

func checkBytes(p map[string]any, limits map[string]int) error {
	for name, limit := range limits {
		if s, _ := p[name].(string); len(s) > limit {
			return badRecord
		}
	}
	return nil
}

// checkMarks holds the compact_marks payload, which has its own keys (N5).
func checkMarks(p map[string]any) error {
	sid, _ := p["sid"].(string)
	ts, _ := p["ts"].(string)
	uuids, _ := p["uuids"].([]any)
	t, err := time.Parse(logx.TimeFormat, ts)
	if len(p) != 3 || sid == "" || err != nil || t.Format(logx.TimeFormat) != ts || len(uuids) < 1 || len(uuids) > 5000 {
		return badRecord
	}
	for _, u := range uuids {
		if s, _ := u.(string); len(s) < 1 || len(s) > 64 {
			return badRecord
		}
	}
	return nil
}

// constraint reports a row that a CHECK, a key or a foreign key turned down.
func constraint(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff == 19
}

// quarantine moves a bad spool file to spool/bad/, where nothing reads it, and
// logs it. Only the process that moves it logs (N6).
func quarantine(dir, name string, why refused, logEvent func(string, map[string]any)) {
	bad := filepath.Join(dir, "bad")
	to := filepath.Join(bad, name)
	err := os.MkdirAll(bad, 0o700)
	if err == nil {
		err = errors.Join(os.Chmod(bad, 0o700), os.Rename(filepath.Join(dir, name), to))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return // another process moved it
	}
	if err == nil {
		// Chmod follows a link, so only a plain file gets one.
		if info, statErr := os.Lstat(to); statErr == nil && info.Mode().IsRegular() {
			err = os.Chmod(to, 0o600)
		}
		logEvent("spool_bad", map[string]any{"file": name, "why": string(why)})
		logEvent("error", map[string]any{"message": "spool " + name + ": " + why.Error()})
	}
	if err != nil {
		logEvent("error", map[string]any{"message": "spool " + name + ": " + err.Error()})
	}
}
