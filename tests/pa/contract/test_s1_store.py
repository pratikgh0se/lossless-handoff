import json
import os
import unittest

from pa_helper import (COLUMNS, Case, NOW, execute, insert, mode_of, ms, query, shift)

LIST_KEYS = {"id", "kind", "text", "why", "priority", "status", "hold", "trust", "created_at"}


class Bootstrap(Case):
    def test_s1a_folders_have_mode_0700(self):
        self.boot()
        for sub in ("", "stores", "spool", "logs", "migrate", "tmp"):
            path = os.path.join(self.pa_home, sub)
            self.assertTrue(os.path.isdir(path))
            self.assertEqual(mode_of(path), 0o700)

    def test_s1a_config_has_every_key_and_default(self):
        self.boot()
        path = os.path.join(self.pa_home, "config.json")
        self.assertEqual(mode_of(path), 0o600)
        with open(path) as f:
            cfg = json.load(f)
        exact = {"mode": "capture", "distill_daily_cap": 100, "usage_alert_share": 0.02,
                 "meaning_search": True, "interactive_entrypoints": ["cli", "claude-desktop"],
                 "harness_scripted_owner": False, "export_vault": False, "export_common": False,
                 "weekly_limit_tokens": None}
        for k, v in exact.items():
            self.assertIn(k, cfg)
            self.assertEqual(cfg[k], v)
            self.assertIs(type(cfg[k]), type(v))
        for k in ("priority_pass_model", "status_compose", "gate2_checker"):
            self.assertIn(k, cfg)
        self.assertFalse(cfg["status_compose"])
        self.assertFalse(cfg["gate2_checker"])

    def test_s1a_common_file_mode_journal_and_version(self):
        self.boot()
        self.assertEqual(mode_of(self.common), 0o600)
        self.assertEqual(query(self.common, "PRAGMA journal_mode")[0]["journal_mode"], "wal")
        self.assertGreaterEqual(self.version(), 1)

    def test_s1a_common_file_has_all_tables_and_columns(self):
        self.boot()
        names = {r["name"] for r in query(self.common, "SELECT name FROM sqlite_master")}
        self.assertIn("entries_fts", names)
        for table, cols in COLUMNS.items():
            self.assertIn(table, names)
            got = {r["name"] for r in query(self.common, "PRAGMA table_info(%s)" % table)}
            self.assertEqual(got, set(cols.split()))

    def test_s1a_common_project_row_and_meta(self):
        self.boot()
        rows = query(self.common, "SELECT * FROM projects")
        self.assertEqual(len(rows), 1)
        for k, v in (("id", 1), ("root", ""), ("prefix", "ALL"), ("name", "all projects"),
                     ("project_key", "common")):
            self.assertEqual(rows[0][k], v)
        meta = {r["k"]: r["v"] for r in query(self.common, "SELECT * FROM meta")}
        self.assertEqual(meta.get("project_id"), "1")
        self.assertEqual(meta.get("prefix"), "ALL")
        self.assertEqual(meta.get("project_key"), "common")

    def test_s1a_existing_config_is_not_rewritten(self):
        self.boot()
        path = os.path.join(self.pa_home, "config.json")
        with open(path, "w") as f:
            f.write('{"mode":"capture","distill_daily_cap":7}\n')
        with open(path, "rb") as f:
            before = f.read()
        self.boot()
        with open(path, "rb") as f:
            self.assertEqual(f.read(), before)

    def test_s1a_missing_subfolder_is_recreated(self):
        self.boot()
        os.rmdir(os.path.join(self.pa_home, "tmp"))
        self.boot()
        self.assertTrue(os.path.isdir(os.path.join(self.pa_home, "tmp")))

    def test_s1a_no_project_file_from_reads(self):
        self.boot()
        self.assertEqual([os.path.basename(p) for p in self.store_files()], ["common.db"])

    def test_s1a_show_also_bootstraps(self):
        r = self.run_pa("show", "ALL-D9")
        self.assertEqual(r.rc, 2)
        self.assertTrue(os.path.exists(self.common))
        self.assertTrue(os.path.exists(os.path.join(self.pa_home, "config.json")))


