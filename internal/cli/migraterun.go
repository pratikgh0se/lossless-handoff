package cli

import (
	"archive/tar"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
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
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// refuse prints a refused object (P1) with the extra keys of the reason.
func (a *app) refuse(reason string, extra map[string]any) error {
	out := map[string]any{"status": "refused", "reason": reason}
	for k, v := range extra {
		out[k] = v
	}
	if err := a.printJSON(out); err != nil {
		return err
	}
	return errRefused
}

// within reports path equal to dir or inside it.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// migrateRun is `pa migrate run --plan <sha>`: the guard of P7 and the backups
// of P8, then the import of P11 to P14.
func (a *app) migrateRun(sha, fromFlag string) error {
	p, from, err := a.runGuards(sha, fromFlag)
	if err != nil {
		return err
	}
	backups, err := a.runBackups(filepath.Dir(from))
	if err != nil {
		return err
	}
	results, err := a.importAll(p, from)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(results, func(r ledgerResult) bool { return r.Status == "imported" }) {
		if err := a.setMigrateDone(); err != nil {
			return err
		}
	}
	if err := a.finishRun(sha, from, backups, results); err != nil {
		return err
	}
	return a.printJSON(map[string]any{"status": "applied", "plan": sha, "backup": backups, "ledgers": results})
}

// runGuards runs the checks of P7 in order: no_plan, bad_from, plan_stale,
// then the ledger checks of planGuards. A refusal writes nothing.
func (a *app) runGuards(sha, fromFlag string) (plan, string, error) {
	var p plan
	data, err := os.ReadFile(filepath.Join(a.home, "migrate", "plan.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return p, "", a.refuse("no_plan", nil)
	} else if err != nil {
		return p, "", err
	}
	from, err := resolveFrom(fromFlag)
	if err != nil {
		return p, "", err
	}
	bad, err := a.badFrom(filepath.Dir(from))
	if err != nil {
		return p, "", err
	}
	if bad {
		return p, "", a.refuse("bad_from", nil)
	}
	p, ok, err := a.loadPlan(data, sha, from)
	if err != nil {
		return p, "", err
	}
	if !ok {
		return p, "", a.refuse("plan_stale", nil)
	}
	return p, from, a.planGuards(p, from)
}

// planGuards runs plan_prefix_mismatch, already_imported and migrate_done,
// in this order.
func (a *app) planGuards(p plan, from string) error {
	mismatched, err := a.mismatchedPrefixes(p.Ledgers, from)
	if err != nil {
		return err
	}
	if len(mismatched) > 0 {
		return a.refuse("plan_prefix_mismatch", map[string]any{"prefixes": mismatched})
	}
	have, err := a.importedPrefixes(p.Ledgers, from)
	if err != nil {
		return err
	}
	if len(have) > 0 {
		return a.refuse("already_imported", map[string]any{"prefixes": have})
	}
	latch, err := query(store.Path(a.home, "common"), "SELECT v FROM meta WHERE k = 'migrate_done'")
	if err != nil {
		return err
	}
	if len(latch) > 0 {
		return a.refuse("migrate_done", nil)
	}
	return nil
}

// runBackups makes the backups of P8 and returns the backup object of the
// output; settings is null when there is no settings.json.
func (a *app) runBackups(root string) (map[string]any, error) {
	tarPath, settingsPath, storesDir, err := a.backup(root)
	if err != nil {
		var unstable errUnstable
		if errors.As(err, &unstable) {
			return nil, a.refuse("backup_unstable", nil)
		}
		return nil, err
	}
	var settings any
	if settingsPath != "" {
		settings = settingsPath
	}
	return map[string]any{"tar": tarPath, "settings": settings, "stores": storesDir}, nil
}

// badFrom reports bad_from: the tar root must be neither HOME nor above or
// inside PA_HOME.
func (a *app) badFrom(root string) (bool, error) {
	home, err := filepath.EvalSymlinks(a.home)
	if err != nil {
		return false, err
	}
	userHome, _ := os.UserHomeDir()
	if userHome, err = filepath.EvalSymlinks(userHome); err != nil {
		userHome = ""
	}
	// Compare in one letter case: the macOS disk is case-insensitive, so
	// /Users/X and /users/x name the same folder (F84).
	r, h, u := strings.ToLower(root), strings.ToLower(home), strings.ToLower(userHome)
	return r == "/" || (u != "" && r == u) || within(h, r) || within(r, h), nil
}

// loadPlan decodes the plan; ok is false when it is stale (P7 check 3).
func (a *app) loadPlan(data []byte, sha, from string) (p plan, ok bool, err error) {
	stale, err := a.planStale(data, sha, from)
	if err != nil || stale != nil {
		return p, false, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, false, nil
	}
	return p, true, nil
}

// planStale is non-nil when the plan no longer holds (P7 check 3).
func (a *app) planStale(data []byte, sha, from string) (stale error, err error) {
	var p plan
	if fmt.Sprintf("%x", sha256.Sum256(data)) != sha || json.Unmarshal(data, &p) != nil || p.From != owner.Mask(from) {
		return errors.New("stale"), nil
	}
	registered, err := query(store.Path(a.home, "common"), "SELECT root, prefix FROM projects")
	if err != nil {
		return nil, err
	}
	for _, l := range p.Ledgers {
		if !l.Included {
			continue
		}
		file, err := os.ReadFile(filepath.Join(from, l.Key, "decisions.md"))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(file)) != l.SHA {
			return errors.New("stale"), nil
		}
		for _, r := range registered {
			root := ""
			if l.Root != nil {
				root = *l.Root
			}
			if have := fmt.Sprint(r["root"]); fmt.Sprint(r["prefix"]) == l.Prefix && have != root && have != ledgerRoot(root) {
				return errors.New("stale"), nil
			}
		}
	}
	return nil, nil
}

// mismatchedPrefixes returns the sorted registered prefixes of the roots of
// included ledgers whose plan prefix differs (F28-M1). The root is read from the
// ledger file, not from the plan.
func (a *app) mismatchedPrefixes(ledgers []*ledger, from string) ([]string, error) {
	differ := []string{}
	for _, l := range ledgers {
		if !l.Included {
			continue
		}
		fresh, _, err := readLedger(l.Key, filepath.Join(from, l.Key, "decisions.md"), a.now)
		if err != nil {
			return nil, err
		}
		if fresh.root == "" {
			continue // no header: never a mismatch, though a row with an empty root exists
		}
		rows, err := query(store.Path(a.home, "common"), "SELECT prefix FROM projects WHERE root = ?", fresh.root)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if prefix := fmt.Sprint(r["prefix"]); prefix != l.Prefix {
				differ = append(differ, prefix)
			}
		}
	}
	slices.Sort(differ)
	return slices.Compact(differ), nil
}

