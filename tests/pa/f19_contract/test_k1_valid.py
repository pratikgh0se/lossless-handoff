"""K1-D and K1-G: valid files still count; a hook-written receipt with no item is valid."""
from f19_helper import F19Case, SID, ms, item_ids

OTHER_RECEIPT = "01" + "9" * 24
NEW = "sess-f19-0002"


class ValidFiles(F19Case):
    def locked_chat(self, second=120):
        self.fixture()
        line, digest = self.entry(2, ms(second))
        self.lock()
        return line, digest

    def after_lock(self):
        """The lock is free: the next hook prints nothing and replays every file; no file is bad."""
        self.unlock()
        self.assertEqual(self.prompt(300), "")
        self.assertEqual(self.spool_names(), [])
        self.assertEqual(self.spool_names(bad=True), [])
        self.assertEqual(self.events("spool_bad"), [])

    def test_k1_d_valid_file_counts_and_is_replayed(self):
        _, digest = self.locked_chat()
        name, _ = self.plant([self.receipt(items=[("LH-D2", digest)]), self.key_moment(300)])
        self.assertEqual(self.prompt(180), "")
        self.assertEqual(self.fresh_receipts(), [])
        self.after_lock()
        self.assertNotIn(name, self.spool_names())
        self.assertEqual(self.d2_rows(), [{"hook": "prompt", "cycle": 1}])
        km = self.rows("SELECT detail FROM key_moments")
        self.assertEqual([len(r["detail"]) for r in km], [300])

    def test_k1_d_a_session_record_makes_a_chain_for_a_later_receipt(self):
        _, digest = self.locked_chat()
        self.plant([self.session(NEW, NEW), self.receipt(hook="start", chain=NEW, sid=NEW),
                    self.receipt(items=[("LH-D2", digest)])])
        self.assertEqual(self.prompt(180), "")
        self.after_lock()
        self.assertEqual(self.rows("SELECT cycle, provisional FROM chains WHERE chain = ?", (NEW,)),
                         [{"cycle": 1, "provisional": 1}])

    def test_k1_d_spooled_start_receipt_sets_cycle_and_start_time(self):
        self.locked_chat()
        line3, _ = self.entry(3, ms(170))
        self.plant([self.receipt(hook="start", cycle=2, second=150)])
        block = self.prompt(180)
        self.assertEqual(self.change_lines(block), [line3])
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"], item_ids(r)) for r in recs], [("prompt", 2, ["LH-D3"])])

    def test_k1_d_spooled_start_receipt_sets_started(self):
        self.new_env()
        self.capture_fixture()
        line, _ = self.entry(2, ms(120))
        self.lock()
        self.plant([self.receipt(hook="start", cycle=1, second=100)])
        block = self.prompt(180)
        self.assertEqual(self.change_lines(block), [line])
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"]) for r in recs], [("prompt", 1)])

    def test_k1_d_cycles_across_files(self):
        # (a) three start hooks under one lock spool the cycles 2, 3, 4.
        self.fixture()
        self.lock()
        cycles = []
        for second in (120, 130, 140):
            self.assertTrue(self.start(second, "resume").startswith("[Plot Armor]"))
            cycles += [(r["hook"], r["cycle"]) for r in self.fresh_receipts()]
        self.assertEqual(cycles, [("start", 2), ("start", 3), ("start", 4)])
        line, _ = self.entry(2, ms(150))
        self.assertEqual(self.change_lines(self.prompt(180)), [line])
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"], item_ids(r)) for r in recs], [("prompt", 4, ["LH-D2"])])
        self.after_lock()
        self.assertEqual(self.chain_cycle(), 4)
        # (b) two planted files with the cycles 2 and 3.
        self.new_env()
        self.locked_chat()
        line3, _ = self.entry(3, ms(170))
        self.plant([self.receipt(hook="start", cycle=2, second=100)])
        self.plant([self.receipt(hook="start", cycle=3, second=150)])
        self.assertEqual(self.change_lines(self.prompt(180)), [line3])
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"], item_ids(r)) for r in recs], [("prompt", 3, ["LH-D3"])])

    def test_k1_d_own_spooled_receipt_counts(self):
        line, digest = self.locked_chat()
        self.plant([self.receipt(items=[("LH-D2", digest)], delivery={"receipt": OTHER_RECEIPT})])
        self.prints_d2(line)
        self.assertEqual(self.prompt(190), "")

    def test_k1_d_valid_file_beside_a_refused_file(self):
        line2, d2 = self.locked_chat()
        _, d3 = self.entry(3, ms(125))
        self.plant([self.receipt(items=[("LH-D2", d2)], delivery={"receipt": OTHER_RECEIPT})])
        self.plant([self.receipt(items=[("LH-D3", d3)])])
        self.assertEqual(self.change_lines(self.prompt(180)), [line2])

    def test_k1_g_hook_receipt_with_no_item_is_valid_and_counts(self):
        # 1: the chat with no entry.
        self.fixture(entries=False)
        self.lock()
        self.assertTrue(self.start(120, "resume").startswith("[Plot Armor]"))
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"], r["items"], r["deliveries"]) for r in recs],
                         [("start", 2, "[]", [])])
        line, _ = self.entry(2, ms(150))
        self.assertEqual(self.change_lines(self.prompt(180)), [line])
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"]) for r in recs], [("prompt", 2)])
        self.after_lock()
        got = sorted((r["hook"], r["cycle"]) for r in self.rows("SELECT hook, cycle FROM receipts"))
        self.assertEqual(got, [("prompt", 2), ("start", 1), ("start", 2)])
        self.assertEqual(self.chain_cycle(), 2)
        # 2: the session with no start receipt and no entry.
        self.new_env()
        self.capture_fixture(entries=False)
        self.lock()
        self.assertTrue(self.start(120, "resume").startswith("[Plot Armor]"))
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"]) for r in recs], [("start", 1)])
        line, _ = self.entry(2, ms(150))
        self.assertEqual(self.change_lines(self.prompt(180)), [line])
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"]) for r in recs], [("prompt", 1)])
        self.after_lock()
        got = sorted((r["hook"], r["cycle"]) for r in self.rows("SELECT hook, cycle FROM receipts"))
        self.assertEqual(got, [("prompt", 1), ("start", 1)])

    def test_k1_g_block_with_only_the_handoff_reminder_has_a_valid_receipt(self):
        self.fixture()
        self.lock()
        block = self.prompt(180, text="do handoff")
        self.assertIn("Owner asked for a handoff", block)
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["deliveries"]) for r in recs], [("prompt", [])])
        self.after_lock()
        self.assertEqual(len(self.rows("SELECT id FROM receipts WHERE hook = 'prompt'")), 1)
