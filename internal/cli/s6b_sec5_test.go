package cli

// Step 5 of s6b-meaning-recall: pa recall merges the word list and the meaning
// list (LLD 9.2, 9.4, 9.5; contract S6B5).

import (
	"bytes"
	"database/sql"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/recall"
)

// s6bAxis is a unit vector on 2 axes: x on axis 0, y on axis 1.
func s6bAxis(x, y float32) []float32 {
	vec := make([]float32, vecDims)
	vec[0], vec[1] = x, y
	return vec
}

// s6bIndex makes an index with one user row on each line. Each row with a
// vector has one chunk.
func s6bIndex(t *testing.T, texts []string, vecs [][]float32) *sql.DB {
	t.Helper()
	path := t.TempDir() + "/i.db"
	if err := recall.Make(path); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO files (path, sid, chain, off, size, mtime) VALUES ('f', 'sid00001', 'c', 1, 1, 1)")
	for i, text := range texts {
		exec("INSERT INTO msgs (id, path, line, uuid, ts, role, text) VALUES (?, 'f', ?, ?, ?, 'user', ?)",
			i+1, i+1, "u"+strconv.Itoa(i), "2026-12-02T10:0"+strconv.Itoa(i)+":00Z", text)
		exec("INSERT INTO msgs_fts (rowid, text) VALUES (?, ?)", i+1, text)
		if vecs[i] != nil {
			exec("INSERT INTO chunks (msg_id, chunk, vec) VALUES (?, 0, ?)", i+1, encodeVec(vecs[i]))
		}
	}
	return db
}

func s6bSearch(t *testing.T, db *sql.DB, only bool) (ids []string, cover recall.Cover) {
	t.Helper()
	q, ok := recall.ParseQuery("crane")
	if !ok {
		t.Fatal("no query")
	}
	hits, cover, err := recall.Search(db, []recall.Query{q}, 20, recall.Chats{},
		recall.Meaning{Vecs: [][]float32{s6bAxis(1, 0)}, Only: only})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		ids = append(ids, h.ID+" "+h.Tag)
	}
	return ids, cover
}

func TestSEC9_5_Merge(t *testing.T) {
	// The word list is [1, 2] (the shorter text first), the meaning list [3, 1, 2].
	db := s6bIndex(t, []string{"crane crane at the quay side", "the crane at the quay side of the old dock",
		"lifting gear must be replaced", "a crane, too short"},
		[][]float32{s6bAxis(0.8, 0.6), s6bAxis(0.6, 0.8), s6bAxis(1, 0), nil})
	ids, cover := s6bSearch(t, db, false)
	// 1: 1/61+1/62; 2: 1/62+1/63; 3: 1/61; 4: the word list only.
	if len(ids) != 4 || ids[0] != "sid00001:1 both" || ids[1] != "sid00001:2 both" {
		t.Errorf("hybrid %v", ids)
	}
	if cover != (recall.Cover{Done: 4, All: 4}) {
		t.Errorf("cover %+v", cover)
	}
	ids, _ = s6bSearch(t, db, true)
	want := []string{"sid00001:3 meaning", "sid00001:1 meaning", "sid00001:2 meaning"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("meaning %v", ids)
	}
}

