"""K1-A, K1-B, K1-C and K1-E: a refused file counts for nothing, and the reader moves nothing."""
from f19_helper import F19Case, SID, ms

OTHER_RECEIPT = "01" + "9" * 24


class RefusedFiles(F19Case):
    def d2_case(self, build, why):
        """A file set that the replay refuses; the locked prompt hook still prints LH-D2 (K1-A, K1-C, K1-E)."""
        self.new_env()
        self.fixture()
        line, digest = self.entry(2, ms(120))
        before = self.chain_cycle()
        self.lock()
        planted, rids = [], []
        for records in build(digest):
            planted.append(self.plant(records))
            rids += self.ids_of(records)
        self.prints_d2(line)
        self.e1(planted, rids, before)
        block = self.e2([(n, why) for n, _ in planted], 1)
        self.assertEqual(block, "")
        self.assertEqual(self.d2_rows(), [{"hook": "prompt", "cycle": 1}])

    def test_k1_a_refused_receipt_hides_no_item(self):
        def one(**kw):
            return lambda d: [[self.receipt(items=[("LH-D2", d)], **kw)]]

        self.d2_case(one(delivery={"chain": "other-chain-z"}), "receipt_chain")
        self.d2_case(one(delivery={"receipt": OTHER_RECEIPT}), "receipt_chain")
        self.d2_case(one(delivery={"hook": "start"}), "receipt_chain")
        self.d2_case(one(cycle=2, delivery={"cycle": 1}), "receipt_chain")
        unknown = "sess-f19-unknown"
        self.d2_case(lambda d: [[self.receipt(hook="start", chain=unknown, sid=unknown),
                                 self.receipt(items=[("LH-D2", d)])]], "receipt_chain")
        self.d2_case(lambda d: [[self.receipt(items=[("LH-D2", d)]),
                                 self.receipt(hook="start", chain=unknown, sid=unknown)]], "receipt_chain")

    def test_k1_b_refused_start_receipt_moves_no_cycle_and_no_start_time(self):
        # 1: cycle 3 above stored 1 + 1, ts 10:30:00.
        self.d2_case(lambda d: [[self.receipt(hook="start", cycle=3, second=1800)]], "receipt_cycle")
        # 2: a delivery row of another receipt id.
        self.d2_case(lambda d: [[self.receipt(hook="start", cycle=2, second=1800, items=[("LH-D1", "b" * 64)],
                                              delivery={"receipt": OTHER_RECEIPT})]], "receipt_chain")

    def test_k1_b_refused_start_receipt_does_not_raise_the_cycle_of_a_new_start(self):
        # 3: a start hook under the lock gives its receipt cycle 2, not 6.
        self.new_env()
        self.fixture()
        self.entry(2, ms(120))
        self.lock()
        rec = self.receipt(hook="start", cycle=5, second=1800)
        planted = [self.plant([rec])]
        block = self.start(120, "resume")
        self.assertTrue(block.startswith("[Plot Armor]"))
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"]) for r in recs], [("start", 2)])
        self.e1(planted, [rec["payload"]["id"]], 1)
        self.e2([(planted[0][0], "receipt_cycle")], 2)

    def test_k1_b_refused_start_receipt_does_not_set_started(self):
        # 4: a session with no start receipt still gets the deferred start block.
        self.new_env()
        self.capture_fixture()
        self.lock()
        rec = self.receipt(hook="start", cycle=1)
        records = [rec, self.key_moment(301)]
        planted = [self.plant(records)]
        block = self.prompt(180)
        self.assertNotEqual(block, "")
        self.assertFalse(block.startswith("[Plot Armor] changes from other chats"))
        self.assertEqual(self.event_name, "UserPromptSubmit")
        recs = self.fresh_receipts()
        self.assertEqual([(r["hook"], r["cycle"]) for r in recs], [("start", 1)])
        self.e1(planted, [rec["payload"]["id"]], 0)
        self.e2([(planted[0][0], "bad_record")], 1)

    def test_k1_c_one_refused_record_of_another_type_refuses_the_file(self):
        self.d2_case(lambda d: [[self.receipt(items=[("LH-D2", d)]), self.key_moment(301)]], "bad_record")
        self.d2_case(lambda d: [[self.key_moment(301), self.receipt(items=[("LH-D2", d)])]], "bad_record")
        self.d2_case(lambda d: [[self.receipt(items=[("LH-D2", d)]),
                                 self.session("sess-f19-new", SID)]], "bad_record")

    def test_k1_c_a_refused_file_leaves_nothing_for_a_later_file(self):
        self.new_env()
        self.fixture()
        line, _ = self.entry(2, ms(120))
        self.lock()
        first = self.plant([self.receipt(hook="start", cycle=2, second=1680), self.key_moment(301)])
        second = self.plant([self.receipt(hook="start", cycle=3, second=1800)])
        self.prints_d2(line)
        self.unlock()
        self.prompt(300)
        self.assertEqual(self.spool_names(), [])
        self.assertEqual(self.spool_names(bad=True), sorted([first[0], second[0]]))
        self.assertEqual(self.chain_cycle(), 1)
