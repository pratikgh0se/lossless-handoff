"""M1-A to M1-F: the file field of mode_fixed (capture mode)."""
import os

import f4_helper as h


class ModeFixedTest(h.Case):
    def test_m1a_whole_name_secret_is_masked(self):
        env = self.env()
        for kind, secret in h.SECRETS.items():
            path = env.plant(secret + ".db", 0o644)
            (code, _), events = env.logged(lambda: env.run(["list", "--project", "ALL"]))
            self.assertEqual(code, 0)
            self.assert_fixed(events, [(h.masked(kind) + ".db", "0644")])
            self.assert_no_leak(env, secret)
            self.assertTrue(os.path.isfile(path))
            self.assertEqual(h.mode_of(path), 0o600)

    def test_m1b_secret_between_other_text(self):
        env = self.env()
        secret = h.SECRETS["github"]
        env.plant("notes %s old.db" % secret, 0o644)
        _, events = env.logged(lambda: env.run(["list", "--project", "ALL"]))
        self.assert_fixed(events, [("notes %s old.db" % h.masked("github"), "0644")])
        self.assert_no_leak(env, secret)

    def test_m1b_group_row_value_is_masked(self):
        env = self.env()
        env.plant("token=%s.db" % h.GROUP_VALUE, 0o644)
        _, events = env.logged(lambda: env.run(["list", "--project", "ALL"]))
        fixed = h.of(events, "mode_fixed")
        self.assertEqual(len(fixed), 1)
        self.assertIn(h.masked("secret"), fixed[0]["file"])
        self.assert_no_leak(env, h.GROUP_VALUE)

    def test_m1c_each_command_masks(self):
        secret = h.SECRETS["gitlab"]
        cases = [
            (lambda e: e.run(["list", "--project", "ALL"]), 0, None),
            (lambda e: e.run(["show", "ALL-D1"]), 2, b""),
            (lambda e: e.run(["nightly", "--no-backup"]), 0, b""),
            (lambda e: e.hook("prompt"), 0, b""),
            (lambda e: e.hook("session-start"), 0, b""),
        ]
        for action, want_code, want_out in cases:
            env = self.env()
            path = env.plant(secret + ".db", 0o644)
            (code, out), events = env.logged(lambda: action(env))
            self.assertEqual(code, want_code)
            if want_out is not None:
                self.assertEqual(out, want_out)
            self.assert_fixed(events, [(h.masked("gitlab") + ".db", "0644")])
            self.assert_no_leak(env, secret)
            self.assertEqual(h.mode_of(path), 0o600)

    def test_m1c_side_files_are_masked(self):
        env = self.env()
        secret = h.SECRETS["slack"]
        env.plant(secret + ".db", 0o600)
        sides = [env.plant(secret + ".db" + s, 0o644) for s in ("-wal", "-shm")]
        (code, _), events = env.logged(lambda: env.run(["list", "--project", "ALL"]))
        self.assertEqual(code, 0)
        self.assert_fixed(events, [(h.masked("slack") + ".db-wal", "0644"),
                                   (h.masked("slack") + ".db-shm", "0644")])
        self.assert_no_leak(env, secret)
        # The store engine may remove a side file of an empty database.
        for path in sides:
            if os.path.exists(path):
                self.assertEqual(h.mode_of(path), 0o600)
        for name in os.listdir(os.path.join(env.pa, "stores")):
            self.assertTrue(name.startswith(secret) or name.startswith("common.db"))

    def check_text_store(self, action, want_code):
        env = self.env()
        secret = h.SECRETS["anthropic"]
        env.plant(secret + ".db", 0o644, h.PLAIN_TEXT)
        (code, out), events = env.logged(lambda: action(env))
        self.assertEqual(code, want_code)
        self.assertEqual(out, b"")
        self.assert_fixed(events, [(h.masked("anthropic") + ".db", "0644")])
        self.assertTrue(any(h.masked("anthropic") in e.get("message", "")
                            for e in h.of(events, "error")))
        self.assert_no_leak(env, secret)

    def test_m1d_text_store_list(self):
        self.check_text_store(lambda e: e.run(["list", "--project", "ALL"]), 4)

    def test_m1d_text_store_hook_prompt(self):
        self.check_text_store(lambda e: e.hook("prompt"), 0)

    def test_m1e_names_with_no_secret_stay(self):
        env = self.env()
        planted = [("my notes 2026.db", 0o640), ("a=b:c.db", 0o666),
                   ("plain-name_1.db", 0o400), ("line one\nline two.db", 0o644)]
        for name, mode in planted:
            env.plant(name, mode)
        os.chmod(env.store("common.db"), 0o644)
        (code, _), events = env.logged(lambda: env.run(["list", "--project", "ALL"]))
        self.assertEqual(code, 0)
        expected = [(name, "%04o" % mode) for name, mode in planted]
        self.assert_fixed(events, expected + [("common.db", "0644")])

    def check_log_lines(self, env):
        for event in env.events():
            for key in h.COMMON_KEYS:
                self.assertIn(key, event)

    def test_m1f_exit_stdout_and_second_run(self):
        commands = [
            lambda e: e.run(["list", "--project", "ALL"]),
            lambda e: e.run(["nightly", "--no-backup"]),
            lambda e: e.hook("prompt"),
        ]
        for action in commands:
            for stem in (h.SECRETS["stripe"], "plain name"):
                env = self.env()
                path = env.plant(stem + ".db", 0o644)
                first, events = env.logged(lambda: action(env))
                self.assertEqual(first, (0, b""))
                self.assertEqual(len(h.of(events, "mode_fixed")), 1)
                self.assertTrue(os.path.isfile(path))
                self.assertEqual(h.mode_of(path), 0o600)
                _, again = env.logged(lambda: action(env))
                self.assertEqual(h.of(again, "mode_fixed"), [])
                self.check_log_lines(env)

    def test_m1f_text_store_exit_stdout_and_second_run(self):
        for stem in (h.SECRETS["huggingface"], "plain name"):
            env = self.env()
            path = env.plant(stem + ".db", 0o644, h.PLAIN_TEXT)
            first, events = env.logged(lambda: env.run(["list", "--project", "ALL"]))
            self.assertEqual(first, (4, b""))
            self.assertEqual(len(h.of(events, "mode_fixed")), 1)
            self.assertTrue(os.path.isfile(path))
            self.assertEqual(h.mode_of(path), 0o600)
            _, again = env.logged(lambda: env.run(["list", "--project", "ALL"]))
            self.assertEqual(h.of(again, "mode_fixed"), [])
            self.check_log_lines(env)

    def test_m1f_right_mode_gives_no_event(self):
        env = self.env()
        env.plant(h.SECRETS["aws"] + ".db", 0o600)
        env.plant("plain name.db", 0o600)
        (code, out), events = env.logged(lambda: env.run(["list", "--project", "ALL"]))
        self.assertEqual((code, out), (0, b""))
        self.assertEqual(h.of(events, "mode_fixed"), [])
