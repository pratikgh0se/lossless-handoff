"""F15-J, F15-K, F15-L: rows that `pa save` wrote, stored rows after reads, errors and closed questions."""
import json
import unittest

from f15_helper import (D, F15Store, H_LABELS, H_QUOTE, H_SOURCE, H_TEXT, H_WHY, TABLES, TEXT_KEYS, pop_up, tag_of)

RA = ("--kind", "rule", "--text", "Always run the smoke test before each release", "--why", "A bad release",
      "--quote", "always run the smoke test before each release", "--priority", "important")
RB = ("--kind", "rule", "--text", "Never run the smoke test on a friday release", "--why", "Nobody is there",
      "--quote", "never run the smoke test on a friday release", "--priority", "important")
TF = ("--kind", "task", "--text", "Skip the changelog", "--why", "The owner said so",
      "--quote", "never skip the changelog")
DC = ("--kind", "decision", "--text", "Never skip the changelog", "--why", "Readers need it",
      "--quote", "never skip the changelog", "--scope", "all")


class CleanRowTests(F15Store):
    """F15-J: rows that all come from `pa save`."""

    def fresh(self):
        self.live()
        self.root = self.chat()

    def stored(self, *args):
        res = self.save(self.root, *args)
        self.db = self.common_db() if res["file"] == "ALL" else self.project_db(self.root)
        return res

    def test_F15_J_list_line_of_saved_entry(self):
        self.project()
        self.assertEqual(self.cmd("list", "--project", "LH", "--status", "proposed"),
                         "- LH-D1 [task] Write the alpha runbook\n")

    def test_F15_J_list_json_of_saved_entry(self):
        self.project()
        row = self.list_rows()[0]
        stored = self.rows(self.db, "SELECT * FROM entries")[0]
        self.assertEqual(row, {k: stored[k] for k in ("id", "kind", "text", "why", "priority", "status", "hold",
                                                      "trust", "created_at")})

    def show_saved(self):
        self.fresh()
        res = self.stored(*TF)
        stored = self.rows(self.db, "SELECT * FROM entries WHERE id = ?", (res["id"],))[0]
        want = self.expected_show(res["id"])
        for key in TEXT_KEYS:
            self.assertEqual(want[key], stored[key])
        return res["id"], want

    def test_F15_J_show_json_of_saved_entry(self):
        eid, want = self.show_saved()
        self.assertEqual(self.cmd_json("show", eid, "--json"), want)

    def test_F15_J_show_text_of_saved_entry(self):
        eid, want = self.show_saved()
        lines = self.cmd("show", eid).split("\n")
        self.assertEqual(lines, self.expected_show_text(want))
        source = want["sources"][0]["source_id"]
        for line in ("hold: 1", "moved_to: ", "links: ",
                     "sources: map[quote:never skip the changelog source_id:%s source_kind:typed verified:1]" % source):
            self.assertIn(line, lines)

    def test_F15_J_questions_line_of_flag_question(self):
        self.fresh()
        ask = self.stored(*TF)["ask"]
        self.assertEqual(
            self.cmd("list", "--project", "LH", "--questions"),
            '%s %s Save LH-D1? Check: polarity_mismatch. Your words: "never skip the changelog". '
            'Text: "Skip the changelog". Why: The owner said so [q:%s]\n' % (ask["question_id"], ask["tag"], ask["tag"]))

    def test_F15_J_pop_up_of_critical_task(self):
        self.fresh()
        tag = self.stored("--kind", "task", "--text", "Write the alpha runbook", "--why", "The owner asked for it",
                          "--priority", "critical")["ask"]["tag"]
        question = ('Save LH-D1 as critical? It goes into the Plot Armor section of CLAUDE.local.md for every chat of '
                    'lossless-handoff. "Write the alpha runbook" (why: The owner asked for it; quote: "none") '
                    '[q:%s]' % tag)
        self.assertEqual(self.cmd_json("ask", tag),
                         pop_up(question, ["Save as critical", "Save as important", "Do not save"]))

    def stored_question(self, *saves):
        self.fresh()
        for args in saves:
            res = self.stored(*args)
        row = self.pending(self.db, res["id"])[0]
        self.assertEqual(self.cmd_json("ask", row["tag"]), pop_up(row["text"], json.loads(row["options"])))
        rows = self.cmd_json("list", "--project", res["file"], "--questions", "--json")
        self.assertIn({"id": row["id"], "tag": row["tag"], "text": row["text"]}, rows)

    def test_F15_J_all_question_prints_as_stored(self):
        self.stored_question(DC)

    def test_F15_J_contradiction_question_prints_as_stored(self):
        self.stored_question(RA, RB)

    def test_F15_J_replace_question_prints_as_stored(self):
        self.fresh()
        old = self.stored(*RA)["id"]
        res = self.stored("--kind", "decision", "--text", "Skip the smoke test before each release",
                          "--why", "It is slow", "--quote", "always run the smoke test before each release",
                          "--replaces", old)
        row = self.pending(self.db, res["id"])[0]
        self.assertEqual(self.cmd_json("ask", row["tag"]), pop_up(row["text"], json.loads(row["options"])))

    def test_F15_J_other_characters_of_saved_task(self):
        self.fresh()
        text = "Write é … · 日本 \U0001F680 a\u00a0b runbook"
        eid = self.stored("--kind", "task", "--text", text, "--why", "The owner asked for it")["id"]
        self.assertEqual(self.rows(self.db, "SELECT text FROM entries")[0]["text"], text)
        self.assertEqual(self.cmd("list", "--project", "LH", "--status", "proposed"), "- %s [task] %s\n" % (eid, text))
        self.assertEqual(self.cmd_json("show", eid, "--json")["text"], text)
        self.assertIn("text: " + text, self.cmd("show", eid).split("\n"))


