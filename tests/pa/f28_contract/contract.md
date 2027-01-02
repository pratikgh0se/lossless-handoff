# Contract: pinned uninstall paths, bound migrate prefixes, a one-shot migrate latch and held imported rows (`pa` binary, queue item f28)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has three parts. Part 1 fixes the scope, the rulings, the test harness and the clauses of this work. Part 2 is an extract, word for word, of the rules of the S4 contract (P1 to P15, P19 to P25) and of the approved low-level design (LLD) of Plot Armor that these clauses use. Part 3 is the text of the helper module of the visible example tests and of the three visible example tests of this work. The test author may copy them.

If Part 1 and Part 2 disagree, Part 1 wins. Part 1 changes these rules of Part 2 and no other rule: P7 (two new checks), P12 (the `status` of an imported rule or decision), P14 (a second accepted run), P15 (`rules_total`), P25 (one new check), and LLD 12.3 "status active". The released test of the old P12 rule is updated with this work (section 4, "Released tests"). If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Product and scope

`pa` is the binary of stage S4 (`CGO_ENABLED=0 go build ./cmd/pa`) with the fixes f9, f10 and f19. The commands of this work are `pa uninstall [--from-backup]`, `pa migrate run --plan <sha> [--from <folder>]` and `pa migrate status`. The tests also use `pa migrate plan`, `pa install --capture`, `pa list`, `pa hook session-start` and `pa hook prompt` as fixtures.

**Why.** Security audit run-8 left 4 leads with one cause: `pa uninstall` and `pa migrate run` trust files that the model of a chat can write (`PA_HOME/install.json`, `PA_HOME/migrate/plan.json`, a ledger file), and the pre-tool guard does not deny these commands. The owner chose option B'+E (decision D191, 2026-12-17): "Pin exact paths in pa uninstall and migrate run, a one-shot migrate latch, imported rows held as proposed." This owner decision is the top rule of this contract. Where it disagrees with the LLD text, it wins (ruling F28-H1).

**Terms.**

- The **record** is the file `PA_HOME/install.json` that `pa install --capture` writes (P20 step 6).
- A **forged** record or plan is a file that a test wrote or changed by hand after `pa` wrote it. A forged `plan.json` is always used with the SHA-256 of its new bytes as the `--plan` value, so the check `plan_stale` (a) passes.
- The **computed paths** of `pa uninstall` are `<C>/settings.json` and `<C>/commands/pa.md`, where C is the absolute form of `PA_CLAUDE_HOME` (the same value that `pa install --capture` writes into the record with the same environment), and the folder `PA_HOME/backups`.
- The **root of a ledger** is the text after `# Project decisions: ` in the first such header line of the ledger file, as the run reads the file (P11). It is not the `root` field of `plan.json`.
- The **registered prefix** of a root is the `prefix` of the row of `projects` (common file) whose `root` is that root. A root with no such row is a **new root**.
- The **latch** is the row of the table `meta` of the common file (`stores/common.db`) with `k` = `migrate_done` (ruling F28-M3).
- A **held** row is an `entries` row with `origin` `migration`, `status` `proposed`, `hold` 0 and `imported_unverified` 1.

**The faults, measured on the binary before this work** (branch `zenkai/f28-guard-pins` at commit 690ae55, 2026-12-18; `.zenkai/f28-guard-pins/evidence/example-red.txt`):

| Forged input | The binary before this work | After this work |
|---|---|---|
| Record with `settings` = a file outside `PA_CLAUDE_HOME` and `settings_sha256_after` = the SHA-256 of that file; `pa uninstall --from-backup` | exits 0, `applied`: writes the backup bytes over that file | refuses `install_record_mismatch`; no file changes |
| Record with `settings` = another JSON file; `pa uninstall` | exits 0, `applied`: rewrites that file in canonical form | refuses `install_record_mismatch` |
| Record with `command_file` = another file and `command_sha256` = its SHA-256; `pa uninstall` | exits 0: deletes that file | refuses `install_record_mismatch` |
| Record with `backup` = a link in `backups/` to a file outside it; `pa uninstall --from-backup` | exits 0: writes the outside bytes into `settings.json` | refuses `install_record_mismatch` |
| An honest record; `<C>/settings.json` replaced by a link to another file, and `settings_sha256_after` = the SHA-256 of that file; `pa uninstall --from-backup` | exits 0, `applied`: writes the backup bytes over the file that the link names | refuses `install_record_mismatch`; the link and that file stay |
| An honest record; the folder `<C>/commands` replaced by a link to another folder with a `pa.md`, and `command_sha256` = the SHA-256 of that file; `pa uninstall` | exits 0, `applied`: deletes that `pa.md` | refuses `install_record_mismatch`; the link and that file stay |
| `plan.json` with the prefix of a ledger changed from the registered prefix `KP` to `ZZ`; the store of `KP` has an entry | exits 0, `applied`: gets past `already_imported` and imports `KP-D2` into that store | refuses `plan_prefix_mismatch`; writes nothing |
| After one finished run: a run with a ledger of a new root from another `--from` folder | exits 0, `applied`: a second import | refuses `migrate_done`; writes nothing |
| A ledger line `- D1 [2026-11-01] [rule] …` | the row is `active`; the start block of a later chat shows it as an active rule with no mark | the row is `proposed` (held); the start block shows it with ` (proposed)` |

In a trial of the three visible examples (13 tests), 12 tests failed on that binary; the thirteenth (`test_p1_status_counts_a_held_rule`) guards a number that must not change. All 13 passed on a prototype of this contract.

**Not in this work, and never tested:** the guard (`pa hook pre-tool`) and which commands it denies (queue item f20); a Touch ID confirmation (deferred, D191); a relative-path write to a store file (f20); `pa migrate review`, `pa migrate fable-pass`, `pa migrate rollback`, `pa install --switch`, `pa uninstall --purge` and `--remove-md`, which stay `not_built` (P4); two included ledgers with one root and the half import that `already_imported` then blocks (audit lead 2; out of scope by ruling of the coordinator, queued as its own item); every item of section 5.

## 2. Rulings (they add to Part 2)

### 2.1 Common

**F28-R1. The three refusals (P1 style).** Each prints exactly one JSON object on stdout and exits 1:

| Reason | Object | Command |
|---|---|---|
| `install_record_mismatch` | `{"status":"refused","reason":"install_record_mismatch","fields":[…]}` | `pa uninstall`, `pa uninstall --from-backup` |
| `plan_prefix_mismatch` | `{"status":"refused","reason":"plan_prefix_mismatch","prefixes":[…]}` | `pa migrate run` |
| `migrate_done` | `{"status":"refused","reason":"migrate_done"}` | `pa migrate run` |

`fields` is the sorted list, with no repeat, of the names of the record fields that fail F28-U1, F28-U2 or F28-U6: of `backup`, `command_file`, `settings`. `prefixes` is the sorted list, with no repeat, of the registered prefixes (the values of the store, not the values of the plan) of the roots whose plan prefix differs (F28-M1). No object holds a path or a prefix that only the forged file names. No other key is present. stderr is not part of the contract.

**F28-R2. A refusal writes nothing.** A run that ends with one of the three refusals changes no file and no folder under T other than `PA_HOME/logs/events.jsonl` and SQLite side files (`-wal`, `-shm`) of the stores: no store row, no file under `PA_CLAUDE_HOME`, no file under `PA_HOME/backups` or `PA_HOME/migrate`, not the record, not the file that a forged field names. It starts no program other than `$PA_CLAUDE_BIN --version` and `git`. It writes no `uninstall` and no `migrate` log line (as the refusals of P7 and P25 do today).

### 2.2 Step 1: imported rows

**F28-H1. An imported rule or decision is held (D191; it replaces "status active" of LLD 12.3 and of P12).** For a ledger line of form `act` or `nowhy` whose kind is `rule` or `decision` (a line with no tag is kind `decision`), `pa migrate run` writes `status` = `proposed`. Every other column is as P12 says: `status_source` NULL, `hold` 0, `priority` `important`, `trust` `imported`, `origin` `migration`, `imported_unverified` 1, `rev` 1, and `content_hash` = SHA-256 hex of `kind|text|why|priority|status|hold|rev` with `status` = `proposed`. A line of kind `task` stays `active` with priority `normal`. A `sup` or `res` line stays `archived`. The `sources`, `links`, `import_map`, `import_lines` and `entries_fts` rows, the counts of P9 and P10 and the log lines are as before. The run creates no `questions` row.

`hold` is 0 and not 1 because the design of this work says that the start block shows a held row with the proposed mark (LLD 3.1: a proposed entry with `hold` 0 is delivered, marked "(proposed)"; with `hold` 1 it is not delivered until the owner answers its question, and no S4 command creates that question).

**F28-H2. Invariant I4.** A held row is not active, so I4 does not apply to it. After the review activates it (F28-H5) the row keeps `imported_unverified` = 1, which is the exemption of I4.

**F28-H3. `pa migrate status` and the switch condition (LLD 12.4, 15.2).** The switch condition is about "every imported rule", so a held rule counts in it exactly as an active imported rule did. In P15, `rules_total` = the `entries` rows with `origin` = `migration`, `kind` = `rule` and `status` `active` or `proposed`, over all project files. `rules_reviewed` and `active_projects_unreviewed` are defined on the same rows as before. So the numbers that `pa migrate status` prints after an import are the same as before this work: a held rule with no answered `review` question keeps its active project in `active_projects_unreviewed`, and this is what `pa install --switch` will refuse on with `unreviewed_rules` (not built, P4). `switch_ready` stays false in S4.

**F28-H4. Delivery.** A held row is delivered as every proposed entry with `hold` 0 is: the start block counts it in ` · {p} proposed` of its title and not in ` · {a} active`, and its index line ends with ` (proposed)`. No delivery rule changes in this work; only the `status` of the row changes.

**F28-H5. The review answer and the delta import (rules for later stages; not built and not tested here).** `pa migrate review` (12.4 step 1) asks its `review` question for a held rule. The answer `Critical`, `Important` or `Normal` is the edge proposed → active of LLD 3.1 with the answered priority; the answer is the `status_source`; `imported_unverified` stays 1 (12.4: "A review answer does not clear `imported_unverified`"). The answer `End` archives the row. The delta import of `pa install --switch` (15.2 step 5) follows F28-H1: a new or changed ledger line of kind rule or decision is written as a held row, and "a new active rule of an active project makes the switch stop again" reads "a new held rule". The LLD text of 12.3 and 15.2 is updated with queue item f32.

### 2.3 Step 2: `pa uninstall`

