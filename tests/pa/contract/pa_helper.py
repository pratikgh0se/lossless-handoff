"""Shared helpers for the hidden tests (standard library only)."""
import datetime
import glob
import hashlib
import json
import os
import re
import shutil
import sqlite3
import stat
import subprocess
import tempfile
import unittest
import uuid

NOW = "2026-12-02T10:00:00Z"
DEAD_URL = "http://127.0.0.1:9"


# --------------------------------------------------------------------------
# Time, text rules
# --------------------------------------------------------------------------
def parse_ts(s):
    return datetime.datetime.strptime(s, "%Y-%m-%dT%H:%M:%SZ")


def iso(d):
    return d.strftime("%Y-%m-%dT%H:%M:%SZ")


def ms(d):
    if isinstance(d, str):
        d = parse_ts(d)
    return d.strftime("%Y-%m-%dT%H:%M:%S.000Z")


def shift(seconds, base=NOW):
    return iso(parse_ts(base) + datetime.timedelta(seconds=seconds))


def norm(s):
    s = s.lower()
    for a, b in (("’", "'"), ("‘", "'"), ("“", '"'), ("”", '"')):
        s = s.replace(a, b)
    s = re.sub(r"\s+", " ", s).strip()
    return s.rstrip(".,;:!?")


STOP = set((
    "a an the and or but if then else of to in on at by for with from into onto as is are was "
    "were be been being it its this that these those there here we you i me my our your he she "
    "they them their his her us so too very just also only all any each every some more most "
    "other such than can could should would will shall may might have has had having do does "
    "did done doing get got put make made let please ok okay yes go ahead now when what which "
    "who how why where about up down out over under again one thing things way like want need"
).split())
LIST_N = set((
    "never not no dont doesnt didnt isnt arent wont cannot cant without stop avoid forbid "
    "forbidden none nothing nobody nowhere neither nor"
).split())


def _raw_tokens(s):
    s = re.sub(r"(?<=[^\W\d_])'(?=[^\W\d_])", "", norm(s))
    return re.findall(r"[^\W_]+", s)


def _stem(t):
    if t.endswith("ies"):
        return t[:-3] + "y"
    if len(t) >= 3 and t.endswith("s") and not t.endswith("ss"):
        t = t[:-1]
    if t.endswith("ing") and len(t) - 3 >= 3:
        t = t[:-3]
    elif t.endswith("ed") and len(t) - 2 >= 3:
        t = t[:-2]
    if t.endswith("e") and len(t) - 1 >= 3:
        t = t[:-1]
    return t


def content_tokens(s):
    out = set()
    for t in _raw_tokens(s):
        if (len(t) == 1 and not t.isdigit()) or t in STOP:
            continue
        t = _stem(t)
        if t not in LIST_N:
            out.add(t)
    return out


def negative(s):
    return 1 if any(t in LIST_N for t in _raw_tokens(s)) else 0


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def sha256(data):
    if isinstance(data, str):
        data = data.encode("utf-8")
    return hashlib.sha256(data).hexdigest()


def mode_of(path):
    return stat.S_IMODE(os.stat(path).st_mode)


