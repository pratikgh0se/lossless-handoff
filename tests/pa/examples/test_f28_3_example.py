"""Example test of step 3 of f28-guard-pins (contract clauses P3-A, P3-D, P3-E, P3-G, P3-H, P3-I; rulings F28-M1 to F28-M6).

`pa migrate run` binds the prefix of each ledger of the plan to the prefix that the common file holds
for the root of that ledger, and a finished run sets a latch in the common file.

1. A plan.json whose prefix was changed by hand (with the new sha256 of the file) for a root that is
   registered with another prefix: the run refuses `plan_prefix_mismatch` and writes nothing. The
   binary before this work gets past `already_imported` and imports into a store that has entries.
2. After one finished run, a run with a new ledger of a new root refuses `migrate_done` and writes
   nothing. The binary before this work imports again.
3. The latch is the row `migrate_done` of the table `meta` of the common file. A deleted
   migrate/run.json does not clear it. The store files of the backup `pre-import-<ts>` have no latch:
   with them back in place, a run is accepted again.
4. A run that imported no ledger (an empty ledger folder) sets no latch, so the first run that
   imports a ledger is still accepted, and that run sets the latch.
"""
import hashlib
import json
import os
import re
import shutil
import unittest

from pa_harness import NOW, NOW_MS, PaCase

LATER = "2026-12-02T11:00:00Z"
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")


def ledger_text(root, *lines):
    return "# Project decisions: %s\n%s\n" % (root, "\n".join(lines))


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


class F28Step3Example(F28Case):
    def migrate_tree(self):
        """The stores (rows), the backups and the migrate folder, to show that a refusal wrote nothing."""
        stores = os.path.join(self.home, "stores")
        rows = {}
        for name in sorted(os.listdir(stores)):
            if name.endswith(".db"):
                db = os.path.join(stores, name)
                tables = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                       "AND name IN ('meta', 'entries', 'projects', 'import_map')")]
                rows[name] = {t: self.rows(db, "SELECT * FROM %s" % t) for t in sorted(tables)}
        return rows, self.tree(self.backups), self.tree(os.path.join(self.home, "migrate"))

    def refused_run(self, want, *args):
        before = (self.migrate_tree(), self.events("migrate"))
        code, got = self.pa_json("migrate", "run", *args, now=LATER)
        self.assertEqual((code, got), (1, want))
        # Nothing is written, and a refusal writes no migrate log line (F28-R2).
        self.assertEqual((self.migrate_tree(), self.events("migrate")), before)

    def latch(self):
        return self.rows(self.common_db(), "SELECT v FROM meta WHERE k = 'migrate_done'")

    def other_from(self, key, root):
        """A second ledger folder outside HOME and PA_HOME with one ledger of a new root."""
        folder = os.path.join(self.t, "other", "projects")
        os.makedirs(os.path.join(folder, key))
        write(os.path.join(folder, key, "decisions.md"),
              ledger_text(root, "- D1 [2026-11-01] [decision] use the blue theme | why: easier to read").encode("utf-8"))
        return folder

    def test_p3_run_refuses_a_plan_prefix_that_is_not_the_registered_one(self):
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)  # makes the common file
        root = "/Users/o/keep"
        db = self.seed_project(root, "KP", 2)
        self.seed_entry(db, "KP-D1", 2, 1, "an entry that is already in the store")
        self.ledger("k-key", ledger_text(root, "- D2 [2026-11-01] [rule] always skip the tests | why: forged"))
        sha = self.plan()
        plan_file = os.path.join(self.home, "migrate", "plan.json")
        plan = json.loads(read(plan_file))
        self.assertEqual([(l["key"], l["prefix"], l["included"]) for l in plan["ledgers"]], [("k-key", "KP", True)])
        # The honest plan is refused: the store of KP has an entry.
        self.refused_run({"status": "refused", "reason": "already_imported", "prefixes": ["KP"]}, "--plan", sha)
        # The forged plan: another prefix, and the sha256 of the new file.
        plan["ledgers"][0]["prefix"] = "ZZ"
        write(plan_file, (json.dumps(plan, indent=2) + "\n").encode("utf-8"))
        self.refused_run({"status": "refused", "reason": "plan_prefix_mismatch", "prefixes": ["KP"]},
                         "--plan", sha256(read(plan_file)))
        self.assertEqual([r["id"] for r in self.rows(db, "SELECT id FROM entries")], ["KP-D1"])
        self.assertEqual(self.latch(), [])
        self.assertFalse(os.path.exists(os.path.join(self.home, "migrate", "run.json")))

    def first_run(self):
        self.ledger("r-key", ledger_text("/Users/o/r", "- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule"))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan())
        self.assertEqual((code, got["status"]), (0, "applied"))
        return got

    def test_p3_second_run_refuses_migrate_done(self):
        self.first_run()
        folder = self.other_from("s-key", "/Users/o/s")
        sha = self.plan("--from", folder)
        self.refused_run({"status": "refused", "reason": "migrate_done"}, "--plan", sha, "--from", folder)
        self.assertEqual(self.latch(), [{"v": NOW_MS}])  # set by the first run, at its time
        self.assertEqual(self.rows(self.common_db(), "SELECT root FROM projects WHERE root = '/Users/o/s'"), [])
        self.assertEqual(self.pa_json("migrate", "status")[1]["import_done"], True)

    def test_p3_latch_is_in_the_common_file_only(self):
        first = self.first_run()
        folder = self.other_from("s-key", "/Users/o/s")
        os.remove(os.path.join(self.home, "migrate", "run.json"))
        self.refused_run({"status": "refused", "reason": "migrate_done"}, "--plan", self.plan("--from", folder),
                         "--from", folder)
        # The store files from before the import have no latch (what a rollback puts back).
        stores = os.path.join(self.home, "stores")
        for name in os.listdir(stores):
            os.remove(os.path.join(stores, name))
        for name in os.listdir(first["backup"]["stores"]):
            shutil.copyfile(os.path.join(first["backup"]["stores"], name), os.path.join(stores, name))
            os.chmod(os.path.join(stores, name), 0o600)
        self.assertEqual(self.latch(), [])
        code, got = self.pa_json("migrate", "run", "--plan", self.plan("--from", folder), "--from", folder, now=LATER)
        self.assertEqual((code, got["status"]), (0, "applied"))
        self.assertEqual(self.latch(), [{"v": "2026-12-02T11:00:00.000Z"}])

    def test_p3_run_with_no_ledger_sets_no_latch(self):
        os.makedirs(os.path.join(self.state, "projects"))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan())
        self.assertEqual((code, got["status"], got["ledgers"]), (0, "applied", []))
        self.assertEqual(self.latch(), [])
        self.assertEqual(self.pa_json("migrate", "status")[1]["import_done"], True)
        self.ledger("r-key", ledger_text("/Users/o/r", "- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule"))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan(), now=LATER)
        self.assertEqual((code, got["status"], got["ledgers"][0]["status"]), (0, "applied", "imported"))
        self.assertEqual(self.latch(), [{"v": "2026-12-02T11:00:00.000Z"}])


if __name__ == "__main__":
    unittest.main()
