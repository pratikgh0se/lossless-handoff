import os
import unittest

from s6a_helper import OPEN_CUT, IndexCase, open_text

A = IndexCase.SID
T1 = "cccc3333-0000-4000-8000-00000000000c"
T2 = "cccc3333-9999-4000-8000-00000000000d"
T3 = "cccc3333-5555-4000-8000-00000000000e"
HEAD = "aaaa1111:%d 2026-12-02 10:00 %s\n"


def block(line, text, role="user"):
    return HEAD % (line, role) + text + "\n\n"


class Base(IndexCase):
    def raw(self, *ids, **kw):
        code, raw = self.pa_bytes("open", *ids, "--project", "LH", **kw)
        self.assertEqual(code, 0)
        return raw.decode("utf-8")


class Step7Text(Base):
    # S6A7-A
    def test_S6A7_A_heading_text_and_empty_line_with_no_chat_file(self):
        self.build(["first\nsecond"])
        self.assertFalse(os.path.exists(self.chat_path(A)))
        self.assertEqual(self.raw("aaaa1111:1"), block(1, "first\nsecond"))

    def test_S6A7_A_argument_order(self):
        self.build(["one", "two"])
        self.assertEqual(self.raw("aaaa1111:2", "aaaa1111:1"), block(2, "two") + block(1, "one"))

    def test_S6A7_A_repeated_id_is_printed_twice(self):
        self.build(["one"])
        self.assertEqual(self.raw("aaaa1111:1", "aaaa1111:1"), block(1, "one") * 2)

    def test_S6A7_A_tool_row_is_last(self):
        self.build([{"line": 4, "role": "tool", "text": "ran"}, {"line": 4, "role": "assistant", "text": "said"}])
        self.assertEqual(self.raw("aaaa1111:4"), block(4, "said", "assistant") + block(4, "ran", "tool"))

    def test_S6A7_A_heading_keeps_the_id_of_the_caller(self):
        self.build(["one"])
        self.assertEqual(self.raw("aaaa:1"), "aaaa:1 2026-12-02 10:00 user\none\n\n")

    def test_S6A7_A_time_in_PA_TZ(self):
        self.build([{"text": "one", "ts": "2026-12-02T09:15:00.000Z"}])
        self.assertEqual(self.raw("aaaa1111:1", PA_TZ="Asia/Kolkata"),
                         "aaaa1111:1 2026-12-02 14:45 user\none\n\n")

    def test_S6A7_A_control_bidi_and_invisible_characters_are_blanks(self):
        text = "a\x1bb\rc\x7fd\x85e\u061cf\u200eg\u2028h\u202ei\u2066j\u00adk\u200bl\ufeffm\U000e0041n\x01\x9fo"
        self.build([text])
        self.assertEqual(self.raw("aaaa1111:1"), block(1, "a b c d e f g h i j k l m n  o"))

    def test_S6A7_A_newline_and_tab_stay(self):
        self.build(["a\tb\n\n\tc"])
        self.assertEqual(self.raw("aaaa1111:1"), block(1, "a\tb\n\n\tc"))

    def guarded(self, line, want):
        self.build(["x\n" + line + "\ny"])
        self.assertEqual(self.raw("aaaa1111:1"), block(1, "x\n" + want + "\ny"))

    def test_S6A7_A_heading_form_line_gets_prefix(self):
        line = "bbbb2222:9 2020-01-02 03:04 assistant"
        self.guarded(line, "| " + line)

    def test_S6A7_A_subagent_heading_form_line_gets_prefix(self):
        line = "a_b-1/c_d-2:12 2026-12-02 09:15 tool"
        self.guarded(line, "| " + line)

    def test_S6A7_A_longer_line_gets_no_prefix(self):
        line = "bbbb2222:9 2020-01-02 03:04 user said this"
        self.guarded(line, line)

    def test_S6A7_A_prefixed_line_is_printed_as_it_is(self):
        line = "| bbbb2222:9 2020-01-02 03:04 user"
        self.guarded(line, line)

    def test_S6A7_A_held_lock_does_not_block(self):
        self.build(["one"])
        with self.held_lock(self.p):
            self.assertEqual(self.raw("aaaa1111:1"), block(1, "one"))

    # S6A7-B
    def cut(self, text, start, b):
        self.build([text])
        want = HEAD % (1, "user") + start + "\n[bytes 0-%d of %d]\n\n" % (b, len(text.encode("utf-8")))
        self.assertEqual(self.raw("aaaa1111:1"), want)

    def test_S6A7_B_long_text_is_cut_at_15000_bytes(self):
        self.cut("z" * 16000, "z" * 15000, 15000)

    def test_S6A7_B_cut_at_a_character_boundary(self):
        self.cut("x" + "é" * 9000, "x" + "é" * 7499, 14999)

    def test_S6A7_B_text_of_15000_bytes_is_whole(self):
        self.build(["z" * 15000])
        self.assertEqual(self.raw("aaaa1111:1"), block(1, "z" * 15000))

    def test_S6A7_B_counts_stored_bytes_before_print_rule(self):
        head = "bbbb2222:9 2020-01-02 03:04 user\n"
        text = head + "\x85" * 100 + "z" * 16000
        self.cut(text, open_text(head + "\x85" * 100 + "z" * (15000 - len(head) - 200)), 15000)

    # S6A7-C
    def test_S6A7_C_ten_ids_are_accepted(self):
        self.build(["one"])
        self.assertEqual(self.raw(*["aaaa1111:1"] * 10), block(1, "one") * 10)

    def test_S6A7_C_eleven_ids(self):
        self.build(["one"])
        self.usage("open", *["aaaa1111:1"] * 11)

    def test_S6A7_C_no_id(self):
        self.build(["one"])
        self.usage("open")

    def test_S6A7_C_output_of_45000_bytes_is_whole(self):
        over = len(block(1, "").encode("utf-8"))
        texts = ["z" * (15000 - over)] * 3
        self.build(texts)
        want = "".join(block(n, t) for n, t in enumerate(texts, 1))
        self.assertEqual(len(want), 45000)
        self.assertEqual(self.raw("aaaa1111:1", "aaaa1111:2", "aaaa1111:3"), want)

    def test_S6A7_C_long_output_is_cut_at_a_character_boundary(self):
        # The one-byte tail moves the fourth block by an odd count, so one of the two cuts falls inside a character.
        tail = ("\n" + OPEN_CUT + "\n").encode("utf-8")
        self.build(["é" * 7000, "é" * 7000 + "x"])
        for line, text in ((1, "é" * 7000), (2, "é" * 7000 + "x")):
            full = (block(line, text) * 4).encode("utf-8")
            start = full[:45000 - len(tail)].decode("utf-8", "ignore").encode("utf-8")
            code, raw = self.pa_bytes("open", *["aaaa1111:%d" % line] * 4, "--project", "LH")
            self.assertEqual((code, raw), (0, start + tail))


