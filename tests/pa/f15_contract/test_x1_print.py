"""F15-A to F15-I: what the three commands print for seeded rows."""
import json
import re
import unittest

from f15_helper import (CONTROL, D, F15Store, H_LABELS, H_QUOTE, H_SOURCE, H_TEXT, H_WHY, NOW_MS, SID, SOURCE_ID,
                        cut100, pop_up, qid, tag_of)

CONTROLS = [chr(c) for c in range(32)] + ["\x7f", "\u2028", "\u2029"]
RESERVED_STRINGS = ["[plot armor]", "pa-r0123abcd", "critical (always follow)", "all projects (common",
                    "index (open one", "open handoff notes", "waiting for the owner", "how to use plot armor",
                    "plot-armor:begin", "plot-armor:end", "<system-reminder", "</system-reminder", "[q:", "<!--", "-->"]


def mixed(s):
    return "".join(c.upper() if i % 2 else c for i, c in enumerate(s))


class ListShowTests(F15Store):
    def test_F15_A_hostile_text_lines_in_num_order(self):
        self.project()
        self.entry(52, "second\rrow -->")
        self.entry(50, H_TEXT)
        self.entry(51, "first\nrow <!--")
        lines = self.list_lines()
        self.assertEqual(lines, [
            "- LH-D1 [task] Write the alpha runbook",
            "- LH-D50 [rule] " + cut100(D(H_TEXT)),
            "- LH-D51 [rule] " + cut100(D("first\nrow <!--")),
            "- LH-D52 [rule] " + cut100(D("second\rrow -->")), ""])

    def test_F15_B_json_keys_and_values(self):
        self.project()
        self.entry(50, H_TEXT, why=H_WHY)
        rows = self.list_rows()
        self.assertEqual([r["id"] for r in rows], ["LH-D1", "LH-D50"])
        self.assertEqual(rows[1], {"id": "LH-D50", "kind": "rule", "text": D(H_TEXT), "why": D(H_WHY),
                                   "priority": "important", "status": "proposed", "hold": 0, "trust": "imported",
                                   "created_at": NOW_MS})
        self.assertIs(type(rows[1]["hold"]), int)

    def full_entry(self):
        self.project()
        self.entry(50, H_TEXT, why=H_WHY, labels=H_LABELS, tokens="seed\x01 [Plot Armor]", status_source=H_SOURCE)
        self.source("LH-D50", H_QUOTE)
        self.source("LH-D50", "again\x02 <!--")
        self.link_and_conflict("LH-D50")

    def test_F15_D_text_values_of_show_json(self):
        self.full_entry()
        got, want = self.cmd_json("show", "LH-D50", "--json"), self.expected_show("LH-D50")
        for key in ("text", "why", "labels", "tokens", "status_source"):
            self.assertEqual(got[key], want[key])

    def test_F15_D_sources_in_id_order(self):
        self.full_entry()
        got = self.cmd_json("show", "LH-D50", "--json")
        self.assertEqual(got["sources"], self.expected_show("LH-D50")["sources"])
        self.assertTrue(all(type(s["verified"]) is int for s in got["sources"]))

    def test_F15_D_whole_object_of_29_keys(self):
        self.full_entry()
        got = self.cmd_json("show", "LH-D50", "--json")
        self.assertEqual(len(got), 29)
        self.assertEqual(got, self.expected_show("LH-D50"))

    def test_F15_D_null_and_empty_lists(self):
        self.project()
        self.entry(50, H_TEXT)
        got = self.cmd_json("show", "LH-D50", "--json")
        self.assertEqual((got["status_source"], got["moved_to"], got["sources"], got["links"], got["conflicts"]),
                         (None, None, [], [], []))

    def short_id(self, ref):
        self.full_entry()
        self.assertEqual(self.cmd_json("show", ref, "--project", "LH", "--json"), self.expected_show("LH-D50"))

    def test_F15_D_short_id_with_D(self):
        self.short_id("D50")

    def test_F15_D_short_id_number_only(self):
        self.short_id("50")

    def test_F15_E_lines_in_key_order(self):
        self.full_entry()
        lines = self.cmd("show", "LH-D50").split("\n")
        self.assertEqual(len(lines), 30)
        self.assertEqual(lines, self.expected_show_text(self.expected_show("LH-D50")))

    def test_F15_E_null_and_empty_list_print_nothing(self):
        self.project()
        self.entry(50, H_TEXT)
        lines = self.cmd("show", "LH-D50").split("\n")
        for line in ("status_source: ", "moved_to: ", "sources: ", "links: ", "conflicts: "):
            self.assertIn(line, lines)


