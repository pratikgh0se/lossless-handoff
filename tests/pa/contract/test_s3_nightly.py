import json
import os
import random
import unittest

from pa_helper import (Case, NOW, execute, insert, ms, norm, query, sha256, shift, ulid)


class Nightly(Case):
    def nightly(self):
        r = self.ok("nightly", "--no-backup")
        self.assertEqual(r.out, "")
        return r

    # ---- claims ----------------------------------------------------------
    def prepare_claims(self):
        self.boot()
        self.root = self.repo("lossless-handoff")
        self.make_project(self.root, "LH")

    def claim(self, name, age, applied):
        insert(self.common, "consumed", source_id="popup:%s:0" % name, command="answer", target="*",
               ts=ms(shift(-age)), state="claimed", claim=name)
        if applied:
            insert(self.db("LH"), "applied", claim=name, ts=ms(shift(-age)))

    def state(self, name):
        rows = query(self.common, "SELECT state FROM consumed WHERE claim=?", (name,))
        return rows[0]["state"] if rows else None

    def test_s3a_applied_claim_becomes_done(self):
        self.prepare_claims()
        self.claim(ulid(1), 120, True)
        self.nightly()
        self.assertEqual(self.state(ulid(1)), "done")

    def test_s3a_unapplied_claim_is_released(self):
        self.prepare_claims()
        self.claim(ulid(2), 120, False)
        self.nightly()
        self.assertIsNone(self.state(ulid(2)))
        self.assertIn(ulid(2), [e.get("claim") for e in self.events("claim_released")])

    def test_s3a_young_claims_are_kept(self):
        self.prepare_claims()
        self.claim(ulid(3), 29, False)
        self.claim(ulid(4), 10, True)
        self.nightly()
        self.assertEqual(self.state(ulid(3)), "claimed")
        self.assertEqual(self.state(ulid(4)), "claimed")

    def test_s3a_claim_just_over_the_age_is_handled(self):
        self.prepare_claims()
        self.claim(ulid(5), 31, False)
        self.nightly()
        self.assertIsNone(self.state(ulid(5)))

    # ---- spool -----------------------------------------------------------
    def spool(self, n, records):
        path = os.path.join(self.pa_home, "spool", ulid(n) + ".json")
        with open(path, "w") as f:
            json.dump(records, f)
        os.chmod(path, 0o600)
        return path

    def chain(self, name="chain-a"):
        insert(self.common, "chains", chain=name, cycle=0, created_at=ms(shift(-60)), provisional=0)

    def session_payload(self, sid="chain-a", cwd="/r"):
        return {"sid": sid, "chain": sid, "pred_sid": None, "transcript": "/r/%s.jsonl" % sid,
                "cwd": cwd, "started_at": ms(shift(-30)), "ended_at": None,
                "last_hook_at": ms(shift(-30)), "interactive": 1, "distill_off": 0,
                "distill_fail_off": None, "distill_fails": 0, "last_key_moment_distill": None}

    def input_payload(self, source_id, words, offset=-30, sid="chain-a"):
        return {"source_id": source_id, "sid": sid, "chain": sid, "kind": "typed", "words": words,
                "question": "", "labels": "", "paste_suspect": 0, "text_sha": sha256(norm(words)),
                "ts": ms(shift(offset)), "confirmed": 0}

    def rows(self, table):
        return query(self.common, "SELECT * FROM %s" % table)

    def test_s3b_replay_writes_both_rows(self):
        self.boot()
        self.chain()
        path = self.spool(1, [
            {"type": "session", "payload": self.session_payload()},
            {"type": "owner_input", "payload": self.input_payload("prompt:one", "hello there")}])
        self.nightly()
        sessions = self.rows("sessions")
        self.assertEqual([s["sid"] for s in sessions], ["chain-a"])
        self.assertEqual(sessions[0]["cwd"], "/r")
        inputs = self.rows("owner_inputs")
        self.assertEqual([(i["source_id"], i["words"]) for i in inputs], [("prompt:one", "hello there")])
        self.assertFalse(os.path.exists(path))
        self.assertTrue(self.events("spool_replay"))

    def test_s3c_existing_natural_keys_add_no_row(self):
        self.boot()
        self.chain()
        insert(self.common, "sessions", **self.session_payload())
        insert(self.common, "owner_inputs", **self.input_payload("prompt:one", "hello there"))
        path = self.spool(1, [
            {"type": "session", "payload": self.session_payload(cwd="/other")},
            {"type": "owner_input", "payload": self.input_payload("prompt:one", "hello there")}])
        self.nightly()
        self.assertEqual(len(self.rows("sessions")), 1)
        self.assertEqual(len(self.rows("owner_inputs")), 1)
        self.assertFalse(os.path.exists(path))

    def test_s3c_same_text_within_five_seconds_adds_no_row(self):
        self.boot()
        self.chain()
        insert(self.common, "owner_inputs", **self.input_payload("prompt:one", "same words", -30))
        path = self.spool(1, [{"type": "owner_input",
                               "payload": self.input_payload("tx:two", "same words", -27)}])
        self.nightly()
        self.assertEqual([i["source_id"] for i in self.rows("owner_inputs")], ["prompt:one"])
        self.assertFalse(os.path.exists(path))

    def test_s3c_same_text_later_adds_a_row(self):
        self.boot()
        self.chain()
        insert(self.common, "owner_inputs", **self.input_payload("prompt:one", "same words", -60))
        self.spool(1, [{"type": "owner_input",
                        "payload": self.input_payload("tx:two", "same words", -30)}])
        self.nightly()
        self.assertEqual(len(self.rows("owner_inputs")), 2)

    def test_s3d_limit_and_order(self):
        self.boot()
        self.chain()
        order = list(range(1, 206))
        random.Random(5).shuffle(order)
        for n in order:
            self.spool(n, [{"type": "owner_input",
                            "payload": self.input_payload("prompt:%d" % n, "message number %d" % n)}])
        spool = os.path.join(self.pa_home, "spool")
        self.nightly()
        self.assertEqual(sorted(os.listdir(spool)), [ulid(n) + ".json" for n in range(201, 206)])
        self.assertEqual(len(self.rows("owner_inputs")), 200)
        self.nightly()
        self.assertEqual(os.listdir(spool), [])
        self.assertEqual(len(self.rows("owner_inputs")), 205)

    def test_s3e_skipped_parts_are_logged(self):
        r = self.run_pa("nightly", "--no-backup")
        self.assertEqual(r.rc, 0)
        self.assertEqual(r.out, "")
        self.assertTrue(os.path.exists(self.common))
        self.assertGreaterEqual(len(self.events("nightly_part_skipped")), 8)

    def test_s3e_newer_schema_exits_three(self):
        self.boot()
        higher = self.version() + 1
        execute(self.common, "PRAGMA user_version=%d" % higher)
        self.assertEqual(self.run_pa("nightly", "--no-backup").rc, 3)
        self.assertEqual(self.version(), higher)

    def test_s3e_nothing_written_outside_pa_home(self):
        before = self.listing(self.claude, self.home, self.work)
        self.nightly()
        self.assertEqual(self.listing(self.claude, self.home, self.work), before)


if __name__ == "__main__":
    unittest.main()
