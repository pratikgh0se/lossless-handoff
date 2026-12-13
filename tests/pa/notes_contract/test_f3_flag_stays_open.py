"""Step 3, the flag stays open (N6, clauses N3-A to N3-G)."""
import json
import re

import fix_helper as h

IMPORTANT = "Save as important"


class Base(h.Case):
    def arrange(self):
        """The live chat and a [critical, flag] save."""
        w = self.world()
        sid = w.live_chat(h.FLAG_WORDS)
        code, out = w.save(sid, h.FLAG_WORDS, h.FLAG_TEXT)
        self.assertEqual(code, 0)
        self.assertEqual(out["ask"]["reasons"], ["critical", "flag"])
        return w, sid, out

    def first_answer(self, words=IMPORTANT, hook=True):
        w, sid, saved = self.arrange()
        ask = saved["ask"]
        before = {"entry": self.entry(w, saved["id"]), "sources": w.table("sources"),
                  "question": self.question(w, ask["question_id"])}
        tid = w.popup(sid, w.ask(ask["tag"]), words, hook=hook)
        code, out = w.answer(sid, ask["tag"], IMPORTANT, words)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("status"), "applied")
        return w, sid, saved, out, "popup:%s:0" % tid, before

    def entry(self, w, entry_id):
        rows = [e for e in w.table("entries") if e["id"] == entry_id]
        self.assertEqual(len(rows), 1)
        return rows[0]

    def question(self, w, question_id):
        rows = [q for q in w.table("questions") if q["id"] == question_id]
        self.assertEqual(len(rows), 1)
        return rows[0]

    def pending(self, w):
        return [q for q in w.table("questions") if q["status"] == "pending"]

    def listed(self, w, prefix):
        run = w.pa(["list", "--project", prefix, "--json"])
        self.assertEqual(run.returncode, 0)
        return [row["id"] for row in json.loads(run.stdout.decode("utf-8"))]


class FirstAnswer(Base):
    def test_f3_important_output_keeps_entry_proposed(self):
        _, _, saved, out, _, _ = self.first_answer()
        self.assertEqual(out.get("question_id"), saved["ask"]["question_id"])
        self.assertEqual(out.get("entry_id"), saved["id"])
        self.assertEqual(out.get("transition"), ["proposed", "proposed"])

    def test_f3_important_entry_row(self):
        w, _, saved, _, _, before = self.first_answer()
        entry = self.entry(w, saved["id"])
        self.assertEqual(entry["status"], "proposed")
        self.assertEqual(entry["hold"], 1)
        self.assertEqual(entry["priority"], "important")
        self.assertEqual(entry["trust"], before["entry"]["trust"])

    def test_f3_important_adds_no_source(self):
        w, _, _, _, _, before = self.first_answer()
        self.assertEqual(w.table("sources"), before["sources"])

    def test_f3_important_closes_the_question(self):
        w, _, saved, _, source, _ = self.first_answer()
        question = self.question(w, saved["ask"]["question_id"])
        self.assertEqual(question["status"], "answered")
        self.assertEqual(question["answer"], IMPORTANT)
        self.assertEqual(question["answer_source"], source)
        self.assertTrue(question["answered_at"])

    def test_f3_important_consumes_the_input(self):
        w, _, _, _, source, _ = self.first_answer()
        rows = w.consumed()
        self.assertEqual(len(rows), 1)
        self.assertEqual((rows[0]["source_id"], rows[0]["command"], rows[0]["target"], rows[0]["state"]),
                         (source, "answer", "*", "done"))
        self.assertIn(rows[0]["claim"], [r["claim"] for r in w.table("applied")])
        self.assertGreaterEqual(len(w.events("answer")), 1)

    def test_f3_important_entry_is_not_listed_active(self):
        w, _, saved, _, _, _ = self.first_answer()
        self.assertNotIn(saved["id"], self.listed(w, saved["file"]))

    def test_f3_important_free_text_keeps_flag_open(self):
        w, _, saved, out, _, _ = self.first_answer(words="make it important")
        self.assertEqual(out.get("transition"), ["proposed", "proposed"])
        self.assertEqual(self.entry(w, saved["id"])["hold"], 1)
        self.assertEqual(out["next_ask"]["reasons"], ["flag"])


