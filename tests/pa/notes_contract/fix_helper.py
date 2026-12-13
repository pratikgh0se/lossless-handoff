"""Shared fixtures for the hidden tests of the S1 notes fix."""
import datetime
import glob
import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import tempfile
import unittest
import uuid

SLUG = "-fixture-proj"
# The live chat message. It holds a hard word, so a rule that quotes it is critical.
CRIT_WORDS = "never commit the generated fixtures to git"
CRIT_TEXT = "Never commit the generated fixtures to git"
# The [critical, flag] example of the harness rules.
FLAG_WORDS = "we must not skip it"
FLAG_TEXT = "Run the smoke test before each release"
WHY = "it broke a release once"
MISS_QUOTE = "zzqx wobble frimble absent"


class World:
    """One temp folder T with a git project and the pa environment."""

    def __init__(self, projects_is_link=False):
        self.t = os.path.realpath(tempfile.mkdtemp())
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.projects = os.path.join(self.claude, "projects")
        self.root = os.path.join(self.t, "proj")
        self.outside = os.path.join(self.t, "outside")
        for d in (self.claude, self.root, self.outside, os.path.join(self.t, "home")):
            os.makedirs(d, exist_ok=True)
        if projects_is_link:
            real = os.path.join(self.t, "realprojects")
            os.makedirs(real)
            os.symlink(real, self.projects)
        else:
            os.makedirs(self.projects)
        os.makedirs(os.path.join(self.projects, SLUG), exist_ok=True)
        self.clock = datetime.datetime(2026, 12, 2, 10, 0, 0)
        subprocess.run(["git", "init", "-q", self.root], env=self.env(), check=True,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)

    def close(self):
        shutil.rmtree(self.t, ignore_errors=True)

    # ---- time and environment
    def tick(self, seconds=2):
        self.clock += datetime.timedelta(seconds=seconds)
        return self.clock

    def stamp(self):
        return self.clock.strftime("%Y-%m-%dT%H:%M:%S.000Z")

    def env(self, extra=None):
        e = {
            "PA_HOME": self.home,
            "PA_CLAUDE_HOME": self.claude,
            "HOME": os.path.join(self.t, "home"),
            "PA_NOW": self.clock.strftime("%Y-%m-%dT%H:%M:%SZ"),
            "PA_NO_SPAWN": "1",
            "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_CONFIG_NOSYSTEM": "1",
            "PATH": os.environ.get("PATH", ""),
        }
        e.update(extra or {})
        return e

    def pa(self, args, extra=None, stdin=None):
        binary = os.environ.get("PA_BIN")
        if not binary:
            raise AssertionError("no binary")
        return subprocess.run([os.path.abspath(binary)] + list(args), env=self.env(extra), cwd=self.root,
                              input=(stdin or "").encode("utf-8"), stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, timeout=30)

    # ---- transcripts
    def transcript(self, sid, slug=SLUG):
        return os.path.join(self.projects, slug, sid + ".jsonl")

    @staticmethod
    def append(path, record):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "a", encoding="utf-8") as f:
            f.write(json.dumps(record) + "\n")

    def record(self, sid, rtype, content, **extra):
        rec = {"type": rtype, "uuid": str(uuid.uuid4()), "parentUuid": None, "sessionId": sid,
               "timestamp": self.stamp(), "cwd": self.root,
               "message": {"role": rtype, "content": content}}
        rec.update(extra)
        return rec

    def typed_record(self, sid, words, prompt_id):
        return self.record(sid, "user", words, promptId=prompt_id, entrypoint="cli",
                           promptSource="typed", origin={"kind": "human"})

    def hook_prompt(self, sid, words, prompt_id, transcript):
        data = {"session_id": sid, "transcript_path": transcript, "cwd": self.root,
                "hook_event_name": "UserPromptSubmit", "prompt": words, "prompt_id": prompt_id}
        return self.pa(["hook", "prompt"], {"CLAUDE_CODE_ENTRYPOINT": "cli"}, json.dumps(data))

    def typed(self, sid, words, hook=True, record_file=None):
        """A typed owner message: its record, and by default its prompt hook."""
        self.tick()
        prompt_id = "p-" + uuid.uuid4().hex
        inside = self.transcript(sid)
        self.append(record_file or inside, self.typed_record(sid, words, prompt_id))
        if hook:
            run = self.hook_prompt(sid, words, prompt_id, inside)
            assert run.returncode == 0, "hook prompt"
        return prompt_id

    def live_chat(self, words=CRIT_WORDS):
        sid = str(uuid.uuid4())
        self.typed(sid, words)
        row = self.session(sid)
        assert row is not None and row["interactive"] == 1 and row["last_hook_at"], "live chat fixture"
        return sid

    def tool_use(self, sid, tool_use_id, name, tool_input, path=None):
        self.tick()
        block = {"type": "tool_use", "id": tool_use_id, "name": name, "input": tool_input}
        self.append(path or self.transcript(sid), self.record(sid, "assistant", [block]))

    def tool_result(self, sid, tool_use_id, tool_use_result, path=None):
        self.tick()
        block = {"type": "tool_result", "tool_use_id": tool_use_id, "is_error": False, "content": "ok"}
        self.append(path or self.transcript(sid),
                    self.record(sid, "user", [block], toolUseResult=tool_use_result))

    def say(self, sid, text, path=None):
        self.tick()
        self.append(path or self.transcript(sid),
                    self.record(sid, "assistant", [{"type": "text", "text": text}]))

    def post_tool(self, sid, tool_use_id, tool_input, response):
        data = {"session_id": sid, "transcript_path": self.transcript(sid), "cwd": self.root,
                "hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion",
                "tool_use_id": tool_use_id, "tool_input": tool_input,
                "tool_response": {"questions": response["questions"], "answers": response["answers"]}}
        run = self.pa(["hook", "post-tool"], {"CLAUDE_CODE_ENTRYPOINT": "cli"}, json.dumps(data))
        assert run.returncode == 0, "hook post-tool"

    def popup(self, sid, tool_input, answer, hook=True, path=None):
        """A real pop-up: tool use, result and (by default) the post-tool hook. Returns the tool use id."""
        tid = new_tool_id()
        self.tool_use(sid, tid, "AskUserQuestion", tool_input, path=path)
        response = popup_result(tool_input, answer)
        self.tool_result(sid, tid, response, path=path)
        if hook:
            self.post_tool(sid, tid, tool_input, response)
        return tid

    # ---- commands
    def save(self, sid, quote, text, why=WHY, kind="rule"):
        self.tick()
        run = self.pa(["save", "--kind", kind, "--text", text, "--why", why, "--quote", quote],
                      {"CLAUDE_CODE_SESSION_ID": sid})
        return run.returncode, parse(run)

    def miss(self, sid):
        """A save whose quote is in no owner input: it runs the scan."""
        code, out = self.save(sid, MISS_QUOTE, "Prefer tabs in makefiles")
        assert code == 1 and out.get("reason") == "quote_not_found", "miss save"

    def ask(self, ref):
        run = self.pa(["ask", ref])
        assert run.returncode == 0, "ask"
        return parse(run)

    def answer(self, sid, ref, choice, quote):
        self.tick()
        run = self.pa(["answer", ref, "--choice", choice, "--quote", quote],
                      {"CLAUDE_CODE_SESSION_ID": sid})
        return run.returncode, parse(run)

    # ---- store
    def common(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self):
        key = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(self.root))[:40]
        key += "-" + hashlib.sha1(self.root.encode("utf-8")).hexdigest()[:8]
        return os.path.join(self.home, "stores", key + ".db")

    @staticmethod
    def query(db, sql, args=()):
        if not os.path.exists(db):
            return []
        con = sqlite3.connect(db, timeout=10)
        try:
            con.row_factory = sqlite3.Row
            rows = [dict(r) for r in con.execute(sql, args).fetchall()]
            con.commit()
            return rows
        finally:
            con.close()

    def session(self, sid):
        rows = self.query(self.common(), "SELECT * FROM sessions WHERE sid=?", (sid,))
        return rows[0] if rows else None

    def set_session(self, sid, column, value):
        assert column in ("transcript", "interactive")
        self.query(self.common(), "UPDATE sessions SET %s=? WHERE sid=?" % column, (value, sid))

    def inputs(self):
        return self.query(self.common(), "SELECT * FROM owner_inputs ORDER BY source_id")

    def popup_inputs(self):
        return [r for r in self.inputs() if r["kind"] == "popup"]

    def input_row(self, source_id):
        rows = [r for r in self.inputs() if r["source_id"] == source_id]
        return rows[0] if rows else None

    def cursors(self):
        return self.query(self.common(), "SELECT * FROM scan_cursors")

    def scanned_to_end(self, path):
        size = os.path.getsize(path)
        return any(os.path.realpath(c["path"]) == os.path.realpath(path) and c["off"] == size
                   for c in self.cursors())

    def all_entries(self):
        out = []
        for db in glob.glob(os.path.join(glob.escape(self.home), "stores", "*.db")):
            out += self.query(db, "SELECT * FROM entries ORDER BY id")
        return out

    def table(self, name, db=None):
        return self.query(db or self.project_db(), "SELECT * FROM %s ORDER BY rowid" % name)

    def consumed(self):
        return self.table("consumed", self.common())

    def snapshot(self):
        return (self.table("entries"), self.table("sources"), self.table("questions"), self.consumed())

    # ---- logs
    def log_bytes(self):
        data = b""
        for base, _, names in os.walk(os.path.join(self.home, "logs")):
            for n in names:
                with open(os.path.join(base, n), "rb") as f:
                    data += f.read()
        return data

    def events(self, ev=None):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, "rb") as f:
            lines = f.read().decode("utf-8").split("\n")
        out = [json.loads(line) for line in lines if line]
        assert all(isinstance(e, dict) for e in out), "log line form"
        return [e for e in out if ev is None or e.get("ev") == ev]


def parse(run):
    try:
        out = json.loads(run.stdout.decode("utf-8"))
    except ValueError:
        raise AssertionError("stdout is not one JSON value")
    assert isinstance(out, dict), "stdout is not a JSON object"
    return out


def new_tool_id():
    return "toolu_" + uuid.uuid4().hex[:20]


def plain_popup(question="Which colour should the banner have?"):
    return {"questions": [{"question": question, "header": "Banner", "multiSelect": False,
                           "options": [{"label": "Blue", "description": ""},
                                       {"label": "Green", "description": ""}]}]}


def popup_result(tool_input, answer):
    question = tool_input["questions"][0]["question"]
    return {"questions": tool_input["questions"], "answers": {question: answer}, "annotations": {}}


class Case(unittest.TestCase):
    def world(self, **kw):
        w = World(**kw)
        self.addCleanup(w.close)
        return w
