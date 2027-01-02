# Contract: Plot Armor S4 Import and install (`pa` binary)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has two parts. Part 1 fixes the S4 scope, the rulings, the test harness and the clauses of each step. Part 2 is a word-for-word extract of the approved low-level design (LLD v6). Part 2 is the rule text. If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line. The builder then takes the simplest reading of Part 2.

## 1. Product and scope

`pa` is one static Go binary (`CGO_ENABLED=0 go build ./cmd/pa`, module at the repo root, pure-Go SQLite). Stages S1 to S3 and the fixes f1 to f4, f6, f7 and f11 are built and merged: `pa list`, `pa show`, `pa nightly --no-backup`, all 7 `pa hook <event>` commands, `pa save`, `pa ask`, `pa answer`, `pa migrate plan`, `pa changes`. Their behaviour stays, and their released tests run again in every S4 gate.

S4 adds:

- the sha256 line of `pa migrate plan`, and the guard and the backups of `pa migrate run` (step 1);
- the import of `pa migrate run`: the 12.3 mapping and the 12.5 checks (step 2);
- `pa migrate status`, and the `not_built` refusal of the commands and flags of later stages (step 3);
- `pa doctor` (step 4);
- `pa install --capture` and `--dry-run` (step 5);
- `pa uninstall` and `--from-backup` (step 6).

Not in S4, and never tested: `pa migrate review`, `fable-pass` and `rollback`, `pa install --switch`, `pa uninstall --purge` and `--remove-md` (they only refuse `not_built`), the `operation` question of 15.3, the read-only view of 12.6, md sync, the status line, the job runner, the Ollama, pane, distiller-flag and md-file checks of the doctor, the 0.25 delta import, the removal of 0.25 hook entries. S4 runs nothing live: the run of `pa migrate run` on the real 0.25 state and of `pa install --capture` on the real `settings.json` is a separate act after the merge.

## 2. Rulings (they add to Part 2)

### 2.1 Kept from S1 to S3

- K1. There is no test-only command and no test-only environment switch. Each step is observed through the commands that exist at that step, the files under `PA_HOME`, `PA_CLAUDE_HOME` and `HOME`, and the log.
- K2. Bootstrap: every `pa` command first creates what is missing of the `PA_HOME` folder, its subfolders `stores/`, `spool/`, `logs/`, `migrate/`, `tmp/` (mode 0700), `config.json` with the G.3 defaults (mode 0600) and `stores/common.db` (mode 0600) with DDL part A and part B, the `projects` row of id 1 and the three `meta` rows. An existing `config.json` is not rewritten. A project file is created only at the first write for that project.
- K3. Unknown session: a main-chat `hook prompt` event for a sid with no `sessions` row creates the `chains` row and the `sessions` row. The project root comes from the `cwd` by 10.1; the chain gets that project with `role` `primary` in `chat_projects`. With `CLAUDE_CODE_ENTRYPOINT=cli` the session has `interactive` = 1.
- K4. `config.mode` default is `capture`. No S4 test changes it.
- K6. Time format: stored and logged times are UTC text `YYYY-MM-DDTHH:MM:SS.mmmZ`. With `PA_NOW=2026-12-02T10:00:00Z` the stored value is `2026-12-02T10:00:00.000Z`. "Now" = the `PA_NOW` of the run.
- K8. Hidden tests are Python 3 standard library only.
- K10. `pa migrate plan` and `plan.json`: the S1 clause S7-M stays word for word. `plan.json` keys: `version`, `from`, `ledgers` (each `key`, `path`, `sha256`, `root`, `prefix`, `included`, `skip_reason`, `counts`, `unparsed`, `duplicate_ids`, `stale_tasks`), `duplicate_rules`, `active_projects`, `fable_pass`. `from` and `path` hold the resolved `--from` folder (P7); `from`, `key`, `path` and `root` are masked by B.1, so they equal the real values when these hold no secret. No S4 test puts a secret into a folder name.
- K11. A seeded project and a seeded entry: as in the S2 and S3 contracts (`pa list --project ALL` first; the `projects` row; the project file `stores/<project_key>.db` with the part A tables without `entries_fts`, the three `meta` rows, the `user_version` of the common file, mode 0600; entry `id` = `<PREFIX>-D<num>`).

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

### 2.4 New in S4: doctor

- P16 (`pa doctor [--json]`). Read-only: it changes no store row, no spool file and no file outside `PA_HOME`; under `PA_HOME` it writes only what the bootstrap writes (K2), the mode fixes of 2.1 and its log lines. It runs also when the store check of the bootstrap fails (a newer schema version, an unreadable file); then the `stores` check fails. With `--json` it prints one JSON object:

  ```json
  {"ok":true,"checks":[{"name":"binary","status":"ok","detail":"<version>"}, …]}
  ```

  `checks` has exactly these 12 names in this order: `binary`, `claude`, `stores`, `hooks`, `spool`, `ollama`, `pane`, `distiller_flags`, `md_files`, `origin`, `owner_input_skipped`, `level_duplicate`. Each check has `name`, `status` (`ok`, `fail` or `skipped`) and `detail` (a string, may be empty), and the extra keys of the table. `ok` is true when no check has `status` `fail`. Exit 1 when a check fails, else 0; the JSON is printed in both cases. Without `--json` it prints one line per check in the same order, `<name>: <status>` with the detail after it when not empty, then a last line `doctor: ok` or `doctor: fail`; same exit code.

  | Check | Extra keys | Rule |
  |---|---|---|
  | `binary` | – | `ok`; `detail` = the version text of the binary (not empty) |
  | `claude` | `version` | runs `$PA_CLAUDE_BIN --version` (default `claude` on PATH; 5 s limit) and takes the first `\d+\.\d+\.\d+` of its stdout as `version`. `ok` when it is at least 2.1.326, each of the 3 parts compared as a number. `fail` with `detail` `too_old`, or `not_found` (no such program), or `unreadable` (exit not 0, no version, timeout); then `version` is null |
  | `stores` | `files` (count) | `fail` with `detail` `schema_version` when the `user_version` of a `stores/*.db` file is not that of this binary; `fail` with `detail` `unreadable` when a file is not a SQLite file. A wrong mode is fixed by the open rule of 2.1 (logged `mode_fixed`) and is not a failure |
  | `hooks` | `state` | P17 |
  | `spool` | `count`, `bad` | `count` = the `*.json` files in `spool/`; `bad` = the files in `spool/bad/`. `fail` when `count` > 200 (more than one replay pass of 2.1) |
  | `ollama`, `pane`, `distiller_flags`, `md_files` | – | `skipped`, `detail` `not_built` |
  | `origin` | `typed`, `human` | P18 |
  | `owner_input_skipped` | `counts` | `ok`. `counts` = `{"not_interactive":n,"scratch":n,"missing":n,"no_origin":n}`: the `owner_input_skipped` lines of `logs/events.jsonl` by `why`, with `ts` not older than 7 days before now |
  | `level_duplicate` | `count` | `ok`. `count` = the `level_duplicate` lines of `logs/events.jsonl` |

- P17 (the exact hook entries). The 7 Plot Armor entries of `PA_CLAUDE_HOME/settings.json`, with P = the absolute path of the `pa` binary:

  ```json
  {"hooks":{
    "SessionStart":[{"matcher":"startup|resume|clear|compact","hooks":[{"type":"command","command":"P hook session-start","timeout":10}]}],
    "UserPromptSubmit":[{"hooks":[{"type":"command","command":"P hook prompt","timeout":10}]}],
    "PostToolUse":[{"matcher":"Bash|AskUserQuestion","hooks":[{"type":"command","command":"P hook post-tool","timeout":10}]}],
    "PostToolUseFailure":[{"matcher":"Bash","hooks":[{"type":"command","command":"P hook post-tool-failure","timeout":10}]}],
    "PreCompact":[{"hooks":[{"type":"command","command":"P hook pre-compact","timeout":10}]}],
    "SessionEnd":[{"hooks":[{"type":"command","command":"P hook session-end","timeout":10}]}],
    "PreToolUse":[{"matcher":"Bash|Write|Edit|Task|Agent","hooks":[{"type":"command","command":"P hook pre-tool","timeout":10}]}]}}
  ```

  A **pa group** is one element of an event array with exactly the keys shown (`matcher` only where shown, then `hooks`) and exactly one handler with the keys `type`, `command`, `timeout` in this order. A **pa handler** is any handler object, in any group of any event, whose `command` matches `^/[^ ]*/pa hook [a-z-]+$`. The `hooks` check:
  - `settings.json` missing, or no pa handler in it: `ok`, `state` `not_installed`.
  - `settings.json` is not a JSON object: `fail`, `state` `mismatch`, `detail` `settings_unreadable`.
  - `ok`, `state` `installed`: the pa handlers are exactly the 7 above, each once, each in its own pa group under its event, all with the same P, and P is an executable regular file.
  - every other case: `fail`, `state` `mismatch` (an entry is missing or twice, another `timeout`, `matcher` or key, a pa handler inside another group, an unknown event word, two paths, P does not exist).
  Other entries (the 0.25 hooks, any other tool) never change the state.
- P18 (`origin`, 4.3). **This is a narrowing of LLD 4.3.** 4.3 names every non-scratch `cli` or `claude-desktop` session; P18 takes only the sessions that a hook marked `interactive` = 1. Why: `owner_inputs.confirmed` stays 0 until the scan of S5, so the store cannot answer the question and the check must read transcripts; a `claude-desktop` session with no `origin` record has `interactive` NULL (4.3 rule d), so it cannot be told from an agent run; a `cli` session is 1 by rule (c) with or without `origin`, so a dropped or renamed field still shows. The full 4.3 form comes with the scan. The check takes the `sessions` rows with `interactive` = 1 and `last_hook_at` not older than 7 days before now (the 20 newest), reads the last 1,048,576 bytes of each `transcript` file that is inside `PA_CLAUDE_HOME/projects/`, and counts the typed records (J.1: type `user`, a `promptId`, string content, no `isMeta`, no `isCompactSummary`): `typed` = their number, `human` = those with `origin.kind` = `human`. `fail` with `detail` `no_origin` when `typed` ≥ 1 and `human` = 0; else `ok`. A missing file counts nothing.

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

## 3. Test harness rules (hidden and visible tests)

