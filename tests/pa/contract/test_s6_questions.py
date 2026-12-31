import json
import re
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

from pa_helper import Case, Chat, NOW, execute, ms, query, shift

BASE = "use postgres for billing database storage layer"
CRIT = "you must run the linter before merging"
CRIT_TEXT = "run the linter before merging"
WHY = "keeps the main branch green"
TABS = "use tabs for indentation in makefiles"
NO_TABS = "avoid tabs for indentation in makefiles"


def long_words(stem, size=300):
    s = " ".join("%s%d" % (stem, i) for i in range(100))[:size]
    return s[:-1] + "z" if s.endswith(" ") else s


class Base(Case):
    def chat(self, name="lossless-handoff"):
        return Chat(self, self.repo(name))

    def questions(self):
        return self.all_rows("questions")

    def entry_ids(self):
        return sorted(e["id"] for e in self.all_rows("entries"))

    def check_question(self, ask, chat, prefix, entry_id, reasons, options, strict):
        self.assertIsNotNone(ask)
        self.assertEqual(ask["reasons"], reasons)
        self.assertEqual(ask["options"], options)
        self.assertIs(ask["strict"], strict)
        self.assertRegex(ask["tag"], r"^[0-9a-f]{8}$")
        self.assertTrue(ask["text"].endswith(" [q:%s]" % ask["tag"]))
        rows = query(self.db(prefix), "SELECT * FROM questions WHERE id=?", (ask["question_id"],))
        self.assertEqual(len(rows), 1)
        q = rows[0]
        self.assertEqual(q["tag"], ask["tag"])
        self.assertEqual(q["entry_id"], entry_id)
        self.assertEqual(q["chain"], chat.sid)
        self.assertEqual(q["status"], "pending")
        self.assertEqual(q["text"], ask["text"])
        self.assertEqual(json.loads(q["options"]), options)
        self.assertEqual(json.loads(q["reasons"]), reasons)
        self.assertEqual(q["strict"], int(strict))


class Duplicates(Base):
    def first(self, **kw):
        chat = self.chat()
        chat.say(BASE)
        return chat, chat.saved("rule", BASE, quote=BASE, **kw)

    def assert_duplicate(self, got, of):
        self.assertEqual(got["status"], "duplicate")
        self.assertEqual(got["id"], of)

    def test_s6a_same_text_after_normal_form(self):
        chat, one = self.first()
        got = chat.saved("rule", "Use Postgres, for billing database (storage) layer!", quote=BASE)
        self.assert_duplicate(got, one["id"])
        self.assertEqual(got["delivered"], "now")
        self.assertIsNone(got["ask"])
        self.assertEqual(self.entry_ids(), [one["id"]])

    def test_s6a_high_token_overlap(self):
        chat, one = self.first()
        chat.say("primary " + BASE)
        got = chat.saved("rule", "primary " + BASE, quote="primary " + BASE)
        self.assert_duplicate(got, one["id"])
        self.assertEqual(self.entry_ids(), [one["id"]])

    def test_s6a_other_kind_is_no_duplicate(self):
        chat, one = self.first()
        got = chat.saved("decision", BASE, quote=BASE)
        self.assertEqual(got["status"], "proposed")
        self.assertNotEqual(got["id"], one["id"])

    def test_s6a_common_entry_covers_project_save(self):
        chat = self.chat()
        chat.say(BASE)
        self.entry("ALL", 1, BASE)
        got = chat.saved("rule", BASE, quote=BASE)
        self.assert_duplicate(got, "ALL-D1")
        self.assertEqual(self.entry_ids(), ["ALL-D1"])

    def test_s6a_duplicate_of_held_entry_returns_its_question(self):
        chat = self.chat()
        chat.say(CRIT)
        one = chat.saved("rule", CRIT_TEXT, quote=CRIT, why=WHY)
        got = chat.saved("rule", CRIT_TEXT, quote=CRIT, why=WHY)
        self.assert_duplicate(got, one["id"])
        self.assertEqual((got["hold"], got["delivered"]), (1, "after_answer"))
        self.assertIsNotNone(got["ask"])
        self.assertEqual(got["ask"]["tag"], one["ask"]["tag"])
        self.assertEqual(len([q for q in self.questions() if q["status"] == "pending"]), 1)

    def seeded(self, **over):
        chat = self.chat()
        chat.say(BASE)
        self.make_store("LH")
        self.entry("LH", 1, BASE, **over)
        return chat

    def test_s6a_duplicate_of_recently_rejected(self):
        chat = self.chat()
        chat.say(BASE)
        self.make_store("LH")
        self.entry("LH", 1, BASE, status="rejected", changed_at=ms(shift(30, chat.now)))
        chat.tick(60)
        got = chat.saved("rule", BASE, quote=BASE)
        self.assert_duplicate(got, "LH-D1")
        self.assertEqual(got["delivered"], "never")
        self.assertEqual(self.entry_ids(), ["LH-D1"])

    def test_s6a_duplicate_of_archived_is_new(self):
        chat = self.seeded(status="archived")
        got = chat.saved("rule", BASE, quote=BASE)
        self.assertEqual(got["status"], "proposed")
        self.assertEqual(got["id"], "LH-D2")
        self.assertEqual(self.entry_ids(), ["LH-D1", "LH-D2"])


