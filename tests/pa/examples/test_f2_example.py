"""Example test of step 2 of s1-notes-fix (contract clauses N2-A, N2-C)."""
import glob
import os
import unittest

from pa_harness import PaCase

TOKEN = "ghp_" + "A1b2C3d4E5" * 3
NOT_A_STORE = "this file is not a store file of plot armor, it is plain text. " * 4


class F2Example(PaCase):
    def log_text(self):
        text = ""
        for path in glob.glob(os.path.join(self.home, "logs", "*")):
            with open(path, encoding="utf-8", errors="replace") as f:
                text += f.read()
        return text

    def plant(self, folder, name, content):
        path = os.path.join(self.home, folder, name)
        with open(path, "w", encoding="utf-8") as f:
            f.write(content)
        os.chmod(path, 0o600)

    def test_f2_secret_in_a_store_file_name_is_masked_in_the_error_event(self):
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)  # bootstrap
        self.plant("stores", TOKEN + ".db", NOT_A_STORE)

        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 4)
        messages = [e["message"] for e in self.events("error")]
        self.assertTrue(messages)
        self.assertTrue(any("[REDACTED:github]" in m for m in messages))
        self.assertNotIn(TOKEN, self.log_text())

    def test_f2_error_message_of_30_lines_is_cut_to_20_lines(self):
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)  # bootstrap
        name = "\n".join("line%02d" % i for i in range(1, 31)) + ".json"
        self.plant("spool", name, "not json")

        code, out, _ = self.pa("nightly", "--no-backup")
        self.assertEqual((code, out), (0, ""))
        messages = [e["message"] for e in self.events("error")]
        self.assertEqual(len(messages), 1)
        lines = messages[0].split("\n")
        self.assertLessEqual(len(lines), 20)
        self.assertIn("line01", lines[0])
        self.assertIn("line20", messages[0])
        self.assertNotIn("line21", self.log_text())


if __name__ == "__main__":
    unittest.main()
