"""Example test of step 4 (contract clauses S4-A, S4-B, S4-C)."""
import hashlib
import unittest

from pa_harness import NOW_MS, PaCase, project_key


class S4Example(PaCase):
    def test_s4_prompt_hook_records_a_typed_owner_input_and_prints_nothing(self):
        root = self.git_root("lossless-handoff")
        sid = "sess-0001"
        text = "Never put Claude traces in git"
        self.typed_owner_input(sid, root, text)  # asserts exit 0 and empty stdout

        db = self.common_db()
        project = self.rows(db, "SELECT id, prefix, name, project_key FROM projects WHERE root = ?", (root,))
        self.assertEqual(len(project), 1)
        self.assertEqual(project[0]["prefix"], "LH")
        self.assertEqual(project[0]["project_key"], project_key(root))

        session = self.rows(db, "SELECT chain, cwd, last_hook_at, interactive FROM sessions WHERE sid = ?", (sid,))
        self.assertEqual(session, [{"chain": sid, "cwd": root, "last_hook_at": NOW_MS, "interactive": 1}])
        self.assertEqual(self.rows(db, "SELECT provisional FROM chains WHERE chain = ?", (sid,)), [{"provisional": 1}])
        self.assertEqual(self.rows(db, "SELECT project_id, role FROM chat_projects WHERE chain = ?", (sid,)),
                         [{"project_id": project[0]["id"], "role": "primary"}])

        inputs = self.rows(db, "SELECT source_id, kind, words, confirmed, text_sha, chain FROM owner_inputs")
        self.assertEqual(len(inputs), 1)
        self.assertEqual(inputs[0]["source_id"], "prompt:p1")
        self.assertEqual(inputs[0]["kind"], "typed")
        self.assertEqual(inputs[0]["words"], text)
        self.assertEqual(inputs[0]["confirmed"], 0)
        self.assertEqual(inputs[0]["chain"], sid)
        self.assertEqual(inputs[0]["text_sha"], hashlib.sha256(b"never put claude traces in git").hexdigest())
        self.assertEqual(len(self.events("chain_provisional")), 1)

    def test_s4_distiller_run_writes_no_store_row(self):
        root = self.git_root("capsule-corp")
        path = self.transcript("sess-0002", [self.typed_record("sess-0002", root, "always run the tests")])
        code, out, _ = self.pa("hook", "prompt", cwd=root, PA_DISTILLER="1", CLAUDE_CODE_ENTRYPOINT="cli",
                               stdin='{"session_id":"sess-0002","transcript_path":"%s","cwd":"%s",'
                                     '"hook_event_name":"UserPromptSubmit","prompt":"always run the tests",'
                                     '"prompt_id":"p1"}' % (path, root))
        self.assertEqual((code, out), (0, ""))
        db = self.common_db()
        self.assertEqual(self.rows(db, "SELECT sid FROM sessions"), [])
        self.assertEqual(self.rows(db, "SELECT source_id FROM owner_inputs"), [])
        self.assertEqual(len(self.events("distiller_guard_hit")), 1)


if __name__ == "__main__":
    unittest.main()
