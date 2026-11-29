#!/usr/bin/env python3
"""Tests of FR.9 (one CLAUDE.md line, no-hint probes): the phrasing label, the CLAUDE.md placement and removal, the verdict wording, the preflight stop,
the block order, the drift rule and the workspace rebuild. No model call."""
import json, os, subprocess, sys, tempfile, unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import gen, mdprobe  # noqa: E402

LINE = "If a value is not in your context, search the transcript files of this session before you answer."


class Verdict(unittest.TestCase):
    def test_wording_at_the_edges(self):
        self.assertEqual(mdprobe.verdict(114), "one CLAUDE.md line closes the no-hint gap in this test")
        self.assertEqual(mdprobe.verdict(120), "one CLAUDE.md line closes the no-hint gap in this test")
        self.assertEqual(mdprobe.verdict(113), "one CLAUDE.md line closes part of the gap")
        self.assertEqual(mdprobe.verdict(101), "one CLAUDE.md line closes part of the gap")
        self.assertEqual(mdprobe.verdict(100), "one CLAUDE.md line does not close the gap")
        self.assertEqual(mdprobe.verdict(88), "one CLAUDE.md line does not close the gap")

    def test_render_has_label_verdict_and_drift(self):
        seeds = [4001, 4002]
        rows = []
        for s in seeds:
            for t in mdprobe.TYPES:
                for i in range(4):
                    for lab, ok in ((mdprobe.LABEL, True), (mdprobe.LABEL_RE, False)):
                        rows.append({"seed": s, "arm": "Af", "type": t, "item": i, "phrasing": lab, "n_target": 10, "correct": ok, "fork_sid": "%s-%s-%s" % (s, t, lab),
                                     "used_lookup": ok, "fork_cost_usd": 0.05})
        sm = mdprobe.summarize(rows, [], [], seeds)
        txt = mdprobe.render(sm, seeds, n_expected=40)
        self.assertIn(mdprobe.EXPLORATORY, txt)
        self.assertIn("Verdict:", txt)
        self.assertIn(mdprobe.DRIFT_LINE, txt)        # neutral_re is 0 of 40: far from 88/120
        self.assertIn("seeds with md >= re: 2 of 2", txt)
        self.assertIn("comes from the original folders", txt)
        self.assertIn("INCOMPLETE", mdprobe.render(sm, seeds, n_expected=120))
        pilot = mdprobe.render(sm, seeds, n_expected=-1)
        self.assertIn("PILOT", pilot)
        self.assertNotIn("Verdict:", pilot)
        self.assertNotIn(mdprobe.DRIFT_LINE, pilot)

    def test_estimate_counts_every_fork_cold(self):
        # a fork with a new prompt cannot read the prefix of an earlier fork, and the kept parents are cold: each fork writes the whole prefix
        import runner
        est, txt = runner.md_probe_estimate([], [], 60, 6, 10.0)
        self.assertAlmostEqual(est, 60 * mdprobe.COLD_FORK_USD)
        self.assertGreater(est, 10.0)        # 60 forks do not fit the old cap of $10
        self.assertIn("cap $10", txt)
        self.assertAlmostEqual(runner.md_probe_estimate([], [], 38, 6, 8.0)[0], 38 * mdprobe.COLD_FORK_USD)


