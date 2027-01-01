"""Step 5: the section 4 cut rule and the adaptive steps."""
import os
import unittest

from s2_helper import (ALL_HEAD, APPENDIX_E, CRIT_HEAD, DAY, INDEX_HEAD, NOTES_HEAD, START_MAX, T0, Case, at,
                       common_line, crit_line, header, index_line, join, section, size, stamp)


def pad(prefix, length):
    return (prefix + " " + "x" * length)[:length]


class Limits(Case):
    def start_project(self):
        self.live()
        self.p = self.project("PA")
        self.sess = self.session(self.p.root)

    def many(self, proj, first, count, length=100, why=0, **kw):
        """Bulk seed; equal scores, so the shown order is the higher number first."""
        entries = [self.make_entry(proj, num, pad("item %04d" % num, length), why="w" * why, **kw)
                   for num in range(first, first + count)]
        if entries:
            import sqlite3
            con = sqlite3.connect(entries[0]["path"], timeout=10)
            con.executemany(self.ENTRY_SQL, [self._entry_row(e) for e in entries])
            con.commit()
            con.close()
        return entries[::-1]

    def check(self, block, expected, items, step, now=T0, source="startup", cycle=1, scope=None):
        self.assertEqual(block, expected)
        self.assertLessEqual(size(block), START_MAX)
        return self.check_receipt(block, self.sess, now, items, source=source, step=step, cycle=cycle,
                                  project=self.p.id, scope=scope)


    def no_questions(self, reasons='["demote"]', linked=()):
        """T9: a cut creates no question, in any store file, but the one of the full block in the file of the project (R-pa-87)
        and in the common file one for each linked project that was cut (R-pa-100)."""
        common = sorted('["linked_full","project:%d"]' % p.id for p in linked)
        folder = os.path.join(self.home, "stores")
        for name in os.listdir(folder):
            if name.endswith(".db"):
                path = os.path.join(folder, name)
                found = [r["reasons"] for r in self.sql(path, "SELECT reasons FROM questions")]
                self.assertEqual(sorted(found), [reasons] if os.path.samefile(path, self.p.path)
                                 else common if name == "common.db" else [], name)

    def demote_asked(self, proj):
        """The question of the full block got its answer before, so no new one comes (R-pa-87)."""
        self.insert(proj.path, "questions", dict(
            id="01D", tag="dddddddd", reasons='["demote"]', strict=0, text="x [q:dddddddd]", status="answered",
            options='["Show me the list","Not now"]', asked_at=stamp(T0), answered_at=stamp(T0), answer="Not now"))