# --------------------------------------------------------------------------
# DDL of 2.3
# --------------------------------------------------------------------------
PART_A = """
CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE entries (
  id TEXT PRIMARY KEY, project_id INTEGER NOT NULL, num INTEGER NOT NULL UNIQUE,
  kind TEXT NOT NULL CHECK (kind IN ('rule','decision','task','dead_end','handoff')),
  text TEXT NOT NULL CHECK (length(CAST(text AS BLOB)) BETWEEN 1 AND 300),
  why TEXT NOT NULL DEFAULT '' CHECK (length(CAST(why AS BLOB)) <= 300),
  tokens TEXT NOT NULL,
  neg INTEGER NOT NULL CHECK (neg IN (0,1)),
  priority TEXT NOT NULL CHECK (priority IN ('critical','important','normal')),
  status TEXT NOT NULL CHECK (status IN ('proposed','active','archived','rejected')),
  hold INTEGER NOT NULL DEFAULT 0 CHECK (hold IN (0,1)),
  trust TEXT NOT NULL CHECK (trust IN ('owner','imported','claude','tool','code')),
  origin TEXT NOT NULL CHECK (origin IN ('pa_save','distiller','guard','migration','handoff','move')),
  labels TEXT NOT NULL DEFAULT '', imported_unverified INTEGER NOT NULL DEFAULT 0,
  moved_to TEXT,
  created_at TEXT NOT NULL, created_sid TEXT, created_chain TEXT,
  changed_at TEXT NOT NULL, changed_chain TEXT NOT NULL,
  status_source TEXT, rev INTEGER NOT NULL DEFAULT 1,
  content_hash TEXT NOT NULL);
CREATE INDEX entries_changed ON entries(changed_at);
CREATE TABLE entry_vecs (entry_id TEXT PRIMARY KEY REFERENCES entries(id), model TEXT NOT NULL,
  vec BLOB NOT NULL);
CREATE TABLE sources (id INTEGER PRIMARY KEY, entry_id TEXT NOT NULL REFERENCES entries(id),
  quote TEXT NOT NULL CHECK (length(CAST(quote AS BLOB)) BETWEEN 2 AND 300), source_id TEXT NOT NULL,
  source_kind TEXT NOT NULL CHECK (source_kind IN ('typed','popup','pane','imported','claude','tool')),
  verified INTEGER NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE links (from_id TEXT NOT NULL REFERENCES entries(id), to_id TEXT NOT NULL,
  type TEXT NOT NULL CHECK (type IN ('replaces','depends_on')), created_at TEXT NOT NULL, source TEXT NOT NULL,
  PRIMARY KEY (from_id, to_id, type), CHECK (from_id <> to_id));
CREATE TABLE conflicts (id TEXT PRIMARY KEY, new_id TEXT NOT NULL REFERENCES entries(id),
  old_id TEXT NOT NULL,
  type TEXT NOT NULL CHECK (type IN ('replace','contradiction')), score REAL NOT NULL,
  reason TEXT NOT NULL CHECK (reason IN ('explicit','polarity','numbers')),
  status TEXT NOT NULL CHECK (status IN ('open','use_new','keep_old','keep_both','moot')),
  opened_at TEXT NOT NULL, closed_at TEXT, close_source TEXT,
  CHECK ((status = 'open') = (close_source IS NULL)));
CREATE TABLE questions (id TEXT PRIMARY KEY, tag TEXT NOT NULL UNIQUE,
  entry_id TEXT REFERENCES entries(id), conflict_id TEXT REFERENCES conflicts(id),
  chain TEXT,
  reasons TEXT NOT NULL,
  op TEXT,
  strict INTEGER NOT NULL CHECK (strict IN (0,1)),
  text TEXT NOT NULL CHECK (length(CAST(text AS BLOB)) <= 700 OR (strict = 1 AND length(CAST(text AS BLOB)) <= 1300)),
  options TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending','answered','moot')),
  asked_at TEXT NOT NULL, answered_at TEXT, answer TEXT, answer_source TEXT);
CREATE TABLE applied (claim TEXT PRIMARY KEY, ts TEXT NOT NULL);
CREATE TABLE handoff_notes (entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  title TEXT NOT NULL, done_so_far TEXT NOT NULL,
  next_step TEXT NOT NULL, verify TEXT NOT NULL DEFAULT '',
  refs TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK (state IN ('open','done','withdrawn')), author_chain TEXT NOT NULL,
  closed_by_chain TEXT, closed_at TEXT);
CREATE TABLE autonomy_stats (id INTEGER PRIMARY KEY, kind TEXT NOT NULL, entry_id TEXT NOT NULL,
  outcome TEXT NOT NULL CHECK (outcome IN ('accept','changed','reject')), source TEXT NOT NULL, ts TEXT NOT NULL);
CREATE TABLE import_map (ledger_key TEXT NOT NULL, old_id TEXT NOT NULL, new_id TEXT NOT NULL, PRIMARY KEY (ledger_key, old_id));
CREATE TABLE import_lines (ledger TEXT NOT NULL, line_no INTEGER NOT NULL, raw TEXT NOT NULL, PRIMARY KEY (ledger, line_no));
CREATE TABLE import_proposals (entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  priority TEXT NOT NULL CHECK (priority IN ('critical','important','normal')),
  level TEXT NOT NULL CHECK (level IN ('project','all')), run_id TEXT NOT NULL, created_at TEXT NOT NULL);
"""