class ListShow(Case):
    def seed(self):
        self.boot()
        self.entry("ALL", 1, "Keep commit subjects short", kind="rule", priority="important")
        self.entry("ALL", 2, "Ship the importer", kind="task", priority="normal")
        self.entry("ALL", 3, "Old retired choice", kind="decision", status="archived")
        self.entry("ALL", 4, "Pending idea about caching", kind="decision", status="proposed", hold=1)

    def ids(self, *args):
        r = self.ok("list", "--project", "ALL", "--json", *args)
        return sorted(x["id"] for x in r.json)

    def test_s1b_list_empty_json(self):
        r = self.ok("list", "--project", "ALL", "--json")
        self.assertEqual(r.json, [])

    def test_s1b_list_empty_text_has_no_entry_line(self):
        r = self.ok("list", "--project", "ALL")
        self.assertFalse([l for l in r.out.splitlines() if l.startswith("- ")])

    def test_s1b_list_shows_active_entries_only(self):
        self.seed()
        self.assertEqual(self.ids(), ["ALL-D1", "ALL-D2"])

    def test_s1b_list_json_row_keys_and_values(self):
        self.seed()
        rows = {x["id"]: x for x in self.ok("list", "--project", "ALL", "--json").json}
        row = rows["ALL-D1"]
        self.assertEqual(set(row), LIST_KEYS)
        self.assertEqual(row["kind"], "rule")
        self.assertEqual(row["text"], "Keep commit subjects short")
        self.assertEqual(row["why"], "seeded reason")
        self.assertEqual(row["priority"], "important")
        self.assertEqual(row["status"], "active")
        self.assertEqual(row["hold"], 0)
        self.assertEqual(row["trust"], "owner")
        self.assertEqual(row["created_at"], ms(shift(-3600)))

    def test_s1b_list_text_line_form(self):
        self.seed()
        lines = self.ok("list", "--project", "ALL").out.splitlines()
        entry = [l for l in lines if l.startswith("- ")]
        self.assertEqual(len(entry), 2)
        self.assertTrue(any(l.startswith("- ALL-D1 [rule] Keep commit subjects short") for l in entry))
        self.assertTrue(any(l.startswith("- ALL-D2 [task] Ship the importer") for l in entry))

    def test_s1b_list_text_cuts_long_text(self):
        self.boot()
        text = "".join("seg%03d " % i for i in range(30)).strip()
        self.entry("ALL", 1, text)
        lines = [l for l in self.ok("list", "--project", "ALL").out.splitlines() if l.startswith("- ")]
        self.assertEqual(len(lines), 1)
        self.assertTrue(lines[0].startswith("- ALL-D1 [rule] " + text[:90]))
        self.assertNotIn(text[:101], lines[0])

    def test_s1b_list_status_filter(self):
        self.seed()
        self.assertEqual(self.ids("--status", "archived"), ["ALL-D3"])
        self.assertEqual(self.ids("--status", "proposed"), ["ALL-D4"])

    def test_s1b_list_kind_filter(self):
        self.seed()
        self.assertEqual(self.ids("--kind", "task"), ["ALL-D2"])

    def test_s1b_list_priority_filter(self):
        self.seed()
        self.assertEqual(self.ids("--priority", "important"), ["ALL-D1"])

    def test_s1b_list_limit_and_default_limit(self):
        self.boot()
        for i in range(1, 56):
            self.entry("ALL", i, "Seeded item number %d" % i)
        self.assertEqual(len(self.ids("--limit", "3")), 3)
        self.assertEqual(len(self.ids()), 50)

    def test_s1b_show_json_object(self):
        self.seed()
        stamp = ms(shift(-100))
        insert(self.common, "sources", entry_id="ALL-D1", quote="keep subjects short",
               source_id="prompt:abc", source_kind="typed", verified=1, created_at=stamp)
        insert(self.common, "links", from_id="ALL-D1", to_id="ALL-D2", type="depends_on",
               created_at=stamp, source="seed")
        insert(self.common, "links", from_id="ALL-D4", to_id="ALL-D1", type="depends_on",
               created_at=stamp, source="seed")
        insert(self.common, "conflicts", id="C1", new_id="ALL-D4", old_id="ALL-D1",
               type="contradiction", score=0.5, reason="polarity", status="open", opened_at=stamp)
        row = query(self.common, "SELECT * FROM entries WHERE id='ALL-D1'")[0]
        got = self.ok("show", "ALL-D1", "--json").json
        for k, v in row.items():
            self.assertIn(k, got)
            self.assertEqual(got[k], v)
        self.assertEqual(got["file"], "ALL")
        self.assertIsNone(got["resolved_to"])
        self.assertEqual(len(got["sources"]), 1)
        src = got["sources"][0]
        self.assertEqual(src["quote"], "keep subjects short")
        self.assertEqual(src["source_id"], "prompt:abc")
        self.assertEqual(src["source_kind"], "typed")
        self.assertEqual(bool(src["verified"]), True)
        self.assertEqual(sorted((l["from_id"], l["to_id"], l["type"]) for l in got["links"]),
                         [("ALL-D1", "ALL-D2", "depends_on"), ("ALL-D4", "ALL-D1", "depends_on")])
        self.assertEqual(len(got["conflicts"]), 1)
        c = got["conflicts"][0]
        for k, v in (("id", "C1"), ("new_id", "ALL-D4"), ("old_id", "ALL-D1"),
                     ("type", "contradiction"), ("status", "open")):
            self.assertEqual(c[k], v)

    def test_s1b_show_entry_with_nothing_linked(self):
        self.seed()
        got = self.ok("show", "ALL-D2", "--json").json
        self.assertEqual(got["id"], "ALL-D2")
        self.assertEqual(got["sources"], [])
        self.assertEqual(got["links"], [])
        self.assertEqual(got["conflicts"], [])
        self.assertIsNone(got["resolved_to"])

    def test_s1b_show_unknown_id(self):
        self.seed()
        r = self.run_pa("show", "ALL-D9")
        self.assertEqual(r.rc, 2)
        self.assertIn("unknown_id", r.both)

    def test_s1b_unknown_subcommand(self):
        self.assertEqual(self.run_pa("frobnicate").rc, 2)

    def test_s1b_no_subcommand(self):
        self.assertEqual(self.run_pa().rc, 2)

    def test_s1b_list_without_context(self):
        r = self.run_pa("list")
        self.assertEqual(r.rc, 2)
        self.assertIn("no_project", r.both)