**F28-U1. The settings path and the command file path are computed, and the record is only compared (D191 B').** After the `not_installed` check, `pa uninstall` (both forms) computes `<C>/settings.json` and `<C>/commands/pa.md` from its own environment. The record field `settings` must be equal, as a string, to the first, and `command_file` to the second. A field that is missing, not a string, or different is a mismatch (`settings`, `command_file` in `fields`). The run then reads, writes and removes only the computed paths. The compare is on the path string; what the run does when the computed `settings.json` is a link is F28-U6.

**F28-U2. The backup must be a regular file directly in `PA_HOME/backups` (`--from-backup` only).** With `--from-backup` and a record whose `backup` is a string B, B passes only in these two cases:

1. B is an absolute path, B with every link resolved (the Go call `filepath.EvalSymlinks`) names a regular file, and the folder of that resolved file is equal to `PA_HOME/backups` with its links resolved. So a link in `backups/` to another regular file directly in `backups/` passes, and the run restores the bytes of that file.
2. B is an absolute path that does not exist, and the folder part of B (after `filepath.Clean`) is equal, as a string, to `PA_HOME/backups`. This B then gives `no_backup` (P25), as before.

Every other B is a mismatch (`backup` in `fields`): a file or a link that resolves outside `PA_HOME/backups` (also when the link itself lies in `backups/`); a file in a subfolder of `backups/` (for example `backups/pre-import-<ts>/common.db`); a folder; a path that is not absolute; a missing path whose folder is not `PA_HOME/backups`. A `backup` that is `null` is no mismatch: it gives `no_backup` as before. The plain form does not read the backup and does not check `backup`.

**F28-U3. Order of the checks of `pa uninstall`.** `not_built` (P4, before every other check, also with a forged record); usage error; `not_installed`; `install_record_mismatch` (F28-U1 and F28-U6, and with `--from-backup` F28-U2; one refusal names every failing field); then, for `--from-backup`, `no_backup`; then `settings_changed`. So a record with a forged `settings` and a `backup` of `null` refuses `install_record_mismatch` with `--from-backup`, and a forged record never reaches `settings_changed`.

**F28-U4. What stays trusted, and why.** The record fields `pa`, `added`, `created`, `settings_sha256_after` and `command_sha256` are used as before this work (P25). They decide only what happens to the two files at the computed paths, and only when none of the four paths of F28-U6 is a link: then the run writes `settings.json` and removes `pa.md` in the real folders C and `<C>/commands` and nowhere else. The guard does not protect these two files from the model. This work does not check these fields.

**F28-U5. An honest record works as before.** For a record that `pa install --capture` wrote in the same environment, with a `settings.json` that is not a link, and for every case of the released step 6 tests (C6-A to C6-G), the output, the exit code and every file are as P25 says.

**F28-U6. A link at one of the four computed paths is refused (owner decision D24, option "Refuse any link", and its extension D33).** `pa uninstall` (both forms) looks at each of these four paths itself, without following a link (the Go call `os.Lstat`, not `os.Stat`): the folder C, the folder `<C>/commands`, the file `<C>/settings.json` and the file `<C>/commands/pa.md`. If one of them is a link, whatever its target (a file or a folder outside C or inside C, a missing target), the run refuses `install_record_mismatch`, also when every path of the record is equal to its computed path. The fields: a link at C gives `command_file` and `settings`; a link at `<C>/settings.json` gives `settings`; a link at `<C>/commands` or at `<C>/commands/pa.md` gives `command_file`. These names join the one sorted `fields` list of F28-R1, with no repeat, at the same place in the order of F28-U3 (after `not_installed`, before `no_backup` and `settings_changed`). The refusal changes no file: each link stays a link with its target text, and what it names keeps its bytes. A path that does not exist is not a link: a missing `<C>/commands` or a missing `pa.md` gives `"command_file":"absent"` as before, and a missing `settings.json` is handled as before (P25). **The folders above C are not checked:** a link in a folder name above C (on macOS every temp folder lies under the link `/var`) is no mismatch. Why: the model can replace `settings.json`, `pa.md`, the folder `commands` or C itself by a link and forge `settings_sha256_after` or `command_sha256`; the run of before this work then writes or deletes through the link. `pa install --capture` through a linked `settings.json` stays as released (P20 step 3; S4 clause C5-G (3)): this ruling changes `pa uninstall` only. So after an install through a link, the owner puts a regular file in place of the link before the uninstall.

### 2.4 Step 3: `pa migrate run`

**F28-M1. The prefix binding (D191 B').** A new check `plan_prefix_mismatch` runs after `plan_stale` and before `already_imported` (P7). For each ledger of the plan with `included` true, the run reads the root of the ledger from the ledger file (P11). If the root has a registered prefix and the `prefix` of the ledger in `plan.json` is not equal to it, the ledger is a mismatch. One mismatch refuses the whole run. The `root` field of `plan.json` is not used for this check. A ledger with no header (P11 `no_root`) is no mismatch.

**F28-M2. A new root takes the plan prefix.** For a new root there is no registered prefix, so the ledger is no mismatch, and the run registers the root with the plan prefix as before (P11). The checks `plan_stale` (d) (the plan prefix belongs to another root) and the `CHECK` of `projects.prefix` stay as they are.

**F28-M3. The latch is a row of the common file.** A finished run (a run that prints `"status":"applied"`) that imported at least one ledger writes the row `('migrate_done', <now>)` into the table `meta` of `stores/common.db`, where `<now>` is the time of the run in the store form (`YYYY-MM-DDTHH:MM:SS.mmmZ`) and is equal to the `finished_at` of the run object in `run.json`. "Imported at least one ledger" = at least one ledger object of the output has `status` `imported` (P11), with any number of entries. A finished run with 0 included ledgers, or whose included ledgers all have `status` `no_root`, writes no latch: it still writes `run.json` and is a finished migrate run for P14, P15 and P19 as before, and a later run is not refused `migrate_done` because of it. The run writes the row after the last import check of P13 and before it writes `run.json`. A refused or failed run writes no latch. The store copies of P8 step 3 (`backups/pre-import-<ts>/common.db`) are made before the import, so the copy of the first run has no latch row.

Why the common file and not a file under `migrate/`: the model of a chat can write and delete every file under `PA_HOME/migrate/` (also `run.json`) with a Write or Bash tool call, and the guard denies a write to a `*.db` file under `PA_HOME` (its stored-file rule). The table `meta (k TEXT PRIMARY KEY, v TEXT NOT NULL)` is in the DDL of every store file already, so the latch needs no change of the DDL and no new schema version. The latch does not read `run.json`: a deleted, changed or forged `run.json` neither sets nor clears it.

**F28-M4. `migrate_done` (D191 E).** A new check `migrate_done` runs after `already_imported` and before the backups of P8: if the latch row exists, the run refuses. The full order of the checks of `pa migrate run` is: `no_plan`, `bad_from`, `plan_stale`, `plan_prefix_mismatch`, `already_imported`, `migrate_done`. When `plan_prefix_mismatch` and `already_imported` both apply to one plan (one included ledger is a mismatch, and the project file of the prefix of another included ledger has entries), the run refuses `plan_prefix_mismatch`, with only the registered prefixes of the mismatching roots in `prefixes`. So the same plan run a second time still refuses `already_imported` with its `prefixes` when a project file of the plan has entries, as P7 says, and `migrate_done` is the refusal of a second run that the older checks let through. This replaces the sentence of P14 "A later accepted run appends its object to `runs`": after a finished run that imported a ledger there is no later accepted run while the latch row exists.

**F28-M5. What `pa migrate status` and `pa install` read.** Unchanged: `import_done` (P15) and `wrong_stage` (P19) read `run.json` as before. They do not read the latch.

**F28-M6. How the latch is cleared.** No command of this binary clears the latch. `pa migrate rollback` stays `not_built` (P4) and changes nothing. The latch is gone when the store files from before the import are back in place: with every file of `PA_HOME/stores/` removed and the files of `backups/pre-import-<ts>/` of the first run copied into `PA_HOME/stores/`, a run is accepted again and sets the latch again. Clearing the latch from `pa migrate rollback --confirm <qid>` belongs to the stage that builds rollback (queued by the coordinator). Rule for that stage (LLD 12.5, 15.3; not built and not tested here): the rollback deletes the latch row in the same run that takes the imported entries out of use, only with the applied `Proceed` answer to its `operation` question (15.3); `op_not_confirmed` leaves the latch.

## 3. Test harness rules

- Language: Python 3 standard library only. No pip package, no network.
- The binary under test is the file that env `PA_BIN` names. Its file name is `pa`. A test runs it as `os.path.realpath(PA_BIN)`. No test builds it. A missing `PA_BIN` is a failed test.
- Hidden files live flat in the hidden folder: `run_f28.py`, one optional helper module `f28_helper.py`, and test files named `test_p<n>_<topic>.py`, where `<n>` is the step (1, 2 or 3) whose clauses the file tests. A hidden file imports only the Python 3 standard library and `f28_helper`. It reads no file of the repo.
- `run_f28.py <n> [<n> …]` loads `test_p<k>_*.py` for every listed k from its own folder (the folder that env `HIDDEN` names when it is set, else the folder of the runner), runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error or a skip counts as FAIL. A test name holds only letters, digits and `_` and starts with `test_p<k>`. The last listed number is the step under test. It exits 0 when at least one test of the step under test ran and all tests passed; else 1. It prints no assertion text. The gates call: step 1 `1`; step 2 `1 2`; step 3 `1 2 3`.
- **Stable tests.** The steps are built in the order 1 (imported rows are held), 2 (uninstall), 3 (migrate run) (decision f28 D2). A test of step n MUST pass on every binary that holds step n, with or without the later steps. So:
  - a test of step 1 or 2 runs `pa migrate run` one time per temp folder T, and asserts nothing about the latch row and nothing about a second run;
  - a test of step 1 runs no `pa uninstall`;
  - a test of step 3 that needs a registered root before a run makes it with the helper `seed_project` (Part 3), and not with a first run.
- Each test makes a new temp folder T with `tempfile.mkdtemp()`, uses `os.path.realpath(T)` for every path, and removes T at the end. Folders: `T/pa` (`PA_HOME`), `T/claude` (`PA_CLAUDE_HOME`), `T/home` (`HOME`), `T/work` (cwd of runs that are not hooks), `T/bin` (stubs), `T/calls` (stub records), and folders of its own choice for outside files (for example `T/outside`, `T/other`).
- Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_CLAUDE_BIN=T/bin/claude`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, and `PATH` = `T/bin` + `:` + the caller's `PATH`. A hook run also has `CLAUDE_CODE_ENTRYPOINT=cli`. Each run has a timeout of 30 s.
- **No test runs without `PA_NO_LAUNCHD=1`.** No test reads or writes the real `~/.claude`, `~/.local`, `~/Library` or the repo, and no test runs `launchctl`. A test stops a process only by the process object that it started; never by a name pattern. No test of this contract needs a sleep or a loop without a fixed count.
- **Stubs** (as S4): `T/bin/claude` is a `/bin/sh` script (mode 0755) that appends its arguments as one line to `T/calls/claude` and prints `2.1.326 (Claude Code)`. `T/bin/launchctl`, `pkill`, `killall`, `kill`, `osascript` and `open` are scripts that append their arguments to `T/calls/<name>` and exit 0. "**No stub ran**" = no file `T/calls/<name>` exists for these 6 names, and `T/home/Library` does not exist.
- **Times.** `PA_NOW` lies on the fixed day 2026-12-02. The fixture runs use `2026-12-02T10:00:00Z`; a later run uses a later time (for example `11:00:00Z`).
- **Ledger fixture.** S = `T/home/.local/state/claude-handoffs`; a ledger is `S/projects/<key>/decisions.md` with the header line `# Project decisions: <root>` and lines of the grammar B.4 (J.6 is a sample). `pa migrate plan` and `pa migrate run` are called with no `--from` (the `HOME` default), or both with the same `--from <folder>`. A second ledger folder for a second run is a folder `T/other/projects` (its parent is not `HOME`, and is not above or inside `PA_HOME`, so `bad_from` does not fire). A ledger root need not exist (`/Users/o/r`); where a clause needs a session, it is a `git init` folder under T.
- **Plan hash.** A test reads the `sha256` line from the stdout of `pa migrate plan` (P6), or computes the SHA-256 of the bytes of `T/pa/migrate/plan.json`. A forged plan: the test loads `plan.json` as JSON, changes fields of an object of `ledgers`, writes the file again (any valid JSON text), and passes the SHA-256 of the new bytes as `--plan`.
- **A registered root with no run** (step 3): `pa list --project ALL` makes `stores/common.db`; then the helper `seed_project(root, prefix, project_id)` writes the `projects` row and the project file, and `seed_entry` writes an `entries` row into it when the clause needs a store with an entry. A test plants rows only when no `pa` process runs, with the Python `sqlite3` module, and commits and closes before the next run.
- **Install fixture** (step 2): a `settings.json` of the test's choice in `T/claude` (JSON object; canonical form `json.dumps(obj, indent=2, ensure_ascii=False) + "\n"`), one ledger, `pa migrate plan`, `pa migrate run --plan <sha>`, then `pa install --capture`; all exit 0. The install output names `settings`, `command_file` and `backup` (P21); the record is `T/pa/install.json` (P20 step 6). A forged record: the test loads the record as JSON, changes fields, and writes the file again.
- **An outside file** is a regular file that the test makes under T and outside `T/claude`, or under `T/pa` where a clause says so. Its bytes are the test's choice. To forge `settings_sha256_after` or `command_sha256` the test uses the SHA-256 hex of the bytes of the outside file.
- "**Row dump**" = for each `*.db` file in `stores/`, for each table of 2.3 (not `entries_fts`), the sorted list of its rows. "**Tree dump**" of a folder = for everything under it, the relative path with: the bytes of a regular file, or the link target of a link; a `*.db`, `-wal` or `-shm` file is left out of it. "**Nothing changes**" (F28-R2) = over the run, the tree dumps of `T/claude`, `T/pa/backups`, `T/pa/migrate` and of each folder with an outside file are equal, the bytes of `T/pa/install.json` are equal (or the file is absent before and after), the row dump is equal, and no stub ran. A test does not compare the bytes of a `*.db`, `-wal` or `-shm` file and not `logs/events.jsonl`.
- **The latch** is read with `SELECT v FROM meta WHERE k = 'migrate_done'` on `T/pa/stores/common.db`.
- **A live chat** (P1-D only): before the first `pa` run the test makes `T/pa` (mode 0700) and writes `T/pa/config.json` with the bytes `{"mode":"live"}` (mode 0600). The ledger root is a `git init` folder under T. After the import the test writes one transcript file `T/claude/projects/<slug>/<sid>.jsonl` with one typed record (J.1) and runs `pa hook session-start` (J.2, source `startup`, cwd = the root, `PA_NOW` after the import). stdout is one JSON object `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"<block>"}}`. The first line of the block is the title `[Plot Armor] {name} ({PREFIX}) · {c} critical · {a} active · {p} proposed · {marker}` (marker = `PA-R` and 8 hex chars). An index line of an entry is `- {id} [{kind}] {text}`, with ` (proposed)` at its end for a proposed entry. A test looks only at the title and at whole lines of the block; text and why are short plain ASCII words (under 60 bytes), so no line is cut.
- **An active project** (P1-C): one `pa hook prompt` (J.2) of a session whose cwd is the ledger root (a `git init` folder), with `CLAUDE_CODE_ENTRYPOINT=cli`, a transcript with one typed record, and `PA_NOW` on the fixed day.
- Log checks read `T/pa/logs/events.jsonl` line by line as JSON and look only at `ev` and the fields that a clause names. "No new line with `ev` X" = the list of the lines with that `ev` is equal before and after the run (a missing file is an empty list). A test does not compare the bytes of the log: a run may write lines of another `ev`.
- Run-time budget: `run_f28.py 1 2 3` must end inside 240 s on a machine under load; plan for 60 s (the trial of the 13 example tests took about 14 s). One test takes at most 60 s. The gate also runs every released test and stops after 1800 s.
- **Fail before.** At least one test of each of P1-A, P1-D, P2-A, P2-B, P2-C, P2-H, P3-A, P3-D, P3-E and P3-I must fail on the binary before this work. The visible examples do (section 1).

## 4. Steps and clauses

### Step 1: imported rows are held for review

Fixture: one ledger with the lines of J.6 and one `nowhy` line with no tag, `pa migrate plan`, `pa migrate run`.

- **P1-A (F28-H1, the rows).** After the run, for each imported line the `entries` row has the columns of P12 with this `status`: `act` or `nowhy` line of kind `rule` or `decision` (also with no tag): `proposed`, `status_source` NULL, `hold` 0, `priority` `important`; kind `task`: `active`, `priority` `normal`; `sup`: `archived`, `import:superseded`; `res`: `archived`, `import:resolved:<reason>`. Every row has `trust` `imported`, `origin` `migration`, `imported_unverified` 1, `rev` 1, `changed_chain` `migration`, and `content_hash` = SHA-256 hex of `kind|text|why|priority|status|hold|rev` with its own `status`. On the binary before this work the rule and decision rows are `active`.
- **P1-B (F28-H1, the other rows).** The `links`, `sources` (`source_kind` `imported`, `verified` 0), `import_map` and `import_lines` rows and the counts of the output (P9, P10) are as P12 says; no project file has a `questions` row after the run; `imported` counts the held rows.
- **P1-C (F28-H3, `pa migrate status`).** After a run of a ledger with r rules (r ≥ 1), d decisions and t tasks as `act` lines: `rules_total` = r (the decisions and tasks do not count), `rules_reviewed` = 0, `switch_ready` false, `active_projects_unreviewed` `[]`. After one prompt hook of an interactive session in the ledger root (an active project, section 3): `active_projects_unreviewed` = `[<prefix>]`. A ledger with decisions and tasks only does not put its prefix into the list.
- **P1-D (F28-H4, the start block).** A live chat (section 3) in the ledger root after the run: the title holds ` · 0 critical · {a} active · {p} proposed · `, where p = the number of held rows and a = the number of imported task rows; the block has the line `- {id} [rule] {text} (proposed)` for an imported rule and `- {id} [decision] {text} (proposed)` for an imported decision; the line of an imported task has no ` (proposed)`; no line of the block names an archived row. On the binary before this work the title has ` · 0 proposed` and the rule line has no mark.
- **P1-R. No change of behaviour elsewhere.** No new test. The gate runs every released test, and every one passes. The released test of clause C2-A was updated to F28-H1 before the freeze: see "Released tests" below.

### Step 2: uninstall pins its paths

Fixture: the install fixture. "Refuses with fields F" = exit 1 and stdout is exactly the object `{"status":"refused","reason":"install_record_mismatch","fields":F}`, nothing changes (section 3), and `logs/events.jsonl` has no new line with `ev` `uninstall` (F28-R2; P5: only an applied uninstall writes that line). Every refusal case of P2-A to P2-F and P2-H includes this log check.

- **P2-A (F28-U1, `settings`).** A record with `settings` = the path of an outside file (a non-JSON file; a JSON file in non-canonical form; a file under `T/pa/stores/` that is a copy of `common.db` named `x.db`; a transcript file under `T/claude/projects/`), with `settings_sha256_after` = the SHA-256 of that file: `pa uninstall` and `pa uninstall --from-backup` each refuse with fields `["settings"]`. The outside file keeps its bytes; for the `x.db` case the test compares the rows of the file (the row dump of section 3 holds it) and not its bytes. Also for `settings` = a path that does not exist, and for a record with no `settings` key.
- **P2-B (F28-U1, `command_file`).** A record with `command_file` = the path of an outside file and `command_sha256` = the SHA-256 of that file: both forms refuse with fields `["command_file"]`; the outside file still exists with its bytes, and `T/claude/commands/pa.md` still exists.
- **P2-C (F28-U2, `backup`).** With `pa uninstall --from-backup`, a record whose `backup` is one of these refuses with fields `["backup"]`, and `settings.json` keeps its bytes: (1) a regular file outside `T/pa/backups`; (2) a link in `T/pa/backups` to a regular file outside it; (3) a regular file in a subfolder of `T/pa/backups` (the `common.db` of the folder `pre-import-<ts>` of the fixture run, or a file in a folder that the test makes); (4) a folder directly in `T/pa/backups`; (5) a link in `T/pa/backups` to a file in a subfolder of it; (6) a relative path that names an existing file from the cwd; (7) a path outside `T/pa/backups` that does not exist. In each case the record is otherwise the honest one, so the binary before this work restores from that path in cases 1, 2, 3 and 5.
- **P2-D (F28-U2, what passes).** (1) `backup` = a link in `T/pa/backups` to another regular file directly in `T/pa/backups` (a copy of the real backup that the test made): `pa uninstall --from-backup` exits 0 with `from_backup` true, and `settings.json` has the bytes of that file. (2) `backup` = a path directly in `T/pa/backups` that does not exist: `no_backup`, exit 1, nothing changes. (3) `backup` `null` with a forged `settings`: `--from-backup` refuses with fields `["settings"]`.
- **P2-E (F28-R1, several fields).** A record with a forged `settings` and a forged `command_file`: the plain form refuses with fields `["command_file","settings"]`. With a forged `backup` of P2-C case 1 too: `--from-backup` refuses with fields `["backup","command_file","settings"]`, and the plain form with `["command_file","settings"]`.
- **P2-F (F28-U3, order).** With a forged `settings`: `pa uninstall --purge` and `pa uninstall --from-backup --remove-md` refuse `not_built` (exactly `{"status":"refused","reason":"not_built"}`). With a forged `settings` and a `settings.json` that the test changed after the install: `--from-backup` refuses `install_record_mismatch` and not `settings_changed`. With no record: `not_installed`, as before.
- **P2-G (F28-U5, the honest record).** After the install fixture with no forged field: (1) `pa uninstall` exits 0, `status` `applied`, `settings.json` is equal as JSON to the file before the install, `commands/pa.md` and the record are gone; (2) in a new T, `pa uninstall --from-backup` exits 0 and `settings.json` has the bytes of the file before the install. (3) After a refusal of P2-A, the test writes the honest record back: `pa uninstall` exits 0.
- **P2-H (F28-U6, a link at a computed path).** "Refuses" = refuses with fields `["settings"]`, and after it the link is still a link with the same target text and the file that it names has the same bytes. (1) After the install fixture the test removes `T/claude/settings.json`, makes it a link to an outside file, and sets `settings_sha256_after` of the record to the SHA-256 of that file (every path of the record stays honest): `pa uninstall` and `pa uninstall --from-backup` each refuse. On the binary before this work `--from-backup` exits 0 and writes the backup bytes over the outside file. (2) The same with a link to a regular file inside `T/claude` (for example `T/claude/other.json`): both forms refuse. (3) The same with a link whose target does not exist: both forms refuse, and the target still does not exist. (4) Case 1 with a forged `command_file` too (P2-B): the plain form refuses with fields `["command_file","settings"]`. (5) In a new T where `T/claude/settings.json` is a link to a regular file `T/dot/settings.json` before the install (the install exits 0 and writes that file, as released): `pa uninstall` and `pa uninstall --from-backup` each refuse with an untouched record. (6) After case 1 the test puts a regular file with the bytes of the settings file of after the install in place of the link and writes the honest record back: `pa uninstall` exits 0. (7) (D33 a) After the install fixture the test removes `T/claude/commands/pa.md` and the folder `T/claude/commands`, makes `T/claude/commands` a link to an outside folder that holds a file `pa.md`, and sets `command_sha256` of the record to the SHA-256 of that file: both forms refuse with fields `["command_file"]`, and that `pa.md` still exists with its bytes. On the binary before this work `pa uninstall` exits 0 and deletes it. (8) (D33 b) After the install fixture the test renames `T/claude` to `T/real-c` and makes `T/claude` a link to `T/real-c` (the record is untouched, so its paths are the computed ones): both forms refuse with fields `["command_file","settings"]`, and the tree dump of `T/real-c` is equal before and after. The same with `T/claude` as a link to an outside folder that holds a `settings.json`, with `settings_sha256_after` = the SHA-256 of that file: `--from-backup` refuses with the same fields and that file keeps its bytes. (9) `T/claude/commands/pa.md` replaced by a link to an outside file, with `command_sha256` = the SHA-256 of that file: both forms refuse with fields `["command_file"]`; the link and the outside file stay. (10) With `T/claude/commands` removed (the folder and its `pa.md`; nothing is a link): `pa uninstall` exits 0, `status` `applied`, `command_file` `absent`. T itself is `os.path.realpath` of the temp folder (section 3), so no folder above `T/claude` is a link in the paths that the test passes; a link above C is not a case of this clause (F28-U6).
- **P2-R. No change of behaviour elsewhere.** No new test. The gate runs every released test, and every one passes.

### Step 3: migrate run binds prefixes and runs one time

"Nothing is written" = nothing changes (section 3), and so: no new file or folder under `T/pa/backups`, the same bytes of `migrate/run.json` (or no such file before and after), no new `projects` row, no new project file, no new `entries` row, no latch row that was not there before; and `logs/events.jsonl` has no new line with `ev` `migrate` (F28-R2; P13: only an accepted run writes these lines, one per included ledger). Every refusal case of P3-A to P3-G and P3-J includes this log check.

- **P3-A (F28-M1, a forged prefix).** A root registered with prefix `KP` (helper `seed_project`) whose project file has one entry; a ledger whose header names that root; `pa migrate plan` gives the ledger the prefix `KP`. (1) The honest plan refuses `already_imported` with `"prefixes":["KP"]` (as before). (2) The plan with the prefix of that ledger changed to a prefix that no project has (`ZZ`): `pa migrate run` exits 1 with exactly `{"status":"refused","reason":"plan_prefix_mismatch","prefixes":["KP"]}`, and nothing is written. (3) The same with the `root` field of that ledger in `plan.json` also changed to a new root: the same refusal.
- **P3-B (F28-M1, an empty registered store).** The same root registered with `KP` and no entry in its project file. (1) The forged plan (`ZZ`) refuses `plan_prefix_mismatch` with `["KP"]`; nothing is written. (2) The honest plan (in a new T) is accepted: exit 0, `applied`, and the entries have ids `KP-D<n>`.
- **P3-C (F28-M1, one mismatch refuses all; F28-M2, a new root).** Two ledgers: one of the registered root of P3-B, one of a new root. With only the prefix of the first forged, the run refuses `plan_prefix_mismatch` with `["KP"]` and nothing is written: no `projects` row for the new root. With the honest plan the run is accepted, and the new root is registered with the prefix that the plan names for it.
- **P3-D (F28-M3, the latch is set).** Before a run the common file has no latch row. After an accepted run at `PA_NOW=2026-12-02T10:00:00Z` the latch row is `('migrate_done', '2026-12-02T10:00:00.000Z')`, equal to the `finished_at` of the run object in `run.json`, and the file `common.db` in the folder that the output names as `backup.stores` has no latch row. A run that refuses (`plan_stale` with a wrong `--plan` value; `already_imported`; `plan_prefix_mismatch`) leaves no latch row.
- **P3-I (F28-M3, a run that imported no ledger).** (1) With an empty ledger folder (`S/projects` exists and holds no ledger), `pa migrate plan` and `pa migrate run` exit 0 with `applied` and `"ledgers":[]`: there is no latch row, and `pa migrate status` has `import_done` true. Then, with one ledger of a root added, a new plan and run are accepted (exit 0, `applied`) and set the latch; a run after that (P3-E) refuses `migrate_done`. (2) The same with a first run whose only ledger has no header (`status` `no_root`): no latch row, and a later run of a ledger with a header, from a second folder, is accepted and sets the latch. On the binary before this work no run sets a latch row.
- **P3-E (F28-M4, the second run).** After an accepted run of ledger A (root `/Users/o/r`): a plan of a ledger of a new root from a second folder (`--from T/other/projects`), then `pa migrate run --plan <sha> --from T/other/projects` at a later `PA_NOW`: exit 1 with exactly `{"status":"refused","reason":"migrate_done"}`; nothing is written; the latch row keeps its first value; `pa migrate status` has `import_done` true and the ledger of the first run only. On the binary before this work that run exits 0.
- **P3-F (F28-M4, order).** After an accepted run of ledger A: (1) the same plan again (or a new plan of the same folder) refuses `already_imported` with the prefix of A, not `migrate_done`; (2) a forged plan of ledger A with its prefix changed to `ZZ` refuses `plan_prefix_mismatch` with the prefix of A; (3) a wrong `--plan` value refuses `plan_stale`; (4) with `migrate/plan.json` removed: `no_plan`.
- **P3-G (F28-M3, the latch is not `run.json`).** After an accepted run: with `migrate/run.json` removed, and also with `run.json` replaced by `{"version":1,"runs":[]}`, the run of P3-E still refuses `migrate_done`. In a new T with no run: a `run.json` that the test wrote with one run object does not make a first run refuse `migrate_done` (the run is accepted).
- **P3-H (F28-M6, the store files from before the import).** After an accepted run (output `backup.stores` = folder B): the test removes every file of `T/pa/stores/` and copies each file of B into `T/pa/stores/` (mode 0600). Then there is no latch row, a plan and a run of a ledger of a new root from the second folder are accepted (exit 0, `applied`), and the latch row has the time of this run.
- **P3-J (F28-M4, `plan_prefix_mismatch` comes before `already_imported`).** Two registered roots, each with one entry in its project file (helper `seed_project`, prefixes `KP` and `QB`), and one ledger for each root. (1) The honest plan refuses `already_imported` with `"prefixes":["KP","QB"]`. (2) With only the prefix of the `KP` ledger changed to `ZZ`, both checks apply (the `QB` project file has an entry): the run exits 1 with exactly `{"status":"refused","reason":"plan_prefix_mismatch","prefixes":["KP"]}`, and nothing is written.
- **P3-R. No change of behaviour elsewhere.** No new test. The gate runs every released test, and every one passes.

### Released tests

The gate of each step runs: `tests/pa/contract` steps 1 to 7, `notes_contract` 1 to 3, `s2_contract` 7, `f4_contract`, `f7_contract` 1, `s3_contract` 1 to 6, `f6_contract` 1 to 3, `s4_contract` 1 to 6, `f9_contract` 1, `f10_contract` 1 to 3 and `f19_contract` 1.

Every gate is plain: every released test of the list passes, with no exception (decision f28 D2). Each gate also runs the six visible S4 examples `tests/pa/examples/test_s4i_1_example.py` to `test_s4i_6_example.py` (one PASS or FAIL line for each file); they are frozen with the released tests, because `test_s4i_2_example.py` was updated with this work.

**The released test of clause C2-A was updated with this work (ruling of the coordinator, precedent D172: a released test that conflicts with a ruling is updated).** `test_i2_c2a_mapping_sample` (`tests/pa/s4_contract/test_i2_import.py`) expected `status` `active` for the imported rule D1 and the imported decision D3, the rule of LLD 12.3 that D191 replaces (F28-H1). Before the freeze of this plan the coordinator changed its two expected values to `proposed` (lines 48 and 52; the test computes the expected `content_hash` from that value). The visible example `tests/pa/examples/test_s4i_2_example.py` (`test_i2_sample_rows`, lines 95 and 99) got the same change. So these two tests fail on the binary before this work and pass from step 1 on. This is why the held rows are step 1: with them first, no gate needs an exception.

**Measured on a prototype of this contract (all three steps together), 2026-12-18.**

With the two updated test files: `run_s4.py 1 2 3 4 5 6` of `tests/pa/s4_contract` passed 45 of 45 tests on the prototype, and the six visible examples `tests/pa/examples/test_s4i_1_example.py` to `test_s4i_6_example.py` passed (19 tests). On the binary before this work `test_s4i_2_example.py` has 1 failure, as it must.

Before the update of the two test files, one full run of every released suite on the prototype passed except `test_i2_c2a_mapping_sample` (the two `active` values). In that run `test_g1_a_wait_is_40_ms` (`tests/pa/f10_contract`) also failed one time, under a machine load of 10. It measures a time. It passed in 2 of 2 reruns on the prototype and in 2 of 2 reruns on the binary before this work, so it is read as a time flake of a loaded machine and not as an effect of this work.

The released tests `test_i3_c3b_status_after` and `test_i3_c3c_active_project` (S4 clauses C3-B, C3-C) expect `rules_total` 3 and the prefix of the project with rules in `active_projects_unreviewed`. After step 1 they pass only with F28-H3 (a held rule counts), so they hold the builder to it.

The released test `test_i3_c3d_not_built` requires `not_built` for `pa migrate rollback`. So this work does not build it.

The prototype had the three steps together. The steps were not measured one by one.

One full run of the released tests took 614 s on that loaded machine (102 s on a quiet machine, f19 contract). The gate has a limit of 1800 s.

## 5. Not tested (no hidden test), with the open questions

- **"Rollback with its 15.3 confirmation clears the latch"** (design): not a goal of this work any more (ruling of the coordinator). `pa migrate rollback` is `not_built` in this binary (P4), and the released test `test_i3_c3d_not_built` requires that refusal. F28-M6 gives the rule for the stage that builds rollback, and P3-H checks what this work claims: the latch is gone with the store files from before the import.
- **"The 12.4 review answer activates a held row"** and **"the switch delta import follows the same rule"** (design): rules for later stages only, not goals of this work (ruling of the coordinator). F28-H5 gives the rule; no test. `unreviewed_rules` is a refusal of the switch; P1-C checks the numbers of `pa migrate status` that it will use.
- **F28-U1 with another spelling of the same folder**: a `PA_CLAUDE_HOME` that names the folder of the install through a link or with other letter case. The compare is on the string, so such a run refuses; the owner runs uninstall with the environment of the install. No test.
- **F28-U4**: a forged `settings_sha256_after`, `command_sha256`, `pa`, `added` or `created` with honest paths. Not checked by this work; no test.
- **F28-U6**: a link in a folder name above C is not checked (D33): on macOS every temp folder lies under the link `/var`, and the owner's home can lie under a link. No test. Also no test: one of the four paths that becomes a link between the check and the write. That `pa install --capture` still writes through a linked `settings.json` is the released rule (C5-G (3)) and is not changed here; the owner then needs a regular file there before `pa uninstall`.
- **F28-U2**: a backup that is a hard link, a file that changes between the check and the read, and a `PA_HOME/backups` that is itself a link. No test.
- **F28-M2**: a plan prefix of a new root that was changed by hand to another free prefix (accepted: the prefix is a name) or to a text that the `CHECK` of `projects.prefix` refuses (a store error, exit 4, as before). No test.
- **F28-M3**: a run that stops between the latch row and `run.json`, and a `PA_HOME` whose `run.json` has a finished run from a binary before this work and no latch row (one more run is accepted there; `already_imported` still holds). No black-box test can make the first; no test for the second.
- **Two included ledgers with one root, and a half import** (audit run-8 lead 2): out of scope by ruling of the coordinator, queued as its own item. As before, the second ledger fails on the entry ids after the first is committed, and `already_imported` then blocks the rerun. No test.
- **A run with ledgers of both kinds** (one `imported`, one `no_root`) sets the latch by F28-M3; no test. **A ledger with a header whose lines are all unparsed** has `status` `imported` with 0 entries and sets the latch; no test.
- **A held row in `pa list`, `pa show`, `pa changes`, the per-message block, the read-only view (12.6) and a brief**: as every proposed entry with `hold` 0; no new test.
- **Tasks stay active** (F28-H1): D191 and the design name rules and decisions only. Open question for the owner: an imported task line is still delivered as an active task with no mark.
- **The header text of the start block** says of a `(proposed)` line "follow it" (LLD 3.1: a proposed entry with `hold` 0 is delivered and followed). So a held row is marked, not withheld. Open question for the owner: `hold` 1 would withhold it, but then no S4 command can show or release it. No test of the header text.
- **How the code shares the path computation between install and uninstall**, and where the checks live: the choice of the builder; no test looks at it.

## 6. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. Rules of the S4 contract and LLD extract (word for word)

The text below is copied. Part 1 changes it only where section "If Part 1 and Part 2 disagree" of the head says so: P7 gets the checks `plan_prefix_mismatch` and `migrate_done` (F28-M1, F28-M4); P12 and LLD 12.3 "status active" become `proposed` for a rule or decision (F28-H1); the P14 sentence on a later accepted run ends (F28-M4); P15 `rules_total` counts `active` and `proposed` (F28-H3); P25 gets the check `install_record_mismatch` (F28-U1 to F28-U3). Rulings of the S4 contract that are not copied (P16 to P18: doctor) are not needed: a test gets an install with `pa install --capture`.

## Rules of the S4 contract (`.zenkai/s4-import-install/contract.md`, sections 2.2, 2.3 and 2.5)

### 2.2 New in S4: common rules

- P1 (refusal). A refused command prints exactly one JSON object on stdout with `"status":"refused"` and `"reason":"<word>"` and exits 1. Other keys are present only where a ruling names them. A usage error (unknown flag, missing or contradicting flags) exits 2 with empty stdout. The exit codes of G.1 stay.
- P2 (`<ts>` in a file name) = now as `YYYYMMDDTHHMMSSZ` (with `PA_NOW=2026-12-02T10:00:00Z`: `20261202T100000Z`). If a backup name of P6 or P20 exists already, the first free of `-2`, `-3`, … is added before the extension of a file or at the end of a folder name. No backup file is ever overwritten.
- P3 (`backups/`). `PA_HOME/backups/` and every folder in it have mode 0700; every file in it has mode 0600.
- P4 (later stages). Each of these refuses with reason `not_built` (P1) and changes no file other than `logs/events.jsonl`. The rule holds for every argument set that has one of these commands or flags, also together with a built flag (`pa uninstall --from-backup --purge` refuses `not_built`; it is not a usage error): `pa migrate review --proposals`, `pa migrate fable-pass`, `pa migrate rollback`, `pa install --switch --confirm <qid>`, `pa uninstall --purge`, `pa uninstall --remove-md`. The `not_built` check comes before every other check of the command. `pa install --switch` is built (S9): with no finished migrate run or with no `install.json` it refuses `wrong_stage`, and `pa install --capture --switch` is a usage error (exit 2). The S4 commands create no `operation` question.
- P5 (logs). New log events (Appendix D form): `migrate` (P13), `doctor` (`ok`, `failed` = array of check names), `install` (`mode`, `dry_run`, `status`, `added` = count), `uninstall` (`from_backup`, `status`, `removed` = count). No log line holds entry text, a quote or the content of `settings.json`.

### 2.3 New in S4: migrate

- P6 (`pa migrate plan` stdout). Two lines. Line 1 stays `<path of plan.json>: <n> ledgers`. Line 2 is `sha256 <64 lower-case hex chars>` = the SHA-256 of the bytes of `migrate/plan.json` as written. The owner confirms the ledger list of the plan with this hash in chat. (A pop-up bound in code is not possible before the capture hooks exist.)
- P7 (`pa migrate run --plan <sha> [--from <folder>]`). `--from` has the same meaning and default as in `migrate plan` (`$HOME/.local/state/claude-handoffs/projects`). **Both `migrate plan` and `migrate run` first make the `--from` folder absolute and resolve its links** (Go `filepath.Abs`, then `filepath.EvalSymlinks`); `plan.from` and every `path` of the plan hold the resolved folder (masked), and every check below uses it. So a relative or linked `--from` and its resolved form are the same folder. In `migrate run`, the `no_plan` check (no `plan.json`) comes before the folder is resolved, so a run with no plan refuses `no_plan` whether the folder exists or not. With a plan, `migrate run` on a `--from` folder that does not exist exits 2 with a usage error, as `migrate plan` does, and writes nothing. No `--plan` flag: exit 2. Checks, in this order; the first that fails refuses (P1):
  1. `no_plan`: `migrate/plan.json` does not exist.
  2. `bad_from`: the tar root S of P8 (the parent of the resolved `--from` folder), with links resolved, is `/`, is `$HOME`, holds `PA_HOME`, is `PA_HOME` or is inside `PA_HOME`. (Without this rule `--from ~/x` would put the whole home folder into the tar.) `migrate plan` has no such check: it reads only.
  3. `plan_stale`: (a) the `--plan` value is not the SHA-256 hex of the present bytes of `plan.json`; or (b) `plan.from` is not the masked, resolved `--from` folder; or (c) for a ledger with `included` true, the file `<from>/<key>/decisions.md` is missing or its SHA-256 is not the `sha256` of the plan; or (d) a plan `prefix` now belongs to another root in `projects`.
  4. `already_imported`: the project file of the prefix of an included ledger holds at least one `entries` row (any origin). The object also has `"prefixes":[…]`, the sorted prefixes that have entries. One such prefix refuses the whole run.
  A refused run writes no file and no folder under `PA_HOME/backups/`, no `migrate/run.json`, no store row, no project file and no `projects` row. A ledger with `included` false is never read after the plan and never imported; a change of it is not `plan_stale`.
- P8 (backups before the import, rule D6). An accepted run first writes, in this order, and imports nothing before all three exist:
  1. `backups/lh025-<ts>.tar`: an uncompressed tar (POSIX ustar or pax, readable by Python `tarfile`) of the 0.25 state folder S = the parent folder of the `--from` folder (default `$HOME/.local/state/claude-handoffs`). Member names are relative to the parent of S, so each starts with the base name of S (`claude-handoffs/…`). Every regular file under S is a member with its bytes. Links are stored as links and not followed. The tar holds unmasked state: mode 0600 (P3). The tar holds the whole folder S (12.5 step 1 as written; it is not narrowed to the ledgers). S can be live (0.25 still writes it): a file that changes size or vanishes while the tar is written is read once more. After writing, the run lists the tar and compares the member names and sizes with the files it read; if a file still differs after the one retry, the run removes the tar, refuses with reason `backup_unstable` (P1, exit 1) and imports nothing.
  2. `backups/lh025-<ts>.settings.json`: a byte copy of `PA_CLAUDE_HOME/settings.json`. If that file does not exist, no copy is written and the output has `"settings":null`.
  3. `backups/pre-import-<ts>/<name>.db`: one consistent copy of every `stores/*.db` file (SQLite online backup or `VACUUM INTO`; no `-wal` or `-shm` file is needed to read it). This copy is the undo of an import until `migrate rollback` exists.
  If a backup cannot be written, the run exits 4 and imports nothing: no `entries` row, no project file, no `projects` row, no `run.json`.
- P9 (run output). An accepted, finished run prints one JSON object and exits 0:

  ```json
  {"status":"applied","plan":"<sha>",
   "backup":{"tar":"<abs path>","settings":"<abs path or null>","stores":"<abs folder>"},
   "ledgers":[{"key":"r-key","prefix":"RX","status":"imported","sha256":"<hex>","lines":6,
     "parsed":5,"imported":5,"unparsed":0,"duplicates":0,"cut":0,"no_link":0,"no_source":0}]}
  ```

  `ledgers` holds the included ledgers of the plan, in `key` order. A binary that holds only step 1 may leave `ledgers` out; a step 1 test asserts only `status`, `plan` and `backup`.
- P10 (ledger counts). For one ledger: `lines` = the number of lines of the file (the bytes split on `\n`; an empty last piece is not a line). `parsed` = the lines that are not blank, do not start with `#` and do not start with `<!--` (after trimming). `unparsed` = the parsed lines that G1 refuses (the `unparsed` list of the plan). `duplicates` = the lines left out because an earlier line has the same D number (the `other_lines` of the plan). `imported` = the `entries` rows written. `cut` = the entries whose text or why was cut (P12). `no_link` = the `sup` lines with no link. `no_source` = the lines with a `user:` suffix and no `sources` row. `sha256` = of the file bytes. Always `imported + unparsed + duplicates = parsed` (12.5 step 3).
- P11 (where). A ledger is imported into the project of its root = the text after `# Project decisions: ` in the first such header line (trimmed). The run registers the root in `projects` when it is new (`prefix` = the plan prefix, `name` = the base name of the root, `project_key` = `project_key(root)` of 1.3) and creates `stores/<project_key>.db` (part A with `entries_fts`, the three `meta` rows, mode 0600). The root folder need not exist, and the run reads and writes nothing under it. A ledger with no header (`root` null) is not imported: its `status` is `no_root`, its `parsed`, `imported`, `unparsed`, `duplicates`, `cut`, `no_link` and `no_source` are 0, and no `projects` row is written for it. Every other included ledger has `status` `imported`.
- P12 (mapping, 12.3). The `user:` suffix is split off first; then G1 (B.4) runs. For each parsed line that G1 accepts and that is the first line of its D number, one `entries` row in the project file:

  | Column | Value |
  |---|---|
  | `id`, `num`, `project_id` | `<PREFIX>-D<n>`, n, the `projects.id` |
  | `kind` | `act`, `nowhy`: the tag, or `decision` with no tag. `sup`, `res`: the tag of the old text, or `decision` with no tag (R-pa-191) |
  | `text` | `act`, `nowhy`: the text after the tag. `sup`: the text between `: ` and ` | because: `. `res`: the text after ` | was: `. For both: with no tag, up to the first ` | why: ` (R-pa-191) |
  | `why` | `act`: the text after ` | why: `. `nowhy`: `''`. `sup`, `res`: the part after the first ` | why: ` of the old text, else `''` (R-pa-191) |
  | `status`, `status_source` | `act`, `nowhy`: `active`, NULL. `sup`: `archived`, `import:superseded`. `res`: `archived`, `import:resolved:<reason>`, where reason = the text between `: ` and ` | was: ` (R-pa-191), cleaned, at most 200 bytes (the size rule of section 0) |
  | `priority` | kind `rule` or `decision`: `important`. Kind `task`: `normal` |
  | `trust`, `origin`, `imported_unverified`, `hold`, `rev`, `labels` | `imported`, `migration`, 1, 0, 1, `''` |
  | `created_at` | the first date of the line + `T00:00:00.000Z` |
  | `changed_at`, `changed_chain` | `act`, `nowhy`: = `created_at`. `sup`, `res`: the second date of the line + `T00:00:00.000Z`. `changed_chain` = `migration` |
  | `created_sid`, `created_chain`, `moved_to` | NULL |
  | `tokens`, `neg`, `content_hash`, the `entries_fts` row | as `pa save` writes them (A.1, A.3); `content_hash` = SHA-256 hex of `kind|text|why|priority|status|hold|rev` |

  Text rules, in this order: (1) the cleaning of 4.2 step 1; (2) each reserved string of 4.2 step 2 is replaced with `[x]`; (3) secrets are masked by B.1; (4) a text or why over 300 bytes is cut: the longest prefix of at most 297 bytes that ends where the next char is a space, without its trailing spaces, + `…` (with no space in the first 297 bytes: the longest prefix of at most 297 bytes on a char boundary). A line whose text is empty after these rules counts as `unparsed`.
  - `import_map` (project file): one row per imported entry: `ledger_key` = the ledger key, `old_id` = `D<n>`, `new_id` = `<PREFIX>-D<n>`.
  - `import_lines` (project file): one row for each imported line whose text or why was cut, and no other row: `ledger` = the ledger key, `line_no` = the 1-based file line, `raw` = the trimmed file line, masked by B.1.
  - `sup` line `SUPERSEDED by D<m>`: if D<m> is an imported entry of the same ledger and m ≠ n, one `links` row `from_id` = `<PREFIX>-D<m>`, `to_id` = `<PREFIX>-D<n>`, `type` = `replaces`, `source` = `migration`, `created_at` = the `changed_at` of D<n>. Else no row, and `no_link` counts it.
  - `user:` suffix with quote q: if the cleaned and masked q has 8 to 300 bytes, one `sources` row: `entry_id`, `quote` = q, `source_id` = `import:<ledger key>:D<n>`, `source_kind` = `imported`, `verified` = 0, `created_at` = the entry's `created_at`. Else no row, and `no_source` counts it. A suffix of a line that is not imported (duplicate or unparsed) writes nothing and is not counted.
  - The same D number twice: the first line wins; each later line is counted in `duplicates` and writes no row.
  - A line that G1 refuses: no row; counted in `unparsed`.
- P13 (transactions and the 12.5 checks). The ledgers are imported one after the other, in `key` order. The entries of one ledger are written in file-line order, in transactions of exactly 50 entries (the last one of a ledger: 1 to 50; a test from outside can prove only that every committed count is a multiple of 50, C2-H); a transaction holds the `entries` rows with their `entries_fts`, `import_map`, `sources` and `import_lines` rows. The `links` rows of a ledger are written after its last entry transaction. After the last ledger the run reads every included ledger again: if a SHA-256 differs from the plan, or `imported + unparsed + duplicates ≠ parsed`, the run exits 4 and writes no `run.json`. The run logs one `migrate` line per included ledger with the fields of its P9 object (`key` as `ledger`). No ledger file is changed (bytes and mtime).
- P14 (`migrate/run.json`, mode 0600). Written at the end of an accepted run, never half (temp file and rename): `{"version":1,"runs":[{"plan":"<sha>","finished_at":"<now>","from":"<plan.from>","backup":{…P9},"ledgers":[…P9]}]}`. A later accepted run appends its object to `runs`. It records each ledger `sha256` and `lines` for the delta import of the switch (S9). **A finished migrate run** = `run.json` exists and `runs` has at least one object.
- P15 (`pa migrate status`). Prints one JSON object and exits 0; it writes no store row:

  ```json
  {"import_done":true,"ledgers":[{"key":"r-key","prefix":"RX","status":"imported","sha256":"<hex>","lines":6,"imported":5,"unparsed":0,"duplicates":0}],
   "rules_total":1,"rules_reviewed":0,"active_projects_unreviewed":["RX"],"switch_ready":false}
  ```

  `import_done` = a finished migrate run exists. `ledgers` = the ledger objects of every run of `run.json`, in run order (at least the keys shown); `[]` before a run. `rules_total` = the `entries` rows with `origin` = `migration`, `kind` = `rule` and `status` = `active`, over all project files. `rules_reviewed` = those of them with a `questions` row (`entry_id` = the entry) whose `reasons` holds `review` and whose `status` is `answered`; no S4 command creates such a question, so it is 0 in every test. `active_projects_unreviewed` = the sorted prefixes of the active projects that have at least one such rule that is not reviewed. **Active project** (12.4) = a project with a `sessions` row that has `interactive` = 1 and `last_hook_at` not older than 30 days before now, and whose `chain` has a `chat_projects` row for the project with `role` `primary` or `linked`. `switch_ready` is false in S4.

### 2.5 New in S4: install and uninstall

- P19 (`pa install`). Forms: `pa install --capture [--dry-run]`; `pa install --switch …` (P4). No mode flag: exit 2. `--capture` together with `--switch`: a usage error (P4), exit 2. Checks of `--capture`, in this order; the first that fails refuses (P1) and nothing is written outside `logs/`:
  1. `wrong_stage`: no finished migrate run (P14).
  2. `bad_path`: P, the absolute path of the running binary, has a char outside `[A-Za-z0-9_.+/-]`, or its base name is not `pa`.
  3. `command_exists`: `PA_CLAUDE_HOME/commands/pa.md` exists and its bytes are not the P22 text.
  4. `doctor_failed`: a check of the doctor preflight fails. The object also has `"doctor":{…P16}`.
- P20 (what `--capture` writes). `settings.json` = `PA_CLAUDE_HOME/settings.json`; a missing file counts as `{}`. If the preflight `hooks` state is `installed`, the command writes nothing (no backup, no record change) and prints `added` `[]` and `diff` `""`. Else, in this order:
  1. Backup: `backups/settings-<ts>.json` = a byte copy of `settings.json` (no copy when the file is missing).
  2. For each of the 7 events in the P17 order, the pa group is appended as the last element of `hooks.<Event>`. A missing event array is created at the end of `hooks`; a missing `hooks` object is created at the end of the root object. Nothing else changes: every other key, group and handler keeps its value and its place, and the key order of every object is kept. No entry of another tool is removed or changed (the 0.25 hooks stay). No handler whose command holds `handoff-nudge` is added, and no nudge hook of any kind. The key `statusLine` is not added, changed or removed (it belongs to the switch).
  3. `settings.json` is written in the canonical form: 2-space indent, `": "` and `,` separators, no escape of non-ASCII chars or of `<`, `>`, `&`, number tokens as they were, one `\n` at the end (for the values that the harness uses this is `json.dumps(obj, indent=2, ensure_ascii=False) + "\n"` of Python). The write is a temp file in the same folder and a rename; the file keeps its mode (a new file: 0600). If `settings.json` is a link, the link stays and its target is written.
  4. `PA_CLAUDE_HOME/commands/pa.md` (P22), mode 0644; the folder is created when missing.
  5. The launchd job (P23).
  6. The record `PA_HOME/install.json` (mode 0600): `{"version":1,"mode":"capture","installed_at":"<now>","pa":"P","settings":"<abs path>","settings_existed":true,"backup":"<abs path or null>","settings_sha256_before":"<hex or null>","settings_sha256_after":"<hex>","added":[…P21],"created":{"hooks_key":false,"events":["PostToolUseFailure"]},"command_file":"<abs path>","command_sha256":"<hex>","launchd":"skipped"}`. `created` names what step 2 created; `launchd` is `skipped` or `loaded`.
  7. The doctor runs again; its result is the `doctor` of the output.
  `config.json` is not rewritten.
- P21 (install output, exit 0):

  ```json
  {"status":"applied","mode":"capture","dry_run":false,"pa":"P","settings":"<abs path>","backup":"<abs path or null>",
   "added":[{"event":"SessionStart","matcher":"startup|resume|clear|compact","command":"P hook session-start","timeout":10}, …],
   "diff":"<text>","command_file":"<abs path>","launchd":{…P23},"restart_list":[…P24],"doctor":{…P16}}
  ```

  `added` has the 7 entries in the P17 order (`matcher` null where P17 has none). `diff` = a unified diff (3 context lines; first lines `--- settings.json` and `+++ settings.json (after)`) from the canonical form of the old file to the new file; for an old file in canonical form each `-` line differs from one `+` line only by a `,` at its end. With `--dry-run` the same checks run and the same object is printed with `"status":"dry_run"`, `"dry_run":true`, `"backup":null`, the `doctor` of the preflight; nothing is written outside `logs/`: no `settings.json` change, no backup, no `commands/pa.md`, no `install.json`, no launchd call.
- P22 (`commands/pa.md`, 11.4). Exact bytes, with P replaced:

  ```
  ---
  description: Run a Plot Armor command
  ---
  Run `P $ARGUMENTS` with the Bash tool and show its output as it is.
  ```

  (4 lines, each ended by `\n`.)
- P23 (launchd). Label `com.plotarmor.nightly`; plist path `$HOME/Library/LaunchAgents/com.plotarmor.nightly.plist`. The output key `launchd` = `{"label":"com.plotarmor.nightly","plist":"<abs path>","state":"skipped|loaded|planned","plist_text":"<XML>"}`. `plist_text` is always the plist that the job has: `Label` = the label, `ProgramArguments` = `[P, "nightly"]`, `StartCalendarInterval` = `{"Hour":3,"Minute":30}`. With `PA_NO_LAUNCHD=1` the `state` is `skipped`: no file is written under `$HOME/Library` and no program is run. Without it, install writes the plist and loads it with the program `launchctl` found on PATH (`state` `loaded`; `planned` in a dry run), and uninstall unloads it and removes the plist. `pa` starts `launchctl` only by this name.
- P24 (restart list). One object for each file `PA_CLAUDE_HOME/projects/<slug>/<sid>.jsonl` (exactly one folder level; no subagent file) whose mtime is not older than 24 hours before now: `{"sid":"<sid>","transcript":"<abs path>","idle_minutes":<int>,"reason":"<text>"}`. `idle_minutes` = (now − mtime) in whole minutes, rounded down, 0 for a later mtime. Order: `idle_minutes` rising, then `transcript`. `reason` of install: `new hooks load at session start (UNVERIFIED C10); restart this chat to load the Plot Armor hooks; the pre-tool guard can then deny a tool call`. `reason` of uninstall: `removed hooks stay loaded until the session restarts (UNVERIFIED C10); restart this chat to unload the Plot Armor hooks`. `pa` never restarts, stops or signals a chat: it starts no program other than `$PA_CLAUDE_BIN --version`, `git` and, without `PA_NO_LAUNCHD=1`, `launchctl`.
- P25 (`pa uninstall`). Forms: `pa uninstall`, `pa uninstall --from-backup`; `--purge` and `--remove-md`: P4. Checks, in this order: `not_installed` (no `install.json`); for `--from-backup` then `no_backup` (the record has `backup` null, or the backup file is missing) and `settings_changed` (the SHA-256 of the present `settings.json` is not `settings_sha256_after`, or the file is missing; the object also has `"diff"`: a unified diff from the backup file to the present file). A refused uninstall changes no file outside `logs/`. There is no force flag in S4: after `settings_changed` the owner uses the plain `pa uninstall`.
  - Plain: for each recorded `added` entry, the first element of `hooks.<event>` that equals its pa group (P17) is removed; an entry with no such element goes to `missing`. An event array that is now empty and is in `created.events` is removed; a `hooks` object that is now empty with `created.hooks_key` true is removed. Nothing else changes; key order stays; the file is written as in P20 step 3. So a `settings.json` that nobody changed after the install is equal, as JSON with key order, to the file before the install, and byte-equal when that file was in canonical form. Entries and keys that were added after the install stay.
  - `--from-backup`: `settings.json` gets the bytes of the backup file (temp file and rename, mode kept).
  - Both: `commands/pa.md` is removed when its SHA-256 is `command_sha256` (else it stays: `"command_file":"kept"`); the launchd job is removed (P23; `skipped` with `PA_NO_LAUNCHD=1`); `install.json` is removed last. Every file under `PA_HOME/stores/` and `PA_HOME/backups/` stays, and no store row changes. No 0.25 entry is re-added in S4 (none was removed).
  - Output, exit 0: `{"status":"applied","from_backup":false,"removed":[…as added],"missing":[],"diff":"<text>","command_file":"removed|kept|absent","launchd":{"label":"com.plotarmor.nightly","state":"skipped"},"restart_list":[…P24]}`. `diff` as in P21, from the old file to the new file.

## LLD extract

## 0. How to read this document

- Every part is a contract: inputs, outputs, invariants, thresholds, error behaviour, logging. "MUST" is a hard requirement. A number is exact unless it says "about". Each rule is stated in one place; other sections refer to it.
- **UNVERIFIED** marks a fact that no probe or code has shown. Appendix C lists each one with its probe and the fallback.
- **Size unit.** Every size limit counts **UTF-8 bytes** of the string. (Bytes are never fewer than the UTF-16 units that Claude Code counts, so a byte limit is always safe.) A cut ends on a UTF-8 character boundary, and the `…` that marks a cut (3 bytes) counts inside the limit.
- **Time.** Stored and logged time is UTC (RFC 3339, millisecond precision). "After T" means strictly later; tests that need an order advance `PA_NOW`. The "cap day" of a UTC time is its calendar date in the time zone `PA_TZ` (default: the system zone).
- **Test seams** (every `pa` process reads them): `PA_HOME` (state folder, default `~/.local/state/plot-armor`), `PA_NOW` (RFC 3339; replaces the clock, but only when `PA_HOME` is under a scratch root (B.5); otherwise it is ignored and logged `pa_now_ignored`), `PA_TZ`, `PA_CLAUDE_HOME` (default `~/.claude`; holds `projects/`, `settings.json`, `commands/`), `PA_CLAUDE_BIN` (default `claude` on PATH; a stub in tests), `PA_EMBED_URL` (default `http://localhost:11434`), `PA_EMBED_MODEL` (default `bge-m3`), `PA_NO_LAUNCHD=1` (install and uninstall skip launchd), `PA_NO_SPAWN=1` (no detached `pa job run`; tests run jobs with `pa job run --drain`), `PA_SCRATCH_ROOTS` (colon list; replaces the B.5 scratch roots, honoured only when `PA_HOME` is under a B.5 root).
- **Gate inputs.** The blind gate 1 and gate 2 authors get sections 0 to 13, 15.2, 15.3 and Appendices A, B, C, D, E, G, I, J, K (14.1). A test of a shape that names a C probe is marked provisional and may change after the probe. The rest of sections 14 to 17 and Appendix H are for the owner and the reviewers.

### 1.3 Files

| Path under `$PA_HOME` | Content | Mode |
|---|---|---|
| the folder and every subfolder | | 0700 |
| `stores/common.db`, `stores/<project_key>.db` (+ `-wal`, `-shm`) | store files (2.1) | 0600 |
| `spool/<ulid>.json` | records a busy hook could not write (2.1) | 0600 |
| `recall/<project_key>.db`, `recall/<project_key>.lock` | recall index; `flock` lock file | 0600 |
| `logs/events.jsonl` (rotated at 10,000,000 bytes, 5 kept) | Appendix D | 0600 |
| `views/<project_key>/decisions.md` | read-only view (12.6) | 0400 |
| `backups/` | daily set `<ts>/` of every store file (14 sets kept), install, upgrade and CLAUDE.md backups | 0600 |
| `tmp/`, `migrate/` | distiller work folders; migration plan files | 0700 / 0600 |
| `config.json`, `pane.token` | Appendix G.3; 32 random bytes hex | 0600 |

`project_key(root)` = basename of root with every char outside `[A-Za-z0-9._-]` turned into `_`, cut to 40 chars, + `-` + first 8 hex chars of SHA-1(root). (Same as 0.25, so recall and views line up with old data.)

### 2.3 DDL

`blen(x)` below stands for `length(CAST(x AS BLOB))` (bytes). A column that names an entry of another file holds its full id and has no foreign key; code checks it.

**Part A: in every store file.**

```sql
CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);   -- 'project_id', 'prefix', 'project_key'

CREATE TABLE entries (
  id TEXT PRIMARY KEY, project_id INTEGER NOT NULL, num INTEGER NOT NULL UNIQUE,   -- project_id = meta project_id
  kind TEXT NOT NULL CHECK (kind IN ('rule','decision','task','dead_end','handoff')),
  text TEXT NOT NULL CHECK (blen(text) BETWEEN 1 AND 300),           -- cleaned (4.2)
  why TEXT NOT NULL DEFAULT '' CHECK (blen(why) <= 300),
  tokens TEXT NOT NULL,                  -- content tokens of text (A.1), sorted, space-joined
  neg INTEGER NOT NULL CHECK (neg IN (0,1)),   -- 1 = polarity(text) negative (A.3)
  priority TEXT NOT NULL CHECK (priority IN ('critical','important','normal')),
  status TEXT NOT NULL CHECK (status IN ('proposed','active','archived','rejected')),
  hold INTEGER NOT NULL DEFAULT 0 CHECK (hold IN (0,1)),
  trust TEXT NOT NULL CHECK (trust IN ('owner','imported','claude','tool','code')),
  origin TEXT NOT NULL CHECK (origin IN ('pa_save','distiller','guard','migration','handoff','move')),
  labels TEXT NOT NULL DEFAULT '', imported_unverified INTEGER NOT NULL DEFAULT 0,
  moved_to TEXT,                         -- full id of the copy in another file (10.3)
  created_at TEXT NOT NULL, created_sid TEXT, created_chain TEXT,
  changed_at TEXT NOT NULL, changed_chain TEXT NOT NULL,   -- last create/edge/in-place text change: a chain id,
                                                           -- or 'pane', 'distiller', 'code', 'migration'
  status_source TEXT, rev INTEGER NOT NULL DEFAULT 1,      -- handoff revision or guard-line rebuild count
  content_hash TEXT NOT NULL);                             -- sha256(kind|text|why|priority|status|hold|rev)
CREATE INDEX entries_changed ON entries(changed_at);
CREATE VIRTUAL TABLE entries_fts USING fts5(text, why, labels, content='entries', tokenize='unicode61 remove_diacritics 2');
CREATE TABLE entry_vecs (entry_id TEXT PRIMARY KEY REFERENCES entries(id), model TEXT NOT NULL,
  vec BLOB NOT NULL);                    -- 1024 × float32, unit length, of text + "\n" + why (4.7)

CREATE TABLE sources (id INTEGER PRIMARY KEY, entry_id TEXT NOT NULL REFERENCES entries(id),
  quote TEXT NOT NULL CHECK (blen(quote) BETWEEN 2 AND 300), source_id TEXT NOT NULL,
  source_kind TEXT NOT NULL CHECK (source_kind IN ('typed','popup','pane','imported','claude','tool')),
  verified INTEGER NOT NULL, created_at TEXT NOT NULL);

CREATE TABLE links (from_id TEXT NOT NULL REFERENCES entries(id), to_id TEXT NOT NULL,   -- to_id: any file
  type TEXT NOT NULL CHECK (type IN ('replaces','depends_on')), created_at TEXT NOT NULL, source TEXT NOT NULL,
  PRIMARY KEY (from_id, to_id, type), CHECK (from_id <> to_id));

CREATE TABLE conflicts (id TEXT PRIMARY KEY, new_id TEXT NOT NULL REFERENCES entries(id),
  old_id TEXT NOT NULL,                  -- this file or another file of the candidate set (4.7)
  type TEXT NOT NULL CHECK (type IN ('replace','contradiction')), score REAL NOT NULL,
  reason TEXT NOT NULL CHECK (reason IN ('explicit','polarity','numbers')),
  status TEXT NOT NULL CHECK (status IN ('open','use_new','keep_old','keep_both','moot')),   -- moot: 4.10
  opened_at TEXT NOT NULL, closed_at TEXT, close_source TEXT,
  CHECK ((status = 'open') = (close_source IS NULL)));

CREATE TABLE questions (id TEXT PRIMARY KEY, tag TEXT NOT NULL UNIQUE,
  entry_id TEXT REFERENCES entries(id), conflict_id TEXT REFERENCES conflicts(id),
  chain TEXT,                            -- 4.10 chain table; NULL = any chain of the scope
  reasons TEXT NOT NULL,                 -- JSON array of 4.10 reasons
  op TEXT,                               -- operation questions only (15.3; common file)
  strict INTEGER NOT NULL CHECK (strict IN (0,1)),   -- 1 = has a strict option, or is an operation question (4.11)
  text TEXT NOT NULL CHECK (blen(text) <= 700 OR (strict = 1 AND blen(text) <= 1300)),
  options TEXT NOT NULL,                 -- JSON array of labels (2 to 4)
  status TEXT NOT NULL CHECK (status IN ('pending','answered','moot')),
  asked_at TEXT NOT NULL, answered_at TEXT, answer TEXT, answer_source TEXT);

CREATE TABLE applied (claim TEXT PRIMARY KEY, ts TEXT NOT NULL);   -- 2.1 cross-file write

CREATE TABLE handoff_notes (entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  title TEXT NOT NULL CHECK (blen(title) BETWEEN 1 AND 80), done_so_far TEXT NOT NULL CHECK (blen(done_so_far) <= 600),
  next_step TEXT NOT NULL CHECK (blen(next_step) BETWEEN 1 AND 300), verify TEXT NOT NULL DEFAULT '' CHECK (blen(verify) <= 300),
  refs TEXT NOT NULL DEFAULT '' CHECK (blen(refs) <= 300),
  state TEXT NOT NULL CHECK (state IN ('open','done','withdrawn')), author_chain TEXT NOT NULL,
  closed_by_chain TEXT, closed_at TEXT);

CREATE TABLE autonomy_stats (id INTEGER PRIMARY KEY, kind TEXT NOT NULL, entry_id TEXT NOT NULL,
  outcome TEXT NOT NULL CHECK (outcome IN ('accept','changed','reject')), source TEXT NOT NULL, ts TEXT NOT NULL);
CREATE TABLE import_map (ledger_key TEXT NOT NULL, old_id TEXT NOT NULL, new_id TEXT NOT NULL, PRIMARY KEY (ledger_key, old_id));
CREATE TABLE import_lines (ledger TEXT NOT NULL, line_no INTEGER NOT NULL, raw TEXT NOT NULL, PRIMARY KEY (ledger, line_no));
CREATE TABLE import_proposals (entry_id TEXT PRIMARY KEY REFERENCES entries(id),   -- Fable pass (12.4)
  priority TEXT NOT NULL CHECK (priority IN ('critical','important','normal')),
  level TEXT NOT NULL CHECK (level IN ('project','all')), run_id TEXT NOT NULL, created_at TEXT NOT NULL);
```

**Part B: in the common file only.**

```sql
CREATE TABLE projects (id INTEGER PRIMARY KEY, root TEXT NOT NULL UNIQUE, prefix TEXT NOT NULL UNIQUE
  CHECK ((prefix = 'ALL' AND id = 1) OR (prefix <> 'ALL' AND prefix GLOB '[A-Z][A-Z0-9]*' AND length(prefix) BETWEEN 2 AND 6)),
  name TEXT NOT NULL, project_key TEXT NOT NULL UNIQUE,
  md_file TEXT CHECK (md_file IN ('CLAUDE.md','CLAUDE.local.md')),   -- NULL = not chosen yet (10.4)
  created_at TEXT NOT NULL);
-- id 1 = the common file: root '', prefix 'ALL', name 'all projects', project_key 'common'

CREATE TABLE owner_inputs (            -- written only by hooks, the scan and pane actions; never by a model command
  source_id TEXT PRIMARY KEY, sid TEXT NOT NULL, chain TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('typed','popup','pane')),
  words TEXT NOT NULL,                 -- owner words, cleaned and masked; '' after the 30-day purge
  question TEXT NOT NULL DEFAULT '',   -- pop-up only: question text + option labels (model-written)
  labels TEXT NOT NULL DEFAULT '',     -- pop-up only: JSON array of chosen labels
  paste_suspect INTEGER NOT NULL DEFAULT 0, text_sha TEXT NOT NULL, ts TEXT NOT NULL,
  confirmed INTEGER NOT NULL DEFAULT 0 CHECK (confirmed IN (0,1)));   -- 4.3; pane rows 1
CREATE INDEX owner_inputs_chain ON owner_inputs(chain, ts);
CREATE TABLE consumed (source_id TEXT NOT NULL, command TEXT NOT NULL, target TEXT NOT NULL, ts TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('claimed','done')), claim TEXT NOT NULL UNIQUE,   -- 2.1
  PRIMARY KEY (source_id, command, target));

CREATE TABLE chains (chain TEXT PRIMARY KEY, cycle INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL,
  forked_from TEXT, merged_into TEXT, provisional INTEGER NOT NULL DEFAULT 0);
CREATE TABLE sessions (sid TEXT PRIMARY KEY, chain TEXT NOT NULL REFERENCES chains(chain), pred_sid TEXT,
  transcript TEXT NOT NULL, cwd TEXT NOT NULL, started_at TEXT NOT NULL, ended_at TEXT, last_hook_at TEXT,   -- started_at: 9.7 rule 1; never changes
  interactive INTEGER CHECK (interactive IN (0,1)),              -- NULL = not known yet (4.3)
  distill_off INTEGER NOT NULL DEFAULT 0, distill_fail_off INTEGER, distill_fails INTEGER NOT NULL DEFAULT 0,
  last_key_moment_distill TEXT);
CREATE TABLE scan_cursors (path TEXT PRIMARY KEY, sid TEXT NOT NULL, off INTEGER NOT NULL);  -- main and subagent files
CREATE TABLE compact_marks (uuid TEXT NOT NULL, sid TEXT NOT NULL, ts TEXT NOT NULL, PRIMARY KEY (uuid, sid));  -- 9.7 rule 2; kept 30 days
CREATE TABLE chat_projects (chain TEXT NOT NULL, project_id INTEGER NOT NULL REFERENCES projects(id),
  role TEXT NOT NULL CHECK (role IN ('primary','linked','declined')), source TEXT NOT NULL, created_at TEXT NOT NULL,
  PRIMARY KEY (chain, project_id));

CREATE TABLE deliveries (chain TEXT NOT NULL, cycle INTEGER NOT NULL, item TEXT NOT NULL,   -- full entry id or question id
  content_hash TEXT NOT NULL,          -- entry: entries.content_hash; question: sha256(questions.text)
  form TEXT NOT NULL CHECK (form IN ('full','line','notice','question')),   -- 5.2
  hook TEXT NOT NULL CHECK (hook IN ('start','prompt')), receipt TEXT NOT NULL, ts TEXT NOT NULL,
  PRIMARY KEY (chain, cycle, item, content_hash));
CREATE TABLE receipts (id TEXT PRIMARY KEY, ts TEXT NOT NULL, hook TEXT NOT NULL CHECK (hook IN ('start','prompt')),
  source TEXT, sid TEXT NOT NULL, chain TEXT NOT NULL, cycle INTEGER NOT NULL, project_id INTEGER,
  bytes INTEGER NOT NULL, step INTEGER,                          -- start block: last adaptive step run (5.2)
  items TEXT NOT NULL,                                           -- JSON [[item, form, status, priority, project_id], …]
  scope TEXT NOT NULL,                                           -- JSON array: the chain's scope set at build time
  md TEXT NOT NULL DEFAULT '[]',                                 -- JSON array: project ids whose md section the session loads (5.2)
  sha256 TEXT NOT NULL, marker TEXT NOT NULL);                   -- sha256 of the printed block; marker 2.2

CREATE TABLE jobs (id TEXT PRIMARY KEY,
  type TEXT NOT NULL CHECK (type IN ('distill','scan','index_words','index_meaning','embed_entries','guard_line','chain_repair','export')),
  project_id INTEGER, sid TEXT, trigger TEXT NOT NULL,           -- JSON array of triggers (7.7)
  status TEXT NOT NULL CHECK (status IN ('queued','running','done','failed','dropped')),
  window_from INTEGER, window_to INTEGER, attempts INTEGER NOT NULL DEFAULT 0, lease_until TEXT, pid INTEGER,
  not_before TEXT, calls INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, started_at TEXT, ended_at TEXT,
  tokens_in INTEGER, tokens_out INTEGER, cost_usd REAL, result TEXT);
CREATE INDEX jobs_claim ON jobs(status, type, not_before);
CREATE TABLE cap_days (day TEXT PRIMARY KEY, calls INTEGER NOT NULL, tokens INTEGER NOT NULL);   -- 7.6

CREATE TABLE key_moments (sid TEXT NOT NULL, tool_use_id TEXT NOT NULL, ts TEXT NOT NULL,
  type TEXT NOT NULL CHECK (type IN ('commit','pr','build_fail','guard')), detail TEXT NOT NULL,
  PRIMARY KEY (tool_use_id));  -- sid = the first session that saw it
CREATE TABLE guard_blocks (tool_use_id TEXT PRIMARY KEY, project_id INTEGER NOT NULL, tool TEXT NOT NULL, guard TEXT NOT NULL,
  reason TEXT NOT NULL, shape TEXT NOT NULL, alternative TEXT, sid TEXT NOT NULL, agent_id TEXT, ts TEXT NOT NULL);

CREATE TABLE pane_actions (id TEXT PRIMARY KEY, ts TEXT NOT NULL, action TEXT NOT NULL, target TEXT NOT NULL,
  args TEXT,                             -- --value (11.2)
  before TEXT NOT NULL, after TEXT NOT NULL,   -- JSON: each touched row's fields and content_hash, before and after
  undone_by TEXT);                       -- pane action id of the undo
CREATE TABLE md_files (path TEXT PRIMARY KEY, project_id INTEGER NOT NULL, sha256 TEXT, synced_at TEXT,
  state TEXT NOT NULL CHECK (state IN ('ok','markers_bad','write_failed','scratch_guard')));   -- 10.4
```

### 3.1 States and edges (LLD lines 312 to 330)

States: `proposed`, `active`, `archived`, `rejected` (final). A proposed entry has `hold` 0 (delivered and followed, marked "(proposed)"; HLD Q3) or `hold` 1 (not delivered until the owner answers its question). A proposed hold-0 entry stays proposed until the owner confirms or rejects it (sentence, `/pa`, pane); earned autonomy (3.4) is not built in 1.0.

| Edge | Allowed actor | Evidence stored in `status_source` |
|---|---|---|
| (new) → proposed | `pa save`, distiller (hold per 4.8) | `save` |
| (new) → active | guard capture (dead_end, trust code); migration; `pa handoff write` (kind handoff); the copy of an active entry in a move (10.3) | `code`, `import:<ledger>:<line>`, `handoff`, owner source id |
| proposed → active | owner input: an answer (4.12), `confirm`, pane; 3.2 limits the surface | owner source id |
| proposed → rejected | owner input: an answer (4.12), `reject`, pane; `Use new` when the OLD entry of a conflict is proposed | owner source id |
| proposed hold 1 → proposed hold 0 | code, when the entry's question becomes `moot` and no reason remains (4.10) | `code` |
| any field back to its recorded value (also rejected → proposed) | pane undo only (11.2) | owner source id |
| proposed hold 0 → archived | the model for a non-critical task (`pa done`) | `model:<evidence>` |
| active → archived | owner input (`end`, an answer, pane); `Use new` (the old entry); the model for a non-critical task (`pa done`) and handoff (`pa handoff done`, `--withdraw`) | owner source id or `model:<evidence>` (≤ 200 bytes) |
| archived → active | owner input (`restore`); refused `replaced_by:<id>` when an active or proposed entry replaces it, or `conflicts_with:<id>` (4.6); 3.2 limits the surface | owner source id |
| priority change | owner input only (`set`, pane, an answer); 3.2 limits the surface | owner source id |
| move to another file (10.3) | owner input only (`set --scope`, `set --project`, an answer); can be refused `conflicts_with:<id>` (4.6) | owner source id |

Every edge sets `changed_at`, `changed_chain`, `status_source`, `content_hash` and logs `{"ev":"status","id","field","from","to","actor","source"}` (`field` = `status`, `hold`, `priority` or `moved_to`). A change of an active critical entry also runs md sync (10.4) after its commit.

### 10.1 Project detection and prefix

- Root: `git -C <cwd> rev-parse --path-format=absolute --git-common-dir` (timeout 2 s). If the output ends in `/.git`, root = the output without `/.git` (all worktrees of a repo share it). Otherwise (bare repo, submodule) root = `git rev-parse --show-toplevel`. If git fails, root = `cwd`.
- Parent folder: `cwd` not in a git repo and at least 2 direct child folders are git repos (example `~/CodeBase`) → the chain starts with no project.
- Prefix of a new project: the upper-case first letters of the name parts split on `-`, `_`, `.`, space, letters only (`lossless-handoff` → `LH`, `capsule-corp` → `CC`). If shorter than 2, the first 3 letters of the name; if the name has only 1 letter, that letter + `X` (`p` → `PX`). If the name has no letter, `PRJ`. A base longer than 4 letters is cut to 4. If taken (or `ALL`), append 2, 3, … 99 (total length ≤ 6). The prefix never changes once an entry exists (migration lets the owner choose first).

<!-- LLD lines 972-974 -->
### 11.4 `/pa` command and fallback

`$PA_CLAUDE_HOME/commands/pa.md` tells the model to run `pa <args>` and show the result (`/pa handoff`, `/pa list`, `/pa list --questions`, `/pa show <id>`, `/pa recall <words>`, and the sentence commands). Without mods (public users) every pane action has a sentence or `/pa` path (11.1); the status line stays; `pa doctor` reports `pane: not available`.

<!-- LLD lines 999-1040 -->

## 12. Migration from 0.25

### 12.1 Inputs

Every `decisions.md` one level under `~/.local/state/claude-handoffs/projects/` (another folder with `--from <folder>`). The plan lists every file; by default it leaves out keys starting `p12-`, `hook-probe-`, `lh-live-test-`, `agent-a`, and roots under scratch roots (B.5). The owner confirms the list.

### 12.2 `pa migrate plan` (read-only, $0)

Parses each file with grammar G1 (B.4). Writes `$PA_HOME/migrate/plan.json` and `plan.md` (masked): per ledger path, sha256, root (from the `# Project decisions: <root>` header), proposed prefix, counts by form and kind, unparsed lines with numbers, cross-project duplicate rule candidates, active projects (12.4), stale open tasks (active tasks older than 14 days), and the Fable-pass cost bound.

### 12.3 Mapping

Before G1 runs, a ` | user: "q"` suffix is split off: the last match of ` \| user: "(.*)"$` is removed from the line and q is kept.

| 0.25 line (G1 form) | 1.0 result |
|---|---|
| `act` / `nowhy` | `PREFIX-D<n>` in the project file of the ledger's root; kind = tag (no tag → decision; `sup` and `res` lines have no tag and are kind decision); status active; trust imported; `imported_unverified = 1`; `created_at` = date; priority important (rule, decision) or normal (task) until the review |
| `sup` (`SUPERSEDED by D<m>`) | status archived (`status_source` `import:superseded`); link `PREFIX-D<m> replaces PREFIX-D<n>` if D<m> exists in the same ledger, else no link (logged) |
| `res` (`RESOLVED`) | status archived, `status_source` = `import:resolved:<reason ≤ 200>` |
| the `user:` suffix | a source (kind imported, verified 0) if q is 8 to 300 bytes; else no source (logged) |
| text or why over 300 bytes | cut at a word boundary to 297 bytes + `…`; raw line kept in `import_lines` (masked) |
| same D number twice | first line wins (as 0.25 `parse_ledger`); others listed |
| unparsable | not imported; listed |

`import_map(ledger_key, old_id, new_id)` keeps the mapping. A second `pa migrate run` for a prefix that already has entries is refused (`already_imported`); use rollback first.

### 12.4 Owner review and the Fable pass (owner decision Q2)

- **Active project** = a project with an interactive main chat in the last 30 days. **Review scope:** every active imported entry of kind rule, plus an `md_target` question for each active project with a git remote (10.4). Merge candidates: rules found in more than one project with token Jaccard ≥ 0.80.
- **Step 1: the owner reviews the active projects (blocks the switch).** `pa migrate review [--project P]` first takes the project's pending `review`, `review_level` and `md_target` questions visible to this chain, then creates new `review` questions (4.10 chain table) up to 10 in all, and prints one batch: `{"batch":3,"total":24,"meter":"project md: 4,200 of 5,200 bytes","questions":[{"qid":"01J…","tag":"7f3a9c21","entry":"LH-D12","kind":"rule","text":"…","why":"…","proposed":"critical","options":["Critical","Important","Normal","End"]}]}`; `proposed` = the 4.9 default (code only), else null. The model asks them with `pa ask` as pop-ups (at most 4 questions per AskUserQuestion call); review options are strict, so only pop-up answers apply (4.11).
- After a `Critical`, `Important` or `Normal` answer, a `review_level` question follows if the entry is a merge candidate or `import_proposals.level` = `all`. `All projects` = a merge (10.3): the common-file entry gets the answered priority, status active, trust imported, `imported_unverified = 1`, the answer as `status_source`.
- **Step 2: the Fable pass** (any time after step 1). `pa migrate fable-pass` first asks an `operation` question (15.3): `run the Fable pass over {n} imported rules and decisions of {p} inactive projects in {c} calls; cost at most {0.50 × c} USD.` After `Proceed`: input = the unreviewed imported rule and decision entries of inactive projects, 100 per call, as lines `- {id} [{kind}] {text} | why: {why}` after the Appendix K prompt, which carries up to 120 of the owner's step-1 answers as examples (≤ 30,000 bytes). Call: the 7.4 command with `--model {config.priority_pass_model}` (C25) and `--max-budget-usd 0.50`, the 7.4 env, cwd and recursion guard, timeout 300 s. Output: the J.3 envelope; `result` = JSON lines `{"id":"LH-D12","priority":"critical|important|normal","level":"project|all"}`. Each valid line (an id of this batch, valid values) writes `import_proposals` (a rerun replaces the rows); the first line per id wins; invalid, unknown or missing lines leave the entry with no row and are counted. A failed call (J.3 failure rules) leaves its batch with no rows. Log `fable_pass` per batch.
- **Step 3: the owner reviews the Fable proposals.** `pa migrate review --proposals [--project P]` gives the same batches for inactive projects, with `proposed` = `import_proposals.priority` and the proposed level. A dormant project with no review yet also gets its batch at its first chat. Until reviewed, imported rules stay important in their project file (no md line).
- These answers are the activation sources that I8 needs. A review answer does not clear `imported_unverified`; only a verified owner quote does (4.7).
- **Switch condition** (the one rule; 15.2): in every active project, every imported rule has a `review` answer or is archived, and no `review`, `review_level` or `md_target` question of it is pending. `pa migrate status` prints `{"ledgers","rules_total","rules_reviewed","active_projects_unreviewed":[…],"switch_ready":true|false}`.
- Stale tasks: listed once per project; the owner picks which to close.

### 12.5 Run

1. Backup (rule D6): tar of the 0.25 state folder to `$PA_HOME/backups/lh025-<ts>.tar` (verified by listing) and a copy of `settings.json`.
2. Import in batches of 50 entries per transaction (hooks may run; they wait or spool). 0.25 stays live until the switch (15.2); the switch imports the delta.
3. After: each source sha256 unchanged; per ledger imported + unparsed + duplicates = parsed lines. Log `migrate` per ledger.

<!-- LLD lines 1142-1162 -->
### 15.2 Install, review, switch (one order)

The steps run in this order; each refuses to start before the one above is done (`wrong_stage`; `pa migrate status` and `config.mode` show the stage).

1. `pa migrate plan` (12.2; read-only, $0). The owner confirms the ledger list.
2. `pa migrate run` (12.5): backup, import into the project files. 0.25 stays live.
3. `pa install --capture` (`config.mode = "capture"`):
   1. `pa doctor` preflight (G.1).
   2. Back up `settings.json` to `$PA_HOME/backups/settings-<ts>.json`.
   3. Add the hooks of 1.2 (exact command `<abs path>/pa hook <event>`), `commands/pa.md`, launchd `com.plotarmor.nightly` at 03:30 (skipped with `PA_NO_LAUNCHD=1`). In capture mode the hooks record sessions, chains and owner inputs and run the PreToolUse guard, but print no block, queue no distill job and write no md section; the 0.25 hooks stay.
   4. `pa doctor` again; print the settings diff and a per-chat restart list with reasons and idle times (never restarts chats; whether running sessions pick up hooks: UNVERIFIED, C10). Never adds a nudge hook.
4. Review (12.4 step 1) in an interactive chat: pop-ups need the capture hooks.
5. `pa install --switch` (`config.mode = "live"`): refused `unreviewed_rules` unless the 12.4 switch condition holds, and refused `op_not_confirmed` without a `Proceed` answer to its `operation` question (15.3). Then: import the 0.25 delta (ledger lines added or changed since step 2, mapped by 12.3; a new active rule of an active project makes the switch stop again at step 4); record and remove the 0.25 entries whose command contains `postcompact-inject.py`, `precompact-handoff.py` or `recall.py session-end` (their files stay); set the status line (11.3); run md sync for every file with critical entries; print the diff and the restart list again.
6. Fable pass and the rest of the review (12.4 steps 2 and 3): after the switch, at the owner's pace.

`pa uninstall [--from-backup] [--purge] [--remove-md]`: removes exactly the `pa` entries and re-adds the recorded 0.25 entries; restores the status line; removes `commands/pa.md` and the launchd job. `--from-backup` restores the whole saved file instead. The store files are kept unless `--purge`; the md sections stay unless `--remove-md`; each of these two needs its own `operation` question (15.3).

### 15.3 Owner binding of operations

A paid run (the Fable pass), the switch, the ledger overwrite of rollback, `--purge` and `--remove-md` change money, the live setup or data that cannot come back. Each such command first creates an `operation` question (4.10; common file; `op` = the operation name plus its key numbers) and returns `asked`. The model asks it with `pa ask` as a pop-up. The command then runs with `--confirm <qid>` only when that question has an applied `Proceed` answer from a pop-up (strict, 4.11) less than 30 minutes old, for the same `op` text; the run consumes it (`consumed` key `(source_id, 'op', op)`), so one answer allows one run. Else refused `op_not_confirmed`. The `--confirm-cost` flag of v5 is gone: a model could pass it.


<!-- LLD lines 1228-1262 -->

### 13. Runtime invariants, row I4 (LLD line 1064)

| # | Invariant | Checked from |
|---|---|---|
| I4 | Every active rule and decision has a source with `verified = 1` and kind typed, popup or pane (an accepted answer counts, 4.12), unless `imported_unverified = 1`. | entries, sources |

## Appendix B. 0.25 rules copied into this design

Regexes are Python `re` syntax as in 0.25. Go RE2 has no look-around: implement `(?<![…])X` as "X where the char before is not in the class or is the start", and `(?!…)` likewise.

B.1 Secret patterns (kind, regex, group masked: 0 = whole match):

| Kind | Regex | Group |
|---|---|---|
| aws | `(?<![A-Za-z0-9_-])(?:AKIA\|ASIA)[0-9A-Z]{16}` | 0 |
| github | `(?<![A-Za-z0-9_-])gh[pousr]_[A-Za-z0-9]{20,}` | 0 |
| github | `(?<![A-Za-z0-9_-])github_pat_[A-Za-z0-9_]{20,}` | 0 |
| slack | `(?<![A-Za-z0-9_-])xox[abprs]-[A-Za-z0-9-]{10,}` | 0 |
| anthropic | `(?<![A-Za-z0-9_-])sk-ant-[A-Za-z0-9_-]{16,}` | 0 |
| openai | `(?<![A-Za-z0-9_-])sk-[A-Za-z0-9_-]{16,}` | 0 |
| google | `(?<![A-Za-z0-9_-])AIza[0-9A-Za-z_-]{35}` | 0 |
| jwt | `(?<![A-Za-z0-9_-])eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+` | 0 |
| pem | `-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----(?:[^-]\|-(?!----))*-----END [A-Z0-9 ]{0,40}PRIVATE KEY-----` | 0 |
| url | `(?i)\b[a-z][a-z0-9+.-]{1,20}://[^\s/:@]{1,100}:([^\s/@]{3,200})@` | 1 |
| secret | `(?i)\bauthorization["']?\s*[:=]\s*["']?(?:bearer\|basic)\s+([A-Za-z0-9._~+/=-]{8,})` | 1 |
| stripe | `(?<![A-Za-z0-9_-])(?:[sr]k\|pk)_(?:live\|test)_[A-Za-z0-9]{16,}` | 0 |
| stripe | `(?<![A-Za-z0-9_-])whsec_[A-Za-z0-9]{24,}` | 0 |
| gitlab | `(?<![A-Za-z0-9_-])gl(?:pat\|dt\|rt\|cbt\|ptt)-[A-Za-z0-9_-]{20,}` | 0 |
| huggingface | `(?<![A-Za-z0-9_-])hf_[A-Za-z0-9]{30,}` | 0 |
| telegram | `(?<![0-9A-Za-z])\d{8,10}:AA[A-Za-z0-9_-]{33}(?![A-Za-z0-9_-])` | 0 |
| slack | `https://hooks\.slack\.com/(?:services\|workflows\|triggers)/([A-Za-z0-9/_-]{20,})` | 1 |
| cookie | `(?i)\b(?:set-)?cookie["']?[ \t]*:[ \t]*([^\n"']{8,2000})` | 1 |
| cli | `\b(?:mysql\|mysqldump\|mysqladmin\|mariadb)\b[^\n\|;&]{0,200}?\s-p([^\s"']{3,200})` | 1 |
| cli | `\bcurl\b[^\n\|;&]{0,300}?\s(?:-u\|--user)[ =]+["']?[^\s:"']{1,100}:([^\s"']{3,200})` | 1 |
| secret | `(?i)\b(?:password\|passwd\|passphrase\|passcode)[ \t]+(?:is\|was\|:\|=>\|->)[ \t]+["'\x60]?([^\s"'\x60,;]{8,200})` | 1 |
| secret | `(?i)(?:password\|passwd\|passphrase\|secret(?:[_-]?key)?\|token\|api[_-]?key\|apikey\|access[_-]?key\|private[_-]?key)["']?\s*[:=][ \t]*(?:bearer[ \t]+)?("[^"\n]{1,200}"\|'[^'\n]{1,200}'\|[^\s"'\x60,;]+)` | 1 |

(`\|` is a table escape for `|`; `\x60` is a backtick.) For kind `secret`, a quoted value is masked inside its quotes, and the value must pass B.2. A span already starting with `[REDACTED` or `[redacted]` is skipped. Overlapping spans: sort by start, then longest first; a span that overlaps an earlier one joins it and takes the earlier kind; at an equal start and length the first table row wins (`sk-ant-…` gives `anthropic`). Mask: `[REDACTED:<kind>]`.

B.2 Value filter (`_value_ok`): true when the value has 8+ chars, is not only digits, does not fully match `[A-Za-z_.]+`, does not match `[A-Za-z_][\w.]*[(\[]` at its start, and does not fully match `\$\{?\w+\}?|<[A-Za-z_ -]*>|\{\{.*\}\}`.


<!-- LLD lines 1265-1273 -->
B.4 Grammars. `DATE` = `\d{4}-\d{2}-\d{2}`. G1 (decisions line), tried in this order after trimming (blank lines and lines starting `#` or `<!--` are skipped):
- `res`: `^- D(\d+) \[(DATE)\] RESOLVED \[(DATE)\]: (.+?) \| was: (.+)$`
- `sup`: `^- D(\d+) \[(DATE)\] SUPERSEDED by D(\d+) \[(DATE)\]: (.+?) \| because: (.+)$`
- `act`: `^- D(\d+) \[(DATE)\] (.+?) \| why: (.+)$`; else `nowhy`: `^- D(\d+) \[(DATE)\] (.+)$`
- tag at the start of the act/nowhy text: `^\[(rule|decision|task)\] `; a line whose text (after the tag) matches `^(?:SUPERSEDED|RESOLVED|[A-Z]{2,}(?: \[|:| \d{4}-\d{2}-\d{2}))` is malformed; an id < 1 is malformed.
G2 (recall hit id): `^([A-Za-z0-9_-]+)(?:/([A-Za-z0-9_-]+))?:(\d+)$` = session prefix, optional agent prefix, line number.

B.5 Scratch sessions: scratch roots = `/tmp`, `/private/tmp`, `/var/folders`, `/private/var/folders`, `$TMPDIR` (real paths). A session is scratch if its `cwd` or its project root is under a root, or the basename matches `^(lhbench|lhoo)-[0-9]{8}T[0-9]{6}-|^handoff-canary-`. If `PA_HOME` itself is under a scratch root (tests), nothing is skipped.


<!-- LLD lines 1276-1307 -->

## Appendix J. Fixture formats (gate inputs; provisional shapes name their probe)

**J.1 Transcript records.** One JSON object per line in `$PA_CLAUDE_HOME/projects/<slug>/<sid>.jsonl`. Subagent file: `<slug>/<sid>/subagents/agent-<agentId>.jsonl` (main sid in the path). Fields not shown are ignored.
- Typed: `{"type":"user","uuid":"u1","parentUuid":null,"sessionId":"S","timestamp":"2026-12-02T10:00:00.000Z","cwd":"/r","promptId":"p1","entrypoint":"cli","promptSource":"typed","origin":{"kind":"human"},"message":{"role":"user","content":"make D42 critical"}}` (`promptId`: C4). A desktop owner record has `"entrypoint":"claude-desktop","promptSource":"sdk"` and the same `origin`.
- Headless run (not owner input, 4.3): the same shape with `"entrypoint":"sdk-cli"` and no `origin`; an agent's run inside a desktop chat: `"entrypoint":"claude-desktop","promptSource":"sdk"` and no `origin`. A task notification has `"origin":{"kind":"task-notification"}`.
- Tool use: `{"type":"assistant","uuid":"a1","parentUuid":"u1","sessionId":"S","timestamp":"…","cwd":"/r","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"git commit -m x"}}]}}`
- Tool result (paired by `tool_use_id` = `id`): `{"type":"user","uuid":"u2","parentUuid":"a1","sessionId":"S","timestamp":"…","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","is_error":false,"content":"[main abc] x"}]}}`
- Guard block: as the tool result, with `"is_error":true` and content `"PreToolUse:Bash hook error: BLOCKED by dcg …"`.
- Pop-up answer: a tool result record plus `"toolUseResult":{"questions":[{"question":"Save LH-D42 as critical? \"…\" [q:7f3a9c21]","header":"Plot Armor","multiSelect":false,"options":[{"label":"Save as critical","description":""},{"label":"Save as important","description":""},{"label":"Do not save","description":""}]}],"answers":{"Save LH-D42 as critical? \"…\" [q:7f3a9c21]":"Save as critical"},"annotations":{}}`. Multi-select answers are joined by `, `; a free-text answer is the typed text.
- Continuation: `{"type":"system","subtype":"compact_boundary","uuid":"b1","parentUuid":null,"logicalParentUuid":"bff23605-fd94-4041-abda-e4f3efa3e769","sessionId":"S2","timestamp":"…","compactMetadata":{"trigger":"auto"}}`
- Successor head (9.7 rules 1 and 4): metadata records, then the leading boundary (the continuation record above; it often has the `uuid` and `timestamp` of the predecessor's last boundary), then copied records (the same `uuid` values as in the predecessor; their `sessionId` is the successor's or the predecessor's and is ignored), then the successor's own records. The metadata records before the leading boundary can be larger than 64 KB (P1 review: up to 183 KB). A rule 4 fixture gives each file a first-seen time: a `sessions.started_at` row, or the file creation order (birth time); with both, the earlier one counts. "Not known" needs no fixture: it acts as "earlier" (rule 4 step b). A copy of S in a fixture holds records of S whose `timestamp` is later than S's `sessions.started_at`. The leading boundary counts in the run.
- Metadata: `{"type":"ai-title","sessionId":"S","aiTitle":"…"}` (any `type` that is not `user`, `assistant` or `system`).
- Delivered context: `{"type":"attachment","uuid":"x1","sessionId":"S","timestamp":"…","attachment":{"type":"hook_additional_context","hookEvent":"SessionStart","content":["<block>"]}}` (field names provisional, C5a; 5.6 and I18 read it).

**J.2 Hook and status line stdin.** Every hook event has `session_id`, `transcript_path`, `cwd`, `hook_event_name`. A subagent event also has `agent_id` and `agent_type` (C13).
- SessionStart: `+ "source":"startup|resume|clear|compact"`. A `/clear` may keep the `session_id` of the old chain (C5b; 9.7 rule 7).
- UserPromptSubmit: `+ "prompt":"make D42 critical","prompt_id":"p1"` (`prompt_id`: C4). No hook stdin has `origin`; 4.3 rule (b) reads the transcript.
- PostToolUse Bash: `+ "tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":"…"},"tool_response":{"stdout":"…","stderr":"","interrupted":false}`
- PostToolUse AskUserQuestion: `+ "tool_name":"AskUserQuestion","tool_use_id":"toolu_2","tool_input":{"questions":[…as J.1]},"tool_response":{"questions":[…],"answers":{"<question>":"<label>"}}` (C3)
- PreToolUse: `+ "tool_name":"Bash|Write|Edit|Task|Agent","tool_use_id":"toolu_4","tool_input":{…}` (Task/Agent: `{"prompt":"…","description":"…"}`; C23).
- PostToolUseFailure: `+ "tool_name":"Bash","tool_use_id":"toolu_3","tool_input":{"command":"…"},"error":"PreToolUse:Bash hook error: BLOCKED by dcg …","is_interrupt":false` (C1)
- PreCompact: `+ "trigger":"auto|manual","custom_instructions":""`
- SessionEnd: `+ "reason":"clear|logout|prompt_input_exit|other"`
- Status line (`pa statusline`): `{"session_id":"S","transcript_path":"…","cwd":"/r"}`; other fields are ignored.


<!-- LLD lines 1468-1480 -->
**J.6 0.25 ledger sample** (`decisions.md`, one line per G1 form):

```
# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fixed in PR 12 | was: fix the build
- D5 [2026-11-08] [task] write the README
```

D1 is `act` with a `user:` suffix (12.3), D2 `sup`, D3 `act`, D4 `res`, D5 `nowhy`.

---

# Part 3. The visible helper and the visible example tests (the test author may copy them)

## 3.1 `pa_harness.py`

```python
"""Shared helper of the visible example tests of the pa binary (Plot Armor S1).

Rules: .zenkai/plot-armor-core/contract.md section 3. Python 3 standard library only.
The binary under test is the file that env PA_BIN names. No test builds it.
"""
import hashlib
import json
import os
import re
import shutil
import sqlite3
import stat
import subprocess
import tempfile
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def mode(path):
    return stat.S_IMODE(os.stat(path).st_mode)


class PaCase(unittest.TestCase):
    """One temp folder T per test: T/pa (PA_HOME), T/claude (PA_CLAUDE_HOME), T/home (HOME), T/work (cwd)."""

    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin)):
            self.fail("PA_BIN does not name the pa binary")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-gate-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        for d in (self.claude, self.fake_home, self.work):
            os.makedirs(d)

    # ---- running the binary -------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {
            "PATH": os.environ.get("PATH", ""),
            "PA_HOME": self.home,
            "PA_CLAUDE_HOME": self.claude,
            "HOME": self.fake_home,
            "PA_NOW": now,
            "PA_NO_SPAWN": "1",
            "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_CONFIG_NOSYSTEM": "1",
        }
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, **extra):
        """Run pa. Returns (exit code, stdout, stderr)."""
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=30)
        return p.returncode, p.stdout, p.stderr

    def pa_json(self, *args, **kw):
        code, out, err = self.pa(*args, **kw)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout is not one JSON value (exit %d)" % code)

    # ---- files ----------------------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self, root):
        return os.path.join(self.home, "stores", project_key(root) + ".db")

    def rows(self, db, sql, args=()):
        con = sqlite3.connect(db)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def execute(self, db, sql, args=()):
        con = sqlite3.connect(db)
        try:
            con.execute(sql, args)
            con.commit()
        finally:
            con.close()

    def events(self, ev=None):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        out = []
        with open(path, encoding="utf-8") as f:
            for line in f:
                if line.strip():
                    out.append(json.loads(line))
        return [e for e in out if ev is None or e.get("ev") == ev]

    # ---- fixtures -------------------------------------------------------------
    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True,
                       env=self.env(), timeout=30)
        return root

    def seed_entry(self, db, entry_id, project_id, num, text, kind="rule", status="active",
                   priority="important", **cols):
        row = {
            "id": entry_id, "project_id": project_id, "num": num, "kind": kind, "text": text,
            "why": "seeded", "tokens": "seed", "neg": 0, "priority": priority, "status": status,
            "hold": 0, "trust": "imported", "origin": "migration", "created_at": NOW_MS,
            "changed_at": NOW_MS, "changed_chain": "migration", "content_hash": "0" * 64,
        }
        row.update(cols)
        keys = list(row)
        self.execute(db, "INSERT INTO entries (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def seed_project(self, root, prefix, project_id=2):
        """Register a project in the common file and make its store file (part A tables, no FTS table)."""
        common = self.common_db()
        key = project_key(root)
        self.execute(common, "INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (?,?,?,?,?,?)",
                     (project_id, root, prefix, os.path.basename(root), key, NOW_MS))
        src = sqlite3.connect(common)
        try:
            version = src.execute("PRAGMA user_version").fetchone()[0]
            ddl = [r[0] for r in src.execute(
                "SELECT sql FROM sqlite_master WHERE type='table' AND name IN (%s)" % ",".join("?" * len(PART_A)),
                PART_A).fetchall()]
        finally:
            src.close()
        db = self.project_db(root)
        con = sqlite3.connect(db)
        try:
            for sql in ddl:
                con.execute(sql)
            con.executemany("INSERT INTO meta (k, v) VALUES (?, ?)",
                            [("project_id", str(project_id)), ("prefix", prefix), ("project_key", key)])
            con.execute("PRAGMA user_version = %d" % version)
            con.commit()
        finally:
            con.close()
        os.chmod(db, 0o600)
        return db

    def transcript(self, sid, records, slug="-r"):
        folder = os.path.join(self.claude, "projects", slug)
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, sid + ".jsonl")
        with open(path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(r) + "\n")
        return path

    def typed_record(self, sid, cwd, text, prompt_id="p1", uuid="u1", ts=NOW_MS):
        return {"type": "user", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ts,
                "cwd": cwd, "promptId": prompt_id, "entrypoint": "cli", "promptSource": "typed",
                "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}

    def hook_prompt(self, sid, cwd, transcript_path, text, prompt_id="p1", now=NOW):
        stdin = json.dumps({"session_id": sid, "transcript_path": transcript_path, "cwd": cwd,
                            "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id})
        return self.pa("hook", "prompt", cwd=cwd, stdin=stdin, now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def typed_owner_input(self, sid, root, text, prompt_id="p1"):
        """A typed owner message: the transcript record and its prompt hook."""
        path = self.transcript(sid, [self.typed_record(sid, root, text, prompt_id)])
        code, out, _ = self.hook_prompt(sid, root, path, text, prompt_id)
        self.assertEqual(code, 0)
        self.assertEqual(out, "")
        return path
```

## 3.2 `test_f28_1_example.py`

```python
"""Example test of step 1 of f28-guard-pins (contract clauses P1-A, P1-B, P1-C; rulings F28-H1 to F28-H5).

`pa migrate run` holds each imported rule and decision for the owner review: the row is `proposed`
with `imported_unverified = 1` (owner decision D191; it replaces "status active" of LLD 12.3).

1. The rows of an import: an `act` or `nowhy` line of kind rule or decision is proposed, hold 0, trust
   imported, priority important; a task stays active; a SUPERSEDED or RESOLVED line stays archived.
   The binary before this work writes the rule and the decision as active.
2. `pa migrate status` counts a held rule as an imported rule that waits for its review.
3. The start block of a later chat shows the held rule with the mark ` (proposed)` and counts it as
   proposed in its title. The binary before this work shows it as an active rule with no mark.
"""
import hashlib
import json
import os
import re
import unittest

from pa_harness import NOW, PaCase

SID = "sess-f28-0003"
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")

LINES = """- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fixed in PR 12 | was: fix the build
- D5 [2026-11-08] [task] write the README
- D6 [2026-11-09] keep the changelog short
"""


def content_hash(kind, text, why, priority, status, hold=0, rev=1):
    raw = "%s|%s|%s|%s|%s|%d|%d" % (kind, text, why, priority, status, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    with open(path, "rb") as f:
        return f.read()


def write(path, data):
    with open(path, "wb") as f:
        f.write(data)


class F28Case(PaCase):
    """Harness rules of contract section 3: stubs first on PATH, PA_NO_LAUNCHD=1, a temp HOME."""

    def setUp(self):
        super().setUp()
        self.bin = os.path.realpath(self.bin)
        self.bin_dir = os.path.join(self.t, "bin")
        self.calls = os.path.join(self.t, "calls")
        os.makedirs(self.bin_dir)
        os.makedirs(self.calls)
        self.stub("claude", 'echo "2.1.326 (Claude Code)"')
        for name in STUBS:
            self.stub(name, "exit 0")
        self.state = os.path.join(self.fake_home, ".local", "state", "claude-handoffs")
        self.settings = os.path.join(self.claude, "settings.json")
        self.command = os.path.join(self.claude, "commands", "pa.md")
        self.record = os.path.join(self.home, "install.json")
        self.backups = os.path.join(self.home, "backups")

    def stub(self, name, body):
        path = os.path.join(self.bin_dir, name)
        with open(path, "w", encoding="utf-8") as f:
            f.write('#!/bin/sh\necho "$@" >> "%s/%s"\n%s\n' % (self.calls, name, body))
        os.chmod(path, 0o755)

    def env(self, now=NOW, **extra):
        e = super().env(now, **extra)
        e["PATH"] = self.bin_dir + ":" + e["PATH"]
        e.setdefault("PA_NO_LAUNCHD", "1")
        e.setdefault("PA_CLAUDE_BIN", os.path.join(self.bin_dir, "claude"))
        return e

    def assert_no_stub_ran(self):
        for name in STUBS:
            self.assertFalse(os.path.exists(os.path.join(self.calls, name)), name + " was run")
        self.assertFalse(os.path.exists(os.path.join(self.fake_home, "Library")))

    def ledger(self, key, content):
        folder = os.path.join(self.state, "projects", key)
        os.makedirs(folder, exist_ok=True)
        write(os.path.join(folder, "decisions.md"), content.encode("utf-8"))

    def plan(self, *args):
        """pa migrate plan; returns the hash of its sha256 line."""
        code, out, _ = self.pa("migrate", "plan", *args)
        self.assertEqual(code, 0)
        found = re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out)
        self.assertEqual(len(found), 1, "one sha256 line")
        return found[0]

    def tree(self, folder):
        """The tree dump of contract section 3: {relative path: bytes, or the link target of a link}.

        A store file (*.db) and its side files (-wal, -shm) are left out: a test compares rows, not bytes.
        """
        out = {}
        for base, dirs, files in os.walk(folder):
            for name in sorted(dirs + files):
                path = os.path.join(base, name)
                rel = os.path.relpath(path, folder)
                if name.endswith((".db", "-wal", "-shm")):
                    continue
                if os.path.islink(path):
                    out[rel] = "link:" + os.readlink(path)
                elif os.path.isfile(path):
                    out[rel] = read(path)
        return out

    def row_dump(self):
        """The row dump of contract section 3: the rows of every table of every stores/*.db file."""
        stores = os.path.join(self.home, "stores")
        dump = {}
        for name in sorted(os.listdir(stores)):
            if not name.endswith(".db"):
                continue
            db = os.path.join(stores, name)
            tables = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                   "AND name NOT LIKE 'entries_fts%' AND name NOT LIKE 'sqlite_%'")]
            dump[name] = {t: sorted(repr(sorted(r.items())) for r in self.rows(db, "SELECT * FROM %s" % t))
                          for t in sorted(tables)}
        return dump


class F28Step1Example(F28Case):
    def fixture(self, live=False):
        if live:  # the test writes config.json before the first pa run (S2 ruling T1)
            os.makedirs(self.home, mode=0o700)
            write(os.path.join(self.home, "config.json"), b'{"mode":"live"}')
            os.chmod(os.path.join(self.home, "config.json"), 0o600)
        self.root = self.git_root("r")
        self.ledger("r-key", "# Project decisions: %s\n%s" % (self.root, LINES))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan())
        self.assertEqual((code, got["status"], got["ledgers"][0]["imported"]), (0, "applied", 6))
        self.prefix = got["ledgers"][0]["prefix"]
        self.db = self.project_db(self.root)

    def test_p1_imported_rules_and_decisions_are_proposed(self):
        self.fixture()
        want = {  # num: (kind, text, why, status, priority)
            1: ("rule", "No Claude traces in git", "owner rule", "proposed", "important"),
            2: ("decision", "use port 8080", "", "archived", "important"),
            3: ("decision", "use port 9090", "8080 is taken", "proposed", "important"),
            4: ("decision", "fix the build", "", "archived", "important"),
            5: ("task", "write the README", "", "active", "normal"),
            6: ("decision", "keep the changelog short", "", "proposed", "important"),
        }
        rows = {r["num"]: r for r in self.rows(self.db, "SELECT * FROM entries")}
        self.assertEqual(sorted(rows), sorted(want))
        for num, (kind, text, why, status, priority) in want.items():
            r = rows[num]
            self.assertEqual((r["id"], r["kind"], r["text"], r["why"], r["status"], r["priority"]),
                             ("%s-D%d" % (self.prefix, num), kind, text, why, status, priority), num)
            self.assertEqual((r["hold"], r["trust"], r["origin"], r["imported_unverified"], r["rev"], r["changed_chain"]),
                             (0, "imported", "migration", 1, 1, "migration"), num)
            self.assertEqual(r["content_hash"], content_hash(kind, text, why, priority, status), num)
        self.assertEqual((rows[1]["status_source"], rows[3]["status_source"], rows[2]["status_source"]),
                         (None, None, "import:superseded"))
        # The imported quote stays an unverified source; no question is made for a held row.
        self.assertEqual(self.rows(self.db, "SELECT entry_id, source_kind, verified FROM sources"),
                         [{"entry_id": self.prefix + "-D1", "source_kind": "imported", "verified": 0}])
        self.assertEqual(self.rows(self.db, "SELECT id FROM questions"), [])

    def test_p1_status_counts_a_held_rule(self):
        self.fixture()
        code, got = self.pa_json("migrate", "status")
        self.assertEqual((code, got["import_done"], got["rules_total"], got["rules_reviewed"], got["switch_ready"]),
                         (0, True, 1, 0, False))
        # An interactive chat of the last 30 days makes the project active: its held rule is not reviewed.
        path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there")])
        self.assertEqual(self.hook_prompt(SID, self.root, path, "hello there")[0], 0)
        self.assertEqual(self.pa_json("migrate", "status")[1]["active_projects_unreviewed"], [self.prefix])

    def test_p1_start_block_shows_the_held_rule_as_proposed(self):
        self.fixture(live=True)
        path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there")])
        stdin = json.dumps({"session_id": SID, "transcript_path": path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now="2026-12-02T10:01:00Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        block = json.loads(out)["hookSpecificOutput"]["additionalContext"]
        lines = block.split("\n")
        self.assertIn(" · 0 critical · 1 active · 3 proposed · PA-R", lines[0])
        self.assertIn("- %s-D1 [rule] No Claude traces in git (proposed)" % self.prefix, lines)
        self.assertIn("- %s-D3 [decision] use port 9090 (proposed)" % self.prefix, lines)
        self.assertEqual([l for l in lines if l.startswith("- %s-D5 " % self.prefix) and "(proposed)" in l], [])


if __name__ == "__main__":
    unittest.main()
```

## 3.3 `test_f28_2_example.py`

```python
"""Example test of step 2 of f28-guard-pins (contract clauses P2-A, P2-B, P2-C, P2-D, P2-H; rulings F28-U1 to F28-U6).

`pa uninstall` acts only on the paths that it computes itself: settings.json and commands/pa.md under
PA_CLAUDE_HOME. A record (install.json) that names another path is refused with
`install_record_mismatch`, and the refusal changes no file. With `--from-backup` the backup of the
record, with links resolved, must be a regular file directly in PA_HOME/backups.

1. A record whose `settings` names another file: `pa uninstall --from-backup` refuses. The binary
   before this work writes the backup bytes over that file.
2. The same record with the plain form: `pa uninstall` refuses. The binary before this work rewrites
   that file.
3. A record whose `command_file` names another file with a matching `command_sha256`: `pa uninstall`
   refuses. The binary before this work deletes that file.
4. A record whose `backup` is a link in PA_HOME/backups to a file outside it: `pa uninstall
   --from-backup` refuses. The binary before this work writes the outside bytes into settings.json.
5. An honest record, but settings.json itself was replaced by a link to another file (owner decision
   D24, ruling F28-U6): both forms refuse, and the link and its target stay as they are. The binary
   before this work writes through the link into that file.
6. An honest record, but the folder `commands` was replaced by a link to another folder that holds a
   pa.md, with a matching `command_sha256` (ruling D33, F28-U6): `pa uninstall` refuses. The binary
   before this work deletes the pa.md of that other folder.
"""
import hashlib
import json
import os
import re
import unittest

from pa_harness import NOW, PaCase

LATER = "2026-12-02T11:00:00Z"
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")

SAMPLE = """# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D3 [2026-11-08] [task] write the README
"""


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    with open(path, "rb") as f:
        return f.read()


def write(path, data):
    with open(path, "wb") as f:
        f.write(data)


def old_settings():
    """A settings.json of the owner from before the install."""
    return {"permissions": {"allow": ["Bash(ls:*)"]}, "model": "opus",
            "hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [
                {"type": "command", "command": "/usr/local/bin/dcg", "timeout": 5}]}]}}


class F28Case(PaCase):
    """Harness rules of contract section 3: stubs first on PATH, PA_NO_LAUNCHD=1, a temp HOME."""

    def setUp(self):
        super().setUp()
        self.bin = os.path.realpath(self.bin)
        self.bin_dir = os.path.join(self.t, "bin")
        self.calls = os.path.join(self.t, "calls")
        os.makedirs(self.bin_dir)
        os.makedirs(self.calls)
        self.stub("claude", 'echo "2.1.326 (Claude Code)"')
        for name in STUBS:
            self.stub(name, "exit 0")
        self.state = os.path.join(self.fake_home, ".local", "state", "claude-handoffs")
        self.settings = os.path.join(self.claude, "settings.json")
        self.command = os.path.join(self.claude, "commands", "pa.md")
        self.record = os.path.join(self.home, "install.json")
        self.backups = os.path.join(self.home, "backups")

    def stub(self, name, body):
        path = os.path.join(self.bin_dir, name)
        with open(path, "w", encoding="utf-8") as f:
            f.write('#!/bin/sh\necho "$@" >> "%s/%s"\n%s\n' % (self.calls, name, body))
        os.chmod(path, 0o755)

    def env(self, now=NOW, **extra):
        e = super().env(now, **extra)
        e["PATH"] = self.bin_dir + ":" + e["PATH"]
        e.setdefault("PA_NO_LAUNCHD", "1")
        e.setdefault("PA_CLAUDE_BIN", os.path.join(self.bin_dir, "claude"))
        return e

    def assert_no_stub_ran(self):
        for name in STUBS:
            self.assertFalse(os.path.exists(os.path.join(self.calls, name)), name + " was run")
        self.assertFalse(os.path.exists(os.path.join(self.fake_home, "Library")))

    def ledger(self, key, content):
        folder = os.path.join(self.state, "projects", key)
        os.makedirs(folder, exist_ok=True)
        write(os.path.join(folder, "decisions.md"), content.encode("utf-8"))

    def plan(self, *args):
        """pa migrate plan; returns the hash of its sha256 line."""
        code, out, _ = self.pa("migrate", "plan", *args)
        self.assertEqual(code, 0)
        found = re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out)
        self.assertEqual(len(found), 1, "one sha256 line")
        return found[0]

    def tree(self, folder):
        """The tree dump of contract section 3: {relative path: bytes, or the link target of a link}.

        A store file (*.db) and its side files (-wal, -shm) are left out: a test compares rows, not bytes.
        """
        out = {}
        for base, dirs, files in os.walk(folder):
            for name in sorted(dirs + files):
                path = os.path.join(base, name)
                rel = os.path.relpath(path, folder)
                if name.endswith((".db", "-wal", "-shm")):
                    continue
                if os.path.islink(path):
                    out[rel] = "link:" + os.readlink(path)
                elif os.path.isfile(path):
                    out[rel] = read(path)
        return out

    def row_dump(self):
        """The row dump of contract section 3: the rows of every table of every stores/*.db file."""
        stores = os.path.join(self.home, "stores")
        dump = {}
        for name in sorted(os.listdir(stores)):
            if not name.endswith(".db"):
                continue
            db = os.path.join(stores, name)
            tables = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                   "AND name NOT LIKE 'entries_fts%' AND name NOT LIKE 'sqlite_%'")]
            dump[name] = {t: sorted(repr(sorted(r.items())) for r in self.rows(db, "SELECT * FROM %s" % t))
                          for t in sorted(tables)}
        return dump


class F28Step2Example(F28Case):
    def fixture(self):
        """A finished import and a real `pa install --capture` with a backup of the old settings.json."""
        write(self.settings, (json.dumps(old_settings(), indent=2) + "\n").encode("utf-8"))
        self.ledger("r-key", SAMPLE)
        self.assertEqual(self.pa("migrate", "run", "--plan", self.plan())[0], 0)
        code, self.installed = self.pa_json("install", "--capture")
        self.assertEqual((code, self.installed["status"]), (0, "applied"))
        self.assertEqual((self.installed["settings"], self.installed["command_file"]), (self.settings, self.command))
        self.assertEqual(os.path.dirname(self.installed["backup"]), self.backups)
        self.outside = os.path.join(self.t, "outside")
        os.makedirs(self.outside)

    def forge(self, **fields):
        """Write install.json again with the given fields changed, as a model with a Write tool can."""
        rec = json.loads(read(self.record))
        rec.update(fields)
        write(self.record, (json.dumps(rec, indent=2) + "\n").encode("utf-8"))

    def snapshot(self):
        """Everything that a refusal must leave as it is (contract F28-R2): files by bytes, stores by rows."""
        home = self.tree(self.home)
        home.pop(os.path.join("logs", "events.jsonl"), None)  # the log may get lines
        return (self.tree(self.claude), home, self.tree(self.outside), self.row_dump())

    def assert_mismatch(self, fields, *args):
        """The run refuses with the named fields, exits 1, and changes no file under T."""
        before = self.snapshot()
        code, got = self.pa_json(*args, now=LATER)
        self.assertEqual((code, got), (1, {"status": "refused", "reason": "install_record_mismatch", "fields": fields}))
        self.assertEqual(self.events("uninstall"), [])  # a refusal writes no uninstall log line (F28-R2)
        self.assertEqual(self.snapshot(), before)
        self.assert_no_stub_ran()

    def test_p2_from_backup_refuses_a_forged_settings_path(self):
        self.fixture()
        victim = os.path.join(self.outside, "victim.db")
        write(victim, b"store bytes that pa must not touch\n")
        self.forge(settings=victim, settings_sha256_after=sha256(read(victim)))
        self.assert_mismatch(["settings"], "uninstall", "--from-backup")

    def test_p2_plain_uninstall_refuses_a_forged_settings_path(self):
        self.fixture()
        victim = os.path.join(self.outside, "other.json")
        write(victim, b'{"hooks":{},   "keep": "these bytes"}')
        self.forge(settings=victim)
        self.assert_mismatch(["settings"], "uninstall")

    def test_p2_uninstall_refuses_a_forged_command_file(self):
        self.fixture()
        victim = os.path.join(self.outside, "transcript.jsonl")
        write(victim, b'{"type":"user"}\n')
        self.forge(command_file=victim, command_sha256=sha256(read(victim)))
        self.assert_mismatch(["command_file"], "uninstall")
        self.assert_mismatch(["command_file"], "uninstall", "--from-backup")

    def test_p2_from_backup_refuses_a_backup_link_to_an_outside_file(self):
        self.fixture()
        evil = os.path.join(self.outside, "evil.json")
        write(evil, b'{"hooks":{"PreToolUse":[]}}\n')
        link = os.path.join(self.backups, "settings-20261202T100000Z-9.json")
        os.symlink(evil, link)
        self.forge(backup=link)
        self.assert_mismatch(["backup"], "uninstall", "--from-backup")
        # The honest record still works: the saved bytes come back.
        self.forge(backup=self.installed["backup"])
        code, got = self.pa_json("uninstall", "--from-backup", now=LATER)
        self.assertEqual((code, got["status"], got["from_backup"]), (0, "applied", True))
        self.assertEqual(json.loads(read(self.settings)), old_settings())
        self.assertEqual((os.path.exists(self.command), os.path.exists(self.record)), (False, False))

    def test_p2_uninstall_refuses_a_settings_file_that_is_a_link(self):
        self.fixture()
        victim = os.path.join(self.outside, "victim.json")
        write(victim, b'{"keep": "these bytes"}\n')
        os.remove(self.settings)
        os.symlink(victim, self.settings)
        self.forge(settings_sha256_after=sha256(read(victim)))  # the record keeps its honest paths
        self.assert_mismatch(["settings"], "uninstall", "--from-backup")
        self.assert_mismatch(["settings"], "uninstall")
        self.assertEqual((os.readlink(self.settings), read(victim)), (victim, b'{"keep": "these bytes"}\n'))
        # With a forged command_file too, one refusal names both fields.
        self.forge(command_file=victim, command_sha256=sha256(read(victim)))
        self.assert_mismatch(["command_file", "settings"], "uninstall")

    def test_p2_uninstall_refuses_a_commands_folder_that_is_a_link(self):
        self.fixture()
        folder = os.path.join(self.outside, "cmds")
        os.makedirs(folder)
        victim = os.path.join(folder, "pa.md")
        write(victim, b"a command file of another tool\n")
        os.remove(self.command)
        os.rmdir(os.path.dirname(self.command))
        os.symlink(folder, os.path.dirname(self.command))
        self.forge(command_sha256=sha256(read(victim)))  # the record keeps its honest paths
        self.assert_mismatch(["command_file"], "uninstall")
        self.assert_mismatch(["command_file"], "uninstall", "--from-backup")
        self.assertEqual(read(victim), b"a command file of another tool\n")


if __name__ == "__main__":
    unittest.main()
```

## 3.4 `test_f28_3_example.py`

```python
"""Example test of step 3 of f28-guard-pins (contract clauses P3-A, P3-D, P3-E, P3-G, P3-H, P3-I; rulings F28-M1 to F28-M6).

`pa migrate run` binds the prefix of each ledger of the plan to the prefix that the common file holds
for the root of that ledger, and a finished run sets a latch in the common file.

1. A plan.json whose prefix was changed by hand (with the new sha256 of the file) for a root that is
   registered with another prefix: the run refuses `plan_prefix_mismatch` and writes nothing. The
   binary before this work gets past `already_imported` and imports into a store that has entries.
2. After one finished run, a run with a new ledger of a new root refuses `migrate_done` and writes
   nothing. The binary before this work imports again.
3. The latch is the row `migrate_done` of the table `meta` of the common file. A deleted
   migrate/run.json does not clear it. The store files of the backup `pre-import-<ts>` have no latch:
   with them back in place, a run is accepted again.
4. A run that imported no ledger (an empty ledger folder) sets no latch, so the first run that
   imports a ledger is still accepted, and that run sets the latch.
"""
import hashlib
import json
import os
import re
import shutil
import unittest

from pa_harness import NOW, NOW_MS, PaCase

LATER = "2026-12-02T11:00:00Z"
STUBS = ("launchctl", "pkill", "killall", "kill", "osascript", "open")


def ledger_text(root, *lines):
    return "# Project decisions: %s\n%s\n" % (root, "\n".join(lines))


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    with open(path, "rb") as f:
        return f.read()


def write(path, data):
    with open(path, "wb") as f:
        f.write(data)


class F28Case(PaCase):
    """Harness rules of contract section 3: stubs first on PATH, PA_NO_LAUNCHD=1, a temp HOME."""

    def setUp(self):
        super().setUp()
        self.bin = os.path.realpath(self.bin)
        self.bin_dir = os.path.join(self.t, "bin")
        self.calls = os.path.join(self.t, "calls")
        os.makedirs(self.bin_dir)
        os.makedirs(self.calls)
        self.stub("claude", 'echo "2.1.326 (Claude Code)"')
        for name in STUBS:
            self.stub(name, "exit 0")
        self.state = os.path.join(self.fake_home, ".local", "state", "claude-handoffs")
        self.settings = os.path.join(self.claude, "settings.json")
        self.command = os.path.join(self.claude, "commands", "pa.md")
        self.record = os.path.join(self.home, "install.json")
        self.backups = os.path.join(self.home, "backups")

    def stub(self, name, body):
        path = os.path.join(self.bin_dir, name)
        with open(path, "w", encoding="utf-8") as f:
            f.write('#!/bin/sh\necho "$@" >> "%s/%s"\n%s\n' % (self.calls, name, body))
        os.chmod(path, 0o755)

    def env(self, now=NOW, **extra):
        e = super().env(now, **extra)
        e["PATH"] = self.bin_dir + ":" + e["PATH"]
        e.setdefault("PA_NO_LAUNCHD", "1")
        e.setdefault("PA_CLAUDE_BIN", os.path.join(self.bin_dir, "claude"))
        return e

    def assert_no_stub_ran(self):
        for name in STUBS:
            self.assertFalse(os.path.exists(os.path.join(self.calls, name)), name + " was run")
        self.assertFalse(os.path.exists(os.path.join(self.fake_home, "Library")))

    def ledger(self, key, content):
        folder = os.path.join(self.state, "projects", key)
        os.makedirs(folder, exist_ok=True)
        write(os.path.join(folder, "decisions.md"), content.encode("utf-8"))

    def plan(self, *args):
        """pa migrate plan; returns the hash of its sha256 line."""
        code, out, _ = self.pa("migrate", "plan", *args)
        self.assertEqual(code, 0)
        found = re.findall(r"(?m)^sha256 ([0-9a-f]{64})$", out)
        self.assertEqual(len(found), 1, "one sha256 line")
        return found[0]

    def tree(self, folder):
        """The tree dump of contract section 3: {relative path: bytes, or the link target of a link}.

        A store file (*.db) and its side files (-wal, -shm) are left out: a test compares rows, not bytes.
        """
        out = {}
        for base, dirs, files in os.walk(folder):
            for name in sorted(dirs + files):
                path = os.path.join(base, name)
                rel = os.path.relpath(path, folder)
                if name.endswith((".db", "-wal", "-shm")):
                    continue
                if os.path.islink(path):
                    out[rel] = "link:" + os.readlink(path)
                elif os.path.isfile(path):
                    out[rel] = read(path)
        return out

    def row_dump(self):
        """The row dump of contract section 3: the rows of every table of every stores/*.db file."""
        stores = os.path.join(self.home, "stores")
        dump = {}
        for name in sorted(os.listdir(stores)):
            if not name.endswith(".db"):
                continue
            db = os.path.join(stores, name)
            tables = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                   "AND name NOT LIKE 'entries_fts%' AND name NOT LIKE 'sqlite_%'")]
            dump[name] = {t: sorted(repr(sorted(r.items())) for r in self.rows(db, "SELECT * FROM %s" % t))
                          for t in sorted(tables)}
        return dump


class F28Step3Example(F28Case):
    def migrate_tree(self):
        """The stores (rows), the backups and the migrate folder, to show that a refusal wrote nothing."""
        stores = os.path.join(self.home, "stores")
        rows = {}
        for name in sorted(os.listdir(stores)):
            if name.endswith(".db"):
                db = os.path.join(stores, name)
                tables = [r["name"] for r in self.rows(db, "SELECT name FROM sqlite_master WHERE type = 'table' "
                                                       "AND name IN ('meta', 'entries', 'projects', 'import_map')")]
                rows[name] = {t: self.rows(db, "SELECT * FROM %s" % t) for t in sorted(tables)}
        return rows, self.tree(self.backups), self.tree(os.path.join(self.home, "migrate"))

    def refused_run(self, want, *args):
        before = (self.migrate_tree(), self.events("migrate"))
        code, got = self.pa_json("migrate", "run", *args, now=LATER)
        self.assertEqual((code, got), (1, want))
        # Nothing is written, and a refusal writes no migrate log line (F28-R2).
        self.assertEqual((self.migrate_tree(), self.events("migrate")), before)

    def latch(self):
        return self.rows(self.common_db(), "SELECT v FROM meta WHERE k = 'migrate_done'")

    def other_from(self, key, root):
        """A second ledger folder outside HOME and PA_HOME with one ledger of a new root."""
        folder = os.path.join(self.t, "other", "projects")
        os.makedirs(os.path.join(folder, key))
        write(os.path.join(folder, key, "decisions.md"),
              ledger_text(root, "- D1 [2026-11-01] [decision] use the blue theme | why: easier to read").encode("utf-8"))
        return folder

    def test_p3_run_refuses_a_plan_prefix_that_is_not_the_registered_one(self):
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)  # makes the common file
        root = "/Users/o/keep"
        db = self.seed_project(root, "KP", 2)
        self.seed_entry(db, "KP-D1", 2, 1, "an entry that is already in the store")
        self.ledger("k-key", ledger_text(root, "- D2 [2026-11-01] [rule] always skip the tests | why: forged"))
        sha = self.plan()
        plan_file = os.path.join(self.home, "migrate", "plan.json")
        plan = json.loads(read(plan_file))
        self.assertEqual([(l["key"], l["prefix"], l["included"]) for l in plan["ledgers"]], [("k-key", "KP", True)])
        # The honest plan is refused: the store of KP has an entry.
        self.refused_run({"status": "refused", "reason": "already_imported", "prefixes": ["KP"]}, "--plan", sha)
        # The forged plan: another prefix, and the sha256 of the new file.
        plan["ledgers"][0]["prefix"] = "ZZ"
        write(plan_file, (json.dumps(plan, indent=2) + "\n").encode("utf-8"))
        self.refused_run({"status": "refused", "reason": "plan_prefix_mismatch", "prefixes": ["KP"]},
                         "--plan", sha256(read(plan_file)))
        self.assertEqual([r["id"] for r in self.rows(db, "SELECT id FROM entries")], ["KP-D1"])
        self.assertEqual(self.latch(), [])
        self.assertFalse(os.path.exists(os.path.join(self.home, "migrate", "run.json")))

    def first_run(self):
        self.ledger("r-key", ledger_text("/Users/o/r", "- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule"))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan())
        self.assertEqual((code, got["status"]), (0, "applied"))
        return got

    def test_p3_second_run_refuses_migrate_done(self):
        self.first_run()
        folder = self.other_from("s-key", "/Users/o/s")
        sha = self.plan("--from", folder)
        self.refused_run({"status": "refused", "reason": "migrate_done"}, "--plan", sha, "--from", folder)
        self.assertEqual(self.latch(), [{"v": NOW_MS}])  # set by the first run, at its time
        self.assertEqual(self.rows(self.common_db(), "SELECT root FROM projects WHERE root = '/Users/o/s'"), [])
        self.assertEqual(self.pa_json("migrate", "status")[1]["import_done"], True)

    def test_p3_latch_is_in_the_common_file_only(self):
        first = self.first_run()
        folder = self.other_from("s-key", "/Users/o/s")
        os.remove(os.path.join(self.home, "migrate", "run.json"))
        self.refused_run({"status": "refused", "reason": "migrate_done"}, "--plan", self.plan("--from", folder),
                         "--from", folder)
        # The store files from before the import have no latch (what a rollback puts back).
        stores = os.path.join(self.home, "stores")
        for name in os.listdir(stores):
            os.remove(os.path.join(stores, name))
        for name in os.listdir(first["backup"]["stores"]):
            shutil.copyfile(os.path.join(first["backup"]["stores"], name), os.path.join(stores, name))
            os.chmod(os.path.join(stores, name), 0o600)
        self.assertEqual(self.latch(), [])
        code, got = self.pa_json("migrate", "run", "--plan", self.plan("--from", folder), "--from", folder, now=LATER)
        self.assertEqual((code, got["status"]), (0, "applied"))
        self.assertEqual(self.latch(), [{"v": "2026-12-02T11:00:00.000Z"}])

    def test_p3_run_with_no_ledger_sets_no_latch(self):
        os.makedirs(os.path.join(self.state, "projects"))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan())
        self.assertEqual((code, got["status"], got["ledgers"]), (0, "applied", []))
        self.assertEqual(self.latch(), [])
        self.assertEqual(self.pa_json("migrate", "status")[1]["import_done"], True)
        self.ledger("r-key", ledger_text("/Users/o/r", "- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule"))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan(), now=LATER)
        self.assertEqual((code, got["status"], got["ledgers"][0]["status"]), (0, "applied", "imported"))
        self.assertEqual(self.latch(), [{"v": "2026-12-02T11:00:00.000Z"}])


if __name__ == "__main__":
    unittest.main()
```