class Steps(Limits):
    def test_d5_a_all_fits(self):
        self.start_project()
        normal = self.many(self.p, 100, 20, priority="normal")
        block = self.start_block(self.sess, T0)
        self.check(block, join(header(self.p, 0, 20, 0, self.marker_of(block)), APPENDIX_E,
                               section(INDEX_HEAD, [index_line(e) for e in normal])),
                   [self.item(e, "line") for e in normal], 1)

    def test_d5_b_normal_lines_become_a_count(self):
        self.start_project()
        important = self.many(self.p, 100, 3)
        self.many(self.p, 200, 100, priority="normal")
        block = self.start_block(self.sess, T0)
        lines = [index_line(e) for e in important] + ["- 100 normal entries not listed (pa list --priority normal)"]
        self.check(block, join(header(self.p, 0, 103, 0, self.marker_of(block)), APPENDIX_E,
                               section(INDEX_HEAD, lines)), [self.item(e, "line") for e in important], 2)

    def test_d5_b_task_lines_become_a_count(self):
        self.start_project()
        important = self.many(self.p, 100, 3)
        self.many(self.p, 200, 100, kind="task", priority="normal")
        block = self.start_block(self.sess, T0)
        lines = [index_line(e) for e in important] + ["- 100 open tasks (pa list --kind task)"]
        self.check(block, join(header(self.p, 0, 103, 0, self.marker_of(block)), APPENDIX_E,
                               section(INDEX_HEAD, lines)), [self.item(e, "line") for e in important], 3)

    def test_d5_b_normal_and_task_counts_together(self):
        self.start_project()
        important = self.many(self.p, 100, 3)
        self.many(self.p, 200, 30, priority="normal")
        self.many(self.p, 300, 100, kind="task", priority="important")
        block = self.start_block(self.sess, T0)
        lines = [index_line(e) for e in important] + [
            "- 30 normal entries not listed (pa list --priority normal)", "- 100 open tasks (pa list --kind task)"]
        self.check(block, join(header(self.p, 0, 133, 0, self.marker_of(block)), APPENDIX_E,
                               section(INDEX_HEAD, lines)), [self.item(e, "line") for e in important], 3)

    def test_d5_c_important_lines_are_refilled(self):
        self.start_project()
        important = self.many(self.p, 100, 200, length=80)
        block = self.start_block(self.sess, T0)
        lines = [index_line(e) for e in important]
        step_size = size(lines[0])
        self.assertEqual({size(l) for l in lines}, {step_size})

        def built(m):
            tail = '- %d more important entries (pa recall "<words>" or pa list --priority important)' % (200 - m)
            return join(header(self.p, 0, 200, 0, self.marker_of(block)), APPENDIX_E,
                        section(INDEX_HEAD, lines[:m] + [tail]))

        m = max(n for n in range(200) if size(built(n)) <= START_MAX)
        self.assertGreater(size(built(m)), START_MAX - (step_size + 3))
        self.check(block, built(m), [self.item(e, "line") for e in important[:m]], 3)
        self.no_questions()

    def test_d5_d_step_five_cuts_the_last_linked_project(self):
        self.start_project()
        la = self.project("LA")
        lb = self.project("LB")
        self.open_chain(self.sess)
        self.chat_project(self.sess.sid, la, created=at(1))
        self.chat_project(self.sess.sid, lb, created=at(2))
        self.many(self.p, 100, 3, priority="normal")
        self.many(self.p, 200, 2, kind="task", priority="normal")
        near = self.many(la, 100, 10)
        self.many(lb, 100, 100)
        self.note(self.p, 1, "11112222-3333")
        self.note(self.p, 2, "11112222-3333")
        q = self.question(self.p, 3, self.sess.sid)
        block = self.start_block(self.sess, at(100), "resume")
        lines = ["- 3 normal entries not listed (pa list --priority normal)",
                 "- 2 open tasks (pa list --kind task)",
                 "- LB: 100 entries not shown (pa list --project LB)"] + [index_line(e) for e in near]
        # 3 normal + 2 tasks + 10 + 100 linked + 2 notes; 1 held entry of the question
        expected = join(header(self.p, 0, 117, 1, self.marker_of(block)), APPENDIX_E,
                        "Waiting for the owner (1): pa list --questions",
                        NOTES_HEAD + "\n- 2 open handoff notes (pa handoff list)",
                        section(INDEX_HEAD, lines))
        r = self.check(block, expected, [self.item(e, "line") for e in near], 5, now=at(100), source="resume",
                       cycle=2, scope=[1, self.p.id, la.id, lb.id])
        self.assertEqual(q["project_id"], self.p.id)
        self.assertEqual([(l.get("project"), l.get("receipt")) for l in self.logs("linked_index_cut")],
                         [("LB", r["id"])])

    def test_d5_d_step_six_gives_one_line(self):
        self.start_project()
        self.open_chain(self.sess)
        crit = []
        for num in range(1, 13):
            crit.append(self.entry(self.p, num, pad("rule %02d" % num, 280), priority="critical"))
        common_crit = [self.entry(None, num, pad("shared %02d" % num, 280), priority="critical")
                       for num in range(1, 6)]
        shared = [self.entry(None, num, pad("note %02d" % num, 250), priority="normal") for num in range(6, 11)]
        linked = []
        for n in range(1, 41):
            proj = self.project("Q%02d" % n)
            linked.append(proj)
            self.chat_project(self.sess.sid, proj, created=at(n))
            self.many(proj, 100, 2)
        block = self.start_block(self.sess, at(100), "resume")
        elements = ["Q%02d 2" % n for n in range(40, 0, -1)]

        def one_line(k):
            return "- linked projects: %s, … (pa list --project <PREFIX>)" % ", ".join(elements[:k])

        line = one_line(max(k for k in range(1, 40) if size(one_line(k)) <= 200))
        four = crit + common_crit
        five = shared[::-1]
        expected = join(header(self.p, 17, 85, 0, self.marker_of(block)), APPENDIX_E,
                        section(CRIT_HEAD, [crit_line(e) for e in four]),
                        section(ALL_HEAD, [common_line(e) for e in five]), section(INDEX_HEAD, [line]))
        r = self.check(block, expected, [self.item(e) for e in four + five], 6, now=at(100), source="resume",
                       cycle=2, scope=[1, self.p.id] + [p.id for p in linked])
        cuts = self.logs("linked_index_cut")
        self.assertEqual(sorted(l.get("project") for l in cuts), sorted(p.prefix for p in linked))
        self.assertEqual({l.get("receipt") for l in cuts}, {r["id"]})
        self.no_questions('["demote","critical_count"]', linked)