class FileRules(Case):
    def test_s1c_wrong_mode_is_fixed_and_logged(self):
        self.boot()
        os.chmod(self.common, 0o644)
        self.boot()
        self.assertEqual(mode_of(self.common), 0o600)
        self.assertTrue(self.events("mode_fixed"))

    def counts(self):
        return {t: query(self.common, "SELECT count(*) AS n FROM %s" % t)[0]["n"]
                for t in ("entries", "projects", "meta", "sources")}

    def test_s1c_newer_schema_blocks_list_and_show(self):
        self.boot()
        self.entry("ALL", 1, "A seeded line")
        higher = self.version() + 3
        execute(self.common, "PRAGMA user_version=%d" % higher)
        before = self.counts()
        self.assertEqual(self.run_pa("list", "--project", "ALL").rc, 3)
        self.assertEqual(self.run_pa("show", "ALL-D1").rc, 3)
        self.assertEqual(self.version(), higher)
        self.assertEqual(self.counts(), before)

    def make_event(self, now=NOW):
        os.chmod(self.common, 0o644)
        self.ok("list", "--project", "ALL", now=now)

    def test_s1d_log_line_shape_and_time(self):
        self.boot()
        later = shift(500)
        self.make_event(now=later)
        lines = self.events("mode_fixed")
        self.assertTrue(lines)
        for line in self.events():
            for k in ("ts", "v", "ev", "sid", "chain", "project"):
                self.assertIn(k, line)
        self.assertEqual(lines[-1]["ts"], ms(later))
        self.assertEqual(mode_of(self.log_path()), 0o600)

    def fill_log(self, size):
        path = self.log_path()
        head = b'{"ts":"x","v":1,"ev":"filler","sid":"","chain":"","project":"","pad":"'
        tail = b'"}\n'
        data = head + b"a" * (size - len(head) - len(tail)) + tail
        with open(path, "wb") as f:
            f.write(data)
        os.chmod(path, 0o600)
        return data

    def read(self, path):
        with open(path, "rb") as f:
            return f.read()

    def test_s1d_rotation_moves_every_file_up(self):
        self.boot()
        path = self.log_path()
        old = {}
        for i in range(1, 6):
            old[i] = ("old-%d\n" % i).encode()
            with open("%s.%d" % (path, i), "wb") as f:
                f.write(old[i])
            os.chmod("%s.%d" % (path, i), 0o600)
        big = self.fill_log(10000001)
        self.make_event()
        self.assertTrue(self.read(path + ".1") == big)
        for i in range(2, 6):
            self.assertEqual(self.read("%s.%d" % (path, i)), old[i - 1])
        self.assertFalse(os.path.exists(path + ".6"))
        self.assertLess(os.path.getsize(path), 100000)
        self.assertTrue(self.events("mode_fixed"))
        self.assertEqual(mode_of(path), 0o600)

    def test_s1d_rotation_at_exact_limit(self):
        self.boot()
        big = self.fill_log(10000000)
        self.make_event()
        self.assertTrue(os.path.exists(self.log_path() + ".1"))
        self.assertTrue(self.read(self.log_path() + ".1") == big)

    def test_s1d_no_rotation_below_limit(self):
        self.boot()
        big = self.fill_log(9999999)
        self.make_event()
        self.assertFalse(os.path.exists(self.log_path() + ".1"))
        data = self.read(self.log_path())
        self.assertTrue(data.startswith(big))
        self.assertGreater(len(data), len(big))

    def test_s1e_no_write_outside_pa_home(self):
        for d in (self.claude, self.home, self.work):
            with open(os.path.join(d, "keep.txt"), "w") as f:
                f.write("keep")
        before = self.listing(self.claude, self.home, self.work)
        self.boot()
        self.entry("ALL", 1, "A seeded line")
        self.ok("show", "ALL-D1", "--json")
        self.ok("list", "--project", "ALL")
        self.assertEqual(self.listing(self.claude, self.home, self.work), before)


if __name__ == "__main__":
    unittest.main()