// setMigrateDone writes the one-run latch into the common file (F28-M3).
func (a *app) setMigrateDone() error {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("INSERT INTO meta (k, v) VALUES ('migrate_done', ?)", a.now.Format(logx.TimeFormat))
	return err
}

// importedPrefixes returns the sorted prefixes of included ledgers whose project
// file already holds an entry (P7 check 4). The project of a ledger is the one of
// its planned prefix or of its root (12.5).
func (a *app) importedPrefixes(ledgers []*ledger, from string) ([]string, error) {
	have := []string{}
	for _, l := range ledgers {
		if !l.Included {
			continue
		}
		fresh, _, err := readLedger(l.Key, filepath.Join(from, l.Key, "decisions.md"), a.now)
		if err != nil {
			return nil, err
		}
		root := ledgerRoot(fresh.root)
		rows, err := query(store.Path(a.home, "common"),
			"SELECT prefix, project_key FROM projects WHERE prefix = ? OR (root = ? AND root <> '')", l.Prefix, root)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			path := store.Path(a.home, fmt.Sprint(r["project_key"]))
			if _, err := os.Stat(path); err != nil {
				continue
			}
			n, err := query(path, "SELECT COUNT(*) AS n FROM entries")
			if err != nil {
				return nil, err
			}
			if fmt.Sprint(n[0]["n"]) != "0" {
				have = append(have, fmt.Sprint(r["prefix"]))
			}
		}
	}
	slices.Sort(have)
	return slices.Compact(have), nil
}

