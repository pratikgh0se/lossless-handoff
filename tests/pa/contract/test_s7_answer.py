import json
import unittest

from pa_helper import Case, Chat, execute, query

CRIT = "you must run the linter before merging"
CRIT_TEXT = "run the linter before merging"
ALL_SAID = "use conventional commit subjects everywhere"
BOTH_SAID = "always sign release tags with gpg"
TABS = "use tabs for indentation in makefiles"
NO_TABS = "avoid tabs for indentation in makefiles"
FLAG1 = ("handle that housekeeping item", "rotate nginx access logs weekly")
FLAG2 = ("sort out our infrastructure drift", "pin terraform provider versions")


class Base(Case):
    def chat(self, name="lossless-handoff", **kw):
        return Chat(self, self.repo(name), **kw)

    # ---- questions -------------------------------------------------------
    def save_q(self, chat, said, text=None, extra=()):
        chat.say(said)
        got = chat.saved("rule", text or said, quote=said, why="keeps things tidy", extra=extra)
        self.assertIsNotNone(got["ask"])
        return got

    def critical(self, chat):
        return self.save_q(chat, CRIT, CRIT_TEXT)

    def flag(self, chat, pair=FLAG1):
        return self.save_q(chat, *pair)

    def all_q(self, chat):
        return self.save_q(chat, ALL_SAID, extra=["--scope", "all"])

    def both_q(self, chat):
        return self.save_q(chat, BOTH_SAID, extra=["--scope", "all"])

    # ---- showing ---------------------------------------------------------
    def tool_input(self, chat, got):
        r = self.run_pa("ask", got["ask"]["question_id"], now=chat.now)
        self.assertEqual(r.rc, 0)
        return r.json

    def pop(self, chat, got, answer, change=None):
        tool_input = self.tool_input(chat, got)
        if change:
            change(tool_input["questions"][0])
        tuid = chat.popup(tool_input, [answer])
        return "popup:%s:0" % tuid

    def shown_as_text(self, chat, got):
        chat.assistant("Please decide: " + got["ask"]["text"])

    def typed(self, chat, words):
        return "prompt:" + chat.say(words)

    # ---- rows ------------------------------------------------------------
    def row(self, table, key, value):
        rows = [r for r in self.all_rows(table) if r[key] == value]
        self.assertEqual(len(rows), 1)
        return rows[0]

    def entry_row(self, eid):
        return self.row("entries", "id", eid)

    def question_row(self, got):
        return self.row("questions", "id", got["ask"]["question_id"])

    def consumed(self):
        return query(self.common, "SELECT * FROM consumed")

    # ---- assertions ------------------------------------------------------
    def applied(self, r, got, source, transition=("proposed", "active"), next_none=True):
        self.assertEqual(r.rc, 0)
        out = r.json
        self.assertEqual(out["status"], "applied")
        self.assertEqual(out["question_id"], got["ask"]["question_id"])
        self.assertEqual(out["entry_id"], got["id"])
        self.assertEqual(out["transition"], list(transition))
        if next_none:
            self.assertIsNone(out["next_ask"])
        q = self.question_row(got)
        self.assertEqual(q["status"], "answered")
        self.assertTrue(q["answer"])
        self.assertTrue(q["answer_source"])
        self.assertTrue(q["answered_at"])
        mine = [c for c in self.consumed() if c["source_id"] == source]
        self.assertEqual([(c["command"], c["target"], c["state"]) for c in mine],
                         [("answer", "*", "done")])
        if not got["id"].startswith("ALL-"):
            claims = [a["claim"] for a in
                      query(self.db(got["id"].split("-")[0]), "SELECT * FROM applied")]
            self.assertIn(mine[0]["claim"], claims)
        self.assertIn(got["ask"]["question_id"],
                      [e.get("question_id") for e in self.events("answer")])
        self.assertEqual(self.entry_row(got["id"])["status"], transition[1])
        return out

    def refused(self, chat, target, choice, quote, reason):
        before = self.snapshot()
        r = chat.answer(target, choice, quote)
        self.assertEqual(r.rc, 1)
        out = r.json
        self.assertEqual(out["status"], "refused")
        self.assertEqual(out["reason"], reason)
        self.assertEqual(self.snapshot(), before)


