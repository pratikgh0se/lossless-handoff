"""Step 3: the index, the score, and the block of a chat with no project."""
import os
import unittest

from s2_helper import (ALL_HEAD, APPENDIX_E, CRIT_HEAD, DAY, INDEX_HEAD, T0, Case, at, common_line, crit_line,
                       header, index_line, join, section)


class Index(Case):
    def index_of(self, block):
        found = [s for s in block.split("\n\n") if s.startswith(INDEX_HEAD)]
        self.assertEqual(len(found), 1)
        return found[0].split("\n")[1:]

    def test_d3_a_whole_block_with_all_groups(self):
        self.live()
        p = self.project("PA")
        la = self.project("LA")
        lb = self.project("LB")
        sess = self.session(p.root)
        self.open_chain(sess)
        self.chat_project(sess.sid, la, created=at(1))
        self.chat_project(sess.sid, lb, created=at(2))
        crit = self.entry(p, 1, "Critical project rule", priority="critical", why="c")
        common = self.entry(None, 1, "Common decision", kind="decision")
        i_old = self.entry(p, 2, "Important decision older", kind="decision", changed=at(-20 * DAY), why="hidden")
        i_new = self.entry(p, 3, "Important rule newer", changed=at(-DAY))
        i_dead = self.entry(p, 4, "Important dead end middle", kind="dead_end", changed=at(-10 * DAY))
        n_old = self.entry(p, 5, "Normal rule older", priority="normal", changed=at(-9 * DAY))
        n_new = self.entry(p, 6, "Normal decision newer", priority="normal", kind="decision", changed=at(-2 * DAY))
        t_old = self.entry(p, 7, "Task important older", kind="task", changed=at(-8 * DAY))
        t_new = self.entry(p, 8, "Task normal newer", kind="task", priority="normal", changed=at(-DAY))
        t_mid = self.entry(p, 9, "Task proposed middle", kind="task", status="proposed", changed=at(-4 * DAY))
        a1 = self.entry(la, 1, "Alpha task old", kind="task", priority="normal", changed=at(-12 * DAY))
        a2 = self.entry(la, 2, "Alpha rule new", changed=at(-DAY))
        b1 = self.entry(lb, 1, "Beta dead end new", kind="dead_end", priority="normal", changed=at(-DAY))
        b2 = self.entry(lb, 2, "Beta decision old", kind="decision", changed=at(-15 * DAY))
        b3 = self.entry(lb, 3, "Beta proposed rule", status="proposed", changed=at(-7 * DAY))
        block = self.start_block(sess, at(100), "resume")
        lines = [i_new, i_dead, i_old, n_new, n_old, t_new, t_mid, t_old, b1, b3, b2, a2, a1]
        expected = join(header(p, 1, 12, 2, self.marker_of(block)), APPENDIX_E,
                        section(CRIT_HEAD, [crit_line(crit)]), section(ALL_HEAD, [common_line(common)]),
                        section(INDEX_HEAD, [index_line(e) for e in lines]))
        self.assertEqual(block, expected)
        items = [self.item(crit), self.item(common)] + [self.item(e, "line") for e in lines]
        self.check_receipt(block, sess, at(100), items, source="resume", cycle=2,
                           scope=[1, p.id, la.id, lb.id], project=p.id,
                           hashes=self.hashes([crit, common] + lines))


