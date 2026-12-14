"""Step 2: hook session-start, header, standing instructions, sections 4 and 5, receipts."""
import json
import os
import unittest

from s2_helper import (ALL_HEAD, APPENDIX_E, CRIT_HEAD, DAY, T0, Case, at, common_line, crit_line, header, join,
                       section, stamp)


class Blocks(Case):
    def test_d2_a_whole_block_order_marks_and_receipt(self):
        self.live()
        p = self.project("PA")
        la = self.project("LA")
        lb = self.project("LB")
        sess = self.session(p.root)
        self.open_chain(sess)
        self.chat_project(sess.sid, la, created=at(1))
        self.chat_project(sess.sid, lb, created=at(2))
        p5 = self.entry(p, 5, "Never push straight to main", priority="critical", why="reviews matter")
        p2 = self.entry(p, 2, "Keep the build green", priority="critical", kind="decision")
        p11 = self.entry(p, 11, "Sign every release tag", priority="critical", why="audit",
                         changed=at(-9 * DAY))
        c4 = self.entry(None, 4, "Ask before deleting data", priority="critical", why="no undo")
        a9 = self.entry(la, 1, "Linked alpha rule", priority="critical", why="alpha reason")
        b9 = self.entry(lb, 1, "Linked beta rule", priority="critical")
        old = self.entry(None, 7, "Prefer short commit subjects", changed=at(-5 * DAY), why="readability")
        tie_low = self.entry(None, 1, "Use tabs in makefiles", priority="normal", changed=at(-3 * DAY))
        tie_high = self.entry(None, 2, "Use spaces in yaml", priority="normal", changed=at(-3 * DAY),
                              trust="imported")
        said = self.entry(None, 3, "Tidy the scratch folder", kind="task", trust="claude", changed=at(-2 * DAY))
        tool = self.entry(None, 5, "Cache can go stale", kind="dead_end", trust="tool", changed=at(-DAY))
        code = self.entry(None, 6, "Lint step is slow", kind="dead_end", trust="code", changed=at(-60))
        block = self.start_block(sess, at(100), "resume")
        five = [code, tool, said, tie_high, tie_low, old]
        four = [p2, p5, p11, c4, b9, a9]
        expected = join(header(p, 6, 6, 0, self.marker_of(block)), APPENDIX_E,
                        section(CRIT_HEAD, [crit_line(e) for e in four]),
                        section(ALL_HEAD, [common_line(e) for e in five]))
        self.assertEqual(block, expected)
        self.check_receipt(block, sess, at(100), [self.item(e) for e in four + five], source="resume", cycle=2,
                           scope=[1, p.id, la.id, lb.id], project=p.id, hashes=self.hashes(four + five))

    def test_d2_a_empty_store(self):
        self.live()
        root = self.git_repo("proj-alpha")
        sess = self.session(root)
        block = self.start_block(sess, T0)
        rows = self.sql(self.common, "SELECT * FROM projects WHERE root=?", (root,))
        self.assertEqual(len(rows), 1)
        expected = ("[Plot Armor] proj-alpha (PA) · 0 critical · 0 active · 0 proposed · "
                    + self.marker_of(block) + "\n\n" + APPENDIX_E)
        self.assertEqual(block, expected)
        self.check_receipt(block, sess, T0, [], scope=[1, rows[0]["id"]], project=rows[0]["id"], cycle=1)

    def name_case(self, name, shown):
        self.live()
        p = self.project("PA", name=name)
        sess = self.session(p.root)
        block = self.start_block(sess, T0)
        self.assertEqual(block.split("\n")[0],
                         "[Plot Armor] %s (PA) · 0 critical · 0 active · 0 proposed · %s"
                         % (shown, self.marker_of(block)))

    def test_d2_a_long_name_is_cut(self):
        self.name_case("n" * 50, "n" * 37 + "…")

    def test_d2_a_long_multibyte_name_is_cut_on_a_character(self):
        self.name_case("é" * 30, "é" * 18 + "…")

    def test_d2_a_name_of_forty_bytes_is_not_cut(self):
        self.name_case("m" * 40, "m" * 40)

    def test_d2_a_critical_lines_have_no_mark(self):
        self.live()
        p = self.project("PA")
        sess = self.session(p.root)
        rows = [self.entry(p, n, "Critical note of trust %s" % trust, kind="dead_end", priority="critical",
                           trust=trust, why="seen once")
                for n, trust in enumerate(("claude", "tool", "code", "imported"), 1)]
        rows.append(self.entry(None, 1, "Common critical note", kind="dead_end", priority="critical",
                               trust="claude"))
        block = self.start_block(sess, T0)
        self.assertEqual(block, join(header(p, 5, 0, 0, self.marker_of(block)), APPENDIX_E,
                                     section(CRIT_HEAD, [crit_line(e) for e in rows])))
        self.check_receipt(block, sess, T0, [self.item(e) for e in rows], scope=[1, p.id], project=p.id)

    def test_d2_b_entries_that_never_show(self):
        self.live()
        p = self.project("PA")
        out = self.project("ZZ")
        sess = self.session(p.root)
        good = self.entry(p, 1, "Active critical rule", priority="critical", why="yes")
        shown = self.entry(None, 1, "Active common decision", kind="decision")
        num = 1
        for status, hold in (("archived", 0), ("rejected", 0), ("proposed", 0), ("proposed", 1)):
            for priority in ("critical", "important", "normal"):
                num += 1
                self.entry(None, num, status=status, hold=hold, priority=priority)
        for status, hold in (("archived", 0), ("rejected", 0), ("proposed", 0), ("proposed", 1)):
            num += 1
            self.entry(p, num, status=status, hold=hold, priority="critical")
        for status, hold in (("archived", 0), ("rejected", 0), ("proposed", 1)):
            num += 1
            self.entry(p, num, status=status, hold=hold, priority="normal")
        self.entry(out, 1, "Outside critical rule", priority="critical")
        self.entry(out, 2, "Outside proposed rule", priority="critical", status="proposed")
        block = self.start_block(sess, T0)
        # proposed: 6 common + 2 critical of the project + 1 held normal of the project
        expected = join(header(p, 1, 1, 9, self.marker_of(block)), APPENDIX_E,
                        section(CRIT_HEAD, [crit_line(good)]), section(ALL_HEAD, [common_line(shown)]))
        self.assertEqual(block, expected)
        self.check_receipt(block, sess, T0, [self.item(good), self.item(shown)], scope=[1, p.id], project=p.id)