class Order(Base):
    def test_s7a_question_closed(self):
        chat = self.chat()
        got = self.flag(chat)
        source = self.pop(chat, got, "Save")
        self.applied(chat.answer(got["ask"]["question_id"], "Save", "Save"), got, source)
        self.refused(chat, got["ask"]["question_id"], "Save", "Save", "question_closed")

    def test_s7a_closed_is_checked_first(self):
        chat = self.chat()
        got = self.flag(chat)
        execute(self.db("LH"), "UPDATE questions SET status='moot' WHERE id=?",
                (got["ask"]["question_id"],))
        self.refused(chat, got["ask"]["question_id"], "Save", "never typed words", "question_closed")

    def test_s7a_wrong_chain(self):
        first = self.chat()
        got = self.flag(first)
        other = Chat(self, first.root, start=first.now)
        other.say("yes")
        self.refused(other, got["ask"]["question_id"], "Save", "yes", "wrong_chain")

    def test_s7a_dead_chain_question_can_be_answered(self):
        first = self.chat()
        got = self.flag(first)
        other = Chat(self, first.root, start=first.now)
        other.tick(25 * 3600)
        other.say("hello again")
        source = self.pop(other, got, "Save")
        self.applied(other.answer(got["ask"]["question_id"], "Save", "Save"), got, source)

    def test_s7a_quote_not_found(self):
        chat = self.chat()
        got = self.flag(chat)
        self.shown_as_text(chat, got)
        self.refused(chat, got["ask"]["question_id"], "Save", "never typed words", "quote_not_found")

    def test_s7a_quote_used(self):
        chat = self.chat()
        one = self.flag(chat, FLAG1)
        two = self.flag(chat, FLAG2)
        source = self.pop(chat, one, "Save")
        self.applied(chat.answer(one["ask"]["question_id"], "Save", "Save"), one, source)
        self.refused(chat, two["ask"]["question_id"], "Save", "Save", "quote_used")

    def test_s7a_never_shown(self):
        chat = self.chat()
        got = self.flag(chat)
        self.typed(chat, "yes")
        self.refused(chat, got["ask"]["question_id"], "Save", "yes", "question_not_shown")

    def test_s7a_critical_never_shown(self):
        chat = self.chat()
        got = self.critical(chat)
        self.typed(chat, "yes, run 17 more iterations")
        self.refused(chat, got["ask"]["question_id"], "Save as critical", "yes, run 17",
                     "question_not_shown")

    def test_s7a_tag_without_entry_text_is_not_shown(self):
        chat = self.chat()
        got = self.flag(chat)
        chat.assistant("Continue with the refactor? [q:%s]" % got["ask"]["tag"])
        self.typed(chat, "yes")
        self.refused(chat, got["ask"]["question_id"], "Save", "yes", "question_not_shown")

    def test_s7a_shown_after_the_input(self):
        chat = self.chat()
        got = self.flag(chat)
        self.typed(chat, "yes")
        self.shown_as_text(chat, got)
        self.refused(chat, got["ask"]["question_id"], "Save", "yes", "question_not_shown")

    def two_shown(self, chat):
        one = self.flag(chat, FLAG1)
        two = self.flag(chat, FLAG2)
        self.shown_as_text(chat, one)
        self.shown_as_text(chat, two)
        return one

    def test_s7a_newer_question_unbinds_typed_answer(self):
        chat = self.chat()
        one = self.two_shown(chat)
        self.typed(chat, "yes")
        self.refused(chat, one["ask"]["question_id"], "Save", "yes", "answer_not_bound")

    def test_s7a_typed_tag_does_not_bind(self):
        chat = self.chat()
        one = self.two_shown(chat)
        words = "yes [q:%s]" % one["ask"]["tag"]
        self.typed(chat, words)
        self.refused(chat, one["ask"]["question_id"], "Save", words, "answer_not_bound")

    def test_s7a_wrong_prefix_does_not_bind(self):
        chat = self.chat()
        one = self.two_shown(chat)
        words = "yes for CC-D%s" % one["id"].split("-D")[1]
        self.typed(chat, words)
        self.refused(chat, one["ask"]["question_id"], "Save", words, "answer_not_bound")

    def named(self, form):
        chat = self.chat()
        one = self.two_shown(chat)
        words = form % {"id": one["id"], "n": one["id"].split("-D")[1]}
        source = self.typed(chat, words)
        self.applied(chat.answer(one["ask"]["question_id"], "Save", words), one, source)

    def test_s7a_full_id_binds(self):
        self.named("yes for %(id)s")

    def test_s7a_short_id_binds(self):
        self.named("yes for d%(n)s")

    def test_s7a_number_after_phrase_binds(self):
        self.named("yes %(n)s")

    def other_answer(self, make, words, choice, reason):
        chat = self.chat()
        got = make(chat)
        self.pop(chat, got, words)
        self.refused(chat, got["ask"]["question_id"], choice, words, reason)

    def test_s7a_ambiguous_show_me(self):
        self.other_answer(self.flag, "show me the rule first", "Save", "ambiguous_owner_words")

    def test_s7a_ambiguous_link_sent(self):
        self.other_answer(self.flag, "see the link I sent", "Save", "ambiguous_owner_words")

    def test_s7a_ambiguous_token_is_not_ok(self):
        self.other_answer(self.flag, "check the token", "Save", "ambiguous_owner_words")

    def test_s7a_ambiguous_negation_left_over(self):
        self.other_answer(self.flag, "yes but never on fridays", "Save", "ambiguous_owner_words")

    def test_s7a_ambiguous_on_combined_question(self):
        self.other_answer(self.both_q, "is this really critical?", "All projects, important",
                          "ambiguous_owner_words")

    def test_s7a_mismatch_of_label(self):
        self.other_answer(self.flag, "Do not save", "Save", "answer_mismatch")

    def test_s7a_mismatch_of_free_text(self):
        chat = self.chat()
        got = self.critical(chat)
        self.pop(chat, got, "no, do not save that")
        self.refused(chat, got["ask"]["question_id"], "Save as critical", "save that",
                     "answer_mismatch")

    def test_s7a_no_session(self):
        chat = self.chat()
        got = self.flag(chat)
        self.pop(chat, got, "Save")
        r = chat.answer(got["ask"]["question_id"], "Save", "Save", sid=None)
        self.assertEqual(r.rc, 2)
        self.assertIn("no_session", r.both)
        self.assertEqual(self.question_row(got)["status"], "pending")

    def test_s7a_session_not_live(self):
        chat = self.chat()
        got = self.flag(chat)
        self.pop(chat, got, "Save")
        chat.tick(25 * 3600)
        self.refused(chat, got["ask"]["question_id"], "Save", "Save", "session_not_live")


