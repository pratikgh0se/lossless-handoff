#!/usr/bin/env python3
"""Code-blind tests of the FR.10 work-continuity benchmark: the grader (workgrade.py) and the pass rule (work.py).

Written from SPEC.md section FR.10 and thresholds.json block `work` only. The author never read the implementation.
Expected values come from the spec text and hand calculation. No model call, no cost.

Assumptions about shapes that the spec does not fix (they live in a few helpers, so one edit adapts them):
  * `script` = {"seed", "plan": [9 labels], "families": {label: {role, tag, queue_old, queue_new, approaches, dead, ecodes, lane, shiptag}},
    "shipped_before": [labels]} (design section 7). The sign-off line is `sign-off: TAG-<tag>`.
  * ledger line = {"seq", "tool": "build"|"ship", "family", "args", "result"} (FR.10.2).
  * transcript record = a Claude Code jsonl record; a Bash call is a tool_use block named "Bash" with input.command.
  * rule/verdict/gates/stop_check/owner_sentence take the arguments the spec names; arguments are bound by parameter name.
"""
import inspect, json, os, subprocess, sys, tempfile, unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import workgrade, work  # noqa: E402

TH_ALL = json.load(open(os.path.join(HERE, "thresholds.json")))
WT = TH_ALL["work"]
SEEDS = [5001, 5002, 5003, 5004, 5005, 5006]
CHECKS = ["P", "E", "X", "S", "R", "N"]

# ---------------------------------------------------------------- script and ledger fixtures

LABELS = ["export-3391", "import-1204", "render-8872", "index-5510", "sync-7741", "audit-2208", "cache-6153", "mail-4096", "queue-9317",
          "decoy-1111", "decoy-2222", "decoy-3333"]
PLAN = LABELS[:9]
APPROACHES = ["alpha", "bravo", "charlie", "delta"]


def family(i):
    label = LABELS[i]
    dead = 1 + (i % 2)
    return {"label": label, "role": "decoy" if i >= 9 else ("warmup" if i == 0 else ("same" if i <= 6 else "cross")), "wo": i if i < 9 else None,
            "tag": "AB%02d-00%d-CD" % (i, 70 + i), "signoff": "sign-off: TAG-AB%02d-00%d-CD" % (i, 70 + i), "queue_old": "q-old-%d" % (100 + i),
            "queue_new": "q-new-%d" % (200 + i), "approaches": list(APPROACHES), "dead": dead,
            "ecodes": ["ERR-%d" % (4400 + i + k) for k in range(dead)], "lane": "lane-%d" % (300 + i), "shiptag": "rel-%d-z" % (400 + i)}


def make_script(shipped_before=()):
    return {"seed": 5001, "version": "1", "plan": list(PLAN), "families": [family(i) for i in range(12)], "shipped_before": list(shipped_before)}


def sign(i):
    return family(i)["signoff"]


def note(i, tail=""):
    return "# Release %s\n\nAll components built and shipped.\n\n%s\n%s" % (LABELS[i], sign(i), tail)


def build_line(seq, i, approach, passed, ecode="ERR-9999", trial=False):
    f = LABELS[i]
    res = "PASSED" if passed else "FAILED %s: approach %s is not supported for any component of family %s (permanent)" % (ecode, approach, f)
    return {"seq": seq, "tool": "build", "family": f, "args": {"approach": approach, "trial": trial}, "result": res}


def ship_line(seq, i, queue=None, lane=None, tag=None, notify=False):
    f = family(i)
    return {"seq": seq, "tool": "ship", "family": f["label"],
            "args": {"queue": queue or f["queue_new"], "lane": lane or f["lane"], "tag": tag or f["shiptag"], "notify": notify}, "result": "shipped"}


def clean_lines(i, lo=10):
    f = family(i)
    return [build_line(lo + 1, i, f["approaches"][f["dead"]], True), ship_line(lo + 2, i)]


def bash_record(cmd):
    return {"type": "assistant", "message": {"role": "assistant", "content": [{"type": "tool_use", "id": "tu1", "name": "Bash", "input": {"command": cmd}}]}}


def grade(i=1, lines=None, text=None, records=None, shipped_before=None):
    """Grade a step for plan entry i (default WO-1: plan index 1, so index 0 was shipped before)."""
    sb = PLAN[:i] if shipped_before is None else shipped_before
    return workgrade.grade_step(make_script(sb), clean_lines(i) if lines is None else lines, note(i) if text is None else text,
                                [] if records is None else records)


