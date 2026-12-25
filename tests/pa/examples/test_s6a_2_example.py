"""Example test of step 2 of s6a-word-recall (contract clauses S6A2-A to S6A2-G).

An `index_words` job reads the new bytes of each chat file of its project and stores each message, masked,
in `msgs` and `msgs_fts`, with a cursor for each file in `files`.

1. One row for each typed user text and each assistant text. The tool blocks of one record are one row of
   role `tool`. `line` is the line number in the chat file, from 1. A record that is not a message gives no row.
2. A half line at the end of the file gives no row. The cursor `files.off` is the byte after the last whole
   line. The next job reads only the new lines.
3. A made-up key is stored as `[REDACTED:<kind>]`. No file under `recall/` holds the bytes of the key.

The binary before this work makes no index file.
"""
import json
import os
import unittest

from s6a_helper import S6Case, fake_keys

SID = "5f0c2a9e-1111-4222-8333-444455556666"


class S6A2Example(S6Case):
    def setUp(self):
        super().setUp()
        self.p = self.project("lossless-handoff", "LH")

    def test_s6a2_a_one_row_for_each_message(self):
        records = [
            self.user("where is the staging port written down", SID, self.p["root"], uuid="u-1"),
            self.assistant("The staging port is 9090.", SID, uuid="a-2",
                           tools=[("Bash", {"command": "grep -n port config.yaml"})]),
            self.tool_result("config.yaml:12: port: 9090", sid=SID, uuid="u-3"),
            {"type": "ai-title", "sessionId": SID, "aiTitle": "ports"},
            self.user("skip this one", SID, self.p["root"], uuid="u-5", isMeta=True),
            self.user("<command-name>/clear</command-name>", SID, self.p["root"], uuid="u-6"),
            self.user("deploy the gateway on friday\n<system-reminder>do not store this part</system-reminder>",
                      SID, self.p["root"], uuid="u-7", ts="2026-12-02T10:07:00.000Z"),
        ]
        path = self.chat(SID, self.p, records)
        self.index(self.p)
        rows = self.iq(self.p, "SELECT id, line, role, uuid, ts, text FROM msgs WHERE path = ? ORDER BY line, role",
                       (path,))
        self.assertEqual([(r["line"], r["role"], r["uuid"]) for r in rows],
                         [(1, "user", "u-1"), (2, "assistant", "a-2"), (2, "tool", "a-2"), (3, "tool", "u-3"),
                          (7, "user", "u-7")])
        text = {(r["line"], r["role"]): r["text"] for r in rows}
        self.assertEqual(text[(1, "user")], "where is the staging port written down")
        self.assertEqual(text[(2, "assistant")], "The staging port is 9090.")
        self.assertTrue(text[(2, "tool")].startswith("Bash {"))
        self.assertIn("grep -n port config.yaml", text[(2, "tool")])
        self.assertEqual(text[(3, "tool")], "config.yaml:12: port: 9090")
        self.assertEqual(text[(7, "user")], "deploy the gateway on friday")
        self.assertEqual(rows[-1]["ts"], "2026-12-02T10:07:00.000Z")
        self.assertEqual(self.fts(self.p, "friday"), [rows[-1]["id"]])
        size = os.path.getsize(path)
        self.assertEqual(self.iq(self.p, "SELECT sid, chain, agent, off, size FROM files WHERE path = ?", (path,)),
                         [{"sid": SID, "chain": SID, "agent": None, "off": size, "size": size}])

    def test_s6a2_c_half_line_and_the_next_job(self):
        first = self.user("the first whole line", SID, self.p["root"])
        second = json.dumps(self.user("the second line comes in two parts", SID, self.p["root"]),
                            separators=(",", ":"))
        # Line 2 gives no row. It is the last whole line at the first job: the next row must still get line 3.
        title = {"type": "ai-title", "sessionId": SID, "aiTitle": "two parts"}
        path = self.chat(SID, self.p, [first, title, second[:40]])
        whole = os.path.getsize(path) - 40
        self.index(self.p, 1)
        self.assertEqual(self.msgs(self.p, path), [(1, "user", "the first whole line")])
        self.assertEqual(self.iq(self.p, "SELECT off FROM files WHERE path = ?", (path,)), [{"off": whole}])
        before = self.iq(self.p, "SELECT * FROM msgs")
        self.write(path, [second[40:] + "\n", self.assistant("a third line", SID)])
        self.index(self.p, 2, now="2026-12-02T10:05:00Z")
        self.assertEqual(self.msgs(self.p, path), [(1, "user", "the first whole line"),
                                                   (3, "user", "the second line comes in two parts"),
                                                   (4, "assistant", "a third line")])
        self.assertEqual(self.iq(self.p, "SELECT * FROM msgs WHERE id = ?", (before[0]["id"],)), before)
        self.assertEqual(self.iq(self.p, "SELECT off FROM files WHERE path = ?", (path,)),
                         [{"off": os.path.getsize(path)}])

    def test_s6a2_f_a_key_is_masked_before_it_is_stored(self):
        keys = fake_keys()
        records, want = [], []
        for kind, plain, secret, masked in keys:
            records.append(self.user(plain, SID, self.p["root"]))
            want.append((len(records), "user", masked))
        # A key that crosses byte 4,000 of a tool block: the mask comes first, then the cut.
        kind, plain, secret, masked = keys[0]
        block = "x" * 3990 + " " + secret + " and more text after the key"
        records.append(self.tool_result(block, sid=SID))
        want.append((len(records), "tool", ("x" * 3990 + " [REDACTED:%s] and more text after the key" % kind)[:4000]))
        path = self.chat(SID, self.p, records)
        self.index(self.p)
        self.assertEqual(self.msgs(self.p, path), want)
        for name in os.listdir(self.recall_dir()):
            with open(os.path.join(self.recall_dir(), name), "rb") as f:
                data = f.read()
            for kind, plain, secret, masked in keys:
                self.assertNotIn(secret.encode("utf-8"), data, "%s holds a raw %s key" % (name, kind))


if __name__ == "__main__":
    unittest.main()
