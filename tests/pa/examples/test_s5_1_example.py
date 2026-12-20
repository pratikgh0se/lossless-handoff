"""Example test of step 1 of s5-distiller (contract clauses S5-1A, S5-1B, S5-1D, S5-1E, S5-1F, S5-1K, S5-1L).

`pa job run --drain` claims queued distill jobs. The jobs of this file are empty jobs (ruling R4: the
window holds no byte), so no step of the work calls the stub.

1. One queued job: the claim sets attempts, pid, started_at and a lease of 90 s, the job ends done and
   one `job` line is logged. A second drain changes nothing.
2. No free slot (2 running distill jobs with a live lease): a queued job waits. An expired lease goes
   back to queued, or to failed at attempts 3. Jobs of other types are not claimed.
3. A job with `not_before` in the future waits until that time.
4. A running `chain_repair` row has its own slot and does not block a distill claim.
Each drain logs one `job_drain` line at its end.
The binary before this work has no `pa job` command (exit 2).
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"

# Appendix I of the LLD, byte for byte (contract ruling R9).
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

# The exact arguments of LLD 7.4 after the program name (contract clause S5-4A).
ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN (LLD J.3, contract section 3). It writes one line per call into calls.jsonl
# next to itself and answers call k with item k of plan.json (default: an empty result, exit 0).
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")),
                        "distiller": os.environ.get("PA_DISTILLER"), "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": {"input_tokens": 2, "cache_creation_input_tokens": 14195,
                                "cache_read_input_tokens": 649, "output_tokens": 4107}}))
sys.exit(step.get("exit", 0))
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


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class S5Case(PaCase):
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

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": name}
        stdin.update(extra)
        code, _, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                             CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling R3).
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

    def distill_jobs(self):
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def set_distill_off(self, value):
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (value, SID))

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]


class S5Step1Example(S5Case):
    def empty_session(self):
        self.live()
        self.session()
        self.set_distill_off(self.size())

    def test_j1_one_queued_job_is_claimed_with_a_lease_and_ends_done(self):
        self.empty_session()
        self.seed_job(1)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"]), ("done", 1, 0))
        self.assertIsInstance(job["pid"], int)
        self.assertGreater(job["pid"], 1)
        started = stamp(job["started_at"])
        self.assertLessEqual(stamp(ms(30)), started)
        self.assertLessEqual(started, stamp(ms(30)) + datetime.timedelta(seconds=300))
        self.assertEqual(stamp(job["lease_until"]) - started, datetime.timedelta(seconds=90))
        self.assertIsNotNone(job["ended_at"])
        self.assertEqual(self.calls(), [])
        lines = [e for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual([(e.get("type"), e.get("status"), e.get("attempts"), e.get("calls")) for e in lines],
                         [("distill", "done", 1, 0)])
        self.assertEqual([(e.get("claimed"), e.get("why")) for e in self.events("job_drain")], [(1, "empty")])
        self.drain(now=at(90))
        self.assertEqual(self.job(1), job)
        self.assertEqual(len(self.events("job")), 1)
        self.assertEqual([(e.get("claimed"), e.get("why")) for e in self.events("job_drain")],
                         [(1, "empty"), (0, "empty")])

    def test_j1_slots_expired_leases_and_other_types(self):
        self.empty_session()
        live, dead = "2026-12-02T10:30:00.000Z", "2026-12-02T09:30:00.000Z"
        for n in (1, 2):   # 2 running distill jobs with a live lease: no distill slot is free
            self.seed_job(n, sid="other-%d" % n, status="running", attempts=1, pid=1, started_at=NOW_MS,
                          lease_until=live)
        self.seed_job(3)
        self.seed_job(4, sid="other-4", status="running", attempts=1, pid=1, started_at=dead, lease_until=dead)
        self.seed_job(5, sid="other-5", status="running", attempts=3, pid=1, started_at=dead, lease_until=dead)
        self.seed_job(6, type="guard_line", sid=None, trigger='["guard_block"]')
        self.seed_job(7, type="chain_repair", sid="other-7", status="running", attempts=1, trigger='["nightly"]')
        self.drain()
        got = {n: (self.job(n)["status"], self.job(n)["attempts"]) for n in range(1, 8)}
        self.assertEqual(got, {1: ("running", 1), 2: ("running", 1), 3: ("queued", 0), 4: ("queued", 1),
                               5: ("failed", 3), 6: ("queued", 0), 7: ("running", 1)})
        self.assertIsNotNone(self.job(5)["ended_at"])
        self.assertEqual(self.calls(), [])

    def test_j1_not_before_in_the_future_waits(self):
        self.empty_session()
        self.seed_job(1, not_before="2026-12-02T11:00:00.000Z")
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("queued", 0))
        self.drain(now="2026-12-02T11:10:00Z")
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("done", 1))

    def test_j1_running_chain_repair_does_not_block_a_distill_claim(self):
        self.empty_session()
        self.seed_job(1, type="chain_repair", sid="other-1", status="running", attempts=1, trigger='["nightly"]')
        self.seed_job(2)
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("running", 1))
        self.assertEqual((self.job(2)["status"], self.job(2)["attempts"]), ("done", 1))


if __name__ == "__main__":
    unittest.main()
