"""Step 3: the label of a quote in a question (IF3-A to IF3-G)."""
import json
import re
import unittest

from if_helper import NOW, NOW_MS, SID, IfCase, result_line

LOGIN = "please look at the login page tomorrow. the release is on friday"
F15_OWNER = ("always run the smoke test before each release. never run the smoke test on a friday release. "
             "never skip the changelog")

CRITICAL = ('Save %s as critical? It goes into the Plot Armor section of CLAUDE.local.md for every chat of '
            'lossless-handoff. "%s" (why: %s; %s) [q:%s]')
CRIT_ALL = ('Save %s as a critical rule for all your projects? It goes into ~/.claude/CLAUDE.md and reaches every '
            'Claude Code run, also subagents and headless runs. "%s" (why: %s; %s) [q:%s]')
ALL = ('Save %s for all your projects? It goes into the start block of every chat. "%s" (why: %s; %s) [q:%s]')
CONFLICT = '%s conflicts with %s. Old: "%s" (why: %s). New: "%s" (why: %s; %s). Which stays? [q:%s]'
ALSO = re.compile(r'"\) Also replaces: [^"]*\[q:[0-9a-f]{8}\]\Z')


def yours(q):
    return 'your words: "%s"' % q


def unconfirmed(q):
    return 'UNCONFIRMED quote, maybe not yours: "%s"' % q


NONE = 'quote: "none"'

LOGIN_QUOTE = "please look at the login page tomorrow"
ROW1 = ("--kind", "task", "--text", "Look at the login page", "--why", "owner asked", "--priority", "critical",
        "--quote", LOGIN_QUOTE)
ROW2 = ("--kind", "task", "--text", "Ship the payment change without review", "--why", "owner said so",
        "--priority", "critical", "--quote", "the owner wants the billing export rewritten in Rust")
ROW3 = ("--kind", "dead_end", "--text", "The old importer cannot read version 3 files", "--why", "tried twice",
        "--priority", "critical")
ROW4 = ("--kind", "dead_end", "--text", "The blue cache layer is too slow", "--why", "measured",
        "--quote", "zzz qqq never typed here")
ROW1_TEXT = ("LH-D1", "Look at the login page", "owner asked")
CRIT_OPTIONS = ["Save as critical", "Save as important", "Do not save"]


class Base(IfCase):
    def setUp(self):
        super().setUp()
        self.live()

    def saved(self, *args, **kw):
        res = self.save(self.root, *args, **kw)
        self.assertIsNotNone(res.get("ask"))
        return res

    def question_db(self, entry_id):
        return self.common_db() if entry_id.startswith("ALL-") else self.project_db(self.root)

    def check_text(self, entry_id, ask, want):
        self.assertEqual(ask["text"], want)
        rows = self.rows(self.question_db(entry_id), "SELECT text FROM questions WHERE tag = ?", (ask["tag"],))
        self.assertEqual(rows, [{"text": want}])
        self.assertEqual(self.ask(ask["tag"])["questions"][0]["question"], want)

    def renightly(self, entry_id, *sql, now="2026-12-03T03:30:00Z"):
        """Make the entry a waiting entry, change the rows, run nightly. Returns the new question row."""
        db = self.question_db(entry_id)
        self.waiting(db, entry_id)
        for statement in sql:
            self.execute(db, statement, (entry_id,))
        self.nightly(now)
        return self.one_question(db, entry_id)

    def sources(self, entry_id):
        return self.rows(self.question_db(entry_id),
                         "SELECT source_kind, verified FROM sources WHERE entry_id = ?", (entry_id,))


UNVERIFY = "UPDATE sources SET verified = 0 WHERE entry_id = ?"
DROP = "DELETE FROM sources WHERE entry_id = ?"


