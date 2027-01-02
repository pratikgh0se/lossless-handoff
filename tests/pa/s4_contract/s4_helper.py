"""Shared setup of the S4 hidden tests. Python 3 standard library only."""
import calendar
import copy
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

NOW = "2026-12-02T10:00:00Z"
TS = "20261202T100000Z"
HASH0 = "ab" * 32
LABEL = "com.plotarmor.nightly"

INSTALL_REASON = ("new hooks load at session start (UNVERIFIED C10); restart this chat to load the "
                  "Plot Armor hooks; the pre-tool guard can then deny a tool call")
UNINSTALL_REASON = ("removed hooks stay loaded until the session restarts (UNVERIFIED C10); "
                    "restart this chat to unload the Plot Armor hooks")

SETTINGS_025_TEXT = """{"permissions":{"allow":["Bash(ls:*)"],"defaultMode":"acceptEdits"},
 "model":"opus",
 "hooks":{
  "PreCompact":[{"hooks":[{"type":"command","command":"python3 /h/precompact-handoff.py","timeout":150}]}],
  "SessionStart":[{"matcher":"compact","hooks":[{"type":"command","command":"python3 /h/postcompact-inject.py --part 1","timeout":10}]},
                  {"matcher":"startup","hooks":[{"type":"command","command":"python3 /h/postcompact-inject.py --check","timeout":5}]}],
  "SessionEnd":[{"hooks":[{"type":"command","command":"python3 /h/recall.py session-end","timeout":5}]}],
  "PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/usr/local/bin/dcg","timeout":5}]}]},
 "statusLine":{"type":"command","command":"python3 /h/status.py"},
 "note":"café <a&b>"}"""

EVENTS = [
    ("SessionStart", "startup|resume|clear|compact", "session-start"),
    ("UserPromptSubmit", None, "prompt"),
    ("PostToolUse", "Bash|AskUserQuestion", "post-tool"),
    ("PostToolUseFailure", "Bash", "post-tool-failure"),
    ("PreCompact", None, "pre-compact"),
    ("SessionEnd", None, "session-end"),
    ("PreToolUse", "Bash|Write|Edit|Task|Agent", "pre-tool"),
]
CHECK_NAMES = ["binary", "claude", "stores", "hooks", "spool", "ollama", "pane", "distiller_flags",
               "md_files", "origin", "owner_input_skipped", "level_duplicate"]

SAMPLE = [
    '- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"',
    "- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken",
    "- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken",
    "- D4 [2026-11-06] RESOLVED [2026-11-07]: fixed in PR 12 | was: fix the build",
    "- D5 [2026-11-08] [task] write the README",
]

TABLES = ["meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals",
          "projects", "owner_inputs", "consumed", "chains", "sessions", "scan_cursors", "compact_marks",
          "chat_projects", "deliveries", "receipts", "jobs", "cap_days", "key_moments", "guard_blocks",
          "pane_actions", "md_files"]

