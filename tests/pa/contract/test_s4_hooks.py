import glob
import json
import os
import sqlite3
import time
import unittest

from pa_helper import (Case, Chat, NOW, mode_of, ms, norm, project_key, query, sha256, ulid)

ALL_TABLES = ("projects", "chains", "sessions", "owner_inputs", "chat_projects", "entries")


class Hooks(Case):
    def chat(self, name="lossless-handoff", **kw):
        return Chat(self, self.repo(name), **kw)

    def session(self, sid):
        rows = query(self.common, "SELECT * FROM sessions WHERE sid=?", (sid,))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def inputs(self, sid, kind="typed"):
        return query(self.common, "SELECT * FROM owner_inputs WHERE sid=? AND kind=? ORDER BY source_id",
                     (sid, kind))

    def project_of(self, root):
        rows = query(self.common, "SELECT * FROM projects WHERE root=?", (root,))
        self.assertEqual(len(rows), 1)
        return rows[0]

    # ---- S4-A ------------------------------------------------------------
    def assert_session_created(self, chat):
        chains = query(self.common, "SELECT * FROM chains WHERE chain=?", (chat.sid,))
        self.assertEqual(len(chains), 1)
        self.assertEqual(chains[0]["provisional"], 1)
        s = self.session(chat.sid)
        self.assertEqual(s["chain"], chat.sid)
        self.assertEqual(s["transcript"], chat.path)
        self.assertEqual(s["cwd"], chat.root)
        self.assertTrue(s["started_at"])
        self.assertEqual(s["last_hook_at"], ms(chat.now))
        p = self.project_of(chat.root)
        self.assertEqual(p["prefix"], "LH")
        self.assertEqual(p["name"], "lossless-handoff")
        self.assertEqual(p["project_key"], project_key(chat.root))
        links = query(self.common, "SELECT * FROM chat_projects WHERE chain=?", (chat.sid,))
        self.assertEqual([(l["project_id"], l["role"]) for l in links], [(p["id"], "primary")])
        self.assertTrue(self.events("chain_provisional"))

    def test_s4a_first_prompt_creates_session_rows(self):
        chat = self.chat()
        chat.say("please look at the parser")
        self.assert_session_created(chat)

    def test_s4a_first_post_tool_creates_session_rows(self):
        chat = self.chat()
        chat.bash()
        self.assert_session_created(chat)

    def prefix_of(self, *parts):
        chat = Chat(self, self.repo(*parts))
        chat.say("hello from here")
        return self.project_of(chat.root)["prefix"]

    def test_s4a_prefix_from_two_parts(self):
        self.assertEqual(self.prefix_of("capsule-corp"), "CC")

    def test_s4a_prefix_single_letter_name(self):
        self.assertEqual(self.prefix_of("p"), "PX")

    def test_s4a_prefix_single_word_name(self):
        self.assertEqual(self.prefix_of("zenkai"), "ZEN")

    def test_s4a_prefix_is_cut_to_four(self):
        self.assertEqual(self.prefix_of("alpha-beta-gamma-delta-epsilon"), "ABGD")

    def test_s4a_prefix_name_without_letters(self):
        self.assertEqual(self.prefix_of("2024"), "PRJ")

    def test_s4a_prefix_collision_gets_number(self):
        self.assertEqual(self.prefix_of("one", "lossless-handoff"), "LH")
        self.assertEqual(self.prefix_of("two", "lossless-handoff"), "LH2")

    def test_s4a_subfolder_gives_git_root(self):
        root = self.repo("lossless-handoff")
        sub = self.folder("lossless-handoff", "src", "deep")
        chat = Chat(self, root)
        chat.tick()
        chat.prompt("work in the subfolder", cwd=sub)
        self.assertEqual(self.session(chat.sid)["cwd"], sub)
        self.project_of(root)
        self.assertEqual(len(query(self.common, "SELECT * FROM projects")), 2)

    def test_s4a_parent_folder_gives_no_project(self):
        parent = self.folder("codebase")
        self.repo("codebase", "first")
        self.repo("codebase", "second")
        chat = Chat(self, parent)
        chat.say("which of these should we start with")
        self.session(chat.sid)
        self.assertEqual(len(query(self.common, "SELECT * FROM projects")), 1)
        self.assertEqual(query(self.common, "SELECT * FROM chat_projects"), [])

    # ---- S4-B ------------------------------------------------------------
    def silent(self, which, stdin, env=None):
        r = self.run_pa("hook", which, stdin=stdin, entry="cli", env=env)
        self.assertEqual(r.rc, 0)
        self.assertEqual(r.out, "")
        self.assertTrue(os.path.exists(self.common))

    def test_s4b_prompt_stdin_not_json(self):
        self.silent("prompt", "this is { not json")

    def test_s4b_post_tool_stdin_not_json(self):
        self.silent("post-tool", "")

    def snap(self):
        return self.snapshot(ALL_TABLES)

    def test_s4b_distiller_env_writes_nothing(self):
        chat = self.chat()
        chat.say("a normal first message")
        before = self.snap()
        chat.tick(100)
        chat.prompt("from the distiller", env={"PA_DISTILLER": "1"})
        other = Chat(self, chat.root)
        other.prompt("new distiller session", env={"PA_DISTILLER": "1"})
        self.assertEqual(self.snap(), before)
        self.assertTrue(self.events("distiller_guard_hit"))

    def test_s4b_subagent_event_writes_nothing(self):
        chat = self.chat()
        chat.say("a normal first message")
        before = self.snap()
        count = len([e for e in self.events("hook") if e.get("result") == "subagent"])
        chat.tick(7200)
        chat.prompt("sub agent text", agent_id="agent-77", agent_type="general")
        self.assertEqual(self.snap(), before)
        after = [e for e in self.events("hook") if e.get("result") == "subagent"]
        self.assertEqual(len(after), count + 1)

    def test_s4b_empty_agent_id_is_main_chat(self):
        chat = self.chat()
        chat.tick()
        chat.prompt("main chat text here", agent_id="")
        self.assertEqual(len(self.inputs(chat.sid)), 1)

    def test_s4b_prompt_updates_last_hook_at(self):
        chat = self.chat()
        chat.say("first message")
        started = self.session(chat.sid)["started_at"]
        chat.say("second message", seconds=300)
        s = self.session(chat.sid)
        self.assertEqual(s["last_hook_at"], ms(chat.now))
        self.assertEqual(s["started_at"], started)

    def test_s4b_post_tool_writes_last_hook_at_only_after_an_hour(self):
        chat = self.chat()
        chat.say("first message")
        stored = ms(chat.now)
        chat.tick(600)
        chat.bash()
        self.assertEqual(self.session(chat.sid)["last_hook_at"], stored)
        chat.tick(7200)
        chat.bash()
        self.assertEqual(self.session(chat.sid)["last_hook_at"], ms(chat.now))

    # ---- S4-C ------------------------------------------------------------
    def words_of(self, text):
        chat = self.chat()
        chat.say(text)
        rows = self.inputs(chat.sid)
        self.assertEqual(len(rows), 1)
        return rows[0]

    def test_s4c_typed_row(self):
        chat = self.chat()
        pid = chat.say("Use the staging bucket for uploads")
        self.assertEqual(self.session(chat.sid)["interactive"], 1)
        rows = self.inputs(chat.sid)
        self.assertEqual(len(rows), 1)
        row = rows[0]
        self.assertEqual(row["source_id"], "prompt:" + pid)
        self.assertEqual(row["chain"], chat.sid)
        self.assertEqual(row["confirmed"], 0)
        self.assertEqual(row["words"], "Use the staging bucket for uploads")
        self.assertEqual(row["text_sha"], sha256(norm("Use the staging bucket for uploads")))
        self.assertEqual(row["paste_suspect"], 0)
        self.assertEqual(row["ts"], ms(chat.now))

    def test_s4c_code_and_quoted_lines_removed(self):
        row = self.words_of("keep this part\n```\nhidden_code_line\n```\n> quoted reply line\n"
                            "and\tthat part")
        words = row["words"]
        self.assertIn("keep this part", words)
        self.assertIn("and that part", words)
        self.assertNotIn("hidden_code_line", words)
        self.assertNotIn("quoted reply line", words)
        self.assertNotIn("\n", words)
        self.assertNotIn("\t", words)
        self.assertEqual(row["text_sha"], sha256(norm(words)))

    def test_s4c_reserved_strings_replaced(self):
        words = self.words_of("see [Plot Armor] and <!-- note --> then [q:7f3a9c21] yes")["words"]
        self.assertNotIn("[Plot Armor]", words)
        self.assertNotIn("<!--", words)
        self.assertNotIn("-->", words)
        self.assertIn("[x]", words)
        self.assertIn("[q:7f3a9c21]", words)

    def test_s4c_secret_is_masked(self):
        token = "gh" + "p_" + "Q7wE9rT2yU4iO6pA8sD1fG3h"
        words = self.words_of("the token is " + token + " for now")["words"]
        self.assertNotIn(token, words)
        self.assertIn("[REDACTED:github]", words)
        self.assert_not_logged(token)

    def test_s4c_paste_suspect_over_byte_limit(self):
        self.assertEqual(self.words_of("x" * 2001)["paste_suspect"], 1)

    def test_s4c_byte_limit_itself_is_not_paste(self):
        self.assertEqual(self.words_of("x" * 2000)["paste_suspect"], 0)

    def test_s4c_paste_suspect_over_line_limit(self):
        self.assertEqual(self.words_of("\n".join("row %d" % i for i in range(31)))["paste_suspect"], 1)

    def test_s4c_line_limit_itself_is_not_paste(self):
        self.assertEqual(self.words_of("\n".join("row %d" % i for i in range(30)))["paste_suspect"], 0)

    def no_row(self, text):
        chat = self.chat()
        chat.say(text)
        self.assertEqual(self.session(chat.sid)["interactive"], 1)
        self.assertEqual(self.inputs(chat.sid), [])

    def test_s4c_only_code_writes_no_row(self):
        self.no_row("```\nonly code\n```\n> only quote")

    def test_s4c_wrapper_prefix_writes_no_row(self):
        self.no_row("<task-notification>\nbackground job finished")

    def test_s4c_caveat_prefix_writes_no_row(self):
        self.no_row("Caveat: the messages below were generated by a command")

    def test_s4c_prompt_text_is_not_logged(self):
        self.words_of("zebra pineapple lantern request")
        self.assert_not_logged("zebra pineapple lantern")

    # ---- S4-D ------------------------------------------------------------
    def test_s4d_headless_entrypoint_fails_closed(self):
        chat = self.chat(entry="sdk-cli")
        chat.say("run the headless job", origin=False)
        chat.say("run it once more", origin=False)
        self.assertEqual(self.session(chat.sid)["interactive"], 0)
        self.assertEqual(self.inputs(chat.sid), [])
        self.assertEqual(len(self.events("owner_input_skipped")), 1)

    def test_s4d_distiller_transcript_fails_closed(self):
        chat = self.chat()
        chat.say("PA-DISTILLER summarise the window")
        self.assertEqual(self.session(chat.sid)["interactive"], 0)
        self.assertEqual(self.inputs(chat.sid), [])
        self.assertEqual(len(self.events("owner_input_skipped")), 1)

    def test_s4d_zero_never_becomes_one(self):
        chat = self.chat(entry="sdk-cli")
        chat.say("headless start", origin=False)
        chat.entry = "cli"
        chat.say("now typed by a person")
        self.assertEqual(self.session(chat.sid)["interactive"], 0)
        self.assertEqual(self.inputs(chat.sid), [])

    def test_s4d_desktop_with_human_origin_is_interactive(self):
        chat = self.chat(entry="claude-desktop")
        chat.say("typed in the desktop app")
        self.assertEqual(self.session(chat.sid)["interactive"], 1)
        self.assertEqual(len(self.inputs(chat.sid)), 1)

    def test_s4d_desktop_without_origin_fails_closed(self):
        chat = self.chat(entry="claude-desktop")
        chat.say("an agent run inside the desktop chat", origin=False)
        self.assertNotEqual(self.session(chat.sid)["interactive"], 1)
        self.assertEqual(self.inputs(chat.sid), [])

    # ---- S4-E ------------------------------------------------------------
    def popup_input(self, *questions):
        return {"questions": [{"question": q, "header": "Choice", "multiSelect": multi,
                               "options": [{"label": l, "description": ""} for l in labels]}
                              for q, labels, multi in questions]}

    def test_s4e_popup_rows(self):
        chat = self.chat()
        chat.say("ask me about colours")
        tool_input = self.popup_input(("Which colour?", ["Red", "Blue"], False),
                                      ("Which size?", ["Small", "Large"], False))
        tuid = chat.popup(tool_input, ["Blue", "something in between"])
        rows = self.inputs(chat.sid, "popup")
        self.assertEqual([r["source_id"] for r in rows],
                         ["popup:%s:0" % tuid, "popup:%s:1" % tuid])
        self.assertEqual([r["words"] for r in rows], ["Blue", "something in between"])
        self.assertEqual(json.loads(rows[0]["labels"]), ["Blue"])
        self.assertEqual(json.loads(rows[1]["labels"]), [])
        self.assertIn("Which colour?", rows[0]["question"])
        self.assertIn("Which size?", rows[1]["question"])
        self.assertEqual([r["confirmed"] for r in rows], [0, 0])

    def test_s4e_multi_select_labels_are_split(self):
        chat = self.chat()
        chat.say("ask me about targets")
        chat.popup(self.popup_input(("Which targets?", ["Web", "Phone", "Desk"], True)), ["Web, Desk"])
        rows = self.inputs(chat.sid, "popup")
        self.assertEqual(len(rows), 1)
        self.assertEqual(sorted(json.loads(rows[0]["labels"])), ["Desk", "Web"])
        self.assertEqual(rows[0]["words"], "Web, Desk")

    def test_s4e_headless_popup_writes_no_row(self):
        chat = self.chat(entry="sdk-cli")
        chat.say("headless start", origin=False)
        chat.popup(self.popup_input(("Which colour?", ["Red", "Blue"], False)), ["Red"])
        self.assertEqual(query(self.common, "SELECT * FROM owner_inputs"), [])

    def test_s4e_bash_writes_no_owner_input(self):
        chat = self.chat()
        chat.bash("git status")
        self.session(chat.sid)
        self.assertEqual(query(self.common, "SELECT * FROM owner_inputs"), [])

    # ---- S4-F ------------------------------------------------------------
    def test_s4f_busy_store_spools_and_nightly_writes(self):
        chat = self.chat()
        chat.say("first message before the lock")
        con = sqlite3.connect(self.common, isolation_level=None)
        try:
            con.execute("BEGIN IMMEDIATE")
            start = time.monotonic()
            pid = chat.say("second message while locked")
            elapsed = time.monotonic() - start
            con.execute("ROLLBACK")
        finally:
            con.close()
        self.assertLess(elapsed, 5.0)
        files = glob.glob(os.path.join(self.pa_home, "spool", "*.json"))
        self.assertEqual(len(files), 1)
        self.assertEqual(len(os.path.basename(files[0])), 26 + len(".json"))
        self.assertEqual(mode_of(files[0]), 0o600)
        with open(files[0]) as f:
            records = json.load(f)
        self.assertIsInstance(records, list)
        self.assertIn("owner_input", [r["type"] for r in records])
        self.assertTrue(self.events("spool_write"))
        self.ok("nightly", "--no-backup", now=chat.now)
        ids = [r["source_id"] for r in self.inputs(chat.sid)]
        self.assertIn("prompt:" + pid, ids)
        self.assertEqual(len(ids), 2)
        self.assertEqual(glob.glob(os.path.join(self.pa_home, "spool", "*.json")), [])

    def test_s4f_hook_replays_only_the_oldest_five_files(self):
        chat = self.chat()
        chat.say("first message")
        spool = os.path.join(self.pa_home, "spool")
        for n in range(1, 8):
            words = "spooled message %d" % n
            payload = {"source_id": "prompt:s%d" % n, "sid": chat.sid, "chain": chat.sid,
                       "kind": "typed", "words": words, "question": "", "labels": "",
                       "paste_suspect": 0, "text_sha": sha256(norm(words)), "ts": ms(chat.now),
                       "confirmed": 0}
            path = os.path.join(spool, ulid(n) + ".json")
            with open(path, "w") as f:
                json.dump([{"type": "owner_input", "payload": payload}], f)
            os.chmod(path, 0o600)
        chat.say("second message")
        self.assertEqual(sorted(os.listdir(spool)), [ulid(6) + ".json", ulid(7) + ".json"])
        ids = {r["source_id"] for r in self.inputs(chat.sid)}
        self.assertTrue({"prompt:s%d" % n for n in range(1, 6)} <= ids)


if __name__ == "__main__":
    unittest.main()
