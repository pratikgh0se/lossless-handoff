"""Example test of step 2 (contract clauses S2-A, S2-B)."""
import os
import unittest

from pa_harness import PaCase


class S2Example(PaCase):
    def test_s2_cwd_in_a_registered_root_gives_the_project_context(self):
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)  # bootstrap
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH")
        self.seed_entry(db, "LH-D7", 2, 7, "Run the smoke test before each release")
        sub = os.path.join(root, "docs")
        os.makedirs(sub)

        code, rows = self.pa_json("list", "--json", cwd=sub)
        self.assertEqual(code, 0)
        self.assertIn("LH-D7", [r["id"] for r in rows])

        code, entry = self.pa_json("show", "D7", "--json", cwd=root)
        self.assertEqual(code, 0)
        self.assertEqual(entry["id"], "LH-D7")
        self.assertEqual(entry["file"], "LH")
        self.assertIsNone(entry["resolved_to"])

        code, out, err = self.pa("show", "D8", cwd=root)
        self.assertEqual(code, 2)
        self.assertIn("unknown_id", out + err)


if __name__ == "__main__":
    unittest.main()
