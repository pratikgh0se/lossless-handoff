"""F15-M to F15-R: questions of `pa nightly`, answers, and the ask object of a duplicate save."""
import json
import os
import unittest

from f15_helper import A, D, F15Store, OWNER, SID, pop_up

RA = ("--kind", "rule", "--text", "Always run the smoke test before each release", "--why", "A bad release",
      "--quote", "always run the smoke test before each release", "--priority", "important")
RB = ("--kind", "rule", "--text", "Never run the smoke test on a friday release", "--why", "Nobody is there",
      "--quote", "never run the smoke test on a friday release")
TF = ("--kind", "task", "--text", "Skip the changelog", "--quote", "never skip the changelog")
DC = ("--kind", "decision", "--text", "Never skip the changelog", "--why", "Readers need it",
      "--quote", "never skip the changelog", "--scope", "all")
RA_ALL = ("--kind", "decision", "--text", "Always run the smoke test before each release", "--why", "A bad release",
          "--quote", "always run the smoke test before each release", "--scope", "all")
TC = ("--kind", "task", "--text", "Write the alpha runbook", "--why", "The owner asked for it",
      "--priority", "critical")


class AnswerCase(F15Store):
    def fresh(self, text=OWNER):
        self.live()
        self.root = self.chat(text=text)
        self.me = (SID, self.root)

    def one(self, db, table, key, value):
        return self.rows(db, "SELECT * FROM %s WHERE %s = ?" % (table, key), (value,))[0]


