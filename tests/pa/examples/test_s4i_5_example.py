"""Example test of step 5 of s4-import-install (contract clauses C5-A, C5-C, C5-D, C5-E, C5-F, C5-H, C5-J).

`pa install --capture` refuses `wrong_stage` before a finished migrate run. After one it
adds exactly the 7 pa groups of ruling P17 and keeps every other entry (rulings P19 to P23).
"""
import hashlib
import json
import os
import plistlib
import re
import unittest

from pa_harness import NOW, PROBES, PaCase, mode

STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")

SAMPLE = """# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fixed in PR 12 | was: fix the build
- D5 [2026-11-08] [task] write the README
"""

EVENTS = (("SessionStart", "startup|resume|clear|compact", "session-start"), ("UserPromptSubmit", None, "prompt"),
          ("PostToolUse", "Bash|AskUserQuestion", "post-tool"), ("PostToolUseFailure", "Bash", "post-tool-failure"),
          ("PreCompact", None, "pre-compact"), ("SessionEnd", None, "session-end"),
          ("PreToolUse", "Bash|Write|Edit|Task|Agent", "pre-tool"))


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


def pa_group(path, matcher, word):
    """One pa group of ruling P17, keys in the P17 order."""
    group = {} if matcher is None else {"matcher": matcher}
    group["hooks"] = [handler("%s hook %s" % (path, word), 10)]
    return group


def ordered(text):
    """JSON with key order (harness rule "equal with key order")."""
    return json.loads(text, object_pairs_hook=lambda pairs: ("o", pairs))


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


class S4Step5Example(S4Case):
    def fixture(self, run=True):
        self.old = old_settings()
        with open(self.settings, "w", encoding="utf-8") as f:
            f.write(canonical(self.old))
        self.old_bytes = read(self.settings)
        self.ledger("r-key", SAMPLE)
        sha = self.plan()
        if run:
            self.assertEqual(self.pa("migrate", "run", "--plan", sha)[0], 0)

    def test_i5_wrong_stage_before_a_migrate_run(self):
        self.fixture(run=False)
        self.refused("wrong_stage", "install", "--capture")
        self.refused("wrong_stage", "install", "--capture", "--dry-run")
        self.assertEqual(self.pa("install")[0], 2)
        self.assertEqual(read(self.settings), self.old_bytes)
        self.assertFalse(os.path.exists(os.path.join(self.home, "install.json")))
        self.assertFalse(os.path.exists(os.path.join(self.claude, "commands")))

    def test_i5_dry_run_changes_nothing(self):
        self.fixture()
        backups = sorted(os.listdir(os.path.join(self.home, "backups")))
        code, dry = self.pa_json("install", "--capture", "--dry-run")
        self.assertEqual((code, dry["status"], dry["dry_run"], dry["backup"]), (0, "dry_run", True, None))
        self.assertEqual(len(dry["added"]), 7)
        self.assertEqual(read(self.settings), self.old_bytes)
        self.assertEqual(sorted(os.listdir(os.path.join(self.home, "backups"))), backups)
        self.assertFalse(os.path.exists(os.path.join(self.home, "install.json")))
        self.assertFalse(os.path.exists(os.path.join(self.claude, "commands")))
        code, got = self.pa_json("install", "--capture")
        self.assertEqual((code, got["added"], got["diff"]), (0, dry["added"], dry["diff"]))
        self.assert_no_stub_ran()

    def test_i5_install_adds_exactly_the_pa_groups(self):
        self.fixture()
        os.chmod(self.settings, 0o644)
        code, got = self.pa_json("install", "--capture")
        self.assertEqual((code, got["status"], got["dry_run"]), (0, "applied", False))
        path = got["pa"]
        self.assertTrue(os.path.isabs(path))
        self.assertEqual(os.path.realpath(path), self.bin)

        text = read(self.settings).decode("utf-8")
        new = json.loads(text)
        want = old_settings()
        for event, matcher, word in EVENTS:
            want["hooks"].setdefault(event, []).append(pa_group(path, matcher, word))
        self.assertEqual(ordered(text), ordered(canonical(want)))  # values and key order (C5-C, C5-D)
        self.assertEqual(text, canonical(want))
        self.assertEqual(new["statusLine"], self.old["statusLine"])
        self.assertNotIn("nudge", text)
        self.assertEqual(mode(self.settings), 0o644)
        self.assertEqual(got["added"], [{"event": event, "matcher": matcher, "command": "%s hook %s" % (path, word),
                                         "timeout": 10} for event, matcher, word in EVENTS])

        backup = os.path.join(self.home, "backups", "settings-20261202T100000Z.json")
        self.assertEqual(got["backup"], backup)
        self.assertEqual((mode(backup), read(backup)), (0o600, self.old_bytes))
        record = json.loads(read(os.path.join(self.home, "install.json")))
        self.assertEqual((record["mode"], record["pa"], record["backup"], record["added"], record["launchd"]),
                         ("capture", path, backup, got["added"], "skipped"))
        self.assertEqual((record["settings_sha256_before"], record["settings_sha256_after"]),
                         (sha256(self.old_bytes), sha256(text.encode("utf-8"))))
        self.assertEqual(record["created"], {"hooks_key": False,
                                             "events": ["UserPromptSubmit", "PostToolUse", "PostToolUseFailure"]})

        command = os.path.join(self.claude, "commands", "pa.md")
        self.assertEqual(read(command).decode("utf-8"), "---\ndescription: Run a Plot Armor command\n---\n"
                         "Run `%s $ARGUMENTS` with the Bash tool and show its output as it is.\n" % path)
        hooks = [c for c in got["doctor"]["checks"] if c["name"] == "hooks"]
        self.assertEqual((got["doctor"]["ok"], hooks[0]["state"]), (True, "installed"))

        launchd = got["launchd"]
        self.assertEqual((launchd["label"], launchd["state"]), ("com.plotarmor.nightly", "skipped"))
        self.assertEqual(launchd["plist"],
                         os.path.join(self.fake_home, "Library", "LaunchAgents", "com.plotarmor.nightly.plist"))
        plist = plistlib.loads(launchd["plist_text"].encode("utf-8"))
        self.assertEqual((plist["Label"], plist["ProgramArguments"], plist["StartCalendarInterval"]),
                         ("com.plotarmor.nightly", [path, "nightly"], {"Hour": 3, "Minute": 30}))
        self.assert_no_stub_ran()


if __name__ == "__main__":
    unittest.main()
