import json
import os
import subprocess
import unittest

from s6a_helper import NOW, NOW_MS, HiddenCase, job_id, stamp

SID = "5f0c2a9e-1111-4222-8333-444455556666"


class Base(HiddenCase):
    def start(self, live=False):
        if live:
            self.live()
        self.root = self.git_root("lossless-handoff")
        self.path = self.session(SID, self.root)
        rows = self.q("SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (SID,))
        self.assertEqual(len(rows), 1)
        self.pid = rows[0]["project_id"]

    def fire(self, event, name, minute=1, **fields):
        result = self.hook(event, name, SID, self.root, self.path, now="2026-12-02T10:%02d:00Z" % minute, **fields)
        self.assertEqual(result[0], 0)

    def pre_compact(self, minute=1, **more):
        self.fire("pre-compact", "PreCompact", minute, trigger="auto", custom_instructions="", **more)

    def session_end(self, minute=2):
        self.fire("session-end", "SessionEnd", minute, reason="other")

    def session_start(self, source, minute=3):
        self.fire("session-start", "SessionStart", minute, source=source)

    def post_tool(self, minute=2, command="git commit -m x", use="toolu_k1"):
        self.fire("post-tool", "PostToolUse", minute, tool_name="Bash", tool_use_id=use,
                  tool_input={"command": command},
                  tool_response={"stdout": "ok", "stderr": "", "interrupted": False})

    def grow(self):
        self.write(self.path, [self.assistant("progress note " + "word " * 90, SID) for _ in range(20)])

    def state(self):
        return [(j["status"], j["project_id"], j["sid"], j["trigger"]) for j in self.index_jobs()]

    def one(self, *names):
        return [("queued", self.pid, None, list(names))]

    def distill(self):
        return [json.loads(r["trigger"]) for r in self.q("SELECT trigger FROM jobs WHERE type = 'distill'")]


class Step8Events(Base):
    def event(self, live, act, name):
        self.start(live)
        act()
        self.assertEqual(self.state(), self.one(name))

    # S6A8-A
    def test_S6A8_A_pre_compact_in_capture(self):
        self.event(False, self.pre_compact, "pre_compact")

    def test_S6A8_A_pre_compact_in_live(self):
        self.event(True, self.pre_compact, "pre_compact")

    def test_S6A8_A_session_end_in_capture(self):
        self.event(False, self.session_end, "session_end")

    def test_S6A8_A_session_end_in_live(self):
        self.event(True, self.session_end, "session_end")

    def test_S6A8_A_start_compact_in_capture(self):
        self.event(False, lambda: self.session_start("compact"), "compact")

    def test_S6A8_A_start_compact_in_live(self):
        self.event(True, lambda: self.session_start("compact"), "compact")

    def test_S6A8_A_key_moment_in_live(self):
        self.start(True)
        self.grow()
        self.post_tool()
        self.assertEqual(self.distill(), [["key_moment"]])
        self.assertEqual(self.state(), self.one("key_moment"))

    # S6A8-B
    def test_S6A8_B_new_row_fields(self):
        self.start()
        self.pre_compact()
        rows = self.index_jobs()
        self.assertEqual(len(rows), 1)
        r = rows[0]
        self.assertEqual((r["type"], r["sid"], r["project_id"], r["status"], r["attempts"], r["not_before"],
                          r["trigger"]), ("index_words", None, self.pid, "queued", 0, None, ["pre_compact"]))
        self.assertTrue(0 <= (stamp(r["created_at"]) - stamp("2026-12-02T10:01:00")).total_seconds() <= 300)

    def test_S6A8_B_second_trigger_changes_only_the_list(self):
        self.start()
        self.pre_compact()
        first = self.index_jobs()
        self.session_end()
        self.assertEqual(self.index_jobs(), [dict(first[0], trigger=["pre_compact", "session_end"])])

    def test_S6A8_B_name_is_not_added_again(self):
        self.start()
        self.pre_compact()
        self.pre_compact(minute=4)
        self.assertEqual(self.state(), self.one("pre_compact"))

    def test_S6A8_B_second_project_gets_its_own_job(self):
        self.start()
        self.pre_compact()
        root = self.git_root("capsule-corp")
        sid = "6a1d3b0f-1111-4222-8333-444455556666"
        path = self.session(sid, root)
        self.assertEqual(self.hook("pre-compact", "PreCompact", sid, root, path, trigger="auto",
                                   custom_instructions="")[0], 0)
        rows = self.index_jobs()
        self.assertEqual(len(rows), 2)
        self.assertEqual(len({r["project_id"] for r in rows}), 2)


class Step8Nothing(Base):
    def nothing(self):
        self.assertEqual(self.state(), [])

    # S6A8-C
    def test_S6A8_C_prompt_hook(self):
        self.start()
        self.fire("prompt", "UserPromptSubmit", 4, prompt="go on with the work please", prompt_id="p2")
        self.nothing()

    def source(self, source):
        self.start()
        self.session_start(source)
        self.nothing()

    def test_S6A8_C_session_start_startup(self):
        self.source("startup")

    def test_S6A8_C_session_start_resume(self):
        self.source("resume")

    def test_S6A8_C_session_start_clear(self):
        self.source("clear")

    def test_S6A8_C_post_tool_with_no_key_moment(self):
        self.start(True)
        self.grow()
        self.post_tool(command="ls")
        self.nothing()

    def test_S6A8_C_key_moment_with_no_distill_job(self):
        self.start(True)
        self.grow()
        self.post_tool(minute=2)
        self.assertEqual((len(self.distill()), len(self.state())), (1, 1))
        self.q("UPDATE jobs SET status = 'done' WHERE type IN ('distill', 'index_words')")
        before = (self.distill(), self.index_jobs())
        self.post_tool(minute=3, use="toolu_k2")
        self.assertEqual((self.distill(), self.index_jobs()), before)

    def test_S6A8_C_chain_with_no_primary_project(self):
        self.first()
        self.root = os.path.join(self.t, "multi")
        self.git_root("one-repo", self.root)
        self.git_root("two-repo", self.root)
        self.path = self.session(SID, self.root)
        self.assertEqual(self.q("SELECT * FROM chat_projects WHERE chain = ? AND role = 'primary'", (SID,)), [])
        self.pre_compact()
        self.session_end()
        self.session_start("compact")
        self.nothing()

    def test_S6A8_C_subagent_event(self):
        self.start()
        self.pre_compact(agent_id="a1b2c3", agent_type="general-purpose")
        self.nothing()

    def test_S6A8_C_distiller_guard_event(self):
        self.start()
        data = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": "PreCompact",
                "trigger": "auto", "custom_instructions": ""}
        code = self.pa("hook", "pre-compact", cwd=self.root, stdin=json.dumps(data), PA_DISTILLER="1",
                       CLAUDE_CODE_ENTRYPOINT="cli")[0]
        self.assertEqual(code, 0)
        self.nothing()


