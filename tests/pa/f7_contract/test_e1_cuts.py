"""E1-J, K, L, M and the short forms of E1-H: cuts and limits run on the D values."""
from f7_helper import *

WHY = "keep it short always"
SR = "<system-reminder "


class Cuts(F7):
    def test_e1_j_index_and_note_cuts(self):
        lh = self.project("LH")
        short = "ab\u2028" * 30 + "end"
        long_index = SR * 6 + "ab " * 24 + "é cd ef"
        e1 = self.entry(lh, 102, short)
        e2 = self.entry(lh, 101, long_index)
        n1 = self.note(lh, 103, "authaaaa-1", title=SR * 4 + "Ship it", next_step=short,
                       verify="ab\u2028" * 12 + "end", refs="cd\u2028" * 12 + "end", changed=at(-2 * HOUR))
        over50 = "<!-- " + "ab " * 14 + "é fg hi"
        n2 = self.note(lh, 104, "authbbbb-2", title=SR + "ab " * 17 + "cé fg",
                       next_step=SR * 3 + "ab " * 41 + "cé fg hi", verify=over50, refs=over50,
                       changed=at(-3 * HOUR))
        self.assertEqual((size(short), size(D(short))), (153, 93))
        self.assertGreater(size(D(long_index)), 100)
        block = self.start_block(self.session(lh.root), T0)
        self.check_start(block, lh, 0, 4, 0, [section(NOTES_HEAD, [ln(n1, T0), ln(n2, T0)]),
                                              section(INDEX_HEAD, [li(e1), li(e2)])])
        self.assertIn(D(short) + "\n", block)
        self.assertIn(": [x] [x] [x] [x] Ship it. Next: ", block)

    def test_e1_j_name_cuts(self):
        lh = self.project("LH", name=SR * 3 + "my proj")
        sess = self.session(lh.root)
        self.check_start(self.start_block(sess, T0), lh, 0, 0, 0, [])
        lh.name = SR + "ab " * 10 + "cdé fg hi"
        self.sql(self.common, "UPDATE projects SET name=? WHERE id=?", (lh.name, lh.id))
        self.check_start(self.start_block(sess, at(10), source="resume"), lh, 0, 0, 0, [])

    def rules(self, proj, first, count, text, **kw):
        return self.bulk([self.make_entry(proj, n, text(n) if callable(text) else text, **kw)
                          for n in range(first, first + count)])

    def demote_asked(self, proj):
        """The question of the full block got its answer before, so no new one comes (R-pa-87)."""
        self.insert(proj.path, "questions", dict(
            id="01D", tag="dddddddd", reasons='["demote"]', strict=0, text="x [q:dddddddd]", status="answered",
            options='["Show me the list","Not now"]', asked_at=stamp(T0), answered_at=stamp(T0), answer="Not now"))

    def cut_logs(self, receipt):
        return [(x["ev"], x.get("project")) for x in self.logs()
                if x.get("ev") in ("linked_critical_cut", "block_over") and x.get("receipt") == receipt["id"]]

    def test_e1_k_section4_fits_after_cleaning(self):
        lh, bb = self.project("LH"), self.project("BB")
        text = "abcd\u2028" * 20 + "end"
        kw = dict(priority="critical", why=WHY)
        mine = self.rules(lh, 101, 20, text, **kw)
        other = self.rules(bb, 101, 10, text, **kw)
        self.demote_asked(lh)
        sess = self.session(lh.root)
        block = self.linked_start(sess, [(bb, at(60))], at(600))
        lines = [l4(e) for e in mine + other]
        self.assertEqual(size("\n".join(lines)), 4469)
        self.check_start(block, lh, 30, 0, 0, [section(CRIT_HEAD, lines)])
        r = self.receipt_of(block)
        self.assertEqual(r["step"], 1)
        self.assertEqual(self.cut_logs(r), [])

    def test_e1_k_section4_cut_on_cleaned_size(self):
        lh, aa, bb = self.project("LH"), self.project("AA"), self.project("BB")
        text = "<!-- " + "ab " * 31 + "end"
        self.assertEqual(size(D(text)), 100)
        kw = dict(priority="critical", why=WHY)
        mine = self.rules(lh, 101, 20, text, **kw)
        first = self.rules(aa, 101, 8, text, **kw)
        self.rules(bb, 101, 10, text, **kw)
        self.demote_asked(lh)
        sess = self.session(lh.root)
        block = self.linked_start(sess, [(aa, at(360)), (bb, at(420))], at(600))
        lines = [l4(e) for e in mine]
        lines.append("- BB: 10 critical entries not shown (pa list --project BB --priority critical)")
        lines += [l4(e) for e in first]
        self.check_start(block, lh, 38, 0, 0, [section(CRIT_HEAD, lines)])
        r = self.receipt_of(block)
        self.assertEqual(json.loads(r["items"]), [self.item(e) for e in mine + first])
        self.assertEqual(self.cut_logs(r), [("linked_critical_cut", "BB")])

    def size_receipt(self, block, step):
        r = self.receipt_of(block)
        self.assertEqual(r["bytes"], size(block))
        self.assertLessEqual(size(block), START_MAX)
        if step:
            self.assertEqual(r["step"], step)
        return r

    def test_e1_l_index_fits_after_cleaning(self):
        lh = self.project("LH")
        es = self.rules(lh, 101, 100, lambda n: SR * 8 + "note %d" % n, priority="normal")
        block = self.start_block(self.session(lh.root), T0)
        self.check_start(block, lh, 0, 100, 0, [section(INDEX_HEAD, [li(e) for e in reversed(es)])])
        self.size_receipt(block, 1)
        self.assertLess(size(block), 9000)

    def test_e1_l_normal_count_line(self):
        lh = self.project("LH")
        text = SR * 6 + "ab " * 23 + "cd"
        self.assertEqual(size(D(text)), 95)
        self.rules(lh, 101, 150, text, priority="normal")
        block = self.start_block(self.session(lh.root), T0)
        line = "- 150 normal entries not listed (pa list --priority normal)"
        self.check_start(block, lh, 0, 150, 0, [section(INDEX_HEAD, [line])])
        self.size_receipt(block, 2)

    def test_e1_l_important_refill(self):
        lh = self.project("LH")
        total = 180
        es = self.rules(lh, 101, total, lambda n: SR * 8 + "item %d" % n + " ab" * 18)
        block = self.start_block(self.session(lh.root), T0)
        lines = [li(e) for e in reversed(es)]
        self.assertEqual(len({size(x) for x in lines}), 1)
        marker = self.marker_of(block)

        def body(m):
            more = ('- %d more important entries (pa recall "<words>" or pa list --priority important)'
                    % (total - m))
            return section(INDEX_HEAD, lines[:m] + [more])

        m = max(i for i in range(total)
                if size(join(header(lh, 0, total, 0, marker), APPENDIX_E, body(i))) <= START_MAX)
        self.check_start(block, lh, 0, total, 0, [body(m)])
        self.size_receipt(block, None)
        self.assertGreater(size(block), START_MAX - (size(lines[0]) + 3))

    def test_e1_h_short_forms(self):
        lh, bb = self.project("LH"), self.project("BB")
        self.hq(lh, 150, "Keep\x0b it? <!-- [q:0a1b2c3d]", ["Yes -->", "N\no"])
        self.note(lh, 151, "authaaaa-1", title=hostile("title"), next_step=fake("next"))
        self.rules(bb, 101, 150, SR * 6 + "ab " * 23 + "cd", priority="normal")
        sess = self.session(lh.root)
        block = self.linked_start(sess, [(bb, at(60))], at(600))
        self.check_start(block, lh, 0, 151, 1, [
            "Waiting for the owner (1): pa list --questions",
            section(NOTES_HEAD, ["- 1 open handoff notes (pa handoff list)"]),
            section(INDEX_HEAD, ["- BB: 150 entries not shown (pa list --project BB)"])])
        r = self.size_receipt(block, 5)
        self.assertEqual(json.loads(r["items"]), [])
        cuts = [x.get("project") for x in self.logs("linked_index_cut") if x.get("receipt") == r["id"]]
        self.assertEqual(cuts, ["BB"])

    def test_e1_m_per_message_cap(self):
        lh = self.project("LH")
        sess = self.session(lh.root)
        self.start_block(sess, T0)
        es = [self.make_entry(lh, n, SR * 16 + "item %d" % n, why=WHY, changed=at(n - 90), chain="other-chain")
              for n in range(101, 141)]
        self.bulk(es)
        lines = [lc(e) for e in es]
        self.assertEqual({size(x) for x in lines}, {128})
        block = self.prompt_block(sess, at(100))
        self.check_prompt(block, ["\n".join(lines[:14] + ["- 26 more changes (pa changes)"])])
        self.assertEqual(size(block), 1891)
        r = self.receipt_of(block)
        self.assertEqual(r["bytes"], 1891)
        self.assertEqual(sorted(d["item"] for d in self.deliveries(r["id"])), [e["id"] for e in es[:14]])
        self.assertEqual({d["item"] for d in self.deliveries()}, {e["id"] for e in es[:14]})
        self.assertEqual(self.changes(sess, at(110)), lines)
        block = self.prompt_block(sess, at(120))
        self.check_prompt(block, ["\n".join(lines[14:28] + ["- 12 more changes (pa changes)"])])
