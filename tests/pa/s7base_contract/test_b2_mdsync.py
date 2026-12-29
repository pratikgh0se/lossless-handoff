"""Hidden tests of step 2 (S7-M): md sync."""
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import threading
import time
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from pa_harness import mode, project_key  # noqa: E402
from s7base_helper import (BEGIN, END, HEADING, S7Case, block_section, md_line, outside,  # noqa: E402
                           section, snapshot)

R1 = ("squash commits before a merge", "the history stays readable")
R2 = ("check the changelog before a release", "")
R_ALL = ("reply in plain english", "")
L1, L2, L_ALL = md_line("PR-D1", *R1), md_line("PR-D2", *R2), md_line("ALL-D1", *R_ALL)
NOTES = b"# Notes of the owner\n\nLeave this paragraph alone.\n"
CRIT = "Critical (always follow):"
LOCAL = "CLAUDE.local.md"
SPECIAL = {
    "crlf": b"# Title\r\nfirst line\r\nsecond line\r\n",
    "bom": b"\xef\xbb\xbf# Title\nfirst line\n",
    "nul": b"# Title\nfirst\x00line\n",
    "not_utf8": b"# Title\n\xff\xfe\x80\n",
}


def sha(data):
    return hashlib.sha256(data).hexdigest()


class Md(S7Case):
    def setUp(self):
        super().setUp()
        self.root, self.db = self.project("pine-row", "PR")
        self.path = os.path.join(self.root, LOCAL)

    # ---- seeds ----------------------------------------------------------------
    def seed(self, user=True):
        self.critical(self.db, "PR-D1", *R1)
        self.critical(self.db, "PR-D2", *R2)
        if user:
            self.critical(self.common_db(), "ALL-D1", *R_ALL)

    def seed_row(self, path, project_id=2):
        self.execute(self.common_db(), "INSERT INTO md_files (path, project_id, sha256, synced_at, state) "
                     "VALUES (?, ?, ?, ?, 'ok')", (path, project_id, "0" * 64, self.ago(900)))
        return self.md_row(path)

    # ---- readers --------------------------------------------------------------
    def exclude(self, root=None):
        return os.path.join(root or self.root, ".git", "info", "exclude")

    def exclude_lines(self):
        path = self.exclude()
        return self.read(path).split(b"\n") if os.path.exists(path) else []

    def all_backups(self):
        folder = os.path.join(self.home, "backups")
        if not os.path.isdir(folder):
            return []
        return sorted(n for n in os.listdir(folder) if n.startswith("claude-md-"))

    def crit(self, cwd=None):
        return block_section(self.start(self.chat(cwd or self.root)), CRIT)

    def assert_written_or_refused(self, path, want, before):
        """R31: the outside bytes stay, or the file is not touched and the state is not ok."""
        row = self.md_row(path)
        self.assertIsNotNone(row)
        if row["state"] == "ok":
            self.assertEqual(self.read(path), want)
        else:
            self.assertEqual(snapshot(path), before)

    def check_i20(self, data, lines):
        body = data.decode().split("\n")
        body = body[body.index(BEGIN) + 1:body.index(END)]
        marked = [x for x in body if re.search(r" <!-- pa:[A-Z][A-Z0-9]{1,5}-D[0-9]+ -->$", x)]
        self.assertEqual(marked, list(lines))


