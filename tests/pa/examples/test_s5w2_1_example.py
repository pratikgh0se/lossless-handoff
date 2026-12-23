"""Example test of step 1 of s5-scan-guard (contract clauses W2-1A to W2-1G).

`pa job run --drain` claims jobs of the types `distill`, `scan` and `guard_line`.

1. One queued scan job and one queued guard_line job: each claim sets attempts, pid, started_at and a
   lease of 90 s, each job ends done with one `job` line of its type. The scan job does the owner scan
   of the chain: a typed record that no hook saw gets its confirmed row and the cursor is at the file end.
2. Slots: scan 1 per session, guard_line 1 per project. An expired lease goes back, merges into a queued
   twin, or fails at attempts 3. A queued row of a type that the drain does not claim (`index_words`,
   `export`) stays unchanged; a running `index_words` row with an expired lease goes back to queued and is
   not claimed.
3. With no model program a scan job still runs and a distill job stays queued.
4. At the daily cap a distill job goes back and a scan job still runs.

No test of this file calls the stub. The transcripts of this file hold no tool use, so the tests hold on
the binary of step 1 and on every later binary (contract ruling A9).
The binary before this work leaves each scan and guard_line row unchanged.

This file also holds `W2Case`, the helper class of the example tests of this work.
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-s5w2-0001"
SID2 = "sess-s5w2-0002"
OWNER = "from this point run the smoke test before each release, please"
LIVE = "2026-12-02T10:30:00.000Z"    # a live lease: 10 minutes or more after the clock
DEAD = "2026-12-02T09:30:00.000Z"    # an expired lease: 10 minutes or more before the clock

# The stub of $PA_CLAUDE_BIN (LLD J.3). It notes each call in calls.jsonl next to itself.
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
sys.stdin.read()
with open(os.path.join(here, "calls.jsonl"), "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:]}) + "\n")
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": "", "num_turns": 1,
                  "total_cost_usd": 0.0049, "usage": {"input_tokens": 2, "cache_creation_input_tokens": 0,
                                                      "cache_read_input_tokens": 0, "output_tokens": 1}}))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def job_id(n):
    return "01%024d" % n


def said(uuid, text, sid=SID, ts=NOW_MS):
    return {"type": "assistant", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ts,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def tool_use(tool_id, command, sid=SID, ts=NOW_MS, name="Bash"):
    # LLD J.1: a tool use record.
    return {"type": "assistant", "uuid": "a-" + tool_id, "parentUuid": None, "sessionId": sid, "timestamp": ts,
            "cwd": "/r", "message": {"role": "assistant", "content": [
                {"type": "tool_use", "id": tool_id, "name": name, "input": {"command": command}}]}}


def tool_result(tool_id, content, is_error=False, sid=SID, ts=NOW_MS):
    # LLD J.1: a tool result record, paired by tool_use_id.
    return {"type": "user", "uuid": "r-" + tool_id, "parentUuid": "a-" + tool_id, "sessionId": sid,
            "timestamp": ts, "message": {"role": "user", "content": [
                {"type": "tool_result", "tool_use_id": tool_id, "is_error": is_error, "content": content}]}}


def pair(tool_id, command, content="ok", is_error=False, sid=SID, ts=NOW_MS):
    return [tool_use(tool_id, command, sid, ts), tool_result(tool_id, content, is_error, sid, ts)]


class W2Case(PaCase):
    # Harness rules of contract section 3: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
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
        self.root = None
        self.stub_calls = 0
        self.addCleanup(self.no_model_call)

    def no_model_call(self):
        # A scan job and a guard_line job never call a model. A test with a distill job sets stub_calls.
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))
        self.assertEqual(self.calls(), self.stub_calls)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return 0
        with open(path, encoding="utf-8") as f:
            return len(f.read().splitlines())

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

    def session(self, sid=SID, words=OWNER):
        # An interactive session in a git project: one typed owner record and its prompt hook.
        # A setup call is checked for its exit code only (contract section 3).
        if self.root is None:
            self.root = self.git_root("lossless-handoff")
        self.paths[sid] = self.transcript(sid, [self.typed_record(sid, self.root, words, "p1-" + sid, "u1-" + sid)])
        self.assertEqual(self.hook_prompt(sid, self.root, self.paths[sid], words, "p1-" + sid)[0], 0)
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
        self.assertEqual(len(rows), 1)
        self.project_id = rows[0]["project_id"]
        return self.paths[sid]

    def add(self, records, sid=SID):
        self.transcript(sid, records)

    def size(self, sid=SID):
        return os.path.getsize(self.paths[sid])

    def hook(self, event, name, sid=SID, now=NOW, entrypoint="cli", env=None, **fields):
        stdin = {"session_id": sid, "transcript_path": self.paths[sid], "cwd": self.root, "hook_event_name": name}
        stdin.update(fields)
        extra = dict(env or {}, CLAUDE_CODE_ENTRYPOINT=entrypoint)
        return self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now, **extra)

    def jobs(self, type, sid=SID):
        # The jobs of one type of one session, oldest first.
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = ? AND sid = ? ORDER BY created_at, id",
                         (type, sid))

    def guard_line(self, n, now=at(120)):
        # One guard_line job of the project, run to its end.
        self.seed_job(n, "guard_line")
        self.drain(now=now)
        self.assertEqual(self.state(n), ("done", 1))

    def seed_job(self, n, type="scan", sid=SID, **cols):
        # A jobs row that the test writes (contract ruling A1).
        row = {"id": job_id(n), "type": type, "project_id": self.project_id, "sid": sid,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": ms(n)}
        if type == "guard_line":
            row.update(sid=None, trigger='["guard_block"]')
        row.update(cols)
        keys = list(row)
        self.execute(self.common_db(), "INSERT INTO jobs (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])
        return row["id"]

    def seed_running(self, n, type="scan", sid=SID, lease=LIVE, attempts=1):
        return self.seed_job(n, type, sid, status="running", attempts=attempts, pid=1, started_at=DEAD,
                             lease_until=lease)

    def job(self, n):
        rows = self.rows(self.common_db(), "SELECT * FROM jobs WHERE id = ?", (job_id(n),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def state(self, n):
        return self.job(n)["status"], self.job(n)["attempts"]

    def drain(self, now=at(120), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def scan(self, n, sid=SID, now=at(120)):
        # One scan job of a session, run to its end.
        self.seed_job(n, "scan", sid)
        self.drain(now=now)
        self.assertEqual(self.state(n), ("done", 1))

    def cursor(self, sid=SID):
        rows = self.rows(self.common_db(), "SELECT off FROM scan_cursors WHERE path = ?", (self.paths[sid],))
        return rows[0]["off"] if rows else None


class S5W2Step1Example(W2Case):
    def test_w1_scan_and_guard_line_jobs_are_claimed_with_a_lease_and_end_done(self):
        self.session()
        # A typed owner record that no hook saw: only a scan can store it.
        self.add([self.typed_record(SID, self.root, "keep the release notes short and plain", "p2", "u2", ms(5))])
        self.seed_job(1, "scan")
        self.seed_job(2, "guard_line")
        self.drain()
        for n, kind in ((1, "scan"), (2, "guard_line")):
            job = self.job(n)
            self.assertEqual((job["status"], job["attempts"], job["calls"]), ("done", 1, 0), kind)
            self.assertIsInstance(job["pid"], int)
            self.assertGreater(job["pid"], 1)
            started = stamp(job["started_at"])
            self.assertLessEqual(stamp(ms(120)), started)
            self.assertLessEqual(started, stamp(ms(120)) + datetime.timedelta(seconds=300))
            self.assertEqual(stamp(job["lease_until"]) - started, datetime.timedelta(seconds=90))
            self.assertIsNotNone(job["ended_at"])
            lines = [e for e in self.events("job") if e.get("job_id") == job_id(n)]
            self.assertEqual([(e.get("type"), e.get("status"), e.get("attempts"), e.get("calls")) for e in lines],
                             [(kind, "done", 1, 0)])
        self.assertEqual([(e.get("claimed"), e.get("why")) for e in self.events("job_drain")], [(2, "empty")])
        # The work of the scan job: the owner scan of the chain.
        rows = self.rows(self.common_db(), "SELECT kind, confirmed FROM owner_inputs WHERE source_id = 'prompt:p2'")
        self.assertEqual(rows, [{"kind": "typed", "confirmed": 1}])
        self.assertEqual(self.cursor(), self.size())
        before = (self.job(1), self.job(2))
        self.drain(now=at(240))
        self.assertEqual((self.job(1), self.job(2)), before)

    def test_w1_slots_expired_leases_and_types_that_the_drain_does_not_claim(self):
        self.session()
        self.session(SID2, "the second chat talks about the changelog only")
        self.seed_running(1, "scan", SID)                       # holds the scan slot of SID
        self.seed_job(2, "scan", SID)                           # waits
        self.seed_job(3, "scan", SID2)                          # another session: claimed
        self.seed_running(4, "guard_line")                      # holds the guard_line slot of the project
        self.seed_job(5, "guard_line")                          # waits
        self.seed_running(6, "scan", "other-6", lease=DEAD, attempts=3)   # expired at attempts 3: failed
        self.seed_job(7, "index_words", sid=None, trigger='["pre_compact"]')
        self.seed_job(8, "export", sid=None, trigger='["session_end"]')
        # An expired lease goes back for every type; the drain does not claim an index_words job.
        self.seed_job(10, "index_words", sid=None, trigger='["pre_compact"]', project_id=None, status="running",
                      attempts=1, pid=1, started_at=DEAD, lease_until=DEAD)
        # Expired with attempts 1 and a queued twin (job 3): merged into the twin and dropped.
        self.seed_job(9, "scan", SID2, trigger='["session_end"]', status="running", attempts=1, pid=1,
                      started_at=DEAD, lease_until=DEAD)
        unbuilt = (self.job(7), self.job(8))
        self.drain()
        got = {n: self.state(n) for n in range(1, 11)}
        self.assertEqual(got, {1: ("running", 1), 2: ("queued", 0), 3: ("done", 1), 4: ("running", 1),
                               5: ("queued", 0), 6: ("failed", 3), 7: ("queued", 0), 8: ("queued", 0),
                               9: ("dropped", 1), 10: ("queued", 1)})
        self.assertEqual([e for e in self.events("job") if e.get("job_id") == job_id(10)], [])
        self.assertIsNotNone(self.job(6)["ended_at"])
        self.assertEqual(self.job(9)["result"], "merged:" + job_id(3))
        self.assertEqual(json.loads(self.job(3)["trigger"]), ["pre_compact", "session_end"])
        self.assertEqual((self.job(7), self.job(8)), unbuilt)

    def test_w1_no_model_program_stops_distill_claims_only(self):
        self.session()
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (self.size(), SID))
        self.seed_job(1, "distill")
        self.seed_job(2, "scan")
        self.drain(PA_CLAUDE_BIN=os.path.join(self.t, "no-such-program"))
        self.assertEqual(self.state(1), ("queued", 0))
        self.assertEqual(self.state(2), ("done", 1))
        self.assertEqual([(e.get("claimed"), e.get("why")) for e in self.events("job_drain")], [(1, "no_program")])

    def test_w1_daily_cap_stops_distill_claims_only(self):
        self.session()
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (self.size(), SID))
        self.execute(self.common_db(), "INSERT INTO cap_days (day, calls, tokens) VALUES ('2026-12-02', 100, 0)")
        self.seed_job(1, "distill")
        self.seed_job(2, "scan")
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"]), ("queued", 0, 0))
        self.assertEqual(job["not_before"], "2026-12-03T00:00:00.000Z")
        self.assertEqual(self.state(2), ("done", 1))
        self.assertEqual([(e.get("claimed"), e.get("why")) for e in self.events("job_drain")], [(2, "capped")])


if __name__ == "__main__":
    unittest.main()
