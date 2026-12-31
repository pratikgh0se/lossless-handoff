"""F39-G (reasons, conflict_id) and F39-H (text, options, strict)."""
import json
import unittest

from f39_fixtures import RA_ARGS, RA_QUOTE, TASK_WHY, Base


class Reasons(Base):
    def check(self, entry_id, reasons, conflict=False):
        q = self.asked(entry_id)
        self.assertEqual(json.loads(q["reasons"]), reasons)
        if conflict:
            self.assertEqual(q["conflict_id"], self.conflict_of(entry_id)["id"])
        else:
            self.assertIn(q["conflict_id"], (None, ""))

    def rb_case(self, reasons, conflict=False, **kw):
        self.start()
        self.check(self.rb(**kw)[0], reasons, conflict)

    def test_F39G_row1_old_proposed(self):
        self.rb_case(["conflict"], True)

    def test_F39G_row1_old_active(self):
        self.rb_case(["conflict"], True, old="active")

    def test_F39G_row1_old_in_common_file(self):
        self.rb_case(["conflict"], True, ra_common=True)

    def test_F39G_row2_conflict_and_critical(self):
        self.rb_case(["conflict", "critical"], True, critical=True)

    def test_F39G_row3_old_archived(self):
        self.rb_case(["flag"], old="archived")

    def test_F39G_row3_old_rejected(self):
        self.rb_case(["flag"], old="rejected")

    def test_F39G_row4_old_rejected_critical(self):
        self.rb_case(["critical"], old="rejected", critical=True)

    def test_F39G_row5_conflict_closed(self):
        self.start()
        rb = self.rb(old="active")[0]
        self.close_conflict(rb)
        self.check(rb, ["flag"])

    def test_F39G_row6_critical_task(self):
        self.start()
        self.check(self.waiting(priority="critical"), ["critical"])

    def test_F39G_row7_common_decision(self):
        self.start()
        self.check(self.dc(), ["all"])

    def test_F39G_row8_common_critical_rule(self):
        self.start()
        self.check(self.rc(), ["critical", "all"])

    def test_F39G_row9_flagged_task(self):
        self.start()
        self.check(self.tf(), ["flag"])

    def test_F39G_row10_flagged_critical_task(self):
        self.start()
        self.check(self.tf(priority="critical"), ["critical", "flag"])

    def test_F39G_row11_md_duplicate(self):
        self.start()
        self.check(self.md(), ["flag"])

    def test_F39G_row12_no_reason_holds(self):
        self.start()
        self.check(self.waiting(), ["flag"])

    def test_F39G_row13_common_conflict_old_proposed(self):
        self.rb_case(["conflict", "all"], True, common=True)

    def test_F39G_row13_common_conflict_old_active(self):
        self.rb_case(["conflict", "all"], True, common=True, old="active")

    def test_F39G_row14_common_old_archived(self):
        self.rb_case(["all"], common=True, old="archived")

    def test_F39G_row14_common_old_rejected(self):
        self.rb_case(["all"], common=True, old="rejected")


CONFLICT = ('%s conflicts with %s. Old: "Always run the smoke test before each release" (why: A bad release). '
            'New: "Never run the smoke test on a friday release" (why: Nobody is there; your words: '
            '"never run the smoke test on a friday release"). Which stays?')
CRITICAL = ('Save %s as critical? It goes into the Plot Armor section of CLAUDE.local.md for every chat of '
            'lossless-handoff. "%s" (why: %s; your words: "%s")')
ALL = 'Save %s for all your projects? It goes into the start block of every chat. "%s" (why: %s; your words: "%s")'
BOTH = ('Save %s as a critical rule for all your projects? It goes into ~/.claude/CLAUDE.md and reaches every '
        'Claude Code run, also subagents and headless runs. "Never skip the changelog" (why: Readers need it; '
        'your words: "never skip the changelog")')
FLAG = 'Save %s? Check: %s. Your words: "%s". Text: "%s". Why: %s'

THREE = ["Use new", "Keep old", "Keep both"]
CRITICAL_OPTIONS = ["Save as critical", "Save as important", "Do not save"]
ALL_OPTIONS = ["Save for all projects", "Only this project", "Do not save"]
BOTH_OPTIONS = ["All projects, critical", "All projects, important", "Only this project, critical", "Do not save"]
FLAG_OPTIONS = ["Save", "Do not save"]


