import os
import unittest

from pa_helper import (COLUMNS, Case, Chat, NOW, content_tokens, insert, mode_of, ms, query, sha256, shift)

BASE = "use postgres for the billing database"
SECOND = "prefer squash merges on release branches"


def token():
    return "gh" + "p_" + "Q7wE9rT2yU4iO6pA8sD1fG3h"


class Saving(Case):
    def chat(self, name="lossless-handoff", **kw):
        return Chat(self, self.repo(name), **kw)

    def rows(self, eid_prefix, table="entries"):
        return query(self.db(eid_prefix), "SELECT * FROM %s" % table)

    def no_entries(self):
        self.assertEqual(self.all_rows("entries"), [])

    def refused(self, r, reason):
        self.assertEqual(r.rc, 1)
        got = r.json
        self.assertEqual(got["status"], "refused")
        self.assertEqual(got["reason"], reason)
        self.assertIsNone(got["id"])
        self.assertEqual(got["delivered"], "never")
        self.no_entries()

    # ---- S5-A ------------------------------------------------------------
    def test_s5a_no_session_env(self):
        chat = self.chat()
        chat.say(BASE)
        r = chat.save("rule", BASE, quote=BASE, sid=None)
        self.assertEqual(r.rc, 2)
        self.assertIn("no_session", r.both)
        self.no_entries()

    def test_s5a_unknown_session(self):
        chat = self.chat()
        chat.say(BASE)
        self.refused(chat.save("rule", BASE, quote=BASE, sid="not-a-session"), "session_not_live")

    def test_s5a_stale_session(self):
        chat = self.chat()
        chat.say(BASE)
        chat.tick(24 * 3600 + 60)
        self.refused(chat.save("rule", BASE, quote=BASE), "session_not_live")

    def test_s5a_session_under_a_day_is_live(self):
        chat = self.chat()
        chat.say(BASE)
        chat.tick(24 * 3600 - 60)
        self.assertEqual(chat.save("task", BASE, why=None).rc, 0)

    # ---- S5-B ------------------------------------------------------------
    def test_s5b_quote_from_typed_input(self):
        chat = self.chat()
        pid = chat.say(BASE)
        got = chat.saved("rule", BASE, quote=BASE)
        self.assertEqual(got["status"], "proposed")
        v = got["verifier"]
        self.assertIs(v["quote_found"], True)
        self.assertEqual(v["source_id"], "prompt:" + pid)
        self.assertEqual(v["source_kind"], "typed")
        rows = query(self.common, "SELECT confirmed FROM owner_inputs WHERE source_id=?",
                     ("prompt:" + pid,))
        self.assertEqual([r["confirmed"] for r in rows], [1])

    def test_s5b_scan_finds_missed_message_with_prompt_id(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        pid = chat.say(BASE, hook=False)
        got = chat.saved("rule", BASE, quote=BASE)
        self.assertEqual(got["status"], "proposed")
        self.assertEqual(got["verifier"]["source_id"], "prompt:" + pid)

    def test_s5b_scan_finds_missed_message_without_prompt_id(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        chat.tick()
        rid = chat.typed_record(BASE)
        got = chat.saved("rule", BASE, quote=BASE)
        self.assertEqual(got["status"], "proposed")
        self.assertEqual(got["verifier"]["source_id"], "tx:" + rid)

    def test_s5b_quote_only_in_assistant_text(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        chat.assistant("I suggest we " + BASE)
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")

    def test_s5b_quote_only_in_popup_question(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        chat.popup({"questions": [{"question": "Shall we " + BASE + "?", "header": "Db",
                                   "multiSelect": False,
                                   "options": [{"label": "Yes", "description": ""},
                                               {"label": "No", "description": ""}]}]}, ["Yes"])
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")

    def test_s5b_quote_only_in_subagent_file(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        chat.tick()
        sub = os.path.join(chat.slug_dir, chat.sid, "subagents", "agent-abc.jsonl")
        chat.typed_record(BASE, prompt_id="sub-1", path=sub)
        self.refused(chat.save("decision", BASE, quote=BASE), "quote_not_found")

    def test_s5b_quote_in_no_record(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")

    def paste_message(self):
        return BASE + "\n" + "\n".join("log line %d" % i for i in range(40))

    def test_s5b_rule_quote_only_in_paste(self):
        chat = self.chat()
        chat.say(self.paste_message())
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_in_paste")

    def test_s5b_dead_end_quote_only_in_paste_has_tool_trust(self):
        chat = self.chat()
        chat.say(self.paste_message())
        got = chat.saved("dead_end", BASE, quote=BASE, why=None)
        self.assertEqual(got["status"], "proposed")
        self.assertEqual(self.rows("LH")[0]["trust"], "tool")

    def test_s5b_task_with_unmatched_quote_has_claude_trust(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        got = chat.saved("task", BASE, quote="words nobody typed", why=None)
        self.assertEqual(got["status"], "proposed")
        self.assertEqual(self.rows("LH")[0]["trust"], "claude")
        src = self.rows("LH", "sources")
        self.assertEqual([(s["source_kind"], s["verified"]) for s in src], [("claude", 0)])

    def test_s5b_quote_match_ignores_case_and_end_marks(self):
        chat = self.chat()
        chat.say("Use Postgres for the billing database.")
        got = chat.saved("rule", BASE, quote="USE POSTGRES for  the billing database!")
        self.assertEqual(got["status"], "proposed")
        self.assertIs(got["verifier"]["quote_found"], True)

    def test_s5b_quote_from_another_chat(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        other = Chat(self, chat.root)
        other.say(BASE)
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")

    def test_s5b_quote_older_than_seven_days(self):
        chat = self.chat()
        chat.say(BASE)
        chat.say("back again after the break", seconds=8 * 24 * 3600)
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")

    # ---- S5-C ------------------------------------------------------------
    def test_s5c_row_without_human_origin_is_revoked(self):
        chat = self.chat()
        pid = chat.say(BASE, origin=False)
        self.assertEqual(len(query(self.common, "SELECT * FROM owner_inputs WHERE source_id=?",
                                   ("prompt:" + pid,))), 1)
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")
        self.assertEqual(query(self.common, "SELECT * FROM owner_inputs WHERE source_id=?",
                               ("prompt:" + pid,)), [])
        self.assertTrue(self.events("owner_input_revoked"))

    def test_s5c_headless_session_has_no_owner_input(self):
        chat = self.chat(entry="sdk-cli")
        chat.say(BASE, origin=False)
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")

    def test_s5c_row_without_record_is_revoked_after_a_day(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        chat.tick()
        pid = chat.prompt(BASE)
        chat.say("back the next day", seconds=25 * 3600)
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")
        self.assertEqual(query(self.common, "SELECT * FROM owner_inputs WHERE source_id=?",
                               ("prompt:" + pid,)), [])
        self.assertTrue(self.events("owner_input_revoked"))

    def test_s5b_lookup_reads_at_most_200_rows(self):
        chat = self.chat()
        chat.say("hello, starting the work")

        def seed(source_id, words, offset):
            insert(self.common, "owner_inputs", source_id=source_id, sid=chat.sid, chain=chat.sid,
                   kind="typed", words=words, question="", labels="", paste_suspect=0,
                   text_sha=sha256(words), ts=ms(shift(offset, chat.now)), confirmed=1)

        seed("tx:oldest", BASE, 1)
        for i in range(200):
            seed("tx:filler%d" % i, "filler line %d" % i, 2 + i)
        chat.tick(600)
        self.refused(chat.save("rule", BASE, quote=BASE), "quote_not_found")

    # ---- S5-D ------------------------------------------------------------
    def test_s5d_good_save_output(self):
        chat = self.chat()
        chat.say(BASE)
        got = chat.saved("rule", BASE, quote=BASE)
        for k, v in (("status", "proposed"), ("id", "LH-D1"), ("kind", "rule"), ("file", "LH"),
                     ("priority", "important"), ("hold", 0), ("delivered", "now"), ("reason", None)):
            self.assertIn(k, got)
            self.assertEqual(got[k], v)

    def test_s5d_numbers_grow(self):
        chat = self.chat()
        chat.say(BASE)
        first = chat.saved("rule", BASE, quote=BASE)
        chat.say(SECOND)
        second = chat.saved("decision", SECOND, quote=SECOND)
        self.assertEqual((first["id"], second["id"]), ("LH-D1", "LH-D2"))
        self.assertEqual(second["priority"], "important")

    def test_s5d_project_file_and_rows(self):
        chat = self.chat()
        pid = chat.say(BASE)
        chat.saved("rule", BASE, quote=BASE, why="billing needs transactions")
        path = self.db("LH")
        self.assertEqual(mode_of(path), 0o600)
        self.assertEqual(self.version(path), self.version())
        project = query(self.common, "SELECT * FROM projects WHERE prefix='LH'")[0]
        meta = {r["k"]: r["v"] for r in query(path, "SELECT * FROM meta")}
        self.assertEqual(meta.get("project_id"), str(project["id"]))
        self.assertEqual(meta.get("prefix"), "LH")
        self.assertEqual(meta.get("project_key"), project["project_key"])
        rows = self.rows("LH")
        self.assertEqual(len(rows), 1)
        e = rows[0]
        for k, v in (("id", "LH-D1"), ("num", 1), ("project_id", project["id"]), ("kind", "rule"),
                     ("text", BASE), ("why", "billing needs transactions"), ("status", "proposed"),
                     ("trust", "owner"), ("origin", "pa_save"), ("neg", 0), ("hold", 0),
                     ("priority", "important")):
            self.assertEqual(e[k], v)
        self.assertEqual(e["tokens"], " ".join(sorted(content_tokens(BASE))))
        src = self.rows("LH", "sources")
        self.assertEqual(len(src), 1)
        self.assertEqual(src[0]["entry_id"], "LH-D1")
        self.assertEqual(src[0]["verified"], 1)
        self.assertEqual(src[0]["quote"], BASE)
        self.assertEqual(src[0]["source_id"], "prompt:" + pid)
        self.assertEqual(src[0]["source_kind"], "typed")
        self.assertEqual(query(self.common, "SELECT * FROM entries"), [])

    def test_s5d_content_hash(self):
        chat = self.chat()
        chat.say(BASE)
        chat.saved("rule", BASE, quote=BASE, why="billing")
        e = self.rows("LH")[0]
        want = sha256("|".join(str(e[k]) for k in
                               ("kind", "text", "why", "priority", "status", "hold", "rev")))
        self.assertEqual(e["content_hash"], want)

    def test_s5d_negative_text_sets_neg(self):
        chat = self.chat()
        text = "avoid global variables inside handlers"
        chat.say(text)
        got = chat.saved("rule", text, quote=text)
        self.assertEqual(got["priority"], "important")
        e = self.rows("LH")[0]
        self.assertEqual(e["neg"], 1)
        self.assertEqual(e["tokens"], " ".join(sorted(content_tokens(text))))

    def test_s5d_priority_flag_wins(self):
        chat = self.chat()
        chat.say(BASE)
        got = chat.saved("rule", BASE, quote=BASE, extra=["--priority", "normal"])
        self.assertEqual(got["priority"], "normal")
        self.assertEqual(self.rows("LH")[0]["priority"], "normal")

    def test_s5d_task_without_quote(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        got = chat.saved("task", "write the importer docs", why=None)
        self.assertEqual(got["priority"], "normal")
        self.assertEqual(got["status"], "proposed")
        self.assertEqual(self.rows("LH")[0]["trust"], "claude")

    def test_s5d_dead_end_from_tool(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        got = chat.saved("dead_end", "vendored parser failed to compile", why=None,
                         extra=["--source", "tool"])
        self.assertEqual(got["priority"], "normal")
        self.assertEqual(self.rows("LH")[0]["trust"], "tool")

    def two_projects(self):
        chat = self.chat()
        other = self.chat("capsule-corp")
        other.say("hello from the other project")
        chat.say(BASE)
        return chat

    def test_s5d_project_option_writes_that_file(self):
        chat = self.two_projects()
        got = chat.saved("decision", BASE, quote=BASE, extra=["--project", "CC"])
        self.assertEqual((got["id"], got["file"]), ("CC-D1", "CC"))
        self.assertEqual([e["id"] for e in self.rows("CC")], ["CC-D1"])
        self.assertEqual([e["id"] for e in self.all_rows("entries")], ["CC-D1"])

    def test_s5d_scope_all_writes_common_file(self):
        chat = self.chat()
        chat.say(BASE)
        got = chat.saved("rule", BASE, quote=BASE, extra=["--scope", "all"])
        self.assertEqual((got["id"], got["file"], got["hold"], got["delivered"]),
                         ("ALL-D1", "ALL", 1, "after_answer"))
        rows = query(self.common, "SELECT * FROM entries")
        self.assertEqual([(e["id"], e["project_id"], e["hold"]) for e in rows], [("ALL-D1", 1, 1)])

    def usage(self, r):
        self.assertEqual(r.rc, 2)
        self.no_entries()

    def test_s5d_unregistered_project(self):
        chat = self.chat()
        chat.say(BASE)
        self.usage(chat.save("rule", BASE, quote=BASE, extra=["--project", "ZZ"]))

    def test_s5d_scope_all_with_project(self):
        chat = self.two_projects()
        self.usage(chat.save("rule", BASE, quote=BASE, extra=["--scope", "all", "--project", "CC"]))

    def test_s5d_scope_all_with_task(self):
        chat = self.chat()
        chat.say(BASE)
        self.usage(chat.save("task", BASE, quote=BASE, extra=["--scope", "all"]))

    def test_s5d_chain_without_project(self):
        parent = self.folder("codebase")
        self.repo("codebase", "first")
        self.repo("codebase", "second")
        chat = Chat(self, parent)
        chat.say(BASE)
        r = chat.save("rule", BASE, quote=BASE)
        self.assertEqual(r.rc, 2)
        self.assertIn("no_project", r.both)
        self.no_entries()

    def test_s5d_save_writes_nothing_outside_pa_home(self):
        chat = self.chat()
        chat.say(BASE)
        before = self.listing(self.claude, self.home, self.work)
        chat.saved("rule", BASE, quote=BASE)
        self.assertEqual(self.listing(self.claude, self.home, self.work), before)

    def test_s5d_project_file_has_part_a_tables(self):
        chat = self.chat()
        chat.say(BASE)
        chat.saved("rule", BASE, quote=BASE)
        path = self.db("LH")
        names = {r["name"] for r in query(path, "SELECT name FROM sqlite_master")}
        self.assertIn("entries_fts", names)
        for table in ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions",
                      "applied", "handoff_notes", "autonomy_stats", "import_map", "import_lines",
                      "import_proposals"):
            self.assertIn(table, names)
            got = {r["name"] for r in query(path, "PRAGMA table_info(%s)" % table)}
            self.assertEqual(got, set(COLUMNS[table].split()))
        self.assertEqual(query(path, "PRAGMA journal_mode")[0]["journal_mode"], "wal")

    def test_s5d_text_is_cleaned(self):
        chat = self.chat()
        chat.say(BASE)
        chat.saved("rule", "  use postgres\nfor the\t  billing database ", quote=BASE)
        self.assertEqual(self.rows("LH")[0]["text"], BASE)

    def test_s5d_unknown_depends_on(self):
        chat = self.chat()
        chat.say(BASE)
        self.usage(chat.save("rule", BASE, quote=BASE, extra=["--depends-on", "LH-D99"]))

    # ---- S5-E ------------------------------------------------------------
    def bad_usage(self, kind="rule", text=BASE, why="it was requested", quote=BASE, extra=()):
        chat = self.chat()
        chat.say(BASE)
        self.usage(chat.save(kind, text, why=why, quote=quote, extra=extra))

    def test_s5e_rule_without_quote(self):
        self.bad_usage(quote=None)

    def test_s5e_rule_without_why(self):
        self.bad_usage(why=None)

    def test_s5e_text_too_long(self):
        self.bad_usage(text="y" * 301)

    def test_s5e_text_limit_counts_bytes(self):
        self.bad_usage(text="é" * 151)

    def test_s5e_why_too_long(self):
        self.bad_usage(why="y" * 301)

    def test_s5e_quote_too_short(self):
        self.bad_usage(quote="use pos")

    def test_s5e_quote_too_long(self):
        self.bad_usage(quote="y" * 301)

    def test_s5e_bad_kind(self):
        self.bad_usage(kind="note")

    def test_s5e_six_labels(self):
        self.bad_usage(extra=["--labels", "a,b,c,d,e,f"])

    def test_s5e_bad_label(self):
        self.bad_usage(extra=["--labels", "Bad_Label"])

    def refusal(self, reason, kind="rule", text=BASE, why="it was requested", quote=BASE, extra=(),
                said=BASE):
        chat = self.chat()
        chat.say(said)
        self.refused(chat.save(kind, text, why=why, quote=quote, extra=extra), reason)

    def test_s5e_reserved_string_in_text(self):
        self.refusal("reserved_text", text=BASE + " [plot armor]")

    def test_s5e_reserved_string_in_why(self):
        self.refusal("reserved_text", why="see <!-- this")

    def test_s5e_secret_in_text(self):
        self.refusal("secret:github", text="the token " + token())

    def test_s5e_secret_in_why(self):
        self.refusal("secret:github", why="because " + token())

    def test_s5e_secret_in_labels(self):
        self.refusal("secret:openai", extra=["--labels", "sk-" + "a1b2c3d4e5f6g7h8i9"])

    def test_s5e_secret_in_task_quote(self):
        self.refusal("secret:github", kind="task", quote="token " + token())

    def test_s5e_secret_in_dead_end_quote(self):
        self.refusal("secret:github", kind="dead_end", quote="token " + token())

    def test_s5e_secret_in_rule_quote_is_not_found(self):
        said = BASE + " with token " + token()
        self.refusal("quote_not_found", quote=said, said=said)

    # ---- S5-F ------------------------------------------------------------
    def check(self, said, text, quote=None, extra=()):
        chat = self.chat()
        chat.say(said)
        return chat.saved("rule", text, quote=quote or said, extra=extra)

    def test_s5f_design_example(self):
        got = self.check("never put Claude traces in git",
                         "No Claude traces in commits, PRs, tags or releases")
        s = got["verifier"]["support"]
        self.assertAlmostEqual(s["cover_q"], 0.67, delta=0.006)
        self.assertAlmostEqual(s["novel_t"], 0.67, delta=0.006)
        self.assertEqual(s["polarity"], "match")
        self.assertEqual(s["quote_terms"], 3)
        self.assertEqual(got["verifier"]["flags"], [])

    def flagged(self, got, flag):
        self.assertEqual(got["status"], "proposed")
        self.assertIn(flag, got["verifier"]["flags"])
        self.assertEqual(got["hold"], 1)
        self.assertEqual(got["delivered"], "after_answer")
        self.assertEqual(self.rows("LH")[0]["hold"], 1)

    def test_s5f_weak_support(self):
        got = self.check("handle that housekeeping item", "rotate nginx access logs weekly")
        self.flagged(got, "weak_support")

    def test_s5f_short_quote(self):
        got = self.check("the database", "database")
        self.flagged(got, "short_quote")
        self.assertEqual(got["verifier"]["flags"], ["short_quote"])

    def test_s5f_polarity_mismatch(self):
        got = self.check("use global variables in handlers", "avoid global variables in handlers")
        self.flagged(got, "polarity_mismatch")
        self.assertEqual(got["verifier"]["flags"], ["polarity_mismatch"])

    def hard(self, said, text):
        got = self.check(said, text)
        self.assertEqual(got["priority"], "critical")
        self.assertEqual(got["hold"], 1)

    def test_s5f_hard_word_must(self):
        self.hard("you must run the linter before merging", "run the linter before merging")

    def test_s5f_hard_word_never(self):
        self.hard("never push straight to main", "never push straight to main")

    def test_s5f_hard_word_every_time(self):
        self.hard("run the formatter every time", "run the formatter every time")

    def test_s5f_hard_word_needs_word_boundary(self):
        got = self.check("mustard theme for the dashboard", "mustard theme for the dashboard")
        self.assertEqual(got["priority"], "important")
        self.assertEqual(got["hold"], 0)

    # ---- S5-G ------------------------------------------------------------
    def test_s5g_one_save_line_and_no_text_in_logs(self):
        chat = self.chat()
        text = "store invoices inside the walrus bucket"
        chat.say(text)
        before = len(self.events("save"))
        chat.saved("rule", text, quote=text, why="auditors asked for marmalade")
        self.assertEqual(len(self.events("save")), before + 1)
        chat.save("rule", "tangerine exports", why="pelican reason", quote="nobody typed quokka")
        self.assertEqual(len(self.events("save")), before + 2)
        self.assert_not_logged("walrus", "marmalade", "tangerine", "pelican", "quokka")


if __name__ == "__main__":
    unittest.main()
