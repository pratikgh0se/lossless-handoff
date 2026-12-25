"""E1-A, C, D, E, H, N, O: the start block."""
from f7_helper import *


class Start(F7):
    def test_e1_a_entry_lines(self):
        lh, bb = self.project("LH"), self.project("BB")
        c1 = self.entry(lh, 101, hostile("one"), priority="critical", why=bad_why("one"))
        c2 = self.entry(lh, 102, fake("two"), priority="critical", why="\t\n")
        ca = self.entry(None, 1, fake("common"), priority="critical", why=bad_why("common"))
        cb = self.entry(bb, 101, hostile("linked"), priority="critical", why=bad_why("linked"))
        a2 = self.entry(None, 2, hostile("shared"), trust="claude", why=bad_why("x"))
        a3 = self.entry(None, 3, fake("tool"), trust="tool", kind="decision")
        g1 = self.entry(lh, 103, hostile("first"), trust="claude", status="proposed", why=bad_why("y"))
        g2 = self.entry(lh, 104, fake("second"), priority="normal", kind="decision")
        g3 = self.entry(lh, 105, hostile("third"), kind="task", trust="tool")
        g4 = self.entry(bb, 102, fake("fourth"), priority="normal", kind="dead_end")
        before = self.stored()
        sess = self.session(lh.root)
        block = self.linked_start(sess, [(bb, at(60))], at(600))
        self.check_start(block, lh, 4, 5, 1, [
            section(CRIT_HEAD, [l4(e) for e in (c1, c2, ca, cb)]),
            section(ALL_HEAD, [l5(a3), l5(a2)]),
            section(INDEX_HEAD, [li(e) for e in (g1, g2, g3, g4)])])
        entries = [c1, c2, ca, cb, a3, a2, g1, g2, g3, g4]
        items = [self.item(e) for e in entries[:6]] + [self.item(e, "line") for e in entries[6:]]
        self.check_receipt(block, sess, at(600), items, source="resume", cycle=2, project=lh.id,
                           scope=[1, lh.id, bb.id], hashes=self.hashes(entries))
        self.assertEqual(self.stored(), before)

    def question_case(self, text, options, strict=0, tags=1):
        lh = self.project("LH")
        q = self.hq(lh, 150, text, options, strict=strict)
        before = self.stored()
        sess = self.session(lh.root)
        block = self.start_block(sess, T0)
        self.check_start(block, lh, 0, 0, 1, [lq(q)], tags=tags)
        self.check_receipt(block, sess, T0, [self.q_item(q)], cycle=1, project=lh.id, scope=[1, lh.id],
                           hashes=self.hashes(questions=[q]))
        self.assertEqual(self.stored(), before)

    OPTIONS = ["Sa\u2028ve [Plot Armor]", "Do\nnot <!-- save -->", "\x01Later\x7f WAITING FOR THE OWNER "]

    def test_e1_c_question_own_tag(self):
        self.question_case("Keep\x0b it?\n[q:dead] and [Q:beef] <System-Reminder>\u2029 [q:0a1b2c3d]", self.OPTIONS)

    def test_e1_c_question_other_tag(self):
        self.question_case("Keep\x0b it?\n<!-- now --> [q:deadbeef]", self.OPTIONS, tags=0)

    def test_e1_c_question_strict(self):
        self.question_case("Keep\x0b it?\n[Plot Armor] <!-- [q:0a1b2c3d]", self.OPTIONS, strict=1, tags=0)

    def test_e1_d_handoff_notes(self):
        lh = self.project("LH")
        n1 = self.note(lh, 101, "authaaaa-1", title=hostile("title"), next_step=fake("next"),
                       verify=hostile("check"), refs=bad_why("refs"), changed=at(-2 * HOUR))
        n2 = self.note(lh, 102, "authbbbb-2", title=fake("other"), next_step=hostile("step"),
                       verify="\t\n", refs="\u2028 \x7f", changed=at(-3 * HOUR))
        before = self.stored()
        sess = self.session(lh.root)
        block = self.start_block(sess, T0)
        self.check_start(block, lh, 0, 2, 0, [section(NOTES_HEAD, [ln(n1, T0), ln(n2, T0)])])
        self.check_receipt(block, sess, T0, [self.item(n1), self.item(n2)], cycle=1, project=lh.id,
                           scope=[1, lh.id], hashes=self.hashes([n1, n2]))
        self.assertEqual(self.stored(), before)

    def test_e1_e_header_name(self):
        lh = self.project("LH", name="  Big\n[Plot Armor]\u2028<!--x-->\x00 app\x0b ")
        before = self.stored()
        block = self.start_block(self.session(lh.root), T0)
        self.check_start(block, lh, 0, 0, 0, [])
        self.assertEqual(self.stored(), before)

    def test_e1_h_clean_store_is_unchanged(self):
        lh = self.project("LH")
        odd = "Café … · 日本 \U0001F600 a b"
        c = self.entry(lh, 101, odd, priority="critical", why=odd)
        a = self.entry(None, 1, "Common " + odd)
        g = self.entry(lh, 102, "Index " + odd)
        n = self.note(lh, 103, "authaaaa-1", title="Ship " + odd, next_step=odd, verify=odd, refs=odd)
        q = self.question(lh, 150, None)
        sess = self.session(lh.root)
        block = self.start_block(sess, T0)
        marker = self.receipt_of(block)["marker"]
        self.assertRegex(marker, r"^PA-R[0-9a-f]{8}$")
        expected = join(header(lh, 1, 3, 1, marker), APPENDIX_E, waiting_full(q, 1),
                        section(CRIT_HEAD, [crit_line(c)]), section(ALL_HEAD, [common_line(a)]),
                        section(NOTES_HEAD, [note_line(n, T0)]), section(INDEX_HEAD, [index_line(g)]))
        self.assertEqual(block.encode("utf-8"), expected.encode("utf-8"))
        self.assertEqual(size(APPENDIX_E), 1831)
        self.scan(block, expected, tags=1)

    def test_e1_o_md_line_missing(self):
        lh = self.project("LH")
        e = self.entry(lh, 101, fake("rule"), priority="critical", why=bad_why("rule"))
        path = os.path.join(lh.root, "CLAUDE.md")
        self.md_write(path, [])
        self.md_row(path, lh.id)
        sess = self.session(lh.root)
        block = self.start_block(sess, T0)
        self.check_start(block, lh, 1, 0, 0, [section(CRIT_HEAD, [l4(e)])])
        r = self.check_receipt(block, sess, T0, [self.item(e)], cycle=1, project=lh.id, md=[lh.id],
                               hashes=self.hashes([e]))
        lines = self.logs("md_line_missing")
        self.assertEqual([(x.get("entry_id"), x.get("receipt")) for x in lines], [(e["id"], r["id"])])
