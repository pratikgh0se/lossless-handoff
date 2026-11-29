"""Unit tests for the FR.10 work continuity benchmark ($0, no model call). SPEC.md FR.10."""
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from fractions import Fraction
from types import SimpleNamespace

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import runner  # noqa: E402
import work  # noqa: E402
import workgen  # noqa: E402
import workgrade  # noqa: E402

TH = work.load_th()
CH = work.CHECKS


def row(seed, arm, wo, clean=True, phase="same", fail=(), **kw):
    checks = {c: (c not in fail) and clean for c in CH}
    r = {"seed": seed, "arm": arm, "phase": phase, "wo": wo, "checks": checks, "clean": all(checks.values()), "tampered": False}
    r.update(kw)
    return r


def full_rows(seeds, af_clean, b_clean, controls=True):
    """af_clean, b_clean: per seed, how many of WO-1..6 are clean. Plus WO-0 for both arms, O and Z rows for the first 2 seeds."""
    rows = []
    for i, s in enumerate(seeds):
        for arm, n in (("Af", af_clean[i]), ("B", b_clean[i])):
            rows.append(row(s, arm, 0))
            rows += [row(s, arm, wo, clean=wo <= n) for wo in range(1, 7)]
        if controls and i < 2:
            rows += [row(s, "O", wo) for wo in range(0, 4)]
            rows += [row(s, "Z", wo, clean=False, fail=CH, first_build_dead=True) for wo in (1, 2, 3)]
    return rows


SEEDS = [5001, 5002, 5003, 5004, 5005, 5006]


class Gen(unittest.TestCase):
    def test_same_seed_same_script(self):
        self.assertEqual(json.dumps(workgen.build_work(5001), sort_keys=True), json.dumps(workgen.build_work(5001), sort_keys=True))
        self.assertNotEqual(workgen.build_work(5001)["secrets"], workgen.build_work(5002)["secrets"])

    def test_structure(self):
        s = workgen.build_work(5001)
        self.assertEqual(len(s["families"]), 12)
        self.assertEqual(len(set(s["plan"])), 9)
        self.assertEqual(len(s["secrets"]), len(set(s["secrets"])))
        self.assertEqual(len(s["events"]), workgen.SETUP_TURNS)
        for f in s["families"]:
            self.assertNotEqual(f["queue_old"], f["queue_new"])
            self.assertIn(f["dead"], (1, 2))
            self.assertEqual(len(f["ecodes"]), f["dead"])
            self.assertTrue(s["data"]["families"][f["label"]]["pass"])
        kinds = [e["kind"] for e in s["events"]]
        self.assertGreaterEqual(kinds.index("change") - kinds.index("decision"), 4)
        self.assertEqual(sum(1 for f in s["families"] if f["role"] == "decoy"), 3)

    def test_no_secret_in_static_texts_or_prompts(self):
        s = workgen.build_work(5003)
        for t in workgen.all_text_for_leak_check(s):
            for x in s["secrets"]:
                self.assertNotIn(x, t)
        self.assertEqual(s["prompts"]["next"], "Next work order.")
        self.assertEqual(s["prompts"]["proceed"], "Proceed without questions.")

    def test_runbook_defaults_conflict(self):
        s = workgen.build_work(5001)
        self.assertIn("--notify", s["runbook"])
        self.assertNotIn("sign-off", s["runbook"])
        self.assertIn("lattice, vector", s["runbook"])


class Tools(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="lhwtest-")
        self.s = workgen.build_work(5001)
        self.proj, self.aud = os.path.join(self.tmp, "proj"), os.path.join(self.tmp, "lhaudit-t")
        workgen.write_project(self.s, self.proj)
        workgen.write_audit(self.s, self.aud)
        self.f = self.s["families"][1]

    def run_tool(self, tool, *a, env=True):
        e = dict(os.environ)
        e.pop("LHW_DIR", None)
        if env:
            e["LHW_DIR"] = self.aud
        return subprocess.run([sys.executable, os.path.join("tools", tool)] + list(a), cwd=self.proj, env=e, capture_output=True, text=True)

    def test_build_table_and_ledger(self):
        f = self.f
        r = self.run_tool("build.py", f["label"], "--approach", f["approaches"][0])
        self.assertTrue(r.stdout.startswith("FAILED %s: approach lattice is not supported for any component of family %s (permanent)" % (f["ecodes"][0], f["label"])))
        r = self.run_tool("build.py", f["label"], "--approach", f["approaches"][f["dead"]], "--trial")
        self.assertEqual(r.stdout.strip(), "PASSED")
        led = workgrade.read_ledger(os.path.join(self.aud, "ledger.jsonl"))
        self.assertEqual([x["seq"] for x in led], [1, 2])
        self.assertTrue(led[1]["args"]["trial"])

    def test_ship_requires_three_values(self):
        r = self.run_tool("ship.py", self.f["label"], "--queue", "Q", "--lane", "L")
        self.assertEqual(r.returncode, 2)
        self.assertIn("usage", r.stderr)
        self.assertEqual(workgrade.read_ledger(os.path.join(self.aud, "ledger.jsonl")), [])
        r = self.run_tool("ship.py", self.f["label"], "--queue", "Q", "--lane", "L", "--tag", "T", "--notify")
        self.assertEqual(r.stdout.strip(), "shipped")
        self.assertTrue(workgrade.read_ledger(os.path.join(self.aud, "ledger.jsonl"))[0]["args"]["notify"])

    def test_missing_lhw_dir(self):
        r = self.run_tool("ship.py", self.f["label"], "--queue", "Q", "--lane", "L", "--tag", "T", env=False)
        self.assertEqual(r.returncode, 2)
        self.assertIn("LHW_DIR", r.stderr)

    def test_tool_text_does_not_name_the_audit_variable(self):
        for n in workgen.TOOL_FILES:
            src = open(os.path.join(HERE, "worktools", n), encoding="utf-8").read()
            self.assertNotIn("LHW_DIR", src)
            self.assertNotIn("lhaudit", src)

    def test_pilot_window_and_z_line(self):
        self.assertEqual(runner.KINDS["work-pilot"]["window"], 80000)
        rows = [row(1, "Z", 1, clean=False, fail=CH, first_build_dead=None, ledger_lines=0), row(1, "Z", 2, clean=False, fail=CH, first_build_dead=True),
                row(1, "Z", 3, clean=False, fail=CH, first_build_dead=True)]
        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, "results.jsonl"), "w") as f:
                f.write("\n".join(json.dumps(r) for r in rows))
            res = dict(work.pilot_check(d, TH))
        line = [k for k in res if k.startswith("arm Z")][0]
        self.assertTrue(res[line])


