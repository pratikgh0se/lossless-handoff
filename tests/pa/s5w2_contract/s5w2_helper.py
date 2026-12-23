"""Shared helper of the hidden tests of s5-scan-guard. Python 3 standard library only.

The binary under test is the file that env PA_BIN names. No test builds it.
"""
import datetime
import hashlib
import json
import os
import re
import shutil
import signal
import sqlite3
import subprocess
import sys
import tempfile
import time
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"
LIVE = "2026-12-02T11:30:00.000Z"   # a live lease
DEAD = "2026-12-02T09:30:00.000Z"   # an expired lease

SID = "sess-hid-0001"
SID2 = "sess-hid-0002"
SID3 = "sess-hid-0003"
OWNER = "from this point run the smoke test before each release, please"
OWNER2 = "the second chat talks about the changelog only"
UNSEEN = "always tag the build before any release goes out"

BLOCKED = "deploy --prod /srv/app/build 123 'to prod' deadbeef1234"
SHAPE = 'deploy --prod /\u2026/build N "\u2026" H'
REASON = "a deploy to prod needs the owner"
ERROR = "PreToolUse:Bash hook error: BLOCKED by dcg deploy\nreason: " + REASON + "\nmore text"
GOOD = "deploy --staging /srv/app/build 7"
GOOD_SHAPE = "deploy --staging /\u2026/build N"
TOKEN = "ghp_" + "A1b2C3d4E5" * 3
MASK = "[REDACTED:github]"
ELL = "\u2026"
WHY = "Code-recorded guard blocks."
HEAD = "Guard dcg blocks here: "

STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
sys.stdin.read()
with open(os.path.join(here, "calls.jsonl"), "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:]}) + "\n")
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": "", "num_turns": 1,
                  "total_cost_usd": 0.0049, "usage": {"input_tokens": 2, "cache_creation_input_tokens": 0,
                                                      "cache_read_input_tokens": 0, "output_tokens": 1}}))
