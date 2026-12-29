"""Hidden tests of MG-G1 to MG-G3: `pa save` and the prompt hook, through the real program."""
import os
import unittest

from mgh_helper import BASE, ESC_N, ESC_T, MIXED, MgCase, aws_key, github_key, pw, quoted_pw, run_of


class SaveRefuses(MgCase):
    def refused(self, kind, text, why=None, quote=None):
        self.say(BASE)
        self.assert_refused(self.save("task", text, why=why, quote=quote), kind)

    def test_MG_G1_text_key_after_escape(self):
        self.refused("aws", "the log line is x" + ESC_N + aws_key())

    def test_MG_G1_why_key_after_escape(self):
        self.refused("github", BASE, why="see x" + ESC_T + github_key() + " there")

    def test_MG_G1_text_curl_after_escape(self):
        self.refused("cli", "it ran x" + ESC_N + "curl -" + "u bob:" + pw() + " http://h")

    def test_MG_G1_quote_password_is_after_escape(self):
        self.refused("secret", BASE, quote="x" + ESC_N + "password is " + pw() + " now")

    def test_MG_G1_text_quoted_value_with_escaped_quote(self):
        self.refused("secret", 'set password = "hun\\"ter2' + '!x9" in the file')

    def test_MG_G1_text_quote_inside_value(self):
        self.refused("secret", "the password=" + quoted_pw("'") + " is old")

    def test_MG_G1_why_quote_inside_password_is(self):
        self.refused("secret", BASE, why="password is " + quoted_pw('"') + " for now")


class SaveKeeps(MgCase):
    def kept(self, text):
        self.say(BASE)
        code, value = self.save("task", text)
        self.assertEqual(code, 0)
        self.assertNotEqual(value["status"], "refused")
        self.assertIn(text, [e["text"] for e in self.entries()])

    def test_MG_G2_keeps_file_name_with_apostrophe(self):
        self.kept("keep token=notes.md's as it is")

    def test_MG_G2_keeps_word_with_apostrophe(self):
        self.kept("the line password: shouldn't stay")

    def test_MG_G2_keeps_word_with_sk_inside(self):
        self.kept("the word task-" + run_of(MIXED, 16, 2) + " is no key")


class HookMasks(MgCase):
    def stored(self, typed, words, *secrets):
        prompt_id = self.say(typed)
        rows = self.rows(os.path.join(self.pa_home, "stores", "common.db"),
                         "SELECT words FROM owner_inputs WHERE source_id = ?", ("prompt:" + prompt_id,))
        self.assertEqual([r["words"] for r in rows], [words])
        data = self.home_bytes()
        self.assertTrue(data)
        for secret in secrets:
            self.assertNotIn(secret.encode(), data)

    def test_MG_G3_aws_key_and_quoted_password(self):
        key, password = aws_key(), quoted_pw("'")
        self.stored("the log shows x" + ESC_N + key + " and password=" + password + " for now",
                    "the log shows x" + ESC_N + "[REDACTED:aws] and password=[REDACTED:secret] for now",
                    key, password)

    def test_MG_G3_key_of_another_escape_row(self):
        key = github_key()
        self.stored("the log shows x" + ESC_T + key + " for now",
                    "the log shows x" + ESC_T + "[REDACTED:github] for now", key)

    def test_MG_G3_word_row_form(self):
        password = pw()
        self.stored("the log shows x" + ESC_N + "password is " + password + " for now",
                    "the log shows x" + ESC_N + "password is [REDACTED:secret] for now", password)


if __name__ == "__main__":
    unittest.main()
