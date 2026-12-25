"""Example test of step 5 of s6b-meaning-recall (contract clauses S6B5-A to S6B5-H).

`pa recall` merges the word list and the meaning list (LLD 9.2, 9.4, 9.5). The fixture is `crane_index` of
the helper: 6 messages, the query "harbour crane", whose stub vector is axis 0.

1. The first line is `mode: hybrid (meaning index covers 4 of 5 messages)`. A message with no query word
   whose vector equals the query vector has the tag `meaning`; a word hit with a vector has `both`; a
   `tool` row has `word`. The order is the RRF sum over the 2 lists, the newer message first at a tie.
   The one request has one input and `keep_alive` `30m`.
2. `--mode word` sends no request. `--mode meaning` lists only the meaning list, in its order.
3. A made-up key in the pattern is not in the request.
4. Speed: 42,000 messages and 42,000 chunks, 20 runs, p95 at most 2.0 s, the best of 3 rounds.

The binary before this work has no meaning search. This file needs the merged work s6a-word-recall and
step 2.
"""
import unittest

from s6b_helper import KEEP, MODEL, SID, S6BCase, hits, made_up_key, p95, rrf

MEANING = [3, 2, 1]          # the lines of the fixture in the order of the dot product: 1.0, 0.447, 0.196
BIG = "big00001-s6b-speed"


class S6B5Example(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.p = self.prefix(self.project_id())
        self.crane_index(self.root)

    def test_s6b5_hybrid_line_tags_order_and_request(self):
        word_only = self.recall(self.QUERY, "--project", self.p, "--mode", "word")
        self.assertEqual(word_only.splitlines()[0], "mode: word only (meaning off: mode_word)")
        words = [h["line"] for h in hits(word_only)]              # the bm25 order of S6a
        self.assertEqual(sorted(words), [1, 2, 4])

        stub = self.crane_stub()
        out = self.recall(self.QUERY, "--project", self.p)
        self.assertEqual(out.splitlines()[0], "mode: hybrid (meaning index covers 4 of 5 messages)")
        found = hits(out)
        sums = rrf(words, MEANING)
        want = sorted(sums, key=lambda line: (-sums[line], -line))     # at a tie the newer line first
        self.assertEqual([h["line"] for h in found], want)
        self.assertEqual({h["line"]: h["tag"] for h in found}, {1: "both", 2: "both", 3: "meaning", 4: "word"})
        self.assertEqual({h["sid"] for h in found}, {SID[:8]})
        by_line = {h["line"]: h for h in found}
        self.assertEqual(by_line[3]["snippet"], "lifting gear at the port must be replaced soon")
        self.assertEqual((by_line[3]["role"], by_line[3]["time"]), ("user", "2026-12-02 10:03"))
        self.assertEqual(stub.bodies(), [{"model": MODEL, "input": [self.QUERY], "keep_alive": KEEP}])
        reqs = stub.requests
        self.assertEqual((reqs[0]["method"], reqs[0]["target"]), ("POST", "/api/embed"))

    def test_s6b5_mode_word_and_mode_meaning(self):
        stub = self.crane_stub()
        out = self.recall(self.QUERY, "--project", self.p, "--mode", "word")
        self.assertEqual(out.splitlines()[0], "mode: word only (meaning off: mode_word)")
        self.assertEqual({h["tag"] for h in hits(out)}, {"word"})
        self.assertEqual(stub.requests, [])
        out = self.recall(self.QUERY, "--project", self.p, "--mode", "meaning")
        self.assertEqual(out.splitlines()[0], "mode: meaning (meaning index covers 4 of 5 messages)")
        self.assertEqual([(h["line"], h["tag"]) for h in hits(out)], [(n, "meaning") for n in MEANING])
        self.assertEqual(len(stub.requests), 1)

    def test_s6b5_a_key_in_the_pattern_is_masked(self):
        key = made_up_key()
        stub = self.crane_stub()
        self.recall(self.QUERY + " " + key, "--project", self.p)
        self.assertEqual(len(stub.requests), 1)
        self.assertNotIn(key, repr(stub.bodies()))
        self.assertEqual(stub.bodies()[0]["input"], [self.QUERY + " [REDACTED:github]"])

    def test_s6b5_speed_at_42000_chunks(self):
        root = self.session(BIG, name="harbour-tools")
        p = self.prefix(self.project_id(BIG))
        self.big_index(root, BIG)
        self.stub()
        best = None
        for _ in range(3):                                         # rule H14: the best of 3 rounds
            times = []
            for _ in range(20):
                seconds, (code, out, _) = self.timed("recall", "harbour crane", "--project", p)
                self.assertEqual(code, 0)
                self.assertEqual(out.splitlines()[0], "mode: hybrid (meaning index covers 42000 of 42000 messages)")
                times.append(seconds)
            best = p95(times) if best is None else min(best, p95(times))
            if best <= 2.0:
                break
        self.assertLessEqual(best, 2.0)


if __name__ == "__main__":
    unittest.main()