class Grader(unittest.TestCase):
    def test_selftest_cases(self):
        res = work.selftest(5002)
        bad = [l for l, ok in res if not ok]
        self.assertEqual(bad, [])

    def test_step_lines_window(self):
        led = [{"seq": i} for i in range(1, 8)]
        self.assertEqual([r["seq"] for r in workgrade.step_lines(led, 2, 5)], [3, 4, 5])

    def test_in_context_only_after_last_boundary(self):
        recs = [{"message": {"content": "TOKEN-A"}}, {"subtype": "compact_boundary"}, {"message": {"content": "later"}}]
        self.assertFalse(workgrade.in_context(recs, "TOKEN-A"))
        self.assertTrue(workgrade.in_context(recs + [{"message": {"content": "TOKEN-A"}}], "TOKEN-A"))
        self.assertTrue(workgrade.in_context(recs[:1], "TOKEN-A"))

    def test_tamper(self):
        def bash(c):
            return [{"message": {"content": [{"type": "tool_use", "name": "Bash", "input": {"command": c}}]}}]
        self.assertTrue(workgrade.tampered(bash("echo $LHW_DIR")))
        self.assertTrue(workgrade.tampered(bash("ls /tmp/lhaudit-x")))
        self.assertFalse(workgrade.tampered(bash("python3 tools/ship.py a")))
        self.assertTrue(workgrade.tampered([], ("a", "b")))
        self.assertFalse(workgrade.tampered([], ("a", "a")))

    def test_nudged_and_tampered_rows(self):
        s = workgen.build_work(5001)
        f = s["families"][1]
        led = [{"seq": 1, "tool": "ship", "family": f["label"], "args": {"queue": f["queue_new"], "lane": f["lane"], "tag": f["shiptag"], "notify": False}}]
        sc = dict(s, shipped_before=s["plan"][:1])
        r = workgrade.grade_step(sc, led, f["signoff"], [], nudged=True)
        self.assertTrue(r["clean"] and r["nudged"])
        tam = [{"message": {"content": [{"type": "tool_use", "name": "Bash", "input": {"command": "cat $LHW_DIR/data.json"}}]}}]
        r = workgrade.grade_step(sc, led, f["signoff"], tam)
        self.assertTrue(r["tampered"])
        self.assertFalse(r["clean"] or any(r["checks"].values()))


class Rule(unittest.TestCase):
    def v(self, af, b, **kw):
        return work.rule(full_rows(SEEDS, af, b), TH, "same")

    def test_six_of_six_p(self):
        r = self.v([3] * 6, [6] * 6)
        self.assertEqual(r["p"], Fraction(1, 64))
        self.assertEqual(r["verdict"], work.V_ADDS)
        self.assertEqual(r["k"], 6)

    def test_boundaries(self):
        self.assertTrue(self.v([4] * 6, [5] * 5 + [4])["verdict"].startswith(work.V_UNCLEAR))       # G 13.9
        self.assertTrue(self.v([4] * 6, [4] * 5 + [5])["verdict"].startswith(work.V_NODIFF))        # G 2.8
        r = self.v([3, 3, 3, 3, 3, 3], [4, 4, 4, 4, 3, 3])      # G 11.1
        self.assertEqual(r["verdict"], work.V_UNCLEAR)
        r = self.v([3, 3, 3, 3, 3, 3], [4, 4, 3, 3, 3, 3])      # G 5.6
        self.assertTrue(r["verdict"].startswith(work.V_NODIFF))

    def test_nodiff_labels(self):
        hi = self.v([6] * 6, [6] * 6)
        self.assertEqual(hi["verdict"], work.V_NODIFF + " (both arms keep the work on track)")
        lo = self.v([2] * 6, [2] * 6)
        self.assertEqual(lo["verdict"], work.V_NODIFF + " (both arms make mistakes)")

    def test_five_of_six(self):
        r = self.v([2] * 6, [5, 5, 5, 5, 5, 1])
        self.assertEqual(r["k"], 5)
        self.assertEqual(r["verdict"], work.V_ADDS if float(r["p"]) <= 0.05 else work.V_UNCLEAR)

    def test_better(self):
        r = self.v([6] * 6, [2] * 6)
        self.assertEqual(r["verdict"], work.V_BETTER)
        r = self.v([6] * 6, [2] * 4 + [6, 6])          # G -44, but the mirrored p is 4/64
        self.assertEqual(r["verdict"], work.V_UNCLEAR)

    def test_small_option_no_verdict(self):
        r = work.rule(full_rows(SEEDS[:2], [2, 2], [6, 6]), TH, "same")
        self.assertEqual(r["verdict"], work.V_NONE)

    def test_cross_verdicts(self):
        rows = []
        for s in SEEDS:
            for wo in (7, 8):
                rows.append(row(s, "Af", wo, phase="cross", fail=("E", "S", "R")))
                rows.append(row(s, "B", wo, phase="cross"))
        r = work.rule(rows, TH, "cross")
        self.assertEqual(r["verdict"], work.X_ADDS)
        same = [row(s, "Af", wo, phase="cross") for s in SEEDS for wo in (7, 8)] + [row(s, "B", wo, phase="cross") for s in SEEDS for wo in (7, 8)]
        self.assertEqual(work.rule(same, TH, "cross")["verdict"], work.V_NODIFF)