type errUnstable struct{}

func (errUnstable) Error() string {
	return "backup_unstable: the 0.25 state changed while it was copied"
}

// backup writes the three backups of P8 under PA_HOME/backups in order. root is
// the 0.25 state folder. settingsPath is empty when settings.json is missing.
func (a *app) backup(root string) (tarPath, settingsPath, storesDir string, err error) {
	dir := filepath.Join(a.home, "backups")
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	if err = os.Chmod(dir, 0o700); err != nil {
		return
	}
	ts := a.now.Format("20060102T150405Z")
	// free is the first unused name: name, then -2, -3 ... before the extension.
	free := func(base, ext string) string {
		path := filepath.Join(dir, base+ext)
		for n := 2; ; n++ {
			if _, e := os.Lstat(path); errors.Is(e, fs.ErrNotExist) {
				return path
			}
			path = filepath.Join(dir, base+"-"+strconv.Itoa(n)+ext)
		}
	}

	tarPath = free("lh025-"+ts, ".tar")
	for try := 0; ; try++ { // a live folder gets one more try
		if err = writeTar(tarPath, root); err == nil {
			break
		}
		os.Remove(tarPath)
		if _, ok := err.(errUnstable); !ok || try == 1 {
			return
		}
	}

	claude, err := paths.ClaudeHome()
	if err != nil {
		return
	}
	if data, e := os.ReadFile(filepath.Join(claude, "settings.json")); e == nil {
		settingsPath = free("lh025-"+ts+".settings", ".json")
		if err = writeNew(settingsPath, data); err != nil {
			return
		}
	} else if !errors.Is(e, fs.ErrNotExist) {
		err = e
		return
	}

	storesDir = free("pre-import-"+ts, "")
	if err = os.Mkdir(storesDir, 0o700); err != nil {
		return
	}
	for _, path := range a.files {
		if err = copyStore(path, filepath.Join(storesDir, filepath.Base(path))); err != nil {
			return
		}
	}
	return
}

// writeNew writes a new file with mode 0600; it never overwrites.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Chmod(0o600), f.Close())
}

// copyStore makes one consistent copy of a store file.
func copyStore(src, dst string) error {
	db, err := store.OpenRead(src)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec("VACUUM INTO ?", dst); err != nil {
		return err
	}
	return os.Chmod(dst, 0o600)
}

// writeTar writes an uncompressed tar of the folder root into path (mode 0600).
// Members are named <base of root>/<relative path>; links are stored as links.
// It then lists the tar and compares it with what it read (P8).
func writeTar(path, root string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	ts := &tarState{tw: tar.NewWriter(f), root: root, base: filepath.Base(root),
		sizes: map[string]int64{}, names: map[string]string{}}
	err = filepath.WalkDir(root, ts.add)
	if err = errors.Join(err, ts.tw.Close(), f.Sync()); err != nil {
		return err
	}
	return ts.verify(path)
}

// tarState is a tar being written. sizes holds the regular members and their
// sizes, by file path; names holds their member names.
type tarState struct {
	tw         *tar.Writer
	root, base string
	sizes      map[string]int64
	names      map[string]string
}

// add is the WalkDir callback: it writes one member.
func (ts *tarState) add(file string, d fs.DirEntry, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil // gone while we walk
	} else if err != nil {
		return err
	}
	info, err := d.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	hdr, err := ts.header(file, info)
	if hdr == nil || err != nil {
		return err
	}
	var body []byte
	if info.Mode().IsRegular() {
		var gone bool
		if body, gone, err = readSteady(file); gone || err != nil {
			return err
		}
		hdr.Size = int64(len(body))
		ts.sizes[file], ts.names[file] = hdr.Size, hdr.Name
	}
	if err := ts.tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = ts.tw.Write(body)
	return err
}