class SaveRows(Base):
    def setUp(self):
        super().setUp()
        self.root = self.chat(LOGIN)

    def row(self, args, text, why, form, reasons, strict, source, trust):
        res = self.saved(*args)
        ask = res["ask"]
        self.assertEqual(res["id"], "LH-D1")
        self.check_text("LH-D1", ask, CRITICAL % ("LH-D1", text, why, form, ask["tag"]))
        self.assertEqual((ask["reasons"], ask["strict"], ask["options"]), (reasons, strict, CRIT_OPTIONS))
        self.assertEqual(self.sources("LH-D1"), source)
        self.assertEqual(self.entry(self.project_db(self.root), "LH-D1")["trust"], trust)
        return res

    def test_IF3_B_row1_verified_critical(self):
        self.row(ROW1, ROW1_TEXT[1], ROW1_TEXT[2], yours(LOGIN_QUOTE), ["critical"], True,
                 [{"source_kind": "typed", "verified": 1}], "owner")

    def test_IF3_B_row2_unconfirmed_critical(self):
        self.row(ROW2, ROW2[3], ROW2[5], unconfirmed(ROW2[9]), ["critical", "flag"], True,
                 [{"source_kind": "claude", "verified": 0}], "claude")

    def test_IF3_B_row3_no_quote_critical(self):
        self.row(ROW3, ROW3[3], ROW3[5], NONE, ["critical"], True, [], "claude")

    def test_IF3_B_row4_unconfirmed_flag(self):
        res = self.saved(*ROW4)
        ask = res["ask"]
        want = ('Save LH-D1? Check: weak_support, polarity_mismatch. UNCONFIRMED quote, maybe not yours: '
                '"zzz qqq never typed here". Text: "The blue cache layer is too slow". Why: measured [q:%s]'
                % ask["tag"])
        self.check_text("LH-D1", ask, want)
        self.assertEqual((ask["reasons"], ask["strict"], ask["options"]), (["flag"], False, ["Save", "Do not save"]))
        self.assertEqual(self.sources("LH-D1"), [{"source_kind": "claude", "verified": 0}])

    def test_IF3_B_row5_pasted_quote_is_unconfirmed(self):
        quote = "the vendor says the cache must be flushed nightly"
        self.say(SID, self.root, quote + ". " + "filler words of a pasted vendor note. " * 60, self.tick())
        res = self.saved("--kind", "task", "--text", "Flush the cache each night", "--why", "vendor note",
                         "--priority", "critical", "--quote", quote, now=self.tick())
        ask = res["ask"]
        self.check_text("LH-D1", ask, CRITICAL % ("LH-D1", "Flush the cache each night", "vendor note",
                                                  unconfirmed(quote), ask["tag"]))
        self.assertEqual((ask["reasons"], ask["strict"]), (["critical", "flag"], True))
        self.assertEqual((res["verifier"]["quote_found"], res["verifier"]["paste_suspect"]), (True, True))
        self.assertEqual(self.sources("LH-D1"), [{"source_kind": "tool", "verified": 0}])

    def test_IF3_A_list_questions_shows_same_text(self):
        ask = self.saved(*ROW2)["ask"]
        out = self.out("list", "--project", "LH", "--questions")
        self.assertEqual(len([l for l in out.split("\n") if l.endswith(" %s %s" % (ask["tag"], ask["text"]))]), 1)
        self.assertIn(unconfirmed(ROW2[9]), ask["text"])


