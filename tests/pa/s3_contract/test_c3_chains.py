import json
import re

from s3_helper import Case, at, boundary, end_of, rec, successor, title, typed


class Chains(Case):
    def setup_env(self, live=False):
        e = self.new_env()
        pr = e.project("LH")
        if live:
            e.live()
            e.entry(pr["key"], "LH", 1, pr["id"], priority="critical")
        return e, pr

    def start(self, e, pr, sid, source="startup", path=None, **kw):
        data = e.stdin(sid, transcript=path, cwd=pr["root"], source=source)
        return e.hook("session-start", data, **kw)

    def compact(self, e, pr, sid, records):
        path = e.transcript(sid, records)
        e.hook("pre-compact", e.stdin(sid, path, pr["root"], trigger="auto"), now=at(9, 30))
        return path

    def parent(self, e, pr, sid, tag, extra=()):
        records = [title(), rec(tag + "p1"), rec(tag + "p2")] + list(extra)
        path = e.transcript(sid, records)
        e.hook("prompt", e.stdin(sid, path, pr["root"], prompt="hello " + sid,
                                 prompt_id="p-" + sid), now=at(9))
        self.compact(e, pr, sid, records)
        return e.one("sessions", "sid=?", (sid,))

    def assert_joined(self, e, sid, parent):
        s = e.one("sessions", "sid=?", (sid,))
        self.assertEqual((s["chain"], s["pred_sid"]), (parent["chain"], parent["sid"]))
        self.assertEqual(e.count("chains", "chain=?", (sid,)), 0)
        self.assertEqual(e.count("jobs", "sid=?", (sid,)), 0)

    def receipt_of(self, e, out):
        block = json.loads(out)["hookSpecificOutput"]["additionalContext"]
        rows = [r for r in e.q("SELECT * FROM receipts") if r["marker"] in block]
        self.assertEqual(len(rows), 1)
        return rows[0]

    def test_c3_a_join(self):
        e, pr = self.setup_env()
        for source in ("startup", "resume", "compact"):
            p = self.parent(e, pr, "P-" + source, source)
            projects = e.dump(("chat_projects",))
            sid = "S-" + source
            e.transcript(sid, successor(source))
            self.assertEqual(self.start(e, pr, sid, source), b"")
            self.assert_joined(e, sid, p)
            self.assertEqual(e.dump(("chat_projects",)), projects)

    def test_c3_b_join_in_live_mode(self):
        e, pr = self.setup_env(live=True)
        e.transcript("P", [title(), rec("p1"), rec("p2")])
        first = self.receipt_of(e, self.start(e, pr, "P", now=at(9)))
        self.assertEqual(first["cycle"], 1)
        self.compact(e, pr, "P", [title(), rec("p1"), rec("p2")])
        e.transcript("S", successor(""))
        got = self.receipt_of(e, self.start(e, pr, "S"))
        chain = first["chain"]
        self.assertEqual((got["chain"], got["sid"], got["cycle"]), (chain, "S", 2))
        self.assertEqual(e.one("chains", "chain=?", (chain,))["cycle"], 2)
        # an unclear successor gets the block of a new chain
        e.transcript("U", successor("z"))
        got = self.receipt_of(e, self.start(e, pr, "U"))
        self.assertEqual((got["chain"], got["sid"], got["cycle"]), ("U", "U", 1))

    def test_c3_c_unclear_is_provisional(self):
        e, pr = self.setup_env()
        # two sids hold U
        self.parent(e, pr, "P2", "two")
        self.compact(e, pr, "Q2", [rec("twop2")])
        # U already has a successor
        p3 = self.parent(e, pr, "P3", "taken")
        e.transcript("R", successor("taken"))
        self.start(e, pr, "R")
        self.assert_joined(e, "R", p3)
        # the marks name a sid with no sessions row
        e.insert("compact_marks", uuid="orphanp2", sid="nobody", ts=at(9))
        # more than 1 MB of metadata, with marks that would else allow a join
        self.parent(e, pr, "P4", "big")
        big = [title("x" * 190000) for _ in range(6)]
        cases = [("S1", "none", None), ("S2", "two", None), ("S3", "taken", None),
                 ("S4", "big", big), ("S5", "orphan", None)]
        for sid, tag, meta in cases:
            path = e.transcript(sid, successor(tag, meta))
            self.assertEqual(self.start(e, pr, sid, now=at(10)), b"")
            chain = e.one("chains", "chain=?", (sid,))
            self.assertEqual(chain["provisional"], 1)
            s = e.one("sessions", "sid=?", (sid,))
            self.assertEqual((s["chain"], s["pred_sid"], s["distill_off"]), (sid, None, 0))
            self.assertEqual(e.roles(sid), {pr["id"]: "primary"})
            self.assertEqual(e.count("scan_cursors", "path=?", (path,)), 0)
            job = e.one("jobs", "sid=?", (sid,))
            self.assertEqual((job["type"], job["status"], job["attempts"], job["created_at"]),
                             ("chain_repair", "queued", 0, at(10)))
            self.assertTrue(re.fullmatch(r"[0-9A-HJKMNP-TV-Z]{26}", job["id"]))
            trigger = json.loads(job["trigger"])
            self.assertTrue(trigger and all(isinstance(t, str) for t in trigger))
            self.start(e, pr, sid, "resume", now=at(10, 5))
            self.assertEqual(e.one("sessions", "sid=?", (sid,))["chain"], sid)
            self.assertEqual(e.count("jobs", "sid=?", (sid,)), 1)

    def test_c3_d_busy_never_joins(self):
        e, pr = self.setup_env()
        self.parent(e, pr, "P", "")
        e.transcript("S", successor(""))
        lock = e.lock()
        try:
            self.assertEqual(self.start(e, pr, "S"), b"")
            self.assertEqual(e.count("sessions", "sid='S'"), 0)
        finally:
            lock.close()
        e.hook("prompt", e.stdin("other", cwd=pr["root"], prompt="hi", prompt_id="o1"))
        s = e.one("sessions", "sid='S'", ())
        self.assertEqual((s["chain"], s["pred_sid"]), ("S", None))

    def test_c3_e_not_a_successor(self):
        e, pr = self.setup_env()
        self.parent(e, pr, "P", "")
        files = {"typed": [title(), typed("t1"), boundary("b", "p2")], "empty": [],
                 "missing": None, "nolink": [boundary("b", None), rec("p2")]}
        for sid, records in files.items():
            if records is not None:
                e.transcript(sid, records)
            self.assertEqual(self.start(e, pr, sid), b"")
            self.assertEqual(e.one("chains", "chain=?", (sid,))["provisional"], 0)
            s = e.one("sessions", "sid=?", (sid,))
            self.assertEqual((s["chain"], s["pred_sid"]), (sid, None))
            self.assertEqual(e.roles(sid), {pr["id"]: "primary"})
            self.assertEqual(e.count("jobs", "sid=?", (sid,)), 0)

    def test_c3_f_interactive_and_offsets(self):
        e, pr = self.setup_env()
        gap = successor("g")
        gap.insert(3, title("between"))
        cases = [
            ("o1", successor("a"), [], "ab1", "claude-desktop", 1),
            ("o2", successor("c"), [boundary("cb1", "cp2"), rec("cc1"), rec("cc2")], "cc2",
             "sdk-cli", 0),
            ("o3", gap, [boundary("gb1", "gp2"), rec("gc1"), rec("gc2")], "gc2",
             "claude-desktop", 1),
        ]
        for (sid, records, copied, last, entry, interactive), tag in zip(cases, "acg"):
            self.parent(e, pr, "P" + sid, tag, copied)
            path = e.transcript(sid, records)
            self.start(e, pr, sid, entry=entry)
            s = e.one("sessions", "sid=?", (sid,))
            self.assertEqual(s["pred_sid"], "P" + sid)
            self.assertEqual(s["interactive"], interactive)
            off = end_of(records, last)
            self.assertEqual(s["distill_off"], off)
            cursor = e.one("scan_cursors", "path=?", (path,))
            self.assertEqual((cursor["sid"], cursor["off"]), (sid, off))

    def test_c3_g_clear(self):
        e, pr = self.setup_env()
        path = e.transcript("k", [typed("t1")])
        e.hook("prompt", e.stdin("k", path, pr["root"], prompt="hello", prompt_id="p1"), now=at(9))
        old_session = e.one("sessions", "sid='k'", ())
        old_chain = e.one("chains", "chain='k'", ())
        old_roles = e.roles("k")
        inputs = e.dump(("owner_inputs",))
        self.assertEqual(e.count("owner_inputs", "chain='k'"), 1)
        for chain, now in (("k:2", at(10)), ("k:3", at(10, 5))):
            self.assertEqual(self.start(e, pr, "k", "clear", path, now=now), b"")
            new = e.one("chains", "chain=?", (chain,))
            self.assertEqual((new["provisional"], new["cycle"]), (0, 0))
            s = e.one("sessions", "sid='k'", ())
            self.assertEqual(s["chain"], chain)
            for key in ("started_at", "interactive", "transcript"):
                self.assertEqual(s[key], old_session[key])
            self.assertEqual(e.roles(chain), {pr["id"]: "primary"})
        self.assertEqual(e.one("chains", "chain='k'", ()), old_chain)
        self.assertEqual(e.roles("k"), old_roles)
        self.assertEqual(e.dump(("owner_inputs",)), inputs)
        self.start(e, pr, "fresh", "clear")
        self.assertEqual(e.one("chains", "chain='fresh'", ())["provisional"], 0)
        self.assertEqual(e.one("sessions", "sid='fresh'", ())["chain"], "fresh")

        e, pr = self.setup_env(live=True)
        e.transcript("k", [rec("t1")])
        self.receipt_of(e, self.start(e, pr, "k", now=at(9)))
        kept = e.q("SELECT * FROM receipts WHERE chain='k'")
        got = self.receipt_of(e, self.start(e, pr, "k", "clear", now=at(10)))
        self.assertEqual((got["chain"], got["cycle"]), ("k:2", 1))
        self.assertEqual(e.q("SELECT * FROM receipts WHERE chain='k'"), kept)
        self.start(e, pr, "k", "resume", now=at(10, 5))
        self.assertEqual(e.one("sessions", "sid='k'", ())["chain"], "k:2")

    def test_c3_i_missing_file_of_compact_or_resume(self):
        e, pr = self.setup_env()
        for source in ("compact", "resume"):
            sid = "gone-" + source
            self.assertEqual(self.start(e, pr, sid, source), b"")
            self.assertEqual(e.one("chains", "chain=?", (sid,))["provisional"], 1)
            job = e.one("jobs", "sid=?", (sid,))
            self.assertEqual((job["type"], job["status"]), ("chain_repair", "queued"))

    def test_c3_j_owner_words_spooled_before_clear(self):
        e, pr = self.setup_env()
        for sid in ("k", "m"):
            e.transcript(sid, [typed(sid + "t")])
            e.hook("prompt", e.stdin(sid, cwd=pr["root"], prompt="hello " + sid,
                                     prompt_id="p-" + sid), now=at(9))
            self.start(e, pr, sid, "clear", now=at(10))
            self.assertEqual(e.one("sessions", "sid=?", (sid,))["chain"], sid + ":2")
        former, foreign = e.r_owner("k", chain="k"), e.r_owner("k", chain="m:2")
        e.spool([former])
        bad = e.spool([foreign])
        e.hook("prompt", e.stdin("other", cwd=pr["root"], prompt="hi", prompt_id="o1"), now=at(11))
        row = e.one("owner_inputs", "source_id=?", (former["payload"]["source_id"],))
        self.assertEqual((row["chain"], row["confirmed"]), ("k", 0))
        self.assertEqual(e.count("owner_inputs", "source_id=?",
                                 (foreign["payload"]["source_id"],)), 0)
        self.assertEqual([(x.get("file"), x.get("why")) for x in e.log("spool_bad")],
                         [(bad, "bad_record")])

    def test_c3_h_silent_cases(self):
        e, pr = self.setup_env()
        self.parent(e, pr, "P", "")
        e.transcript("S", successor(""))
        start = e.dump()
        data = e.stdin("S", cwd=pr["root"], source="startup")
        sub = dict(data, agent_id="a1", agent_type="general-purpose")
        since = e.mark()
        self.assertEqual(e.hook("session-start", sub), b"")
        self.one_hook_line(e, since, "session-start", "subagent")
        self.assertEqual(e.hook("session-start", data, extra={"PA_DISTILLER": "1"}), b"")
        since = e.mark()
        self.assertEqual(e.hook("session-start", b"not json"), b"")
        self.one_hook_line(e, since, "session-start", "error")
        self.assertEqual(e.dump(), start)
        e.break_common()
        since = e.mark()
        self.assertEqual(e.hook("session-start", data), b"")
        self.assertTrue(e.log("error", since))