// readSteady reads a file once more when its size moved under us. gone is true
// when the file vanished.
func readSteady(file string) (body []byte, gone bool, err error) {
	for try := 0; try < 2; try++ {
		if body, err = os.ReadFile(file); errors.Is(err, fs.ErrNotExist) {
			return nil, true, nil
		} else if err != nil {
			return nil, false, err
		}
		if cur, e := os.Lstat(file); e == nil && cur.Size() == int64(len(body)) {
			break
		}
	}
	return body, false, nil
}

// verify lists the tar and compares it with the files that were read.
func (ts *tarState) verify(path string) error {
	r, err := os.Open(path)
	if err != nil {
		return err
	}
	defer r.Close()
	listed := map[string]int64{}
	for tr := tar.NewReader(r); ; {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg {
			listed[hdr.Name] = hdr.Size
		}
	}
	if len(listed) != len(ts.sizes) {
		return errUnstable{}
	}
	for file, size := range ts.sizes {
		now, err := os.Lstat(file)
		if listed[ts.names[file]] != size || err != nil || now.Size() != size {
			return errUnstable{}
		}
	}
	return nil
}

// header is the tar header of one entry; it is nil for an entry that is not
// stored (neither file, folder nor link).
func (ts *tarState) header(file string, info fs.FileInfo) (*tar.Header, error) {
	link := ""
	if info.Mode()&fs.ModeSymlink != 0 {
		var err error
		if link, err = os.Readlink(file); err != nil {
			return nil, err
		}
	}
	if !info.Mode().IsRegular() && !info.IsDir() && link == "" {
		return nil, nil
	}
	rel, _ := filepath.Rel(ts.root, file)
	hdr, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return nil, err
	}
	hdr.Name = filepath.ToSlash(filepath.Join(ts.base, rel))
	if info.IsDir() {
		hdr.Name += "/"
	}
	return hdr, nil
}

const (
	batchSize  = 50  // entries per transaction (P13)
	maxField   = 300 // bytes of text and why
	maxReason  = 200 // bytes of the resolved reason
	minQuote   = 8
	cutMark    = "…"
	importedAt = "T00:00:00.000Z"
)

// ledgerResult is the P9 object of one ledger.
type ledgerResult struct {
	Key        string `json:"key"`
	Prefix     string `json:"prefix"`
	Status     string `json:"status"`
	SHA        string `json:"sha256"`
	Lines      int    `json:"lines"`
	Parsed     int    `json:"parsed"`
	Imported   int    `json:"imported"`
	Unparsed   int    `json:"unparsed"`
	Duplicates int    `json:"duplicates"`
	Cut        int    `json:"cut"`
	NoLink     int    `json:"no_link"`
	NoSource   int    `json:"no_source"`
}

// cutText keeps s within max bytes (12.3): the longest prefix of at most max-3
// bytes that ends before a space, plus the cut mark; with no space, the longest
// prefix on a char boundary.
func cutText(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	n := max - len(cutMark)
	for !utf8.RuneStart(s[n]) {
		n--
	}
	for k := n; k > 0; k-- {
		if s[k] == ' ' {
			n = k
			break
		}
	}
	return strings.TrimRight(s[:n], " ") + cutMark, true
}

