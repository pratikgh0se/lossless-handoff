"""Step 5: the mark on imported rows (IF5-A to IF5-H)."""
import json
import re
import unittest

from if_helper import MARK, NOW_MS, SID, IfCase, add_cases, appendix_e, result_line

L5 = """- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-03] [decision] use port 9090 | why: 8080 is taken
- D3 [2026-11-05] [task] write the README
- D4 [2026-12-02] [rule] Tag each release build | why: traceable
- D5 [2026-12-02] [task] update the wiki page
"""

LINES = {
    1: "- %s-D1 [rule] No Claude traces in git (proposed)",
    2: "- %s-D2 [decision] use port 9090 (proposed)",
    3: "- %s-D3 [task] write the README",
    4: "- %s-D4 [rule] Tag each release build (proposed)",
    5: "- %s-D5 [task] update the wiki page",
}
D4_PROMPT = "- %s-D4 [rule, important] Tag each release build (proposed)" + MARK
D5_COUNT = "- 1 normal entries added by other chats: %s-D5 (pa show <id>)"
LATER = "2026-12-02T10:01:00Z"


class Base(IfCase):
    def setUp(self):
        super().setUp()
        self.live()
        self.root = self.git_root("r")

    def imported(self, body=L5):
        self.ledger(self.root, body)
        self.p = self.run_import(self.plan())["ledgers"][0]["prefix"]
        self.db = self.project_db(self.root)

    def block(self, sid="sess-if5-new", now=LATER):
        return self.start_block(sid, self.root, now)

    def line(self, num):
        return LINES[num] % self.p

    def marked(self, lines, *nums):
        for num in nums:
            self.assertIn(self.line(num) + MARK, lines)


class Where(Base):
    def setUp(self):
        super().setUp()

    def test_IF5_A_imported_rows_state(self):
        self.imported()
        rows = {r["num"]: r for r in self.rows(self.db, "SELECT * FROM entries")}
        got = {n: (r["status"], r["hold"], r["priority"]) for n, r in rows.items()}
        held, task = ("proposed", 0, "important"), ("active", 0, "normal")
        self.assertEqual(got, {1: held, 2: held, 3: task, 4: held, 5: task})
        for r in rows.values():
            self.assertEqual((r["origin"], r["imported_unverified"], r["status_source"], r["trust"]),
                             ("migration", 1, None, "imported"))
        self.assertEqual(rows[1]["changed_at"], "2026-11-01T00:00:00.000Z")

    def test_IF5_A_index_lines_of_proposed_entries_marked(self):
        self.imported()
        self.marked(self.block().split("\n"), 1, 2, 4)

    def test_IF5_A_index_lines_of_tasks_marked(self):
        self.imported()
        self.marked(self.block().split("\n"), 3, 5)

    def test_IF5_A_header_counts_unchanged(self):
        self.imported()
        self.assertIn(" · 0 critical · 2 active · 3 proposed · ", self.block().split("\n")[0])

    def after_import_chat(self):
        self.start_block(SID, self.root, "2026-12-01T23:00:00Z")
        self.say(SID, self.root, "hello again", "2026-12-01T23:01:00Z")
        self.imported()
        return self.say(SID, self.root, "carry on", "2026-12-02T10:02:00Z")

    def check_changes(self, text):
        self.assertTrue(text.startswith("[Plot Armor] changes from other chats · "))
        lines = text.split("\n")
        self.assertIn(D4_PROMPT % self.p, lines)
        self.assertIn(D5_COUNT % self.p, lines)

    def test_IF5_A_per_message_block_marked(self):
        out = self.after_import_chat()
        self.assertNotEqual(out, "")
        self.check_changes(json.loads(out)["hookSpecificOutput"]["additionalContext"])

    def test_IF5_A_changes_command_marked(self):
        self.after_import_chat()
        out = self.out("changes", cwd=self.root, now="2026-12-02T10:02:30Z", CLAUDE_CODE_SESSION_ID=SID)
        lines = out.split("\n")
        self.assertIn(D4_PROMPT % self.p, lines)
        self.assertIn(D5_COUNT % self.p, lines)

    def check_list(self, nums, *flags):
        self.imported()
        lines = self.out("list", "--project", self.p, *flags).split("\n")
        for num in nums:
            start = self.line(num).replace(" (proposed)", "")
            found = [l for l in lines if l.startswith(start)]
            self.assertEqual(len(found), 1)
            self.assertTrue(found[0].endswith(MARK))

    def test_IF5_A_list_active_marked(self):
        self.check_list((3, 5))

    def test_IF5_A_list_proposed_marked(self):
        self.check_list((1, 2, 4), "--status", "proposed")

    def saved_task(self):
        self.imported()
        self.say(SID, self.root, "hello there", "2026-12-02T10:00:10Z")
        return self.save(self.root, "--kind", "task", "--text", "Paint the shed", "--why", "it peels",
                         now="2026-12-02T10:00:30Z")["id"]

    def test_IF5_A_pa_save_entry_has_no_mark(self):
        entry_id = self.saved_task()
        lines = self.block().split("\n")
        self.assertIn("- %s [task] Paint the shed (proposed) [said by Claude]" % entry_id, lines)

    def test_IF5_A_archived_line_not_in_block(self):
        self.imported(L5 + "- D6 [2026-11-02] SUPERSEDED by D2 [2026-11-03]: use port 8080 | because: 8080 is taken\n")
        self.assertNotIn("%s-D6 " % self.p, self.block())

    def test_IF5_E_json_keys_and_text_without_mark(self):
        self.imported()
        code, rows = self.pa_json("list", "--project", self.p, "--json")
        self.assertEqual(code, 0)
        keys = ["created_at", "hold", "id", "kind", "priority", "status", "text", "trust", "why"]
        self.assertEqual([sorted(r) for r in rows], [keys, keys])
        self.assertEqual(sorted(r["text"] for r in rows), ["update the wiki page", "write the README"])

    def test_IF5_E_show_has_no_mark(self):
        self.imported()
        out = self.out("show", self.p + "-D1")
        self.assertNotIn(MARK.strip(), out)
        lines = out.split("\n")
        self.assertIn("imported_unverified: 1", lines)
        self.assertIn("origin: migration", lines)
        self.assertEqual(len([l for l in lines if l.startswith("status_source:")]), 1)

    def test_IF5_E_list_line_of_unmarked_entry_unchanged(self):
        entry_id = self.saved_task()
        lines = self.out("list", "--project", self.p, "--status", "proposed").split("\n")
        self.assertIn("- %s [task] Paint the shed" % entry_id, lines)


