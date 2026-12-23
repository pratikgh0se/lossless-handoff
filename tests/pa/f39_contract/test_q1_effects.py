"""F39-I (nothing else changes), F39-J (log), F39-K (skipped parts), F39-L (answer), F39-M (chain)."""
import json
import unittest

from f39_fixtures import EMPTY, LATER, SID, SID2, Base, line


class Unchanged(Base):
    def night(self):
        """A conflict with a rejected old entry, and a question that exists before the run."""
        self.start()
        self.other = self.fill(["bravo"])[0]
        self.new, self.old = self.rb(old="rejected")

    def same(self, read):
        before = read()
        self.asked(self.new)
        self.assertEqual(read(), before)

    def test_F39I_entry_rows_unchanged(self):
        self.night()
        self.same(lambda: [self.entry(self.root, i) for i in (self.new, self.old, self.other)])

    def test_F39I_source_rows_unchanged(self):
        self.night()
        self.same(lambda: self.rows(self.project_db(self.root),
                                    "SELECT * FROM sources WHERE entry_id IN (?, ?) ORDER BY id",
                                    (self.new, self.old)))

    def test_F39I_conflict_row_stays_open(self):
        self.night()
        self.assertEqual(self.conflict_of(self.new)["status"], "open")
        self.same(lambda: self.conflict_of(self.new))

    def test_F39I_earlier_question_row_unchanged(self):
        self.night()
        self.same(lambda: self.all_questions(self.other))


class Log(Base):
    def one_line(self, entry_id, project):
        q = self.asked(entry_id)
        lines = self.lines_of(q["id"])
        self.assertEqual(len(lines), 1)
        e = lines[0]
        self.assertEqual((e.get("entry_id"), e.get("project")), (entry_id, project))
        self.assertEqual(e.get("reasons"), json.loads(q["reasons"]))
        self.assertIn(e.get("sid"), EMPTY)
        self.assertIn(e.get("chain"), EMPTY)
        return e

    def test_F39J_line_of_project_entry(self):
        self.start()
        self.one_line(self.waiting(priority="critical"), "LH")

    def test_F39J_line_of_common_entry(self):
        self.start()
        self.one_line(self.rc(), "ALL")

    def test_F39J_line_holds_no_text_why_or_quote(self):
        self.start()
        entry = self.rc()
        dumped = json.dumps(self.one_line(entry, "ALL")).lower()
        for secret in ("never skip the changelog", "readers need it"):
            self.assertNotIn(secret, dumped)

    def test_F39J_no_question_no_line(self):
        self.start()
        self.fill(["alpha"])
        before = len(self.question_lines())
        self.nightly()
        self.assertEqual(len(self.question_lines()), before)


class Skipped(Base):
    def test_F39K_not_skipped_when_a_question_is_made(self):
        self.start()
        self.asked(self.waiting())
        self.assertNotIn("deferred_questions", self.skipped())

    def test_F39K_not_skipped_when_no_question_is_made(self):
        self.start()
        self.nightly()
        self.assertNotIn("deferred_questions", self.skipped())

    def test_F39K_another_part_still_logged_skipped(self):
        self.start()
        self.nightly()
        self.assertTrue([p for p in self.skipped() if p != "deferred_questions"])


class Answer(Base):
    def answer(self, entry_id, choice, sid=SID):
        q = self.asked(entry_id)
        if sid != SID:
            self.chat(sid)
        code, res = self.typed_answer(sid, self.root, q, choice, choice)
        self.assertEqual((code, res.get("status")), (0, "applied"))
        row = [r for r in self.all_questions(entry_id) if r["id"] == q["id"]][0]
        self.assertEqual((row["status"], row["answer"]), ("answered", choice))
        self.nightly(now=LATER)
        self.assertEqual(self.questions(self.root, entry_id), [])
        return self.entry(self.root, entry_id)

    def saved(self, entry):
        self.assertEqual((entry["status"], entry["hold"]), ("active", 0))

    def b4(self):
        self.start()
        return self.waiting()

    def test_F39L_critical_save_as_important(self):
        self.start()
        entry = self.answer(self.waiting(priority="critical"), "Save as important")
        self.saved(entry)
        self.assertEqual(entry["priority"], "important")

    def test_F39L_answer_from_another_chat(self):
        self.start()
        self.saved(self.answer(self.waiting(priority="critical"), "Save as important", sid=SID2))

    def test_F39L_critical_do_not_save(self):
        self.start()
        entry = self.answer(self.waiting(priority="critical"), "Do not save")
        self.assertEqual(entry["status"], "rejected")

    def test_F39L_flag_save(self):
        self.start()
        self.saved(self.answer(self.tf(), "Save"))

    def test_F39L_flag_do_not_save(self):
        self.start()
        self.assertEqual(self.answer(self.tf(), "Do not save")["status"], "rejected")

    def test_F39L_empty_flag_save(self):
        self.saved(self.answer(self.b4(), "Save"))

    def test_F39L_empty_flag_do_not_save(self):
        self.assertEqual(self.answer(self.b4(), "Do not save")["status"], "rejected")


class Chain(Base):
    def chain_of(self, db, text):
        rows = self.rows(db, "SELECT q.chain FROM questions q JOIN entries e ON e.id = q.entry_id "
                             "WHERE e.text = ? AND q.status = 'pending'", (text,))
        self.assertEqual(len(rows), 1)
        return rows[0]["chain"]

    def test_F39M_distill_critical_line_in_project_file(self):
        self.start()
        self.distill(SID, self.root, line("task", "Write the bravo runbook", priority="critical"))
        self.assertIn(self.chain_of(self.project_db(self.root), "Write the bravo runbook"), EMPTY)

    def test_F39M_distill_scope_all_line_in_common_file(self):
        self.start()
        self.distill(SID, self.root, line("rule", "Never skip the changelog", why="Readers need it",
                                          quote="never skip the changelog", seg="S1", priority="important",
                                          scope="all"))
        self.assertIn(self.chain_of(self.common_db(), "Never skip the changelog"), EMPTY)

    def test_F39M_pa_save_critical_task_keeps_chain(self):
        self.start()
        self.save(self.root, "--kind", "task", "--text", "Write the charlie runbook",
                  "--why", "The owner asked for it", "--priority", "critical")
        self.assertEqual(self.chain_of(self.project_db(self.root), "Write the charlie runbook"), SID)

    def test_F39M_pa_save_scope_all_keeps_chain(self):
        self.start()
        self.save(self.root, "--kind", "decision", "--text", "Never skip the changelog", "--why", "Readers need it",
                  "--quote", "never skip the changelog", "--scope", "all")
        self.assertEqual(self.chain_of(self.common_db(), "Never skip the changelog"), SID)


if __name__ == "__main__":
    unittest.main()
