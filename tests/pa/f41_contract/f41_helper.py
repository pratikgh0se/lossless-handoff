"""Shared setup of the hidden tests of f41-model-retry (from the S5 helper of contract Part 3). Python 3 standard library only.

The binary under test is the file that env PA_BIN names.
"""
import datetime
import glob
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
MIDNIGHT = "2026-12-03T00:00:00.000Z"
NEXT_DAY = "2026-12-03T00:00:05Z"
LIVE = "2026-12-02T10:30:00.000Z"
DEAD = "2026-12-02T09:30:00.000Z"

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"
TOKEN = "ghp_" + "A1b2C3d4" * 5
MASK = "[REDACTED:github]"

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")

PROMPT = (
    "PA-DISTILLER v1\n"
    "You read part of a chat between an owner and an AI coding agent. Find what the agent should remember that "
    "the owner decided or stated and that is NOT already in the KNOWN ENTRIES list.\n"
    "Output only JSON lines, at most 10, no other text. Each line:\n"
    '{"kind":"rule|decision|task|dead_end","text":"...","why":"...","quote":"...","seg":"S<n>",'
    '"priority":"critical|important|normal","scope":"project|all"}\n'
    "Rules:\n"
    "- rule = a standing instruction that should hold beyond this task; write it in general words. decision = a "
    "choice the owner made or approved. task = open work the owner asked for. dead_end = an approach that failed "
    "or was abandoned.\n"
    '- For rule and decision, "quote" MUST be copied exactly from one OWNER segment, and "seg" MUST name that '
    "segment. Never quote CLAUDE or TOOL segments.\n"
    "- Use priority critical only when the owner's words say never, always, must, or a hard rule. scope all only "
    "when the owner says a rule or decision applies to all projects.\n"
    "- text and why: at most 300 characters each, one line, no headings.\n"
    "- If nothing new is worth keeping, output nothing.\n"
    "KNOWN ENTRIES and SEGMENTS follow.\n"
)

ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN. Call k writes calls/<k>.json and follows item k of plan.json.
STUB = r'''#!%(python)s -I
import json
import os
import sqlite3
import subprocess
import sys
import time

STATE = %(state)r


def query(db, sql, args=()):
    con = sqlite3.connect(db, timeout=10)
    try:
        con.row_factory = sqlite3.Row
        out = [dict(r) for r in con.execute(sql, args).fetchall()]
        con.commit()
        return out
    finally:
        con.close()


def dump():
    out = {}
    stores = os.path.join(os.environ["PA_HOME"], "stores")
    for name in sorted(os.listdir(stores)):
        if not name.endswith(".db"):
            continue
        db = os.path.join(stores, name)
        for t in query(db, "SELECT name FROM sqlite_master WHERE type='table'"):
            try:
                rows = query(db, 'SELECT * FROM "%%s"' %% t["name"])
            except sqlite3.Error:
                continue
            out[name + ":" + t["name"]] = sorted(repr(r) for r in rows)
    return out


def save(path, data):
    with open(path + ".tmp", "w", encoding="utf-8") as f:
        json.dump(data, f)
    os.replace(path + ".tmp", path)


text = sys.stdin.buffer.read().decode("utf-8", "replace")
folder = os.path.join(STATE, "calls")
n = 0
while True:
    path = os.path.join(folder, "%%04d.json" %% n)
    try:
        os.close(os.open(path + ".lock", os.O_CREAT | os.O_EXCL))
        break
    except FileExistsError:
        n += 1
with open(os.path.join(STATE, "plan.json"), encoding="utf-8") as f:
    plan = json.load(f)
step = dict(plan["default"])
if n < len(plan["steps"]):
    step.update(plan["steps"][n])
common = os.path.join(os.environ["PA_HOME"], "stores", "common.db")
rec = {"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")), "stdin": text,
       "pid": os.getpid(), "env": dict(os.environ)}
rec["off"] = {r["sid"]: r["distill_off"] for r in query(common, "SELECT sid, distill_off FROM sessions")}
rec["cap_days"] = query(common, "SELECT day, calls, tokens FROM cap_days")
for sql, args in step.get("sql", []):
    query(common, sql, args)
if step.get("sql"):
    rec["jobs_after"] = query(common, "SELECT * FROM jobs")
if "hooks" in step:
    rec["before"] = dump()
    rec["hooks"] = []
    for args, stdin in step["hooks"]["runs"]:
        p = subprocess.run([step["hooks"]["bin"]] + args, input=stdin, capture_output=True, text=True,
                           env=dict(os.environ, CLAUDE_CODE_ENTRYPOINT="cli"), timeout=30)
        rec["hooks"].append([p.returncode, p.stdout])
    rec["after"] = dump()
if step.get("child"):
    child = subprocess.Popen([sys.executable, "-I", "-c", "import time; time.sleep(60)"])
    rec["child"] = child.pid
save(path, rec)
if step.get("wait"):
    end = time.time() + 60
    while time.time() < end and not os.path.exists(os.path.join(STATE, "release")):
        time.sleep(0.05)
if step.get("sleep"):
    time.sleep(step["sleep"])
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    usage = {"input_tokens": 2, "cache_creation_input_tokens": 14195, "cache_read_input_tokens": 649,
             "output_tokens": 4107}
    usage.update(step.get("usage", {}))
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1,
                      "total_cost_usd": step.get("cost", 0.0049), "usage": usage}))
sys.stdout.flush()
if step.get("after"):
    time.sleep(step["after"])
sys.exit(step.get("exit", 0))
'''

TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def ms(seconds, hour=10):
    return "2026-12-02T%02d:%02d:%02d.000Z" % ((hour,) + divmod(seconds, 60))


def at(seconds, hour=10):
    return ms(seconds, hour)[:-5] + "Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def within(value, seconds):
    """A stored time (ruling R1): PA_NOW of the process to PA_NOW + 300 s."""
    return value is not None and stamp(ms(seconds)) <= stamp(value) <= stamp(ms(seconds)) + datetime.timedelta(seconds=300)


def job_id(n):
    return "01%024d" % n


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def alive(pid):
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def kill(pid):
    try:
        os.kill(pid, signal.SIGKILL)
    except OSError:
        pass


def line(kind="decision", text=TEXT, why=WHY, quote=QUOTE, seg="S1", priority="important", scope="project"):
    return json.dumps({"kind": kind, "text": text, "why": why, "quote": quote, "seg": seg,
                       "priority": priority, "scope": scope})


def task(text, kind="task", **kw):
    return line(kind=kind, text=text, quote=kw.pop("quote", ""), seg=kw.pop("seg", ""), **kw)


def said(*texts, **kw):
    """An assistant record: text blocks, then Bash tool uses (id, command)."""
    content = [{"type": "text", "text": t} for t in texts]
    for tool_id, command in kw.get("tools", ()):
        content.append({"type": "tool_use", "id": tool_id, "name": "Bash", "input": {"command": command}})
    return {"type": "assistant", "parentUuid": "u1", "timestamp": NOW_MS, "cwd": "/r",
            "message": {"role": "assistant", "content": content}}


def result(tool_id, content, is_error=False, **extra):
    r = {"type": "user", "parentUuid": "a1", "timestamp": NOW_MS,
         "message": {"role": "user", "content": [{"type": "tool_result", "tool_use_id": tool_id,
                                                  "is_error": is_error, "content": content}]}}
    r.update(extra)
    return r


def segments(stdin):
    """The segment lines of one call."""
    body = stdin[len(PROMPT) + len("SEGMENTS\n"):]
    return body[:body.index("KNOWN ENTRIES\n")].split("\n")[:-1]