// importLedger writes one ledger into the project file of its root (P11 to P13).
func (a *app) importLedger(in ledgerImport) (ledgerResult, error) {
	planned, fresh := in.planned, in.fresh
	res := ledgerResult{Key: planned.Key, Prefix: planned.Prefix, Status: "imported", SHA: fresh.SHA, Lines: fresh.lines}
	if fresh.root == "" {
		res.Status = "no_root"
		return res, nil
	}
	proj, err := a.registerProject(in.root, planned.Prefix)
	if err != nil {
		return res, err
	}
	res.Prefix = proj.Prefix
	db, err := a.openImport(proj)
	if err != nil {
		return res, err
	}
	defer db.Close()
	// Before the first entry, so that no save gets a number up to the floor.
	if err := store.RaiseFloor(db, in.floor); err != nil {
		return res, err
	}

	rows := a.rowsOf(proj, planned.Key, fresh, &res)
	if err := writeBatches(db, planned.Key, rows, in.renumber); err != nil {
		return res, err
	}
	// Count the imported entries from the file, not from memory, so that the
	// 12.5 step 3 sum check sees a lost row.
	if err := db.QueryRow("SELECT COUNT(*) FROM import_map m JOIN entries e ON e.id = m.new_id WHERE m.ledger_key = ?",
		planned.Key).Scan(&res.Imported); err != nil {
		return res, err
	}
	if res.NoLink, err = writeLinks(db, planned.Key, rows); err != nil {
		return res, err
	}
	return res, nil
}

// openImport opens a project file with the tables that an import needs.
func (a *app) openImport(proj store.Project) (*sql.DB, error) {
	db, err := store.OpenProject(a.home, proj)
	if err != nil {
		return nil, err
	}
	for _, ddl := range []string{store.FTSIfMissing, store.ImportSeenIfMissing} {
		if _, err := db.Exec(ddl); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}

// writeBatches writes the rows of a ledger in transactions of batchSize.
func writeBatches(db *sql.DB, ledgerKey string, rows []entryRow, renumber bool) error {
	for i := 0; i < len(rows); i += batchSize {
		if err := writeBatch(db, ledgerKey, rows[i:min(i+batchSize, len(rows))], renumber); err != nil {
			return err
		}
	}
	return nil
}

// lineSHA is the hash of import_seen, over the masked ledger line (12.5).
func lineSHA(masked string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(masked))) }

