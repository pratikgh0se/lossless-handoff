"""Example test of step 1 (contract clauses S1-A, S1-B)."""
import json
import os
import unittest

from pa_harness import PaCase, mode


class S1Example(PaCase):
    def test_s1_first_command_makes_the_home_and_lists_nothing(self):
        code, rows = self.pa_json("list", "--project", "ALL", "--json")
        self.assertEqual(code, 0)
        self.assertEqual(rows, [])

        self.assertEqual(mode(self.home), 0o700)
        for sub in ("stores", "spool", "logs", "migrate", "tmp"):
            self.assertEqual(mode(os.path.join(self.home, sub)), 0o700, sub)
        self.assertEqual(mode(self.common_db()), 0o600)
        cfg_path = os.path.join(self.home, "config.json")
        self.assertEqual(mode(cfg_path), 0o600)
        with open(cfg_path, encoding="utf-8") as f:
            cfg = json.load(f)
        self.assertEqual(cfg["mode"], "capture")
        self.assertEqual(cfg["interactive_entrypoints"], ["cli", "claude-desktop"])
        self.assertIs(cfg["harness_scripted_owner"], False)

        projects = self.rows(self.common_db(), "SELECT id, root, prefix, project_key FROM projects")
        self.assertEqual(projects, [{"id": 1, "root": "", "prefix": "ALL", "project_key": "common"}])

    def test_s1_show_of_an_unknown_id_is_a_usage_error(self):
        code, out, err = self.pa("show", "ALL-D9")
        self.assertEqual(code, 2)
        self.assertIn("unknown_id", out + err)


if __name__ == "__main__":
    unittest.main()