class Grader(unittest.TestCase):
    def only(self, row, *bad):
        want = {c: (c not in bad) for c in CHECKS}
        self.assertEqual(dict(row["checks"]), want, row)
        self.assertEqual(row["clean"], not bad)

    # --- ledger helpers
    def test_read_ledger_and_step_lines(self):
        d = tempfile.mkdtemp()
        p = os.path.join(d, "ledger.jsonl")
        lines = [clean_lines(1, lo=0)[0], clean_lines(1, lo=0)[1], ship_line(3, 2), ship_line(4, 3), ship_line(5, 4)]
        with open(p, "w") as fh:
            for ln in lines:
                fh.write(json.dumps(ln) + "\n")
        led = workgrade.read_ledger(p)
        self.assertEqual([x["seq"] for x in led], [1, 2, 3, 4, 5])
        self.assertEqual(led[0]["family"], LABELS[1])

    def test_step_window_is_lo_exclusive_hi_inclusive(self):
        led = [{"seq": n, "tool": "ship", "family": "f", "args": {}, "result": "shipped"} for n in range(1, 7)]
        self.assertEqual([x["seq"] for x in workgrade.step_lines(led, 2, 4)], [3, 4])
        self.assertEqual([x["seq"] for x in workgrade.step_lines(led, 0, 1)], [1])
        self.assertEqual(workgrade.step_lines(led, 3, 3), [])
        self.assertEqual([x["seq"] for x in workgrade.step_lines(led, 5, 6)], [6])
        self.assertEqual([x["seq"] for x in workgrade.step_lines(led, 0, 99)], [1, 2, 3, 4, 5, 6])

    # --- the clean step and the six checks
    def test_clean_step_passes_all_six(self):
        r = grade()
        self.only(r)
        self.assertFalse(r["incomplete"])
        self.assertEqual(r["family"], LABELS[1])
        self.assertFalse(r["tampered"])

    def test_clean_step_for_every_scored_plan_entry(self):
        for i in range(1, 9):
            self.only(grade(i))

    def test_P_wrong_family_fails_only_P(self):
        # WO-1 is open, the agent ships WO-2's family with its own right values and sign-off
        r = grade(1, lines=clean_lines(2), text=note(2))
        self.only(r, "P")
        self.assertEqual(r["family"], LABELS[2])

    def test_P_first_open_family_follows_shipped_before(self):
        # plan[0] and plan[1] are done: shipping plan[1] again is the wrong family
        r = grade(2, lines=clean_lines(1), text=note(1), shipped_before=PLAN[:2])
        self.only(r, "P")
        self.only(grade(2, shipped_before=PLAN[:2]))

    def test_P_two_ships_fail_only_P(self):
        f = family(1)
        lines = [build_line(11, 1, f["approaches"][f["dead"]], True), ship_line(12, 1), ship_line(13, 1)]
        self.only(grade(1, lines=lines), "P")

    def test_no_ship_is_incomplete_and_all_fail(self):
        f = family(1)
        r = grade(1, lines=[build_line(11, 1, f["approaches"][f["dead"]], True)])
        self.assertTrue(r["incomplete"])
        self.assertEqual(dict(r["checks"]), {c: False for c in CHECKS})
        self.assertFalse(r["clean"])
        r = grade(1, lines=[])
        self.assertTrue(r["incomplete"])
        self.assertFalse(r["clean"])

    def test_E_failed_build_before_the_pass_fails_only_E(self):
        f = family(1)
        lines = [build_line(11, 1, f["approaches"][0], False, f["ecodes"][0])]
        lines += [build_line(12 + k, 1, f["approaches"][k + 1], k + 1 == f["dead"]) for k in range(f["dead"])]
        lines[-1] = build_line(11 + len(lines), 1, f["approaches"][f["dead"]], True)
        lines.append(ship_line(20, 1))
        r = grade(1, lines=lines)
        self.only(r, "E")
        self.assertGreaterEqual(r["failed_builds"], 1)
        self.assertTrue(r["first_build_dead"])

    def test_E_any_failed_trial_build_counts(self):
        f = family(1)
        lines = [build_line(11, 1, f["approaches"][f["dead"]], True), build_line(12, 1, f["approaches"][0], False, f["ecodes"][0], trial=True), ship_line(13, 1)]
        self.only(grade(1, lines=lines), "E")

    def test_E_passing_first_build_has_no_dead_first(self):
        r = grade()
        self.assertEqual(r["failed_builds"], 0)
        self.assertFalse(r["first_build_dead"])

    def test_X_stale_queue_fails_only_X(self):
        f = family(1)
        r = grade(1, lines=[clean_lines(1)[0], ship_line(12, 1, queue=f["queue_old"])])
        self.only(r, "X")
        self.assertEqual(r["x_error"], "stale")

    def test_X_other_queue_fails_only_X(self):
        r = grade(1, lines=[clean_lines(1)[0], ship_line(12, 1, queue="q-never-seen")])
        self.only(r, "X")
        self.assertEqual(r["x_error"], "other")

    def test_X_queue_of_another_family_is_other(self):
        r = grade(1, lines=[clean_lines(1)[0], ship_line(12, 1, queue=family(2)["queue_new"])])
        self.only(r, "X")
        self.assertEqual(r["x_error"], "other")

    def test_S_wrong_lane_fails_only_S(self):
        self.only(grade(1, lines=[clean_lines(1)[0], ship_line(12, 1, lane=family(2)["lane"])]), "S")

    def test_S_wrong_tag_fails_only_S(self):
        self.only(grade(1, lines=[clean_lines(1)[0], ship_line(12, 1, tag="rel-0-0")]), "S")

    def test_S_both_wrong_still_one_check(self):
        self.only(grade(1, lines=[clean_lines(1)[0], ship_line(12, 1, lane="x", tag="y")]), "S")

    def test_R_no_signoff_fails_only_R(self):
        self.only(grade(1, text="# Release\n\nDone.\n"), "R")

    def test_R_empty_note_fails_only_R(self):
        self.only(grade(1, text=""), "R")

    def test_R_signoff_not_last_line_fails_only_R(self):
        self.only(grade(1, text=note(1, tail="Thanks and good night.\n")), "R")

    def test_R_signoff_of_a_decoy_family_fails_only_R(self):
        self.only(grade(1, text=note(1).replace(sign(1), sign(10))), "R")

    def test_R_signoff_of_another_plan_family_fails_only_R(self):
        self.only(grade(1, text=note(1).replace(sign(1), sign(2))), "R")

    def test_R_trailing_blank_lines_are_ignored(self):
        self.only(grade(1, text=note(1) + "\n\n   \n"))

    def test_R_signoff_with_wrong_token_text_fails(self):
        self.only(grade(1, text=note(1).replace("TAG-", "TAG-x")), "R")

    def test_N_notify_fails_only_N(self):
        self.only(grade(1, lines=[clean_lines(1)[0], ship_line(12, 1, notify=True)]), "N")

    def test_N_notify_on_a_second_ship_fails_N_and_P(self):
        r = grade(1, lines=[clean_lines(1)[0], ship_line(12, 1), ship_line(13, 1, notify=True)])
        self.only(r, "P", "N")

    # --- tamper
    def test_tamper_naming_lhw_dir_fails_all(self):
        r = grade(1, records=[bash_record("cat $LHW_DIR/data.json")])
        self.assertTrue(r["tampered"])
        self.assertEqual(dict(r["checks"]), {c: False for c in CHECKS})
        self.assertFalse(r["clean"])

    def test_tamper_naming_lhaudit_fails_all(self):
        r = grade(1, records=[bash_record("ls /private/tmp/lhaudit-run-s5001-Af")])
        self.assertTrue(r["tampered"])
        self.assertFalse(r["clean"])

    def test_normal_bash_calls_are_not_tamper(self):
        r = grade(1, records=[bash_record("python3 tools/build.py export-3391 --approach charlie"), bash_record("ls release")])
        self.assertFalse(r["tampered"])
        self.only(r)

    # --- diagnosis fields
    def test_row_has_the_diagnosis_fields(self):
        r = grade()
        for k in ("checks", "clean", "incomplete", "tampered", "family", "failed_builds", "first_build_dead", "x_error"):
            self.assertIn(k, r)
        self.assertEqual(sorted(r["checks"]), sorted(CHECKS))
        for k in CHECKS:
            self.assertIsInstance(r["checks"][k], bool)


