"""Example test of step 3 of s1-notes-fix (contract clauses N3-A, N3-B, N3-C)."""
import json
import unittest

from pa_harness import PaCase

TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
OWNER = "we must not skip it"  # hard word "must": critical. No shared content token with TEXT: flags.


def ts(sec):
    return "2026-12-02T10:%02d:%02d.000Z" % (sec // 60, sec % 60)


def now(sec):
    return "2026-12-02T10:%02d:%02dZ" % (sec // 60, sec % 60)


class F3Example(PaCase):
    def popup_answer(self, sid, root, tag, tool_id, label, sec):
        """Show the pop-up of `pa ask <tag>` in the transcript, answer it with a label, run the post-tool hook."""
        code, popup = self.pa_json("ask", tag, cwd=root, now=now(sec))
        self.assertEqual(code, 0)
        answers = {popup["questions"][0]["question"]: label}
        path = self.transcript(sid, [
            {"type": "assistant", "uuid": "a-" + tool_id, "parentUuid": None, "sessionId": sid,
             "timestamp": ts(sec + 10), "cwd": root, "message": {"role": "assistant", "content": [
                 {"type": "tool_use", "id": tool_id, "name": "AskUserQuestion", "input": popup}]}},
            {"type": "user", "uuid": "u-" + tool_id, "parentUuid": "a-" + tool_id, "sessionId": sid,
             "timestamp": ts(sec + 20), "cwd": root, "message": {"role": "user", "content": [
                 {"type": "tool_result", "tool_use_id": tool_id, "is_error": False, "content": "answered"}]},
             "toolUseResult": {"questions": popup["questions"], "answers": answers, "annotations": {}}},
        ])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion",
                            "tool_use_id": tool_id, "tool_input": popup,
                            "tool_response": {"questions": popup["questions"], "answers": answers}})
        code, out, _ = self.pa("hook", "post-tool", cwd=root, stdin=stdin, now=now(sec + 20),
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))
        return self.pa_json("answer", tag, "--choice", label, "--quote", label,
                            cwd=root, now=now(sec + 30), CLAUDE_CODE_SESSION_ID=sid)

    def test_f3_save_as_important_keeps_the_flag_open_and_asks_it_next(self):
        root = self.git_root("lossless-handoff")
        sid = "sess-0001"
        self.typed_owner_input(sid, root, OWNER)
        code, res = self.pa_json("save", "--kind", "rule", "--text", TEXT, "--why", WHY, "--quote", OWNER,
                                 cwd=root, now=now(10), CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual((code, res["priority"], res["hold"]), (0, "critical", 1))
        self.assertEqual(res["ask"]["reasons"], ["critical", "flag"])
        self.assertEqual(res["verifier"]["flags"], ["weak_support", "polarity_mismatch"])
        first = res["ask"]
        db = self.project_db(root)

        # Answer 1: "Save as important" by pop-up. The flag reason stays open.
        code, ans = self.popup_answer(sid, root, first["tag"], "toolu_1", "Save as important", 60)
        self.assertEqual((code, ans["status"], ans["transition"]), (0, "applied", ["proposed", "proposed"]))
        self.assertEqual(self.rows(db, "SELECT status, hold, priority FROM entries"),
                         [{"status": "proposed", "hold": 1, "priority": "important"}])
        self.assertEqual(self.rows(db, "SELECT source_id FROM sources"), [{"source_id": "prompt:p1"}])
        nxt = ans["next_ask"]
        self.assertEqual((nxt["reasons"], nxt["options"], nxt["strict"]), (["flag"], ["Save", "Do not save"], False))
        self.assertNotEqual(nxt["tag"], first["tag"])
        self.assertEqual(nxt["text"], 'Save LH-D1? Check: weak_support, polarity_mismatch. Your words: "%s". '
                                      'Text: "%s". Why: %s [q:%s]' % (OWNER, TEXT, WHY, nxt["tag"]))
        self.assertEqual(self.rows(db, "SELECT id, status, answer FROM questions ORDER BY id"),
                         [{"id": first["question_id"], "status": "answered", "answer": "Save as important"},
                          {"id": nxt["question_id"], "status": "pending", "answer": None}])
        code, listed = self.pa_json("list", "--project", "LH", "--json", cwd=root, now=now(100))
        self.assertEqual((code, listed), (0, []))

        # Answer 2: the flag question, "Save" by a second pop-up. Only now the entry is active.
        code, ans = self.popup_answer(sid, root, nxt["tag"], "toolu_2", "Save", 120)
        self.assertEqual((code, ans["status"], ans["transition"], ans["next_ask"]),
                         (0, "applied", ["proposed", "active"], None))
        self.assertEqual(self.rows(db, "SELECT status, hold, priority, trust FROM entries"),
                         [{"status": "active", "hold": 0, "priority": "important", "trust": "owner"}])
        self.assertEqual(self.rows(db, "SELECT source_id, source_kind, verified FROM sources ORDER BY id"),
                         [{"source_id": "prompt:p1", "source_kind": "typed", "verified": 1},
                          {"source_id": "popup:toolu_2:0", "source_kind": "popup", "verified": 1}])
        self.assertEqual(self.rows(self.common_db(), "SELECT source_id, state FROM consumed ORDER BY source_id"),
                         [{"source_id": "popup:toolu_1:0", "state": "done"},
                          {"source_id": "popup:toolu_2:0", "state": "done"}])


if __name__ == "__main__":
    unittest.main()
