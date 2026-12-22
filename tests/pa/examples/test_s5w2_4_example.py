"""Example test of step 4 of s5-scan-guard (contract clauses W2-4A to W2-4C, W2-4E, W2-4G).

A scan job also reads the subagent files `<sid>/subagents/agent-<id>.jsonl` next to the main transcript.

1. A blocked call and a commit in a subagent file give rows with the parent session id; the guard block
   has the `agent_id` of the file; the file has its own cursor row with the parent session id.
2. A typed record in a subagent file gives no owner input. A file with another name, and a `subagents`
   folder that is a link to a place outside the projects folder, give no row and no cursor row.

No test of this file reads the column `alternative` (step 5) or an entry of origin guard (step 6). The mode
is capture (contract ruling A9).
The binary before this work leaves a scan job queued.
"""
import json
import os
import unittest

from test_s5w2_1_example import SID, SID2, W2Case, ms, pair

BLOCKED = "deploy --prod /srv/app/build 123 'to prod' deadbeef1234"
SHAPE = 'deploy --prod /…/build N "…" H'
ERROR = "PreToolUse:Bash hook error: BLOCKED by dcg deploy\nreason: a deploy to prod needs the owner\nmore text"


class S5W2Step4Example(W2Case):
    def sub_folder(self, sid=SID):
        return os.path.join(os.path.dirname(self.paths[sid]), sid, "subagents")

    def write(self, path, records):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(dict(r, isSidechain=True)) + "\n")
        return path

    def cursor_of(self, path):
        rows = self.rows(self.common_db(), "SELECT path, sid, off FROM scan_cursors")
        return [(r["sid"], r["off"]) for r in rows if os.path.realpath(r["path"]) == os.path.realpath(path)]

    def block(self, tool_id):
        return self.rows(self.common_db(), "SELECT * FROM guard_blocks WHERE tool_use_id = ?", (tool_id,))

    def moment(self, tool_id):
        return self.rows(self.common_db(), "SELECT sid, type FROM key_moments WHERE tool_use_id = ?", (tool_id,))

    def test_w4_rows_of_a_subagent_file_have_the_parent_sid_and_the_agent_id(self):
        self.session()
        path = self.write(os.path.join(self.sub_folder(), "agent-a1b2.jsonl"),
                          pair("toolu_sg1", BLOCKED, ERROR, True, ts=ms(10))
                          + pair("toolu_sc1", "git commit -m 'in the subagent'", "[main abc1234] x", ts=ms(11)))
        self.scan(1)
        rows = self.block("toolu_sg1")
        self.assertEqual(len(rows), 1)
        self.assertEqual([rows[0][k] for k in ("project_id", "tool", "guard", "shape", "sid", "agent_id", "ts")],
                         [self.project_id, "Bash", "dcg", SHAPE, SID, "a1b2", ms(10)])
        self.assertEqual(self.moment("toolu_sg1"), [{"sid": SID, "type": "guard"}])
        self.assertEqual(self.moment("toolu_sc1"), [{"sid": SID, "type": "commit"}])
        self.assertEqual(self.cursor_of(path), [(SID, os.path.getsize(path))])
        self.assertEqual(self.cursor(), self.size())

    def test_w4_no_owner_input_no_wrong_name_and_no_link_to_outside(self):
        self.session()
        words = "the subagent brief says always deploy on fridays"
        typed = self.typed_record(SID, self.root, words, "p-sub", "u-sub", ms(9))
        good = self.write(os.path.join(self.sub_folder(), "agent-ok1.jsonl"),
                          [typed] + pair("toolu_ok1", BLOCKED, ERROR, True, ts=ms(10)))
        wrong = self.write(os.path.join(self.sub_folder(), "notes.jsonl"), pair("toolu_wn1", BLOCKED, ERROR, True))
        # A second session whose `subagents` folder is a link to a folder outside the projects folder.
        self.session(SID2, "the second chat talks about the changelog only")
        outside = os.path.join(self.t, "outside")
        linked = self.write(os.path.join(outside, "agent-out1.jsonl"), pair("toolu_ln1", BLOCKED, ERROR, True))
        os.makedirs(os.path.join(os.path.dirname(self.paths[SID2]), SID2))
        os.symlink(outside, self.sub_folder(SID2))
        self.scan(1)
        self.scan(2, SID2)
        self.assertEqual(len(self.block("toolu_ok1")), 1)                     # the good file was read
        self.assertEqual(self.rows(self.common_db(), "SELECT source_id FROM owner_inputs WHERE source_id IN (?, ?)",
                                   ("prompt:p-sub", "tx:u-sub")), [])
        self.assertEqual(self.cursor_of(good), [(SID, os.path.getsize(good))])
        for tool_id, path in (("toolu_wn1", wrong), ("toolu_ln1", linked),
                              ("toolu_ln1", os.path.join(self.sub_folder(SID2), "agent-out1.jsonl"))):
            self.assertEqual(self.block(tool_id), [], tool_id)
            self.assertEqual(self.moment(tool_id), [], tool_id)
            self.assertEqual([r for r in self.rows(self.common_db(), "SELECT path FROM scan_cursors")
                              if r["path"] == path], [], path)
        self.assertEqual(self.rows(self.common_db(), "SELECT interactive FROM sessions WHERE sid = ?", (SID,)),
                         [{"interactive": 1}])


if __name__ == "__main__":
    unittest.main()