class Silent(Case):
    def fixture(self, entrypoint="cli", typed=True, mode="live"):
        if mode == "live":
            self.live()
        p = self.project("PA")
        self.entry(p, 1, "Active critical rule", priority="critical")
        return self.session(p.root, entrypoint=entrypoint, typed=typed)

    def rows(self):
        return (len(self.receipts()), len(self.deliveries()))

    def results(self):
        return [r.get("result") for r in self.hook_lines("session-start")]

    def primed(self):
        sess = self.fixture()
        self.open_chain(sess)
        return sess

    def test_d2_c_distiller_guard(self):
        sess = self.primed()
        before = self.dump(self.common)
        self.silent(self.start(sess, at(10), "resume", distiller=True))
        self.assertEqual(self.dump(self.common), before)
        self.assertEqual(len(self.logs("distiller_guard_hit")), 1)

    def test_d2_c_stdin_not_json(self):
        sess = self.primed()
        before, rows = self.results(), self.rows()
        self.silent(self.start(sess, at(10), raw=b"this is not json"))
        self.assertEqual(self.results(), before + ["error"])
        self.assertEqual(self.rows(), rows)
        self.assertEqual(self.cycle(sess.sid), 1)

    def test_d2_c_stdin_without_session_id(self):
        sess = self.primed()
        before, rows = self.results(), self.rows()
        raw = json.dumps({"transcript_path": sess.transcript, "cwd": sess.cwd, "hook_event_name": "SessionStart",
                          "source": "startup"}).encode()
        self.silent(self.start(sess, at(10), raw=raw))
        self.assertEqual(self.results(), before + ["error"])
        self.assertEqual(self.rows(), rows)

    def test_d2_c_subagent_of_a_known_session(self):
        sess = self.primed()
        before, lines = self.dump(self.common), self.results()
        self.silent(self.start(sess, at(10), "resume", agent_id="agent-1", agent_type="general"))
        self.assertEqual(self.dump(self.common), before)
        self.assertEqual(self.results(), lines + ["subagent"])

    def test_d2_c_subagent_of_an_unknown_session(self):
        sess = self.fixture(entrypoint="sdk-cli")
        before = self.dump(self.common)
        self.silent(self.start(sess, at(10), agent_id="agent-1", agent_type="general"))
        self.assertEqual(self.dump(self.common), before)
        self.assertEqual(self.results(), ["subagent"])

    def session_state(self, sess):
        return self.sql(self.common, "SELECT interactive, last_hook_at FROM sessions WHERE sid=?", (sess.sid,))

    def quiet(self, sess, result, interactive):
        self.silent(self.start(sess, at(10)))
        self.assertEqual(self.session_state(sess), [{"interactive": interactive, "last_hook_at": stamp(at(10))}])
        self.assertEqual(self.results(), [result])
        self.assertEqual(self.rows(), (0, 0))
        self.assertEqual(self.cycle(sess.sid), 0)

    def test_d2_c_not_interactive(self):
        self.quiet(self.fixture(entrypoint="sdk-cli"), "not_interactive", 0)

    def test_d2_c_unknown_interactive_is_deferred(self):
        self.quiet(self.fixture(entrypoint="claude-desktop", typed=False), "deferred", None)

    def test_d2_c_capture_mode(self):
        sess = self.fixture(mode="capture")
        self.silent(self.start(sess, at(10)))
        self.assertEqual(self.results(), ["empty"])
        self.assertEqual(self.rows(), (0, 0))
        self.assertEqual(self.cycle(sess.sid), 0)