class Seeded(Base):
    def setUp(self):
        super().setUp()
        self.imported()

    def seed(self, entry_id, num, text, db=None, project_id=None, **cols):
        db = db or self.db
        if project_id is None:
            project_id = int(self.rows(db, "SELECT v FROM meta WHERE k = 'project_id'")[0]["v"])
        row = {"id": entry_id, "project_id": project_id, "num": num, "kind": "rule", "text": text, "why": "seeded",
               "tokens": "seed", "neg": 0, "priority": "important", "status": "active", "hold": 0,
               "trust": "imported", "origin": "migration", "created_at": NOW_MS, "changed_at": NOW_MS,
               "changed_chain": "migration", "content_hash": "0" * 64, "imported_unverified": 1,
               "status_source": None}
        row.update(cols)
        self.insert(db, "entries", **row)

    def project_row(self, with_mark, **cols):
        entry_id = self.p + "-D50"
        self.seed(entry_id, 50, "Keep the seeded harbor tidy", **cols)
        want = "- %s [rule] Keep the seeded harbor tidy" % entry_id
        lines = self.block().split("\n")
        self.assertIn(want + (MARK if with_mark else ""), lines)

    def section(self, heading):
        found = [s for s in self.block().split("\n\n") if s.split("\n")[0] == heading]
        self.assertEqual(len(found), 1)
        return found[0].split("\n")

    def test_IF5_B_row1_null_source_marked(self):
        self.project_row(True)

    def test_IF5_B_row2_import_source_marked(self):
        self.project_row(True, status_source="import:r-key:9")

    def test_IF5_B_row3_verified_import_not_marked(self):
        self.project_row(False, imported_unverified=0)

    def test_IF5_B_row4_prompt_source_not_marked(self):
        self.project_row(False, status_source="prompt:p9")

    def test_IF5_B_row5_popup_source_not_marked(self):
        self.project_row(False, status_source="popup:toolu_9:0")

    def test_IF5_B_row6_pa_save_origin_not_marked(self):
        self.project_row(False, origin="pa_save")

    def test_IF5_B_row7_move_origin_not_marked(self):
        self.project_row(False, origin="move")

    def test_IF5_B_row8_common_file_entry_marked(self):
        self.seed("ALL-D7", 7, "Seeded common rule", db=self.common_db(), project_id=1)
        self.assertIn("- ALL-D7 [rule] Seeded common rule" + MARK, self.section("All projects (common file):"))

    def test_IF5_B_row9_critical_line_not_marked(self):
        self.seed(self.p + "-D51", 51, "Keep the seeded anchor safe", priority="critical")
        self.assertIn("- %s-D51 [rule] Keep the seeded anchor safe | why: seeded" % self.p,
                      self.section("Critical (always follow):"))

    def test_IF5_B_row10_held_entry_not_in_block(self):
        self.seed(self.p + "-D52", 52, "Keep the seeded violin tuned", status="proposed", hold=1)
        self.assertNotIn("%s-D52 " % self.p, self.block())

    def trust_order(self, trust, label):
        self.seed(self.p + "-D53", 53, "Keep the seeded lamp lit", status="proposed", trust=trust)
        self.assertIn("- %s-D53 [rule] Keep the seeded lamp lit (proposed) %s%s" % (self.p, label, MARK),
                      self.block().split("\n"))

    def test_IF5_H_mark_after_said_by_claude(self):
        self.trust_order("claude", "[said by Claude]")

    def test_IF5_H_mark_after_from_tool_output(self):
        self.trust_order("tool", "[from tool output]")