class Writing(Md):
    # ---- S7-M1 ------------------------------------------------------------------
    def test_s7m1_missing_project_file_holds_the_section_only(self):
        self.seed()
        self.nightly()
        self.assertEqual((self.read(self.path), mode(self.path)), (section(L1, L2), 0o644))
        self.assertEqual(sorted(os.listdir(self.root)), [".git", LOCAL])

    def test_s7m1_missing_user_file_holds_the_common_section(self):
        self.seed()
        self.nightly()
        self.assertEqual((self.read(self.user_md()), mode(self.user_md())), (section(L_ALL), 0o644))

    def check_row(self, path, project_id):
        row = self.md_row(path)
        self.assertEqual((row["project_id"], row["state"], row["sha256"], row["synced_at"]),
                         (project_id, "ok", sha(self.read(path)), self.ago(0)))

    def test_s7m1_row_of_the_project_file_is_set(self):
        self.seed()
        self.nightly()
        self.check_row(self.path, 2)

    def test_s7m1_row_of_the_user_file_is_set(self):
        self.seed()
        self.nightly()
        self.check_row(self.user_md(), 1)

    def test_s7m1_inactive_entries_get_no_line(self):
        self.seed()
        for n, status in enumerate(("archived", "rejected", "proposed"), 3):
            self.entry(self.db, "PR-D%d" % n, "old rule number %d" % n, priority="critical", status=status)
        self.entry(self.db, "PR-D6", "held rule", priority="critical", status="proposed", hold=1)
        self.nightly()
        self.assertEqual(self.read(self.path), section(L1, L2))

    def test_s7m1_entries_that_are_not_critical_get_no_line(self):
        self.seed()
        self.entry(self.db, "PR-D3", "prefer small files", priority="important")
        self.entry(self.db, "PR-D4", "name tests well", priority="normal")
        self.nightly()
        self.assertEqual(self.read(self.path), section(L1, L2))

    def test_s7m1_log_has_no_skipped_line_for_md_sync(self):
        self.seed()
        self.nightly()
        self.assertNotIn("md_sync", [e.get("part") for e in self.events("nightly_part_skipped")])
        self.assertTrue(os.path.isfile(self.path))

    def test_s7m1_path_of_an_existing_row_is_the_target(self):
        self.seed()
        target = os.path.join(self.root, "CLAUDE.md")
        self.seed_row(target)
        self.nightly()
        self.assertEqual(self.read(target), section(L1, L2))
        self.assertFalse(os.path.exists(self.path))

    # ---- S7-M2 ------------------------------------------------------------------
    def check_append(self, data, sep=b"\n", file_mode=0o640):
        self.seed()
        self.write(self.path, data, file_mode)
        self.nightly()
        self.assertEqual((self.read(self.path), mode(self.path)), (data + sep + section(L1, L2), file_mode))

    def test_s7m2_file_with_no_marker_gets_the_section_and_keeps_its_mode(self):
        self.check_append(NOTES)

    def test_s7m2_file_with_no_final_newline_gets_one_before_the_blank_line(self):
        self.check_append(NOTES[:-1], sep=b"\n\n")

    def test_s7m2_empty_file_gets_the_section_only(self):
        self.check_append(b"", sep=b"")

    def check_append_special(self, data):
        self.seed()
        self.write(self.path, data, 0o640)
        before = snapshot(self.path)
        self.nightly()
        self.assert_written_or_refused(self.path, data + b"\n" + section(L1, L2), before)

    def test_s7m2_crlf_bytes_are_kept(self):
        self.check_append_special(SPECIAL["crlf"])

    def test_s7m2_byte_order_mark_is_kept(self):
        self.check_append_special(SPECIAL["bom"])

    def test_s7m2_byte_zero_is_kept(self):
        self.check_append_special(SPECIAL["nul"])

    def test_s7m2_bytes_that_are_not_utf8_are_kept(self):
        self.check_append_special(SPECIAL["not_utf8"])

    # ---- S7-M3 ------------------------------------------------------------------
    def old_section(self, pre, post):
        self.seed(user=False)
        old = section(L2, "owner note one", md_line("PR-D1", *R1), "", "owner note two")
        self.write(self.path, pre + old + post, 0o600)
        return pre + section(L1, L2, "owner note one", "", "owner note two") + post

    def test_s7m3_section_is_rebuilt_in_place(self):
        want = self.old_section(b"# Before\n\n", b"\n# After\nlast line\n")
        self.nightly()
        self.assertEqual((self.read(self.path), mode(self.path)), (want, 0o600))

    def test_s7m3_bytes_after_with_no_final_newline_stay(self):
        want = self.old_section(b"# Before\n", b"# After\nno newline here")
        self.nightly()
        self.assertEqual(self.read(self.path), want)

    def check_rebuild_special(self, pre, post):
        want = self.old_section(pre, post)
        before = snapshot(self.path)
        self.nightly()
        self.assert_written_or_refused(self.path, want, before)

    def test_s7m3_crlf_outside_the_section_is_kept(self):
        self.check_rebuild_special(SPECIAL["crlf"], SPECIAL["crlf"])

    def test_s7m3_byte_order_mark_before_the_section_is_kept(self):
        self.check_rebuild_special(SPECIAL["bom"], b"# After\n")

    def test_s7m3_byte_zero_outside_the_section_is_kept(self):
        self.check_rebuild_special(SPECIAL["nul"], SPECIAL["nul"])

    def test_s7m3_bytes_that_are_not_utf8_outside_the_section_are_kept(self):
        self.check_rebuild_special(SPECIAL["not_utf8"], SPECIAL["not_utf8"])

    # ---- S7-M4, M5 --------------------------------------------------------------
    def hand_edit(self):
        self.seed(user=False)
        self.write(self.path, section(md_line("PR-D1", "my own wording", "mine"), L2))
        self.nightly()

    def test_s7m4_hand_edited_line_is_written_again(self):
        self.hand_edit()
        self.assertEqual(self.read(self.path), section(L1, L2))

    def test_s7m4_hand_edited_line_is_logged(self):
        self.hand_edit()
        self.assertEqual([e.get("entry_id") for e in self.events("md_line_restored")], ["PR-D1"])

    def check_removed(self, stray):
        self.seed(user=False)
        self.write(self.path, section(L1, L2, stray))
        self.nightly()
        self.assertEqual(self.read(self.path), section(L1, L2))

    def test_s7m5_line_of_an_archived_entry_is_removed(self):
        self.entry(self.db, "PR-D3", "retired rule", priority="critical", status="archived")
        self.check_removed(md_line("PR-D3", "retired rule"))

    def test_s7m5_line_of_an_important_entry_is_removed(self):
        self.entry(self.db, "PR-D3", "soft rule", priority="important")
        self.check_removed(md_line("PR-D3", "soft rule"))

    def test_s7m5_line_of_an_unknown_id_is_removed(self):
        self.check_removed(md_line("PR-D77", "nobody knows this"))

    def test_s7m5_line_of_another_store_file_is_removed(self):
        self.critical(self.common_db(), "ALL-D1", *R_ALL)
        self.check_removed(L_ALL)

    def test_s7m5_section_of_a_store_with_no_critical_entry_keeps_heading_and_owner_lines(self):
        self.entry(self.db, "PR-D1", "retired rule", priority="critical", status="archived")
        self.write(self.path, section(md_line("PR-D1", "retired rule"), "owner note"))
        self.nightly()
        self.assertEqual(self.read(self.path), section("owner note"))

    # ---- S7-M6 ------------------------------------------------------------------
    def test_s7m6_second_sync_does_not_touch_the_file(self):
        self.seed()
        self.nightly()
        before, names, first = snapshot(self.path), self.all_backups(), self.md_row(self.path)
        self.tick(60)
        self.nightly()
        self.assertEqual((snapshot(self.path), self.all_backups()), (before, names))
        row = self.md_row(self.path)
        self.assertEqual((row["state"], row["sha256"], row["synced_at"]), ("ok", first["sha256"], self.ago(0)))

    def test_s7m6_missing_file_with_no_critical_entry_is_not_made(self):
        self.nightly()
        self.assertFalse(os.path.exists(self.path))
        self.assertIsNone(self.md_row(self.path))

    def test_s7m6_file_with_no_marker_and_no_critical_entry_is_not_touched(self):
        self.write(self.path, NOTES)
        before = snapshot(self.path)
        self.nightly()
        self.assertEqual(snapshot(self.path), before)
        self.assertIsNone(self.md_row(self.path))

    def test_s7m6_row_of_a_missing_file_gets_the_new_time(self):
        self.seed_row(self.path)
        self.nightly()
        self.assertEqual(self.md_row(self.path)["synced_at"], self.ago(0))
        self.assertFalse(os.path.exists(self.path))

    def test_s7m6_row_of_a_file_with_no_marker_gets_the_new_time(self):
        self.write(self.path, NOTES)
        self.seed_row(self.path)
        self.nightly()
        self.assertEqual(self.md_row(self.path)["synced_at"], self.ago(0))
        self.assertEqual(self.read(self.path), NOTES)

    # ---- S7-M7 ------------------------------------------------------------------
    def check_log(self, path, prefix, lines):
        got = [e for e in self.events("md_sync") if e.get("file") == path]
        self.assertEqual(len(got), 1)
        want = sha(outside(self.read(path)))
        self.assertEqual([got[0].get(k) for k in ("project", "lines", "outside_sha_before", "outside_sha_after")],
                         [prefix, lines, want, want])

    def test_s7m7_log_line_of_each_new_file(self):
        self.seed()
        self.nightly()
        self.check_log(self.path, "PR", 2)
        self.check_log(self.user_md(), "ALL", 1)

    def test_s7m7_log_line_of_an_appended_section(self):
        self.seed(user=False)
        self.write(self.path, NOTES)
        self.nightly()
        self.check_log(self.path, "PR", 2)

    def test_s7m7_log_line_of_a_rebuilt_section(self):
        want = self.old_section(b"# Before\n\n", b"# After\n")
        self.nightly()
        self.assertEqual(self.read(self.path), want)
        self.check_log(self.path, "PR", 2)

    def test_s7m7_log_line_of_a_repaired_hand_edit(self):
        self.hand_edit()
        self.check_log(self.path, "PR", 2)

    # ---- S7-M9 ------------------------------------------------------------------
    def test_s7m9_line_is_added_once_and_old_bytes_stay(self):
        self.seed()
        self.write(self.exclude(), b"# mine\n*.tmp\n")
        self.nightly()
        data = self.read(self.exclude())
        self.assertTrue(data.startswith(b"# mine\n*.tmp\n"))
        self.assertEqual(data.split(b"\n").count(b"CLAUDE.local.md"), 1)

    def test_s7m9_later_syncs_add_no_second_line(self):
        self.seed()
        for _ in range(3):
            self.nightly()
            self.tick(60)
        self.assertEqual(self.exclude_lines().count(b"CLAUDE.local.md"), 1)

    def test_s7m9_file_with_no_final_newline_gets_a_new_line(self):
        self.seed()
        self.write(self.exclude(), b"*.tmp")
        self.nightly()
        lines = self.exclude_lines()
        self.assertEqual((lines[0], lines.count(b"CLAUDE.local.md")), (b"*.tmp", 1))

    def test_s7m9_missing_info_folder_is_made(self):
        self.seed()
        shutil.rmtree(os.path.dirname(self.exclude()), ignore_errors=True)
        self.nightly()
        self.assertEqual(self.exclude_lines().count(b"CLAUDE.local.md"), 1)

    def test_s7m9_root_with_a_git_file_gets_only_the_section(self):
        root = os.path.join(self.t, "roots", "apart")
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", "--separate-git-dir", os.path.join(self.t, "apart.git"), root],
                       check=True, capture_output=True, env=self.env(), timeout=30)
        db = self.seed_project(root, "AP", 3)
        self.critical(db, "AP-D1", *R1)
        other = os.path.join(root, "README.md")
        self.write(other, b"hello\n")
        git_file = os.path.join(root, ".git")
        before = (snapshot(git_file), snapshot(other))
        self.nightly()
        self.assertEqual(self.read(os.path.join(root, LOCAL)), section(md_line("AP-D1", *R1)))
        self.assertEqual((snapshot(git_file), snapshot(other)), before)
        self.assertEqual(sorted(os.listdir(root)), [".git", LOCAL, "README.md"])

    def test_s7m9_no_line_when_only_the_user_file_is_written(self):
        self.critical(self.common_db(), "ALL-D1", *R_ALL)
        self.nightly()
        self.assertTrue(os.path.isfile(self.user_md()))
        self.assertNotIn(b"CLAUDE.local.md", self.exclude_lines())

    def test_s7m9_no_line_after_a_refusal(self):
        self.seed(user=False)
        self.write(self.path, BEGIN + "\n")
        self.nightly()
        self.assertNotIn(b"CLAUDE.local.md", self.exclude_lines())

    # ---- S7-M22 -----------------------------------------------------------------
    def test_s7m22_each_section_holds_one_line_for_each_critical_entry(self):
        self.seed()
        self.write(self.user_md(), section(md_line("ALL-D9", "gone"), "my own"))
        self.nightly()
        self.check_i20(self.read(self.path), (L1, L2))
        self.check_i20(self.read(self.user_md()), (L_ALL,))

    def test_s7m22_two_marked_lines_of_one_entry_become_one(self):
        self.seed(user=False)
        self.write(self.path, section(L1, L1, L2))
        self.nightly()
        self.assertEqual(self.read(self.path), section(L1, L2))

    def test_s7m22_line_with_a_bad_marker_stays_as_an_owner_line(self):
        self.seed(user=False)
        bad = "- something of mine <!-- pa:x -->"
        self.write(self.path, section(bad))
        self.nightly()
        self.assertEqual(self.read(self.path), section(L1, L2, bad))


