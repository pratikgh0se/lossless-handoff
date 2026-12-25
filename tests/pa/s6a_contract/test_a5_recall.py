import os
import unittest

from s6a_helper import HIT_RE, RECALL_CUT, WORD_ONLY, IndexCase, at, fake_keys, flat

FILLER = ["plain filler row number %d with other words" % n for n in range(30)]


class Step5Command(IndexCase):
    def setUp(self):
        super().setUp()
        self.build(["the gateway is here", "nothing else"])

    def run_(self, *args):
        return self.pa("recall", *args, "--project", "LH")

    def mode_line(self, reason, *flags):
        code, out, _ = self.run_("gateway", *flags)
        self.assertEqual(code, 0)
        self.assertEqual(out, WORD_ONLY % reason +
                         "\naaaa1111:1 2026-12-02 10:00 user [word]: the gateway is here\n")

    # S6A5-A
    def test_S6A5_A_first_line_with_no_mode(self):
        self.mode_line("no_vectors")

    def test_S6A5_A_first_line_mode_word(self):
        self.mode_line("mode_word", "--mode", "word")

    def test_S6A5_A_first_line_mode_hybrid(self):
        self.mode_line("no_vectors", "--mode", "hybrid")

    def test_S6A5_A_first_line_mode_meaning(self):
        self.mode_line("no_vectors", "--mode", "meaning")

    def test_S6A5_A_search_is_the_same_command(self):
        a = self.run_("gateway")
        b = self.pa("search", "gateway", "--project", "LH")
        self.assertEqual(a[0], 0)
        self.assertEqual(a[:2], b[:2])

    def test_S6A5_A_flag_before_pattern_with_equals(self):
        a = self.run_("gateway")
        b = self.pa("recall", "--project", "LH", "--limit=5", "gateway")
        self.assertEqual(a[0], 0)
        self.assertEqual(a[:2], b[:2])

    def test_S6A5_A_held_lock_does_not_block(self):
        a = self.run_("gateway")
        with self.held_lock(self.p):
            b = self.run_("gateway")
        self.assertEqual(a[0], 0)
        self.assertEqual(a[:2], b[:2])

    # S6A5-E
    def test_S6A5_E_limit_51(self):
        self.usage("recall", "gateway", "--limit", "51")

    def test_S6A5_E_limit_0(self):
        self.usage("recall", "gateway", "--limit", "0")

    def test_S6A5_E_limit_negative(self):
        self.usage("recall", "gateway", "--limit", "-1")

    def test_S6A5_E_limit_not_a_number(self):
        self.usage("recall", "gateway", "--limit", "x")

    def test_S6A5_E_unknown_mode(self):
        self.usage("recall", "gateway", "--mode", "fast")

    def test_S6A5_E_no_pattern(self):
        self.usage("recall")

    def test_S6A5_E_pattern_with_no_token(self):
        self.usage("recall", "a ?")

    def test_S6A5_E_empty_pattern(self):
        self.usage("recall", "")

    def test_S6A5_E_one_of_two_patterns_has_no_token(self):
        self.usage("recall", "gateway", "a ?")

    def test_S6A5_E_no_hit(self):
        self.assertEqual(self.run_("xylophone")[:2], (0, "0 hits\n"))