class CriticalCut(Limits):
    def rules(self, proj, count, length):
        name = proj.prefix if proj else "ALL"
        return [self.entry(proj, num, pad("%s rule %02d" % (name, num), length), priority="critical")
                for num in range(1, count + 1)]

    def four_size(self, lines):
        return size("\n".join(lines))

    def test_d5_e_last_linked_project_is_cut(self):
        self.live()
        self.p = self.project("LH")
        aa = self.project("AA")
        bb = self.project("BB")

        def hundred(proj, count):
            return [self.entry(proj, num, pad("%s rule %d" % (proj.prefix, num), 100), priority="critical",
                               why="y" * 20, trust="owner") for num in range(101, 101 + count)]

        mine = hundred(self.p, 20)
        near = hundred(aa, 8)
        far = hundred(bb, 10)
        self.demote_asked(self.p)
        self.sess = self.session(self.p.root)
        self.open_chain(self.sess)
        self.chat_project(self.sess.sid, aa, created=at(360))
        self.chat_project(self.sess.sid, bb, created=at(420))
        block = self.start_block(self.sess, at(500), "resume")
        count = "- BB: 10 critical entries not shown (pa list --project BB --priority critical)"
        lines = [crit_line(e) for e in mine] + [count] + [crit_line(e) for e in near]
        self.assertEqual(self.four_size([crit_line(e) for e in mine + far + near]), 5547)
        self.assertEqual(self.four_size(lines), 4166)
        r = self.check(block, join(header(self.p, 38, 0, 0, self.marker_of(block)), APPENDIX_E,
                                   section(CRIT_HEAD, lines)), [self.item(e) for e in mine + near], 1,
                       now=at(500), source="resume", cycle=2, scope=[1, self.p.id, aa.id, bb.id])
        self.assertEqual([l.get("project") for l in self.logs("linked_critical_cut") if l.get("receipt") == r["id"]],
                         ["BB"])
        self.assertEqual([l for l in self.logs("block_over") if l.get("receipt") == r["id"]], [])
        self.no_questions(linked=[bb])

    def test_d5_e_common_lines_are_cut_when_no_linked_project_is_left(self):
        self.start_project()
        mine = self.rules(self.p, 16, 250)
        shared = self.rules(None, 6, 280)
        self.assertGreater(self.four_size([crit_line(e) for e in mine + shared]), 5300)
        block = self.start_block(self.sess, T0)
        lines = [crit_line(e) for e in mine] + [
            "- ALL: 6 critical entries not shown (pa list --project ALL --priority critical)"]
        self.assertLess(self.four_size(lines), 5100)
        r = self.check(block, join(header(self.p, 22, 0, 0, self.marker_of(block)), APPENDIX_E,
                                   section(CRIT_HEAD, lines)), [self.item(e) for e in mine], 1)
        self.assertEqual([l.get("receipt") for l in self.logs("block_over")], [r["id"]])
        self.assertEqual(self.logs("linked_critical_cut"), [])
        self.no_questions('["demote","critical_count"]')


if __name__ == "__main__":
    unittest.main()
