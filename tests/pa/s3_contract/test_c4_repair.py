import copy
import glob
import json
import os
import re
import sqlite3

from s3_helper import Case, at, end_of, epoch, mode, rec, successor, title, typed

B = epoch(at(8))          # boundary time
KEPT = B + 60             # mtime of a candidate that rule (c) keeps


class Repair(Case):
    def setup_env(self):
        e = self.new_env()
        return e, e.project("LH")

    def session(self, e, pr, sid, records, slug, started=None, mtime=KEPT, chain=None, **over):
        """A session row with its file; `chain` names an existing chain."""
        path = e.path(sid, slug)
        if records is not None:
            e.transcript(sid, records, slug, mtime)
        e.seed_session(sid, chain, transcript=path, cwd=pr["root"], started_at=started or at(6),
                       **over)
        return path

    def pred(self, e, pr, sid, records, slug, started=None, mtime=KEPT, cycle=2, **over):
        e.seed_chain(sid, cycle=cycle)
        e.role(sid, pr)
        return self.session(e, pr, sid, records, slug, started, mtime, **over)

    def succ(self, e, pr, sid, records, slug, cycle=0, **over):
        e.seed_chain(sid, provisional=1, cycle=cycle)
        e.role(sid, pr)
        return self.session(e, pr, sid, records, slug, at(9), None, **over)

    def held(self, tag, *names):
        return [title()] + [rec(tag + n) for n in names]

    def full(self, tag):
        return self.held(tag, "p1", "p2", "b1", "c1", "c2")

    def chain(self, e, sid):
        return e.one("chains", "chain=?", (sid,))

    def assert_merged(self, e, sid, parent):
        s = e.one("sessions", "sid=?", (sid,))
        self.assertEqual((s["chain"], s["pred_sid"]), (parent, parent))
        c = self.chain(e, sid)
        self.assertEqual((c["merged_into"], c["provisional"]), (parent, 0))

    def assert_unresolved(self, e, sid):
        c = self.chain(e, sid)
        self.assertEqual((c["merged_into"], c["forked_from"], c["provisional"]), (None, None, 0))
        s = e.one("sessions", "sid=?", (sid,))
        self.assertEqual(s["pred_sid"], None)
        lines = [x for x in e.log("chain_unresolved") if x.get("new_chain") == sid]
        self.assertEqual(len(lines), 1)
        self.assertNotIn("why", lines[0])
        return lines[0]

    def merge_files(self, e):
        return glob.glob(os.path.join(e.pa, "backups", "merge-*.json"))

    def test_c4_a_no_chain_stays_provisional(self):
        e, pr = self.setup_env()
        self.succ(e, pr, "plain", [title(), typed("x1"), rec("x2")], "-a")
        self.succ(e, pr, "empty", [], "-c")
        self.pred(e, pr, "P", self.full("m"), "-d")
        self.succ(e, pr, "merge", successor("m"), "-d", cycle=1)
        e.seed_receipt("merge", "merge", 1)
        e.seed_owner_input("merge", "merge")
        self.succ(e, pr, "lost", successor("l"), "-e")
        path = e.transcript("hooked", successor("h"), "-f")
        e.hook("session-start", e.stdin("hooked", path, pr["root"], source="startup"), now=at(10))
        plain = (e.one("sessions", "sid='plain'", ()), e.roles("plain"))
        e.nightly(at(12))
        self.assertEqual(e.count("chains", "provisional=1"), 0)
        for sid in ("plain", "empty", "merge", "lost", "hooked"):
            job = e.one("jobs", "sid=? AND type='chain_repair'", (sid,))
            self.assertEqual((job["status"], job["attempts"]), ("done", 1))
            self.assertTrue(job["ended_at"])
        c = self.chain(e, "plain")
        self.assertEqual((c["merged_into"], c["forked_from"]), (None, None))
        self.assertEqual((e.one("sessions", "sid='plain'", ()), e.roles("plain")), plain)
        self.assertEqual(
            [x for x in e.log("chain_unresolved") if x.get("new_chain") == "empty"], [])
        self.assertEqual(e.log("error"), [])
        tables = ("chains", "sessions", "receipts", "deliveries", "chat_projects", "owner_inputs")
        first = e.dump(tables)
        e.nightly(at(13))
        self.assertEqual(e.dump(tables), first)

    def merge_fixture(self, e, pr, primary=None):
        """The C4-B fixture; `primary` is another primary project for S's chain (C4-I)."""
        other_e, other_f = e.project("EE"), e.project("FF")
        self.pred(e, pr, "P", self.full(""), "-r", interactive=1)
        records = successor("")
        path = self.succ(e, pr, "S", records, "-r", cycle=2)
        if primary:
            e.q("UPDATE chat_projects SET project_id=? WHERE chain='S'", (primary["id"],))
        e.seed_receipt("S", "S", 1)
        e.seed_receipt("S", "S", 2)
        e.seed_owner_input("S", "S")
        e.role("S", other_e, "linked")
        e.role("S", other_f, "declined")
        key = pr["key"]
        entry = e.entry(key, "LH", 1, pr["id"], kind="handoff", created_chain="S", changed_chain="S")
        e.insert("questions", key, id=e.uid(), tag="0000000a", chain="S", reasons="[]", strict=0,
                 text="q", options='["a","b"]', status="answered", asked_at=at(7))
        e.insert("handoff_notes", key, entry_id=entry, title="t", done_so_far="d", next_step="n",
                 state="done", author_chain="S", closed_by_chain="S", closed_at=at(7))
        e.entry("common", "ALL", 1, 1, changed_chain="S")
        return other_e, other_f, records, path, entry

    def test_c4_b_merge(self):
        e, pr = self.setup_env()
        other_e, other_f, records, path, entry = self.merge_fixture(e, pr)
        key = pr["key"]
        e.nightly()
        self.assert_merged(e, "S", "P")
        self.assertEqual(e.one("sessions", "sid='S'", ())["interactive"], 1)
        for table in ("receipts", "deliveries"):
            rows = e.q("SELECT chain,cycle FROM %s ORDER BY cycle" % table)
            self.assertEqual(rows, [{"chain": "P", "cycle": 3}, {"chain": "P", "cycle": 4}])
        self.assertEqual(self.chain(e, "P")["cycle"], 4)
        self.assertEqual([r["chain"] for r in e.q("SELECT chain FROM owner_inputs")], ["P"])
        self.assertEqual(e.roles("P"), {pr["id"]: "primary", other_e["id"]: "linked",
                                        other_f["id"]: "declined"})
        row = e.one("entries", "id=?", (entry,), key)
        self.assertEqual((row["created_chain"], row["changed_chain"]), ("P", "P"))
        self.assertEqual(e.q("SELECT chain FROM questions", store=key), [{"chain": "P"}])
        self.assertEqual(e.q("SELECT author_chain a, closed_by_chain c FROM handoff_notes",
                             store=key), [{"a": "P", "c": "P"}])
        self.assertEqual(e.one("entries", "id='ALL-D1'", ())["changed_chain"], "P")
        lines = e.log("chain_merge")
        self.assertEqual([(x.get("old_chain"), x.get("new_chain")) for x in lines], [("P", "S")])
        off = end_of(records, "c2")
        self.assertEqual(e.one("sessions", "sid='S'", ())["distill_off"], off)
        cursor = e.one("scan_cursors", "path=?", (path,))
        self.assertEqual((cursor["sid"], cursor["off"]), ("S", off))

    def test_c4_c_candidates(self):
        e, pr = self.setup_env()
        # 1: the longest run wins over a sibling
        self.pred(e, pr, "Q1", self.held("a", "p2", "b1", "c1"), "-1", started=at(7))
        self.pred(e, pr, "P1", self.full("a"), "-1")
        self.succ(e, pr, "S1", successor("a"), "-1")
        # 2: a run of 0
        self.pred(e, pr, "P2", self.held("b", "p2"), "-2")
        records = successor("b")
        self.succ(e, pr, "S2", records, "-2")
        # 3: a file first seen later than S. No utime: it would move the birth time back.
        self.pred(e, pr, "P3", self.full("c"), "-3")
        self.pred(e, pr, "L3", self.full("c"), "-3", started=at(11), mtime=None)
        self.succ(e, pr, "S3", successor("c"), "-3")
        # 4: modified too long before the boundary
        self.pred(e, pr, "P4", self.full("d"), "-4", mtime=B - 7200)
        self.succ(e, pr, "S4", successor("d"), "-4")
        # 5: a copy of S
        self.pred(e, pr, "C5", [rec("fp2")] + successor("f"), "-5", started=at(7))
        self.pred(e, pr, "P5", self.full("f"), "-5")
        self.succ(e, pr, "S5", successor("f"), "-5")
        # 6: the holder is outside the 50 newest
        self.pred(e, pr, "P6", self.full("g"), "-6")
        for i in range(52):
            self.pred(e, pr, "n%02d" % i, [rec("other%d" % i)], "-6", mtime=B + 120)
        self.succ(e, pr, "S6", successor("g"), "-6")
        # 7: no byte limit on the head of S
        self.pred(e, pr, "P7", self.full("h"), "-7")
        self.succ(e, pr, "S7", successor("h", [title("x" * 190000) for _ in range(6)]), "-7")
        e.nightly()
        for n in (1, 2, 3, 5, 7):
            self.assert_merged(e, "S%d" % n, "P%d" % n)
        self.assertEqual(e.one("sessions", "sid='S2'", ())["distill_off"], end_of(records, "bb1"))
        for sid in ("S4", "S6"):
            self.assert_unresolved(e, sid)

    def test_c4_d_tie_cycle_no_holder(self):
        e, pr = self.setup_env()
        self.pred(e, pr, "P1", self.full("a"), "-1")
        self.pred(e, pr, "Q1", self.full("a"), "-1")
        self.succ(e, pr, "S1", successor("a"), "-1")
        self.succ(e, pr, "S2", successor("b"), "-2")
        self.session(e, pr, "P2", self.full("b"), "-2", chain="S2")
        self.succ(e, pr, "S3", successor("c"), "-3")
        self.pred(e, pr, "P3", self.full("c"), "-3", pred_sid="S3")
        self.pred(e, pr, "P4", self.held("zz", "p1"), "-4")
        self.succ(e, pr, "S4", successor("d"), "-4")
        for sid in ("S1", "S2", "S3", "S4"):
            e.seed_receipt(sid, sid, 1)
            e.seed_owner_input(sid, sid)

        def chains():
            return [e.q("SELECT %s k, chain FROM %s ORDER BY k, chain" % (k, t)) for t, k in (
                ("sessions", "sid"), ("receipts", "id"), ("deliveries", "item"),
                ("owner_inputs", "source_id"), ("chat_projects", "project_id"))]

        start = chains()
        e.nightly()
        for sid in ("S1", "S2", "S3", "S4"):
            line = self.assert_unresolved(e, sid)
            if sid == "S2":
                self.assertEqual(line.get("old_chain"), "S2")
            if sid == "S3":
                self.assertEqual(line.get("old_chain"), "P3")
        self.assertEqual(chains(), start)
        self.assertEqual(e.log("chain_merge"), [])

    def test_c4_e_failed_attempts(self):
        e, pr = self.setup_env()
        path = self.succ(e, pr, "S", None, "-r")
        os.makedirs(path)
        e.nightly()
        job = e.one("jobs", "sid='S' AND type='chain_repair'", ())
        self.assertEqual((job["status"], job["attempts"]), ("failed", 3))
        c = self.chain(e, "S")
        self.assertEqual((c["provisional"], c["merged_into"]), (0, None))
        lines = e.log("chain_unresolved")
        self.assertEqual([x.get("new_chain") for x in lines], ["S"])
        self.assertNotIn("why", lines[0])

    def test_c4_f_fork(self):
        e, pr = self.setup_env()
        other = e.project("EE")
        self.pred(e, pr, "P", self.full(""), "-r")
        e.role("P", other, "linked")
        self.session(e, pr, "R", [rec("r1")], "-r", started=at(7), chain="P", pred_sid="P")
        self.succ(e, pr, "S", successor(""), "-r", cycle=1)
        e.seed_receipt("S", "S", 1)
        receipts = e.dump(("receipts", "deliveries"))
        e.nightly()
        c = self.chain(e, "S")
        self.assertEqual((c["provisional"], c["forked_from"], c["merged_into"]), (0, "P", None))
        s = e.one("sessions", "sid='S'", ())
        self.assertEqual((s["chain"], s["pred_sid"]), ("S", "P"))
        self.assertEqual(e.roles("S"), {pr["id"]: "primary", other["id"]: "linked"})
        self.assertEqual(e.dump(("receipts", "deliveries")), receipts)
        lines = e.log("chain_fork")
        self.assertEqual([(x.get("old_chain"), x.get("new_chain")) for x in lines], [("P", "S")])
        self.assertEqual(e.log("chain_merge"), [])

    def test_c4_g_partial_merge(self):
        e, pr = self.setup_env()
        e.seed_chain("P", cycle=4)
        e.seed_chain("S", provisional=1, cycle=2, merged_into="P")
        e.role("P", pr)
        self.session(e, pr, "P", self.full(""), "-r")
        self.session(e, pr, "S", None, "-r", started=at(9), chain="P", pred_sid="P")
        e.seed_receipt("P", "S", 3)
        e.seed_receipt("P", "S", 4)
        key = pr["key"]
        entry = e.entry(key, "LH", 1, pr["id"], changed_chain="S")
        e.insert("questions", key, id=e.uid(), tag="0000000a", chain="S", reasons="[]", strict=0,
                 text="q", options='["a","b"]', status="answered", asked_at=at(7))
        receipts = e.dump(("receipts", "deliveries"))
        e.nightly()
        self.assertEqual(self.merge_files(e), [])
        self.assertEqual(e.one("entries", "id=?", (entry,), key)["changed_chain"], "P")
        self.assertEqual(e.q("SELECT chain FROM questions", store=key), [{"chain": "P"}])
        c = self.chain(e, "S")
        self.assertEqual((c["provisional"], c["merged_into"]), (0, "P"))
        self.assertEqual(self.chain(e, "P")["cycle"], 4)
        self.assertEqual(e.dump(("receipts", "deliveries")), receipts)
        lines = e.log("chain_merge")
        self.assertEqual([(x.get("old_chain"), x.get("new_chain")) for x in lines], [("P", "S")])

    def test_c4_k_failed_partial_merge(self):
        e, pr = self.setup_env()
        entry = self.merge_fixture(e, pr)[4]
        key = pr["key"]
        e.q("CREATE TRIGGER boom BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT,'boom'); END",
            store=key)

        def named(ev):
            return [x for x in e.log(ev) if x.get("new_chain") == "S"]

        def jobs():
            return e.q("SELECT status, attempts FROM jobs WHERE sid='S' AND type='chain_repair' "
                       "ORDER BY status")

        def created():
            return e.one("entries", "id=?", (entry,), key)["created_chain"]

        e.nightly()
        c = self.chain(e, "S")
        self.assertEqual((c["provisional"], c["merged_into"]), (1, "P"))
        self.assertEqual(jobs(), [{"status": "failed", "attempts": 3}])
        self.assertEqual(named("chain_unresolved"), [])
        self.assertGreaterEqual(len(e.log("error")), 3)
        self.assertEqual(created(), "S")
        cycle = self.chain(e, "P")["cycle"]

        e.q("DROP TRIGGER boom", store=key)
        e.nightly(at(13))
        self.assertEqual(created(), "P")
        c = self.chain(e, "S")
        self.assertEqual((c["provisional"], c["merged_into"]), (0, "P"))
        self.assertEqual(self.chain(e, "P")["cycle"], cycle)
        self.assertEqual([x["status"] for x in jobs()], ["done", "failed"])
        self.assertEqual(len(named("chain_merge")), 1)
        self.assertEqual(named("chain_unresolved"), [])
        self.assertEqual(len(self.merge_files(e)), 1)

    def test_c4_h_undo_record(self):
        e, pr = self.setup_env()
        self.merge_fixture(e, pr)

        def rows(env):
            return {k: v for k, v in env.dump().items() if k[1] not in ("jobs", "meta")}

        start = rows(e)
        e.nightly()
        self.assert_merged(e, "S", "P")
        files = self.merge_files(e)
        self.assertEqual(len(files), 1)
        self.assertTrue(re.fullmatch(r"merge-S-[0-9A-HJKMNP-TV-Z]{26}\.json",
                                     os.path.basename(files[0])))
        self.assertEqual(mode(files[0]), 0o600)
        self.assertEqual(mode(os.path.dirname(files[0])), 0o700)
        with open(files[0], encoding="utf-8") as f:
            undo = json.load(f)
        self.assertEqual(sorted(undo), ["added", "changed", "new_chain", "new_cycle",
                                        "old_chain", "old_cycle"])
        self.assertEqual((undo["new_chain"], undo["old_chain"], undo["old_cycle"]), ("S", "P", 2))

        other = copy.copy(e)
        other.pa = os.path.join(e.t, "undone")
        os.makedirs(os.path.join(other.pa, "stores"))
        for name in os.listdir(os.path.join(e.pa, "stores")):
            if name.endswith(".db"):
                source = sqlite3.connect(e.store(name[:-3]))
                target = sqlite3.connect(other.store(name[:-3]))
                source.backup(target)
                source.close()
                target.close()

        def where(key):
            return " AND ".join('"%s" IS ?' % k for k in key), tuple(key.values())

        for change in reversed(undo["changed"]):
            self.assertEqual(sorted(change), ["before", "file", "key", "table"])
            clause, args = where(change["key"])
            old = change["before"]
            other.q('UPDATE "%s" SET %s WHERE %s' % (
                change["table"], ",".join('"%s"=?' % k for k in old), clause),
                tuple(old.values()) + args, change["file"][:-3])
        for added in undo["added"]:
            self.assertEqual(sorted(added), ["file", "key", "table"])
            clause, args = where(added["key"])
            other.q('DELETE FROM "%s" WHERE %s' % (added["table"], clause), args,
                    added["file"][:-3])
        self.assertEqual(rows(other), start)

        e, pr = self.setup_env()
        self.succ(e, pr, "plain", [title(), rec("x1")], "-a")
        e.nightly()
        self.assertEqual(self.merge_files(e), [])

    def test_c4_i_second_primary_and_missing_file(self):
        e, pr = self.setup_env()
        other_x = e.project("XX")
        other_e, other_f, _, _, _ = self.merge_fixture(e, pr, primary=other_x)
        self.succ(e, pr, "gone", None, "-g")
        e.nightly()
        self.assert_merged(e, "S", "P")
        self.assertEqual(e.roles("P"), {pr["id"]: "primary", other_x["id"]: "linked",
                                        other_e["id"]: "linked", other_f["id"]: "declined"})
        self.assertEqual(self.chain(e, "gone")["provisional"], 0)
        job = e.one("jobs", "sid='gone' AND type='chain_repair'", ())
        self.assertEqual(job["status"], "done")
        lines = [x for x in e.log("chain_unresolved") if x.get("new_chain") == "gone"]
        self.assertEqual([x.get("why") for x in lines], ["no_file"])

    def test_c4_j_owner_words_spooled_during_merge(self):
        e, pr = self.setup_env()
        self.merge_fixture(e, pr)
        e.nightly()
        self.assert_merged(e, "S", "P")
        record = e.r_owner("S", chain="S")
        e.spool([record])
        e.nightly(at(13))
        row = e.one("owner_inputs", "source_id=?", (record["payload"]["source_id"],))
        self.assertEqual(row["chain"], "P")
        self.assertEqual(e.log("spool_bad"), [])