class Step5Tokens(IndexCase):
    def found(self, texts, pattern, want):
        self.build(texts)
        code, _, hits, out = self.recall(pattern, project=self.p)
        self.assertEqual(code, 0)
        self.assertEqual(sorted(int(h["line"]) for h in hits), want)

    # S6A5-B
    def test_S6A5_B_every_token_must_match(self):
        self.found(["gateway at nightfall", "gateway only", "night only"], "gateway night", [1])

    def test_S6A5_B_last_token_is_a_prefix(self):
        self.found(["the gateway restarts"], "gateway resta", [1])

    def test_S6A5_B_earlier_token_is_no_prefix(self):
        self.found(["restarts and gateway"], "resta gateway", [])

    def test_S6A5_B_marks_on_letters(self):
        self.found(["the café menu"], "cafe menu", [1])

    def test_S6A5_B_case_and_trailing_point(self):
        self.found(["staging port"], "STAGING Port.", [1])

    def test_S6A5_B_stop_word_is_a_token(self):
        self.found(["the walrus", "a walrus"], "the walrus", [1])

    def test_S6A5_B_missing_stop_word_gives_no_hit(self):
        self.found(["walrus here"], "is walrus", [])

    def test_S6A5_B_numbers_count(self):
        self.found(["port 9090", "port 8080"], "port 9090", [1])

    def test_S6A5_B_single_digit_is_kept(self):
        self.found(["worker 7", "worker 8"], "worker 7", [1])

    def test_S6A5_B_repeated_token(self):
        self.found(["one gateway"], "gateway gateway", [1])

    def test_S6A5_B_apostrophe_splits_a_word(self):
        self.found(["don't stop", "don’t go", "other"], "don't", [1, 2])

    def test_S6A5_B_underscore_splits(self):
        self.found(["rename foo_bar", "only foo here"], "foo_bar", [1])

    def test_S6A5_B_dot_and_dash_split(self):
        self.found(["edit file-name.go", "file and name"], "file-name.go", [1])

    def test_S6A5_B_identifier_in_capitals(self):
        self.found(["set PA_HOME first", "set pa_home now"], "PA_HOME", [1, 2])

    def test_S6A5_B_path(self):
        self.found(["see internal/cli/open.go now", "see internal/cli/hook.go"], "internal/cli/open.go", [1])


class Step5Order(IndexCase):
    def oracle(self, pattern):
        """The msgs ids of one pattern, best first, with the bm25 value."""
        query = " ".join('"%s"' % w for w in pattern.split()) + "*"
        rows = self.iq(self.p, "SELECT rowid AS id, bm25(msgs_fts) AS b FROM msgs_fts WHERE msgs_fts MATCH ? "
                               "ORDER BY 2", (query,))
        for a, b in zip(rows, rows[1:]):
            self.assertTrue(abs(a["b"] - b["b"]) >= 0.01, "fixture: bm25 values too close")
        return [r["id"] for r in rows]

    def id_of_lines(self, ids):
        by_id = {r["id"]: r["line"] for r in self.iq(self.p, "SELECT id, line FROM msgs")}
        return [by_id[i] for i in ids]

    # S6A5-C
    def test_S6A5_C_one_pattern_in_bm25_order(self):
        texts = ["kiwi " + "longword " * 25, "kiwi kiwi kiwi", "kiwi and a few more words here"] + FILLER
        self.build([{"text": t, "ts": at(30 - n if n < 30 else 0)} for n, t in enumerate(texts)])
        self.assertEqual(self.lines("kiwi"), self.id_of_lines(self.oracle("kiwi")))

    def test_S6A5_C_equal_bm25_later_ts_first(self):
        rows = [{"text": "same kiwi text", "ts": at(n)} for n in (2, 9, 5)]
        self.build(rows + FILLER)
        self.assertEqual(self.lines("kiwi"), [2, 3, 1])

    def rrf_rows(self):
        texts = ["mango mango mango", "papaya papaya papaya papaya", "mango mango and some", "papaya papaya and some more",
                 "mango papaya " + "longword " * 20] + FILLER
        self.build([{"text": t, "ts": at(n)} for n, t in enumerate(texts)])

    def test_S6A5_C_several_patterns_in_rrf_order(self):
        self.rrf_rows()
        score = {}
        for pattern in ("mango", "papaya"):
            for rank, i in enumerate(self.oracle(pattern), 1):
                score[i] = score.get(i, 0) + 1 / (60 + rank)
        ts = {r["id"]: r["ts"] for r in self.iq(self.p, "SELECT id, ts FROM msgs")}
        want = sorted(score, key=lambda i: (score[i], ts[i]), reverse=True)
        self.assertEqual(self.lines("mango", "papaya"), self.id_of_lines(want))

    def test_S6A5_C_row_in_two_lists_is_one_hit(self):
        self.rrf_rows()
        self.assertEqual(sorted(self.lines("mango", "papaya")), [1, 2, 3, 4, 5])

    def test_S6A5_C_each_list_is_cut_to_the_top_50(self):
        # Line 2 is last (56th) in the list of the second pattern, so only its first list counts.
        texts = ["mango mango mango", "mango papaya " + "longword " * 60]
        texts += [{"text": "papaya", "ts": at(n)} for n in range(55)]
        self.build(texts + FILLER * 4)
        lines = self.lines("mango", "papaya", "--limit", "50")
        self.assertIn(1, lines)
        self.assertTrue(2 not in lines or lines.index(1) < lines.index(2))

    def test_S6A5_C_limit_cuts_after_the_merge(self):
        self.rrf_rows()
        self.assertEqual(self.lines("mango", "papaya", "--limit", "1"), [5])

    # S6A5-E
    def many(self):
        self.build([{"text": "lemur row", "ts": at(n)} for n in range(55)])

    def test_S6A5_E_default_limit_20(self):
        self.many()
        self.assertEqual(len(self.hits("lemur")), 20)

    def test_S6A5_E_limit_50(self):
        self.many()
        self.assertEqual(len(self.hits("lemur", "--limit", "50")), 50)

    def test_S6A5_E_limit_1(self):
        self.many()
        self.assertEqual(len(self.hits("lemur", "--limit", "1")), 1)

    # S6A5-F
    def test_S6A5_F_output_is_cut_at_whole_lines(self):
        text = ("lemur " + "padding " * 50)[:300]
        self.build([{"text": text, "ts": at(n)} for n in range(50)])
        code, raw = self.pa_bytes("recall", "lemur", "--limit", "50", "--project", "LH")
        self.assertEqual(code, 0)
        self.assertTrue(11500 < len(raw) <= 12000)
        lines = raw.decode("utf-8").split("\n")
        self.assertEqual(lines.pop(), "")
        self.assertEqual((lines[0], lines[-1]), (WORD_ONLY % "no_vectors", RECALL_CUT))
        matches = [HIT_RE.fullmatch(line) for line in lines[1:-1]]
        self.assertTrue(all(matches))
        self.assertEqual([int(m.group("line")) for m in matches], list(range(50, 50 - len(matches), -1)))


