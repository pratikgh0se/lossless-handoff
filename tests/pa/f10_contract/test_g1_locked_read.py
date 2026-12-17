"""Step 1 (G1-A to G1-D): the prompt hook reads with a 40 ms wait and skips a locked prompt."""
import glob
import json
import os

from f10_helper import F10Case, HEAD, stamp

SID = "sess-g1-0001"
ROUNDS = 5


class G1(F10Case):
    def fixture(self):
        self.chat(SID, 60)
        self.line = self.add_important(self.db, 1, "rotate the access logs weekly", stamp(120) + ".000Z")

    def test_g1_a_wait_is_40_ms(self):
        self.fixture()
        times = [self.locked_round(n, 180 + 10 * n)[2] for n in range(ROUNDS)]
        self.assertLess(min(times), 0.150)

    def test_g1_b_c_locked_read_skips_and_nothing_is_lost(self):
        self.fixture()
        before = len(self.events())
        for n in range(ROUNDS):
            code, out, _ = self.locked_round(n, 180 + 10 * n)
            self.assertEqual((code, out), (0, ""))
        new = self.events()[before:]
        hooks = [e for e in new if e.get("ev") == "hook" and e.get("event") == "prompt"]
        self.assertEqual([e.get("result") for e in hooks], ["empty"] * ROUNDS)
        self.assertEqual([e for e in new if e.get("ev") == "error"], [])
        skipped = [e for e in new if e.get("ev") == "prompt_skipped"]
        self.assertEqual(len(skipped), ROUNDS)
        for e in skipped:
            self.assertEqual((e.get("why"), e.get("sid"), e.get("chain"), e.get("cycle"), e.get("items")),
                             ("read_busy", SID, SID, 1, []))
        common = self.common_db()
        self.assertEqual(self.rows(common, "SELECT id FROM receipts WHERE hook = 'prompt'"), [])
        self.assertEqual(self.rows(common, "SELECT item FROM deliveries WHERE hook = 'prompt'"), [])
        stored = self.rows(common, "SELECT source_id FROM owner_inputs WHERE source_id LIKE 'prompt:g1p%'")
        self.assertEqual(sorted(r["source_id"] for r in stored),
                         sorted("prompt:g1p%d" % n for n in range(ROUNDS)))
        for spool in glob.glob(os.path.join(self.home, "spool", "*.json")):
            with open(spool, encoding="utf-8") as f:
                self.assertNotIn("receipt", [r.get("type") for r in json.load(f)])
        # G1-C: with the file free the next prompt delivers the entry once.
        block = self.p(9, 300)
        self.assertEqual(block, HEAD + self.marker_of(block) + "\n\n" + self.line)
        receipts = self.rows(common, "SELECT marker FROM receipts WHERE hook = 'prompt'")
        self.assertEqual(len(receipts), 1)
        rows = self.rows(common, "SELECT form, hook, cycle FROM deliveries WHERE item = 'LH-D1' "
                                 "AND hook = 'prompt'")
        self.assertEqual(rows, [{"form": "full", "hook": "prompt", "cycle": 1}])
        self.assertEqual(len([e for e in self.events() if e.get("ev") == "prompt_skipped"]), ROUNDS)
        self.assertEqual(self.p(10, 310), "")

    def test_g1_d_free_file_works_as_before(self):
        self.fixture()
        block = self.p(1, 180)
        self.assertEqual(block, HEAD + self.marker_of(block) + "\n\n" + self.line)
        self.assertEqual(len(self.rows(self.common_db(), "SELECT id FROM receipts WHERE hook = 'prompt'")), 1)
        self.assertEqual(self.p(2, 190), "")
        self.assertEqual(self.events("prompt_skipped"), [])
        hooks = [e for e in self.events("hook") if e.get("event") == "prompt"]
        self.assertEqual([e.get("result") for e in hooks], ["printed", "empty"])
