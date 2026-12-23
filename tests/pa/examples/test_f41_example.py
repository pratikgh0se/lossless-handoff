"""Example test of step 2 of f41-model-retry (contract clauses F41-A, F41-B, F41-D, F41-F, F41-I, F41-K).

1. The model gives no answer (empty stdout): the job goes back to `queued` with `not_before` 15 minutes
   after the call, its claim does not count in `attempts`, `jobs.result` holds `no_answer:1:<time>`, the
   session keeps `distill_off` and `distill_fails`, and the log has one `distill_retry` line and a
   `job_drain` line with `why` `no_answer`. A drain before `not_before` makes no call. A drain after it
   calls again; the model answers; the job ends `done` and `result` is NULL.
2. Two bad answers at the same offset (exit 3 with an envelope, then `is_error` true, both with output
   tokens) still skip the window, and the `distill_skip` line has `why` `bad_answer`.

The binary before this work ends the job of test 1 `failed`, and writes no `why` in the line of test 2.

This file also holds `F41Case`, the helper class of the tests of this work.
"""
import datetime
import json
import os
import re
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-f41-0001"
OWNER = "from this point run the smoke test before each release, please"

# The stub of $PA_CLAUDE_BIN (LLD J.3). Call k follows item k of plan.json next to the stub (default: the
# J.3 envelope with an empty result, exit 0) and adds one line to calls.jsonl.
#   raw: the exact stdout    exit: the exit code    is_error, result: fields of the envelope
#   usage: keys that replace keys of the usage object    sleep: seconds to wait before the answer
#   after: seconds to wait after the stdout is written and flushed (a timeout after an envelope)
STUB = r"""#!%(python)s
import json
import os
import sys
import time

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if step.get("sleep"):
    time.sleep(step["sleep"])
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    usage = {"input_tokens": 2, "cache_creation_input_tokens": 14195, "cache_read_input_tokens": 649,
             "output_tokens": 4107}
    usage.update(step.get("usage", {}))
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": usage}))
sys.stdout.flush()
if step.get("after"):
    time.sleep(step["after"])
sys.exit(step.get("exit", 0))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'

# The form of a stored time and of the count (contract ruling B3). Use fullmatch: `$` also matches before
# a line end at the end of the value.
TIME = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3}Z")
RESULT = re.compile(r"no_answer:([1-9][0-9]*):(" + TIME.pattern + ")")


def at(seconds):
    base = datetime.datetime(2026, 12, 2, 10, 0, 0) + datetime.timedelta(seconds=seconds)
    return base.strftime("%Y-%m-%dT%H:%M:%SZ")


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def between(value, now, after=0):
    # A stored time (contract ruling B2): PA_NOW + after to PA_NOW + after + 300 s.
    start = datetime.datetime.strptime(now, "%Y-%m-%dT%H:%M:%SZ") + datetime.timedelta(seconds=after)
    if not isinstance(value, str) or TIME.fullmatch(value) is None:
        return False
    return start <= stamp(value) <= start + datetime.timedelta(seconds=300)


def job_id(n):
    return "01%024d" % n


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class F41Case(PaCase):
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
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    def env(self, now=NOW, **extra):
        e = super().env(now)
        e.update({"PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_CLAUDE_BIN": self.stub,
                  "PATH": self.trap_dir + os.pathsep + e["PATH"]})
        e.update(extra)
        return e

    def live(self, **config):
        # Mode live: the test writes config.json before the first pa run.
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump(dict({"mode": "live"}, **config), f)
        os.chmod(path, 0o600)
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def session(self):
        # An interactive session in a git project: one typed owner record and its prompt hook.
        self.root = self.git_root("lossless-handoff")
        self.path = self.transcript(SID, [self.typed_record(SID, self.root, OWNER)])
        self.assertEqual(self.hook_prompt(SID, self.root, self.path, OWNER)[0], 0)
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (SID,))
        self.assertEqual(len(rows), 1)
        self.project_id = rows[0]["project_id"]

    def add(self, records):
        self.transcript(SID, records)

    def size(self):
        return os.path.getsize(self.path)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling B1).
        row = {"id": job_id(n), "type": "distill", "project_id": self.project_id, "sid": SID,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": NOW_MS}
        row.update(cols)
        keys = list(row)
        self.execute(self.common_db(), "INSERT INTO jobs (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])
        return row["id"]

    def job(self, n):
        rows = self.rows(self.common_db(), "SELECT * FROM jobs WHERE id = ?", (job_id(n),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def offsets(self):
        # distill_off (NULL reads as 0), distill_fail_off, distill_fails of the session.
        s = self.session_row()
        return s["distill_off"] or 0, s["distill_fail_off"], s["distill_fails"]

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def drains(self):
        return [(e.get("claimed"), e.get("why")) for e in self.events("job_drain")]

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]

    def count_of(self, n):
        # (n, time of the first no answer) of the waiting job n, from jobs.result (contract ruling B3).
        m = RESULT.fullmatch(self.job(n)["result"] or "")
        self.assertIsNotNone(m)
        return int(m.group(1)), m.group(2)


class F41Example(F41Case):
    def test_f41_no_answer_waits_and_the_next_try_ends_done(self):
        self.live()
        self.session()
        self.add(notes())
        self.plan({"raw": ""}, {})
        self.seed_job(1)
        self.drain(now=at(30))

        # F41-B: the job waits. Its claim does not count, its call does.
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["ended_at"]), ("queued", 0, 1, None))
        self.assertTrue(between(job["not_before"], at(30), after=900))
        count, first = self.count_of(1)
        self.assertEqual(count, 1)
        self.assertTrue(between(first, at(30)))
        self.assertEqual(self.offsets(), (0, None, 0))
        self.assertFalse(os.path.lexists(os.path.join(self.home, "tmp", "distill-" + job_id(1))))
        # F41-I, F41-K: one distill_retry line, the drain stops with why no_answer, the job has no job line.
        retries = self.events("distill_retry")
        self.assertEqual([(e.get("job_id"), e.get("sid"), e.get("n"), e.get("not_before")) for e in retries],
                         [(job_id(1), SID, 1, job["not_before"])])
        self.assertEqual(self.events("distill_skip"), [])
        self.assertEqual([e for e in self.events("job") if e.get("job_id") == job_id(1)], [])
        self.assertEqual(self.drains(), [(1, "no_answer")])

        # F41-D: before not_before the job is not claimed.
        self.drain(now=at(90))
        self.assertEqual(self.job(1), job)
        self.assertEqual(len(self.calls()), 1)

        # F41-D: after not_before (10:30 is later than any not_before of the first drain) the model answers.
        self.drain(now=at(1800))
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["result"]), ("done", 1, 2, None))
        self.assertIsNotNone(job["ended_at"])
        self.assertEqual(self.offsets(), (self.size(), None, 0))
        self.assertEqual(len(self.calls()), 2)
        lines = [e for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual([(e.get("status"), e.get("attempts"), e.get("calls")) for e in lines], [("done", 1, 2)])
        self.assertEqual(len(self.events("distill_retry")), 1)

    def test_f41_two_bad_answers_still_skip_the_window(self):
        self.live()
        self.session()
        self.add(notes())
        self.plan({"exit": 3}, {"is_error": True})
        self.seed_job(1)
        self.drain(now=at(30))
        # F41-F: a bad answer is the rule before this work: the job fails and the failure counts.
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["not_before"], job["result"]),
                         ("failed", 1, 1, None, None))
        self.assertIsNotNone(job["ended_at"])
        self.assertEqual(self.offsets(), (0, 0, 1))
        self.assertEqual(self.drains(), [(1, "empty")])
        self.seed_job(2, created_at=ms(31))
        self.drain(now=at(40))
        self.assertEqual((self.job(2)["status"], self.job(2)["calls"]), ("failed", 1))
        s = self.session_row()
        self.assertEqual((s["distill_off"], s["distill_fails"]), (self.size(), 0))
        self.assertEqual(self.events("distill_retry"), [])
        # F41-I: the skip line names its cause.
        self.assertEqual([(e.get("sid"), e.get("why")) for e in self.events("distill_skip")], [(SID, "bad_answer")])
        self.assertEqual(len(self.calls()), 2)


if __name__ == "__main__":
    unittest.main()
