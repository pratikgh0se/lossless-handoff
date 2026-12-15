"""Shared setup of the S3 hidden tests. Written from contract.md only."""
import datetime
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

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions",
          "applied", "handoff_notes", "autonomy_stats", "import_map", "import_lines",
          "import_proposals")


def at(hh=10, mm=0, ss=0):
    """A stored time of the test day (K6)."""
    return "2026-12-02T%02d:%02d:%02d.000Z" % (hh, mm, ss)


def before(stamp, **delta):
    d = datetime.datetime.strptime(stamp, "%Y-%m-%dT%H:%M:%S.000Z")
    return (d - datetime.timedelta(**delta)).strftime("%Y-%m-%dT%H:%M:%S.000Z")


def epoch(stamp):
    d = datetime.datetime.strptime(stamp, "%Y-%m-%dT%H:%M:%S.000Z")
    return d.replace(tzinfo=datetime.timezone.utc).timestamp()


def sha(text):
    return hashlib.sha256(text.encode()).hexdigest()


def mode(path):
    return stat.S_IMODE(os.stat(path).st_mode)


def compact(record):
    return json.dumps(record, separators=(",", ":")) + "\n"


# ---- transcript records (J.1) ----
def title(text="t"):
    return {"type": "ai-title", "sessionId": "x", "aiTitle": text}


def rec(uuid, ts=None, kind="assistant", parent=None):
    return {"type": kind, "uuid": uuid, "parentUuid": parent, "sessionId": "x",
            "timestamp": ts or at(8), "message": {"role": kind, "content": "text"}}


def typed(uuid, ts=None):
    r = rec(uuid, ts, "user")
    r.update({"origin": {"kind": "human"}, "entrypoint": "cli", "promptSource": "typed"})
    return r


def boundary(uuid, parent_uuid, ts=None):
    r = {"type": "system", "subtype": "compact_boundary", "uuid": uuid, "parentUuid": None,
         "sessionId": "x", "timestamp": ts or at(8), "compactMetadata": {"trigger": "auto"}}
    if parent_uuid is not None:
        r["logicalParentUuid"] = parent_uuid
    return r


def successor(tag, meta=None):
    """Successor file S of J.1: metadata, leading boundary, c1, c2, o1, o2."""
    return (meta or [title()]) + [
        boundary(tag + "b1", tag + "p2"), rec(tag + "c1"), rec(tag + "c2"),
        rec(tag + "o1", at(10, 30)), rec(tag + "o2", at(10, 31))]


def end_of(records, uuid):
    """Byte offset just after the line of the record with this uuid."""
    off = 0
    for r in records:
        off += len(compact(r).encode())
        if r.get("uuid") == uuid:
            return off
    raise KeyError(uuid)