class Unsafe(Md):
    """S7-M8 (md-unsafe) and S7-M23 (a text that could break the section)."""

    def check_no_line(self, text, why=""):
        self.critical(self.db, "PR-D1", text, why)
        self.critical(self.db, "PR-D2", *R1)
        self.nightly()
        self.assertEqual(self.read(self.path), section(md_line("PR-D2", *R1)))
        self.assertEqual(self.md_row(self.path)["state"], "ok")
        self.assertEqual(len([x for x in self.crit() if x.startswith("- PR-D1 [rule] ")]), 1)

    def check_line(self, text, why=""):
        self.critical(self.db, "PR-D1", text, why)
        self.nightly()
        self.assertEqual(self.read(self.path), section(md_line("PR-D1", text, why)))
        self.assertEqual(self.md_row(self.path)["state"], "ok")
        self.assertEqual([x for x in self.crit() if x.startswith("- PR-D1 ")], [])

    def test_s7m8_bare_at_word_gets_no_line(self):
        self.check_no_line("never use @types/node")

    def test_s7m8_at_word_with_a_why_gets_no_line(self):
        self.check_no_line("use @x", "b")

    def test_s7m8_lone_backtick_before_the_word_gets_no_line(self):
        self.check_no_line("keep `@x now")

    def test_s7m8_word_after_a_lone_backtick_gets_no_line(self):
        self.check_no_line("a ` b", "see @x")

    def test_s7m8_single_at_sign_gets_no_line(self):
        self.check_no_line("@")

    def test_s7m8_word_in_backticks_gets_a_line(self):
        self.check_line("see `@types/node` first")

    def test_s7m8_at_after_a_round_bracket_gets_a_line(self):
        self.check_line("(@x) is fine")

    def test_s7m8_at_after_a_quote_mark_gets_a_line(self):
        self.check_line('"@x" is fine')

    def test_s7m8_at_inside_a_word_gets_a_line(self):
        self.check_line("mail a@b.c now")

    def test_s7m8_pair_that_closes_in_the_why_gets_a_line(self):
        self.check_line("run `@a", "b` done")

    def test_s7m23_text_with_a_line_break_gets_no_line(self):
        self.check_no_line("first part\n- injected line")

    def test_s7m23_text_with_a_crlf_gets_no_line(self):
        self.check_no_line("first part\r\nsecond part")

    def test_s7m23_why_with_a_line_break_gets_no_line(self):
        self.check_no_line("plain text", "first\nsecond")

    def test_s7m23_text_with_a_marker_comment_gets_no_line(self):
        self.check_no_line("fake <!-- pa:AB-D9 --> mark")

    def test_s7m23_text_with_the_end_word_gets_no_line(self):
        self.check_no_line("say plot-armor:end here")

    def test_s7m23_why_with_a_comment_close_gets_no_line(self):
        self.check_no_line("plain text", "a --> b")

    def test_s7m23_upper_case_begin_word_gets_no_line(self):
        self.check_no_line("say PLOT-ARMOR:BEGIN here")


