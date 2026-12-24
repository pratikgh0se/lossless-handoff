"""Example test of step 1 of f28-guard-pins (contract clauses P1-A, P1-B, P1-C; rulings F28-H1 to F28-H5).

`pa migrate run` holds each imported rule and decision for the owner review: the row is `proposed`
with `imported_unverified = 1` (owner decision D191; it replaces "status active" of LLD 12.3).

1. The rows of an import: an `act` or `nowhy` line of kind rule or decision is proposed, hold 0, trust
   imported, priority important; a task stays active; a SUPERSEDED or RESOLVED line stays archived.
   The binary before this work writes the rule and the decision as active.
2. `pa migrate status` counts a held rule as an imported rule that waits for its review.
3. The start block of a later chat shows the held rule with the mark ` (proposed)` and counts it as
   proposed in its title. The binary before this work shows it as an active rule with no mark.
"""
import hashlib
import json
import os
import re
import unittest

from pa_harness import NOW, PaCase

SID = "sess-f28-0003"
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")

LINES = """- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fix the build | was: fixed in PR 12
- D5 [2026-11-08] [task] write the README
- D6 [2026-11-09] keep the changelog short
"""


def content_hash(kind, text, why, priority, status, hold=0, rev=1):
    raw = "%s|%s|%s|%s|%s|%d|%d" % (kind, text, why, priority, status, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    with open(path, "rb") as f:
        return f.read()


def write(path, data):
    with open(path, "wb") as f:
        f.write(data)


class F28Case(PaCase):
    """Harness rules of contract section 3: stubs first on PATH, PA_NO_LAUNCHD=1, a temp HOME."""

    def setUp(self):
        super().setUp()
        self.bin = os.path.realpath(self.bin)
        self.bin_dir = os.path.join(self.t, "bin")
        self.calls = os.path.join(self.t, "calls")
        os.makedirs(self.bin_dir)
        os.makedirs(self.calls)
        self.stub("claude", 'echo "2.1.326 (Claude Code)"')
        for name in STUBS:
            self.stub(name, "exit 0")
        self.state = os.path.join(self.fake_home, ".local", "state", "claude-handoffs")
        self.settings = os.path.join(self.claude, "settings.json")
        self.command = os.path.join(self.claude, "commands", "pa.md")
        self.record = os.path.join(self.home, "install.json")
        self.backups = os.path.join(self.home, "backups")

    def stub(self, name, body):
        path = os.path.join(self.bin_dir, name)
        with open(path, "w", encoding="utf-8") as f:
            f.write('#!/bin/sh\necho "$@" >> "%s/%s"\n%s\n' % (self.calls, name, body))
        os.chmod(path, 0o755)

    def env(self, now=NOW, **extra):
        e = super().env(now, **extra)
        e["PATH"] = self.bin_dir + ":" + e["PATH"]
        e.setdefault("PA_NO_LAUNCHD", "1")
        e.setdefault("PA_CLAUDE_BIN", os.path.join(self.bin_dir, "claude"))
        return e

    def assert_no_stub_ran(self):
        for name in STUBS:
            self.assertFalse(os.path.exists(os.path.join(self.calls, name)), name + " was run")
        self.assertFalse(os.path.exists(os.path.join(self.fake_home, "Library")))

    def ledger(self, key, content):
        folder = os.path.join(self.state, "projects", key)
        os.makedirs(folder, exist_ok=True)
        write(os.path.join(folder, "decisions.md"), content.encode("utf-8"))

    def plan(self, *args):
        """pa migrate plan; returns the hash of its sha256 line."""
        code, out, _ = self.pa("migrate", "plan", *args)
        self.assertEqual(code, 0)
        found = re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out)
        self.assertEqual(len(found), 1, "one sha256 line")
        return found[0]

    def tree(self, folder):
        """The tree dump of contract section 3: {relative path: bytes, or the link target of a link}.

        A store file (*.db) and its side files (-wal, -shm) are left out: a test compares rows, not bytes.
        """
        out = {}
        for base, dirs, files in os.walk(folder):
            for name in sorted(dirs + files):
                path = os.path.join(base, name)
                rel = os.path.relpath(path, folder)
                if name.endswith((".db", "-wal", "-shm")):
                    continue
                if os.path.islink(path):
                    out[rel] = "link:" + os.readlink(path)
                elif os.path.isfile(path):
                    out[rel] = read(path)
        return out

    def row_dump(self):
        """The row dump of contract section 3: the rows of every table of every stores/*.db file."""
        stores = os.path.join(self.home, "stores")
        dump = {}
        for name in sorted(os.listdir(stores)):
            if not name.endswith(".db"):
                continue
            db = os.path.join(stores, name)
            tables = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                   "AND name NOT LIKE 'entries_fts%' AND name NOT LIKE 'sqlite_%'")]
            dump[name] = {t: sorted(repr(sorted(r.items())) for r in self.rows(db, "SELECT * FROM %s" % t))
                          for t in sorted(tables)}
        return dump


