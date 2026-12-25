"""Example test of step 7 of s6b-meaning-recall (contract clauses S6B7-A to S6B7-E).

The word index of the entries (`entries_fts`, LLD 2.3 and 4.4):

1. In a store file that has the table, an entry of `pa save` has its row at once: an FTS query for a word of
   its text finds it, and `entries_fts_docsize` has one more row.
2. In a store file with old entries and with no table (some released tests seed such a file), one save
   makes the table and builds it for all entries: an old entry and the new entry are found, each one time.
3. A guard line of LLD 8.2 is found by its words. After its text changes, a word that only the old text had
   finds nothing and a word of the new text finds the entry, with the table and with the table missing.

The embed address is a dead port, so no test of this file needs a vector.
The binary before this work writes no `entries_fts` row at a save and at a guard line change, and it makes
no table.
"""
import unittest

from s6b_helper import S6BCase, at

OLD = ("Rotate the staging certificate each quarter", "Archive the billing exports after ninety days",
       "Review the onboarding checklist with support")
NEW = "Measure the dashboard latency after the migration"


class S6B7Example(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.db = self.project_db(self.root)
        self.pid = self.project_id()

    def old_entries(self):
        return [self.task(self.root, text, now=at(10 + n))["id"] for n, text in enumerate(OLD)]

    def test_s6b7_a_save_adds_the_row_of_its_entry(self):
        first = self.task(self.root, OLD[0])["id"]
        self.assertTrue(self.has_table(self.db, "entries_fts"))      # `pa` made this file with the table
        before = self.fts_size(self.db)
        new = self.task(self.root, NEW, "the owner wants a number", now=at(30))["id"]
        self.assertEqual(self.fts_ids(self.db, "dashboard"), [new])
        self.assertEqual(self.fts_ids(self.db, "number"), [new])     # the why is in the index too
        self.assertEqual(self.fts_ids(self.db, "certificate"), [first])
        self.assertEqual(self.fts_size(self.db), before + 1)

    def test_s6b7_a_save_makes_a_missing_table_and_builds_it_for_all_entries(self):
        old = self.old_entries()
        self.drop_fts(self.db)
        new = self.task(self.root, NEW, now=at(30))["id"]
        self.assertTrue(self.has_table(self.db, "entries_fts"))
        self.assertEqual(self.fts_ids(self.db, "certificate"), [old[0]])
        self.assertEqual(self.fts_ids(self.db, "onboarding"), [old[2]])
        self.assertEqual(self.fts_ids(self.db, "dashboard"), [new])  # one time: no second insert of the row
        self.assertEqual(self.fts_size(self.db), self.entry_count(self.db))
        self.assertEqual(self.entry_count(self.db), 4)

    def guard_text_change(self, drop):
        # A guard line with one reason, then 3 reasons with more blocks, so the first reason leaves the text.
        self.task(self.root, OLD[0])
        if drop:
            self.drop_fts(self.db)
        self.guard_block(1, self.pid, "the harbour crane is locked", "crane lift N")
        self.guard_line(1, self.pid)
        rows = self.rows(self.db, "SELECT id, text FROM entries WHERE origin = 'guard'")
        self.assertEqual(len(rows), 1)
        guard = rows[0]["id"]
        self.assertIn("harbour", rows[0]["text"])
        self.assertEqual(self.fts_ids(self.db, "harbour"), [guard])
        n = 1
        for reason in ("the vault ledger is sealed", "the turbine valve is shut", "the orchard gate is closed"):
            for _ in range(2):
                n += 1
                self.guard_block(n, self.pid, reason, "tool run N")
        self.guard_line(2, self.pid, now=at(180))
        text = self.rows(self.db, "SELECT text FROM entries WHERE id = ?", (guard,))[0]["text"]
        self.assertNotIn("harbour", text)
        self.assertIn("orchard", text)
        self.assertEqual(self.fts_ids(self.db, "harbour"), [])
        self.assertEqual(self.fts_ids(self.db, "orchard"), [guard])
        self.assertEqual(self.fts_ids(self.db, "certificate"), [self.rows(
            self.db, "SELECT id FROM entries WHERE origin = 'pa_save'")[0]["id"]])
        self.assertEqual(self.fts_size(self.db), self.entry_count(self.db))

    def test_s6b7_a_changed_guard_line_is_found_by_its_new_words_only(self):
        self.guard_text_change(drop=False)

    def test_s6b7_a_changed_guard_line_in_a_store_file_with_no_table(self):
        self.guard_text_change(drop=True)


if __name__ == "__main__":
    unittest.main()