class Refusals(Md):
    """S7-M10 and S7-M11. Each case: not touched, no temp file, the other file synced, section 4."""

    def check_refused(self, state, path=None, other=None, ids=("PR-D1", "PR-D2"), other_lines=(L_ALL,), folder=None):
        path, other = path or self.path, other or self.user_md()
        folder = folder or os.path.dirname(path)
        before = snapshot(path) if os.path.lexists(path) else None
        names, backups = sorted(os.listdir(folder)), self.all_backups()
        self.nightly()
        self.assertEqual(snapshot(path) if os.path.lexists(path) else None, before)
        self.assertEqual(sorted(os.listdir(folder)), names)
        key = "claude-md-%s-" % ("common" if path == self.user_md() else project_key(self.root))
        self.assertEqual([n for n in self.all_backups() if n.startswith(key)],
                         [n for n in backups if n.startswith(key)])
        row = self.md_row(path)
        self.assertEqual((row["state"], row["synced_at"]), (state, self.ago(0)))
        self.assertEqual(self.read(other), section(*other_lines))
        lines = self.crit()
        for entry_id in ids:
            self.assertTrue(any(x.startswith("- %s [rule] " % entry_id) for x in lines))

    def check_markers(self, *lines):
        self.seed()
        self.write(self.path, "owner text\n" + "".join(x + "\n" for x in lines))
        self.check_refused("markers_bad")
        self.assertEqual([e.get("file") for e in self.events("md_markers_bad")], [self.path])

    def test_s7m10_two_begin_markers(self):
        self.check_markers(BEGIN, HEADING, BEGIN, END)

    def test_s7m10_end_marker_before_begin_marker(self):
        self.check_markers(END, HEADING, BEGIN)

    def test_s7m10_begin_marker_with_no_end_marker(self):
        self.check_markers(BEGIN, HEADING)

    def test_s7m10_end_marker_with_no_begin_marker(self):
        self.check_markers(HEADING, END)

    def test_s7m10_begin_marker_with_changed_words(self):
        self.check_markers("<!-- plot-armor:begin edited -->", HEADING, END)

    def test_s7m10_pair_inside_a_backtick_fence(self):
        self.check_markers("```", BEGIN, HEADING, END, "```")

    def test_s7m10_pair_inside_a_tilde_fence(self):
        self.check_markers("~~~", BEGIN, HEADING, END, "~~~")

    def test_s7m10_pair_inside_a_fence_with_three_blanks(self):
        self.check_markers("   ```", BEGIN, HEADING, END, "   ```")

    def test_s7m10_conflict_line_of_the_first_form(self):
        self.check_markers(BEGIN, HEADING, "<<<<<<< HEAD", END)

    def test_s7m10_conflict_line_of_the_middle_form(self):
        self.check_markers(BEGIN, HEADING, "=======", END)

    def test_s7m10_conflict_line_of_the_last_form(self):
        self.check_markers(BEGIN, HEADING, ">>>>>>> topic", END)

    def test_s7m11_link_is_refused(self):
        self.seed()
        real = os.path.join(self.t, "real.md")
        self.write(real, NOTES)
        os.symlink(real, self.path)
        before = snapshot(real)
        self.check_refused("write_failed")
        self.assertEqual(snapshot(real), before)

    def test_s7m11_file_with_no_write_bit_is_refused(self):
        self.seed()
        self.write(self.path, NOTES, 0o444)
        self.check_refused("write_failed")

    def read_only_root(self):
        self.addCleanup(os.chmod, self.root, mode(self.root))
        os.chmod(self.root, 0o555)

    def test_s7m11_read_only_folder_with_the_file_is_refused(self):
        self.seed()
        self.write(self.path, NOTES, 0o644)
        self.read_only_root()
        self.check_refused("write_failed")

    def test_s7m11_read_only_folder_with_no_file_is_refused(self):
        self.seed()
        self.read_only_root()
        self.check_refused("write_failed")

    def test_s7m11_file_with_two_hard_links_is_refused(self):
        self.seed()
        self.write(self.path, NOTES)
        os.link(self.path, os.path.join(self.t, "second-name"))
        self.check_refused("write_failed")

    def test_s7m11_folder_in_place_of_the_file_is_refused(self):
        self.seed()
        os.makedirs(self.path)
        self.check_refused("write_failed")
        self.assertEqual(os.listdir(self.path), [])

    def test_s7m11_file_of_1100000_bytes_is_refused(self):
        self.seed()
        self.write(self.path, (b"x" * 99 + b"\n") * 11000)
        self.check_refused("write_failed")

    def test_s7m11_file_one_byte_over_the_limit_is_refused(self):
        self.seed()
        self.write(self.path, b"x" * 1048576 + b"\n")
        self.check_refused("write_failed")

    def case_blind(self):
        probe = os.path.join(self.t, "CaseProbe")
        self.write(probe, b"")
        return os.path.exists(os.path.join(self.t, "caseprobe"))

    def test_s7m11_project_file_name_in_another_letter_case_is_refused(self):
        if not self.case_blind():
            return
        self.seed()
        self.write(os.path.join(self.root, "claude.local.md"), NOTES)
        self.check_refused("write_failed")

    def test_s7m11_user_file_name_in_another_letter_case_is_refused(self):
        if not self.case_blind():
            return
        self.seed()
        self.write(os.path.join(self.claude, "claude.md"), NOTES)
        self.check_refused("write_failed", path=self.user_md(), other=self.path, ids=("ALL-D1",),
                           other_lines=(L1, L2))

    def test_s7m11_project_root_that_is_gone_is_not_made(self):
        self.seed()
        shutil.rmtree(self.root)
        self.nightly()
        self.assertFalse(os.path.lexists(self.root))
        self.assertEqual(self.read(self.user_md()), section(L_ALL))
        row = self.md_row(self.path)
        self.assertIn(row and row["state"], (None, "write_failed"))


