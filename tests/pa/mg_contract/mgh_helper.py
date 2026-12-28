"""Shared harness of the hidden tests of mask-gaps (contract Part 3.4)."""
import datetime
import json
import os
import re
import shutil
import sqlite3
import subprocess
import tempfile
import unittest
import uuid

NOW = "2026-12-02T10:00:00Z"
BASE = "use postgres for the billing database"
ESC_N = "\\" + "n"          # a written line break code: a backslash and the letter n
ESC_T = "\\" + "t"

# A program with the name of the model CLI, first on PATH. No test may reach it.
TRAP = """#!/bin/sh
echo called >> "$(dirname "$0")/called"
exit 1
"""


def run_of(alphabet, n, shift=0):
    return "".join(alphabet[(i * 7 + shift) % len(alphabet)] for i in range(n))


UPPER = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
MIXED = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"


def aws_key():
    return "AK" + "IA" + run_of(UPPER, 16, 3)


def github_key():
    return "gh" + "p_" + run_of(MIXED, 24, 5)


def pw():
    """A made-up password with no quote mark and no backslash."""
    return "S3cr" + "etpw1x"


def quoted_pw(quote):
    """A made-up password with one quote mark inside: 3 characters, the quote mark, 7 characters."""
    return "hun" + quote + "ter2" + "!x9"


def ms(text):
    return text[:19] + ".000Z"


class MgCase(unittest.TestCase):
    """One temp folder T for each test: T/pa (PA_HOME), T/claude (PA_CLAUDE_HOME), T/home (HOME), T/work."""

    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin) and os.path.basename(self.bin) == "pa"):
            self.fail("PA_BIN does not name the pa binary")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-mg-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.pa_home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.home = os.path.join(self.t, "home")
        self.trap = os.path.join(self.t, "trap")
        self.root = os.path.join(self.t, "work", "lossless-handoff")
        for d in (self.claude, self.home, self.trap, self.root):
            os.makedirs(d)
        trap = os.path.join(self.trap, "claude")
        with open(trap, "w") as f:
            f.write(TRAP)
        os.chmod(trap, 0o755)
        subprocess.run(["git", "init", "-q", self.root], check=True, capture_output=True, timeout=30,
                       env=self.env(NOW))
        self.clock = datetime.datetime.strptime(NOW, "%Y-%m-%dT%H:%M:%SZ")
        self.sid = str(uuid.uuid4())
        slug = re.sub(r"[^A-Za-z0-9]", "-", self.root)
        self.transcript = os.path.join(self.claude, "projects", slug, self.sid + ".jsonl")
        os.makedirs(os.path.dirname(self.transcript))
        open(self.transcript, "a").close()
        self.parent = None

    def tearDown(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap, "called")), "a test reached the model CLI")

    # ---- running the binary ---------------------------------------------------
    def env(self, now, **extra):
        e = {
            "PA_HOME": self.pa_home, "PA_CLAUDE_HOME": self.claude, "HOME": self.home, "PA_NOW": now,
            "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
            "PATH": self.trap + os.pathsep + os.environ.get("PATH", "/usr/bin:/bin"),
        }
        e.update(extra)
        return e

    def now(self):
        return self.clock.strftime("%Y-%m-%dT%H:%M:%SZ")

    def tick(self, seconds=10):
        self.clock += datetime.timedelta(seconds=seconds)

    def pa(self, *args, stdin="", **extra):
        """Run pa in the project root. Returns (exit code, stdout, stderr)."""
        p = subprocess.run([self.bin] + list(args), input=stdin.encode("utf-8"), capture_output=True,
                           cwd=self.root, env=self.env(self.now(), **extra), timeout=30)
        return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")

    # ---- the chat ---------------------------------------------------------------
    def say(self, text):
        """The owner types a message: a transcript record (LLD J.1), then the prompt hook (LLD J.2)."""
        self.tick()
        prompt_id, rid = str(uuid.uuid4()), str(uuid.uuid4())
        stamp = (self.clock - datetime.timedelta(seconds=1)).strftime("%Y-%m-%dT%H:%M:%S.000Z")
        record = {"type": "user", "uuid": rid, "parentUuid": self.parent, "sessionId": self.sid, "timestamp": stamp,
                  "cwd": self.root, "message": {"role": "user", "content": text}, "entrypoint": "cli",
                  "promptSource": "typed", "promptId": prompt_id, "origin": {"kind": "human"}}
        with open(self.transcript, "a", encoding="utf-8") as f:
            f.write(json.dumps(record) + "\n")
        self.parent = rid
        event = {"session_id": self.sid, "transcript_path": self.transcript, "cwd": self.root,
                 "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id}
        code, out, _ = self.pa("hook", "prompt", stdin=json.dumps(event), CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))
        return prompt_id

    def save(self, kind, text, why=None, quote=None):
        """Run `pa save` in the chat. Returns (exit code, the JSON value of stdout)."""
        self.tick(5)
        args = ["save", "--kind", kind, "--text", text]
        if why is not None:
            args += ["--why", why]
        if quote is not None:
            args += ["--quote", quote]
        code, out, _ = self.pa(*args, CLAUDE_CODE_SESSION_ID=self.sid)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout of pa save is not one JSON value (exit %d)" % code)

    # ---- reading ----------------------------------------------------------------
    def rows(self, db, sql, args=()):
        con = sqlite3.connect(db, timeout=10)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def entries(self):
        out = []
        stores = os.path.join(self.pa_home, "stores")
        for name in sorted(os.listdir(stores)):
            path = os.path.join(stores, name)
            if name.endswith(".db") and self.rows(path, "SELECT name FROM sqlite_master WHERE name = 'entries'"):
                out.extend(self.rows(path, "SELECT * FROM entries"))
        return out

    def home_bytes(self):
        """The bytes of each file under PA_HOME."""
        data = b""
        for base, _, files in os.walk(self.pa_home):
            for name in files:
                with open(os.path.join(base, name), "rb") as f:
                    data += f.read() + b"\n"
        return data

    def assert_refused(self, got, kind):
        code, value = got
        self.assertEqual(code, 1)
        self.assertEqual((value["status"], value["reason"], value["id"]), ("refused", "secret:" + kind, None))
        self.assertEqual(self.entries(), [])