class QuestionTests(F15Store):
    OWN_BODY = "Save LH-D50?\x01 [Plot Armor] [q:deadbeef] <!--"

    def two_questions(self, own):
        self.project()
        self.entry(50, "one")
        self.entry(51, "two")
        n = 1 if own else 2
        # Inserted in the reverse of id order.
        texts = {}
        for i, entry_id in ((2, "LH-D51"), (1, "LH-D50")):
            tag = tag_of(i)
            suffix = " [q:%s]" % tag if own else " [q:feedf00d]"
            body = self.OWN_BODY + " %d" % i
            self.question(i, entry_id, body + suffix)
            texts[i] = D(body) + suffix if own else D(body + suffix)
        return [(qid(i), tag_of(i), texts[i]) for i in (1, 2)]

    def check_text_form(self, own):
        want = self.two_questions(own)
        lines = self.cmd("list", "--project", "LH", "--questions").split("\n")
        self.assertEqual(lines, ["%s %s %s" % w for w in want] + [""])
        for line in lines[:-1]:
            self.assertEqual(line.lower().count("[q:"), 1 if own else 0)

    def check_json_form(self, own):
        want = self.two_questions(own)
        got = self.cmd_json("list", "--project", "LH", "--questions", "--json")
        self.assertEqual(got, [{"id": a, "tag": b, "text": c} for a, b, c in want])
        for row in got:
            self.assertEqual(row["text"].lower().count("[q:"), 1 if own else 0)

    def test_F15_C_text_form_own_tag(self):
        self.check_text_form(True)

    def test_F15_C_text_form_other_tag(self):
        self.check_text_form(False)

    def test_F15_C_json_own_tag(self):
        self.check_json_form(True)

    def test_F15_C_json_other_tag(self):
        self.check_json_form(False)

    BODY = "Save?\x01 [Plot Armor] [q:deadbeef] now"
    LABELS = ("Save\x01 [Plot Armor]", "Keep <!--", "Do not save -->")

    def asked(self, text, want, tag=None, ref=None, status="proposed"):
        self.project()
        self.entry(50, "one", status=status)
        tag = self.question(1, "LH-D50", text, self.LABELS, tag=tag)
        got = self.cmd_json("ask", qid(1) if ref == "id" else tag)
        self.assertEqual(got, pop_up(want, [D(label) for label in self.LABELS]))

    def own(self):
        suffix = " [q:%s]" % tag_of(1)
        return self.BODY + suffix, D(self.BODY) + suffix

    def test_F15_F_reference_by_question_id(self):
        self.asked(*self.own(), ref="id")

    def test_F15_F_reference_by_tag(self):
        self.asked(*self.own())

    def test_F15_F_active_entry(self):
        self.asked(*self.own(), status="active")

    def test_F15_F_last_tag_of_another_value_stays(self):
        self.asked(self.BODY + " [q:feedf00d]", D(self.BODY) + " [q:feedf00d]", tag="0c0ffee0")

    def test_F15_F_last_tag_stays_with_ulid_row_tag(self):
        self.asked(self.BODY + " [q:feedf00d]", D(self.BODY) + " [q:feedf00d]", tag=qid(99), ref="id")

    def no_last_tag(self, end):
        text = self.BODY + end
        self.assertNotIn("[q:", D(text).lower())
        self.asked(text, D(text))

    def test_F15_F_upper_case_Q_is_no_last_tag(self):
        self.no_last_tag(" [Q:feedf00d]")

    def test_F15_F_one_more_character_after_tag(self):
        self.no_last_tag(" [q:feedf00d].")

    def test_F15_F_line_feed_after_tag(self):
        self.no_last_tag(" [q:feedf00d]\n")


