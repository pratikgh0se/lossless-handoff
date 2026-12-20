"""Shared setup of the hidden tests of f28-guard-pins. Python 3 standard library only.

The binary under test is the file that env PA_BIN names. No test builds it.
"""
import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import tempfile
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"
LATER = "2026-12-02T11:00:00Z"
LATER_MS = "2026-12-02T11:00:00.000Z"
LATEST = "2026-12-02T12:00:00Z"
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")
PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")

# One line per G1 form (J.6) and one line with no tag.
LEDGER_LINES = (
    '- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"\n'
    "- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken\n"
    "- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken\n"
    "- D4 [2026-11-06] RESOLVED [2026-11-07]: fix the build | was: fixed in PR 12\n"
    "- D5 [2026-11-08] [task] write the README\n"
    "- D6 [2026-11-09] keep the changelog short\n"
)


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def content_hash(kind, text, why, priority, status, hold=0, rev=1):
    return sha256(("%s|%s|%s|%s|%s|%d|%d" % (kind, text, why, priority, status, hold, rev)).encode("utf-8"))


def read(path):
    with open(path, "rb") as f:
        return f.read()


def write(path, data):
    with open(path, "wb") as f:
        f.write(data)


def ledger_text(root, *lines):
    return "# Project decisions: %s\n%s\n" % (root, "\n".join(lines))


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def old_settings():
    return {"permissions": {"allow": ["Bash(ls:*)"]}, "model": "opus",
            "hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [
                {"type": "command", "command": "/usr/local/bin/dcg", "timeout": 5}]}]}}


def canonical(obj):
    return (json.dumps(obj, indent=2, ensure_ascii=False) + "\n").encode("utf-8")


