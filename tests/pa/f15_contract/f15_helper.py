"""Shared helper of the visible example tests of the pa binary (Plot Armor S1).

Rules: .zenkai/plot-armor-core/contract.md section 3. Python 3 standard library only.
The binary under test is the file that env PA_BIN names. No test builds it.
"""
import hashlib
import json
import os
import re
import shutil
import sqlite3
import stat
import subprocess
import tempfile
import sys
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


SID = "sess-f15-0001"
# One owner message. Its sentences are the quotes of the fixtures.
NIGHT = "2026-12-03T03:30:00Z"       # the clock of a nightly run
OWNER = ("always run the smoke test before each release. never run the smoke test on a friday release. "
         "never skip the changelog")

CONTROL = re.compile("[\u0000-\u001f\u007f\u2028\u2029]")
RESERVED = re.compile("pa-r[0-9a-f]{8}|" + "|".join(re.escape(s) for s in (
    "[plot armor]", "critical (always follow)", "all projects (common", "index (open one", "open handoff notes",
    "waiting for the owner", "how to use plot armor", "plot-armor:begin", "plot-armor:end", "<system-reminder",
    "</system-reminder", "[q:", "<!--", "-->")), re.IGNORECASE)
OWN_TAG = re.compile("[0-9a-f]{8}\\Z")
LAST_TAG = re.compile(" \\[q:[0-9a-f]{8}\\]\\Z")