class Text(Base):
    def check(self, entry_id, text, options, strict):
        q = self.asked(entry_id)
        self.assertEqual(q["text"], "%s [q:%s]" % (text, q["tag"]))
        self.assertEqual(json.loads(q["options"]), options)
        self.assertEqual(q["strict"], strict)

    def conflict_case(self, **kw):
        self.start()
        rb, ra = self.rb(**kw)
        self.check(rb, CONFLICT % (rb, ra), THREE, 0)

    def test_F39H_row1_conflict(self):
        self.conflict_case()

    def test_F39H_row2_conflict_and_critical(self):
        self.conflict_case(critical=True)

    def test_F39H_row13_common_conflict(self):
        self.conflict_case(common=True)

    def test_F39H_replace_conflict(self):
        self.start()
        rr, ra = self.rr()
        text = ('%s conflicts with %s. Old: "Always run the smoke test before each release" (why: A bad release). '
                'New: "Skip the smoke test before each release" (why: It is slow; your words: '
                '"always run the smoke test before each release"). Which stays?') % (rr, ra)
        self.check(rr, text, ["Use new", "Keep old"], 0)

    def test_F39H_row3_flag_with_no_flag(self):
        self.start()
        rb = self.rb(old="archived")[0]
        text = FLAG % (rb, "", "never run the smoke test on a friday release",
                       "Never run the smoke test on a friday release", "Nobody is there")
        self.check(rb, text, FLAG_OPTIONS, 0)

    def test_F39H_row4_critical_with_quote(self):
        self.start()
        rb = self.rb(old="rejected", critical=True)[0]
        text = CRITICAL % (rb, "Never run the smoke test on a friday release", "Nobody is there",
                           "never run the smoke test on a friday release")
        self.check(rb, text, CRITICAL_OPTIONS, 1)

    def test_F39H_row5_closed_conflict(self):
        self.start()
        rb = self.rb(old="active")[0]
        self.close_conflict(rb)
        text = FLAG % (rb, "", "never run the smoke test on a friday release",
                       "Never run the smoke test on a friday release", "Nobody is there")
        self.check(rb, text, FLAG_OPTIONS, 0)

    def test_F39H_row6_critical_with_no_source(self):
        self.start()
        entry = self.waiting(priority="critical")
        text = CRITICAL.replace('your words: "%s"', 'quote: "none"') % (entry, "Write the alpha runbook", TASK_WHY)
        self.check(entry, text, CRITICAL_OPTIONS, 1)

    def test_F39H_row7_all(self):
        self.start()
        entry = self.dc()
        text = ALL % (entry, "Never skip the changelog", "Readers need it", "never skip the changelog")
        self.check(entry, text, ALL_OPTIONS, 1)

    def test_F39H_row8_critical_and_all(self):
        self.start()
        entry = self.rc()
        self.check(entry, BOTH % entry, BOTH_OPTIONS, 1)

    def test_F39H_row9_flag(self):
        self.start()
        entry = self.tf()
        text = FLAG % (entry, "polarity_mismatch", "never skip the changelog", "Skip the changelog",
                       "The owner said so")
        self.check(entry, text, FLAG_OPTIONS, 0)

    def test_F39H_row10_critical_before_flag(self):
        self.start()
        entry = self.tf(priority="critical")
        text = CRITICAL % (entry, "Skip the changelog", "The owner said so", "never skip the changelog")
        self.check(entry, text, CRITICAL_OPTIONS, 1)

    def test_F39H_row11_md_duplicate(self):
        self.start()
        entry = self.md()
        q = self.asked(entry)
        self.assertTrue(q["text"].startswith("Save %s? Check: md_duplicate" % entry))
        self.assertIn("CLAUDE.md line 3", q["text"])
        self.assertIn('Text: "Write the mike runbook"', q["text"])
        self.assertEqual(json.loads(q["options"]), FLAG_OPTIONS)
        self.assertEqual(q["strict"], 0)

    def test_F39H_row12_flag_with_no_flag(self):
        self.start()
        entry = self.save(self.root, *RA_ARGS)["id"]
        self.to_waiting(entry)
        text = FLAG % (entry, "", RA_QUOTE, "Always run the smoke test before each release", "A bad release")
        self.check(entry, text, FLAG_OPTIONS, 0)

    def test_F39H_row14_common_old_rejected(self):
        self.start()
        rb = self.rb(common=True, old="rejected")[0]
        text = ALL % (rb, "Never run the smoke test on a friday release", "Nobody is there",
                      "never run the smoke test on a friday release")
        self.check(rb, text, ALL_OPTIONS, 1)


if __name__ == "__main__":
    unittest.main()