class Env:
    def __init__(self):
        self.t = os.path.realpath(tempfile.mkdtemp())
        self.pa = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        for d in (self.claude, self.home, self.work):
            os.makedirs(d)
        os.makedirs(os.path.join(self.claude, "projects"))
        self.serial = 0

    def close(self):
        shutil.rmtree(self.t, ignore_errors=True)

    def uid(self):
        self.serial += 1
        return "01%024d" % self.serial

    # ---- runs ----
    def env(self, now=None, entry="cli", extra=None):
        env = {"PA_HOME": self.pa, "PA_CLAUDE_HOME": self.claude, "HOME": self.home,
               "PA_NOW": now or at(10), "PA_NO_SPAWN": "1", "PA_EMBED_URL": "http://127.0.0.1:9",
               "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
               "PATH": os.environ.get("PATH", "")}
        if entry:
            env["CLAUDE_CODE_ENTRYPOINT"] = entry
        env.update(extra or {})
        return env

    def run(self, args, stdin=b"", **kw):
        binary = os.environ.get("PA_BIN", "")
        if not os.path.isfile(binary):
            raise AssertionError("PA_BIN is missing")
        return subprocess.run([binary] + args, input=stdin, env=self.env(**kw), cwd=self.work,
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30)

    def boot(self):
        p = self.run(["list", "--project", "ALL"])
        assert p.returncode == 0, "bootstrap"

    def nightly(self, now=None):
        p = self.run(["nightly", "--no-backup"], now=now or at(12))
        assert p.returncode == 0, "nightly exit"

    def hook(self, event, payload, **kw):
        """Run a hook; every hook exits 0. Returns stdout."""
        if isinstance(payload, dict):
            payload = json.dumps(payload).encode()
        p = self.run(["hook", event], payload, **kw)
        assert p.returncode == 0, "hook exit"
        return p.stdout

    def stdin(self, sid, transcript=None, cwd=None, **fields):
        d = {"session_id": sid, "transcript_path": transcript or self.path(sid),
             "cwd": cwd or self.work, "hook_event_name": "x"}
        d.update(fields)
        return d

    def live(self):
        with open(os.path.join(self.pa, "config.json"), "w") as f:
            f.write('{"mode":"live"}')

    # ---- files ----
    def path(self, sid, slug="-r"):
        return os.path.join(self.claude, "projects", slug, sid + ".jsonl")

    def transcript(self, sid, records, slug="-r", mtime=None):
        p = self.path(sid, slug)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f:
            f.write("".join(compact(r) for r in records))
        if mtime is not None:
            os.utime(p, (mtime, mtime))
        return p

    # ---- store ----
    def store(self, name="common"):
        return os.path.join(self.pa, "stores", name + ".db")

    def q(self, sql, args=(), store="common"):
        con = sqlite3.connect(self.store(store), timeout=10)
        con.row_factory = sqlite3.Row
        try:
            rows = [dict(r) for r in con.execute(sql, args)]
            con.commit()
            return rows
        finally:
            con.close()

    def insert(self, table, store="common", **row):
        self.q("INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(row), ",".join("?" * len(row))),
               tuple(row.values()), store)

    def one(self, table, where, args, store="common"):
        rows = self.q("SELECT * FROM %s WHERE %s" % (table, where), args, store)
        assert len(rows) == 1, "row count of " + table
        return rows[0]

    def count(self, table, where="1", args=(), store="common"):
        return self.q("SELECT count(*) n FROM %s WHERE %s" % (table, where), args, store)[0]["n"]

    def dump(self, tables=None):
        out = {}
        folder = os.path.join(self.pa, "stores")
        for f in sorted(os.listdir(folder)):
            if not f.endswith(".db"):
                continue
            names = [r["name"] for r in self.q(
                "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'entries_fts%' "
                "AND name NOT LIKE 'sqlite_%'", store=f[:-3])]
            for t in names:
                if tables is None or t in tables:
                    out[(f, t)] = sorted(repr(tuple(r.values()))
                                         for r in self.q("SELECT * FROM %s" % t, store=f[:-3]))
        return out

    def project(self, prefix, name=None, store_file=True):
        """A git project root with its projects row and (by default) its project file."""
        root = os.path.join(self.t, name or ("repo" + prefix.lower()))
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, env=self.env(),
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        key = "%s-%s" % (re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40],
                         hashlib.sha1(root.encode()).hexdigest()[:8])
        pid = self.q("SELECT max(id) m FROM projects")[0]["m"] + 1
        self.insert("projects", id=pid, root=root, prefix=prefix, name=os.path.basename(root),
                    project_key=key, created_at=at(1))
        if store_file:
            marks = ",".join("?" * len(PART_A))
            ddl = [r["sql"] for r in self.q(
                "SELECT sql FROM sqlite_master WHERE sql IS NOT NULL AND tbl_name IN (%s) "
                "ORDER BY type DESC" % marks, PART_A)]
            version = self.q("PRAGMA user_version")[0]["user_version"]
            con = sqlite3.connect(self.store(key))
            con.execute("PRAGMA journal_mode=WAL")
            for s in ddl:
                con.execute(s)
            con.executemany("INSERT INTO meta VALUES (?,?)",
                            [("project_id", str(pid)), ("prefix", prefix), ("project_key", key)])
            con.execute("PRAGMA user_version=%d" % version)
            con.commit()
            con.close()
            os.chmod(self.store(key), 0o600)
        return {"id": pid, "root": root, "key": key, "prefix": prefix}

    def entry(self, store, prefix, num, pid, **over):
        text = "entry number %d text" % num
        row = dict(id="%s-D%d" % (prefix, num), project_id=pid, num=num, kind="rule", text=text,
                   tokens="entry number text", neg=0, priority="normal", status="active",
                   trust="owner", origin="pa_save", created_at=at(1), changed_at=at(1),
                   changed_chain="pane", content_hash=sha(text))
        row.update(over)
        self.insert("entries", store, **row)
        return row["id"]

    def seed_chain(self, chain, **over):
        row = dict(chain=chain, cycle=0, created_at=at(5), provisional=0)
        row.update(over)
        self.insert("chains", **row)

    def seed_session(self, sid, chain=None, **over):
        row = dict(sid=sid, chain=chain or sid, transcript=self.path(sid), cwd=self.work,
                   started_at=at(6), last_hook_at=at(6))
        row.update(over)
        self.insert("sessions", **row)

    def seed_receipt(self, chain, sid, cycle):
        rid = self.uid()
        self.insert("receipts", id=rid, ts=at(7), hook="start", sid=sid, chain=chain, cycle=cycle,
                    bytes=10, items="[]", scope="[1]", sha256="a" * 64, marker="PA-R%08x" % self.serial)
        self.insert("deliveries", chain=chain, cycle=cycle, item="ALL-D%d" % self.serial,
                    content_hash="h", form="full", hook="start", receipt=rid, ts=at(7))

    def seed_owner_input(self, chain, sid):
        self.insert("owner_inputs", source_id="prompt:" + self.uid(), sid=sid, chain=chain,
                    kind="typed", words="hello", text_sha=sha("hello"), ts=at(7))

    def role(self, chain, project, role="primary"):
        self.insert("chat_projects", chain=chain, project_id=project["id"], role=role,
                    source="test", created_at=at(5))

    def roles(self, chain):
        return {r["project_id"]: r["role"]
                for r in self.q("SELECT * FROM chat_projects WHERE chain=?", (chain,))}

    # ---- spool ----
    def spool_dir(self, bad=False):
        d = os.path.join(self.pa, "spool")
        return os.path.join(d, "bad") if bad else d

    def spool(self, content, name=None, bad=False):
        name = name or (self.uid() + ".json")
        if not isinstance(content, bytes):
            content = json.dumps(content).encode()
        os.makedirs(self.spool_dir(bad), mode=0o700, exist_ok=True)
        p = os.path.join(self.spool_dir(bad), name)
        with open(p, "wb") as f:
            f.write(content)
        os.chmod(p, 0o600)
        return name

    def spooled(self):
        d = self.spool_dir()
        return sorted(f for f in os.listdir(d) if f.endswith(".json"))

    def records(self, name):
        with open(os.path.join(self.spool_dir(), name)) as f:
            return json.load(f)

    # ---- records of the spool (N5) ----
    def r_session(self, sid, chain=None, **over):
        p = dict(sid=sid, chain=chain or sid, transcript=self.path(sid), cwd=self.work,
                 started_at=at(9))
        p.update(over)
        return {"type": "session", "payload": p}

    def r_owner(self, sid, chain=None, **over):
        p = dict(source_id="prompt:" + self.uid(), sid=sid, chain=chain or sid, kind="typed",
                 words="hello", text_sha=sha("hello"), ts=at(9))
        p.update(over)
        return {"type": "owner_input", "payload": p}

    def r_receipt(self, chain, sid, cycle, delivery=None):
        rid = self.uid()
        d = dict(chain=chain, cycle=cycle, item="ALL-D%d" % self.serial, content_hash="h",
                 form="full", hook="start", receipt=rid, ts=at(9))
        d.update(delivery or {})
        return {"type": "receipt", "payload": dict(
            id=rid, ts=at(9), hook="start", sid=sid, chain=chain, cycle=cycle, bytes=10,
            items="[]", scope="[1]", sha256="a" * 64, marker="PA-R%08x" % self.serial,
            deliveries=[d])}

    def r_moment(self, sid, **over):
        p = dict(sid=sid, tool_use_id="toolu_" + self.uid(), ts=at(9), type="commit",
                 detail="git commit -m x")
        p.update(over)
        return {"type": "key_moment", "payload": p}

    def r_guard(self, sid, project_id=1, **over):
        p = dict(tool_use_id="toolu_" + self.uid(), project_id=project_id, tool="Bash",
                 guard="dcg", reason="no", shape="git push", sid=sid, ts=at(9))
        p.update(over)
        return {"type": "guard_block", "payload": p}

    def r_marks(self, sid, uuids, **over):
        p = dict(sid=sid, ts=at(9), uuids=uuids)
        p.update(over)
        return {"type": "compact_marks", "payload": p}

    # ---- log ----
    def log(self, ev=None, since=0):
        p = os.path.join(self.pa, "logs", "events.jsonl")
        if not os.path.exists(p):
            return []
        with open(p) as f:
            lines = [json.loads(x) for x in f if x.strip()]
        lines = lines[since:]
        return [x for x in lines if ev is None or x.get("ev") == ev]

    def mark(self):
        return len(self.log())

    # ---- faults ----
    def lock(self):
        con = sqlite3.connect(self.store(), isolation_level=None, timeout=10)
        con.execute("BEGIN IMMEDIATE")
        return con

    def break_common(self):
        with open(self.store(), "wb") as f:
            f.write(b"X" * 4096)
        os.chmod(self.store(), 0o600)
        for suffix in ("-wal", "-shm"):
            if os.path.exists(self.store() + suffix):
                open(self.store() + suffix, "wb").close()