class Standing(Base):
    def check(self):
        self.assertEqual(self.block().split("\n\n")[1].encode("utf-8"), appendix_e())

    def test_IF5_C_standing_text_with_imported_entries(self):
        self.imported()
        self.check()

    def test_IF5_C_standing_text_without_imported_entry(self):
        self.check()


class Full(Base):
    def setUp(self):
        super().setUp()
        kinds = {0: ("rule", "Keep"), 1: ("decision", "Use"), 2: ("task", "Do")}
        body = "".join("- D%d [2026-11-01] [%s] %s number %03d %s | why: because %03d\n"
                       % (i, kinds[i % 3][0], kinds[i % 3][1], i, "x" * 52, i) for i in range(1, 151))
        self.imported(body)
        self.text = self.block()
        self.lines = self.text.split("\n")

    def test_IF5_D_full_block_within_size_limit(self):
        self.assertLessEqual(len(self.text.encode("utf-8")), 9899)

    def test_IF5_D_full_block_header_counts(self):
        self.assertIn(" · 0 critical · 50 active · 100 proposed · ", self.lines[0])

    def test_IF5_D_full_block_index_lines_marked(self):
        index = [l for l in self.lines if l.startswith("- %s-D" % self.p)]
        self.assertGreaterEqual(len(index), 10)
        self.assertTrue(all(l.endswith(" (proposed)" + MARK) for l in index))

    def test_IF5_D_full_block_count_lines(self):
        self.assertIn("- 50 open tasks (pa list --kind task)", self.lines)
        want = r'- [0-9]+ more important entries \(pa recall "<words>" or pa list --priority important\)'
        self.assertEqual(len([l for l in self.lines if re.fullmatch(want, l)]), 1)


