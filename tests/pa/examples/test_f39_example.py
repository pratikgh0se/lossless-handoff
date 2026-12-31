"""Example test of f39-late-questions (contract clauses F39-A, F39-F, F39-G, F39-I, F39-J, F39-M, F39-N).

1. `pa nightly --no-backup` makes the question of a held distiller entry that has none: one pending
   `questions` row with `chain` NULL, the text and options of LLD 4.10, one `question` log line, and an
   unchanged entry row. A second run adds none. The run logs no `nightly_part_skipped` line for the part
   `deferred_questions`.
2. A question that a distill job makes has `chain` NULL. A question of `pa save` keeps the chain of the
   caller.

The binary before this work makes no question in `pa nightly` and writes the chain of the session into a
distiller question.

This file also holds `F39Case`, the helper class of the tests of this work.
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-f39-0001"
SID2 = "sess-f39-0002"
# One owner message. Its three sentences are the quotes of the fixtures of contract ruling B3.
OWNER = ("always run the smoke test before each release. never run the smoke test on a friday release. "
         "never skip the changelog")
NIGHT = "2026-12-03T03:30:00Z"       # the clock of a nightly run

# The stub of $PA_CLAUDE_BIN (LLD J.3). Call k answers with item k of plan.json next to the stub
# (default: an empty result) and adds one line to calls.jsonl.
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:]}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": step.get("result", ""),
                  "num_turns": 1, "total_cost_usd": 0.0049,
                  "usage": {"input_tokens": 2, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
                            "output_tokens": 1}}))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    base = datetime.datetime(2026, 12, 2, 10, 0, 0) + datetime.timedelta(seconds=seconds)
    return base.strftime("%Y-%m-%dT%H:%M:%SZ")


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def within(value, now):
    # A stored time (contract ruling B2): the PA_NOW of the run to PA_NOW + 300 s.
    start = datetime.datetime.strptime(now, "%Y-%m-%dT%H:%M:%SZ")
    return value is not None and start <= stamp(value) <= start + datetime.timedelta(seconds=300)


def line(kind, text, why="", quote="", seg="", priority="normal", scope="project"):
    # One result line of LLD 7.5.
    return json.dumps({"kind": kind, "text": text, "why": why, "quote": quote, "seg": seg, "priority": priority,
                       "scope": scope})


class F39Case(PaCase):
    # Harness rules of contract section 2: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
    # PA_NO_LAUNCHD=1, PA_TZ=UTC, the stub as $PA_CLAUDE_BIN and a trap named as the real model CLI on PATH.

    def setUp(self):
        super().setUp()
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "bin")
        os.makedirs(self.stub_dir)
        os.makedirs(self.trap_dir)
        self.stub = os.path.join(self.stub_dir, "model-cli")
        for path, text in ((self.stub, STUB % {"python": sys.executable}),
                           (os.path.join(self.trap_dir, "claude"), TRAP)):
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            os.chmod(path, 0o755)
        self.paths = {}
        self.uid = 0
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    def env(self, now=NOW, **extra):
        e = super().env(now)
        e.update({"PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_CLAUDE_BIN": self.stub,
                  "PATH": self.trap_dir + os.pathsep + e["PATH"]})
        e.update(extra)
        return e

    # ---- chats ------------------------------------------------------------------
    def live(self):
        # Mode live: the test writes config.json before the first pa run.
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump({"mode": "live"}, f)
        os.chmod(path, 0o600)
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def chat(self, sid=SID, text=OWNER, name="lossless-handoff"):
        # An interactive session in a git project: one typed owner record and its prompt hook.
        # Returns the root of the project. A setup hook call is checked for its exit code only.
        root = os.path.join(self.t, "roots", name)
        if not os.path.isdir(root):
            root = self.git_root(name)
        self.say(sid, root, text, now=NOW)
        return root

    def say(self, sid, root, text, now):
        # The owner types `text` at the clock `now`: the transcript record and its prompt hook.
        self.uid += 1
        prompt_id = "p%d-%s" % (self.uid, sid)
        record = self.typed_record(sid, root, text, prompt_id, uuid="u%d" % self.uid, ts=now[:-1] + ".000Z")
        self.paths[sid] = self.transcript(sid, [record])
        self.assertEqual(self.hook_prompt(sid, root, self.paths[sid], text, prompt_id, now=now)[0], 0)

    def shows(self, sid, root, text, now):
        # The model writes `text` (a question with its tag) into the chat.
        self.uid += 1
        self.transcript(sid, [{"type": "assistant", "uuid": "a%d" % self.uid, "parentUuid": None,
                               "sessionId": sid, "timestamp": now[:-1] + ".000Z", "cwd": root,
                               "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}])

    def project_id(self, sid=SID):
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
        self.assertEqual(len(rows), 1)
        return rows[0]["project_id"]

    # ---- entries (contract ruling B3) ------------------------------------------
    def save(self, root, *args, sid=SID, now=NOW):
        code, res = self.pa_json("save", *args, cwd=root, now=now, CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual(code, 0)
        return res

    def db_of(self, entry_id, root):
        return self.common_db() if entry_id.startswith("ALL-") else self.project_db(root)

    def as_distiller(self, root, entry_id, drop_question=True, **cols):
        # Make a `pa save` entry a distiller entry: the columns that a distiller line gets, then `cols`.
        db = self.db_of(entry_id, root)
        cols = dict({"origin": "distiller", "changed_chain": "distiller"}, **cols)
        self.execute(db, "UPDATE entries SET %s WHERE id = ?" % ", ".join(k + " = ?" for k in cols),
                     list(cols.values()) + [entry_id])
        if drop_question:
            self.execute(db, "DELETE FROM questions WHERE entry_id = ?", (entry_id,))

    def held(self, root, text, created=NOW_MS, priority="normal", sid=SID, **cols):
        # A held distiller task with no quote and no question. Returns its id. `sid` is a chat of `root`.
        res = self.save(root, "--kind", "task", "--text", text, "--why", "The owner asked for it", sid=sid)
        self.assertEqual((res["status"], res["hold"]), ("proposed", 0))
        self.as_distiller(root, res["id"], hold=1, priority=priority, created_at=created, **cols)
        return res["id"]

    def pending(self, root, text, created=NOW_MS, sid=SID):
        # A distiller task with a pending question (it counts in the limit of clause F39-C). Returns its id.
        res = self.save(root, "--kind", "task", "--text", text, "--why", "The owner asked for it",
                        "--priority", "critical", sid=sid)
        self.assertEqual((res["status"], res["hold"], res["ask"]["reasons"]), ("proposed", 1, ["critical"]))
        self.as_distiller(root, res["id"], drop_question=False, created_at=created)
        return res["id"]

    def entry(self, root, entry_id):
        rows = self.rows(self.db_of(entry_id, root), "SELECT * FROM entries WHERE id = ?", (entry_id,))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def questions(self, root, entry_id, status="pending"):
        return self.rows(self.db_of(entry_id, root),
                         "SELECT * FROM questions WHERE entry_id = ? AND status = ? ORDER BY id", (entry_id, status))

    # ---- runs --------------------------------------------------------------------
    def nightly(self, now=NIGHT):
        code, out, _ = self.pa("nightly", "--no-backup", now=now)
        self.assertEqual((code, out), (0, ""))

    def skipped(self):
        return [e.get("part") for e in self.events("nightly_part_skipped")]

    def distill(self, sid, root, *lines):
        # One distill job of the session whose only model call answers with `lines` (LLD 7.5).
        self.uid += 1
        notes = [{"type": "assistant", "uuid": "n%d-%d" % (self.uid, i), "parentUuid": None, "sessionId": sid,
                  "timestamp": NOW_MS, "cwd": root,
                  "message": {"role": "assistant", "content": [{"type": "text", "text": "note %d " % i + "x" * 200}]}}
                 for i in range(6)]           # a window of more than 1,000 bytes
        self.transcript(sid, notes)
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump([{"result": "\n".join(lines)}], f)
        row = {"id": "01%024d" % self.uid, "type": "distill", "project_id": self.project_id(sid), "sid": sid,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": NOW_MS}
        keys = list(row)
        self.execute(self.common_db(), "INSERT INTO jobs (%s) VALUES (%s)"
                     % (",".join(keys), ",".join("?" * len(keys))), [row[k] for k in keys])
        code, out, _ = self.pa("job", "run", "--drain", now=at(30))
        self.assertEqual((code, out), (0, ""))
        rows = self.rows(self.common_db(), "SELECT status FROM jobs WHERE id = ?", (row["id"],))
        self.assertEqual(rows, [{"status": "done"}])

    def typed_answer(self, sid, root, question, words, choice, minute=1):
        # Contract clause F39-L: the chat shows the question text, the owner types `words`, and the chat
        # runs `pa answer`. Returns (exit code, result object). The clock is NIGHT + `minute` minutes.
        t = [(datetime.datetime(2026, 12, 3, 3, 30) + datetime.timedelta(minutes=minute, seconds=s))
             .strftime("%Y-%m-%dT%H:%M:%SZ") for s in (0, 10, 20)]
        self.shows(sid, root, question["text"], t[0])
        self.say(sid, root, words, t[1])
        return self.pa_json("answer", question["tag"], "--choice", choice, "--quote", words, cwd=root, now=t[2],
                            CLAUDE_CODE_SESSION_ID=sid)


class F39Example(F39Case):
    def test_f39_nightly_asks_for_a_held_distiller_entry(self):
        self.live()
        root = self.chat()
        held = self.held(root, "Write the alpha runbook", priority="critical")
        before = self.entry(root, held)
        self.assertEqual((before["origin"], before["status"], before["hold"]), ("distiller", "proposed", 1))
        self.assertEqual(self.questions(root, held), [])

        self.nightly()
        found = self.questions(root, held)
        self.assertEqual(len(found), 1)                 # the binary before this work makes no question
        q = found[0]
        self.assertIsNone(q["chain"])
        self.assertIsNone(q["conflict_id"])
        self.assertEqual(json.loads(q["reasons"]), ["critical"])
        self.assertEqual(json.loads(q["options"]), ["Save as critical", "Save as important", "Do not save"])
        self.assertEqual(q["strict"], 1)
        self.assertRegex(q["tag"], r"^[0-9a-f]{8}$")
        self.assertEqual(q["text"], 'Save %s as critical? It goes into the Plot Armor section of CLAUDE.local.md for every '
                                    'chat of lossless-handoff. "Write the alpha runbook" (why: The owner asked for it; '
                                    'quote: "none") [q:%s]' % (held, q["tag"]))
        self.assertTrue(within(q["asked_at"], NIGHT))
        self.assertEqual(self.entry(root, held), before)          # the entry row does not change
        lines = [e for e in self.events("question") if e.get("question_id") == q["id"]]
        self.assertEqual([(e.get("entry_id"), e.get("reasons"), e.get("project")) for e in lines],
                         [(held, ["critical"], "LH")])
        self.assertNotIn("deferred_questions", self.skipped())
        self.assertTrue(self.skipped())                           # another part is still skipped

        self.nightly(now="2026-12-03T03:31:00Z")                  # a second run adds none
        self.assertEqual(self.questions(root, held), found)
        self.assertEqual(self.questions(root, held, status="answered") + self.questions(root, held, status="moot"), [])

    def test_f39_question_of_a_distiller_line_has_no_chain(self):
        self.live()
        root = self.chat()
        self.distill(SID, root, line("task", "Write the bravo runbook", priority="critical"))
        rows = self.rows(self.project_db(root), "SELECT id, origin, hold FROM entries WHERE text = ?",
                         ("Write the bravo runbook",))
        self.assertEqual([(r["origin"], r["hold"]) for r in rows], [("distiller", 1)])
        found = self.questions(root, rows[0]["id"])
        self.assertEqual(len(found), 1)
        self.assertIsNone(found[0]["chain"])            # the binary before this work writes the chain of the session

        saved = self.save(root, "--kind", "task", "--text", "Write the charlie runbook", "--priority", "critical")
        asked = self.questions(root, saved["id"])
        self.assertEqual([q["chain"] for q in asked], [SID])       # a `pa save` question keeps the caller's chain


if __name__ == "__main__":
    unittest.main()
