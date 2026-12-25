"""Shared helper of the visible example tests of the work s6a-word-recall (pa recall, pa open, index_words).

Rules: .zenkai/s6a-word-recall/contract.md Part 1 section 2 (H1 to H14). Python 3 standard library only.
The binary under test is the file that env PA_BIN names. Its file name is `pa`. No test builds it.
The hidden helper holds a copy of this file: the hidden folder cannot read tests/pa/examples/.
"""
import contextlib
import datetime
import fcntl
import hashlib
import json
import os
import re
import shutil
import sqlite3
import stat
import subprocess
import tempfile
import time
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")

# The index file of LLD 2.4, word for word.
INDEX_DDL = """
CREATE TABLE files (path TEXT PRIMARY KEY, sid TEXT NOT NULL, chain TEXT NOT NULL, agent TEXT, off INTEGER NOT NULL,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL, meaning_off INTEGER NOT NULL DEFAULT 0);
CREATE TABLE msgs (id INTEGER PRIMARY KEY, path TEXT NOT NULL, line INTEGER NOT NULL, uuid TEXT, ts TEXT,
  role TEXT NOT NULL CHECK (role IN ('user','assistant','tool')), text TEXT NOT NULL, UNIQUE (path, line, role));
CREATE VIRTUAL TABLE msgs_fts USING fts5(text, content='msgs', content_rowid='id', tokenize='unicode61 remove_diacritics 2');
CREATE TABLE chunks (msg_id INTEGER NOT NULL REFERENCES msgs(id), chunk INTEGER NOT NULL, vec BLOB NOT NULL,
  PRIMARY KEY (msg_id, chunk));
CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
"""
INDEX_TABLES = ("files", "msgs", "msgs_fts", "chunks", "meta")

# One hit line of `pa recall` (LLD 9.2, grammar G2 for the id). Use with re.fullmatch.
HIT_RE = re.compile(r"(?P<id>(?P<sid>[A-Za-z0-9_-]+)(?:/(?P<agent>[A-Za-z0-9_-]+))?:(?P<line>\d+)) "
                    r"(?P<time>\d{4}-\d{2}-\d{2} \d{2}:\d{2}) (?P<role>user|assistant|tool) \[word\]: (?P<snippet>.*)")
WORD_ONLY = "mode: word only (meaning off: %s)"
RECALL_CUT = "[output cut at 12,000 bytes; narrow the search]"
OPEN_CUT = "[output cut at 45,000 bytes]"