class Agents(Md):
    """S7-M12."""

    def put(self, *parts):
        path = os.path.join(self.t, "roots", *parts)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        self.write(path, b"instructions\n")

    def tree(self):
        out = {}
        for base, dirs, files in os.walk(self.root):
            dirs[:] = [d for d in dirs if d != ".git"]
            for name in files:
                path = os.path.join(base, name)
                out[path] = snapshot(path)
        return out

    def check_not_made(self, *parts):
        self.seed()
        self.put(*parts)
        before = self.tree()
        self.nightly()
        self.assertEqual(self.tree(), before)
        self.assertFalse(os.path.exists(self.path))
        self.assertEqual(self.rows(self.common_db(), "SELECT * FROM md_files WHERE project_id = 2"), [])
        self.assertEqual(self.read(self.user_md()), section(L_ALL))

    def test_s7m12_agents_file_in_the_root_stops_a_new_file(self):
        self.check_not_made("pine-row", "AGENTS.md")

    def test_s7m12_agents_file_in_the_dot_claude_folder_stops_a_new_file(self):
        self.check_not_made("pine-row", ".claude", "AGENTS.md")

    def test_s7m12_agents_file_in_the_parent_folder_stops_a_new_file(self):
        self.check_not_made("AGENTS.md")

    def check_made(self, *files, start=b""):
        self.seed()
        for parts in files:
            self.put(*parts)
        if start:
            self.write(self.path, start)
        self.nightly()
        self.assertEqual(self.read(self.path), (start + b"\n" if start else b"") + section(L1, L2))
        self.assertEqual(self.read(self.user_md()), section(L_ALL))

    def test_s7m12_claude_file_in_the_root_lets_the_sync_write(self):
        self.check_made(("pine-row", "AGENTS.md"), ("pine-row", "CLAUDE.md"))

    def test_s7m12_claude_file_in_the_parent_folder_lets_the_sync_write(self):
        self.check_made(("pine-row", "AGENTS.md"), (".claude", "CLAUDE.md"))

    def test_s7m12_existing_local_file_is_written(self):
        self.check_made(("pine-row", "AGENTS.md"), start=NOTES)


