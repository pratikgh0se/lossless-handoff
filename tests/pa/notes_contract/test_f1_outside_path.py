"""Step 1, outside path (N2, clauses N1-A to N1-C)."""
import json
import os

import fix_helper as h

W = "rotate the quokka staging certificates each sprint"
TEXT = "Rotate the quokka staging certificates each sprint"


def outside_form(w, sid, form):
    """Return the path P of one outside form and make its folders and links."""
    name = sid + ".jsonl"
    if form == 1:
        return os.path.join(w.outside, name)
    if form == 2:
        d = os.path.join(w.claude, "projects-x", h.SLUG)
        os.makedirs(d)
        return os.path.join(d, name)
    if form == 3:
        return os.path.join(w.projects, h.SLUG, "..", "..", "..", "outside", name)
    if form == 4:
        d = os.path.join(w.projects, "-second-slug")
        os.makedirs(d)
        link = os.path.join(d, name)
        os.symlink(os.path.join(w.outside, name), link)
        return link
    link = os.path.join(w.projects, "-linked-folder")
    os.symlink(w.outside, link)
    return os.path.join(link, name)


def state(path):
    with open(path, "rb") as f:
        return f.read(), os.stat(path).st_mtime_ns


class OutsidePath(h.Case):
    def arrange(self, form, words=W):
        w = self.world()
        sid = w.live_chat()
        path = outside_form(w, sid, form)
        prompt_id = w.typed(sid, words, hook=False, record_file=path)
        w.set_session(sid, "transcript", path)
        return w, sid, path, prompt_id

    def assert_skipped(self, w, sid, path, prompt_id):
        self.assertIsNone(w.input_row("prompt:" + prompt_id))
        for row in w.inputs():
            self.assertNotIn(W, row["words"])
        for cursor in w.cursors():
            self.assertNotEqual(cursor["path"], path)
            self.assertNotEqual(os.path.realpath(cursor["path"]), os.path.realpath(path))

    def check_form(self, form):
        w, sid, path, prompt_id = self.arrange(form)
        before_session = w.session(sid)
        before_file = state(path)
        code, out = w.save(sid, W, TEXT)
        self.assertEqual(code, 1)
        self.assertEqual(out.get("status"), "refused")
        self.assertEqual(out.get("reason"), "quote_not_found")
        self.assertIsNone(out.get("id"))
        self.assertEqual(w.all_entries(), [])
        self.assert_skipped(w, sid, path, prompt_id)
        self.assertEqual(w.session(sid), before_session)
        self.assertGreaterEqual(len(w.events("transcript_outside")), 1)
        self.assertNotIn(W.encode(), w.log_bytes())
        self.assertEqual(state(path), before_file)

    def test_f1_outside_folder_is_skipped(self):
        self.check_form(1)

    def test_f1_outside_folder_with_projects_name_prefix_is_skipped(self):
        self.check_form(2)

    def test_f1_outside_by_dot_dot_is_skipped(self):
        self.check_form(3)

    def test_f1_outside_by_file_symlink_is_skipped(self):
        self.check_form(4)

    def test_f1_outside_by_folder_symlink_is_skipped(self):
        self.check_form(5)

    def test_f1_outside_event_for_each_scan_pass(self):
        w, sid, _, _ = self.arrange(1)
        w.save(sid, W, TEXT)
        first = len(w.events("transcript_outside"))
        w.save(sid, W, TEXT)
        self.assertGreaterEqual(first, 1)
        self.assertGreater(len(w.events("transcript_outside")), first)

    def test_f1_outside_file_does_not_set_interactive(self):
        w, sid, path, prompt_id = self.arrange(1)
        w.set_session(sid, "interactive", None)
        code, out = w.save(sid, W, TEXT)
        self.assertEqual(code, 1)
        self.assertEqual(out.get("status"), "refused")
        self.assertIsNone(w.session(sid)["interactive"])
        self.assert_skipped(w, sid, path, prompt_id)

    def test_f1_outside_command_continues_as_with_empty_file(self):
        w, sid, path, prompt_id = self.arrange(1)
        code, out = w.save(sid, W, TEXT, kind="task")
        self.assertEqual(code, 0)
        self.assertEqual(out.get("status"), "proposed")
        entries = [e for e in w.all_entries() if e["id"] == out.get("id")]
        self.assertEqual(len(entries), 1)
        self.assertEqual(entries[0]["trust"], "claude")
        self.assert_skipped(w, sid, path, prompt_id)

    def test_f1_outside_record_does_not_confirm_a_hook_row(self):
        w = self.world()
        sid = w.live_chat()
        path = outside_form(w, sid, 1)
        w.tick()
        prompt_id = "p-outside-only"
        w.append(path, w.typed_record(sid, W, prompt_id))
        run = w.hook_prompt(sid, W, prompt_id, w.transcript(sid))
        self.assertEqual(run.returncode, 0)
        row = w.input_row("prompt:" + prompt_id)
        self.assertIsNotNone(row)
        self.assertEqual(row["confirmed"], 0)
        w.set_session(sid, "transcript", path)
        code, out = w.save(sid, W, TEXT)
        self.assertEqual(code, 1)
        self.assertEqual(out.get("reason"), "quote_not_found")
        row = w.input_row("prompt:" + prompt_id)
        self.assertTrue(row is None or row["confirmed"] != 1)
        self.assertEqual(w.all_entries(), [])

    def test_f1_outside_popup_cannot_answer(self):
        w = self.world()
        sid = w.live_chat()
        code, out = w.save(sid, h.CRIT_WORDS, h.CRIT_TEXT)
        self.assertEqual(code, 0)
        ask = out["ask"]
        self.assertEqual(ask["reasons"], ["critical"])
        tool_input = w.ask(ask["tag"])
        path = outside_form(w, sid, 1)
        w.popup(sid, tool_input, "Save as important", hook=False, path=path)
        w.set_session(sid, "transcript", path)
        before = w.snapshot()
        code, out = w.answer(sid, ask["tag"], "Save as important", "Save as important")
        self.assertEqual(code, 1)
        self.assertEqual(out.get("status"), "refused")
        self.assertEqual(out.get("reason"), "quote_not_found")
        self.assertEqual(w.snapshot(), before)
        self.assertEqual(w.popup_inputs(), [])


