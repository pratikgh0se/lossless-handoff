"""Shared setup of the f6 hidden tests. Python 3 standard library only."""
import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import tempfile
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"
CLAIM_TS = "2026-12-02T09:50:00.000Z"
YOUNG_TS = "2026-12-02T09:59:50.000Z"
SID = "f6-sid-0001"
TOKEN = "gh" + "p_" + "A1b2" * 9
UNHEARD = "words that nobody ever typed"

HELD_TEXT = "rotate nginx access logs weekly"
HELD_WHY = "keeps things tidy"
HELD_QUOTE = "handle that housekeeping item"
HELD2_TEXT = "compress build artifacts monthly"
HELD2_WHY = "saves disk space"
HELD2_QUOTE = "sort out those leftovers please"

CLOSED_JSON = {"status": "refused", "reason": "question_closed"}

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")
TABLES = ("entries", "questions", "conflicts", "sources", "links")


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def popup_input(text, options):
    return {"questions": [{"question": text, "header": "Plot Armor", "multiSelect": False,
                           "options": [{"label": l, "description": ""} for l in options]}]}


class PaCase(unittest.TestCase):
    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin)):
            self.fail("PA_BIN does not name the pa binary")
        self.bin = os.path.abspath(self.bin)
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-f6-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        for d in (self.claude, self.fake_home, self.work):
            os.makedirs(d)
        self.root = None
        self.prompts = 0
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    # ---- running ---------------------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {"PATH": os.environ.get("PATH", ""), "PA_HOME": self.home, "PA_CLAUDE_HOME": self.claude,
             "HOME": self.fake_home, "PA_NOW": now, "PA_NO_SPAWN": "1", "PA_EMBED_URL": "http://127.0.0.1:9",
             "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1"}
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, **extra):
        p = subprocess.run([self.bin] + list(args), input=stdin.encode("utf-8"), capture_output=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=30)
        return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")

    def spa(self, *args, **kw):
        """pa in the live session, cwd = the fixture project root."""
        return self.pa(*args, cwd=self.root, CLAUDE_CODE_SESSION_ID=SID, **kw)

    def obj(self, out):
        try:
            return json.loads(out)
        except ValueError:
            self.fail("stdout is not one JSON value")

    # ---- rows and logs ---------------------------------------------------------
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

    def one(self, db, sql, args=()):
        found = self.rows(db, sql, args)
        self.assertEqual(len(found), 1)
        return found[0]

    def execute(self, db, sql, args=()):
        con = sqlite3.connect(db)
        try:
            con.execute(sql, args)
            con.commit()
        finally:
            con.close()

    def insert(self, db, table, **row):
        self.execute(db, "INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(row), ",".join("?" * len(row))),
                     list(row.values()))

    def entry(self, db, entry_id):
        return self.one(db, "SELECT * FROM entries WHERE id=?", (entry_id,))

    def dump(self, db, tables=TABLES):
        return {t: self.rows(db, "SELECT * FROM %s ORDER BY 1,2" % t) for t in tables}

    def events(self, ev=None):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            out = [json.loads(l) for l in f if l.strip()]
        return [e for e in out if ev is None or e.get("ev") == ev]

    def assert_not_logged(self, needle):
        for folder, _, files in os.walk(os.path.join(self.home, "logs")):
            for name in files:
                with open(os.path.join(folder, name), "rb") as f:
                    self.assertNotIn(needle.encode("utf-8"), f.read())

    # ---- projects and entries ---------------------------------------------------
    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=30)
        return root

    def register(self, root, prefix, project_id):
        self.insert(self.common_db(), "projects", id=project_id, root=root, prefix=prefix,
                    name=os.path.basename(root), project_key=project_key(root), created_at=NOW_MS)

    def seed_project(self, root, prefix, project_id):
        self.register(root, prefix, project_id)
        src = sqlite3.connect(self.common_db())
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
            con.executemany("INSERT INTO meta (k, v) VALUES (?, ?)", [
                ("project_id", str(project_id)), ("prefix", prefix), ("project_key", project_key(root))])
            con.execute("PRAGMA user_version = %d" % version)
            con.commit()
        finally:
            con.close()
        os.chmod(db, 0o600)
        return db

    def seed_entry(self, db, entry_id, project_id, num, **cols):
        row = {"id": entry_id, "project_id": project_id, "num": num, "kind": "rule",
               "text": "seeded entry number %d" % num, "why": "seeded", "tokens": "seed", "neg": 0,
               "priority": "important", "status": "active", "hold": 0, "trust": "imported", "origin": "migration",
               "created_at": CLAIM_TS, "changed_at": CLAIM_TS, "changed_chain": "migration",
               "content_hash": "0" * 64}
        row.update(cols)
        self.insert(db, "entries", **row)

    def seed_question(self, db, qid, tag, entry_id, conflict_id=None, text=None, status="pending"):
        self.insert(db, "questions", id=qid, tag=tag, entry_id=entry_id, conflict_id=conflict_id, chain=None,
                    reasons=json.dumps(["conflict" if conflict_id else "flag"]), strict=0,
                    text=text or "Seeded question [q:%s]" % tag, options=json.dumps(["Save", "Do not save"]),
                    status=status, asked_at=CLAIM_TS)

    def seed_conflict(self, db, cid, new_id, old_id, status="open", source=None):
        self.insert(db, "conflicts", id=cid, new_id=new_id, old_id=old_id, type="replace", score=0.5,
                    reason="explicit", status=status, opened_at=CLAIM_TS,
                    closed_at=None if status == "open" else CLAIM_TS, close_source=source)

    # ---- the live chat -----------------------------------------------------------
    def make_project(self):
        """The fixture project LH (id 2), seeded before any hook."""
        self.root = self.git_root("lossless-handoff")
        return self.seed_project(self.root, "LH", 2)

    def record(self, rec):
        folder = os.path.join(self.claude, "projects", "-r")
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, SID + ".jsonl")
        with open(path, "a", encoding="utf-8") as f:
            f.write(json.dumps(rec) + "\n")
        return path

    def hook(self, event, path, now, **stdin):
        stdin.update({"session_id": SID, "transcript_path": path, "cwd": self.root})
        code, out, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))

    def say(self, text):
        """One typed owner message and its prompt hook."""
        if self.root is None:
            self.root = self.git_root("lossless-handoff")
        self.prompts += 1
        pid = "p%d" % self.prompts
        path = self.record({"type": "user", "uuid": "u%d" % self.prompts, "parentUuid": None, "sessionId": SID,
                            "timestamp": NOW_MS, "cwd": self.root, "promptId": pid, "entrypoint": "cli",
                            "promptSource": "typed", "origin": {"kind": "human"},
                            "message": {"role": "user", "content": text}})
        self.hook("prompt", path, NOW, hook_event_name="UserPromptSubmit", prompt=text, prompt_id=pid)

    def save(self, text, why, quote, *more):
        return self.spa("save", "--kind", "rule", "--text", text, "--why", why, "--quote", quote, *more)

    def held(self, text=HELD_TEXT, why=HELD_WHY, quote=HELD_QUOTE, *more):
        """Type the quote, save, and return the whole save output (it has an ask object)."""
        self.say(quote)
        code, out, _ = self.save(text, why, quote, *more)
        self.assertEqual(code, 0)
        res = self.obj(out)
        self.assertIsNotNone(res.get("ask"))
        return res

    def popup_answer(self, tag, label, sec=1):
        """Answer the question of tag by a pop-up; return (exit code, output object)."""
        code, out, _ = self.spa("ask", tag)
        self.assertEqual(code, 0)
        ask = self.obj(out)
        question = ask["questions"][0]["question"]
        tid = "toolu_%d" % sec
        before = "2026-12-02T10:00:%02d.000Z" % sec
        after_ms = "2026-12-02T10:00:%02d.000Z" % (sec + 1)
        after = "2026-12-02T10:00:%02dZ" % (sec + 1)
        self.record({"type": "assistant", "uuid": "a%d" % sec, "parentUuid": "u1", "sessionId": SID,
                     "timestamp": before, "cwd": self.root, "message": {"role": "assistant", "content": [
                         {"type": "tool_use", "id": tid, "name": "AskUserQuestion", "input": ask}]}})
        response = {"questions": ask["questions"], "answers": {question: label}, "annotations": {}}
        path = self.record({"type": "user", "uuid": "r%d" % sec, "parentUuid": "a%d" % sec, "sessionId": SID,
                            "timestamp": after_ms, "cwd": self.root, "message": {"role": "user", "content": [
                                {"type": "tool_result", "tool_use_id": tid, "is_error": False, "content": "ok"}]},
                            "toolUseResult": response})
        self.hook("post-tool", path, after, hook_event_name="PostToolUse", tool_name="AskUserQuestion",
                  tool_use_id=tid, tool_input=ask, tool_response=response)
        code, out, _ = self.spa("answer", tag, "--choice", label, "--quote", label, now=after)
        return code, self.obj(out)
