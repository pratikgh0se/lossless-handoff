import json
import os
import unittest

from s6a_helper import ScanCase, fake_keys

PREFIXES = ("<task-notification", "[SYSTEM NOTIFICATION", "<command-name", "<local-command", "<command-message",
            "<command-args", "Caveat:", "<artifact-content-authored-by-others", "<bash-input>", "<bash-stdout>",
            "<bash-stderr>", "This session is being continued")


class Step2(ScanCase):
    def rows(self, records):
        return self.msgs(self.p, self.run_one(records))

    def block(self, role, content, **more):
        r = {"type": role, "uuid": self.uid(), "timestamp": "2026-12-02T09:00:00.000Z",
             "message": {"role": role, "content": content}}
        r.update(more)
        return r

    def docsize_matches(self):
        a = self.iq(self.p, "SELECT count(*) AS n FROM msgs_fts_docsize")[0]["n"]
        b = self.iq(self.p, "SELECT count(*) AS n FROM msgs")[0]["n"]
        self.assertEqual(a, b)

    def off(self, path):
        return self.iq(self.p, "SELECT off FROM files WHERE path = ?", (path,))[0]["off"]

    # S6A2-A
    def test_S6A2_A_one_row_for_user_and_assistant(self):
        self.assertEqual(self.rows([self.user("a question"), self.assistant("an answer")]),
                         [(1, "user", "a question"), (2, "assistant", "an answer")])

    def test_S6A2_A_user_record_with_text_and_tool_result_gives_two_rows(self):
        record = self.block("user", [{"type": "text", "text": "typed part"},
                                     {"type": "tool_result", "tool_use_id": "t", "content": "result part"}])
        self.assertEqual(self.rows([record]), [(1, "tool", "result part"), (1, "user", "typed part")])

    def one_skipped(self, record):
        self.assertEqual(self.rows([record, self.user("kept")]), [(2, "user", "kept")])

    def test_S6A2_A_isMeta_record_gives_no_row(self):
        self.one_skipped(self.user("meta text", isMeta=True))

    def test_S6A2_A_compact_summary_gives_no_row(self):
        self.one_skipped(self.user("summary text", isCompactSummary=True))

    def test_S6A2_A_other_types_give_no_row(self):
        message = {"role": "user", "content": "text of another type"}
        records = [{"type": t, "uuid": "x-" + t, "message": message}
                   for t in ("system", "ai-title", "attachment", "summary")]
        self.assertEqual(self.rows(records + [self.user("kept")]), [(5, "user", "kept")])

    def test_S6A2_A_record_without_message_object_gives_no_row(self):
        self.one_skipped({"type": "user", "uuid": "x-1", "content": "no message object"})

    def test_S6A2_A_line_that_is_no_json_object_gives_no_row(self):
        self.assertEqual(self.rows(["not json\n", "[1,2]\n", "\n", self.user("kept")]), [(4, "user", "kept")])

    def test_S6A2_A_chat_of_another_primary_project_gives_no_row(self):
        other = self.project("capsule-corp", "CC")
        self.chat("s-other-0002", other, [self.user("of the other project")])
        path = self.run_one([self.user("own")])
        self.assertEqual(self.paths(self.p), [path])

    def test_S6A2_A_columns_path_line_uuid_ts(self):
        path = self.run_one([self.user("a question", uuid="u-abc", ts="2026-12-01T03:04:05.678Z")])
        self.assertEqual(self.iq(self.p, "SELECT path, line, uuid, ts FROM msgs"),
                         [{"path": path, "line": 1, "uuid": "u-abc", "ts": "2026-12-01T03:04:05.678Z"}])

    def test_S6A2_A_missing_uuid_and_timestamp_are_null(self):
        self.run_one([{"type": "user", "message": {"role": "user", "content": "bare"}}])
        self.assertEqual(self.iq(self.p, "SELECT uuid, ts FROM msgs"), [{"uuid": None, "ts": None}])

    def test_S6A2_A_two_rows_of_a_record_share_line_uuid_ts(self):
        self.run_one([self.assistant("text", uuid="a-1", tools=[("Bash", {"command": "ls"})])])
        rows = self.iq(self.p, "SELECT line, uuid, ts FROM msgs")
        self.assertEqual(len(rows), 2)
        self.assertEqual(rows[0], rows[1])

    # S6A2-B
    def test_S6A2_B_user_text_blocks_are_joined(self):
        record = self.block("user", [{"type": "text", "text": "one"}, {"type": "text", "text": "two"}])
        self.assertEqual(self.rows([record]), [(1, "user", "one\ntwo")])

    def test_S6A2_B_system_reminders_are_removed_shortest_match(self):
        text = ("left <system-reminder>a\nb</system-reminder>middle"
                "<system-reminder>c</system-reminder> right")
        self.assertEqual(self.rows([self.user(text)]), [(1, "user", "left middle right")])

    def test_S6A2_B_user_text_is_trimmed(self):
        self.assertEqual(self.rows([self.user(" \n\t padded \n ")]), [(1, "user", "padded")])

    def test_S6A2_B_empty_user_text_gives_no_row(self):
        self.one_skipped(self.user("  <system-reminder>only</system-reminder>  "))

    def test_S6A2_B_wrapper_prefixes_give_no_row(self):
        records = [self.user(prefix + " and some text") for prefix in PREFIXES]
        self.assertEqual(self.rows(records + [self.user("kept")]), [(13, "user", "kept")])

    def test_S6A2_B_assistant_blocks_joined_and_trimmed(self):
        record = self.block("assistant", [{"type": "text", "text": "  one"}, {"type": "text", "text": "two \n"}])
        self.assertEqual(self.rows([record]), [(1, "assistant", "one\ntwo")])

    def test_S6A2_B_thinking_block_is_no_text(self):
        self.one_skipped(self.block("assistant", [{"type": "thinking", "thinking": "private thought"}]))

    def test_S6A2_B_empty_assistant_text_gives_no_row(self):
        self.one_skipped(self.assistant("   "))

    def test_S6A2_B_tool_use_segment_has_name_and_input(self):
        rows = self.rows([self.assistant(None, tools=[("Grep", {"pattern": "needle words 42"})])])
        self.assertEqual([r[:2] for r in rows], [(1, "tool")])
        self.assertTrue(rows[0][2].startswith("Grep {"))
        self.assertIn("needle words 42", rows[0][2])

    def test_S6A2_B_tool_segments_join_in_block_order(self):
        rows = self.rows([self.tool_result("first result", "second result")])
        self.assertEqual(rows, [(1, "tool", "first result\nsecond result")])

    def test_S6A2_B_tool_result_list_content_is_joined(self):
        content = [{"type": "text", "text": "part one"}, {"type": "text", "text": "part two"}]
        self.assertEqual(self.rows([self.tool_result(content)]), [(1, "tool", "part one\npart two")])

    def test_S6A2_B_each_tool_segment_is_cut_to_4000_bytes(self):
        rows = self.rows([self.tool_result("a" * 5000, "b" * 4500)])
        self.assertEqual(rows, [(1, "tool", "a" * 4000 + "\n" + "b" * 4000)])

    def test_S6A2_B_tool_cut_is_at_a_character_boundary(self):
        rows = self.rows([self.tool_result("x" * 3999 + "é" * 10)])
        self.assertEqual(rows, [(1, "tool", "x" * 3999)])

    def test_S6A2_B_empty_tool_segment_is_left_out(self):
        self.assertEqual(self.rows([self.tool_result("", "full", "")]), [(1, "tool", "full")])

    def test_S6A2_B_no_tool_segment_gives_no_row(self):
        self.one_skipped(self.tool_result(""))

    # S6A2-C
    def test_S6A2_C_line_numbers_count_lines_without_rows(self):
        records = [self.user("m", isMeta=True), self.user("s", isCompactSummary=True), self.user("Caveat: w"),
                   {"type": "ai-title", "aiTitle": "t"}, {"type": "system", "uuid": "y"}, "broken\n",
                   self.user("typed")]
        self.assertEqual(self.rows(records), [(7, "user", "typed")])

    def test_S6A2_C_half_line_gives_no_row(self):
        half = json.dumps(self.user("not finished"))
        path = self.run_one([self.user("whole"), half])
        self.assertEqual(self.msgs(self.p, path), [(1, "user", "whole")])
        self.assertEqual(self.off(path), os.path.getsize(path) - len(half.encode("utf-8")))

    def test_S6A2_C_files_row_values(self):
        path = self.chat("s-one-0001", self.p, [self.user("whole")], chain="chain-first-0001")
        self.index(self.p)
        size = os.path.getsize(path)
        self.assertEqual(self.iq(self.p, "SELECT sid, chain, agent, off, size, meaning_off FROM files"),
                         [{"sid": "s-one-0001", "chain": "chain-first-0001", "agent": None, "off": size,
                           "size": size, "meaning_off": 0}])

    def test_S6A2_C_file_with_no_whole_line(self):
        self.run_one(["{\"type\":\"us"])
        self.assertEqual(self.iq(self.p, "SELECT * FROM msgs"), [])
        self.assertIn([r["off"] for r in self.iq(self.p, "SELECT off FROM files")], ([], [0]))

    # S6A2-D
    def second(self, now="2026-12-02T10:30:00Z"):
        self.index(self.p, 2, now=now)

    def all_rows(self):
        return self.iq(self.p, "SELECT * FROM msgs ORDER BY id")

    def test_S6A2_D_append_adds_rows_and_keeps_old_ones(self):
        path = self.run_one([self.user("old"), {"type": "ai-title", "aiTitle": "t"}])
        before = self.all_rows()
        self.write(path, [self.user("new")])
        self.second()
        self.assertEqual(self.msgs(self.p, path), [(1, "user", "old"), (3, "user", "new")])
        self.assertEqual(self.all_rows()[:1], before)

    def test_S6A2_D_nothing_new_changes_no_row(self):
        self.run_one([self.user("old")])
        before = self.all_rows()
        self.second()
        self.assertEqual(self.all_rows(), before)

    def test_S6A2_D_shorter_file_is_indexed_again(self):
        path = self.run_one([self.user("the first long original line"), self.user("another original line")])
        self.write(path, [self.user("fresh")], how="w")
        self.second()
        self.assertEqual(self.msgs(self.p, path), [(1, "user", "fresh")])
        self.assertEqual(self.off(path), os.path.getsize(path))
        self.docsize_matches()

    def test_S6A2_D_shorter_file_keeps_rows_of_other_paths(self):
        other = self.chat("s-two-0002", self.p, [self.user("untouched")])
        path = self.run_one([self.user("original line that is long"), self.user("second original")])
        before = self.iq(self.p, "SELECT * FROM msgs WHERE path = ?", (other,))
        self.write(path, [self.user("fresh")], how="w")
        self.second()
        self.assertEqual(self.iq(self.p, "SELECT * FROM msgs WHERE path = ?", (other,)), before)

    def test_S6A2_D_file_cut_to_zero_bytes_loses_its_rows(self):
        path = self.run_one([self.user("gone soon")])
        self.write(path, [], how="w")
        self.second()
        self.assertEqual(self.msgs(self.p, path), [])
        self.docsize_matches()

    def test_S6A2_D_deleted_file_keeps_its_rows(self):
        path = self.run_one([self.user("stays")])
        files = self.iq(self.p, "SELECT * FROM files")
        before = self.all_rows()
        os.remove(path)
        self.second()
        self.assertEqual(self.all_rows(), before)
        self.assertEqual(self.iq(self.p, "SELECT * FROM files"), files)

    # S6A2-E
    def test_S6A2_E_each_word_gives_the_row_id(self):
        self.run_one([self.user("violet otter harbour")])
        ids = [r["id"] for r in self.iq(self.p, "SELECT id FROM msgs")]
        for word in ("violet", "otter", "harbour"):
            self.assertEqual(self.fts(self.p, word), ids)

    def test_S6A2_E_word_of_a_deleted_row_gives_nothing(self):
        path = self.run_one([self.user("vanishing marmot with more words here")])
        self.write(path, [self.user("tiny")], how="w")
        self.second()
        self.assertEqual(self.fts(self.p, "marmot"), [])

    def test_S6A2_E_marks_on_letters_do_not_count(self):
        self.run_one([self.user("the café is open")])
        self.assertEqual(len(self.fts(self.p, "cafe")), 1)

    # S6A2-F
    def masked(self, make, role):
        keys = fake_keys()
        path = self.run_one([make(plain) for _, plain, _, _ in keys])
        self.assertEqual(self.msgs(self.p, path), [(n, role, key[3]) for n, key in enumerate(keys, 1)])

    def test_S6A2_F_keys_in_user_text_are_masked(self):
        self.masked(self.user, "user")

    def test_S6A2_F_keys_in_assistant_text_are_masked(self):
        self.masked(self.assistant, "assistant")

    def test_S6A2_F_keys_in_tool_result_are_masked(self):
        self.masked(self.tool_result, "tool")

    def test_S6A2_F_key_after_line_break_in_tool_input_is_masked(self):
        kind, _, secret, _ = fake_keys()[1]
        rows = self.rows([self.assistant(None, tools=[("Bash", {"command": "echo\n" + secret})])])
        self.assertIn("[REDACTED:%s]" % kind, rows[0][2])
        self.assertNotIn(secret, rows[0][2])

    def test_S6A2_F_key_across_byte_4000_is_masked_before_the_cut(self):
        kind, _, secret, _ = fake_keys()[0]
        rows = self.rows([self.tool_result("x" * 3990 + " " + secret + " and more text after the key")])
        want = ("x" * 3990 + " [REDACTED:%s] and more text after the key" % kind)[:4000]
        self.assertEqual(rows, [(1, "tool", want)])

    def keys_run(self):
        keys = fake_keys()
        self.run_one([self.user(plain) for _, plain, _, _ in keys])
        return [secret.encode("utf-8") for _, _, secret, _ in keys]

    def test_S6A2_F_no_raw_key_in_recall_files(self):
        secrets = self.keys_run()
        data = self.recall_bytes_of()
        for secret in secrets:
            self.assertFalse(secret in data)

    def test_S6A2_F_no_raw_key_in_the_log(self):
        secrets = self.keys_run()
        with open(os.path.join(self.home, "logs", "events.jsonl"), "rb") as f:
            data = f.read()
        for secret in secrets:
            self.assertFalse(secret in data)

    # S6A2-G
    def test_S6A2_G_job_with_no_chat_file_ends_done(self):
        self.index(self.p)
        self.assertEqual(self.iq(self.p, "SELECT * FROM msgs"), [])


if __name__ == "__main__":
    unittest.main()