class Capture(Md):
    """S7-M13."""

    MODE = "capture"

    def test_s7m13_capture_mode_makes_no_file_row_or_exclude_line(self):
        self.seed()
        self.nightly()
        self.assertFalse(os.path.exists(self.path) or os.path.exists(self.user_md()))
        self.assertEqual(self.rows(self.common_db(), "SELECT * FROM md_files"), [])
        self.assertNotIn(b"CLAUDE.local.md", self.exclude_lines())

    def test_s7m13_capture_mode_leaves_an_old_section_alone(self):
        self.seed()
        self.write(self.path, section(md_line("PR-D9", "stale")))
        before = snapshot(self.path)
        self.nightly()
        self.assertEqual((snapshot(self.path), self.all_backups()), (before, []))

    def test_s7m13_capture_mode_leaves_a_row_alone(self):
        self.seed()
        row = self.seed_row(self.path)
        self.tick(60)
        self.nightly()
        self.assertEqual(self.md_row(self.path), row)


class Backups(Md):
    """S7-M14."""

    def key_backups(self):
        return self.backups(project_key(self.root), LOCAL)

    def test_s7m14_backup_holds_the_old_bytes_with_its_name_and_modes(self):
        self.seed(user=False)
        self.write(self.path, NOTES)
        self.nightly()
        got = self.key_backups()
        self.assertEqual(len(got), 1)
        head = re.escape("claude-md-%s-%s-" % (project_key(self.root), LOCAL))
        self.assertRegex(os.path.basename(got[0]), "^" + head + r"[0-9]{8}T[0-9]{6}Z\.md$")
        self.assertEqual((self.read(got[0]), mode(got[0]), mode(os.path.dirname(got[0]))), (NOTES, 0o600, 0o700))

    def test_s7m14_new_file_gets_no_backup(self):
        self.seed()
        self.nightly()
        self.assertTrue(os.path.isfile(self.path))
        self.assertEqual(self.all_backups(), [])

    def test_s7m14_existing_backup_name_is_not_replaced(self):
        self.seed(user=False)
        self.write(self.path, NOTES)
        folder = os.path.join(self.home, "backups")
        os.makedirs(folder, mode=0o700, exist_ok=True)
        stem = "claude-md-%s-%s-%s" % (project_key(self.root), LOCAL, self.clock.strftime("%Y%m%dT%H%M%SZ"))
        first = os.path.join(folder, stem + ".md")
        self.write(first, b"earlier backup\n", 0o600)
        self.nightly()
        self.assertEqual(self.read(first), b"earlier backup\n")
        self.assertEqual(self.read(os.path.join(folder, stem + "-2.md")), NOTES)

    def test_s7m14_only_30_backups_of_one_file_are_kept(self):
        self.seed()
        old, user_old = [], []
        for i in range(31):
            data = section(md_line("PR-D1", "hand edit %d" % i), L2)
            self.write(self.path, data)
            old.append(data)
            if i < 2:
                user = section(md_line("ALL-D1", "user edit %d" % i))
                self.write(self.user_md(), user)
                user_old.append(user)
            self.tick(60)
            self.nightly()
        self.assertEqual([self.read(b) for b in self.key_backups()], old[1:])
        self.assertEqual([self.read(b) for b in self.backups("common", "CLAUDE.md")], user_old)

    def check_no_backup_possible(self):
        self.write(self.path, NOTES)
        before = snapshot(self.path)
        self.nightly()
        self.assertEqual(snapshot(self.path), before)
        self.assertEqual(self.md_row(self.path)["state"], "write_failed")

    def test_s7m14_backups_path_that_is_a_file_stops_the_write(self):
        self.seed(user=False)
        folder = os.path.join(self.home, "backups")
        shutil.rmtree(folder, ignore_errors=True)
        self.write(folder, b"")
        self.check_no_backup_possible()

    def test_s7m14_read_only_backups_folder_stops_the_write(self):
        self.seed(user=False)
        folder = os.path.join(self.home, "backups")
        os.makedirs(folder, exist_ok=True)
        os.chmod(folder, 0o500)
        self.addCleanup(os.chmod, folder, 0o700)
        self.check_no_backup_possible()


