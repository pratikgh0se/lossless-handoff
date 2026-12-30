"""Step 5: hybrid search in `pa recall`."""
from s6b_helper import (KEEP, MODEL, SID, S6BCase, axis, hits, made_up_key, mix, ms, near, p95, paras, rrf)

Q = S6BCase.QUERY


class Base(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.p = self.prefix(self.project_id())

    def empty(self):
        self.db = self.make_index(self.root)
        self.path = self.paths[SID]
        self.index_file(self.db, self.path, SID, off=9000, size=9000, mtime=1)

    def msg(self, n, text, vecs=(), ts=None):
        self.index_msg(self.db, n, self.path, n, "user", text, ts=ts or ms(60 * (n % 59)), vecs=vecs)

    def crane(self):
        self.db = self.crane_index(self.root)
        self.path = self.paths[SID]
        return self.crane_stub()

    def search(self, *patterns, mode=None, limit=None):
        args = list(patterns or (Q,)) + ["--project", self.p]
        args += ["--mode", mode] if mode else []
        args += ["--limit", str(limit)] if limit else []
        return self.recall(*args)

    def lines(self, out):
        return [h["line"] for h in hits(out)]

    def tags(self, out):
        return {h["line"]: h["tag"] for h in hits(out)}


class FirstLine(Base):
    def cover(self, out):
        return out.splitlines()[0]

    def test_S6B5_A_first_line_has_the_cover(self):
        self.crane()
        self.assertEqual(self.cover(self.search()), "mode: hybrid (meaning index covers 4 of 5 messages)")

    def test_S6B5_A_mode_hybrid_equals_no_mode(self):
        self.crane()
        self.assertEqual(self.search(mode="hybrid"), self.search())

    def test_S6B5_A_partial_message_is_not_covered_but_found(self):
        self.crane()
        self.msg(7, "\n\n".join(paras("alpha", "bravo", "delta")), vecs=[near(0.9)])
        out = self.search()
        self.assertEqual(self.cover(out), "mode: hybrid (meaning index covers 4 of 6 messages)")
        self.assertIn(7, self.lines(out))

    def test_R9_complete_long_message_is_covered(self):
        self.crane()
        self.msg(7, "\n\n".join(paras("alpha", "bravo", "delta")), vecs=[near(0.9), near(0.8), near(0.7)])
        self.assertEqual(self.cover(self.search()), "mode: hybrid (meaning index covers 5 of 6 messages)")


class Tags(Base):
    def test_S6B5_B_tag_meaning(self):
        self.crane()
        self.assertEqual(self.tags(self.search()).get(3), "meaning")

    def test_S6B5_B_tag_word(self):
        self.crane()
        self.assertEqual(self.tags(self.search()).get(4), "word")

    def test_S6B5_B_tag_both(self):
        self.crane()
        tags = self.tags(self.search())
        self.assertEqual((tags.get(1), tags.get(2)), ("both", "both"))

    def test_S6B5_B_meaning_snippet_is_the_best_chunk(self):
        self.empty()
        first, second = paras("alpha", "bravo")
        self.msg(1, first + "\n\n" + second, vecs=[near(0.1), near(0.9)])
        self.crane_stub()
        found = hits(self.search())
        self.assertEqual([h["tag"] for h in found], ["meaning"])
        snippet = found[0]["snippet"]
        self.assertTrue(snippet and second.startswith(snippet))
        self.assertLessEqual(len(snippet.encode("utf-8")), 300)


class Order(Base):
    def example(self):
        self.empty()
        self.msg(1, "crane crane dock", vecs=[near(0.8)])
        self.msg(2, "crane dock gate", vecs=[near(0.5)])
        self.msg(3, "tide table board", vecs=[axis(0)])
        self.stub(table=[("crane", axis(0))])

    def test_S6B5_C_order_by_rrf_sum(self):
        self.example()
        self.assertEqual(self.lines(self.search("crane")), [1, 2, 3])

    def test_S6B5_C_limit_cuts_the_merged_list(self):
        self.example()
        self.assertEqual(self.lines(self.search("crane", limit=2)), [1, 2])

    def test_S6B5_C_equal_sums_newer_first(self):
        self.empty()
        self.msg(1, "harbour crane note", ts=ms(60))
        self.msg(2, "tide table board for the pier", vecs=[axis(0)], ts=ms(600))
        self.crane_stub()
        self.assertEqual(self.lines(self.search()), [2, 1])

    def test_S6B5_C_message_with_two_chunks_listed_once(self):
        self.empty()
        self.msg(1, "\n\n".join(paras("alpha", "bravo")), vecs=[near(0.1), near(0.9)])
        self.msg(2, "tide table board for the pier", vecs=[near(0.5)])
        self.crane_stub()
        self.assertEqual(self.lines(self.search()), [1, 2])

    def test_R10_no_lowest_score(self):
        self.empty()
        self.msg(1, "tide table board for the pier", vecs=[axis(3)])
        self.crane_stub()
        self.assertEqual(self.lines(self.search()), [1])

    def test_R10_meaning_list_holds_50_chunks(self):
        self.empty()
        for n in range(1, 51):
            self.msg(n, "tide table board number %d" % n, vecs=[near(0.99 - 0.01 * n)])
        self.msg(51, "harbour crane note for the pier", vecs=[near(0.2)])
        self.crane_stub()
        self.assertEqual(self.tags(self.search(limit=50)).get(51), "word")


class Calls(Base):
    def test_S6B5_D_one_pattern_one_request(self):
        stub = self.crane()
        self.search()
        self.assertEqual([(r["method"], r["target"], r["body"]) for r in stub.requests],
                         [("POST", "/api/embed", {"model": MODEL, "input": [Q], "keep_alive": KEEP})])

    def test_S6B5_D_two_patterns_two_requests_in_order(self):
        stub = self.crane()
        self.search("port gear", Q)
        self.assertEqual([b["input"] for b in stub.bodies()], [["port gear"], [Q]])

    def test_S6B5_D_key_in_a_pattern_is_masked(self):
        stub = self.crane()
        self.search(Q + " " + made_up_key())
        self.assertEqual(stub.inputs(), [Q + " [REDACTED:github]"])

    def test_S6B5_E_mode_word(self):
        stub = self.crane()
        out = self.search(mode="word")
        self.assertEqual(out.splitlines()[0], "mode: word only (meaning off: mode_word)")
        self.assertEqual(self.tags(out), {1: "word", 2: "word", 4: "word"})
        self.assertEqual(stub.requests, [])

    def test_S6B5_F_mode_meaning(self):
        stub = self.crane()
        out = self.search(mode="meaning")
        self.assertEqual(out.splitlines()[0], "mode: meaning (meaning index covers 4 of 5 messages)")
        self.assertEqual([(h["line"], h["tag"]) for h in hits(out)], [(n, "meaning") for n in (3, 2, 1)])
        self.assertEqual(stub.inputs(), [Q])

    def test_S6B5_F_mode_meaning_merges_two_patterns(self):
        self.empty()
        self.msg(1, "tide table board one", vecs=[mix({0: 0.6, 1: 0.7, 10: 0.38})])
        self.msg(2, "tide table board two", vecs=[mix({0: 0.9, 1: 0.1, 11: 0.42})])
        self.msg(3, "tide table board three", vecs=[mix({0: 0.3, 1: 0.5, 12: 0.81})])
        stub = self.stub(table=[("orchard", axis(0)), ("vault", axis(1))])
        out = self.search("orchard", "vault", mode="meaning")
        sums = rrf([2, 1, 3], [1, 3, 2])
        self.assertEqual(self.lines(out), sorted(sums, key=lambda n: -sums[n]))
        self.assertEqual(len(stub.requests), 2)

    def test_S6B5_G_index_with_no_chunks(self):
        self.empty()
        self.msg(1, "harbour crane note")
        stub = self.crane_stub()
        out = self.search()
        self.assertEqual(out.splitlines()[0], "mode: word only (meaning off: no_vectors)")
        self.assertEqual(stub.requests, [])

    def test_S6B5_G_unknown_mode(self):
        self.crane()
        self.recall(Q, "--project", self.p, "--mode", "fuzzy", code=2)


class Speed(S6BCase):
    def test_S6B5_H_p95_at_42000_chunks(self):
        root = self.session("big00001-s6b-speed", name="harbour-tools")
        p = self.prefix(self.project_id("big00001-s6b-speed"))
        self.big_index(root, "big00001-s6b-speed")
        self.stub()
        best = None
        for _ in range(3):
            times = []
            for _ in range(20):
                seconds, (code, out, _) = self.timed("recall", "harbour crane", "--project", p)
                self.assertEqual(code, 0)
                self.assertTrue(out.startswith("mode: hybrid"))
                times.append(seconds)
            best = p95(times) if best is None else min(best, p95(times))
            if best <= 2.0:
                break
        self.assertLessEqual(best, 2.0)
