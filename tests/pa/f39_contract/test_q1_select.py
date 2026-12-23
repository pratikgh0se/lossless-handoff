"""F39-A to F39-F: which entries get a question, the limit, the order and the store files."""
import unittest

from f39_fixtures import (DC_ARGS, EMPTY, LATER, NIGHT, SID2, TASK_WHY, WORDS, Base, ms, task, within)


class BaseCase(Base):
    def test_F39A_waiting_entry_gets_one_pending_row(self):
        self.start()
        entry = self.waiting()
        q = self.asked(entry)
        self.assertEqual((q["entry_id"], q["status"]), (entry, "pending"))
        for column in ("chain", "answered_at", "answer", "answer_source", "op"):
            self.assertIn(q[column], EMPTY)
        self.assertTrue(within(q["asked_at"], NIGHT))
        self.assertEqual(len(q["id"]), 26)
        self.assertRegex(q["tag"], r"\A[0-9a-f]{8}\Z")
        self.assertEqual(self.tag_uses(q["tag"]), 1)
        self.assertTrue(q["text"].endswith(" [q:%s]" % q["tag"]))


class NoQuestion(Base):
    def none_for(self, entry_ids):
        """The run asks for a control waiting entry and adds no row for `entry_ids`."""
        control = self.waiting("zulu")
        before = [self.all_questions(i) for i in entry_ids]
        self.nightly()
        self.assertEqual(self.count([control]), [1])
        self.assertEqual([self.all_questions(i) for i in entry_ids], before)

    def status_case(self, status):
        self.start()
        ids = [self.waiting("alpha"), self.waiting("bravo")]
        self.set_entry(ids[0], status=status, hold=0)
        self.set_entry(ids[1], status=status, hold=1)
        self.none_for(ids)

    def origin_case(self, origin):
        self.start()
        entry = self.waiting()
        self.set_entry(entry, origin=origin)
        self.none_for([entry])

    def test_F39B_proposed_hold_0(self):
        self.start()
        entry = self.waiting()
        self.set_entry(entry, hold=0)
        self.none_for([entry])

    def test_F39B_status_active(self):
        self.status_case("active")

    def test_F39B_status_rejected(self):
        self.status_case("rejected")

    def test_F39B_status_archived(self):
        self.status_case("archived")

    def test_F39B_origin_pa_save(self):
        self.origin_case("pa_save")

    def test_F39B_origin_migration(self):
        self.origin_case("migration")

    def test_F39B_pending_question_kept_unchanged(self):
        self.start()
        self.none_for(self.fill(["alpha"]))


class OldRows(Base):
    def closed_row_case(self, status):
        self.start()
        entry = self.fill(["alpha"])[0]
        self.execute(self.project_db(self.root),
                     "UPDATE questions SET status = ?, answered_at = ? WHERE entry_id = ?", (status, ms(100), entry))
        old = self.all_questions(entry)
        new = self.asked(entry)
        self.assertEqual([q for q in self.all_questions(entry) if q["id"] != new["id"]], old)

    def test_F39B_only_answered_rows_gets_new_row(self):
        self.closed_row_case("answered")

    def test_F39B_only_moot_rows_gets_new_row(self):
        self.closed_row_case("moot")


class Limit(Base):
    def limit_case(self, p, w, made, other=0):
        self.start()
        words = iter(WORDS)
        self.fill([next(words) for _ in range(p)])
        for _ in range(other):
            self.save(self.root, "--kind", "task", "--text", task(next(words)), "--why", TASK_WHY,
                      "--priority", "critical")
        ids = [self.waiting(next(words)) for _ in range(w)]
        self.nightly()
        self.assertEqual(sum(self.count(ids)), made)

    def test_F39C_pending_10_waiting_2(self):
        self.limit_case(10, 2, 0)

    def test_F39C_pending_9_waiting_2(self):
        self.limit_case(9, 2, 1)

    def test_F39C_pa_save_questions_do_not_count(self):
        self.limit_case(7, 5, 3, other=5)

    def test_F39C_pending_0_waiting_11(self):
        self.limit_case(0, 11, 10)


class Order(Base):
    def test_F39D_oldest_created_at_first(self):
        self.start()
        self.fill(WORDS[:9])
        newer = self.waiting("sierra", created=ms(-100))
        older = self.waiting("tango", created=ms(-200))
        self.nightly()
        self.assertEqual(self.count([newer, older]), [0, 1])

    def test_F39D_same_created_at_lowest_num_first(self):
        self.start()
        self.fill(WORDS[:8])
        low = self.waiting("sierra", created=ms(-100))       # num 9
        high = self.waiting("tango", created=ms(-100))       # num 10
        self.fill(WORDS[8:9])
        self.nightly()
        self.assertEqual(self.count([low, high]), [1, 0])


class PerFile(Base):
    def test_F39E_full_project_file_common_entry_asked(self):
        self.start()
        self.fill(WORDS[:10])
        common = self.to_waiting(self.save(self.root, "--kind", "decision", *DC_ARGS)["id"])
        self.assertTrue(common.startswith("ALL-"))
        self.nightly()
        found = self.rows(self.common_db(), "SELECT id FROM questions WHERE entry_id = ? AND status = 'pending'",
                          (common,))
        self.assertEqual(len(found), 1)

    def test_F39E_full_project_file_second_project_asked(self):
        self.start()
        self.fill(WORDS[:10])
        other = self.chat(SID2, name="second-project")
        entry = self.held(other, task("sierra"), sid=SID2)
        self.nightly()
        self.assertEqual(self.count([entry], root=other), [1])


class Again(Base):
    def test_F39F_second_run_changes_nothing(self):
        self.start()
        entry = self.waiting()
        self.asked(entry)
        before = self.all_questions(entry)
        self.nightly(now=LATER)
        self.assertEqual(self.all_questions(entry), before)

    def test_F39F_freed_slot_asks_the_older_entry(self):
        self.start()
        full = self.fill(WORDS[:10])
        newer = self.waiting("sierra", created=ms(-100))
        older = self.waiting("tango", created=ms(-200))
        self.nightly()
        self.assertEqual(self.count([newer, older]), [0, 0])
        self.execute(self.project_db(self.root),
                     "UPDATE questions SET status = 'answered', answered_at = ? WHERE entry_id = ?",
                     (ms(100), full[0]))
        self.set_entry(full[0], status="rejected", hold=0)
        self.nightly(now=LATER)
        self.assertEqual(self.count([newer, older]), [0, 1])
        self.nightly(now="2026-12-03T04:10:00Z")
        self.assertEqual(self.count([newer, older]), [0, 1])


if __name__ == "__main__":
    unittest.main()