# The stub of $PA_CLAUDE_BIN (LLD J.3): an empty result. No test of this work needs a model call.
STUB = """#!/bin/sh
cat >/dev/null
printf '%s\\n' '{"type":"result","subtype":"success","is_error":false,"result":"","num_turns":1,"total_cost_usd":0,"usage":{"input_tokens":1,"output_tokens":0}}'
"""
# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = """#!/bin/sh
echo called >> "$(dirname "$0")/called"
exit 1
"""


def at(minute, second=0):
    """A time on the test day: 2026-12-02T10:<minute>:<second>.000Z (minute can be over 59)."""
    t = datetime.datetime(2026, 12, 2, 10, 0, 0) + datetime.timedelta(minutes=minute, seconds=second)
    return t.strftime("%Y-%m-%dT%H:%M:%S.000Z")


def stamp(text):
    """A stored time as a datetime (UTC)."""
    return datetime.datetime.strptime(text[:19], "%Y-%m-%dT%H:%M:%S")


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def mode(path):
    return stat.S_IMODE(os.stat(path).st_mode)


def job_id(n):
    return "J%025d" % n


# The print rule (contract R13): C0, DEL, C1, the line and paragraph separators, the bidi marks and the
# invisible characters (soft hyphen, zero-width characters, U+FEFF, the tag block).
PRINT_BLANK = (set(range(0x20)) | {0x7f} | set(range(0x80, 0xa0)) | {0x61c, 0x200e, 0x200f, 0x2028, 0x2029}
               | set(range(0x202a, 0x202f)) | set(range(0x2066, 0x206a))
               | {0xad, 0x200b, 0x200c, 0x200d, 0x2060, 0xfeff} | set(range(0xe0000, 0xe0080)))
HEAD_RE = re.compile(r"[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)?:[0-9]+ [0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2} "
                     r"(?:user|assistant|tool)")


def flat(text):
    """The text of a snippet source: each character of the print rule is one blank (contract S6A5-D)."""
    return "".join(" " if ord(c) in PRINT_BLANK else c for c in text)


def open_text(text):
    """The text as `pa open` prints it (contract S6A7-A): newline and tab stay; a line of the heading form gets `| `."""
    kept = "".join(" " if (ord(c) in PRINT_BLANK and c not in "\n\t") else c for c in text)
    return "\n".join("| " + line if HEAD_RE.fullmatch(line) else line for line in kept.split("\n"))


def fake_keys():
    """Made-up keys, one or more of each B.1 kind. Built from parts at run time: no key is in this file.

    Each item: (kind, plain text, secret part, masked text)."""
    def run(alphabet, n, shift=0):
        return "".join(alphabet[(i * 7 + shift) % len(alphabet)] for i in range(n))

    upper = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
    mixed = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
    out = []

    def whole(kind, key):
        out.append((kind, "the value " + key + " is set", key, "the value [REDACTED:%s] is set" % kind))

    def part(kind, before, secret, after):
        out.append((kind, before + secret + after, secret, before + "[REDACTED:%s]" % kind + after))

    whole("aws", "AK" + "IA" + run(upper, 16))
    whole("github", "gh" + "p_" + run(mixed, 36, 1))
    whole("slack", "xo" + "xb-" + run("0123456789", 11) + "-" + run(mixed, 14, 2))
    whole("anthropic", "sk" + "-ant-" + run(mixed, 28, 3))
    whole("openai", "sk" + "-" + run(mixed, 30, 4))
    whole("google", "AI" + "za" + run(mixed, 35, 5))
    whole("jwt", "ey" + "J" + run(mixed, 18, 6) + "." + run(mixed, 20, 7) + "." + run(mixed, 22, 8))
    whole("pem", "-----BEGIN " + "RSA PRIVATE" + " KEY-----" + run(mixed, 40, 9) + "-----END " + "RSA PRIVATE" + " KEY-----")
    whole("stripe", "sk" + "_live_" + run(mixed, 26, 10))
    whole("gitlab", "gl" + "pat-" + run(mixed, 22, 11))
    whole("huggingface", "hf" + "_" + run(mixed, 34, 12))
    whole("telegram", run("123456789", 9) + ":A" + "A" + run(mixed, 33, 13))
    part("url", "see https://deploy:", run(mixed, 14, 14), "@db.example.invalid/main now")
    part("secret", 'set pass' + 'word = "', run(mixed, 9, 15) + "-" + run("0123456789", 4), '" in the file')
    part("cookie", "the header Coo" + "kie: ", "session=" + run(mixed, 24, 16), "")
    part("cli", "run mys" + "ql -u root -p", run(mixed, 12, 17) + "9", " shop_db")
    return out


class S6Case(unittest.TestCase):
    """One temp folder T per test: T/pa (PA_HOME), T/claude (PA_CLAUDE_HOME), T/home (HOME), T/work (cwd)."""

    def setUp(self):
        self.bin = os.path.abspath(os.environ.get("PA_BIN", ""))
        if not os.path.isfile(self.bin):
            self.fail("PA_BIN does not name the pa binary")
        if os.path.basename(self.bin) != "pa":
            self.fail("the file name of the binary is not `pa`")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-s6a-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "trap")
        for d in (self.claude, self.fake_home, self.work, self.stub_dir, self.trap_dir):
            os.makedirs(d)
        for folder, name, text in ((self.stub_dir, "model", STUB), (self.trap_dir, "claude", TRAP)):
            path = os.path.join(folder, name)
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            os.chmod(path, 0o755)
        self.addCleanup(self.no_trap)
        self.serial = 0
        self.projects = {}

    def no_trap(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "called")), "a test reached the real model CLI name")

    # ---- running the binary (H1) ----------------------------------------------
    def env(self, now=NOW, spawn=False, **extra):
        e = {
            "PATH": self.trap_dir + os.pathsep + os.environ.get("PATH", ""),
            "PA_HOME": self.home,
            "PA_CLAUDE_HOME": self.claude,
            "HOME": self.fake_home,
            "PA_NOW": now,
            "PA_NO_LAUNCHD": "1",
            "PA_TZ": "UTC",
            "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_CONFIG_NOSYSTEM": "1",
            "PA_CLAUDE_BIN": os.path.join(self.stub_dir, "model"),
        }
        if not spawn:
            e["PA_NO_SPAWN"] = "1"
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, spawn=False, timeout=60, **extra):
        """Run pa. Returns (exit code, stdout, stderr)."""
        p = subprocess.run([self.bin] + list(args), input=stdin.encode("utf-8"), capture_output=True,
                           cwd=cwd or self.work, env=self.env(now, spawn, **extra), timeout=timeout)
        return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")

    def pa_bytes(self, *args, cwd=None, now=NOW, timeout=60, **extra):
        """Run pa. Returns (exit code, stdout as bytes)."""
        p = subprocess.run([self.bin] + list(args), input=b"", capture_output=True, cwd=cwd or self.work,
                           env=self.env(now, False, **extra), timeout=timeout)
        return p.returncode, p.stdout

    def assert_usage(self, result, command):
        """An exit 2 of `pa <command>` (contract R11): nothing on stdout, one stderr line that names the command."""
        code, out, err = result
        self.assertEqual((code, out), (2, ""))
        self.assertRegex(err, r"\Apa: usage: pa %s [^\n]*\n\Z" % command)

    def first(self):
        """The first pa run on this PA_HOME: it makes the folders and the common file."""
        if not os.path.exists(self.common_db()):
            self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def live(self):
        os.makedirs(self.home, mode=0o700, exist_ok=True)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump({"mode": "live"}, f)
        os.chmod(path, 0o600)
        self.first()

    def drain(self, now=NOW, **extra):
        """One `pa job run --drain` in this process tree (PA_NO_SPAWN=1). Returns its stderr."""
        code, _, err = self.pa("job", "run", "--drain", now=now, timeout=120, **extra)
        self.assertEqual(code, 0, "the drain failed")
        return err

    # ---- the common file -------------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def q(self, sql, args=(), db=None):
        con = sqlite3.connect(db or self.common_db(), timeout=10)
        try:
            con.row_factory = sqlite3.Row
            rows = [dict(r) for r in con.execute(sql, args).fetchall()]
            con.commit()
            return rows
        finally:
            con.close()

    def insert(self, table, row, db=None):
        keys = list(row)
        self.q("INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
               [row[k] for k in keys], db)

    def events(self, ev=None):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            out = [json.loads(line) for line in f if line.strip()]
        return [e for e in out if ev is None or e.get("ev") == ev]

    # ---- projects ---------------------------------------------------------------
    def git_root(self, name, parent=None):
        root = os.path.join(parent or os.path.join(self.t, "roots"), name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=30)
        return root

    def project(self, name, prefix, root=None):
        """A registered project: a git root, its projects row and its store file. Returns a dict."""
        self.first()
        root = root or self.git_root(name)
        key = project_key(root)
        pid = self.q("SELECT max(id) AS m FROM projects")[0]["m"] + 1
        self.insert("projects", {"id": pid, "root": root, "prefix": prefix, "name": os.path.basename(root),
                                 "project_key": key, "created_at": NOW_MS})
        version = self.q("PRAGMA user_version")[0]["user_version"]
        ddl = [r["sql"] for r in self.q("SELECT sql FROM sqlite_master WHERE type='table' AND name IN (%s)"
                                        % ",".join("?" * len(PART_A)), PART_A)]
        db = os.path.join(self.home, "stores", key + ".db")
        con = sqlite3.connect(db)
        try:
            for sql in ddl:
                con.execute(sql)
            con.executemany("INSERT INTO meta (k, v) VALUES (?, ?)",
                            [("project_id", str(pid)), ("prefix", prefix), ("project_key", key)])
            con.execute("PRAGMA user_version = %d" % version)
            con.commit()
        finally:
            con.close()
        os.chmod(db, 0o600)
        self.projects[prefix] = {"id": pid, "root": root, "key": key, "prefix": prefix}
        return self.projects[prefix]

    # ---- chat files (LLD J.1) ---------------------------------------------------
    def uid(self, tag="u"):
        self.serial += 1
        return "%s-%06d" % (tag, self.serial)

    def user(self, text, sid="S", cwd="/r", uuid=None, ts=NOW_MS, **more):
        r = {"type": "user", "uuid": uuid or self.uid(), "parentUuid": None, "sessionId": sid, "timestamp": ts,
             "cwd": cwd, "promptId": self.uid("p"), "entrypoint": "cli", "promptSource": "typed",
             "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}
        r.update(more)
        return r

    def assistant(self, text, sid="S", uuid=None, ts=NOW_MS, tools=()):
        """An assistant record with one text block (None: no text block) and one tool_use block per (name, input)."""
        content = [] if text is None else [{"type": "text", "text": text}]
        for name, tool_input in tools:
            content.append({"type": "tool_use", "id": self.uid("toolu"), "name": name, "input": tool_input})
        return {"type": "assistant", "uuid": uuid or self.uid("a"), "parentUuid": None, "sessionId": sid,
                "timestamp": ts, "message": {"role": "assistant", "content": content}}

    def tool_result(self, *contents, sid="S", uuid=None, ts=NOW_MS):
        """A user record with one tool_result block per content (a string, or a list of text blocks)."""
        blocks = [{"type": "tool_result", "tool_use_id": self.uid("toolu"), "is_error": False, "content": c}
                  for c in contents]
        return {"type": "user", "uuid": uuid or self.uid(), "parentUuid": None, "sessionId": sid, "timestamp": ts,
                "message": {"role": "user", "content": blocks}}

    def write(self, path, records, how="a"):
        """Append records, one compact JSON line each. A str item is written as it is (no line end is added)."""
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, how, encoding="utf-8") as f:
            for r in records:
                f.write(r if isinstance(r, str) else json.dumps(r, separators=(",", ":"), ensure_ascii=False) + "\n")
        return path

    def chat_path(self, sid, slug="-r"):
        return os.path.join(self.claude, "projects", slug, sid + ".jsonl")

    def agent_path(self, sid, agent, slug="-r"):
        return os.path.join(self.claude, "projects", slug, sid, "subagents", "agent-%s.jsonl" % agent)

    def chat(self, sid, project, records, slug="-r", chain=None, role="primary", cwd=None, started=None,
             pred=None, path=None):
        """A chat file and its rows in the common file: the chain, the session and one chat_projects row.

        project is a dict of self.project() or None (a chain with no project)."""
        self.first()
        path = self.write(path or self.chat_path(sid, slug), records)
        chain = chain or sid
        if not self.q("SELECT 1 AS x FROM chains WHERE chain = ?", (chain,)):
            self.insert("chains", {"chain": chain, "cycle": 0, "created_at": NOW_MS, "provisional": 0})
        self.insert("sessions", {"sid": sid, "chain": chain, "pred_sid": pred, "transcript": path,
                                 "cwd": cwd or (project["root"] if project else self.work),
                                 "started_at": started or NOW_MS, "last_hook_at": started or NOW_MS, "interactive": 1})
        if project and not self.q("SELECT 1 AS x FROM chat_projects WHERE chain = ? AND project_id = ?",
                                  (chain, project["id"])):
            self.link(chain, project, role)
        return path

    def link(self, chain, project, role):
        self.insert("chat_projects", {"chain": chain, "project_id": project["id"], "role": role, "source": "hook",
                                      "created_at": NOW_MS})

    # ---- jobs -----------------------------------------------------------------------
    def queue(self, project, n=1, **cols):
        """A queued index_words job of the project (sid NULL). Returns its id."""
        row = {"id": job_id(n), "type": "index_words", "project_id": project["id"] if project else None, "sid": None,
               "trigger": '["nightly"]', "status": "queued", "created_at": at(0, n)}
        row.update(cols)
        self.insert("jobs", row)
        return row["id"]

    def job(self, n):
        rows = self.q("SELECT * FROM jobs WHERE id = ?", (job_id(n),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def index(self, project, n=1, now=NOW):
        """Queue an index_words job of the project, run one drain and check that the job is done."""
        self.queue(project, n)
        self.drain(now=now)
        self.assertEqual(self.job(n)["status"], "done", "the index_words job is not done after the drain")

    # ---- the index file ----------------------------------------------------------------
    def recall_dir(self):
        return os.path.join(self.home, "recall")

    def index_db(self, project):
        return os.path.join(self.recall_dir(), project["key"] + ".db")

    def lock_path(self, project):
        return os.path.join(self.recall_dir(), project["key"] + ".lock")

    def iq(self, project, sql, args=()):
        """Rows of the index file of the project. The file must exist."""
        self.assertTrue(os.path.isfile(self.index_db(project)), "no index file of the project")
        return self.q(sql, args, self.index_db(project))

    def msgs(self, project, path=None):
        """The msgs rows as (line, role, text), in the order of path, line and role."""
        rows = self.iq(project, "SELECT path, line, role, text FROM msgs ORDER BY path, line, role")
        return [(r["line"], r["role"], r["text"]) for r in rows if path is None or r["path"] == path]

    def fts(self, project, word):
        """The msgs ids that an FTS query for one word gives."""
        return sorted(r["rowid"] for r in self.iq(project, "SELECT rowid FROM msgs_fts WHERE msgs_fts MATCH ?",
                                                  ('"%s"' % word,)))

    def make_index(self, project, files, msgs):
        """Write the index file of a project by SQL (LLD 2.4, schema_version 1).

        files: dicts with path, sid and optional chain, agent, off, size, mtime.
        msgs: dicts with path, line, role, text and optional uuid, ts. Returns the list of the msgs ids."""
        self.first()
        os.makedirs(self.recall_dir(), mode=0o700, exist_ok=True)
        os.chmod(self.recall_dir(), 0o700)
        db = self.index_db(project)
        con = sqlite3.connect(db)
        ids = []
        try:
            con.executescript(INDEX_DDL)
            con.execute("INSERT INTO meta (k, v) VALUES ('schema_version', '1')")
            for f in files:
                con.execute("INSERT INTO files (path, sid, chain, agent, off, size, mtime) VALUES (?,?,?,?,?,?,?)",
                            (f["path"], f["sid"], f.get("chain", f["sid"]), f.get("agent"), f.get("off", 0),
                             f.get("size", 0), f.get("mtime", 0)))
            for m in msgs:
                cur = con.execute("INSERT INTO msgs (path, line, uuid, ts, role, text) VALUES (?,?,?,?,?,?)",
                                  (m["path"], m["line"], m.get("uuid"), m.get("ts", NOW_MS), m["role"], m["text"]))
                con.execute("INSERT INTO msgs_fts (rowid, text) VALUES (?, ?)", (cur.lastrowid, m["text"]))
                ids.append(cur.lastrowid)
            con.commit()
        finally:
            con.close()
        os.chmod(db, 0o600)
        return ids

    @contextlib.contextmanager
    def held_lock(self, project):
        """Hold flock on recall/<project_key>.lock in this process, which is not the pa process."""
        self.first()
        os.makedirs(self.recall_dir(), mode=0o700, exist_ok=True)
        os.chmod(self.recall_dir(), 0o700)
        fd = os.open(self.lock_path(project), os.O_RDWR | os.O_CREAT, 0o600)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            yield
        finally:
            os.close(fd)

    # ---- pa recall and pa open ---------------------------------------------------------
    def recall(self, *args, project=None, **kw):
        """`pa recall`. Returns (exit code, first line, list of hit dicts, stdout)."""
        argv = ["recall"] + list(args) + (["--project", project["prefix"]] if project else [])
        code, out, _ = self.pa(*argv, **kw)
        lines = out.split("\n")
        if lines and lines[-1] == "":
            lines.pop()
        hits = []
        for line in lines[1:]:
            m = HIT_RE.fullmatch(line)
            if m:
                hits.append(m.groupdict())
        return code, (lines[0] if lines else ""), hits, out

    def open(self, *ids, project=None, **kw):
        """`pa open`. Returns (exit code, stdout)."""
        argv = ["open"] + list(ids) + (["--project", project["prefix"]] if project else [])
        code, out, _ = self.pa(*argv, **kw)
        return code, out

    # ---- hooks (step 8) ----------------------------------------------------------------
    def session(self, sid, root, text="please look at the login page tomorrow"):
        """An interactive chat made by a hook: one typed owner record and its prompt hook. Returns the chat file."""
        path = self.write(self.chat_path(sid), [self.user(text, sid, root, uuid="u1-" + sid, promptId="p1-" + sid)])
        self.assertEqual(self.hook("prompt", "UserPromptSubmit", sid, root, path, prompt=text,
                                   prompt_id="p1-" + sid)[0], 0)
        return path

    def hook(self, event, name, sid, cwd, transcript, now=NOW, **fields):
        data = {"session_id": sid, "transcript_path": transcript, "cwd": cwd, "hook_event_name": name}
        data.update(fields)
        return self.pa("hook", event, cwd=cwd, stdin=json.dumps(data), now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def index_jobs(self, project=None):
        """The index_words rows, oldest first, with the trigger list decoded."""
        rows = self.q("SELECT * FROM jobs WHERE type = 'index_words' ORDER BY created_at, id")
        for r in rows:
            r["trigger"] = json.loads(r["trigger"])
        return [r for r in rows if project is None or r["project_id"] == project["id"]]

    def wait_for(self, check, seconds=20):
        """Poll until check() is true. Returns the last value."""
        end = time.time() + seconds
        while True:
            value = check()
            if value or time.time() > end:
                return value
            time.sleep(0.1)


# ---- additions of the hidden suite -----------------------------------------------
class HiddenCase(S6Case):
    def seed_queued(self, count, first=100):
        """`count` queued scan jobs of no session of the test."""
        con = sqlite3.connect(self.common_db(), timeout=10)
        try:
            for n in range(first, first + count):
                con.execute("INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at) "
                            "VALUES (?, 'scan', NULL, ?, '[\"prompt\"]', 'queued', ?)",
                            (job_id(n), "seed-%d" % n, NOW_MS))
            con.commit()
        finally:
            con.close()

    def queued_count(self):
        return self.q("SELECT count(*) AS n FROM jobs WHERE status = 'queued'")[0]["n"]

    def recall_bytes_of(self):
        out = b""
        for name in os.listdir(self.recall_dir()):
            with open(os.path.join(self.recall_dir(), name), "rb") as f:
                out += f.read()
        return out


class IndexCase(HiddenCase):
    """P with an index file written by SQL (H11 b)."""

    SID = "aaaa1111-0000-4000-8000-00000000000a"

    def setUp(self):
        super().setUp()
        self.p = self.project("lossless-handoff", "LH")

    def build(self, rows, project=None, sid=None):
        """One main file of one sid. Each row: a text, or a dict of line, role, text, ts. Returns the msgs ids."""
        sid = sid or self.SID
        path = self.chat_path(sid)
        msgs = []
        for n, row in enumerate(rows, 1):
            row = {"text": row} if isinstance(row, str) else row
            msgs.append(dict({"path": path, "line": n, "role": "user"}, **row))
        return self.make_index(project or self.p, [{"path": path, "sid": sid}], msgs)

    def hits(self, *args, **kw):
        code, _, hits, _ = self.recall(*args, project=self.p, **kw)
        self.assertEqual(code, 0)
        return hits

    def lines(self, *args, **kw):
        return [int(h["line"]) for h in self.hits(*args, **kw)]

    def usage(self, command, *args):
        self.assert_usage(self.pa(command, *args, "--project", "LH"), command)


class ScanCase(HiddenCase):
    """P for the tests that fill the index by a job."""

    def setUp(self):
        super().setUp()
        self.p = self.project("lossless-handoff", "LH")

    def run_one(self, records, sid="s-one-0001"):
        path = self.chat(sid, self.p, records)
        self.index(self.p)
        return path

    def paths(self, project):
        return sorted(r["path"] for r in self.iq(project, "SELECT DISTINCT path FROM msgs"))

    def file_paths(self, project):
        return sorted(r["path"] for r in self.iq(project, "SELECT path FROM files"))

    def git(self, root, *args):
        subprocess.run(["git", "-C", root, "-c", "user.name=t", "-c", "user.email=t@example.invalid"] + list(args),
                       check=True, capture_output=True, env=self.env(), timeout=30)

    def worktree(self, project, tree):
        os.makedirs(os.path.dirname(tree), exist_ok=True)
        self.git(project["root"], "commit", "-q", "--allow-empty", "-m", "first")
        self.git(project["root"], "worktree", "add", "-q", tree)
        return tree
