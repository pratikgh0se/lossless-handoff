"""Example test of step 2 of the work s7-base (contract clauses S7-M1, S7-M2, S7-M9, S7-M13 and S7-M17
of .zenkai/s7-base/contract.md).

`pa nightly` runs md sync (LLD 10.4). In mode `live` it writes the Plot Armor section of each md file
from the active critical entries: the project file `<root>/CLAUDE.local.md` and the user file
`$PA_CLAUDE_HOME/CLAUDE.md`. It changes no byte outside the section and makes a backup first. No
command of this work makes a critical entry, so the test seeds the rows.

Each md target of this file is inside the temp folder of the test. The binary before this work writes
no md file.
"""
import hashlib
import os
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from pa_harness import mode, project_key  # noqa: E402
from s7base_helper import S7Case, block_section, md_line, section  # noqa: E402

RULE_1 = ("never push to main without a review", "the owner said so")
RULE_2 = ("run the tests before each commit", "")
RULE_ALL = ("answer in short sentences", "")
NOTES = b"# Notes of the owner\n\nKeep this line as it is.\n"


class MdSyncExample(S7Case):
    def seeded(self):
        root, db = self.project("alpha-beta", "AB")
        self.critical(db, "AB-D1", *RULE_1)
        self.critical(db, "AB-D2", *RULE_2)
        self.critical(self.common_db(), "ALL-D1", *RULE_ALL)
        return root, os.path.join(root, "CLAUDE.local.md")

    def test_s7m1_nightly_makes_the_project_file_and_the_user_file(self):
        root, path = self.seeded()
        self.nightly()
        want = section(md_line("AB-D1", *RULE_1), md_line("AB-D2", *RULE_2))
        self.assertTrue(os.path.isfile(path), "md sync made no project file")
        self.assertEqual((self.read(path), mode(path)), (want, 0o644))
        self.assertEqual((self.read(self.user_md()), mode(self.user_md())), (section(md_line("ALL-D1", *RULE_ALL)), 0o644))
        row = self.md_row(path)
        self.assertEqual((row["project_id"], row["state"], row["sha256"], row["synced_at"]),
                         (2, "ok", hashlib.sha256(want).hexdigest(), self.ago(0)))
        self.assertEqual(sorted(os.listdir(root)), [".git", "CLAUDE.local.md"])
        exclude = self.read(os.path.join(root, ".git", "info", "exclude")).decode().split("\n")
        self.assertEqual(exclude.count("CLAUDE.local.md"), 1)
        self.assertNotIn("md_sync", [e.get("part") for e in self.events("nightly_part_skipped")])
        # The start block reads the path of the md_files row: each line is in a loaded section.
        block = self.start(self.chat(root))
        self.assertIn(" · 3 critical · ", block.split("\n")[0])
        self.assertEqual(block_section(block, "Critical (always follow):"), [])

    def test_s7m2_a_file_with_no_marker_keeps_each_byte_and_gets_a_backup(self):
        root, path = self.seeded()
        self.write(path, NOTES, 0o640)
        self.nightly()
        want = NOTES + b"\n" + section(md_line("AB-D1", *RULE_1), md_line("AB-D2", *RULE_2))
        self.assertEqual((self.read(path), mode(path)), (want, 0o640))
        backups = self.backups(project_key(root), "CLAUDE.local.md")
        self.assertEqual([self.read(b) for b in backups], [NOTES])
        self.assertEqual((mode(backups[0]), mode(os.path.dirname(backups[0]))), (0o600, 0o700))
        self.assertEqual(self.backups("common", "CLAUDE.md"), [])            # a new file has no old bytes


if __name__ == "__main__":
    unittest.main()