class DuplicateEdges(Base):
    def rejected(self, age):
        chat = self.chat()
        chat.say("hello, starting the work")
        self.make_store("LH")
        self.entry("LH", 1, BASE, status="rejected", changed_at=ms(shift(-age)))
        chat.say(BASE)
        return chat.saved("rule", BASE, quote=BASE)

    def test_s6a_owner_words_newer_than_rejection_give_new_entry(self):
        got = self.rejected(3600)
        self.assertEqual((got["status"], got["id"]), ("proposed", "LH-D2"))

    def test_s6a_rejection_older_than_thirty_days_gives_new_entry(self):
        got = self.rejected(31 * 24 * 3600)
        self.assertEqual((got["status"], got["id"]), ("proposed", "LH-D2"))

    def test_s6a_common_save_over_project_entry_lists_it(self):
        chat = self.chat()
        chat.say(BASE)
        self.make_store("LH")
        self.entry("LH", 1, BASE)
        got = chat.saved("rule", BASE, quote=BASE, extra=["--scope", "all"])
        self.assertEqual((got["status"], got["id"], got["file"]), ("proposed", "ALL-D1", "ALL"))
        self.assertEqual(got["ask"]["reasons"], ["all"])
        self.assertIn("Also replaces: LH-D1", got["ask"]["text"])

    def test_s6a_active_duplicate_wins_over_proposed(self):
        chat = self.chat()
        chat.say(BASE)
        self.make_store("LH")
        self.entry("LH", 1, BASE, status="active")
        self.entry("LH", 2, BASE, status="proposed", created_at=ms(shift(-60)),
                   changed_at=ms(shift(-60)))
        got = chat.saved("rule", BASE, quote=BASE)
        self.assertEqual((got["status"], got["id"]), ("duplicate", "LH-D1"))

    def test_s6b_one_conflict_with_highest_overlap(self):
        chat = self.chat()
        chat.say(NO_TABS)
        self.make_store("LH")
        self.entry("LH", 1, TABS)
        self.entry("LH", 2, "use tabs for indentation in yaml makefiles config files")
        got = chat.saved("rule", NO_TABS, quote=NO_TABS)
        self.assertEqual(got["status"], "conflict")
        self.assertEqual(got["conflict"]["with"], "LH-D1")
        self.assertEqual(len(self.all_rows("conflicts")), 1)


class Conflicts(Base):
    def pair(self, old, new, extra=()):
        chat = self.chat()
        chat.say(old)
        one = chat.saved("rule", old, quote=old, why="first reason")
        chat.say(new)
        two = chat.saved("rule", new, quote=new, why="second reason", extra=extra)
        return chat, one, two

    def check_conflict(self, chat, one, two, old, ctype, reason, options):
        self.assertEqual((two["status"], two["hold"], two["delivered"]), ("conflict", 1, "after_answer"))
        c = two["conflict"]
        self.assertRegex(c["id"], r"^C\d+$")
        self.assertEqual(c["with"], one["id"])
        self.assertEqual(c["old_text"], old)
        self.assertEqual(c["old_why"], "first reason")
        self.assertEqual(c["type"], ctype)
        rows = self.all_rows("conflicts")
        self.assertEqual(len(rows), 1)
        row = rows[0]
        for k, v in (("id", c["id"]), ("new_id", two["id"]), ("old_id", one["id"]), ("type", ctype),
                     ("reason", reason), ("status", "open"), ("close_source", None)):
            self.assertEqual(row[k], v)
        self.check_question(two["ask"], chat, "LH", two["id"], ["conflict"], options, False)

    def test_s6b_opposite_polarity(self):
        chat, one, two = self.pair(TABS, NO_TABS)
        self.check_conflict(chat, one, two, TABS, "contradiction", "polarity",
                            ["Use new", "Keep old", "Keep both"])

    def test_s6b_different_numbers(self):
        old = "server listens on port 8080 locally"
        chat, one, two = self.pair(old, "server listens on port 9090 locally")
        self.check_conflict(chat, one, two, old, "contradiction", "numbers",
                            ["Use new", "Keep old", "Keep both"])

    def test_s6b_explicit_replaces(self):
        old = "deploy from the release branch"
        chat = self.chat()
        chat.say(old)
        one = chat.saved("rule", old, quote=old, why="first reason")
        new = "publish artifacts through jenkins pipelines"
        chat.say(new)
        two = chat.saved("rule", new, quote=new, extra=["--replaces", one["id"]])
        self.check_conflict(chat, one, two, old, "replace", "explicit", ["Use new", "Keep old"])

    def test_s6b_replaces_a_task(self):
        chat = self.chat()
        chat.say("hello, starting the work")
        task = chat.saved("task", "write the importer docs", why=None)
        chat.say(TABS)
        r = chat.save("rule", TABS, quote=TABS, extra=["--replaces", task["id"]])
        self.assertEqual(r.rc, 2)
        self.assertEqual(self.entry_ids(), [task["id"]])

    def test_s6b_replaces_missing_entry(self):
        chat = self.chat()
        chat.say(TABS)
        r = chat.save("rule", TABS, quote=TABS, extra=["--replaces", "LH-D99"])
        self.assertEqual(r.rc, 2)
        self.assertEqual(self.entry_ids(), [])


