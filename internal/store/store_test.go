package store

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
)

func TestRegisterAndFirstWrite(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(home+"/stores", 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := EnsureCommon(home, now); err != nil {
		t.Fatal(err)
	}
	common, err := OpenWrite(Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer common.Close()
	tx, err := common.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var projects []Project
	for _, root := range []string{"/x/lossless-handoff", "/y/lossless-handoff", "/x/lossless-handoff"} {
		p, err := Register(tx, root, now)
		if err != nil {
			t.Fatal(err)
		}
		projects = append(projects, p)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	p := projects[0]
	if p.Prefix != "LH" || projects[1].Prefix != "LH2" || projects[2] != p {
		t.Fatalf("projects: %+v", projects)
	}
	if _, err := os.Stat(Path(home, p.Key)); !os.IsNotExist(err) {
		t.Fatal("registration made the project file")
	}

	for i, want := range []string{"LH-D1", "LH-D2"} {
		db, err := OpenProject(home, p)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		id, num, err := NextEntryID(tx)
		if err != nil || id != want || num != int64(i+1) {
			t.Fatalf("NextEntryID = %q, %d, %v", id, num, err)
		}
		if _, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status,
			trust, origin, created_at, changed_at, changed_chain, content_hash)
			VALUES (?, ?, ?, 'rule', 'x', 'x', 0, 'normal', 'active', 'owner', 'pa_save', 'now', 'now', 'c', 'h')`,
			id, p.ID, num); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	info, err := os.Stat(Path(home, p.Key))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("project file: %v %v", info, err)
	}
	db, err := OpenRead(Path(home, p.Key))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	meta, err := Rows(db, "SELECT group_concat(k || '=' || v, ' ' ORDER BY k) m FROM meta")
	if err != nil {
		t.Fatal(err)
	}
	made, rest, _ := strings.Cut(strings.TrimPrefix(fmt.Sprint(meta[0]["m"]), "made_at="), " ")
	if want := "prefix=LH project_id=2 project_key=" + p.Key; rest != want {
		t.Errorf("meta = %v, want made_at and %s", meta[0]["m"], want)
	}
	// The real time, not the time that the caller gave.
	if at, err := time.Parse(logx.TimeFormat, made); err != nil || time.Since(at).Abs() > time.Minute {
		t.Errorf("made_at %q: %v", made, err)
	}
}

func TestULIDOrder(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	prev := ""
	for range 1000 {
		id := NewULID(now)
		if len(id) != 26 || id <= prev {
			t.Fatalf("%q after %q", id, prev)
		}
		prev = id
	}
	// 2026-12-02T10:00:00Z in the 10-character time part.
	if want := "01M8V34Q80"; !strings.HasPrefix(prev, want) {
		t.Errorf("time part %q, want %q", prev[:10], want)
	}
}