class Strict(Base):
    def test_s7b_typed_yes_on_strict_critical(self):
        chat = self.chat()
        got = self.critical(chat)
        self.shown_as_text(chat, got)
        self.typed(chat, "yes")
        self.refused(chat, got["ask"]["question_id"], "Save as critical", "yes",
                     "question_not_shown")

    def test_s7b_typed_yes_on_strict_all(self):
        chat = self.chat()
        got = self.all_q(chat)
        self.shown_as_text(chat, got)
        self.typed(chat, "yes")
        self.refused(chat, got["ask"]["question_id"], "Save for all projects", "yes",
                     "question_not_shown")

    def test_s7b_popup_with_shortened_text(self):
        chat = self.chat()
        got = self.critical(chat)

        def shorten(q):
            q["question"] = q["question"].replace("keeps things tidy", "tidy")

        self.pop(chat, got, "Save as critical", change=shorten)
        self.refused(chat, got["ask"]["question_id"], "Save as critical", "Save as critical",
                     "question_not_shown")

    def test_s7b_popup_with_other_options(self):
        chat = self.chat()
        got = self.all_q(chat)

        def drop(q):
            q["options"] = [o for o in q["options"] if o["label"] != "Only this project"]

        self.pop(chat, got, "Save for all projects", change=drop)
        self.refused(chat, got["ask"]["question_id"], "Save for all projects",
                     "Save for all projects", "question_not_shown")


