"""Step 6: the per-message block, the deferred start block and pa changes."""
import os
import unittest

from s2_helper import (ALL_HEAD, APPENDIX_E, CHANGES_HEAD, CRIT_HEAD, DAY, PROMPT_MAX, REMINDER, T0, Case, at,
                       change_line, common_line, crit_line, header, join, md_line, note_line, size, waiting_full)

OTHER = "0ther000-1111-2222-3333-444455556666"
NOW = at(200)


class Prompt(Case):
    def fixture(self):
        self.live()
        self.p = self.project("PA")
        self.sess = self.session(self.p.root)

    def add(self, proj, num, when, text=None, **kw):
        kw.setdefault("chain", OTHER)
        return self.entry(proj, num, text, changed=when, **kw)

    def block_of(self, lines, block):
        return CHANGES_HEAD + self.marker_of(block) + "\n\n" + "\n".join(lines)

    def normal_line(self, entries):
        return "- %d normal entries added by other chats: %s (pa show <id>)" % (
            len(entries), ", ".join(e["id"] for e in entries))

    def check_prompt(self, block, items, now=NOW, cycle=1, **kw):
        self.assertLessEqual(size(block), PROMPT_MAX)
        return self.check_receipt(block, self.sess, now, items, hook="prompt", source=None, step=None,
                                  cycle=cycle, project=self.p.id, **kw)

    def quiet(self, now, text="carry on please"):
        count = len(self.receipts())
        self.silent(self.prompt(self.sess, now, text))
        self.assertEqual(len(self.receipts()), count)

    def mixed(self):
        """Start block, then one change of every kind. Returns (lines, items, entries)."""
        self.fixture()
        gone = self.entry(self.p, 1, "Delivered then archived", priority="normal")
        self.open_chain(self.sess)
        c_common = self.add(None, 1, at(60), "Common critical news", priority="critical", why="urgent")
        c_proj = self.add(self.p, 2, at(70), "Project critical news", priority="critical", why="urgent too")
        imp = self.add(self.p, 3, at(50), "Important news", kind="decision", why="it matters")
        prop = self.add(self.p, 4, at(80), "Proposed news", status="proposed", why="not shown")
        n_late = self.add(self.p, 7, at(90), "Normal later", priority="normal")
        n_early = self.add(self.p, 8, at(65), "Normal earlier", priority="normal", kind="task")
        self.change(gone, at(75), chain=OTHER, status="archived")
        self.add(self.p, 9, at(61), "Own change", chain=self.sess.sid)
        self.add(self.p, 10, at(-30), "Change before the start block")
        self.add(self.p, 11, at(62), "Held news", status="proposed", hold=1, priority="critical")
        note = self.note(self.p, 12, "feedbeef-0000-1111", title="Handover", next_step="Pick up the work",
                         verify="run it", changed=at(85))
        lines = [change_line(c_common), change_line(c_proj), change_line(imp), change_line(prop),
                 self.normal_line([n_early, n_late]), "- %s archived" % gone["id"], note_line(note, NOW)]
        items = [self.item(c_common), self.item(c_proj), self.item(imp), self.item(prop),
                 self.item(n_early, "line"), self.item(n_late, "line"), self.item(gone, "notice"), self.item(note)]
        return lines, items, [c_common, c_proj, imp, prop, n_early, n_late, gone, note]