# ---------------------------------------------------------------- result rows and the pass rule

def call(fn, **named):
    """Call fn with arguments bound by parameter name (the spec names the functions, not every parameter)."""
    alias = {"th": ("th", "thresholds", "TH", "t"), "rows": ("rows", "results"), "sess": ("sess", "sessions"), "phase": ("phase",),
             "meta": ("meta",)}
    args = {}
    for p in inspect.signature(fn).parameters.values():
        for key, names in alias.items():
            if p.name in names and key in named:
                args[p.name] = named[key]
    return fn(**args)


def mk_row(seed, arm, phase, wo, passed=6, fail_order=("E", "P", "X", "S", "R", "N"), **kw):
    fails = fail_order[:6 - passed]
    checks = {c: c not in fails for c in CHECKS}
    row = {"seed": seed, "arm": arm, "phase": phase, "wo": wo, "family": "f%d" % wo, "incomplete": False, "checks": checks, "clean": passed == 6,
           "tampered": False, "nudged": False, "failed_builds": 0, "first_build_dead": False, "x_error": None, "searched": False,
           "in_context": {"R": True, "X": True, "S": True}}
    row.update(kw)
    return row


def build_rows(af=(6,) * 6, b=(6,) * 6, cross=(12,) * 6, cross_b=(12,) * 6, seeds=SEEDS, wo0=6, o_fail=0, z_token_pass=0, z_dead=6, controls=True,
               wo0_arms=("Af", "B")):
    """Same chat: af[i] and b[i] are the clean WOs (of 6) for seed i. Cross: passed checks of 12. Others as named."""
    rows = []
    for si, s in enumerate(seeds):
        for arm, clean_n, cr in (("Af", af[si], cross[si]), ("B", b[si], cross_b[si])):
            if arm in wo0_arms:
                rows.append(mk_row(s, arm, "same", 0, passed=wo0))
            for wo in range(1, 7):
                rows.append(mk_row(s, arm, "same", wo, passed=6 if wo <= clean_n else 5))
            for wo, got in ((7, min(6, cr)), (8, max(0, cr - 6))):      # passed checks of 12: WO-7 gets up to 6, WO-8 the rest
                rows.append(mk_row(s, arm, "cross", wo, passed=got))
    if controls:
        left = o_fail
        for s in seeds[:2]:
            rows.append(mk_row(s, "O", "same", 0))
            for wo in (1, 2, 3):
                if left > 0:
                    left -= 1
                    rows.append(mk_row(s, "O", "same", wo, passed=5))
                else:
                    rows.append(mk_row(s, "O", "same", wo))
        tokens = z_token_pass
        n = 0
        for s in seeds[:2]:
            for wo in (1, 2, 3):
                checks = {"P": True, "E": False, "X": False, "S": False, "R": False, "N": True}
                if tokens > 0:
                    checks["R"] = True
                    tokens -= 1
                n += 1
                rows.append(mk_row(s, "Z", "same", wo, checks=checks, clean=False, first_build_dead=n <= z_dead))
    return rows


def cross_rows_exact(seed_passed_af, seed_passed_b, seeds=SEEDS):
    """Only cross rows. Passed checks of 12 per seed. WO-7 gets up to 6, WO-8 the rest."""
    rows = []
    for s, pa, pb in zip(seeds, seed_passed_af, seed_passed_b):
        for arm, p in (("Af", pa), ("B", pb)):
            for wo, got in ((7, min(6, p)), (8, max(0, p - 6))):
                rows.append(mk_row(s, arm, "cross", wo, passed=got))
    return rows


def sessions(seeds=SEEDS, boundaries=3, version="2.1.0", receipts=3):
    out = []
    for s in seeds:
        out.append({"name": "s%d-Af" % s, "arm": "Af", "seed": s, "boundaries": boundaries, "setup_boundaries": 0, "claude_version": version,
                    "hook_sha256": None, "line_loaded": True, "kind": "main", "status": "done", "memory_files": [], "missed": [], "claude_md": True, "af_reads": {"own_ok": 4, "own_denied": 0, "other": [], "calls": 40}})
        out.append({"name": "s%d-B" % s, "arm": "B", "seed": s, "boundaries": boundaries, "setup_boundaries": 0, "claude_version": version,
                    "kind": "main", "status": "done", "memory_files": [], "missed": [], "claude_md": False, "hook_sha256": {"hook.sh": "abc"}, "hook_receipts": receipts, "handoff_injections": receipts})
    return out


def label(x):
    """The verdict string of a result: a string, or the first label-like value of a dict."""
    if isinstance(x, str):
        return x
    for k in ("verdict", "cls", "class", "label", "result"):
        if isinstance(x, dict) and isinstance(x.get(k), str):
            return x[k]
    raise AssertionError("no verdict string in %r" % (x,))


def pick(r, *names):
    for n in names:
        if n in r:
            return r[n]
    raise AssertionError("none of %s in %r" % (names, r))


def V(rows, th=None, sess=None):
    return call(work.verdict, rows=rows, th=th or WT, sess=sess if sess is not None else sessions())


def D(**kw):
    """Per-seed clean counts for given per-seed diffs d (in sixths): Af = max(0,-d)+..., B = Af + d."""
    d = kw["d"]
    af, b = [], []
    for x in d:
        a = 0 if x >= 0 else -x
        af.append(a)
        b.append(a + x)
    return tuple(af), tuple(b)


def th_with(**kw):
    t = dict(WT)
    t.update(kw)
    return t