class Effects(Base):
    def test_s7c_save_as_important(self):
        chat = self.chat()
        got = self.critical(chat)
        source = self.pop(chat, got, "Save as important")
        self.applied(chat.answer(got["ask"]["question_id"], "Save as important",
                                 "Save as important"), got, source)
        self.assertEqual(self.entry_row(got["id"])["priority"], "important")

    def test_s7c_important_typed_after_chat_text(self):
        chat = self.chat()
        got = self.critical(chat)
        self.shown_as_text(chat, got)
        source = self.typed(chat, "important")
        self.applied(chat.answer(got["ask"]["question_id"], "Save as important", "important"),
                     got, source)

    def test_s7c_do_not_save(self):
        chat = self.chat()
        got = self.critical(chat)
        source = self.pop(chat, got, "Do not save")
        self.applied(chat.answer(got["ask"]["question_id"], "Do not save", "Do not save"),
                     got, source, ("proposed", "rejected"))

    def test_s7c_flag_save_from_chat_text(self):
        chat = self.chat()
        got = self.flag(chat)
        self.shown_as_text(chat, got)
        source = self.typed(chat, "yes")
        self.applied(chat.answer(got["ask"]["question_id"], "Save", "yes"), got, source)
        e = self.entry_row(got["id"])
        self.assertEqual(e["trust"], "owner")
        src = [s for s in self.all_rows("sources") if s["source_id"] == source]
        self.assertEqual([(s["entry_id"], s["verified"], s["source_kind"]) for s in src],
                         [(got["id"], 1, "typed")])

    def by_target(self, pick):
        chat = self.chat()
        got = self.flag(chat)
        source = self.pop(chat, got, "Save")
        self.applied(chat.answer(pick(got), "Save", "Save"), got, source)

    def test_s7c_answer_by_tag(self):
        self.by_target(lambda got: got["ask"]["tag"])

    def test_s7c_answer_by_entry_id(self):
        self.by_target(lambda got: got["id"])

    def free_text(self, words, choice, after):
        chat = self.chat()
        got = self.flag(chat)
        source = self.pop(chat, got, words)
        self.applied(chat.answer(got["ask"]["question_id"], choice, words), got, source,
                     ("proposed", after))

    def test_s7c_other_yes_applies_flag(self):
        self.free_text("yes", "Save", "active")

    def test_s7c_other_label_typed_alone(self):
        self.free_text("do not save", "Do not save", "rejected")

    def conflict(self, chat, old_status="active"):
        chat.say(TABS)
        one = chat.saved("rule", TABS, quote=TABS)
        if old_status == "active":
            execute(self.db("LH"), "UPDATE entries SET status='active' WHERE id=?", (one["id"],))
        two = self.save_q(chat, NO_TABS)
        self.assertEqual(two["status"], "conflict")
        return one, two

    def conflict_row(self, two):
        return self.row("conflicts", "id", two["conflict"]["id"])

    def settle(self, choice, old_status="active"):
        chat = self.chat()
        one, two = self.conflict(chat, old_status)
        source = self.pop(chat, two, choice)
        r = chat.answer(two["ask"]["question_id"], choice, choice)
        self.applied(r, two, source,
                     ("proposed", "rejected" if choice == "Keep old" else "active"))
        c = self.conflict_row(two)
        self.assertTrue(c["closed_at"])
        self.assertTrue(c["close_source"])
        return one, two, c

    def replaces_links(self):
        return [(l["from_id"], l["to_id"]) for l in self.all_rows("links") if l["type"] == "replaces"]

    def test_s7c_conflict_use_new(self):
        one, two, c = self.settle("Use new")
        self.assertEqual(c["status"], "use_new")
        self.assertEqual(self.entry_row(one["id"])["status"], "archived")
        self.assertEqual(self.replaces_links(), [(two["id"], one["id"])])

    def test_s7c_conflict_use_new_rejects_proposed_old(self):
        one, two, c = self.settle("Use new", old_status="proposed")
        self.assertEqual(self.entry_row(one["id"])["status"], "rejected")

    def test_s7c_conflict_keep_old(self):
        one, two, c = self.settle("Keep old")
        self.assertEqual(c["status"], "keep_old")
        self.assertEqual(self.entry_row(one["id"])["status"], "active")

    def test_s7c_conflict_keep_both(self):
        one, two, c = self.settle("Keep both")
        self.assertEqual(c["status"], "keep_both")
        self.assertEqual(self.entry_row(one["id"])["status"], "active")
        self.assertEqual(self.replaces_links(), [])

    def test_s7c_answer_by_conflict_id(self):
        chat = self.chat()
        one, two = self.conflict(chat)
        source = self.pop(chat, two, "Keep both")
        self.applied(chat.answer(two["conflict"]["id"], "Keep both", "Keep both"), two, source)

    def test_s7c_next_question_after_conflict(self):
        chat = self.chat()
        chat.say(TABS)
        chat.saved("rule", TABS, quote=TABS)
        said = "handle that housekeeping item"
        chat.say(said)
        two = chat.saved("rule", NO_TABS, quote=said)
        self.assertEqual(two["status"], "conflict")
        self.pop(chat, two, "Use new")
        r = chat.answer(two["ask"]["question_id"], "Use new", "Use new")
        self.assertEqual(r.rc, 0)
        out = r.json
        self.assertEqual(out["transition"], ["proposed", "proposed"])
        nxt = out["next_ask"]
        self.assertIsNotNone(nxt)
        self.assertEqual(nxt["reasons"], ["flag"])
        self.assertEqual(nxt["options"], ["Save", "Do not save"])
        pending = [q["id"] for q in self.all_rows("questions")
                   if q["status"] == "pending" and q["entry_id"] == two["id"]]
        self.assertEqual(pending, [nxt["question_id"]])

    def test_s7c_save_for_all_by_popup(self):
        chat = self.chat()
        got = self.all_q(chat)
        source = self.pop(chat, got, "Save for all projects")
        self.applied(chat.answer(got["ask"]["question_id"], "Save for all projects",
                                 "Save for all projects"), got, source)
        self.assertEqual([e["id"] for e in query(self.common, "SELECT * FROM entries")], [got["id"]])