- Language: Python 3 standard library only. No pip package, no network.
- The binary under test is the file named by env `PA_BIN`. A test never builds it. A missing `PA_BIN` is a failed test. A test runs it as `os.path.realpath(PA_BIN)`. Where a clause names P, the test accepts an absolute path X with `os.path.realpath(X) == os.path.realpath(PA_BIN)`, and all 7 commands of one file must use the same X.
- Run-time budget: `run_s4.py 1 2 3 4 5 6` must end inside 240 s; plan for 120 s. One test takes at most 60 s.
- Hidden files live flat in the hidden folder: `run_s4.py`, one optional helper module `s4_helper.py`, and test files named `test_i<n>_<topic>.py`, where `<n>` is the step (1 to 6) whose clauses the file tests. No hidden file has another name.
- `run_s4.py <n> [<n> …]` loads `test_i<k>_*.py` for every listed k from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error or a skip counts as FAIL. A test name holds only letters, digits and `_` and starts with `test_i<k>`. The last listed number is the step under test. It exits 0 when at least one test of the step under test ran and all tests passed; else 1. It prints no assertion text. The gates call: step 1 `1`; step 2 `1 2`; step 3 `1 2 3`; step 4 `4`; step 5 `1 2 3 4 5`; step 6 `1 2 3 4 5 6`.
- **Stable tests.** The steps are built in the order of the plan (2 after 1; 3 after 2; 4 alone; 5 after 3 and 4; 6 after 5). A test of step n uses only what step n and the steps it depends on build, and MUST pass on every binary that holds step n, with or without the other steps. So:
  - a test of step 1 asserts nothing about `entries`, `projects`, `import_map`, `run.json`, the `ledgers` key of the output or the `migrate` log lines after an accepted run; it makes the `already_imported` case with a seeded project and a seeded entry (K11) whose root is the ledger root, so that the plan gives the seeded prefix;
  - a test of steps 1 to 3 runs no `pa doctor`, `pa install --capture` or `pa uninstall` (without a P4 flag);
  - a test of step 4 runs no `pa migrate run`, `pa install` or `pa uninstall`; it writes `settings.json` itself;
  - a test of step 5 runs no `pa uninstall` (without a P4 flag).