class S5Case(unittest.TestCase):
    def setUp(self):
        self.bin = os.path.abspath(os.environ.get("PA_BIN", ""))
        if not os.path.isfile(self.bin):
            self.fail("PA_BIN does not name the pa binary")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-s5-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "bin")
        for d in (self.claude, self.stub_dir, self.trap_dir, os.path.join(self.stub_dir, "calls"),
                  os.path.join(self.t, "home"), os.path.join(self.t, "work")):
            os.makedirs(d)
        self.stub = os.path.join(self.stub_dir, "model-cli")
        self.write(self.stub, STUB % {"python": sys.executable, "state": self.stub_dir}, 0o755)
        self.write(os.path.join(self.trap_dir, "claude"), TRAP, 0o755)
        self.plan()
        self.roots, self.paths, self.segs = {}, {}, {}
        self.root = None
        self.uid = 0
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    @staticmethod
    def write(path, text, mode=0o600):
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
        os.chmod(path, mode)

    # ---- the binary ----------------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {"PA_HOME": self.home, "PA_CLAUDE_HOME": self.claude, "HOME": os.path.join(self.t, "home"),
             "PA_NOW": now, "PA_TZ": "UTC", "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1",
             "PA_EMBED_URL": "http://127.0.0.1:9", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
             "PA_CLAUDE_BIN": self.stub, "PATH": self.trap_dir + os.pathsep + os.environ.get("PATH", "")}
        e.update(extra)
        return {k: v for k, v in e.items() if v is not None}

    def start(self, args, stdin="", cwd=None, now=NOW, **extra):
        p = subprocess.Popen([self.bin] + list(args), stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                             stderr=subprocess.DEVNULL, cwd=cwd or os.path.join(self.t, "work"),
                             env=self.env(now, **extra))
        self.addCleanup(self.reap, p)
        if stdin:
            p.stdin.write(stdin.encode("utf-8"))
        p.stdin.close()
        p.stdin = None
        return p

    @staticmethod
    def reap(p):
        if p.poll() is None:
            p.kill()
        p.wait(timeout=10)
        p.stdout.close()

    def finish(self, p, timeout=30):
        out, _ = p.communicate(timeout=timeout)
        return p.returncode, out.decode("utf-8", "replace")

    def pa(self, *args, **kw):
        return self.finish(self.start(args, **kw))

    def start_drain(self, now=at(30), **extra):
        return self.start(["job", "run", "--drain"], now=now, **extra)

    def end_drain(self, p, timeout=30):
        self.assertEqual(self.finish(p, timeout), (0, ""))

    def drain(self, now=at(30), timeout=30, **extra):
        p = self.start_drain(now, **extra)
        self.end_drain(p, timeout)
        return p.pid

    # ---- stores and log ------------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self, root=None):
        return os.path.join(self.home, "stores", project_key(root or self.root) + ".db")

    def rows(self, sql, args=(), db=None):
        con = sqlite3.connect(db or self.common_db(), timeout=10)
        try:
            con.row_factory = sqlite3.Row
            out = [dict(r) for r in con.execute(sql, args).fetchall()]
            con.commit()
            return out
        finally:
            con.close()

    def insert(self, table, row, db=None):
        keys = list(row)
        self.rows("INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
                  [row[k] for k in keys], db)

    def stores(self):
        return sorted(glob.glob(os.path.join(self.home, "stores", "*.db")))

    def every_row(self, table=None):
        out = []
        for db in self.stores():
            names = [r["name"] for r in self.rows("SELECT name FROM sqlite_master WHERE type='table'", db=db)]
            for name in names:
                if table is None or name == table:
                    try:
                        out += self.rows('SELECT * FROM "%s"' % name, db=db)
                    except sqlite3.Error:
                        if table:
                            raise
        return out

    def log_text(self):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return ""
        with open(path, encoding="utf-8") as f:
            return f.read()

    def events(self, ev=None):
        out = [json.loads(s) for s in self.log_text().split("\n") if s.strip().endswith("}")]
        return [e for e in out if ev is None or e.get("ev") == ev]

    def job_lines(self, n):
        return [e for e in self.events("job") if e.get("job_id") == job_id(n)]

    def drains(self):
        return [(e.get("claimed"), e.get("why")) for e in self.events("job_drain")]

    def wait_for(self, check, seconds):
        end = time.time() + seconds
        while time.time() < end:
            got = check()
            if got:
                return got
            time.sleep(0.1)
        self.fail("state not reached in time")

    # ---- sessions ------------------------------------------------------------
    def live(self, **config):
        if not os.path.isdir(self.home):
            os.makedirs(self.home, mode=0o700)
        self.write(os.path.join(self.home, "config.json"), json.dumps(dict({"mode": "live"}, **config)))
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def git_root(self, name):
        if name not in self.roots:
            root = os.path.join(self.t, "roots", name)
            os.makedirs(root)
            subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=30)
            self.roots[name] = root
        return self.roots[name]

    def session(self, sid=SID, text=OWNER, entrypoint="cli"):
        """A git project, one typed record and its prompt hook."""
        self.root = self.git_root("lossless-handoff")
        folder = os.path.join(self.claude, "projects", "-r")
        os.makedirs(folder, exist_ok=True)
        self.paths[sid] = os.path.join(folder, sid + ".jsonl")
        self.segs[sid] = []
        prompt_id = "p1" if sid == SID else "p1-" + sid
        record = self.typed(text, prompt_id)
        if entrypoint != "cli":
            record["entrypoint"] = entrypoint
            del record["origin"]
        self.add([record], sid)
        self.segs[sid].append((0, ["OWNER typed: " + text]))
        code, out = self.hook("prompt", "UserPromptSubmit", sid=sid, entrypoint=entrypoint,
                              prompt=text, prompt_id=prompt_id)
        self.assertEqual(code, 0)  # R19: a setup hook call is checked for its exit code only
        if entrypoint == "cli":
            rows = self.rows("SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
            self.assertEqual(len(rows), 1)
            self.project_id = rows[0]["project_id"]
        return sid

    def typed(self, text, prompt_id, origin=True):
        r = {"type": "user", "parentUuid": None, "timestamp": NOW_MS, "cwd": self.root, "promptId": prompt_id,
             "entrypoint": "cli", "promptSource": "typed", "message": {"role": "user", "content": text}}
        if origin:
            r["origin"] = {"kind": "human"}
        return r

    def add(self, records, sid=SID):
        with open(self.paths[sid], "a", encoding="utf-8") as f:
            for r in records:
                self.uid += 1
                f.write(json.dumps(dict(r, uuid="u%d" % self.uid, sessionId=sid)) + "\n")

    def notes(self, sid=SID, count=6):
        self.add([said("note %d " % i + "x" * 200) for i in range(count)], sid)

    def meta(self, sid=SID, count=6):
        self.add([{"type": "ai-title", "aiTitle": "t" * 300} for _ in range(count)], sid)

    def size(self, sid=SID):
        return os.path.getsize(self.paths[sid])

    def col(self, name, sid=SID):
        return self.rows("SELECT %s AS v FROM sessions WHERE sid = ?" % name, (sid,))[0]["v"]

    def set_session(self, sid=SID, **cols):
        for k, v in cols.items():
            self.rows("UPDATE sessions SET %s = ? WHERE sid = ?" % k, (v, sid))

    def hook_args(self, event, name, sid=SID, entrypoint="cli", now=NOW, extra_env=None, **fields):
        stdin = {"session_id": sid, "transcript_path": self.paths[sid], "cwd": self.root, "hook_event_name": name}
        stdin.update(fields)
        kw = {"stdin": json.dumps(stdin), "cwd": self.root, "now": now, "CLAUDE_CODE_ENTRYPOINT": entrypoint}
        kw.update(extra_env or {})
        return ["hook", event], kw

    def hook(self, event, name, **fields):
        args, kw = self.hook_args(event, name, **fields)
        return self.pa(*args, **kw)

    def compact(self, sid=SID, **kw):
        self.assertEqual(self.hook("pre-compact", "PreCompact", sid=sid, trigger="auto",
                                   custom_instructions="", **kw), (0, ""))

    def session_end(self, sid=SID, **kw):
        self.assertEqual(self.hook("session-end", "SessionEnd", sid=sid, reason="other", **kw), (0, ""))

    def tool(self, command, sid=SID, error=None, **kw):
        fields = {"tool_name": "Bash", "tool_use_id": "toolu_%d" % self.uid, "tool_input": {"command": command}}
        self.uid += 1
        if error is None:
            fields["tool_response"] = {"stdout": "", "stderr": "", "interrupted": False}
            code, _ = self.hook("post-tool", "PostToolUse", sid=sid, **dict(fields, **kw))
        else:
            fields.update(error=error, is_interrupt=False)
            code, _ = self.hook("post-tool-failure", "PostToolUseFailure", sid=sid, **dict(fields, **kw))
        self.assertEqual(code, 0)

    # ---- jobs ----------------------------------------------------------------
    def seed_job(self, n, sid=SID, **cols):
        row = {"id": job_id(n), "type": "distill", "project_id": getattr(self, "project_id", None), "sid": sid,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": NOW_MS}
        row.update(cols)
        self.insert("jobs", row)

    def seed_running(self, n, sid, lease=LIVE, **cols):
        row = {"status": "running", "attempts": 1, "pid": 1, "started_at": ms(0, 9), "lease_until": lease}
        row.update(cols)
        self.seed_job(n, sid=sid, **row)

    def job(self, n):
        rows = self.rows("SELECT * FROM jobs WHERE id = ?", (job_id(n),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def state(self, n):
        j = self.job(n)
        return j["status"], j["attempts"]

    def jobs(self, sid=None):
        out = self.rows("SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")
        return [j for j in out if sid is None or j["sid"] == sid]

    def triggers(self, sid=SID):
        return [json.loads(j["trigger"]) for j in self.jobs(sid)]

    # ---- the stub ------------------------------------------------------------
    def plan(self, *steps, **default):
        self.write(os.path.join(self.stub_dir, "plan.json"), json.dumps({"steps": steps, "default": default}))

    def release(self):
        self.write(os.path.join(self.stub_dir, "release"), "")

    def calls(self):
        out = []
        for path in sorted(glob.glob(os.path.join(self.stub_dir, "calls", "*.json"))):
            with open(path, encoding="utf-8") as f:
                out.append(json.load(f))
        return out

    def job_folder(self, n):
        return os.path.join(self.home, "tmp", "distill-" + job_id(n))

    # ---- pieces (ruling R11) -------------------------------------------------
    def pieces(self, records):
        """records: [(start offset, [contents])]. Returns [(segment lines, index of the first record)]."""
        out, lines, used, n, first = [], [], 0, 0, 0
        for i, (_, contents) in enumerate(records):
            new = []
            for c in contents:
                n += 1
                new.append("[S%d] %s" % (n, c))
            size = sum(len(s.encode("utf-8")) + 1 for s in new)
            if lines and used + size > 30000:
                out.append((lines, first))
                lines, used, first = [], 0, i
            lines = lines + new
            used += size
        out.append((lines, first))
        return out

    def plan_of_jobs(self, records, sid=SID):
        """The calls of consecutive jobs of 3 pieces: [(segment lines, end offset)] per job."""
        jobs, rest = [], list(records)
        while rest:
            got = self.pieces(rest)
            starts = [rest[f][0] for _, f in got] + [self.size(sid)]
            jobs.append([(got[k][0], starts[k + 1]) for k in range(min(3, len(got)))])
            rest = rest[got[3][1]:] if len(got) > 3 else []
        return jobs

    def bulk(self, pieces, sid=SID):
        """Append assistant records until consecutive jobs need `pieces` calls in all."""
        i = 0
        while True:
            text = "r%04d " % i + "y" * 1400
            self.segs[sid].append((self.size(sid), ["CLAUDE: " + text]))
            self.add([said(text)], sid)
            i += 1
            if sum(len(j) for j in self.plan_of_jobs(self.segs[sid], sid)) == pieces:
                break
        for _ in range(3):
            text = "r%04d " % i + "y" * 1400
            self.segs[sid].append((self.size(sid), ["CLAUDE: " + text]))
            self.add([said(text)], sid)
            i += 1
        self.assertEqual(sum(len(j) for j in self.plan_of_jobs(self.segs[sid], sid)), pieces)

    # ---- fencing -------------------------------------------------------------
    def fence_variants(self, n):
        key = job_id(n)
        return (("UPDATE jobs SET attempts = attempts + 1, lease_until = ? WHERE id = ?", [LIVE, key]),
                ("UPDATE jobs SET pid = pid + 1, lease_until = ? WHERE id = ?", [LIVE, key]),
                ("UPDATE jobs SET status = 'queued', not_before = ? WHERE id = ?", [ms(0, 11), key]))


# ---- f41 ----------------------------------------------------------------------
P = at(30)                                   # "2026-12-02T10:00:30Z"
LATER = "2026-12-02T10:30:00Z"               # after every 15 minute step of a drain at P
T1 = "2026-12-02T08:00:00.000Z"              # first no answer of a seeded waiting job, same day
T1_OLD = "2026-12-02T10:00:10.000Z"          # first no answer of the give-up tests
DAY7 = "2026-12-09T10:00:10Z"                # T1_OLD + 7 days
DUE = "2026-12-02T10:00:00.000Z"             # a not_before that has passed at P
SID_B, SID_C = "sess-f41-b", "sess-f41-c"
TIME = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3}Z")
RESULT = re.compile(r"no_answer:([1-9][0-9]*):(" + TIME.pattern + ")")
STEPS = {1: 900, 2: 3600, 3: 14400}
TOKENS_IN, COST = 14846, 0.0049


def between(value, now, after=0):
    """A stored time: now + after to now + after + 300 s (ruling B2)."""
    if not isinstance(value, str) or TIME.fullmatch(value) is None:
        return False
    start = datetime.datetime.strptime(now, "%Y-%m-%dT%H:%M:%SZ") + datetime.timedelta(seconds=after)
    return start <= stamp(value) <= start + datetime.timedelta(seconds=300)


def envelope(out=4107, is_error=False, result="", usage=None, no_usage=False):
    body = {"type": "result", "subtype": "success", "is_error": is_error, "result": result, "num_turns": 1,
            "total_cost_usd": COST}
    if not no_usage:
        body["usage"] = {"input_tokens": 2, "cache_creation_input_tokens": 14195, "cache_read_input_tokens": 649}
        if out is not None:
            body["usage"]["output_tokens"] = out
        body["usage"].update(usage or {})
    return json.dumps(body)


NA = {"raw": ""}                             # the plainest "no answer"
BAD = {"exit": 3}                            # the plainest "bad answer": exit 3, envelope with output tokens
OK = {}


class F41Case(S5Case):
    def setUp(self):
        super().setUp()
        self.addCleanup(self.stop_stubs)

    def stop_stubs(self):
        # Only a stub that was told to wait can still run; stop it and its child by process id.
        for call, step in zip(self.calls(), self.steps):
            if step.get("after") or step.get("sleep") or step.get("child"):
                for pid in (call.get("pid"), call.get("child")):
                    if pid and alive(pid):
                        kill(pid)

    def plan(self, *steps, **default):
        self.steps = list(steps)
        super().plan(*steps, **default)

    # ---- fixtures ---------------------------------------------------------------
    def ready(self, **config):
        """Mode live, one interactive session with one piece of more than 1,000 open bytes."""
        self.live(**config)
        self.session()
        self.notes()

    def other(self, sid):
        self.session(sid)
        self.notes(sid)
        return sid

    def small(self, sid=SID):
        """6 short assistant records that the piece bookkeeping (bulk) knows."""
        for i in range(6):
            text = "s%04d " % i + "x" * 200
            self.segs[sid].append((self.size(sid), ["CLAUDE: " + text]))
            self.add([said(text)], sid)

    def piece_end(self):
        """E1: the end offset of piece 1."""
        return self.plan_of_jobs(self.segs[SID])[0][0][1]

    def waiting(self, n, count, t1=T1, not_before=DUE, sid=SID, **cols):
        """A seeded waiting job (ruling B1)."""
        row = {"result": "no_answer:%d:%s" % (count, t1), "not_before": not_before, "calls": count, "attempts": 0}
        row.update(cols)
        self.seed_job(n, sid=sid, **row)

    def expired(self, n, attempts, count=2, **cols):
        """A seeded running row with a count and an expired lease."""
        self.seed_running(n, SID, lease=DEAD, attempts=attempts, calls=count,
                          result="no_answer:%d:%s" % (count, T1), **cols)

    # ---- reading ----------------------------------------------------------------
    def offsets(self, sid=SID):
        return self.col("distill_off", sid) or 0, self.col("distill_fail_off", sid), self.col("distill_fails", sid)

    def cap_days(self):
        return {r["day"]: (r["calls"], r["tokens"]) for r in self.rows("SELECT * FROM cap_days")}

    def queued(self, sid=SID):
        return [j for j in self.jobs(sid) if j["status"] == "queued"]

    def skips(self):
        return self.events("distill_skip")

    def retries(self):
        return self.events("distill_retry")

    # ---- states -----------------------------------------------------------------
    def assert_waits(self, n, count, now=P, t1=None, attempts=0, calls=None, not_before=None):
        """The job went back: count, T1 and the step of ruling B6 (not_before: the exact midnight)."""
        j = self.job(n)
        self.assertEqual((j["status"], j["attempts"], j["ended_at"]), ("queued", attempts, None))
        if calls is not None:
            self.assertEqual(j["calls"], calls)
        m = RESULT.fullmatch(j["result"] or "")
        self.assertIsNotNone(m)
        self.assertEqual(int(m.group(1)), count)
        if t1 is None:
            self.assertTrue(between(m.group(2), now))
        else:
            self.assertEqual(m.group(2), t1)
        if not_before is None:
            self.assertTrue(between(j["not_before"], now, after=STEPS[count]))
        else:
            self.assertEqual(j["not_before"], not_before)

    def assert_no_answer(self, n=1):
        """The class NA for a plain job with no call before (F41-B)."""
        self.assert_waits(n, 1, calls=1)
        self.assertEqual(self.offsets(), (0, None, 0))

    def assert_bad_answer(self, n=1):
        """The class BAD, first failure (F41-F (1))."""
        j = self.job(n)
        self.assertEqual((j["status"], j["attempts"], j["calls"], j["not_before"]), ("failed", 1, 1, None))
        self.assertIsNotNone(j["ended_at"])
        self.assertEqual(self.offsets(), (0, 0, 1))
        self.assertEqual(self.retries(), [])

    def assert_ok(self, n=1):
        self.assertEqual(self.job(n)["status"], "done")
        self.assertEqual(self.offsets()[0], self.size())

    def one_call(self, step, **env):
        """One queued job, one drain at P, the stub of `step`."""
        self.ready()
        self.plan(step)
        self.seed_job(1)
        self.drain(**env)