class Step7Ids(Base):
    def setUp(self):
        super().setUp()
        files, msgs = [], []
        for sid, agent, text in ((A, None, "main"), (A, "f00dcafe1234", "agent"), (T2, None, "twin two"),
                                 (T1, None, "twin one"), (T3, None, "twin three"), ("abc", None, "short"),
                                 ("abcd", None, "longer")):
            path = self.agent_path(sid, agent) if agent else self.chat_path(sid)
            files.append({"path": path, "sid": sid, "agent": agent})
            msgs.append({"path": path, "line": 1, "role": "user", "text": text})
        self.make_index(self.p, files, msgs)

    def shown(self, hit, text):
        return "%s 2026-12-02 10:00 user\n%s\n\n" % (hit, text)

    # S6A7-D
    def test_S6A7_D_no_row_at_the_line(self):
        self.assertEqual(self.raw("aaaa1111:99"), "aaaa1111:99 not found\n")

    def test_S6A7_D_prefix_of_no_file(self):
        self.assertEqual(self.raw("ffff0000:1"), "ffff0000:1 not found\n")

    def test_S6A7_D_agent_prefix_of_no_file(self):
        self.assertEqual(self.raw("aaaa1111/beef:1"), "aaaa1111/beef:1 not found\n")

    def test_S6A7_D_ambiguous_prefix_lists_full_sids_in_order(self):
        self.assertEqual(self.raw("cccc3333:1"), "cccc3333:1 ambiguous: %s %s %s\n" % (T1, T3, T2))

    def test_S6A7_D_other_ids_are_printed(self):
        self.assertEqual(self.raw("aaaa1111:99", "aaaa1111:1", "cccc3333:1"),
                         "aaaa1111:99 not found\n" + self.shown("aaaa1111:1", "main") +
                         "cccc3333:1 ambiguous: %s %s %s\n" % (T1, T3, T2))

    def bad(self, arg):
        self.usage("open", "aaaa1111:1", arg)

    def test_S6A7_D_id_with_no_line(self):
        self.bad("aaaa1111")

    def test_S6A7_D_id_with_a_letter_as_line(self):
        self.bad("aaaa1111:x")

    def test_S6A7_D_id_with_a_blank(self):
        self.bad("aaaa 1111:3")

    def test_S6A7_D_id_with_no_sid(self):
        self.bad(":3")

    # S6A7-E
    def test_S6A7_E_whole_sid_fits_only_itself(self):
        self.assertEqual(self.raw("abc:1"), self.shown("abc:1", "short"))

    def test_S6A7_E_no_agent_part_names_the_main_file(self):
        self.assertEqual(self.raw("aaaa1111:1"), self.shown("aaaa1111:1", "main"))

    def test_S6A7_E_agent_prefix_names_the_agent_file(self):
        self.assertEqual(self.raw("aaaa1111/f00d:1"), self.shown("aaaa1111/f00d:1", "agent"))