class Races(Md):
    """S7-M15, S7-M16 and S7-M16a."""

    def one_missing_line(self):
        self.seed(user=False)
        self.write(self.path, section(L1))
        self.tick()
        return self.read(self.path)

    def run_pausing(self, ms):
        proc = self.spawn("nightly", "--no-backup", PA_MD_SYNC_PAUSE_MS=ms)

        def stop():
            if proc.poll() is None:
                proc.kill()
                proc.communicate(timeout=30)

        self.addCleanup(stop)
        return proc

    def finish(self, proc):
        try:
            proc.communicate(timeout=60)
        except subprocess.TimeoutExpired:
            proc.kill()
            self.fail("the run did not end")
        self.assertEqual(proc.returncode, 0)

    def wait_backup(self):
        end = time.monotonic() + 20
        for _ in range(400):
            if self.backups(project_key(self.root), LOCAL) or time.monotonic() > end:
                break
            time.sleep(0.05)
        self.assertTrue(self.backups(project_key(self.root), LOCAL), "no backup appeared")

    def assert_no_temp(self):
        self.assertEqual(sorted(os.listdir(self.root)), [".git", LOCAL])

    def test_s7m15_one_change_by_another_program_is_kept(self):
        first = self.one_missing_line()
        proc = self.run_pausing("4000")
        self.wait_backup()
        other = first + b"a line of another program\n"
        self.replace(self.path, other)
        self.finish(proc)
        self.assertEqual(self.read(self.path), section(L1, L2) + b"a line of another program\n")
        self.assertEqual(self.md_row(self.path)["state"], "ok")
        self.assert_no_temp()
        held = [self.read(b) for b in self.backups(project_key(self.root), LOCAL)]
        self.assertIn(first, held)
        self.assertIn(other, held)

    def test_s7m16_changes_during_both_tries_end_in_write_failed(self):
        last = [self.one_missing_line()]
        proc = self.run_pausing("3000")
        self.wait_backup()

        def writer():
            end = time.monotonic() + 40
            for i in range(200):
                if proc.poll() is not None or time.monotonic() > end:
                    return
                data = last[0] + b"other line %d\n" % i
                self.replace(self.path, data)
                last[0] = data
                time.sleep(0.2)

        thread = threading.Thread(target=writer, daemon=True)
        thread.start()
        self.finish(proc)
        thread.join(45)
        self.assertEqual(self.md_row(self.path)["state"], "write_failed")
        self.assertEqual(self.read(self.path), last[0])
        self.assert_no_temp()

    def test_s7m16a_two_runs_at_one_time_leave_one_section(self):
        self.one_missing_line()
        first, second = self.run_pausing("1500"), self.run_pausing("1500")
        self.finish(first)
        self.finish(second)
        self.assertEqual(self.read(self.path), section(L1, L2))
        self.assertEqual(self.md_row(self.path)["state"], "ok")
        self.assert_no_temp()


class Guards(Md):
    """S7-M17 and S7-M18."""

    def test_s7m17_targets_outside_the_scratch_roots_are_not_written(self):
        self.seed()
        self.scratch_roots = self.home
        self.nightly()
        self.assertFalse(os.path.exists(self.path) or os.path.exists(self.user_md()))
        self.assertEqual([self.md_row(p)["state"] for p in (self.path, self.user_md())], ["scratch_guard"] * 2)

    def test_s7m17_existing_files_outside_the_scratch_roots_are_not_touched(self):
        self.seed()
        self.write(self.path, NOTES)
        self.write(self.user_md(), NOTES)
        before = (snapshot(self.path), snapshot(self.user_md()))
        self.scratch_roots = self.home
        self.nightly()
        self.assertEqual((snapshot(self.path), snapshot(self.user_md()), self.all_backups()), before + ([],))
        self.assertEqual([self.md_row(p)["state"] for p in (self.path, self.user_md())], ["scratch_guard"] * 2)

    def test_s7m17_no_exclude_line_under_the_guard(self):
        self.seed()
        self.scratch_roots = self.home
        self.nightly()
        self.assertNotIn(b"CLAUDE.local.md", self.exclude_lines())

    def test_s7m17_root_in_the_scratch_list_gets_the_project_file_only(self):
        self.seed()
        self.scratch_roots = self.home + ":" + self.root
        self.nightly()
        self.assertEqual(self.read(self.path), section(L1, L2))
        self.assertFalse(os.path.exists(self.user_md()))

    def test_s7m18_user_file_is_under_home_with_no_claude_home(self):
        self.critical(self.common_db(), "ALL-D1", *R_ALL)
        os.makedirs(os.path.join(self.fake_home, ".claude"))
        self.nightly(PA_CLAUDE_HOME=None)
        self.assertEqual(self.read(os.path.join(self.fake_home, ".claude", "CLAUDE.md")), section(L_ALL))
        self.assertFalse(os.path.exists(self.user_md()))


