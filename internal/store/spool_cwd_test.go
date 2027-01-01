package store

import "testing"

// A spooled session with a cwd that is not absolute makes no project row.
func TestR_pa_148_ReplayRelativeCwdMakesNoProject(t *testing.T) {
	home := bindHome(t)
	detect = func(cwd string) (string, bool) { return "/work/" + cwd, true }
	before := count(t, home, "SELECT COUNT(*) FROM projects")
	session := sessionRecord(t.TempDir(), "s1")
	session["payload"].(map[string]any)["cwd"] = "repo"
	replayRecords(t, home, "01JBAD0000000000000000000A.json", session)
	if n := count(t, home, "SELECT COUNT(*) FROM projects"); n != before {
		t.Fatalf("projects = %d, want %d", n, before)
	}
}
