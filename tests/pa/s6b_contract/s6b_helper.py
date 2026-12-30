"""Shared helper of the example tests of s6b-meaning-recall (meaning search and `pa brief`).

Rules: .zenkai/s6b-meaning-recall/contract.md section 2 (H1 to H16). Python 3 standard library only.
The binary under test is the file that env PA_BIN names; its file name is `pa`. No test builds it.

The helper holds all that a test needs: the temp folders, the full environment of a `pa` run, the stub of
the model program, the trap, the embed stub (LLD J.4), made-up vectors, chat files, hooks, jobs and the
index file of LLD 2.4. It imports no other helper.
"""
import datetime
import fcntl
import hashlib
import http.server
import json
import math
import os
import re
import shutil
import socket
import sqlite3
import stat
import struct
import subprocess
import sys
import tempfile
import threading
import time
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"
NIGHT = "2026-12-03T03:30:00Z"       # the clock of a nightly run
SID = "sess-s6b-0001"
DIMS = 1024
MODEL = "bge-m3"
KEEP = "30m"
REMOTE = "http://embed.example.test:11434"      # a name that is not loopback; `.test` never resolves
OWNER = "please look at the login page tomorrow. the release is on friday"

REASONS = ("mode_word", "config_off", "no_vectors", "model_changed", "embed_remote_refused",
           "embed_unreachable", "embed_timeout", "embed_bad_answer")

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

FTS_IF_MISSING = ("CREATE VIRTUAL TABLE IF NOT EXISTS entries_fts USING fts5(text, why, labels, "
                  "content='entries', tokenize='unicode61 remove_diacritics 2')")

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


def made_up_key():
    # A made-up key of the B.1 kind `github`, built from parts at run time (rule H12).
    return "gh" + "p_" + "A1b2C3d4E5" * 3


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def at(seconds, hour="2026-12-02T10"):
    return hour + ":%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds, hour="2026-12-02T10"):
    return hour + ":%02d:%02d.000Z" % divmod(seconds, 60)


def job_id(n):
    return "01JS6B%020d" % n      # 26 characters, in the order of n


def mode(path):
    return stat.S_IMODE(os.stat(path).st_mode)


# ---- vectors ------------------------------------------------------------------------------------------

def axis(i, scale=1.0):
    # The vector with `scale` on axis i. A test uses the axes 0 to 511 for its own vectors.
    v = [0.0] * DIMS
    v[i] = scale
    return v


def mix(weights):
    # weights: {axis: weight}. The result has length 1.
    v = [0.0] * DIMS
    for i, w in weights.items():
        v[i] = float(w)
    n = math.sqrt(sum(x * x for x in v))
    return [x / n for x in v]


def text_vec(text):
    # The default answer of the stub: 8 axes of 512 to 1023 from the sha256 of the text, with length 3.
    # The length is not 1, so a stored unit vector proves that `pa` normalises.
    digest = hashlib.sha256(text.encode("utf-8")).digest()
    v = [0.0] * DIMS
    for k in range(8):
        i = 512 + ((digest[2 * k] << 8 | digest[2 * k + 1]) % 512)
        v[i] += 1.0 if digest[16 + k] % 2 else -1.0
    n = math.sqrt(sum(x * x for x in v)) or 1.0
    return [3.0 * x / n for x in v]


def blob(vec):
    # A vector as `pa` stores it: 1,024 little-endian float32 values, unit length.
    n = math.sqrt(sum(x * x for x in vec))
    return struct.pack("<%df" % DIMS, *[x / n for x in vec])