class InsidePath(h.Case):
    """The real path test: a path that resolves inside projects is still read."""

    def check_read(self, w, sid, inside):
        prompt_id = w.typed(sid, W, hook=False)
        code, out = w.save(sid, W, TEXT)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("status"), "proposed")
        row = w.input_row("prompt:" + prompt_id)
        self.assertIsNotNone(row)
        self.assertEqual(row["confirmed"], 1)
        self.assertTrue(w.scanned_to_end(inside))
        self.assertEqual(w.events("transcript_outside"), [])

    def test_f1_inside_plain_path_is_read(self):
        w = self.world()
        sid = w.live_chat()
        self.check_read(w, sid, w.transcript(sid))

    def test_f1_inside_by_symlink_from_outside_is_read(self):
        w = self.world()
        sid = w.live_chat()
        link = os.path.join(w.outside, sid + ".jsonl")
        os.symlink(w.transcript(sid), link)
        w.set_session(sid, "transcript", link)
        self.check_read(w, sid, w.transcript(sid))

    def test_f1_inside_by_dot_dot_is_read(self):
        w = self.world()
        sid = w.live_chat()
        path = os.path.join(w.projects, h.SLUG, "..", h.SLUG, sid + ".jsonl")
        w.set_session(sid, "transcript", path)
        self.check_read(w, sid, w.transcript(sid))

    def test_f1_inside_when_projects_folder_is_a_symlink(self):
        w = self.world(projects_is_link=True)
        sid = w.live_chat()
        self.check_read(w, sid, w.transcript(sid))
