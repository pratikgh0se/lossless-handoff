import os

from s3_helper import Case, at, mode


class Spool(Case):
    def base(self):
        e = self.new_env()
        for sid in ("sx", "sy"):
            e.seed_chain(sid, cycle=3)
            e.seed_session(sid)
        return e

    def assert_bad(self, e, name, why):
        bad = os.path.join(e.spool_dir(True), name)
        self.assertTrue(os.path.isfile(bad))
        self.assertFalse(os.path.exists(os.path.join(e.spool_dir(), name)))
        self.assertEqual(mode(bad), 0o600)
        self.assertEqual(mode(e.spool_dir(True)), 0o700)
        lines = [x for x in e.log("spool_bad") if x.get("file") == name]
        self.assertEqual([x.get("why") for x in lines], [why])
        self.assertTrue(any(name in repr(x) for x in e.log("error")))

    def test_c1_a_bad_records_write_nothing(self):
        e = self.base()
        o = lambda **kw: e.r_owner("sx", **kw)
        no_sha = o()
        del no_sha["payload"]["text_sha"]
        third = o()
        third["extra"] = 1
        note = {"type": "note", "payload": {}}
        cases = [
            note, third, o(extra="x"), no_sha, o(paste_suspect="0"), o(confirmed=1), o(kind="pane"),
            e.r_session("u8", chain="sx"), e.r_session("u9", pred_sid="sx"),
            e.r_moment("sx", type="deploy"), e.r_moment("sx", detail="d" * 301),
            e.r_marks("sx", []), e.r_marks("sx", ["u%d" % i for i in range(5001)]),
            o(ts="yesterday"),
            # further broken rules of N5
            o(paste_suspect=0.5), o(words=None), {"type": "owner_input", "payload": []},
            e.r_guard("sx", guard="g" * 25), e.r_guard("sx", reason="r" * 121),
            e.r_guard("sx", shape="s" * 121), e.r_guard("sx", alternative="a" * 121),
            e.r_marks("sx", ["u" * 65]), e.r_marks("sx", [""]), e.r_marks("sx", ["u"], extra=1),
            e.r_session("u10", interactive=2),
        ]
        names = [e.spool([e.r_session("new%d" % i), c]) for i, c in enumerate(cases)]
        names.append(e.spool(e.r_session("new-object")))
        names.append(e.spool([]))
        e.nightly()
        for name in names:
            self.assert_bad(e, name, "bad_record")
        self.assertEqual(e.count("sessions"), 2)
        self.assertEqual(e.count("chains"), 2)
        for table in ("owner_inputs", "key_moments", "guard_blocks", "compact_marks"):
            self.assertEqual(e.count(table), 0)

    def test_c1_b_receipt_rules(self):
        e = self.base()
        bad = [
            (e.r_receipt("sx", "sx", 4, {"chain": "sy"}), "receipt_chain"),
            (e.r_receipt("sx", "sx", 4, {"cycle": 2}), "receipt_chain"),
            (e.r_receipt("sx", "sx", 4, {"receipt": e.uid()}), "receipt_chain"),
            (e.r_receipt("sx", "sx", 999999), "receipt_cycle"),
            (e.r_receipt("sx", "sx", 5), "receipt_cycle"),
            (e.r_receipt("nochain", "sx", 1), "receipt_chain"),
            (e.r_receipt("sx", "sx", 0), "receipt_cycle"),
        ]
        names = [(e.spool([r]), why) for r, why in bad]
        e.nightly()
        for name, why in names:
            self.assert_bad(e, name, why)
        self.assertEqual((e.count("receipts"), e.count("deliveries")), (0, 0))
        cycle = lambda c: e.one("chains", "chain=?", (c,))["cycle"]
        self.assertEqual((cycle("sx"), cycle("sy")), (3, 3))
        for number, after in ((2, 3), (4, 4)):
            r = e.r_receipt("sx", "sx", number)
            name = e.spool([r])
            e.nightly()
            self.assertEqual(e.count("receipts", "id=?", (r["payload"]["id"],)), 1)
            self.assertEqual(e.count("deliveries", "receipt=?", (r["payload"]["id"],)), 1)
            self.assertEqual(cycle("sx"), after)
            self.assertNotIn(name, e.spooled())
            self.assertFalse(os.path.exists(os.path.join(e.spool_dir(True), name)))

    def test_c1_c_size_json_and_once(self):
        e = self.base()
        big = e.spool([e.r_owner("sx")])
        path = os.path.join(e.spool_dir(), big)
        with open(path, "ab") as f:
            f.write(b" " * (1048577 - os.path.getsize(path)))
        junk = e.spool(b"not json")
        token = "gh" + "p_" + "A1b2" * 9
        e.spool(b"not json", name=token + ".json")
        good = e.r_moment("sx")
        good_name = e.spool([good])
        e.nightly()
        self.assert_bad(e, big, "too_big")
        self.assert_bad(e, junk, "not_json")
        self.assertEqual(e.count("owner_inputs"), 0)
        self.assertEqual(e.count("key_moments"), 1)
        self.assertNotIn(good_name, e.spooled())
        self.assertEqual(len(e.log("spool_bad")), 3)
        logs = os.path.join(e.pa, "logs")
        for name in os.listdir(logs):
            with open(os.path.join(logs, name), "rb") as f:
                self.assertNotIn(token.encode(), f.read())

        def snapshot():
            d = e.spool_dir(True)
            out = {}
            for name in os.listdir(d):
                with open(os.path.join(d, name), "rb") as f:
                    out[name] = f.read()
            return out

        files, errors = snapshot(), len(e.log("error"))
        e.nightly(at(13))
        e.nightly(at(14))
        e.hook("prompt", e.stdin("new", prompt="hello", prompt_id="p1"), now=at(15))
        self.assertEqual(len(e.log("spool_bad")), 3)
        self.assertEqual(len(e.log("error")), errors)
        self.assertEqual(snapshot(), files)

    def test_c1_d_hook_with_bad_file(self):
        e = self.new_env()
        name = e.spool([{"type": "note", "payload": {}}])
        since = e.mark()
        out = e.hook("prompt", e.stdin("new", prompt="keep this", prompt_id="p1"))
        self.assertEqual(out, b"")
        self.assertEqual(e.count("sessions", "sid='new'"), 1)
        self.assertEqual(e.count("owner_inputs", "sid='new'"), 1)
        self.assert_bad(e, name, "bad_record")
        lines = e.log("hook", since)
        self.assertEqual(len(lines), 1)
        self.assertNotEqual(lines[0].get("result"), "error")

    def test_c1_e_bad_folder_is_never_read(self):
        e = self.base()
        name = e.spool([e.r_owner("sx")], bad=True)
        e.nightly()
        e.hook("prompt", e.stdin("new", prompt="hello", prompt_id="p1"), now=at(13))
        self.assertTrue(os.path.isfile(os.path.join(e.spool_dir(True), name)))
        self.assertEqual(e.count("owner_inputs", "sid='sx'"), 0)

    def test_c1_f_good_file_of_all_types(self):
        e = self.new_env()
        pr = e.project("LH")
        records = [
            e.r_session("f1"), e.r_owner("f1"), e.r_receipt("f1", "f1", 1), e.r_moment("f1"),
            e.r_guard("f1", project_id=pr["id"]), e.r_marks("f1", ["m1", "m2", "m3"])]
        name = e.spool(records)
        e.nightly()
        self.assertNotIn(name, e.spooled())
        self.assertTrue(e.log("spool_replay"))
        tables = ("sessions", "owner_inputs", "receipts", "key_moments", "guard_blocks")
        keys = ("sid", "source_id", "id", "tool_use_id", "tool_use_id")
        for table, key, r in zip(tables, keys, records):
            payload = dict(r["payload"])
            deliveries = payload.pop("deliveries", [])
            row = e.one(table, key + "=?", (payload[key],))
            self.assertEqual({k: row[k] for k in payload}, payload)
            for d in deliveries:
                got = e.one("deliveries", "receipt=?", (d["receipt"],))
                self.assertEqual({k: got[k] for k in d}, d)
        marks = e.q("SELECT uuid,sid,ts FROM compact_marks ORDER BY uuid")
        self.assertEqual(marks, [{"uuid": u, "sid": "f1", "ts": at(9)} for u in ("m1", "m2", "m3")])
        watched = tables + ("deliveries", "compact_marks")
        first = e.dump(watched)
        e.spool(records, name=name)
        e.nightly(at(13))
        self.assertNotIn(name, e.spooled())
        self.assertFalse(os.path.exists(os.path.join(e.spool_dir(True), name)))
        self.assertEqual(e.dump(watched), first)
        self.assertEqual(e.count("jobs", "type='distill'"), 0)

    def test_c1_g_session_record_of_known_sid(self):
        e = self.new_env()
        e.seed_chain("sx")
        e.seed_session("sx", started_at=at(8), last_hook_at=at(8))
        old = e.one("sessions", "sid='sx'", ())
        change = dict(chain="other", cwd="/elsewhere", transcript="/elsewhere/t.jsonl",
                      started_at=at(7), pred_sid="p")
        e.spool([e.r_session("sx", last_hook_at=at(9, 30), ended_at=at(9, 40), interactive=1,
                             **change)])
        e.nightly()
        self.assertEqual(e.spooled(), [])
        row = e.one("sessions", "sid='sx'", ())
        for key in ("chain", "cwd", "transcript", "started_at", "pred_sid"):
            self.assertEqual(row[key], old[key])
        self.assertEqual((row["last_hook_at"], row["ended_at"], row["interactive"]),
                         (at(9, 30), at(9, 40), 1))
        e.spool([e.r_session("sx", last_hook_at=at(8, 30), interactive=0)])
        e.nightly(at(13))
        row = e.one("sessions", "sid='sx'", ())
        self.assertEqual((row["last_hook_at"], row["ended_at"], row["interactive"]),
                         (at(9, 30), at(9, 40), 1))

    def test_c1_owner_input_cannot_enter_another_chain(self):
        e = self.new_env()
        e.seed_chain("real")
        e.seed_chain("real:2")
        e.seed_session("real", chain="real:2")
        foreign = e.spool([e.r_owner("ghost", chain="real:2")])
        borrowed = e.spool([e.r_owner("real:2", chain="real:2")])
        alone = e.r_owner("lonely")
        e.spool([alone])
        e.nightly()
        for name in (foreign, borrowed):
            self.assert_bad(e, name, "bad_record")
        self.assertEqual([r["source_id"] for r in e.q("SELECT source_id FROM owner_inputs")],
                         [alone["payload"]["source_id"]])