"""

TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    base = datetime.datetime(2026, 12, 2, 10, 0, 0) + datetime.timedelta(seconds=seconds)
    return base.strftime("%Y-%m-%dT%H:%M:%SZ")


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def job_id(n):
    return "01%024d" % n


def empty(value):
    return value is None or value == ""


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def blen(text):
    return len(text.encode("utf-8"))


def cut_bytes(text, n):
    """The longest prefix of at most n bytes that ends at a character boundary."""
    return text.encode("utf-8")[:n].decode("utf-8", "ignore")


# ---- transcript records (LLD J.1) --------------------------------------------
def said(uuid, text, sid=SID, ts=NOW_MS):
    return {"type": "assistant", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ts,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def use_block(tool_id, command, name="Bash"):
    value = {"command": command} if name == "Bash" else {"file_path": command}
    return {"type": "tool_use", "id": tool_id, "name": name, "input": value}


def tool_use(tool_id, command, sid=SID, ts=NOW_MS, name="Bash"):
    return {"type": "assistant", "uuid": "a-" + tool_id, "parentUuid": None, "sessionId": sid, "timestamp": ts,
            "cwd": "/r", "message": {"role": "assistant", "content": [use_block(tool_id, command, name)]}}


def tool_result(tool_id, content, is_error=False, sid=SID, ts=NOW_MS):
    block = {"type": "tool_result", "tool_use_id": tool_id, "content": content}
    if is_error is not None:
        block["is_error"] = is_error
    return {"type": "user", "uuid": "r-" + tool_id, "parentUuid": "a-" + tool_id, "sessionId": sid,
            "timestamp": ts, "message": {"role": "user", "content": [block]}}


def pair(tool_id, command, content="ok", is_error=False, sid=SID, ts=NOW_MS, use_ts=NOW_MS, name="Bash"):
    return [tool_use(tool_id, command, sid, use_ts, name), tool_result(tool_id, content, is_error, sid, ts)]


def blocked(tool_id, command=BLOCKED, error=ERROR, sid=SID, ts=NOW_MS):
    return pair(tool_id, command, error, True, sid=sid, ts=ts)


def good(tool_id, command=GOOD, sid=SID):
    return pair(tool_id, command, "done", False, sid=sid)


def reads(prefix, n, sid=SID):
    out = []
    for i in range(n):
        out += pair("%s%d" % (prefix, i), "/srv/app/README.md", "text", sid=sid, name="Read")
    return out


class Case(unittest.TestCase):
    """One temp folder T per test: T/pa, T/claude, T/home, T/work."""

    def setUp(self):
        binary = os.environ.get("PA_BIN", "")
        if not (binary and os.path.isfile(binary)):
            self.fail("PA_BIN does not name the pa binary")
        self.bin = os.path.abspath(binary)
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-hid-"))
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
        self.paths = {}
        self.roots = {}
        self.root = None
        self.project_id = None
        self.stub_calls = 0
        self.blocks_seeded = 0
        self.addCleanup(self.no_model_call)

    def no_model_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))
        self.assertEqual(self.calls(), self.stub_calls)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return 0
        with open(path, encoding="utf-8") as f:
            return len(f.read().splitlines())

    # ---- running the binary -------------------------------------------------
    def env(self, now=NOW, spawn=False, **extra):
        e = {
            "PATH": self.trap_dir + os.pathsep + os.environ.get("PATH", ""),
            "PA_HOME": self.home, "PA_CLAUDE_HOME": self.claude, "HOME": self.fake_home, "PA_NOW": now,
            "PA_TZ": "UTC", "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1", "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "PA_CLAUDE_BIN": self.stub,
        }
        if spawn:
            del e["PA_NO_SPAWN"]
            e["PA_DRAIN_LIMIT_S"] = "3"
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, spawn=False, timeout=30, **extra):
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, spawn, **extra), timeout=timeout)
        return p.returncode, p.stdout, p.stderr

    def start(self, args, cwd=None, now=NOW, spawn=False, **extra):
        p = subprocess.Popen([self.bin] + list(args), stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                             stderr=subprocess.PIPE, text=True, cwd=cwd or self.work,
                             env=self.env(now, spawn, **extra))
        self.addCleanup(self.reap, p)
        return p

    def reap(self, p):
        if p.poll() is None:
            p.kill()
            p.communicate()

    def drain(self, now=at(120), **extra):
        """`pa job run --drain` in the foreground. Returns the process id of the drain."""
        p = self.start(["job", "run", "--drain"], now=now, **extra)
        out, _ = p.communicate("", timeout=30)
        self.assertEqual((p.returncode, out), (0, ""))
        return p.pid

    # ---- files and store ----------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self, root=None):
        return os.path.join(self.home, "stores", project_key(root or self.root) + ".db")

    def rows(self, db, sql, args=()):
        con = sqlite3.connect(db, timeout=10)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def execute(self, db, sql, args=()):
        con = sqlite3.connect(db, timeout=10)
        try:
            con.execute(sql, args)
            con.commit()
        finally:
            con.close()

    def q(self, sql, args=()):
        return self.rows(self.common_db(), sql, args)

    def x(self, sql, args=()):
        self.execute(self.common_db(), sql, args)

    def insert(self, db, table, row):
        keys = list(row)
        self.execute(db, "INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def events(self, ev=None):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        out = []
        with open(path, encoding="utf-8") as f:
            for line in f.read().split("\n"):
                if line.strip():
                    try:
                        out.append(json.loads(line))
                    except ValueError:
                        pass   # a line that is being written
        return [e for e in out if ev is None or e.get("ev") == ev]

    def log_text(self):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return ""
        with open(path, encoding="utf-8") as f:
            raw = f.read()
        return raw + "\n" + "\n".join(json.dumps(e, ensure_ascii=False) for e in self.events())

    def assert_not_stored_or_logged(self, secret):
        folder = os.path.join(self.home, "stores")
        for name in os.listdir(folder):
            with open(os.path.join(folder, name), "rb") as f:
                self.assertNotIn(secret.encode(), f.read(), name)
        self.assertNotIn(secret, self.log_text())

    # ---- sessions -------------------------------------------------------------
    def git_root(self, name, parent=None):
        root = os.path.join(parent or os.path.join(self.t, "roots"), name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=30)
        return root

    def live(self):
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump({"mode": "live"}, f)
        os.chmod(path, 0o600)
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def transcript(self, sid, records, slug="-r"):
        folder = os.path.join(self.claude, "projects", slug)
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, sid + ".jsonl")
        self.write(path, records)
        return path

    def write(self, path, records, mode="a"):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, mode, encoding="utf-8") as f:
            f.write("".join(json.dumps(r) + "\n" for r in records))
        return path

    def typed_record(self, sid, cwd, text, prompt_id="p1", uuid="u1", ts=NOW_MS):
        return {"type": "user", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ts,
                "cwd": cwd, "promptId": prompt_id, "entrypoint": "cli", "promptSource": "typed",
                "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}

    def session(self, sid=SID, words=OWNER, root=None):
        """An interactive session in a git project: one typed owner record and its prompt hook."""
        if root is None:
            if self.root is None:
                self.root = self.git_root("lossless-handoff")
            root = self.root
        self.roots[sid] = root
        self.paths[sid] = self.transcript(sid, [self.typed_record(sid, root, words, "p1-" + sid, "u1-" + sid)])
        self.assertEqual(self.prompt(sid, NOW, "p1-" + sid, words)[0], 0)
        rows = self.q("SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
        self.assertEqual(len(rows), 1)
        if root == self.root:
            self.project_id = rows[0]["project_id"]
        return self.paths[sid]

    def headless(self, sid=SID3):
        """A session with interactive 0 (sdk-cli)."""
        if self.root is None:
            self.root = self.git_root("lossless-handoff")
        self.roots[sid] = self.root
        record = self.typed_record(sid, self.root, "run the nightly report job now", "p1-" + sid, "u1-" + sid)
        record["entrypoint"] = "sdk-cli"
        del record["origin"]
        self.paths[sid] = self.transcript(sid, [record])
        code = self.hook("prompt", "UserPromptSubmit", sid, entrypoint="sdk-cli",
                         prompt="run the nightly report job now", prompt_id="p1-" + sid)[0]
        self.assertEqual(code, 0)
        self.assertEqual(self.q("SELECT interactive FROM sessions WHERE sid = ?", (sid,)), [{"interactive": 0}])
        return self.paths[sid]

    def no_project_session(self, sid=SID):
        """A session whose cwd holds 2 git repos as direct children."""
        folder = os.path.join(self.t, "multi")
        os.makedirs(folder)
        self.git_root("one", folder)
        self.git_root("two", folder)
        self.roots[sid] = folder
        self.paths[sid] = self.transcript(sid, [self.typed_record(sid, folder, OWNER, "p1-" + sid, "u1-" + sid)])
        self.assertEqual(self.prompt(sid, NOW, "p1-" + sid, OWNER)[0], 0)
        self.assertEqual(self.q("SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,)), [])
        return self.paths[sid]

    def add(self, records, sid=SID):
        self.write(self.paths[sid], records)

    def size(self, sid=SID):
        return os.path.getsize(self.paths[sid])

    def pad(self, count, sid=SID, tag="n"):
        """Add `count` assistant records of more than 400 bytes each."""
        self.add([said("%s%d" % (tag, i), "note %d " % i + "x" * 400, sid) for i in range(count)], sid)

    def pad_to(self, size, sid=SID):
        base = len(json.dumps(said("pad", "", sid)).encode()) + 1
        fill = size - self.size(sid) - base
        self.assertGreater(fill, 0)
        self.add([said("pad", "x" * fill, sid)], sid)
        self.assertEqual(self.size(sid), size)

    # ---- hooks ----------------------------------------------------------------
    def stdin_for(self, name, sid, **fields):
        data = {"session_id": sid, "transcript_path": self.paths[sid], "cwd": self.roots[sid],
                "hook_event_name": name}
        data.update(fields)
        return json.dumps(data)

    def hook(self, event, name, sid=SID, now=NOW, entrypoint="cli", env=None, spawn=False, **fields):
        extra = dict(env or {}, CLAUDE_CODE_ENTRYPOINT=entrypoint)
        return self.pa("hook", event, cwd=self.roots[sid], stdin=self.stdin_for(name, sid, **fields), now=now,
                       spawn=spawn, **extra)

    def hook_proc(self, event, name, sid=SID, now=NOW, entrypoint="cli", spawn=False, **fields):
        p = self.start(["hook", event], cwd=self.roots[sid], now=now, spawn=spawn, CLAUDE_CODE_ENTRYPOINT=entrypoint)
        return p, self.stdin_for(name, sid, **fields)

    def prompt(self, sid=SID, now=at(60), prompt_id="p-next", text="go on with the work please", **kw):
        return self.hook("prompt", "UserPromptSubmit", sid, now=now, prompt=text, prompt_id=prompt_id, **kw)

    def pre_compact(self, sid=SID, now=at(60), **kw):
        return self.hook("pre-compact", "PreCompact", sid, now=now, trigger="auto", custom_instructions="", **kw)

    def session_end(self, sid=SID, now=at(61), **kw):
        return self.hook("session-end", "SessionEnd", sid, now=now, reason="other", **kw)

    def fail_hook(self, tool_id, command=BLOCKED, error=ERROR, sid=SID, now=at(30), **kw):
        code = self.hook("post-tool-failure", "PostToolUseFailure", sid, now=now, tool_name="Bash",
                         tool_use_id=tool_id, tool_input={"command": command}, error=error, is_interrupt=False, **kw)[0]
        self.assertEqual(code, 0)

    def ok_hook(self, tool_id, command, sid=SID, now=at(30)):
        code = self.hook("post-tool", "PostToolUse", sid, now=now, tool_name="Bash", tool_use_id=tool_id,
                         tool_input={"command": command},
                         tool_response={"stdout": "ok", "stderr": "", "interrupted": False})[0]
        self.assertEqual(code, 0)

    def save(self, sid=SID, quote=UNSEEN, **kw):
        kw.setdefault("now", at(90))
        return self.pa("save", "--kind", "rule", "--text", "Tag the build before any release", "--why", "release safety",
                       "--quote", quote, cwd=self.roots[sid], CLAUDE_CODE_SESSION_ID=sid,
                       CLAUDE_CODE_ENTRYPOINT="cli", **kw)

    def add_unseen(self, sid=SID):
        self.add([self.typed_record(sid, self.roots[sid], UNSEEN, "p2-" + sid, "u2-" + sid, ms(50))], sid)

    # ---- jobs -----------------------------------------------------------------
    def job_row(self, n, type="scan", sid=SID, **cols):
        row = {"id": job_id(n), "type": type, "project_id": self.project_id, "sid": sid,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": ms(n)}
        if type == "guard_line":
            row.update(sid=None, trigger='["guard_block"]')
        row.update(cols)
        return row

    def seed_job(self, n, type="scan", sid=SID, **cols):
        self.insert(self.common_db(), "jobs", self.job_row(n, type, sid, **cols))
        return job_id(n)

    def seed_many(self, rows):
        con = sqlite3.connect(self.common_db(), timeout=10)
        try:
            for row in rows:
                keys = list(row)
                con.execute("INSERT INTO jobs (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                            [row[k] for k in keys])
            con.commit()
        finally:
            con.close()

    def seed_running(self, n, type="scan", sid=SID, lease=LIVE, attempts=1, **cols):
        cols.update(status="running", attempts=attempts, pid=1, started_at=DEAD, lease_until=lease)
        return self.seed_job(n, type, sid, **cols)

    def hold_distill_slots(self):
        for n in (901, 902):
            self.seed_running(n, "distill", "other-%d" % n)

    def job(self, n):
        rows = self.q("SELECT * FROM jobs WHERE id = ?", (job_id(n),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def state(self, n):
        job = self.job(n)
        return job["status"], job["attempts"]

    def jobs(self, type, sid=SID):
        return self.q("SELECT * FROM jobs WHERE type = ? AND sid = ? ORDER BY created_at, id", (type, sid))

    def triggers(self, type, sid=SID):
        return [(j["status"], json.loads(j["trigger"])) for j in self.jobs(type, sid)]

    def guard_jobs(self, project_id=None):
        return self.q("SELECT * FROM jobs WHERE type = 'guard_line' AND project_id = ? ORDER BY created_at, id",
                      (project_id or self.project_id,))

    def job_lines(self, n):
        return [e for e in self.events("job") if e.get("job_id") == job_id(n)]

    def drains(self):
        return [(e.get("claimed"), e.get("why")) for e in self.events("job_drain")]

    def scan(self, n=1, sid=SID, now=at(120)):
        self.seed_job(n, "scan", sid)
        self.drain(now=now)
        self.assertEqual(self.state(n), ("done", 1))

    # ---- rows of the scan -----------------------------------------------------
    def km(self, tool_id):
        return self.q("SELECT * FROM key_moments WHERE tool_use_id = ?", (tool_id,))

    def gb(self, tool_id):
        return self.q("SELECT * FROM guard_blocks WHERE tool_use_id = ?", (tool_id,))

    def one_km(self, tool_id):
        rows = self.km(tool_id)
        self.assertEqual(len(rows), 1)
        return rows[0]

    def one_gb(self, tool_id):
        rows = self.gb(tool_id)
        self.assertEqual(len(rows), 1)
        return rows[0]

    def assert_no_rows(self, *tool_ids):
        for tool_id in tool_ids:
            self.assertEqual((self.km(tool_id), self.gb(tool_id)), ([], []))

    def cursor_rows(self, path):
        rows = self.q("SELECT path, sid, off FROM scan_cursors")
        return [(r["sid"], r["off"]) for r in rows if os.path.realpath(r["path"]) == os.path.realpath(path)]

    def cursor_paths(self, path):
        """Cursor rows stored under this very path or under its file name."""
        return [r for r in self.q("SELECT path FROM scan_cursors")
                if r["path"] == path or os.path.basename(r["path"]) == os.path.basename(path)]

    def cursor(self, sid=SID):
        rows = self.cursor_rows(self.paths[sid])
        return rows[0][1] if rows else None

    def set_cursor(self, path, off, sid=SID):
        self.x("INSERT OR REPLACE INTO scan_cursors (path, sid, off) VALUES (?, ?, ?)", (path, sid, off))

    def interactive(self, sid=SID):
        return self.q("SELECT interactive FROM sessions WHERE sid = ?", (sid,))[0]["interactive"]

    def owner_rows(self, *source_ids):
        marks = ",".join("?" * len(source_ids))
        return self.q("SELECT source_id, kind, confirmed FROM owner_inputs WHERE source_id IN (%s)" % marks, source_ids)

    def sub_folder(self, sid=SID):
        return os.path.join(os.path.dirname(self.paths[sid]), sid, "subagents")

    def sub(self, name, records, sid=SID):
        return self.write(os.path.join(self.sub_folder(sid), name),
                          [dict(r, isSidechain=True) for r in records])

    # ---- chains ---------------------------------------------------------------
    def successor_records(self, sid, uuids):
        boundary = {"type": "system", "subtype": "compact_boundary", "uuid": "bnd-" + sid, "parentUuid": None,
                    "logicalParentUuid": uuids[0], "sessionId": sid, "timestamp": NOW_MS,
                    "compactMetadata": {"trigger": "auto"}}
        copies = [said(u, "copied " + u, sid) for u in uuids[1:]]
        return [{"type": "ai-title", "sessionId": sid, "aiTitle": "t"}, boundary] + copies + [
            said("own-" + sid, "own record", sid)]

    def start_successor(self, sid, records, now):
        self.roots[sid] = self.root
        self.paths[sid] = self.transcript(sid, records)
        self.assertEqual(self.hook("session-start", "SessionStart", sid, now=now, source="startup")[0], 0)

    def chain_of(self, sid):
        return self.q("SELECT chain FROM sessions WHERE sid = ?", (sid,))[0]["chain"]

    # ---- spawned drains (R17) -------------------------------------------------
    def wait_drain(self):
        deadline = time.time() + 30
        while time.time() < deadline:
            lines = self.events("job_drain")
            if lines:
                pid = lines[0].get("pid")
                self.wait_gone(pid)
                return pid
            time.sleep(0.1)
        self.fail("no job_drain line")

    def wait_gone(self, pid):
        if not isinstance(pid, int) or pid <= 1:
            return
        deadline = time.time() + 20
        while time.time() < deadline:
            try:
                os.kill(pid, 0)
            except OSError:
                return
            time.sleep(0.1)
        try:
            os.kill(pid, signal.SIGKILL)
        except OSError:
            pass

    def assert_no_drain(self):
        time.sleep(5)
        lines = self.events("job_drain")
        for line in lines:
            self.wait_gone(line.get("pid"))
        self.assertEqual(lines, [])

    # ---- guard entries --------------------------------------------------------
    def seed_block(self, reason=REASON, shape="deploy one", alt=None, ts=None, guard="dcg", tool_id=None,
                   project_id=None, sid=SID):
        self.blocks_seeded += 1
        tool_id = tool_id or "toolu_w6_%03d" % self.blocks_seeded
        self.insert(self.common_db(), "guard_blocks", {
            "tool_use_id": tool_id, "project_id": project_id or self.project_id, "tool": "Bash", "guard": guard,
            "reason": reason, "shape": shape, "alternative": alt, "sid": sid, "ts": ts or ms(self.blocks_seeded)})
        return tool_id

    def guard_line(self, n=1, now=at(120)):
        self.seed_job(n, "guard_line")
        self.drain(now=now)
        self.assertEqual(self.state(n), ("done", 1))

    def guard_entries(self, guard=None, status="active"):
        db = self.project_db()
        if not os.path.isfile(db):
            return []
        rows = self.rows(db, "SELECT * FROM entries WHERE origin = 'guard' ORDER BY num")
        head = "Guard %s blocks here: " % guard
        return [r for r in rows if (status is None or r["status"] == status)
                and (guard is None or r["text"].startswith(head))]

    def entry(self, guard="dcg"):
        rows = self.guard_entries(guard)
        self.assertEqual(len(rows), 1)
        return rows[0]

    def all_entries(self):
        return self.rows(self.project_db(), "SELECT * FROM entries ORDER BY num")

    def entry_by_id(self, entry_id):
        return self.rows(self.project_db(), "SELECT * FROM entries WHERE id = ?", (entry_id,))[0]

    def seed_entry(self, db, entry_id, project_id, num, text, origin="pa_save", kind="dead_end"):
        self.insert(db, "entries", {
            "id": entry_id, "project_id": project_id, "num": num, "kind": kind, "text": text, "why": "seeded",
            "tokens": "seed", "neg": 0, "priority": "normal", "status": "active", "hold": 0, "trust": "claude",
            "origin": origin, "created_at": NOW_MS, "changed_at": NOW_MS, "changed_chain": "migration",
            "content_hash": "0" * 64})
