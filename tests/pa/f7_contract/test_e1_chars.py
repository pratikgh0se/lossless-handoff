"""E1-B: every control char and every reserved string, in both blocks."""
from f7_helper import *

CHARS = [chr(c) for c in range(32)] + ["\x7f", "\u2028", "\u2029"]


def pairs():
    out = [("left%sright" % c, "left right") for c in CHARS]
    words = list(RESERVED_WORDS) + ["pa-r0123abcd"]
    for w in words:
        mixed = "".join(c.upper() if i % 2 else c for i, c in enumerate(w))
        if mixed in (w, w.upper()):
            mixed = w[:-1] + w[-1].upper()
        for form in sorted({w, w.upper(), mixed}):
            out.append(("before %s after" % form, "before [x] after"))
    keep = "é … · 日本 \U0001F600 a b"
    out += [("one\t\n\r \x01  \u2028two", "one two"),
            (" \t\n mid \x00\u2029 ", "mid"),
            ("a [plot\narmor] b", "a [x] b"),
            ("plot-armor:\tbegin", "plot-armor: begin"),
            ("PA-R0123ABCD", "[x]"),
            ("pa-r0123abc", "pa-r0123abc"),
            ("pa-r0123abcdef", "[x]ef"),
            ("<!-->", "[x]>"),
            ("<!---->", "[x][x]"),
            ("a [q:[Plot Armor] b", "a [x][x] b"),
            (keep, keep),
            (" edge ", " edge "),
            ("a  b  c", "a  b  c")]
    return out


class Chars(F7):
    def test_e1_b_every_value_in_both_blocks(self):
        lh = self.project("LH")
        sess = self.session(lh.root)
        self.start_block(sess, T0)
        values = pairs()
        for stored, want in values:
            self.assertEqual(D(stored), want)
        entries, lines, step = [], [], 25
        for batch, first in enumerate(range(0, len(values), step)):
            when = at(20 * batch + 10)
            group = [self.make_entry(lh, 101 + first + i, stored, changed=when, chain="other-chain")
                     for i, (stored, _) in enumerate(values[first:first + step])]
            self.bulk(group)
            block = self.prompt_block(sess, at(20 * batch + 20))
            want = ["- %s [rule, important] %s" % (e["id"], values[first + i][1]) for i, e in enumerate(group)]
            self.check_prompt(block, ["\n".join(want)])
            entries += group
        block = self.start_block(sess, at(1000), source="resume")
        lines = ["- %s [rule] %s" % (e["id"], want) for e, (_, want) in zip(entries, values)]
        self.check_start(block, lh, 0, len(entries), 0, [section(INDEX_HEAD, list(reversed(lines)))])