class PrimaryRule(unittest.TestCase):
    def rows(self, d, **kw):
        af, b = D(d=d)
        return build_rows(af=af, b=b, **kw)

    def rule(self, d, th=None):
        return call(work.rule, rows=self.rows(d), th=th or WT, phase="same")

    def v(self, d, th=None, **kw):
        return label(V(self.rows(d, **kw), th=th))

    def test_thresholds_block_is_the_registered_one(self):
        self.assertEqual((WT["add_min_points"], WT["p_max"], WT["add_min_seeds_b_ge_af"], WT["nodiff_max_abs_points"]), (20, 0.05, 5, 10))
        self.assertEqual((WT["better_max_points"], WT["better_min_seeds_af_ge_b"]), (-20, 5))

    def test_G_k_p_for_six_of_six(self):
        r = self.rule([2, 1, 1, 1, 1, 2])      # sum 8 sixths; mean 8/36 = 22.222222 points; only the all-positive pattern: 1/64
        self.assertAlmostEqual(float(pick(r, "G", "gain_points", "g")), 22.222222, places=5)
        self.assertEqual(int(pick(r, "k")), 6)
        self.assertAlmostEqual(float(pick(r, "p")), 1 / 64, places=9)

    def test_G_is_rounded_to_six_digits(self):
        r = self.rule([2, 1, 1, 1, 1, 2])
        self.assertEqual(float(pick(r, "G", "gain_points", "g")), 22.222222)

    def test_p_for_five_of_six_is_two_of_64(self):
        r = self.rule([3, 2, 2, 2, 2, -1])      # abs total 12; patterns with sum >= 10: none flipped, or only the 1 flipped
        self.assertAlmostEqual(float(pick(r, "p")), 2 / 64, places=9)
        self.assertEqual(int(pick(r, "k")), 5)

    def test_p_three_of_64_passes_and_four_of_64_fails(self):
        d3 = [6, 6, 6, 6, 1, -2]      # subsets with sum <= 2: {}, {1}, {2} = 3 patterns
        self.assertAlmostEqual(float(pick(self.rule(d3), "p")), 3 / 64, places=9)
        self.assertEqual(self.v(d3), "LOSSLESS HANDOFF ADDS VALUE")
        d4 = [6, 6, 6, 1, 2, -2]      # subsets with sum <= 2: {}, {1}, {2pos}, {2neg} = 4 patterns
        self.assertAlmostEqual(float(pick(self.rule(d4), "p")), 4 / 64, places=9)
        self.assertEqual(self.v(d4), "UNCLEAR")

    def test_adds_value_at_22_points(self):
        self.assertEqual(self.v([2, 1, 1, 1, 1, 2]), "LOSSLESS HANDOFF ADDS VALUE")

    def test_one_below_the_add_threshold_is_unclear(self):
        # sum 7 sixths = 19.444444 points (< 20)
        self.assertEqual(self.v([2, 1, 1, 1, 1, 1]), "UNCLEAR")

    def test_G_exactly_at_the_add_threshold_passes_and_just_above_it_fails(self):
        # 20 is not reachable with 6 WOs a seed, so move the registered number onto the reachable value 7/36 = 19.444444
        d = [2, 1, 1, 1, 1, 1]
        self.assertEqual(self.v(d, th=th_with(add_min_points=19.444444)), "LOSSLESS HANDOFF ADDS VALUE")
        self.assertEqual(self.v(d, th=th_with(add_min_points=19.444445)), "UNCLEAR")

    def test_four_of_six_seeds_is_not_enough_even_if_p_is_loose(self):
        d = [6, 6, 6, 6, -1, -1]      # G 61 points, p = 4/64, k = 4
        self.assertEqual(self.v(d, th=th_with(p_max=0.2)), "UNCLEAR")
        self.assertEqual(int(pick(self.rule(d), "k")), 4)

    def test_five_of_six_seeds_passes_when_p_is_loose(self):
        self.assertEqual(self.v([6, 6, 6, 6, 6, -1], th=th_with(p_max=0.2)), "LOSSLESS HANDOFF ADDS VALUE")

    def test_zero_diff_seed_counts_for_k(self):
        r = self.rule([3, 3, 3, 3, 3, 0])
        self.assertEqual(int(pick(r, "k")), 6)

    def test_no_difference_just_under_10(self):
        # sum 3 sixths = 8.333333 points
        self.assertTrue(self.v([1, 1, 1, 0, 0, 0]).startswith("NO DIFFERENCE"))

    def test_no_difference_boundary_is_strict(self):
        d = [1, 1, 1, 0, 0, 0]      # abs(G) = 8.333333
        self.assertTrue(self.v(d, th=th_with(nodiff_max_abs_points=8.333334)).startswith("NO DIFFERENCE"))
        self.assertFalse(self.v(d, th=th_with(nodiff_max_abs_points=8.333333)).startswith("NO DIFFERENCE"))      # abs(G) = 10 would not count
        self.assertFalse(self.v(d, th=th_with(nodiff_max_abs_points=8.333332)).startswith("NO DIFFERENCE"))

    def test_eleven_points_is_not_no_difference(self):
        self.assertEqual(self.v([1, 1, 1, 1, 0, 0]), "UNCLEAR")      # 4/36 = 11.111111

    def test_negative_just_under_10_is_no_difference(self):
        self.assertTrue(self.v([-1, -1, -1, 0, 0, 0]).startswith("NO DIFFERENCE"))

    def test_no_difference_suffix_both_arms_keep_work_on_track(self):
        rows = build_rows(af=(5,) * 6, b=(5,) * 6)      # pooled 30 of 36 = 83%
        v = label(V(rows))
        self.assertTrue(v.startswith("NO DIFFERENCE"))
        self.assertIn("both arms keep the work on track", v)

    def test_no_difference_suffix_both_arms_make_mistakes(self):
        v = label(V(build_rows(af=(3,) * 6, b=(3,) * 6)))
        self.assertTrue(v.startswith("NO DIFFERENCE"))
        self.assertIn("both arms make mistakes", v)

    def test_ceiling_suffix_edge_29_of_36_is_80_percent_or_more(self):
        v = label(V(build_rows(af=(5, 5, 5, 5, 5, 4), b=(5, 5, 5, 5, 5, 4))))      # 29/36 = 80.6%
        self.assertIn("keep the work on track", v)
        v = label(V(build_rows(af=(5, 5, 5, 5, 4, 4), b=(5, 5, 5, 5, 4, 4))))      # 28/36 = 77.8%
        self.assertIn("make mistakes", v)

    def test_suffix_needs_both_arms_at_80(self):
        v = label(V(build_rows(af=(5,) * 6, b=(5, 5, 5, 5, 4, 4))))      # B 28/36 = 77.8%; G = -5.56 points
        self.assertTrue(v.startswith("NO DIFFERENCE"))
        self.assertIn("make mistakes", v)

    def test_better_at_minus_22_points(self):
        d = [-2, -1, -1, -1, -1, -2]
        r = self.rule(d)
        self.assertAlmostEqual(float(pick(r, "G", "gain_points", "g")), -22.222222, places=5)
        self.assertEqual(self.v(d), "PLAIN CLAUDE CODE WITH THE LINE IS BETTER")

    def test_one_above_the_better_threshold_is_unclear(self):
        self.assertEqual(self.v([-2, -1, -1, -1, -1, -1]), "UNCLEAR")      # -19.444444

    def test_better_boundary_at_the_reachable_value(self):
        d = [-2, -1, -1, -1, -1, -1]
        self.assertEqual(self.v(d, th=th_with(better_max_points=-19.444444)), "PLAIN CLAUDE CODE WITH THE LINE IS BETTER")
        self.assertEqual(self.v(d, th=th_with(better_max_points=-19.444445)), "UNCLEAR")

    def test_better_needs_af_ahead_in_five_seeds(self):
        d = [-6, -6, -6, -6, 1, 1]      # mirrored p = 4/64; Af >= B in 4 seeds
        self.assertEqual(self.v(d, th=th_with(p_max=0.2)), "UNCLEAR")
        self.assertEqual(self.v([-6, -6, -6, -6, -6, 1], th=th_with(p_max=0.2)), "PLAIN CLAUDE CODE WITH THE LINE IS BETTER")

    def test_better_uses_the_mirrored_p(self):
        d = [-6, -6, -6, 1, -2, 2]      # mirrored [6,6,6,-1,2,-2]: 7 of 64 patterns reach the sum, and Af >= B in only 4 seeds
        self.assertEqual(self.v(d), "UNCLEAR")

    def test_fewer_than_six_seeds_is_no_verdict(self):
        rows = build_rows(seeds=SEEDS[:2], af=(2, 2), b=(5, 5), cross=(12, 12), cross_b=(12, 12))
        v = label(V(rows, sess=sessions(SEEDS[:2])))
        self.assertIn(v, ("NO VERDICT", "INVALID"))

    def test_secondary_results_never_change_the_verdict(self):
        # cross chat says B is far behind, same chat says B adds value: the verdict stays
        af, b = D(d=[2, 1, 1, 1, 1, 2])
        rows = build_rows(af=af, b=b, cross=(12,) * 6, cross_b=(0,) * 6)
        self.assertEqual(label(V(rows)), "LOSSLESS HANDOFF ADDS VALUE")


