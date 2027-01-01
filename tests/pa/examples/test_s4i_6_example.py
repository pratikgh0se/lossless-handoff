"""Example test of step 6 of s4-import-install (contract clauses C6-A, C6-C, C6-E, C6-F).

`pa uninstall` removes exactly the recorded pa groups, so settings.json is byte-equal to
the file before the install. `--from-backup` refuses when settings.json changed (ruling P25).
"""
import json
import os
import re
import unittest

from pa_harness import NOW, PROBES, PaCase

LATER = "2026-12-02T11:00:00Z"
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")

SAMPLE = """# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fix the build | was: fixed in PR 12
- D5 [2026-11-08] [task] write the README
"""


def handler(command, timeout):
    return {"type": "command", "command": command, "timeout": timeout}


def old_settings():
    """The 0.25 fixture of contract section 3."""
    return {
        "permissions": {"allow": ["Bash(ls:*)"], "defaultMode": "acceptEdits"},
        "model": "opus",
        "hooks": {
            "PreCompact": [{"hooks": [handler("python3 /h/precompact-handoff.py", 150)]}],
            "SessionStart": [{"matcher": "compact", "hooks": [handler("python3 /h/postcompact-inject.py --part 1", 10)]},
                             {"matcher": "startup", "hooks": [handler("python3 /h/postcompact-inject.py --check", 5)]}],
            "SessionEnd": [{"hooks": [handler("python3 /h/recall.py session-end", 5)]}],
            "PreToolUse": [{"matcher": "Bash", "hooks": [handler("/usr/local/bin/dcg", 5)]}]},
        "statusLine": {"type": "command", "command": "python3 /h/status.py"},
        "note": "café <a&b>",
    }


def canonical(obj):
    return json.dumps(obj, indent=2, ensure_ascii=False) + "\n"


def ordered(text):
    """JSON with key order (harness rule "equal with key order")."""
    return json.loads(text, object_pairs_hook=lambda pairs: ("o", pairs))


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
            f.write('#!/bin/sh\necho "${ANTHROPIC_BASE_URL:+${ANTHROPIC_BASE_URL%%:*} }$@" >> "%s/%s"\n%s\n'
                    % (self.calls, name, body))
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
        record = os.path.join(self.calls, "claude")
        if os.path.exists(record):
            with open(record, encoding="utf-8") as f:
                self.assertEqual({line.strip() for line in f} - set(PROBES), {"--version"})
        self.assertFalse(os.path.exists(os.path.join(self.fake_home, "Library")))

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

    def refused(self, reason, *args, **kw):
        code, got = self.pa_json(*args, **kw)
        self.assertEqual((code, got.get("status"), got.get("reason")), (1, "refused", reason))
        return got


class S4Step6Example(S4Case):
    def fixture(self):
        with open(self.settings, "w", encoding="utf-8") as f:
            f.write(canonical(old_settings()))
        self.old_bytes = read(self.settings)
        self.ledger("r-key", SAMPLE)
        self.assertEqual(self.pa("migrate", "run", "--plan", self.plan())[0], 0)
        code, self.installed = self.pa_json("install", "--capture")
        self.assertEqual((code, self.installed["status"]), (0, "applied"))
        self.command = os.path.join(self.claude, "commands", "pa.md")
        self.record = os.path.join(self.home, "install.json")

    def stores(self):
        folder = os.path.join(self.home, "stores")
        return {name: self.rows(os.path.join(folder, name), "SELECT id, text, status FROM entries ORDER BY id")
                for name in sorted(os.listdir(folder)) if name.endswith(".db")}

    def test_i6_uninstall_gives_back_the_old_settings(self):
        self.fixture()
        stores, backup = self.stores(), read(self.installed["backup"])
        code, got = self.pa_json("uninstall", now=LATER)
        self.assertEqual((code, got["status"], got["from_backup"], got["missing"]), (0, "applied", False, []))
        self.assertEqual(got["removed"], self.installed["added"])
        self.assertEqual(read(self.settings), self.old_bytes)
        self.assertEqual((got["command_file"], os.path.exists(self.command), os.path.exists(self.record)),
                         ("removed", False, False))
        self.assertEqual(got["launchd"]["state"], "skipped")
        self.assertEqual((self.stores(), read(self.installed["backup"])), (stores, backup))
        self.assertEqual(self.pa_json("migrate", "status")[1]["import_done"], True)
        self.refused("not_installed", "uninstall", now=LATER)
        self.assert_no_stub_ran()

    def test_i6_from_backup_refuses_a_changed_file(self):
        self.fixture()
        changed = json.loads(read(self.settings))
        changed["later"] = 1
        with open(self.settings, "w", encoding="utf-8") as f:
            f.write(canonical(changed))
        now = read(self.settings)
        got = self.refused("settings_changed", "uninstall", "--from-backup", now=LATER)
        self.assertTrue(any(line.startswith("+") and "later" in line for line in got["diff"].splitlines()))
        self.assertEqual((read(self.settings), os.path.exists(self.command), os.path.exists(self.record)), (now, True, True))
        self.assertEqual(self.pa("uninstall", now=LATER)[0], 0)  # the plain form still works
        want = old_settings()
        want["later"] = 1
        self.assertEqual(ordered(read(self.settings).decode("utf-8")), ordered(canonical(want)))

    def test_i6_from_backup_restores_the_saved_bytes(self):
        self.fixture()
        code, got = self.pa_json("uninstall", "--from-backup", now=LATER)
        self.assertEqual((code, got["status"], got["from_backup"]), (0, "applied", True))
        self.assertEqual(read(self.settings), self.old_bytes)
        self.assertEqual((os.path.exists(self.command), os.path.exists(self.record)), (False, False))
        self.assert_no_stub_ran()


if __name__ == "__main__":
    unittest.main()
