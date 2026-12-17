"""Shared setup of the hidden tests of f9-spool-reader (Python 3 standard library only)."""
import hashlib
import json
import os
import re
import select
import shutil
import sqlite3
import subprocess
import tempfile
import time

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"
HOOKS = 8
SID = "sess-f9-0001"
SID_B = "sess-f9-0002"
HEAD = "[Plot Armor] changes from other chats · "
PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")
GATED = 'printf r > "/dev/fd/$2"; cat "/dev/fd/$1" > /dev/null; exec "$3" hook prompt < "$4"'


def ok(cond):
    if not cond:
        raise AssertionError("check failed")


def eq(a, b):
    if a != b:
        raise AssertionError("check failed")


def stamp(second):
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


def content_hash(fields, hold=0, rev=1):
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def _items(v):
    return json.loads(v) if isinstance(v, str) else v


def _connect(db):
    con = sqlite3.connect(db, timeout=10)
    con.create_function("blen", 1, lambda s: None if s is None else len(s.encode("utf-8")))
    return con


class Ctx:
    def __enter__(self):
        self.bin = os.environ.get("PA_BIN", "")
        ok(self.bin and os.path.isfile(self.bin))
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-f9-"))
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        for d in (self.claude, self.fake_home, self.work):
            os.makedirs(d)
        self.feeds = 0
        self.children = []
        return self

    def __exit__(self, *exc):
        for ch in getattr(self, "children", []):
            try:
                if ch.poll() is None:
                    ch.kill()
                ch.communicate()
            except Exception:
                pass
        if getattr(self, "t", None):
            shutil.rmtree(self.t, True)
        return False

    # ---- running ------------------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {"PATH": os.environ.get("PATH", ""), "PA_HOME": self.home, "PA_CLAUDE_HOME": self.claude,
             "HOME": self.fake_home, "PA_NOW": now, "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1",
             "PA_EMBED_URL": "http://127.0.0.1:9", "GIT_CONFIG_GLOBAL": "/dev/null",
             "GIT_CONFIG_NOSYSTEM": "1"}
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, **extra):
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=30)
        return p.returncode, p.stdout, p.stderr

    # ---- store access -------------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self, root):
        return os.path.join(self.home, "stores", project_key(root) + ".db")

    def rows(self, db, sql, args=()):
        con = _connect(db)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def execute(self, db, sql, args=()):
        con = _connect(db)
        try:
            con.execute(sql, args)
            con.commit()
        finally:
            con.close()

    def events(self, ev=None):
        path = os.path.join(self.home, "logs", "events.jsonl")
        out = []
        if os.path.exists(path):
            with open(path, encoding="utf-8") as f:
                for line in f:
                    if line.strip():
                        out.append(json.loads(line))
        return [e for e in out if ev is None or e.get("ev") == ev]

    def prompt_hook_lines(self):
        return [e for e in self.events("hook") if e.get("event") == "prompt"]

    def receipt_spool_writes(self):
        return len([e for e in self.events("spool_write") if e.get("type") == "receipt"])

    # ---- fixtures -----------------------------------------------------------
    def live(self):
        os.makedirs(self.home, exist_ok=True)
        os.chmod(self.home, 0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        eq(code, 0)

    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=30)
        return root

    def seed_entry(self, db, entry_id, project_id, num, text, **cols):
        row = {"id": entry_id, "project_id": project_id, "num": num, "kind": "rule", "text": text,
               "why": "seeded", "tokens": "seed", "neg": 0, "priority": "important", "status": "active",
               "hold": 0, "trust": "imported", "origin": "migration", "created_at": NOW_MS,
               "changed_at": NOW_MS, "changed_chain": "migration", "content_hash": "0" * 64}
        row.update(cols)
        keys = list(row)
        self.execute(db, "INSERT INTO entries (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def seed_project(self, root, prefix, project_id=2):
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
        con = _connect(db)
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

    def entry(self, db, num, text, changed):
        """A new important rule of another chat. Returns its line of the block."""
        why = "reason %d" % num
        self.seed_entry(db, "LH-D%d" % num, 2, num, text, why=why, created_at=changed, changed_at=changed,
                        changed_chain="other-chain",
                        content_hash=content_hash(("rule", text, why, "important", "active")))
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)

    def revise(self, db, num, text, changed):
        why = "reason %d" % num
        self.execute(db, "UPDATE entries SET text = ?, content_hash = ?, changed_at = ? WHERE id = ?",
                     (text, content_hash(("rule", text, why, "important", "active")), changed, "LH-D%d" % num))
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)

    def transcript(self, sid, records, slug="-r"):
        folder = os.path.join(self.claude, "projects", slug)
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, sid + ".jsonl")
        with open(path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(r) + "\n")
        return path

    def typed_record(self, sid, cwd, text, prompt_id, ts):
        return {"type": "user", "uuid": "u-" + prompt_id, "parentUuid": None, "sessionId": sid, "timestamp": ts,
                "cwd": cwd, "promptId": prompt_id, "entrypoint": "cli", "promptSource": "typed",
                "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}

    def chat(self, sid, root, second):
        """A live chat whose start block was printed at the time `second`. Returns its transcript path."""
        path = self.transcript(sid, [self.typed_record(sid, root, "hello there", "start-" + sid,
                                                       NOW_MS)])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=root, stdin=stdin, now=stamp(second) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        eq(code, 0)
        ok(out)
        return path

    def fixture(self):
        """Live mode, project LH with one old entry, and one chat (SID) with its start block at 10:01:00."""
        self.live()
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        self.entry(db, 1, "Run the linter before each commit", "2026-12-02T09:00:00.000Z")
        path = self.chat(SID, root, 60)
        return root, db, path

    def stdin_of(self, sid, root, path, prompt_id, second):
        text = "carry on with %s" % prompt_id
        self.transcript(sid, [self.typed_record(sid, root, text, prompt_id, stamp(second) + ".000Z")])
        return json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                           "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id})

    def hook(self, sid, root, path, prompt_id, second):
        return self.pa("hook", "prompt", cwd=root, stdin=self.stdin_of(sid, root, path, prompt_id, second),
                       now=stamp(second) + "Z", CLAUDE_CODE_ENTRYPOINT="cli")[:2]

    def race(self, root, jobs, second):
        """jobs: [(sid, transcript path, prompt id)]. Starts them together. Returns [(exit code, stdout)]."""
        env = self.env(stamp(second) + "Z", CLAUDE_CODE_ENTRYPOINT="cli")
        gate_r, gate_w = os.pipe()
        ready_r, ready_w = os.pipe()
        mine = [gate_w, ready_r]
        try:
            kids = []
            for sid, path, prompt_id in jobs:
                self.feeds += 1
                feed = os.path.join(self.t, "stdin-%d.json" % self.feeds)
                with open(feed, "w", encoding="utf-8") as f:
                    f.write(self.stdin_of(sid, root, path, prompt_id, second))
                child = subprocess.Popen(["/bin/sh", "-c", GATED, "sh", str(gate_r), str(ready_w), self.bin, feed],
                                         cwd=root, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                         stderr=subprocess.PIPE, pass_fds=(gate_r, ready_w))
                self.children.append(child)
                kids.append(child)
            os.close(gate_r)
            os.close(ready_w)
            gate_r = ready_w = None
            got, deadline = 0, time.time() + 30
            while got < len(kids):
                left = deadline - time.time()
                ok(left > 0)
                if not select.select([ready_r], [], [], left)[0]:
                    ok(False)
                data = os.read(ready_r, len(kids) - got)
                ok(data)
                got += len(data)
            os.close(gate_w)
            mine.remove(gate_w)
            done = []
            for child in kids:
                out, _ = child.communicate(timeout=30)
                done.append((child.returncode, out.decode("utf-8")))
            return done
        finally:
            for fd in [gate_r, ready_w] + mine:
                if fd is not None:
                    try:
                        os.close(fd)
                    except OSError:
                        pass

    # ---- reading results ----------------------------------------------------
    def blocks(self, done):
        """The additionalContext of each printed block. Every hook exits 0; other stdout is 0 bytes."""
        found = []
        for code, out in done:
            eq(code, 0)
            if out == "":
                continue
            obj = json.loads(out)
            ok(isinstance(obj, dict) and list(obj) == ["hookSpecificOutput"])
            inner = obj["hookSpecificOutput"]
            eq(sorted(inner), ["additionalContext", "hookEventName"])
            eq(inner["hookEventName"], "UserPromptSubmit")
            found.append(inner["additionalContext"])
        return found

    def spool_files(self):
        folder = os.path.join(self.home, "spool")
        if not os.path.isdir(folder):
            return []
        return sorted(n for n in os.listdir(folder) if n.endswith(".json") and os.path.isfile(os.path.join(folder, n)))

    def spooled_receipts(self):
        found = []
        folder = os.path.join(self.home, "spool")
        for name in self.spool_files():
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                found += [r["payload"] for r in json.load(f) if r["type"] == "receipt"]
        return found

    def receipts_of(self, item):
        rows = self.rows(self.common_db(), "SELECT marker, chain, cycle, items FROM receipts WHERE hook = 'prompt'")
        rows += [p for p in self.spooled_receipts() if p["hook"] == "prompt"]
        return [r for r in rows if item in [i[0] for i in _items(r["items"])]]

    def deliveries_of(self, item):
        rows = self.rows(self.common_db(),
                         "SELECT chain, cycle, form, hook, content_hash FROM deliveries WHERE item = ?", (item,))
        for p in self.spooled_receipts():
            for d in p["deliveries"]:
                if d["item"] == item:
                    rows.append({k: d.get(k) for k in ("chain", "cycle", "form", "hook", "content_hash")})
        return rows


def plain(rows):
    """Delivery rows without the content hash."""
    return [{k: r[k] for k in ("chain", "cycle", "form", "hook")} for r in rows]