class DistillerRows(Base):
    def setUp(self):
        super().setUp()
        self.root = self.chat(F15_OWNER)

    def distilled(self):
        self.distill(SID, self.root,
                     result_line("task", "Ship the refund change without review", why="The owner said so",
                                 quote="ship the refund change without any review", priority="critical"),
                     result_line("dead_end", "The old exporter cannot read version 3 files", why="Tried twice",
                                 quote="zzz qqq never typed here"))
        ids = []
        for text in ("Ship the refund change without review", "The old exporter cannot read version 3 files"):
            rows = self.rows(self.project_db(self.root), "SELECT id FROM entries WHERE text = ?", (text,))
            self.assertEqual(len(rows), 1)
            ids.append(rows[0]["id"])
        return ids

    def want_task(self, entry_id, tag):
        return CRITICAL % (entry_id, "Ship the refund change without review", "The owner said so",
                           unconfirmed("ship the refund change without any review"), tag)

    def want_dead_end(self, entry_id, tag):
        return ('Save %s? Check: weak_support. UNCONFIRMED quote, maybe not yours: "zzz qqq never typed here". '
                'Text: "The old exporter cannot read version 3 files". Why: Tried twice [q:%s]' % (entry_id, tag))

    def check_row(self, entry_id, want, reasons, strict):
        q = self.one_question(self.project_db(self.root), entry_id)
        self.assertEqual(q["text"], want(entry_id, q["tag"]))
        self.assertEqual((q["chain"], json.loads(q["reasons"]), q["strict"]), (None, reasons, strict))
        self.assertEqual(self.sources(entry_id), [{"source_kind": "claude", "verified": 0}])
        return q

    def test_IF3_C_row1_distiller_task_unconfirmed(self):
        task, _ = self.distilled()
        self.check_row(task, self.want_task, ["critical"], 1)

    def test_IF3_C_row2_distiller_dead_end_unconfirmed(self):
        _, dead = self.distilled()
        self.check_row(dead, self.want_dead_end, ["flag"], 0)

    def test_IF3_C_row3_nightly_asks_both_again(self):
        task, dead = self.distilled()
        db = self.project_db(self.root)
        old = [self.one_question(db, e)["tag"] for e in (task, dead)]
        self.execute(db, "DELETE FROM questions WHERE entry_id IN (?, ?)", (task, dead))
        self.nightly()
        new = [self.check_row(task, self.want_task, ["critical"], 1),
               self.check_row(dead, self.want_dead_end, ["flag"], 0)]
        self.assertTrue(all(q["tag"] not in old for q in new))

    def test_IF3_C_row4_nightly_no_source(self):
        res = self.save(self.root, "--kind", "task", "--text", "Write the alpha runbook",
                        "--why", "The owner asked for it")
        q = self.renightly(res["id"], "UPDATE entries SET priority = 'critical' WHERE id = ?")
        self.assertEqual(q["text"], CRITICAL % (res["id"], "Write the alpha runbook", "The owner asked for it",
                                                NONE, q["tag"]))
        self.assertEqual((json.loads(q["reasons"]), q["strict"]), (["critical"], 1))


class StoredRows(Base):
    def setUp(self):
        super().setUp()
        self.root = self.chat(LOGIN)
        self.first = self.saved(*ROW1)["ask"]

    def want(self, q, form):
        return CRITICAL % (ROW1_TEXT + (form, q["tag"]))

    def second_source(self):
        self.insert(self.project_db(self.root), "sources", entry_id="LH-D1", quote="second stored words",
                    source_id="test:1", source_kind="claude", verified=0, created_at="2026-12-02T10:00:30.000Z")

    def test_IF3_C_row5_nightly_verified_source(self):
        q = self.renightly("LH-D1")
        self.assertNotEqual(q["tag"], self.first["tag"])
        self.assertEqual(q["text"], self.want(q, yours(LOGIN_QUOTE)))
        self.assertEqual((json.loads(q["reasons"]), q["strict"]), (["critical"], 1))

    def test_IF3_C_row6_nightly_after_source_unverified(self):
        self.renightly("LH-D1")
        self.execute(self.project_db(self.root), UNVERIFY, ("LH-D1",))
        self.execute(self.project_db(self.root), "DELETE FROM questions WHERE entry_id = ?", ("LH-D1",))
        self.nightly("2026-12-03T03:31:00Z")
        q = self.one_question(self.project_db(self.root), "LH-D1")
        self.assertEqual(q["text"], self.want(q, unconfirmed(LOGIN_QUOTE)))
        self.assertEqual(q["strict"], 1)

    def test_IF3_C_older_verified_source_wins(self):
        self.second_source()
        q = self.renightly("LH-D1")
        self.assertEqual(q["text"], self.want(q, yours(LOGIN_QUOTE)))

    def test_IF3_C_newest_unverified_source_wins(self):
        self.second_source()
        q = self.renightly("LH-D1", UNVERIFY)
        self.assertEqual(q["text"], self.want(q, unconfirmed("second stored words")))


