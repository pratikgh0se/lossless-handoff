"""Example test of step 3 of s4-import-install (contract clauses C3-A, C3-B, C3-D).

`pa migrate status` prints the 12.4 status JSON (ruling P15). The commands and flags of
later stages refuse `not_built` (ruling P4).
"""
import os
import re
import unittest

from pa_harness import NOW, PaCase

LATER = (("migrate", "fable-pass"), ("migrate", "rollback"),
         ("uninstall", "--purge"), ("uninstall", "--remove-md"))

SAMPLE = """# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fixed in PR 12 | was: fix the build
- D5 [2026-11-08] [task] write the README
"""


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
        self.settings = os.path.join(self.claude, "settings.json")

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


class S4Step3Example(S4Case):
    def test_i3_status_before_a_run(self):
        code, got = self.pa_json("migrate", "status")
        self.assertEqual(code, 0)
        self.assertEqual(got, {"import_done": False, "ledgers": [], "rules_total": 0, "rules_reviewed": 0,
                               "active_projects_unreviewed": [], "switch_ready": False})

    def test_i3_status_after_a_run(self):
        self.ledger("r-key", SAMPLE)
        code, run = self.pa_json("migrate", "run", "--plan", self.plan())
        self.assertEqual(code, 0)
        code, got = self.pa_json("migrate", "status")
        self.assertEqual(code, 0)
        self.assertEqual((got["import_done"], got["rules_total"], got["rules_reviewed"], got["active_projects_unreviewed"],
                          got["switch_ready"]), (True, 1, 0, [], False))
        self.assertEqual(len(got["ledgers"]), 1)
        for key in ("key", "prefix", "status", "sha256", "lines", "imported", "unparsed", "duplicates"):
            self.assertEqual(got["ledgers"][0][key], run["ledgers"][0][key], key)

    def test_i3_later_stage_commands_refuse_not_built(self):
        with open(self.settings, "w", encoding="utf-8") as f:
            f.write('{"model": "opus"}\n')
        self.pa("list", "--project", "ALL")
        for args in LATER:
            code, got = self.pa_json(*args)
            self.assertEqual((code, got), (1, {"status": "refused", "reason": "not_built"}), " ".join(args))
        self.assertEqual(self.pa_json("install", "--switch"), (1, {"status": "refused", "reason": "wrong_stage"}))
        self.assertEqual(read(self.settings), b'{"model": "opus"}\n')
        self.assertEqual(self.rows(self.common_db(), "SELECT count(*) AS n FROM questions"), [{"n": 0}])
        self.assertFalse(os.path.exists(os.path.join(self.home, "backups")))
        self.assertFalse(os.path.exists(os.path.join(self.home, "install.json")))
        self.assertEqual(os.listdir(self.calls), [])
        self.assertFalse(os.path.exists(os.path.join(self.fake_home, "Library")))


if __name__ == "__main__":
    unittest.main()
