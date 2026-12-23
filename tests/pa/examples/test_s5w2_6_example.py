"""Example test of step 6 of s5-scan-guard (contract clauses W2-6A to W2-6G).

A `guard_line` job keeps one active dead-end entry for each (project, guard) in the project file, with
the text of LLD 8.2.

0. A job with no block writes no entry; the project file may be missing then.
5. An archived guard entry is kept unchanged and gets no second entry; the job logs `guard_line_skip`.
1. One entry per guard, with the fixed columns. The shape and the alternative of a reason come from its
   oldest block that has an alternative.
2. The top 3 reasons by block count; between equal counts the reason with the newer block comes first.
3. The text is at most 300 bytes; parts of 92, 91 and 91 bytes for guard `dcg` give exactly 300 bytes with
   the first part cut to 91 bytes.
4. A new block of a known reason, also with a new shape, changes nothing; a new reason in the top 3 gives
   `rev` + 1 on the same entry.

The tests seed `guard_blocks` rows (contract ruling A1). The mode is capture.
The binary before this work leaves a guard_line job queued.
"""
import json
import os
import unittest

from test_s5w2_1_example import SID, W2Case, at, ms

HEAD = "Guard dcg blocks here: "
WHY = "Code-recorded guard blocks."


class S5W2Step6Example(W2Case):
    def setUp(self):
        super().setUp()
        self.n = 0

    def block(self, reason, shape, alt=None, ts=None, guard="dcg"):
        # One guard_blocks row that the test writes (ruling A1).
        self.n += 1
        row = {"tool_use_id": "toolu_w6_%03d" % self.n, "project_id": self.project_id, "tool": "Bash", "guard": guard,
               "reason": reason, "shape": shape, "alternative": alt, "sid": SID, "ts": ts or ms(self.n)}
        keys = list(row)
        self.execute(self.common_db(), "INSERT INTO guard_blocks (%s) VALUES (%s)"
                     % (",".join(keys), ",".join("?" * len(keys))), [row[k] for k in keys])

    def entries(self, guard="dcg", status="active"):
        db = self.project_db(self.root)
        if not os.path.isfile(db):
            return []        # a job with no block makes no project file (contract ruling A15)
        return self.rows(db, "SELECT * FROM entries WHERE origin = 'guard' AND (status = ? OR ? IS NULL) "
                             "AND substr(text, 1, ?) = ?", (status, status, len("Guard %s blocks here: " % guard),
                                                            "Guard %s blocks here: " % guard))

    def test_w6_one_entry_per_guard_with_the_example_of_the_oldest_block_that_has_an_alternative(self):
        self.session()
        self.block("a deploy to prod needs the owner", "deploy --prod /…/one")
        self.block("a deploy to prod needs the owner", "deploy --prod /…/two", "deploy --staging /…/two")
        self.block("a deploy to prod needs the owner", "deploy --prod /…/three", "deploy --staging /…/three")
        self.block("force push is not allowed", "git push --force origin H", guard="gitguard")
        self.guard_line(1)
        rows = self.entries()
        self.assertEqual(len(rows), 1)
        e = rows[0]
        self.assertEqual(e["text"], HEAD + "a deploy to prod needs the owner (e.g. deploy --prod /…/two; "
                                           "worked instead: deploy --staging /…/two)")
        self.assertEqual([e[k] for k in ("kind", "priority", "trust", "status", "hold", "why", "changed_chain", "rev")],
                         ["dead_end", "normal", "code", "active", 0, WHY, "code", 1])
        self.assertTrue(e["id"].startswith("LH-D"))
        other = self.entries("gitguard")
        self.assertEqual([r["text"] for r in other],
                         ["Guard gitguard blocks here: force push is not allowed (e.g. git push --force origin H)"])

    def test_w6_a_job_with_no_block_writes_no_entry(self):
        self.session()
        self.guard_line(1)
        self.assertEqual(self.entries(), [])        # the project file may be missing
        self.block("a deploy to prod needs the owner", "deploy --prod /…/one")
        self.guard_line(2, now=at(240))
        self.assertEqual(len(self.entries()), 1)    # a job with a block makes the file

    def test_w6_top_3_reasons_by_count_and_ties_by_the_newest_block(self):
        self.session()
        for reason, count in (("reason alpha", 3), ("reason beta", 2), ("reason gamma", 2), ("reason delta", 1)):
            for _ in range(count):
                self.block(reason, "run " + reason.split()[1])     # gamma has the newer blocks of the two ties
        self.guard_line(1)
        rows = self.entries()
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["text"], HEAD + "reason alpha (e.g. run alpha); reason gamma (e.g. run gamma); "
                                                 "reason beta (e.g. run beta)")

    def test_w6_parts_of_92_91_and_91_bytes_give_300_bytes(self):
        self.session()
        parts = []
        for letter, shape_letter, size, count in (("p", "s", 44, 3), ("q", "t", 43, 2), ("r", "u", 43, 1)):
            reason, shape = letter * size, shape_letter * 40
            for _ in range(count):
                self.block(reason, shape)
            parts.append("%s (e.g. %s)" % (reason, shape))
        self.assertEqual([len(p) for p in parts], [92, 91, 91])
        self.guard_line(1)
        rows = self.entries()
        self.assertEqual(len(rows), 1)
        want = HEAD + parts[0][:91] + "; " + parts[1] + "; " + parts[2]
        self.assertEqual(len(want.encode()), 300)
        self.assertEqual(rows[0]["text"], want)

    def test_w6_new_revision_only_when_the_text_changes(self):
        self.session()
        self.block("a deploy to prod needs the owner", "deploy --prod /…/one")
        self.guard_line(1)
        first = self.entries()
        self.assertEqual(len(first), 1)
        # A new block of the known reason with a new shape: the example stays the oldest block.
        self.block("a deploy to prod needs the owner", "deploy --prod /…/other")
        self.guard_line(2, now=at(240))
        self.assertEqual(self.entries(), first)
        # A new reason with more blocks enters the top 3 in front: the text changes.
        for _ in range(3):
            self.block("no release on a friday", "release --now")
        self.guard_line(3, now=at(360))
        third = self.entries()
        self.assertEqual(len(third), 1)
        self.assertEqual(third[0]["text"], HEAD + "no release on a friday (e.g. release --now); "
                                                  "a deploy to prod needs the owner (e.g. deploy --prod /…/one)")
        self.assertEqual((third[0]["id"], third[0]["num"], third[0]["created_at"], third[0]["rev"]),
                         (first[0]["id"], first[0]["num"], first[0]["created_at"], 2))
        self.assertNotEqual(third[0]["content_hash"], first[0]["content_hash"])
        self.assertEqual(third[0]["changed_chain"], "code")
        self.assertGreaterEqual(third[0]["changed_at"], ms(360))

    def test_w6_an_archived_guard_entry_is_kept_and_gets_no_second_entry(self):
        self.session()
        self.block("a deploy to prod needs the owner", "deploy --prod /…/one")
        self.guard_line(1)
        first = self.entries()
        self.assertEqual(len(first), 1)
        # The owner ended the entry. `pa restore` and `pa end` are not the subject: the test writes the status
        # (contract ruling A1).
        self.execute(self.project_db(self.root), "UPDATE entries SET status = 'archived' WHERE id = ?",
                     (first[0]["id"],))
        archived = self.entries(status=None)
        self.assertEqual([e["status"] for e in archived], ["archived"])
        for _ in range(3):
            self.block("no release on a friday", "release --now")      # a text change, if the entry were active
        self.block("force push is not allowed", "git push --force origin H", guard="gitguard")
        self.guard_line(2, now=at(240))
        self.assertEqual(self.entries(status=None), archived)          # one entry of any status, no column changed
        skips = [e for e in self.events("guard_line_skip") if e.get("entry_id") == first[0]["id"]]
        self.assertEqual([e.get("guard") for e in skips], ["dcg"])
        self.assertNotIn("release", json.dumps(skips))
        # Another guard of the same project is updated as usual.
        self.assertEqual(len(self.entries("gitguard")), 1)
        # Active again: the next job rebuilds the text.
        self.execute(self.project_db(self.root), "UPDATE entries SET status = 'active' WHERE id = ?",
                     (first[0]["id"],))
        self.guard_line(3, now=at(360))
        again = self.entries()
        self.assertEqual(len(again), 1)
        self.assertEqual((again[0]["id"], again[0]["rev"]), (first[0]["id"], 2))
        self.assertTrue(again[0]["text"].startswith(HEAD + "no release on a friday (e.g. release --now); "))


if __name__ == "__main__":
    unittest.main()