- Each test makes a new temp folder T with `tempfile.mkdtemp()` and uses `os.path.realpath(T)` for every path. It removes T at the end. Folders: `T/pa` (`PA_HOME`), `T/claude` (`PA_CLAUDE_HOME`), `T/home` (`HOME`), `T/work` (cwd), `T/bin` (stubs), `T/calls` (stub records).
- Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_CLAUDE_BIN=T/bin/claude`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, and `PATH` = `T/bin` + `:` + the caller's `PATH`. `CLAUDE_CODE_ENTRYPOINT` is set only when the test needs it. `TMPDIR` is not passed. The cwd is `T/work`. Each run has a timeout of 30 s (60 s for the C2-H run).
- **No test runs without `PA_NO_LAUNCHD=1`.** No test reads or writes the real `~/.claude`, `~/.local/state`, `~/Library` or the repo, and no test runs `launchctl`.
- **Stubs.** `T/bin/claude` is a `/bin/sh` script (mode 0755) that appends its arguments as one line to `T/calls/claude` and prints `<version> (Claude Code)`; the default version is `2.1.326`. `T/bin/launchctl`, `T/bin/pkill`, `T/bin/killall`, `T/bin/kill`, `T/bin/osascript` and `T/bin/open` are scripts that append their arguments to `T/calls/<name>` and exit 0. "**No stub ran**" = no file `T/calls/<name>` exists for these 6 names, and every line of `T/calls/claude` is `--version`.
- T is under the system temp folder, which is a scratch root (B.5), so `PA_NOW` is honoured and no ledger root counts as scratch.
- **Timeline.** Every `PA_NOW` lies between `2026-12-02T00:00:00Z` and `2026-12-03T00:00:00Z`, except the one earlier hook run that C3-C names. A test sets the mtime of each transcript file with `os.utime` from `PA_NOW`. "Older" and "newer" are clear by at least 1 hour for a day limit and 1 minute for an idle value.
- **0.25 state fixture.** S = `T/home/.local/state/claude-handoffs`. Ledgers: `S/projects/<key>/decisions.md`. A fixture also puts at least 2 other files into S (for example `S/abc-latest.md` and `S/recall/x.db` with some bytes). `migrate plan` and `migrate run` are called with no `--from` (the `HOME` default) or both with `--from S/projects`. A ledger header names a root that need not exist (`/Users/o/r`), or a `git init` folder under T where a clause needs a session. Ledger lines: B.4 and J.6.
- **Plan hash.** A test reads the `sha256` line from the stdout of `migrate plan`, or computes the SHA-256 of `T/pa/migrate/plan.json`.
- **Settings fixture.** `T/claude/settings.json`. The "0.25 fixture" is this object, written with `json.dumps(obj, indent=2, ensure_ascii=False) + "\n"` (canonical form) unless a clause says other:

  ```json
  {"permissions":{"allow":["Bash(ls:*)"],"defaultMode":"acceptEdits"},
   "model":"opus",
   "hooks":{
    "PreCompact":[{"hooks":[{"type":"command","command":"python3 /h/precompact-handoff.py","timeout":150}]}],
    "SessionStart":[{"matcher":"compact","hooks":[{"type":"command","command":"python3 /h/postcompact-inject.py --part 1","timeout":10}]},
                    {"matcher":"startup","hooks":[{"type":"command","command":"python3 /h/postcompact-inject.py --check","timeout":5}]}],
    "SessionEnd":[{"hooks":[{"type":"command","command":"python3 /h/recall.py session-end","timeout":5}]}],
    "PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/usr/local/bin/dcg","timeout":5}]}]},
   "statusLine":{"type":"command","command":"python3 /h/status.py"},
   "note":"café <a&b>"}
  ```

  Settings values in a fixture are objects, arrays, strings of printable ASCII plus `é`, integers, `true`, `false` and `null`. "**Equal with key order**" = `json.loads(text, object_pairs_hook=lambda p: ("o", p))` gives equal values.
- **Hand-written pa entries** (step 4): the test adds the 7 pa groups of P17 to a settings object, with P = `os.path.realpath(PA_BIN)`.
- **A finished migrate run** in a fixture of steps 3, 5 and 6: one ledger (the J.6 sample), `migrate plan`, then `migrate run --plan <sha>`, both exit 0.
- **Typed record** and **hook stdin**: J.1 and J.2. A typed record line is compact JSON. An interactive session: `hook prompt` with `CLAUDE_CODE_ENTRYPOINT=cli`.
- Store rows are read and seeded with the Python `sqlite3` module on the files under `PA_HOME/stores/`. A test commits and closes its connection before the next `pa` run.
- "**Row dump**" = for each file in `stores/`, each table of 2.3 (not `entries_fts`), the sorted list of its rows. "No store row changes" = the row dump is equal before and after.
- "**Tree dump**" of a folder = the sorted list of (relative path, kind, mode, SHA-256 of the bytes for a file) of everything under it.
- Log checks read `PA_HOME/logs/events.jsonl` line by line as JSON and look only at `ev` and the fields that a clause names. A test that needs log lines (C4-F) appends JSON lines with `ts`, `v` = 1 and `ev` to that file after the bootstrap.

## 4. Steps: what exists and clauses

| Step | Depends on | Exists at the gate of the step |
|---|---|---|
| 1 | – | S1 to S3 commands + the `sha256` line of `migrate plan`, `migrate run`: guard and backups (P6 to P9) |
| 2 | 1 | + the import (P10 to P14) |
| 3 | 2 | + `migrate status` (P15), the `not_built` refusals (P4) |
| 4 | – | S1 to S3 commands + `pa doctor` (P16 to P18) |
| 5 | 3, 4 | + `pa install --capture` and `--dry-run` (P19 to P24) |
| 6 | 5 | + `pa uninstall` and `--from-backup` (P25) |

The failure mode of each part and its clause:

| Part | On an error or a bad input | Clause |
|---|---|---|
| `migrate run` guard | fail-closed: refused, nothing written | C1-B to C1-E, C1-J |
| `migrate run` backup | fail-closed: no import without all three backups | C2-I |
| `migrate run` line that G1 refuses | not imported, counted | C2-F |
| later-stage commands | fail-closed: `not_built` | C3-D |
| `pa doctor` | reports `fail`, exit 1, changes nothing | C4-A to C4-G |
| `pa install --capture` | fail-closed: refused before the first write | C5-A, C5-B |
| `pa uninstall --from-backup` | fail-closed: refused when `settings.json` changed | C6-E |

### Step 1: migrate run guard and backups
Fixture: the 0.25 state fixture with 2 ledgers (`a-key` with root `/Users/o/alpha`, `b-key` with root `/Users/o/beta`; J.6 lines), the settings 0.25 fixture, `pa migrate plan`.
- C1-A (P6). `pa migrate plan` exits 0. Its stdout has exactly one line that matches `^sha256 [0-9a-f]{64}$`, and the hash is the SHA-256 of the bytes of `T/pa/migrate/plan.json`. The first line still ends with `: 2 ledgers`. A second `migrate plan` with no change prints the same hash; after one more line in a ledger it prints another hash.
- C1-B (P7 `no_plan`). In a new T with no `migrate plan` run (the default `--from` folder S may or may not exist; test both), `pa migrate run --plan <64 hex>` prints `{"status":"refused","reason":"no_plan"}` (as JSON) and exits 1. `pa migrate run` with no `--plan` exits 2.
- C1-C (P7 `plan_stale`). Each of these refuses with reason `plan_stale`, exit 1: (1) `--plan` = 64 times `0`; (2) the right hash, after one line was appended to `a-key/decisions.md`; (3) the right hash, after `b-key/decisions.md` was deleted; (4) the hash of the first plan, after a second `migrate plan` wrote another `plan.json` (a ledger line was added before it); (5) the right hash with `--from` of another folder that holds the same ledgers (a copy of `S/projects` at `T/other/projects`).
- C1-D (P7 `already_imported`). A project seeded by K11 with root `/Users/o/alpha` and prefix `AL`, with one seeded entry `AL-D1`; then `migrate plan` (its `a-key` ledger has prefix `AL`) and `migrate run --plan <sha>`: reason `already_imported`, `prefixes` = `["AL"]`, exit 1. The same fixture with the project seeded and no entry is not refused.
- C1-E (P7: a refused run writes nothing). After each refused run of C1-B to C1-D and C1-J: `T/pa/backups` does not exist or is empty, the row dump is equal to the one before the run, and every file under S has the same bytes and mtime.
- C1-F (P8 tar, P2, P3). After an accepted run with `PA_NOW=2026-12-02T10:00:00Z`: the exit is 0, the output has `status` `applied`, `plan` = the hash and `backup.tar` = `T/pa/backups/lh025-20261202T100000Z.tar`. That file has mode 0600 and `T/pa/backups` has mode 0700. Python `tarfile` opens it; the set of names of its regular-file members equals the set of `claude-handoffs/<relative path>` of every regular file under S (ledgers and the other files of the fixture), and each member has the bytes of its file. No member name starts with `/` or holds `..`.
- C1-G (P8 settings copy). `backup.settings` = `T/pa/backups/lh025-20261202T100000Z.settings.json`, mode 0600, byte-equal to `T/claude/settings.json`. In a fixture with no `settings.json`: `backup.settings` is null, no such file exists, and the run is still accepted.
- C1-H (P8 store copies). `backup.stores` = `T/pa/backups/pre-import-20261202T100000Z`, mode 0700. It holds exactly one file `<name>.db` (mode 0600) for each `stores/*.db` file that existed before the run (the common file and one seeded project file with no entry), and no `-wal` or `-shm` file is needed: each copy opens with `sqlite3` and the rows of each 2.3 table in it equal the rows of the row dump taken before the run.
- C1-I (sources stay). After an accepted run every file under S has the same bytes and mtime, and `T/claude/settings.json` has the same bytes.

- C1-J (P7 `bad_from`). Each of these is refused with reason `bad_from`, exit 1, after a `migrate plan` with the same `--from` (exit 0) and with the right hash: (1) `--from T/home/x`, with a ledger at `T/home/x/a-key/decisions.md` (the tar root is `HOME`); (2) `--from T/ledgers` (the tar root T holds `PA_HOME`); (3) `--from T/pa/migrate/l/projects` (the tar root is inside `PA_HOME`); (4) `--from T/link/projects`, where `T/link` is a link to `T/home` and the ledger is at `T/home/projects/a-key/decisions.md` (the resolved tar root is `HOME`). After each: C1-E holds (no backup, no store row change, the ledgers unchanged). The same ledgers under `T/other/projects` are accepted.
- C1-K (P7 resolved `--from`). `migrate plan --from ../home/.local/state/claude-handoffs/projects` (relative to the cwd `T/work`) writes a `plan.json` whose `from` is the absolute folder `S/projects`; `migrate run --plan <sha>` with no `--from` (the `HOME` default, the same folder) is then accepted, and so is the run with `--from T/alias/projects`, where `T/alias` is a link to S (in a second T).

### Step 2: ledger import mapping
Fixture: the 0.25 state fixture; one ledger `r-key` with the header root `/Users/o/r` unless a clause says other; `migrate plan`; "the run" = `migrate run --plan <sha>` with `PA_NOW=2026-12-02T10:00:00Z`, exit 0. The project file is `stores/<project_key("/Users/o/r")>.db`; the prefix is `RX`.
- C2-A (P11, P12: the J.6 sample). After the run: `projects` has one new row (`root` `/Users/o/r`, `prefix` `RX`, `name` `r`, `project_key` by 1.3); the project file has mode 0600; `entries` has exactly `RX-D1` to `RX-D5` with: D1 `rule`, text `No Claude traces in git`, why `owner rule`, `active`, `important`, `created_at` `2026-11-01T00:00:00.000Z`; D2 `decision`, text `use port 8080`, why `''`, `archived`, `status_source` `import:superseded`, `changed_at` `2026-11-05T00:00:00.000Z`; D3 `decision`, text `use port 9090`, why `8080 is taken`, `active`; D4 `decision`, text `fix the build`, `archived`, `status_source` `import:resolved:fixed in PR 12`, `changed_at` `2026-11-07T00:00:00.000Z`; D5 `task`, text `write the README`, why `''`, `active`, `normal`. Every row: `trust` `imported`, `origin` `migration`, `imported_unverified` 1, `hold` 0, `rev` 1, `changed_chain` `migration`, `project_id` = the `projects.id`, `num` = n, `content_hash` by P12. `pa show RX-D1` exits 0.
- C2-B (P12 links). In the J.6 sample: `links` has exactly one row (`RX-D3`, `RX-D2`, `replaces`, `source` `migration`). A ledger with `- D7 [2026-11-02] SUPERSEDED by D99 [2026-11-05]: old | because: new` and no D99: no `links` row, `no_link` = 1 in the output, D7 is `archived`. A `sup` line that names its own number: no row, `no_link` counts it.
- C2-C (P12 `user:` suffix). Lines with the quote of 7, 8, 300 and 301 ASCII bytes (words of letters and spaces, no `"`): a `sources` row exists for the 8-byte and the 300-byte quote only (`quote` = q, `source_id` `import:r-key:D<n>`, `source_kind` `imported`, `verified` 0, `created_at` = the entry's); `no_source` = 2; the 4 entries exist and their `text` holds no `user:`.
- C2-D (P12 cut, `import_lines`). An `act` line whose text is 60 words of 5 letters joined by single spaces (359 bytes) and whose why is 20 bytes: the stored text has at most 300 bytes, ends with `…`, without the `…` is a prefix of the original text that ends at the end of a word, and has at least 290 bytes; the why is unchanged; `import_lines` has exactly one row (`ledger` `r-key`, `line_no` = the file line, `raw` = the file line); `cut` = 1. A line with a text of exactly 300 bytes is stored unchanged and has no `import_lines` row. A long why is cut by the same rule. A long line (text of 359 bytes or more) whose text holds `ghp_` + 30 letters as its second word, so the token stands inside the first 297 bytes and in the kept part of the cut: `raw` and the stored text hold `[REDACTED:github]` and not the token.
- C2-E (P12 duplicates). A ledger where D3 occurs on 3 lines with different texts: `RX-D3` has the text of the first line; `duplicates` = 2; `import_map` has one row for D3.
- C2-F (P12 unparsable). Lines that G1 refuses (`- D0 [2026-11-01] zero id`, `- D9 2026-11-01 no brackets`, `- D10 [2026-11-01] TODO: later`, `some text`) write no row; `unparsed` = their number; the good lines of the same ledger are imported.
- C2-G (P10, P13, P14: counts in three places). For a ledger with 6 good lines, 2 duplicate lines, 3 refused lines, 2 blank lines and 1 comment line `<!-- x -->` under the header: the output ledger object, the last `runs` object of `T/pa/migrate/run.json` (mode 0600; `version` 1; `plan` = the hash; `finished_at` `2026-12-02T10:00:00.000Z`) and the one `migrate` log line with `ledger` `r-key` all have `parsed` 11, `imported` 6, `unparsed` 3, `duplicates` 2, `lines` = the file lines, `sha256` = of the file bytes, `prefix` `RX`, `status` `imported`; `imported + unparsed + duplicates = parsed`; `SELECT count(*) FROM entries` = 6; `import_map` has exactly the 6 rows (`r-key`, `D<n>`, `RX-D<n>`). The ledger file has the same bytes and mtime.
- C2-H (P13 transactions of 50). A ledger of 10,000 `act` lines D1 to D10000. The test starts the run as a child process and, until the child ends, reads `SELECT count(*) FROM entries` of the project file in a loop with no sleep, each time on a new read-only connection (`file:<path>?mode=ro`, `uri=True`, timeout 5 s); an `sqlite3.Error` (no file, no table, locked) is skipped. After the child has ended, the test reads the count one more time. Then: the child exits 0; every count that was read is a multiple of 50; at least 1 count that was read while the child ran is greater than 0 and less than 10,000; the count read after the child has ended is 10,000. This proves that the import commits in steps and only on multiples of 50. It does not prove "exactly 50 entries per transaction" (a transaction of 100 passes); that part of P13 is a builder rule with no test. (60 s limit for this run.)
- C2-I (P8: no import without a backup). With `T/pa/backups` made as a regular file before the run: the exit is not 0, `projects` has only id 1, no project file exists, no `run.json` exists.
- C2-J (P11 two ledgers, `no_root`). Ledgers `a-key` (root `/Users/o/alpha`), `b-key` (root `/Users/o/beta`) and `n-key` (no header line, 2 good lines): the output `ledgers` has the 3 keys in order; `a-key` and `b-key` have `status` `imported` and each project file holds only its own entries with its own prefix; `n-key` has `status` `no_root` and `imported` 0, and `projects` has no row for it. A ledger with `included` false (key `p12-x`) is not in the output and has no project.
- C2-K (P7 second run). After the run, the same `migrate run --plan <sha>` again: `already_imported` with `prefixes` `["RX"]`; the `entries` rows and `run.json` are unchanged.

- C2-L (0 ledgers). With `S/projects` an empty folder and one other file in S: `migrate plan` exits 0, its first line ends with `: 0 ledgers` and it prints its `sha256` line; `migrate run --plan <sha>` exits 0 with `status` `applied` and `ledgers` `[]`, writes the three backups and a `run.json` whose `runs` has one object with `ledgers` `[]`; `projects` has only id 1.

### Step 3: migrate status and later-stage refusals
- C3-A (P15 before a run). In a new T: `pa migrate status` exits 0 and prints (as JSON) exactly `{"import_done":false,"ledgers":[],"rules_total":0,"rules_reviewed":0,"active_projects_unreviewed":[],"switch_ready":false}`.
- C3-B (P15 after a run). After a finished migrate run of 2 ledgers (`a-key`: 2 active rules, 1 `sup` line, 1 task; `b-key`: 1 active rule, 1 decision): `import_done` true; `ledgers` has 2 objects with `key`, `prefix`, `status`, `sha256`, `lines`, `imported`, `unparsed`, `duplicates` equal to the run output; `rules_total` 3; `rules_reviewed` 0; `active_projects_unreviewed` `[]` (no session exists); `switch_ready` false. The row dump is equal before and after `migrate status`.
- C3-C (P15 active project). Ledger roots are `git init` folders under T. After the run, a `hook prompt` (K3, `CLAUDE_CODE_ENTRYPOINT=cli`, cwd = the root of `a-key`, `PA_NOW=2026-12-02T09:00:00Z`): `active_projects_unreviewed` = the prefix of `a-key` only. In another T the same hook runs with `PA_NOW=2026-10-20T10:00:00Z` (more than 30 days before the status run at `2026-12-02T10:00:00Z`): the list is `[]`. A project whose only imported entries are decisions and tasks is never in the list.
- C3-D (P4). Each of `pa migrate review --proposals`, `pa migrate fable-pass`, `pa migrate fable-pass --confirm 01JX`, `pa migrate rollback`, `pa migrate rollback --confirm 01JX --purge`, `pa install --switch --confirm 01JX`, `pa uninstall --purge`, `pa uninstall --remove-md`, `pa uninstall --from-backup --purge` prints `{"status":"refused","reason":"not_built"}` (as JSON) and exits 1, before and after a finished migrate run. At the same two moments `pa install --switch` refuses `wrong_stage` (there is no `install.json`), and `pa install --capture --switch` exits 2 with empty stdout. After all of them: the row dump is equal, `T/claude/settings.json` has the same bytes, the tree dump of `T/pa/backups` and of `T/pa/migrate` is equal, and no `questions` row exists.

### Step 4: doctor
Fixture: `pa list --project ALL` (bootstrap), the claude stub with version `2.1.326`, no `settings.json`, unless a clause says other. "Doctor" = `pa doctor --json`.
- C4-A (P16 shape). Doctor exits 0; `ok` is true; `checks` has the 12 names in the P16 order; each has `name`, `status` and a string `detail`; `ollama`, `pane`, `distiller_flags` and `md_files` have `status` `skipped` and `detail` `not_built`; every other check is `ok`; `binary.detail` is not empty; `hooks.state` is `not_installed`. `pa doctor` (no flag) exits 0, and its stdout lines start, in order, with `binary: ok`, `claude: ok`, `stores: ok`, `hooks: ok`, `spool: ok`, `ollama: skipped`, `pane: skipped`, `distiller_flags: skipped`, `md_files: skipped`, `origin: ok`, `owner_input_skipped: ok`, `level_duplicate: ok`, and the last line is `doctor: ok`. One `doctor` log line per run has `ok` true.
- C4-B (P16 `claude`). Stub version `2.1.326`, `2.1.327`, `2.2.0`, `2.10.0`, `3.0.0`, `10.0.0`: `claude` is `ok` with `version` = that text, exit 0. Stub version `2.1.325`, `2.0.999`, `1.9.999`: `fail`, `detail` `too_old`, `ok` false, exit 1, and `pa doctor` (no flag) also exits 1 with the last line `doctor: fail`. `PA_CLAUDE_BIN` = a path with no file: `fail`, `not_found`. A stub that exits 3, and a stub that prints `hello`: `fail`, `unreadable`. In each failed case the other 11 checks are as in C4-A.
- C4-C (P16 `stores`). With a seeded project file (K11): `stores` is `ok` and `files` is 2. After the test sets `PRAGMA user_version` of the project file to the common value + 1: Doctor exits 1 and `stores` is `fail` with `detail` `schema_version`. A project file of mode 0644 with the right version: Doctor exits 0, `stores` is `ok`, and the file has mode 0600 after the run.
- C4-D (P17 `hooks`). With the 0.25 fixture: `ok`, `not_installed`. With the 0.25 fixture + the hand-written pa entries: `ok`, `installed`. With only the hand-written pa entries: `installed`. Each of these gives `fail`, `state` `mismatch` and exit 1: (1) the PreToolUse pa group is left out; (2) one `timeout` is 5; (3) the PostToolUse `matcher` is `Bash`; (4) the SessionEnd pa group is there twice; (5) the pa handler of `prompt` stands inside the 0.25 `SessionStart` group and not in its own group; (6) P = `T/nowhere/pa` (no file) in all 7; (7) one more group with the command `P hook stop`; (8) 6 entries with P and one with a copy of the binary at `T/bin2/pa`; (9) `settings.json` holds the bytes `[1,2]`; (10) `settings.json` holds `not json`. For (9) and (10) the `detail` is `settings_unreadable`.
- C4-E (P16 `spool`). With 200 files `spool/<26-char ULID>.json` (content `[]`, mode 0600) written by the test: `spool` is `ok` with `count` 200. With 201: `fail`, `count` 201, exit 1, and the 201 files are still there with the same bytes. With 3 files in `spool/bad/` and none in `spool/`: `ok`, `count` 0, `bad` 3.
- C4-F (P16 log counts). The test appends `owner_input_skipped` lines to `logs/events.jsonl` (now = `2026-12-02T10:00:00Z`): `why` `scratch` at `2026-12-01T10:00:00.000Z` (twice), `no_origin` at `2026-11-26T11:00:00.000Z`, `missing` at `2026-11-20T10:00:00.000Z`; and 3 `level_duplicate` lines. Then `owner_input_skipped.counts` = `{"not_interactive":0,"scratch":2,"missing":0,"no_origin":1}`, `level_duplicate.count` = 3, both `ok`, exit 0.
- C4-G (P18 `origin`). An interactive session (a typed record with `origin.kind` `human` in its transcript, then `hook prompt` with `CLAUDE_CODE_ENTRYPOINT=cli` at `2026-12-02T09:00:00Z`): `origin` is `ok`, `typed` ≥ 1, `human` ≥ 1. The same with a transcript whose 2 typed records have no `origin` key: `fail`, `detail` `no_origin`, `human` 0, exit 1. With one record of each kind: `ok`. With no session: `ok`, `typed` 0.
- C4-H (P16 read-only). Over the Doctor runs of C4-A, C4-D (2) and C4-E (201 files): the row dump is equal before and after, `settings.json` has the same bytes, the spool files are unchanged, no file exists under `T/home`, and no stub ran.

### Step 5: install capture
Fixture: the 0.25 settings fixture, the claude stub `2.1.326`, a finished migrate run. "Install" = `pa install --capture` with `PA_NOW=2026-12-02T10:00:00Z`.
- C5-A (P19 refusals). (1) Before any migrate run (also after `migrate plan` alone): `wrong_stage`. (2) With a copy of the binary at `T/my bin/pa`, run from there: `bad_path`. (3) With `T/claude/commands/pa.md` = `mine\n`: `command_exists`. (4) With the claude stub `2.1.0`: `doctor_failed`, and the object has `doctor.ok` false. (5) With the 0.25 fixture + 6 of the 7 hand-written pa entries: `doctor_failed`. Each exits 1. `pa install` exits 2. `pa install --capture --switch` exits 2 with empty stdout (P4). The same 5 cases with `--dry-run` give the same reason.
- C5-B (P19: a refused install writes nothing). After each refusal of C5-A: `settings.json` has the same bytes, the tree dump of `T/claude` and of `T/pa/backups` is equal, `T/pa/install.json` does not exist, the row dump is equal, no file exists under `T/home/Library`.
- C5-C (P20, P17: the entries). After Install (exit 0, `status` `applied`, `dry_run` false): with `old` and `new` = the settings before and after, for each of the 7 events the last element of `new.hooks.<Event>` is the exact pa group of P17 (keys in the P17 order) and the elements before it equal `old.hooks.<Event>`; the root keys of `new` are those of `old` in the same order with equal values except `hooks`; the keys of `new.hooks` are those of `old.hooks` in the same order, then `UserPromptSubmit`, `PostToolUse`, `PostToolUseFailure` (the events that `old` lacks, in the P17 order); the file text is the canonical form; all 7 commands have the same P. The output `added` has the 7 objects of P21 in order; `pa` = P.
- C5-D (P20: what must not happen). After Install: every handler of `old` is in `new` unchanged (the 5 handlers of the 0.25 fixture); no `command` in `new` holds `nudge`; `statusLine` is equal; `permissions`, `model` and `note` are equal. The same with a fixture that has no `statusLine` key: `new` has none. The same with a fixture that also holds a handler `python3 /h/handoff-nudge.py`: it stays, once.
- C5-E (P20 backup and record). `backup` = `T/pa/backups/settings-20261202T100000Z.json`, mode 0600, byte-equal to the settings before Install. `T/pa/install.json` (mode 0600) has `version` 1, `mode` `capture`, `pa` = P, `backup` = that path, `settings_existed` true, `settings_sha256_before` and `settings_sha256_after` = the SHA-256 of the file before and after, `added` = the output `added`, `created` = `{"hooks_key":false,"events":["UserPromptSubmit","PostToolUse","PostToolUseFailure"]}`, `launchd` `skipped`. The mode of `settings.json` is the same as before (the test sets 0644 first). `T/pa/config.json` has the same bytes.
- C5-F (P22, P16 after). `T/claude/commands/pa.md` has exactly the P22 bytes, mode 0644. The output `doctor.ok` is true and its `hooks` check has `state` `installed`; a `pa doctor --json` after Install says the same. One `install` log line has `status` `applied`.
- C5-G (P20: other start states). (1) No `settings.json`: Install exits 0; the new file is `{"hooks":{…7 events in the P17 order}}` in canonical form; `backup` is null; the record has `settings_existed` false and `created.hooks_key` true. (2) `settings.json` = `{}\n`: the same content; `backup` names a copy. (3) `T/claude/settings.json` is a link to `T/dot/settings.json` (the 0.25 fixture): after Install it is still a link, and the target holds the 7 pa groups. (4) Install twice: the second run exits 0 with `added` `[]` and `diff` `""`; `settings.json`, `install.json` and the tree dump of `T/pa/backups` are unchanged by it.
- C5-H (P21 `--dry-run`). `pa install --capture --dry-run` exits 0 with `status` `dry_run`, `dry_run` true, `backup` null, the same `added` and the same `diff` as the Install that follows it; after the dry run `settings.json` has the same bytes, the tree dump of `T/claude` and `T/pa/backups` is equal, `T/pa/install.json` does not exist and the row dump is equal.
- C5-I (P21 `diff`). The `diff` of Install starts with the lines `--- settings.json` and `+++ settings.json (after)`. The lines that start with one `+` hold each of the 7 commands. Each line that starts with one `-` has, with a `,` added at its end, an equal `+` line (the text after the sign). No line holds `statusLine` with a `+` or `-` sign.
- C5-J (P23 launchd, P24 no chat restart). The output `launchd` has `label` `com.plotarmor.nightly`, `plist` = `T/home/Library/LaunchAgents/com.plotarmor.nightly.plist`, `state` `skipped`; `plistlib.loads` of `plist_text` gives `Label` = the label, `ProgramArguments` = `[P, "nightly"]`, `StartCalendarInterval` = `{"Hour":3,"Minute":30}`. After Install and after the dry run: `T/home/Library` does not exist, and no stub ran.
- C5-K (P24 restart list). Transcript files with the mtime set from now (`2026-12-02T10:00:00Z`): `-a/s1.jsonl` 5 minutes 30 seconds before, `-b/s2.jsonl` 23 hours before, `-b/s3.jsonl` 25 hours before, `-a/s4.jsonl` 10 minutes after, `-a/s1/subagents/agent-x.jsonl` 1 minute before, `-a/notes.txt` 1 minute before. `restart_list` of Install = 3 objects in this order: `s4` (`idle_minutes` 0), `s1` (5), `s2` (1380); each has `sid`, `transcript` = the absolute path and `reason` = the exact install text of P24. The dry run prints the same list. With no `projects` folder the list is `[]`.

### Step 6: uninstall
Fixture: as step 5, then Install. "Uninstall" = `pa uninstall` with `PA_NOW=2026-12-02T11:00:00Z`.
- C6-A (P25 plain). After Uninstall (exit 0, `status` `applied`, `from_backup` false): `settings.json` is byte-equal to the file before Install (the 0.25 fixture in canonical form); `removed` has the 7 entries; `missing` is `[]`; `T/claude/commands/pa.md` and `T/pa/install.json` do not exist; `command_file` is `removed`; `launchd.state` is `skipped`; `pa doctor --json` gives `hooks.state` `not_installed`; one `uninstall` log line has `status` `applied`.
- C6-B (P25 key order, other formats). The 0.25 fixture written with `json.dumps(obj, indent=4)` and its root keys in another order (`statusLine` first): after Install and Uninstall the file is equal with key order to the file before Install. With no `settings.json` before Install: after Uninstall the file holds `{}` (as JSON). With `{"hooks":{"PostToolUseFailure":[]}}` before Install: after Uninstall the file is equal with key order to it (the empty array and the `hooks` key stay).
- C6-C (P25: the store stays). Over Uninstall: the row dump is equal, the tree dump of `T/pa/backups` is equal (the Install backup stays), `T/pa/migrate/run.json` has the same bytes, and `pa migrate status` still has `import_done` true.
- C6-D (P25: later changes stay). Between Install and Uninstall the test adds a root key `"later":{"x":1}`, one more group to `PreToolUse` (command `/usr/bin/true`), and removes the pa group of `SessionEnd`: after Uninstall the file equals (as JSON) the file before Install + the key `later` + that group; `missing` has exactly the `SessionEnd` entry; `removed` has the other 6. A `commands/pa.md` that the test changed after Install stays, with `command_file` `kept`.
- C6-E (P25 `--from-backup`). (1) After Install, `pa uninstall --from-backup` exits 0 with `from_backup` true: `settings.json` is byte-equal to the file before Install, also for the 4-space fixture of C6-B; `pa.md` and `install.json` are gone. (2) After Install and one changed byte in `settings.json` (a key `"later":1` added): `settings_changed`, exit 1; the object has a `diff` string that holds `later` on a line that starts with `+`; `settings.json`, `pa.md` and `install.json` are unchanged; a plain Uninstall after it exits 0. (3) Install with no `settings.json` before, then `--from-backup`: `no_backup`. (4) After Install the test deletes the backup file: `no_backup`.
- C6-F (P25 `not_installed`, round trip). `pa uninstall` and `pa uninstall --from-backup` with no install: `not_installed`, exit 1, `settings.json` unchanged. After Install and Uninstall, a second Uninstall: `not_installed`. Install (`10:00:00Z`), Uninstall, Install again with the same `PA_NOW` as the first: exit 0, the 7 pa groups are there once each, `backup` = `T/pa/backups/settings-20261202T100000Z-2.json`, and the first backup file has its old bytes.
- C6-G (P24 for uninstall, no stub). With the transcript files of C5-K and Uninstall at `PA_NOW=2026-12-02T10:30:00Z`: `restart_list` = `s4` (`idle_minutes` 20), `s1` (35), `s2` (1410), each with the exact uninstall `reason` of P24. After every run of this step no stub ran and `T/home/Library` does not exist.

## 5. Not tested (no hidden test), with the open questions

- P8: that the run lists the tar after writing it and stops on a difference. A test sees only the result (C1-F: the members equal the files).
- P13: a ledger that changes while the run imports it, and the exit 4 of a failed 12.5 check. No black-box test can change a file at that moment.
- P23: the plist file on disk, `launchctl` and the states `loaded` and `planned`. Every test runs with `PA_NO_LAUNCHD=1`. C5-J checks only the plist text and that nothing is written or run.
- P24: C10 itself (whether a running session picks up new hooks) is UNVERIFIED and has no test.
- P20 step 3: a `settings.json` that another program changes between the read and the rename of an install.
- P7 (d): a plan prefix taken by another root after the plan. P2: a `-2` name for the migrate backups.
- P12: a line whose text is empty after cleaning; a reserved string in a ledger line; a quote q that holds `"`.
- P8: links inside S. P7 `bad_from` with the tar root `/`.
- P8 `backup_unstable`: no black-box test can change a file of S while the tar is written. C1-F checks only a quiet folder.
- Open point (not a test): a machine with no 0.25 state folder cannot pass `wrong_stage` in S4, because `migrate plan` exits 2 when the `--from` folder is missing. The owner's machine has the folder. The later fix is a plan of 0 ledgers for a missing folder; C2-L shows that a 0-ledger plan and run already give a finished migrate run when the folder exists and is empty.
- P13: that a transaction holds exactly 50 entries (C2-H proves multiples of 50 only).
- P15: `rules_reviewed` above 0.
- P16: rotated log files (`events.jsonl.1` …) in the 7-day counts.
- P25: an `install.json` that is not valid JSON; pa handlers in `settings.json` with no `install.json`.
- A second doctor run that fails after the install wrote its files.

## 6. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. LLD extract (word for word)

Sections and parts that S4 does not build are left out or are context only (section 1 of Part 1 names them).

<!-- LLD lines 6-35 -->
## 0. How to read this document

- Every part is a contract: inputs, outputs, invariants, thresholds, error behaviour, logging. "MUST" is a hard requirement. A number is exact unless it says "about". Each rule is stated in one place; other sections refer to it.
- **UNVERIFIED** marks a fact that no probe or code has shown. Appendix C lists each one with its probe and the fallback.
- **Size unit.** Every size limit counts **UTF-8 bytes** of the string. (Bytes are never fewer than the UTF-16 units that Claude Code counts, so a byte limit is always safe.) A cut ends on a UTF-8 character boundary, and the `…` that marks a cut (3 bytes) counts inside the limit.
- **Time.** Stored and logged time is UTC (RFC 3339, millisecond precision). "After T" means strictly later; tests that need an order advance `PA_NOW`. The "cap day" of a UTC time is its calendar date in the time zone `PA_TZ` (default: the system zone).
- **Test seams** (every `pa` process reads them): `PA_HOME` (state folder, default `~/.local/state/plot-armor`), `PA_NOW` (RFC 3339; replaces the clock, but only when `PA_HOME` is under a scratch root (B.5); otherwise it is ignored and logged `pa_now_ignored`), `PA_TZ`, `PA_CLAUDE_HOME` (default `~/.claude`; holds `projects/`, `settings.json`, `commands/`), `PA_CLAUDE_BIN` (default `claude` on PATH; a stub in tests), `PA_EMBED_URL` (default `http://localhost:11434`), `PA_EMBED_MODEL` (default `bge-m3`), `PA_NO_LAUNCHD=1` (install and uninstall skip launchd), `PA_NO_SPAWN=1` (no detached `pa job run`; tests run jobs with `pa job run --drain`), `PA_SCRATCH_ROOTS` (colon list; replaces the B.5 scratch roots, honoured only when `PA_HOME` is under a B.5 root).
- **Gate inputs.** The blind gate 1 and gate 2 authors get sections 0 to 13, 15.2, 15.3 and Appendices A, B, C, D, E, G, I, J, K (14.1). A test of a shape that names a C probe is marked provisional and may change after the probe. The rest of sections 14 to 17 and Appendix H are for the owner and the reviewers.

### Terms

| Term | Meaning |
|---|---|
| Owner | The one human user of the machine. |
| Owner input | (1) a typed message: source id `prompt:<prompt_id>` or `tx:<uuid>`; (2) a pop-up answer: source id `popup:<tool_use_id>:<i>`; (3) a pane action: source id `pane:<ulid>`. Nothing else. A typed or pop-up row is usable only when `confirmed = 1` (4.3). |
| Owner words | The part of an owner input that the owner made: all typed text, the chosen option label(s) and the free-text answer of a pop-up, and the pane action. The pop-up **question** text and its option list are written by the model and are NOT owner words. |
| Session | One transcript file `<sid>.jsonl`. Its id is the file name (= the hook `session_id`). A `sessionId` field inside records is ignored. |
| Chain | A session plus the sessions that continue it (9.7). The chain id is the sid of its first session, or `<sid>:<n>` after a `/clear` that keeps the sid (9.7 rule 7). |
| Cycle | The span of a chain from one start block to the next. The counter lives in `chains.cycle`. |
| Project | The project root of 10.1. |
| Store file | `stores/<project_key>.db` for one project, or `stores/common.db` (the common file, pseudo-project 1, prefix `ALL`). Each entry is a row of exactly one store file (2.1). |
| Level | Where an entry is delivered, from its file and priority (10.3): user CLAUDE.md section (common file, critical), common file (other priorities), project CLAUDE.md section (project file, critical), project file (other priorities). |
| Scope set | For a chain: its projects with role primary or linked, plus the common file (project 1). |
| Strict option | An answer option that makes an entry critical or puts it into the common file (4.11). It applies only from a pop-up answer. |
| Main chat / subagent event | A hook input with an empty or missing `agent_id` is a main-chat event. A non-empty `agent_id` marks a subagent event. |
| Result words | A write command prints `status`. Values: `proposed`, `duplicate`, `conflict` (save only); `applied`, `asked` (other writes); `created`, `updated` (handoff); `refused` (exit 1, with `reason`). `rejected` is only an entry status, never a result. |
| `norm(s)` | Lower case; `’` and `‘` to `'`; `“` and `”` to `"`; each run of whitespace to one space; trim; strip trailing `.,;:!?`. |
| `has_word(s, item)` | `norm(item)` occurs in `norm(s)` where the char before it is not `[a-z0-9]` (or is the start) and the char after it is not `[a-z0-9]` (or is the end). A space inside an item matches one space. |
| `id_in(s, n)` | `norm(s)` holds `n` (the entry number) as a run of digits whose char before is not `[0-9]` and whose char after is not `[0-9]`. So "17" matches "end d17" and "LH-D17" but not "D170" or "117". |


<!-- LLD lines 61-110 -->
### 1.2 Hooks

All hooks: command `pa hook <event>`, settings timeout 10 s. Common rules:
1. If env `PA_DISTILLER=1`: log `{"ev":"distiller_guard_hit"}`, exit 0, no output, no store write.
2. Subagent event (non-empty `agent_id`): no output except the 11.5 deny, no direct store write, one `hook` log line. Exception: PostToolUse and PostToolUseFailure still classify key moments and guard blocks (7.1, 8.1); a match is appended to the spool (2.1) with the parent session id. Its replay writes the `key_moments` or `guard_blocks` row and, for a key moment, queues a distill job for the parent session by the 7.2 rule.
3. Any internal error: log it, print nothing, exit 0.
4. A detached child is started with a new session (setsid), stdin, stdout and stderr on `/dev/null`, cwd `$PA_HOME` (probe P5).
5. Every main-chat hook event sets `sessions.last_hook_at` = now in the transaction it already runs (or in its spool record); `post-tool` and `post-tool-failure` write it only when the stored value is older than 1 hour.
6. Only a session with `sessions.interactive = 1` (4.3) gets a printed block, and only in `config.mode = "live"` (15.2); the rule and its one exception are in 5.2. The 11.5 deny is printed for any session.

| Event (matcher) | Subcommand | Output | p95 budget | Inline work | Spawns `pa job run --drain` after queueing |
|---|---|---|---|---|---|
| SessionStart (`startup`, `resume`, `clear`, `compact`) | `hook session-start` | start block (5.2) | 300 ms | chain resolution (9.7), md section read, selection, receipt | on `compact`: `index_words`, `index_meaning`; `chain_repair` if needed |
| UserPromptSubmit | `hook prompt` | per-message block (5.4), a deferred start block (5.2; 300 ms budget), or nothing | 50 ms | record owner input (4.3); selection | `scan` when the transcript grew ≥ 65,536 bytes past `scan_cursors.off` |
| PostToolUse (`Bash|AskUserQuestion`) | `hook post-tool` | nothing | 30 ms | record a pop-up answer; classify a key moment | `distill` if due (7.2), `index_words` |
| PostToolUseFailure (`Bash`) | `hook post-tool-failure` | nothing | 30 ms | classify build failure or guard block | same |
| PreCompact | `hook pre-compact` | nothing | 200 ms | write `compact_marks` rows (9.7 rule 2) | `scan`, `index_words`, `distill` |
| SessionEnd | `hook session-end` | nothing | 100 ms | set `sessions.ended_at` | `scan`, `distill`, `index_words`, `index_meaning`, `export` if on |
| PreToolUse (`Bash|Write|Edit|Task|Agent`) | `hook pre-tool` | the 11.5 deny JSON, or nothing | 30 ms | guard patterns (11.5); brief id check (9.8); reads only | – |

Hook output (exact; verified for UserPromptSubmit by probe P3, used by 0.25 for SessionStart):

```json
{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"<block>"}}
```

(`"UserPromptSubmit"` for the prompt hook.) Nothing to say → print nothing.

Budget measuring method (for gate 1): the owner's Mac (Apple Silicon), warm file cache, a store fixture of 5,000 entries and 50,000 owner inputs, 200 runs per hook, p95 of wall time from process start to exit. Lock waits are inside the budget: hooks use `busy_timeout` 40 ms (prompt, post-tool) or 200 ms (session-start, pre-compact, session-end) and spool on timeout.

Hook input facts: Appendix J.2. A hook-blocked tool call is a transcript tool result with `is_error: true` whose text starts `PreToolUse:<Tool> hook error:` (seen in real transcripts).

No SubagentStart, Stop or PostCompact hook is registered. PreToolUse is depth only (11.5).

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


<!-- LLD lines 115-289 -->
### 2.1 Store rules

- **Files** (owner decision Q1). One project file `stores/<project_key>.db` per project, created at the first write for that project, and one common file `stores/common.db`. Every file holds the entry tables (2.3 part A) for one project; the common file holds the entries of pseudo-project 1 (prefix `ALL`) and also the machine-wide tables (2.3 part B). Each entry is a row of exactly one file; no entry belongs to two projects.
- WAL mode, `synchronous=NORMAL`, `foreign_keys=ON`. `busy_timeout`: hooks per 1.2; CLI and jobs 10,000 ms.
- One-writer rule (per file): each write is one `BEGIN IMMEDIATE` transaction of at most 50 ms of work; no model call, network call or transcript read inside it. Exempt: migration (batches of 50 entries), the nightly backup (SQLite online backup API), the `compact_marks` insert of one PreCompact (≤ 5,000 rows, one transaction) and a chain merge (9.7 rule 4).
- **Lock order.** A process that holds two write locks takes the common file first, then one project file. It never holds two project files at once.
- **Cross-file write.** WAL gives no atomic commit across files. A write that changes two files (an owner command or answer whose `consumed` row is in the common file and whose edge is in a project file; a level move, 10.3) runs in three steps: (1) **claim**: one common-file transaction inserts the `consumed` row with `state = 'claimed'` and a new ULID `claim` (the primary key refuses a second use: `quote_used`); (2) **apply**: one transaction in each target file, target of a move first, each one also inserting `applied(claim)`; (3) **finish**: `state = 'done'`. A refusal in step 2 deletes the claim, so nothing is consumed. **Recovery** (every write process before its own work, and `pa nightly`): for a `claimed` row older than 30 s, if every target file holds `applied(claim)` → `done`; if the first target holds it and a later one does not → apply the rest (only the archive edge of a move can remain, and it has no checks) → `done`; if no target holds it → delete the row (log `claim_released`).
- **Spool.** Hooks write only the common file. A hook that times out on the write lock writes all records of that run to one file `spool/<ulid>.json`: a JSON array `[{"type":"owner_input|receipt|key_moment|guard_block|session|compact_marks","payload":{…}}, …]`, and still prints its output. A process that gets the common-file write lock first replays spool files, oldest ULID first: a hook at most 5 files, any other `pa` process up to 200. Each replayed file is deleted after commit. A prompt hook reads the spooled receipts of its own chain before it picks items, so it never prints an item twice in one cycle (I11). Replay is idempotent (natural keys: `owner_inputs.source_id`, `receipts.id`, `guard_blocks.tool_use_id`, `key_moments.tool_use_id`, `sessions.sid`, `compact_marks(uuid, sid)`), so the replay order of files with equal time does not matter. The ±5 s text-hash dedup of 4.3 also applies at replay. A receipt replay also replays its deliveries and sets `chains.cycle = max(chains.cycle, receipt.cycle)`.
- Mode 0600 on create, checked at each open, fixed and logged (`mode_fixed`) if wrong.
- **Schema version** in each file's `PRAGMA user_version`; `pa` refuses to write when any file has a newer version (exit 3). **Upgrade, all files or none:** copy every store file to `backups/upgrade-<ts>/`; upgrade the files one by one, each in one transaction that also sets its `user_version`; if one fails, restore every file already upgraded from its copy, log `schema_upgrade_failed`, exit 3. A process that finds files with mixed versions writes nothing, runs this restore and logs it. The nightly backup also loops over every file into one set `backups/<ts>/`.
- Readers open the files they need (common, primary, linked) read-only, one after the other; no snapshot across files is promised.

### 2.2 Ids

- Entry id `<PREFIX>-D<n>`. PREFIX is the prefix of the entry's file: `ALL` for the common file (reserved), else the project's prefix (2 to 6 chars, `[A-Z][A-Z0-9]*`, unique). `n` is numbered per file, never reused; new = `max(n) + 1`. Imported entries keep their 0.25 number. Every stored or delivered reference to an entry uses the full id, so a reference to another file always carries its prefix.
- **An id never changes.** A move to another file (10.3) creates a new entry, with a new id, in the target file; the old row is archived with `moved_to` = the new id.
- Short form `D<n>` or `<n>` resolves in the file of the chain's primary project. If that file has no such number, exit 2 `unknown_id` with the full ids that have it in the common file and in the linked projects.
- Conflict id `C<n>` (numbered per file; a reference from another file is `<PREFIX>-C<n>`); job, receipt, pane action, question, claim, spool file: ULID, monotonic (within one millisecond the random part is incremented), so ULID order is creation order inside one process, also under a fixed `PA_NOW`.
- Question tag: 8 random lower-case hex chars, unique over all files (the creator checks every file and draws again on a collision). It binds answers to the question (4.11).
- Receipt marker: `PA-R` + 8 random lower-case hex chars, new for each receipt.
- An archived id with a `replaces` successor or a `moved_to` value resolves to the newest active successor in `show` and in delivered references (`LH-D120 -> LH-D131`), at most 10 hops; a loop is logged as an error.
- **Text never changes.** Entry `text` and `why` are fixed at save time. A change is a new entry with a `replaces` link (through `pa save --replaces`). Two exceptions, updated in place by their writer: guard lines (8.2) and handoff notes (6.2). `priority`, `status` and `hold` change only through section 3 edges.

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


<!-- LLD lines 364-392 -->
### 4.2 Cleaning (every stored free-text field)

Applies to entry `text`, `why`, `labels`, the quote, handoff fields, guard `reason`, `shape`, `alternative`, question text, and `owner_inputs.words`:
1. Replace each char U+0000 to U+001F, U+007F, U+2028, U+2029 with one space; collapse runs of spaces; trim.
2. Reserved strings (case-insensitive substring after step 1): `[plot armor]`, `pa-r` followed by 8 hex chars, `critical (always follow)`, `all projects (common`, `index (open one`, `open handoff notes`, `waiting for the owner`, `how to use plot armor`, `plot-armor:begin`, `plot-armor:end`, `<system-reminder`, `</system-reminder`, `[q:`, `<!--`, `-->`. In a model-written field (save, handoff, question parts taken from entries) a hit refuses the write: `reason: reserved_text`. In a code-written field from tool output (guard fields) each hit is replaced with `[x]`. In owner words each hit except `[q:` is replaced with `[x]` (a typed tag stays readable for 4.11).
3. Secret masking (B.1) for stored transcript-derived text; for `pa save` and handoff fields a secret refuses the write (V4).

### 4.3 Owner-input records and lookup

**Provenance.** Owner inputs come only from main-chat hook events (`hook prompt`, `hook post-tool`) and the scan of main transcript files, only from a session with `sessions.interactive = 1`, and (typed records) only from a record with `"origin":{"kind":"human"}` (J.1). Data (all 6,014 transcript files, 2026-12-02): `sdk-cli` 5,440; `claude-desktop` 482, of which 142 not scratch and only 21 hold an `origin.kind = "human"` record; `cli` 84 (82 not scratch); `sdk-ts` 1 (owner decision Q7).

`sessions.interactive` (NULL = not known yet) is set by hooks and the scan. It never moves from 1 to 0; a 0 from (a) is final:
- (a) 0: the entrypoint is not in `config.interactive_entrypoints` (default `["cli","claude-desktop"]`), the session is scratch (B.5), or its first user record starts with `PA-DISTILLER`. The hook reads env `CLAUDE_CODE_ENTRYPOINT` (C20), the scan the first user record's `entrypoint`. `sdk-cli` = `claude -p`; `sdk-ts` = Agent SDK.
- (b) 1: a typed record (rules below) carries `origin.kind = "human"`. The scan tests this; a hook tests it on the last 64 KB of `transcript_path` while the value is NULL.
- (c) 1: the hook env says `cli` and (a) does not apply (a headless child of a `cli` chat has `sdk-cli`).
- (d) 0, which only the scan can move to 1 by (b): the first typed record has no `origin`. A hook decides `claude-desktop` only by (b) until probe C21 gives a hook-side value (an agent's `claude -p` run inside a desktop chat inherits `claude-desktop`).
- (e) A session that joins a chain (9.7) with NULL takes its predecessor's value.
- Order: (a) wins over all; (b), (c), (d) and (e) apply only while the value is NULL, except that the scan's (b) moves a 0 from (d) to 1. Hooks set (a) to (c); the scan sets (a), (b) and (d).
- Fail closed: no owner input while the value is not 1. Log `owner_input_skipped` once per session (`why`: `not_interactive`, `scratch`, `missing`, `no_origin`). `pa doctor` fails when the last 7 days hold typed records in non-scratch `cli` or `claude-desktop` sessions and none of them has `origin.kind = "human"` (Claude Code dropped or renamed the field). Never from subagent files.
- **Harness opt-in** (the only exception; Stage 2, 14.3): `config.harness_scripted_owner = true`, written by the harness before the run and honoured only when `PA_HOME` is under a scratch root (the live store ignores it). With it, `sdk-cli` sessions get 1, rows are confirmed without the `origin` test, and typed text can apply a strict option (owner decision 2; 4.11). A `PA-DISTILLER` session stays 0 (rule (a) wins).
- **Confirmed rows.** A row written by `hook prompt` or `hook post-tool` starts with `confirmed = 0` and is not owner input until the scan sets `confirmed = 1`: a typed row when the scan finds its record (same chain, same `text_sha`, ±5 s) with `origin.kind = "human"`; a pop-up row when the scan finds the user record with that `tool_use_id` and a `toolUseResult`. A row the scan writes itself is confirmed at once (it has read the record). A hook row whose record has no `origin.kind = "human"`, or that is still 0 when the scan cursor is 60 s past its `ts` or 24 hours have passed, is deleted (log `owner_input_revoked`). Pane rows are confirmed at once. `hook prompt` writes a typed row only when the value is 1, after the typed-record rules below (empty after them → not owner input).

Records (`owner_inputs`):
- **Typed.** Written by `hook prompt` (source `prompt:<prompt_id>`). The scan writes a message the hook missed: source `prompt:<promptId>` if the record has `promptId` (equality with the hook value: C4), else `tx:<uuid>` (no sid, so a record copied into a successor file maps to the same id). Dedup: the same chain and the same `text_sha` = SHA-256 of `norm(words)` within ±5 s is one message; the second writer (hook, scan or spool replay) skips it. A typed record is a user record with no `isMeta`, no `isCompactSummary`, no `tool_result` block, reminders removed, not starting with a `WRAPPER_PREFIXES` value (B.3) or `[Request interrupted`; a `/pa …` command is typed, with its args as words: the scan reads a record that holds `<command-name>/pa</command-name>` in its first 200 bytes (either order with `<command-message>`) and takes the `<command-args>` content (shape: C2).
- **Words kept:** cleaned (4.2) and masked; text between triple-backtick fences removed; lines starting with `>` removed. Paste suspect (best effort): more than 2,000 bytes or more than 30 lines.
- **Pop-up.** One row per question of an AskUserQuestion call, source `popup:<tool_use_id>:<i>` (i = question index from 0). Read from the user record's `toolUseResult` (`questions[i].question`, `questions[i].options[].label`, `answers` = `{question: answer}`; J.1), or from the hook `tool_response` with the same shape (C3). `question` = the question text + option labels (model-written; cleaned by 4.2 step 1 and masked only); `labels` = the chosen labels (a multi-select answer is split on `, `); `words` = the answer string. An answer that equals no option label is free text ("Other"). `QA_RE` (B.3) is the last resort when `toolUseResult` is missing.
- **Pane.** `pane_actions` row; words = `<action> <target> <value>` (11.2).

Lookup for a quote:

<!-- LLD lines 872-876 -->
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
## Appendix C. UNVERIFIED items and their probes (run before the build)

Run order: C19, C3, C20, C21, C22, C23, C24, C9 and C16, C13 and C1, C11, then the rest.

| # | Question | Fallback if the answer is bad |
|---|---|---|
| C1 | Live PostToolUseFailure payload; does it fire for a PreToolUse hook block? | the scan (8.1) |
| C2 | Does UserPromptSubmit fire for a typed `/pa …`, and what is in `prompt`? | the scan records it |
| C3 | Does PostToolUse fire for AskUserQuestion, and what is the `tool_response` shape? | the scan (`toolUseResult`, then `QA_RE`) |
| C4 | Is the hook `prompt_id` equal to the transcript `promptId`? | dedup by text hash ±5 s (4.3) |
| C5 | (a) Attachment record for SessionStart and UserPromptSubmit context (`hook_additional_context` with `hookEvent` seen); (b) session ids on `/clear` and `--resume` (n = 1 seen: `/clear` made a new file) | (a) search all records in the 60 s window; (b) 9.7 rule 7 keys on `source` |
| C6 | Is the successor's `compact_boundary` on disk, and inside the first 1 MB of the file, when its SessionStart runs? (P1 review: 103 KB to 183 KB of metadata records come before it in 4 of 6 real successors.) | provisional chain + `chain_repair` (9.7) |
| C7 | Mod pane API (buttons, refresh) | 11.4 fallback |
| C8 | Weekly plan limit in tokens. Measured 2026-12-02 (1 call, stripped flags): T_in 14,846, T_out 4,107, $0.0049, 18.0 s; at the cap of 100: 1.48M in + 411k out per day. | the owner reads `/usage` before the switch and sets `config.weekly_limit_tokens`; until then the 7.6 alert is off and `pa doctor` warns |
| C9 | With the 7.4 flags, do user hooks fire? (cost probe inferred "no settings loaded") | layer 2 (`PA_DISTILLER=1`) + I13 second form |
| C10 | Do running sessions pick up hook changes without a restart? | restart list assumes not |
| C11 | Is the 10,000 limit per hook command for every SessionStart source and not shared? | 0.25 live use suggests per command; else reduce to one shared budget |
| C12 | Does a failed Bash call (exit ≠ 0) go only to PostToolUseFailure? | the scan's `is_error` rule |
| C13 | Do subagent PostToolUse / PostToolUseFailure payloads carry `agent_id`? | the scan of subagent files |
| C14 | A reliable marker for `pa save` inside a subagent Bash | allowed; the quote must be in the chain's confirmed owner words |
| C15 | Pure-Go SQLite: process start + open + one read within 30 ms | raise budgets after measurement |
| C16 | The 7.4 flags give the same isolation on the installed version (checked by `pa doctor` at install) | refuse to enable the distiller |
| C17 | Continuation rule (9.7) on ≥ 20 real pairs. Measured 2026-12-09 (C17, P1): only 7 relations exist on this machine, in 5 folders. The successor starts 0.9 h to 110 h after its boundary; the predecessor can keep being written after that. Rule 1 finds 6 of 7; the miss (`2344e79a`) has 1,189 copied records and no leading boundary. In 4 of 6, U is in 2 other files. Rules 3, 4 and 6 in the P1 form pick the predecessor in 6 of 6 (the old "newest `ts`" rule picks a sibling in 1, the old rule 4 picks a grandparent in 1). C17 had the direction of `8e17f606` and `5dd7988c` reversed (file birth time and record `sessionId` show `8e17f606` first). Open: ≥ 20 pairs; a successor with copied records and no leading boundary. | `chain_unresolved` count in Stage 3; a successor that rule 1 misses starts a new chain, and I7 does not see it |
| C18 | The later `logicalParentUuid` is on disk when PreCompact reads the transcript | 9.7 rule 4 repair job |
| C19 | Main-chat Bash has `CLAUDE_CODE_SESSION_ID` equal to the transcript sid, also after a continuation | session-bound commands exit 2 `no_session`; capture then comes only from the distiller |
| C20 | (a) The hook env has `CLAUDE_CODE_ENTRYPOINT` equal to the transcript `entrypoint` (the main-chat Bash env has `cli`). Data answers part: a headless child of a desktop chat inherits `claude-desktop` (C21). (b) Do prompts that a scheduler, loop command or remote channel puts into an interactive session reach UserPromptSubmit, and what `origin` do their records carry? | (a) the hook records no owner input; the scan records it from the fields; (b) the scan's `origin` test revokes such rows (4.3) |
| C22 | AskUserQuestion takes a question of 1,300 bytes and labels of 27 bytes, shows them in full, and returns the question byte-identical in `toolUseResult`. A label with `, ` (`All projects, critical`) is split only when `multiSelect` is true. | strict questions cut to what the probe shows works, and the fixed text shortened; never a cut why (owner decision 3) |
| C23 | PreToolUse for Bash, Write, Edit, Task and Agent: `tool_input.prompt` of Task/Agent is visible (seen in a probe); the `permissionDecision: deny` reason reaches the model; the hook also fires for subagent tool calls. | the guard and the brief check only log (`guard_deny`, `brief_bad_id`) and I12 reports |
| C24 | Claude Code 2.1.326 loads `<root>/CLAUDE.local.md` and the user `CLAUDE.md` at session start and after compaction, and reads a file renamed over the old one. | project sections go only into `CLAUDE.md`; the `md_target` question is dropped |
| C25 | The Fable model alias works with `claude -p --model` on the installed version. | the full model id in `config.priority_pass_model` |
| C21 | Which value that a hook can see separates a desktop owner chat from an agent's `claude -p` run that inherits `claude-desktop`: the parent command line (`-p`, `--print`), a stdin field, or the transcript record? Is the current prompt's record on disk when UserPromptSubmit runs? | the hook decides `claude-desktop` sessions only by 4.3 rule (b) on the transcript: no typed row from the hook until then, and a new desktop chat gets its start block deferred to its first or second message (5.2) |
| C26 | The file birth time (`st_birthtime`) of a transcript is its creation time, also after Claude Code rewrites the file (P1: consistent with record order on 12 files; files rewritten by rename or restored from a backup not checked; P1 review: `cp`, a rename and a restore give a later time, `utime` to an earlier time moves it back). Part of the first-seen time of every file (9.7 rule 1). | too late: the true predecessor is dropped → `chain_unresolved` or a false fork; too early or not known: the file stays a candidate, rule 4 step (e) drops a copy of S, and the cycle guard refuses a `pred_sid` cycle |

<!-- LLD lines 1309-1338 -->
## Appendix D. Log format (`events.jsonl`)

Each line: `{"ts","v","ev","sid","chain","project"}` + fields below. Entry text, quotes and prompts are never logged; only ids, lengths, kinds, reasons. Error traces are masked and cut to 20 lines.

| ev | Fields |
|---|---|
| `hook` | `event`, `source`, `agent_id`, `ms`, `bytes`, `result` (`printed`, `empty`, `subagent`, `spooled`, `not_interactive`, `deferred`, `error`) |
| `save` | `id`, `status`, `kind`, `priority`, `origin`, `flags`, `reason`, `source_kind`, `lens` |
| `question`, `answer` | `question_id`, `entry_id`, `reasons`, `choice`, `answer_source`, `reason` (a refused answer) |
| `status` | `id`, `field`, `from`, `to`, `actor`, `source` (3.1) |
| `conflict_open`, `conflict_close` | `conflict_id`, `new_id`, `old_id`, `type`, `reason`, `score`, `close_source` |
| `job` | `job_id`, `type`, `trigger`, `status`, `attempts`, `ms`, `calls`, `tokens_in`, `tokens_out`, `cost_usd`, `lines_valid`, `lines_invalid` |
| `distill_capped`, `job_drop`, `lease_lost`, `embed_fail` | `job_id` |
| `spool_write`, `spool_replay` | `type`, `count` |
| `guard_block` | `guard`, `agent_id`, `has_alternative` |
| `chain_merge`, `chain_fork`, `chain_unresolved` | `old_chain`, `new_chain` |
| `capture_both`, `distill_drop`, `distill_skip` | `entry_id` or `window` |
| `linked_critical_cut`, `linked_index_cut`, `block_over` | `receipt`, `bytes`, `step`, `project` |
| `delivery_check` | `receipt`, `delivered` |
| `owner_input_skipped` | `entrypoint`, `why` (`not_interactive`, `scratch`, `missing`, `no_origin`) |
| `owner_input_revoked` | `source_id`, `why` (`no_origin`, `no_record`) |
| `md_sync`, `md_markers_bad`, `md_line_missing`, `md_line_restored` | `file`, `project`, `lines`, `outside_sha_before`, `outside_sha_after`, `entry_id`, `receipt` |
| `guard_deny`, `brief_bad_id`, `brief_bad_id_override` | `tool`, `rule`, `ids`, `agent_id` |
| `claim_released`, `move`, `level_duplicate`, `view_skipped` | `claim`, `old_id`, `new_id`, `ids` |
| `pane_action`, `pane_undo` | `action_id`, `action`, `target` |
| `usage_alert` | `share`, `tokens`, `limit` |
| `schema_upgrade`, `schema_upgrade_failed` | `from`, `to`, `files` |
| `handoff_write`, `handoff_done`, `link`, `owner_input` | `id`, `rev`, `project`, `role`, `source_id`, `kind` |
| `fable_pass` | `run_id` (ULID), `batch`, `status` (`done`, `failed`), `lines_valid`, `lines_invalid`, `cost_usd` |
| `distiller_guard_hit`, `mode_fixed`, `pa_now_ignored`, `migrate`, `error` | free fields |

<!-- LLD lines 1353-1387 -->
## Appendix G. CLI reference

### G.1 Subcommands

Common: write commands print one JSON object with `status` (Terms); read commands print text, or JSON with `--json`. Exit 0 = done, 1 = `refused` (JSON `reason`), 2 = usage error, unknown id, `no_session` or `no_project`, 3 = store busy after retries or schema version problem (2.1), 4 = internal error. Every write logs its event (Appendix D). Session-bound commands (marked S) need a live session (4.3: `no_session` exit 2, `session_not_live` exit 1).

**Project context** of a command that is not given an entry id with a prefix: `--project P` if given; else the primary project of the chain of `CLAUDE_CODE_SESSION_ID` when that session is known; else the registered project whose root holds the cwd (10.1); else exit 2 `no_project`. The same rule resolves short ids (2.2) and serves `recall`, `open`, `brief`, `list`, `show`, `changes` and `pane --json` (which shows that project and the common file). A full id never needs a context.

| Command | Arguments | Output (JSON fields or text) | Refusals (exit 1 `reason`) / edges |
|---|---|---|---|
| `save` (S) | 4.1 | G.2 | 4.4 |
| `ask <qid\|tag>` | – | the exact AskUserQuestion input: `{"questions":[{"question":"<questions.text>","header":"Plot Armor","multiSelect":false,"options":[{"label":"…","description":""}]}]}` | `question_closed` |
| `answer <qid\|tag\|id\|Cn>` (S) | `--choice`, `--quote` | `status` (`applied`), `question_id`, `entry_id`, `transition` `[from,to]`, `next_ask` (G.2 `ask` or null) | 4.11 order (`question_closed`, `wrong_chain`, `quote_not_found`, `quote_used`, `question_not_shown`, `answer_not_bound`, `ambiguous_owner_words`, `answer_mismatch`); 4.12 (`level_full`) |
| `confirm <id>` / `reject <id>` (S) | `--quote` | `status` (`applied`, `asked`), `id`, `from`, `to`, `ask` | 11.1; `not_proposed`, `level_full`, `answer_needed` (4.12); proposed → active / rejected; `asked` per 3.2 |
| `set <id>` (S) | one of `--priority p`, `--scope project\|all`, `--project P`; `--quote` | `status` (`applied`, `asked`), `id`, `field`, `old`, `new`, `new_id` (a move), `ask` (G.2 `ask` or null) | as above; `level_full`, `conflicts_with:<id>` (4.6), `demote_first`, `not_allowed` (3.2); `asked` per 3.2 |
| `end <id>` / `restore <id>` (S) | `--quote` | `status` (`applied`, `asked`), `id`, `from`, `to` | as above; `not_active` (also for a proposed entry: `reject` is the owner path) / `not_archived`, `replaced_by:<id>`, `conflicts_with:<id>`, `level_full` |
| `done <id>` (S) | `--evidence "<≤200>"` | `status` (`applied`), `id` | `not_task`, `not_open`, `critical_task` (the owner uses `end`); a non-critical task, active or proposed hold 0 → archived |
| `link [<name\|PREFIX>]` (S) | `--decline`, `--quote` | `status` (`applied`), `chain`, `project`, `role` | command-quote rule |
| `show <id>` | `--json` | entry fields, file, sources (quote, kind, verified), links, conflicts, handoff fields; follows `replaces` and `moved_to` | exit 2 unknown id |
| `list` | `--project P --kind k --priority p --status s --labels l --questions --limit N` (default 50) | index lines (5.2 format) or JSON array of rows (11.2 row); `--questions`: visible pending questions, one per line `{qid} {tag} {text}` | – |
| `changes` (S) | `--json` | the 5.4 item 3 content for this chain, no cap, no delivery rows written | – |
| `brief "<words>"` | `--project P` | 9.8 text | – |
| `recall` / `search`, `open` | 9.2 | 9.2 text | exit 3 if the index is missing and not built in 30 s (a build job is queued) |
| `handoff write` (S) / `prompt <id>` / `done <id>` (S) / `list` | 6.2 / – / 6.4 / `--all` | 6.2 JSON / 6.3 text / `status`, `id`, `state` / lines `- {id} {state} {age} {title}` | `secret:<kind>`, `reserved_text`, `author_cannot_close` |
| `pane --json`, `act` | 11.2 | 11.2 | `not_pane`, `popup_needed`, `undo_stale` |
| `statusline` | stdin JSON (J.2) | one line (11.3) | never fails (prints `PA · error` on error) |
| `hook <event>` | stdin JSON | 1.2 | never fails |
| `job run` | `--drain` or `--id <job>` | log only | – |
| `job list` | `--status s --json` | rows of `jobs` | – |
| `nightly` | `--no-backup` | log only; steps in order: claim recovery (2.1), spool replay, `chain_repair` queue and drain (9.7 rule 4), question normalisation (4.10), missed SessionEnd distill jobs (7.2), index catch-up and missing entry vectors (`embed_entries`), deferred distiller questions (4.8), backup of every store file, delivery check (5.6), md sync of every file (10.4), level sweep (4.7), view refresh (12.6), purges (`owner_inputs.words` older than 30 days set to '', `compact_marks` older than 30 days), gate 2 checker if configured | – |
| `doctor` | `--json` | checks: binary version, `claude --version` ≥ 2.1.326, schema versions and modes of every store file, the exact hook entries, spool backlog, Ollama, pane availability, distiller flag isolation (C16), md file states, `origin` presence (4.3), `owner_input_skipped` counts of 7 days, `level_duplicate` count | exit 1 if any check fails |
| `install` / `uninstall` | 15.2: `--capture`, `--switch --confirm <qid>`, `--dry-run`; `--from-backup`, `--purge`, `--remove-md` | `status`, `diff`, `restart_list` | `unreviewed_rules`, `op_not_confirmed`, `wrong_stage` |
| `migrate plan` / `run` / `review` (S) / `fable-pass` (S) / `status` / `rollback` | 12; `review --proposals`; `fable-pass --confirm <qid>`; `rollback --confirm <qid> [--purge]` | plan files / `status`, counts per ledger / the 12.4 batch JSON / `status`, `run_id`, counts / the 12.4 status JSON / `status` | `already_imported`, `op_not_confirmed`, `wrong_stage` |
| `export --vault` | – | `status`, `files` | off unless `config.export_vault`; writes `$OBSIDIAN_VAULT_PATH/plot-armor/<project_key>.md` = the 12.6 view text with front matter `type: plot-armor-export`, `project`, `updated`; secret scan per entry; common-file entries only if `config.export_common` |


<!-- LLD lines 1403-1420 -->
### G.3 Config (`config.json`)

| Key | Default |
|---|---|
| `mode` | `capture` or `live` (15.2) |
| `distill_daily_cap` | 100 |
| `weekly_limit_tokens` | null (set from `/usage` before the switch; 7.6, C8) |
| `usage_alert_share` | 0.02 |
| `priority_pass_model` | the Fable model alias (C25) |
| `meaning_search` | true |
| `interactive_entrypoints` | `["cli","claude-desktop"]` |
| `harness_scripted_owner` | false (honoured only with `PA_HOME` under a scratch root; 4.3) |
| `status_compose` | previous statusLine command or empty |
| `export_vault`, `export_common` | false, false |
| `gate2_checker` | empty |

Fixed in 1.0: 9,899 / 2,000 bytes per block; `PROJECT_MD_MAX` 5,200, `USER_MD_MAX` 2,000, `COMMON_MAX` 1,500, `CRIT_BLOCK_MAX` 5,200 bytes; strict question ≤ 1,300 bytes; verifier thresholds (meaning 0.90 until S1-e); RRF k = 60; distiller concurrency 2.


<!-- LLD lines 1437-1461 -->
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