class Resume(unittest.TestCase):
    def rows(self, keys):
        return [{"seed": s, "phrasing": lab, "type": t, "fork_sid": "f-%s-%s-%s" % (s, lab, t), "item": i} for (s, lab, t) in keys for i in range(4)]

    def test_all_forks_in_run_order(self):
        keys = mdprobe.all_forks([4001, 4002], mdprobe.TYPES)
        self.assertEqual(len(keys), 20)
        self.assertEqual([k[1] for k in keys[:10:5]], [mdprobe.LABEL, mdprobe.LABEL_RE])        # odd seed: md block first
        self.assertEqual([k[1] for k in keys[10::5]], [mdprobe.LABEL_RE, mdprobe.LABEL])        # even seed: control first

    def test_missing_forks_skip_the_done_ones(self):
        seeds = [4001, 4002, 4003]
        done_keys = [k for k in mdprobe.all_forks(seeds, mdprobe.TYPES)][:12]       # seed 4001 and 4002 whole, 4003 two forks
        done = mdprobe.done_forks(self.rows(done_keys))
        self.assertEqual(len(done), 12)
        todo = mdprobe.missing_forks(seeds, mdprobe.TYPES, done)
        self.assertEqual(len(todo), 30 - 12)
        self.assertTrue(set(todo).isdisjoint(done))
        self.assertEqual(todo[0][0], 4002)      # the first missing fork is the next one in run order

    def test_rows_without_fork_sid_or_other_labels_are_not_done(self):
        rows = [{"seed": 4001, "phrasing": mdprobe.LABEL, "type": "R"},                       # no fork_sid
                {"seed": 4001, "phrasing": "neutral", "type": "D", "fork_sid": "x"}]          # a source-run label
        self.assertEqual(mdprobe.done_forks(rows), set())

    def test_resume_of_a_missing_run_stops_with_code_2(self):
        import runner
        old = runner.RESULTS
        with tempfile.TemporaryDirectory() as d:
            runner.RESULTS = d
            try:
                ns = type("A", (), dict(src=None, results_base=d, type=None, seed=None, cap_usd=None, dry_run=True, resume="nope", b_from=None, keep_forks=False))()
                self.assertEqual(runner.cmd_md_probe(ns), 2)
            finally:
                runner.RESULTS = old

    def test_run_command_takes_resume_without_from(self):
        out = subprocess.run([sys.executable, os.path.join(HERE, "runner.py"), "md-probe", "--help"], capture_output=True, text=True).stdout
        self.assertIn("--resume", out)
        self.assertNotIn("the following arguments are required: --from", out)


class Phrasing(unittest.TestCase):
    def test_label_uses_the_neutral_prompt(self):
        self.assertEqual(mdprobe.LABEL, "neutral_md")
        self.assertEqual(mdprobe.prompt_phrasing("neutral_md"), "neutral")
        self.assertEqual(mdprobe.prompt_phrasing("neutral_re"), "neutral")
        self.assertEqual(mdprobe.prompt_phrasing("cued"), "cued")
        script = gen.build(4001, gen.GEN_VERSION)
        a = gen.probe_prompt("R", script, "PROBE-x", 10, phrasing=mdprobe.prompt_phrasing("neutral_md"), cue=True)
        b = gen.probe_prompt("R", script, "PROBE-x", 10, phrasing="neutral", cue=True)
        self.assertEqual(a, b)
        self.assertNotIn(LINE, a)

    def test_line_is_the_told_sentence(self):
        self.assertEqual(mdprobe.MD_LINE, LINE)


class Placement(unittest.TestCase):
    def test_place_and_remove(self):
        with tempfile.TemporaryDirectory() as d:
            p = mdprobe.place(d)
            self.assertEqual(p, os.path.join(d, "CLAUDE.md"))
            self.assertEqual(open(p).read(), LINE + "\n")
            self.assertEqual(os.listdir(d), ["CLAUDE.md"])
            self.assertTrue(mdprobe.remove(d))
            self.assertEqual(os.listdir(d), [])

    def test_context_manager_removes_after_an_error(self):
        with tempfile.TemporaryDirectory() as d:
            with self.assertRaises(RuntimeError):
                with mdprobe.md_line(d):
                    self.assertTrue(os.path.isfile(os.path.join(d, "CLAUDE.md")))
                    raise RuntimeError("fork failed")
            self.assertFalse(os.path.lexists(os.path.join(d, "CLAUDE.md")))

    def test_existing_file_stops_and_is_kept(self):
        with tempfile.TemporaryDirectory() as d:
            open(os.path.join(d, "CLAUDE.md"), "w").write("mine\n")
            with self.assertRaises(mdprobe.MdProbeError):
                mdprobe.place(d)
            self.assertFalse(mdprobe.remove(d))       # not ours: never removed
            self.assertEqual(open(os.path.join(d, "CLAUDE.md")).read(), "mine\n")

    def test_only_the_given_folder_is_touched(self):
        with tempfile.TemporaryDirectory() as base:
            af, other = os.path.join(base, "Af"), os.path.join(base, "B")
            os.makedirs(af), os.makedirs(other)
            with mdprobe.md_line(af):
                self.assertEqual(os.listdir(other), [])
            self.assertEqual(os.listdir(af), [])

    def test_block_order_alternates(self):
        self.assertEqual(mdprobe.block_order(4001), ["neutral_md", "neutral_re"])
        self.assertEqual(mdprobe.block_order(4002), ["neutral_re", "neutral_md"])