COLUMNS = {
    "meta": "k v",
    "entries": "id project_id num kind text why tokens neg priority status hold trust origin labels "
               "imported_unverified moved_to created_at created_sid created_chain changed_at "
               "changed_chain status_source rev content_hash",
    "entry_vecs": "entry_id model vec",
    "sources": "id entry_id quote source_id source_kind verified created_at",
    "links": "from_id to_id type created_at source",
    "conflicts": "id new_id old_id type score reason status opened_at closed_at close_source",
    "questions": "id tag entry_id conflict_id chain reasons op strict text options status asked_at "
                 "answered_at answer answer_source",
    "applied": "claim ts",
    "handoff_notes": "entry_id title done_so_far next_step verify refs state author_chain "
                     "closed_by_chain closed_at",
    "autonomy_stats": "id kind entry_id outcome source ts",
    "import_map": "ledger_key old_id new_id",
    "import_lines": "ledger line_no raw",
    "import_proposals": "entry_id priority level run_id created_at",
    "projects": "id root prefix name project_key md_file created_at",
    "owner_inputs": "source_id sid chain kind words question labels paste_suspect text_sha ts confirmed",
    "consumed": "source_id command target ts state claim",
    "chains": "chain cycle created_at forked_from merged_into provisional",
    "sessions": "sid chain pred_sid transcript cwd started_at ended_at last_hook_at interactive "
                "distill_off distill_fail_off distill_fails last_key_moment_distill",
    "scan_cursors": "path sid off",
    "compact_marks": "uuid sid ts",
    "chat_projects": "chain project_id role source created_at",
    "deliveries": "chain cycle item content_hash form hook receipt ts",
    "receipts": "id ts hook source sid chain cycle project_id bytes step items scope md sha256 marker",
    "jobs": "id type project_id sid trigger status window_from window_to attempts lease_until pid "
            "not_before calls created_at started_at ended_at tokens_in tokens_out cost_usd result",
    "cap_days": "day calls tokens",
    "key_moments": "sid tool_use_id ts type detail",
    "guard_blocks": "tool_use_id project_id tool guard reason shape alternative sid agent_id ts",
    "pane_actions": "id ts action target args before after undone_by",
    "md_files": "path project_id sha256 synced_at state",
}


# --------------------------------------------------------------------------
# SQLite access
# --------------------------------------------------------------------------
def query(path, sql, args=()):
    if not os.path.exists(path):
        raise AssertionError("store file missing")
    con = sqlite3.connect(path, timeout=10)
    try:
        con.row_factory = sqlite3.Row
        rows = [dict(r) for r in con.execute(sql, args).fetchall()]
        con.commit()
        return rows
    finally:
        con.close()


def execute(path, sql, args=()):
    if not os.path.exists(path):
        raise AssertionError("store file missing")
    con = sqlite3.connect(path, timeout=10)
    try:
        con.execute(sql, args)
        con.commit()
    finally:
        con.close()


def insert(path, table, **row):
    keys = list(row)
    execute(path, "INSERT INTO %s (%s) VALUES (%s)" % (
        table, ",".join('"%s"' % k for k in keys), ",".join("?" * len(keys))),
        [row[k] for k in keys])


class Result:
    def __init__(self, rc, out, err):
        self.rc, self.out, self.err = rc, out, err

    @property
    def both(self):
        return self.out + "\n" + self.err

    @property
    def json(self):
        return json.loads(self.out)