// rowsOf maps the accepted lines of a ledger and counts them in res.
func (a *app) rowsOf(proj store.Project, key string, fresh *ledger, res *ledgerResult) []entryRow {
	res.Parsed = fresh.parsed
	res.Duplicates = fresh.extra
	res.Unparsed = fresh.parsed - len(fresh.accepted) - fresh.extra
	var rows []entryRow
	for _, line := range fresh.accepted {
		row, ok := a.entryOf(proj, key, line)
		if !ok {
			res.Unparsed++
			continue
		}
		rows = append(rows, row)
		res.Cut += btoi(row.cut)
		if line.hasQuote && row.source == "" {
			res.NoSource++
		}
	}
	return rows
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// entryRow is one entries row with the rows that go with it.
type entryRow struct {
	id, kind, text, why, priority, status, statusSource string
	createdAt, changedAt, source, raw                   string
	num, by                                             int
	cut                                                 bool
	line                                                int
}

// entryOf maps one accepted line (12.3, P12). ok is false when its text is empty
// after cleaning.
func (a *app) entryOf(proj store.Project, key string, l fileLine) (row entryRow, ok bool) {
	text, cutText1 := cutText(owner.Clean(l.text), maxField)
	why, cutWhy := cutText(owner.Clean(l.why), maxField)
	if text == "" {
		return row, false
	}
	row = entryRow{id: fmt.Sprintf("%s-D%d", proj.Prefix, l.num), num: l.num, kind: l.kind, text: text, why: why,
		priority: "important", status: "active", createdAt: l.date + importedAt, changedAt: l.changed + importedAt,
		cut: cutText1 || cutWhy, raw: owner.Mask(l.raw), line: l.no}
	if l.kind == "task" {
		row.priority = "normal"
	} else {
		row.status = "proposed" // F28-H1: an imported rule or decision is held for review
	}
	switch l.form {
	case "sup":
		row.status, row.statusSource, row.by = "archived", "import:superseded", l.by
	case "res":
		reason, _ := cutText(owner.Clean(l.reason), maxReason)
		row.status, row.statusSource = "archived", "import:resolved:"+reason
	}
	if q := owner.Clean(l.quote); l.hasQuote && len(q) >= minQuote && len(q) <= maxField {
		row.source = q
	}
	return row, true
}

// writeBatch writes up to 50 entries and their rows in one transaction. With
// renumber each line gets a new number, else only a line whose number another
// entry has (2.2); batch holds the new ids after it.
func writeBatch(db *sql.DB, ledgerKey string, batch []entryRow, renumber bool) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, r := range batch {
		old := fmt.Sprintf("D%d", r.num)
		var num int64
		if r.id, num, err = entryNumber(tx, r, renumber); err != nil {
			return err
		}
		batch[i].id = r.id
		var statusSource any
		if r.statusSource != "" {
			statusSource = r.statusSource
		}
		if _, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
			trust, origin, labels, imported_unverified, created_at, changed_at, changed_chain, status_source, rev, content_hash)
			VALUES (?, (SELECT v FROM meta WHERE k = 'project_id'), ?, ?, ?, ?, ?, ?, ?, ?, 0, 'imported', 'migration', '', 1,
			?, ?, 'migration', ?, 1, ?)`,
			r.id, num, r.kind, r.text, r.why, strings.Join(textrules.Tokens(r.text), " "), textrules.Negative(r.text),
			r.priority, r.status, r.createdAt, r.changedAt, statusSource,
			store.ContentHash(r.kind, r.text, r.why, r.priority, r.status, 0, 1)); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO entries_fts (rowid, text, why, labels)
			SELECT rowid, text, why, labels FROM entries WHERE id = ?`, r.id); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO import_map (ledger_key, old_id, new_id) VALUES (?, ?, ?)",
			ledgerKey, old, r.id); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO import_seen (ledger_key, old_id, line_sha) VALUES (?, ?, ?)",
			ledgerKey, old, lineSHA(r.raw)); err != nil {
			return err
		}
		if r.source != "" {
			if err := addSource(tx, r.id, r.source, "import:"+ledgerKey+":"+old, "imported", false,
				r.createdAt); err != nil {
				return err
			}
		}
		if r.cut {
			if _, err := tx.Exec("INSERT INTO import_lines (ledger, line_no, raw) VALUES (?, ?, ?)",
				ledgerKey, r.line, r.raw); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// entryNumber is the id and number of the entry of r: the number of its line,
// or the next free one.
func entryNumber(tx *sql.Tx, r entryRow, renumber bool) (string, int64, error) {
	if !renumber {
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM entries WHERE num = ?)", r.num).Scan(&renumber); err != nil {
			return "", 0, err
		}
	}
	if renumber {
		return store.NextEntryID(tx)
	}
	return r.id, int64(r.num), nil
}

// writeLinks writes the replaces links of the new rows of a ledger after its
// last entry; it finds D<m> through import_map. It returns the number of sup
// lines that got no link.
func writeLinks(db *sql.DB, ledgerKey string, rows []entryRow) (none int, err error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, r := range rows {
		if r.by == 0 {
			continue
		}
		var newer string
		err := tx.QueryRow("SELECT new_id FROM import_map WHERE ledger_key = ? AND old_id = ?",
			ledgerKey, fmt.Sprintf("D%d", r.by)).Scan(&newer)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && r.by == r.num) {
			none++
			continue
		} else if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`INSERT INTO links (from_id, to_id, type, created_at, source)
			VALUES (?, ?, 'replaces', ?, 'migration')`, newer, r.id, r.changedAt); err != nil {
			return 0, err
		}
	}
	return none, tx.Commit()
}

// registerProject returns the project of root, adding its row with prefix when
// it is new (P11).
func (a *app) registerProject(root, prefix string) (store.Project, error) {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return store.Project{}, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return store.Project{}, err
	}
	defer tx.Rollback()
	p := store.Project{Root: root, Name: filepath.Base(root), Key: project.Key(root)}
	err = tx.QueryRow("SELECT id, prefix, name, project_key FROM projects WHERE root = ?", root).
		Scan(&p.ID, &p.Prefix, &p.Name, &p.Key)
	if errors.Is(err, sql.ErrNoRows) {
		p.Prefix = prefix
		var r sql.Result
		if r, err = tx.Exec("INSERT INTO projects (root, prefix, name, project_key, created_at) VALUES (?, ?, ?, ?, ?)",
			p.Root, p.Prefix, p.Name, p.Key, a.now.Format(logx.TimeFormat)); err == nil {
			p.ID, err = r.LastInsertId()
		}
	}
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

