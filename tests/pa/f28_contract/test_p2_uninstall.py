"""Step 2 of f28-guard-pins: pa uninstall pins its paths (P2-A to P2-H)."""
import glob
import json
import os
import shutil
import sqlite3
import unittest

from f28_helper import Case, LATER, old_settings, read, sha256, write


class Step2(Case):
    def refuse_each(self, fields_plain, fields_backup=None, **forged):
        self.forge(**forged)
        self.mismatch_both(fields_plain, fields_backup)

    # ---- P2-A ----------------------------------------------------------------
    def test_p2_forged_settings_path(self):
        self.install_fixture()
        outside = [
            self.outside_file("not-json.txt", b"this is not json\n"),
            self.outside_file("loose.json", b'{"hooks":{},   "keep": "these bytes"}'),
            self.outside_file("transcript.jsonl", b'{"type":"user"}\n', folder=os.path.join(self.claude, "projects", "x")),
        ]
        os.makedirs(self.stores, exist_ok=True)
        xdb = os.path.join(self.stores, "x.db")
        src = sqlite3.connect(self.common_db())
        dst = sqlite3.connect(xdb)
        try:
            src.backup(dst)
        finally:
            dst.close()
            src.close()
        outside.append(xdb)
        for path in outside:
            self.refuse_each(["settings"], settings=path, settings_sha256_after=sha256(read(path)))
        self.refuse_each(["settings"], settings=os.path.join(self.outside, "no-such.json"))
        self.forge(drop=("settings",))
        self.mismatch_both(["settings"])

    # ---- P2-B ----------------------------------------------------------------
    def test_p2_forged_command_file(self):
        self.install_fixture()
        victim = self.outside_file("other.md", b"a file of another tool\n")
        self.refuse_each(["command_file"], command_file=victim, command_sha256=sha256(read(victim)))
        self.assertTrue(os.path.exists(self.command))

    # ---- P2-C ----------------------------------------------------------------
    def test_p2_backup_must_be_a_regular_file_in_backups(self):
        self.install_fixture()
        sub = os.path.join(self.backups, "made-folder")
        os.makedirs(sub)
        in_sub = self.outside_file("inner.json", b'{"a":1}\n', folder=sub)
        pre = glob.glob(os.path.join(self.backups, "pre-import-*", "common.db"))
        self.assertTrue(pre)
        out_file = self.outside_file("evil.json", b'{"hooks":{}}\n')
        os.symlink(out_file, os.path.join(self.backups, "to-outside.json"))
        os.symlink(in_sub, os.path.join(self.backups, "to-sub.json"))
        os.makedirs(os.path.join(self.backups, "a-folder"))
        write(os.path.join(self.work, "rel.json"), b'{"b":2}\n')
        cases = [
            out_file,
            os.path.join(self.backups, "to-outside.json"),
            pre[0],
            in_sub,
            os.path.join(self.backups, "a-folder"),
            os.path.join(self.backups, "to-sub.json"),
            "rel.json",
            os.path.join(self.outside, "does-not-exist.json"),
        ]
        for backup in cases:
            self.forge(backup=backup)
            self.mismatch(["backup"], "uninstall", "--from-backup")

    # ---- P2-D ----------------------------------------------------------------
    def test_p2_backup_that_passes(self):
        self.install_fixture()
        # (2) a missing path directly in backups gives no_backup and changes nothing
        self.forge(backup=os.path.join(self.backups, "no-such.json"))
        before = self.snapshot()
        code, got = self.pj("uninstall", "--from-backup", now=LATER)
        self.assertEqual((code, got.get("status"), got.get("reason")), (1, "refused", "no_backup"))
        self.assertEqual(self.snapshot(), before)
        # (3) a null backup with a forged settings path refuses the mismatch
        victim = self.outside_file("victim.json", b'{"keep":1}\n')
        self.forge(backup=None, settings=victim)
        self.mismatch(["settings"], "uninstall", "--from-backup")
        # (1) a link to another regular file directly in backups restores that file
        real = self.installed["backup"]
        copy = os.path.join(self.backups, "copy-of-backup.json")
        shutil.copyfile(real, copy)
        link = os.path.join(self.backups, "link-to-copy.json")
        os.symlink(copy, link)
        self.forge(backup=link)
        code, got = self.pj("uninstall", "--from-backup", now=LATER)
        self.assertEqual((code, got.get("status"), got.get("from_backup")), (0, "applied", True))
        self.assertEqual(read(self.settings), read(copy))

    # ---- P2-E ----------------------------------------------------------------
    def test_p2_fields_are_sorted_and_joined(self):
        self.install_fixture()
        s = self.outside_file("s.json", b'{"s":1}\n')
        c = self.outside_file("c.md", b"c\n")
        b = self.outside_file("b.json", b'{"b":1}\n')
        self.forge(settings=s, command_file=c, backup=b)
        self.mismatch(["command_file", "settings"], "uninstall")
        self.mismatch(["backup", "command_file", "settings"], "uninstall", "--from-backup")

    # ---- P2-F ----------------------------------------------------------------
    def test_p2_order_of_checks(self):
        self.install_fixture()
        victim = self.outside_file("victim.json", b'{"keep":1}\n')
        self.forge(settings=victim, settings_sha256_after=sha256(read(victim)))
        for args in (("uninstall", "--purge"), ("uninstall", "--from-backup", "--remove-md")):
            before = self.snapshot()
            code, got = self.pj(*args, now=LATER)
            self.assertEqual((code, got), (1, {"status": "refused", "reason": "not_built"}))
            self.assertEqual(self.snapshot(), before)
        write(self.settings, self.after_bytes + b" ")
        self.mismatch(["settings"], "uninstall", "--from-backup")
        os.remove(self.record)
        code, got = self.pj("uninstall", now=LATER)
        self.assertEqual((code, got.get("status"), got.get("reason")), (1, "refused", "not_installed"))

    # ---- P2-G ----------------------------------------------------------------
    def test_p2_honest_plain_uninstall(self):
        self.install_fixture()
        victim = self.outside_file("victim.json", b'{"keep":1}\n')
        self.forge(settings=victim, settings_sha256_after=sha256(read(victim)))
        self.mismatch(["settings"], "uninstall")
        write(self.record, self.honest)
        code, got = self.pj("uninstall", now=LATER)
        self.assertEqual((code, got.get("status")), (0, "applied"))
        self.assertEqual(json.loads(read(self.settings)), old_settings())
        self.assertFalse(os.path.exists(self.command))
        self.assertFalse(os.path.exists(self.record))

    def test_p2_honest_from_backup(self):
        self.install_fixture()
        code, got = self.pj("uninstall", "--from-backup", now=LATER)
        self.assertEqual((code, got.get("status"), got.get("from_backup")), (0, "applied", True))
        self.assertEqual(read(self.settings), self.old_bytes)
        self.assertFalse(os.path.exists(self.record))

    # ---- P2-H ----------------------------------------------------------------
    def test_p2_settings_link_to_outside_file(self):
        self.install_fixture()
        victim = self.outside_file("victim.json", b'{"keep": "these bytes"}\n')
        os.remove(self.settings)
        os.symlink(victim, self.settings)
        self.forge(settings_sha256_after=sha256(read(victim)))
        self.mismatch_both(["settings"])
        self.assertEqual((os.readlink(self.settings), read(victim)), (victim, b'{"keep": "these bytes"}\n'))
        # (4) with a forged command_file too
        other = self.outside_file("other.md", b"another tool\n")
        self.forge(settings_sha256_after=sha256(read(victim)), command_file=other, command_sha256=sha256(read(other)))
        self.mismatch(["command_file", "settings"], "uninstall")
        # (6) a regular file in place of the link and the honest record: the uninstall works
        os.remove(self.settings)
        write(self.settings, self.after_bytes)
        write(self.record, self.honest)
        code, got = self.pj("uninstall", now=LATER)
        self.assertEqual((code, got.get("status")), (0, "applied"))

    def test_p2_settings_link_to_file_inside_claude(self):
        self.install_fixture()
        inner = os.path.join(self.claude, "other.json")
        write(inner, b'{"inner": true}\n')
        os.remove(self.settings)
        os.symlink(inner, self.settings)
        self.forge(settings_sha256_after=sha256(read(inner)))
        self.mismatch_both(["settings"])

    def test_p2_settings_link_to_missing_target(self):
        self.install_fixture()
        gone = os.path.join(self.outside, "gone.json")
        os.remove(self.settings)
        os.symlink(gone, self.settings)
        self.mismatch_both(["settings"])
        self.assertFalse(os.path.lexists(gone))

    def test_p2_settings_link_before_install(self):
        self.install_fixture(link_settings=True)
        self.watch.append(os.path.dirname(self.dot_settings))
        self.mismatch_both(["settings"])
        self.assertEqual(os.readlink(self.settings), self.dot_settings)
        self.assertEqual(read(self.dot_settings), self.after_bytes)

    def test_p2_commands_folder_link(self):
        self.install_fixture()
        victim = self.outside_file("pa.md", b"a command file of another tool\n", folder=os.path.join(self.outside, "cmds"))
        os.remove(self.command)
        os.rmdir(os.path.dirname(self.command))
        os.symlink(os.path.dirname(victim), os.path.dirname(self.command))
        self.forge(command_sha256=sha256(read(victim)))
        self.mismatch_both(["command_file"])
        self.assertEqual(read(victim), b"a command file of another tool\n")

    def test_p2_claude_home_link(self):
        self.install_fixture()
        real = os.path.join(self.t, "real-c")
        os.rename(self.claude, real)
        os.symlink(real, self.claude)
        self.watch.append(real)
        self.mismatch_both(["command_file", "settings"])
        # a link to an outside folder that holds a settings.json
        os.remove(self.claude)
        elsewhere = os.path.join(self.t, "elsewhere")
        victim = self.outside_file("settings.json", b'{"keep": 1}\n', folder=elsewhere)
        os.symlink(elsewhere, self.claude)
        self.watch.append(elsewhere)
        self.forge(settings_sha256_after=sha256(read(victim)))
        self.mismatch(["command_file", "settings"], "uninstall", "--from-backup")
        self.assertEqual(read(victim), b'{"keep": 1}\n')

    def test_p2_command_file_link(self):
        self.install_fixture()
        victim = self.outside_file("victim.md", b"outside command file\n")
        os.remove(self.command)
        os.symlink(victim, self.command)
        self.forge(command_sha256=sha256(read(victim)))
        self.mismatch_both(["command_file"])
        self.assertEqual((os.readlink(self.command), read(victim)), (victim, b"outside command file\n"))

    def test_p2_missing_commands_folder_is_absent(self):
        self.install_fixture()
        shutil.rmtree(os.path.dirname(self.command))
        code, got = self.pj("uninstall", now=LATER)
        self.assertEqual((code, got.get("status"), got.get("command_file")), (0, "applied", "absent"))


if __name__ == "__main__":
    unittest.main()