# --------------------------------------------------------------------------
# The test case base
# --------------------------------------------------------------------------
class Case(unittest.TestCase):
    def setUp(self):
        self.T = os.path.realpath(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.T, True)
        self.pa_home = os.path.join(self.T, "pa")
        self.claude = os.path.join(self.T, "claude")
        self.home = os.path.join(self.T, "home")
        self.work = os.path.join(self.T, "work")
        for d in (self.claude, self.home, self.work):
            os.makedirs(d)
        self.stores = os.path.join(self.pa_home, "stores")
        self.common = os.path.join(self.stores, "common.db")

    # ---- running pa ------------------------------------------------------
    def run_pa(self, *args, cwd=None, now=NOW, sid=None, entry=None, stdin="",
               env=None, embed=DEAD_URL):
        binary = os.environ.get("PA_BIN")
        if not binary or not os.path.isfile(binary):
            self.fail("PA_BIN is not set to a file")
        e = {
            "PA_HOME": self.pa_home, "PA_CLAUDE_HOME": self.claude, "HOME": self.home,
            "PA_NOW": now, "PA_NO_SPAWN": "1", "PA_EMBED_URL": embed,
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
            "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
        }
        if sid is not None:
            e["CLAUDE_CODE_SESSION_ID"] = sid
        if entry is not None:
            e["CLAUDE_CODE_ENTRYPOINT"] = entry
        e.update(env or {})
        p = subprocess.run([os.path.abspath(binary)] + list(args), cwd=cwd or self.work, env=e,
                           input=stdin.encode("utf-8"), capture_output=True, timeout=30)
        return Result(p.returncode, p.stdout.decode("utf-8", "replace"),
                      p.stderr.decode("utf-8", "replace"))

    def ok(self, *args, **kw):
        r = self.run_pa(*args, **kw)
        self.assertEqual(r.rc, 0)
        return r

    def boot(self):
        self.ok("list", "--project", "ALL")

    # ---- git and folders -------------------------------------------------
    def git(self, cwd, *args):
        env = {"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "HOME": self.home,
               "PATH": os.environ.get("PATH", "/usr/bin:/bin")}
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.invalid"] + list(args),
                       cwd=cwd, env=env, check=True, capture_output=True, timeout=30)

    def folder(self, *parts):
        d = os.path.join(self.work, *parts)
        os.makedirs(d, exist_ok=True)
        return d

    def repo(self, *parts):
        d = self.folder(*parts)
        self.git(d, "init", "-q")
        return d

    def listing(self, *roots):
        out = []
        for root in roots:
            for base, dirs, files in os.walk(root):
                for n in [""] + files:
                    p = os.path.join(base, n) if n else base
                    s = os.lstat(p)
                    out.append((p, s.st_size, s.st_mode, s.st_mtime_ns))
        return sorted(out)

    # ---- stores ----------------------------------------------------------
    def db(self, prefix_or_path):
        if os.path.isabs(prefix_or_path):
            return prefix_or_path
        if prefix_or_path == "ALL":
            return self.common
        rows = query(self.common, "SELECT project_key FROM projects WHERE prefix=?", (prefix_or_path,))
        self.assertEqual(len(rows), 1)
        return os.path.join(self.stores, rows[0]["project_key"] + ".db")

    def store_files(self):
        return sorted(glob.glob(os.path.join(self.stores, "*.db")))

    def all_rows(self, table):
        out = []
        for f in self.store_files():
            if query(f, "SELECT name FROM sqlite_master WHERE name=?", (table,)):
                out.extend(query(f, "SELECT * FROM %s" % table))
        return out

    def snapshot(self, tables=("entries", "questions", "consumed", "sources", "links", "conflicts")):
        snap = {}
        for t in tables:
            snap[t] = sorted(repr(sorted(r.items())) for r in self.all_rows(t))
        return snap

    def version(self, path=None):
        return query(path or self.common, "PRAGMA user_version")[0]["user_version"]

    def make_project(self, root, prefix, pid=2, name=None):
        """Register a project and create its store file by hand."""
        if not os.path.exists(self.common):
            self.boot()
        key = project_key(root)
        if not query(self.common, "SELECT id FROM projects WHERE prefix=?", (prefix,)):
            insert(self.common, "projects", id=pid, root=root, prefix=prefix,
                   name=name or os.path.basename(root), project_key=key, created_at=ms(NOW))
        return self.make_store(prefix)

    def make_store(self, prefix):
        row = query(self.common, "SELECT * FROM projects WHERE prefix=?", (prefix,))[0]
        path = os.path.join(self.stores, row["project_key"] + ".db")
        if os.path.exists(path):
            return path
        con = sqlite3.connect(path)
        try:
            con.execute("PRAGMA journal_mode=wal")
            con.executescript(PART_A)
            for k, v in (("project_id", str(row["id"])), ("prefix", prefix),
                         ("project_key", row["project_key"])):
                con.execute("INSERT INTO meta (k, v) VALUES (?, ?)", (k, v))
            con.execute("PRAGMA user_version=%d" % self.version())
            con.commit()
        finally:
            con.close()
        os.chmod(path, 0o600)
        return path

    def entry(self, prefix, num, text, **over):
        """Seed one entry; returns its full id."""
        path = self.db(prefix)
        pid = int(query(path, "SELECT v FROM meta WHERE k='project_id'")[0]["v"])
        row = dict(id="%s-D%d" % (prefix, num), project_id=pid, num=num, kind="rule", text=text,
                   why="seeded reason", tokens=" ".join(sorted(content_tokens(text))),
                   neg=negative(text), priority="important", status="active", hold=0,
                   trust="owner", origin="pa_save", labels="", created_at=ms(shift(-3600)),
                   changed_at=ms(shift(-3600)), changed_chain="code", rev=1)
        row.update(over)
        row["content_hash"] = sha256("|".join(str(row[k]) for k in (
            "kind", "text", "why", "priority", "status", "hold", "rev")))
        insert(path, "entries", **row)
        return row["id"]

    def chain_session(self, sid, cwd, last=NOW, interactive=1):
        insert(self.common, "chains", chain=sid, cycle=0, created_at=ms(last), provisional=0)
        insert(self.common, "sessions", sid=sid, chain=sid, transcript=os.path.join(self.T, sid + ".jsonl"),
               cwd=cwd, started_at=ms(last), last_hook_at=ms(last), interactive=interactive)

    # ---- logs ------------------------------------------------------------
    def log_path(self):
        return os.path.join(self.pa_home, "logs", "events.jsonl")

    def events(self, ev=None):
        path = self.log_path()
        if not os.path.exists(path):
            return []
        with open(path, "rb") as f:
            lines = [json.loads(l) for l in f.read().decode("utf-8").splitlines() if l.strip()]
        return [l for l in lines if ev is None or l.get("ev") == ev]

    def log_bytes(self):
        data = b""
        for p in glob.glob(os.path.join(self.pa_home, "logs", "*")):
            with open(p, "rb") as f:
                data += f.read()
        return data

    def assert_not_logged(self, *secrets):
        data = self.log_bytes().decode("utf-8", "replace")
        self.assertTrue(data)
        for s in secrets:
            self.assertNotIn(s, data)