def unblob(data):
    return list(struct.unpack("<%df" % (len(data) // 4), data))


def length(vec):
    return math.sqrt(sum(x * x for x in vec))


def dot(a, b):
    return sum(x * y for x, y in zip(a, b))


# ---- chunks (LLD B.6, contract ruling R6) -----------------------------------------------------------------

def chunk_text(text, size=1500):
    # The reference function of B.6. A char is one Unicode code point.
    text = text.strip()
    if len(text) <= size:
        chunks = [text]
    else:
        pieces = []
        for para in re.split(r"\n\s*\n", text):
            para = para.strip()
            if not para:
                continue
            if len(para) <= size:
                pieces.append(para)
                continue
            for sentence in re.split(r"(?<=[.!?])\s+", para):
                for i in range(0, len(sentence), size):
                    pieces.append(sentence[i:i + size])
        chunks, open_chunk = [], ""
        for piece in pieces:
            if not open_chunk:
                open_chunk = piece
            elif len(open_chunk) + 2 + len(piece) <= size:
                open_chunk += "\n\n" + piece
            else:
                chunks.append(open_chunk)
                open_chunk = piece
        if open_chunk:
            chunks.append(open_chunk)
    return [c for c in chunks if len(c) >= 20]


# ---- clean text of `pa brief` (contract ruling R19) ---------------------------------------------------------

# LLD 4.2 step 1: each of these characters is printed as one blank.
PRINT_BLANK = set(range(0x20)) | {0x7f, 0x2028, 0x2029}
RESERVED = re.compile("(?i)pa-r[0-9a-f]{8}|" + "|".join(re.escape(s) for s in (
    "[plot armor]", "critical (always follow)", "all projects (common", "index (open one", "open handoff notes",
    "waiting for the owner", "how to use plot armor", "plot-armor:begin", "plot-armor:end", "<system-reminder",
    "</system-reminder", "<!--", "-->", "[q:")))


def deliver(text):
    # The reference function of clean text (the cleaning of `pa list`): blanks for control characters, joined
    # blanks, a trim, then `[x]` for each reserved string.
    flat = "".join(" " if ord(c) in PRINT_BLANK else c for c in text)
    flat = re.sub(" {2,}", " ", flat).strip(" ")
    return RESERVED.sub("[x]", flat)


# ---- output of `pa recall` (LLD 9.2) ----------------------------------------------------------------------

HIT = re.compile(r"(\S+):(\d+) (\d{4}-\d\d-\d\d \d\d:\d\d) (user|assistant|tool) \[(word|meaning|both)\]: (.*)")


def hits(out):
    # The hit lines of a `pa recall` output (all lines after the first), each as a dict.
    found = []
    for line in out.splitlines()[1:]:
        m = HIT.fullmatch(line)
        if m is None:
            raise AssertionError("not a hit line: %r" % line[:80])
        found.append({"id": m.group(1) + ":" + m.group(2), "sid": m.group(1), "line": int(m.group(2)),
                      "time": m.group(3), "role": m.group(4), "tag": m.group(5), "snippet": m.group(6)})
    return found


def rrf(*lists):
    # The RRF sums of LLD 9.5 for lists of names (rank from 1). Returns {name: sum}.
    sums = {}
    for names in lists:
        for rank, name in enumerate(names, 1):
            sums[name] = sums.get(name, 0.0) + 1.0 / (60 + rank)
    return sums


def p95(values):
    # Rule H14: the 19th smallest of 20 values.
    return sorted(values)[18]


# ---- the embed stub (LLD J.4) -----------------------------------------------------------------------------

class EmbedStub:
    """A local stand-in for the embed service. It listens on 127.0.0.1 and an own port.

    requests  each request that arrived, in order: {"method", "target", "host", "body"}. `target` is the
              request target of the first line (`/api/embed`; a full URL when the stub was used as a proxy).
              `body` is the parsed JSON, or None.
    table     a list of (needle, vector). An input gets the vector of the first needle that it holds, else
              `text_vec(input)`.
    status    the status of each answer (default 200).
    delay     seconds to wait before each answer.
    answer    None, or a function(body) -> (status, bytes) that replaces the normal answer. When it returns
              None, the normal answer is sent. `len(stub.requests)` is the number of the request, from 1.
    hook      None, or a function(request number from 1, body) that runs before the answer (and before the
              delay), in the thread of the request.
    """

    def __init__(self, status=200, delay=0.0, table=None):
        self.status, self.delay, self.table = status, delay, list(table or [])
        self.answer = self.hook = None
        self.extra_headers = {}
        self.requests = []
        self.closed = False
        self.lock = threading.Lock()
        stub = self

        class Handler(http.server.BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, *args):
                pass

            def serve(self):
                size = int(self.headers.get("Content-Length") or 0)
                raw = self.rfile.read(size) if size else b""
                try:
                    body = json.loads(raw.decode("utf-8"))
                except ValueError:
                    body = None
                with stub.lock:
                    stub.requests.append({"method": self.command, "target": self.path,
                                          "host": self.headers.get("Host", ""), "body": body})
                    number = len(stub.requests)
                if stub.hook:
                    stub.hook(number, body)
                if stub.delay:
                    time.sleep(stub.delay)
                status, data = stub.reply(body)
                try:
                    self.send_response(status)
                    for name, value in stub.extra_headers.items():
                        self.send_header(name, value)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(data)))
                    self.end_headers()
                    self.wfile.write(data)
                except OSError:
                    pass          # the caller gave up (a timeout test)

            do_POST = do_GET = do_PUT = do_CONNECT = serve

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.server.daemon_threads = True
        self.port = self.server.server_address[1]
        self.url = "http://127.0.0.1:%d" % self.port
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def vector(self, text):
        for needle, vec in self.table:
            if needle in text:
                return vec
        return text_vec(text)

    def reply(self, body):
        if self.answer:
            out = self.answer(body)
            if out is not None:
                return out
        if self.status != 200:
            return self.status, b'{"error":"stub"}'
        inputs = body.get("input") if isinstance(body, dict) else None
        if not isinstance(inputs, list):
            return 400, b'{"error":"no input"}'
        out = {"model": body.get("model"), "embeddings": [self.vector(t) for t in inputs]}
        return 200, json.dumps(out).encode("utf-8")

    def bodies(self):
        with self.lock:
            return [r["body"] for r in self.requests]

    def inputs(self):
        # Every input text, in the order of arrival.
        out = []
        for body in self.bodies():
            out.extend(body["input"])
        return out

    def close(self):
        if self.closed:
            return
        self.closed = True
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(5)


class QueueWatch:
    """Reads the jobs table each 10 ms in a thread of the test (contract S6B10-G).

    `seen` holds the ids of the index jobs that a read found with the status `queued`; `reads` counts the reads."""

    SQL = ("SELECT id FROM jobs WHERE status = 'queued' "
           "AND type IN ('index_words', 'index_meaning', 'embed_entries')")

    def __init__(self, db):
        self.db, self.seen, self.reads = db, set(), 0
        self.stop = threading.Event()
        self.thread = threading.Thread(target=self.run, daemon=True)

    def run(self):
        while not self.stop.is_set():
            try:
                con = sqlite3.connect(self.db, timeout=1)
                try:
                    rows = con.execute(self.SQL).fetchall()
                finally:
                    con.close()
                self.seen.update(r[0] for r in rows)
                self.reads += 1
            except sqlite3.Error:
                pass
            time.sleep(0.01)

    def __enter__(self):
        self.thread.start()
        return self

    def __exit__(self, *exc):
        self.stop.set()
        self.thread.join(timeout=10)



def dead_url():
    # A loopback address on which nothing listens: the port was free a moment ago.
    s = socket.socket()
    try:
        s.bind(("127.0.0.1", 0))
        return "http://127.0.0.1:%d" % s.getsockname()[1]
    finally:
        s.close()


# ---- the test case ---------------------------------------------------------------------------------------

class S6BCase(unittest.TestCase):
    """One temp folder T per test: T/pa (PA_HOME), T/claude (PA_CLAUDE_HOME), T/home (HOME), T/work (cwd),
    T/stub (the model program), T/bin (the trap). The embed address is a dead loopback port until
    `stub()` starts the embed stub."""

    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin) and os.path.basename(self.bin) == "pa"):
            self.fail("PA_BIN does not name a binary with the file name pa")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-gate-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "bin")
        for d in (self.claude, self.fake_home, self.work, self.stub_dir, self.trap_dir):
            os.makedirs(d)
        self.model = os.path.join(self.stub_dir, "model-cli")
        for path, text in ((self.model, STUB % {"python": sys.executable}),
                           (os.path.join(self.trap_dir, "claude"), TRAP)):
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            os.chmod(path, 0o755)
        self.addCleanup(self.no_trap_call)
        self.embed_url = dead_url()
        self.paths = {}       # sid -> chat file
        self.roots = {}       # project name -> root
        self.uid = 0

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    # ---- running the binary (rule H1: a full, explicit environment) ------------------------------------
    def env(self, now=NOW, **extra):
        e = {
            "PATH": self.trap_dir + os.pathsep + os.environ.get("PATH", ""),
            "PA_HOME": self.home,
            "PA_CLAUDE_HOME": self.claude,
            "HOME": self.fake_home,
            "PA_NOW": now,
            "PA_NO_SPAWN": "1",
            "PA_NO_LAUNCHD": "1",
            "PA_TZ": "UTC",
            "PA_EMBED_URL": self.embed_url,
            "PA_CLAUDE_BIN": self.model,
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_CONFIG_NOSYSTEM": "1",
        }
        e.update(extra)
        return {k: v for k, v in e.items() if v is not None}

    def pa(self, *args, cwd=None, stdin="", now=NOW, timeout=60, **extra):
        """Run pa. Returns (exit code, stdout, stderr)."""
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=timeout)
        return p.returncode, p.stdout, p.stderr

    def pa_json(self, *args, **kw):
        code, out, _ = self.pa(*args, **kw)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout is not one JSON value (exit %d)" % code)

    def timed(self, *args, **kw):
        # Returns (seconds of wall time, (exit code, stdout, stderr)).
        start = time.monotonic()
        res = self.pa(*args, **kw)
        return time.monotonic() - start, res

    # ---- the embed stub ---------------------------------------------------------------------------------
    def stub(self, **kw):
        # Start the embed stub and make it the embed address of each later `pa` run.
        s = EmbedStub(**kw)
        self.addCleanup(s.close)
        self.embed_url = s.url
        return s

    def proxy_env(self, s):
        # The variables that make the stub the HTTP proxy of a `pa` run (rule H13).
        return {"HTTP_PROXY": s.url, "http_proxy": s.url, "HTTPS_PROXY": s.url, "https_proxy": s.url,
                "ALL_PROXY": s.url, "all_proxy": s.url}

    def second_stub(self, **kw):
        # A second stub that is not the embed address: a test names it as the proxy (contract S6B1-G).
        s = EmbedStub(**kw)
        self.addCleanup(s.close)
        return s

    def busy(self, db):
        # Hold the write lock of a store file in a second connection (contract S6B8-I). The caller ends it
        # with `con.execute("ROLLBACK")`.
        con = sqlite3.connect(db, timeout=5, isolation_level=None)
        self.addCleanup(con.close)
        con.execute("BEGIN IMMEDIATE")
        return con

    def watch_queued(self):
        # `with self.watch_queued() as watch: ...` reads the jobs table during the block.
        return QueueWatch(self.common_db())


    # ---- files and rows ---------------------------------------------------------------------------------
    def config(self, **values):
        # Write config.json before the first `pa` run, for example config(mode="live", meaning_search=False).
        os.makedirs(self.home, mode=0o700, exist_ok=True)
        path = os.path.join(self.home, "config.json")
        old = {}
        if os.path.exists(path):
            with open(path, encoding="utf-8") as f:
                old = json.load(f)
        old.update(values)
        with open(path, "w", encoding="utf-8") as f:
            json.dump(old, f)
        os.chmod(path, 0o600)

    def live(self):
        self.config(mode="live")
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self, root):
        return os.path.join(self.home, "stores", project_key(root) + ".db")

    def index_db(self, root):
        return os.path.join(self.home, "recall", project_key(root) + ".db")

    def rows(self, db, sql, args=()):
        con = sqlite3.connect(db, timeout=30)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def execute(self, db, sql, args=()):
        con = sqlite3.connect(db, timeout=30)
        try:
            con.execute(sql, args)
            con.commit()
        finally:
            con.close()

    def insert(self, db, table, **row):
        keys = list(row)
        self.execute(db, "INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def has_table(self, db, name):
        return bool(self.rows(db, "SELECT 1 FROM sqlite_master WHERE name = ?", (name,)))

    def dump(self, db):
        # Every row of every plain table of a store file, for a "nothing changed" check.
        names = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                  "AND sql NOT LIKE 'CREATE VIRTUAL%' AND name NOT LIKE 'entries_fts%' "
                                                  "AND name NOT LIKE 'sqlite_%' ORDER BY name")]
        return {n: sorted(self.rows(db, "SELECT * FROM %s" % n), key=repr) for n in names}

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

    # ---- the word index of the entries (entries_fts) ----------------------------------------------------
    def fts_ids(self, db, word):
        # The ids of the entries that an FTS query for one word finds, in rowid order.
        self.assertTrue(self.has_table(db, "entries_fts"), "the store file has no entries_fts table")
        return [r["id"] for r in self.rows(
            db, "SELECT e.id FROM entries_fts f JOIN entries e ON e.rowid = f.rowid "
                "WHERE entries_fts MATCH ? ORDER BY f.rowid", ('"%s"' % word,))]

    def fts_size(self, db):
        return self.rows(db, "SELECT COUNT(*) AS n FROM entries_fts_docsize")[0]["n"]

    def entry_count(self, db):
        return self.rows(db, "SELECT COUNT(*) AS n FROM entries")[0]["n"]

    def drop_fts(self, db):
        # Make a store file as some released tests seed it: with entries and with no entries_fts table.
        self.execute(db, "DROP TABLE entries_fts")
        self.assertFalse(self.has_table(db, "entries_fts"))

    # ---- chats ------------------------------------------------------------------------------------------
    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=30)
        self.roots[name] = root
        return root

    def chat_file(self, sid, slug="-r"):
        return os.path.join(self.claude, "projects", slug, sid + ".jsonl")

    def write_records(self, sid, records, slug="-r"):
        path = self.chat_file(sid, slug)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(r) + "\n")
        self.paths[sid] = path
        return path

    def typed_record(self, sid, cwd, text, prompt_id="p1", uuid="u1", ts=NOW_MS):
        return {"type": "user", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ts,
                "cwd": cwd, "promptId": prompt_id, "entrypoint": "cli", "promptSource": "typed",
                "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}

    def assistant_record(self, sid, cwd, text, uuid="a1", ts=NOW_MS):
        return {"type": "assistant", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ts,
                "cwd": cwd, "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}

    def hook(self, event, name, sid, root, now=NOW, **fields):
        # One main-chat hook event (LLD J.2). event: `prompt`, `session-start`, `session-end`, `pre-compact`.
        stdin = {"session_id": sid, "transcript_path": self.paths[sid], "cwd": root, "hook_event_name": name}
        stdin.update(fields)
        return self.pa("hook", event, cwd=root, stdin=json.dumps(stdin), now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def say(self, sid, root, text, now=NOW):
        # The owner types `text`: the chat file record and its prompt hook.
        self.uid += 1
        prompt_id = "p%d-%s" % (self.uid, sid)
        self.write_records(sid, [self.typed_record(sid, root, text, prompt_id, "u%d-%s" % (self.uid, sid),
                                                   now[:-1] + ".000Z")])
        code, _, _ = self.hook("prompt", "UserPromptSubmit", sid, root, now=now, prompt=text, prompt_id=prompt_id)
        self.assertEqual(code, 0)

    def answers(self, sid, root, text, now=NOW):
        # The model writes `text` into the chat file. No hook runs.
        self.uid += 1
        self.write_records(sid, [self.assistant_record(sid, root, text, "a%d-%s" % (self.uid, sid),
                                                       now[:-1] + ".000Z")])

    def session(self, sid=SID, words=OWNER, name="lossless-handoff", now=NOW):
        # An interactive session in a git project: one typed owner record and its prompt hook. The project
        # of a root named `lossless-handoff` gets the prefix `LH`. Returns the root.
        root = self.roots.get(name) or self.git_root(name)
        self.say(sid, root, words, now=now)
        return root

    def project_id(self, sid=SID):
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
        self.assertEqual(len(rows), 1)
        return rows[0]["project_id"]

    def prefix(self, project_id):
        return self.rows(self.common_db(), "SELECT prefix FROM projects WHERE id = ?", (project_id,))[0]["prefix"]

    # ---- entries ----------------------------------------------------------------------------------------
    def save(self, root, *args, sid=SID, now=NOW, **extra):
        # `pa save` in the chat `sid`: exit 0. Returns the result object (LLD G.2).
        code, res = self.pa_json("save", *args, cwd=root, now=now, CLAUDE_CODE_SESSION_ID=sid, **extra)
        self.assertEqual(code, 0)
        return res

    def task(self, root, text, why="made-up reason", sid=SID, now=NOW, **extra):
        # A task with no quote: a proposed entry with hold 0 and no question. Returns the result object.
        return self.save(root, "--kind", "task", "--text", text, "--why", why, sid=sid, now=now, **extra)

    def set_entry(self, db, entry_id, **cols):
        self.execute(db, "UPDATE entries SET %s WHERE id = ?" % ", ".join(k + " = ?" for k in cols),
                     list(cols.values()) + [entry_id])

    def seed_entry(self, db, entry_id, project_id, num, text, why="seeded", kind="rule", status="active",
                   priority="normal", **cols):
        # An `entries` row that the test writes. It gets no entries_fts row and no entry_vecs row.
        row = {"id": entry_id, "project_id": project_id, "num": num, "kind": kind, "text": text, "why": why,
               "tokens": "seed", "neg": 0, "priority": priority, "status": status, "hold": 0, "trust": "owner",
               "origin": "pa_save", "created_at": NOW_MS, "changed_at": NOW_MS, "changed_chain": "seed",
               "content_hash": "0" * 64}
        row.update(cols)
        self.insert(db, "entries", **row)

    def seed_vec(self, db, entry_id, vec, model=MODEL):
        self.insert(db, "entry_vecs", entry_id=entry_id, model=model, vec=blob(vec))

    # ---- jobs -------------------------------------------------------------------------------------------
    def seed_job(self, n, type, project_id, **cols):
        # A queued jobs row that the test writes. An index job and a guard_line job have `sid` NULL.
        row = {"id": job_id(n), "type": type, "project_id": project_id, "sid": None, "trigger": '["test"]',
               "status": "queued", "created_at": ms(n)}
        row.update(cols)
        self.insert(self.common_db(), "jobs", **row)
        return row["id"]

    def job(self, n):
        rows = self.rows(self.common_db(), "SELECT * FROM jobs WHERE id = ?", (job_id(n),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def jobs(self, type, project_id=None):
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = ? AND (?2 IS NULL OR project_id = ?2) "
                                           "ORDER BY created_at, id", (type, project_id))

    def drain(self, now=at(120), timeout=120, **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, timeout=timeout, **extra)
        self.assertEqual((code, out), (0, ""))

    def nightly(self, now=NIGHT, timeout=120, **extra):
        code, out, _ = self.pa("nightly", "--no-backup", now=now, timeout=timeout, **extra)
        self.assertEqual((code, out), (0, ""))

    def guard_block(self, n, project_id, reason, shape, alt=None, guard="dcg", sid=SID):
        # One guard_blocks row that the test writes (LLD 8.1). A guard_line job makes the line of 8.2 from them.
        self.insert(self.common_db(), "guard_blocks", tool_use_id="toolu_s6b_%03d" % n, project_id=project_id,
                    tool="Bash", guard=guard, reason=reason, shape=shape, alternative=alt, sid=sid, ts=ms(n))

    def guard_line(self, n, project_id, now=at(120)):
        # One guard_line job of the project, run to its end.
        self.seed_job(n, "guard_line", project_id, trigger='["guard_block"]')
        self.drain(now=now)
        self.assertEqual((self.job(n)["status"], self.job(n)["attempts"]), ("done", 1))

    # ---- the index file (LLD 2.4) -----------------------------------------------------------------------
    def make_index(self, root, model=MODEL):
        # An index file that the test writes, with the DDL of LLD 2.4, WAL and the 3 meta rows.
        folder = os.path.join(self.home, "recall")
        os.makedirs(folder, mode=0o700, exist_ok=True)
        os.chmod(folder, 0o700)
        db = self.index_db(root)
        con = sqlite3.connect(db)
        try:
            con.execute("PRAGMA journal_mode = WAL")
            con.executescript(INDEX_DDL)
            con.executemany("INSERT INTO meta (k, v) VALUES (?, ?)",
                            [("schema_version", "1"), ("model", model), ("built_at", NOW_MS)])
            con.commit()
        finally:
            con.close()
        os.chmod(db, 0o600)
        return db

    def index_msg(self, db, msg_id, path, line, role, text, ts=NOW_MS, vecs=()):
        # One `msgs` row with its FTS row, and one `chunks` row for each vector of `vecs`.
        con = sqlite3.connect(db, timeout=30)
        try:
            con.execute("INSERT INTO msgs (id, path, line, uuid, ts, role, text) VALUES (?, ?, ?, ?, ?, ?, ?)",
                        (msg_id, path, line, "uuid-%d" % msg_id, ts, role, text))
            con.execute("INSERT INTO msgs_fts (rowid, text) VALUES (?, ?)", (msg_id, text))
            for k, vec in enumerate(vecs):
                con.execute("INSERT INTO chunks (msg_id, chunk, vec) VALUES (?, ?, ?)", (msg_id, k, blob(vec)))
            con.commit()
        finally:
            con.close()

    def index_file(self, db, path, sid, off=0, size=0, mtime=0, meaning_off=0, agent=None):
        self.insert(db, "files", path=path, sid=sid, chain=sid, agent=agent, off=off, size=size, mtime=mtime,
                    meaning_off=meaning_off)

    def chunks(self, db):
        return self.rows(db, "SELECT c.msg_id, c.chunk, c.vec, m.role, m.text, m.path, m.line FROM chunks c "
                             "JOIN msgs m ON m.id = c.msg_id ORDER BY c.msg_id, c.chunk")

    def reindex(self, db):
        # The test builds entries_fts again (the FTS5 `rebuild` command), after it wrote entries by SQL.
        con = sqlite3.connect(db, timeout=30)
        try:
            con.execute(FTS_IF_MISSING)
            con.execute("INSERT INTO entries_fts(entries_fts) VALUES('rebuild')")
            con.commit()
        finally:
            con.close()

    def big_index(self, root, sid, n=42000, words="harbour crane"):
        # An index file with n user and assistant rows and n chunks rows, for the speed test (S6B5-H).
        # Each 500th text holds `words`. Each vector is one of the axes 512 to 1023.
        db = self.make_index(root)
        path = self.chat_file(sid)
        start = datetime.datetime(2026, 6, 1, tzinfo=datetime.timezone.utc)
        con = sqlite3.connect(db, timeout=30)
        try:
            con.execute("INSERT INTO files (path, sid, chain, agent, off, size, mtime, meaning_off) "
                        "VALUES (?, ?, ?, NULL, ?, ?, 1, ?)", (path, sid, sid, n * 100, n * 100, n * 100))
            con.executemany(
                "INSERT INTO msgs (id, path, line, uuid, ts, role, text) VALUES (?, ?, ?, ?, ?, ?, ?)",
                ((i, path, i, "uuid-%d" % i,
                  (start + datetime.timedelta(seconds=60 * i)).strftime("%Y-%m-%dT%H:%M:%S.000Z"),
                  "user" if i % 2 else "assistant",
                  "made-up note %d about the %s of dock %d and its ledger" % (i, words if i % 500 == 0 else "anchor", i % 97))
                 for i in range(1, n + 1)))
            con.execute("INSERT INTO msgs_fts (rowid, text) SELECT id, text FROM msgs")

            def vectors():
                for i in range(1, n + 1):
                    v = bytearray(4 * DIMS)
                    struct.pack_into("<f", v, 4 * (512 + i % 512), 1.0)
                    yield i, 0, bytes(v)
            con.executemany("INSERT INTO chunks (msg_id, chunk, vec) VALUES (?, ?, ?)", vectors())
            con.commit()
        finally:
            con.close()
        return db

    def hold_lock(self, root):
        # Take the lock file of the index of a project (LLD 7.7). Close the returned file to free it.
        folder = os.path.join(self.home, "recall")
        os.makedirs(folder, mode=0o700, exist_ok=True)
        path = os.path.join(folder, project_key(root) + ".lock")
        f = open(path, "a")
        os.chmod(path, 0o600)
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        self.addCleanup(f.close)
        return f

    def index_words(self, n, project_id, now=at(60)):
        # One index_words job of S6a, run to its end: it writes the msgs rows of the chat files of the project.
        self.seed_job(n, "index_words", project_id)
        self.drain(now=now)
        self.assertEqual(self.job(n)["status"], "done")

    def index_meaning(self, n, project_id, now=at(120), **extra):
        # One index_meaning job, run by a drain. Returns its jobs row.
        self.seed_job(n, "index_meaning", project_id)
        self.drain(now=now, **extra)
        return self.job(n)

    # ---- the read commands --------------------------------------------------------------------------------
    def recall(self, *args, code=0, **kw):
        # `pa recall`: returns stdout. The first line is the mode line.
        got, out, _ = self.pa("recall", *args, **kw)
        self.assertEqual(got, code)
        return out

    def brief(self, *args, code=0, **kw):
        got, out, _ = self.pa("brief", *args, **kw)
        self.assertEqual(got, code)
        return out

    # ---- an owner answer ------------------------------------------------------------------------------------
    def accepted(self, root, text, why="made-up reason", sid=SID, second=30):
        # An entry of `pa save` that the owner makes active: a dead end with a quote that nobody typed gets a
        # flag question; the chat shows it, the owner types `yes`, the chat runs `pa answer`. Needs the mode
        # live. Returns the entry id.
        res = self.save(root, "--kind", "dead_end", "--text", text, "--why", why,
                        "--quote", "zzz qqq never typed here", sid=sid, now=at(second))
        tag = res["ask"]["tag"]
        self.answers(sid, root, res["ask"]["text"], now=at(second + 5))
        self.say(sid, root, "yes", now=at(second + 10))
        code, out = self.pa_json("answer", tag, "--choice", "Save", "--quote", "yes", cwd=root,
                                 now=at(second + 15), CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual((code, out.get("status")), (0, "applied"))
        rows = self.rows(self.project_db(root), "SELECT status FROM entries WHERE id = ?", (res["id"],))
        self.assertEqual(rows, [{"status": "active"}])
        return res["id"]

    # ---- fixtures of the search tests -----------------------------------------------------------------------
    QUERY = "harbour crane"

    def crane_index(self, root, sid=SID):
        # An index file of 6 messages of one chat file for the query "harbour crane", whose stub vector is
        # axis 0 (`crane_stub`). Line: role, words of the query, dot product with the query vector.
        #   1 user       yes  0.196      2 assistant  yes  0.447      3 user  no  1.0
        #   4 tool       yes  no vector  5 user "ok"  no   no chunk   6 assistant  no  no vector yet
        # So {y} = 5 and {x} = 4. The times rise with the line, 60 s apart.
        db = self.make_index(root)
        path = self.paths[sid]
        self.index_file(db, path, sid, off=1000, size=1000, mtime=1, meaning_off=0)
        rows = ((1, "user", "the harbour crane needs a new cable", [mix({0: 0.2, 10: 1.0})]),
                (2, "assistant", "order the harbour crane cable from the supplier today", [mix({0: 0.5, 11: 1.0})]),
                (3, "user", "lifting gear at the port must be replaced soon", [axis(0)]),
                (4, "tool", "Bash harbour crane inventory output", []),
                (5, "user", "ok", []),
                (6, "assistant", "the invoice for the office chairs arrived this morning", []))
        for line, role, text, vecs in rows:
            self.index_msg(db, line, path, line, role, text, ts=ms(60 * line), vecs=vecs)
        return db

    def crane_stub(self, **kw):
        # The embed stub that gives each text with the words "harbour crane" the vector axis 0 (length 2).
        return self.stub(table=[(self.QUERY, axis(0, 2.0))], **kw)


# ---- additions of the hidden tests --------------------------------------------------------------------------

def when(stamp):
    # A stored time (RFC 3339, with or without a fraction) as a datetime.
    return datetime.datetime.fromisoformat(stamp.replace("Z", "+00:00"))


def near(d, k=10):
    # A unit vector whose dot product with axis(0) is d; the rest lies on axis k.
    return mix({0: d, k: math.sqrt(1.0 - d * d)})


def paras(*words, size=1000):
    # One paragraph of `size` chars for each word, with no sentence end.
    return [((w + " ") * size)[:size - 1] + "z" for w in words]


NOTES = ["made-up note %02d about the harbour crane and dock %02d" % (n, n) for n in range(1, 71)]


class IndexCase(S6BCase):
    """A chat of project P and an index file of P that the test writes, with one `files` row."""

    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.pid = self.project_id()
        self.p = self.prefix(self.pid)
        self.db = self.make_index(self.root)
        self.path = self.paths[SID]
        self.index_file(self.db, self.path, SID, off=9000, size=9000, mtime=2000)

    def msg(self, n, text, role="user", vecs=(), ts=None, path=None):
        self.index_msg(self.db, n, path or self.path, n, role, text, ts=ts or ms(n), vecs=vecs)

    def behind(self):
        f = self.rows(self.db, "SELECT off, meaning_off FROM files")[0]
        return f["meaning_off"] < f["off"]

    def vec_count(self):
        return self.rows(self.db, "SELECT COUNT(*) AS n FROM chunks")[0]["n"]


def reasons(case):
    return [e.get("reason") for e in case.events("embed_fail")]