// importAll imports the included ledgers of the plan, one after the other, and
// runs the checks of 12.5 step 3. A failed check is an error. The results are in
// plan order.
func (a *app) importAll(p plan, from string) ([]ledgerResult, error) {
	order, err := a.importOrder(p, from)
	if err != nil {
		return nil, err
	}
	results := make([]ledgerResult, len(order))
	for _, in := range order {
		if results[in.at], err = a.importLedger(in); err != nil {
			return nil, err
		}
	}
	for i, l := range includedLedgers(p) {
		data, err := os.ReadFile(filepath.Join(from, l.Key, "decisions.md"))
		if err != nil {
			return nil, err
		}
		r := results[i]
		if fmt.Sprintf("%x", sha256.Sum256(data)) != l.SHA || r.Imported+r.Unparsed+r.Duplicates != r.Parsed {
			return nil, fmt.Errorf("import check failed for ledger %s", l.Key)
		}
	}
	return results, nil
}

func includedLedgers(p plan) (out []*ledger) {
	for _, l := range p.Ledgers {
		if l.Included {
			out = append(out, l)
		}
	}
	return out
}

// finishRun writes the record of P14 and the migrate log lines of P13.
func (a *app) finishRun(sha, from string, backup map[string]any, results []ledgerResult) error {
	if err := a.recordRun(sha, from, backup, results); err != nil {
		return err
	}
	a.logLedgers(results)
	return nil
}

// recordRun appends one finished import to migrate/run.json.
func (a *app) recordRun(sha, from string, backup map[string]any, results []ledgerResult) error {
	path := filepath.Join(a.home, "migrate", "run.json")
	record := struct {
		Version int              `json:"version"`
		Runs    []map[string]any `json:"runs"`
	}{Version: 1, Runs: []map[string]any{}}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &record); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	record.Runs = append(record.Runs, map[string]any{"plan": sha, "finished_at": a.now.Format(logx.TimeFormat),
		"from": owner.Mask(from), "backup": backup, "ledgers": results})
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return a.writeFile(path, append(data, '\n'))
}

// logLedgers writes one migrate log line per ledger.
func (a *app) logLedgers(results []ledgerResult) {
	for _, r := range results {
		a.logEvent("migrate", map[string]any{"ledger": r.Key, "prefix": r.Prefix, "status": r.Status, "sha256": r.SHA,
			"lines": r.Lines, "parsed": r.Parsed, "imported": r.Imported, "unparsed": r.Unparsed,
			"duplicates": r.Duplicates, "cut": r.Cut, "no_link": r.NoLink, "no_source": r.NoSource})
	}
}

