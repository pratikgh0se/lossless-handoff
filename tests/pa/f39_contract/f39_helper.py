"""Shared helper of the hidden tests of f39-late-questions (contract Part 3)."""
import datetime
import hashlib
import json
import os
import re
import shutil
import sqlite3
import stat
import subprocess
import sys
import tempfile
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def mode(path):
    return stat.S_IMODE(os.stat(path).st_mode)


class PaCase(unittest.TestCase):
    """One temp folder T per test: T/pa (PA_HOME), T/claude (PA_CLAUDE_HOME), T/home (HOME), T/work (cwd)."""

    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin)):
            self.fail("PA_BIN does not name the pa binary")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-gate-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        for d in (self.claude, self.fake_home, self.work):
            os.makedirs(d)

    # ---- running the binary -------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {
            "PATH": os.environ.get("PATH", ""),
            "PA_HOME": self.home,
            "PA_CLAUDE_HOME": self.claude,
            "HOME": self.fake_home,
            "PA_NOW": now,
            "PA_NO_SPAWN": "1",
            "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_CONFIG_NOSYSTEM": "1",
        }
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, **extra):
        """Run pa. Returns (exit code, stdout, stderr)."""
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=30)
        return p.returncode, p.stdout, p.stderr

    def pa_json(self, *args, **kw):
        code, out, err = self.pa(*args, **kw)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout is not one JSON value (exit %d)" % code)

    # ---- files ----------------------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self, root):
        return os.path.join(self.home, "stores", project_key(root) + ".db")

    def rows(self, db, sql, args=()):
        con = sqlite3.connect(db)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def execute(self, db, sql, args=()):
        con = sqlite3.connect(db)
        try:
            con.execute(sql, args)
            con.commit()
        finally:
            con.close()

    def events(self, ev=None):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        out = []
        with open(path, encoding="utf-8") as f:
            for line in f:
                if line.strip():
                    out.append(json.loads(line))
        return [e for e in out if ev is None or e.get("ev") == ev]

    # ---- fixtures -------------------------------------------------------------
    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True,
                       env=self.env(), timeout=30)
        return root

    def seed_entry(self, db, entry_id, project_id, num, text, kind="rule", status="active",
                   priority="important", **cols):
        row = {
            "id": entry_id, "project_id": project_id, "num": num, "kind": kind, "text": text,
            "why": "seeded", "tokens": "seed", "neg": 0, "priority": priority, "status": status,
            "hold": 0, "trust": "imported", "origin": "migration", "created_at": NOW_MS,
            "changed_at": NOW_MS, "changed_chain": "migration", "content_hash": "0" * 64,
        }
        row.update(cols)
        keys = list(row)
        self.execute(db, "INSERT INTO entries (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def seed_project(self, root, prefix, project_id=2):
        """Register a project in the common file and make its store file (part A tables, no FTS table)."""
        common = self.common_db()
        key = project_key(root)
        self.execute(common, "INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (?,?,?,?,?,?)",
                     (project_id, root, prefix, os.path.basename(root), key, NOW_MS))
        src = sqlite3.connect(common)
        try:
            version = src.execute("PRAGMA user_version").fetchone()[0]
            ddl = [r[0] for r in src.execute(
                "SELECT sql FROM sqlite_master WHERE type='table' AND name IN (%s)" % ",".join("?" * len(PART_A)),
                PART_A).fetchall()]
        finally:
            src.close()
        db = self.project_db(root)
        con = sqlite3.connect(db)
        try:
            for sql in ddl:
                con.execute(sql)
            con.executemany("INSERT INTO meta (k, v) VALUES (?, ?)",
                            [("project_id", str(project_id)), ("prefix", prefix), ("project_key", key)])
            con.execute("PRAGMA user_version = %d" % version)
            con.commit()
        finally:
            con.close()
        os.chmod(db, 0o600)
        return db

    def transcript(self, sid, records, slug="-r"):
        folder = os.path.join(self.claude, "projects", slug)
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, sid + ".jsonl")
        with open(path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(r) + "\n")
        return path

    def typed_record(self, sid, cwd, text, prompt_id="p1", uuid="u1", ts=NOW_MS):
        return {"type": "user", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ts,
                "cwd": cwd, "promptId": prompt_id, "entrypoint": "cli", "promptSource": "typed",
                "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}

    def hook_prompt(self, sid, cwd, transcript_path, text, prompt_id="p1", now=NOW):
        stdin = json.dumps({"session_id": sid, "transcript_path": transcript_path, "cwd": cwd,
                            "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id})
        return self.pa("hook", "prompt", cwd=cwd, stdin=stdin, now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def typed_owner_input(self, sid, root, text, prompt_id="p1"):
        """A typed owner message: the transcript record and its prompt hook."""
        path = self.transcript(sid, [self.typed_record(sid, root, text, prompt_id)])
        code, out, _ = self.hook_prompt(sid, root, path, text, prompt_id)
        self.assertEqual(code, 0)
        self.assertEqual(out, "")
        return path


SID = "sess-f39-0001"
SID2 = "sess-f39-0002"
# One owner message. Its three sentences are the quotes of the fixtures of contract ruling B3.
OWNER = ("always run the smoke test before each release. never run the smoke test on a friday release. "
         "never skip the changelog")
NIGHT = "2026-12-03T03:30:00Z"       # the clock of a nightly run

# The stub of $PA_CLAUDE_BIN (LLD J.3). Call k answers with item k of plan.json next to the stub
# (default: an empty result) and adds one line to calls.jsonl.
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:]}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": step.get("result", ""),
                  "num_turns": 1, "total_cost_usd": 0.0049,
                  "usage": {"input_tokens": 2, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
                            "output_tokens": 1}}))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    base = datetime.datetime(2026, 12, 2, 10, 0, 0) + datetime.timedelta(seconds=seconds)
    return base.strftime("%Y-%m-%dT%H:%M:%SZ")


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def within(value, now):
    # A stored time (contract ruling B2): the PA_NOW of the run to PA_NOW + 300 s.
    start = datetime.datetime.strptime(now, "%Y-%m-%dT%H:%M:%SZ")
    return value is not None and start <= stamp(value) <= start + datetime.timedelta(seconds=300)