class Step7Project(Base):
    # S6A7-F
    def test_S6A7_F_project_flag_picks_the_index(self):
        other = self.project("capsule-corp", "CC")
        self.build(["of the first"])
        self.build(["of the second"], project=other)
        code, out = self.open("aaaa1111:1", project=other)
        self.assertEqual((code, out), (0, block(1, "of the second")))

    def test_S6A7_F_unknown_prefix_is_no_project(self):
        self.build(["one"])
        code, out, err = self.pa("open", "aaaa1111:1", "--project", "ZZ")
        self.assertEqual((code, out), (2, ""))
        self.assertTrue(err.startswith("pa: no_project"))

    # S6A7-G
    def missing(self):
        return self.pa("open", "aaaa1111:1", "--project", "LH", PA_RECALL_WAIT_S="1")

    def test_S6A7_G_no_index_exits_3_and_queues(self):
        code, out, err = self.missing()
        self.assertEqual((code, out), (3, ""))
        self.assertIn("index_not_built", err)
        self.assertEqual(len(err.splitlines()), 1)
        self.assertEqual([(j["status"], j["sid"], j["trigger"]) for j in self.index_jobs(self.p)],
                         [("queued", None, ["recall"])])

    def test_S6A7_G_second_run_joins_the_job(self):
        self.assertEqual(self.missing()[0], 3)
        first = [j["id"] for j in self.index_jobs(self.p)]
        self.assertEqual(self.missing()[0], 3)
        self.assertEqual([j["id"] for j in self.index_jobs(self.p)], first)
        self.assertEqual(len(first), 1)

    def test_S6A7_G_bad_id_with_no_index_queues_no_job(self):
        self.assert_usage(self.pa("open", "aaaa1111", "--project", "LH", PA_RECALL_WAIT_S="1"), "open")
        self.assertEqual(self.index_jobs(self.p), [])

    # S6A7-H
    def declined(self):
        self.build(["one"])
        self.chat(A, self.p, [], role="declined")

    def test_S6A7_H_declined_chain_is_not_found(self):
        self.declined()
        self.assertEqual(self.raw("aaaa1111:1"), "aaaa1111:1 not found\n")

    def test_S6A7_H_rows_of_declined_chain_stay(self):
        self.declined()
        self.raw("aaaa1111:1")
        self.assertEqual(len(self.iq(self.p, "SELECT id FROM msgs")), 1)


if __name__ == "__main__":
    unittest.main()