class Changes(Prompt):
    def test_d6_a_whole_block_and_receipt(self):
        lines, items, entries = self.mixed()
        block = self.prompt_block(self.sess, NOW, "please carry on")
        self.assertEqual(block, self.block_of(lines, block))
        self.check_prompt(block, items, hashes=self.hashes(entries), scope=[1, self.p.id])
        row = self.sql(self.common, "SELECT words, chain FROM owner_inputs WHERE source_id='prompt:p1'")
        self.assertEqual(row, [{"words": "please carry on", "chain": self.sess.sid}])
        self.assertEqual(self.hook_lines("prompt")[-1].get("result"), "printed")

    def test_d6_a_replaced_rejected_and_moved_notices(self):
        self.fixture()
        replaced = self.entry(self.p, 1, "Old choice", priority="normal")
        rejected = self.entry(self.p, 2, "Unreviewed choice", priority="normal", status="proposed")
        moved = self.entry(self.p, 3, "Choice that moves", priority="normal")
        unseen = self.entry(self.p, 4, "Never delivered", status="proposed", hold=1)
        self.open_chain(self.sess)
        successor = self.add(self.p, 5, at(60), "New choice")
        self.depends(successor, replaced, "replaces")
        target = self.add(None, 6, at(70), "Choice that moves")
        self.change(replaced, at(80), chain=OTHER, status="archived")
        self.change(rejected, at(81), chain=OTHER, status="rejected")
        self.change(moved, at(82), chain=OTHER, status="archived", moved_to=target["id"])
        self.change(unseen, at(83), chain=OTHER, status="rejected", hold=0)
        block = self.prompt_block(self.sess, NOW)
        lines = block.split("\n")
        self.assertEqual(lines[:4], [CHANGES_HEAD + self.marker_of(block), "", change_line(successor),
                                     change_line(target)])
        self.assertEqual(lines[4:], [
            "- %s archived (replaced by %s)" % (replaced["id"], successor["id"]),
            "- %s rejected" % rejected["id"],
            "- %s archived (replaced by %s)" % (moved["id"], target["id"])])

    def test_d6_a_marks_on_change_lines(self):
        self.fixture()
        self.open_chain(self.sess)
        a = self.add(self.p, 1, at(60), "Claude finding", kind="dead_end", trust="claude")
        b = self.add(self.p, 2, at(70), "Tool finding", kind="dead_end", trust="tool", why="seen")
        c = self.add(self.p, 3, at(80), "Guess of claude", kind="task", trust="claude", status="proposed")
        block = self.prompt_block(self.sess, NOW)
        self.assertEqual(block, self.block_of([change_line(a), change_line(b), change_line(c)], block))

    def test_d6_a_new_critical_entry_shows_when_its_file_is_md_loaded(self):
        self.fixture()
        old = self.entry(self.p, 1, "Old critical rule", priority="critical")
        path = os.path.join(self.p.root, "CLAUDE.md")
        self.md_write(path, [md_line(old)])
        self.md_row(path, self.p.id)
        self.open_chain(self.sess)
        new = self.add(self.p, 2, at(60), "New critical rule", priority="critical", why="now")
        self.md_write(path, [md_line(old), md_line(new)])
        block = self.prompt_block(self.sess, NOW)
        self.assertEqual(block, self.block_of([change_line(new)], block))
        self.check_prompt(block, [self.item(new)])

    def test_d6_a_linked_files_show_and_other_projects_do_not(self):
        self.fixture()
        linked = self.project("LA")
        stranger = self.project("ZZ")
        self.open_chain(self.sess)
        self.chat_project(self.sess.sid, linked)
        self.start_block(self.sess, at(10), "resume")
        far = self.add(linked, 1, at(60), "Linked news")
        self.add(stranger, 1, at(60), "Stranger news", priority="critical")
        block = self.prompt_block(self.sess, NOW)
        self.assertEqual(block, self.block_of([change_line(far)], block))
        self.check_prompt(block, [self.item(far)], cycle=2, scope=[1, self.p.id, linked.id])


class Order(Prompt):
    def test_d6_a_equal_times_order_by_id_as_text(self):
        self.fixture()
        self.open_chain(self.sess)
        nine = self.add(self.p, 9, at(60), "Ninth news")
        ten = self.add(self.p, 10, at(60), "Tenth news")
        block = self.prompt_block(self.sess, NOW)
        self.assertEqual(block, self.block_of([change_line(ten), change_line(nine)], block))


    def test_d6_a_order_inside_notices_and_inside_notes(self):
        self.fixture()
        nine = self.entry(self.p, 9, "Ninth choice", priority="normal")
        ten = self.entry(self.p, 10, "Tenth choice", priority="normal")
        early = self.entry(self.p, 30, "Thirtieth choice", priority="normal")
        self.open_chain(self.sess)
        self.change(nine, at(80), chain=OTHER, status="archived")
        self.change(ten, at(80), chain=OTHER, status="archived")
        self.change(early, at(70), chain=OTHER, status="archived")
        low = self.note(self.p, 3, "aaaa1111-0000", title="Third", changed=at(90))
        high = self.note(self.p, 20, "bbbb2222-0000", title="Twentieth", changed=at(90))
        first = self.note(self.p, 40, "cccc3333-0000", title="Fortieth", changed=at(60))
        gone = [early, ten, nine]
        notes = [first, high, low]
        lines = ["- %s archived" % e["id"] for e in gone] + [note_line(e, NOW) for e in notes]
        proc = self.pa(["changes"], NOW, sid=self.sess.sid, cwd=self.p.root)
        self.assertEqual(proc.returncode, 0)
        self.assertEqual(proc.stdout.decode().rstrip("\n").split("\n"), lines)
        block = self.prompt_block(self.sess, NOW)
        self.assertEqual(block, self.block_of(lines, block))
        self.check_prompt(block, [self.item(e, "notice") for e in gone] + [self.item(e) for e in notes])