class Receipts(Case):
    def test_d2_d_each_start_block_has_its_receipt(self):
        self.live()
        p = self.project("PA")
        a = self.entry(p, 1, "Active critical rule", priority="critical", why="because")
        b = self.entry(None, 1, "Active common decision", kind="decision")
        sess = self.session(p.root)
        markers = []
        # S3 N9 (D11): clear starts a new chain, so this S2 loop no longer sends it.
        for n, source in enumerate(("startup", "resume", "compact"), 1):
            now = at(n * 10)
            block = self.start_block(sess, now, source)
            markers.append(self.marker_of(block))
            self.assertEqual(len(self.receipts()), n)
            self.assertEqual(len(self.deliveries()), 2 * n)
            self.check_receipt(block, sess, now, [self.item(a), self.item(b)], source=source, cycle=n,
                               scope=[1, p.id], project=p.id, hashes=self.hashes([a, b]))
            self.assertEqual(block.split("\n\n", 1)[1],
                             join(APPENDIX_E, section(CRIT_HEAD, [crit_line(a)]),
                                  section(ALL_HEAD, [common_line(b)])))
            row = self.sql(self.common, "SELECT last_hook_at FROM sessions WHERE sid=?", (sess.sid,))
            self.assertEqual(row[0]["last_hook_at"], stamp(now))
            line = self.hook_lines("session-start")[-1]
            self.assertEqual((line.get("result"), line.get("source")), ("printed", source))
        self.assertEqual(len(set(markers)), 3)
        self.assertEqual(len(self.hook_lines("session-start")), 3)


class LiveMachine(Case):
    def listing(self, roots):
        out = []
        for root in roots:
            for folder, dirs, files in os.walk(root):
                for name in [""] + dirs + files:
                    path = os.path.join(folder, name) if name else folder
                    st = os.lstat(path)
                    out.append((path, st.st_size, st.st_mode, st.st_mtime_ns))
        return sorted(set(out))

    def test_d2_e_hooks_write_nothing_outside_the_state_folder(self):
        self.live()
        p = self.project("PA")
        self.entry(p, 1, "Active critical rule", priority="critical")
        sess = self.session(p.root)
        quiet = self.session(p.root, entrypoint="sdk-cli")
        roots = [self.claude, self.userhome, p.root]
        before = self.listing(roots)
        self.start_block(sess, T0)
        self.silent(self.start(quiet, at(5)))
        self.assertEqual(self.listing(roots), before)


if __name__ == "__main__":
    unittest.main()