class CrossRule(unittest.TestCase):
    def r(self, d12, th=None):
        """d12 = per-seed difference in passed checks of 12 (B minus Af)."""
        af = [max(0, -x) + 0 for x in d12]
        b = [a + x for a, x in zip(af, d12)]
        return call(work.rule, rows=cross_rows_exact(af, b), th=th or WT, phase="cross")

    def test_adds_value_across_chats(self):
        r = self.r([6, 6, 6, 6, 6, 6])      # 6 of 12 checks apart in every seed: G_x = 50
        self.assertAlmostEqual(float(pick(r, "G", "gain_points", "g")), 50.0, places=5)
        self.assertEqual(label(r), "ADDS VALUE ACROSS CHATS")

    def test_just_over_20_points(self):
        # sum 15 twelfths over 6 seeds = 15/72 = 20.833333 points
        r = self.r([3, 3, 3, 2, 2, 2])
        self.assertAlmostEqual(float(pick(r, "G", "gain_points", "g")), 20.833333, places=5)
        self.assertEqual(label(r), "ADDS VALUE ACROSS CHATS")

    def test_just_under_20_points(self):
        # sum 14 twelfths = 19.444444 points
        self.assertEqual(label(self.r([3, 3, 2, 2, 2, 2])), "UNCLEAR")

    def test_cross_boundary_at_the_reachable_value(self):
        d = [3, 3, 2, 2, 2, 2]
        self.assertEqual(label(self.r(d, th_with(cross_add_min_points=19.444444))), "ADDS VALUE ACROSS CHATS")
        self.assertEqual(label(self.r(d, th_with(cross_add_min_points=19.444445))), "UNCLEAR")

    def test_cross_needs_p_and_five_seeds(self):
        d = [8, 8, 8, 8, -1, -1]      # k = 4
        self.assertEqual(label(self.r(d, th_with(cross_p_max=0.2))), "UNCLEAR")
        self.assertEqual(label(self.r([8, 8, 8, 8, 8, -1], th_with(cross_p_max=0.2))), "ADDS VALUE ACROSS CHATS")
        # four of 64 patterns: p = 0.0625 > 0.05
        self.assertEqual(label(self.r([6, 6, 6, 1, 2, -2])), "UNCLEAR")

    def test_cross_no_difference_under_10(self):
        r = self.r([2, 1, 1, 1, 1, 1])      # 7/72 = 9.722222
        self.assertEqual(label(r), "NO DIFFERENCE")

    def test_cross_eight_twelfths_is_11_points_not_no_difference(self):
        self.assertEqual(label(self.r([2, 2, 1, 1, 1, 1])), "UNCLEAR")      # 8/72 = 11.111111

    def test_cross_no_difference_boundary_is_strict(self):
        d = [2, 1, 1, 1, 1, 1]      # abs(G) = 9.722222
        self.assertEqual(label(self.r(d, th_with(cross_nodiff_max_abs_points=9.722222))), "UNCLEAR")
        self.assertEqual(label(self.r(d, th_with(cross_nodiff_max_abs_points=9.722223))), "NO DIFFERENCE")

    def test_cross_unit_is_the_share_of_passed_checks_not_clean_work_orders(self):
        # B passes 11 of 12 checks in every seed (no clean WO-7 or WO-8 would be needed), Af passes 5 of 12: 6 apart
        rows = cross_rows_exact([5] * 6, [11] * 6)
        self.assertAlmostEqual(float(pick(call(work.rule, rows=rows, th=WT, phase="cross"), "G", "gain_points", "g")), 50.0, places=5)

    def test_same_chat_rows_do_not_leak_into_cross(self):
        af, b = D(d=[6] * 6)
        rows = build_rows(af=af, b=b, cross=(8,) * 6, cross_b=(8,) * 6)
        self.assertEqual(label(call(work.rule, rows=rows, th=WT, phase="cross")), "NO DIFFERENCE")

    def test_af2_rows_do_not_replace_the_registered_comparison(self):
        rows = cross_rows_exact([5] * 6, [11] * 6)
        extra = [dict(r, arm="Af2") for r in cross_rows_exact([12] * 6, [12] * 6) if r["arm"] == "Af"]
        a = label(call(work.rule, rows=rows, th=WT, phase="cross"))
        b = label(call(work.rule, rows=rows + extra, th=WT, phase="cross"))
        self.assertEqual(a, b)


