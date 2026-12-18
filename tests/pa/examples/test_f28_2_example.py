"""Example test of step 2 of f28-guard-pins (contract clauses P2-A, P2-B, P2-C, P2-D, P2-H; rulings F28-U1 to F28-U6).

`pa uninstall` acts only on the paths that it computes itself: settings.json and commands/pa.md under
PA_CLAUDE_HOME. A record (install.json) that names another path is refused with
`install_record_mismatch`, and the refusal changes no file. With `--from-backup` the backup of the
record, with links resolved, must be a regular file directly in PA_HOME/backups.

1. A record whose `settings` names another file: `pa uninstall --from-backup` refuses. The binary
   before this work writes the backup bytes over that file.
2. The same record with the plain form: `pa uninstall` refuses. The binary before this work rewrites
   that file.
3. A record whose `command_file` names another file with a matching `command_sha256`: `pa uninstall`
   refuses. The binary before this work deletes that file.
4. A record whose `backup` is a link in PA_HOME/backups to a file outside it: `pa uninstall
   --from-backup` refuses. The binary before this work writes the outside bytes into settings.json.
5. An honest record, but settings.json itself was replaced by a link to another file (owner decision
   D24, ruling F28-U6): both forms refuse, and the link and its target stay as they are. The binary
   before this work writes through the link into that file.
6. An honest record, but the folder `commands` was replaced by a link to another folder that holds a
   pa.md, with a matching `command_sha256` (ruling D33, F28-U6): `pa uninstall` refuses. The binary
   before this work deletes the pa.md of that other folder.
"""
import hashlib
import json
import os
import re
import unittest

from pa_harness import NOW, PaCase

LATER = "2026-12-02T11:00:00Z"
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")

SAMPLE = """# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D3 [2026-11-08] [task] write the README
"""


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    with open(path, "rb") as f:
        return f.read()


def write(path, data):
    with open(path, "wb") as f:
        f.write(data)


def old_settings():
    """A settings.json of the owner from before the install."""
    return {"permissions": {"allow": ["Bash(ls:*)"]}, "model": "opus",
            "hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [
                {"type": "command", "command": "/usr/local/bin/dcg", "timeout": 5}]}]}}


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


class F28Step2Example(F28Case):
    def fixture(self):
        """A finished import and a real `pa install --capture` with a backup of the old settings.json."""
        write(self.settings, (json.dumps(old_settings(), indent=2) + "\n").encode("utf-8"))
        self.ledger("r-key", SAMPLE)
        self.assertEqual(self.pa("migrate", "run", "--plan", self.plan())[0], 0)
        code, self.installed = self.pa_json("install", "--capture")
        self.assertEqual((code, self.installed["status"]), (0, "applied"))
        self.assertEqual((self.installed["settings"], self.installed["command_file"]), (self.settings, self.command))
        self.assertEqual(os.path.dirname(self.installed["backup"]), self.backups)
        self.outside = os.path.join(self.t, "outside")
        os.makedirs(self.outside)

    def forge(self, **fields):
        """Write install.json again with the given fields changed, as a model with a Write tool can."""
        rec = json.loads(read(self.record))
        rec.update(fields)
        write(self.record, (json.dumps(rec, indent=2) + "\n").encode("utf-8"))

    def snapshot(self):
        """Everything that a refusal must leave as it is (contract F28-R2): files by bytes, stores by rows."""
        home = self.tree(self.home)
        home.pop(os.path.join("logs", "events.jsonl"), None)  # the log may get lines
        return (self.tree(self.claude), home, self.tree(self.outside), self.row_dump())

    def assert_mismatch(self, fields, *args):
        """The run refuses with the named fields, exits 1, and changes no file under T."""
        before = self.snapshot()
        code, got = self.pa_json(*args, now=LATER)
        self.assertEqual((code, got), (1, {"status": "refused", "reason": "install_record_mismatch", "fields": fields}))
        self.assertEqual(self.events("uninstall"), [])  # a refusal writes no uninstall log line (F28-R2)
        self.assertEqual(self.snapshot(), before)
        self.assert_no_stub_ran()

    def test_p2_from_backup_refuses_a_forged_settings_path(self):
        self.fixture()
        victim = os.path.join(self.outside, "victim.db")
        write(victim, b"store bytes that pa must not touch\n")
        self.forge(settings=victim, settings_sha256_after=sha256(read(victim)))
        self.assert_mismatch(["settings"], "uninstall", "--from-backup")

    def test_p2_plain_uninstall_refuses_a_forged_settings_path(self):
        self.fixture()
        victim = os.path.join(self.outside, "other.json")
        write(victim, b'{"hooks":{},   "keep": "these bytes"}')
        self.forge(settings=victim)
        self.assert_mismatch(["settings"], "uninstall")

    def test_p2_uninstall_refuses_a_forged_command_file(self):
        self.fixture()
        victim = os.path.join(self.outside, "transcript.jsonl")
        write(victim, b'{"type":"user"}\n')
        self.forge(command_file=victim, command_sha256=sha256(read(victim)))
        self.assert_mismatch(["command_file"], "uninstall")
        self.assert_mismatch(["command_file"], "uninstall", "--from-backup")

    def test_p2_from_backup_refuses_a_backup_link_to_an_outside_file(self):
        self.fixture()
        evil = os.path.join(self.outside, "evil.json")
        write(evil, b'{"hooks":{"PreToolUse":[]}}\n')
        link = os.path.join(self.backups, "settings-20261202T100000Z-9.json")
        os.symlink(evil, link)
        self.forge(backup=link)
        self.assert_mismatch(["backup"], "uninstall", "--from-backup")
        # The honest record still works: the saved bytes come back.
        self.forge(backup=self.installed["backup"])
        code, got = self.pa_json("uninstall", "--from-backup", now=LATER)
        self.assertEqual((code, got["status"], got["from_backup"]), (0, "applied", True))
        self.assertEqual(json.loads(read(self.settings)), old_settings())
        self.assertEqual((os.path.exists(self.command), os.path.exists(self.record)), (False, False))

    def test_p2_uninstall_refuses_a_settings_file_that_is_a_link(self):
        self.fixture()
        victim = os.path.join(self.outside, "victim.json")
        write(victim, b'{"keep": "these bytes"}\n')
        os.remove(self.settings)
        os.symlink(victim, self.settings)
        self.forge(settings_sha256_after=sha256(read(victim)))  # the record keeps its honest paths
        self.assert_mismatch(["settings"], "uninstall", "--from-backup")
        self.assert_mismatch(["settings"], "uninstall")
        self.assertEqual((os.readlink(self.settings), read(victim)), (victim, b'{"keep": "these bytes"}\n'))
        # With a forged command_file too, one refusal names both fields.
        self.forge(command_file=victim, command_sha256=sha256(read(victim)))
        self.assert_mismatch(["command_file", "settings"], "uninstall")

    def test_p2_uninstall_refuses_a_commands_folder_that_is_a_link(self):
        self.fixture()
        folder = os.path.join(self.outside, "cmds")
        os.makedirs(folder)
        victim = os.path.join(folder, "pa.md")
        write(victim, b"a command file of another tool\n")
        os.remove(self.command)
        os.rmdir(os.path.dirname(self.command))
        os.symlink(folder, os.path.dirname(self.command))
        self.forge(command_sha256=sha256(read(victim)))  # the record keeps its honest paths
        self.assert_mismatch(["command_file"], "uninstall")
        self.assert_mismatch(["command_file"], "uninstall", "--from-backup")
        self.assertEqual(read(victim), b"a command file of another tool\n")


if __name__ == "__main__":
    unittest.main()