class Step8Key(Base):
    # S6A8-D
    def test_S6A8_D_second_key_moment_adds_nothing(self):
        self.start(True)
        self.grow()
        self.post_tool(minute=2)
        before = (self.index_jobs(), self.distill())
        self.assertEqual(len(before[0]), 1)
        self.post_tool(minute=3, use="toolu_k2")
        self.assertEqual((self.index_jobs(), self.distill()), before)

    def test_S6A8_D_capture_key_moment_queues_nothing(self):
        self.start()
        self.grow()
        self.post_tool()
        self.assertEqual((self.distill(), self.state()), ([], []))

    def test_S6A8_D_joined_distill_job_queues_the_index_trigger(self):
        self.start(True)
        self.grow()
        self.pre_compact()
        self.assertEqual((self.distill(), self.state()), ([["pre_compact"]], self.one("pre_compact")))
        self.post_tool()
        self.assertEqual(self.distill(), [["pre_compact", "key_moment"]])
        self.assertEqual(self.state(), self.one("pre_compact", "key_moment"))

    def test_S6A8_D_joined_distill_job_inserts_a_missing_index_job(self):
        self.start(True)
        self.grow()
        self.pre_compact()
        self.q("DELETE FROM jobs WHERE type = 'index_words'")
        self.post_tool()
        self.assertEqual(self.state(), self.one("key_moment"))


class Step8Queue(Base):
    def waiting_scan(self):
        self.insert("jobs", {"id": job_id(2), "type": "scan", "project_id": self.pid, "sid": SID,
                             "trigger": '["prompt"]', "status": "queued", "created_at": NOW_MS})

    def others(self):
        return self.q("SELECT * FROM jobs WHERE id <> ? AND type <> 'index_words' ORDER BY id", (job_id(2),))

    def fill(self, total):
        self.seed_queued(total - self.queued_count())
        self.assertEqual(self.queued_count(), total)

    def full_with_key_moment_job(self, total):
        self.start()
        self.waiting_scan()
        self.insert("jobs", {"id": job_id(1), "type": "distill", "project_id": self.pid, "sid": "seed-distill",
                             "trigger": '["key_moment"]', "status": "queued", "created_at": "2026-12-02T09:00:00.000Z"})
        self.fill(total)

    # S6A8-E
    def test_S6A8_E_full_queue_drops_the_new_index_job(self):
        self.full_with_key_moment_job(200)
        before = self.others()
        self.pre_compact()
        self.assertEqual(self.state(), [])
        self.assertEqual(self.others(), before)
        self.assertEqual(json.loads(self.job(2)["trigger"]), ["prompt", "pre_compact"])
        drops = self.events("job_drop")
        self.assertEqual(len(drops), 1)
        self.assertEqual(drops[0].get("sid"), SID)
        self.assertFalse(drops[0].get("job_id"))

    def test_S6A8_E_queue_of_199_takes_the_index_job(self):
        self.full_with_key_moment_job(199)
        self.pre_compact()
        self.assertEqual(self.state(), self.one("pre_compact"))
        self.assertEqual(self.events("job_drop"), [])

    # S6A8-F
    def test_S6A8_F_full_queue_still_joins(self):
        self.start()
        self.waiting_scan()
        self.queue({"id": self.pid}, 1, trigger='["session_end"]')
        self.fill(200)
        before = self.others()
        self.pre_compact()
        self.assertEqual(self.state(), self.one("session_end", "pre_compact"))
        self.assertEqual(self.others(), before)
        self.assertEqual(self.events("job_drop"), [])

    # S6A8-G
    def test_S6A8_G_index_trigger_comes_after_scan_and_distill(self):
        self.start(True)
        self.grow()
        self.fill(198)
        self.pre_compact()
        added = self.q("SELECT type FROM jobs WHERE status = 'queued' AND sid = ? AND type IN ('scan', 'distill') ORDER BY type", (SID,))
        self.assertEqual([r["type"] for r in added], ["distill", "scan"])
        self.assertEqual(self.state(), [])
        drops = self.events("job_drop")
        self.assertEqual(len(drops), 1)
        self.assertFalse(drops[0].get("job_id"))


if __name__ == "__main__":
    unittest.main()