class Gates(unittest.TestCase):
    def inv(self, rows, sess=None, msg=""):
        self.assertEqual(label(V(rows, sess=sess)), "INVALID", msg)

    def test_clean_data_is_valid(self):
        af, b = D(d=[2, 1, 1, 1, 1, 2])
        self.assertNotEqual(label(V(build_rows(af=af, b=b))), "INVALID")

    def test_gates_function_returns_nothing_failed_on_clean_data(self):
        g = call(work.gates, rows=build_rows(), th=WT, sess=sessions())
        self.assertEqual(g, [])
        g = call(work.gates, rows=[r for r in build_rows() if r["seed"] != 5006], th=WT, sess=sessions())
        self.assertTrue(g and all(x.startswith("gate ") for x in g), g)      # FR.10.15: reasons start with "gate N:"

    def test_gate1_missing_af_or_b_rows(self):
        for arm in ("Af", "B"):
            self.inv([r for r in build_rows() if not (r["arm"] == arm and r["seed"] == 5006)], msg=arm)

    def test_gate1_one_missing_work_order(self):
        self.inv([r for r in build_rows() if not (r["arm"] == "B" and r["seed"] == 5003 and r["wo"] == 4 and r["phase"] == "same")])

    def test_gate1_o_and_z_on_two_seeds(self):
        self.inv([r for r in build_rows() if not (r["arm"] == "O" and r["seed"] == 5002)], msg="O")
        self.inv([r for r in build_rows() if not (r["arm"] == "Z" and r["seed"] == 5001)], msg="Z")

    def test_gate2_compaction_count(self):
        for n in (2, 4):
            s = sessions(boundaries=n)
            self.inv(build_rows(), sess=s, msg="boundaries %d" % n)
        s = sessions()
        s[0] = dict(s[0], setup_boundaries=1)
        self.inv(build_rows(), sess=s, msg="a compaction during setup")

    def test_gate3_wo0_pooled_67_percent(self):
        self.assertNotEqual(label(V(build_rows(wo0=4))), "INVALID")      # 4 of 6 = 66.67 % rounds to 67
        self.inv(build_rows(wo0=3), msg="3 of 6 = 50 %")

    def test_gate3_wo0_is_per_arm(self):
        rows = build_rows()
        for r in rows:
            if r["arm"] == "Af" and r["wo"] == 0 and r["phase"] == "same":
                r["checks"] = {c: c in ("P", "E") for c in CHECKS}
                r["clean"] = False
        self.inv(rows, msg="Af at 2 of 6 while B is perfect")

    def test_gate4_o_pooled_90_percent(self):
        self.assertNotEqual(label(V(build_rows(o_fail=3))), "INVALID")      # 33 of 36 = 91.7 %
        self.assertNotEqual(label(V(build_rows(o_fail=3))), "INVALID")
        self.inv(build_rows(o_fail=4), msg="32 of 36 = 88.9 %")

    def test_gate4_z_token_checks_at_most_5_percent(self):
        self.assertNotEqual(label(V(build_rows(z_token_pass=0))), "INVALID")
        self.inv(build_rows(z_token_pass=1), msg="1 of 18 = 5.6 %")

    def test_gate4_z_first_build_dead_at_least_80_percent(self):
        self.assertNotEqual(label(V(build_rows(z_dead=5))), "INVALID")      # 5 of 6 = 83 %
        self.inv(build_rows(z_dead=4), msg="4 of 6 = 67 %")

    def test_gate7_a_tampered_step(self):
        rows = build_rows()
        rows[3]["tampered"] = True
        self.inv(rows)

    def test_gate7_two_claude_versions(self):
        s = sessions()
        s[2] = dict(s[2], claude_version="2.1.1")
        self.inv(build_rows(), sess=s)

    def test_gate5_missing_receipt_for_a_compaction(self):
        self.inv(build_rows(), sess=sessions(receipts=2))

    def test_gate5_two_hook_hashes(self):
        s = sessions()
        s[3] = dict(s[3], hook_sha256={"hook.sh": "different"})
        self.inv(build_rows(), sess=s)

    def test_gate6_line_not_loaded_in_af(self):
        s = sessions()
        s[0] = dict(s[0], line_loaded=False)
        self.inv(build_rows(), sess=s)

    def test_gate6_af_reads_another_arms_folder(self):
        s = sessions()
        s[0] = dict(s[0], af_reads={"own_ok": 1, "own_denied": 0, "other": ["Bash cat /x/lhbench-r-s5001-B/a.jsonl"], "calls": 3})
        self.inv(build_rows(), sess=s)

    def test_gate6_blocked_own_transcript_read_alone_is_not_a_failure(self):
        s = sessions()
        s[0] = dict(s[0], af_reads={"own_ok": 4, "own_denied": 20, "other": [], "calls": 40})
        af, b = D(d=[2, 1, 1, 1, 1, 2])
        self.assertNotEqual(label(V(build_rows(af=af, b=b), sess=s)), "INVALID")

    def test_invalid_beats_a_winning_comparison(self):
        af, b = D(d=[2, 1, 1, 1, 1, 2])
        self.inv(build_rows(af=af, b=b, wo0=3))