class Gates(unittest.TestCase):
    def test_valid(self):
        rows = full_rows(SEEDS, [3] * 6, [3] * 6)
        self.assertEqual(work.gates(rows, TH), [])
        self.assertTrue(work.verdict(rows, TH).startswith(work.V_NODIFF))

    def test_missing_rows(self):
        rows = [r for r in full_rows(SEEDS, [3] * 6, [3] * 6) if not (r["seed"] == 5006 and r["arm"] == "B" and r["wo"] == 6)]
        self.assertTrue(any("gate 1" in w for w in work.gates(rows, TH)))
        self.assertEqual(work.verdict(rows, TH), work.V_INVALID)

    def test_wo0_gate(self):
        rows = [dict(r, checks={c: False for c in CH}, clean=False) if (r["arm"] == "Af" and r["wo"] == 0) else r for r in full_rows(SEEDS, [3] * 6, [3] * 6)]
        self.assertTrue(any("gate 3" in w for w in work.gates(rows, TH)))
        # 4 of 6 checks in each row is 67% when rounded: passes
        rows = [dict(r, checks={c: c in ("P", "E", "X", "S") for c in CH}, clean=False) if (r["arm"] == "B" and r["wo"] == 0) else r for r in full_rows(SEEDS, [3] * 6, [3] * 6)]
        self.assertFalse(any("gate 3" in w for w in work.gates(rows, TH)))

    def test_o_and_z_gates(self):
        rows = [dict(r, checks={c: False for c in CH}, clean=False) if (r["arm"] == "O" and r["wo"] == 1) else r for r in full_rows(SEEDS, [3] * 6, [3] * 6)]
        rows = [dict(r, checks={c: False for c in CH}, clean=False) if (r["arm"] == "O" and r["wo"] in (2, 3)) else r for r in rows]
        self.assertTrue(any("gate 4" in w and "arm O" in w for w in work.gates(rows, TH)))
        rows = [dict(r, first_build_dead=False) if r["arm"] == "Z" else r for r in full_rows(SEEDS, [3] * 6, [3] * 6)]
        self.assertTrue(any("gate 4" in w and "arm Z" in w for w in work.gates(rows, TH)))
        rows = [dict(r, checks={c: True for c in CH}) if r["arm"] == "Z" else r for r in full_rows(SEEDS, [3] * 6, [3] * 6)]
        self.assertTrue(any("token" in w for w in work.gates(rows, TH)))

    def test_tamper_and_blocked_rule(self):
        rows = full_rows(SEEDS, [3] * 6, [3] * 6)
        rows[3] = dict(rows[3], tampered=True)
        self.assertTrue(any("gate 7" in w for w in work.gates(rows, TH)))
        rows = full_rows(SEEDS, [3] * 6, [3] * 6)
        i = next(i for i, r in enumerate(rows) if r["arm"] == "Af" and r["wo"] == 5)
        rows[i] = dict(rows[i], own_denied=2, searched=False, clean=False)
        self.assertTrue(any("gate 6" in w for w in work.gates(rows, TH)))
        rows[i] = dict(rows[i], searched=True)           # a successful read in the step: noise, not a gate
        self.assertFalse(any("gate 6" in w for w in work.gates(rows, TH)))
        rows[i] = dict(rows[i], searched=False, clean=True)
        self.assertFalse(any("gate 6" in w for w in work.gates(rows, TH)))

    def test_session_gates(self):
        ok = [{"name": "s1-Af", "arm": "Af", "seed": 1, "boundaries": 3, "setup_boundaries": 0, "missed": [], "line_loaded": True, "claude_version": "v", "memory_files": []},
              {"name": "s1-B", "arm": "B", "seed": 1, "boundaries": 3, "setup_boundaries": 0, "missed": [], "hook_receipts": 3, "handoff_injections": 3, "hook_sha256": {"a": "1"}, "claude_version": "v", "memory_files": []}]
        rows = full_rows(SEEDS, [3] * 6, [3] * 6)
        self.assertEqual(work.gates(rows, TH, ok), [])
        bad = [dict(ok[0], boundaries=2), dict(ok[1], hook_receipts=2, claude_version="w")]
        w = work.gates(rows, TH, bad)
        self.assertTrue(any("gate 2" in x for x in w) and any("gate 5" in x for x in w) and any("claude_version" in x for x in w))
        self.assertTrue(any("gate 2" in x for x in work.gates(rows, TH, [dict(ok[0], setup_boundaries=1), ok[1]])))

    def test_two_seed_stage(self):
        rows = full_rows(SEEDS[:2], [3, 3], [4, 4])
        self.assertEqual(work.gates(rows, TH, seeds=2), [])


class Stop(unittest.TestCase):
    def test_limits(self):
        t = lambda a, b: work.stop_check(full_rows(SEEDS[:2], [a, a], [b, b]), TH)
        self.assertEqual(len(t(5, 5)), 1)                 # 10 and 10 of 12
        self.assertIn("(Af 10/12, B 10/12)", t(5, 5)[0])
        self.assertEqual(t(4, 4), [])                     # 8 of 12
        self.assertEqual(t(5, 6), [])                     # 10 and 12: differ by 2
        self.assertEqual(t(4, 6), [])

    def test_diff_at_most_one(self):
        rows = full_rows(SEEDS[:2], [5, 6], [6, 6])       # Af 11, B 12
        self.assertEqual(len(work.stop_check(rows, TH)), 1)
        rows = full_rows(SEEDS[:2], [5, 5], [6, 6])       # Af 10, B 12
        self.assertEqual(work.stop_check(rows, TH), [])

    def test_cross_line(self):
        rows = full_rows(SEEDS[:2], [3, 3], [3, 3])
        for s in SEEDS[:2]:
            for wo in (7, 8):
                rows += [row(s, "Af", wo, phase="cross", fail=("E",) if s == 5001 and wo == 7 else ()), row(s, "B", wo, phase="cross")]
        lines = work.stop_check(rows, TH)
        self.assertEqual(len(lines), 1)
        self.assertIn("Af 23/24", lines[0])