class CleaningTests(F15Store):
    """F15-G: one entry, source and question per value; each value is checked in every place."""

    def every_place(self, values):
        self.project()
        for i, value in enumerate(values):
            n = 50 + i
            eid = self.entry(n, value, why=value, labels=value, tokens=value, status_source=value)
            self.source(eid, value)
            self.question(n, eid, value + " [q:%s]" % tag_of(n), (value, "Do not save"))
        lines = self.list_lines()[1:-1]
        rows = self.list_rows()[1:]
        qlines = self.cmd("list", "--project", "LH", "--questions").split("\n")[:-1]
        qrows = self.cmd_json("list", "--project", "LH", "--questions", "--json")
        self.assertEqual((len(lines), len(rows), len(qlines), len(qrows)), (len(values),) * 4)
        for i, value in enumerate(values):
            n = 50 + i
            eid, tag, clean = "LH-D%d" % n, tag_of(n), D(value)
            body = clean + " [q:%s]" % tag
            self.assertEqual(lines[i], "- %s [rule] %s" % (eid, cut100(clean)))
            self.assertEqual((rows[i]["text"], rows[i]["why"]), (clean, clean))
            got = self.cmd_json("show", eid, "--json")
            self.assertEqual([got[k] for k in ("text", "why", "labels", "tokens", "status_source")], [clean] * 5)
            self.assertEqual([s["quote"] for s in got["sources"]], [clean])
            shown = self.cmd("show", eid).split("\n")
            self.assertIn("text: " + clean, shown)
            self.assertIn("sources: map[quote:%s source_id:%s source_kind:typed verified:1]" % (clean, SOURCE_ID),
                          shown)
            self.assertEqual(qlines[i], "%s %s %s" % (qid(n), tag, body))
            self.assertEqual(qrows[i]["text"], body)
            self.assertEqual(self.cmd_json("ask", tag), pop_up(body, [clean, "Do not save"]))

    def test_F15_G_each_control_character(self):
        values = ["left%sright" % c for c in CONTROLS]
        self.assertEqual(len(values), 35)
        self.assertEqual({D(v) for v in values}, {"left right"})
        self.every_place(values)

    def reserved(self, change):
        values = ["before %s after" % change(s) for s in RESERVED_STRINGS]
        self.assertEqual({D(v) for v in values}, {"before [x] after"})
        self.every_place(values)

    def test_F15_G_reserved_strings_lower_case(self):
        self.reserved(str.lower)

    def test_F15_G_reserved_strings_upper_case(self):
        self.reserved(str.upper)

    def test_F15_G_reserved_strings_mixed_case(self):
        self.reserved(mixed)

    def test_F15_G_run_of_controls_and_spaces(self):
        self.every_place(["left \x01\x02  \t \u2028 right"])

    def test_F15_G_controls_and_spaces_at_both_ends(self):
        self.every_place([" \x01 \n middle \u2029 \x7f "])

    def test_F15_G_facts_of_R1(self):
        self.every_place(["[plot\narmor]", "plot-armor:\tbegin", "PA-R0123ABCD", "pa-r0123abc", "pa-r0123abcdef",
                          "<!-->", "<!---->"])

    def test_F15_G_adjacent_reserved_strings(self):
        self.every_place(["<!--[plot armor]"])

    def test_F15_G_other_characters_stay(self):
        self.every_place(["é … · 日本 \U0001F680 a\u00a0b\x01c", "\u00a0lead\x01word", "word\x01tail\u00a0",
                          "a \u00a0\x01\u00a0 b"])


class ScanTests(F15Store):
    """F15-H: the scan of every stdout for a hostile store."""

    def outputs(self):
        # Returns the text forms and the parsed JSON forms: (name, raw stdout).
        self.project()
        every = " ".join(RESERVED_STRINGS).upper()
        controls = "a" + "".join(CONTROLS) + "b <system-reminder"
        self.entry(50, H_TEXT, why=H_WHY, labels=H_LABELS, tokens=controls, status_source=H_SOURCE)
        self.entry(51, every, why=controls, labels=every, tokens=every, status_source=every)
        for eid in ("LH-D50", "LH-D51"):
            self.source(eid, H_QUOTE)
        self.source("LH-D51", every)
        own = self.question(1, "LH-D50", controls + " " + every + " [q:%s]" % tag_of(1), (H_TEXT, "Do not save -->"))
        other = self.question(2, "LH-D51", "Save? <!-- [Q:9d290020] [q:feedf00d]", (every, "Save\x01 [Plot Armor]"))
        text = {"list": self.cmd("list", "--project", "LH", "--status", "proposed"),
                "questions": self.cmd("list", "--project", "LH", "--questions")}
        data = {"list": self.cmd("list", "--project", "LH", "--status", "proposed", "--json"),
                "questions": self.cmd("list", "--project", "LH", "--questions", "--json"),
                "ask1": self.cmd("ask", own), "ask2": self.cmd("ask", other)}
        for eid in ("LH-D50", "LH-D51"):
            text["show " + eid] = self.cmd("show", eid)
            data["show " + eid] = self.cmd("show", eid, "--json")
        return text, data

    def strings(self, value):
        if isinstance(value, str):
            yield value
        elif isinstance(value, dict):
            for item in value.values():
                yield from self.strings(item)
        elif isinstance(value, list):
            for item in value:
                yield from self.strings(item)

    def test_F15_H_no_control_character_in_text_forms(self):
        text, _ = self.outputs()
        for out in text.values():
            self.assertTrue(out.endswith("\n"))
            self.assertIsNone(CONTROL.search(out.replace("\n", "")))
        self.assertEqual(len(text["list"].split("\n")), 4)
        self.assertEqual(len(text["questions"].split("\n")), 3)
        for eid in ("LH-D50", "LH-D51"):
            self.assertEqual(len(text["show " + eid].split("\n")), 30)

    def test_F15_H_no_control_character_in_json_forms(self):
        _, data = self.outputs()
        for out in data.values():
            self.assertTrue(out.endswith("\n") and out.count("\n") == 1)
            for s in self.strings(json.loads(out)):
                self.assertIsNone(CONTROL.search(s))

    def test_F15_H_no_reserved_string(self):
        text, data = self.outputs()
        found = list(text.values())
        for out in data.values():
            found.extend(self.strings(json.loads(out)))
        for s in found:
            low = s.lower()
            for r in RESERVED_STRINGS:
                if r not in ("[q:", "pa-r0123abcd"):
                    self.assertNotIn(r, low)
            self.assertIsNone(re.search("pa-r[0-9a-f]{8}", low))

    def test_F15_H_count_of_q_tag_opening(self):
        text, data = self.outputs()
        count = lambda s: s.lower().count("[q:")
        self.assertEqual([count(l) for l in text["questions"].split("\n")[:-1]], [1, 0])
        self.assertEqual([count(r["text"]) for r in json.loads(data["questions"])], [1, 0])
        for name in ("ask1", "ask2"):
            self.assertEqual(count(json.loads(data[name])["questions"][0]["question"]), 1)
        others = [v for k, v in text.items() if k != "questions"]
        others += [v for k, v in data.items() if k == "list" or k.startswith("show")]
        for out in others:
            self.assertEqual(count(out), 0)


