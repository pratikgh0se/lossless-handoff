"""Example test of step 4 of s3-capture-hooks (contract clauses C4-A, C4-B, C4-D; rulings N10 to N12).

`pa nightly` repairs every provisional chain: a successor merges into the chain of the file with
the longest run, a tie ends in chain_unresolved, and no chain stays provisional (I7).
"""
import calendar
import json
import os
import time
import unittest

from pa_harness import PaCase

P, Q, S = "pred-0001", "sibl-0001", "succ-0001"
BOUNDARY = 600  # seconds after 10:00


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def epoch(seconds):
    return calendar.timegm(time.strptime(at(seconds), "%Y-%m-%dT%H:%M:%SZ"))


def line(record):
    return json.dumps(record, separators=(",", ":")) + "\n"


class S3Step4Example(PaCase):
    def path(self, sid):
        return os.path.join(self.claude, "projects", "-r", sid + ".jsonl")

    def rec(self, uuid, sid, when):
        return {"type": "assistant", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ms(when),
                "cwd": self.work, "message": {"role": "assistant", "content": [{"type": "text", "text": "ok"}]}}

    def boundary(self, sid):
        return {"type": "system", "subtype": "compact_boundary", "uuid": "b1", "parentUuid": None,
                "logicalParentUuid": "p2", "sessionId": sid, "timestamp": ms(BOUNDARY),
                "compactMetadata": {"trigger": "auto"}}

    def file(self, sid, records):
        os.makedirs(os.path.dirname(self.path(sid)), exist_ok=True)
        with open(self.path(sid), "w", encoding="utf-8") as f:
            f.write("".join(line(r) for r in records))
        stamp = epoch(BOUNDARY + 60)  # modified after boundary time - 1 hour (9.7 rule 4 c)
        os.utime(self.path(sid), (stamp, stamp))

    def chain(self, sid, started, provisional, cycle=0):
        common = self.common_db()
        self.execute(common, "INSERT INTO chains (chain, cycle, created_at, provisional) VALUES (?,?,?,?)",
                     (sid, cycle, ms(started), provisional))
        self.execute(common, "INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)"
                             " VALUES (?,?,?,?,?,?,1)", (sid, sid, self.path(sid), self.work, ms(started), ms(started)))

    def fixture(self, sibling_run):
        """P holds U (p2), the boundary and both copied records. Q, a sibling, holds sibling_run of them."""
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)
        meta = {"type": "ai-title", "sessionId": P, "aiTitle": "a chat"}
        copied = [self.boundary(P), self.rec("c1", P, BOUNDARY + 1), self.rec("c2", P, BOUNDARY + 2)]
        self.file(P, [meta, self.rec("p1", P, 0), self.rec("p2", P, 1)] + copied)
        self.file(Q, [meta, self.rec("p2", Q, 1)] + copied[:sibling_run])
        head = [meta, self.boundary(S), self.rec("c1", S, BOUNDARY + 1), self.rec("c2", S, BOUNDARY + 2)]
        self.file(S, head + [self.rec("o1", S, 2500), self.rec("o2", S, 2501)])
        self.chain(P, 0, 0, cycle=2)
        self.chain(Q, 30, 0)
        self.chain(S, 2400, 1, cycle=1)
        common = self.common_db()
        self.execute(common, "INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)"
                             " VALUES ('prompt:s1', ?, ?, 'typed', 'carry on', ?, ?)", (S, S, "d" * 64, ms(2450)))
        return sum(len(line(r).encode("utf-8")) for r in head)  # the offset after the line of c2

    def nightly(self):
        code, _, err = self.pa("nightly", "--no-backup", now="2026-12-02T12:00:00Z")
        self.assertEqual(code, 0, err)

    def test_c4_successor_merges_into_the_longest_run(self):
        after_run = self.fixture(sibling_run=2)  # Q holds b1 and c1: run 2; P has run 3
        self.nightly()
        common = self.common_db()
        self.assertEqual(self.rows(common, "SELECT chain, pred_sid, distill_off FROM sessions WHERE sid = ?", (S,)),
                         [{"chain": P, "pred_sid": P, "distill_off": after_run}])
        self.assertEqual(self.rows(common, "SELECT provisional, merged_into, forked_from FROM chains WHERE chain = ?", (S,)),
                         [{"provisional": 0, "merged_into": P, "forked_from": None}])
        self.assertEqual(self.rows(common, "SELECT cycle FROM chains WHERE chain = ?", (P,)), [{"cycle": 3}])
        self.assertEqual(self.rows(common, "SELECT chain FROM owner_inputs"), [{"chain": P}])
        self.assertEqual(self.rows(common, "SELECT sid, off FROM scan_cursors WHERE path = ?", (self.path(S),)),
                         [{"sid": S, "off": after_run}])
        merges = self.events("chain_merge")
        self.assertEqual([(e.get("old_chain"), e.get("new_chain")) for e in merges], [(P, S)])
        self.assertEqual(self.rows(common, "SELECT count(*) AS n FROM chains WHERE provisional = 1"), [{"n": 0}])
        jobs = self.rows(common, "SELECT type, status, attempts FROM jobs WHERE sid = ?", (S,))
        self.assertEqual(jobs, [{"type": "chain_repair", "status": "done", "attempts": 1}])

    def test_c4_tie_for_the_longest_run_is_not_merged(self):
        self.fixture(sibling_run=3)  # P and Q both hold b1, c1, c2
        self.nightly()
        common = self.common_db()
        self.assertEqual(self.rows(common, "SELECT chain, pred_sid FROM sessions WHERE sid = ?", (S,)),
                         [{"chain": S, "pred_sid": None}])
        self.assertEqual(self.rows(common, "SELECT provisional, merged_into, forked_from FROM chains WHERE chain = ?", (S,)),
                         [{"provisional": 0, "merged_into": None, "forked_from": None}])
        self.assertEqual(self.rows(common, "SELECT chain FROM owner_inputs"), [{"chain": S}])
        self.assertEqual([e.get("new_chain") for e in self.events("chain_unresolved")], [S])
        self.assertEqual(self.events("chain_merge"), [])


if __name__ == "__main__":
    unittest.main()