_PART_A = """
CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE entries (
  id TEXT PRIMARY KEY, project_id INTEGER NOT NULL, num INTEGER NOT NULL UNIQUE,
  kind TEXT NOT NULL CHECK (kind IN ('rule','decision','task','dead_end','handoff')),
  text TEXT NOT NULL CHECK (blen(text) BETWEEN 1 AND 300),
  why TEXT NOT NULL DEFAULT '' CHECK (blen(why) <= 300),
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
  quote TEXT NOT NULL CHECK (blen(quote) BETWEEN 2 AND 300), source_id TEXT NOT NULL,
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
  text TEXT NOT NULL CHECK (blen(text) <= 700 OR (strict = 1 AND blen(text) <= 1300)),
  options TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending','answered','moot')),
  asked_at TEXT NOT NULL, answered_at TEXT, answer TEXT, answer_source TEXT);
CREATE TABLE applied (claim TEXT PRIMARY KEY, ts TEXT NOT NULL);
CREATE TABLE handoff_notes (entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  title TEXT NOT NULL CHECK (blen(title) BETWEEN 1 AND 80), done_so_far TEXT NOT NULL CHECK (blen(done_so_far) <= 600),
  next_step TEXT NOT NULL CHECK (blen(next_step) BETWEEN 1 AND 300), verify TEXT NOT NULL DEFAULT '' CHECK (blen(verify) <= 300),
  refs TEXT NOT NULL DEFAULT '' CHECK (blen(refs) <= 300),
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
PART_A = re.sub(r"blen\((\w+)\)", r"length(CAST(\1 AS BLOB))", _PART_A)


def ck(cond, msg="check failed"):
    if not cond:
        raise AssertionError(msg)


def pa_path():
    p = os.environ.get("PA_BIN")
    if not p:
        raise AssertionError("PA_BIN missing")
    return os.path.realpath(p)


def sha_bytes(b):
    return hashlib.sha256(b).hexdigest()


def read_bytes(p):
    with open(p, "rb") as f:
        return f.read()


def write_bytes(p, b, mode=None):
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, "wb") as f:
        f.write(b)
    if mode is not None:
        os.chmod(p, mode)


def sha_file(p):
    return sha_bytes(read_bytes(p))


def mode_of(p):
    return stat.S_IMODE(os.stat(p).st_mode)


def epoch(now):
    return calendar.timegm(time.strptime(now, "%Y-%m-%dT%H:%M:%SZ"))


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode()).hexdigest()[:8]


def chash(kind, text, why, prio, status, hold, rev):
    return sha_bytes(("%s|%s|%s|%s|%s|%s|%s" % (kind, text, why, prio, status, hold, rev)).encode())


def canon(obj):
    return json.dumps(obj, indent=2, ensure_ascii=False) + "\n"


def ordered(text):
    return json.loads(text, object_pairs_hook=lambda p: ("o", p))


def settings_025():
    return json.loads(SETTINGS_025_TEXT)


def pa_group(P, matcher, sub):
    g = {}
    if matcher:
        g["matcher"] = matcher
    g["hooks"] = [{"type": "command", "command": "%s hook %s" % (P, sub), "timeout": 10}]
    return g


def with_pa(s, P, skip=()):
    """The settings object with the pa groups of P17 appended (the P20 rule)."""
    s = copy.deepcopy(s)
    hooks = s.setdefault("hooks", {})
    for ev, m, sub in EVENTS:
        if sub in skip:
            continue
        hooks.setdefault(ev, []).append(pa_group(P, m, sub))
    return s


def added_entries(P):
    return [{"event": ev, "matcher": m, "command": "%s hook %s" % (P, sub), "timeout": 10}
            for ev, m, sub in EVENTS]


def pa_md_text(P):
    return ("---\ndescription: Run a Plot Armor command\n---\n"
            "Run `%s $ARGUMENTS` with the Bash tool and show its output as it is.\n" % P)


def tree_dump(folder):
    out = []
    if not os.path.lexists(folder):
        return out
    for dp, dns, fns in os.walk(folder):
        for n in dns + fns:
            p = os.path.join(dp, n)
            st = os.lstat(p)
            if stat.S_ISLNK(st.st_mode):
                kind, sha = "l", os.readlink(p)
            elif stat.S_ISDIR(st.st_mode):
                kind, sha = "d", None
            else:
                kind, sha = "f", sha_file(p)
            out.append((os.path.relpath(p, folder), kind, stat.S_IMODE(st.st_mode), sha))
    return sorted(out)


def snap_files(folder):
    """bytes and mtime of every regular file under folder"""
    out = {}
    if not os.path.isdir(folder):
        return out
    for dp, dns, fns in os.walk(folder):
        for n in fns:
            p = os.path.join(dp, n)
            if os.path.islink(p):
                continue
            out[os.path.relpath(p, folder)] = (sha_file(p), os.stat(p).st_mtime_ns)
    return out


def dump_db(path):
    c = sqlite3.connect(path, timeout=10)
    try:
        names = {r[0] for r in c.execute("select name from sqlite_master where type='table'")}
        d = {}
        for t in TABLES:
            if t in names:
                d[t] = sorted(c.execute('select * from "%s"' % t).fetchall(), key=repr)
        return d
    finally:
        c.close()


class R(object):
    def __init__(self, rc, out, err):
        self.rc, self.out, self.err = rc, out, err

    def obj(self):
        return json.loads(self.out)


def refused(r, reason, extra=()):
    ck(r.rc == 1)
    o = r.obj()
    ck(isinstance(o, dict))
    ck(o.get("status") == "refused" and o.get("reason") == reason)
    ck(set(o) <= ({"status", "reason"} | set(extra)))
    return o


def typed(sid, text, human=True, pid="p1"):
    rec = {"type": "user", "uuid": "u-" + pid, "parentUuid": None, "sessionId": sid,
           "timestamp": "2026-12-02T09:00:00.000Z", "cwd": "/r", "promptId": pid,
           "entrypoint": "cli", "promptSource": "typed"}
    if human:
        rec["origin"] = {"kind": "human"}
    rec["message"] = {"role": "user", "content": text}
    return rec


# R-pa-143: the 2 lines of the flag probe of `pa doctor`, without and with --setting-sources. The stub puts
# the API address (its port cut off) first, so a model call to another address is not in this list.
_PROBE = ('http://127.0.0.1 -p --model haiku --output-format json --max-budget-usd 0.05 --strict-mcp-config'
          ' --mcp-config {"mcpServers":{}} --tools  %s--no-session-persistence')
PROBES = (_PROBE % "", _PROBE % "--setting-sources  ")


class Env(object):
    def __init__(self, now=NOW, claude_version="2.1.326"):
        j = os.path.join
        self.t = os.path.realpath(tempfile.mkdtemp())
        self.now = now
        self.pa_home = j(self.t, "pa")
        self.claude = j(self.t, "claude")
        self.home = j(self.t, "home")
        self.work = j(self.t, "work")
        self.bin = j(self.t, "bin")
        self.calls = j(self.t, "calls")
        for d in (self.claude, self.home, self.work, self.bin, self.calls):
            os.makedirs(d)
        self.settings = j(self.claude, "settings.json")
        self.state = j(self.home, ".local", "state", "claude-handoffs")
        self.projects = j(self.state, "projects")
        self.backups = j(self.pa_home, "backups")
        self.stores = j(self.pa_home, "stores")
        self.pa = pa_path()
        self.set_claude(claude_version)
        for n in ("launchctl", "pkill", "killall", "kill", "osascript", "open"):
            self.stub(n, 'printf "%%s\\n" "$*" >> "%s/%s"\nexit 0\n' % (self.calls, n))

    def __enter__(self):
        return self

    def __exit__(self, *a):
        self.close()

    def close(self):
        shutil.rmtree(self.t, ignore_errors=True)

    # ---- stubs
    def stub(self, name, body):
        p = os.path.join(self.bin, name)
        with open(p, "w") as f:
            f.write("#!/bin/sh\n" + body)
        os.chmod(p, 0o755)

    def set_claude(self, version=None, body=None):
        if body is None:
            body = 'printf "%%s\\n" "${ANTHROPIC_BASE_URL:+${ANTHROPIC_BASE_URL%%:*} }$*" >> "%s/claude"\necho "%s (Claude Code)"\n' % (self.calls, version)
        self.stub("claude", body)

    def no_stub_ran(self):
        for n in ("launchctl", "pkill", "killall", "kill", "osascript", "open"):
            ck(not os.path.exists(os.path.join(self.calls, n)))
        p = os.path.join(self.calls, "claude")
        if os.path.exists(p):
            with open(p) as f:
                for line in f.read().splitlines():
                    ck(line.strip() in ("--version",) + PROBES)

    # ---- running pa
    def envvars(self, now=None, extra=None):
        e = {"PA_HOME": self.pa_home, "PA_CLAUDE_HOME": self.claude, "HOME": self.home,
             "PA_NOW": now or self.now, "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1",
             "PA_CLAUDE_BIN": os.path.join(self.bin, "claude"), "PA_EMBED_URL": "http://127.0.0.1:9",
             "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
             "PATH": self.bin + ":" + os.environ.get("PATH", "")}
        if extra:
            e.update(extra)
        return e

    def popen(self, args, now=None, extra=None, cwd=None):
        return subprocess.Popen([self.pa] + list(args), env=self.envvars(now, extra), cwd=cwd or self.work,
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE)

    def run(self, args, now=None, extra=None, cwd=None, stdin=None, binary=None, timeout=30):
        kw = {}
        if stdin is None:
            kw["stdin"] = subprocess.DEVNULL
        else:
            kw["input"] = stdin.encode() if isinstance(stdin, str) else stdin
        p = subprocess.run([binary or self.pa] + list(args), env=self.envvars(now, extra),
                           cwd=cwd or self.work, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                           timeout=timeout, **kw)
        return R(p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace"))

    def bootstrap(self):
        r = self.run(["list", "--project", "ALL"])
        ck(r.rc == 0)
        return r

    def doctor(self, now=None, extra=None):
        r = self.run(["doctor", "--json"], now=now, extra=extra)
        return r, r.obj()

    def check(self, d, name):
        for c in d["checks"]:
            if c["name"] == name:
                return c
        raise AssertionError("no such check")

    # ---- files and logs
    def events(self):
        p = os.path.join(self.pa_home, "logs", "events.jsonl")
        out = []
        if os.path.exists(p):
            with open(p, encoding="utf-8") as f:
                for line in f.read().splitlines():
                    if line.strip():
                        out.append(json.loads(line))
        return out

    def append_log(self, obj):
        p = os.path.join(self.pa_home, "logs", "events.jsonl")
        with open(p, "a", encoding="utf-8") as f:
            f.write(json.dumps(obj) + "\n")

    def write_settings(self, content):
        if not isinstance(content, (str, bytes)):
            content = canon(content)
        b = content.encode("utf-8") if isinstance(content, str) else content
        write_bytes(self.settings, b)
        return b

    def settings_025_bytes(self):
        return self.write_settings(settings_025())

    # ---- ledgers and migrate
    def ledger(self, key, lines, root="/Users/o/r", base=None):
        d = os.path.join(base or self.projects, key)
        os.makedirs(d, exist_ok=True)
        text = ""
        if root is not None:
            text += "# Project decisions: %s\n" % root
        text += "".join(l + "\n" for l in lines)
        p = os.path.join(d, "decisions.md")
        write_bytes(p, text.encode("utf-8"))
        return p

    def other_files(self):
        write_bytes(os.path.join(self.state, "abc-latest.md"), b"latest handoff\n")
        write_bytes(os.path.join(self.state, "recall", "x.db"), b"\x00\x01recall bytes\x02" * 20)

    def plan(self, *extra, now=None):
        r = self.run(["migrate", "plan"] + list(extra), now=now)
        ck(r.rc == 0)
        shas = [l for l in r.out.splitlines() if re.fullmatch(r"sha256 [0-9a-f]{64}", l)]
        ck(len(shas) == 1)
        return r, shas[0].split()[1]

    def plan_json(self):
        with open(os.path.join(self.pa_home, "migrate", "plan.json"), encoding="utf-8") as f:
            return json.load(f)

    def mrun(self, sha, *extra, now=None):
        return self.run(["migrate", "run", "--plan", sha] + list(extra), now=now)

    def finished(self, ledgers=None, now=None):
        """A finished migrate run: other files, ledgers, plan, run (both exit 0)."""
        self.other_files()
        for key, lines, root in (ledgers or [("r-key", SAMPLE, "/Users/o/r")]):
            self.ledger(key, lines, root)
        _, sha = self.plan(now=now)
        r = self.mrun(sha, now=now)
        ck(r.rc == 0)
        o = r.obj()
        ck(o.get("status") == "applied")
        return sha, o

    # ---- stores
    def common(self):
        return os.path.join(self.stores, "common.db")

    def pdb(self, root):
        return os.path.join(self.stores, project_key(root) + ".db")

    def q(self, dbpath, sql, args=()):
        c = sqlite3.connect(dbpath, timeout=10)
        c.row_factory = sqlite3.Row
        try:
            return [dict(r) for r in c.execute(sql, args).fetchall()]
        finally:
            c.close()

    def row_dump(self):
        d = {}
        if not os.path.isdir(self.stores):
            return d
        for fn in sorted(os.listdir(self.stores)):
            if fn.endswith(".db"):
                for t, rows in dump_db(os.path.join(self.stores, fn)).items():
                    d[(fn, t)] = rows
        return d

    def seed_project(self, root, prefix, entry=False):
        if not os.path.exists(self.common()):
            self.bootstrap()
        c = sqlite3.connect(self.common(), timeout=10)
        try:
            uv = c.execute("PRAGMA user_version").fetchone()[0]
            pid = c.execute("select max(id) from projects").fetchone()[0] + 1
            pk = project_key(root)
            c.execute("insert into projects (id, root, prefix, name, project_key, md_file, created_at) "
                      "values (?,?,?,?,?,NULL,?)",
                      (pid, root, prefix, os.path.basename(root), pk, "2026-12-02T10:00:00.000Z"))
            c.commit()
        finally:
            c.close()
        path = os.path.join(self.stores, pk + ".db")
        c = sqlite3.connect(path, timeout=10)
        try:
            c.executescript(PART_A)
            c.executemany("insert into meta (k, v) values (?,?)",
                          [("project_id", str(pid)), ("prefix", prefix), ("project_key", pk)])
            if entry:
                ts = "2026-12-02T10:00:00.000Z"
                c.execute("insert into entries (id, project_id, num, kind, text, why, tokens, neg, priority, "
                          "status, hold, trust, origin, labels, imported_unverified, created_at, changed_at, "
                          "changed_chain, rev, content_hash) values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                          ("%s-D1" % prefix, pid, 1, "decision", "seeded entry", "", "entry seeded", 0,
                           "important", "active", 0, "owner", "pa_save", "", 0, ts, ts, "c1", 1,
                           chash("decision", "seeded entry", "", "important", "active", 0, 1)))
            c.commit()
            c.execute("PRAGMA user_version=%d" % uv)
            c.commit()
        finally:
            c.close()
        os.chmod(path, 0o600)
        return pid, path

    # ---- chats
    def transcript(self, slug, sid, recs):
        p = os.path.join(self.claude, "projects", slug, sid + ".jsonl")
        write_bytes(p, "".join(json.dumps(r, separators=(",", ":")) + "\n" for r in recs).encode("utf-8"))
        return p

    def hook_prompt(self, sid, cwd, transcript, now=None, entry="cli", prompt="hello"):
        stdin = json.dumps({"session_id": sid, "transcript_path": transcript, "cwd": cwd,
                            "hook_event_name": "UserPromptSubmit", "prompt": prompt, "prompt_id": "p1"})
        extra = {"CLAUDE_CODE_ENTRYPOINT": entry} if entry else None
        r = self.run(["hook", "prompt"], now=now, extra=extra, stdin=stdin)
        ck(r.rc == 0)
        return r

    def make_repo(self, path):
        os.makedirs(path, exist_ok=True)
        e = {"PATH": os.environ.get("PATH", ""), "HOME": self.home, "GIT_CONFIG_GLOBAL": "/dev/null",
             "GIT_CONFIG_NOSYSTEM": "1"}
        subprocess.run(["git", "init", "-q", path], env=e, check=True, stdout=subprocess.PIPE,
                       stderr=subprocess.PIPE)
        return os.path.realpath(path)

    def restart_fixture(self, now=NOW):
        base = epoch(now)
        proj = os.path.join(self.claude, "projects")
        spec = [("-a", "s1.jsonl", -330), ("-b", "s2.jsonl", -23 * 3600), ("-b", "s3.jsonl", -25 * 3600),
                ("-a", "s4.jsonl", 600), ("-a/s1/subagents", "agent-x.jsonl", -60), ("-a", "notes.txt", -60)]
        for slug, name, d in spec:
            p = os.path.join(proj, slug, name)
            write_bytes(p, b"{}\n")
            os.utime(p, (base + d, base + d))
        return proj

    def check_restart(self, rl, expect, reason):
        ck(isinstance(rl, list) and len(rl) == len(expect))
        proj = os.path.join(self.claude, "projects")
        for o, (slug, sid, idle) in zip(rl, expect):
            ck(set(o) == {"sid", "transcript", "idle_minutes", "reason"})
            ck(o["sid"] == sid and o["idle_minutes"] == idle and o["reason"] == reason)
            ck(os.path.realpath(o["transcript"]) == os.path.join(proj, slug, sid + ".jsonl"))


class Guard(object):
    """C1-E: a refused migrate run writes nothing."""

    def __init__(self, env, folders):
        self.env, self.folders = env, list(folders)
        self.rows = env.row_dump()
        self.files = [snap_files(f) for f in self.folders]
        self.run_json = os.path.exists(os.path.join(env.pa_home, "migrate", "run.json"))

    def check(self):
        e = self.env
        ck((not os.path.exists(e.backups)) or (os.path.isdir(e.backups) and not os.listdir(e.backups)))
        ck(e.row_dump() == self.rows)
        ck([snap_files(f) for f in self.folders] == self.files)
        ck(os.path.exists(os.path.join(e.pa_home, "migrate", "run.json")) == self.run_json)


def words(n, seed=0, sep=" "):
    ws = []
    for i in range(n):
        ws.append("".join(chr(97 + ((i * 7 + j * 3 + seed) % 26)) for j in range(5)))
    return sep.join(ws)


def quote_of(n):
    s = ""
    while len(s) < n:
        s += "ab "
    s = s[:n]
    if s.endswith(" "):
        s = s[:-1] + "b"
    ck(len(s) == n and "  " not in s)
    return s