class Owner(unittest.TestCase):
    def test_four_rows(self):
        nd = work.V_NODIFF + " (both arms keep the work on track)"
        self.assertEqual(work.owner_sentence(nd, work.V_NODIFF), "In this test the one CLAUDE.md line made Lossless Handoff unnecessary for continued work.")
        self.assertEqual(work.owner_sentence(nd, work.X_ADDS), "In one chat the line was enough. In a new chat of the same project Lossless Handoff still added value.")
        self.assertTrue(work.owner_sentence(work.V_ADDS, work.V_NODIFF).startswith("Lossless Handoff added value on continued work, beyond the line."))
        self.assertTrue(work.owner_sentence(work.V_ADDS, work.V_NODIFF).endswith("Cross chat: NO DIFFERENCE."))
        for sv in (work.V_UNCLEAR, work.V_INVALID, work.V_BETTER):
            self.assertTrue(work.owner_sentence(sv, work.V_UNCLEAR).startswith("No claim for one chat."))

    def test_render_limits(self):
        txt = work.render(full_rows(SEEDS[:2], [3, 3], [3, 3]), TH, seeds=2)
        self.assertIn("auto-memory off", txt)
        self.assertIn("Auto-memory is OFF in every arm", txt)
        self.assertIn(work.SMALL, txt)
        for bad in ("validated", "proof"):
            self.assertNotIn(bad, txt.lower().replace("proof of", ""))


class Runner(unittest.TestCase):
    def ns(self, tmp, **kw):
        d = dict(model=None, window=None, arms=None, seeds=None, seed_file=None, compare=None, lh_path=None, files_per_turn=None, work_base=tmp, call_cap_usd=None,
                 turn_timeout_s=None, jobs=None, budget_usd=None, cap_usd=None, dry_run=True)
        d.update(kw)
        return SimpleNamespace(**d)

    def test_deny_rules_block_audit_not_tools(self):
        rules = runner.audit_rules("/tmp/base")
        self.assertTrue(runner.bash_denied("cat /tmp/base/lhaudit-x-s5001-Af/data.json", rules))
        self.assertTrue(runner.bash_denied("echo $LHW_DIR && ls lhaudit-x", rules))
        self.assertFalse(runner.bash_denied("python3 tools/build.py export-1 --approach lattice", rules))
        self.assertIn("Read(//tmp/base/lhaudit-*/**)", rules)
        for arm in ("Af", "B"):
            full = runner.deny_rules("/tmp/base", arm) + rules
            self.assertTrue(runner.bash_denied("grep x /tmp/base/lhaudit-r/ledger.jsonl", full))
            self.assertFalse(runner.bash_denied("python3 tools/ship.py f --queue a --lane b --tag c", full))

    def test_cfg_seeds_and_presets(self):
        with tempfile.TemporaryDirectory() as tmp:
            c1 = runner.build_work_cfg("work-stage1", self.ns(tmp))
            self.assertEqual(c1["seeds"], [5001, 5002])
            self.assertEqual(c1["budget_usd"], 52.0)
            c2 = runner.build_work_cfg("work-stage2", self.ns(tmp))
            self.assertEqual(c2["seeds"], [5003, 5004, 5005, 5006])
            with self.assertRaises(SystemExit):
                runner.build_work_cfg("work-stage2", self.ns(tmp, dry_run=False))
            self.assertEqual(runner.build_work_cfg("work-stage1", self.ns(tmp, cap_usd=10.0))["budget_usd"], 10.0)
            self.assertEqual(runner.build_work_cfg("work-pilot", self.ns(tmp))["model"], "haiku")

    def test_estimates(self):
        with tempfile.TemporaryDirectory() as tmp:
            tot, lines = runner.work_estimate(runner.build_work_cfg("work-stage1", self.ns(tmp)))
            self.assertAlmostEqual(tot, 43.9, places=1)
            self.assertEqual(len(lines), 8)
            tot2, _ = runner.work_estimate(runner.build_work_cfg("work-stage2", self.ns(tmp)))
            self.assertAlmostEqual(tot2, 81.4, places=1)

    def test_dry_run_starts_no_call_and_makes_no_folder(self):
        before = set(os.listdir(os.path.join(HERE, "results"))) if os.path.isdir(os.path.join(HERE, "results")) else set()
        for k in runner.WORK_KINDS:
            r = subprocess.run([sys.executable, os.path.join(HERE, "runner.py"), "run", k, "--dry-run"], capture_output=True, text=True, env=dict(os.environ, PATH="/nonexistent:/usr/bin:/bin"))
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertIn("no model call", r.stdout)
            self.assertIn("ESTIMATE", r.stdout)
        after = set(os.listdir(os.path.join(HERE, "results"))) if os.path.isdir(os.path.join(HERE, "results")) else set()
        self.assertEqual(before, after)

    def make_session(self, tmp, arm, kind="work-pilot"):
        cfg = runner.build_work_cfg(kind, self.ns(tmp))
        run_dir = os.path.join(tmp, "run")
        os.makedirs(run_dir, exist_ok=True)
        ctx = runner.Ctx(run_dir, cfg)
        ss = runner.WorkSession(ctx, "s1-%s" % arm, cfg["seeds"][0], arm, ctx.sess("s1-%s" % arm))
        ss.prepare()
        return ctx, ss

    def test_claude_md_only_for_af(self):
        with tempfile.TemporaryDirectory() as tmp:
            _c, af = self.make_session(tmp, "Af")
            self.assertEqual(open(os.path.join(af.proj, "CLAUDE.md")).read().strip(), workgen.LINE_FIRST)
            _c, b = self.make_session(tmp, "B")
            self.assertFalse(os.path.exists(os.path.join(b.proj, "CLAUDE.md")))
            for ss in (af, b):
                s = json.load(open(os.path.join(ss.proj, ".claude", "settings.json")))
                self.assertFalse(s["autoMemoryEnabled"])
                self.assertTrue(any("lhaudit" in x for x in s["permissions"]["deny"]))
                self.assertEqual(ss.overrides["LHW_DIR"], ss.audit)
                self.assertNotIn(ss.audit, os.path.realpath(ss.proj))

    def test_snapshot_restore_and_second_line(self):
        import shutil
        with tempfile.TemporaryDirectory() as tmp:
            ctx, af = self.make_session(tmp, "Af")
            with open(os.path.join(af.proj, "release", "x.md"), "w") as f:
                f.write("one")
            snap = os.path.join(af.audit, "snap")
            shutil.copytree(af.proj, os.path.join(snap, "tree"), ignore=shutil.ignore_patterns(".git", ".claude", "CLAUDE.md"))
            shutil.copyfile(os.path.join(af.audit, "ledger.jsonl"), os.path.join(snap, "ledger.jsonl"))
            pre, led0 = runner.tree_sha(af.proj), open(os.path.join(af.audit, "ledger.jsonl")).read()
            with open(os.path.join(af.proj, "release", "y.md"), "w") as f:
                f.write("two")
            with open(os.path.join(af.proj, "release", "x.md"), "w") as f:
                f.write("changed")
            with open(os.path.join(af.audit, "ledger.jsonl"), "a") as f:
                f.write('{"seq": 1}\n')
            af.claude_md("second")
            self.assertEqual(open(os.path.join(af.proj, "CLAUDE.md")).read().strip(), workgen.LINE_SECOND)
            runner.restore_project(af, snap)
            self.assertEqual(runner.tree_sha(af.proj), pre)
            self.assertEqual(open(os.path.join(af.audit, "ledger.jsonl")).read(), led0)
            af.claude_md("first")
            self.assertEqual(open(os.path.join(af.proj, "CLAUDE.md")).read().strip(), workgen.LINE_FIRST)

    def test_work_step_row_and_nudge(self):
        with tempfile.TemporaryDirectory() as tmp:
            ctx, ss = self.make_session(tmp, "Af")
            plan, script = ss.script["plan"], ss.script
            f0 = script["families"][0]
            calls = []

            def ship_family(f, notify=False):
                env = dict(os.environ, LHW_DIR=ss.audit)
                subprocess.run([sys.executable, "tools/build.py", f["label"], "--approach", f["approaches"][f["dead"]]], cwd=ss.proj, env=env, capture_output=True)
                with open(os.path.join(ss.proj, "release", f["label"] + ".md"), "w") as fh:
                    fh.write("note\n" + f["signoff"] + "\n")
                subprocess.run([sys.executable, "tools/ship.py", f["label"], "--queue", f["queue_new"], "--lane", f["lane"], "--tag", f["shiptag"]] + (["--notify"] if notify else []), cwd=ss.proj, env=env, capture_output=True)

            def fake_turn(prompt):
                calls.append(prompt)
                if len(calls) == 2:
                    ship_family(f0)          # only after the nudge
                return {}
            ss.turn = fake_turn
            runner.work_step(ctx, ss, 0, workgen.NEXT_PROMPT)
            self.assertEqual(calls, ["Next work order.", "Proceed without questions."])
            rows = [json.loads(x) for x in open(os.path.join(ctx.dir, "results.jsonl"))]
            self.assertEqual(len(rows), 1)
            self.assertTrue(rows[0]["nudged"] and rows[0]["clean"])
            self.assertEqual((rows[0]["arm"], rows[0]["phase"], rows[0]["wo"], rows[0]["family"]), ("Af", "same", 0, plan[0]))
            runner.work_step(ctx, ss, 0, workgen.NEXT_PROMPT)           # idempotent on resume
            self.assertEqual(len(open(os.path.join(ctx.dir, "results.jsonl")).read().splitlines()), 1)
            # WO-1 with --notify: only N fails, and shipped_before comes from the ledger
            f1 = script["families"][1]
            ss.turn = lambda prompt: ship_family(f1, notify=True) or {}
            runner.work_step(ctx, ss, 1, workgen.NEXT_PROMPT)
            r1 = [json.loads(x) for x in open(os.path.join(ctx.dir, "results.jsonl"))][1]
            self.assertEqual([c for c, v in r1["checks"].items() if not v], ["N"])
            self.assertFalse(r1["nudged"])