class Templates(Base):
    def test_s6c_critical_question(self):
        chat = self.chat()
        chat.say(CRIT)
        got = chat.saved("rule", CRIT_TEXT, quote=CRIT, why=WHY)
        self.assertEqual((got["priority"], got["hold"], got["delivered"]),
                         ("critical", 1, "after_answer"))
        ask = got["ask"]
        self.check_question(ask, chat, "LH", got["id"], ["critical"],
                            ["Save as critical", "Save as important", "Do not save"], True)
        want = ('Save %s as critical? It goes into the Plot Armor section of CLAUDE.local.md for every chat '
                'of lossless-handoff. "%s" (why: %s; your words: "%s") [q:%s]'
                % (got["id"], CRIT_TEXT, WHY, CRIT, ask["tag"]))
        self.assertEqual(ask["text"], want)

    def test_s6c_all_projects_question(self):
        chat = self.chat()
        said = "use conventional commit subjects everywhere"
        chat.say(said)
        got = chat.saved("rule", said, quote=said, why=WHY, extra=["--scope", "all"])
        ask = got["ask"]
        self.check_question(ask, chat, "ALL", got["id"], ["all"],
                            ["Save for all projects", "Only this project", "Do not save"], True)
        want = ('Save %s for all your projects? It goes into the start block of every chat. "%s" '
                '(why: %s; your words: "%s") [q:%s]' % (got["id"], said, WHY, said, ask["tag"]))
        self.assertEqual(ask["text"], want)

    def test_s6c_critical_and_all_question(self):
        chat = self.chat()
        said = "always sign release tags with gpg"
        chat.say(said)
        got = chat.saved("rule", said, quote=said, why=WHY, extra=["--scope", "all"])
        ask = got["ask"]
        self.assertEqual(ask["options"], ["All projects, critical", "All projects, important",
                                          "Only this project, critical", "Do not save"])
        self.assertIs(ask["strict"], True)
        self.assertEqual(sorted(ask["reasons"]), ["all", "critical"])
        want = ('Save %s as a critical rule for all your projects? It goes into ~/.claude/CLAUDE.md '
                'and reaches every Claude Code run, also subagents and headless runs. "%s" '
                '(why: %s; your words: "%s") [q:%s]' % (got["id"], said, WHY, said, ask["tag"]))
        self.assertEqual(ask["text"], want)

    def test_s6c_flag_question(self):
        chat = self.chat()
        chat.say("the database")
        got = chat.saved("rule", "database", quote="the database", why=WHY)
        ask = got["ask"]
        self.check_question(ask, chat, "LH", got["id"], ["flag"], ["Save", "Do not save"], False)
        want = ('Save %s? Check: short_quote. Your words: "the database". Text: "database". '
                'Why: %s [q:%s]' % (got["id"], WHY, ask["tag"]))
        self.assertEqual(ask["text"], want)

    def test_s6c_strict_text_is_never_cut(self):
        chat = self.chat()
        said = "must " + long_words("alpha", 295)
        why = long_words("reason")
        chat.say(said)
        got = chat.saved("rule", said, quote=said, why=why)
        text = got["ask"]["text"]
        self.assertIs(got["ask"]["strict"], True)
        self.assertLessEqual(len(text.encode()), 1300)
        self.assertIn('"%s"' % said, text)
        self.assertIn(why, text)
        self.assertEqual(text.count(said), 2)

    def test_s6c_non_strict_text_is_cut_to_limit(self):
        chat = self.chat()
        said = long_words("owner")
        body = long_words("topic")
        chat.say(said)
        got = chat.saved("rule", body, quote=said, why=long_words("reason"))
        ask = got["ask"]
        self.assertIs(ask["strict"], False)
        self.assertLessEqual(len(ask["text"].encode()), 700)
        self.assertIn(body, ask["text"])
        self.assertIn(got["id"], ask["text"])
        self.assertTrue(ask["text"].endswith(" [q:%s]" % ask["tag"]))

    def test_s6c_list_questions(self):
        chat = self.chat()
        chat.say(CRIT)
        ask = chat.saved("rule", CRIT_TEXT, quote=CRIT, why=WHY)["ask"]
        r = chat.cmd("list", "--questions")
        self.assertEqual(r.rc, 0)
        self.assertIn("%s %s %s" % (ask["question_id"], ask["tag"], ask["text"]), r.out.splitlines())