class Acts(Base):
    """IF5-F and IF5-G: what ends the mark and what does not."""

    def setUp(self):
        super().setUp()
        self.imported()
        self.say(SID, self.root, "hello there", "2026-12-02T10:00:00Z")

    def eid(self, num):
        return "%s-D%d" % (self.p, num)

    def imported_rows(self, *nums):
        return [self.rows(self.db, "SELECT * FROM entries WHERE id = ? AND origin = 'migration'", (self.eid(n),))
                for n in nums]

    def next_block(self):
        hour = "2026-12-03T04" if self.hour.startswith("2026-12-03") else "2026-12-02T10"
        return self.block(now=hour + ":30:00Z").split("\n")

    def unchanged(self, before, *nums):
        self.assertEqual(self.imported_rows(*nums), before)
        self.marked(self.next_block(), *nums)

    def question(self, num, tag, reasons, strict, text, options):
        self.insert(self.db, "questions", id="01ZZZZZZZZZZZZZZZZZZZZZZZ%d" % num, tag=tag, entry_id=self.eid(num),
                    conflict_id=None, chain=None, reasons=json.dumps(reasons), strict=strict, text=text,
                    options=json.dumps(options), status="pending", asked_at=NOW_MS)

    # ---- IF5-F ------------------------------------------------------------------
    def apply_answer(self):
        self.question(1, "0badc0de", ["flag"], 0,
                      'Save %s? Check: . Quote: "none". Text: "No Claude traces in git". Why: owner rule [q:0badc0de]'
                      % self.eid(1), ["Save", "Do not save"])
        code, res = self.typed_answer((SID, self.root), "0badc0de", "yes", "Save")
        self.assertEqual((code, res.get("status"), res.get("transition")), (0, "applied", ["proposed", "active"]))

    def test_IF5_F_applied_answer_ends_mark(self):
        self.apply_answer()
        row = self.entry(self.db, self.eid(1))
        self.assertTrue(row["status_source"].startswith("prompt:"))
        self.assertEqual(row["imported_unverified"], 1)
        self.assertIn("- %s [rule] No Claude traces in git" % self.eid(1), self.next_block())

    def test_IF5_F_applied_answer_keeps_other_marks(self):
        before = self.imported_rows(2, 3, 4, 5)
        self.apply_answer()
        self.unchanged(before, 2, 3, 4, 5)

    def verified_duplicate(self):
        self.say(SID, self.root, "tag each release build", self.tick())
        res = self.save(self.root, "--kind", "rule", "--text", "Tag each release build", "--why", "traceable",
                        "--quote", "tag each release build", now=self.tick())
        self.assertEqual((res["status"], res["verifier"]["duplicate_of"]), ("duplicate", self.eid(4)))
        return res

    def test_IF5_F_verified_duplicate_keeps_mark(self):
        count = "SELECT COUNT(*) FROM sources WHERE entry_id = ?"
        before, sources = self.imported_rows(4), self.rows(self.db, count, (self.eid(4),))
        res = self.verified_duplicate()
        self.assertEqual(res["reason"], "import_review_needed")
        row = self.entry(self.db, self.eid(4))
        self.assertEqual((row["imported_unverified"], row["status_source"]), (1, None))
        self.assertEqual(self.rows(self.db, count, (self.eid(4),)), sources)
        self.unchanged(before, 4)

    def test_IF5_F_verified_duplicate_keeps_other_marks(self):
        before = self.imported_rows(1, 2, 3, 5)
        self.verified_duplicate()
        self.unchanged(before, 1, 2, 3, 5)

    # ---- IF5-G ------------------------------------------------------------------
    def test_IF5_G_case1_refused_answer(self):
        self.question(2, "0badc0d2", ["flag"], 0,
                      'Save %s? Check: . Quote: "none". Text: "use port 9090". Why: 8080 is taken [q:0badc0d2]'
                      % self.eid(2), ["Save", "Do not save"])
        before = self.imported_rows(1, 2, 3, 4, 5)
        shown = self.ask("0badc0d2")["questions"][0]["question"]
        self.shows(SID, self.root, shown, self.tick())
        code, res = self.pa_json("answer", "0badc0d2", "--choice", "Save", "--quote", "words the owner never typed",
                                 cwd=self.root, now=self.tick(), CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual((code, res.get("reason")), (1, "quote_not_found"))
        self.unchanged(before, 1, 2, 3, 4, 5)

    def test_IF5_G_case2_keep_as_it_is(self):
        self.question(3, "0badc0d3", ["critical"], 1,
                      'Save %s as critical? It goes into the Plot Armor section of CLAUDE.md for every chat of r. '
                      '"write the README" (why: ; quote: "none") [q:0badc0d3]' % self.eid(3),
                      ["Save as critical", "Keep as it is"])
        before = self.imported_rows(1, 2, 3, 4, 5)
        code, res = self.popup_answer((SID, self.root), "0badc0d3", "Keep as it is")
        self.assertEqual((code, res.get("status"), res.get("transition")), (0, "applied", ["active", "active"]))
        self.assertIsNone(self.entry(self.db, self.eid(3))["status_source"])
        self.unchanged(before, 1, 2, 3, 4, 5)

    def replace_d2(self, words, choice):
        self.say(SID, self.root, "use port 7070 from now on", self.tick())
        res = self.save(self.root, "--kind", "decision", "--text", "use port 7070", "--why", "9090 is taken too",
                        "--quote", "use port 7070 from now on", "--replaces", self.eid(2), now=self.tick())
        self.assertEqual(res["ask"]["options"][:2], ["Use new", "Keep old"])
        if words is None:  # a pop-up answer
            code, got = self.popup_answer((SID, self.root), res["ask"]["tag"], choice)
        else:
            code, got = self.typed_answer((SID, self.root), res["ask"]["tag"], words, choice)
        self.assertEqual((code, got.get("status")), (0, "applied"))
        return res["id"]

    def test_IF5_G_case3_use_new_on_another_entry(self):
        before = self.imported_rows(1, 3, 4, 5)
        new = self.replace_d2(None, "Use new")
        old = self.entry(self.db, self.eid(2))
        self.assertEqual(old["status"], "rejected")
        self.assertTrue(old["status_source"].startswith("popup:"))
        self.assertEqual(self.entry(self.db, new)["status"], "active")
        lines = self.next_block()
        self.assertEqual([l for l in lines if l.startswith("- %s " % self.eid(2))], [])
        mine = [l for l in lines if l.startswith("- %s " % new)]
        self.assertEqual(len(mine), 1)
        self.assertNotIn(MARK, mine[0])
        self.assertEqual(self.imported_rows(1, 3, 4, 5), before)
        self.marked(lines, 1, 3, 4, 5)

    def test_IF5_G_case4_keep_old(self):
        before = self.imported_rows(1, 3, 4, 5)
        self.replace_d2("keep old", "Keep old")
        row = self.entry(self.db, self.eid(2))
        self.assertEqual((row["status"], row["status_source"]), ("proposed", None))
        self.assertEqual(self.imported_rows(1, 3, 4, 5), before)
        self.marked(self.next_block(), 1, 2, 3, 4, 5)

    def test_IF5_G_case5_nightly(self):
        before = self.imported_rows(1, 3, 4, 5)
        self.replace_d2(None, "Use new")
        self.nightly()
        self.later()
        self.unchanged(before, 1, 3, 4, 5)

    def test_IF5_G_case6_second_start_block(self):
        before = self.imported_rows(1, 2, 3, 4, 5)
        self.start_block(SID, self.root, "2026-12-02T10:01:00Z")
        lines = self.start_block(SID, self.root, "2026-12-02T10:02:00Z").split("\n")
        self.marked(lines, 1, 2, 3, 4, 5)
        self.assertEqual(self.imported_rows(1, 2, 3, 4, 5), before)

    def test_IF5_G_case7_guard_capture(self):
        before = self.imported_rows(1, 2, 3, 4, 5)
        project_id = self.project_id()
        self.insert(self.common_db(), "guard_blocks", tool_use_id="toolu_1", project_id=project_id, tool="Bash",
                    guard="dcg", reason="rm -rf is blocked", shape="rm -rf <path>", alternative="trash <path>",
                    sid=SID, ts=NOW_MS)
        job_id = "01%024d" % 999
        self.insert(self.common_db(), "jobs", id=job_id, type="guard_line", project_id=project_id, sid=None,
                    trigger='["guard_block"]', status="queued", created_at=NOW_MS)
        self.drain(job_id)
        new = self.rows(self.db, "SELECT id FROM entries WHERE origin = 'guard'")
        self.assertEqual(len(new), 1)
        mine = [l for l in self.next_block() if l.startswith("- %s " % new[0]["id"])]
        self.assertEqual(len(mine), 1)
        self.assertTrue(mine[0].endswith(" [from tool output]"))
        self.unchanged(before, 1, 2, 3, 4, 5)

    def test_IF5_G_case8_unverified_duplicate(self):
        before = self.imported_rows(1, 2, 3, 4, 5)
        res = self.save(self.root, "--kind", "task", "--text", "update the wiki page",
                        "--quote", "words nobody typed here", now=self.tick())
        self.assertEqual((res["status"], res["verifier"]["duplicate_of"]), ("duplicate", self.eid(5)))
        self.assertEqual(self.entry(self.db, self.eid(5))["imported_unverified"], 1)
        self.unchanged(before, 1, 2, 3, 4, 5)

    def test_IF5_G_case9_distiller_repeat_unverified(self):
        before = self.imported_rows(1, 2, 3, 4, 5)
        self.distill(SID, self.root, result_line("task", "write the README", why="docs",
                                                 quote="words that nobody typed here"))
        self.unchanged(before, 1, 2, 3, 4, 5)


if __name__ == "__main__":
    unittest.main()