class F28Step1Example(F28Case):
    def fixture(self, live=False):
        if live:  # the test writes config.json before the first pa run (S2 ruling T1)
            os.makedirs(self.home, mode=0o700)
            write(os.path.join(self.home, "config.json"), b'{"mode":"live"}')
            os.chmod(os.path.join(self.home, "config.json"), 0o600)
        self.root = self.git_root("r")
        self.ledger("r-key", "# Project decisions: %s\n%s" % (self.root, LINES))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan())
        self.assertEqual((code, got["status"], got["ledgers"][0]["imported"]), (0, "applied", 6))
        self.prefix = got["ledgers"][0]["prefix"]
        self.db = self.project_db(self.root)

    def test_p1_imported_rules_and_decisions_are_proposed(self):
        self.fixture()
        want = {  # num: (kind, text, why, status, priority)
            1: ("rule", "No Claude traces in git", "owner rule", "proposed", "important"),
            2: ("decision", "use port 8080", "", "archived", "important"),
            3: ("decision", "use port 9090", "8080 is taken", "proposed", "important"),
            4: ("decision", "fix the build", "", "archived", "important"),
            5: ("task", "write the README", "", "active", "normal"),
            6: ("decision", "keep the changelog short", "", "proposed", "important"),
        }
        rows = {r["num"]: r for r in self.rows(self.db, "SELECT * FROM entries")}
        self.assertEqual(sorted(rows), sorted(want))
        for num, (kind, text, why, status, priority) in want.items():
            r = rows[num]
            self.assertEqual((r["id"], r["kind"], r["text"], r["why"], r["status"], r["priority"]),
                             ("%s-D%d" % (self.prefix, num), kind, text, why, status, priority), num)
            self.assertEqual((r["hold"], r["trust"], r["origin"], r["imported_unverified"], r["rev"], r["changed_chain"]),
                             (0, "imported", "migration", 1, 1, "migration"), num)
            self.assertEqual(r["content_hash"], content_hash(kind, text, why, priority, status), num)
        self.assertEqual((rows[1]["status_source"], rows[3]["status_source"], rows[2]["status_source"]),
                         (None, None, "import:superseded"))
        # The imported quote stays an unverified source; no question is made for a held row.
        self.assertEqual(self.rows(self.db, "SELECT entry_id, source_kind, verified FROM sources"),
                         [{"entry_id": self.prefix + "-D1", "source_kind": "imported", "verified": 0}])
        self.assertEqual(self.rows(self.db, "SELECT id FROM questions"), [])

    def test_p1_status_counts_a_held_rule(self):
        self.fixture()
        code, got = self.pa_json("migrate", "status")
        self.assertEqual((code, got["import_done"], got["rules_total"], got["rules_reviewed"], got["switch_ready"]),
                         (0, True, 1, 0, False))
        # An interactive chat of the last 30 days makes the project active: its held rule is not reviewed.
        path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there")])
        self.assertEqual(self.hook_prompt(SID, self.root, path, "hello there")[0], 0)
        self.assertEqual(self.pa_json("migrate", "status")[1]["active_projects_unreviewed"], [self.prefix])

    def test_p1_start_block_shows_the_held_rule_as_proposed(self):
        self.fixture(live=True)
        path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there")])
        stdin = json.dumps({"session_id": SID, "transcript_path": path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now="2026-12-02T10:01:00Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        block = json.loads(out)["hookSpecificOutput"]["additionalContext"]
        lines = block.split("\n")
        self.assertIn(" · 0 critical · 1 active · 3 proposed · PA-R", lines[0])
        self.assertIn("- %s-D1 [rule] No Claude traces in git (proposed) [imported, not reviewed]" % self.prefix, lines)
        self.assertIn("- %s-D3 [decision] use port 9090 (proposed) [imported, not reviewed]" % self.prefix, lines)
        self.assertEqual([l for l in lines if l.startswith("- %s-D5 " % self.prefix) and "(proposed)" in l], [])


if __name__ == "__main__":
    unittest.main()
