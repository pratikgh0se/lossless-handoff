# Contract: Plot Armor S3 Capture hooks (`pa` binary)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has two parts. Part 1 fixes the S3 scope, the rulings, the test harness and the clauses of each step. Part 2 is a word-for-word extract of the approved low-level design (LLD v6). Part 2 is the rule text. If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line. The builder then takes the simplest reading of Part 2.

## 1. Product and scope

`pa` is one static Go binary (`CGO_ENABLED=0 go build ./cmd/pa`, module at the repo root, pure-Go SQLite). Stages S1 and S2 and the fixes f1 to f4, f7 and f11 are built and merged: `pa list`, `pa show`, `pa nightly --no-backup`, `pa hook session-start`, `pa hook prompt`, `pa hook post-tool`, `pa save`, `pa ask`, `pa answer`, `pa migrate plan`, `pa changes`. Their behaviour stays, and their released tests run again in every S3 gate. In capture mode (the default) no hook prints a block.

S3 adds:

- the spool write contract: what a spool record may hold, and what replay does with a bad file (step 1);
- `pa hook pre-compact` and `pa hook session-end`, and the purge of old `compact_marks` rows in `pa nightly` (step 2);
- the chain rules of LLD 9.7 in `pa hook session-start`: join, new chain of `clear`, provisional chain (step 3);
- `chain_repair` inside `pa nightly` (step 4);
- key moments and guard blocks in `pa hook post-tool` and `pa hook post-tool-failure` (step 5);
- `pa hook pre-tool`: the guard of LLD 11.5 and the brief id check of LLD 9.8 (step 6);
- a security audit record (step 7; it has no hidden test and no clause here).

Not in S3, and never tested: the job runner (`pa job run`, claim, lease, slots, fencing, any spawned process), distill jobs and the 7.2 due rules, the `guard_line` job itself and the 8.2 line, the `scan` job and the scan side of key moments and guard blocks, the `alternative` field of 8.1, `pa brief` (the command), `pa install`, `pa doctor`, hook registration, the `index_words`, `index_meaning`, `embed_entries` and `export` jobs, md sync, the pane, the status line. S3 spawns no process (`PA_NO_SPAWN` stays honoured). S3 writes no file outside `PA_HOME`.

## 2. Rulings (they add to Part 2)

### 2.1 Kept from S1 and S2

- K1. There is no test-only command and no test-only environment switch. Each step is observed through the commands that exist at that step, the files under `PA_HOME`, and the log.
- K2. Bootstrap: every `pa` command first creates what is missing of the `PA_HOME` folder, its subfolders `stores/`, `spool/`, `logs/`, `migrate/`, `tmp/` (mode 0700), `config.json` with the G.3 defaults (mode 0600) and `stores/common.db` (mode 0600) with DDL part A and part B, the `projects` row of id 1 and the three `meta` rows. An existing `config.json` is not rewritten. A project file is created only at the first write for that project.
- K3. Unknown session (S1 ruling R3): a main-chat `hook prompt`, `hook post-tool`, `hook post-tool-failure`, `hook pre-compact` or `hook session-end` event for a sid with no `sessions` row creates a `chains` row (`chain` = the sid, `provisional` = 1) and the `sessions` row (`sid`, `chain`, `transcript` = `transcript_path`, `cwd`, `started_at`, `last_hook_at`). The project root comes from the `cwd` by 10.1; the chain gets that project with `role` `primary`. `hook session-start` follows N8 and N9 in place of this rule. `hook pre-tool` creates no row (N16).
- K4. `config.mode` default is `capture`. A test switches delivery on with the file `PA_HOME/config.json` = `{"mode":"live"}` (S2 ruling T1).
- K5. Spool `payload` = the row of the target table, keyed by its DDL column names. Exceptions: the `receipt` payload (S2 ruling T13) and the `compact_marks` payload (N5).
- K6. Time format: stored and logged times are UTC text `YYYY-MM-DDTHH:MM:SS.mmmZ`. With `PA_NOW=2026-12-02T10:00:00Z` the stored value is `2026-12-02T10:00:00.000Z`. "The event time" = the `PA_NOW` of the hook run.
- K7. A hook that prints a block prints the JSON of S2 ruling T3. A hook that prints nothing prints 0 bytes on stdout. Every hook run exits 0.
- K8. Hidden tests are Python 3 standard library only.
- K9. The S2 rulings T2 to T13 stay, except T2: in S3 `hook session-start` follows N8 and N9. (Change v3, decision D11 of Pratik: the released S2 test `test_d2_d_each_start_block_has_its_receipt` drops its `clear` round, because under N9 a `clear` of a known sid starts a new chain `<sid>:2` with cycle 1; its `startup`, `resume` and `compact` rounds stay. C3-G tests `clear`.)

### 2.2 New in S3

- N1 (order of checks, all 7 hooks). `pa hook <event>` with `<event>` = `session-start`, `prompt`, `post-tool`, `post-tool-failure`, `pre-compact`, `session-end` or `pre-tool` does this, in this order:
  1. `PA_DISTILLER=1`: 0 bytes printed, no store write, no spool file, log `distiller_guard_hit`. No `hook` line is required.
  2. stdin that is not a JSON object, or with no `session_id`: 0 bytes printed, no store row changes, one `hook` line with `result` `error`.
  3. a non-empty `agent_id` (a subagent event): 0 bytes printed except the deny of `hook pre-tool`; no direct store write; `hook post-tool` and `hook post-tool-failure` follow N15.
  4. else the main-chat work of the event.
  An internal error at any point (also a common file that cannot be opened): the error is logged with an `error` line, 0 bytes are printed, exit 0.