// finishedRuns reads migrate/run.json: the count of finished imports and their
// ledger objects, in run order.
func (a *app) finishedRuns() (runs int, ledgers []json.RawMessage, err error) {
	ledgers = []json.RawMessage{}
	data, err := os.ReadFile(filepath.Join(a.home, "migrate", "run.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, ledgers, nil
	} else if err != nil {
		return 0, nil, err
	}
	var rec struct {
		Runs []struct {
			Ledgers []json.RawMessage `json:"ledgers"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return 0, nil, err
	}
	for _, r := range rec.Runs {
		ledgers = append(ledgers, r.Ledgers...)
	}
	return len(rec.Runs), ledgers, nil
}

// migrateCmd is the entry of `pa migrate`. It refuses `run` in a chat (11.5
// layer 4) and then the commands of a later stage (P4) before every other check,
// runs `pa migrate status`, and passes every other form to migrate.
func (a *app) migrateCmd(args []string) error {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String("from", "", "")
	flags.String("plan", "", "")
	rest, err := parse(flags, args)
	// Arguments that do not parse are refused too, if one of them is run.
	if os.Getenv("CLAUDECODE") == "1" && slices.Contains(args, "run") && (err != nil || slices.Contains(rest, "run")) {
		a.logEvent("guard_deny", map[string]any{"rule": "migrate_in_chat"})
		return a.refuse("in_chat", nil)
	}
	if ok, err := a.notBuilt(args, "--proposals", "--rest", "fable-pass", "rollback"); ok {
		return err
	}
	if len(args) > 0 && args[0] == "review" {
		return a.migrateReview(args[1:])
	}
	if err == nil && len(rest) == 1 && rest[0] == "status" {
		return a.migrateStatus()
	}
	return a.migrate(args)
}

// notBuilt prints the refusal of P4 when args hold a command or flag of a later
// stage. It runs before every other check, so before flag parsing.
func (a *app) notBuilt(args []string, later ...string) (bool, error) {
	value := false // the arg is the value of the flag before it
	for _, arg := range args {
		isValue := value
		isFlag := strings.HasPrefix(arg, "-")
		name, _, hasValue := strings.Cut(arg, "=")
		if isFlag && !strings.HasPrefix(arg, "--") {
			name = "-" + name // Go flags accept -name as --name
		}
		value = isFlag && !hasValue // the flags of these commands take a value
		for _, word := range later {
			if (word[0] == '-' && isFlag && name == word) || (word[0] != '-' && !isValue && arg == word) {
				return true, a.refuse("not_built", nil)
			}
		}
	}
	return false, nil
}

// migrateStatus is `pa migrate status` (P15). It writes no store row.
func (a *app) migrateStatus() error {
	runs, ledgers, err := a.finishedRuns()
	if err != nil {
		return err
	}

	active, err := a.activeProjects()
	if err != nil {
		return err
	}
	projects, err := query(store.Path(a.home, "common"), "SELECT id, prefix, project_key FROM projects")
	if err != nil {
		return err
	}
	total, reviewed, unreviewed := 0, 0, []string{}
	for _, p := range projects {
		path := store.Path(a.home, fmt.Sprint(p["project_key"]))
		if !slices.Contains(a.files, path) {
			continue
		}
		rows, err := query(path, `SELECT count(*) AS n, coalesce(sum(EXISTS (SELECT 1 FROM questions q
			WHERE q.entry_id = e.id AND q.status = 'answered' AND q.reasons LIKE '%"review"%')), 0) AS done
			FROM entries e WHERE origin = 'migration' AND kind = 'rule' AND status IN ('active', 'proposed')`)
		if err != nil {
			return err
		}
		n, done := rows[0]["n"].(int64), rows[0]["done"].(int64)
		total, reviewed = total+int(n), reviewed+int(done)
		if n > done && len(active[p["id"].(int64)]) > 0 {
			unreviewed = append(unreviewed, fmt.Sprint(p["prefix"]))
		}
	}
	slices.Sort(unreviewed)

	ready, _, _, err := a.switchCondition()
	if err != nil {
		return err
	}
	return a.printJSON(map[string]any{"import_done": runs > 0, "ledgers": ledgers, "rules_total": total,
		"rules_reviewed": reviewed, "active_projects_unreviewed": unreviewed, "switch_ready": ready})
}

// activeProjects gives for each project id of 12.4 the ids of its chats: the
// interactive sessions with a hook in the last 30 days whose chain has it as a
// primary or linked project.
func (a *app) activeProjects() (map[int64][]string, error) {
	since := a.now.Add(-30 * 24 * time.Hour).Format(logx.TimeFormat)
	rows, err := query(store.Path(a.home, "common"), `SELECT DISTINCT c.project_id, s.sid FROM sessions s
		JOIN chat_projects c ON c.chain = s.chain AND c.role IN ('primary', 'linked')
		WHERE s.interactive = 1 AND s.last_hook_at >= ?`, since)
	if err != nil {
		return nil, err
	}
	ids := map[int64][]string{}
	for _, r := range rows {
		id := r["project_id"].(int64)
		ids[id] = append(ids[id], fmt.Sprint(r["sid"]))
	}
	return ids, nil
}
