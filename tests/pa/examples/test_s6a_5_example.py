"""Example test of step 5 of s6a-word-recall (contract clauses S6A5-A to S6A5-H).

`pa recall "<words>"` (alias `search`) finds the messages of a project by word (LLD 9.2, 9.3, J.5).

1. The first line says why the meaning search is off. Each hit line has the form
   `<sid8>[/<agent8>]:<line> <YYYY-MM-DD HH:MM> <role> [word]: <snippet>`.
2. A hit holds every token of the pattern. The last token matches as a prefix. `cafe` finds `café`.
3. `--limit` is 1 to 50. A pattern with no token is a usage error. No hit prints the one line `0 hits`.
   A control character or a bidi mark of the stored text is one blank in a snippet.
4. Two sessions with the same first 8 characters get longer ids that differ.

The test writes the index file with SQL, so it needs no index job. The binary before this work has no
`recall` command: each run exits 2 with a usage line.
"""
import unittest

from s6a_helper import HIT_RE, S6Case, WORD_ONLY, flat

A = "aaaa1111-0000-4000-8000-00000000000a"
B = "bbbb2222-0000-4000-8000-00000000000b"
TWIN_1 = "cccc3333-0000-4000-8000-00000000000c"
TWIN_2 = "cccc3333-9999-4000-8000-00000000000d"
# A line break, ESC, a bidi mark (U+202E) and a C1 character (U+0085): each is one blank in a snippet.
NIGHT = "noted\n\x1b the gateway restarts\u202e at night\u0085"


class S6A5Example(S6Case):
    def setUp(self):
        super().setUp()
        self.p = self.project("lossless-handoff", "LH")
        self.fa, self.fb = self.chat_path(A), self.chat_path(B)
        self.agent = self.agent_path(A, "a1b2c3d4e5f6")
        files = [{"path": self.fa, "sid": A}, {"path": self.fb, "sid": B},
                 {"path": self.agent, "sid": A, "agent": "a1b2c3d4e5f6"},
                 {"path": self.chat_path(TWIN_1), "sid": TWIN_1}, {"path": self.chat_path(TWIN_2), "sid": TWIN_2}]
        msgs = [
            {"path": self.fa, "line": 3, "role": "user", "text": "the staging port is 9090 for the gateway",
             "ts": "2026-12-02T09:15:00.000Z"},
            {"path": self.fa, "line": 4, "role": "assistant", "text": NIGHT,
             "ts": "2026-12-02T09:16:00.000Z"},
            {"path": self.fb, "line": 7, "role": "tool", "text": "Bash {\"command\":\"deployment of the café menu\"}",
             "ts": "2026-11-30T23:59:00.000Z"},
            {"path": self.fb, "line": 9, "role": "user", "text": "don't rename foo_bar in file-name.go",
             "ts": "2026-12-01T00:00:00.000Z"},
            {"path": self.agent, "line": 2, "role": "assistant", "text": "the subagent found the walrus fixture",
             "ts": "2026-12-01T08:00:00.000Z"},
            {"path": self.chat_path(TWIN_1), "line": 1, "role": "user", "text": "the first twin has the ocelot",
             "ts": "2026-12-01T08:00:00.000Z"},
            {"path": self.chat_path(TWIN_2), "line": 1, "role": "user", "text": "the second twin has the ocelot",
             "ts": "2026-12-01T08:01:00.000Z"},
        ]
        self.make_index(self.p, files, msgs)

    def test_s6a5_a_first_line_and_hit_line(self):
        code, first, hits, out = self.recall("staging port", project=self.p)
        self.assertEqual(code, 0)
        self.assertEqual(out, "mode: word only (meaning off: no_vectors)\n"
                              "aaaa1111:3 2026-12-02 09:15 user [word]: the staging port is 9090 for the gateway\n")
        code, first, hits, _ = self.recall("staging port", "--mode", "word", project=self.p)
        self.assertEqual((code, first, [h["id"] for h in hits]), (0, WORD_ONLY % "mode_word", ["aaaa1111:3"]))
        again = self.pa("search", "staging port", "--project", "LH")
        self.assertEqual((again[0], again[1]), (0, out))
        with self.held_lock(self.p):                                    # the command takes no lock
            self.assertEqual(self.pa("recall", "staging port", "--project", "LH")[:2], (0, out))

    def test_s6a5_b_tokens_prefix_and_marks(self):
        ids = lambda *words: [h["id"] for h in self.recall(*words, project=self.p)[2]]
        self.assertEqual(sorted(ids("gateway")), ["aaaa1111:3", "aaaa1111:4"])
        self.assertEqual(ids("gateway night"), ["aaaa1111:4"])          # every token (AND)
        self.assertEqual(ids("gateway resta"), ["aaaa1111:4"])          # the last token is a prefix
        self.assertEqual(ids("resta gateway"), [])                      # only the last token is a prefix
        self.assertEqual(ids("cafe menu"), ["bbbb2222:7"])              # marks on letters do not count
        self.assertEqual(ids("walrus"), ["aaaa1111/a1b2c3d4:2"])        # a hit in a subagent file
        self.assertEqual(ids("the walrus"), ["aaaa1111/a1b2c3d4:2"])    # a stop word is a token: the row holds `the`
        self.assertEqual(ids("is walrus"), [])                          # and the row does not hold `is`
        for word in ("don't", "foo_bar", "file-name.go"):               # a word as it stands in the message
            self.assertEqual(ids(word), ["bbbb2222:9"], word)

    def test_s6a5_d_snippet_is_one_line(self):
        code, first, hits, out = self.recall("restarts", project=self.p)
        self.assertEqual(code, 0)
        self.assertEqual([(h["id"], h["time"], h["role"], h["snippet"]) for h in hits],
                         [("aaaa1111:4", "2026-12-02 09:16", "assistant", flat(NIGHT))])
        self.assertEqual(flat(NIGHT), "noted   the gateway restarts  at night ")
        self.assertEqual(len(out.splitlines()), 2)
        self.assertIsNotNone(HIT_RE.fullmatch(out.splitlines()[1]))

    def test_s6a5_e_limit_and_empty_results(self):
        ok = lambda *args: self.pa("recall", *args, "--project", "LH")
        self.assertEqual(ok("gateway", "--limit", "50")[0], 0)
        self.assert_usage(ok("gateway", "--limit", "51"), "recall")
        self.assert_usage(ok("gateway", "--limit", "0"), "recall")
        code, out, _ = ok("gateway", "--limit", "1")
        self.assertEqual((code, len(out.splitlines())), (0, 2))
        self.assert_usage(ok("a ?"), "recall")                           # no token
        self.assert_usage(ok("gateway", "a ?"), "recall")                # one pattern with no token
        self.assert_usage(ok("gateway", "--mode", "fast"), "recall")
        self.assertEqual(ok("xylophone")[:2], (0, "0 hits\n"))

    def test_s6a5_h_longer_ids_for_equal_first_8_chars(self):
        code, first, hits, _ = self.recall("ocelot", project=self.p)
        self.assertEqual(code, 0)
        self.assertEqual(sorted(h["id"] for h in hits), ["cccc3333-0:1", "cccc3333-9:1"])


if __name__ == "__main__":
    unittest.main()