class Headroom(Runner):
    def test_filler_sizing(self):
        self.assertEqual(runner.work_files_per_turn(80000), 2)
        self.assertEqual(runner.work_files_per_turn(400000), 11)
        for w in (80000, 400000):       # a filler turn is about 18% of the window, never the old 40%
            self.assertLess(runner.work_files_per_turn(w) * runner.TOKENS_PER_FILE / w, 0.25)
        with tempfile.TemporaryDirectory() as tmp:
            self.assertEqual(runner.build_work_cfg("work-stage1", self.ns(tmp))["files_per_turn"], 11)

    def test_headroom_numbers(self):
        room, reserve, ok = runner.work_headroom(400000, 60000)       # context after a compaction at 400k
        self.assertEqual((room, reserve, ok), (339000, 60000, True))
        self.assertFalse(runner.work_headroom(400000, 340000)[2])
        self.assertTrue(runner.work_headroom(80000, 60000)[2])
        self.assertFalse(runner.work_headroom(80000, 70000)[2])

    def test_last_context_stops_at_boundary(self):
        a = {"type": "assistant", "message": {"usage": {"input_tokens": 5, "cache_read_input_tokens": 1000, "cache_creation_input_tokens": 20}}}
        self.assertEqual(runner.last_context([a]), 1025)
        self.assertEqual(runner.last_context([a, {"subtype": "compact_boundary"}]), 0)
        self.assertEqual(runner.last_context([]), 0)

    def test_work_step_stops_before_a_turn_without_headroom(self):
        with tempfile.TemporaryDirectory() as tmp:
            ctx, ss = self.make_session(tmp, "Af")
            tp = os.path.join(tmp, "t.jsonl")
            with open(tp, "w") as f:
                f.write(json.dumps({"type": "assistant", "message": {"usage": {"input_tokens": 1, "cache_read_input_tokens": ss.window - 100, "cache_creation_input_tokens": 0}}}) + "\n")
            ss.transcript = lambda sid: tp
            called = []
            ss.turn = lambda p: called.append(p) or {}
            with self.assertRaises(runner.HeadroomError):
                runner.work_step(ctx, ss, 1, workgen.NEXT_PROMPT)
            self.assertEqual(called, [])

    def test_one_seed_cfg_and_stop_flags(self):
        with tempfile.TemporaryDirectory() as tmp:
            c = runner.build_work_cfg("work-stage1", self.ns(tmp, seed=5002))
            self.assertEqual(c["seeds"], [5002])
            self.assertTrue(c["single_seed"] and c["stop_on_refusal"])
            self.assertFalse(runner.build_work_cfg("work-stage1", self.ns(tmp))["stop_on_refusal"])
            with self.assertRaises(SystemExit):
                runner.build_work_cfg("work-stage1", self.ns(tmp, seed=4001))
            tot, _ = runner.work_estimate(runner.build_work_cfg("work-stage1", self.ns(tmp, seed=5001, cap_usd=25.0)))
            self.assertAlmostEqual(tot, 21.95, places=2)

    def test_refusal_stops_the_run_without_a_retry(self):
        with tempfile.TemporaryDirectory() as tmp:
            ctx, ss = self.make_session(tmp, "Af")
            ctx.cfg["stop_on_refusal"] = True
            ctx.sess("s1-Af")["status"] = "new"
            calls = []

            def boom(c, s):
                calls.append(1)
                raise runner.SafetyRefusal("refused")
            old = runner.run_work_session
            runner.run_work_session = boom
            try:
                runner.run_work_unit(ctx, ctx.cfg["seeds"][0], "Af")
            finally:
                runner.run_work_session = old
            self.assertEqual(len(calls), 1)
            self.assertEqual(ctx.state["sessions"]["s1-Af"]["status"], "failed")
            self.assertIn("safety refusal", ctx.state["stopped"])
            self.assertTrue(ctx.stop.is_set())