class Drift(unittest.TestCase):
    def test_ten_points(self):
        self.assertFalse(mdprobe.drifted(88, 120))
        self.assertFalse(mdprobe.drifted(100, 120))       # +10.0 points: not more than 10
        self.assertTrue(mdprobe.drifted(101, 120))
        self.assertTrue(mdprobe.drifted(75, 120))


class Preflight(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.seeds = [4001, 4002]
        self.state = {"s4001-Af": {"sid": "a"}, "s4002-Af": {"sid": "b"}}
        self.rows = [{"seed": s, "arm": "Af", "type": t, "phrasing": "neutral", "n_target": 10} for s in self.seeds for t in mdprobe.TYPES]

    def run_pf(self, state=None, rows=None, boundaries=10, rebuild=True, make_tr=("a", "b")):
        for sid in make_tr:
            open(os.path.join(self.tmp.name, sid + ".jsonl"), "w").write("{}\n")
        return mdprobe.preflight(self.seeds, state or self.state, lambda s: os.path.join(self.tmp.name, "proj%d" % s),
                                 lambda s, sid: os.path.join(self.tmp.name, sid + ".jsonl"), lambda tr: boundaries, rows or self.rows, rebuild=rebuild)

    def test_ok(self):
        self.assertEqual(self.run_pf(), [])

    def test_missing_transcript_stops(self):
        bad = self.run_pf(make_tr=("a",))
        self.assertEqual(len(bad), 1)
        self.assertIn("transcript is missing", bad[0])
        self.assertIn("seed 4002", bad[0])
        self.assertIn("STOPPED", mdprobe.preflight_message(bad))

    def test_missing_session_stops(self):
        bad = self.run_pf(state={"s4001-Af": {"sid": "a"}})
        self.assertTrue(any("no Af session" in b for b in bad))

    def test_missing_folder_stops_without_rebuild_only(self):
        self.assertEqual(self.run_pf(), [])
        self.assertTrue(any("project folder" in b for b in self.run_pf(rebuild=False)))

    def test_wrong_compaction_count_and_existing_claude_md(self):
        self.assertTrue(any("compactions" in b for b in self.run_pf(boundaries=9)))
        os.makedirs(os.path.join(self.tmp.name, "proj4001"))
        open(os.path.join(self.tmp.name, "proj4001", "CLAUDE.md"), "w").write("x")
        self.assertTrue(any("exists already" in b for b in self.run_pf()))

    def test_missing_source_rows(self):
        bad = self.run_pf(rows=[r for r in self.rows if not (r["seed"] == 4002 and r["type"] == "E")])
        self.assertEqual(len(bad), 1)
        self.assertIn("type E", bad[0])

    def test_command_stops_and_creates_no_results_folder(self):
        with tempfile.TemporaryDirectory() as base:
            r = subprocess.run([sys.executable, os.path.join(HERE, "runner.py"), "md-probe", "--from", "no-such-run", "--results-base", base, "--dry-run"],
                               capture_output=True, text=True)
            self.assertEqual(r.returncode, 2)
            self.assertIn("no such source run", r.stderr)
            self.assertEqual(os.listdir(base), [])


class Workspace(unittest.TestCase):
    def test_rebuild_is_deterministic_and_skips_deleted_plant_files(self):
        script = gen.build(4001, gen.GEN_VERSION)
        a = mdprobe.workspace_files(script, 20, 3, 12, gen.GEN_VERSION)
        b = mdprobe.workspace_files(script, 20, 3, 12, gen.GEN_VERSION)
        self.assertEqual(a, b)
        n_fill = len([k for k in a if k not in {f for e in script["events"][:20] for f in (e.get("files") or {})}])
        self.assertGreaterEqual(n_fill, 3)
        for e in script["events"][:20]:
            for f in e.get("delete_after") or []:
                self.assertNotIn(f, a)
        self.assertEqual(mdprobe.workspace_files(script, 0, 0, 12, gen.GEN_VERSION), {})


if __name__ == "__main__":
    unittest.main()