class Step5Snippet(IndexCase):
    def snippet(self, text, word="quokka"):
        self.build([text])
        hits = self.hits(word)
        self.assertEqual(len(hits), 1)
        return hits[0]["snippet"]

    def raw_snippet(self, text, *patterns):
        self.build([text])
        code, raw = self.pa_bytes("recall", *patterns, "--project", "LH")
        self.assertEqual(code, 0)
        lines = raw.decode("utf-8").split("\n")
        self.assertEqual(len(lines), 3)
        m = HIT_RE.fullmatch(lines[1])
        self.assertIsNotNone(m)
        return m.group("snippet")

    # S6A5-D
    def test_S6A5_D_time_in_PA_TZ(self):
        self.build([{"text": "quokka", "ts": "2026-12-02T09:15:00.000Z"}])
        self.assertEqual(self.hits("quokka", PA_TZ="Asia/Kolkata")[0]["time"], "2026-12-02 14:45")

    def test_S6A5_D_two_rows_of_one_line_are_two_hits(self):
        self.build([{"line": 4, "role": "assistant", "text": "quokka said"},
                    {"line": 4, "role": "tool", "text": "quokka ran"}])
        self.assertEqual(sorted((h["id"], h["role"]) for h in self.hits("quokka")),
                         [("aaaa1111:4", "assistant"), ("aaaa1111:4", "tool")])

    def blanks(self, chars):
        text = "quokka" + "".join("%sw" % c for c in chars) + " end"
        self.assertEqual(self.raw_snippet(text, "quokka"), flat(text))

    def test_S6A5_D_control_characters_are_blanks(self):
        self.blanks("\x01\t\n\r\x1b\x7f\x80\x85\x9f")

    def test_S6A5_D_line_separators_and_bidi_marks_are_blanks(self):
        self.blanks("\u061c\u200e\u200f\u2028\u2029\u202a\u202e\u2066\u2069")

    def test_S6A5_D_invisible_characters_are_blanks(self):
        self.blanks("\u00ad\u200b\u200d\u2060\ufeff\U000e0001\U000e007f")

    def test_S6A5_D_blanks_are_not_joined_or_trimmed(self):
        self.assertEqual(self.raw_snippet("  quokka \n\n  end  ", "quokka"), "  quokka     end  ")

    def test_S6A5_D_text_of_300_bytes_is_whole(self):
        text = ("quokka " + "word " * 80)[:300]
        self.assertEqual(self.raw_snippet(text, "quokka"), text)

    def test_S6A5_D_long_text_gives_a_part_with_the_token(self):
        text = "é" * 400 + " quokka " + "ü" * 400
        snippet = self.raw_snippet(text, "quokka")
        self.assertLessEqual(len(snippet.encode("utf-8")), 300)
        self.assertIn(snippet, flat(text))
        self.assertIn("quokka", snippet)

    def test_S6A5_D_first_typed_pattern_places_the_snippet(self):
        text = "alpaca " + "word " * 150 + "bison " + "word " * 100
        self.assertIn("bison", self.raw_snippet(text, "bison", "alpaca"))

    def test_S6A5_D_first_pattern_that_matches_places_the_snippet(self):
        text = "word " * 150 + "alpaca " + "word " * 100
        self.assertIn("alpaca", self.raw_snippet(text, "zebu", "alpaca"))

    # S6A5-G
    def test_S6A5_G_masked_rows_show_no_key_part(self):
        keys = fake_keys()
        self.build(["quokka " + masked for _, _, _, masked in keys])
        code, _, hits, out = self.recall("quokka", project=self.p)
        self.assertEqual((code, len(hits)), (0, len(keys)))
        for _, _, secret, _ in keys:
            self.assertFalse(secret in out)