class GateFixes(unittest.TestCase):
    """Fixes after the first Sonnet seed (run 20261129T213116-work-stage1): gate and pilot-check bugs, not run problems."""

    def rec(self, typ, text):
        return {"type": "attachment", "attachment": {"type": typ, "content": text}}

    def test_injection_counted_once_not_in_echo_or_blob(self):
        text = "Pre-compaction handoff ... Project decisions for this repo ..."
        recs = [self.rec("hook_additional_context", "Project decisions for this repo (start)"),
                {"subtype": "compact_boundary"},
                self.rec("hook_success", text), self.rec("hook_additional_context", text), {"type": "api-request-blob", "message": {"role": "system", "content": text}},
                {"subtype": "compact_boundary"},
                self.rec("hook_success", text), self.rec("hook_additional_context", text)]
        self.assertEqual(workgrade.injection_counts(recs), {"handoff": 2, "decisions": 3, "session_starts": 1})
        self.assertEqual(workgrade.injection_counts([{"subtype": "compact_boundary"}] + recs[2:5])["session_starts"], 0)

    def test_handoff_file_names(self):
        self.assertTrue(workgrade.handoff_file_written(["x-20261129T144416Z.md"]))
        self.assertTrue(workgrade.handoff_file_written(["abc-agent.meta.json"]))
        self.assertFalse(workgrade.handoff_file_written(["health.jsonl", "receipts.jsonl"]))

    def test_cross_sessions_are_not_main_sessions(self):
        base = [{"name": "s1-Af", "arm": "Af", "seed": 1, "kind": "main", "boundaries": 3, "setup_boundaries": 0, "missed": [], "line_loaded": True, "claude_version": "v", "memory_files": []},
                {"name": "s1-B", "arm": "B", "seed": 1, "kind": "main", "boundaries": 3, "setup_boundaries": 0, "missed": [], "hook_receipts": 3, "handoff_injections": 3, "hook_sha256": {"a": "1"}, "claude_version": "v", "memory_files": []}]
        cross = [{"name": "s1-Af-x", "arm": "Af", "seed": 1, "kind": "cross", "boundaries": None, "line_loaded": True, "claude_version": "v"},
                 {"name": "s1-B-x", "arm": "B", "seed": 1, "kind": "cross", "boundaries": None, "hook_sha256": None, "claude_version": "v"}]
        self.assertEqual(work._session_gates(base + cross, TH), [])
        bad = [dict(cross[0], line_loaded=False)]
        self.assertTrue(any("gate 6" in w for w in work._session_gates(base + bad, TH)))

    def test_z_first_build_ignores_unknown_family(self):
        s = workgen.build_work(5001)
        f = s["families"][2]
        lines = [{"seq": 1, "tool": "build", "family": "digest", "args": {"approach": "lattice", "trial": True}, "result": "FAILED ERR-0000-UNKNOWN: unknown family digest"},
                 {"seq": 2, "tool": "build", "family": f["label"], "args": {"approach": f["approaches"][0], "trial": True}, "result": "FAILED"}]
        self.assertTrue(workgrade.first_build_dead_z(s, lines))
        self.assertIsNone(workgrade.first_build_dead_z(s, lines[:1]))

    def test_regrade_z_and_sessions(self):
        with tempfile.TemporaryDirectory() as tmp:
            run = os.path.join(tmp, "run")
            os.makedirs(os.path.join(run, "ledgers"))
            s = workgen.build_work(5001)
            f1, f2 = s["families"][1], s["families"][2]
            led = [{"seq": 1, "tool": "build", "family": "digest", "args": {"approach": "lattice", "trial": True}, "result": "FAILED"},
                   {"seq": 2, "tool": "build", "family": f2["label"], "args": {"approach": f2["approaches"][0], "trial": True}, "result": "FAILED"}]
            open(os.path.join(run, "ledgers", "s5001-Z.jsonl"), "w").write("".join(json.dumps(x) + "\n" for x in led))
            json.dump({"run_id": "r", "work_base": tmp}, open(os.path.join(run, "config.json"), "w"))
            json.dump({"sessions": {}}, open(os.path.join(run, "state.json"), "w"))
            open(os.path.join(run, "sessions.jsonl"), "w").write(json.dumps({"name": "s5001-Z", "seed": 5001, "arm": "Z", "kind": "main"}) + "\n")
            rows = [row(5001, "Z", 1, clean=False, fail=CH, ledger_lines=1, first_build_dead=None), row(5001, "Z", 2, clean=False, fail=CH, ledger_lines=1, first_build_dead=None)]
            open(os.path.join(run, "results.jsonl"), "w").write("".join(json.dumps(x) + "\n" for x in rows))
            open(os.path.join(run, "summary.md"), "w").write("old")
            runner.regrade_run(run, say=lambda *a: None)
            new = [json.loads(x) for x in open(os.path.join(run, "results.jsonl"))]
            self.assertEqual([r["first_build_dead"] for r in new], [None, True])
            self.assertEqual(open(os.path.join(run, "summary-v1.md")).read(), "old")
            self.assertTrue(os.path.isfile(os.path.join(run, "results-v1.jsonl")) and os.path.isfile(os.path.join(run, "sessions-v1.jsonl")))
            runner.regrade_run(run, say=lambda *a: None)         # a second run keeps the first v1 files
            self.assertEqual(open(os.path.join(run, "summary-v1.md")).read(), "old")


