"""M1-G: the file field of md_line_missing (live mode)."""
import json
import os

import f4_helper as h


def folders(top):
    found = []
    for folder, names, _ in os.walk(top):
        names[:] = [n for n in names if n != ".git"]
        found += [os.path.relpath(os.path.join(folder, n), top) for n in names]
    return sorted(found)


class MdPathTest(h.Case):
    def check_mask(self, kind, folder):
        secret = h.SECRETS[kind]
        env = self.env(bootstrap=False)
        project = h.MdProject(env, folder)
        code, _, events = project.start()
        self.assertEqual(code, 0)
        rows = project.receipts()
        self.assertEqual(len(rows), 1)
        missing = h.of(events, "md_line_missing")
        self.assertEqual(sorted(e.get("entry_id") for e in missing), ["LH-D1", "LH-D2"])
        want = project.path.replace(secret, h.masked(kind))
        for event in missing:
            self.assertEqual(event.get("file"), want)
            self.assertEqual(event.get("project"), "LH")
            self.assertEqual(event.get("receipt"), rows[0][0])
        self.assert_no_leak(env, secret)
        code, _ = env.hook("prompt", project.root)
        self.assertEqual(code, 0)
        self.assert_no_leak(env, secret)

    def test_m1g_secret_folder_is_masked(self):
        for kind, secret in h.SECRETS.items():
            self.check_mask(kind, secret)

    def test_m1g_secret_middle_folder_is_masked(self):
        self.check_mask("github", "a/%s/b c" % h.SECRETS["github"])

    def test_m1g_file_is_read_at_true_path(self):
        secret = h.SECRETS["aws"]
        env = self.env(bootstrap=False)
        project = h.MdProject(env, secret, md=h.md_section(1))
        code, block, events = project.start()
        self.assertEqual(code, 0)
        missing = h.of(events, "md_line_missing")
        self.assertEqual([e.get("entry_id") for e in missing], ["LH-D2"])
        self.assertEqual(missing[0].get("file"), project.path.replace(secret, h.masked("aws")))
        self.assertIn(h.block_line(2), block.split("\n"))
        self.assertNotIn(h.ENTRIES[1][0], block)
        rows = project.receipts()
        self.assertEqual(len(rows), 1)
        self.assertEqual(json.loads(rows[0][1]), [2])
        items = json.loads(rows[0][2])
        self.assertEqual([i[0] for i in items], ["LH-D2"])
        self.assert_no_leak(env, secret)

    def test_m1g_folder_with_no_secret_stays(self):
        for folder in ("plain dir", "my-notes_1"):
            env = self.env(bootstrap=False)
            project = h.MdProject(env, folder)
            code, _, events = project.start()
            self.assertEqual(code, 0)
            missing = h.of(events, "md_line_missing")
            self.assertEqual([e.get("file") for e in missing], [project.path] * 2)

    def test_m1g_nothing_else_changes(self):
        blocks = []
        md = h.md_section(1)
        for folder in (h.SECRETS["slack"], "plain dir"):
            env = self.env(bootstrap=False)
            project = h.MdProject(env, folder, md=md)
            top = os.path.join(env.t, "roots")
            before = folders(top)
            code, block, _ = project.start()
            self.assertEqual(code, 0)
            self.assertEqual(folders(top), before)
            with open(project.path, "rb") as f:
                self.assertEqual(f.read(), md.encode("utf-8"))
            blocks.append(h.without_marker(block))
        self.assertEqual(blocks[0], blocks[1])