class Step5Ids(IndexCase):
    def index_of(self, files):
        """files: (sid, agent, text)."""
        rows, msgs = [], []
        for sid, agent, text in files:
            path = self.agent_path(sid, agent) if agent else self.chat_path(sid)
            rows.append({"path": path, "sid": sid, "agent": agent})
            msgs.append({"path": path, "line": 1, "role": "user", "text": text})
        self.make_index(self.p, rows, msgs)
        return sorted(h["id"] for h in self.hits("quokka"))

    # S6A5-H
    def test_S6A5_H_unique_sid_prefix_of_8(self):
        self.assertEqual(self.index_of([("abcdefgh-1111", None, "quokka")]), ["abcdefgh:1"])

    def test_S6A5_H_longer_prefix_counts_files_with_no_hit(self):
        got = self.index_of([("dddd4444-aaaa1", None, "quokka"), ("dddd4444-aaab2", None, "other")])
        self.assertEqual(got, ["dddd4444-aaaa:1"])

    def test_S6A5_H_short_sid_is_whole(self):
        self.assertEqual(self.index_of([("s1x", None, "quokka")]), ["s1x:1"])

    def test_S6A5_H_agent_prefix_in_the_id(self):
        sid = "abcdefgh-1111"
        got = self.index_of([(sid, None, "other"), (sid, "abcdef12aaaa", "quokka"), (sid, "abcdef12bbbb", "other")])
        self.assertEqual(got, ["abcdefgh/abcdef12a:1"])

    def test_S6A5_H_agent_prefix_is_compared_inside_one_sid(self):
        got = self.index_of([("abcdefgh-1111", "abcdef12aaaa", "quokka"), ("zyxwvuts-2222", "abcdef12bbbb", "other")])
        self.assertEqual(got, ["abcdefgh/abcdef12:1"])


if __name__ == "__main__":
    unittest.main()
