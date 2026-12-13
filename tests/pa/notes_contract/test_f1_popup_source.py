"""Step 1, pop-up source and scan cursor (N3, N4, clauses N1-D to N1-H)."""
import json
import os

import fix_helper as h

W = "archive the pelican metrics dashboard weekly"
TEXT = "Archive the pelican metrics dashboard weekly"
REAL = "compress the walrus build artefacts nightly"
REAL_TEXT = "Compress the walrus build artefacts nightly"


def lookalike(w, sid, name, tid=None, words=W):
    """A tool use of another name and a result that has the pop-up shape."""
    tid = tid or h.new_tool_id()
    tool_input = h.plain_popup()
    w.tool_use(sid, tid, name, tool_input)
    w.tool_result(sid, tid, h.popup_result(tool_input, words))
    return tid


class LookAlike(h.Case):
    def assert_no_row(self, w, sid):
        code, out = w.save(sid, W, TEXT)
        self.assertEqual(code, 1)
        self.assertEqual(out.get("status"), "refused")
        self.assertEqual(out.get("reason"), "quote_not_found")
        self.assertEqual(w.popup_inputs(), [])
        self.assertEqual(w.all_entries(), [])
        self.assertTrue(w.scanned_to_end(w.transcript(sid)))

    def check_name(self, name):
        w = self.world()
        sid = w.live_chat()
        lookalike(w, sid, name)
        self.assert_no_row(w, sid)

    def test_f1_lookalike_bash_gives_no_row(self):
        self.check_name("Bash")

    def test_f1_lookalike_mcp_ask_gives_no_row(self):
        self.check_name("mcp__forms__AskUserQuestion")

    def test_f1_lookalike_other_letter_case_gives_no_row(self):
        self.check_name("askUserQuestion")

    def test_f1_lookalike_name_with_trailing_space_gives_no_row(self):
        self.check_name("AskUserQuestion ")

    def test_f1_lookalike_without_tool_use_gives_no_row(self):
        w = self.world()
        sid = w.live_chat()
        w.tool_result(sid, h.new_tool_id(), h.popup_result(h.plain_popup(), W))
        self.assert_no_row(w, sid)

    def test_f1_lookalike_tool_use_in_other_chain_gives_no_row(self):
        w = self.world()
        sid = w.live_chat()
        other = w.live_chat("please tidy the heron notes folder")
        tid = h.new_tool_id()
        w.tool_use(other, tid, "AskUserQuestion", h.plain_popup())
        w.miss(other)
        w.tool_result(sid, tid, h.popup_result(h.plain_popup(), W))
        self.assert_no_row(w, sid)

    def test_f1_lookalike_tool_use_in_subagent_file_gives_no_row(self):
        w = self.world()
        sid = w.live_chat()
        sub = os.path.join(w.projects, h.SLUG, sid, "subagents", "agent-abc123.jsonl")
        tid = h.new_tool_id()
        w.tool_use(sid, tid, "AskUserQuestion", h.plain_popup(), path=sub)
        w.tool_result(sid, tid, h.popup_result(h.plain_popup(), W))
        self.assert_no_row(w, sid)

    def check_hook_row(self, with_tool_use):
        w = self.world()
        sid = w.live_chat()
        tool_input = h.plain_popup()
        response = h.popup_result(tool_input, W)
        tid = h.new_tool_id()
        if with_tool_use:
            w.tool_use(sid, tid, "Bash", {"command": "ls"})
        w.tool_result(sid, tid, response)
        w.post_tool(sid, tid, tool_input, response)
        source = "popup:%s:0" % tid
        row = w.input_row(source)
        self.assertIsNotNone(row)
        self.assertEqual(row["confirmed"], 0)
        for _ in range(2):
            code, out = w.save(sid, W, TEXT)
            self.assertEqual(code, 1)
            self.assertEqual(out.get("reason"), "quote_not_found")
            row = w.input_row(source)
            self.assertTrue(row is None or row["confirmed"] != 1)
        self.assertEqual(w.all_entries(), [])

    def test_f1_hook_row_of_bash_tool_use_is_not_confirmed(self):
        self.check_hook_row(True)

    def test_f1_hook_row_without_tool_use_is_not_confirmed(self):
        self.check_hook_row(False)