class Case(unittest.TestCase):
    def setUp(self):
        pa = os.environ.get("PA_BIN", "")
        if not (pa and os.path.isfile(pa)):
            self.fail("PA_BIN")
        self.bin = os.path.realpath(pa)
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-f28-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        self.bin_dir = os.path.join(self.t, "bin")
        self.calls = os.path.join(self.t, "calls")
        self.outside = os.path.join(self.t, "outside")
        for d in (self.claude, self.fake_home, self.work, self.bin_dir, self.calls, self.outside):
            os.makedirs(d)
        self.stub("claude", 'echo "2.1.326 (Claude Code)"')
        for name in STUBS:
            self.stub(name, "exit 0")
        self.state = os.path.join(self.fake_home, ".local", "state", "claude-handoffs")
        self.settings = os.path.join(self.claude, "settings.json")
        self.command = os.path.join(self.claude, "commands", "pa.md")
        self.record = os.path.join(self.home, "install.json")
        self.backups = os.path.join(self.home, "backups")
        self.stores = os.path.join(self.home, "stores")
        self.watch = []

    # ---- running ---------------------------------------------------------------
    def stub(self, name, body):
        path = os.path.join(self.bin_dir, name)
        write(path, ('#!/bin/sh\necho "$@" >> "%s/%s"\n%s\n' % (self.calls, name, body)).encode("utf-8"))
        os.chmod(path, 0o755)

    def env(self, now=NOW, **extra):
        e = {
            "PATH": self.bin_dir + ":" + os.environ.get("PATH", ""),
            "PA_HOME": self.home, "PA_CLAUDE_HOME": self.claude, "HOME": self.fake_home,
            "PA_NOW": now, "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1",
            "PA_CLAUDE_BIN": os.path.join(self.bin_dir, "claude"),
            "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
        }
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, **extra):
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=30)
        return p.returncode, p.stdout, p.stderr

    def pj(self, *args, **kw):
        code, out, _ = self.pa(*args, **kw)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout is not one JSON value")

    def assert_no_stub_ran(self):
        for name in STUBS:
            self.assertFalse(os.path.exists(os.path.join(self.calls, name)), name)
        self.assertFalse(os.path.exists(os.path.join(self.fake_home, "Library")))

    # ---- store access ----------------------------------------------------------
    def common_db(self):
        return os.path.join(self.stores, "common.db")

    def project_db(self, root):
        return os.path.join(self.stores, project_key(root) + ".db")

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

    def events(self, ev):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        out = []
        with open(path, encoding="utf-8") as f:
            for line in f:
                if line.strip():
                    out.append(json.loads(line))
        return [e for e in out if e.get("ev") == ev]

    def latch(self):
        return self.rows(self.common_db(), "SELECT v FROM meta WHERE k = 'migrate_done'")

    def seed_entry(self, db, entry_id, project_id, num, text, kind="rule", status="active"):
        row = {"id": entry_id, "project_id": project_id, "num": num, "kind": kind, "text": text,
               "why": "seeded", "tokens": "seed", "neg": 0, "priority": "important", "status": status,
               "hold": 0, "trust": "imported", "origin": "migration", "created_at": NOW_MS,
               "changed_at": NOW_MS, "changed_chain": "migration", "content_hash": "0" * 64}
        keys = list(row)
        self.execute(db, "INSERT INTO entries (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def seed_project(self, root, prefix, project_id=2, with_entry=False):
        """Register a root in the common file and make its project file; run only when no pa process runs."""
        if not os.path.exists(self.common_db()):
            self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)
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
        if with_entry:
            self.seed_entry(db, "%s-D1" % prefix, project_id, 1, "an entry that is already in the store")
        return db

    # ---- dumps -----------------------------------------------------------------
    def tree(self, folder):
        out = {}
        if os.path.islink(folder):
            out["."] = "link:" + os.readlink(folder)
        for base, dirs, files in os.walk(folder):
            for name in sorted(dirs + files):
                path = os.path.join(base, name)
                rel = os.path.relpath(path, folder)
                if name.endswith((".db", "-wal", "-shm")):
                    continue
                if os.path.islink(path):
                    out[rel] = "link:" + os.readlink(path)
                elif os.path.isfile(path):
                    out[rel] = read(path)
        return out

    def row_dump(self):
        dump = {}
        if not os.path.isdir(self.stores):
            return dump
        for name in sorted(os.listdir(self.stores)):
            if not name.endswith(".db"):
                continue
            db = os.path.join(self.stores, name)
            tables = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                   "AND name NOT LIKE 'entries_fts%' AND name NOT LIKE 'sqlite_%'")]
            dump[name] = {t: sorted(repr(sorted(r.items())) for r in self.rows(db, "SELECT * FROM %s" % t))
                          for t in sorted(tables)}
        return dump

    def snapshot(self):
        """What a refusal must leave as it is (F28-R2). Logs and SQLite side files are left out."""
        home = self.tree(self.home)
        home.pop(os.path.join("logs", "events.jsonl"), None)
        names = sorted(n for n in os.listdir(self.stores) if n.endswith(".db")) if os.path.isdir(self.stores) else []
        return (self.tree(self.claude), home, [self.tree(w) for w in self.watch], names, self.row_dump())

    # ---- migrate fixtures --------------------------------------------------------
    def ledger(self, key, content, state=None):
        folder = os.path.join(state or self.state, "projects", key)
        os.makedirs(folder, exist_ok=True)
        write(os.path.join(folder, "decisions.md"), content.encode("utf-8"))

    def plan(self, *args):
        code, out, _ = self.pa("migrate", "plan", *args)
        self.assertEqual(code, 0)
        found = re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out)
        self.assertEqual(len(found), 1)
        return found[0]

    def plan_file(self):
        return os.path.join(self.home, "migrate", "plan.json")

    def forge_plan(self, key, **fields):
        """Change fields of one ledger object of plan.json; returns the SHA-256 of the new bytes."""
        plan = json.loads(read(self.plan_file()))
        hit = [l for l in plan["ledgers"] if l["key"] == key]
        self.assertEqual(len(hit), 1)
        hit[0].update(fields)
        write(self.plan_file(), (json.dumps(plan, indent=2) + "\n").encode("utf-8"))
        return sha256(read(self.plan_file()))

    def plan_ledger(self, key):
        plan = json.loads(read(self.plan_file()))
        return [l for l in plan["ledgers"] if l["key"] == key][0]

    def run_ok(self, *args, now=NOW):
        code, got = self.pj("migrate", "run", *args, now=now)
        self.assertEqual((code, got.get("status")), (0, "applied"))
        return got

    def first_run(self, now=NOW):
        self.ledger("r-key", ledger_text("/Users/o/r", "- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule"))
        return self.run_ok("--plan", self.plan(), now=now)

    def other_from(self, key, root, content=None):
        """A second ledger folder outside HOME and PA_HOME with one ledger."""
        folder = os.path.join(self.t, "other", "projects")
        os.makedirs(os.path.join(folder, key), exist_ok=True)
        text = content if content is not None else ledger_text(
            root, "- D1 [2026-11-01] [decision] use the blue theme | why: easier to read")
        write(os.path.join(folder, key, "decisions.md"), text.encode("utf-8"))
        return folder

    def refused(self, want, *args, now=LATER):
        """A migrate run that refuses with exactly `want`, writes nothing and no migrate log line."""
        before = (self.snapshot(), self.events("migrate"))
        code, got = self.pj("migrate", "run", *args, now=now)
        self.assertEqual((code, got), (1, want))
        self.assertEqual((self.snapshot(), self.events("migrate")), before)
        self.assert_no_stub_ran()

    def refused_reason(self, reason, *args, now=LATER):
        before = (self.snapshot(), self.events("migrate"))
        code, got = self.pj("migrate", "run", *args, now=now)
        self.assertEqual((code, got.get("status"), got.get("reason")), (1, "refused", reason))
        self.assertEqual((self.snapshot(), self.events("migrate")), before)

    # ---- chat fixtures ---------------------------------------------------------
    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=30)
        return root

    def typed_record(self, sid, cwd, text):
        return {"type": "user", "uuid": "u1", "parentUuid": None, "sessionId": sid, "timestamp": NOW_MS,
                "cwd": cwd, "promptId": "p1", "entrypoint": "cli", "promptSource": "typed",
                "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}

    def transcript(self, sid, cwd):
        folder = os.path.join(self.claude, "projects", "-r-" + sid)
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, sid + ".jsonl")
        write(path, (json.dumps(self.typed_record(sid, cwd, "hello there")) + "\n").encode("utf-8"))
        return path

    def hook_prompt(self, sid, root):
        path = self.transcript(sid, root)
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "UserPromptSubmit", "prompt": "hello there", "prompt_id": "p1"})
        return self.pa("hook", "prompt", cwd=root, stdin=stdin, now=NOW, CLAUDE_CODE_ENTRYPOINT="cli")

    def session_start(self, sid, root, now="2026-12-02T10:01:00Z"):
        path = self.transcript(sid, root)
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        return self.pa("hook", "session-start", cwd=root, stdin=stdin, now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def make_live(self):
        os.makedirs(self.home, mode=0o700)
        write(os.path.join(self.home, "config.json"), b'{"mode":"live"}')
        os.chmod(os.path.join(self.home, "config.json"), 0o600)

    # ---- install fixtures --------------------------------------------------------
    def install_fixture(self, link_settings=False):
        """Settings, one ledger, plan, run, then `pa install --capture` (all exit 0)."""
        self.old_bytes = canonical(old_settings())
        if link_settings:
            dot = os.path.join(self.t, "dot")
            os.makedirs(dot)
            self.dot_settings = os.path.join(dot, "settings.json")
            write(self.dot_settings, self.old_bytes)
            os.symlink(self.dot_settings, self.settings)
        else:
            write(self.settings, self.old_bytes)
        self.ledger("r-key", ledger_text("/Users/o/r", *LEDGER_LINES.strip().split("\n")))
        self.run_ok("--plan", self.plan())
        code, self.installed = self.pj("install", "--capture")
        self.assertEqual((code, self.installed.get("status")), (0, "applied"))
        self.honest = read(self.record)
        self.after_bytes = read(self.settings)
        self.watch = [self.outside]

    def forge(self, drop=(), **fields):
        rec = json.loads(self.honest)
        rec.update(fields)
        for k in drop:
            rec.pop(k, None)
        write(self.record, (json.dumps(rec, indent=2) + "\n").encode("utf-8"))

    def outside_file(self, name, data, folder=None):
        path = os.path.join(folder or self.outside, name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        write(path, data)
        return path

    def mismatch(self, fields, *args):
        """A uninstall that refuses install_record_mismatch with exactly `fields`, and changes no file."""
        before = (self.snapshot(), self.events("uninstall"))
        code, got = self.pj(*args, now=LATER)
        self.assertEqual((code, got), (1, {"status": "refused", "reason": "install_record_mismatch",
                                           "fields": fields}))
        self.assertEqual((self.snapshot(), self.events("uninstall")), before)
        self.assert_no_stub_ran()

    def mismatch_both(self, fields_plain, fields_backup=None):
        self.mismatch(fields_plain, "uninstall")
        self.mismatch(fields_backup if fields_backup is not None else fields_plain, "uninstall", "--from-backup")