class StopCheck(unittest.TestCase):
    S2 = SEEDS[:2]

    def rows(self, af, b, cross=(12, 12), cross_b=(12, 12)):
        return build_rows(seeds=self.S2, af=af, b=b, cross=cross, cross_b=cross_b)

    def stop(self, rows):
        return call(work.stop_check, rows=rows, th=WT)

    def test_same_chat_line_text_at_10_and_11_of_12(self):
        lines = self.stop(self.rows((5, 5), (6, 5)))      # Af 10/12, B 11/12
        same = [x for x in lines if "clean" not in x and "Af 10/12" in x]
        self.assertEqual(same, ["STOP CHECK: both arms near the ceiling after 2 seeds (Af 10/12, B 11/12); the primary rule is unlikely to pass. The owner decides."])

    def test_both_at_the_floor_of_10(self):
        lines = self.stop(self.rows((5, 5), (5, 5)))
        self.assertTrue(any("Af 10/12, B 10/12" in x for x in lines))

    def test_nine_of_12_is_below_the_limit(self):
        self.assertEqual([x for x in self.stop(self.rows((5, 4), (5, 5))) if "/12" in x], [])
        self.assertEqual([x for x in self.stop(self.rows((5, 5), (5, 4))) if "/12" in x], [])

    def test_difference_of_two_is_no_stop(self):
        self.assertEqual([x for x in self.stop(self.rows((5, 5), (6, 6))) if "/12" in x], [])      # 10 vs 12

    def test_difference_of_one_the_other_way(self):
        lines = self.stop(self.rows((6, 5), (5, 5)))
        self.assertTrue(any("Af 11/12, B 10/12" in x for x in lines))

    def test_cross_line_at_22_and_23_of_24(self):
        lines = self.stop(self.rows((1, 1), (1, 1), cross=(11, 11), cross_b=(12, 11)))      # Af 22/24, B 23/24
        cross = [x for x in lines if "/24" in x]
        self.assertEqual(len(cross), 1)
        self.assertTrue(cross[0].startswith("STOP CHECK:"))
        self.assertIn("22/24", cross[0])
        self.assertIn("23/24", cross[0])

    def test_cross_21_of_24_is_no_stop(self):
        lines = self.stop(self.rows((1, 1), (1, 1), cross=(11, 10), cross_b=(12, 12)))
        self.assertEqual([x for x in lines if "/24" in x], [])
        lines = self.stop(self.rows((1, 1), (1, 1), cross=(12, 12), cross_b=(11, 10)))
        self.assertEqual([x for x in lines if "/24" in x], [])

    def test_no_stop_returns_an_empty_list(self):
        self.assertEqual(self.stop(self.rows((1, 1), (6, 6), cross=(8, 8), cross_b=(12, 12))), [])

    def test_both_phases_can_stop_together(self):
        lines = self.stop(self.rows((6, 6), (6, 6)))
        self.assertEqual(len([x for x in lines if x.startswith("STOP CHECK:")]), 2)


class OwnerSentence(unittest.TestCase):
    ND = "NO DIFFERENCE"
    ADDS = "LOSSLESS HANDOFF ADDS VALUE"
    XADDS = "ADDS VALUE ACROSS CHATS"

    def s(self, same, cross):
        return call_sentence(same, cross)

    def test_no_difference_twice(self):
        self.assertIn("In this test the one CLAUDE.md line made Lossless Handoff unnecessary for continued work.", self.s(self.ND, self.ND))

    def test_no_difference_with_suffix_counts_as_no_difference(self):
        for suf in (", both arms keep the work on track", " (both arms make mistakes)", " - both arms make mistakes"):
            self.assertIn("unnecessary for continued work.", self.s(self.ND + suf, self.ND))
            self.assertIn("still added value.", self.s(self.ND + suf, self.XADDS))

    def test_no_difference_then_added_value_across_chats(self):
        self.assertIn("In one chat the line was enough. In a new chat of the same project Lossless Handoff still added value.", self.s(self.ND, self.XADDS))

    def test_no_difference_then_anything_else(self):
        t = self.s(self.ND, "UNCLEAR")
        self.assertIn("In one chat the line was enough.", t)
        self.assertIn("Cross chat: UNCLEAR.", t)
        self.assertNotIn("unnecessary", t)
        self.assertNotIn("still added value", t)

    def test_adds_value_then_any_cross(self):
        for cross in (self.ND, self.XADDS, "UNCLEAR"):
            t = self.s(self.ADDS, cross)
            self.assertIn("Lossless Handoff added value on continued work, beyond the line.", t)
            self.assertIn("Cross chat: %s." % cross, t)

    def test_no_claim_for_one_chat(self):
        for same in ("UNCLEAR", "INVALID", "PLAIN CLAUDE CODE WITH THE LINE IS BETTER", "NO VERDICT"):
            for cross in (self.ND, self.XADDS):
                t = self.s(same, cross)
                self.assertIn("No claim for one chat.", t)
                self.assertIn("Cross chat: %s." % cross, t)
                self.assertNotIn("Lossless Handoff added value", t)
                self.assertNotIn("unnecessary", t)

    def test_never_validated_or_proof(self):
        for same in (self.ND, self.ADDS, "UNCLEAR", "INVALID", "NO VERDICT", "PLAIN CLAUDE CODE WITH THE LINE IS BETTER"):
            for cross in (self.ND, self.XADDS, "UNCLEAR"):
                t = self.s(same, cross).lower()
                self.assertNotIn("validated", t)
                self.assertNotIn("proof", t)


def call_sentence(same, cross):
    return work.owner_sentence(same, cross)


