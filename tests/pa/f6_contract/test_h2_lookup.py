"""Step 2: one question lookup for ask and answer (U3, U4, H2-A to H2-H)."""
import unittest

import f6_helper as h

OTHER_QID = "01ARZ3NDEKTSV4RRFFQ69G5FQ2"


class Lookup(h.PaCase):
    def setUp(self):
        super().setUp()
        self.lh = self.make_project()

    def first(self):
        ask = self.held()["ask"]
        q = self.one(self.lh, "SELECT * FROM questions WHERE id=?", (ask["question_id"],))
        return q

    def two(self):
        """Two held questions of the LH file, Q1.id < Q2.id."""
        a = self.held()["ask"]["question_id"]
        b = self.held(h.HELD2_TEXT, h.HELD2_WHY, h.HELD2_QUOTE)["ask"]["question_id"]
        return [self.one(self.lh, "SELECT * FROM questions WHERE id=?", (i,)) for i in sorted((a, b))]

    def set_question(self, db, qid, status):
        self.execute(db, "UPDATE questions SET status=? WHERE id=?", (status, qid))

    def set_entry(self, db, entry_id, status):
        self.execute(db, "UPDATE entries SET status=? WHERE id=?", (status, entry_id))

    def assert_closed(self, ref):
        code, out, _ = self.spa("ask", ref)
        self.assertEqual(code, 1)
        self.assertEqual(self.obj(out), h.CLOSED_JSON)

    def assert_shown(self, ref, q):
        code, out, _ = self.spa("ask", ref)
        self.assertEqual(code, 0)
        self.assertEqual(self.obj(out), h.popup_input(q["text"], h.json.loads(q["options"])))

    def assert_unknown(self, ref):
        code, out, _ = self.spa("ask", ref)
        self.assertEqual((code, out), (2, ""))

    def picked(self, ref):
        """pa answer with an unheard quote: (question_id of its answer line, refusal reason)."""
        before = len(self.events("answer"))
        code, out, _ = self.spa("answer", ref, "--choice", "Save", "--quote", h.UNHEARD)
        self.assertEqual(code, 1)
        lines = self.events("answer")
        self.assertEqual(len(lines), before + 1)
        return lines[-1]["question_id"], self.obj(out)["reason"]

    # H2-A
    def closed_by_entry(self, status):
        q = self.first()
        self.set_entry(self.lh, q["entry_id"], status)
        self.assert_closed(q["tag"])
        self.assert_closed(q["id"])
        self.assertEqual(self.picked(q["tag"]), (q["id"], "question_closed"))
        self.assertEqual(self.one(self.lh, "SELECT status FROM questions WHERE id=?", (q["id"],))["status"],
                         "pending")

    def test_h2_a_archived_entry_closes_the_question(self):
        self.closed_by_entry("archived")

    def test_h2_a_rejected_entry_closes_the_question(self):
        self.closed_by_entry("rejected")

    # H2-B
    def test_h2_b_proposed_or_active_entry_is_open(self):
        q = self.first()
        for status in ("proposed", "active"):
            for priority in ("critical", "important", "normal"):
                with self.subTest(status=status, priority=priority):
                    self.execute(self.lh, "UPDATE entries SET status=?, priority=? WHERE id=?",
                                 (status, priority, q["entry_id"]))
                    self.assert_shown(q["tag"], q)
                    self.assert_shown(q["id"], q)

    # H2-C
    def test_h2_c_answered_or_moot_is_closed_and_no_row_is_unknown(self):
        q = self.first()
        for qstatus in ("answered", "moot"):
            for estatus in ("proposed", "active", "archived", "rejected"):
                with self.subTest(question=qstatus, entry=estatus):
                    self.set_question(self.lh, q["id"], qstatus)
                    self.set_entry(self.lh, q["entry_id"], estatus)
                    self.assert_closed(q["tag"])
        self.assert_unknown("no-such-question")

    # U3 case 2
    def test_h2_u3_closed_old_entry_of_the_conflict(self):
        self.say(h.HELD_QUOTE)
        self.seed_entry(self.lh, "LH-D8", 2, 8, status="proposed", hold=1)
        self.seed_entry(self.lh, "LH-D9", 2, 9, status="archived")
        self.seed_conflict(self.lh, "C1", "LH-D8", "LH-D9")
        self.seed_question(self.lh, OTHER_QID, "0badc0de", "LH-D8", conflict_id="C1")
        self.assert_closed("0badc0de")
        self.assert_closed(OTHER_QID)
        self.assertEqual(self.picked("0badc0de"), (OTHER_QID, "question_closed"))

    # H2-D
    def pairs(self, mirror):
        q1, q2 = self.two()
        if mirror:
            ref = q2["id"]
            self.execute(self.lh, "UPDATE questions SET tag=? WHERE id=?", (ref, q1["id"]))
        else:
            ref = q1["id"]
            self.execute(self.lh, "UPDATE questions SET tag=? WHERE id=?", (ref, q2["id"]))
        for s1 in ("pending", "answered", "moot"):
            for s2 in ("pending", "answered", "moot"):
                with self.subTest(q1=s1, q2=s2):
                    self.set_question(self.lh, q1["id"], s1)
                    self.set_question(self.lh, q2["id"], s2)
                    row = q1 if (s1 == "pending" and s2 != "pending") else q2
                    closed = s1 != "pending" and s2 != "pending"
                    self.assertEqual(self.picked(ref),
                                     (row["id"], "question_closed" if closed else "quote_not_found"))
                    if closed:
                        self.assert_closed(ref)
                    else:
                        self.assert_shown(ref, row)

    def test_h2_d_ref_is_id_of_q1_and_tag_of_q2(self):
        self.pairs(False)

    def test_h2_d_ref_is_tag_of_q1_and_id_of_q2(self):
        self.pairs(True)

    # H2-E
    def test_h2_e_closed_pick_does_not_fall_back(self):
        q1, q2 = self.two()
        ref = q1["id"]
        self.execute(self.lh, "UPDATE questions SET tag=? WHERE id=?", (ref, q2["id"]))
        self.set_entry(self.lh, q2["entry_id"], "archived")
        self.assertEqual(self.picked(ref), (q2["id"], "question_closed"))
        self.assert_closed(ref)

    # H2-F
    def test_h2_f_same_tag_in_two_files(self):
        q = self.first()
        common = self.common_db()
        self.seed_entry(common, "ALL-D1", 1, 1, status="proposed", hold=1)
        self.seed_question(common, OTHER_QID, "0badc0de", "ALL-D1", text="The common file question [q:0badc0de]")
        self.execute(common, "UPDATE questions SET tag=? WHERE id=?", (q["tag"], OTHER_QID))
        other = self.one(common, "SELECT * FROM questions WHERE id=?", (OTHER_QID,))
        places = {q["id"]: (self.lh, q), OTHER_QID: (common, other)}
        states = {"open": ("pending", "proposed"), "answered": ("answered", "proposed"),
                  "moot": ("moot", "proposed"), "entry_closed": ("pending", "archived")}
        for a in states:
            for b in states:
                with self.subTest(project=a, common=b):
                    for (db, row), state in zip(places.values(), (a, b)):
                        self.set_question(db, row["id"], states[state][0])
                        self.set_entry(db, row["entry_id"], states[state][1])
                    qid, reason = self.picked(q["tag"])
                    self.assertIn(qid, places)
                    closed = (a if qid == q["id"] else b) != "open"
                    self.assertEqual(reason, "question_closed" if closed else "quote_not_found")
                    if closed:
                        self.assert_closed(q["tag"])
                    else:
                        self.assert_shown(q["tag"], places[qid][1])

    # H2-G
    def test_h2_g_entry_id_is_no_ref_of_ask(self):
        q = self.first()
        self.assertEqual(q["entry_id"], "LH-D1")
        self.assert_unknown("LH-D1")
        self.assert_unknown("D1")
        self.assertEqual(self.picked("LH-D1")[0], q["id"])

    def test_h2_g_conflict_id_is_no_ref_of_ask(self):
        self.say(h.HELD_QUOTE)
        self.seed_entry(self.lh, "LH-D8", 2, 8, status="proposed", hold=1)
        self.seed_entry(self.lh, "LH-D9", 2, 9)
        self.seed_conflict(self.lh, "C1", "LH-D8", "LH-D9")
        self.seed_question(self.lh, OTHER_QID, "0badc0de", "LH-D8", conflict_id="C1")
        self.assert_unknown("C1")
        self.assert_unknown("LH-C1")
        self.assertEqual(self.picked("C1")[0], OTHER_QID)
        self.assertEqual(self.picked("LH-C1")[0], OTHER_QID)

    # H2-H
    def test_h2_h_ask_writes_no_row(self):
        q = self.first()

        def snapshot():
            return (self.dump(self.lh), self.dump(self.common_db()),
                    self.rows(self.common_db(), "SELECT * FROM consumed ORDER BY claim"))

        for status in ("proposed", "active", "archived", "rejected"):
            with self.subTest(entry=status):
                self.set_entry(self.lh, q["entry_id"], status)
                before = snapshot()
                self.spa("ask", q["tag"])
                self.spa("ask", q["id"])
                self.spa("ask", "LH-D1")
                self.assertEqual(snapshot(), before)


if __name__ == "__main__":
    unittest.main()
