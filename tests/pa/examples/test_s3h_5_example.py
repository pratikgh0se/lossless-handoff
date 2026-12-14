"""Example test of step 5 of s3-capture-hooks (contract clauses C5-A, C5-C, C5-E; rulings N13 to N15).

`pa hook post-tool` writes a key moment for a commit. `pa hook post-tool-failure` writes a guard
block with the 8.1 fields and queues one guard_line job. A subagent event goes through the spool.
"""
import json
import os
import unittest

from pa_harness import PaCase, mode

SID = "sess-0001"
GUARD_ERROR = "PreToolUse:Bash hook error: BLOCKED by dcg\nReason: force push is not allowed\nTip: ask the owner"


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


class S3Step5Example(PaCase):
    def fixture(self):
        """A known interactive session in a git project (the first hook registers the project)."""
        self.root = self.git_root("lossless-handoff")
        folder = os.path.join(self.claude, "projects", "-r")
        os.makedirs(folder)
        self.path = os.path.join(folder, SID + ".jsonl")
        with open(self.path, "w", encoding="utf-8") as f:
            f.write(json.dumps(self.typed_record(SID, self.root, "hello there"), separators=(",", ":")) + "\n")
        code, out, _ = self.hook("prompt", "UserPromptSubmit", at(0), prompt="hello there", prompt_id="p1")
        self.assertEqual((code, out), (0, ""))
        rows = self.rows(self.common_db(), "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'",
                         (SID,))
        self.assertEqual(len(rows), 1)
        return rows[0]["project_id"]

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": name}
        stdin.update(extra)
        return self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def bash_done(self, now, tool_use_id, command, **extra):
        return self.hook("post-tool", "PostToolUse", now, tool_name="Bash", tool_use_id=tool_use_id,
                         tool_input={"command": command},
                         tool_response={"stdout": "", "stderr": "", "interrupted": False}, **extra)

    def bash_failed(self, now, tool_use_id, command, error):
        return self.hook("post-tool-failure", "PostToolUseFailure", now, tool_name="Bash", tool_use_id=tool_use_id,
                         tool_input={"command": command}, error=error, is_interrupt=False)

    def test_c5_commit_is_a_key_moment_and_status_is_not(self):
        self.fixture()
        common = self.common_db()
        self.assertEqual(self.bash_done(at(60), "toolu_1", "cd /r && git commit -m x")[:2], (0, ""))
        self.assertEqual(self.bash_done(at(61), "toolu_2", "git status")[:2], (0, ""))
        self.assertEqual(self.rows(common, "SELECT sid, tool_use_id, ts, type, detail FROM key_moments"),
                         [{"sid": SID, "tool_use_id": "toolu_1", "ts": ms(60), "type": "commit",
                           "detail": "cd /r && git commit -m x"}])
        self.assertEqual(self.rows(common, "SELECT id FROM jobs WHERE type = 'distill'"), [])

    def test_c5_guard_block_row_and_guard_line_job(self):
        project_id = self.fixture()
        common = self.common_db()
        code, out, _ = self.bash_failed(at(60), "toolu_3", "git push --force origin main", GUARD_ERROR)
        self.assertEqual((code, out), (0, ""))
        rows = self.rows(common, "SELECT * FROM guard_blocks")
        self.assertEqual(len(rows), 1)
        row = rows[0]
        self.assertIn(row.pop("alternative"), (None, ""))
        self.assertEqual(row, {"tool_use_id": "toolu_3", "project_id": project_id, "tool": "Bash", "guard": "dcg",
                               "reason": "force push is not allowed", "shape": "git push --force origin main",
                               "sid": SID, "agent_id": None, "ts": ms(60)})
        self.assertEqual(self.rows(common, "SELECT type FROM key_moments WHERE tool_use_id = 'toolu_3'"),
                         [{"type": "guard"}])
        self.assertEqual(self.rows(common, "SELECT type, project_id, status FROM jobs"),
                         [{"type": "guard_line", "project_id": project_id, "status": "queued"}])
        self.assertEqual([e.get("guard") for e in self.events("guard_block")], ["dcg"])

        # A plain failed command is no guard block and no build failure.
        self.assertEqual(self.bash_failed(at(61), "toolu_4", "git push", "Exit code 1")[:2], (0, ""))
        self.assertEqual(len(self.rows(common, "SELECT tool_use_id FROM guard_blocks")), 1)
        # A failed build is a key moment.
        self.assertEqual(self.bash_failed(at(62), "toolu_5", "go test ./...", "Exit code 1")[:2], (0, ""))
        self.assertEqual(self.rows(common, "SELECT type FROM key_moments WHERE tool_use_id = 'toolu_5'"),
                         [{"type": "build_fail"}])

    def test_c5_subagent_commit_goes_to_the_spool(self):
        self.fixture()
        common = self.common_db()
        spool = os.path.join(self.home, "spool")
        before = self.rows(common, "SELECT * FROM sessions")
        code, out, _ = self.bash_done(at(60), "toolu_6", "git commit -m x", agent_id="a1", agent_type="general-purpose")
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(self.rows(common, "SELECT tool_use_id FROM key_moments"), [])
        self.assertEqual(self.rows(common, "SELECT * FROM sessions"), before)
        files = [n for n in os.listdir(spool) if n.endswith(".json")]
        self.assertEqual(len(files), 1)
        self.assertEqual(mode(os.path.join(spool, files[0])), 0o600)
        with open(os.path.join(spool, files[0]), encoding="utf-8") as f:
            records = json.load(f)
        self.assertEqual([r["type"] for r in records], ["key_moment"])
        self.assertEqual((records[0]["payload"]["sid"], records[0]["payload"]["tool_use_id"],
                          records[0]["payload"]["type"]), (SID, "toolu_6", "commit"))
        self.assertEqual([e.get("result") for e in self.events("hook") if e.get("agent_id") == "a1"], ["subagent"])

        code, _, err = self.pa("nightly", "--no-backup", now=at(120))
        self.assertEqual(code, 0, err)
        self.assertEqual(self.rows(common, "SELECT sid, type FROM key_moments"), [{"sid": SID, "type": "commit"}])


if __name__ == "__main__":
    unittest.main()
