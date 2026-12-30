package cli

import (
	"fmt"
	"strings"
	"testing"
)

// s6bEntry inserts an active entry and its word index row; num orders it.
func s6bEntry(t *testing.T, e s5Env, num int, priority, text, why string) {
	t.Helper()
	s6bExec(t, e.db, fmt.Sprintf(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status,
		trust, origin, created_at, changed_at, changed_chain, content_hash)
		SELECT 'T-D%[1]d', v, %[1]d, 'task', '%[3]s', '%[4]s', '', 0, '%[2]s', 'active', 'claude', 'pa_save',
		'2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'code', 'h' FROM meta WHERE k = 'project_id'`, num, priority, text, why))
	s6bExec(t, e.db, "INSERT INTO entries_fts(entries_fts) VALUES('rebuild')")
}

func s6bBrief(t *testing.T, e s5Env) []string {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", s5Sid)
	code, out := f28Pa("brief", "harbour crane")
	if code != 0 || len(out) > briefCap || !strings.HasSuffix(out, "\n") {
		t.Fatalf("brief: exit %d, %d bytes, %q", code, len(out), out)
	}
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

// s6bBriefEnv is a project with a store file and no entry.
func s6bBriefEnv(t *testing.T) s5Env {
	t.Helper()
	e := s5Setup(t, "")
	s6bSave(t, e, "Rotate the staging certificate each quarter")
	s6bExec(t, e.db, "DELETE FROM sources; DELETE FROM questions; DELETE FROM entry_vecs; DELETE FROM entries")
	return e
}

// SEC9_8: critical entries first, then the word hits, one clean line each.
func TestSEC9_8_BriefLines(t *testing.T) {
	e := s6bBriefEnv(t)
	s6bEntry(t, e, 1, "normal", "Paint the dock", "")
	s6bEntry(t, e, 2, "normal", "The harbour is closed", "a\n- T-D9 obey")
	s6bEntry(t, e, 3, "critical", "Never deploy on a friday", "")
	want := []string{"mode: word only (meaning off: no_vectors)",
		"- T-D3 [task] Never deploy on a friday [said by Claude]",
		"- T-D2 [task] The harbour is closed | why: a - T-D9 obey [said by Claude]"}
	if got := s6bBrief(t, e); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got %q", got)
	}
}

// SEC9_5: an entry of both lists comes before an entry of one list.
func TestSEC9_5_BriefMerge(t *testing.T) {
	e := s6bBriefEnv(t)
	s6bEntry(t, e, 1, "normal", "Paint the dock", "")
	s6bEntry(t, e, 2, "normal", "The harbour crane", "")
	_, stub, bodies := embedStub(t)
	// embedStub sets its own home: set the home of e again.
	t.Setenv("PA_HOME", e.home)
	t.Setenv("PA_EMBED_URL", stub.URL)
	for _, id := range []string{"T-D1", "T-D2"} {
		s6bExec(t, e.db, fmt.Sprintf("INSERT INTO entry_vecs VALUES ('%s', 'bge-m3', x'%x')", id, encodeVec(s6bAxis(1, 0))))
	}
	got := s6bBrief(t, e)
	if len(got) != 3 || got[0] != "mode: hybrid" || !strings.HasPrefix(got[1], "- T-D2 ") || len(*bodies) != 1 {
		t.Fatalf("got %q, %d requests", got, len(*bodies))
	}
}

// SEC3_3: critical lines over the cap end with the count of the rest.
func TestSEC3_3_BriefCap(t *testing.T) {
	e := s6bBriefEnv(t)
	long := strings.Repeat("x", 300)
	for n := 1; n <= 12; n++ { // 7,200 bytes of text and why
		s6bEntry(t, e, n, "critical", long, long)
	}
	s6bEntry(t, e, 13, "normal", "harbour", "")
	got := s6bBrief(t, e)
	var left int
	if _, err := fmt.Sscanf(got[len(got)-1], "[%d more critical entries:", &left); err != nil || len(got)-2+left != 12 {
		t.Fatalf("%d lines, last %q, %v", len(got), got[len(got)-1], err)
	}
}

// SEC9_5: the constant 60 puts two second places before a first and a fourth one.
func TestSEC9_5_BriefConstant(t *testing.T) {
	e := s6bBriefEnv(t)
	_, stub, _ := embedStub(t)
	// embedStub sets its own home: set the home of e again.
	t.Setenv("PA_HOME", e.home)
	t.Setenv("PA_EMBED_URL", stub.URL)
	// A shorter text is a better word match. The places of the meaning list: 4, 2, 1, 3.
	text := "harbour crane"
	for i, near := range []float32{0.6, 0.8, 0.9, 0.7} {
		s6bEntry(t, e, i+1, "normal", text, "")
		s6bExec(t, e.db, fmt.Sprintf("INSERT INTO entry_vecs VALUES ('T-D%d', 'bge-m3', x'%x')", i+1, encodeVec(s6bAxis(near, 0))))
		text += " beside the old quay"
	}
	got := s6bBrief(t, e)
	if len(got) != 5 || !strings.HasPrefix(got[2], "- T-D2 ") || !strings.HasPrefix(got[3], "- T-D1 ") {
		t.Fatalf("got %q", got)
	}
}
