"""Example test of step 1 of s4-import-install (contract clauses C1-A, C1-B, C1-C, C1-F, C1-G, C1-H).

`pa migrate plan` prints the sha256 of plan.json. `pa migrate run --plan <sha>` refuses
no_plan and plan_stale, and an accepted run first writes the three backups.
"""
import hashlib
import os
import re
import sqlite3
import tarfile
import unittest

from pa_harness import NOW, PaCase, mode

STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")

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
        self.stub("claude", 'echo "2.1.326 (Claude Code)"')
        for name in STUBS:
            self.stub(name, "exit 0")
        self.state = os.path.join(self.fake_home, ".local", "state", "claude-handoffs")
        self.settings = os.path.join(self.claude, "settings.json")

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

    def ledger(self, key, content):
        """One 0.25 ledger, and two other files of the 0.25 state folder."""
        folder = os.path.join(self.state, "projects", key)
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, "decisions.md")
        with open(path, "w", encoding="utf-8") as f:
            f.write(content)
        os.makedirs(os.path.join(self.state, "recall"), exist_ok=True)
        for name, data in (("abc-latest.md", b"# handoff\n"), (os.path.join("recall", "x.db"), b"\x00\x01recall")):
            with open(os.path.join(self.state, name), "wb") as f:
                f.write(data)
        return path

    def plan(self):
        """pa migrate plan; returns the hash of its sha256 line."""
        code, out, _ = self.pa("migrate", "plan")
        self.assertEqual(code, 0)
        found = re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out)
        self.assertEqual(len(found), 1, "one sha256 line")
        return found[0]

    def refused(self, reason, *args, **kw):
        code, got = self.pa_json(*args, **kw)
        self.assertEqual((code, got.get("status"), got.get("reason")), (1, "refused", reason))
        return got


class S4Step1Example(S4Case):
    def fixture(self):
        self.ledger("a-key", SAMPLE.replace("/Users/o/r", "/Users/o/alpha"))
        self.path_b = self.ledger("b-key", SAMPLE.replace("/Users/o/r", "/Users/o/beta"))
        with open(self.settings, "w", encoding="utf-8") as f:
            f.write('{"model": "opus"}\n')

    def state_files(self):
        out = {}
        for folder, _, names in os.walk(self.state):
            for name in names:
                path = os.path.join(folder, name)
                out["claude-handoffs/" + os.path.relpath(path, self.state)] = read(path)
        return out

    def test_i1_plan_prints_the_hash_of_plan_json(self):
        self.fixture()
        code, out, _ = self.pa("migrate", "plan")
        self.assertEqual(code, 0)
        self.assertTrue(out.splitlines()[0].endswith(": 2 ledgers"))
        self.assertEqual(re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out),
                         [sha256(read(os.path.join(self.home, "migrate", "plan.json")))])

    def test_i1_run_refuses_no_plan_and_plan_stale(self):
        self.fixture()
        self.refused("no_plan", "migrate", "run", "--plan", "0" * 64)
        self.assertEqual(self.pa("migrate", "run")[0], 2)
        sha = self.plan()
        self.refused("plan_stale", "migrate", "run", "--plan", "0" * 64)
        with open(self.path_b, "a", encoding="utf-8") as f:
            f.write("- D6 [2026-11-09] one more line\n")
        self.refused("plan_stale", "migrate", "run", "--plan", sha)
        backups = os.path.join(self.home, "backups")
        self.assertTrue(not os.path.exists(backups) or os.listdir(backups) == [])

    def test_i1_accepted_run_writes_the_three_backups(self):
        self.fixture()
        self.pa("list", "--project", "ALL")
        before = self.rows(self.common_db(), "SELECT * FROM projects ORDER BY id")
        files = self.state_files()
        sha = self.plan()
        code, got = self.pa_json("migrate", "run", "--plan", sha)
        self.assertEqual((code, got["status"], got["plan"]), (0, "applied", sha))
        backups = os.path.join(self.home, "backups")
        self.assertEqual(mode(backups), 0o700)

        tar = os.path.join(backups, "lh025-20261202T100000Z.tar")
        self.assertEqual(got["backup"]["tar"], tar)
        self.assertEqual(mode(tar), 0o600)
        with tarfile.open(tar) as t:
            members = {m.name: t.extractfile(m).read() for m in t.getmembers() if m.isfile()}
        self.assertEqual(members, files)

        copy = os.path.join(backups, "lh025-20261202T100000Z.settings.json")
        self.assertEqual(got["backup"]["settings"], copy)
        self.assertEqual((mode(copy), read(copy)), (0o600, read(self.settings)))

        stores = os.path.join(backups, "pre-import-20261202T100000Z")
        self.assertEqual(got["backup"]["stores"], stores)
        self.assertEqual((mode(stores), os.listdir(stores)), (0o700, ["common.db"]))
        self.assertEqual(mode(os.path.join(stores, "common.db")), 0o600)
        con = sqlite3.connect(os.path.join(stores, "common.db"))
        try:
            con.row_factory = sqlite3.Row
            self.assertEqual([dict(r) for r in con.execute("SELECT * FROM projects ORDER BY id")], before)
        finally:
            con.close()
        self.assertEqual(self.state_files(), files)


if __name__ == "__main__":
    unittest.main()