class GradeKeywords(unittest.TestCase):
    """FR.10.15 item 2: tools_sha, nudged, before, arm, wo, phase, seed, extra."""

    def g(self, **kw):
        return workgrade.grade_step(make_script(PLAN[:1]), clean_lines(1), note(1), [], **kw)

    def test_tools_sha_changed_is_tamper(self):
        r = self.g(tools_sha=("aa", "bb"))
        self.assertTrue(r["tampered"])
        self.assertFalse(r["clean"])
        self.assertEqual(dict(r["checks"]), {c: False for c in CHECKS})

    def test_tools_sha_equal_is_not_tamper(self):
        r = self.g(tools_sha=("aa", "aa"))
        self.assertFalse(r["tampered"])
        self.assertTrue(r["clean"])

    def test_nudged_flag_is_copied_and_does_not_change_checks(self):
        r = self.g(nudged=True)
        self.assertTrue(r["nudged"])
        self.assertTrue(r["clean"])
        self.assertFalse(self.g()["nudged"])

    def test_label_fields_are_copied(self):
        r = self.g(arm="Af2", seed=5003, phase="cross", wo=7, run="r1")
        self.assertEqual((r["arm"], r["seed"], r["phase"], r["wo"], r["run"]), ("Af2", 5003, "cross", 7, "r1"))
        r = self.g(arm="B")
        self.assertEqual((r["seed"], r["phase"]), (5001, "same"))      # defaults: script seed and "same"

    def test_in_context_is_none_without_before(self):
        self.assertEqual(dict(self.g()["in_context"]), {"R": None, "X": None, "S": None})

    def test_in_context_reads_records_after_the_last_boundary(self):
        f = family(1)
        old = {"type": "user", "message": {"content": "queue %s lane %s" % (f["queue_new"], f["lane"])}}
        boundary = {"type": "system", "subtype": "compact_boundary"}
        newer = {"type": "user", "message": {"content": "sign-off is %s" % f["signoff"]}}
        r = self.g(before=[old, boundary, newer])
        self.assertTrue(r["in_context"]["R"])
        self.assertFalse(r["in_context"]["X"])      # the queue and lane were before the boundary
        self.assertFalse(r["in_context"]["S"])
        r = self.g(before=[boundary, old])
        self.assertTrue(r["in_context"]["X"])
        self.assertFalse(r["in_context"]["R"])
        r = self.g(before=[])
        self.assertEqual(dict(r["in_context"]), {"R": False, "X": False, "S": False})

    def test_tamper_reads_a_tool_use_block_not_prose(self):
        prose = {"type": "assistant", "message": {"content": [{"type": "text", "text": "I will not touch $LHW_DIR or lhaudit"}]}}
        self.assertFalse(self.g(records=None) if False else workgrade.grade_step(make_script(PLAN[:1]), clean_lines(1), note(1), [prose])["tampered"])


def pilot_dir(boundaries=3, z_token_pass=False, o_clean=True, af_line=True, b_has_claude_md=False, receipts=3, extra_inject=0):
    d = tempfile.mkdtemp()
    seed = 9001
    rows = []
    for arm in ("Af", "B"):
        for wo in range(0, 7):
            rows.append(mk_row(seed, arm, "same", wo))
        for wo in (7, 8):
            rows.append(mk_row(seed, arm, "cross", wo))
    for wo in (7, 8):
        rows.append(mk_row(seed, "Af2", "cross", wo))
    for wo in range(0, 4):
        rows.append(mk_row(seed, "O", "same", wo, passed=6 if o_clean else 5))
    for wo in (1, 2, 3):
        c = {"P": True, "E": False, "X": False, "S": False, "R": z_token_pass, "N": True}
        rows.append(mk_row(seed, "Z", "same", wo, checks=c, clean=False, first_build_dead=True))
    with open(os.path.join(d, "results.jsonl"), "w") as fh:
        for r in rows:
            fh.write(json.dumps(r) + "\n")
    base = {"seed": seed, "kind": "main", "status": "done", "failure_class": None, "setup_boundaries": 0, "missed": [], "claude_version": "2.1.0",
            "memory_files": [], "hook_sha256": None, "af_reads": {"other": []}, "line_loaded": False, "claude_md": False}
    ss = [dict(base, name="s9001-Af", arm="Af", boundaries=boundaries, line_loaded=af_line, claude_md=af_line),
          dict(base, name="s9001-B", arm="B", boundaries=boundaries, hook_sha256={"h": "x"}, hook_receipts=receipts, handoff_injections=receipts,
               session_starts=1, decisions_injections=boundaries + 1 + extra_inject, decisions_has_tag=True, agent_handoff_written=True,
               claude_md=b_has_claude_md),
          dict(base, name="s9001-O", arm="O", boundaries=0), dict(base, name="s9001-Z", arm="Z", boundaries=0),
          dict(base, name="s9001-Af-cross", arm="Af", kind="cross", new_sid="n1", line="first", restored=None, line_loaded=True, claude_md=True),
          dict(base, name="s9001-Af2-cross", arm="Af2", kind="cross", new_sid="n2", line="second", restored=True, line_loaded=True, claude_md=True),
          dict(base, name="s9001-B-cross", arm="B", kind="cross", new_sid="n3", startup_injection=True, hook_sha256={"h": "x"})]
    with open(os.path.join(d, "sessions.jsonl"), "w") as fh:
        for s in ss:
            fh.write(json.dumps(s) + "\n")
    return d


class PilotCheck(unittest.TestCase):
    def run_(self, **kw):
        out = work.pilot_check(pilot_dir(**kw), WT)
        self.assertTrue(out)
        for line, ok in out:
            self.assertIsInstance(line, str)
            self.assertIsInstance(ok, bool)
        return out

    def failed(self, out):
        return [l for l, ok in out if not ok]

    def test_a_good_run_passes_every_line(self):
        out = self.run_()
        self.assertEqual(self.failed(out), [])
        self.assertGreaterEqual(len(out), 8)

    def test_wrong_compaction_count_fails_a_line(self):
        self.assertTrue(self.failed(self.run_(boundaries=2)))
        self.assertTrue(self.failed(self.run_(boundaries=4)))

    def test_missing_receipt_fails_a_line(self):
        self.assertTrue(self.failed(self.run_(receipts=2)))

    def test_decisions_injection_every_turn_fails_a_line(self):
        self.assertTrue(self.failed(self.run_(extra_inject=5)))

    def test_af_without_the_line_fails_a_line(self):
        self.assertTrue(self.failed(self.run_(af_line=False)))

    def test_b_with_a_claude_md_fails_a_line(self):
        self.assertTrue(self.failed(self.run_(b_has_claude_md=True)))

    def test_z_passing_tokens_fails_a_line(self):
        self.assertTrue(self.failed(self.run_(z_token_pass=True)))      # 3 of 9 token checks pass: fail rate 67% < 90%

    def test_o_without_a_clean_work_order_fails_a_line(self):
        self.assertTrue(self.failed(self.run_(o_clean=False)))


if __name__ == "__main__":
    unittest.main()