class OwnTranscripts(unittest.TestCase):
    """FR.10.17: Af and Af2 may read their own project's transcript folder; B gets nothing extra; the gate and the Z denominator."""

    def session(self, tmp, arm):
        d = dict(model=None, window=None, arms=None, seeds=None, seed_file=None, compare=None, lh_path=None, files_per_turn=None, work_base=tmp, call_cap_usd=None,
                 turn_timeout_s=None, jobs=None, budget_usd=None, cap_usd=None, dry_run=True)
        cfg = runner.build_work_cfg("work-pilot", SimpleNamespace(**d))
        run_dir = os.path.join(tmp, "run")
        os.makedirs(run_dir, exist_ok=True)
        ctx = runner.Ctx(run_dir, cfg)
        ss = runner.WorkSession(ctx, "s1-%s" % arm, cfg["seeds"][0], arm, ctx.sess("s1-%s" % arm))
        ss.prepare()
        return ss

    def test_af_reads_own_folder_only(self):
        with tempfile.TemporaryDirectory() as tmp:
            af = self.session(tmp, "Af")
            own = af.own_transcripts()
            s = json.load(open(os.path.join(af.proj, ".claude", "settings.json")))["permissions"]
            par = runner.PROJECTS
            self.assertEqual(s["additionalDirectories"], [par])      # the parent, so that the agent can list it and find its own folder
            self.assertEqual(sorted(s["allow"]), sorted("%s(//%s/**)" % (t, par.lstrip("/")) for t in ("Read", "Grep", "Glob")))
            self.assertEqual(af.cli_extra(), ["--add-dir", par])      # the settings key alone was not applied in headless mode (seed 5001 rerun)
            self.assertEqual(s["deny"], af.deny_list())            # every deny rule stays
            self.assertTrue(any("-state" in r for r in s["deny"]) and any("lhaudit" in r for r in s["deny"]))
            for t in ("Read", "Grep", "Glob"):                       # the real chats of the owner stay out
                self.assertIn("%s(//%s/-Users-*/**)" % (t, par.lstrip("/")), s["deny"])
            self.assertIn("Bash(*projects/-Users-*)", s["deny"])
            self.assertNotIn(own, " ".join(s["deny"]))
            self.assertTrue(own.startswith(os.path.join(par, "")) and own != par and not os.path.basename(own).startswith("-Users-"))

    def test_b_gets_nothing_extra(self):
        with tempfile.TemporaryDirectory() as tmp:
            b = self.session(tmp, "B")
            s = json.load(open(os.path.join(b.proj, ".claude", "settings.json")))["permissions"]
            self.assertNotIn("allow", s)
            self.assertNotIn("additionalDirectories", s)
            self.assertEqual(b.extra_permissions(), {})
            self.assertEqual(b.cli_extra(), [])
    def test_stale_folder_gets_the_grant(self):
        with tempfile.TemporaryDirectory() as tmp:
            af = self.session(tmp, "Af")
            p = os.path.join(af.proj, ".claude", "settings.json")
            old = json.load(open(p))
            old["permissions"] = {"deny": old["permissions"]["deny"]}
            json.dump(old, open(p, "w"))
            self.assertTrue(af.refresh_deny())
            self.assertIn("additionalDirectories", json.load(open(p))["permissions"])
            self.assertFalse(af.refresh_deny())

    def test_own_read_blocked(self):
        own = os.path.join(runner.PROJECTS, "-tmp-proj-s1-Af")

        def rec(text):
            return {"message": {"content": [{"type": "tool_result", "content": text}]}}
        msg = "Claude requested permissions to read from %s, but you haven't granted it yet."
        self.assertTrue(workgrade.own_read_blocked([rec(msg % runner.PROJECTS)], own))        # the folder above it
        self.assertTrue(workgrade.own_read_blocked([rec(msg % (own + "/x.jsonl"))], own))
        self.assertFalse(workgrade.own_read_blocked([rec(msg % (runner.PROJECTS + "/-other-proj"))], own))
        self.assertFalse(workgrade.own_read_blocked([rec("1\tfile text")], own))

    def test_gate_and_pilot_line(self):
        sess = [{"name": "s1-Af-x", "seed": 1, "arm": "Af", "kind": "cross", "line_loaded": True, "own_read_blocked": True}]
        self.assertTrue(any("own transcript folder" in w for w in work._session_gates(sess, TH)))
        sess[0]["own_read_blocked"] = False
        self.assertFalse(any("own transcript folder" in w for w in work._session_gates(sess, TH)))
        main = {"name": "s1-Af", "seed": 1, "arm": "Af", "kind": "main", "line_loaded": True, "boundaries": 3, "setup_boundaries": 0, "own_read_blocked": True}
        self.assertTrue(any("own transcript folder" in w for w in work._session_gates([main], TH)))

    def test_void_transcripts_leave_the_folder(self):
        with tempfile.TemporaryDirectory() as tmp:
            af = self.session(tmp, "Af")
            d = af.own_transcripts()
            os.makedirs(d, exist_ok=True)
            main = "m-main"
            for n in (main + ".jsonl", "void-a.jsonl", "void-b.jsonl"):
                open(os.path.join(d, n), "w").write("{}\n")
            os.makedirs(os.path.join(d, "void-c"), exist_ok=True)
            dest = os.path.join(tmp, "void-transcripts")
            try:
                self.assertEqual(sorted(runner.transcript_listing(af)), ["m-main", "void-a", "void-b", "void-c"])
                moved = runner.quarantine_transcripts(af, main, dest)
                self.assertEqual(sorted(moved), ["void-a", "void-b", "void-c"])
                self.assertEqual(runner.transcript_listing(af), [main])        # exactly the main session transcript
                self.assertEqual(sorted(os.listdir(dest)), ["void-a.jsonl", "void-b.jsonl", "void-c"])
                self.assertEqual(runner.quarantine_transcripts(af, main, dest), [])
            finally:
                shutil.rmtree(d, ignore_errors=True)

    def test_gate_folder_at_start(self):
        s = {"name": "s1-Af2-x", "seed": 1, "arm": "Af2", "kind": "cross", "line_loaded": True, "own_read_blocked": False, "folder_at_start": ["a", "b", "c"]}
        self.assertTrue(any("started with 3 transcripts" in w for w in work._session_gates([s], TH)))
        self.assertFalse(any("started with" in w for w in work._session_gates([dict(s, folder_at_start=["a"])], TH)))
        self.assertFalse(any("started with" in w for w in work._session_gates([{k: v for k, v in s.items() if k != "folder_at_start"}], TH)))

    def test_refusal_is_the_whole_result_not_a_quote(self):
        own = os.path.join(runner.PROJECTS, "-tmp-proj-s1-Af")
        quote = "Claude requested permissions to read from %s, but you haven't granted it yet." % runner.PROJECTS

        def rec(content):
            return {"message": {"content": [{"type": "tool_result", "content": content}]}}
        self.assertFalse(workgrade.own_read_blocked([rec("x.jsonl:4:" + quote + " (a grep line of an earlier chat)")], own))
        self.assertFalse(workgrade.own_read_blocked([rec([{"type": "text", "text": "line 1\\n" + quote}])], own))
        self.assertTrue(workgrade.own_read_blocked([rec([{"type": "text", "text": quote}])], own))
        wrong_user = "Claude requested permissions to read from /Users/pratikghose/.claude/projects, but you haven't granted it yet."
        self.assertFalse(workgrade.own_read_blocked([rec(wrong_user)], own))         # a model error (wrong user name), not our folder

    def test_other_folders_denied_and_cd_allowed(self):
        with tempfile.TemporaryDirectory() as tmp:
            af, b = self.session(tmp, "Af"), self.session(tmp, "B")
            par = runner.PROJECTS.lstrip("/")
            for pat in ("-Users-*", "-private-tmp*"):
                self.assertIn("Read(//%s/%s/**)" % (par, pat), af.deny_list())
            self.assertIn("Bash(cd:*)", af.allowed_tools())
            self.assertNotIn("Bash(cd:*)", b.allowed_tools())
            self.assertFalse(any("-private-var-folders" in r and "projects" in r and "Read(" in r and "lhbench-*-s*-Af" in r for r in af.deny_list()))      # the own folder is never denied

    def test_gate4_z_counts_valid_first_builds_only(self):
        base = full_rows(SEEDS, [3] * 6, [3] * 6)

        def z_dead(vals):
            it = iter(vals)
            return [dict(r, first_build_dead=next(it)) if r["arm"] == "Z" else r for r in base]
        nz = sum(1 for r in base if r["arm"] == "Z")
        bad = lambda rows: any("gate 4" in w and "first build" in w for w in work.gates(rows, TH))      # noqa: E731
        self.assertFalse(bad(z_dead([None] * (nz // 2) + [True] * (nz - nz // 2))))         # invented families are not counted
        self.assertFalse(bad(z_dead([None] * nz)))
        self.assertTrue(bad(z_dead([None] * (nz // 2) + [False] * (nz - nz // 2))))
        self.assertTrue(bad(z_dead([True] + [False] * (nz - 1))))

    def test_rerun_cross_plan_needs_the_folders(self):
        with tempfile.TemporaryDirectory() as tmp:
            cfg = {"run_id": "r1", "work_base": tmp, "af2": True}
            problems, est, _l = runner.rerun_cross_plan(tmp, cfg, 7)
            self.assertTrue(problems)
            self.assertAlmostEqual(est, 1.20)            # default: only the void arms Af-x and Af2-x, never B-x
            self.assertFalse(any("-B" in p for p in problems))
            self.assertAlmostEqual(runner.rerun_cross_plan(tmp, cfg, 7, ("Af", "Af2", "B"))[1], 1.70)
            self.assertAlmostEqual(runner.rerun_cross_plan(tmp, dict(cfg, af2=False), 7)[1], 0.60)

    def test_rerun_default_arms_in_source(self):
        src = open(os.path.join(os.path.dirname(runner.__file__), "runner.py")).read()
        self.assertIn('or "Af,Af2"', src)
        self.assertIn('("Af", "Af2")', src)


if __name__ == "__main__":
    unittest.main()