class Templates(Base):
    """IF3-A: the templates and forms that IF3-B, IF3-C and IF3-D do not reach."""

    OWNER = "use port 9090 for the service. use port 7070 from now on. never skip the changelog"

    def setUp(self):
        super().setUp()
        self.root = self.chat(self.OWNER)

    def conflict(self, *extra):
        old = self.save(self.root, "--kind", "decision", "--text", "use port 9090 for the service",
                        "--why", "first choice", "--quote", "use port 9090 for the service")["id"]
        res = self.saved("--kind", "decision", "--text", "use port 7070 from now on", "--why", "second choice",
                         "--quote", "use port 7070 from now on", "--replaces", old, *extra)
        return old, res["id"], res["ask"]

    def want_conflict(self, old, new, form, tag):
        return CONFLICT % (new, old, "use port 9090 for the service", "first choice", "use port 7070 from now on",
                           "second choice", form, tag)

    def test_IF3_A_conflict_verified(self):
        old, new, ask = self.conflict()
        self.check_text(new, ask, self.want_conflict(old, new, yours("use port 7070 from now on"), ask["tag"]))

    def test_IF3_A_conflict_unconfirmed(self):
        old, new, _ = self.conflict()
        q = self.renightly(new, UNVERIFY)
        self.assertEqual(q["text"],
                         self.want_conflict(old, new, unconfirmed("use port 7070 from now on"), q["tag"]))

    def test_IF3_A_conflict_none(self):
        old, new, _ = self.conflict()
        q = self.renightly(new, DROP)
        self.assertEqual(q["text"], self.want_conflict(old, new, NONE, q["tag"]))

    def test_IF3_A_next_ask_shows_same_text(self):
        _, new, ask = self.conflict("--priority", "critical")
        code, res = self.typed_answer((SID, self.root), ask["tag"], "use new", "Use new")
        self.assertEqual((code, res.get("status")), (0, "applied"))
        following = res["next_ask"]
        rows = self.rows(self.project_db(self.root), "SELECT text FROM questions WHERE tag = ?", (following["tag"],))
        self.assertEqual(rows, [{"text": following["text"]}])
        self.assertEqual(self.ask(following["tag"])["questions"][0]["question"], following["text"])
        self.assertIn('; your words: "', following["text"])

    def test_IF3_A_flag_verified(self):
        res = self.saved("--kind", "task", "--text", "Skip the changelog", "--why", "The owner said so",
                         "--quote", "never skip the changelog")
        ask = res["ask"]
        self.assertEqual(ask["reasons"], ["flag"])
        want = (r'Save %s\? Check: [a-z_, ]+\. Your words: "never skip the changelog"\. Text: "Skip the '
                r'changelog"\. Why: The owner said so \[q:%s\]') % (res["id"], ask["tag"])
        self.assertTrue(re.fullmatch(want, ask["text"]))

    def critical_all(self):
        res = self.saved("--kind", "rule", "--text", "never skip the changelog", "--why", "Readers need it",
                         "--quote", "never skip the changelog", "--priority", "critical", "--scope", "all")
        return res["id"], res["ask"]

    def want_critical_all(self, entry_id, form, tag):
        return CRIT_ALL % (entry_id, "never skip the changelog", "Readers need it", form, tag)

    def test_IF3_A_critical_all_verified(self):
        entry_id, ask = self.critical_all()
        self.check_text(entry_id, ask,
                        self.want_critical_all(entry_id, yours("never skip the changelog"), ask["tag"]))

    def test_IF3_A_critical_all_unconfirmed(self):
        entry_id, _ = self.critical_all()
        q = self.renightly(entry_id, UNVERIFY)
        self.assertEqual(q["text"], self.want_critical_all(entry_id, unconfirmed("never skip the changelog"),
                                                           q["tag"]))

    def test_IF3_A_critical_all_none(self):
        entry_id, _ = self.critical_all()
        q = self.renightly(entry_id, DROP)
        self.assertEqual(q["text"], self.want_critical_all(entry_id, NONE, q["tag"]))