class Score(Index):
    test_d3_a_whole_block_with_all_groups = None

    def fixture(self):
        self.live()
        self.p = self.project("PA")
        self.sess = self.session(self.p.root)
        self.open_chain(self.sess)

    def order(self, expected):
        block = self.start_block(self.sess, at(100), "resume")
        self.assertEqual(self.index_of(block), [index_line(e) for e in expected])

    def test_d3_b_one_shared_token_beats_age(self):
        self.fixture()
        hit = self.entry(self.p, 1, "Rotate the zeppelin credentials", changed=at(-25 * DAY))
        fresh = self.entry(self.p, 2, "Water the office plants", changed=at(-60))
        self.owner_words(self.sess, "what about the zeppelin", at(-30))
        self.order([hit, fresh])

    def test_d3_b_one_dependent_entry_beats_age(self):
        self.fixture()
        used = self.entry(self.p, 1, "Base library choice", changed=at(-15 * DAY))
        fresh = self.entry(self.p, 2, "Office plant schedule", changed=at(-60))
        user = self.entry(self.p, 3, "Critical user of the library", priority="critical")
        self.depends(user, used)
        self.order([used, fresh])

    def test_d3_b_link_of_an_archived_entry_does_not_count(self):
        self.fixture()
        fresh = self.entry(self.p, 1, "Office plant schedule", changed=at(-60))
        used = self.entry(self.p, 2, "Base library choice", changed=at(-2 * DAY))
        gone = self.entry(self.p, 3, "Old user of the library", status="archived")
        self.depends(gone, used)
        self.order([fresh, used])

    def test_d3_b_only_the_last_five_owner_inputs_count(self):
        self.fixture()
        stale = self.entry(self.p, 2, "Rotate the zeppelin credentials", changed=at(-2 * DAY))
        fresh = self.entry(self.p, 1, "Office plant schedule", changed=at(-60))
        self.owner_words(self.sess, "what about the zeppelin", at(-600))
        for n in range(5):
            self.owner_words(self.sess, "carry on with the meeting %d" % n, at(-500 + n * 10))
        self.order([fresh, stale])

    def test_d3_b_the_fifth_last_owner_input_counts(self):
        self.fixture()
        hit = self.entry(self.p, 1, "Rotate the zeppelin credentials", changed=at(-25 * DAY))
        fresh = self.entry(self.p, 2, "Office plant schedule", changed=at(-60))
        self.owner_words(self.sess, "what about the zeppelin", at(-600))
        for n in range(4):
            self.owner_words(self.sess, "carry on with the meeting %d" % n, at(-500 + n * 10))
        self.order([hit, fresh])

    def test_d3_b_equal_scores_put_the_higher_number_first(self):
        self.fixture()
        low = self.entry(self.p, 4, "First choice", changed=at(-3 * DAY))
        high = self.entry(self.p, 9, "Second choice", changed=at(-3 * DAY))
        self.order([high, low])

    def test_d3_b_age_counts_whole_days(self):
        self.fixture()
        low = self.entry(self.p, 4, "First choice", changed=at(-DAY))
        high = self.entry(self.p, 9, "Second choice", changed=at(-DAY - DAY // 2))
        self.order([high, low])

    def test_d3_b_age_never_scores_below_zero(self):
        self.fixture()
        low = self.entry(self.p, 4, "First choice", changed=at(-40 * DAY))
        high = self.entry(self.p, 9, "Second choice", changed=at(-90 * DAY))
        self.order([high, low])


class Forms(Index):
    test_d3_a_whole_block_with_all_groups = None

    def test_d3_c_marks_on_index_lines(self):
        self.live()
        p = self.project("PA")
        sess = self.session(p.root)
        rows = [self.entry(p, 1, "Proposed decision", kind="decision", status="proposed", why="secret why",
                           changed=at(-DAY)),
                self.entry(p, 2, "Claude dead end", kind="dead_end", trust="claude", changed=at(-2 * DAY)),
                self.entry(p, 3, "Tool dead end", kind="dead_end", trust="tool", changed=at(-3 * DAY)),
                self.entry(p, 4, "Code dead end", kind="dead_end", trust="code", changed=at(-4 * DAY)),
                self.entry(p, 5, "Claude proposed dead end", kind="dead_end", trust="claude", status="proposed",
                           changed=at(-5 * DAY)),
                self.entry(p, 6, "Tool proposed dead end", kind="dead_end", trust="tool", status="proposed",
                           changed=at(-6 * DAY))]
        block = self.start_block(sess, T0)
        ids = [r["id"] for r in rows]
        tails = [" (proposed)", " [said by Claude]", " [from tool output]", " [from tool output]",
                 " (proposed) [said by Claude]", " (proposed) [from tool output]"]
        expected = ["- %s [%s] %s%s" % (e["id"], e["kind"], e["text"], t) for e, t in zip(rows, tails)]
        self.assertEqual(self.index_of(block), expected)
        r = self.check_receipt(block, sess, T0, [self.item(e, "line") for e in rows], scope=[1, p.id],
                               project=p.id)
        self.assertEqual(len(self.deliveries(r["id"])), len(ids))

    def test_d3_c_long_texts_are_cut(self):
        self.live()
        p = self.project("PA")
        sess = self.session(p.root)
        cases = [("a" * 100, "a" * 100),
                 ("b" * 101, "b" * 97 + "…"),
                 ("c" * 96 + "é" * 10, "c" * 96 + "…"),
                 ("d" * 95 + "é" * 10, "d" * 95 + "é" + "…"),
                 ("e" * 95 + "€" * 10, "e" * 95 + "…")]
        rows = [self.entry(p, n, text, changed=at(-n * DAY)) for n, (text, _) in enumerate(cases, 1)]
        block = self.start_block(sess, T0)
        self.assertEqual(self.index_of(block),
                         ["- %s [rule] %s" % (e["id"], shown) for e, (_, shown) in zip(rows, cases)])

    def test_d3_d_hidden_entries_have_no_index_line(self):
        self.live()
        p = self.project("PA")
        linked = self.project("LA")
        declined = self.project("DC")
        stranger = self.project("ZZ")
        sess = self.session(p.root)
        self.open_chain(sess)
        self.chat_project(sess.sid, linked)
        self.chat_project(sess.sid, declined, role="declined", created=at(2))
        good = self.entry(p, 1, "Visible decision", kind="decision")
        far = self.entry(linked, 1, "Visible linked decision", kind="decision")
        crit = self.entry(p, 2, "Critical rule", priority="critical")
        far_crit = self.entry(linked, 2, "Critical linked rule", priority="critical")
        self.entry(p, 3, status="archived")
        self.entry(p, 4, status="rejected")
        self.entry(p, 5, status="proposed", hold=1)
        self.entry(linked, 3, status="archived")
        self.entry(linked, 4, status="rejected")
        self.entry(linked, 5, status="proposed", hold=1)
        self.note(p, 6, sess.sid)
        self.entry(declined, 1, "Declined rule")
        self.entry(declined, 2, "Declined critical rule", priority="critical")
        self.entry(stranger, 1, "Stranger rule")
        block = self.start_block(sess, at(100), "resume")
        expected = join(header(p, 2, 3, 1 + 1, self.marker_of(block)), APPENDIX_E,
                        section(CRIT_HEAD, [crit_line(crit), crit_line(far_crit)]),
                        section(INDEX_HEAD, [index_line(good), index_line(far)]))
        self.assertEqual(block, expected)
        self.check_receipt(block, sess, at(100),
                           [self.item(crit), self.item(far_crit), self.item(good, "line"), self.item(far, "line")],
                           source="resume", cycle=2, scope=[1, p.id, linked.id], project=p.id)


class NoProject(Case):
    def test_d3_e_chat_in_a_parent_folder(self):
        self.live()
        self.bootstrap()
        la = self.project("LA", folder="other/la")
        parent = os.path.join(self.T, "parent")
        self.git_repo("parent/one")
        self.git_repo("parent/two")
        sess = self.session(parent)
        c_crit = self.entry(None, 1, "Common critical rule", priority="critical", why="w")
        c_dec = self.entry(None, 2, "Common decision", kind="decision")
        first = self.start_block(sess, T0)
        expected = join("[Plot Armor] not linked to a project · " + self.marker_of(first), APPENDIX_E,
                        section(CRIT_HEAD, [crit_line(c_crit)]), section(ALL_HEAD, [common_line(c_dec)]))
        self.assertEqual(first, expected)
        self.check_receipt(first, sess, T0, [self.item(c_crit), self.item(c_dec)], scope=[1], project=None, cycle=1)
        self.assertEqual(self.sql(self.common, "SELECT * FROM chat_projects WHERE chain=?", (sess.sid,)), [])
        self.chat_project(sess.sid, la)
        a_crit = self.entry(la, 1, "Linked critical rule", priority="critical")
        a_dec = self.entry(la, 2, "Linked decision", kind="decision")
        block = self.start_block(sess, at(100), "resume")
        expected = join("[Plot Armor] not linked to a project · " + self.marker_of(block), APPENDIX_E,
                        section(CRIT_HEAD, [crit_line(c_crit), crit_line(a_crit)]),
                        section(ALL_HEAD, [common_line(c_dec)]),
                        section(INDEX_HEAD, [index_line(a_dec)]))
        self.assertEqual(block, expected)
        self.check_receipt(block, sess, at(100),
                           [self.item(c_crit), self.item(a_crit), self.item(c_dec), self.item(a_dec, "line")],
                           source="resume", cycle=2, scope=[1, la.id], project=None)


if __name__ == "__main__":
    unittest.main()
