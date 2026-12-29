"""Hidden tests of step 3 (S7-H): the handoff note."""
import datetime
import json
import os
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from pa_harness import project_key  # noqa: E402
from s7base_helper import S7Case, block_section, cut, fake_keys, row_hash  # noqa: E402

TITLE = "Migrate the invoice exporter"
DONE = "The schema reader is finished."
NEXT = "Port the currency formatter"
VERIFY = "make check in the exporter folder"
REFS = "notes/exporter-plan.md"
FIELDS = ("title", "done_so_far", "next_step", "verify", "refs")
NOTE_HEAD = "Open handoff notes:"


def sized(n):
    """A clean text of exactly n bytes: words, with no blank at an end."""
    return ("word " * (n // 5 + 1))[:n - 1] + "z"


class Handoff(S7Case):
    def setUp(self):
        super().setUp()
        self.root, self.db = self.project("pine-row", "PR", 2)
        self.said = set()

    def talk(self):
        """A chat of P with one prompt hook."""
        chat = self.chat(self.root)
        self.say(chat, "work on the exporter")
        return chat

    def args(self, title=TITLE, done=DONE, nxt=NEXT, verify=None, refs=None, project=None):
        out = ["handoff", "write"]
        for name, value in (("--title", title), ("--done", done), ("--next", nxt), ("--verify", verify),
                            ("--refs", refs), ("--project", project)):
            if value is not None:
                out += [name, value]
        return out

    def write_note(self, chat, **kw):
        code, got = self.cmd_json(chat, *self.args(**kw))
        self.assertEqual(code, 0)
        return got

    def full(self, chat, **kw):
        return self.write_note(chat, **dict({"verify": VERIFY, "refs": REFS}, **kw))

    def note(self, db, entry_id):
        return self.rows(db, "SELECT * FROM handoff_notes WHERE entry_id = ?", (entry_id,))[0]

    def tables(self):
        return (self.rows(self.db, "SELECT * FROM entries ORDER BY id"),
                self.rows(self.db, "SELECT * FROM handoff_notes ORDER BY entry_id"))

    def other_project(self, store=True):
        root = self.git_root("quay-side")
        if store:
            return root, self.seed_project(root, "QS", 3)
        self.execute(self.common_db(), "INSERT INTO projects (id, root, prefix, name, project_key, created_at) "
                     "VALUES (3, ?, 'QS', 'quay-side', ?, ?)", (root, project_key(root), self.ago(60)))
        return root, self.project_db(root)

    def close_note(self, entry_id, state):
        self.execute(self.db, "UPDATE handoff_notes SET state = ?, closed_at = ? WHERE entry_id = ?",
                     (state, self.ago(0), entry_id))
        self.execute(self.db, "UPDATE entries SET status = 'archived' WHERE id = ?", (entry_id,))


class Write(Handoff):
    # ---- S7-H1 ------------------------------------------------------------------
    def test_s7h1_first_write_prints_created(self):
        got = self.full(self.talk())
        self.assertEqual((got["status"], got["id"], got["rev"]), ("created", "PR-D1", 1))
        self.assertIn("prompt", got)

    def test_s7h1_first_write_makes_the_entry_row(self):
        chat = self.talk()
        self.full(chat)
        row = self.entry_row(self.db, "PR-D1")
        keys = ("kind", "priority", "status", "hold", "trust", "origin", "why", "rev", "text")
        self.assertEqual([row[k] for k in keys], ["handoff", "important", "active", 0, "claude", "handoff", "", 1,
                                                  TITLE + ": " + NEXT])
        self.assertEqual((row["created_at"], row["changed_at"], row["changed_chain"]),
                         (self.ago(0), self.ago(0), self.chain(chat)))
        self.assertEqual(row["content_hash"], row_hash(row))

    def test_s7h1_first_write_makes_the_note_row(self):
        chat = self.talk()
        self.full(chat)
        note = self.note(self.db, "PR-D1")
        self.assertEqual([note[k] for k in FIELDS], [TITLE, DONE, NEXT, VERIFY, REFS])
        self.assertEqual((note["state"], note["author_chain"], note["closed_by_chain"], note["closed_at"]),
                         ("open", self.chain(chat), None, None))

    def test_s7h1_left_out_fields_are_stored_empty(self):
        self.write_note(self.talk())
        note = self.note(self.db, "PR-D1")
        self.assertEqual((note["verify"], note["refs"]), ("", ""))

    def test_s7h1_write_logs_one_line(self):
        self.full(self.talk())
        got = self.events("handoff_write")
        self.assertEqual([(e.get("id"), e.get("rev"), e.get("project")) for e in got], [("PR-D1", 1, "PR")])

    # ---- S7-H2, H3 --------------------------------------------------------------
    def dirty(self):
        raw = ["  %s\tone\ntwo  three  " % w for w in ("title", "done", "next", "verify", "refs")]
        got = self.write_note(self.talk(), title=raw[0], done=raw[1], nxt=raw[2], verify=raw[3], refs=raw[4])
        return got, ["%s one two three" % w for w in ("title", "done", "next", "verify", "refs")]

    def test_s7h2_each_field_is_stored_cleaned(self):
        got, want = self.dirty()
        note = self.note(self.db, got["id"])
        self.assertEqual([note[k] for k in FIELDS], want)

    def test_s7h2_prompt_prints_the_stored_text(self):
        got, want = self.dirty()
        lines = got["prompt"].split("\n")
        for head, value in zip(("Goal: ", "Done so far: ", "Next step: ", "Check with: ", "Refs: "), want):
            self.assertIn(head + value, lines)

    def check_cut(self, title, nxt):
        got = self.write_note(self.talk(), title=title, nxt=nxt)
        text = self.entry_row(self.db, got["id"])["text"]
        self.assertLessEqual(len(text.encode("utf-8")), 300)
        self.assertEqual(text, cut(title + ": " + nxt, 300))
        note = self.note(self.db, got["id"])
        self.assertEqual((note["title"], note["next_step"]), (title, nxt))

    def test_s7h3_long_entry_text_is_cut(self):
        self.check_cut(sized(80), sized(300))

    def test_s7h3_cut_ends_at_a_character_end(self):
        self.check_cut(sized(80), "\u00e9" * 150)

    # ---- S7-H4, H5 --------------------------------------------------------------
    def test_s7h4_second_write_updates_the_note(self):
        chat = self.talk()
        self.full(chat)
        before = self.entry_row(self.db, "PR-D1")
        new = ["Second title", "Second done", "Second next", "Second verify", "Second refs"]
        got = self.write_note(chat, title=new[0], done=new[1], nxt=new[2], verify=new[3], refs=new[4])
        self.assertEqual((got["status"], got["id"], got["rev"]), ("updated", "PR-D1", 2))
        row = self.entry_row(self.db, "PR-D1")
        self.assertEqual((row["text"], row["rev"], row["status"], row["changed_at"]),
                         (new[0] + ": " + new[2], 2, "active", self.ago(0)))
        self.assertNotEqual(row["content_hash"], before["content_hash"])
        self.assertEqual(row["content_hash"], row_hash(row))
        notes = self.rows(self.db, "SELECT * FROM handoff_notes")
        self.assertEqual([[n[k] for k in FIELDS] for n in notes], [new])

    def test_s7h4_write_with_equal_fields_makes_a_new_revision(self):
        chat = self.talk()
        self.full(chat)
        self.full(chat)
        before = self.entry_row(self.db, "PR-D1")
        self.assertEqual(self.full(chat)["rev"], 3)
        row = self.entry_row(self.db, "PR-D1")
        self.assertEqual((row["rev"], row["changed_at"], row["changed_chain"]), (3, self.ago(0), self.chain(chat)))
        self.assertNotEqual(row["content_hash"], before["content_hash"])

    def test_s7h5_another_chain_gets_its_own_note(self):
        a, b = self.talk(), self.talk()
        first, second = self.full(a), self.full(b)
        self.assertEqual((second["status"], second["rev"]), ("created", 1))
        self.assertNotEqual(second["id"], first["id"])

    def check_other_project(self, store):
        chat = self.talk()
        _, db = self.other_project(store)
        self.full(chat)
        before = self.tables()
        got = self.full(chat, project="QS")
        self.assertEqual((got["status"], got["id"]), ("created", "QS-D1"))
        self.assertIsNotNone(self.entry_row(db, "QS-D1"))
        self.assertEqual(self.tables(), before)

    def test_s7h5_write_for_another_project_makes_a_note_there(self):
        self.check_other_project(True)

    def test_s7h5_first_write_for_a_project_makes_its_store_file(self):
        self.check_other_project(False)

    def test_s7h5_write_after_a_closed_note_makes_a_new_one(self):
        chat = self.talk()
        first = self.full(chat)
        self.close_note(first["id"], "done")
        got = self.full(chat)
        self.assertEqual(got["status"], "created")
        self.assertNotEqual(got["id"], first["id"])


class Usage(Handoff):
    """S7-H6."""

    def check_usage(self, argv=None, word=None, **kw):
        chat = self.talk()
        code, _, err = self.cmd(chat, *(self.args(**kw) + (argv or [])))
        self.assertEqual(code, 2)
        if word:
            self.assertIn(word, err)
        self.assertEqual(self.tables(), ([], []))
        self.assertEqual(self.events("handoff_write"), [])

    def test_s7h6_title_of_81_bytes(self):
        self.check_usage(title=sized(81))

    def test_s7h6_empty_title(self):
        self.check_usage(title="")

    def test_s7h6_empty_next(self):
        self.check_usage(nxt="")

    def test_s7h6_next_of_301_bytes(self):
        self.check_usage(nxt=sized(301))

    def test_s7h6_done_of_601_bytes(self):
        self.check_usage(done=sized(601))

    def test_s7h6_verify_of_301_bytes(self):
        self.check_usage(verify=sized(301))

    def test_s7h6_refs_of_301_bytes(self):
        self.check_usage(refs=sized(301))

    def test_s7h6_no_title_option(self):
        self.check_usage(title=None)

    def test_s7h6_no_next_option(self):
        self.check_usage(nxt=None)

    def test_s7h6_unknown_option(self):
        self.check_usage(argv=["--colour", "blue"])

    def test_s7h6_unregistered_project_prefix(self):
        self.check_usage(project="ZZ", word="no_project")

    def test_s7h6_usage_error_comes_before_a_refusal(self):
        self.check_usage(title=sized(81), done="see [Plot Armor] here")

    def test_s7h6_no_session(self):
        code, _, err = self.pa(*self.args(), cwd=self.root)
        self.assertEqual(code, 2)
        self.assertIn("no_session", err)
        self.assertEqual(self.tables(), ([], []))

    def test_s7h6_chat_with_no_project(self):
        self.git_root("parent/one")
        self.git_root("parent/two")
        chat = self.chat(os.path.join(self.t, "roots", "parent"))
        self.say(chat, "look around")
        code, _, err = self.cmd(chat, *self.args())
        self.assertEqual(code, 2)
        self.assertIn("no_project", err)
        self.assertEqual(self.tables(), ([], []))

    def check_accepted(self, **kw):
        self.assertEqual(self.write_note(self.talk(), **kw)["status"], "created")

    def test_s7h6_title_of_80_bytes_is_accepted(self):
        self.check_accepted(title=sized(80))

    def test_s7h6_next_of_300_bytes_is_accepted(self):
        self.check_accepted(nxt=sized(300))

    def test_s7h6_done_of_600_bytes_is_accepted(self):
        self.check_accepted(done=sized(600))

    def test_s7h6_empty_done_is_accepted(self):
        self.check_accepted(done="")

    def test_s7h6_size_counts_the_cleaned_bytes(self):
        self.check_accepted(title="   " + sized(80) + "   ")


class Refused(Handoff):
    """S7-H7. A note exists before each refused write."""

    def check_refused(self, reason, key=None, **kw):
        chat = self.talk()
        self.full(chat)
        before = self.tables()
        code, got = self.cmd_json(chat, *self.args(**kw))
        self.assertEqual((code, got["status"], got["reason"]), (1, "refused", reason))
        self.assertEqual(self.tables(), before)
        if key:
            self.assertNotIn(key.encode("utf-8"), self.home_bytes())

    def test_s7h7_reserved_text_in_the_title(self):
        self.check_refused("reserved_text", title="about [pLOT aRMOR] notes")

    def test_s7h7_reserved_text_in_done(self):
        self.check_refused("reserved_text", done="saw Plot-Armor:Begin today")

    def test_s7h7_reserved_text_in_next(self):
        self.check_refused("reserved_text", nxt="answer the [Q:abc tag")

    def test_s7h7_reserved_text_in_verify(self):
        self.check_refused("reserved_text", verify="arrow --> here")

    def test_s7h7_reserved_text_in_refs(self):
        self.check_refused("reserved_text", refs="a <!-- comment")


def secret_test(kind, field):
    def test(self):
        text, key = fake_keys()[kind]
        self.check_refused("secret:" + kind, key=key, **{field: text})
    return test


for _kind in fake_keys():
    for _field, _name in (("done", "done"), ("nxt", "next"), ("verify", "verify"), ("refs", "refs")):
        setattr(Refused, "test_s7h7_secret_%s_in_%s" % (_kind, _name), secret_test(_kind, _field))
setattr(Refused, "test_s7h7_secret_aws_in_title", secret_test("aws", "title"))


class Prompt(Handoff):
    """S7-H8."""

    def lines(self, entry_id, name, done=DONE, verify=VERIFY, refs=REFS, title=TITLE, nxt=NEXT):
        out = ["Continue the work from Plot Armor handoff %s (project %s)." % (entry_id, name), "Goal: " + title]
        out += ["Done so far: " + done] if done else []
        out += ["Next step: " + nxt]
        out += ["Check with: " + verify] if verify else []
        out += ["Refs: " + refs] if refs else []
        out += ["First run: pa show " + entry_id,
                "When you finish the next step, run: pa handoff done " + entry_id]
        return "\n".join(out)

    def check_prompt(self, got, want):
        code, out, _ = self.pa("handoff", "prompt", got["id"])
        self.assertEqual((code, out), (0, want + "\n"))
        self.assertEqual(got["prompt"], want)

    def test_s7h8_prompt_with_each_field(self):
        self.check_prompt(self.full(self.talk()), self.lines("PR-D1", "pine-row"))

    def test_s7h8_empty_fields_leave_their_lines_out(self):
        got = self.write_note(self.talk(), done="")
        self.check_prompt(got, self.lines("PR-D1", "pine-row", done="", verify="", refs=""))

    def long_project(self):
        name = "n" * 45
        root, _ = self.project(name, "NN", 4)
        chat = self.chat(root)
        self.say(chat, "begin")
        return name, chat

    def test_s7h8_long_project_name_is_cut(self):
        name, chat = self.long_project()
        self.check_prompt(self.full(chat), self.lines("NN-D1", cut(name, 40)))

    def test_s7h8_prompt_of_full_fields_fits_1900_bytes(self):
        _, chat = self.long_project()
        got = self.write_note(chat, title=sized(80), done=sized(600), nxt=sized(300), verify=sized(300),
                              refs=sized(300))
        self.assertTrue(got["prompt"].startswith("Continue the work from Plot Armor handoff NN-D1 "))
        self.assertLessEqual(len(got["prompt"].encode("utf-8")), 1900)

    def test_s7h8_unknown_id_exits_2(self):
        self.full(self.talk())
        self.assertEqual(self.pa("handoff", "prompt", "PR-D99")[0], 2)


class Listing(Handoff):
    """S7-H9."""

    def line(self, got, title, age="0m", state="open"):
        return "- %s %s %s %s\n" % (got["id"], state, age, title)

    def listed(self, *extra):
        code, out, _ = self.pa("handoff", "list", "--project", "PR", *extra)
        self.assertEqual(code, 0)
        return out

    def two_notes(self):
        a, b = self.talk(), self.talk()
        self.other_project()
        one = self.full(a, title="first note")
        two = self.full(b, title=sized(80))
        self.full(a, title="note of the other project", project="QS")
        return a, self.line(two, sized(80)) + self.line(one, "first note")

    def test_s7h9_list_in_a_chat_shows_open_notes_newest_first(self):
        chat, want = self.two_notes()
        code, out, _ = self.cmd(chat, "handoff", "list")
        self.assertEqual((code, out), (0, want))

    def test_s7h9_list_with_a_project_and_no_session(self):
        _, want = self.two_notes()
        self.assertEqual(self.listed(), want)

    def test_s7h9_updated_note_comes_first(self):
        a, b = self.talk(), self.talk()
        one = self.full(a, title="first note")
        two = self.full(b, title="second note")
        self.full(a, title="first note again")
        self.assertEqual(self.listed(), self.line(one, "first note again") + self.line(two, "second note"))

    def test_s7h9_list_uses_the_project_of_the_cwd(self):
        got = self.full(self.talk())
        code, out, _ = self.pa("handoff", "list", cwd=self.root)
        self.assertEqual((code, out), (0, self.line(got, TITLE)))

    def test_s7h9_list_outside_each_project_exits_2(self):
        code, _, err = self.pa("handoff", "list")
        self.assertEqual(code, 2)
        self.assertIn("no_project", err)

    def test_s7h9_no_open_note_gives_no_output(self):
        got = self.full(self.talk())
        self.close_note(got["id"], "done")
        self.assertEqual(self.listed(), "")

    def check_all(self, state):
        got = self.full(self.talk())
        self.close_note(got["id"], state)
        self.assertEqual(self.listed("--all"), self.line(got, TITLE, state=state))

    def test_s7h9_all_shows_a_done_note(self):
        self.check_all("done")

    def test_s7h9_all_shows_a_withdrawn_note(self):
        self.check_all("withdrawn")


def age_test(age, seconds):
    def test(self):
        got = self.full(self.talk())
        self.clock += datetime.timedelta(seconds=seconds)
        self.assertEqual(self.listed(), self.line(got, TITLE, age=age))
    return test


for _age, _seconds in (("0m", 0), ("59m", 59 * 60), ("1h", 3600), ("23h", 23 * 3600), ("1d", 86400),
                       ("8d", 8 * 86400)):
    setattr(Listing, "test_s7h9_age_%s" % _age, age_test(_age, _seconds))


class ShowAndLog(Handoff):
    """S7-H10 and S7-H11."""

    def find(self, value, entry_id):
        """The first object of the JSON value whose id is entry_id."""
        items = value.values() if isinstance(value, dict) else value if isinstance(value, list) else []
        if isinstance(value, dict) and value.get("id") == entry_id:
            return value
        for item in items:
            got = self.find(item, entry_id)
            if got is not None:
                return got
        return None

    def test_s7h10_show_json_holds_the_note_fields(self):
        self.full(self.talk())
        code, out, _ = self.pa("show", "PR-D1", "--json")
        self.assertEqual(code, 0)
        got = self.find(json.loads(out), "PR-D1")
        self.assertIsNotNone(got)
        self.assertEqual([got.get(k) for k in FIELDS + ("state",)], [TITLE, DONE, NEXT, VERIFY, REFS, "open"])
        self.assertEqual((got.get("kind"), got.get("text")), ("handoff", TITLE + ": " + NEXT))

    def test_s7h10_show_text_prints_one_line_for_each_note_field(self):
        self.full(self.talk())
        code, out, _ = self.pa("show", "PR-D1")
        self.assertEqual(code, 0)
        lines = out.split("\n")
        for name, value in zip(FIELDS + ("state",), (TITLE, DONE, NEXT, VERIFY, REFS, "open")):
            self.assertIn("%s: %s" % (name, value), lines)

    def test_s7h10_show_json_of_a_task_has_no_note_field(self):
        self.entry(self.db, "PR-D5", "sweep the backlog", kind="task")
        code, out, _ = self.pa("show", "PR-D5", "--json")
        self.assertEqual(code, 0)
        got = self.find(json.loads(out), "PR-D5")
        self.assertIsNotNone(got)
        self.assertEqual([k for k in FIELDS + ("state",) if k in got], [])

    def check_log(self, writes):
        chat = self.talk()
        texts = []
        for n in range(writes):
            new = ["%s number %d for the log check" % (w, n) for w in ("heading", "history", "action", "proof", "pointer")]
            self.write_note(chat, title=new[0], done=new[1], nxt=new[2], verify=new[3], refs=new[4])
            texts += new
        self.assertEqual(len(self.events("handoff_write")), writes)
        log = self.read(os.path.join(self.home, "logs", "events.jsonl"))
        for text in texts:
            self.assertNotIn(text.encode("utf-8"), log)

    def test_s7h11_first_write_logs_no_field_text(self):
        self.check_log(1)

    def test_s7h11_update_logs_no_field_text(self):
        self.check_log(2)


class Delivery(Handoff):
    """S7-H12 to S7-H14."""

    def line(self, chat, entry_id, age="0m", title=TITLE, nxt=NEXT, verify=VERIFY, refs=REFS):
        out = "- %s [handoff by Claude, not owner-confirmed] from chat %s (%s): %s. Next: %s." % (
            entry_id, self.chain(chat)[:8], age, title, nxt)
        out += " Check: %s." % verify if verify else ""
        out += " Refs: %s." % refs if refs else ""
        return out + " When done: pa handoff done " + entry_id

    def pair(self):
        """Chat A with one prompt hook, and chat B with a start block."""
        a, b = self.talk(), self.chat(self.root)
        self.start(b)
        return a, b

    def last(self, chat):
        return self.say(chat, "go on").split("\n")[-1]

    def test_s7h12_other_chat_gets_the_line(self):
        a, b = self.pair()
        self.full(a)
        self.assertEqual(self.last(b), self.line(a, "PR-D1"))

    def test_s7h12_empty_verify_and_refs_are_left_out(self):
        a, b = self.pair()
        self.write_note(a)
        self.assertEqual(self.last(b), self.line(a, "PR-D1", verify="", refs=""))

    def test_s7h12_long_fields_are_cut(self):
        a, b = self.pair()
        title, nxt, verify, refs = sized(80), sized(300), sized(300), sized(300)
        self.write_note(a, title=title, nxt=nxt, verify=verify, refs=refs)
        self.assertEqual(self.last(b), self.line(a, "PR-D1", title=cut(title, 60), nxt=cut(nxt, 140),
                                                 verify=cut(verify, 50), refs=cut(refs, 50)))

    def test_s7h12_second_prompt_prints_nothing(self):
        a, b = self.pair()
        self.full(a)
        self.assertNotEqual(self.say(b, "go on"), "")
        self.assertEqual(self.say(b, "go on again"), "")

    def test_s7h12_new_revision_is_printed_once_more(self):
        a, b = self.pair()
        self.full(a)
        self.say(b, "go on")
        self.full(a, nxt="Write the release note")
        self.assertEqual(self.last(b), self.line(a, "PR-D1", nxt="Write the release note"))
        self.assertEqual(self.say(b, "go on again"), "")

    def test_s7h12_author_chat_gets_no_line(self):
        a = self.talk()
        self.full(a)
        self.assertNotIn("[handoff by Claude", self.say(a, "go on"))

    def test_s7h13_new_chat_has_the_line_in_its_start_block(self):
        a = self.talk()
        self.full(a)
        block = self.start(self.chat(self.root))
        self.assertEqual(block_section(block, NOTE_HEAD), [self.line(a, "PR-D1")])

    def test_s7h13_author_start_block_has_no_section(self):
        a = self.talk()
        self.full(a)
        block = self.start(a)
        self.assertNotEqual(block, "")
        self.assertNotIn(NOTE_HEAD, block.split("\n"))

    def later(self, **delta):
        a = self.talk()
        self.full(a)
        self.clock += datetime.timedelta(**delta)
        return a, block_section(self.start(self.chat(self.root)), NOTE_HEAD)

    def test_s7h13_note_of_6_days_23_hours_is_shown_in_full(self):
        a, got = self.later(days=6, hours=23)
        self.assertEqual(got, [self.line(a, "PR-D1", age="6d")])

    def test_s7h13_note_of_8_days_is_only_counted(self):
        _, got = self.later(days=8)
        self.assertEqual(got, ["- 1 more handoff notes (pa handoff list)"])

    def for_q(self):
        a, b = self.pair()
        root, _ = self.other_project()
        got = self.full(a, project="QS")
        return a, b, root, got["id"]

    def test_s7h14_note_of_another_project_is_in_no_start_block_of_p(self):
        _, _, _, entry_id = self.for_q()
        block = self.start(self.chat(self.root))
        self.assertNotEqual(block, "")
        self.assertNotIn(entry_id, block)

    def test_s7h14_note_of_another_project_is_in_no_prompt_block_of_p(self):
        _, b, _, entry_id = self.for_q()
        self.assertNotIn(entry_id, self.say(b, "go on"))

    def test_s7h14_new_chat_of_the_other_project_gets_the_note(self):
        a, _, root, entry_id = self.for_q()
        block = self.start(self.chat(root))
        self.assertEqual(block_section(block, NOTE_HEAD), [self.line(a, entry_id)])


del Handoff

if __name__ == "__main__":
    unittest.main()