class NextQuestion(Base):
    def test_f3_next_ask_object(self):
        _, _, saved, out, _, _ = self.first_answer()
        nxt = out.get("next_ask")
        self.assertIsInstance(nxt, dict)
        old = saved["ask"]
        self.assertNotEqual(nxt["question_id"], old["question_id"])
        self.assertIsNotNone(re.fullmatch(r"[0-9a-f]{8}", nxt["tag"]))
        self.assertNotEqual(nxt["tag"], old["tag"])
        self.assertEqual(nxt["reasons"], ["flag"])
        self.assertEqual(nxt["options"], ["Save", "Do not save"])
        self.assertIs(nxt["strict"], False)

    def test_f3_next_ask_text_is_flag_template(self):
        _, _, saved, out, _, _ = self.first_answer()
        nxt = out["next_ask"]
        expected = 'Save %s? Check: %s. Your words: "%s". Text: "%s". Why: %s [q:%s]' % (
            saved["id"], ", ".join(saved["verifier"]["flags"]), h.FLAG_WORDS, h.FLAG_TEXT, h.WHY, nxt["tag"])
        self.assertEqual(nxt["text"], expected)

    def test_f3_next_question_row(self):
        w, _, saved, out, _, before = self.first_answer()
        nxt = out["next_ask"]
        rows = self.pending(w)
        self.assertEqual(len(rows), 1)
        row = rows[0]
        self.assertEqual(row["id"], nxt["question_id"])
        self.assertEqual(row["tag"], nxt["tag"])
        self.assertEqual(row["entry_id"], saved["id"])
        self.assertEqual(json.loads(row["reasons"]), ["flag"])
        self.assertEqual(json.loads(row["options"]), ["Save", "Do not save"])
        self.assertEqual(row["strict"], 0)
        self.assertEqual(row["text"], nxt["text"])
        self.assertEqual(row["chain"], before["question"]["chain"])

    def test_f3_next_question_popup_input(self):
        w, _, _, out, _, _ = self.first_answer()
        nxt = out["next_ask"]
        expected = {"questions": [{"question": nxt["text"], "header": "Plot Armor", "multiSelect": False,
                                   "options": [{"label": "Save", "description": ""},
                                               {"label": "Do not save", "description": ""}]}]}
        self.assertEqual(w.ask(nxt["tag"]), expected)

    def test_f3_old_question_is_closed_for_ask(self):
        w, _, saved, _, _, _ = self.first_answer()
        run = w.pa(["ask", saved["ask"]["tag"]])
        self.assertEqual(run.returncode, 1)
        self.assertIn(b"question_closed", run.stdout + run.stderr)

    def test_f3_next_question_is_logged_once(self):
        w, _, _, out, _, _ = self.first_answer()
        qid = out["next_ask"]["question_id"]
        lines = [e for e in w.events("question") if e.get("question_id") == qid]
        self.assertEqual(len(lines), 1)
        self.assertEqual(lines[0].get("reasons"), ["flag"])