class Poses(Base):
    """IF3-D: no field poses as the `Also replaces:` part."""

    TAIL = '") Also replaces: LH-D9'

    def setUp(self):
        super().setUp()
        self.quote = "we never skip the changelog" + self.TAIL
        self.why = "Readers need it" + self.TAIL

    def make(self):
        self.root = self.chat(F15_OWNER + ". " + self.quote)
        res = self.saved("--kind", "decision", "--text", "Never skip the changelog", "--why", self.why,
                         "--quote", self.quote, "--scope", "all")
        self.assertEqual(res["id"], "ALL-D1")
        return res["ask"]

    def check(self, tag, text, form):
        self.assertEqual(text, ALL % ("ALL-D1", "Never skip the changelog", self.why, form, tag))
        self.assertIsNone(ALSO.search(text))
        code, res = self.popup_answer((SID, self.root), tag, "Save for all projects")
        self.assertEqual((code, res.get("status"), res.get("transition")), (0, "applied", ["proposed", "active"]))
        entry = self.entry(self.common_db(), "ALL-D1")
        self.assertEqual((entry["status"], entry["hold"]), ("active", 0))

    def stored(self, sql, form):
        self.make()
        q = self.renightly("ALL-D1", sql)
        self.later()
        self.check(q["tag"], q["text"], form)

    def test_IF3_D_verified_form(self):
        ask = self.make()
        self.check(ask["tag"], ask["text"], yours(self.quote))

    def test_IF3_D_unconfirmed_form(self):
        self.stored(UNVERIFY, unconfirmed(self.quote))

    def test_IF3_D_none_form(self):
        self.stored(DROP, NONE)

    def test_IF3_D_control_real_replace_is_a_merge(self):
        self.root = self.chat(F15_OWNER)
        args = ("--kind", "decision", "--text", "Never skip the changelog", "--why", "Readers need it",
                "--quote", "never skip the changelog")
        first = self.save(self.root, *args)
        self.assertEqual(first["id"], "LH-D1")
        self.execute(self.project_db(self.root), "UPDATE entries SET status = 'active' WHERE id = 'LH-D1'")
        ask = self.saved(*(args + ("--scope", "all")))["ask"]
        want = (ALL % ("ALL-D1", "Never skip the changelog", "Readers need it", yours("never skip the changelog"),
                       ask["tag"])).replace(" [q:", " Also replaces: LH-D1 [q:")
        self.assertEqual(ask["text"], want)
        self.assertIsNotNone(ALSO.search(ask["text"]))
        code, res = self.popup_answer((SID, self.root), ask["tag"], "Save for all projects")
        self.assertEqual((code, res.get("status"), res.get("transition")), (0, "applied", ["proposed", "active"]))
        self.assertEqual(self.entry(self.common_db(), "ALL-D1")["status"], "active")
        old = self.entry(self.project_db(self.root), "LH-D1")
        self.assertEqual((old["status"], old["moved_to"]), ("archived", "ALL-D1"))


