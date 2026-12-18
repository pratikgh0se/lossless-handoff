"""Example test of step 2 of s4-import-install (contract clauses C2-A, C2-B, C2-C, C2-G, C2-K).

`pa migrate run` imports the J.6 sample ledger by the 12.3 mapping (rulings P11 to P14).
"""
import hashlib
import json
import os
import re
import unittest

from pa_harness import NOW, PaCase, mode

ROOT = "/Users/o/r"

SAMPLE = """# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fix the build | was: fixed in PR 12
- D5 [2026-11-08] [task] write the README
"""


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    with open(path, "rb") as f:
        return f.read()


class S4Case(PaCase):
    """Harness rules of contract section 3: stubs first on PATH, PA_NO_LAUNCHD=1, a temp HOME."""

    def setUp(self):
        super().setUp()
        self.bin = os.path.realpath(self.bin)
        self.bin_dir = os.path.join(self.t, "bin")
        self.calls = os.path.join(self.t, "calls")
        os.makedirs(self.bin_dir)
        os.makedirs(self.calls)
        for name in ("claude", "launchctl", "pkill", "killall", "kill", "osascript", "open"):
            path = os.path.join(self.bin_dir, name)
            with open(path, "w", encoding="utf-8") as f:
                f.write('#!/bin/sh\necho "$@" >> "%s/%s"\necho "2.1.326 (Claude Code)"\n' % (self.calls, name))
            os.chmod(path, 0o755)
        self.state = os.path.join(self.fake_home, ".local", "state", "claude-handoffs")

    def env(self, now=NOW, **extra):
        e = super().env(now, **extra)
        e["PATH"] = self.bin_dir + ":" + e["PATH"]
        e.setdefault("PA_NO_LAUNCHD", "1")
        e.setdefault("PA_CLAUDE_BIN", os.path.join(self.bin_dir, "claude"))
        return e

    def ledger(self, key, content):
        """One 0.25 ledger, and one other file of the 0.25 state folder."""
        folder = os.path.join(self.state, "projects", key)
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, "decisions.md")
        with open(path, "w", encoding="utf-8") as f:
            f.write(content)
        with open(os.path.join(self.state, "abc-latest.md"), "wb") as f:
            f.write(b"# handoff\n")
        return path

    def plan(self):
        """pa migrate plan; returns the hash of its sha256 line."""
        code, out, _ = self.pa("migrate", "plan")
        self.assertEqual(code, 0)
        found = re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out)
        self.assertEqual(len(found), 1, "one sha256 line")
        return found[0]