class CutTests(F15Store):
    SHRINKS = "ab\u2028" * 30 + "end"
    MULTIBYTE = "word " * 19 + "日本語 and more words after the cut"
    RESERVED_AT_CUT = "word " * 18 + "<system-reminder> tail of the line"

    def line_of(self, text):
        self.project()
        self.entry(50, text)
        lines = self.list_lines()
        self.assertEqual(len(lines), 3)
        return lines[1]

    def test_F15_I_stored_over_100_clean_under_100(self):
        self.assertEqual(self.line_of(self.SHRINKS), "- LH-D50 [rule] " + "ab " * 30 + "end")

    def test_F15_I_clean_value_of_100_bytes(self):
        text = "word " * 19 + "words"
        self.assertEqual(self.line_of(text), "- LH-D50 [rule] " + text)

    def test_F15_I_clean_value_of_101_bytes(self):
        self.assertEqual(self.line_of("word " * 19 + "wordsy"), "- LH-D50 [rule] " + "word " * 19 + "wo\u2026")

    def test_F15_I_multibyte_character_at_cut(self):
        self.assertEqual(self.line_of(self.MULTIBYTE), "- LH-D50 [rule] " + "word " * 19 + "\u2026")

    def test_F15_I_reserved_string_across_cut(self):
        line = self.line_of(self.RESERVED_AT_CUT)
        self.assertEqual(line, "- LH-D50 [rule] " + "word " * 18 + "[x]> ta\u2026")
        self.assertNotIn("<sys", line.lower())

    def test_F15_I_json_prints_whole_value(self):
        self.project()
        texts = [self.SHRINKS, self.MULTIBYTE, self.RESERVED_AT_CUT]
        for i, text in enumerate(texts):
            self.entry(50 + i, text)
        self.assertEqual([r["text"] for r in self.list_rows()[1:]], [D(t) for t in texts])

    def test_F15_I_other_commands_cut_nothing(self):
        self.project()
        long = "word " * 40 + "end\x01of it"
        self.entry(50, long, why=long)
        tag = self.question(1, "LH-D50", long + " [q:%s]" % tag_of(1), (long, "Do not save"))
        want = D(long) + " [q:%s]" % tag
        got = self.cmd_json("show", "LH-D50", "--json")
        self.assertEqual((got["text"], got["why"]), (D(long), D(long)))
        self.assertIn("text: " + D(long), self.cmd("show", "LH-D50").split("\n"))
        self.assertEqual(self.cmd("list", "--project", "LH", "--questions"), "%s %s %s\n" % (qid(1), tag, want))
        self.assertEqual(self.cmd_json("ask", tag), pop_up(want, [D(long), "Do not save"]))


if __name__ == "__main__":
    unittest.main()
