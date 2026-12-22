"""Example test of step 5 of s5-scan-guard (contract clauses W2-5A, W2-5B, W2-5D, W2-5E).

`guard_blocks.alternative` = the next Bash tool use of the same file, within the next 5 tool uses of any
tool after the blocked one, that has a result without an error, normalised as `shape`.

1. A good Bash call after a block is its alternative. A failed one is skipped. A good one that is the 5th
   tool use after the block is used; one that is the 6th is not.
2. A block at the end of the file has no alternative yet. A later scan fills it and changes no other
   column.
3. When 5 tool uses with no good Bash call follow the block, a later good call does not fill it.

No test of this file reads an entry of origin guard (step 6). The mode is capture (contract ruling A9).
The binary before this work leaves a scan job queued.
"""
import unittest

from pa_harness import NOW_MS
from test_s5w2_1_example import SID, W2Case, at, ms, pair

BLOCKED = "deploy --prod /srv/app/build 123 'to prod' deadbeef1234"
ERROR = "PreToolUse:Bash hook error: BLOCKED by dcg deploy\nreason: a deploy to prod needs the owner\nmore text"
GOOD = "deploy --staging /srv/app/build 7"
GOOD_SHAPE = "deploy --staging /…/build N"


def read(tool_id, ts=NOW_MS):
    # A pair of another tool: it counts in the 5 tool uses and is never the alternative.
    return [{"type": "assistant", "uuid": "a-" + tool_id, "parentUuid": None, "sessionId": SID, "timestamp": ts,
             "cwd": "/r", "message": {"role": "assistant", "content": [
                 {"type": "tool_use", "id": tool_id, "name": "Read", "input": {"file_path": "/srv/app/README.md"}}]}},
            {"type": "user", "uuid": "r-" + tool_id, "parentUuid": "a-" + tool_id, "sessionId": SID, "timestamp": ts,
             "message": {"role": "user", "content": [
                 {"type": "tool_result", "tool_use_id": tool_id, "is_error": False, "content": "text"}]}}]


def empty(value):
    return value is None or value == ""


class S5W2Step5Example(W2Case):
    def block(self, tool_id):
        rows = self.rows(self.common_db(), "SELECT * FROM guard_blocks WHERE tool_use_id = ?", (tool_id,))
        self.assertEqual(len(rows), 1, tool_id)
        return rows[0]

    def test_w5_the_next_good_bash_call_within_5_tool_uses(self):
        self.session()
        records = pair("toolu_g1", BLOCKED, ERROR, True, ts=ms(10))
        records += pair("toolu_f1", "deploy --prod /srv/app/build 9", "exit status 1", True, ts=ms(11))   # failed
        records += pair("toolu_a1", GOOD, "deployed", ts=ms(12))                                       # used for g1
        records += pair("toolu_g2", BLOCKED, ERROR, True, ts=ms(13))
        for i in range(4):
            records += read("toolu_r2%d" % i, ms(14))
        records += pair("toolu_a2", GOOD, "deployed", ts=ms(15))                # the 5th tool use after g2: used
        records += pair("toolu_g3", BLOCKED, ERROR, True, ts=ms(16))
        for i in range(5):
            records += read("toolu_r3%d" % i, ms(17))
        records += pair("toolu_a3", GOOD, "deployed", ts=ms(18))                # the 6th tool use after g3: not used
        self.add(records)
        self.scan(1)
        self.assertEqual(self.block("toolu_g1")["alternative"], GOOD_SHAPE)
        self.assertEqual(self.block("toolu_g2")["alternative"], GOOD_SHAPE)
        self.assertTrue(empty(self.block("toolu_g3")["alternative"]))

    def test_w5_an_alternative_that_is_not_yet_in_the_file_is_filled_later(self):
        self.session()
        self.add(pair("toolu_g1", BLOCKED, ERROR, True, ts=ms(10)))
        self.scan(1)
        first = self.block("toolu_g1")
        self.assertTrue(empty(first["alternative"]))
        self.add(read("toolu_r1", ms(20)) + pair("toolu_a1", GOOD, "deployed", ts=ms(21)))
        self.scan(2, now=at(180))
        second = self.block("toolu_g1")
        self.assertEqual(second["alternative"], GOOD_SHAPE)
        self.assertEqual(dict(second, alternative=None), dict(first, alternative=None))

    def test_w5_a_complete_window_with_no_good_call_stays_empty(self):
        self.session()
        records = pair("toolu_g1", BLOCKED, ERROR, True, ts=ms(10))
        for i in range(5):
            records += read("toolu_r%d" % i, ms(11))
        self.add(records)
        self.scan(1)
        self.assertTrue(empty(self.block("toolu_g1")["alternative"]))
        self.add(pair("toolu_a1", GOOD, "deployed", ts=ms(30)))
        self.scan(2, now=at(180))
        self.assertTrue(empty(self.block("toolu_g1")["alternative"]))


if __name__ == "__main__":
    unittest.main()