class FlagAnswer(Base):
    def by_popup(self, choice):
        w, sid, saved, out, _, _ = self.first_answer()
        nxt = out["next_ask"]
        self.assertIsInstance(nxt, dict)
        sources = w.table("sources")
        tid = w.popup(sid, w.ask(nxt["tag"]), choice)
        code, result = w.answer(sid, nxt["tag"], choice, choice)
        return w, saved, nxt, sources, "popup:%s:0" % tid, code, result

    def by_chat_text(self):
        w, sid, saved, out, _, _ = self.first_answer()
        nxt = out["next_ask"]
        self.assertIsInstance(nxt, dict)
        sources = w.table("sources")
        w.say(sid, nxt["text"])
        prompt_id = w.typed(sid, "yes, save it")
        code, result = w.answer(sid, nxt["tag"], "Save", "yes, save it")
        return w, saved, nxt, sources, "prompt:" + prompt_id, code, result

    def check_saved(self, w, saved, nxt, sources, source, code, result):
        self.assertEqual(code, 0)
        self.assertEqual(result.get("status"), "applied")
        self.assertEqual(result.get("transition"), ["proposed", "active"])
        self.assertIsNone(result.get("next_ask"))
        entry = self.entry(w, saved["id"])
        self.assertEqual((entry["status"], entry["hold"], entry["priority"], entry["trust"]),
                         ("active", 0, "important", "owner"))
        added = [s for s in w.table("sources") if s not in sources]
        self.assertEqual(len(added), 1)
        self.assertEqual(added[0]["source_id"], source)
        self.assertEqual(added[0]["verified"], 1)
        self.assertEqual(self.question(w, nxt["question_id"])["status"], "answered")
        rows = w.consumed()
        self.assertEqual([(r["command"], r["state"]) for r in rows], [("answer", "done")] * 2)
        self.assertEqual(self.pending(w), [])
        self.assertIn(saved["id"], self.listed(w, saved["file"]))

    def test_f3_flag_save_by_popup(self):
        self.check_saved(*self.by_popup("Save"))

    def test_f3_flag_save_by_chat_text(self):
        self.check_saved(*self.by_chat_text())

    def test_f3_flag_do_not_save(self):
        w, saved, nxt, sources, _, code, result = self.by_popup("Do not save")
        self.assertEqual(code, 0)
        self.assertEqual(result.get("status"), "applied")
        self.assertEqual(result.get("transition"), ["proposed", "rejected"])
        self.assertEqual(self.entry(w, saved["id"])["status"], "rejected")
        self.assertEqual(w.table("sources"), sources)
        self.assertEqual(self.question(w, nxt["question_id"])["status"], "answered")
        self.assertEqual(self.pending(w), [])

    def test_f3_first_input_cannot_answer_flag_question(self):
        w, sid, saved, out, _, _ = self.first_answer()
        nxt = out["next_ask"]
        self.assertIsInstance(nxt, dict)
        before = w.snapshot()
        code, result = w.answer(sid, nxt["tag"], "Save", IMPORTANT)
        self.assertEqual(code, 1)
        self.assertEqual(result.get("status"), "refused")
        self.assertEqual(w.snapshot(), before)
        self.assertEqual(self.entry(w, saved["id"])["status"], "proposed")


class Unchanged(Base):
    def test_f3_critical_without_flag_becomes_active(self):
        w = self.world()
        sid = w.live_chat()
        code, saved = w.save(sid, h.CRIT_WORDS, h.CRIT_TEXT)
        self.assertEqual(code, 0)
        ask = saved["ask"]
        self.assertEqual(ask["reasons"], ["critical"])
        w.popup(sid, w.ask(ask["tag"]), IMPORTANT)
        code, out = w.answer(sid, ask["tag"], IMPORTANT, IMPORTANT)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("transition"), ["proposed", "active"])
        self.assertIsNone(out.get("next_ask"))
        entry = self.entry(w, saved["id"])
        self.assertEqual((entry["status"], entry["priority"], entry["hold"]), ("active", "important", 0))
        self.assertEqual(self.pending(w), [])

    def test_f3_do_not_save_on_critical_flag_rejects(self):
        w, sid, saved = self.arrange()
        ask = saved["ask"]
        w.popup(sid, w.ask(ask["tag"]), "Do not save")
        code, out = w.answer(sid, ask["tag"], "Do not save", "Do not save")
        self.assertEqual(code, 0)
        self.assertEqual(out.get("transition"), ["proposed", "rejected"])
        self.assertIsNone(out.get("next_ask"))
        self.assertEqual(self.entry(w, saved["id"])["status"], "rejected")
        self.assertEqual(len(w.table("questions")), 1)
        self.assertEqual(self.pending(w), [])