class Levels(Base):
    def test_s7d_only_this_project_is_applied(self):
        chat = self.chat()
        got = self.all_q(chat)
        self.pop(chat, got, "Only this project")
        r = chat.answer(got["ask"]["question_id"], "Only this project", "Only this project")
        self.assertEqual(r.rc, 0)
        self.assertEqual(r.json["status"], "applied")
        self.assertEqual(self.question_row(got)["status"], "answered")
        moved = query(self.db("LH"), "SELECT * FROM entries")
        self.assertEqual([(e["id"], e["status"], e["text"]) for e in moved],
                         [("LH-D1", "active", ALL_SAID)])
        old = self.entry_row(got["id"])
        self.assertEqual((old["status"], old["moved_to"]), ("archived", "LH-D1"))

    def critical_in_place(self, make, label):
        chat = self.chat()
        got = make(chat)
        source = self.pop(chat, got, label)
        self.applied(chat.answer(got["ask"]["question_id"], label, label), got, source)
        row = self.entry_row(got["id"])
        self.assertEqual((row["status"], row["priority"]), ("active", "critical"))

    def test_s7e_save_as_critical_is_applied(self):
        self.critical_in_place(self.critical, "Save as critical")

    def test_s7e_all_projects_critical_is_applied(self):
        self.critical_in_place(self.both_q, "All projects, critical")

    def test_s7e_only_this_project_critical_is_applied(self):
        chat = self.chat()
        got = self.both_q(chat)
        label = "Only this project, critical"
        self.pop(chat, got, label)
        r = chat.answer(got["ask"]["question_id"], label, label)
        self.assertEqual((r.rc, r.json["status"], r.json["transition"]), (0, "applied", ["proposed", "active"]))
        self.assertEqual(self.question_row(got)["status"], "answered")
        moved = query(self.db("LH"), "SELECT * FROM entries")
        self.assertEqual([(e["id"], e["status"], e["priority"], e["text"]) for e in moved],
                         [("LH-D1", "active", "critical", BOTH_SAID)])
        old = self.entry_row(got["id"])
        self.assertEqual((old["status"], old["moved_to"]), ("archived", "LH-D1"))


if __name__ == "__main__":
    unittest.main()
