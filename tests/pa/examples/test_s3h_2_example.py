"""Example test of step 2 of s3-capture-hooks (contract clauses C2-A, C2-C, C2-F; ruling N7).

`pa hook pre-compact` writes one compact_marks row per uuid value of the transcript.
`pa hook session-end` sets sessions.ended_at. Both print nothing and exit 0.
"""
import json
import os
import unittest

from pa_harness import PaCase

SID = "sess-0001"


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


class S3Step2Example(PaCase):
    def write(self, sid, records):
        """Transcript lines are compact JSON, as Claude Code writes them (harness rule)."""
        folder = os.path.join(self.claude, "projects", "-r")
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, sid + ".jsonl")
        with open(path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(r, separators=(",", ":")) + "\n")
        return path

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.work, "hook_event_name": name}
        stdin.update(extra)
        return self.pa("hook", event, stdin=json.dumps(stdin), now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def fixture(self):
        records = [{"type": "ai-title", "sessionId": SID, "aiTitle": "a chat"},
                   self.typed_record(SID, self.work, "hello there", uuid="u-first", ts=ms(0))]
        for n in range(5):
            records.append({"type": "assistant", "uuid": "u-a%d" % n, "parentUuid": "u-parent-%d" % n,
                            "sessionId": SID, "timestamp": ms(1 + n), "cwd": self.work,
                            "message": {"role": "assistant", "content": [{"type": "text", "text": "ok"}]}})
        self.path = self.write(SID, records)
        code, out, _ = self.hook("prompt", "UserPromptSubmit", at(10), prompt="hello there", prompt_id="p1")
        self.assertEqual((code, out), (0, ""))

    def test_c2_pre_compact_writes_one_mark_per_uuid(self):
        self.fixture()
        code, out, _ = self.hook("pre-compact", "PreCompact", at(60), trigger="auto", custom_instructions="")
        self.assertEqual((code, out), (0, ""))
        marks = self.rows(self.common_db(), "SELECT uuid, sid, ts FROM compact_marks ORDER BY uuid")
        self.assertEqual([m["uuid"] for m in marks], sorted(["u-first"] + ["u-a%d" % n for n in range(5)]))
        self.assertEqual({(m["sid"], m["ts"]) for m in marks}, {(SID, ms(60))})
        self.assertEqual(self.rows(self.common_db(), "SELECT last_hook_at FROM sessions WHERE sid = ?", (SID,)),
                         [{"last_hook_at": ms(60)}])
        results = [e.get("result") for e in self.events("hook") if e.get("event") == "pre-compact"]
        self.assertEqual(len(results), 1)
        self.assertIn(results[0], ("empty", "not_interactive"))  # ruling N2: a test does not tell these apart

    def test_c2_session_end_sets_ended_at(self):
        self.fixture()
        before = self.rows(self.common_db(), "SELECT chain, started_at, ended_at FROM sessions WHERE sid = ?", (SID,))
        self.assertEqual(before[0]["ended_at"], None)
        code, out, _ = self.hook("session-end", "SessionEnd", at(120), reason="other")
        self.assertEqual((code, out), (0, ""))
        after = self.rows(self.common_db(), "SELECT chain, started_at, ended_at, last_hook_at FROM sessions WHERE sid = ?",
                          (SID,))
        self.assertEqual(after, [{"chain": before[0]["chain"], "started_at": before[0]["started_at"],
                                  "ended_at": ms(120), "last_hook_at": ms(120)}])

    def test_c2_subagent_event_writes_nothing(self):
        self.fixture()
        code, out, _ = self.hook("pre-compact", "PreCompact", at(60), trigger="auto",
                                 agent_id="a1", agent_type="general-purpose")
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(self.rows(self.common_db(), "SELECT uuid FROM compact_marks"), [])
        lines = [e for e in self.events("hook") if e.get("event") == "pre-compact"]
        self.assertEqual([e.get("result") for e in lines], ["subagent"])


if __name__ == "__main__":
    unittest.main()
