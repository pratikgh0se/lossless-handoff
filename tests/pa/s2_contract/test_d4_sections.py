"""Step 4: the waiting section, the handoff notes section and md-delivered entries."""
import os
import unittest

from s2_helper import (ALL_HEAD, APPENDIX_E, CRIT_HEAD, DAY, HOUR, INDEX_HEAD, NOTES_HEAD, T0, Case, at,
                       common_line, crit_line, header, index_line, join, md_line, note_line, section,
                       waiting_full)


class Waiting(Case):
    def fixture(self):
        self.live()
        self.p = self.project("PA")
        self.sess = self.session(self.p.root)
        self.open_chain(self.sess)

    def sections(self, block):
        return block.split("\n\n")

    def waiting(self, block):
        return [s for s in self.sections(block) if s.startswith("Waiting for the owner")]

    def one_question_case(self, strict):
        self.fixture()
        crit = self.entry(self.p, 90, "Critical rule", priority="critical")
        q = self.question(self.p, 1, self.sess.sid, strict=strict)
        block = self.start_block(self.sess, at(100), "resume")
        expected = join(header(self.p, 1, 0, 1, self.marker_of(block)), APPENDIX_E, waiting_full(q, 1),
                        section(CRIT_HEAD, [crit_line(crit)]))
        self.assertEqual(block, expected)
        self.check_receipt(block, self.sess, at(100), [self.q_item(q), self.item(crit)], source="resume",
                           cycle=2, scope=[1, self.p.id], project=self.p.id, hashes=self.hashes([crit], [q]))

    def test_d4_a_non_strict_question(self):
        self.one_question_case(0)

    def test_d4_a_strict_question(self):
        self.one_question_case(1)

    def test_d4_a_oldest_question_and_count(self):
        self.fixture()
        self.question(self.p, 1, self.sess.sid, asked=at(-HOUR), words="newer one")
        old = self.question(None, 2, self.sess.sid, asked=at(-3 * HOUR), words="oldest one")
        self.question(self.p, 3, None, asked=at(-2 * HOUR), words="middle one")
        block = self.start_block(self.sess, at(100), "resume")
        self.assertEqual(self.waiting(block), [waiting_full(old, 3)])
        self.check_receipt(block, self.sess, at(100), [self.q_item(old)], source="resume", cycle=2,
                           scope=[1, self.p.id], project=self.p.id, hashes=self.hashes(questions=[old]))

    def test_d4_a_strict_oldest_of_three_questions(self):
        self.fixture()
        self.question(self.p, 1, self.sess.sid, asked=at(-HOUR), words="newer one")
        old = self.question(None, 2, self.sess.sid, asked=at(-3 * HOUR), words="oldest one", strict=1)
        self.question(self.p, 3, None, asked=at(-2 * HOUR), words="middle one")
        block = self.start_block(self.sess, at(100), "resume")
        expected = waiting_full(old, 3)
        self.assertTrue(expected.endswith(" (2 more after this one)"))
        self.assertEqual(self.waiting(block), [expected])
        self.check_receipt(block, self.sess, at(100), [self.q_item(old)], source="resume", cycle=2,
                           scope=[1, self.p.id], project=self.p.id, hashes=self.hashes(questions=[old]))

    def shown(self, chain_of, where="p", status="pending"):
        """Return (block, question) for one question; `chain_of` gives questions.chain."""
        self.fixture()
        linked = self.project("LA")
        outside = self.project("ZZ")
        self.chat_project(self.sess.sid, linked)
        proj = {"p": self.p, "common": None, "linked": linked, "outside": outside}[where]
        q = self.question(proj, 1, chain_of(), status=status)
        return self.start_block(self.sess, at(100), "resume"), q

    def visible(self, chain_of, where="p"):
        block, q = self.shown(chain_of, where)
        self.assertEqual(self.waiting(block), [waiting_full(q, 1)])
        self.assertEqual(self.sections(block)[2], waiting_full(q, 1))

    def hidden(self, chain_of, where="p", status="pending"):
        block, q = self.shown(chain_of, where, status)
        self.assertNotIn("Waiting for the owner", block.replace(APPENDIX_E, ""))
        self.assertNotIn(q["id"], block)

    def test_d4_b_question_of_this_chain(self):
        self.visible(lambda: self.sess.sid)

    def test_d4_b_question_of_no_chain(self):
        self.visible(lambda: None)

    def test_d4_b_question_of_a_silent_chain(self):
        self.visible(lambda: self.other_chain(at(-25 * HOUR)))

    def test_d4_b_question_of_an_ended_chain(self):
        self.visible(lambda: self.other_chain(at(-HOUR // 2), ended=at(-HOUR // 4)))

    def test_d4_b_question_in_the_common_file(self):
        self.visible(lambda: self.sess.sid, "common")

    def test_d4_b_question_in_a_linked_file(self):
        self.visible(lambda: self.sess.sid, "linked")

    def test_d4_b_question_of_another_live_chain(self):
        self.hidden(lambda: self.other_chain(at(-HOUR // 2)))

    def test_d4_b_question_outside_the_scope(self):
        self.hidden(lambda: None, "outside")

    def test_d4_b_answered_question(self):
        self.hidden(lambda: self.sess.sid, status="answered")

    def test_d4_b_moot_question(self):
        self.hidden(lambda: self.sess.sid, status="moot")


class Notes(Case):
    def fixture(self):
        self.live()
        self.p = self.project("PA")
        self.sess = self.session(self.p.root)
        self.open_chain(self.sess)

    def test_d4_c_notes_between_common_and_index(self):
        self.fixture()
        linked = self.project("LA")
        self.chat_project(self.sess.sid, linked)
        now = at(100)
        author = "abcdef12-3456-7890-abcd-ef1234567890"
        other = "99887766-5544-3322-1100-aabbccddeeff"
        common = self.entry(None, 1, "Common decision", kind="decision")
        task = self.entry(self.p, 1, "Project task", kind="task")
        n_min = self.note(self.p, 2, author, title="T" * 80, next_step="N" * 200, verify="V" * 80,
                          refs="R" * 80, changed=now - (at(5 * 60 + 20) - T0))
        n_hour = self.note(self.p, 3, other, title="Second note", next_step="Do the second thing",
                           changed=now - (at(3 * HOUR + 60) - T0))
        n_day = self.note(self.p, 4, author, title="Third note", next_step="Do the third thing",
                          verify="run tests", changed=now - (at(2 * DAY + 60) - T0))
        self.note(self.p, 5, other, title="Fourth note", changed=now - (at(3 * DAY) - T0))
        self.note(self.p, 6, other, title="Old note", changed=now - (at(8 * DAY) - T0))
        self.note(self.p, 7, self.sess.sid, title="Own note")
        self.note(self.p, 8, other, title="Done note", state="done")
        self.note(self.p, 9, other, title="Withdrawn note", state="withdrawn")
        self.note(linked, 1, other, title="Linked note")
        block = self.start_block(self.sess, now, "resume")
        notes = [n_min, n_hour, n_day]
        lines = [note_line(e, now) for e in notes] + ["- 2 more handoff notes (pa handoff list)"]
        parts = block.split("\n\n")
        self.assertEqual(parts[2:], [section(ALL_HEAD, [common_line(common)]), section(NOTES_HEAD, lines),
                                     section(INDEX_HEAD, [index_line(task)])])
        self.check_receipt(block, self.sess, now,
                           [self.item(common)] + [self.item(e) for e in notes] + [self.item(task, "line")],
                           source="resume", cycle=2, scope=[1, self.p.id, linked.id], project=self.p.id,
                           hashes=self.hashes(notes))

    def test_d4_c_seven_days_and_short_ages(self):
        self.fixture()
        now = at(100)
        edge = self.note(self.p, 1, "11112222-3333", title="Edge note", changed=now - (at(7 * DAY) - T0))
        young = self.note(self.p, 2, "44445555-6666", title="Young note", changed=now - (at(30) - T0))
        self.note(self.p, 3, "44445555-6666", title="Past note", changed=now - (at(7 * DAY + 60) - T0))
        block = self.start_block(self.sess, now, "resume")
        self.assertEqual(block.split("\n\n")[2:],
                         [section(NOTES_HEAD, [note_line(young, now), note_line(edge, now),
                                               "- 1 more handoff notes (pa handoff list)"])])

    def test_d4_c_only_old_notes_give_the_count_line(self):
        self.fixture()
        self.note(self.p, 1, "11112222-3333", changed=at(-9 * DAY))
        self.note(self.p, 2, "11112222-3333", changed=at(-10 * DAY))
        block = self.start_block(self.sess, at(100), "resume")
        self.assertEqual(block.split("\n\n")[2:],
                         [NOTES_HEAD + "\n- 2 more handoff notes (pa handoff list)"])
        self.check_receipt(block, self.sess, at(100), [], source="resume", cycle=2, project=self.p.id)


class MdDelivered(Case):
    def fixture(self, md_file=None, cwd=None):
        self.live()
        self.p = self.project("PA", md_file=md_file)
        folder = os.path.join(self.p.root, cwd) if cwd else self.p.root
        os.makedirs(folder, exist_ok=True)
        self.sess = self.session(folder)
        self.a = self.entry(self.p, 1, "First critical rule", priority="critical", why="first reason")
        self.b = self.entry(self.p, 2, "Second critical rule", priority="critical")
        self.path = os.path.join(self.p.root, md_file or "CLAUDE.md")
        self.user = os.path.join(self.claude, "CLAUDE.md")

    def run_block(self, in_section, in_md, items, missing=(), nc=None):
        block = self.start_block(self.sess, T0)
        expected = join(header(self.p, nc if nc is not None else 2, 0, 0, self.marker_of(block)), APPENDIX_E,
                        section(CRIT_HEAD, [crit_line(e) for e in in_section]))
        self.assertEqual(block, expected)
        r = self.check_receipt(block, self.sess, T0, [self.item(e) for e in items], project=self.p.id,
                               md=in_md, cycle=1)
        got = sorted((l.get("entry_id"), l.get("project"), l.get("file"), l.get("receipt"))
                     for l in self.logs("md_line_missing"))
        self.assertEqual(got, sorted((e["id"], e["id"].split("-")[0], path, r["id"]) for e, path in missing))

    def test_d4_d_all_delivered_by_the_project_file(self):
        self.fixture()
        self.md_write(self.path, [md_line(self.a), md_line(self.b)])
        self.md_row(self.path, self.p.id)
        self.run_block([], [self.p.id], [])

    def test_d4_d_local_md_file(self):
        self.fixture(md_file="CLAUDE.local.md")
        self.md_write(self.path, [md_line(self.a), md_line(self.b)])
        self.md_row(self.path, self.p.id)
        self.run_block([], [self.p.id], [])

    def test_d4_d_cwd_inside_the_root(self):
        self.fixture(cwd="src/deep")
        self.md_write(self.path, [md_line(self.a), md_line(self.b)])
        self.md_row(self.path, self.p.id)
        self.run_block([], [self.p.id], [])

    def test_d4_d_user_file(self):
        self.fixture()
        c = self.entry(None, 1, "Common critical rule", priority="critical", why="everywhere")
        self.md_write(self.user, [md_line(c)])
        self.md_row(self.user, 1)
        self.run_block([self.a, self.b], [1], [self.a, self.b], nc=3)

    def test_d4_d_line_missing_from_the_section(self):
        self.fixture()
        self.md_write(self.path, [md_line(self.a)])
        self.md_row(self.path, self.p.id)
        self.run_block([self.b], [self.p.id], [self.b], [(self.b, self.path)])

    def test_d4_d_line_with_another_why(self):
        self.fixture()
        self.md_write(self.path, [md_line(dict(self.a, why="stale reason")), md_line(self.b)])
        self.md_row(self.path, self.p.id)
        self.run_block([self.a], [self.p.id], [self.a], [(self.a, self.path)])

    def test_d4_d_line_with_another_text(self):
        self.fixture()
        self.md_write(self.path, [md_line(self.a), md_line(dict(self.b, text="Edited by hand"))])
        self.md_row(self.path, self.p.id)
        self.run_block([self.b], [self.p.id], [self.b], [(self.b, self.path)])

    def test_d4_d_line_outside_the_markers_does_not_count(self):
        self.fixture()
        self.md_write(self.path, [md_line(self.a)], before="# Notes\n\n%s\n\n" % md_line(self.b))
        self.md_row(self.path, self.p.id)
        self.run_block([self.b], [self.p.id], [self.b], [(self.b, self.path)])

    def test_d4_d_file_without_markers(self):
        self.fixture()
        self.md_write(self.path, [md_line(self.a), md_line(self.b)], markers=False)
        self.md_row(self.path, self.p.id)
        self.run_block([self.a, self.b], [self.p.id], [self.a, self.b],
                       [(self.a, self.path), (self.b, self.path)])

    def test_d4_d_missing_file(self):
        self.fixture()
        self.md_row(self.path, self.p.id)
        self.run_block([self.a, self.b], [self.p.id], [self.a, self.b],
                       [(self.a, self.path), (self.b, self.path)])

    def test_d4_d_state_not_ok(self):
        self.fixture()
        self.md_write(self.path, [md_line(self.a), md_line(self.b)])
        self.md_row(self.path, self.p.id, state="markers_bad")
        self.run_block([self.a, self.b], [], [self.a, self.b])

    def test_d4_d_no_md_files_row(self):
        self.fixture()
        self.md_write(self.path, [md_line(self.a), md_line(self.b)])
        self.run_block([self.a, self.b], [], [self.a, self.b])

    def test_d4_d_linked_project_outside_the_cwd(self):
        self.fixture()
        linked = self.project("LA")
        far = self.entry(linked, 1, "Linked critical rule", priority="critical")
        path = os.path.join(linked.root, "CLAUDE.md")
        self.md_write(path, [md_line(far)])
        self.md_row(path, linked.id)
        self.md_write(self.path, [md_line(self.a), md_line(self.b)])
        self.md_row(self.path, self.p.id)
        self.open_chain(self.sess)
        self.chat_project(self.sess.sid, linked)
        block = self.start_block(self.sess, at(100), "resume")
        self.assertEqual(block, join(header(self.p, 3, 0, 0, self.marker_of(block)), APPENDIX_E,
                                     section(CRIT_HEAD, [crit_line(far)])))
        self.check_receipt(block, self.sess, at(100), [self.item(far)], source="resume", cycle=2,
                           project=self.p.id, md=[self.p.id], scope=[1, self.p.id, linked.id])
        self.assertEqual(self.logs("md_line_missing"), [])


if __name__ == "__main__":
    unittest.main()