class ReminderAndQuestion(Prompt):
    def test_d6_b_reminder_phrases(self):
        self.fixture()
        self.open_chain(self.sess)
        texts = ["please do handoff now", "Do handoff.", "use the plot armor handoff here", "/pa handoff",
                 "/pa handoff for the next chat"]
        for n, text in enumerate(texts):
            now = at(100 + n * 10)
            block = self.prompt_block(self.sess, now, text)
            self.assertEqual(block, CHANGES_HEAD + self.marker_of(block) + "\n\n" + REMINDER)
            self.check_prompt(block, [], now=now)

    def test_d6_b_no_reminder_without_the_phrase(self):
        self.fixture()
        self.open_chain(self.sess)
        for n, text in enumerate(["undo handoff", "redo handoffs", "what about /pa handoff", "handoff later"]):
            self.quiet(at(100 + n * 10), text)

    def test_d6_b_reminder_question_and_change_sections(self):
        self.fixture()
        self.open_chain(self.sess)
        q = self.question(self.p, 1, self.sess.sid, asked=at(60))
        new = self.add(self.p, 2, at(70), "Important news")
        block = self.prompt_block(self.sess, NOW, "do handoff")
        self.assertEqual(block, join(CHANGES_HEAD + self.marker_of(block), REMINDER, waiting_full(q, 1),
                                     change_line(new)))
        self.check_prompt(block, [self.q_item(q), self.item(new)], hashes=self.hashes([new], [q]))

    def test_d6_b_oldest_question_with_count(self):
        self.fixture()
        self.open_chain(self.sess)
        self.question(self.p, 1, self.sess.sid, asked=at(70), words="newer one")
        old = self.question(self.p, 2, None, asked=at(60), strict=1, words="older one")
        block = self.prompt_block(self.sess, NOW)
        self.assertEqual(block, CHANGES_HEAD + self.marker_of(block) + "\n\n" + waiting_full(old, 2))
        self.check_prompt(block, [self.q_item(old)])

    def test_d6_b_question_of_the_start_block_is_not_repeated(self):
        self.fixture()
        q = self.question(self.p, 1, self.sess.sid)
        self.assertIn(q["id"], self.open_chain(self.sess))
        self.quiet(NOW)

    def test_d6_b_question_is_shown_once(self):
        self.fixture()
        self.open_chain(self.sess)
        q = self.question(self.p, 1, self.sess.sid, asked=at(60))
        block = self.prompt_block(self.sess, NOW)
        self.assertIn(waiting_full(q, 1), block)
        self.quiet(at(300))


class OncePerCycle(Prompt):
    def test_d6_c_shown_once_until_the_hash_changes_or_a_new_cycle(self):
        self.fixture()
        self.open_chain(self.sess)
        e = self.add(self.p, 1, at(60), "Important news")
        block = self.prompt_block(self.sess, at(100))
        self.assertEqual(block, self.block_of([change_line(e)], block))
        self.check_prompt(block, [self.item(e)], now=at(100), hashes=self.hashes([e]))
        self.quiet(at(110))
        self.assertEqual(self.hook_lines("prompt")[-1].get("result"), "empty")
        self.change(e, at(120), chain=OTHER, priority="critical")
        block = self.prompt_block(self.sess, at(130))
        self.assertEqual(block, self.block_of([change_line(e)], block))
        self.check_prompt(block, [self.item(e)], now=at(130), hashes=self.hashes([e]))
        self.start_block(self.sess, at(140), "resume")
        self.quiet(at(150))
        f = self.add(self.p, 2, at(160), "Later news")
        block = self.prompt_block(self.sess, at(170))
        self.assertEqual(block, self.block_of([change_line(f)], block))
        self.check_prompt(block, [self.item(f)], now=at(170), cycle=2)


class Cap(Prompt):
    def forty(self):
        self.fixture()
        self.open_chain(self.sess)
        return [self.add(self.p, num, at(num - 50), ("item %d " % num + "x" * 100)[:100], why="w" * 20)
                for num in range(101, 141)]

    def expected(self, block, shown, rest):
        return self.block_of([change_line(e) for e in shown] + ["- %d more changes (pa changes)" % rest], block)

    def test_d6_d_lines_are_cut_from_the_end(self):
        entries = self.forty()
        block = self.prompt_block(self.sess, NOW)
        self.assertEqual(block, self.expected(block, entries[:12], 28))
        self.assertLessEqual(size(block), PROMPT_MAX)
        self.assertGreater(size(block), 1700)
        self.check_prompt(block, [self.item(e) for e in entries[:12]])
        self.assertEqual(len(self.deliveries()), 12)
        second = self.prompt_block(self.sess, at(300))
        self.assertEqual(second, self.expected(second, entries[12:24], 16))
        self.check_prompt(second, [self.item(e) for e in entries[12:24]], now=at(300))

    def test_d6_d_the_normal_line_counts_as_one_cut_line(self):
        self.fixture()
        self.open_chain(self.sess)
        entries = [self.add(self.p, num, at(num - 50), ("item %d " % num + "x" * 100)[:100], why="w" * 20)
                   for num in range(101, 115)]
        for num in (201, 202, 203):
            self.add(self.p, num, at(num - 100), priority="normal")
        block = self.prompt_block(self.sess, NOW)
        self.assertEqual(block, self.expected(block, entries[:12], 3))
        self.check_prompt(block, [self.item(e) for e in entries[:12]])

    def test_d6_f_changes_prints_all_forty_lines(self):
        entries = self.forty()
        self.prompt_block(self.sess, NOW)
        proc = self.pa(["changes"], at(300), sid=self.sess.sid, cwd=self.p.root)
        self.assertEqual(proc.returncode, 0)
        self.assertEqual(proc.stdout.decode().rstrip("\n").split("\n"), [change_line(e) for e in entries])