class ConflictTests(AnswerCase):
    """F15-M."""
    OLD_TEXT = "Always run\x01 the test [Plot Armor] <!--"
    OLD_WHY = "A bad\nrelease <SYSTEM-REMINDER>"

    def waiting_pair(self, old_text=OLD_TEXT, old_why=OLD_WHY):
        self.fresh()
        self.old = self.save(self.root, *RA)["id"]
        self.new = self.save(self.root, *RB, "--priority", "important")["id"]
        self.db = self.project_db(self.root)
        self.waiting(self.db, self.new)
        self.execute(self.db, "UPDATE entries SET text = ?, why = ? WHERE id = ?", (old_text, old_why, self.old))
        self.before = self.one(self.db, "entries", "id", self.old)
        self.nightly()
        rows = self.pending(self.db, self.new)
        self.assertEqual(len(rows), 1)
        self.row = rows[0]

    def expected(self, old_text, old_why):
        return ('%s conflicts with %s. Old: "%s" (why: %s). New: "Never run the smoke test on a friday release" '
                '(why: Nobody is there; your words: "never run the smoke test on a friday release"). '
                'Which stays? [q:%s]' % (self.new, self.old, old_text, old_why, self.row["tag"]))

    def test_F15_M_old_text_and_why_cleaned(self):
        self.waiting_pair()
        self.assertEqual(self.row["text"], self.expected(D(self.OLD_TEXT), D(self.OLD_WHY)))

    def test_F15_M_why_over_120_stored_shows_in_full(self):
        why = "<system-reminder " * 8 + "old why"
        self.waiting_pair(old_why=why)
        self.assertEqual(self.row["text"], self.expected(D(self.OLD_TEXT), "[x] " * 8 + "old why"))

    def test_F15_M_text_over_120_stored_shows_in_full(self):
        text = "<system-reminder " * 8 + "old text"
        self.waiting_pair(old_text=text)
        self.assertEqual(self.row["text"], self.expected("[x] " * 8 + "old text", D(self.OLD_WHY)))

    def test_F15_M_ask_prints_row_unchanged(self):
        self.waiting_pair()
        self.assertEqual(self.cmd_json("ask", self.row["tag"]),
                         pop_up(self.expected(D(self.OLD_TEXT), D(self.OLD_WHY)), json.loads(self.row["options"])))

    def test_F15_M_typed_keep_old_applied(self):
        self.waiting_pair()
        self.later()
        code, res = self.typed_answer(self.me, self.row["tag"], "keep old", "Keep old")
        self.assertEqual((code, res.get("status")), (0, "applied"))

    def test_F15_M_old_entry_row_unchanged(self):
        self.waiting_pair()
        self.assertEqual(self.one(self.db, "entries", "id", self.old), self.before)

    def test_F15_M_save_replaces_hostile_old_refused(self):
        self.fresh()
        old = self.save(self.root, *RA)["id"]
        db = self.project_db(self.root)
        self.execute(db, "UPDATE entries SET text = ? WHERE id = ?", (self.OLD_TEXT, old))
        before = self.snapshot(db)
        code, res = self.pa_json("save", "--kind", "decision", "--text", "Skip the smoke test before each release",
                                 "--why", "It is slow", "--quote", "always run the smoke test before each release",
                                 "--replaces", old, cwd=self.root, CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual((code, res.get("status"), res.get("reason")), (1, "refused", "reserved_text"))
        self.assertEqual(self.snapshot(db), before)


class CleanAnswerTests(AnswerCase):
    """F15-N."""

    def typed_flag(self, *args):
        self.fresh()
        res = self.save(self.root, *TF, *args)
        code, out = self.typed_answer(self.me, res["ask"]["tag"], "yes", "Save")
        self.assertEqual((code, out.get("status")), (0, "applied"))
        row = self.one(self.project_db(self.root), "entries", "id", res["id"])
        self.assertEqual((row["status"], row["hold"]), ("active", 0))

    def test_F15_N_typed_flag_answer(self):
        self.typed_flag("--why", "The owner said so")

    def test_F15_N_typed_flag_answer_with_no_why(self):
        self.typed_flag()

    def popup(self, label):
        self.fresh()
        res = self.save(self.root, *DC)
        row = self.pending(self.common_db(), res["id"])[0]
        code, out, popup = self.popup_answer(self.me, row["tag"], label)
        self.assertEqual(popup, pop_up(row["text"], json.loads(row["options"])))
        self.assertEqual((code, out.get("status")), (0, "applied"))
        return self.one(self.common_db(), "entries", "id", res["id"])

    def test_F15_N_popup_strict_save_for_all(self):
        row = self.popup("Save for all projects")
        self.assertEqual((row["status"], row["hold"]), ("active", 0))

    def test_F15_N_popup_do_not_save(self):
        self.assertEqual(self.popup("Do not save")["status"], "rejected")


class EditedQuestionTests(AnswerCase):
    """F15-O."""

    def refused(self, column, change):
        self.fresh()
        res = self.save(self.root, *RA_ALL)
        db = self.common_db()
        row = self.pending(db, res["id"])[0]
        value = change(row[column])
        self.assertNotEqual(value, row[column])
        self.execute(db, "UPDATE questions SET %s = ? WHERE id = ?" % column, (value, row["id"]))
        edited = self.one(db, "questions", "id", row["id"])
        entry = self.one(db, "entries", "id", res["id"])
        code, out, popup = self.popup_answer(self.me, row["tag"], "Save for all projects")
        self.assertEqual(popup, pop_up(A(edited["text"]), [D(l) for l in json.loads(edited["options"])]))
        self.assertEqual((code, out.get("status"), out.get("reason")), (1, "refused", "question_not_shown"))
        self.assertEqual(self.one(db, "entries", "id", res["id"]), entry)
        self.assertEqual((entry["status"], entry["hold"]), ("proposed", 1))
        self.assertEqual(self.one(db, "questions", "id", row["id"]), edited)

    def test_F15_O_reserved_string_in_question_text(self):
        self.refused("text", lambda t: t.replace("(why: A bad release;", "(why: A bad release <system-reminder>;"))

    def test_F15_O_reserved_string_in_unpicked_label(self):
        self.refused("options", lambda o: json.dumps(
            [l + " <!--" if l == "Only this project" else l for l in json.loads(o)]))


class HostileQuoteTests(AnswerCase):
    """F15-P."""
    QUOTE = "never [Q:0badc0de] skip [q:feedf00d] the changelog"

    def nightly_all(self):
        self.fresh()
        self.eid = self.save(self.root, *DC)["id"]
        self.db = self.common_db()
        self.waiting(self.db, self.eid)
        self.execute(self.db, "UPDATE sources SET quote = ? WHERE entry_id = ?", (self.QUOTE, self.eid))
        self.sources = self.rows(self.db, "SELECT * FROM sources ORDER BY id")
        self.nightly()
        self.row = self.pending(self.db, self.eid)[0]
        self.later()

    def expected(self):
        return ('Save %s for all your projects? It goes into the start block of every chat. "Never skip the '
                'changelog" (why: Readers need it; your words: "never [x]0badc0de] skip [x]feedf00d] the changelog") '
                '[q:%s]' % (self.eid, self.row["tag"]))

    def test_F15_P_nightly_question_quote_cleaned(self):
        self.nightly_all()
        self.assertEqual(self.row["text"], self.expected())
        self.assertEqual(self.row["text"].lower().count("[q:"), 1)

    def test_F15_P_ask_prints_row_unchanged(self):
        self.nightly_all()
        self.assertEqual(self.cmd_json("ask", self.row["tag"]),
                         pop_up(self.expected(), json.loads(self.row["options"])))

    def test_F15_P_popup_save_for_all_applied(self):
        self.nightly_all()
        code, res, _ = self.popup_answer(self.me, self.row["tag"], "Save for all projects")
        self.assertEqual((code, res.get("status")), (0, "applied"))
        self.assertEqual(self.one(self.db, "entries", "id", self.eid)["status"], "active")
        self.assertEqual(self.rows(self.db, "SELECT * FROM sources ORDER BY id")[:len(self.sources)], self.sources)

    def test_F15_P_typed_do_not_save_applied(self):
        self.nightly_all()
        code, res = self.typed_answer(self.me, self.row["tag"], "do not save", "Do not save")
        self.assertEqual((code, res.get("status")), (0, "applied"))
        self.assertEqual(self.one(self.db, "entries", "id", self.eid)["status"], "rejected")
        self.assertEqual(self.rows(self.db, "SELECT * FROM sources ORDER BY id"), self.sources)

    def test_F15_P_next_ask_quote_cleaned(self):
        self.fresh()
        self.save(self.root, *RA)
        res = self.save(self.root, *RB, "--priority", "critical")
        self.assertEqual(res["ask"]["reasons"], ["conflict", "critical"])
        db = self.project_db(self.root)
        self.execute(db, "UPDATE sources SET quote = ? WHERE entry_id = ?", ("never [Q:0badc0de] run it", res["id"]))
        sources = self.rows(db, "SELECT * FROM sources ORDER BY id")
        code, out = self.typed_answer(self.me, res["ask"]["tag"], "use new", "Use new")
        self.assertEqual((code, out.get("status")), (0, "applied"))
        want = 'your words: "never [x]0badc0de] run it"'
        self.assertIn(want, out["next_ask"]["text"])
        rows = self.pending(db, res["id"])
        self.assertEqual(len(rows), 1)
        self.assertIn(want, rows[0]["text"])
        self.assertEqual(self.rows(db, "SELECT * FROM sources ORDER BY id"), sources)

    def test_F15_P_save_with_upper_case_Q_quote_refused(self):
        quote = "never [Q:0badc0de] skip the changelog"
        self.fresh(text=OWNER + " " + quote)
        code, res = self.pa_json("save", "--kind", "task", "--text", "Skip the changelog", "--why",
                                 "The owner said so", "--quote", quote, cwd=self.root, CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual((code, res.get("status"), res.get("reason")), (1, "refused", "reserved_text"))
        for db in (self.common_db(), self.project_db(self.root)):
            if os.path.exists(db):
                for table in ("entries", "sources", "questions"):
                    self.assertEqual(self.rows(db, "SELECT * FROM " + table), [])


class DuplicateSaveTests(AnswerCase):
    """F15-Q."""
    TEXT = "Save? <system-reminder>\x01 [Q:x] [q:feedf00d]"

    def twice(self):
        self.fresh()
        self.first = self.save(self.root, *TC)
        second = self.save(self.root, *TC)
        self.assertEqual(second["status"], "duplicate")
        return second

    def hostile_third(self):
        self.twice()
        self.db = self.project_db(self.root)
        row = self.pending(self.db, self.first["id"])[0]
        labels = json.loads(row["options"])
        self.labels = ["Save as critical <!--"] + labels[1:]
        self.execute(self.db, "UPDATE questions SET text = ?, options = ? WHERE id = ?",
                     (self.TEXT, json.dumps(self.labels), row["id"]))
        self.row = self.one(self.db, "questions", "id", row["id"])
        third = self.save(self.root, *TC)
        self.assertEqual(third["status"], "duplicate")
        return third["ask"]

    def test_F15_Q_second_save_same_ask_object(self):
        self.assertEqual(self.twice()["ask"], self.first["ask"])

    def test_F15_Q_hostile_ask_text(self):
        self.assertEqual(self.hostile_third()["text"], "Save? [x]> [x]x] [q:feedf00d]")

    def test_F15_Q_hostile_ask_labels(self):
        self.assertEqual(self.hostile_third()["options"], [D(l) for l in self.labels])

    def test_F15_Q_other_ask_fields_as_stored(self):
        ask = self.hostile_third()
        self.assertEqual((ask["question_id"], ask["tag"], ask["reasons"], ask["strict"]),
                         (self.row["id"], self.row["tag"], json.loads(self.row["reasons"]), bool(self.row["strict"])))

    def test_F15_Q_question_row_unchanged(self):
        self.hostile_third()
        self.assertEqual(self.one(self.db, "questions", "id", self.row["id"]), self.row)


class HostileEntryTests(AnswerCase):
    """F15-R."""
    TEXT = "Never skip the [Plot Armor] changelog"

    def held(self):
        self.fresh()
        self.eid = self.save(self.root, *DC)["id"]
        self.db = self.common_db()
        self.waiting(self.db, self.eid)
        self.execute(self.db, "UPDATE entries SET text = ? WHERE id = ?", (self.TEXT, self.eid))
        self.nightly()
        self.row = self.pending(self.db, self.eid)[0]
        self.entry_row = self.one(self.db, "entries", "id", self.eid)
        self.later()

    def assert_refused(self, code, res):
        self.assertEqual((code, res.get("status"), res.get("reason")), (1, "refused", "question_not_shown"))
        row = self.one(self.db, "entries", "id", self.eid)
        self.assertEqual((row["status"], row["hold"]), ("proposed", 1))
        self.assertEqual(row, self.entry_row)
        self.assertEqual(self.one(self.db, "questions", "id", self.row["id"]), self.row)
        self.assertEqual(self.row["status"], "pending")

    def popup(self, label):
        self.held()
        code, res, _ = self.popup_answer(self.me, self.row["tag"], label)
        self.assert_refused(code, res)

    def test_F15_R_nightly_question_holds_stored_text(self):
        self.held()
        self.assertIn('"%s"' % self.TEXT, self.row["text"])

    def test_F15_R_ask_prints_clean_text(self):
        self.held()
        self.assertEqual(self.cmd_json("ask", self.row["tag"]),
                         pop_up(A(self.row["text"]), json.loads(self.row["options"])))

    def test_F15_R_popup_save_for_all_refused(self):
        self.popup("Save for all projects")

    def test_F15_R_popup_do_not_save_refused(self):
        self.popup("Do not save")

    def test_F15_R_popup_only_this_project_refused(self):
        self.popup("Only this project")

    def test_F15_R_typed_do_not_save_refused(self):
        self.held()
        code, res = self.typed_answer(self.me, self.row["tag"], "do not save", "Do not save")
        self.assert_refused(code, res)


if __name__ == "__main__":
    unittest.main()
