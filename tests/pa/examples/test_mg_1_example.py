"""Example test of the work mask-gaps (contract clauses MG-G1 and MG-G2 of .zenkai/mask-gaps/contract.md).

The secret mask (LLD B.1, B.1a) also finds a key directly after a written escape and a password with a
quote mark inside. This file tests the 2 ways through the real program:

1. `pa save` refuses a text, a why and a task quote with each new form: status `refused`, reason
   `secret:<kind>` (V4). A text that B.1a keeps readable is saved.
2. The prompt hook stores the words of the owner with the mask. No file under PA_HOME holds the key.

A written escape is 2 characters: a backslash and one of the letters n, r, t, f, b. In this file `ESC_N`
is the written `\\n`. It is not a line break.

The binary before this work finds none of the new forms: it saves each text of test 1 and stores the
key of test 2 as it is.

Rules: Python 3 standard library only. The binary is the file that env PA_BIN names; its file name is
`pa`. Each `pa` run gets a full, explicit environment with a temp HOME, PA_HOME and PA_CLAUDE_HOME.
Each key is made up and joined from pieces at run time: no key is in this file.
"""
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


class MaskGapsExample(MgCase):
    def test_mg_g1_save_refuses_a_key_after_a_written_escape(self):
        self.say(BASE)
        # (a) a row with refused characters before the match: the letter of the escape does not refuse it.
        self.assert_refused(self.save("task", "the log line is x" + ESC_N + aws_key()), "aws")
        self.assert_refused(self.save("task", BASE, why="see x" + ESC_T + github_key() + " there"), "github")
        # (b) a row that starts at a word start: the word can start after the escape.
        self.assert_refused(self.save("task", "it ran x" + ESC_N + "curl -" + "u bob:" + pw() + " http://h"), "cli")
        self.assert_refused(self.save("task", BASE, quote="x" + ESC_N + "password is " + pw() + " now"), "secret")

    def test_mg_g1_save_refuses_a_password_with_a_quote_inside(self):
        self.say(BASE)
        # Rule 1: a quoted value with a written escape of its own quote mark.
        self.assert_refused(self.save("task", 'set password = "hun\\"ter2' + '!x9" in the file'), "secret")
        # Rule 2: an unquoted value with a quote mark inside.
        self.assert_refused(self.save("task", "the password=" + quoted_pw("'") + " is old"), "secret")
        self.assert_refused(self.save("task", BASE, why="password is " + quoted_pw('"') + " for now"), "secret")

    def test_mg_g1_save_keeps_readable_text(self):
        self.say(BASE)
        for text in ("keep token=notes.md's as it is", "the line password: shouldn't stay",
                     "the word task-" + run_of(MIXED, 16, 2) + " is no key"):
            code, value = self.save("task", text)
            self.assertEqual(code, 0, text)
            self.assertNotEqual(value["status"], "refused", text)
        self.assertEqual(sorted(e["text"] for e in self.entries()),
                         sorted(["keep token=notes.md's as it is", "the line password: shouldn't stay",
                                 "the word task-" + run_of(MIXED, 16, 2) + " is no key"]))

    def test_mg_g2_prompt_hook_stores_masked_words(self):
        key, password = aws_key(), quoted_pw("'")
        typed = "the log shows x" + ESC_N + key + " and password=" + password + " for now"
        prompt_id = self.say(typed)
        rows = self.rows(os.path.join(self.pa_home, "stores", "common.db"),
                         "SELECT words FROM owner_inputs WHERE source_id = ?", ("prompt:" + prompt_id,))
        self.assertEqual([r["words"] for r in rows],
                         ["the log shows x" + ESC_N + "[REDACTED:aws] and password=[REDACTED:secret] for now"])
        data = self.home_bytes()
        self.assertTrue(data)
        self.assertNotIn(key.encode(), data)
        self.assertNotIn(password.encode(), data)


if __name__ == "__main__":
    unittest.main()
