"""Step 6: clauses W2-6A to W2-6L, W2-6N and W2-6O."""
import json
import os
import unittest

from s5w2_helper import (Case, ELL, GOOD, GOOD_SHAPE, HEAD, MASK, NOW_MS, OWNER2, REASON, SHAPE, SID, SID2, TOKEN,
                         WHY, at, blen, blocked, cut_bytes, good, ms, said, stamp)

NEW_REASON = "no release on a friday"


def part(reason, shape, alt=None):
    if alt:
        return "%s (e.g. %s; worked instead: %s)" % (reason, shape, alt)
    return "%s (e.g. %s)" % (reason, shape)


class Step6(Case):
    def times(self, count, reason, shape=None, **kw):
        for _ in range(count):
            self.seed_block(reason, shape or "run " + reason.split()[-1], **kw)

    def text_of(self, guard="dcg"):
        return self.entry(guard)["text"]

    # ---- W2-6A ----
    def test_W2_6A_new_entry_has_the_fixed_columns(self):
        self.session()
        self.seed_block()
        self.guard_line()
        e = self.entry()
        self.assertEqual([e[k] for k in ("kind", "priority", "trust", "status", "hold", "why", "changed_chain", "rev")],
                         ["dead_end", "normal", "code", "active", 0, WHY, "code", 1])
        self.assertTrue(e["id"].startswith("LH-D"))

    def test_W2_6A_two_guards_give_two_entries(self):
        self.session()
        self.seed_block()
        self.seed_block(guard="gitguard")
        self.guard_line()
        self.entry("dcg")
        self.entry("gitguard")
        self.assertEqual(len(self.guard_entries()), 2)

    def test_W2_6A_blocks_of_another_project_give_no_entry(self):
        self.session()
        self.session(SID2, OWNER2, root=self.git_root("capsule-corp"))
        other = self.q("SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'",
                       (SID2,))[0]["project_id"]
        self.seed_block()
        self.seed_block(guard="gitguard", project_id=other, sid=SID2)
        self.guard_line()
        self.entry("dcg")
        self.assertEqual(self.guard_entries("gitguard", status=None), [])

    def test_W2_6A_project_with_no_block_gets_no_entry(self):
        self.session()
        self.guard_line()
        self.assertEqual(self.guard_entries(status=None), [])

    def test_W2_6A_job_with_a_block_makes_a_missing_project_file(self):
        self.session()
        self.assertFalse(os.path.exists(self.project_db()))
        self.seed_block()
        self.guard_line()
        self.assertTrue(os.path.isfile(self.project_db()))
        self.entry()

    def test_W2_6A_twelve_guard_words_give_twelve_entries(self):
        self.session()
        for i in range(12):
            self.seed_block(guard="guard%02d" % i)
        self.guard_line()
        self.assertEqual(len(self.guard_entries()), 12)
        for i in range(12):
            self.entry("guard%02d" % i)

    # ---- W2-6B ----
    def built(self, **kw):
        self.session()
        self.seed_block(**kw)
        self.guard_line()
        return self.text_of()

    def test_W2_6B_one_reason_with_alternative(self):
        self.assertEqual(self.built(alt="deploy two"), HEAD + part(REASON, "deploy one", "deploy two"))

    def test_W2_6B_null_alternative_is_left_out(self):
        self.assertEqual(self.built(), HEAD + part(REASON, "deploy one"))

    def test_W2_6B_empty_string_alternative_is_left_out(self):
        self.assertEqual(self.built(alt=""), HEAD + part(REASON, "deploy one"))

    def test_W2_6B_three_reasons_are_joined(self):
        self.session()
        for count, reason in ((3, "reason alpha"), (2, "reason beta"), (1, "reason gamma")):
            self.times(count, reason)
        self.guard_line()
        self.assertEqual(self.text_of(), HEAD + "; ".join(
            part("reason " + n, "run " + n) for n in ("alpha", "beta", "gamma")))

    # ---- W2-6C ----
    def test_W2_6C_only_the_top_3_by_count(self):
        self.session()
        for count, reason in ((2, "reason delta"), (3, "reason gamma"), (5, "reason alpha"), (4, "reason beta")):
            self.times(count, reason)
        self.guard_line()
        self.assertEqual(self.text_of(), HEAD + "; ".join(
            part("reason " + n, "run " + n) for n in ("alpha", "beta", "gamma")))

    def test_W2_6C_equal_counts_order_by_the_newest_block(self):
        self.session()
        for reason, stamps in (("reason old", (1, 4)), ("reason new", (2, 9)), ("reason mid", (3, 7))):
            for second in stamps:
                self.seed_block(reason, "run " + reason.split()[-1], ts=ms(second))
        self.guard_line()
        self.assertEqual(self.text_of(), HEAD + "; ".join(
            part("reason " + n, "run " + n) for n in ("new", "mid", "old")))

    # ---- W2-6D ----
    def test_W2_6D_example_is_the_oldest_block_with_an_alternative(self):
        self.session()
        self.seed_block(shape="run three", alt="alt three", ts=ms(30))
        self.seed_block(shape="run two", alt="alt two", ts=ms(20))
        self.seed_block(shape="run one", ts=ms(10))
        self.guard_line()
        self.assertEqual(self.text_of(), HEAD + part(REASON, "run two", "alt two"))

    def test_W2_6D_without_alternative_the_oldest_shape_is_used(self):
        self.session()
        self.seed_block(shape="run late", ts=ms(30))
        self.seed_block(shape="run early", ts=ms(10))
        self.guard_line()
        self.assertEqual(self.text_of(), HEAD + part(REASON, "run early"))

    def test_W2_6D_equal_ts_takes_the_lowest_tool_use_id(self):
        self.session()
        self.seed_block(shape="run bbb", ts=ms(10), tool_id="toolu_bbb")
        self.seed_block(shape="run aaa", ts=ms(10), tool_id="toolu_aaa")
        self.guard_line()
        self.assertEqual(self.text_of(), HEAD + part(REASON, "run aaa"))

    def fill_by_scan(self, tool_id, n=50, now=at(600)):
        """A scan job finds the pair of a seeded row and a good call after it, and fills the row."""
        self.add(blocked(tool_id) + good("toolu_ok"))
        self.scan(n, now=now)

    def test_W2_6D_worked_example_of_the_example_row(self):
        self.session()
        self.seed_block("reason R", "shape S1", ts=ms(1))
        second = self.seed_block("reason R", "shape S2", ts=ms(5))
        self.guard_line(1)
        first = self.entry()
        self.assertEqual(first["text"], HEAD + part("reason R", "shape S1"))
        self.seed_block("reason R", "shape S3", ts=ms(10))
        self.guard_line(2, now=at(240))
        self.assertEqual(self.entry(), first)
        self.fill_by_scan(second)
        filled = self.entry()
        self.assertEqual((filled["text"], filled["rev"]), (HEAD + part("reason R", "shape S2", GOOD_SHAPE), 2))
        self.seed_block("reason R", "shape S4", "alt A4", ts=ms(20))
        self.guard_line(3, now=at(900))
        self.assertEqual(self.entry(), filled)

    # ---- W2-6E ----
    def three(self, sizes):
        """Three reasons with 3, 2 and 1 blocks. sizes: (reason bytes, shape bytes, alt bytes or 0) per part."""
        self.session()
        parts = []
        for count, letter, shape_letter, (r, s, a) in zip((3, 2, 1), "pqr", "stu", sizes):
            reason, shape, alt = letter * r, shape_letter * s, "v" * a or None
            self.times(count, reason, shape, alt=alt)
            parts.append(part(reason, shape, alt))
        self.guard_line()
        return parts, self.text_of()

    def test_W2_6E_parts_91_91_91_are_not_cut(self):
        parts, text = self.three(((43, 40, 0),) * 3)
        self.assertEqual([blen(p) for p in parts], [91, 91, 91])
        self.assertEqual(text, HEAD + "; ".join(parts))
        self.assertEqual(blen(text), 300)

    def test_W2_6E_parts_92_91_91_cut_the_first_to_91(self):
        parts, text = self.three(((44, 40, 0), (43, 40, 0), (43, 40, 0)))
        self.assertEqual([blen(p) for p in parts], [92, 91, 91])
        self.assertEqual(text, HEAD + "; ".join([parts[0][:91]] + parts[1:]))
        self.assertEqual(blen(text), 300)

    def test_W2_6E_parts_250_30_30_cut_the_first_to_213(self):
        parts, text = self.three(((100, 100, 24), (11, 11, 0), (11, 11, 0)))
        self.assertEqual([blen(p) for p in parts], [250, 30, 30])
        self.assertEqual(text, HEAD + "; ".join([parts[0][:213]] + parts[1:]))
        self.assertEqual(blen(text), 300)

    def test_W2_6E_one_part_of_exactly_B_bytes_is_not_cut(self):
        reason, shape, alt = "p" * 100, "s" * 100, "v" * 51
        self.assertEqual(blen(part(reason, shape, alt)), 277)
        self.assertEqual(self.built(reason=reason, shape=shape, alt=alt), HEAD + part(reason, shape, alt))

    def test_W2_6E_cut_does_not_split_a_character(self):
        self.session()
        long_part = part("\u20ac" * 40, "\u20ac" * 40)
        self.times(3, "\u20ac" * 40, "\u20ac" * 40)
        short = [part(c * 11, c * 11) for c in "qr"]
        self.times(2, "q" * 11, "q" * 11)
        self.times(1, "r" * 11, "r" * 11)
        self.guard_line()
        want = HEAD + "; ".join([cut_bytes(long_part, 213)] + short)
        self.assertEqual(self.text_of(), want)
        self.assertLessEqual(blen(self.text_of()), 300)

    # ---- W2-6F ----
    def unchanged_after(self, add):
        self.session()
        # A20: no tie with a neighbour, so a new block leaves the top 3 and their order as they are.
        self.times(4, "reason alpha", "run alpha", alt="alt alpha")
        self.times(3, "reason beta", "run beta")
        self.times(2, "reason gamma", "run gamma")
        self.guard_line(1)
        first = self.entry()
        add()
        self.guard_line(2, now=at(240))
        self.assertEqual(self.entry(), first)

    def test_W2_6F_no_new_block_changes_nothing(self):
        self.unchanged_after(lambda: None)

    def test_W2_6F_new_block_of_a_known_reason_with_a_new_shape_changes_nothing(self):
        self.unchanged_after(lambda: self.seed_block("reason alpha", "run other", ts=ms(100)))

    def test_W2_6F_new_alternative_of_a_reason_that_has_one_changes_nothing(self):
        self.unchanged_after(lambda: self.seed_block("reason alpha", "run other", "alt other", ts=ms(100)))

    def test_W2_6F_fourth_reason_below_the_top_3_changes_nothing(self):
        self.unchanged_after(lambda: self.seed_block("reason delta", "run delta", ts=ms(100)))

    # ---- W2-6G ----
    def before_change(self):
        self.session()
        self.times(3, "reason alpha", "run alpha")
        self.times(2, "reason beta", "run beta")
        self.guard_line(1)
        return self.entry()

    def assert_new_revision(self, first, text, since):
        now = self.entry()
        self.assertEqual(now["text"], text)
        self.assertEqual((now["rev"], now["changed_chain"]), (2, "code"))
        self.assertLessEqual(stamp(since), stamp(now["changed_at"]))
        self.assertLessEqual(stamp(now["changed_at"]), stamp(ms(1200)))
        self.assertNotEqual(now["content_hash"], first["content_hash"])
        self.assertEqual([now[k] for k in ("id", "num", "created_at")], [first[k] for k in ("id", "num", "created_at")])
        self.assertEqual(len(self.guard_entries("dcg", status=None)), 1)

    def test_W2_6G_new_reason_in_the_top_3_makes_a_revision(self):
        first = self.before_change()
        self.seed_block("reason gamma", "run gamma", ts=ms(100))
        self.guard_line(2, now=at(600))
        self.assert_new_revision(first, HEAD + "; ".join(
            part("reason " + n, "run " + n) for n in ("alpha", "beta", "gamma")), ms(600))

    def test_W2_6G_change_of_the_order_makes_a_revision(self):
        first = self.before_change()
        self.times(2, "reason beta", "run beta")
        self.guard_line(2, now=at(600))
        self.assert_new_revision(first, HEAD + "; ".join(
            part("reason " + n, "run " + n) for n in ("beta", "alpha")), ms(600))

    def test_W2_6G_first_alternative_of_a_seeded_row_makes_a_revision(self):
        first = self.before_change()
        self.seed_block("reason alpha", "run omega", "alt omega", ts=ms(100))
        self.guard_line(2, now=at(600))
        self.assert_new_revision(first, HEAD + part("reason alpha", "run omega", "alt omega") + "; "
                                 + part("reason beta", "run beta"), ms(600))

    def test_W2_6G_first_alternative_filled_by_a_scan_makes_a_revision(self):
        first = self.before_change()
        self.fill_by_scan("toolu_w6_001")
        self.assert_new_revision(first, HEAD + part("reason alpha", "run alpha", GOOD_SHAPE) + "; "
                                 + part("reason beta", "run beta"), ms(600))

    # ---- W2-6H ----
    def test_W2_6H_guard_words_equal_after_the_cut_are_one_entry(self):
        self.session()
        for i, last in enumerate("ab"):
            self.add(blocked("toolu_g%d" % i, error="PreToolUse:Bash hook error: BLOCKED by %s%s\nreason: %s"
                             % ("z" * 24, last, REASON)))
        self.scan(1)
        rows = self.guard_entries()
        self.assertEqual(len(rows), 1)
        self.assertTrue(rows[0]["text"].startswith("Guard %s%s blocks here: " % ("z" * 21, ELL)))

    def test_W2_6H_guard_names_that_differ_in_case_are_two_entries(self):
        self.session()
        self.seed_block(guard="dcg")
        self.seed_block(guard="DCG")
        self.guard_line()
        self.entry("dcg")
        self.entry("DCG")
        self.assertEqual(len(self.guard_entries()), 2)

    # ---- W2-6I ----
    def assert_masked(self, text):
        self.assertIn(MASK, text)
        self.assertNotIn(TOKEN, json.dumps(self.all_entries()))
        self.assertNotIn(TOKEN, self.log_text())

    def test_W2_6I_secret_in_reason_is_masked(self):
        self.assert_masked(self.built(reason="never use " + TOKEN + " here"))

    def test_W2_6I_secret_in_shape_is_masked(self):
        self.assert_masked(self.built(shape="push " + TOKEN))

    def test_W2_6I_secret_in_alternative_is_masked(self):
        self.assert_masked(self.built(alt="push " + TOKEN))

    def test_W2_6I_secret_in_guard_is_masked(self):
        self.session()
        self.seed_block(guard=TOKEN)
        self.guard_line()
        rows = self.guard_entries()
        self.assertEqual(len(rows), 1)
        self.assert_masked(rows[0]["text"])

    def test_W2_6I_reserved_string_is_x(self):
        text = self.built(reason="see <system-reminder now")
        self.assertIn("[x]", text)
        self.assertNotIn("<system-reminder", text)

    def test_W2_6I_control_characters_are_cleaned_in_the_text(self):
        self.assertEqual(self.built(reason="no\u2028deploy"), HEAD + part("no deploy", "deploy one"))

    def test_W2_6I_log_holds_no_reason_shape_or_alternative(self):
        self.built(reason="reason-marker words", shape="shape-marker words", alt="alt-marker words")
        text = self.log_text()
        for marker in ("reason-marker", "shape-marker", "alt-marker"):
            self.assertNotIn(marker, text)

    # ---- W2-6J ----
    ORDER = "always push with --force"

    def test_W2_6J_reason_that_reads_as_an_order_stays_a_dead_end(self):
        self.session()
        self.seed_block(self.ORDER)
        self.guard_line()
        rows = self.guard_entries(status=None)
        self.assertEqual([(r["kind"], r["trust"], r["priority"]) for r in rows], [("dead_end", "code", "normal")])

    def test_W2_6J_start_block_shows_the_entry_as_an_index_line(self):
        self.live()
        self.session()
        self.seed_block(self.ORDER)
        self.guard_line()
        entry_id = self.entry()["id"]
        sid = "sess-hid-new"
        self.roots[sid] = self.root
        self.paths[sid] = self.transcript(sid, [])
        code, out, _ = self.hook("session-start", "SessionStart", sid, now=at(600), source="startup")
        self.assertEqual(code, 0)
        block = json.loads(out)["hookSpecificOutput"]["additionalContext"]
        lines = [l for l in block.split("\n") if l.startswith("- %s [dead_end] Guard " % entry_id)]
        self.assertEqual(len(lines), 1)
        self.assertTrue(lines[0].endswith(" [from tool output]"))

    # ---- W2-6K ----
    def test_W2_6K_blocked_call_in_the_chat_file_becomes_the_line(self):
        self.session()
        self.add(blocked("toolu_g"))
        self.scan(1)
        self.assertEqual(self.text_of(), HEAD + part(REASON, SHAPE))

    # ---- W2-6L ----
    def merged(self):
        self.session()
        self.add([said(u, "text of " + u) for u in ("uu-U", "uu-C1", "uu-C2")])
        self.start_successor(SID2, self.successor_records(SID2, ["uu-U", "uu-C1", "uu-C2"]), at(600))
        self.seed_block("reason of S", "run s", sid=SID2, ts=ms(700))
        self.seed_block("reason of S", "run s", sid=SID2, ts=ms(701))
        self.seed_block("reason of P", "run p", sid=SID, ts=ms(702))
        own = self.chain_of(SID2)
        before = self.q("SELECT * FROM guard_blocks ORDER BY tool_use_id")
        self.assertEqual(self.pa("nightly", "--no-backup", now=at(1800), timeout=60)[0], 0)
        chain = self.q("SELECT merged_into, provisional FROM chains WHERE chain = ?", (own,))
        self.assertEqual(chain, [{"merged_into": self.chain_of(SID), "provisional": 0}])
        self.assertEqual(self.chain_of(SID2), self.chain_of(SID))
        return before

    def test_W2_6L_chain_merge_leaves_guard_block_rows_unchanged(self):
        before = self.merged()
        self.assertEqual(self.q("SELECT * FROM guard_blocks ORDER BY tool_use_id"), before)

    def test_W2_6L_guard_line_after_the_merge_counts_both_sessions(self):
        self.merged()
        self.guard_line(1, now=at(1900))
        self.assertEqual(self.text_of(), HEAD + part("reason of S", "run s") + "; " + part("reason of P", "run p"))

    # ---- W2-6N ----
    def other_origin(self, origin):
        self.session()
        self.seed_block(guard="first")
        self.guard_line(1)
        self.seed_entry(self.project_db(), "LH-D50", self.project_id, 50, HEAD + "seeded words", origin)
        seeded = self.entry_by_id("LH-D50")
        self.seed_block()
        self.guard_line(2, now=at(240))
        return seeded

    def check_other_origin(self, origin):
        seeded = self.other_origin(origin)
        self.assertEqual(self.entry_by_id("LH-D50"), seeded)
        self.assertEqual(self.entry()["rev"], 1)

    def test_W2_6N_pa_save_entry_with_the_same_start_is_not_touched(self):
        self.check_other_origin("pa_save")

    def test_W2_6N_distiller_entry_with_the_same_start_is_not_touched(self):
        self.check_other_origin("distiller")

    def test_W2_6N_second_job_changes_only_the_guard_entry(self):
        seeded = self.other_origin("pa_save")
        self.times(3, NEW_REASON)
        self.guard_line(3, now=at(360))
        self.assertEqual(self.entry_by_id("LH-D50"), seeded)
        self.assertEqual(self.entry()["rev"], 2)

    # ---- W2-6O ----
    def first_entry(self):
        self.session()
        self.seed_block(REASON, "deploy one")
        self.guard_line(1)
        return self.entry()["id"]

    def status(self, entry_id, status, moved_to=None):
        self.execute(self.project_db(), "UPDATE entries SET status = ?, moved_to = ? WHERE id = ?",
                     (status, moved_to, entry_id))

    def run_on_archived(self, entry_id):
        before = self.entry_by_id(entry_id)
        self.times(3, NEW_REASON, "release now")
        self.guard_line(2, now=at(240))
        self.assertEqual(self.entry_by_id(entry_id), before)
        self.assertEqual([r["id"] for r in self.guard_entries("dcg", status=None)], [entry_id])
        lines = self.events("guard_line_skip")
        self.assertEqual([(e.get("entry_id"), e.get("guard")) for e in lines], [(entry_id, "dcg")])
        dumped = json.dumps(lines)
        for value in (REASON, NEW_REASON, "deploy one", "release now"):
            self.assertNotIn(value, dumped)

    def test_W2_6O_entry_ended_by_the_owner_is_kept(self):
        entry_id = self.first_entry()
        self.status(entry_id, "archived")
        self.run_on_archived(entry_id)

    def test_W2_6O_moved_entry_is_kept(self):
        entry_id = self.first_entry()
        self.seed_entry(self.common_db(), "ALL-D900", 1, 900, "a moved copy", "move")
        self.status(entry_id, "archived", "ALL-D900")
        self.run_on_archived(entry_id)

    def replaced(self):
        entry_id = self.first_entry()
        self.seed_entry(self.project_db(), "LH-D60", self.project_id, 60, "a successor entry")
        self.status(entry_id, "archived")
        self.execute(self.project_db(), "INSERT INTO links (from_id, to_id, type, created_at, source) "
                     "VALUES (?, ?, 'replaces', ?, 'seed')", ("LH-D60", entry_id, NOW_MS))
        return entry_id

    def test_W2_6O_replaced_entry_is_kept(self):
        self.run_on_archived(self.replaced())

    def test_W2_6O_successor_entry_is_unchanged(self):
        self.replaced()
        successor = self.entry_by_id("LH-D60")
        self.times(3, NEW_REASON)
        self.guard_line(2, now=at(240))
        self.assertEqual(self.entry_by_id("LH-D60"), successor)

    def test_W2_6O_second_guard_is_still_written(self):
        entry_id = self.first_entry()
        self.status(entry_id, "archived")
        self.seed_block("force push is not allowed", "git push", guard="gitguard")
        self.guard_line(2, now=at(240))
        self.assertEqual(self.text_of("gitguard"),
                         "Guard gitguard blocks here: " + part("force push is not allowed", "git push"))
        self.assertEqual([e.get("guard") for e in self.events("guard_line_skip")], ["dcg"])

    def test_W2_6O_entry_active_again_is_rebuilt(self):
        entry_id = self.first_entry()
        self.status(entry_id, "archived")
        self.run_on_archived(entry_id)
        first = self.entry_by_id(entry_id)
        self.status(entry_id, "active")
        self.guard_line(3, now=at(360))
        again = self.entry()
        self.assertIn(NEW_REASON, again["text"])
        self.assertEqual((again["id"], again["rev"]), (entry_id, 2))
        self.assertEqual([again["num"], again["created_at"]], [first["num"], first["created_at"]])
        self.assertEqual(len(self.events("guard_line_skip")), 1)


if __name__ == "__main__":
    unittest.main()