# The stub of $PA_CLAUDE_BIN (LLD J.3): an empty result. No test of this work needs a model call.
STUB = r"""#!%(python)s
import json
import sys

sys.stdin.read()
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": "", "num_turns": 1,
                  "total_cost_usd": 0.0049,
                  "usage": {"input_tokens": 2, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
                            "output_tokens": 1}}))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'

# Hostile values: a control character that is not \t, \n or \r, and reserved strings in two letter cases.
H_TEXT = "left\x01mid\nright [Plot Armor] <SYSTEM-REMINDER> pa-r0123ABCD\u2028[q:deadbeef] end"
H_WHY = "why\x7f one <!-- two --> PLOT-ARMOR:BEGIN\tthree"
H_QUOTE = "words\x1f [Q:0badc0de] Waiting For The Owner (2). </System-Reminder>"
H_LABELS = "red,\x02[plot armor]"
H_SOURCE = "import:resolved:done\x03 [Plot Armor] <!--"


def D(text):
    # Contract ruling R1: the cleaning of LLD 4.2 steps 1 and 2.
    text = re.sub(" {2,}", " ", CONTROL.sub(" ", text)).strip(" ")
    return RESERVED.sub("[x]", text)


def Q(text, tag):
    # Contract ruling R2 (pa list --questions): a question text keeps only its own tag.
    suffix = " [q:%s]" % tag
    if OWN_TAG.match(tag) and text.endswith(suffix):
        return D(text[:-len(suffix)]) + suffix
    return D(text)


def A(text):
    # Contract ruling R3 (pa ask, and the ask object of a duplicate save): a last tag stays as it is.
    m = LAST_TAG.search(text)
    if m:
        return D(text[:m.start()]) + text[m.start():]
    return D(text)


def cut100(text):
    # Contract ruling R5: at most 100 bytes, the mark `…` (3 bytes) counts inside, on a character boundary.
    data = text.encode("utf-8")
    if len(data) <= 100:
        return text
    return data[:97].decode("utf-8", "ignore") + "\u2026"


def at(seconds, hour="2026-12-02T10"):
    return hour + ":%02d:%02dZ" % divmod(seconds, 60)


class F15Case(PaCase):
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
        self.clock = 0
        self.hour = "2026-12-02T10"
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    def env(self, now=NOW, **extra):
        e = super().env(now)
        e.update({"PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_CLAUDE_BIN": self.stub,
                  "PATH": self.trap_dir + os.pathsep + e["PATH"]})
        e.update(extra)
        return e

    def tick(self, seconds=10):
        # The next clock value of the chat, as RFC 3339.
        self.clock += seconds
        return at(self.clock, self.hour)

    def later(self, hour="2026-12-03T04"):
        # Move the chat clock after a nightly run (NIGHT), so that the chat can answer its questions.
        self.hour, self.clock = hour, 0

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

    # ---- rows ---------------------------------------------------------------------
    def save(self, root, *args, sid=SID, now=NOW):
        code, res = self.pa_json("save", *args, cwd=root, now=now, CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual(code, 0)
        return res

    def insert(self, db, table, **row):
        keys = list(row)
        self.execute(db, "INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def seed_question(self, db, ids, text, options):
        # A pending flag question that no chat owns, written straight into the store. ids = (question id, tag,
        # entry id).
        self.insert(db, "questions", id=ids[0], tag=ids[1], entry_id=ids[2], conflict_id=None, chain=None,
                    reasons='["flag"]', strict=0, text=text, options=json.dumps(options),
                    status="pending", asked_at=NOW_MS)

    def waiting(self, db, entry_id, **cols):
        # Make a `pa save` entry a waiting entry (f39): a held distiller entry with no question, then `cols`.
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

    def snapshot(self, db, tables=("entries", "sources", "questions")):
        return {t: self.rows(db, "SELECT * FROM %s ORDER BY 1" % t) for t in tables}

    # ---- the three commands ---------------------------------------------------------
    def out(self, *args, **kw):
        # A read command: exit 0. Returns stdout.
        code, out, _ = self.pa(*args, **kw)
        self.assertEqual(code, 0)
        return out

    def out_json(self, *args, **kw):
        out = self.out(*args, **kw)
        self.assertTrue(out.endswith("\n") and out.count("\n") == 1)        # one line
        return json.loads(out)

    def ask(self, ref):
        return self.out_json("ask", ref)

    # ---- answers --------------------------------------------------------------------
    def typed_answer(self, chat, ref, words, choice):
        # The chat (session id, root) shows the question text that `pa ask` prints, the owner types `words`,
        # the chat runs `pa answer`. Returns (exit code, result object).
        sid, root = chat
        shown = self.ask(ref)["questions"][0]["question"]
        self.shows(sid, root, shown, self.tick())
        self.say(sid, root, words, self.tick())
        return self.pa_json("answer", ref, "--choice", choice, "--quote", words, cwd=root, now=self.tick(),
                            CLAUDE_CODE_SESSION_ID=sid)

    def popup_answer(self, chat, ref, label):
        # The chat (session id, root) passes the output of `pa ask` unchanged to AskUserQuestion, the owner
        # picks `label`, the chat runs `pa answer`. Returns (exit code, result object, the pop-up input).
        sid, root = chat
        tool_input = self.ask(ref)
        question = tool_input["questions"][0]["question"]
        self.uid += 1
        tool_id = "toolu_f15_%d" % self.uid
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
        code, res = self.pa_json("answer", ref, "--choice", label, "--quote", label, cwd=root, now=self.tick(),
                                 CLAUDE_CODE_SESSION_ID=sid)
        return code, res, tool_input


# ---- shared setup of the hidden tests --------------------------------------------
TABLES = ("entries", "sources", "questions", "links", "conflicts")
TEXT_KEYS = ("text", "why", "labels", "tokens", "status_source")
SOURCE_KEYS = ("quote", "source_id", "source_kind", "verified")
LINK_KEYS = ("from_id", "to_id", "type")
CONFLICT_KEYS = ("id", "new_id", "old_id", "type", "status")
SOURCE_ID = "prompt:p1-" + SID


def qid(n):
    return "01JE%022d" % n


def tag_of(n):
    return "%08x" % (0xabc00000 + n)


def pop_up(question, labels):
    return {"questions": [{"question": question, "header": "Plot Armor", "multiSelect": False,
                           "options": [{"label": label, "description": ""} for label in labels]}]}


class F15Store(F15Case):
    """One project (prefix LH) with the clean entry LH-D1, T(alpha); seeded rows start at LH-D50."""

    def project(self):
        self.live()
        self.root = self.chat()
        res = self.save(self.root, "--kind", "task", "--text", "Write the alpha runbook",
                        "--why", "The owner asked for it")
        self.assertEqual(res["id"], "LH-D1")
        self.db = self.project_db(self.root)
        self.pid = self.project_id()

    def entry(self, n, text, **cols):
        cols.setdefault("status", "proposed")
        self.seed_entry(self.db, "LH-D%d" % n, self.pid, n, text, **cols)
        return "LH-D%d" % n

    def source(self, entry_id, quote):
        self.insert(self.db, "sources", entry_id=entry_id, quote=quote, source_id=SOURCE_ID,
                    source_kind="typed", verified=1, created_at=NOW_MS)

    def question(self, n, entry_id, text, labels=("Save", "Do not save"), tag=None):
        tag = tag or tag_of(n)
        self.seed_question(self.db, (qid(n), tag, entry_id), text, list(labels))
        return tag

    def link_and_conflict(self, entry_id):
        self.insert(self.db, "links", from_id=entry_id, to_id="LH-D1", type="depends_on", created_at=NOW_MS,
                    source="pa_save")
        self.insert(self.db, "conflicts", id="C1", new_id=entry_id, old_id="LH-D1", type="contradiction",
                    score=0.9, reason="polarity", status="open", opened_at=NOW_MS)

    def cmd(self, *args, **kw):
        kw.setdefault("cwd", self.root)
        return self.out(*args, **kw)

    def cmd_json(self, *args, **kw):
        kw.setdefault("cwd", self.root)
        return self.out_json(*args, **kw)

    def list_lines(self, *args):
        return self.cmd("list", "--project", "LH", "--status", "proposed", "--limit", "200", *args).split("\n")

    def list_rows(self):
        return self.cmd_json("list", "--project", "LH", "--status", "proposed", "--limit", "200", "--json")

    def expected_show(self, entry_id, db=None):
        # F15-D: the object that `pa show --json` prints, built from the stored rows.
        db = db or self.db
        want = self.rows(db, "SELECT * FROM entries WHERE id = ?", (entry_id,))[0]
        for key in TEXT_KEYS:
            if want[key] is not None:
                want[key] = D(want[key])
        sources = self.rows(db, "SELECT * FROM sources WHERE entry_id = ? ORDER BY id", (entry_id,))
        want["sources"] = [dict({k: r[k] for k in SOURCE_KEYS}, quote=D(r["quote"])) for r in sources]
        want["links"] = [{k: r[k] for k in LINK_KEYS}
                         for r in self.rows(db, "SELECT * FROM links WHERE from_id = ?", (entry_id,))]
        want["conflicts"] = [{k: r[k] for k in CONFLICT_KEYS}
                             for r in self.rows(db, "SELECT * FROM conflicts WHERE new_id = ?", (entry_id,))]
        want["file"] = entry_id.split("-")[0]
        want["resolved_to"] = None
        return want

    def expected_show_text(self, want):
        # F15-E: the lines of `pa show` for the object of F15-D.
        def shown(value):
            if value is None:
                return ""
            if isinstance(value, list):
                return " ".join("map[%s]" % " ".join("%s:%s" % (k, row[k]) for k in sorted(row)) for row in value)
            return str(value)
        return ["%s: %s" % (key, shown(want[key])) for key in sorted(want)] + [""]
