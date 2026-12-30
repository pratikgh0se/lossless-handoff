"""Step 7: the word index of the entries (entries_fts)."""
from s6b_helper import SID, S6BCase, at

RULE = "Always ask before a force push to the main branch"
RULE2 = "Never delete the billing exports without a backup"


class Base(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.db = self.project_db(self.root)
        self.pid = self.project_id()

    def old_entry(self):
        return self.task(self.root, "Rotate the staging certificate each quarter", now=at(10))["id"]

    def new_entry(self):
        return self.task(self.root, "Measure the dashboard latency", "the owner wants a number", now=at(30))["id"]

    def whole(self, db):
        self.assertEqual(self.fts_size(db), self.entry_count(db))


class Saves(Base):
    def test_S6B7_A_save_into_a_file_with_the_table(self):
        old = self.old_entry()
        self.assertTrue(self.has_table(self.db, "entries_fts"))
        before = self.fts_size(self.db)
        new = self.new_entry()
        self.assertEqual(self.fts_ids(self.db, "dashboard"), [new])
        self.assertEqual(self.fts_ids(self.db, "number"), [new])
        self.assertEqual(self.fts_ids(self.db, "certificate"), [old])
        self.assertEqual(self.fts_size(self.db), before + 1)

    def test_S6B7_B_save_into_a_file_with_no_table(self):
        ids = [self.old_entry(),
               self.task(self.root, "Archive the billing exports monthly", now=at(11))["id"],
               self.task(self.root, "Review the onboarding checklist", now=at(12))["id"]]
        self.drop_fts(self.db)
        new = self.new_entry()
        for word, want in zip(("certificate", "billing", "onboarding", "dashboard"), ids + [new]):
            self.assertEqual(self.fts_ids(self.db, word), [want])
        self.whole(self.db)

    def test_S6B7_B_failed_save_leaves_no_table(self):
        self.old_entry()
        self.drop_fts(self.db)
        self.execute(self.db, "CREATE TRIGGER t_fail BEFORE INSERT ON entries BEGIN SELECT RAISE(ABORT, 'x'); END")
        self.pa("save", "--kind", "task", "--text", "Measure the dashboard latency", "--why", "w", cwd=self.root,
                CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual(self.entry_count(self.db), 1)
        self.assertFalse(self.has_table(self.db, "entries_fts"))


class Kinds(Base):
    def rule(self, text, second):
        self.say(SID, self.root, text.lower(), now=at(second))
        return self.save(self.root, "--scope", "all", "--kind", "rule", "--text", text, "--why", "asked",
                         "--quote", text.lower(), now=at(second + 5))["id"]

    def test_S6B7_C_common_file_with_the_table(self):
        first = self.rule(RULE, 10)
        db = self.common_db()
        before = self.fts_size(db)
        new = self.rule(RULE2, 30)
        self.assertEqual(self.fts_ids(db, "billing"), [new])
        self.assertEqual(self.fts_ids(db, "force"), [first])
        self.assertEqual(self.fts_size(db), before + 1)

    def test_S6B7_C_common_file_with_no_table(self):
        first = self.rule(RULE, 10)
        db = self.common_db()
        self.drop_fts(db)
        new = self.rule(RULE2, 30)
        self.assertEqual(self.fts_ids(db, "billing"), [new])
        self.assertEqual(self.fts_ids(db, "force"), [first])
        self.whole(db)

    def test_S6B7_C_duplicate_writes_no_row(self):
        self.old_entry()
        before = self.fts_size(self.db)
        self.task(self.root, "Rotate the staging certificate each quarter", now=at(30))
        self.assertEqual(self.entry_count(self.db), 1)
        self.assertEqual(self.fts_size(self.db), before)

    def test_S6B7_C_refusal_writes_no_row(self):
        self.old_entry()
        before = self.fts_size(self.db)
        code, _, _ = self.pa("save", "--kind", "rule", "--text", RULE, "--why", "w", "--quote", "zzz never typed",
                             cwd=self.root, CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual(code, 1)
        self.assertEqual(self.fts_size(self.db), before)

    def test_S6B7_E_seeded_entries_and_no_table_still_take_a_save(self):
        self.old_entry()
        self.drop_fts(self.db)
        self.seed_entry(self.db, "LH-D50", self.pid, 50, "Seeded by hand for this file")
        new = self.new_entry()
        self.assertEqual(len(self.rows(self.db, "SELECT id FROM entries WHERE id = ?", (new,))), 1)


class Questions(Base):
    def setUp(self):
        S6BCase.setUp(self)
        self.live()                                   # before the first chat (rule H5)
        self.root = self.session()
        self.db = self.project_db(self.root)
        self.pid = self.project_id()

    def held(self):
        res = self.save(self.root, "--kind", "dead_end", "--text", "The blue cache layer is too slow", "--why", "w",
                        "--quote", "zzz qqq never typed here", now=at(40))
        self.assertIn("ask", res)
        return res["id"]

    def test_S6B7_C_entry_with_a_question(self):
        self.old_entry()
        before = self.fts_size(self.db)
        new = self.held()
        self.assertEqual(self.fts_ids(self.db, "cache"), [new])
        self.assertEqual(self.fts_size(self.db), before + 1)

    def test_S6B7_C_entry_with_a_question_and_no_table(self):
        old = self.old_entry()
        self.drop_fts(self.db)
        new = self.held()
        self.assertEqual(self.fts_ids(self.db, "cache"), [new])
        self.assertEqual(self.fts_ids(self.db, "certificate"), [old])
        self.whole(self.db)


class Guard(Base):
    def first_line(self, drop):
        self.old = self.old_entry()
        if drop:
            self.drop_fts(self.db)
        self.guard_block(1, self.pid, "the harbour crane is locked", "crane lift N")
        self.guard_line(1, self.pid)
        rows = self.rows(self.db, "SELECT id FROM entries WHERE origin = 'guard'")
        self.assertEqual(len(rows), 1)
        return rows[0]["id"]

    def new_line(self, drop):
        guard = self.first_line(drop)
        self.assertEqual(self.fts_ids(self.db, "harbour"), [guard])
        self.assertEqual(self.fts_ids(self.db, "certificate"), [self.old])
        self.whole(self.db)

    def changed_line(self, drop):
        guard = self.first_line(False)
        if drop:
            self.drop_fts(self.db)
        n = 1
        for reason in ("the vault ledger is sealed", "the turbine valve is shut", "the orchard gate is closed"):
            for _ in range(2):
                n += 1
                self.guard_block(n, self.pid, reason, "tool run N")
        self.guard_line(2, self.pid, now=at(180))
        self.assertEqual(self.fts_ids(self.db, "harbour"), [])
        self.assertEqual(self.fts_ids(self.db, "orchard"), [guard])
        self.assertEqual(self.fts_ids(self.db, "certificate"), [self.old])
        self.whole(self.db)

    def test_S6B7_D_new_guard_line_with_the_table(self):
        self.new_line(False)

    def test_S6B7_D_new_guard_line_with_no_table(self):
        self.new_line(True)

    def test_S6B7_D_changed_guard_line_with_the_table(self):
        self.changed_line(False)

    def test_S6B7_D_changed_guard_line_with_no_table(self):
        self.changed_line(True)
