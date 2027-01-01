import json
import os

from s3_helper import Case, at, before, boundary, compact, mode, rec, title

KINDS = ("pre-compact", "session-end")


def stdin(e, event, sid, **kw):
    if event == "pre-compact":
        kw.setdefault("trigger", "auto")
        kw.setdefault("custom_instructions", "")
    else:
        kw.setdefault("reason", "other")
    return e.stdin(sid, **kw)


class CompactEnd(Case):
    def known(self, e, sid, records=None):
        e.seed_chain(sid)
        e.seed_session(sid)
        e.transcript(sid, records or [rec(sid + "-u1"), rec(sid + "-u2")])

    def marks(self, e, sid):
        return {r["uuid"] for r in e.q("SELECT uuid FROM compact_marks WHERE sid=?", (sid,))}

    def test_c2_a_pre_compact_marks(self):
        e = self.new_env()
        pr = e.project("LH")
        records = [title(), boundary("u0", "not-a-uuid-1")]
        records += [rec("u%d" % i, parent="not-a-uuid-2") for i in range(1, 12)]
        path = e.transcript("s1", records)
        since = e.mark()
        out = e.hook("pre-compact", stdin(e, "pre-compact", "s1", cwd=pr["root"]), now=at(10))
        self.assertEqual(out, b"")
        self.one_hook_line(e, since, "pre-compact", ("empty", "not_interactive"))
        rows = e.q("SELECT uuid,sid,ts FROM compact_marks")
        self.assertEqual(sorted(r["uuid"] for r in rows), sorted("u%d" % i for i in range(12)))
        self.assertEqual({(r["sid"], r["ts"]) for r in rows}, {("s1", at(10))})
        chain = e.one("chains", "chain='s1'", ())
        self.assertEqual(chain["provisional"], 1)
        s = e.one("sessions", "sid='s1'", ())
        self.assertEqual((s["chain"], s["transcript"], s["cwd"], s["started_at"], s["last_hook_at"]),
                         ("s1", path, pr["root"], at(10), at(10)))
        self.assertEqual(e.roles("s1"), {pr["id"]: "primary"})
        with open(path, "a") as f:
            f.write(compact(rec("v1")) + compact(rec("v2")))
        e.hook("pre-compact", stdin(e, "pre-compact", "s1", cwd=pr["root"]), now=at(10, 5))
        self.assertEqual(e.count("compact_marks"), 14)
        self.assertEqual(e.count("compact_marks", "ts=?", (at(10),)), 12)
        self.assertEqual(e.one("sessions", "sid='s1'", ())["last_hook_at"], at(10, 5))

    def test_c2_b_limits_and_fail_open(self):
        e = self.new_env()
        e.transcript("many", [rec("m%05d" % i) for i in range(5200)])
        e.hook("pre-compact", stdin(e, "pre-compact", "many"))
        self.assertEqual(self.marks(e, "many"), {"m%05d" % i for i in range(200, 5200)})

        filler = {"type": "user", "message": {"role": "user", "content": "x" * (17 * 1048576)}}
        pad = {"type": "user", "message": {"role": "user", "content": "y" * (1048576 + 4096)}}
        e.transcript("huge", [rec("a1"), rec("a2"), rec("a3"), pad, filler,
                              rec("z1"), rec("z2"), rec("z3"), rec("z4")])
        self.assertGreater(os.path.getsize(e.path("huge")), 18 * 1048576)
        e.hook("pre-compact", stdin(e, "pre-compact", "huge"))
        self.assertEqual(self.marks(e, "huge"), {"z1", "z2", "z3", "z4"})

        outside = os.path.join(e.t, "outside.jsonl")
        with open(outside, "w") as f:
            f.write(compact(rec("out1")))
        locked = e.transcript("unreadable", [rec("no1")])
        os.chmod(locked, 0)
        e.transcript("empty", [])
        total = e.count("compact_marks")
        for sid, path in (("gone", None), ("outside", outside), ("unreadable", locked),
                          ("empty", None)):
            out = e.hook("pre-compact", stdin(e, "pre-compact", sid, transcript=path))
            self.assertEqual(out, b"")
        self.assertEqual(e.count("compact_marks"), total)

    def test_c2_c_session_end(self):
        e = self.new_env()
        self.known(e, "k")
        old = e.one("sessions", "sid='k'", ())
        since = e.mark()
        self.assertEqual(e.hook("session-end", stdin(e, "session-end", "k"), now=at(10)), b"")
        self.one_hook_line(e, since, "session-end", ("empty", "not_interactive"))
        new = e.one("sessions", "sid='k'", ())
        self.assertEqual((new["ended_at"], new["last_hook_at"]), (at(10), at(10)))
        for key in old:
            if key not in ("ended_at", "last_hook_at", "interactive"):
                self.assertEqual(new[key], old[key])
        self.assertEqual(e.hook("session-end", stdin(e, "session-end", "n"), now=at(10, 1)), b"")
        s = e.one("sessions", "sid='n'", ())
        self.assertEqual((s["chain"], s["ended_at"], s["last_hook_at"], s["started_at"]),
                         ("n", at(10, 1), at(10, 1), at(10, 1)))
        self.assertEqual(e.one("chains", "chain='n'", ())["provisional"], 1)

    def test_c2_d_busy_common_file(self):
        e = self.new_env()
        uuids = ["b%d" % i for i in range(6)]
        self.known(e, "k", [rec(u) for u in uuids])
        for event, now in (("pre-compact", at(10)), ("session-end", at(10, 5))):
            old = e.spooled()
            since = e.mark()
            lock = e.lock()
            try:
                out = e.hook(event, stdin(e, event, "k"), now=now)
            finally:
                lock.close()
            self.assertEqual(out, b"")
            new = [f for f in e.spooled() if f not in old]
            self.assertEqual(len(new), 1)
            self.assertEqual(mode(os.path.join(e.spool_dir(), new[0])), 0o600)
            self.one_hook_line(e, since, event, "spooled")
            records = e.records(new[0])
            if event == "pre-compact":
                marks = [r["payload"] for r in records if r["type"] == "compact_marks"]
                self.assertEqual(len(marks), 1)
                self.assertEqual(set(marks[0]), {"sid", "ts", "uuids"})
                self.assertEqual((marks[0]["sid"], marks[0]["ts"]), ("k", at(10)))
                self.assertEqual(sorted(marks[0]["uuids"]), uuids)
                self.assertEqual(e.count("compact_marks"), 0)
            else:
                ended = [r["payload"].get("ended_at") for r in records if r["type"] == "session"]
                self.assertEqual(ended, [at(10, 5)])
        e.nightly()
        self.assertEqual(self.marks(e, "k"), set(uuids))
        self.assertEqual(e.one("sessions", "sid='k'", ())["ended_at"], at(10, 5))
        self.assertEqual(e.spooled(), [])

    def test_c2_e_purge(self):
        e = self.new_env()
        now = at(12)
        ages = {"d31": dict(days=31), "d30h1": dict(days=30, hours=1),
                "d29": dict(days=29), "h1": dict(hours=1)}
        for uuid, age in ages.items():
            e.insert("compact_marks", uuid=uuid, sid="s", ts=before(now, **age))
        # R-pa-140: only a run with a good backup purges; e.nightly() passes --no-backup
        self.assertEqual(e.run(["nightly"], now=now).returncode, 0)
        self.assertEqual({r["uuid"] for r in e.q("SELECT uuid FROM compact_marks")}, {"d29", "h1"})

    def test_c2_f_silent_cases(self):
        e = self.new_env()
        self.known(e, "k")
        e.transcript("n", [rec("n1")])
        start = e.dump()
        for event in KINDS:
            since = e.mark()
            out = e.hook(event, stdin(e, event, "k"), extra={"PA_DISTILLER": "1"})
            self.assertEqual(out, b"")
            self.assertTrue(e.log("distiller_guard_hit", since))
            for sid in ("k", "n"):
                since = e.mark()
                sub = stdin(e, event, sid, agent_id="a1", agent_type="general-purpose")
                self.assertEqual(e.hook(event, sub), b"")
                line = self.one_hook_line(e, since, event, "subagent")
                self.assertEqual(line.get("agent_id"), "a1")
            for bad in (b"not json", b"{}"):
                since = e.mark()
                self.assertEqual(e.hook(event, bad), b"")
                self.one_hook_line(e, since, event, "error")
        self.assertEqual(e.dump(), start)
        self.assertEqual(e.spooled(), [])
        e.break_common()
        for event in KINDS:
            since = e.mark()
            self.assertEqual(e.hook(event, stdin(e, event, "k")), b"")
            self.assertTrue(e.log("error", since))

    def test_c2_g_no_other_jobs(self):
        e = self.new_env()
        self.known(e, "k")
        e.transcript("n", [rec("n1")])
        for sid in ("k", "n"):
            for event in KINDS:
                e.hook(event, stdin(e, event, sid))
        self.assertEqual(e.count("compact_marks"), 3)
        self.assertEqual(e.count("jobs", "type IN ('distill','export')"), 0)
        primary = e.q("SELECT project_id FROM chat_projects WHERE chain = 'n' AND role = 'primary'")
        index = e.q("SELECT sid, project_id, status, trigger FROM jobs WHERE type = 'index_words'")
        self.assertEqual([(r["sid"], r["project_id"], r["status"], json.loads(r["trigger"])) for r in index],
                         [(None, primary[0]["project_id"], "queued", ["pre_compact", "session_end"])])
        scans = e.q("SELECT sid, status, trigger FROM jobs WHERE type = 'scan' ORDER BY sid")
        self.assertEqual([(r["sid"], r["status"], json.loads(r["trigger"])) for r in scans],
                         [(sid, "queued", ["pre_compact", "session_end"]) for sid in ("k", "n")])
