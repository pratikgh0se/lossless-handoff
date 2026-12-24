package cli

// The input of a distill job: the window, the owner scan over it, the segments,
// the pieces and the context block (LLD 7.3; contract S5-3A to S5-3J, R10 to R12).

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	pieceBytes   = 30000 // segment lines of one call
	pieceMax     = 3     // calls of one job in one claim
	contextBytes = 6000
	contextText  = 100
)

// piece is the segment lines of one call and the end offset of its window part.
type piece struct {
	lines  []string
	owners map[string]ownerSegment // the OWNER segments of lines, by "S<n>"
	end    int64
}

// ownerSegment is what a result line may quote.
type ownerSegment struct{ source, content string }

// distill is the work of one distill job: it runs the owner scan over the window
// and builds what the calls send, then makes the calls (distillcall.go).
func (a *app) distill(db *sql.DB, j *job) error {
	if j.windowTo <= j.windowFrom {
		return nil // an empty job (R4)
	}
	var chain, transcript string
	var project sql.NullInt64
	err := db.QueryRow(`SELECT chain, transcript, (SELECT project_id FROM chat_projects p
		WHERE p.chain = sessions.chain AND p.role = 'primary') FROM sessions WHERE sid = ?`, j.sid).Scan(&chain, &transcript, &project)
	if err != nil {
		return err
	}
	if err := a.jobScanner(j).Scan(chain); err != nil {
		return err
	}
	// Only a transcript under the Claude projects folder is read (as the scan does,
	// which logs transcript_outside). distill_off stays: nothing was read.
	if !paths.InClaudeProjects(transcript) {
		return nil
	}
	words, err := ownerWords(db, chain)
	if err != nil {
		return err
	}
	// end is window_to, or the end of the last complete line when the window
	// ends inside a line that is still being written (that line waits).
	recs, end, err := owner.Segments(transcript, j.windowFrom, j.windowTo, words)
	if err != nil {
		return err
	}
	if len(recs) == 0 {
		return a.moveOff(db, j, end)
	}
	all := makePieces(recs, end)
	j.pieces, j.more = all[:min(len(all), pieceMax)], len(all) > pieceMax
	if j.context, err = a.contextBlock(db, project); err != nil {
		return err
	}
	return a.distillPieces(db, j, project)
}

// moveOff sets distill_off of the session of j, inside the fence.
func (a *app) moveOff(db *sql.DB, j *job, off int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return err
	}
	res, err := tx.Exec("UPDATE sessions SET distill_off = ?1, distill_fails = 0 WHERE sid = ?2 AND distill_off <> ?1", off, j.sid)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n > 0 {
		if err := clearNoAnswers(tx, j.sid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ownerWords gives the words of the confirmed owner inputs of a chain by source id.
func ownerWords(db *sql.DB, chain string) (map[string]string, error) {
	rows, err := store.Rows(db, "SELECT source_id, words FROM owner_inputs WHERE chain = ? AND confirmed = 1", chain)
	if err != nil {
		return nil, err
	}
	words := make(map[string]string, len(rows))
	for _, r := range rows {
		words[r["source_id"].(string)] = r["words"].(string)
	}
	return words, nil
}

// makePieces numbers the segment lines over the window and cuts them into pieces
// of consecutive records (R11). The last piece ends at end.
func makePieces(recs []owner.SegmentRecord, end int64) (out []piece) {
	n, size := 0, 0
	for _, r := range recs {
		lines := make([]string, len(r.Lines))
		owners := map[string]ownerSegment{}
		bytes := 0
		for i, l := range r.Lines {
			n++
			lines[i] = fmt.Sprintf("[S%d] %s", n, l)
			bytes += len(lines[i]) + 1
			if r.Sources[i] != "" {
				_, content, _ := strings.Cut(l, ": ")
				owners[fmt.Sprintf("S%d", n)] = ownerSegment{r.Sources[i], content}
			}
		}
		if len(out) == 0 || size+bytes > pieceBytes {
			if len(out) > 0 {
				out[len(out)-1].end = r.Off
			}
			out, size = append(out, piece{owners: map[string]ownerSegment{}}), 0
		}
		last := &out[len(out)-1]
		last.lines, size = append(last.lines, lines...), size+bytes
		maps.Copy(last.owners, owners)
	}
	out[len(out)-1].end = end
	return out
}

// contextBlock gives the index lines of the active entries of the primary project
// file and the common file, newest first, in at most 6,000 bytes (R12).
func (a *app) contextBlock(db *sql.DB, project sql.NullInt64) ([]string, error) {
	keys := []string{"common"}
	if project.Valid {
		var key string
		if err := db.QueryRow("SELECT project_key FROM projects WHERE id = ?", project.Int64).Scan(&key); err != nil {
			return nil, err
		}
		keys = append([]string{key}, keys...)
	}
	type entry struct {
		at   time.Time
		line string
	}
	var list []entry
	for _, key := range keys {
		path := store.Path(a.home, key)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue // a project file is made by its first hook
		}
		file, err := store.OpenRead(path)
		if err != nil {
			return nil, err
		}
		rows, err := store.Rows(file, "SELECT id, kind, text, created_at FROM entries WHERE status = 'active'")
		file.Close()
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			at, _ := time.Parse(time.RFC3339Nano, r["created_at"].(string))
			list = append(list, entry{at, fmt.Sprintf("- %s [%s] %s", r["id"], r["kind"], owner.Cap(oneLine(r["text"]), contextText))})
		}
	}
	slices.SortStableFunc(list, func(x, y entry) int { return y.at.Compare(x.at) })
	var lines []string
	size := 0
	for _, e := range list {
		if size += len(e.line) + 1; size > contextBytes {
			break
		}
		lines = append(lines, e.line)
	}
	return lines, nil
}
