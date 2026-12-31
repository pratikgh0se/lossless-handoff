"""Example test of step 4 of s4-import-install (contract clauses C4-A, C4-B, C4-D).

`pa doctor --json` prints 12 checks in a fixed order (rulings P16, P17) and exits 1 only
when a check fails.
"""
import json
import os
import unittest

from pa_harness import NOW, PROBES, PaCase

NAMES = ["binary", "claude", "stores", "hooks", "spool", "ollama", "pane", "distiller_flags", "md_files", "origin",
         "owner_input_skipped", "level_duplicate"]
# R-pa-143: no embed server answers, and the stub runs no settings hook
STATUS = {"ollama": "warn", "pane": "not available", "distiller_flags": "warn"}
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")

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


class S4Step4Example(S4Case):
    def doctor(self):
        code, got = self.pa_json("doctor", "--json")
        self.assertEqual([c["name"] for c in got["checks"]], NAMES)
        return code, got, {c["name"]: c for c in got["checks"]}

    def write_settings(self, obj):
        with open(self.settings, "w", encoding="utf-8") as f:
            f.write(canonical(obj))

    def with_pa_groups(self, leave_out=None):
        obj = old_settings()
        for event, matcher, word in EVENTS:
            if event != leave_out:
                obj["hooks"].setdefault(event, []).append(pa_group(self.bin, matcher, word))
        return obj

    def test_i4_shape_and_skipped_checks(self):
        code, got, checks = self.doctor()
        self.assertEqual((code, got["ok"]), (0, True))
        for name, check in checks.items():
            self.assertIsInstance(check["detail"], str)
            self.assertEqual(check["status"], STATUS.get(name, "ok"), name)
        self.assertNotEqual(checks["binary"]["detail"], "")
        self.assertEqual((checks["claude"]["version"], checks["hooks"]["state"]), ("2.1.326", "not_installed"))
        code, out, _ = self.pa("doctor")
        lines = out.splitlines()
        self.assertEqual((code, lines[-1]), (0, "doctor: ok"))
        for name, line in zip(NAMES, lines):
            self.assertTrue(line.startswith("%s: %s" % (name, STATUS.get(name, "ok"))), line)
        self.assert_no_stub_ran()

    def test_i4_old_claude_fails(self):
        self.stub("claude", 'echo "2.1.325 (Claude Code)"')
        code, got, checks = self.doctor()
        self.assertEqual((code, got["ok"]), (1, False))
        self.assertEqual((checks["claude"]["status"], checks["claude"]["detail"]), ("fail", "too_old"))
        code, out, _ = self.pa("doctor")
        self.assertEqual((code, out.splitlines()[-1]), (1, "doctor: fail"))
        self.stub("claude", 'echo "2.10.0 (Claude Code)"')
        code, got, checks = self.doctor()
        self.assertEqual((code, checks["claude"]["status"], checks["claude"]["version"]), (0, "ok", "2.10.0"))

    def test_i4_exact_hook_entries(self):
        self.write_settings(old_settings())
        self.assertEqual(self.doctor()[2]["hooks"]["state"], "not_installed")
        self.write_settings(self.with_pa_groups())
        code, _, checks = self.doctor()
        self.assertEqual((code, checks["hooks"]["status"], checks["hooks"]["state"]), (0, "ok", "installed"))
        self.write_settings(self.with_pa_groups(leave_out="PreToolUse"))
        code, got, checks = self.doctor()
        self.assertEqual((code, got["ok"], checks["hooks"]["status"], checks["hooks"]["state"]),
                         (1, False, "fail", "mismatch"))
        self.assertEqual(read(self.settings), canonical(self.with_pa_groups(leave_out="PreToolUse")).encode("utf-8"))


if __name__ == "__main__":
    unittest.main()