class Case(unittest.TestCase):
    def new_env(self, boot=True):
        e = Env()
        self.addCleanup(e.close)
        if boot:
            e.boot()
        return e

    def one_hook_line(self, e, since, event, result=None):
        lines = e.log("hook", since)
        self.assertEqual(len(lines), 1)
        self.assertEqual(lines[0].get("event"), event)
        if result is not None:
            results = result if isinstance(result, tuple) else (result,)
            self.assertIn(lines[0].get("result"), results)
        return lines[0]

    def time_check(self, e, event, payload_of):
        """N19: relative time check. payload_of(n) gives the stdin of turn n."""
        def timed(call):
            start = time.perf_counter()
            p = call()
            return time.perf_counter() - start, p

        def median(v):
            v = sorted(v)
            return (v[len(v) // 2 - 1] + v[len(v) // 2]) / 2

        import sys
        n = 0
        for _ in range(5):
            ref, noop, hook = [], [], []
            for turn in range(23):
                n += 1
                payload = json.dumps(payload_of(n)).encode()
                a, p = timed(lambda: subprocess.run(
                    [sys.executable, "-c", "pass"], env=e.env(), cwd=e.work, timeout=30))
                b, p = timed(lambda: e.run(["noop-baseline"]))
                self.assertEqual(p.returncode, 2)
                c, p = timed(lambda: e.run(["hook", event], payload))
                self.assertEqual((p.returncode, p.stdout), (0, b""))
                if turn >= 3:
                    ref.append(a)
                    noop.append(b)
                    hook.append(c)
            if median(noop) <= 4 * median(ref) and median(hook) - median(noop) <= 0.060:
                return n
        self.fail("no round met both limits")


def time_fixture(e):
    """N19 fixture: 5,000 entries, 50,000 owner inputs, a known interactive session."""
    pr = e.project("LH")
    sid = "s-time"
    e.hook("prompt", e.stdin(sid, cwd=pr["root"], prompt="hello", prompt_id="p1"), now=at(9, 40))
    con = sqlite3.connect(e.store(pr["key"]))
    con.executemany(
        "INSERT INTO entries (id,project_id,num,kind,text,tokens,neg,priority,status,trust,origin,"
        "created_at,changed_at,changed_chain,content_hash) VALUES "
        "(?,?,?,'rule',?,'entry text',0,'normal','active','owner','pa_save',?,?,'pane',?)",
        [("LH-D%d" % i, pr["id"], i, "entry number %d" % i, at(1), at(1), "h%d" % i)
         for i in range(1, 5001)])
    con.commit()
    con.close()
    con = sqlite3.connect(e.store())
    con.executemany(
        "INSERT INTO owner_inputs (source_id,sid,chain,kind,words,text_sha,ts,confirmed) VALUES "
        "(?,?,?,'typed','some owner words',?,?,1)",
        [("prompt:seed%d" % i, sid, sid, "h%d" % i, at(1)) for i in range(50000)])
    con.commit()
    con.close()
    return pr, sid