func TestSEC9_4_QueryCall(t *testing.T) {
	bodies := meaningStub(t, func(inputs []any) any {
		vecs := make([][]float32, len(inputs))
		for i := range vecs {
			vecs[i] = s6bAxis(1, 0)
		}
		return map[string]any{"embeddings": vecs}
	})
	a := &app{home: t.TempDir(), logEvent: func(string, map[string]any) {}}
	if err := os.WriteFile(a.home+"/config.json", []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	db := s6bIndex(t, []string{"the harbour crane is old"}, [][]float32{s6bAxis(1, 0)})
	if _, err := db.Exec("INSERT OR REPLACE INTO meta (k, v) VALUES ('model', 'bge-m3')"); err != nil {
		t.Fatal(err)
	}
	key := "gh" + "p_" + strings.Repeat("A1b2C3d4E5", 3)
	vecs, off, err := a.queryVecs(db, recallArgs{mode: "hybrid", patterns: []string{"crane " + key, "quay"}})
	if err != nil || off != "" || len(vecs) != 2 || len(*bodies) != 2 {
		t.Fatalf("vecs %d, off %q, calls %d, err %v", len(vecs), off, len(*bodies), err)
	}
	for i, input := range []string{"crane [REDACTED:github]", "quay"} {
		want := map[string]any{"model": "bge-m3", "input": []any{input}, "keep_alive": "30m"}
		if !reflect.DeepEqual((*bodies)[i], want) {
			t.Errorf("body %v", (*bodies)[i])
		}
	}
}

func TestSEC9_2_HybridLine(t *testing.T) {
	var out bytes.Buffer
	a := &app{stdout: &out}
	t.Setenv("PA_TZ", "UTC")
	hit := recall.Hit{ID: "sid00001:1", TS: "2026-12-02T10:03:00Z", Role: "user", Tag: "both", Snippet: "text"}
	if err := a.printHits([]recall.Hit{hit}, "mode: hybrid (meaning index covers 1 of 1 messages)"); err != nil {
		t.Fatal(err)
	}
	want := "mode: hybrid (meaning index covers 1 of 1 messages)\nsid00001:1 2026-12-02 10:03 user [both]: text\n"
	if out.String() != want {
		t.Errorf("out %q", out.String())
	}
}

// The copy of a message in the first file stands for the hit, also when only a
// later copy has its vector. Among equal chunks the newer message comes first.
func TestSEC9_7_MeaningCopies(t *testing.T) {
	db := s6bIndex(t, []string{"lifting gear must be replaced", "lifting gear is replaced now", "lifting gear is replaced now"},
		[][]float32{nil, s6bAxis(0.8, 0.6), s6bAxis(0.8, 0.6)})
	for _, query := range []string{
		"INSERT INTO files (path, sid, chain, off, size, mtime) VALUES ('g', 'sid00002', 'c', 1, 1, 2)",
		"INSERT INTO msgs (id, path, line, uuid, ts, role, text) SELECT 9, 'g', 7, uuid, ts, role, text FROM msgs WHERE id = 1",
		"UPDATE msgs SET ts = '2026-12-02T09:00:00Z' WHERE id = 3",
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO chunks (msg_id, chunk, vec) VALUES (9, 0, ?)", encodeVec(s6bAxis(1, 0))); err != nil {
		t.Fatal(err)
	}
	q, _ := recall.ParseQuery("crane")
	chats := recall.Chats{Started: map[string]string{"sid00001": "2026-12-01", "sid00002": "2026-12-02"}}
	hits, _, err := recall.Search(db, []recall.Query{q}, 20, chats, recall.Meaning{Vecs: [][]float32{s6bAxis(1, 0)}})
	if err != nil || len(hits) != 3 || hits[0].ID != "sid00001:1" || hits[1].ID != "sid00001:2" || hits[2].ID != "sid00001:3" {
		t.Fatalf("%v, %v", hits, err)
	}
}

// SEC9_2: a subagent message never gets a vector, so it counts as done.
func TestSEC9_2_CoverOfSubagents(t *testing.T) {
	db := s6bIndex(t, []string{"the harbour crane is old", "the crane of the quay"}, [][]float32{s6bAxis(1, 0), nil})
	for _, query := range []string{
		"INSERT INTO files (path, sid, chain, agent, off, size, mtime) VALUES ('g', 'sid00001', 'c', 'a1', 1, 1, 1)",
		"INSERT INTO msgs (id, path, line, uuid, ts, role, text) VALUES (9, 'g', 1, 'u9', '2026-12-02T10:09:00Z', 'user', 'a long text of a subagent about the quay')",
		"INSERT INTO msgs (id, path, line, uuid, ts, role, text) VALUES (10, 'f', 10, 'u10', '2026-12-02T10:10:00Z', 'user', 'a long text of the owner about the quay')",
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if _, cover := s6bSearch(t, db, false); cover != (recall.Cover{Done: 2, All: 4}) {
		t.Errorf("cover %+v", cover)
	}
}

// B.1: each hit is masked as of today, also a row of an older mask.
func TestSECB1_HitsMasked(t *testing.T) {
	key := "gh" + "p_" + strings.Repeat("A1b2C3d4E5", 3)
	long := strings.Repeat("the quay is long and old. ", 20)
	db := s6bIndex(t, []string{"crane " + key, "crane word only " + key, long + "crane " + key + " " + long},
		[][]float32{s6bAxis(1, 0), nil, nil})
	q, _ := recall.ParseQuery("crane")
	for _, vecs := range [][][]float32{nil, {s6bAxis(1, 0)}} {
		hits, _, err := recall.Search(db, []recall.Query{q}, 20, recall.Chats{}, recall.Meaning{Vecs: vecs})
		if err != nil || len(hits) != 3 {
			t.Fatalf("hits %v, err %v", hits, err)
		}
		for _, h := range hits {
			if !strings.Contains(h.Snippet, "crane") || !strings.Contains(h.Snippet, "[REDACTED:github]") || strings.Contains(h.Snippet, key) {
				t.Errorf("%s [%s]: %q", h.ID, h.Tag, h.Snippet)
			}
		}
	}
}

// SEC9_7: a declined chat gives no meaning hit, also after a merge.
func TestSEC9_7_MeaningDeclined(t *testing.T) {
	db := s6bIndex(t, []string{"lifting gear must be replaced"}, [][]float32{s6bAxis(1, 0)})
	q, _ := recall.ParseQuery("crane")
	for name, want := range map[string]struct {
		chats recall.Chats
		hits  int
	}{
		"shown":    {recall.Chats{}, 1},
		"declined": {recall.Chats{Declined: map[string]bool{"c": true}}, 0},
		"merged":   {recall.Chats{Declined: map[string]bool{"d": true}, Chain: map[string]string{"sid00001": "d"}}, 0},
	} {
		hits, _, err := recall.Search(db, []recall.Query{q}, 20, want.chats, recall.Meaning{Vecs: [][]float32{s6bAxis(1, 0)}})
		if err != nil || len(hits) != want.hits {
			t.Errorf("%s: %v, %v", name, hits, err)
		}
	}
}

// B.1: the snippet of a hit of the meaning list only.
func TestSECB1_MeaningHitMasked(t *testing.T) {
	key := "gh" + "p_" + strings.Repeat("A1b2C3d4E5", 3)
	db := s6bIndex(t, []string{"lifting gear " + key}, [][]float32{s6bAxis(1, 0)})
	q, _ := recall.ParseQuery("crane")
	hits, _, err := recall.Search(db, []recall.Query{q}, 20, recall.Chats{}, recall.Meaning{Vecs: [][]float32{s6bAxis(1, 0)}})
	if err != nil || len(hits) != 1 || hits[0].Tag != "meaning" || hits[0].Snippet != "lifting gear [REDACTED:github]" {
		t.Fatalf("%v, %v", hits, err)
	}
}
