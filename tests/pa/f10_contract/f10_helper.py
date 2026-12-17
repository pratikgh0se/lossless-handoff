"""Shared setup of the hidden tests of f10-delivery-gaps. Python 3 standard library only."""
import datetime
import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import tempfile
import time
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"
HEAD = "[Plot Armor] changes from other chats · "
CAP = 2000
PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")
REMINDER = ("Owner asked for a handoff: run pa handoff write … now, "
            "then reply with the text that pa handoff prompt <id> prints.")


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def content_hash(fields, hold=0, rev=1):
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def stamp(second):
    """A time of the fixed day: 10:00:00 plus `second` seconds (no zone mark)."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


def size(text):
    return len(text.encode("utf-8"))


def normal_line(ids):
    return "- %d normal entries added by other chats: %s (pa show <id>)" % (len(ids), ", ".join(ids))


def count_line(k):
    return "- %d more changes (pa changes)" % k


def important_line(num, text, why):
    return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)


def clock():
    t = datetime.datetime.now(datetime.timezone.utc)
    return t.strftime("%Y-%m-%dT%H:%M:%S.") + "%03dZ" % (t.microsecond // 1000)


def read_lock(path):
    """Lock a store file so that no other connection can read it. Returns the holding connection."""
    con = sqlite3.connect(path, timeout=10, isolation_level=None)
    if con.execute("PRAGMA journal_mode").fetchone()[0].lower() == "wal":
        con.execute("PRAGMA locking_mode=EXCLUSIVE")
        con.execute("BEGIN IMMEDIATE")
        con.execute("CREATE TABLE IF NOT EXISTS f10_lock (x)")
    else:
        con.execute("BEGIN EXCLUSIVE")
    probe = sqlite3.connect(path, timeout=0)
    try:
        probe.execute("SELECT count(*) FROM entries").fetchall()
    except sqlite3.OperationalError:
        return con
    finally:
        probe.close()
    con.close()
    raise AssertionError("the lock does not stop a read")


def read_unlock(con):
    con.execute("ROLLBACK")
    con.close()


class F10Case(unittest.TestCase):
    """One temp folder T per test: T/pa, T/claude, T/home, T/work."""

    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin)):
            self.fail("PA_BIN does not name the pa binary")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-f10-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        for d in (self.claude, self.fake_home, self.work):
            os.makedirs(d)

    # ---- running the binary ---------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {
            "PATH": os.environ.get("PATH", ""),
            "PA_HOME": self.home,
            "PA_CLAUDE_HOME": self.claude,
            "HOME": self.fake_home,
            "PA_NO_SPAWN": "1",
            "PA_NO_LAUNCHD": "1",
            "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_CONFIG_NOSYSTEM": "1",
        }
        if now is not None:
            e["PA_NOW"] = now
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, **extra):
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=30)
        return p.returncode, p.stdout, p.stderr

    # ---- files ------------------------------------------------------------------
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

    # ---- fixtures ---------------------------------------------------------------
    def live(self, make_common=True):
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        if make_common:
            code, _, _ = self.pa("list", "--project", "ALL")
            self.assertEqual(code, 0)

    def git_root(self, name="lossless-handoff"):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True,
                       env=self.env(), timeout=30)
        return root

    def seed_project(self, root, prefix="LH", project_id=2):
        common = self.common_db()
        key = project_key(root)
        self.execute(common, "INSERT INTO projects (id, root, prefix, name, project_key, created_at) "
                             "VALUES (?,?,?,?,?,?)",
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

    def add_entries(self, db, specs):
        """specs: list of (num, text, priority, changed, why, status). Entries of another chat, kind rule."""
        rows = []
        for num, text, priority, changed, why, status in specs:
            rows.append(("LH-D%d" % num, 2, num, "rule", text, why, "seed", 0, priority, status, 0,
                         "imported", "migration", changed, changed, "other-chain",
                         content_hash(("rule", text, why, priority, status))))
        con = sqlite3.connect(db)
        try:
            con.executemany(
                "INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold, "
                "trust, origin, created_at, changed_at, changed_chain, content_hash) "
                "VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", rows)
            con.commit()
        finally:
            con.close()

    def add_important(self, db, num, text, changed):
        why = "reason %d" % num
        self.add_entries(db, [(num, text, "important", changed, why, "active")])
        return important_line(num, text, why)

    def add_normals(self, db, nums, changed_of):
        self.add_entries(db, [(n, "normal entry %d" % n, "normal", changed_of(n), "seeded", "active")
                              for n in nums])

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

    def prompt_stdin(self, sid, root, path, text, prompt_id):
        return json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                           "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id})

    def hook_prompt(self, sid, root, path, text, prompt_id, now=NOW):
        return self.pa("hook", "prompt", cwd=root, stdin=self.prompt_stdin(sid, root, path, text, prompt_id),
                       now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def start(self, sid, root, now):
        """Start hook of a chat. Returns (block, transcript path)."""
        path = self.transcript(sid, [self.typed_record(sid, root, "hello there", "p0", "u0")])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=root, stdin=stdin, now=now,
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        return json.loads(out)["hookSpecificOutput"]["additionalContext"], path

    def prompt(self, sid, root, path, n, now, text=None):
        """One prompt hook of the chat. Returns its block, "" when nothing is printed."""
        text = text or "go on %d" % n
        self.transcript(sid, [self.typed_record(sid, root, text, "q%d" % n, "uq%d" % n)])
        code, out, _ = self.hook_prompt(sid, root, path, text, "q%d" % n, now=now)
        self.assertEqual(code, 0)
        if out == "":
            return ""
        got = json.loads(out)["hookSpecificOutput"]
        self.assertEqual(got["hookEventName"], "UserPromptSubmit")
        return got["additionalContext"]

    def marker_of(self, block):
        return block.split("\n")[0][len(HEAD):]

    def receipt_of(self, block):
        rows = self.rows(self.common_db(), "SELECT id, bytes, items FROM receipts WHERE hook = 'prompt' "
                                           "AND marker = ?", (self.marker_of(block),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def chat(self, sid, start_second=60, before_start=None):
        """Live mode, project LH with a registered store, and a chat with its start block at start_second."""
        self.live()
        self.root = self.git_root()
        self.db = self.seed_project(self.root, "LH", 2)
        self.sid = sid
        if before_start:
            before_start(self.db)
        _, self.path = self.start(sid, self.root, stamp(start_second) + "Z")

    def p(self, n, second, text=None):
        return self.prompt(self.sid, self.root, self.path, n, stamp(second) + "Z", text)

    # ---- locked prompt hook (step 1) -----------------------------------------------
    def locked_prompt(self, sid, root, path, db, prompt_id, text, now):
        """One prompt hook whose project file is read-locked after its start-up.
        Returns (exit code, stdout, seconds from the stdin write to the exit)."""
        proc = subprocess.Popen([self.bin, "hook", "prompt"], cwd=root,
                                env=self.env(now, CLAUDE_CODE_ENTRYPOINT="cli"),
                                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        data = self.prompt_stdin(sid, root, path, text, prompt_id).encode("utf-8")
        time.sleep(0.5)
        lock = read_lock(db)
        try:
            began = time.perf_counter()
            out, _ = proc.communicate(data, timeout=30)
            took = time.perf_counter() - began
        finally:
            read_unlock(lock)
        return proc.returncode, out.decode("utf-8"), took

    def locked_round(self, n, second):
        text = "go on %d" % n
        self.transcript(self.sid, [self.typed_record(self.sid, self.root, text, "g1p%d" % n, "ug%d" % n)])
        return self.locked_prompt(self.sid, self.root, self.path, self.db, "g1p%d" % n, text,
                                  stamp(second) + "Z")
