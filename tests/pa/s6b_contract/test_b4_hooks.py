"""Step 4: the hooks queue index_meaning."""
import json

from s6b_helper import SID, S6BCase, at

END = ("session-end", "SessionEnd", {"reason": "other"})
COMPACT = ("session-start", "SessionStart", {"source": "compact"})


class Base(S6BCase):
    def chat(self, live=False):
        if live:
            self.live()
        self.root = self.session()
        self.pid = self.project_id()

    def fire(self, event, second=60, **more):
        name, hook_name, fields = event
        code = self.hook(name, hook_name, SID, self.root, now=at(second), **dict(fields, **more))[0]
        self.assertEqual(code, 0)

    def meaning(self):
        return self.jobs("index_meaning")


class Hooks(Base):
    def queues(self, event, live):
        self.chat(live)
        self.fire(event)
        jobs = self.meaning()
        self.assertEqual([(j["sid"], j["project_id"], j["status"], j["attempts"]) for j in jobs],
                         [(None, self.pid, "queued", 0)])
        self.assertEqual(json.loads(jobs[0]["trigger"]), json.loads(self.jobs("index_words")[0]["trigger"]))

    def test_S6B4_A_compact_in_mode_capture(self):
        self.queues(COMPACT, False)

    def test_S6B4_A_session_end_in_mode_capture(self):
        self.queues(END, False)

    def test_S6B4_A_compact_in_mode_live(self):
        self.queues(COMPACT, True)

    def test_S6B4_A_session_end_in_mode_live(self):
        self.queues(END, True)

    def test_S6B4_B_second_kind_adds_its_name(self):
        self.chat()
        self.fire(COMPACT)
        first = self.meaning()
        self.fire(END, 120)
        second = self.meaning()
        self.assertEqual(len(second), 1)
        names, before = json.loads(second[0]["trigger"]), json.loads(first[0]["trigger"])
        self.assertEqual((len(names), names[:1]), (2, before))
        self.assertEqual((second[0]["id"], second[0]["created_at"]), (first[0]["id"], first[0]["created_at"]))

    def test_S6B4_B_same_hook_twice_changes_nothing(self):
        self.chat()
        self.fire(END)
        first = self.meaning()
        self.assertEqual(len(first), 1)
        self.fire(END, 120)
        self.assertEqual(self.meaning(), first)

    def adds_nothing(self, event):
        self.chat()
        self.fire(END)
        first = self.meaning()
        self.assertEqual(len(first), 1)
        self.fire(event, 120)
        self.assertEqual(self.meaning(), first)

    def test_S6B4_C_pre_compact(self):
        self.adds_nothing(("pre-compact", "PreCompact", {"trigger": "manual", "custom_instructions": ""}))
        self.assertEqual(len(self.jobs("index_words")), 1)

    def test_S6B4_C_prompt(self):
        self.chat()
        self.fire(END)
        first = self.meaning()
        self.assertEqual(len(first), 1)
        self.say(SID, self.root, "please check the dock office today", now=at(120))
        self.assertEqual(self.meaning(), first)

    def test_S6B4_C_session_start_startup(self):
        self.adds_nothing(("session-start", "SessionStart", {"source": "startup"}))

    def test_S6B4_C_session_start_resume(self):
        self.adds_nothing(("session-start", "SessionStart", {"source": "resume"}))

    def test_S6B4_C_session_start_clear(self):
        self.adds_nothing(("session-start", "SessionStart", {"source": "clear"}))

    def test_S6B4_D_subagent_session_end(self):
        self.chat()
        self.fire(END, agent_id="agent01", agent_type="general")
        self.assertEqual(self.meaning(), [])

    def test_S6B4_D_subagent_compact(self):
        self.chat()
        self.fire(COMPACT, agent_id="agent01", agent_type="general")
        self.assertEqual(self.meaning(), [])

    def test_S6B4_D_chain_with_no_project(self):
        self.root = self.work
        self.say(SID, self.root, "please look at the login page tomorrow")
        self.execute(self.common_db(), "DELETE FROM chat_projects")
        self.fire(END)
        self.assertEqual(self.meaning(), [])

    def test_S6B4_D_no_spawn_leaves_the_job_queued(self):
        self.chat()
        self.fire(END)
        self.assertEqual([j["status"] for j in self.meaning()], ["queued"])
        self.assertEqual(self.events("job_drain"), [])