class Deferred(Prompt):
    def expected(self, block, crit, common):
        return join(header(self.p, 1, 1, 0, self.marker_of(block)), APPENDIX_E,
                    CRIT_HEAD + "\n" + crit_line(crit), ALL_HEAD + "\n" + common_line(common))

    def seeds(self):
        return (self.entry(self.p, 1, "Critical rule", priority="critical", why="w"),
                self.entry(None, 1, "Common decision", kind="decision"))

    def check_deferred(self, crit, common, now):
        block = self.prompt_block(self.sess, now, "do handoff")
        self.assertEqual(block, self.expected(block, crit, common))
        self.check_receipt(block, self.sess, now, [self.item(crit), self.item(common)], hook="start",
                           source="deferred", step=1, cycle=1, project=self.p.id, scope=[1, self.p.id])

    def test_d6_e_deferred_start_block(self):
        self.live()
        self.p = self.project("PA")
        crit, common = self.seeds()
        self.sess = self.session(self.p.root, entrypoint="claude-desktop", typed=False)
        self.silent(self.start(self.sess, T0))
        self.assertEqual(self.receipts(), [])
        self.assertEqual(self.hook_lines("session-start")[-1].get("result"), "deferred")
        self.check_deferred(crit, common, at(100))
        self.quiet(at(200))
        self.assertEqual([r["source"] for r in self.receipts()], ["deferred"])

    def test_d6_e_first_prompt_without_a_start_receipt(self):
        self.fixture()
        crit, common = self.seeds()
        self.check_deferred(crit, common, at(100))
        self.quiet(at(200))


class PaChanges(Prompt):
    def changes(self):
        proc = self.pa(["changes"], NOW, sid=self.sess.sid, cwd=self.p.root)
        self.assertEqual(proc.returncode, 0)
        return proc.stdout.decode()

    def state(self):
        return (self.receipts(), sorted(repr(d) for d in self.deliveries()), self.cycle(self.sess.sid))

    def test_d6_f_changes_before_and_after_delivery(self):
        lines, _, _ = self.mixed()
        before = self.state()
        self.assertEqual(self.changes().rstrip("\n").split("\n"), lines)
        self.assertEqual(self.state(), before)
        self.prompt_block(self.sess, NOW)
        before = self.state()
        self.assertEqual(self.changes().rstrip("\n").split("\n"), lines)
        self.assertEqual(self.state(), before)

    def test_d6_f_nothing_to_print(self):
        self.fixture()
        self.open_chain(self.sess)
        self.assertEqual(self.changes(), "")

    def test_d6_f_no_session_id(self):
        self.fixture()
        self.open_chain(self.sess)
        proc = self.pa(["changes"], NOW, cwd=self.p.root)
        self.assertEqual(proc.returncode, 2)
        self.assertIn(b"no_session", proc.stdout + proc.stderr)


class SilentPrompt(Prompt):
    def waiting_change(self):
        self.add(self.p, 1, at(60), "Critical news", priority="critical")

    def test_d6_g_capture_mode(self):
        self.fixture()
        self.open_chain(self.sess)
        self.waiting_change()
        self.set_mode("capture")
        self.quiet(NOW, "do handoff")
        self.assertEqual(self.hook_lines("prompt")[-1].get("result"), "empty")

    def test_d6_g_subagent_event(self):
        self.fixture()
        self.open_chain(self.sess)
        self.waiting_change()
        count = len(self.receipts())
        self.silent(self.prompt(self.sess, NOW, "do handoff", agent_id="agent-1", agent_type="general"))
        self.assertEqual(len(self.receipts()), count)
        self.assertEqual(self.hook_lines("prompt")[-1].get("result"), "subagent")

    def test_d6_g_not_interactive_session(self):
        self.live()
        self.p = self.project("PA")
        self.sess = self.session(self.p.root, entrypoint="sdk-cli")
        self.silent(self.start(self.sess, T0))
        self.waiting_change()
        self.quiet(NOW, "do handoff")
        self.assertEqual(self.receipts(), [])
        self.assertEqual(self.hook_lines("prompt")[-1].get("result"), "not_interactive")


if __name__ == "__main__":
    unittest.main()