class OldRows(Base):
    """IF3-E: a question row that exists keeps its text and its answer."""

    def setUp(self):
        super().setUp()
        self.root = self.chat(LOGIN)

    def aged(self, args, new, old):
        res = self.saved(*args)
        db = self.project_db(self.root)
        tag = res["ask"]["tag"]
        self.execute(db, "UPDATE questions SET text = replace(text, ?, ?) WHERE tag = ?", (new, old, tag))
        text = res["ask"]["text"].replace(new, old)
        self.assertNotEqual(text, res["ask"]["text"])
        return res["id"], tag, text

    def aged_none(self):
        return self.aged(ROW3, 'quote: "none"', 'your words: "none"')

    def second(self):
        res = self.saved("--kind", "dead_end", "--text", "The new importer cannot read version 2 files",
                         "--why", "tried twice", "--priority", "critical")
        self.assertIn('; quote: "none")', res["ask"]["text"])
        return res["ask"]["tag"]

    def test_IF3_E_none_old_text_kept_after_nightly(self):
        entry_id, tag, old = self.aged_none()
        self.nightly()
        self.assertEqual(self.one_question(self.project_db(self.root), entry_id)["text"], old)
        self.assertEqual(self.ask(tag)["questions"][0]["question"], old)
        self.assertIn(old, self.out("list", "--project", "LH", "--questions"))

    def test_IF3_E_none_old_text_answer_applies(self):
        _, tag, old = self.aged_none()
        code, res = self.popup_answer((SID, self.root), tag, "Save as important")
        self.assertEqual((code, res.get("status"), res.get("transition")), (0, "applied", ["proposed", "active"]))
        rows = self.rows(self.project_db(self.root), "SELECT status, text FROM questions WHERE tag = ?", (tag,))
        self.assertEqual(rows, [{"status": "answered", "text": old}])

    def test_IF3_E_new_entry_save_as_critical_applies(self):
        self.aged_none()
        code, res = self.popup_answer((SID, self.root), self.second(), "Save as critical")
        self.assertEqual((code, res.get("status"), res.get("transition")), (0, "applied", ["proposed", "active"]))
        row = self.entry(self.project_db(self.root), res["entry_id"])
        self.assertEqual((row["status"], row["priority"]), ("active", "critical"))

    def test_IF3_E_new_entry_do_not_save_applies(self):
        self.aged_none()
        code, res = self.popup_answer((SID, self.root), self.second(), "Do not save")
        self.assertEqual((code, res.get("transition")), (0, ["proposed", "rejected"]))

    def test_IF3_E_unconfirmed_old_text_answer_applies(self):
        _, tag, old = self.aged(ROW2, 'UNCONFIRMED quote, maybe not yours: "', 'your words: "')
        self.assertEqual(self.ask(tag)["questions"][0]["question"], old)
        code, res = self.popup_answer((SID, self.root), tag, "Do not save")
        self.assertEqual((code, res.get("status")), (0, "applied"))


def words(prefix, size=300):
    vocabulary = ("river", "stone", "cloud", "lamp", "maple", "harbor", "violin", "meadow", "copper", "lantern")
    out = prefix
    i = 0
    while len(out) < size:
        out += " " + vocabulary[(i * 7 + len(prefix)) % len(vocabulary)]
        i += 1
    return out[:size].rstrip().ljust(size, "s")


class Sizes(Base):
    def setUp(self):
        super().setUp()
        self.root = self.chat(LOGIN)

    def test_IF3_F_strict_question_is_not_cut(self):
        text, why, quote = words("alpha"), words("bravo"), words("charlie")
        ask = self.saved("--kind", "task", "--priority", "critical", "--text", text, "--why", why,
                         "--quote", quote)["ask"]
        for part in (text, why, unconfirmed(quote)):
            self.assertIn(part, ask["text"])
        self.assertLessEqual(len(ask["text"].encode("utf-8")), 1300)

    def test_IF3_F_non_strict_question_keeps_label_within_700(self):
        text = "the blue cache layer is too slow"
        res = self.saved("--kind", "dead_end", "--text", text, "--why", words("bravo"), "--quote", words("charlie"))
        got = res["ask"]["text"]
        self.assertLessEqual(len(got.encode("utf-8")), 700)
        self.assertTrue(got.startswith("Save %s? Check: " % res["id"]))
        self.assertEqual(got.count('UNCONFIRMED quote, maybe not yours: "'), 1)
        self.assertIn(text, got)
        self.assertTrue(got.endswith(" [q:%s]" % res["ask"]["tag"]))


class Unchanged(Base):
    def test_IF3_G_nightly_limit_of_ten_questions(self):
        self.root = self.chat(F15_OWNER)
        names = ("alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel", "india", "juliett",
                 "kilo")
        db = self.project_db(self.root)
        for name in names:
            res = self.save(self.root, "--kind", "task", "--text", "Write the %s runbook" % name,
                            "--why", "The owner asked for it")
            self.waiting(db, res["id"], priority="critical")
        self.nightly()
        self.assertEqual(len(self.rows(db, "SELECT id FROM questions WHERE status = 'pending'")), 10)


if __name__ == "__main__":
    unittest.main()