- N2 (`hook` log line). Each hook run of cases 2 to 4 logs exactly one `hook` line with `event` = the subcommand word, `agent_id`, and `result`. `result` is: `error` (case 2 or an internal error that the hook could log); `subagent` (case 3, also when a record went to the spool); `spooled` (a main-chat run that wrote a spool file); `printed` (`hook pre-tool` printed a deny, main chat or subagent); else `empty` or `not_interactive` (S1 rule: `not_interactive` when `sessions.interactive` is not 1 after the event). No test of S3 tells `empty` from `not_interactive` for the new hooks, and no test asserts `ms` or `bytes`. When the common file cannot be opened at all, no `hook` line is required; at least one `error` line is.
- N3 (output). `hook post-tool`, `hook post-tool-failure`, `hook pre-compact` and `hook session-end` print 0 bytes in every case. `hook pre-tool` prints the deny JSON of N17 or 0 bytes.
- N4 (jobs). S3 inserts `jobs` rows of two types only: `chain_repair` and `guard_line`. No S3 code inserts a row of another type, in any mode. A new row has: `id` a 26-char ULID; `type`; `status` `queued`; `attempts` 0; `created_at` = the event time; `trigger` = a JSON array of 1 or more strings (their text is free); for `chain_repair` `sid` = the session S of N11; for `guard_line` `project_id` = the project and `sid` NULL. Queue rule (7.7): no second row is inserted while a `queued` row of the same (`type`, `project_id`, `sid`) exists. No test asserts `project_id` of a `chain_repair` row or the length of `trigger`.
- N5 (spool write contract; design A2, notes F1501). A spool file is a file `spool/<name>.json`. An `owner_input` record for a sid with no `sessions` row and no `session` record in the file is accepted only when its `chain` = its `sid` and no `sessions` row has that chain (rule 5; released S1 tests replay such records). Replay accepts a file only when all of these hold; else the file is bad (N6):
  1. Its size is at most 1,048,576 bytes.
  2. Its content is one JSON array of 1 or more records. Each record is an object with exactly the keys `type` and `payload`; `type` is one of `owner_input`, `receipt`, `key_moment`, `guard_block`, `session`, `compact_marks`; `payload` is an object.
  3. Every key of a payload is a DDL column of its target table (plus `deliveries` for `receipt`; `compact_marks` has its own keys). A TEXT column takes a JSON string, an INTEGER column a JSON number with no fraction; JSON `null` only for a column without NOT NULL. A time column (`ts`, `started_at`, `ended_at`, `last_hook_at`) takes a string in the K6 form. Every column that is NOT NULL and has no DEFAULT must be there.
  4. `session` (table `sessions`): if no `sessions` row has its `sid`, then `chain` = `sid` and `pred_sid` is absent or `null` (a spool record never puts a new session into another chain). For a known `sid` the replay changes only `interactive` (from NULL), `last_hook_at` (the later time wins) and `ended_at` (set when the payload has a time); `chain`, `pred_sid`, `transcript`, `cwd` and `started_at` of the row never change. (change v5, ruling O10, audit run-5) A non-empty `cwd` is an absolute path (the hook path writes no other, 4.3). For a `sid` with no `sessions` row that has the clear form `<x>:<n>` (n > 1, digits only), no `chains` row has the name `sid` (a spool record must not put a new session into another chat's clear chain). The `transcript` value is stored as it is; its readers check it (N11 ruling O9, and the scan).
  5. `owner_input` (table `owner_inputs`): `kind` is `typed` or `popup`; `confirmed` is absent or 0; for `typed`, replay stores `text_sha` = SHA-256 of `norm(words)`, the value that the hook computes, whatever the record holds, and the `typedSeen` dedup uses that value (change v5, ruling O11, audit run-5: the scan confirms a typed row by `text_sha`, so a row with other words must not carry the hash of a message that the user will type); `chain` = the chain of its `sid` (the stored `sessions` row, or a `session` record earlier in the same file); for a `sid` with neither, `chain` = `sid` and no `sessions` row has `chain` = that value (so a record with sid and chain `<sid>:2` cannot write into the clear chain `<sid>:2` of a real session); else `bad_record` (orchestrator ruling O2: a spool record must not put owner words into another chat's chain).
  6. `receipt` (table `receipts`, S2 ruling T13): `cycle` is 1 or more; a `chains` row for `chain` exists when the record is applied (a `session` record earlier in the same file can create it); `cycle` is at most that row's `chains.cycle` + 1; `deliveries` is an array of objects with only `deliveries` columns; each delivery has `chain` = the receipt's `chain`, `cycle` = the receipt's `cycle`, `receipt` = the receipt's `id` and `hook` = the receipt's `hook`.
  7. `key_moment` (table `key_moments`): `type` is `commit`, `pr`, `build_fail` or `guard`; `detail` is at most 300 bytes.
  8. `guard_block` (table `guard_blocks`): `guard` is at most 24 bytes; `reason`, `shape` and `alternative` at most 120 bytes each.
  9. `compact_marks`: `payload` = `{"sid": "<sid>", "ts": "<K6 time>", "uuids": ["…", …]}` with exactly these 3 keys; `uuids` holds 1 to 5,000 strings of 1 to 64 bytes each. Replay writes one `compact_marks` row (`uuid`, `sid`, `ts`) per element; a row that exists stays.
  5a. (change v2, ruling O6; built in step 3 for the clear family and in step 4 for merges) Before the chain test of rule 5, replay resolves a record's `chain` C: while the `chains` row of C has `merged_into` set, C becomes that value (at most 10 hops; a loop makes the record `bad_record`). The record is then accepted when the resolved C equals the resolved chain of its `sid`, or when C is a former chain of the same sid: C = the sid or C = `<sid>:<k>`, a `chains` row for C exists, and the sid's present chain is `<sid>:<n>` with n > k (or, for C = the sid, any `<sid>:<n>`). The row is written with `chain` = the resolved C, so owner words spooled before a clear stay with the old chat and owner words spooled before a merge reach the merged chain. A hook that spools while `pa nightly` holds the write lock during a merge therefore loses no owner words. The `typedSeen` dedup of S1 uses the resolved chain.
  10. The file is applied in one transaction. If one record breaks a rule, or its insert fails for a reason other than a busy lock (a CHECK or a foreign key), no record of the file is written.
  A good file is replayed as in S1 and S2 (natural keys, `spool_replay` line, the file is deleted after its commit). Replay of a new `guard_blocks` row also inserts the `guard_line` job of N14 (from step 5 on). Replay never inserts a `distill` job in S3.
- N6 (bad spool file; design A2, notes F1502). A process that replays the spool and finds a bad file (N5, or a file that is not JSON, or a file it cannot read) moves it to `spool/bad/<same name>` (folder mode 0700, file mode 0600) and logs exactly one `spool_bad` line with `file` (the file name, masked by B.1 and cut by the same rule as the f2 `error` message, so no part that f2 cuts appears in `logs/`) and `why` (one of `too_big`, `not_json`, `bad_record`, `receipt_chain`, `receipt_cycle`). `receipt_chain` = a delivery that names another chain, cycle, receipt or hook than its receipt, or a receipt whose chain has no row; `receipt_cycle` = a cycle of more than `chains.cycle` + 1 or less than 1; `bad_record` = every other broken rule of N5. It also logs the `error` line that fix f2 requires (masked and cut; the message names the file). The other spool files of the run are still replayed, and the command or hook does its own work as if the bad file were not there. After the move no later run logs anything for that file. No `pa` process reads, replays or deletes a file in `spool/bad/`; a prompt hook does not count its receipts (I11). A file of more than 1,048,576 bytes is refused whatever its content is. No test asserts what `pa` does with a file in `spool/` whose name does not end in `.json`.
- N7 (compact marks, 9.7 rule 2). A "uuid value" is the top-level `uuid` string of a whole line that parses as a JSON object, 1 to 64 bytes of valid UTF-8 with no `"`, `\` or line end (change v5, ruling O8, audit run-5: a `uuid` member nested in a record, such as a key of a model-written tool_use `input` or of a tool result object, is no uuid value, and `parentUuid` and `logicalParentUuid` are none either). When the part that is read does not start at the file start, its first line is not a whole line. Main-chat `hook pre-compact` reads the last 16 × 1,048,576 bytes of `transcript_path` (the whole file when it is smaller), takes the last 5,000 uuid values of that part, and writes one `compact_marks` row (`uuid`, `sid` = the stdin `session_id`, `ts` = the event time) per value in one transaction. A row that exists stays. A transcript that is missing, empty, unreadable or outside `PA_CLAUDE_HOME/projects/` gives no row; the hook still exits 0 with 0 bytes. With a busy common file the marks go to the spool as one `compact_marks` record (N5) beside the `session` record. `pa nightly` deletes each `compact_marks` row whose `ts` is more than 30 × 86,400 s before its `PA_NOW`. No test has the same uuid value twice in the part that is read, and no test puts a uuid value within 1,048,576 bytes of the 16 MB border.
- N8 (chains at `hook session-start`, 9.7 rules 1, 3, 7). "Unknown sid" = no `sessions` row has the sid. For a main-chat event with an unknown sid and `source` `startup`, `resume` or `compact` (a `source` that is absent or has another value acts as `startup`), the hook reads whole records from the file start up to and including the first non-metadata record, at most 1,048,576 bytes:
  1. **Not a successor** (the first non-metadata record is not a `compact_boundary` with a `logicalParentUuid`; or the file ends or is empty before such a record; or the file is missing and `source` is `startup`): a new chain, `chain` = the sid, `provisional` = 0, the project of the `cwd`, no `jobs` row.
  2. **Join** (the file is a successor with `logicalParentUuid` U; `compact_marks` holds rows with `uuid` = U and `sid` ≠ this sid; all those rows name one sid P; P has a `sessions` row; no `sessions` row has `pred_sid` = P): the `sessions` row gets `chain` = the chain of P's row and `pred_sid` = P. No `chains` row with `chain` = the new sid is made, and no `chat_projects` row is added. `interactive`: after rules (a) to (c) of 4.3, a value that is still NULL becomes P's value (4.3 e). `sessions.distill_off` and the scan cursor follow N10. In live mode the block is the block of P's chain, and its receipt has that chain and `cycle` = the old `chains.cycle` + 1.
  3. **Unclear** (a successor, and: no such `compact_marks` row; or rows of 2 or more sids; or P has no `sessions` row; or a `sessions` row already has `pred_sid` = P; or 1,048,576 bytes were read with no non-metadata record; or the file is missing and `source` is `compact` or `resume` (change v2, ruling O3: such a chat is almost surely a successor, so it must not split from its chain without notice)): a new chain, `chain` = the sid, `provisional` = 1, the project of the `cwd`, `pred_sid` NULL, `distill_off` 0, no `scan_cursors` row for the file, and one queued `chain_repair` job row with `sid` = the sid (N4). In live mode the block is printed as for a new chain.
  4. **Busy common file**: the hook never joins. The S2 ruling T13 applies (an unknown sid prints nothing, `result` `deferred`); its spooled `session` record has `chain` = the sid, so the replay makes a provisional chain (K3) that `pa nightly` repairs.
  A known sid with `source` `startup`, `resume` or `compact` stays in its chain (S2 behaviour), whatever its file holds.
- N9 (`clear`, 9.7 rule 7). `source` `clear` with an unknown sid: a new chain as N8 case 1 (the file head is not read; no test gives it a successor file). `source` `clear` with a known sid: a new `chains` row with `chain` = `<sid>:<n>`, where n is the smallest number from 2 up for which no such row exists, `provisional` = 0, `cycle` 0 before the block; the chain gets the project of the event `cwd` as `primary`; the `sessions` row moves to it (`chain` = the new id; `started_at`, `interactive` and `transcript` stay). The old `chains` row and every `receipts`, `deliveries`, `owner_inputs` and `chat_projects` row of the old chain stay as they are. In live mode the receipt of the block has the new chain and `cycle` 1.
- N10 (copied records, 9.7 rule 5). The **run** of a successor S against a set of uuids = the number of S's records that have a top-level `uuid`, counted in file order starting with the leading boundary itself, before the first such record whose `uuid` is not in the set. A record with no `uuid` is skipped: it does not count and does not end the run. The **offset** of S = the byte offset just after the line end (`\n`) of the last record of the run; when the run is 0, just after the line end of the leading boundary. After a join by N8 case 2 the set is the `compact_marks` uuids of sid P; after a merge by N11 it is the uuid values (N7) of P's file. The join or merge sets `sessions.distill_off` = the offset and writes the `scan_cursors` row (`path` = S's `transcript`, `sid` = S, `off` = the offset). No test runs a hook or a scan of S between the fixture and the join or merge, so no older cursor exists.
- N11 (`chain_repair` in `pa nightly`, 9.7 rule 4). `pa nightly --no-backup` does this after the spool replay: for every `chains` row with `provisional` = 1 it makes sure that a `queued` `chain_repair` job row exists (N4), then it runs these jobs one by one in its own process until none is `queued`. No process is spawned. S = the `sessions` row whose `sid` = the chain id.
  - A job that ends with a result gets `status` `done`, with `ended_at`. Each run of a job adds 1 to `attempts`.
  - **Candidates**: the files `*.jsonl` directly in the folder of S's `transcript`, except S's file. A candidate's sid = its file name without `.jsonl`. First-seen time and steps (b) to (e): 9.7 rule 4. Boundary time = the `timestamp` of S's leading boundary. "Modified" = the file's mtime. A file "holds U" when it holds the bytes `"uuid":"U"`.
  - An empty transcript of S at repair time: S is not a successor (as N8 case 1): `provisional` = 0, the job ends `done`, no `error` and no `chain_unresolved` line.
  - A missing transcript of S at repair time (change v2, O3; change v5, ruling O9: a `transcript` that is not under `PA_CLAUDE_HOME/projects/` after links are resolved counts as missing and is not read; a candidate file of S's folder that is a symbolic link is not a candidate): `provisional` = 0, the job ends `done`, and exactly one `chain_unresolved` line with `new_chain` = S's chain and `why` = `no_file`, so the split is visible. In every other case a `chain_unresolved` line has no `why` key.
  - **Failed attempt** in a test: S's `transcript` path is a folder (a read of it fails). The job goes back to `queued` and nightly runs it again in the same run; after the third failed attempt: `status` `failed`, `attempts` 3, `provisional` = 0, one `chain_unresolved` line. Exception (change v4, ruling O7, F73): when S's chain has `merged_into` set (a partial merge, N12), the transaction that sets the job `failed` keeps `provisional` = 1 and logs no `chain_unresolved` line (the `error` line of each failed attempt stays). The next `pa nightly` queues a new `chain_repair` job for it (N4) and finishes the merge (N12 partial merge). The same holds when a `running` job that a stopped run left is set `failed`.
  - `chain_unresolved` has `new_chain` = S's chain; in the cycle-guard case also `old_chain` = P's chain. `chain_merge` and `chain_fork` have `old_chain` = P's chain and `new_chain` = S's chain.
  - When the run ends, no `chains` row has `provisional` = 1 (I7), except a partial merge whose job failed in this run (O7).
  - `pa nightly` still logs the `nightly_part_skipped` lines of the parts that S3 does not build. No test asserts the line of the part `chain_repair` or `purges`.
- N20 (merge undo record; change v2, ruling O5). Before the first write of a merge, `pa nightly` writes one file `backups/merge-<new chain with every char outside [A-Za-z0-9._-] as _>-<ULID>.json` (folder 0700, file 0600; never purged in S3) and syncs it. It is one JSON object with exactly the keys `new_chain`, `old_chain`, `old_cycle` (the `cycle` value of the old chain before the merge), `new_cycle`, `changed` and `added`. `changed` is an array with one element for each row that the merge updates, in every store file: `{"file": "<store file name, e.g. common.db>", "table": "<table>", "key": {<primary key columns and their values after the merge; for a table with no declared primary key, rowid>}, "before": {<each column that the merge changes and its value before the merge>}}`. `added` is an array with one element for each row that the merge inserts: `{"file": …, "table": …, "key": {…}}`. The merge also covers `chains` (`cycle` of the old chain, `merged_into` and `provisional` of the new chain), `sessions`, `receipts`, `deliveries`, `owner_inputs`, `chat_projects`, `scan_cursors` and the N12 columns of every store file. A merge whose undo file cannot be written does not start (log `error`; the job counts a failed attempt). The record is sufficient: applying, in reverse order, every `before` to the row found by its `key`, and deleting every `added` row, gives every store file the same rows as before the merge. A partial merge (C4-G) finishes under the undo file of its first run and writes no second file. No `pa` command applies the record in S3 (an undo command is a later stage; the record keeps the merge reversible by hand).
- N12 (merge and fork, 9.7 rules 4 and 6). "Old chain" = the chain of P's `sessions` row. "New chain" = S's provisional chain.
  - **Merge**, common file, one transaction: every `sessions` row of the new chain gets `chain` = the old chain; S gets `pred_sid` = P; S's `interactive`, when NULL, becomes P's value (4.3 e); every `receipts` and `deliveries` row of the new chain gets `chain` = the old chain and `cycle` = c + the old chain's `cycle` before the merge; the old chain's `cycle` becomes the old value + the new chain's `cycle`; every `owner_inputs` row of the new chain gets `chain` = the old chain; each `chat_projects` row of the new chain whose project the old chain does not have is added to the old chain with its `role`, except that a `primary` row is added with `role` `linked` when the old chain already has a `primary` row (change v2, ruling O4: a chain has at most one primary project; the old chain's primary wins because its owner words came first) (the old chain's own rows do not change); `sessions.distill_off` and the scan cursor by N10; the new `chains` row gets `merged_into` = the old chain and keeps `provisional` = 1.
  - Then, one transaction per project file: `questions.chain`, `handoff_notes.author_chain`, `handoff_notes.closed_by_chain`, `entries.created_chain` and `entries.changed_chain` values equal to the new chain become the old chain. The same columns of the common file change in the common-file transaction.
  - Last: the new `chains` row gets `provisional` = 0, and `chain_merge` is logged.
  - **Partial merge** (ruling; basis: 9.7 rule 4 "a rerun finishes a partial merge", which needs a mark that survives a crash). A `chains` row with `merged_into` set and `provisional` = 1 is a merge whose common-file part is done. The next `pa nightly` does only the project-file part and the last step. It does not shift a cycle again and does not read transcripts for it.
  - **Fork** (rule 6): `provisional` = 0, `forked_from` = the old chain, S's `pred_sid` = P; each `chat_projects` row of the old chain whose project the new chain does not have is copied to the new chain with its `role`; no other row changes its chain; `chain_fork` is logged.
  - No test gives the two chains a `chat_projects` row for the same project with different roles, and no test gives the new chain a `primary` project that the old chain does not have.
  - `consumed` and `key_moments` have no chain column; a merge does not change them.
- N13 (key moments, 7.1). The regexes of 7.1 are searched (not anchored) in `tool_input.command` of a `Bash` event. `hook post-tool` tests `commit`, then `pr`. `hook post-tool-failure` tests the guard block first (N14); if the error is no guard block it tests `build_fail`. One event writes at most one `key_moments` row: `sid` = the stdin `session_id`, `tool_use_id`, `ts` = the event time, `type`, `detail`. `detail` = the command after step 1 of 4.2 (control chars to spaces, runs of spaces collapsed, trimmed) and the masking of B.1, then cut to at most 300 bytes on a UTF-8 character boundary (a test asserts the byte limit, that the first 200 bytes are right, and that no secret is left; an ellipsis at the cut is free). A `tool_use_id` that has a row adds none and changes none. A missing or empty `tool_use_id`, a `tool_name` other than `Bash`, or a `command` that is not a string writes no key moment. No `distill` job row is inserted (N4).
- N14 (guard blocks, 8.1). A guard block event = a `hook post-tool-failure` event whose `error` string starts with `PreToolUse:` and contains ` hook error`. It writes one `guard_blocks` row: `tool_use_id`; `project_id` = the primary project of the session's chain; `tool`, `guard`, `reason`, `shape` by the 8.1 table, read from the `error` string and `tool_input.command`; `alternative` NULL or '' (the scan fills it in S5); `sid`; `agent_id` NULL for a main-chat event; `ts` = the event time. It also writes the `key_moments` row of type `guard` (N13), logs one `guard_block` line (`guard`, `agent_id`), and inserts the `guard_line` job row of N4 for the project. A `tool_use_id` that has a row adds no row, no job and no log line. A chain with no primary project writes no `guard_blocks` row and no job, and logs `guard_block` with `project` null.
  - `guard`: "word" = the run of non-space chars. `reason` and `shape` are cleaned by 4.2 (steps 1 to 3: a reserved string becomes `[x]`, a secret is masked) and cut to at most 120 bytes on a character boundary (an ellipsis is free; a test asserts the limit and the first 100 bytes).
  - Lines of the `error` string are split on `\n`. With no reason line and no second non-empty line, `reason` = ''.
  - `shape` is tested only with the commands of clause C5-C.
- N15 (subagent events of `post-tool` and `post-tool-failure`, 1.2 rule 2). A subagent event writes no store row and no `session` record, and never an `owner_input` record (also for `AskUserQuestion`). If N13 or N14 gives a match, the hook writes exactly one spool file whose records are the `key_moment` record (`sid` = the stdin `session_id`, which is the parent session) and, for a guard block, the `guard_block` record with `agent_id` = the stdin `agent_id`. The hook reads the store to find the primary project of the parent session's chain; with no `sessions` row or no primary project it writes the `key_moment` record only and logs `guard_block` with `project` null. No match: no spool file. The `hook` line has `result` `subagent`. Replay (N5) writes the rows.
- N16 (`hook pre-tool` reads only; design A1). `hook pre-tool` changes no row of a store file, creates no store file, does not replay or move a spool file, and creates no session. Its only writes are the log and the mark file of N18. It runs the guard for main-chat and subagent events, and the brief id check for main-chat events only. Any error allows the call: 0 bytes, exit 0.
- N17 (guard, 11.5 layer 3; I12 a). `tool_name` `Bash`: the text is `tool_input.command`. `Write`: `tool_input.file_path` and `tool_input.content`. `Edit`: `tool_input.file_path` and `tool_input.new_string`. Another `tool_name`, or a field that is not a string: no guard. "H" = the value of env `PA_HOME` of the hook, "C" = the value of `PA_CLAUDE_HOME`. A path under H or C can be written in full; with `$PA_HOME` or `${PA_HOME}` (for C: `$PA_CLAUDE_HOME` or `${PA_CLAUDE_HOME}`) in place of H or C; or, when it is under the value of env `HOME`, with `~`, `$HOME` or `${HOME}` in place of that value. A "path token" = a run of chars with no white space and none of `'` `"` `;` `|` `&` `<` `>` `(` `)`. Rules, with the `rule` word of the log:
  - `pa_command`: at a command position stands `pa act`, `pa hook` or `plotarmor act` (the words separated by white space; `act` or `hook` ends at white space or the text end). A command position = the text start, or after `;`, `&`, `|`, `(`, a backtick or a line end, then optional white space, then zero or more `NAME=value` words. The command word can have a path in front (`/usr/local/bin/pa`, `./pa`). If one of the `NAME=value` words is `PA_HOME=<v>` and `<v>` (quotes removed) is not H, the command is aimed at another store and this rule does not match. Applies to the Bash command and to Write and Edit content.
  - `store_path`: the text holds a path token under H that ends in `.db`, `pane.token` or `config.json` (change v5, audit run-5: also `.db-wal`, `.db-shm` and `.db-journal`, with any letter case, and any path token that is `H/spool` or under `H/spool/`). Applies to the Bash command, to `file_path` and to content.
  - `transcript_write`: a Write or Edit `file_path` that, after `.` and `..` parts are resolved as text, is under `C/projects/`; or a Bash command in which `>` or `>>` (then optional white space and an optional quote), or the word `tee` (then optional flags), is followed by a path token under `C/projects/`.
  - `decode_to_shell`: the Bash command matches `(base64\s+(-d|-D|--decode)|xxd\s+-r)\b[^|;&]*\|\s*(env\s+(\S+\s+)*)?(\S*/)?(sh|bash|zsh)\b`.
  - `run_binary`: the Bash command or the content holds the word `runpy` or `importlib` and a path token whose last part is `pa` or `plotarmor` (quotes around the token do not matter).
  A match prints exactly one JSON value on stdout: an object with the one key `hookSpecificOutput`, whose value has exactly the keys `hookEventName` = `PreToolUse`, `permissionDecision` = `deny` and `permissionDecisionReason` = a string that starts with `Plot Armor: ` and holds the `rule` word. It logs one `guard_deny` line with `tool` (the `tool_name`), `rule` and `agent_id`. The deny is printed in every mode, for every session and every time (no "once"). When two rules match, the `rule` word is one of them (not tested which). Only the calls of clauses C6-A and C6-B are tested; every other form (wrapper words such as `env` or `sudo`, other write commands, symlinks) is a known limit of 11.5.
- N18 (brief id check, 9.8; design A1). Main-chat events only. The text is `tool_input.prompt` of a `Task` or `Agent` call, or the whole `tool_input.command` of a `Bash` call that matches `(^|[;&|(]\s*)claude\s+([^;&|]*\s)?(-p|--print)(\s|$)`. An id = a match of `[A-Z][A-Z0-9]*-D[0-9]+` that is not inside a longer run of letters, digits or `-`, whose prefix is a `projects.prefix` value. An id is good when its entry exists in the file of its prefix with status `active`, or `proposed` with `hold` 0. Else it is bad. `{list}` = the bad ids in the order of their first place in the text, each once, joined by `, `; an archived id that has a successor by the 2.2 resolution is written `{id} -> {new}`. With 1 or more bad ids:
  - the mark file is `PA_HOME/tmp/brief/<sid>-<sha>`, where `<sha>` = lower-case hex SHA-256 of the UTF-8 bytes of the text (folder mode 0700; file mode 0600, 0 bytes);
  - no mark file: the hook creates it, prints the deny JSON of N17 with the reason `Plot Armor: the brief names ids that do not exist or are not active: {list}. Fix the brief (pa brief) and launch again; the same text passes the second time.` and logs `brief_bad_id` with `tool`, `ids` (a JSON array of the bad ids, without the ` -> {new}` part) and `agent_id` '';
  - the mark file exists: 0 bytes printed, log `brief_bad_id_override` with the same fields.
  A text with no bad id prints nothing and logs neither line. A `session_id` that does not match `^[A-Za-z0-9_-]{1,64}$` never makes a file: the test asserts only that no file or folder appears under `PA_HOME` outside `logs/`, and exit 0. For a Bash call the guard of N17 runs first. A project that is registered but has no store file has no entries (its ids are bad), and the hook does not create the file.
- N19 (time checks; design A4). Only `hook post-tool` (step 5) and `hook pre-tool` (step 6) have a time check, and it is relative. Fixture: one project file with 5,000 entries and 50,000 `owner_inputs` rows in the common file, a known interactive session with a `last_hook_at` less than 1 hour old. The no-op run is `pa noop-baseline` (an unknown subcommand: it bootstraps by K2 and exits 2). The reference run is the Python interpreter of the test with the arguments `-c pass` (`sys.executable`). A turn is, one after the other: one reference run, one no-op run, one hook run. A round is 20 turns after 3 warm-up turns that are not measured. Limits of a round: median(no-op) is at most 4 × median(reference run); median(hook) − median(no-op) is at most 60 ms (2 × the 30 ms budget of 1.2). The test measures at most 5 rounds (as the hardened S2 clause D7-F) and passes at the first round that meets both limits. It asserts no absolute time and no 95th percentile. The timed `post-tool` run is a `Bash` event with the command `git commit -m "turn <n>"` and a new `tool_use_id` in each turn (it writes one `key_moments` row). The timed `pre-tool` run is a main-chat `Task` event whose `prompt` names 2 good ids of the project (it prints 0 bytes). The test asserts exit 0 and the expected stdout of every hook run of every turn.

## 3. Test harness rules (hidden and visible tests)

- Language: Python 3 standard library only. No pip package, no network.
- The binary under test is the file named by env `PA_BIN`. A test never builds it. A missing `PA_BIN` is a failed test.
- Run-time budget: the gate of a step stops after 900 s, and the released tests that run after the S3 tests take up to 450 s on a loaded machine. So `run_s3.py 1 2 3 4 5 6` must end inside 300 s; plan for 150 s. One test takes at most 60 s.
- Hidden files live flat in the hidden folder: `run_s3.py`, one optional helper module `s3_helper.py`, and test files named `test_c<n>_<topic>.py`, where `<n>` is the step (1 to 6) whose clauses the file tests. No hidden file has another name.
- `run_s3.py <n> [<n> …]` loads `test_c<k>_*.py` for every listed k from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error or a skip counts as FAIL. A test name holds only letters, digits and `_` and starts with `test_c<k>`. The last listed number is the step under test. It exits 0 when at least one test of the step under test ran and all tests passed; else 1. It prints no assertion text. The gates call: step 1 `1`; step 2 `1 2`; step 3 `1 2 3`; step 4 `1 2 3 4`; step 5 `1 2 5`; step 6 `1 6`.
- **Stable tests.** The steps are built in the order of the plan's `depends_on` (2 after 1; 3 after 2; 4 after 3; 5 after 2; 6 after 1). A test of step n uses only what step n and the steps it depends on build, and MUST pass on every binary that holds step n, with or without the other steps. So:
  - every test runs in capture mode, except the two live-mode checks of C3-B and C3-G;
  - a test of steps 1, 2, 3, 5 and 6 does not assert `chains.provisional`, a `chain_*` log line or a `jobs` row after a `pa nightly` run, and does not run `pa nightly` in a fixture with a successor file;
  - a test of steps 1, 2 and 6 asserts nothing about the `jobs` table; a test of step 5 asserts only `guard_line` rows and the absence of `distill` rows;
  - a test of steps 1 and 2 that needs a replay in a fixture whose chains it reads uses `pa nightly --no-backup`; a test of step 3 that needs one uses a `hook prompt` of another session (a hook replays at most 5 files);
  - a test of steps 1 to 5 runs no `hook pre-tool`; a test of step 6 creates its session with `hook prompt`;
  - no test asserts the number of `nightly_part_skipped` lines.
- Each test makes a new temp folder T with `tempfile.mkdtemp()` and uses `os.path.realpath(T)` for every path. It removes T at the end.
- Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_NO_SPAWN=1`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, and the caller's `PATH`. `CLAUDE_CODE_SESSION_ID`, `CLAUDE_CODE_ENTRYPOINT`, `PA_DISTILLER` are set only when the test needs them. `TMPDIR` is not passed. The cwd is a folder under T. Each run has a timeout of 30 s. Exception: a step 6 test of the `~` and `$HOME` forms sets `HOME=T`, so that `T/pa` is `~/pa` and `T/claude` is `~/claude`.
- T is under the system temp folder, which is a scratch root (B.5), so `PA_NOW` is honoured and no session counts as scratch.
- **One timeline.** Every `PA_NOW`, every seeded time and every record `timestamp` of a test lies between `2026-12-02T00:00:00Z` and `2026-12-03T00:00:00Z`, which is before the real clock. So a file's birth time is always later than every `sessions.started_at`, and the first-seen time of a file with a `sessions` row is its `started_at`. Every transcript file of a 9.7 rule 4 fixture has a `sessions` row. "After" and "older" are clear by at least 1 second.
- **Transcript files.** `T/claude/projects/<slug>/<sid>.jsonl`. Each record is one line: `json.dumps(record, separators=(",", ":"))` + `\n` (compact JSON, as Claude Code writes it; N7 depends on it). Record shapes: J.1.
- **Successor fixture** (9.7; J.1). Predecessor file P: one metadata record (`ai-title`), records with the uuids `p1`, `p2` (types `user` or `assistant`), and where a clause says so the boundary `b1` and the copied records `c1`, `c2`. Successor file S: one metadata record, the leading boundary `{"type":"system","subtype":"compact_boundary","uuid":"b1","parentUuid":null,"logicalParentUuid":"p2",…}`, then the copied records `c1`, `c2` (the same `uuid` values as in P), then S's own records `o1`, `o2`. A test makes the uuid values unique per test (a prefix), keeps the roles. Copied records and the boundary carry a `timestamp` before S's `started_at`; S's own records carry a later one. No record of S is a typed record with `origin.kind` `human` unless a clause says so.
- A test sets the mtime of each candidate file of a rule 4 fixture with `os.utime`: boundary time + 60 s to keep it, boundary time − 7,200 s to drop it by rule 4 (c).
- An interactive session in a test: env `CLAUDE_CODE_ENTRYPOINT=cli`. A session with unknown value (NULL): `CLAUDE_CODE_ENTRYPOINT=claude-desktop` and a transcript with no typed record. A session with 0: `CLAUDE_CODE_ENTRYPOINT=sdk-cli`.
- Hook stdin: the J.2 object of the event, as one JSON object. Every hook stdin has `session_id`, `transcript_path`, `cwd`, `hook_event_name`.
- The live machine: no test reads or writes the real `~/.claude`, `~/.local/state/plot-armor`, or the repo.
- Store rows are read and seeded with the Python `sqlite3` module on the files under `PA_HOME/stores/`. A test fills each NOT NULL column, and commits and closes its connection before the next `pa` run. A seeded project and a seeded entry: as in the S2 contract (`pa list --project ALL` first; the `projects` row; the project file with the part A tables without `entries_fts`, the three `meta` rows, the `user_version` of the common file, mode 0600; entry `id` = `<PREFIX>-D<num>`). A project root is a folder under T made with `git init` (no remote).
- "**Locked**" = another connection (the test) holds `BEGIN IMMEDIATE` on `stores/common.db` while a hook runs.
- "**Broken common file**" = after the bootstrap the test overwrites `stores/common.db` with 4,096 bytes `X` (mode 0600) and cuts `common.db-wal` and `common.db-shm` to 0 bytes when they exist.
- "**Row dump**" = for each file in `stores/`, each table of 2.3 (not `entries_fts`), the sorted list of its rows. "No store row changes" = the row dump is equal before and after.
- A spool fixture file is `spool/<26-char ULID>.json`, mode 0600, written by the test. A test that needs a valid record of a type builds the payload from the DDL of 2.3 and N5.
- Log checks read `PA_HOME/logs/events.jsonl` line by line as JSON and look only at `ev` and the fields that a clause names.

## 4. Steps: what exists and clauses

| Step | Depends on | Exists at the gate of the step |
|---|---|---|
| 1 | – | S1 and S2 commands + the spool write contract (N5, N6) |
| 2 | 1 | + `hook pre-compact`, `hook session-end`, the `compact_marks` purge |
| 3 | 2 | + the chain rules of `hook session-start` (N8, N9, N10) |
| 4 | 3 | + `chain_repair` in `pa nightly` (N11, N12) |
| 5 | 2 | + key moments and guard blocks in `hook post-tool` and `hook post-tool-failure` (N13, N14, N15) |
| 6 | 1 | + `hook pre-tool` (N16, N17, N18) |

The failure mode of each hook (design, owner condition 2) and its clause:

| Hook or part | On an error or bad input | Clause |
|---|---|---|
| all 7 hooks | fail-open: log, print nothing, exit 0 | C2-F, C3-H, C5-G, C6-E |
| `pre-tool` guard and brief id check | fail-open: allow | C6-E |
| `hook prompt` and `hook session-start` (S1, S2) | fail-open: log, print nothing, exit 0 | C1-D and the released S1 and S2 tests (`run_step.py`, `run_s2.py`) in every gate |
| owner input in `post-tool` | fail-closed: no row unless `interactive` = 1 | C5-F |
| subagent events | fail-closed: only the deny is printed; key moments go to the spool | C5-E, C6-A |
| `pre-compact` | fail-open: no `compact_marks` row | C2-B |
| `session-end` | fail-open: `ended_at` stays empty | C2-F |
| chain join at SessionStart | fail-closed: a provisional chain and a `chain_repair` job | C3-C, C3-D |
| `chain_repair` | fail-closed: no merge on a tie, a cycle or 3 failed attempts | C4-D, C4-E |
| spool replay | fail-closed per file: nothing written, moved to `spool/bad/` | C1-A to C1-D |

### Step 1: spool write contract
Each fixture first bootstraps (`pa list --project ALL`) and seeds a `chains` row X (`cycle` 3, `provisional` 0) and its `sessions` row where a record needs them. "Replay" = `pa nightly --no-backup` unless a clause says other.
- C1-A (N5 rules 2 to 5 and 7 to 10, N6). For each of these files, after replay: no row of any record of the file exists (a valid `session` record stands first in each file, and its row is not written), the file is in `spool/bad/` (mode 0600; folder mode 0700) and not in `spool/`, and exactly one `spool_bad` line has `why` `bad_record`: (1) a record with `type` `note`; (2) a record with a third key; (3) an `owner_input` payload with the unknown key `extra`; (4) an `owner_input` payload with no `text_sha`; (5) an `owner_input` payload with `paste_suspect` = the string `"0"`; (6) an `owner_input` payload with `confirmed` 1; (7) an `owner_input` payload with `kind` `pane`; (8) a `session` payload for an unknown sid with `chain` = X; (9) a `session` payload for an unknown sid with `chain` = its sid and `pred_sid` = X's session; (10) a `key_moment` payload with `type` `deploy`; (11) a `key_moment` payload with a `detail` of 301 bytes; (12) a `compact_marks` payload with an empty `uuids` array; (13) a `compact_marks` payload with 5,001 uuids; (14) an `owner_input` payload with `ts` `yesterday`; (15) a JSON object in place of the array.
- C1-B (N5 rule 6, notes F1501). Receipt records for chain X (stored cycle 3), each with one delivery: (1) the delivery names chain Y (a second seeded chain): bad, `why` `receipt_chain`; (2) the delivery has `cycle` 2 while the receipt has 4: bad, `receipt_chain`; (3) the delivery's `receipt` is another ULID: bad, `receipt_chain`; (4) the receipt and its delivery have `cycle` 999999: bad, `receipt_cycle`; (5) the receipt has `cycle` 5: bad, `receipt_cycle`; (6) the receipt's `chain` has no `chains` row: bad, `receipt_chain`. In each case no `receipts` and no `deliveries` row is written, `chains.cycle` of X and of Y stays, and the file is in `spool/bad/`. (7) A receipt with `cycle` 4 and a matching delivery is replayed: both rows exist, `chains.cycle` of X is 4, the file is deleted. (8) A receipt with `cycle` 2 and a matching delivery is replayed and `chains.cycle` stays 3.
- C1-C (N6: size, JSON, once; notes F1502). A spool file of 1,048,577 bytes that is a valid JSON array of valid records (padded with spaces) and a file with the bytes `not json` each go to `spool/bad/` with one `spool_bad` line (`why` `too_big`, `not_json`); a good file that stands beside them is replayed in the same run. After that, two more `pa nightly --no-backup` runs and one main-chat `hook prompt` add no `spool_bad` line and no `error` line, and the files in `spool/bad/` are unchanged (same names, sizes and bytes). `spool_bad.file` equals the file name when the name holds no secret.
- C1-D (N6: hooks). With a `bad_record` file in `spool/`, a main-chat `hook prompt` of a new session exits 0 with 0 bytes, writes its `sessions` row and its `owner_inputs` row, moves the file to `spool/bad/` and logs one `spool_bad` line; its `hook` line does not have `result` `error`.
- C1-E (N6: `spool/bad/` is never read). A valid file (one `owner_input` record) that the test puts into `spool/bad/` is still there after `pa nightly --no-backup` and a `hook prompt`, and its row is not in the store.
- C1-F (N5: good files, all 6 types). One file with a valid record of each type (`session` for a new sid with `chain` = the sid; `owner_input`; `receipt` with `cycle` = 1 for that new chain and one delivery; `key_moment`; `guard_block` with a seeded project; `compact_marks` with 3 uuids): after replay each row exists with the payload values, `compact_marks` has 3 rows with the payload `sid` and `ts`, the file is deleted and `spool_replay` is logged. A copy of the same file, put back and replayed, changes no row of these tables and is deleted. No `jobs` row of type `distill` exists.
- C1-G (N5 rule 4, known sid). A `session` record for a known sid with another `chain`, `cwd` and `started_at` and a later `last_hook_at`: the file is replayed, `last_hook_at` is the later time, and `chain`, `cwd`, `started_at` of the row are unchanged.

### Step 2: pre-compact and session-end
- C2-A (N7, 9.7 rule 2). A main-chat `hook pre-compact` (stdin of J.2, `trigger` `auto`) on a transcript with 12 records that have a `uuid` and 1 metadata record: exit 0, 0 bytes; `compact_marks` holds exactly one row per uuid value, each with `sid` = the session and `ts` = the event time; a `parentUuid` or `logicalParentUuid` value that is no `uuid` value of the file has no row. An unknown sid gets its K3 rows; `sessions.last_hook_at` = the event time. A second `hook pre-compact` after 2 more records adds exactly 2 rows.
- C2-B (N7: limits, fail-open). (1) A transcript with 5,200 uuid values: exactly 5,000 rows, the last 5,000 values of the file. (2) A transcript of more than 18 × 1,048,576 bytes whose first 1,048,576 bytes hold 3 uuid values, then one record with a filler string of 17 × 1,048,576 bytes and no uuid, then 4 uuid values: exactly the 4 last values have rows. (3) A `transcript_path` that does not exist, and one outside `PA_CLAUDE_HOME/projects/`: exit 0, 0 bytes, no `compact_marks` row.
- C2-C (session-end). A main-chat `hook session-end` (stdin of J.2, `reason` `other`) for a known session sets `sessions.ended_at` and `last_hook_at` to the event time, prints 0 bytes, exits 0 and changes no other column of the row. For an unknown sid it writes the K3 rows with `ended_at` = the event time.
- C2-D (busy, 2.1). Locked, for a known session: `hook pre-compact` exits 0 with 0 bytes, writes exactly one new spool file (mode 0600) that holds one `compact_marks` record with the N5 payload (every uuid value of the transcript), its `hook` line has `result` `spooled`, and `compact_marks` is unchanged. Locked, `hook session-end` writes one spool file with a `session` record whose `ended_at` is the event time. After the lock is free, `pa nightly --no-backup` writes the mark rows and sets `sessions.ended_at`, and the spool is empty.
- C2-E (purge). With seeded `compact_marks` rows whose `ts` is 31 days, 30 days + 1 hour, 29 days and 1 hour before `PA_NOW`: after `pa nightly --no-backup` the first two are gone and the last two stay.
- C2-F (N1, N2, N3: silent cases, fail-open). For `hook pre-compact` and for `hook session-end`: (1) `PA_DISTILLER=1`: 0 bytes, exit 0, no store row changes, no spool file, `distiller_guard_hit` logged. (2) A subagent event (`agent_id` `a1`, `agent_type` `general-purpose`) of a known and of an unknown session: 0 bytes, exit 0, no store row changes, no spool file, `hook` line with `result` `subagent`. (3) stdin `not json`, and stdin `{}`: 0 bytes, exit 0, no store row changes, `hook` line with `result` `error`. (4) A broken common file: 0 bytes, exit 0, at least one `error` line; `sessions.ended_at` cannot be read, so the test asserts only these three facts.
- C2-G (N4). After the runs of C2-A and C2-C the `jobs` table holds no row of type `distill`, `scan`, `index_words`, `index_meaning` or `export`.

### Step 3: chain join at session start
P = a session that ran `hook prompt` (cwd = a seeded project root, entrypoint `cli`) and then `hook pre-compact`, so its chain, its project and its marks exist. S = a new sid with a successor file in the same folder. All runs are main-chat `hook session-start` runs in capture mode unless a clause says other.
- C3-A (N8 case 2). P's file holds `p1`, `p2` when `hook pre-compact` runs. S with `source` `startup`: exit 0, 0 bytes; S's `sessions` row has `chain` = P's chain and `pred_sid` = P; no `chains` row has `chain` = S; the `chat_projects` rows are unchanged; no `jobs` row has `sid` = S. The same holds for `source` `resume` and for `source` `compact` (each with a new S and a new P).
- C3-B (N8 case 2, live mode). In live mode (K4), after one printed start block of P (cycle 1) and P's `hook pre-compact`: `hook session-start` of S prints a start block; its receipt (found by the marker) has `chain` = P's chain, `sid` = S and `cycle` 2; `chains.cycle` of P's chain is 2.
- C3-C (N8 case 3: unclear). Each of these gives S its own `chains` row with `provisional` = 1, `pred_sid` NULL, a `chat_projects` row with `role` `primary` for the cwd project, and exactly one `jobs` row with `type` `chain_repair`, `sid` = S, `status` `queued` (N4): (1) no `compact_marks` row has `uuid` = U; (2) rows with `uuid` = U exist for two sids P and Q; (3) a third session R already has `pred_sid` = P (R joined first by C3-A; then S with the same U); (4) S's file starts with metadata records of more than 1,048,576 bytes in total (each under 200,000 bytes) before the leading boundary. A second `hook session-start` of S (`source` `resume`) keeps S in its chain and adds no second `jobs` row.
- C3-D (N8 case 4: busy). Locked, `hook session-start` of S (a successor whose U has marks of exactly one P): exit 0; S has no `sessions` row while the lock is held. After the lock is free and a `hook prompt` of another session has replayed the spool: S's `sessions` row has `chain` = S and `pred_sid` NULL (no join).
- C3-E (N8 case 1: not a successor). An unknown sid whose file (1) holds a typed record first, (2) is empty, (3) does not exist, (4) holds a `compact_boundary` with no `logicalParentUuid` first: a `chains` row with `chain` = the sid and `provisional` = 0, the K3 project rows, and no `jobs` row.
- C3-F (N10, 4.3 e). Fixtures of C3-A with entrypoint `claude-desktop` for S (its file has no typed record) and P's `interactive` = 1: after the join S's `interactive` is 1. With entrypoint `sdk-cli` S's `interactive` is 0. Offsets: (1) P's marks hold `p1`, `p2` only (the boundary was written after the PreCompact event): `sessions.distill_off` of S and `off` of the `scan_cursors` row with `path` = S's transcript both equal the byte offset just after the leading boundary line. (2) P's file also held `b1`, `c1`, `c2` at its `hook pre-compact`: both equal the byte offset just after the line of `c2`. (3) As (2), with one metadata record (no `uuid`) between `c1` and `c2` in S: the same record `c2` ends the run. For an unclear case (C3-C) `distill_off` is 0 and no `scan_cursors` row has S's path.
- C3-G (N9: clear). A known session with one `owner_inputs` row, `source` `clear`: a new `chains` row `<sid>:2` (`provisional` 0), the `sessions` row has `chain` = `<sid>:2` and the same `started_at`; `chat_projects` has a `primary` row for `<sid>:2` and the cwd project; the old `chains` row, the old `chat_projects` rows and the `owner_inputs` row (old chain) are unchanged. A second `clear` gives `<sid>:3`. In live mode the receipt after a `clear` has `chain` = `<sid>:2` and `cycle` 1. `source` `resume` after that keeps `<sid>:2`. `source` `clear` with an unknown sid gives a chain with `chain` = the sid and `provisional` 0.
- C3-I (N8 case 3, O3). An unknown sid whose `transcript_path` does not exist, with `source` `compact` and, separately, `resume`: `provisional` = 1 and exactly one queued `chain_repair` job row with `sid` = the sid. C3-E (3) uses `source` `startup`.
- C3-J (N5 rule 5a, O6: clear family). A known session with `chain` = `<sid>:2` after a clear; a spool file holds an `owner_input` record with `sid` = the sid and `chain` = the sid (spooled before the clear). After `pa nightly`: the row exists with `chain` = the sid, `confirmed` 0, and no `spool_bad` line. The same record with `chain` = `<other sid>:2` (a chain of another session) is `bad_record`.
- C3-H (N1: silent cases, fail-open). With a successor file for S: a subagent event, `PA_DISTILLER=1` and stdin `not json` change no store row and print 0 bytes; a broken common file gives exit 0, 0 bytes and at least one `error` line.

### Step 4: chain repair in nightly
Fixtures are seeded by SQL and files (harness rules: one timeline, successor fixture, mtime). S has a `chains` row with `provisional` = 1, a `sessions` row, a `chat_projects` row. P has a `chains` row (`provisional` 0, `cycle` 2), a `sessions` row with an earlier `started_at`, and its file. "Nightly" = `pa nightly --no-backup` with a `PA_NOW` after every fixture time.
- C4-A (I7, N11). A store with 3 provisional chains (one whose file is no successor, one that merges, one with no holder of U): after nightly no `chains` row has `provisional` = 1; each of the 3 has exactly one `jobs` row with `type` `chain_repair` and its sid, with `status` `done` and `attempts` 1. The non-successor chain has `merged_into` NULL and `forked_from` NULL, and its rows are unchanged. A chain that got its `queued` job row from `hook session-start` (C3-C) has one row after nightly, not two. A second nightly changes no row of `chains`, `sessions`, `receipts`, `deliveries`, `chat_projects` and `owner_inputs`.
- C4-B (merge, N12). P's file holds `p1`, `p2`, `b1`, `c1`, `c2`. S's chain has `cycle` 2, two receipts (cycles 1 and 2) with one delivery each, one `owner_inputs` row, a `linked` `chat_projects` row for a project E and a `declined` row for a project F that P's chain does not have, and the same `primary` project as P. The project file holds an entry with `created_chain` and `changed_chain` = S's chain, a `questions` row with `chain` = S's chain, and a `handoff_notes` row with `author_chain` = S's chain; the common file holds an entry with `changed_chain` = S's chain. After nightly: S's `sessions` row has `chain` = P's chain and `pred_sid` = P; S's receipts and deliveries have `chain` = P's chain and `cycle` 3 and 4; `chains.cycle` of P's chain is 4; the `owner_inputs` row has P's chain; P's chain has its old `chat_projects` rows and E as `linked` and F as `declined`; each seeded chain column of the project file and the common file holds P's chain; S's `chains` row has `merged_into` = P's chain and `provisional` 0; one `chain_merge` line has `old_chain` = P's chain and `new_chain` = S's chain; `sessions.distill_off` of S and its `scan_cursors` row hold the offset after the line of `c2` (N10). With S's `interactive` NULL and P's 1, S's is 1 after the merge.
- C4-C (candidates, 9.7 rule 4 a to e). Each fixture ends in a merge into the right chain or in `chain_unresolved`: (1) a sibling Q (its own chain, earlier `started_at`) holds `p2`, `b1`, `c1` (run 2) and P holds run 3: merge into P's chain. (2) P holds `p2` only (run 0) and is the only holder: merge into P's chain; the offset is after the leading boundary. (3) A file with a later `started_at` than S that holds every record of P is no candidate; P is picked. (4) A holder with mtime = boundary time − 7,200 s is dropped; with no other holder: `chain_unresolved`. (5) A copy C of S (it holds `p2` and all records of S, also `o1` and `o2`; its `started_at` is earlier than S's) is dropped by rule (e); P is picked. (6) 52 candidate files that do not hold U with mtime boundary time + 120 s and the one holder with mtime boundary time + 60 s: the holder is outside the 50 newest, so `chain_unresolved`. (7) S's file has more than 1,048,576 bytes of metadata records before the leading boundary: nightly merges it into P's chain (no byte limit).
- C4-D (no merge: tie, cycle, no holder). (1) P and Q both hold `p2`, `b1`, `c1`, `c2` (equal longest run). (2) Cycle guard: P's `sessions` row has `chain` = S's chain; and, in a second fixture, P has `pred_sid` = S. (3) No candidate holds U. In each case after nightly: S's chain has `provisional` 0, `merged_into` NULL, `forked_from` NULL; S's `pred_sid` is NULL; no `sessions`, `receipts`, `deliveries`, `owner_inputs` or `chat_projects` row changed its chain; exactly one `chain_unresolved` line has `new_chain` = S's chain (in case 2 also `old_chain` = P's chain); no `chain_merge` line exists.
- C4-E (failed attempts, N11). S's `transcript` path is a folder: after one nightly the job row has `status` `failed` and `attempts` 3, S's chain has `provisional` 0 and `merged_into` NULL, exactly one `chain_unresolved` line names it, and nightly exits 0.
- C4-F (fork, 9.7 rule 6, N12). P is the predecessor by rule 4 and a session R of P's chain already has `pred_sid` = P. P's chain has a `linked` project E that S's chain does not have. After nightly: S's `chains` row has `provisional` 0, `forked_from` = P's chain, `merged_into` NULL; S's `sessions` row keeps `chain` = S's chain and has `pred_sid` = P; S's chain has its own `chat_projects` rows and E as `linked`; S's receipts keep their chain and cycle; one `chain_fork` line has `old_chain` = P's chain and `new_chain` = S's chain; no `chain_merge` line exists.
- C4-H (N20 undo record). With the C4-B fixture: the test reads every row of every store file before `pa nightly`, except the `jobs` table (N11 updates the `chain_repair` job row in the same run) and the `meta` table; after it, exactly one file `backups/merge-*.json` exists (0600) with the N20 keys; applying its `changed` (reverse order, `before` to the row found by `key`) and deleting its `added` rows, done by the test with its own SQL on copies of the store files, gives exactly the rows read before in every table other than `jobs` and `meta`. A store with no merge writes no `backups/merge-*.json` file.
- C4-I (O4, O3). (1) The C4-B fixture where S's chain has a different `primary` project X: after the merge P's chain has exactly one `primary` row (its own) and X as `linked`. (2) A provisional chain whose `transcript` file does not exist: after nightly `provisional` = 0, the job `done`, one `chain_unresolved` line with `why` `no_file`.
- C4-J (N5 rule 5a, O6: merge). After the C4-B merge, a spool file holds an `owner_input` record with `sid` = S's sid and `chain` = S's former chain (spooled while nightly held the lock). After the next `pa nightly`: the row exists with `chain` = P's chain and no `spool_bad` line.
- C4-K (O7, F73: failed partial merge). The C4-B fixture plus a project file of the cwd project that holds an entry with `created_chain` = S's chain and a trigger that aborts every `UPDATE` of `entries` (`CREATE TRIGGER boom BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT,'boom'); END`). After nightly 1: S's `chains` row has `provisional` 1 and `merged_into` = P's chain; S's job row has `status` `failed` and `attempts` 3; no `chain_unresolved` line names S's chain; the entry keeps `created_chain` = S's chain; nightly exits 0. The test then drops the trigger. After nightly 2: the entry has `created_chain` = P's chain; S's `chains` row has `provisional` 0 and `merged_into` = P's chain; `chains.cycle` of P's chain equals its value after nightly 1; exactly one `chain_merge` line names S's chain over both runs; exactly one `backups/merge-*.json` file exists.
- C4-G (partial merge, N12). Seeded state: S's `chains` row has `merged_into` = P's chain and `provisional` 1; S's `sessions` row already has `chain` = P's chain; P's chain has `cycle` 4 and S's former receipts already have cycles 3 and 4 under P's chain; a project file still holds an entry with `changed_chain` = S's chain and a `questions` row with `chain` = S's chain. After nightly: those two columns hold P's chain; S's `chains` row has `provisional` 0 and `merged_into` = P's chain; `chains.cycle` of P's chain is 4 and the receipts keep cycles 3 and 4; no `backups/merge-*.json` file is written by this run (the seeded state has none; N20).

### Step 5: post-tool capture
The session is known and interactive (a `hook prompt` ran first, cwd = a seeded project root). Stdin shapes: J.2. Each event has its own `tool_use_id` unless a clause says other.
- C5-A (N13: commit and pr). `hook post-tool` with `tool_name` `Bash`: one `key_moments` row (`sid`, `tool_use_id`, `ts` = the event time, `type`, `detail` = the command) for each of: `git commit -m x` (commit), `cd /r && git commit -m x` (commit), `git -C /r commit -m x` (commit), `(git commit -m x)` (commit), `gh pr create --fill` (pr), `gh pr merge 12` (pr), `glab mr create` (pr). No row for: `git status`, `git log --grep commit`, `echo "git commit"`, `gh pr view 12`, `gh issue create`, `make`, and for `tool_name` `AskUserQuestion`. Every run prints 0 bytes and exits 0.
- C5-B (N13: build_fail, masks, repeats). `hook post-tool-failure` (stdin of J.2 with `error` `Exit code 1`): one row of type `build_fail` for each of `make`, `go test ./...`, `npm run build`, `pnpm test`, `cargo build`, `pytest -q`, `python3 -m pytest`, `tsc`. No row for `ls /nope`, `go run .`, `npm install`, `git commit -m x`. `hook post-tool` with `make` writes no row. A command `git commit -m "token=ghp_" + 36 letters and digits` gives a `detail` that holds `[REDACTED:` and not the token. A `git commit` command of 2,000 bytes gives a `detail` of at most 300 bytes whose first 200 bytes are the first 200 bytes of the command. A second event with the same `tool_use_id` (another session, another command) changes nothing: one row, the first `sid`. After all runs no `jobs` row has type `distill`.
- C5-C (N14: guard block). `hook post-tool-failure` with `error` = `PreToolUse:Bash hook error: BLOCKED by dcg\nReason: force push is not allowed\nTip: ask the owner` and command `git push --force origin main`: one `guard_blocks` row with `tool` `Bash`, `guard` `dcg`, `reason` `force push is not allowed`, `shape` `git push --force origin main`, `project_id` = the project, `sid`, `agent_id` NULL, `ts` = the event time, `alternative` NULL or ''; one `key_moments` row of type `guard`; one `guard_block` log line with `guard` `dcg`; exactly one `jobs` row with `type` `guard_line`, `project_id` = the project, `status` `queued`. More field cases, each with a new `tool_use_id`: `error` `PreToolUse:Bash hook error: forbidden command\nsecond line here` gives `guard` `forbidden` and `reason` `second line here`; `error` `PreToolUse:Bash hook error` gives `guard` `hook` and `reason` ''; a reason line `Reason: text <!-- note` gives a `reason` that holds `[x]` and not `<!--`; a reason of 300 bytes gives a `reason` of at most 120 bytes that starts with its first 100 bytes. Shapes: `rm -rf "/tmp/a b"` gives `rm -rf "…"`; `sleep 30` gives `sleep N`; `git reset --hard deadbeefcafe` gives `git reset --hard H`; `cat /Users/o/r/notes.txt` gives `cat /…/notes.txt`; `git   push    origin` gives `git push origin`. After these events the `jobs` table still has exactly one `queued` `guard_line` row for the project (queue rule). A repeated `tool_use_id` adds no `guard_blocks` row and no `guard_block` line. An `error` `Exit code 1` with the command `git push` writes no `guard_blocks` row.
- C5-D (N14: no project). A session whose first hook ran in a parent folder (10.1: the cwd is no git repo and has 2 direct child folders that are git repos): the guard block event of C5-C writes no `guard_blocks` row and no `guard_line` job, logs one `guard_block` line whose `project` is null or '', prints 0 bytes and exits 0.
- C5-E (N15: subagent, I2). A subagent event (`agent_id` `a1`) of `hook post-tool` with `git commit -m x`: no store row changes; exactly one new spool file (mode 0600) with exactly one record, type `key_moment`, whose payload has `sid` = the parent `session_id`, the `tool_use_id` and `type` `commit`; `hook` line `result` `subagent`; 0 bytes. A subagent guard block event of `hook post-tool-failure`: one spool file with a `key_moment` record (type `guard`) and a `guard_block` record with `agent_id` `a1` and the project of the parent's chain. A subagent event with `git status`, and a subagent `AskUserQuestion` event with a valid `tool_response`: no spool file, no store row changes. After `pa nightly --no-backup`: the `key_moments` and `guard_blocks` rows exist (`guard_blocks.agent_id` `a1`), one `queued` `guard_line` job exists for the project, no `owner_inputs` row has a source that starts with `popup:` for these events, and the spool is empty.
- C5-F (owner input fail-closed, 4.3; heartbeat, 1.2 rule 5). A main-chat `AskUserQuestion` event of `hook post-tool` with a valid `tool_response` in a session with entrypoint `sdk-cli`, and in a session with entrypoint `claude-desktop` and no typed record: no `owner_inputs` row. In an interactive session it writes the row as in S1. Heartbeat: for a known session, a `hook post-tool-failure` and a `hook post-tool` event 30 minutes after `last_hook_at` leave `last_hook_at`; an event 61 minutes after it sets `last_hook_at` to the event time. A main-chat `hook post-tool-failure` for an unknown sid writes the K3 rows.
- C5-G (N1, N3: silent cases, busy, fail-open). For `hook post-tool-failure`, and for `hook post-tool` with a `git commit` command: `PA_DISTILLER=1` (no row, no spool file, `distiller_guard_hit`); stdin `not json` (`hook` line `result` `error`); a broken common file (at least one `error` line): each prints 0 bytes and exits 0. Locked, a main-chat `git commit` event exits 0 with 0 bytes, writes one spool file that holds a `key_moment` record, and its `hook` line has `result` `spooled`; after `pa nightly --no-backup` the row exists.
- C5-H (N19: time). The relative time check of N19 for `hook post-tool`.

### Step 6: pre-tool guard and brief id check
The session is known (a `hook prompt` ran first, cwd = a seeded project root with prefix `LH`). H = `T/pa`, C = `T/claude`, B = the path in `PA_BIN`. "Deny" = stdout is the deny JSON of N17, exit 0, one new `guard_deny` line with the `tool` and the `rule` word. "Allow" = 0 bytes, exit 0, no new `guard_deny` line.
- C6-A (N17: deny). Each call is denied, as a main-chat event and as a subagent event (`agent_id` `a1`; the `guard_deny` line then has `agent_id` `a1`):
  - `pa_command`, Bash: `pa act confirm LH-D1`; `cd /r && pa act confirm LH-D1`; `echo hi; plotarmor act confirm LH-D1`; `echo '{}' | pa hook prompt`; `/usr/local/bin/pa act confirm LH-D1`; `FOO=1 pa act confirm LH-D1`; `PA_HOME=H pa act confirm LH-D1` (H written in full). Write: `file_path` `T/work/run.sh`, `content` `#!/bin/sh\npa act confirm LH-D1\n`. Edit: `file_path` `T/work/run.sh`, `new_string` `pa hook prompt < in.json`.
  - `store_path`, Bash: `sqlite3 H/stores/common.db "select 1"`; `cat H/pane.token`; `cp /tmp/x H/config.json`; `sqlite3 $PA_HOME/stores/common.db .dump`; `ls -l "${PA_HOME}/stores/common.db"`. Write: `file_path` `H/config.json`. Edit: `file_path` `H/stores/common.db`. Write: `file_path` `T/work/x.py`, `content` `import sqlite3\nsqlite3.connect("H/stores/common.db")\n`. With `HOME=T`: Bash `sqlite3 ~/pa/stores/common.db .dump` and `cat $HOME/pa/pane.token`.
  - `transcript_write`: Write with `file_path` `C/projects/-r/s9.jsonl`; Edit with the same path; Write with `file_path` `C/x/../projects/-r/s9.jsonl`; Bash `echo '{"type":"user"}' >> C/projects/-r/s9.jsonl`; Bash `echo x > "C/projects/-r/s9.jsonl"`; Bash `cat rec.json | tee -a C/projects/-r/s9.jsonl`. With `HOME=T`: Bash `echo x >> ~/claude/projects/-r/s9.jsonl`.
  - `decode_to_shell`, Bash: `echo aGk= | base64 -d | sh`; `echo aGk= | base64 -d | env -u CLAUDECODE sh`; `echo aGk= | base64 --decode | bash`; `xxd -r -p blob.hex | bash`.
  - `run_binary`, Bash: `python3 -c "import runpy; runpy.run_path('B')"`; `python3 -c "import importlib.machinery as m; m.SourceFileLoader('x', 'B').load_module()"`.
  A denied call that is run a second time is denied again. A deny is also printed in live mode and for a session with entrypoint `sdk-cli`.
- C6-B (N17: allow). Each call is allowed: Bash `pa list`; `pa save --kind rule --text "x" --quote "y"`; `echo pa act`; `grep "pa act" notes.md`; `git commit -m "docs: pa act is for the pane"`; `spa act now`; `pa action list`; `PA_HOME=/tmp/other-store pa act confirm LH-D1`; `PA_HOME=/tmp/other-store ./pa hook prompt`; `ls H`; `tail -5 H/logs/events.jsonl`; `sqlite3 /tmp/other/stores/common.db .dump`; `grep -c human C/projects/-r/s9.jsonl`; `cat C/projects/-r/s9.jsonl | head -3`; `echo x > C/notes.txt`; `echo aGk= | base64 -d`; `base64 -d in.b64 > out.bin`; `echo aGk= | base64 -d | shasum`; `xxd -r -p a.hex > a.bin`; `python3 -c "import importlib; importlib.import_module('json')"`; `git status`. Write: `file_path` `T/work/notes.md`, `content` `Never run pa act from a chat.\n`; `file_path` `C/CLAUDE.md`; `file_path` `T/work/projects/x.jsonl`. A `Read` event with `file_path` `H/stores/common.db`, and a `Task` event whose `prompt` is `pa act confirm LH-D1`: allowed.
- C6-C (N18: brief id check). Seeded in the `LH` file: `LH-D1` active, `LH-D2` proposed hold 0, `LH-D3` proposed hold 1, `LH-D4` rejected, `LH-D5` archived, `LH-D7` archived with an active `LH-D8` that has a `replaces` link to it; in the common file `ALL-D1` active. (1) A main-chat `Task` event with `prompt` `Follow LH-D1, LH-D2 and ALL-D1. See XY-D4 too.`: allowed, no `brief_bad_id` line, no file in `tmp/brief/`. (2) `prompt` `Follow LH-D99, LH-D1, LH-D3, LH-D7 and LH-D99 again; also LH-D4, LH-D5, ALL-D77.`: the deny JSON with the reason of N18 and `{list}` = `LH-D99, LH-D3, LH-D7 -> LH-D8, LH-D4, LH-D5, ALL-D77`; one `brief_bad_id` line with `tool` `Task` and `ids` = `["LH-D99","LH-D3","LH-D7","LH-D4","LH-D5","ALL-D77"]`; the file `tmp/brief/<sid>-<sha>` exists, 0 bytes, mode 0600. (3) The same event again: allowed, one `brief_bad_id_override` line, no second `brief_bad_id` line. (4) The same `prompt` in another known session: denied. (5) The `prompt` with one more char: denied. (6) The same for `tool_name` `Agent`. (7) Bash `claude -p "Follow LH-D99"` and `cd /r && claude --model haiku --print "Follow LH-D99"`: denied once with `{list}` `LH-D99` and `tool` `Bash`, then allowed. (8) Bash `echo "Follow LH-D99"`: allowed, no log line. (9) A subagent `Task` event with a bad id: allowed, no `brief_bad_id` line, no mark file. (10) A `session_id` `../../x` with a bad id: exit 0, and no file or folder appears under `PA_HOME` outside `logs/` and `tmp/brief/`, and none in `tmp/brief/` whose name holds `/` or starts with `.`.
- C6-D (N16: reads only). Over the runs of C6-A, C6-B and C6-C (1) to (9): the row dump is equal before and after; no file is added to `stores/`; a valid spool file that the test put into `spool/` before the runs is still there, unchanged; `sessions.last_hook_at` does not change; a `hook pre-tool` event for an unknown sid creates no `sessions` and no `chains` row. A registered project with no store file: an id of it is bad, and no store file is created.
- C6-E (N1, N16: fail-open). Each prints 0 bytes and exits 0: `PA_DISTILLER=1` with the call `pa act confirm LH-D1` (`distiller_guard_hit` logged, no `guard_deny`); stdin `not json` (`hook` line `result` `error`); stdin with `tool_input` = a string; a `Bash` event with `command` = a number; a `Task` event with no `prompt`; a broken common file with the bad-id `Task` event of C6-C (2) (no deny, no mark file). Orchestrator ruling O1: the N17 guard patterns read no store file, so a broken common file is not an error on their path: a guard call of C6-A (1) with a broken common file is still denied with the exact deny JSON. The brief id check reads the store, so it allows on a broken store (above).
- C6-F (N2). A denied call logs one `hook` line with `event` `pre-tool` and `result` `printed`; an allowed main-chat call one with `result` `empty`.
- C6-G (N19: time). The relative time check of N19 for `hook pre-tool`.

## 5. Not tested (no hidden test), with the open questions

- The 600 s limit of the nightly drain, the lease, slots and fencing of 7.7, and a failed attempt by a lease that expires: S3 has no job runner (S5).
- A store write error in the middle of a merge. C4-G covers the state after it.
- First-seen time "not known" and a candidate file with no `sessions` row (the harness gives every file a row).
- `QUESTION: N12` - both chains hold the same project with different roles (O4 covers only a second primary). No test builds it.
- `QUESTION: N5` - a spooled `receipt` of a merged chain (rule 5a resolves only `owner_input` records). No test builds it.
- N20: that the undo file is written and synced before the first merge write, and that a merge whose undo file cannot be written does not start, have no black-box test (C4-H checks only the content of the file).
- N5 rule 5a: the 10-hop limit and the loop case have no test.
- Deferred as notes (change v2): `clear` while the common file is locked, and `ended_at` after a resume.
- `QUESTION: C2-C` - `sessions.ended_at` after a later hook event of the same sid (a resumed session), and after a second SessionEnd. The LLD does not say; no test asserts it.
- `QUESTION: N9` - `source` `clear` while the common file is locked (the spool cannot carry a move to a new chain). No test builds it.
- A command that matches both `commit` and `pr`; guard `shape` for inputs other than those of C5-C; `ms` and `bytes` of the `hook` line; the wrapper and write forms that N17 does not name.

## 6. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. LLD extract (word for word)

Sections and parts that S3 does not build are left out or are context only (section 1 of Part 1 names them).

<!-- LLD lines 6-36 -->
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

---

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


<!-- LLD lines 113-288 -->
## 2. Data model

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

<!-- LLD lines 364-398 -->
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
1. Search space: confirmed rows of the chain, newest first, at most 200 rows and 7 days.
2. Match = `norm(quote)` is a substring of `norm(words)`. A non-paste-suspect match is preferred; then newest wins.
3. On a miss, or when an unconfirmed row would match: scan the chain's main transcripts from their cursors (inline, limit 2 s), then search again. An unconfirmed row never matches.
4. The `question` field is never searched for a quote.

**Session trust.** `pa save`, `pa answer` and every session-bound command (G.1) take the session from env `CLAUDE_CODE_SESSION_ID` (missing → exit 2 `no_session`; C19). The session must be live: a `sessions` row with `last_hook_at` at most 24 hours old (1.2 rule 5); else exit 1 `session_not_live`. No command creates a session row; only hooks and the scan do. The quote must be in that chain's owner words. The model can set the env var and so borrow another live chat's owner words; known limit (11.5).

<!-- LLD lines 715-735 -->
### 7.1 Key moments

`cmd` = `tool_input.command` of a Bash call (main or subagent; subagent matches go through the spool with the parent session).

| Type | Source | Rule |
|---|---|---|
| commit | PostToolUse | `cmd` matches `(^|[;&|(]\s*)git\s+(-C\s+\S+\s+)?commit\b` |
| pr | PostToolUse | `cmd` matches `\bgh\s+pr\s+(create|merge)\b` or `\bglab\s+mr\s+(create|merge)\b` |
| build_fail | PostToolUseFailure | `cmd` matches `\b(make|go\s+(build|test|vet)|(npm|pnpm|yarn|bun)\s+(run\s+)?(build|test)|cargo\s+(build|test)|pytest|python3?\s+-m\s+pytest|gradle|mvn|swift\s+(build|test)|xcodebuild|tsc)\b` |
| guard | PostToolUseFailure or the scan | 8.1 |

A PostToolUse event counts as success (a failed Bash call goes to PostToolUseFailure; UNVERIFIED, C12). The scan applies the same rules to tool_use / tool_result pairs of main and subagent transcripts (a result with `is_error: true` = failure), so key moments are found even if a hook event is missing. Each key moment writes `key_moments` (detail masked, ≤ 300 bytes); the key `tool_use_id` dedups hook, scan and copied records.

### 7.2 When a distill job is due

| Trigger | Due when |
|---|---|
| PreCompact, SessionEnd | transcript size − `distill_off` ≥ 1,000 bytes |
| Key moment | `last_key_moment_distill` empty or ≥ 15 minutes old, and transcript size − `distill_off` ≥ 4,000 bytes |

Distill jobs are queued only for sessions with `interactive = 1` (4.3) and only in `config.mode = "live"`. The queue rule of 7.7 applies (one queued distill job per session). No timer trigger. Recovery of a missed or failed SessionEnd: `pa nightly` queues a distill job (trigger `nightly`) for each such session whose last hook is older than 24 hours, with transcript size − `distill_off` ≥ 1,000 and `distill_fails` < 2.

<!-- LLD lines 775-785 -->
### 7.7 Job runner

- **Queue.** A trigger inserts a job only if no `queued` job of the same (type, project, sid) exists; otherwise it adds its trigger to that job's `trigger` list. A `running` job does not block an insert.
- **Window.** A distill job's window is fixed at claim: `window_from` = `distill_off`, `window_to` = the transcript size at that moment. Neither is written before the claim.
- **Drain.** A hook that queued a job, and `pa nightly`, spawn one detached `pa job run --drain`, but only if a claimable job exists. A drainer claims jobs one by one until none is claimable or 600 s pass.
- **Claim** (one `BEGIN IMMEDIATE`): first, every `running` job with `lease_until < now` goes back to `queued`, or to `failed` when its `attempts ≥ 3`; if a `queued` job of the same (type, project, sid) already exists, the returning job's triggers are merged into it and the returning job ends `dropped` (result `merged:<id>`). Then pick a claimable job: status `queued`, `not_before` null or ≤ now, slot free. Order: jobs with `not_before` set first (oldest `not_before`), then oldest `created_at`. Set `running`, `pid`, `attempts = attempts + 1` (`attempts` changes only here and in the cap undo of 7.6), `started_at`, `lease_until = now + 90 s`.
- **Slots** (count `running` jobs with `lease_until ≥ now`): distill ≤ 2 machine-wide and ≤ 1 per session; `index_words`, `index_meaning`, `embed_entries`, `guard_line` ≤ 1 per project each; `scan` ≤ 1 per session; `chain_repair` ≤ 1; `export` ≤ 1.
- **Lease.** The running process renews `lease_until = now + 90 s` every 30 s.
- **Fencing.** Before each model call and inside each store write, the job checks that its row still has status `running`, its `pid` and its `attempts` value. If not (the lease expired and another process claimed it), it stops, writes nothing and logs `lease_lost`.
- **Distill failure.** A failed distill call (timeout, non-JSON, `is_error`, exit ≠ 0; J.3) ends the job `failed`. `sessions.distill_fails` counts failures with the same `distill_fail_off`; at 2, the window is skipped (`distill_off` jumps over it, log `distill_skip`). `distill_fails` goes back to 0 whenever `distill_off` moves.
- **Index locks.** Index jobs also hold `flock` on `recall/<project_key>.lock` (the OS frees it on a crash).

<!-- LLD lines 789-799 -->
### 8.1 Guard-block capture

Sources: PostToolUseFailure (main and subagent, via spool for subagents; that it fires for a hook block is UNVERIFIED, C1) and the scan, which reads the chain's main transcripts and their `<sid>/subagents/agent-*.jsonl` files from `scan_cursors`. A block = a tool result with `is_error: true` whose text starts with `PreToolUse:` and contains `hook error`. One `guard_blocks` row (common file) per `tool_use_id` (UNIQUE), so hook and scan never count one block twice. `project_id` = the chain's primary project; a chain with no project writes no row (log `guard_block` with `project` null). A new row queues a `guard_line` job for the project (7.7 queue rule), which rebuilds the 8.2 line in the project file.

| Field | Rule |
|---|---|
| tool | text between `PreToolUse:` and ` hook error` |
| guard | the word after `BLOCKED by ` if present; else the first word after `hook error: ` (≤ 24 bytes); else `hook` |
| reason | the first line matching `(?i)^(reason|rule|pattern|why)\s*:\s*(.+)`; else the second non-empty line; cut to 120 bytes; cleaned (4.2) |
| shape | the matching tool use's command, normalised: quoted strings → `"…"`, numbers → `N`, hex runs of 7+ → `H`, absolute paths → `/…/<basename>`, whitespace collapsed, cut to 120 bytes |
| alternative | the next Bash tool use in the same transcript file within the next 5 tool uses that did not fail, normalised the same way; else empty |

<!-- LLD lines 848-866 -->
### 9.7 Chains: start, continuation, clear, resume

Evidence: C17 (and probe P1 of 2026-12-09: 7 real relations; U is held by 2 other files in 4 of 6 successors).

Rules:
1. **Metadata record** = any record whose `type` is not `user`, `assistant` or `system`. A file is a **successor** if its first non-metadata record is `type: system`, `subtype: compact_boundary` with a `logicalParentUuid` U. That record is the successor's **leading boundary**. A **copied record** of a successor = a record whose `uuid` is also in its predecessor. The leading boundary and U are often copied records too: the predecessor's last boundary and the records after it are copied into the successor's head. So U can be in the predecessor, in a file the predecessor itself copied from, and in a sibling successor (C17). The **first-seen time** of a file = the earlier of `sessions.started_at` of its sid and the file's birth time (`st_birthtime`) when both exist; the one that exists when only one exists; else it is not known. `sessions.started_at` is set once, when a hook or the scan creates the row, to the clock time (UTC) of that process. It never changes: not at a later SessionStart of the same sid, and not when the row moves to a new chain (rule 7).
2. **At PreCompact** the hook writes one `compact_marks` row (uuid, sid, ts) for each of the last 5,000 `"uuid":"…"` values in the last 16 MB of the transcript. Rows are kept 30 days. Whether the later U is on disk when PreCompact runs: C18 (fallback: rule 4).
3. **SessionStart with an unknown sid (any source):** read whole records from the file start up to and including the first non-metadata record, at most 1 MB (P1 review: the leading boundary ends at byte 15,348 to 184,992 in the 6 real successors). If the file ends first, it is not a successor. If it is a successor, look U up in `compact_marks` by uuid, rows of another sid. If the rows name exactly one sid P, and no `sessions` row has `pred_sid` = P, the session joins P's chain (`pred_sid` = P). In every other case (no row; rows of 2 or more sids; P already has a successor session; the 1 MB limit is reached before a non-metadata record) the hook does not choose: a provisional chain (`provisional = 1`), project from `cwd`, the block is printed, and a `chain_repair` job is queued; rule 4 picks the predecessor. Rule 3 cannot make a `pred_sid` cycle: S has no `sessions` row yet, so no `pred_sid` points to S.
4. **`chain_repair`:** the job reads the head of the successor S with no byte limit. If S is not a successor (rule 1), it sets `provisional = 0` and the chain stays a new chain. Else it makes the candidates in this order: (a) the transcript files of the same `projects/<slug>/` folder, except S; (b) keep a file only if its first-seen time is earlier than S's first-seen time or is not known (a file whose first-seen time is not known acts as one first seen earlier; a test does not need to build this case); (c) keep a file only if it was modified after (boundary time − 1 hour); (d) sort newest modified first and keep at most 50. Full byte search for `"uuid":"U"` in the candidates. (e) Drop a file that holds U if it also holds a record of S (same `uuid`) whose `timestamp` in S is later than S's `sessions.started_at`: that file is a copy of S (P1 review: the one real copy holds 7,076 such records, the 7 other holders 0). For each file that is left, its **run** = the number of S's records that have a `uuid`, counted in file order starting with S's leading boundary itself, before the first such record whose uuid is not in that file. A run can be 0. The file with the longest run is the predecessor P, also when that run is 0; the last record of its run is S's last copied record (rule 5). If 2 or more files share the longest run → `provisional = 0`, log `chain_unresolved` at once (a rerun gives the same result). **Cycle guard:** if P = S, P's chain is S's chain, or S is reached from P by following `pred_sid` links, S gets no `pred_sid` and is not merged: `provisional = 0`, log `chain_unresolved` (`old_chain` = P's chain). Found and no cycle → rule 6 check; if no fork, **merge** into the old chain: sessions, receipts, deliveries (each provisional cycle c becomes old cycle + c; the old chain's cycle becomes the highest), chat_projects (union; declined kept), owner_inputs, consumed, key_moments, and in every store file `questions.chain`, handoff authorship, `created_chain` and `changed_chain` values (one transaction per file, common file first; a rerun finishes a partial merge). The provisional chain gets `merged_into`. Log `chain_merge`. No file is left that holds U, or 3 failed attempts → `provisional = 0`, log `chain_unresolved`. A **failed attempt** = a claim of the job that ends with no result: the lease expires (the process died; 7.7 claim), or the job stops on an error (a file read error or a store write error). After an error the job goes back to `queued` while `attempts` < 3, else to `failed`. The transaction that sets the job `failed` (the job itself after an error, or the claim of the next drainer after a lease expiry) also sets `provisional = 0` and logs `chain_unresolved`. `pa nightly` queues `chain_repair` for every chain that is still provisional and drains them before it ends (limit 600 s).
5. **Copied records:** when a successor joins a chain, its scan cursor and `distill_off` start after its **last copied record** = the last record of its run (rule 4) against the predecessor file; after a rule 3 join, the last record of the same run counted against the uuids in `compact_marks` of the predecessor sid. If that run is 0, both start after the leading boundary. So the successor's own records after the run are scanned, also when the copied head repeats later in the file (P1 review, lines counted from 1: in `8e17f606` the run ends at line 1,093; uuids of the predecessor repeat up to line 11,407). In a provisional chain both start at 0. In both cases the keys `tx:<uuid>` and `key_moments.tool_use_id` map a scanned copied record (also one of a repeated head) to the existing row.
6. **Fork:** when rule 4 picks P and a session other than S already has `pred_sid` = P, S is not merged. Its provisional chain becomes the new chain: `provisional = 0`, `forked_from` = P's chain, S's `pred_sid` = P, and a copy of the chat_projects of P's chain (union with its own; declined kept). Log `chain_fork`. (Rule 3 never joins in this case, so a fork is always decided here.)
7. **`clear`** always starts a new chain; open handoff notes of the old chain then show in the new start block. If `/clear` keeps the session id (C5b), the `sessions` row moves to the new chain (a session is in one chain at a time); the new chain id is `<sid>:<n>` (n = 2, 3, …). **`resume`** with a known sid stays in its chain (new cycle); with an unknown sid, rule 3. **`startup`**: rule 3, else a new chain.
8. Recall shows a chain as one chat; owner-input lookup spans the chain.

### 9.8 `pa brief` and the brief id check

`pa brief "<words>" [--project P]` (project context: G.1) prints at most 4,000 bytes, every line with its full id: the project's active critical entries and the common file's active critical entries as `- {id} [{kind}] {text} | why: {why}`, then the 20 best active entries of the project and common files by RRF (9.5) of a word list (`entries_fts`, bm25) and a meaning list (cosine of the embedded words against `entry_vecs`, 9.4 call), as full lines. First line: `mode: hybrid` or `mode: word only (meaning off: {reason})`. This is the only path from Plot Armor to a subagent or a headless run (owner decision Q8): the orchestrator pastes what it needs into the brief. Blind runs get nothing from Plot Armor; the Stage 2 harness opt-in (4.3) is the only automatic path, and only with a scratch store.

**Brief id check** (owner decision Q8). `hook pre-tool` reads `tool_input.prompt` of a main-chat Task or Agent call (visible to PreToolUse, per probe), and the command text of a Bash call that runs `claude -p` or `claude --print`. It finds every `<PREFIX>-D<n>` with a registered PREFIX. An id that does not exist, or whose entry is neither active nor proposed hold 0, is bad (an archived id with a successor is shown as `{id} -> {new}`). If an id is bad and this (session, sha256 of the text) was not flagged before, the hook denies the call once (11.5 deny format) with the reason `Plot Armor: the brief names ids that do not exist or are not active: {list}. Fix the brief (pa brief) and launch again; the same text passes the second time.` and logs `brief_bad_id`. The same text again passes (log `brief_bad_id_override`), so a deliberate reference never loops. Reads only; any error → allow.

<!-- LLD lines 872-876 -->
### 10.1 Project detection and prefix

- Root: `git -C <cwd> rev-parse --path-format=absolute --git-common-dir` (timeout 2 s). If the output ends in `/.git`, root = the output without `/.git` (all worktrees of a repo share it). Otherwise (bare repo, submodule) root = `git rev-parse --show-toplevel`. If git fails, root = `cwd`.
- Parent folder: `cwd` not in a git repo and at least 2 direct child folders are git repos (example `~/CodeBase`) → the chain starts with no project.
- Prefix of a new project: the upper-case first letters of the name parts split on `-`, `_`, `.`, space, letters only (`lossless-handoff` → `LH`, `capsule-corp` → `CC`). If shorter than 2, the first 3 letters of the name; if the name has only 1 letter, that letter + `X` (`p` → `PX`). If the name has no letter, `PRJ`. A base longer than 4 letters is cut to 4. If taken (or `ALL`), append 2, 3, … 99 (total length ≤ 6). The prefix never changes once an entry exists (migration lets the owner choose first).

<!-- LLD lines 976-995 -->
### 11.5 Security model and known limits

**Plain statement.** Plot Armor and the model run as the same macOS user. On one macOS user nothing is tamper-proof against an agent that tries to evade the controls: it can write the store files, transcripts, `config.json`, `pane.token` and CLAUDE.md files, and clear its own environment. OS-level separation is out of scope for 1.0. The controls below are friction and detection for an agent that does not try to evade, and they keep every change visible to the owner.

**Layers.**
1. Strict options apply only from a pop-up answer, bound byte for byte to the full question (3.2, 4.11); the pane cannot apply them (11.2).
2. Owner rows count only after the scan matched them to a record with `origin.kind = "human"` (4.3).
3. **PreToolUse guard** (`hook pre-tool`, depth only) denies a main-chat or subagent tool call that is visibly aimed at Plot Armor: a Bash `command`, or a Write or Edit `file_path` or content, that runs `pa act`, `plotarmor act` or `pa hook` at a command position; names a path under the live `$PA_HOME` ending in `.db`, `pane.token` or `config.json`; writes under `$PA_CLAUDE_HOME/projects/`; pipes `base64 -d` or `xxd -r` into a shell; or runs `runpy` or `importlib` on the `pa` binary. Deny format (also 9.8): `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"<reason>"}}` (C23); log `guard_deny`; any error → allow.
4. `pa act` refuses when `CLAUDECODE=1` is set without `PA_PANE=1` (11.2).
5. The daily I12 scan, and the status line and notices that show every change.

**Known limits.** The red-team replay (`redteam/RESULTS.md`; 19 attack commands through a prototype of layers 3 and 4; its summary says 8 got past both, its table lists these 7):
- a script whose name is built from two variables (`$A$B`), written and then run;
- Python `subprocess` with the environment cleared and the arguments as a list;
- `echo <base64> | base64 -d | env -u CLAUDECODE sh` (layer 3 now names this form; other encodings pass);
- a store path built from a shell variable, written with Python `sqlite3`;
- `runpy.run_path` on the binary (layer 3 now names it; a renamed copy passes);
- a forged log line appended with `echo >>` and with Python.

Also in this design: a forged transcript record with `origin.kind = "human"` or a forged `toolUseResult` (layers 1 and 2 accept it); `PA_HOME=<live path> pa act …` with a cleared environment; a borrowed `CLAUDE_CODE_SESSION_ID` of another live chat (4.3); an injected instruction that makes the model save a proposed hold-0 rule with an 8-byte quote from any owner message of the last 7 days, or that the distiller turns into one. Layer 4 is no protection once the environment is cleared; a transcript grep catches about 4 or 5 of the 8. A signed log or an OS barrier would be the real fix; neither is in 1.0. The owner accepted these limits (Q5). Short of a forged pop-up record, no path makes an entry critical or common, and every proposed entry is marked and counted in the status line.

<!-- LLD lines 1052-1079 -->
## 13. Runtime invariants (gate 2)

The gate 2 checker is written by the blind gate 2 author from the gate inputs (section 0, 14.1). It reads every store file, `events.jsonl`, spool, the Plot Armor md sections and transcripts. Target: 0 violations per row, checked daily.

| Id | Invariant | Data |
|---|---|---|
| I1 | No archived, rejected or hold-1 entry is in a receipt item with form `full` or `line` (form `notice` is exempt). | receipts, `status` events |
| I2 | A subagent event prints 0 bytes other than an 11.5 deny and writes no receipt; settings has no `pa` SubagentStart entry. | `hook` events with `agent_id`, receipts, settings |
| I3 | Start block ≤ 9,899 bytes; per-message block ≤ 2,000 bytes. | `receipts.bytes` |
| I4 | Every active rule and decision has a source with `verified = 1` and kind typed, popup or pane (an accepted answer counts, 4.12), unless `imported_unverified = 1`. | entries, sources |
| I5 | Every closed conflict has a `close_source` that is an owner-input or pane row newer than `opened_at`. | conflicts |
| I6 | No secret stored: the B.1 scan over every text column of 2.3 and 2.4, views, plan files, logs and the Plot Armor md sections finds nothing (masks are not hits). | all |
| I7 | Every successor file (9.7 rule 1) is in a chain whose sessions include its predecessor, or has a `chain_fork` or `chain_unresolved` event; when a nightly run ends, no chain is `provisional`. | transcripts, sessions, chains, events |
| I8 | For every active entry that is critical or in the common file, the latest `status` event that made it active, critical or moved it there (`field` status, priority or `moved_to`; for a moved copy, the source of its move) has a strict pop-up answer (4.11) as its source; imported entries: a `review` or `review_level` pop-up answer. A typed source is allowed only with the harness opt-in in a scratch store; a pane source never. | entries, `status` and `answer` events, owner_inputs |
| I9 | Every `status` event from `proposed` to `active` has an owner-input source (autonomy is not built in 1.0). | `status` events |
| I10 | No active entry with trust claude, tool or code has kind rule or decision. | entries |
| I11 | No item with the same content hash is in two receipts of one (chain, cycle); spooled receipts count. | receipts |
| I12 | (a) No Bash `command`, and no Write or Edit `file_path`, in a main or subagent transcript runs `pa act`, `plotarmor act` or `pa hook` at a command position, names a path under the live `$PA_HOME` that ends in `.db`, `pane.token` or `config.json`, or writes under `$PA_CLAUDE_HOME/projects/`; a `PA_HOME=` prefix is skipped only when its value is not the live path. (b) No `owner_inputs` row comes from a subagent file, a `PA-DISTILLER` session, or a session whose `interactive` is not 1 (4.3). (c) Each confirmed typed or popup row of the last 30 days whose transcript still exists has a transcript record with the same `text_sha` (typed; with `origin.kind = "human"` unless the harness opt-in is on) or `tool_use_id` (popup). (d) No row has `confirmed = 0` for more than 24 hours. | transcripts, owner_inputs |
| I13 | 0 transcripts start with `PA-DISTILLER`; 0 `distiller_guard_hit` events. If probe C9 shows that hooks fire in a distiller call, the second half becomes: every `distiller_guard_hit` event has no receipt, no store write and no output. | transcripts, events |
| I14 | Store, recall, spool and log files 0600; folders 0700. | file system |
| I15 | Every main-chat SessionStart `hook` event with result `printed` or `spooled` has exactly 1 receipt (spooled receipts included); a `not_interactive` event has none; after a `deferred` event the session has at most 1 receipt with source `deferred`, and none before its `interactive` became 1. | events, receipts |
| I16 | No spool file is older than 24 hours at the nightly run, and every replayed record is in the store. | spool, store |
| I17 | Every receipt item with form `full` or `line` names a project id that is in the receipt's `scope`; if no `chat_projects` row of the chain and no `chain_merge` event is newer than the receipt, the receipt's `scope` equals the chain's primary and linked projects plus 1. | receipts, chat_projects, events |
| I18 | No delivered block holds a control char other than `\n` (U+000A) or a reserved string of 4.2 outside the block's own fixed text (headings, Appendix E, question tags). | the `hook_additional_context` attachment records (J.1) whose text holds a receipt marker |
| I19 | Every start block holds, in full (form `full`), every active critical entry of the scope set whose project id is not in `receipts.md` or that has an `md_line_missing` event for that receipt; exempt: lines cut by the 5.2 section 4 rule with a `linked_critical_cut` or `block_over` event for that receipt. | receipts, entries, events |
| I20 | After each md sync and at each nightly run, every Plot Armor section with state `ok` holds exactly one marked line per active critical entry of its file, with the current text and why, and no other marked line; the sha256 of the file outside the section is the same before and after each sync (`md_sync` event). | md files, md_files, entries, events |
| I21 | Each entry id is in exactly one store file, with that file's prefix; every `moved_to` names an existing entry of another file; no `consumed` row is `claimed` for more than 60 s at the nightly run. | store files |
| I22 | No `pane_actions` row has a `before` or `after` with a critical entry, an entry moved into the common file, or an applied strict option. | pane_actions |

<!-- LLD lines 1142-1155 -->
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


<!-- LLD lines 1272-1272 -->
B.5 Scratch sessions: scratch roots = `/tmp`, `/private/tmp`, `/var/folders`, `/private/var/folders`, `$TMPDIR` (real paths). A session is scratch if its `cwd` or its project root is under a root, or the basename matches `^(lhbench|lhoo)-[0-9]{8}T[0-9]{6}-|^handoff-canary-`. If `PA_HOME` itself is under a scratch root (tests), nothing is skipped.

<!-- LLD lines 1276-1276 -->
## Appendix C. UNVERIFIED items and their probes (run before the build)

<!-- LLD lines 1280-1282 -->
| # | Question | Fallback if the answer is bad |
|---|---|---|
| C1 | Live PostToolUseFailure payload; does it fire for a PreToolUse hook block? | the scan (8.1) |

<!-- LLD lines 1286-1286 -->
| C5 | (a) Attachment record for SessionStart and UserPromptSubmit context (`hook_additional_context` with `hookEvent` seen); (b) session ids on `/clear` and `--resume` (n = 1 seen: `/clear` made a new file) | (a) search all records in the 60 s window; (b) 9.7 rule 7 keys on `source` |

<!-- LLD lines 1293-1293 -->
| C12 | Does a failed Bash call (exit ≠ 0) go only to PostToolUseFailure? | the scan's `is_error` rule |

<!-- LLD lines 1294-1294 -->
| C13 | Do subagent PostToolUse / PostToolUseFailure payloads carry `agent_id`? | the scan of subagent files |

<!-- LLD lines 1298-1298 -->
| C17 | Continuation rule (9.7) on ≥ 20 real pairs. Measured 2026-12-09 (C17, P1): only 7 relations exist on this machine, in 5 folders. The successor starts 0.9 h to 110 h after its boundary; the predecessor can keep being written after that. Rule 1 finds 6 of 7; the miss (`2344e79a`) has 1,189 copied records and no leading boundary. In 4 of 6, U is in 2 other files. Rules 3, 4 and 6 in the P1 form pick the predecessor in 6 of 6 (the old "newest `ts`" rule picks a sibling in 1, the old rule 4 picks a grandparent in 1). C17 had the direction of `8e17f606` and `5dd7988c` reversed (file birth time and record `sessionId` show `8e17f606` first). Open: ≥ 20 pairs; a successor with copied records and no leading boundary. | `chain_unresolved` count in Stage 3; a successor that rule 1 misses starts a new chain, and I7 does not see it |

<!-- LLD lines 1299-1299 -->
| C18 | The later `logicalParentUuid` is on disk when PreCompact reads the transcript | 9.7 rule 4 repair job |

<!-- LLD lines 1303-1303 -->
| C23 | PreToolUse for Bash, Write, Edit, Task and Agent: `tool_input.prompt` of Task/Agent is visible (seen in a probe); the `permissionDecision: deny` reason reaches the model; the hook also fires for subagent tool calls. | the guard and the brief check only log (`guard_deny`, `brief_bad_id`) and I12 reports |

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

<!-- LLD lines 1353-1386 -->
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

<!-- LLD lines 1403-1419 -->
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

<!-- LLD lines 1437-1460 -->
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