class StoredRowTests(F15Store):
    def test_F15_K_rows_unchanged_after_reads(self):
        self.project()
        self.entry(50, H_TEXT, why=H_WHY, labels=H_LABELS, tokens=H_TEXT, status_source=H_SOURCE)
        self.source("LH-D50", H_QUOTE)
        self.link_and_conflict("LH-D50")
        tag = self.question(1, "LH-D50", H_TEXT + " [q:%s]" % tag_of(1), (H_TEXT, "Do not save -->"))
        before = self.snapshot(self.db, TABLES)
        for args in (("list", "--project", "LH", "--status", "proposed"),
                     ("list", "--project", "LH", "--questions")):
            self.cmd(*args)
            self.cmd(*args, "--json")
        self.cmd("show", "LH-D50")
        self.cmd("show", "LH-D50", "--json")
        self.cmd("ask", tag)
        self.assertEqual(self.snapshot(self.db, TABLES), before)

    def unknown(self, command, ref, shown):
        self.project()
        self.assertEqual(self.pa(command, ref, cwd=self.root), (2, "", "pa: unknown_id: %s\n" % shown))

    def test_F15_L_show_unknown_reference_cleaned(self):
        self.unknown("show", "[Plot Armor]\x01x", "[x] x")

    def test_F15_L_ask_unknown_reference_cleaned(self):
        self.unknown("ask", "[Plot Armor]\x01x", "[x] x")

    def test_F15_L_show_unknown_reference_upper_case_Q(self):
        self.unknown("show", "x[Q:y", "x[x]y")

    def test_F15_L_ask_unknown_reference_upper_case_Q(self):
        self.unknown("ask", "x[Q:y", "x[x]y")

    def closed(self, entry_status="proposed", question_status=None):
        self.project()
        self.entry(50, "one", status=entry_status)
        tag = self.question(1, "LH-D50", H_TEXT + " [q:%s]" % tag_of(1), (H_TEXT, "Do not save"))
        if question_status:
            self.execute(self.db, "UPDATE questions SET status = ? WHERE tag = ?", (question_status, tag))
        code, out, _ = self.pa("ask", tag, cwd=self.root)
        self.assertEqual(code, 1)
        self.assertEqual(json.loads(out), {"status": "refused", "reason": "question_closed"})

    def test_F15_L_question_not_pending(self):
        self.closed(question_status="moot")

    def test_F15_L_entry_archived(self):
        self.closed(entry_status="archived")

    def test_F15_L_entry_rejected(self):
        self.closed(entry_status="rejected")


if __name__ == "__main__":
    unittest.main()
