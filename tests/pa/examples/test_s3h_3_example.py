"""Example test of step 3 of s3-capture-hooks (contract clauses C3-A, C3-C, C3-E, C3-F; rulings N8, N10).

A successor file joins the chain of its predecessor at SessionStart when compact_marks names
exactly one predecessor. With no mark the session gets a provisional chain and one chain_repair job.
"""
import json
import os
import unittest

from pa_harness import PaCase

P, S = "pred-0001", "succ-0001"
NAMES = {"prompt": "UserPromptSubmit", "pre-compact": "PreCompact", "session-start": "SessionStart"}


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def line(record):
    return json.dumps(record, separators=(",", ":")) + "\n"


class S3Step3Example(PaCase):
    def path(self, sid):
        return os.path.join(self.claude, "projects", "-r", sid + ".jsonl")

    def write(self, sid, records):
        os.makedirs(os.path.dirname(self.path(sid)), exist_ok=True)
        with open(self.path(sid), "a", encoding="utf-8") as f:
            for r in records:
                f.write(line(r))

    def hook(self, event, sid, now, **extra):
        stdin = {"session_id": sid, "transcript_path": self.path(sid), "cwd": self.root,
                 "hook_event_name": NAMES[event]}
        stdin.update(extra)
        code, out, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))  # capture mode: no hook prints

    def assistant(self, uuid, sid, when):
        return {"type": "assistant", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ms(when),
                "cwd": self.root, "message": {"role": "assistant", "content": [{"type": "text", "text": "ok"}]}}

    def predecessor(self):
        """P ran a prompt hook and a pre-compact hook: its chain, its project and its marks exist."""
        self.root = self.git_root("lossless-handoff")
        self.write(P, [{"type": "ai-title", "sessionId": P, "aiTitle": "old chat"},
                       self.typed_record(P, self.root, "hello there", uuid="p1", ts=ms(0)),
                       self.assistant("p2", P, 1)])
        self.hook("prompt", P, at(10), prompt="hello there", prompt_id="p1")
        self.hook("pre-compact", P, at(20), trigger="auto", custom_instructions="")

    def successor(self, parent="p2"):
        """S: metadata, the leading boundary (U = parent), 2 copied records, 2 own records."""
        boundary = {"type": "system", "subtype": "compact_boundary", "uuid": "b1", "parentUuid": None,
                    "logicalParentUuid": parent, "sessionId": S, "timestamp": ms(30),
                    "compactMetadata": {"trigger": "auto"}}
        head = [{"type": "ai-title", "sessionId": S, "aiTitle": "new chat"}, boundary]
        self.write(S, head + [self.assistant("c1", S, 31), self.assistant("c2", S, 32),
                              self.assistant("o1", S, 3000), self.assistant("o2", S, 3001)])
        return sum(len(line(r).encode("utf-8")) for r in head)  # the offset just after the boundary line

    def test_c3_successor_joins_the_chain_of_its_predecessor(self):
        self.predecessor()
        after_boundary = self.successor()
        common = self.common_db()
        projects_before = self.rows(common, "SELECT * FROM chat_projects ORDER BY chain, project_id")
        self.hook("session-start", S, at(2400), source="startup")

        self.assertEqual(self.rows(common, "SELECT chain, pred_sid FROM sessions WHERE sid = ?", (S,)),
                         [{"chain": P, "pred_sid": P}])
        self.assertEqual(self.rows(common, "SELECT chain FROM chains WHERE chain = ?", (S,)), [])
        self.assertEqual(self.rows(common, "SELECT * FROM chat_projects ORDER BY chain, project_id"), projects_before)
        self.assertEqual(self.rows(common, "SELECT id FROM jobs WHERE sid = ?", (S,)), [])
        # P's marks hold p1 and p2 only, so the run is 0: both cursors start after the leading boundary (N10).
        self.assertEqual(self.rows(common, "SELECT distill_off FROM sessions WHERE sid = ?", (S,)),
                         [{"distill_off": after_boundary}])
        self.assertEqual(self.rows(common, "SELECT sid, off FROM scan_cursors WHERE path = ?", (self.path(S),)),
                         [{"sid": S, "off": after_boundary}])

    def test_c3_no_mark_gives_a_provisional_chain_and_one_repair_job(self):
        self.predecessor()
        self.successor(parent="not-marked")
        common = self.common_db()
        self.hook("session-start", S, at(2400), source="startup")
        self.assertEqual(self.rows(common, "SELECT chain, pred_sid FROM sessions WHERE sid = ?", (S,)),
                         [{"chain": S, "pred_sid": None}])
        self.assertEqual(self.rows(common, "SELECT provisional FROM chains WHERE chain = ?", (S,)), [{"provisional": 1}])
        self.assertEqual(self.rows(common, "SELECT role FROM chat_projects WHERE chain = ?", (S,)), [{"role": "primary"}])
        jobs = self.rows(common, "SELECT type, status, attempts, trigger FROM jobs WHERE sid = ?", (S,))
        self.assertEqual([(j["type"], j["status"], j["attempts"]) for j in jobs], [("chain_repair", "queued", 0)])
        self.assertIsInstance(json.loads(jobs[0]["trigger"]), list)

        # A second SessionStart of the same sid stays in its chain and queues no second job.
        self.hook("session-start", S, at(2460), source="resume")
        self.assertEqual(len(self.rows(common, "SELECT id FROM jobs WHERE sid = ?", (S,))), 1)

    def test_c3_file_that_is_no_successor_starts_a_chain_that_is_not_provisional(self):
        self.predecessor()
        self.write(S, [self.typed_record(S, self.root, "a new chat", uuid="n1", ts=ms(30))])
        common = self.common_db()
        self.hook("session-start", S, at(2400), source="startup")
        self.assertEqual(self.rows(common, "SELECT provisional FROM chains WHERE chain = ?", (S,)), [{"provisional": 0}])
        self.assertEqual(self.rows(common, "SELECT id FROM jobs WHERE sid = ?", (S,)), [])


if __name__ == "__main__":
    unittest.main()