class RealPopup(h.Case):
    def check_real(self, hook, fake):
        w = self.world()
        sid = w.live_chat()
        if fake == "before":
            lookalike(w, sid, "Bash")
        tid = w.popup(sid, h.plain_popup(), REAL, hook=hook)
        if fake == "after":
            lookalike(w, sid, "Bash")
        code, out = w.save(sid, REAL, REAL_TEXT)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("status"), "proposed")
        source = "popup:%s:0" % tid
        self.assertEqual(out["verifier"]["source_id"], source)
        self.assertEqual(out["verifier"]["source_kind"], "popup")
        rows = w.popup_inputs()
        self.assertEqual([r["source_id"] for r in rows], [source])
        self.assertEqual(rows[0]["confirmed"], 1)
        self.assertEqual(rows[0]["words"], REAL)

    def test_f1_real_popup_with_hook(self):
        self.check_real(True, None)

    def test_f1_real_popup_without_hook(self):
        self.check_real(False, None)

    def test_f1_real_popup_after_lookalike_with_hook(self):
        self.check_real(True, "before")

    def test_f1_real_popup_after_lookalike_without_hook(self):
        self.check_real(False, "before")

    def test_f1_real_popup_before_lookalike_with_hook(self):
        self.check_real(True, "after")

    def test_f1_real_popup_before_lookalike_without_hook(self):
        self.check_real(False, "after")


class Cursor(h.Case):
    def check_across_cursor(self, hook, filler=0, free_text=False):
        w = self.world()
        sid = w.live_chat()
        code, out = w.save(sid, h.CRIT_WORDS, h.CRIT_TEXT)
        self.assertEqual(code, 0)
        ask = out["ask"]
        self.assertEqual(ask["reasons"], ["critical"])
        tool_input = w.ask(ask["tag"])
        tid = h.new_tool_id()
        w.tool_use(sid, tid, "AskUserQuestion", tool_input)
        for i in range(filler):
            w.say(sid, "progress note %d " % i + "lorem ipsum " * 800)
        w.miss(sid)
        self.assertTrue(w.scanned_to_end(w.transcript(sid)))
        words = "make it important" if free_text else "Save as important"
        response = h.popup_result(tool_input, words)
        w.tool_result(sid, tid, response)
        if hook:
            w.post_tool(sid, tid, tool_input, response)
        code, out = w.answer(sid, ask["tag"], "Save as important", words)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("status"), "applied")
        row = w.input_row("popup:%s:0" % tid)
        self.assertIsNotNone(row)
        self.assertEqual(row["confirmed"], 1)
        self.assertEqual(row["words"], words)
        self.assertEqual(json.loads(row["labels"]), [] if free_text else ["Save as important"])

    def test_f1_cursor_past_tool_use_with_hook(self):
        self.check_across_cursor(True)

    def test_f1_cursor_past_tool_use_without_hook(self):
        self.check_across_cursor(False)

    def test_f1_cursor_far_past_tool_use_with_hook(self):
        self.check_across_cursor(True, filler=28)

    def test_f1_cursor_far_past_tool_use_without_hook(self):
        self.check_across_cursor(False, filler=28)

    def test_f1_cursor_past_tool_use_free_text_with_hook(self):
        self.check_across_cursor(True, free_text=True)

    def test_f1_cursor_past_tool_use_free_text_without_hook(self):
        self.check_across_cursor(False, free_text=True)

    def check_two_tool_uses(self, bash_result_first):
        w = self.world()
        sid = w.live_chat()
        ask_id, bash_id = h.new_tool_id(), h.new_tool_id()
        w.tool_use(sid, ask_id, "AskUserQuestion", h.plain_popup())
        w.tool_use(sid, bash_id, "Bash", {"command": "ls"})
        w.miss(sid)
        self.assertTrue(w.scanned_to_end(w.transcript(sid)))
        results = [(ask_id, REAL), (bash_id, W)]
        if bash_result_first:
            results.reverse()
        for tid, words in results:
            w.tool_result(sid, tid, h.popup_result(h.plain_popup(), words))
        code, out = w.save(sid, W, TEXT)
        self.assertEqual(code, 1)
        self.assertEqual(out.get("reason"), "quote_not_found")
        code, out = w.save(sid, REAL, REAL_TEXT)
        self.assertEqual(code, 0)
        rows = w.popup_inputs()
        self.assertEqual([r["source_id"] for r in rows], ["popup:%s:0" % ask_id])
        self.assertEqual(rows[0]["confirmed"], 1)

    def test_f1_cursor_two_tool_uses_ask_result_first(self):
        self.check_two_tool_uses(False)

    def test_f1_cursor_two_tool_uses_bash_result_first(self):
        self.check_two_tool_uses(True)