def line(kind, text, why="", quote="", seg="", priority="normal", scope="project"):
    # One result line of LLD 7.5.
    return json.dumps({"kind": kind, "text": text, "why": why, "quote": quote, "seg": seg, "priority": priority,
                       "scope": scope})


class F39Case(PaCase):
    # Harness rules of contract section 2: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
    # PA_NO_LAUNCHD=1, PA_TZ=UTC, the stub as $PA_CLAUDE_BIN and a trap named as the real model CLI on PATH.

    def setUp(self):
        super().setUp()
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "bin")
        os.makedirs(self.stub_dir)
        os.makedirs(self.trap_dir)
        self.stub = os.path.join(self.stub_dir, "model-cli")
        for path, text in ((self.stub, STUB % {"python": sys.executable}),
                           (os.path.join(self.trap_dir, "claude"), TRAP)):
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            os.chmod(path, 0o755)
        self.paths = {}
        self.uid = 0
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    def env(self, now=NOW, **extra):
        e = super().env(now)
        e.update({"PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_CLAUDE_BIN": self.stub,
                  "PATH": self.trap_dir + os.pathsep + e["PATH"]})
        e.update(extra)
        return e

    # ---- chats ------------------------------------------------------------------
    def live(self):
        # Mode live: the test writes config.json before the first pa run.
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump({"mode": "live"}, f)
        os.chmod(path, 0o600)
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def chat(self, sid=SID, text=OWNER, name="lossless-handoff"):
        # An interactive session in a git project: one typed owner record and its prompt hook.
        # Returns the root of the project. A setup hook call is checked for its exit code only.
        root = os.path.join(self.t, "roots", name)
        if not os.path.isdir(root):
            root = self.git_root(name)
        self.say(sid, root, text, now=NOW)
        return root

    def say(self, sid, root, text, now):
        # The owner types `text` at the clock `now`: the transcript record and its prompt hook.
        self.uid += 1
        prompt_id = "p%d-%s" % (self.uid, sid)
        record = self.typed_record(sid, root, text, prompt_id, uuid="u%d" % self.uid, ts=now[:-1] + ".000Z")
        self.paths[sid] = self.transcript(sid, [record])
        self.assertEqual(self.hook_prompt(sid, root, self.paths[sid], text, prompt_id, now=now)[0], 0)

    def shows(self, sid, root, text, now):
        # The model writes `text` (a question with its tag) into the chat.
        self.uid += 1
        self.transcript(sid, [{"type": "assistant", "uuid": "a%d" % self.uid, "parentUuid": None,
                               "sessionId": sid, "timestamp": now[:-1] + ".000Z", "cwd": root,
                               "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}])

    def project_id(self, sid=SID):
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
        self.assertEqual(len(rows), 1)
        return rows[0]["project_id"]

    # ---- entries (contract ruling B3) ------------------------------------------
    def save(self, root, *args, sid=SID, now=NOW):
        code, res = self.pa_json("save", *args, cwd=root, now=now, CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual(code, 0)
        return res

    def db_of(self, entry_id, root):
        return self.common_db() if entry_id.startswith("ALL-") else self.project_db(root)

    def as_distiller(self, root, entry_id, drop_question=True, **cols):
        # Make a `pa save` entry a distiller entry: the columns that a distiller line gets, then `cols`.
        db = self.db_of(entry_id, root)
        cols = dict({"origin": "distiller", "changed_chain": "distiller"}, **cols)
        self.execute(db, "UPDATE entries SET %s WHERE id = ?" % ", ".join(k + " = ?" for k in cols),
                     list(cols.values()) + [entry_id])
        if drop_question:
            self.execute(db, "DELETE FROM questions WHERE entry_id = ?", (entry_id,))

    def held(self, root, text, created=NOW_MS, priority="normal", sid=SID, **cols):
        # A held distiller task with no quote and no question. Returns its id. `sid` is a chat of `root`.
        res = self.save(root, "--kind", "task", "--text", text, "--why", "The owner asked for it", sid=sid)
        self.assertEqual((res["status"], res["hold"]), ("proposed", 0))
        self.as_distiller(root, res["id"], hold=1, priority=priority, created_at=created, **cols)
        return res["id"]

    def pending(self, root, text, created=NOW_MS, sid=SID):
        # A distiller task with a pending question (it counts in the limit of clause F39-C). Returns its id.
        res = self.save(root, "--kind", "task", "--text", text, "--why", "The owner asked for it",
                        "--priority", "critical", sid=sid)
        self.assertEqual((res["status"], res["hold"], res["ask"]["reasons"]), ("proposed", 1, ["critical"]))
        self.as_distiller(root, res["id"], drop_question=False, created_at=created)
        return res["id"]

    def entry(self, root, entry_id):
        rows = self.rows(self.db_of(entry_id, root), "SELECT * FROM entries WHERE id = ?", (entry_id,))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def questions(self, root, entry_id, status="pending"):
        return self.rows(self.db_of(entry_id, root),
                         "SELECT * FROM questions WHERE entry_id = ? AND status = ? ORDER BY id", (entry_id, status))

    # ---- runs --------------------------------------------------------------------
    def nightly(self, now=NIGHT):
        code, out, _ = self.pa("nightly", "--no-backup", now=now)
        self.assertEqual((code, out), (0, ""))

    def skipped(self):
        return [e.get("part") for e in self.events("nightly_part_skipped")]

    def distill(self, sid, root, *lines):
        # One distill job of the session whose only model call answers with `lines` (LLD 7.5).
        self.uid += 1
        notes = [{"type": "assistant", "uuid": "n%d-%d" % (self.uid, i), "parentUuid": None, "sessionId": sid,
                  "timestamp": NOW_MS, "cwd": root,
                  "message": {"role": "assistant", "content": [{"type": "text", "text": "note %d " % i + "x" * 200}]}}
                 for i in range(6)]           # a window of more than 1,000 bytes
        self.transcript(sid, notes)
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump([{"result": "\n".join(lines)}], f)
        row = {"id": "01%024d" % self.uid, "type": "distill", "project_id": self.project_id(sid), "sid": sid,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": NOW_MS}
        keys = list(row)
        self.execute(self.common_db(), "INSERT INTO jobs (%s) VALUES (%s)"
                     % (",".join(keys), ",".join("?" * len(keys))), [row[k] for k in keys])
        code, out, _ = self.pa("job", "run", "--drain", now=at(30))
        self.assertEqual((code, out), (0, ""))
        rows = self.rows(self.common_db(), "SELECT status FROM jobs WHERE id = ?", (row["id"],))
        self.assertEqual(rows, [{"status": "done"}])

    def typed_answer(self, sid, root, question, words, choice, minute=1):
        # Contract clause F39-L: the chat shows the question text, the owner types `words`, and the chat
        # runs `pa answer`. Returns (exit code, result object). The clock is NIGHT + `minute` minutes.
        t = [(datetime.datetime(2026, 12, 3, 3, 30) + datetime.timedelta(minutes=minute, seconds=s))
             .strftime("%Y-%m-%dT%H:%M:%SZ") for s in (0, 10, 20)]
        self.shows(sid, root, question["text"], t[0])
        self.say(sid, root, words, t[1])
        return self.pa_json("answer", question["tag"], "--choice", choice, "--quote", words, cwd=root, now=t[2],
                            CLAUDE_CODE_SESSION_ID=sid)