class S4Step2Example(S4Case):
    def fixture(self):
        self.path = self.ledger("r-key", SAMPLE)
        self.sha = self.plan()
        self.before = (read(self.path), os.stat(self.path).st_mtime_ns)
        code, self.got = self.pa_json("migrate", "run", "--plan", self.sha)
        self.assertEqual((code, self.got["status"]), (0, "applied"))
        self.db = self.project_db(ROOT)

    def test_i2_sample_rows(self):
        self.fixture()
        project = self.rows(self.common_db(), "SELECT id, prefix, name FROM projects WHERE root = ?", (ROOT,))
        self.assertEqual([(p["prefix"], p["name"]) for p in project], [("RX", "r")])
        self.assertEqual(mode(self.db), 0o600)
        rows = self.rows(self.db, "SELECT * FROM entries ORDER BY num")
        got = [(r["id"], r["kind"], r["text"], r["why"], r["status"], r["status_source"], r["priority"], r["created_at"])
               for r in rows]
        self.assertEqual(got, [
            ("RX-D1", "rule", "No Claude traces in git", "owner rule", "proposed", None, "important",
             "2026-11-01T00:00:00.000Z"),
            ("RX-D2", "decision", "use port 8080", "", "archived", "import:superseded", "important",
             "2026-11-02T00:00:00.000Z"),
            ("RX-D3", "decision", "use port 9090", "8080 is taken", "proposed", None, "important",
             "2026-11-05T00:00:00.000Z"),
            ("RX-D4", "decision", "fix the build", "", "archived", "import:resolved:fixed in PR 12", "important",
             "2026-11-06T00:00:00.000Z"),
            ("RX-D5", "task", "write the README", "", "active", None, "normal", "2026-11-08T00:00:00.000Z"),
        ])
        for r in rows:
            self.assertEqual((r["trust"], r["origin"], r["imported_unverified"], r["hold"], r["rev"], r["changed_chain"],
                              r["project_id"], r["num"]),
                             ("imported", "migration", 1, 0, 1, "migration", project[0]["id"], int(r["id"][4:])))
            text = "%s|%s|%s|%s|%s|%d|%d" % (r["kind"], r["text"], r["why"], r["priority"], r["status"], r["hold"], r["rev"])
            self.assertEqual(r["content_hash"], sha256(text.encode("utf-8")))
        self.assertEqual([rows[1]["changed_at"], rows[3]["changed_at"]],
                         ["2026-11-05T00:00:00.000Z", "2026-11-07T00:00:00.000Z"])
        self.assertEqual(self.pa("show", "RX-D1")[0], 0)

    def test_i2_sample_link_source_and_map(self):
        self.fixture()
        self.assertEqual(self.rows(self.db, "SELECT from_id, to_id, type, source FROM links"),
                         [{"from_id": "RX-D3", "to_id": "RX-D2", "type": "replaces", "source": "migration"}])
        self.assertEqual(self.rows(self.db, "SELECT entry_id, quote, source_id, source_kind, verified FROM sources"),
                         [{"entry_id": "RX-D1", "quote": "never put Claude traces in git", "source_id": "import:r-key:D1",
                           "source_kind": "imported", "verified": 0}])
        self.assertEqual(self.rows(self.db, "SELECT ledger_key, old_id, new_id FROM import_map ORDER BY old_id"),
                         [{"ledger_key": "r-key", "old_id": "D%d" % n, "new_id": "RX-D%d" % n} for n in range(1, 6)])
        self.assertEqual(self.rows(self.db, "SELECT * FROM import_lines"), [])

    def test_i2_counts_in_output_record_and_log(self):
        self.fixture()
        want = {"key": "r-key", "prefix": "RX", "status": "imported", "sha256": sha256(self.before[0]), "lines": 6,
                "parsed": 5, "imported": 5, "unparsed": 0, "duplicates": 0, "cut": 0, "no_link": 0, "no_source": 0}
        self.assertEqual(self.got["ledgers"], [want])
        record = os.path.join(self.home, "migrate", "run.json")
        self.assertEqual(mode(record), 0o600)
        run = json.loads(read(record))
        self.assertEqual((run["version"], len(run["runs"])), (1, 1))
        self.assertEqual((run["runs"][0]["plan"], run["runs"][0]["finished_at"], run["runs"][0]["ledgers"]),
                         (self.sha, "2026-12-02T10:00:00.000Z", [want]))
        lines = [e for e in self.events("migrate") if e.get("ledger") == "r-key"]
        self.assertEqual(len(lines), 1)
        for key in ("prefix", "status", "sha256", "lines", "parsed", "imported", "unparsed", "duplicates"):
            self.assertEqual(lines[0].get(key), want[key], key)
        self.assertEqual((read(self.path), os.stat(self.path).st_mtime_ns), self.before)

    def test_i2_second_run_is_refused(self):
        self.fixture()
        code, got = self.pa_json("migrate", "run", "--plan", self.sha)
        self.assertEqual((code, got.get("status"), got.get("reason"), got.get("prefixes")),
                         (1, "refused", "already_imported", ["RX"]))
        self.assertEqual(self.rows(self.db, "SELECT count(*) AS n FROM entries"), [{"n": 5}])


if __name__ == "__main__":
    unittest.main()
