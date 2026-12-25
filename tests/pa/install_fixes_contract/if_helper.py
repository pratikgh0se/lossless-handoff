"""Shared helper of the hidden tests of install-fixes steps 3, 4 and 5. Written from contract.md only."""
import datetime
import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"
NIGHT = "2026-12-03T03:30:00Z"
SID = "sess-if-0001"
MARK = " [imported, not reviewed]"

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")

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
    f.write("{}\n")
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

TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def appendix_e():
    with open(os.path.join(HERE, "appendix_e.txt"), "rb") as f:
        return f.read().rstrip(b"\n")


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def clock(seconds, hour="2026-12-02T10"):
    return hour + ":%02d:%02dZ" % divmod(seconds, 60)


def result_line(kind, text, why="", quote="", seg="", priority="normal", scope="project"):
    return json.dumps({"kind": kind, "text": text, "why": why, "quote": quote, "seg": seg, "priority": priority,
                       "scope": scope})


class IfCase(unittest.TestCase):
    """One temp folder T per test. Every pa run gets the full explicit environment of contract H1."""

    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin)):
            self.fail("PA_BIN does not name the pa binary")
        self.bin = os.path.realpath(self.bin)
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-if-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "bin")
        for d in (self.claude, self.fake_home, self.work, self.stub_dir, self.trap_dir):
            os.makedirs(d)
        self.stub = os.path.join(self.stub_dir, "model-cli")
        for path, text in ((self.stub, STUB % {"python": sys.executable}),
                           (os.path.join(self.trap_dir, "claude"), TRAP)):
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            os.chmod(path, 0o755)
        self.state = os.path.join(self.fake_home, ".local", "state", "claude-handoffs")
        self.paths = {}
        self.uid = 0
        self.clock = 0
        self.hour = "2026-12-02T10"
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    # ---- running ----------------------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {
            "PA_HOME": self.home, "PA_CLAUDE_HOME": self.claude, "HOME": self.fake_home, "PA_NOW": now,
            "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "PA_CLAUDE_BIN": self.stub,
            "PATH": self.trap_dir + os.pathsep + os.environ.get("PATH", ""),
        }
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, **extra):
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=20)
        return p.returncode, p.stdout, p.stderr

    def pa_json(self, *args, **kw):
        code, out, _ = self.pa(*args, **kw)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout is not one JSON value")

    def out(self, *args, **kw):
        code, out, _ = self.pa(*args, **kw)
        self.assertEqual(code, 0)
        return out

    # ---- files and rows -----------------------------------------------------------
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

    def insert(self, db, table, **row):
        keys = list(row)
        self.execute(db, "INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def entry(self, db, entry_id):
        rows = self.rows(db, "SELECT * FROM entries WHERE id = ?", (entry_id,))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def events(self, ev=None, home=None):
        path = os.path.join(home or self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            out = [json.loads(line) for line in f if line.strip()]
        return [e for e in out if ev is None or e.get("ev") == ev]

    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=20)
        return root

    def tree(self, folder, skip=()):
        """{relative path: bytes, link target or 'dir'}; store files and side files are left out."""
        out = {}
        for base, dirs, files in os.walk(folder):
            for name in dirs + files:
                path = os.path.join(base, name)
                rel = os.path.relpath(path, folder)
                if name.endswith((".db", "-wal", "-shm")) or rel in skip:
                    continue
                if os.path.islink(path):
                    out[rel] = "link:" + os.readlink(path)
                elif os.path.isdir(path):
                    out[rel] = "dir"
                else:
                    with open(path, "rb") as f:
                        out[rel] = f.read()
        return out

    def row_dump(self):
        stores = os.path.join(self.home, "stores")
        dump = {}
        for name in sorted(os.listdir(stores)):
            if not name.endswith(".db"):
                continue
            db = os.path.join(stores, name)
            tables = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                       "AND name NOT LIKE 'entries_fts%' "
                                                       "AND name NOT LIKE 'sqlite_%'")]
            dump[name] = {t: sorted(repr(sorted(r.items())) for r in self.rows(db, "SELECT * FROM %s" % t))
                          for t in sorted(tables)}
        return dump

    def entry_count(self):
        stores = os.path.join(self.home, "stores")
        if not os.path.isdir(stores):
            return 0
        return sum(len(self.rows(os.path.join(stores, n), "SELECT id FROM entries"))
                   for n in os.listdir(stores) if n.endswith(".db"))

    # ---- chats ------------------------------------------------------------------
    def live(self):
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def transcript(self, sid, records):
        folder = os.path.join(self.claude, "projects", "-r")
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, sid + ".jsonl")
        with open(path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(r) + "\n")
        return path

    def record(self, sid, root, text, now):
        self.uid += 1
        prompt_id = "p%d-%s" % (self.uid, sid)
        rec = {"type": "user", "uuid": "u%d" % self.uid, "parentUuid": None, "sessionId": sid,
               "timestamp": now[:-1] + ".000Z", "cwd": root, "promptId": prompt_id, "entrypoint": "cli",
               "promptSource": "typed", "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}
        self.paths[sid] = self.transcript(sid, [rec])
        return prompt_id

    def say(self, sid, root, text, now):
        """A typed owner message and its prompt hook. Returns stdout of the hook."""
        prompt_id = self.record(sid, root, text, now)
        stdin = json.dumps({"session_id": sid, "transcript_path": self.paths[sid], "cwd": root,
                            "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id})
        code, out, _ = self.pa("hook", "prompt", cwd=root, stdin=stdin, now=now, CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        return out

    def chat(self, text, sid=SID, name="lossless-handoff"):
        root = os.path.join(self.t, "roots", name)
        if not os.path.isdir(root):
            root = self.git_root(name)
        self.say(sid, root, text, NOW)
        return root

    def tick(self, seconds=10):
        self.clock += seconds
        return clock(self.clock, self.hour)

    def later(self, hour="2026-12-03T04"):
        self.hour, self.clock = hour, 0

    def shows(self, sid, root, text, now):
        self.uid += 1
        self.transcript(sid, [{"type": "assistant", "uuid": "a%d" % self.uid, "parentUuid": None,
                               "sessionId": sid, "timestamp": now[:-1] + ".000Z", "cwd": root,
                               "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}])

    def save(self, root, *args, sid=SID, now=NOW, **extra):
        code, res = self.pa_json("save", *args, cwd=root, now=now, CLAUDE_CODE_SESSION_ID=sid, **extra)
        self.assertEqual(code, 0)
        return res

    def waiting(self, db, entry_id, **cols):
        cols = dict({"origin": "distiller", "changed_chain": "distiller", "hold": 1}, **cols)
        self.execute(db, "UPDATE entries SET %s WHERE id = ?" % ", ".join(k + " = ?" for k in cols),
                     list(cols.values()) + [entry_id])
        self.execute(db, "DELETE FROM questions WHERE entry_id = ?", (entry_id,))

    def nightly(self, now=NIGHT):
        code, out, _ = self.pa("nightly", "--no-backup", now=now)
        self.assertEqual((code, out), (0, ""))

    def pending(self, db, entry_id):
        return self.rows(db, "SELECT * FROM questions WHERE entry_id = ? AND status = 'pending' ORDER BY id",
                         (entry_id,))

    def one_question(self, db, entry_id):
        found = self.pending(db, entry_id)
        self.assertEqual(len(found), 1)
        return found[0]

    def ask(self, ref):
        code, res = self.pa_json("ask", ref)
        self.assertEqual(code, 0)
        return res

    def typed_answer(self, chat, ref, words, choice):
        sid, root = chat
        shown = self.ask(ref)["questions"][0]["question"]
        self.shows(sid, root, shown, self.tick())
        self.say(sid, root, words, self.tick())
        return self.pa_json("answer", ref, "--choice", choice, "--quote", words, cwd=root, now=self.tick(),
                            CLAUDE_CODE_SESSION_ID=sid, **getattr(self, "answer_env", {}))

    def popup_answer(self, chat, ref, label):
        sid, root = chat
        tool_input = self.ask(ref)
        question = tool_input["questions"][0]["question"]
        self.uid += 1
        tool_id = "toolu_if_%d" % self.uid
        before, after = self.tick(), self.tick()
        self.transcript(sid, [{"type": "assistant", "uuid": "a%d" % self.uid, "parentUuid": None,
                               "sessionId": sid, "timestamp": before[:-1] + ".000Z", "cwd": root,
                               "message": {"role": "assistant", "content": [
                                   {"type": "tool_use", "id": tool_id, "name": "AskUserQuestion",
                                    "input": tool_input}]}}])
        response = {"questions": tool_input["questions"], "answers": {question: label}, "annotations": {}}
        path = self.transcript(sid, [{"type": "user", "uuid": "r%d" % self.uid, "parentUuid": "a%d" % self.uid,
                                      "sessionId": sid, "timestamp": after[:-1] + ".000Z", "cwd": root,
                                      "message": {"role": "user", "content": [
                                          {"type": "tool_result", "tool_use_id": tool_id, "is_error": False,
                                           "content": "ok"}]},
                                      "toolUseResult": response}])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion",
                            "tool_use_id": tool_id, "tool_input": tool_input, "tool_response": response})
        code, out, _ = self.pa("hook", "post-tool", cwd=root, stdin=stdin, now=after, CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))
        return self.pa_json("answer", ref, "--choice", label, "--quote", label, cwd=root, now=self.tick(),
                            CLAUDE_CODE_SESSION_ID=sid)

    # ---- jobs -------------------------------------------------------------------
    def project_id(self, sid=SID):
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
        self.assertEqual(len(rows), 1)
        return rows[0]["project_id"]

    def drain(self, job_id):
        code, out, _ = self.pa("job", "run", "--drain", now=clock(30))
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(self.rows(self.common_db(), "SELECT status FROM jobs WHERE id = ?", (job_id,)),
                         [{"status": "done"}])

    def distill(self, sid, root, *lines):
        self.uid += 1
        notes = [{"type": "assistant", "uuid": "n%d-%d" % (self.uid, i), "parentUuid": None, "sessionId": sid,
                  "timestamp": NOW_MS, "cwd": root,
                  "message": {"role": "assistant", "content": [{"type": "text", "text": "note %d " % i + "x" * 200}]}}
                 for i in range(6)]
        self.transcript(sid, notes)
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump([{"result": "\n".join(lines)}], f)
        job_id = "01%024d" % self.uid
        self.insert(self.common_db(), "jobs", id=job_id, type="distill", project_id=self.project_id(sid), sid=sid,
                    trigger='["pre_compact"]', status="queued", created_at=NOW_MS)
        self.drain(job_id)

    # ---- import -----------------------------------------------------------------
    def ledger(self, root, body, key="r-key"):
        folder = os.path.join(self.state, "projects", key)
        os.makedirs(folder, exist_ok=True)
        with open(os.path.join(folder, "decisions.md"), "w", encoding="utf-8") as f:
            f.write("# Project decisions: %s\n%s" % (root, body))

    def plan(self, *args, **kw):
        code, out, _ = self.pa("migrate", "plan", *args, **kw)
        self.assertEqual(code, 0)
        found = re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out)
        self.assertEqual(len(found), 1)
        return found[0]

    def run_import(self, sha, now=NOW, **extra):
        code, got = self.pa_json("migrate", "run", "--plan", sha, now=now, **extra)
        self.assertEqual((code, got.get("status")), (0, "applied"))
        return got

    # ---- start block ------------------------------------------------------------
    def start_block(self, sid, root, now):
        if sid not in self.paths:
            self.record(sid, root, "hello there", now)
        stdin = json.dumps({"session_id": sid, "transcript_path": self.paths[sid], "cwd": root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=root, stdin=stdin, now=now, CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        try:
            return json.loads(out)["hookSpecificOutput"]["additionalContext"]
        except ValueError:
            self.fail("no start block")


def add_cases(cls, prefix, cases, check):
    """One test method per case: name = prefix + label; the method runs check(self, value)."""
    for label, value in cases:
        def method(self, value=value):
            check(self, value)
        method.__name__ = prefix + label
        setattr(cls, method.__name__, method)