# --------------------------------------------------------------------------
# A chat: transcript fixture (J.1) and hook events (J.2)
# --------------------------------------------------------------------------
class Chat:
    def __init__(self, case, root, entry="cli", start=NOW, sid=None):
        self.case, self.root, self.entry = case, root, entry
        self.sid = sid or str(uuid.uuid4())
        self.clock = parse_ts(start)
        slug = re.sub(r"[^A-Za-z0-9]", "-", root)
        self.slug_dir = os.path.join(case.claude, "projects", slug)
        os.makedirs(self.slug_dir, exist_ok=True)
        self.path = os.path.join(self.slug_dir, self.sid + ".jsonl")
        open(self.path, "a").close()
        self.parent = None

    @property
    def now(self):
        return iso(self.clock)

    def tick(self, seconds=10):
        self.clock += datetime.timedelta(seconds=seconds)
        return self.now

    def record(self, rtype, message, offset=0, path=None, **extra):
        rid = str(uuid.uuid4())
        rec = {"type": rtype, "uuid": rid, "parentUuid": self.parent, "sessionId": self.sid,
               "timestamp": ms(self.clock + datetime.timedelta(seconds=offset)), "cwd": self.root,
               "message": message}
        rec.update(extra)
        target = path or self.path
        os.makedirs(os.path.dirname(target), exist_ok=True)
        with open(target, "a", encoding="utf-8") as f:
            f.write(json.dumps(rec) + "\n")
        if path is None:
            self.parent = rid
        return rid

    def typed_record(self, text, prompt_id=None, origin=True, offset=-1, path=None):
        extra = {"entrypoint": self.entry, "promptSource": "typed"}
        if prompt_id:
            extra["promptId"] = prompt_id
        if origin:
            extra["origin"] = {"kind": "human"}
        return self.record("user", {"role": "user", "content": text}, offset=offset, path=path, **extra)

    def assistant(self, text):
        self.tick()
        return self.record("assistant", {"role": "assistant",
                                         "content": [{"type": "text", "text": text}]})

    def stdin(self, event, cwd=None, **more):
        d = {"session_id": self.sid, "transcript_path": self.path, "cwd": cwd or self.root,
             "hook_event_name": event}
        d.update(more)
        return json.dumps(d)

    def hook(self, which, event, cwd=None, env=None, **more):
        r = self.case.run_pa("hook", which, stdin=self.stdin(event, cwd=cwd, **more), now=self.now,
                             entry=self.entry, cwd=cwd or self.root, env=env)
        self.case.assertEqual(r.rc, 0)
        self.case.assertEqual(r.out, "")
        return r

    def prompt(self, text, prompt_id=None, cwd=None, env=None, **more):
        prompt_id = prompt_id or str(uuid.uuid4())
        self.hook("prompt", "UserPromptSubmit", cwd=cwd, env=env, prompt=text,
                  prompt_id=prompt_id, **more)
        return prompt_id

    def say(self, text, origin=True, hook=True, seconds=10):
        """Owner types a message: transcript record, then the prompt hook."""
        self.tick(seconds)
        pid = str(uuid.uuid4())
        self.typed_record(text, prompt_id=pid, origin=origin)
        if hook:
            self.prompt(text, prompt_id=pid)
        return pid

    def popup(self, tool_input, answers, post_hook=True):
        """A pop-up and its answer. answers = list, one per question."""
        tuid = "toolu_" + uuid.uuid4().hex[:20]
        self.tick()
        self.record("assistant", {"role": "assistant", "content": [
            {"type": "tool_use", "id": tuid, "name": "AskUserQuestion", "input": tool_input}]})
        response = {"questions": tool_input["questions"],
                    "answers": {q["question"]: a for q, a in zip(tool_input["questions"], answers)}}
        self.tick(2)
        self.record("user", {"role": "user", "content": [
            {"type": "tool_result", "tool_use_id": tuid, "is_error": False, "content": "answered"}]},
            toolUseResult=dict(response, annotations={}))
        if post_hook:
            self.hook("post-tool", "PostToolUse", tool_name="AskUserQuestion", tool_use_id=tuid,
                      tool_input=tool_input, tool_response=response)
        return tuid

    def bash(self, command="ls"):
        tuid = "toolu_" + uuid.uuid4().hex[:20]
        self.tick()
        self.hook("post-tool", "PostToolUse", tool_name="Bash", tool_use_id=tuid,
                  tool_input={"command": command},
                  tool_response={"stdout": "ok", "stderr": "", "interrupted": False})

    # ---- session-bound commands ------------------------------------------
    def cmd(self, *args, **kw):
        kw.setdefault("sid", self.sid)
        kw.setdefault("cwd", self.root)
        kw.setdefault("now", self.now)
        return self.case.run_pa(*args, **kw)

    def save(self, kind, text, why="it was requested", quote=None, extra=(), **kw):
        self.tick(5)
        args = ["save", "--kind", kind, "--text", text]
        if why is not None:
            args += ["--why", why]
        if quote is not None:
            args += ["--quote", quote]
        return self.cmd(*(args + list(extra)), **kw)

    def saved(self, kind, text, quote=None, why="it was requested", extra=(), **kw):
        r = self.save(kind, text, why=why, quote=quote, extra=extra, **kw)
        self.case.assertEqual(r.rc, 0)
        return r.json

    def said_and_saved(self, text, kind="rule", quote=None, **kw):
        self.say(quote or text)
        return self.saved(kind, text, quote=quote or text, **kw)

    def answer(self, target, choice, quote, **kw):
        self.tick(5)
        return self.cmd("answer", target, "--choice", choice, "--quote", quote, **kw)


def ulid(i):
    return "01JE0000000000000000%06d" % i
