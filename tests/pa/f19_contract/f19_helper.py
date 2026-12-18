"""Shared setup of the hidden tests of f19 (spool reader counts only receipts that the replay accepts).

Python 3 standard library only. The binary under test is the file that env PA_BIN names.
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
import time
import unittest

SID = "sess-f19-0001"
HEAD_RE = re.compile(r"^\[Plot Armor\] changes from other chats · PA-R[0-9a-f]{8}$")
PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")
TEXTS = {1: "run the linter before each commit", 2: "archive the audit trail nightly",
         3: "pin the toolchain version always"}

_serial = [0]


def uid():
    """A 26-char name that sorts before every ULID of the fixed day, and rises with each call."""
    _serial[0] += 1
    return "01%024d" % _serial[0]


def stamp(second):
    """The fixed day, 10:00:00 plus `second` seconds (RFC 3339)."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


def ms(second):
    return stamp(second) + ".000Z"


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def item_ids(receipt):
    return [i[0] for i in json.loads(receipt["items"])]


class F19Case(unittest.TestCase):
    def setUp(self):
        self.t = None
        self.con = None
        self.last_elapsed = 0.0
        self.addCleanup(self.cleanup_env)
        self.bin = os.environ.get("PA_BIN", "")
        self.assertTrue(self.bin and os.path.isfile(self.bin))
        self.new_env()

    # ---- environment ---------------------------------------------------------
    def cleanup_env(self):
        if self.con is not None:
            try:
                self.con.close()
            except Exception:
                pass
            self.con = None
        if self.t:
            shutil.rmtree(self.t, True)
            self.t = None

    def new_env(self):
        """A new temp folder T (the old one is removed). A test can loop over cases with it."""
        self.cleanup_env()
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-f19-"))
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        for d in (self.claude, self.fake_home, self.work):
            os.makedirs(d)
        self.pn = 0
        self.seen = set()
        self.root = self.db = self.path = None

    def env(self, now, hook):
        e = {"PATH": os.environ.get("PATH", ""), "PA_HOME": self.home, "PA_CLAUDE_HOME": self.claude,
             "HOME": self.fake_home, "PA_NOW": now, "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1",
             "PA_EMBED_URL": "http://127.0.0.1:9", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1"}
        if hook:
            e["CLAUDE_CODE_ENTRYPOINT"] = "cli"
        return e

    def pa(self, *args, cwd=None, stdin="", now="2026-12-02T10:00:00Z", hook=False):
        t0 = time.perf_counter()
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           encoding="utf-8", cwd=cwd or self.work, env=self.env(now, hook), timeout=30)
        self.last_elapsed = time.perf_counter() - t0
        return p.returncode, p.stdout, p.stderr

    # ---- store access ----------------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def execute(self, db, sql, args=()):
        con = sqlite3.connect(db)
        try:
            con.execute(sql, args)
            con.commit()
        finally:
            con.close()

    def rows(self, sql, args=()):
        con = sqlite3.connect(self.common_db(), timeout=10)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def events(self, ev):
        path = os.path.join(self.home, "logs", "events.jsonl")
        out = []
        if os.path.exists(path):
            with open(path, encoding="utf-8") as f:
                for line in f:
                    if line.strip():
                        out.append(json.loads(line))
        return [e for e in out if e.get("ev") == ev]

    def chain_cycle(self, chain=SID):
        r = self.rows("SELECT cycle FROM chains WHERE chain = ?", (chain,))
        self.assertEqual(len(r), 1)
        return r[0]["cycle"]

    # ---- the chat ----------------------------------------------------------------
    def set_mode(self, mode):
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"%s"}' % mode)
        os.chmod(path, 0o600)

    def start_store(self, mode):
        os.makedirs(self.home, mode=0o700)
        self.set_mode(mode)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True,
                       env=self.env("2026-12-02T10:00:00Z", False), timeout=30)
        return root

    def seed_project(self, root, prefix, project_id):
        common = self.common_db()
        key = project_key(root)
        self.execute(common, "INSERT INTO projects (id, root, prefix, name, project_key, created_at) "
                             "VALUES (?,?,?,?,?,?)",
                     (project_id, root, prefix, os.path.basename(root), key, ms(0)))
        src = sqlite3.connect(common)
        try:
            version = src.execute("PRAGMA user_version").fetchone()[0]
            ddl = [r[0] for r in src.execute(
                "SELECT sql FROM sqlite_master WHERE type='table' AND name IN (%s)" % ",".join("?" * len(PART_A)),
                PART_A).fetchall()]
        finally:
            src.close()
        db = os.path.join(self.home, "stores", key + ".db")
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

    def entry(self, num, changed):
        """An important rule of another chat saved at `changed` (store time). Returns (its line, its hash)."""
        text = TEXTS[num]
        why = "reason %d" % num
        digest = hashlib.sha256(("entry-%d" % num).encode("utf-8")).hexdigest()
        row = {"id": "LH-D%d" % num, "project_id": 2, "num": num, "kind": "rule", "text": text, "why": why,
               "tokens": "seed", "neg": 0, "priority": "important", "status": "active", "hold": 0,
               "trust": "imported", "origin": "migration", "created_at": changed, "changed_at": changed,
               "changed_chain": "other-chain", "content_hash": digest}
        keys = list(row)
        self.execute(self.db, "INSERT INTO entries (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why), digest

    def typed(self, text, n, second):
        return {"type": "user", "uuid": "u%d" % n, "parentUuid": None, "sessionId": SID,
                "timestamp": ms(second), "cwd": self.root, "promptId": "p%d" % n, "entrypoint": "cli",
                "promptSource": "typed", "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}

    def transcript(self, records):
        folder = os.path.join(self.claude, "projects", "-r")
        os.makedirs(folder, exist_ok=True)
        self.path = os.path.join(folder, SID + ".jsonl")
        with open(self.path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(r) + "\n")

    def start(self, second, source):
        """A session-start hook of the chat. Returns the printed block ("" for 0 bytes)."""
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": source})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now=stamp(second) + "Z",
                               hook=True)
        self.assertEqual(code, 0)
        if out == "":
            return ""
        obj = json.loads(out)["hookSpecificOutput"]
        self.assertEqual(obj["hookEventName"], "SessionStart")
        return obj["additionalContext"]

    def prompt(self, second, text=None):
        """The next prompt of the chat. Returns the printed block ("" for 0 bytes); self.event_name is its event."""
        self.pn += 1
        n = self.pn
        text = text or "go on %d" % n
        rec = self.typed(text, 100 + n, second)
        rec["promptId"], rec["uuid"] = "q%d" % n, "uq%d" % n
        self.transcript([rec])
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": "q%d" % n})
        code, out, _ = self.pa("hook", "prompt", cwd=self.root, stdin=stdin, now=stamp(second) + "Z", hook=True)
        self.assertEqual(code, 0)
        self.event_name = None
        if out == "":
            return ""
        obj = json.loads(out)["hookSpecificOutput"]
        self.event_name = obj["hookEventName"]
        self.assertEqual(self.event_name, "UserPromptSubmit")
        return obj["additionalContext"]

    def fixture(self, entries=True):
        """The chat: live mode, project LH, LH-D1 (09:00:00), start block of 10:01:00 (cycle 1)."""
        self.start_store("live")
        self.root = self.git_root("lossless-handoff")
        self.db = self.seed_project(self.root, "LH", 2)
        if entries:
            self.entry(1, "2026-12-02T09:00:00.000Z")
        self.transcript([self.typed("hello there", 0, 0)])
        block = self.start(60, "startup")
        self.assertTrue(block.startswith("[Plot Armor]"))
        self.assertEqual("LH-D1" in block, entries)
        self.assertEqual(self.chain_cycle(), 1)

    def capture_fixture(self, entries=True):
        """A session with no start receipt: it was stored in capture mode; the mode is live again."""
        self.start_store("capture")
        self.root = self.git_root("lossless-handoff")
        self.db = self.seed_project(self.root, "LH", 2)
        if entries:
            self.entry(1, "2026-12-02T09:00:00.000Z")
        self.transcript([self.typed("hello there", 0, 0)])
        self.assertEqual(self.start(60, "startup"), "")
        r = self.rows("SELECT interactive, chain FROM sessions WHERE sid = ?", (SID,))
        self.assertEqual(r, [{"interactive": 1, "chain": SID}])
        self.assertEqual(self.chain_cycle(), 0)
        self.assertEqual(self.rows("SELECT id FROM receipts"), [])
        self.set_mode("live")

    # ---- the write lock ------------------------------------------------------------
    def lock(self):
        self.con = sqlite3.connect(self.common_db(), timeout=10, isolation_level=None)
        self.con.execute("BEGIN IMMEDIATE")

    def unlock(self):
        self.con.execute("ROLLBACK")
        self.con.close()
        self.con = None

    # ---- the spool -------------------------------------------------------------------
    def spool_dir(self, bad=False):
        d = os.path.join(self.home, "spool")
        return os.path.join(d, "bad") if bad else d

    def spool_names(self, bad=False):
        d = self.spool_dir(bad)
        if not os.path.isdir(d):
            return []
        names = os.listdir(d)
        return sorted(names) if bad else sorted(n for n in names if n.endswith(".json"))

    def plant(self, records):
        """Write one planted spool file (mode 0600). Returns (name, bytes)."""
        name = uid() + ".json"
        data = json.dumps(records).encode("utf-8")
        os.makedirs(self.spool_dir(), mode=0o700, exist_ok=True)
        path = os.path.join(self.spool_dir(), name)
        with open(path, "wb") as f:
            f.write(data)
        os.chmod(path, 0o600)
        self.seen.add(name)
        return name, data

    def fresh(self):
        """The records of the one new spool file that the last hook wrote."""
        names = [n for n in self.spool_names() if n not in self.seen]
        self.assertEqual(len(names), 1)
        self.seen.update(names)
        with open(os.path.join(self.spool_dir(), names[0]), encoding="utf-8") as f:
            return json.load(f)

    def fresh_receipts(self):
        return [r["payload"] for r in self.fresh() if r["type"] == "receipt"]

    def receipt(self, hook="prompt", cycle=1, chain=SID, sid=SID, second=100, items=(), delivery=None):
        """A valid receipt record (N5 rule 6); one delivery row per (item, hash); `delivery` changes each row."""
        rid, at = uid(), ms(second)
        rows = []
        for item, digest in items:
            row = {"chain": chain, "cycle": cycle, "item": item, "content_hash": digest, "form": "full",
                   "hook": hook, "receipt": rid, "ts": at}
            row.update(delivery or {})
            rows.append(row)
        payload = {"id": rid, "ts": at, "hook": hook, "sid": sid, "chain": chain, "cycle": cycle, "project_id": 2,
                   "bytes": 10, "items": json.dumps([[i, "full", "active", "important", 2] for i, _ in items]),
                   "scope": "[2]", "md": "[]", "sha256": "a" * 64, "marker": "PA-R%08x" % _serial[0],
                   "deliveries": rows}
        if hook == "start":
            payload.update(source="resume", step=0)
        return {"type": "receipt", "payload": payload}

    def session(self, sid, chain):
        return {"type": "session", "payload": {"sid": sid, "chain": chain, "transcript": self.path,
                                               "cwd": self.root, "started_at": ms(100)}}

    def key_moment(self, size):
        return {"type": "key_moment", "payload": {"sid": SID, "tool_use_id": "toolu-" + uid(), "ts": ms(100),
                                                  "type": "commit", "detail": "d" * size}}

    @staticmethod
    def ids_of(records):
        return [r["payload"]["id"] for r in records if r["type"] == "receipt"]

    # ---- expectations ------------------------------------------------------------------
    def change_lines(self, block):
        """The change lines of a per-message block (header and one empty line checked)."""
        parts = block.split("\n")
        self.assertRegex(parts[0], HEAD_RE)
        self.assertEqual(parts[1], "")
        return parts[2:]

    def e1(self, planted, rids, cycle_before):
        """K1-E item 1: the reader moved and changed nothing."""
        for name, data in planted:
            path = os.path.join(self.spool_dir(), name)
            with open(path, "rb") as f:
                self.assertEqual(f.read(), data)
            self.assertEqual(stat.S_IMODE(os.stat(path).st_mode), 0o600)
        bad = self.spool_dir(True)
        self.assertEqual(os.listdir(bad) if os.path.isdir(bad) else [], [])
        self.assertEqual(self.events("spool_bad"), [])
        self.assertEqual(self.rows("SELECT item FROM deliveries WHERE item = 'LH-D2'"), [])
        stored = {r["id"] for r in self.rows("SELECT id FROM receipts")}
        self.assertFalse(stored & set(rids))
        self.assertEqual(self.chain_cycle(), cycle_before)

    def e2(self, refused, cycle_after, second=300):
        """K1-E item 2: with the lock free, the next hook moves each refused file. Returns its block."""
        self.unlock()
        block = self.prompt(second)
        self.assertEqual(self.spool_names(), [])
        self.assertEqual(self.spool_names(bad=True), sorted(n for n, _ in refused))
        self.assertEqual(sorted((e.get("file"), e.get("why")) for e in self.events("spool_bad")), sorted(refused))
        self.assertEqual(self.chain_cycle(), cycle_after)
        return block

    def prints_d2(self, line, cycle=1):
        """The locked prompt hook prints exactly the line of LH-D2 and spools one prompt receipt for it."""
        block = self.prompt(180)
        self.assertEqual(self.change_lines(block), [line])
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"], item_ids(r)) for r in recs], [("prompt", cycle, ["LH-D2"])])
        return block

    def d2_rows(self):
        return self.rows("SELECT hook, cycle FROM deliveries WHERE item = 'LH-D2'")
