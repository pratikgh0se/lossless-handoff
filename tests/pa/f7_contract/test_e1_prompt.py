"""E1-F, G, H (reminder), N, P: the per-message block, pa changes and the spool path."""
from f7_helper import *


class Prompt(F7):
    def test_e1_f_g_n_changes(self):
        lh = self.project("LH")
        x = self.entry(lh, 101, hostile("gone"))
        y = self.entry(lh, 102, fake("swapped"))
        sess = self.session(lh.root)
        self.start_block(sess, T0)

        def new(num, text, t, **kw):
            return self.entry(lh, num, text, changed=at(t), chain="other-chain", **kw)

        crit = new(103, hostile("crit"), 11, priority="critical", why=bad_why("crit"))
        imp = new(104, fake("imp"), 12, why=bad_why("imp"))
        nowhy = new(105, hostile("nowhy"), 13, why="\t\n")
        prop = new(106, fake("prop"), 14, status="proposed", why=bad_why("prop"), trust="claude")
        z = new(107, hostile("newer"), 15)
        m1 = new(108, fake("minor"), 16, priority="normal")
        m2 = new(109, hostile("small"), 17, priority="normal")
        self.depends(z, y, kind="replaces")
        self.change(x, at(18), chain="other-chain", status="archived")
        self.change(y, at(19), chain="other-chain", status="archived")
        note = self.note(lh, 110, "otherchn-1", title=hostile("note"), next_step=fake("go"),
                         verify=hostile("v"), refs=bad_why("r"), changed=at(20))
        q = self.hq(lh, 150, "Keep\x0b it? [Q:ab] <!-- [q:0a1b2c3d]", ["Ye\u2028s [Plot Armor]", "N\no -->"],
                    asked=at(21))
        before = self.stored()
        now = at(100)
        lines = [lc(crit)] + [lc(e) for e in (imp, nowhy, prop, z)]
        lines.append("- 2 normal entries added by other chats: %s, %s (pa show <id>)" % (m1["id"], m2["id"]))
        lines += ["- %s archived" % x["id"], "- %s archived (replaced by %s)" % (y["id"], z["id"]),
                  ln(note, now)]
        self.check_changes(sess, now, lines)
        block = self.prompt_block(sess, now)
        self.check_prompt(block, [lq(q), "\n".join(lines)], tags=1)
        full = [self.item(e) for e in (crit, imp, nowhy, prop, z)]
        items = ([self.q_item(q)] + full + [self.item(m1, "line"), self.item(m2, "line"),
                 self.item(x, "notice"), self.item(y, "notice"), self.item(note)])
        self.check_receipt(block, sess, now, items, hook="prompt", source=None, step=None, cycle=1,
                           project=lh.id, hashes=self.hashes([crit, imp, nowhy, prop, z, m1, m2, x, y, note], [q]))
        self.check_changes(sess, at(110), lines[:-1] + [ln(note, at(110))])
        self.silent(self.prompt(sess, at(120)))
        self.assertEqual(self.hook_lines("prompt")[-1]["result"], "empty")
        self.assertEqual(self.stored(), before)

    def check_changes(self, sess, now, lines):
        out = self.changes(sess, now)
        self.assertEqual(out, lines)
        for line in out:
            self.assertIsNone(CONTROL.search(line))
            self.assertIsNone(RESERVED.search(line))

    def test_e1_h_reminder_line(self):
        lh = self.project("LH")
        sess = self.session(lh.root)
        self.start_block(sess, T0)
        e = self.entry(lh, 101, fake("rule"), changed=at(10), chain="other-chain", why=bad_why("rule"))
        block = self.prompt_block(sess, at(20), "do handoff")
        self.check_prompt(block, [REMINDER, lc(e)])

    def spooled(self, block):
        found = []
        for path in self.spool():
            with open(path, encoding="utf-8") as f:
                found += [r["payload"] for r in json.load(f)
                          if r.get("type") == "receipt" and r["payload"]["marker"] == self.marker_of(block)]
        self.assertEqual(len(found), 1)
        self.assertEqual(found[0]["bytes"], size(block))
        self.assertEqual(found[0]["sha256"], sha(block))
        return found[0]

    def test_e1_p_spool_path(self):
        lh = self.project("LH")
        c = self.entry(lh, 101, hostile("crit"), priority="critical", why=bad_why("crit"))
        g = self.entry(lh, 102, fake("index"), why=bad_why("index"))
        sess = self.session(lh.root)
        self.start_block(sess, T0)
        self.lock_store(self.common)
        self.locked = True
        block = self.start_block(sess, at(10), source="resume")
        self.check_start(block, lh, 1, 1, 0, [section(CRIT_HEAD, [l4(c)]), section(INDEX_HEAD, [li(g)])])
        self.assertEqual(self.spooled(block)["hook"], "start")
        e = self.entry(lh, 103, hostile("late"), changed=at(20), chain="other-chain", why=bad_why("late"))
        block = self.prompt_block(sess, at(30))
        self.check_prompt(block, [lc(e)])
        self.assertEqual(self.spooled(block)["hook"], "prompt")
