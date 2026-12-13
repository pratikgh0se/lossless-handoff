"""Step 2, masked error log (N5, clauses N2-A to N2-E)."""
import json
import os
import uuid

import fix_helper as h

ALNUM = "a7Kq2Zr9Lm4Xc8Vb1Nd6Tf3Hs5Jp0Wy"
CAPS = "Q7ZK2MR9LX4CV8BN"

# kind -> (text planted in the name, the secret that must not be logged)
SECRETS = {
    "github": "gh" + "p_" + ALNUM[:30],
    "aws": "AK" + "IA" + CAPS,
    "anthropic": "sk-" + "ant-" + ALNUM[:24],
    "slack": "xo" + "xb-" + ALNUM[:20],
    "stripe": "sk" + "_live_" + ALNUM[:24],
    "gitlab": "gl" + "pat-" + ALNUM[:24],
    "huggingface": "h" + "f_" + ALNUM[:32],
    "secret": "q7Wm2Kd9Rt4Xb8Zc",
}


def planted(kind):
    value = SECRETS[kind]
    return "token=" + value if kind == "secret" else value


def plant(w, folder, filename, content):
    path = os.path.join(w.home, folder, filename)
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "wb") as f:
        f.write(content)
    os.chmod(path, 0o600)


class Base(h.Case):
    def run_place(self, name, place):
        """Make one error event at one place. Returns the world and the error events."""
        w = self.world()
        boot = w.pa(["list", "--project", "ALL"])
        self.assertEqual(boot.returncode, 0)
        sid = w.live_chat() if place == "save" else None
        self.assertEqual(w.events("error"), [])
        if place in ("list", "show", "save"):
            plant(w, "stores", name + ".db", b"this is plain text and no database. " * 10)
        else:
            plant(w, "spool", name + ".json", b"not json")
        w.tick()
        if place == "list":
            run = w.pa(["list", "--project", "ALL"])
            self.assertEqual(run.returncode, 4)
        elif place == "show":
            run = w.pa(["show", "ALL-D1"])
            self.assertEqual(run.returncode, 4)
        elif place == "save":
            run = w.pa(["save", "--kind", "rule", "--text", h.CRIT_TEXT, "--why", h.WHY,
                        "--quote", h.CRIT_WORDS], {"CLAUDE_CODE_SESSION_ID": sid})
            self.assertEqual(run.returncode, 4)
        elif place == "nightly":
            run = w.pa(["nightly", "--no-backup"])
            self.assertEqual(run.returncode, 0)
        else:
            chat = str(uuid.uuid4())
            prompt_id = "p-" + uuid.uuid4().hex
            w.append(w.transcript(chat), w.typed_record(chat, "hello there", prompt_id))
            run = w.hook_prompt(chat, "hello there", prompt_id, w.transcript(chat))
            self.assertEqual(run.returncode, 0)
            self.assertEqual(run.stdout, b"")
        errors = w.events("error")
        self.assertGreaterEqual(len(errors), 1)
        for event in errors:
            self.assertIsInstance(event.get("message"), str)
        return w, errors


class Mask(Base):
    def check_mask(self, kind, place):
        w, errors = self.run_place("x " + planted(kind) + " y", place)
        value = SECRETS[kind]
        for event in errors:
            self.assertNotIn(value, event["message"])
        self.assertTrue(any("[REDACTED:%s]" % kind in e["message"] for e in errors))
        self.assertNotIn(value.encode(), w.log_bytes())


def _mask_test(kind, place):
    def test(self):
        self.check_mask(kind, place)
    return test


for _kind in SECRETS:
    for _place in ("list", "show", "save", "nightly", "hook"):
        setattr(Mask, "test_f2_mask_%s_at_%s" % (_kind, _place), _mask_test(_kind, _place))


class Cut(Base):
    def check_cut(self, place):
        name = "\n".join("line%02d" % i for i in range(1, 31))
        w, errors = self.run_place(name, place)
        for event in errors:
            self.assertLessEqual(len(event["message"].split("\n")), 20)
        self.assertTrue(any("line01" in e["message"].split("\n")[0] and "line20" in e["message"]
                            for e in errors))
        log = w.log_bytes()
        for i in range(21, 31):
            self.assertNotIn(b"line%02d" % i, log)

    def check_order(self, place):
        first, second = SECRETS["github"], SECRETS["aws"]
        lines = ["l%02d" % i for i in range(1, 31)]
        lines[1] = first
        lines[24] = second
        w, errors = self.run_place("\n".join(lines), place)
        for event in errors:
            self.assertNotIn(first, event["message"])
            self.assertNotIn(second, event["message"])
            self.assertLessEqual(len(event["message"].split("\n")), 20)
        self.assertTrue(any("[REDACTED:github]" in e["message"] for e in errors))
        log = w.log_bytes()
        self.assertNotIn(first.encode(), log)
        self.assertNotIn(second.encode(), log)

    def check_short_message_not_cut(self, place):
        lines = ["part%02d" % i for i in range(1, 16)]
        _, errors = self.run_place("\n".join(lines), place)
        self.assertTrue(any(all(line in e["message"] for line in lines) for e in errors))

    def test_f2_cut_store_file(self):
        self.check_cut("list")

    def test_f2_cut_spool_nightly(self):
        self.check_cut("nightly")

    def test_f2_cut_spool_hook(self):
        self.check_cut("hook")

    def test_f2_mask_then_cut_store_file(self):
        self.check_order("list")

    def test_f2_mask_then_cut_spool_nightly(self):
        self.check_order("nightly")

    def test_f2_mask_then_cut_spool_hook(self):
        self.check_order("hook")

    def test_f2_short_message_is_not_cut_store_file(self):
        self.check_short_message_not_cut("list")

    def test_f2_short_message_is_not_cut_spool_nightly(self):
        self.check_short_message_not_cut("nightly")


class Unchanged(Base):
    NAME = "broken plain thing zz9"

    def check_plain(self, place, ext):
        _, errors = self.run_place(self.NAME, place)
        self.assertTrue(any(self.NAME + ext in e["message"] for e in errors))

    def test_f2_plain_name_at_store_file(self):
        self.check_plain("list", ".db")

    def test_f2_plain_name_at_spool_nightly(self):
        self.check_plain("nightly", ".json")

    def test_f2_plain_name_at_spool_hook(self):
        self.check_plain("hook", ".json")

    def test_f2_clean_run_has_no_error_event(self):
        w = self.world()
        self.assertEqual(w.pa(["list", "--project", "ALL"]).returncode, 0)
        sid = w.live_chat()
        code, _ = w.save(sid, h.CRIT_WORDS, h.CRIT_TEXT)
        self.assertEqual(code, 0)
        self.assertEqual(w.pa(["nightly", "--no-backup"]).returncode, 0)
        self.assertEqual(w.events("error"), [])