class Ask(Base):
    def question(self):
        chat = self.chat()
        chat.say(CRIT)
        return chat, chat.saved("rule", CRIT_TEXT, quote=CRIT, why=WHY)["ask"]

    def expected(self, ask):
        return {"questions": [{"question": ask["text"], "header": "Plot Armor", "multiSelect": False,
                               "options": [{"label": l, "description": ""} for l in ask["options"]]}]}

    def test_s6d_ask_by_id(self):
        chat, ask = self.question()
        r = self.ok("ask", ask["question_id"], now=chat.now)
        self.assertEqual(r.json, self.expected(ask))

    def test_s6d_ask_by_tag(self):
        chat, ask = self.question()
        r = self.ok("ask", ask["tag"], now=chat.now)
        self.assertEqual(r.json, self.expected(ask))

    def test_s6d_ask_closed_question(self):
        chat, ask = self.question()
        execute(self.db("LH"), "UPDATE questions SET status='moot', answered_at=? WHERE id=?",
                (ms(chat.now), ask["question_id"]))
        r = self.run_pa("ask", ask["question_id"], now=chat.now)
        self.assertEqual(r.rc, 1)
        self.assertIn("question_closed", r.both)


class AskUnknown(Base):
    def test_s6d_ask_unknown_question(self):
        self.boot()
        r = self.run_pa("ask", "01JE0000000000000000000000")
        self.assertEqual(r.rc, 2)


class Stub(BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        inputs = body.get("input", [])
        if isinstance(inputs, str):
            inputs = [inputs]
        vec = [1.0] + [0.0] * 1023
        data = json.dumps({"model": "bge-m3", "embeddings": [vec for _ in inputs]}).encode()
        self.send_response(200 if self.path == "/api/embed" else 404)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass


class Meaning(Base):
    def stub(self):
        server = HTTPServer(("127.0.0.1", 0), Stub)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        return "http://127.0.0.1:%d" % server.server_address[1]

    def test_s6e_meaning_on_with_stub(self):
        url = self.stub()
        chat = self.chat()
        chat.say(TABS)
        got = chat.saved("rule", TABS, quote=TABS, embed=url)
        self.assertEqual(got["verifier"]["meaning"], "on")
        rows = query(self.db("LH"), "SELECT * FROM entry_vecs")
        self.assertEqual([r["entry_id"] for r in rows], [got["id"]])
        self.assertEqual(len(rows[0]["vec"]), 4096)

    def test_s6e_near_duplicate_flag(self):
        url = self.stub()
        chat = self.chat()
        chat.say(TABS)
        one = chat.saved("rule", TABS, quote=TABS, embed=url)
        other = "publish artifacts through jenkins pipelines"
        chat.say(other)
        two = chat.saved("rule", other, quote=other, embed=url)
        self.assertEqual(two["status"], "proposed")
        self.assertIn("near_duplicate:" + one["id"], two["verifier"]["flags"])
        self.assertEqual(two["hold"], 1)

    def test_s6e_meaning_off_without_server(self):
        chat = self.chat()
        chat.say(TABS)
        got = chat.saved("rule", TABS, quote=TABS)
        self.assertEqual(got["status"], "proposed")
        self.assertEqual(got["verifier"]["meaning"], "off")
        self.assertTrue(self.events("embed_fail"))

    def test_s6e_question_ids_grow(self):
        chat = self.chat()
        said = ["you must run the linter", "always sign release tags",
                "never push straight to main", "review dependencies every time",
                "squash merges hard rule", "document public functions no exception"]
        for s in said:
            chat.say(s)
        fixed = chat.tick(30)
        asks = []
        for s in said:
            r = chat.cmd("save", "--kind", "rule", "--text", s, "--why", WHY, "--quote", s, now=fixed)
            self.assertEqual(r.rc, 0)
            asks.append(r.json["ask"])
        ids = [a["question_id"] for a in asks]
        for i in ids:
            self.assertRegex(i, r"^[0-9A-HJKMNP-TV-Z]{26}$")
        self.assertEqual(ids, sorted(ids))
        self.assertEqual(len(set(ids)), len(ids))
        self.assertEqual(len({a["tag"] for a in asks}), len(asks))


if __name__ == "__main__":
    unittest.main()