class Readers(Md):
    """S7-M19 to S7-M21."""

    def synced(self):
        self.seed()
        self.nightly()

    def test_s7m19_delivered_entries_are_counted_and_not_in_section_4(self):
        self.synced()
        block = self.start(self.chat(self.root))
        self.assertIn(" \u00b7 3 critical \u00b7 ", block.split("\n")[0])
        self.assertEqual(block_section(block, CRIT), [])

    def test_s7m19_receipt_lists_the_loaded_sections(self):
        self.synced()
        chat = self.chat(self.root)
        self.start(chat)
        got = self.one(self.common_db(), "SELECT md FROM receipts WHERE sid = ? AND hook = 'start'", (chat["sid"],))
        self.assertEqual(sorted(json.loads(got)), [1, 2])

    def test_s7m19_sibling_worktree_gets_the_lines_in_section_4(self):
        rules = (("PR-D1", R1), ("PR-D2", ("tag each release", "rollback needs it")))
        for entry_id, rule in rules:
            self.critical(self.db, entry_id, *rule)
        self.nightly()
        tree = os.path.join(self.t, "roots", "side-tree")
        env = self.env(GIT_AUTHOR_NAME="T", GIT_AUTHOR_EMAIL="t@example.invalid",
                       GIT_COMMITTER_NAME="T", GIT_COMMITTER_EMAIL="t@example.invalid")
        for args in (["commit", "-q", "--allow-empty", "-m", "init"], ["worktree", "add", "-q", tree]):
            subprocess.run(["git", "-C", self.root] + args, check=True, capture_output=True, env=env, timeout=30)
        lines = self.crit(tree)
        for entry_id, rule in rules:
            self.assertIn("- %s [rule] %s | why: %s" % ((entry_id,) + rule), lines)

    def test_s7m19_with_no_row_the_project_is_not_loaded(self):
        self.seed(user=False)
        self.write(self.path, section(L1, L2))
        lines = self.crit()
        for entry_id in ("PR-D1", "PR-D2"):
            self.assertTrue(any(x.startswith("- %s [rule] " % entry_id) for x in lines))

    def test_s7m19_row_with_the_claude_md_path_is_read_there(self):
        self.seed(user=False)
        target = os.path.join(self.root, "CLAUDE.md")
        self.write(target, section(L1, L2))
        self.seed_row(target)
        block = self.start(self.chat(self.root))
        self.assertIn(" \u00b7 2 critical \u00b7 ", block.split("\n")[0])
        self.assertEqual(block_section(block, CRIT), [])

    def edited_block(self):
        self.synced()
        self.write(self.path, section(md_line("PR-D1", "changed by hand"), L2))
        return self.crit()

    def test_s7m20_stale_line_puts_the_entry_into_section_4(self):
        lines = self.edited_block()
        self.assertEqual([x.split(" ")[1] for x in lines], ["PR-D1"])

    def test_s7m20_stale_line_is_logged(self):
        self.edited_block()
        self.assertEqual([e.get("entry_id") for e in self.events("md_line_missing")], ["PR-D1"])

    def flags(self, text):
        chat = self.chat(self.root)
        self.say(chat, "carry on")
        code, got = self.cmd_json(chat, "save", "--kind", "task", "--text", text)
        self.assertEqual(code, 0)
        return got["verifier"]["flags"]

    def test_s7m21_owner_line_in_the_row_file_flags_a_save(self):
        self.synced()
        text = "rotate the signing certificate every spring"
        self.write(self.path, section(L1, L2, text))
        self.assertIn("md_duplicate:CLAUDE.local.md:5", self.flags(text))

    def test_s7m21_other_file_of_the_root_is_not_read_with_a_row(self):
        self.synced()
        text = "rotate the signing certificate every spring"
        self.write(os.path.join(self.root, "CLAUDE.md"), section(text))
        self.assertEqual([f for f in self.flags(text) if f.startswith("md_duplicate")], [])

    def check_no_row(self, name):
        text = "rotate the signing certificate every spring"
        self.write(os.path.join(self.root, name), section(text))
        self.assertIn("md_duplicate:%s:3" % name, self.flags(text))

    def test_s7m21_with_no_row_the_claude_md_is_read(self):
        self.check_no_row("CLAUDE.md")

    def test_s7m21_with_no_row_the_local_file_is_read(self):
        self.check_no_row(LOCAL)


del Md

if __name__ == "__main__":
    unittest.main()
