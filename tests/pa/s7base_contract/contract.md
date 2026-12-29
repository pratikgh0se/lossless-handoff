# Contract: claim recovery, the Plot Armor md section, the handoff note (`pa` binary, work s7-base, steps 1 to 3)

Version 2 of 2026-12-29 (with the rulings on the review findings F1 to F7, on the doubts a to c of the reviewer, and with the refs of the conform review). The code was read at commit a24c7e8 (branch `zenkai/s7-base`). The design is ADR-0018 and the low-level design (LLD) sections 2.1 to 2.3, 3.2, 4.1 to 4.3, 4.4 (the row V4), 4.7, 5.2, 5.4, 6.1 to 6.4, 10.1, 10.3, 10.4, 15.2, Appendix B.5, D and G.1, with I6, I20 and I21. The owner approved this text on 2026-12-29.

This contract is for two roles that cannot see the work of the other role: the test author and the builder. Part 1 fixes the scope, the ways in, the harness, the rulings and the clauses. Part 2 is an extract, word for word, of the LLD and of ADR-0018. Part 3 is code that the test author copies: the hidden runner, the 2 helper files and the 3 visible example tests.

If Part 1 and Part 2 disagree, Part 1 wins, but only on the points that section 3 lists. On every other point the LLD wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line. Section 9 lists the cases that are known to be open.

Each clause has the mark of its step: `S7-A*` is step 1, `S7-M*` is step 2, `S7-H*` is step 3. The clauses `S7-K*` bind the builder only.

# Part 1. This work

## 1. Scope

`pa` is the binary of the commit above (`CGO_ENABLED=0 go build -o <dir>/pa ./cmd/pa`).

| Step | What it adds | Clauses |
|---|---|---|
| 1 | Claim recovery finishes a move or a merge that changed only its first store file, and still releases a claim that no file applied. | S7-A1 to S7-A12 |
| 2 | md sync: `pa nightly` writes the Plot Armor section of each md file. The start block and the save check read the md file path from the `md_files` row. | S7-M1 to S7-M23 |
| 3 | `pa handoff write`, `pa handoff prompt`, `pa handoff list`, and the note fields in `pa show`. | S7-H1 to S7-H14 |

The 3 steps need nothing from each other. They are built in the order 1, 2, 3. Each step passes its gate on the build of the steps 1 to N. A hidden test of step N holds on the final product and on each build that has the steps 1 to N (rule H9). The hidden command of step N runs the hidden tests of step N first, and the hidden tests of the earlier steps in a parallel lane.

**Terms.**

- **T**: the temp folder of one test (a real path). **P**, **Q**: registered projects with a root inside T. A registered project is a `projects` row of the common file with `id` > 1.
- The **store file** of P: `$PA_HOME/stores/<project_key of P>.db`. The **common file**: `$PA_HOME/stores/common.db`.
- A **claim** C: the text of `consumed.claim` (a ULID: 26 characters of `[0-9A-HJKMNP-TV-Z]`).
- A **move link** of C: a `links` row with `type` `replaces` and `source` exactly `move:<C>`, in any store file. Its **new entry** is `from_id`. Its **old entry** is `to_id`.
- A **recovery run**: one run of `pa nightly --no-backup`. `pa save` also runs recovery before its own work (S7-A10).
- The **user file**: `$PA_CLAUDE_HOME/CLAUDE.md`. It belongs to the common file (project id 1). The **project file** of P: `<root of P>/CLAUDE.local.md`. An **md file** is one of the two. The **store of an md file** is the common file for the user file, and the store file of P for the project file of P.
- A **marker line**: a line that holds the text `plot-armor:begin` or `plot-armor:end`. The **begin marker** and the **end marker** are the 2 exact lines of LLD 10.4 (`BEGIN` and `END` of the helper). The **heading** is the line `## Plot Armor critical rules (always follow)`.
- The **section** of an md file: the bytes from the first byte of the begin marker line to the line break of the end marker line. The **outside** of a file: its bytes without the section (`outside()` of the helper).
- The **md line** of an entry: `- {text} | why: {why} <!-- pa:{id} -->`, with ` | why: {why}` left out when the why is empty (`md_line()` of the helper). A **marked line** is a line of the section that ends with ` <!-- pa:<id> -->`, where `<id>` has the form of an entry id (`ID` of the helper). Each other line between the markers, but the heading, is an **unmarked line**.
- A **sync** of an md file: the md sync of LLD 10.4 for that file, run by `pa nightly --no-backup`.
- A **note**: a `handoff_notes` row with its `entries` row. The **author chain** is `handoff_notes.author_chain`.
- A **key**: a made-up secret of one LLD B.1 kind. The helper joins each key from pieces at run time (`fake_keys()`).
- The **cut** of a text to n bytes: the `cut` function of the program (ruling R21, `cut()` of the helper).

**Not in this work.** A test states none of these points, also not that they are absent (rule H9):

- A command that makes a move, a merge or a critical entry. The tests seed these rows.
- md sync after an answer or in a write command. Only `pa nightly` runs md sync in this work.
- `pa handoff done` and `--withdraw`: of LLD 6.4 this work has only the delivery of a note and its age limit of 7 days. Also the rule for a pasted handoff prompt, the `md_target` question, the level caps, the level sweep, the `md_files` check of `pa doctor`.
- The `entries_fts` row of a note. On this base no save writes that row.

## 2. Ways in and harness

**W1. `pa nightly --no-backup`** (steps 1 and 2). Exit code 0 and an empty stdout. It runs claim recovery first and md sync of every file later (LLD G.1).

**W2. `pa save`** (steps 1 and 2), run in a chat that sent one prompt hook before: `pa save --kind task --text <text>`. It prints one JSON value (LLD G.2). Its `verifier.flags` list holds the flags of LLD 4.7.

**W3. The hooks** (steps 2 and 3). `pa hook session-start` with a `SessionStart` event prints the start block (LLD 5.2). `pa hook prompt` with a `UserPromptSubmit` event prints the per-message block (LLD 5.4) or nothing. Each printed block is the `hookSpecificOutput.additionalContext` text of one JSON value on stdout. `start()` and `say()` of the helper do this and return the block.

**W4. `pa handoff write|prompt|list` and `pa show <id> [--json]`** (step 3).

**W5. Seeded rows.** A test writes rows with `sqlite3` into the store files while no `pa` process runs. The helper has one function for each kind of row (`entry`, `critical`, `claim`, `applied`, `move_link`, `question`, `conflict`). A test seeds an md file or an `md_files` row in the same way.

**Harness rules.**

- **H1. A full, explicit environment for each `pa` run.** Each test has its own temp folder T. Each `pa` run gets exactly the variables of `S7Case.env()`: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_TZ=UTC`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `PA_SCRATCH_ROOTS=T`, and `PATH` = a folder of T that holds a trap program with the name of the model CLI, then the caller's `PATH`; plus `CLAUDE_CODE_SESSION_ID` for a model command and `CLAUDE_CODE_ENTRYPOINT=cli` for a hook. A helper never passes `os.environ` or a copy of it to a `pa` run.
- **H2. No path outside T.** A test names no path outside T as `HOME`, `PA_HOME`, `PA_CLAUDE_HOME`, as a project root or as an md target. `S7Case.env()` and `S7Case.write()` check this and fail the test. `PA_SCRATCH_ROOTS` is always T, or a list of folders inside T. So, when md sync is built, its scratch guard refuses each md target outside T: the real `~/.claude` is not inside T. Clause S7-M17 proves this guard, and clause S7-M18 proves that the user file comes from `HOME` when `PA_CLAUDE_HOME` is not set.
- **H3.** No test calls a real model, the network, launchd, the real `~/.claude`, `~/.local` or `~/Library/LaunchAgents`. A call of the trap fails the test. Every gate costs $0.
- **H4.** Every subprocess call has a timeout. No test uses `pkill`, `killall` or a pattern: a test stops a process only through its own `Popen` handle. A loop that waits for a state has a cap of its turns and a time limit. A thread that writes a file has a cap of its writes.
- **H5.** Python 3 standard library only (`unittest`; there is no pytest). The binary is the file that `PA_BIN` names. Its file name is `pa`. No test builds it or copies it to another name.
- **H6. Keys.** No test file holds a string that a secret scanner takes for a real credential. A test takes each key from `fake_keys()`, or joins it from pieces in the same way.
- **H7.** A setup call is checked for its exit code only. A test reads only rows that it made, and files of its own T.
- **H8. Time.** No clause has a time limit, and no test fails on the wall time of a `pa` run: the build Mac can be loaded. A limit of a later version must count processor time. The hidden tests of step 1 take 30 s or less at a normal load, those of step 2 take 150 s or less (the 3 tests of S7-M14 to S7-M16 wait in the pause seam), those of step 3 take 60 s or less.
- **H9. No test of a limit or of a later work.** A test states no case of section 8 (written limits), of section 9 (open cases) and of "Not in this work". A later work must not fail a test of this work. So a test never demands that a later command is missing, that a later log line is missing, or that an md file stays old after a command other than `pa nightly`.
- **H10. The clock.** `PA_NOW` is the clock of the helper (`now()`, `tick()`). Two `pa nightly` runs that both write one md file have clocks that differ by 1 s or more (ruling R11).
- **H11. Random values.** A test that makes a random value gives it the content rule of its clause: a claim is a ULID (`claim_id(n)`), a question tag is 8 lower-case hex characters, an entry id is `<PREFIX>-D<n>`, a session id is a UUID.

**Hidden files.** All in the hidden folder: `run_s7base.py` (the runner), `pa_harness.py` and `s7base_helper.py` (copied as they are from Part 3), and the test files `test_b1_*.py` (step 1), `test_b2_*.py` (step 2), `test_b3_*.py` (step 3). The hidden folder has no access to `tests/pa/examples/`. `run_s7base.py <step> ...` prints `PASS: <name>` or `FAIL: <name>` for each test and no assertion text; a step with no test fails; a skipped test fails; a clause of the step with no test fails, and the runner prints `FAIL: no_test_of_S7-<clause>` (the list `CLAUSES` of the runner). The name of a test starts with `test_s7a<n>_`, `test_s7m<n>_` or `test_s7h<n>_`, with the number of its clause (`test_s7m16a_` for S7-M16a). Each clause of the sections 4 to 6 has one or more tests.

## 3. Rulings

The LLD is silent or open on these points. Each ruling is a two-way choice, with its reason. A point with the word "open" is not tested (section 9).

Step 1:

- **R1. The mark of a move.** `links.source` of a move link is `move:<claim>`. Checked at commit a24c7e8: no reader of the `links` table reads the `source` column (`show.go`, `start.go` read `from_id`, `to_id`, `type` only), so no reader expects an owner source id there. A `replaces` row of a `Use new` answer keeps its owner source id and is no move link.
- **R2. `applied` in each file.** Recovery inserts `applied(claim)` in each store file in which it archives an old entry, in the same transaction. Reason: LLD 2.1 says that each apply transaction inserts it, and it makes a second run change nothing.
- **R3. The columns of the archive edge.** The old entry gets `status` `archived`, `hold` 0, `moved_to` = the new entry id, `changed_at` = now, `content_hash` for the new status, and the `changed_chain` and `status_source` of the new entry. Reason: the write that stopped would have set the values of the owner's answer, and recovery of a `Use new` answer copies the chain in the same way today. `kind`, `text`, `why`, `priority`, `num`, `rev`, `created_at` do not change.
- **R4. A proposed old entry** becomes `archived`, not `rejected`. Reason: LLD 2.1 and 10.3 say "archive" for each old row of a move.
- **R5. An old entry that is not active or proposed** (the owner ended it after the claim) does not change, and `moved_to` stays as it is. The claim still becomes `done`.
- **R6. Recovery wins over the `answer_needed` test.** An open conflict on the old entry, also one that was opened after the claim, does not stop the archive edge and stays `open` (LLD 2.1).
- **R7. A claim of exactly 30 s** is open. The tests use 29 s and 31 s.

Step 2:

- **R8. The target path.** The project file is `<root>/CLAUDE.local.md`. If an `md_files` row of the project exists, its `path` is the target. The user file is `$PA_CLAUDE_HOME/CLAUDE.md`, or `$HOME/.claude/CLAUDE.md` when `PA_CLAUDE_HOME` is not set. `md_files.path` is that path as text, and `project_id` is the project id (1 for the user file). A `projects.md_file` that is not NULL is open: no command sets it.
- **R9. The bytes of a new section.** A file that md sync makes holds the section only, and ends with the line break of the end marker. For a file B with no marker line, the new file is B, then `\n` if B does not end with `\n`, then `\n`, then the section. An empty file (0 bytes) gets the section only. A section that exists keeps its place: the bytes before the begin marker line and after the end marker line stay.
- **R10. Lines of the section.** The rebuilt section is: the begin marker, the heading, one md line for each active critical entry of the store of the file that is not md-unsafe (in `num` order), then each unmarked line in its old order, then the end marker; each line ends with `\n`. An empty line between the markers is an unmarked line and stays. A marked line of an id that is not an active critical entry of that store is removed, also an id of another store file. Two marked lines of one entry become one. A line with a bad marker text (`<!-- pa:x -->`) is an unmarked line. Reason: I20 demands exactly one marked line for each entry and no other marked line, and LLD 4.7 treats a line with no valid marker as the owner's text.
- **R11. Backups.** The name is `claude-md-<project_key>-<file name>-<ts>.md` in `$PA_HOME/backups/`, with `<project_key>` `common` for the user file, `<file name>` the base name of the md file, and `<ts>` in the form `20261202T100000Z` (the form of the settings backup). No backup is made for a file that did not exist, for a run that writes nothing and for a refusal. A backup never replaces a backup: if the name exists, md sync puts `-2`, `-3`, … before `.md`. Each try of a sync that reaches step 5 makes its own backup. "30 kept" counts the files whose name starts with `claude-md-<project_key>-<file name>-`; the oldest goes first. The order is the `<ts>`, then the suffix: of the backups of one `<ts>`, the name with no suffix is the oldest, then `-2`, then `-3` (`backups()` of the helper gives this order).
- **R12. md-unsafe.** The test runs on the md line. Backticks are paired in the order of the line: the first with the second, the third with the fourth. A last backtick with no partner is a lone backtick. A character between the 2 backticks of a pair is protected. A word is a run of characters with no white space. A word is unsafe when its first character is `@` and is not protected, or when its first character is a lone backtick and its second character is `@`. An entry with an unsafe word gets no md line. The state of the file is still `ok`.
- **R13. The pause seam.** With `PA_MD_SYNC_PAUSE_MS=<n>` (1 to 10000), and only when `PA_HOME` is under a scratch root, each try of a sync sleeps n ms directly before the sha256 check of step 5 of LLD 10.4. At that point the backup and the temp file of that try are written. A sync that writes nothing does not sleep. With `PA_HOME` outside the scratch roots the variable is ignored.
- **R14. Limits of a refusal.** "Over 1 MB" is over 1,048,576 bytes. A code fence starts and ends at a line whose first characters, after 0 to 3 blanks, are 3 backticks or 3 tildes. A git conflict line is a line between the markers that starts with `<<<<<<<`, `=======` or `>>>>>>>`. A marker line is exact when the line, without its line break, equals the begin marker or the end marker byte for byte.
- **R15. A refusal is no failure of `pa nightly`.** The run still exits 0 with an empty stdout, syncs the other files and runs its later parts.
- **R16. `.git/info/exclude`.** After a sync that leaves a section in a project file with the name `CLAUDE.local.md` (state `ok`), and when `<root>/.git` is a folder, the file `<root>/.git/info/exclude` holds one line that is exactly `CLAUDE.local.md`. md sync adds the line at the end (after a `\n` when the file does not end with one), makes the `info` folder and the file when they are missing, and keeps each old byte. It adds nothing in mode `capture`, after a refusal, and for the user file.
- **R17. The `md_sync` log line.** One line for each sync that wrote the file, with `file` (the path), `project` (the prefix, `ALL` for the user file), `lines` (the count of marked lines in the new section), `outside_sha_before` and `outside_sha_after`. `outside_sha_after` is the sha256 (hex) of the outside of the new file. `outside_sha_before` is the sha256 of the outside of the old file; for a file that had no section it is taken with the separator of R9, so the 2 values are equal for each write. The line of a run that writes nothing is open.
- **R18. Each sync sets the row.** A sync that writes, that writes nothing because the bytes are equal, or that refuses sets `synced_at` = now and the state. With state `ok` the `sha256` is that of the whole file. The `sha256` of another state is open. A run in mode `capture` is no sync (LLD 10.4: "It writes nothing in mode `capture`"), so it makes no row and changes no row.
- **R19. Readers.** The start block (LLD 5.2 md-delivered) and the save check (LLD 4.7 unmarked md lines) take the project md file from the `path` of the `md_files` row of the project. With no row they do what they do at commit a24c7e8: the start block treats the project as not md-loaded, and the save check reads `<root>/CLAUDE.md` and `<root>/CLAUDE.local.md`. A row that a released test seeds with the path `<root>/CLAUDE.md` is read at that path, as before. With a row, the save check reads that one path for the project, and no other file of the root.
- **R28. A new `md_files` row (doubt a of the review).** md sync makes a new row only when it has a result for the file: `ok`, `markers_bad`, `write_failed` or `scratch_guard`. It makes no new row for a store file with no active critical entry whose md file is missing or has no marker line, and none when the `AGENTS.md` rule stops the file. A row that exists gets its `synced_at` in each of these runs. Reason: "Each run sets `synced_at`" (LLD 10.4) is about the row of a file that md sync manages. A new row for a project that Plot Armor never wrote would stop the save check (R19) from reading `<root>/CLAUDE.md` there, and later saves of the released f39 tests would lose their `md_duplicate` flag.
- **R29. A text that could break the section (doubt b).** An entry whose text or why holds a character of LLD 4.2 step 1 (for example a line break) or one of the strings `plot-armor:begin`, `plot-armor:end`, `<!--`, `-->` (in any letter case) gets no md line, as an md-unsafe entry: the lines of the other entries are written, the state is `ok`, and the entry stays in section 4 of the start block. Measured at commit a24c7e8: `pa save` cannot store such a text (`internal/cli/save.go:92` runs step 1 on each field, and `save.go:218` refuses a reserved string), and the import cannot (`internal/cli/migraterun.go:622` and `:623` clean the text and the why). The guard stays, because the md file is loaded into each chat and a later writer can have a gap.
- **R30. The other program of a race test (doubt c)** replaces the md file with a rename: it writes the new bytes to a file in another folder of T and renames that file over the md file (`replace()` of the helper). It never uses truncate and write. Reason: md sync then never reads half a file, so the result of S7-M15 and S7-M16 does not depend on a half read.
- **R31. Bytes outside the section (finding F2).** md sync works on bytes. For a file whose outside holds `\r\n` line ends, a byte order mark at its start, a byte 0 or bytes that are not UTF-8, 2 results are correct: md sync writes the section and each outside byte stays, or md sync refuses and the file is not touched (the state is then not `ok`). A build that changes one such byte fails. Open stays only `\r\n` at the end of a marker line or of a line between the markers.

Step 3:

- **R20. The order of the checks of `pa handoff write`.** Usage errors come first (exit 2): a missing `--title` or `--next`, an unknown option, a field outside its size, no session (`no_session`). The sizes count the bytes of the cleaned field (LLD 4.2 step 1). Then the refusals (exit 1): `reserved_text`, `secret:<kind>`. `no_project` (exit 2) can come before or after the refusals: a test of a refusal runs in a chat with a project.
- **R21. The cut.** "Cut to n" is the `cut` function that the start block uses for `name cut to 40`: a text of n bytes or less stays; a longer text becomes its longest start of n − 3 bytes or less that ends at a character end, plus `…` (3 bytes). So the entry text is `cut("{title}: {next}", 300)` and `{name}` of the prompt is `cut(name, 40)`. Reason: one cut for the whole program, and the reader sees that a text was cut.
- **R22. A second write always makes a new revision,** also with equal fields: `rev + 1`, a new `content_hash`, `changed_at` = now, `changed_chain` = the author chain.
- **R23. The output.** A done write prints one JSON object with `status`, `id`, `rev` (a number) and `prompt`; `prompt` is the text of LLD 6.3 with `\n` between the lines and no `\n` at its end. `pa handoff prompt <id>` prints that text and one `\n`. A refused write prints one JSON object with `"status":"refused"` and `"reason"`; other fields are open.
- **R24. `pa show` of a note.** The object of an entry of kind `handoff` with a `handoff_notes` row has 6 more fields: `title`, `done_so_far`, `next_step`, `verify`, `refs`, `state`. The text form prints them as the other fields: `<name>: <value>`, one line each. An entry of another kind has none of these fields. Reason: the names of the columns, and no released test of `pa show` reads a note.
- **R25. `pa handoff list`.** The project is the project context of LLD G.1 (`--project P`, else the primary project of the session, else the registered project of the cwd, else exit 2 `no_project`). It prints one line `- {id} {state} {age} {title}` for each note of that project with state `open`, the newest `changed_at` first. `{age}` is the age form of the section 6 line: `{n}m` under 1 hour, `{n}h` under 24 hours, else `{n}d`, counted from `entries.changed_at`. `{title}` is the stored title, not cut. `--all` also prints the notes with another state. No note gives no output and exit 0. `--json` is open.
- **R26. The log line.** Each done write logs one `handoff_write` line with `id`, `rev` and `project` (the prefix). The line holds no field text (LLD Appendix D).
- **R27. The first write for a project** makes its store file, as a save does (LLD 2.1). The first note of an empty store file has the number 1.

**Points for the owner:** none.

## 4. Clauses of step 1 (S7-A): claim recovery

Set-up of each clause, if the clause does not say other: C is stale (31 s old at the clock of the run) and free (no lock file). "Nothing changes" means: each row of `entries`, `questions`, `conflicts`, `links` and `applied` of each store file, and the `consumed` row, are the same before and after the run.

- **S7-A1. A half-done move into the common file.** The common file holds the new entry `ALL-D<n>` (active), `applied(C)` and the move link (`ALL-D<n>`, `<P>-D<m>`). The store file of P holds the old entry, `active`, with one pending question, and no `applied(C)`. After one recovery run: the old entry has `status` `archived`, `hold` 0, `moved_to` = the new id, `changed_at` = the clock (stored form), the `content_hash` of LLD 2.3 for these values, and the `changed_chain` and `status_source` of the new entry; its other columns are the same. The pending question is `moot` with `answered_at` = the clock. The store file of P holds `applied(C)`. The `consumed` row is `done`. No column of the new entry changes. The binary of today sets `done` and leaves the old entry `active`.
- **S7-A2. A half-done move out of the common file.** The same with the new entry in the store file of P and the old entry in the common file. After the run the common file holds `applied(C)`.
- **S7-A3. A half-done move between 2 projects.** The same with the new entry in the store file of Q and the old entry in the store file of P.
- **S7-A4. A half-done merge.** The common file holds the new entry, `applied(C)` and 2 move links, to an entry of P and to an entry of Q. Case 1: the entry of P is `archived` with `moved_to` and P holds `applied(C)`; the entry of Q is `active`. After the run the entry of Q is `archived` with `moved_to` = the new id, Q holds `applied(C)`, no column of the entry of P changes, and the row is `done`. Case 2: both entries are `active`: both are `archived` with `moved_to` after one run.
- **S7-A5. The state of the old entry.** A `proposed` old entry (with `hold` 0 or 1) becomes `archived` with `moved_to` (R4). An old entry that is `archived` or `rejected` before the run keeps each column (R5). In both cases the row is `done`.
- **S7-A6. A claim that is young or live stays.** With C 29 s old, nothing changes. With C 31 s old and a lock of a live process, nothing changes: the test makes `$PA_HOME/tmp/claims/<C>.lock` (mode 0600, folder mode 0700) and holds `fcntl.flock(f, fcntl.LOCK_EX)` on it during the run. After the test frees the lock, the next run gives the result of S7-A1.
- **S7-A7. A claim that no file applied is released.** No store file holds `applied(C)`. After the run the `consumed` row is gone, the log has one `claim_released` line with `claim` = C, and no entry, question or conflict changes.
- **S7-A8. Only a move link of C counts.** (a) C is applied in one file and has no move link: the row becomes `done` and no entry changes. (b) The file of the new entry also holds a `replaces` row with the source `popup:<text>` and one with the source `move:<D>` of another claim D that has no `consumed` row: the entries that these 2 rows name do not change.
- **S7-A9. Recovery closes no conflict.** The file of the old entry holds 2 open conflicts: one with the old entry as `old_id` and one with the old entry as `new_id`. The store file of a third project holds an open conflict with the old entry as `old_id`. One of them has an `opened_at` after the `ts` of the claim. After the run of S7-A1 each of the 3 conflicts has `status` `open` and `closed_at` NULL, and the old entry is `archived`.
- **S7-A10. `pa save` recovers too.** With the state of S7-A1, one `pa save --kind task --text <text>` of a live chat of P gives the end state of S7-A1.
- **S7-A11. A second run changes nothing.** After the run of S7-A1, S7-A4 and S7-A7, a second run and a third run change nothing, and add no `claim_released` line. Two stale claims of one run (one move, one with no applied row) each get their own result in that run.
- **S7-A12. I21 after recovery.** After the runs of S7-A1 to S7-A4: each entry id is in exactly one store file, and its prefix is the prefix of that file; each `moved_to` that is not NULL names an entry of another store file; no `consumed` row is `claimed` with a `ts` more than 60 s before the clock.

## 5. Clauses of step 2 (S7-M): md sync

Set-up of each clause, if the clause does not say other: `config.mode` is `live`; P is a made-up git repo in T (`project()` of the helper); the critical entries are seeded with `critical()`; the text and the why of a seeded entry have no line break, no backtick, no `@`, and no reserved string of LLD 4.2. "The file is not touched" means: `snapshot()` of the helper gives the same value before and after the run (kind, mode, inode, mtime, link count, bytes), the list of names in its folder is the same, and `$PA_HOME/backups/` has no new file for it.

Writing:

- **S7-M1. A missing file.** After one sync, the project file holds exactly `section(<the md lines in num order>)` and has mode 0644, and the user file holds the section of the common file's critical entries with mode 0644. A line of an entry with an empty why has no ` | why: `. The `md_files` row of each file has `state` `ok`, the `project_id`, `sha256` = the sha256 of the file and `synced_at` = the clock. No other file is new in the root. Entries that are not active, or not critical, get no line. The log has no `nightly_part_skipped` line with `part` `md_sync`. The binary of today writes no file.
- **S7-M2. A file with no marker.** A file B (for example a heading and 2 lines of the owner, with mode 0640) becomes B + the separator of R9 + the section. The mode stays. Also for a B that does not end with `\n`. Also for a B with `\r\n` line ends, for a B that starts with a byte order mark (the bytes `EF BB BF`), for a B with a byte 0 and for a B with bytes that are not UTF-8 (for example `FF FE 80`): the new file is B + the separator + the section, or the file is not touched and the state is not `ok` (R31).
- **S7-M3. A file with a section.** The file is `pre` + an old section + `post`. The old section holds, in any order: the heading, a marked line of each of 2 active critical entries (in the wrong order), an unmarked line of the owner, an empty line, a second unmarked line. After the sync the file is `pre` + the section of R10 + `post`: the 2 md lines in `num` order, then the 3 unmarked lines in their old order. `pre` and `post` are the same bytes, also when `post` has no `\n` at its end. The same holds for a `pre` and a `post` with `\r\n` line ends, for a `pre` that starts with a byte order mark, and for a `pre` and a `post` with a byte 0 or with bytes that are not UTF-8: each byte of `pre` and `post` stays, or the file is not touched and the state is not `ok` (R31). The marker lines and the lines between them end with `\n` in these tests. The mode stays (for example 0600).
- **S7-M4. A hand edit is repaired.** A marked line of an active critical entry with another text is written again from the store. The log has one `md_line_restored` line with `entry_id` = that id.
- **S7-M5. A line with no entry is removed.** A marked line of an entry that is `archived`, of an entry that is active with priority `important`, of an id that is in no store file, and of an id of another store file is not in the new section. A store file with no active critical entry and a file with a section: the section stays with the heading and the unmarked lines only.
- **S7-M6. Nothing to change.** A second sync with no change of the store and of the file does not touch the file, and the `md_files` row has `state` `ok`, the same `sha256` and the new `synced_at`. A store file with no active critical entry and a missing md file: no file is made. The same with an md file that has no marker line: the file is not touched. In these 2 cases no new `md_files` row is made, and a row that the test seeded for the project gets the new `synced_at` (R28).
- **S7-M7. The `md_sync` line.** Each sync of S7-M1 to S7-M4 that wrote a file logs one `md_sync` line for it with `file`, `project`, `lines`, and 2 equal values `outside_sha_before` and `outside_sha_after` = the sha256 of `outside(<the new file>)` (R17).
- **S7-M8. md-unsafe text (R12).** These entries get no md line, and the next start block of a chat in the root has each one in section 4: text `never use @types/node`; text `use @x` + why `b`; text `` keep `@x now`` (a lone backtick before the word); text `` a ` b`` + why `see @x` (the word after a lone backtick); text `@`. These entries get their md line, and are not in section 4: `` see `@types/node` first``; `(@x) is fine`; `"@x" is fine`; `mail a@b.c now`; text `` run `@a`` + why `` b` done`` (the pair closes in the why). The `md_files` state is `ok` in each case.
- **S7-M9. `.git/info/exclude` (R16).** After the first sync that wrote `<root>/CLAUDE.local.md`, the exclude file holds each old byte and the line `CLAUDE.local.md` once; after a second and a third sync it still holds the line once. An exclude file with no `\n` at its end gets the line as a new line. A missing `info` folder is made. A root whose `.git` is a file gets the section, and the file `.git` and each other file of the root are not touched.

Refusals. In each case the file is not touched, no temp file stays, `pa nightly` exits 0 (R15), the other md file of the test is synced, and the next start block of a chat in the root has the critical entries of the refused file in section 4:

- **S7-M10. Damaged markers.** State `markers_bad`, and one `md_markers_bad` log line with `file`: 2 begin markers; an end marker before the begin marker; a begin marker with no end marker; an end marker with no begin marker; a marker line with changed words (`<!-- plot-armor:begin edited -->` in place of the begin marker); an exact pair inside a code fence of 3 backticks; a git conflict line (each of the 3 forms) between the markers.
- **S7-M11. An unsafe file.** State `write_failed`: the path is a link to a file inside T (the file behind the link is not touched too); a file with mode 0444; a folder with mode 0555 that holds the file, and the same folder with no file (the test sets the mode back at its end); a file with 2 hard links; a folder in place of the file; a file of 1,100,000 bytes; a file whose name in the folder has another letter case (`claude.local.md` for the project file, `claude.md` for the user file). The last case is tested only when the file system does not tell letter case apart: the test checks this first and ends with no failure on another file system. A project root that is gone (the test removes the folder after the seed; no start block is tested here): md sync makes no folder and no file, `pa nightly` exits 0, the user file is synced, and a row of the project file, if one is made, has the state `write_failed`.
- **S7-M12. `AGENTS.md`.** No project file exists, and no folder above T holds an `AGENTS.md` or a CLAUDE file (true for the temp folders of the gate machine). With an `AGENTS.md` in the root, with `.claude/AGENTS.md` in the root, or with an `AGENTS.md` in the parent folder of the root (inside T), no project file is made, no file of the root changes, and no new `md_files` row is made for the project (R28). With an `AGENTS.md` and a `CLAUDE.md` in the root, with an `AGENTS.md` in the root and a `.claude/CLAUDE.md` in the parent folder, and with an `AGENTS.md` and a `CLAUDE.local.md` that exists, the sync writes the project file as in S7-M1 or S7-M2. The user file is synced in each case.
- **S7-M13. Mode `capture`.** With `config.mode` `capture` (`MODE = "capture"` of the helper), a sync writes no md file, touches no md file that exists (also one with an old section), makes no `md_files` row, no backup and no exclude line. A row that the test seeded has no change: a run in mode `capture` is no sync (R18).

Backups and other programs:

- **S7-M14. A backup before each change.** Before a sync changes a file that existed, `$PA_HOME/backups/` holds a new file with the name form of R11 and the old bytes, with mode 0600, in a folder with mode 0700. After 31 syncs that each change the project file (the test edits one marked line before each run and moves the clock 60 s), 30 backups of that file remain: the bytes of the first backup are gone and the bytes of the other 30 are there. The 2 backups of the user file from the same test are both there. When the backup cannot be written, because `$PA_HOME/backups` is a file, or is a folder with mode 0500 (the test sets the mode back at its end), the md file is not touched and the state is `write_failed`.
- **S7-M15. One change by another program.** The test starts `pa nightly --no-backup` with `PA_MD_SYNC_PAUSE_MS=4000` for a store that needs one new md line in a project file with a section. The test waits (turns of 50 ms, at most 20 s) for a new backup of that file, and then replaces the file, by a rename (R30), with its bytes plus a line of its own after the section. The run exits 0. The file is the bytes of the other program with the rebuilt section: the added line is there, the new md line is there. State `ok`. No temp file stays. The backups hold the bytes before the run and the bytes of the other program.
- **S7-M16. Changes during both tries.** The same start with `PA_MD_SYNC_PAUSE_MS=3000`. After the first new backup, a thread of the test replaces the file each 200 ms, by a rename and never by truncate and write (R30), with one more line at its end (at most 200 writes, at most 40 s, and it stops when the run ends). The run exits 0. State `write_failed`. The file holds the last bytes that the thread wrote. No temp file stays.
- **S7-M16a. Two runs at one time.** Two `pa nightly --no-backup` runs with `PA_MD_SYNC_PAUSE_MS=1500` and one clock, started at the same time for a store that needs one new md line: both exit 0 in 60 s; the file holds exactly one section with the lines of R10; state `ok`; no temp file stays.

Guards:

- **S7-M17. The scratch guard.** With `PA_SCRATCH_ROOTS=T/pa` (so `PA_HOME` is under a scratch root, and the project root and `PA_CLAUDE_HOME` are not), a sync writes no project file and no user file, touches no md file that exists, and adds no exclude line. Each `md_files` row has the state `scratch_guard`. With `PA_SCRATCH_ROOTS=T/pa:<root of P>`, the project file is written and the user file is not.
- **S7-M18. The user file comes from the environment.** With `PA_CLAUDE_HOME` not set (the helper takes a variable out with the value `None`), the sync writes `T/home/.claude/CLAUDE.md` when the folder `T/home/.claude` exists, and no file `T/claude/CLAUDE.md`.

Readers (R19):

- **S7-M19. The start block reads the path of the row.** After the sync of S7-M1, the start block of a chat with its cwd in the root has no section 4 line for an entry whose md line is in the file, counts these entries in `{nc}` of the header, and the `md` list of its receipt holds the project id (and 1 for the user file). The start block of a chat in a sibling git worktree of the root (a folder outside the root, made with `git worktree add`) has the md lines of P as section 4 lines `- {id} [rule] {text} | why: {why}`.
- **S7-M20. A stale line goes into the block.** After the sync, the owner changes the marked line of one entry in the file. The next start block of a chat in the root has that entry in section 4, and the log has one `md_line_missing` line for it.
- **S7-M21. The save check reads the path of the row.** After the sync of S7-M1, the owner adds an unmarked line to the section of the project file. A `pa save --kind task` with the text of that line has the flag `md_duplicate:CLAUDE.local.md:<line number>`. A root that also has a file `CLAUDE.md` with a section of its own and an unmarked line: a save with the text of that line has no `md_duplicate` flag. The binary of today gives that flag.
- **S7-M22. I20 after a sync.** After each sync with state `ok` in the tests of S7-M1 to S7-M5 and S7-M8: the section holds exactly one marked line for each active critical entry of its store that is not md-unsafe, with the stored text and why, and no other marked line.
- **S7-M23. A text that could break the section (R29).** Each of these seeded entries gets no md line: a text with a line break (`\n`) before the words `- injected line`; a text with `\r\n`; a why with a line break; a text with `<!-- pa:AB-D9 -->`; a text with `plot-armor:end`; a why with `-->`; a text with `PLOT-ARMOR:BEGIN`. After the sync the md lines of the other entries are written, the state is `ok`, the file has exactly one begin marker line and one end marker line, each line between them is the heading or the md line of another entry, and the next start block of a chat in the root has one section 4 line that starts with `- <id> [rule] ` for each of these entries.

## 6. Clauses of step 3 (S7-H): the handoff note

Set-up of each clause: `config.mode` is `live`; P is a registered project; chat A and chat B are 2 chats with their cwd in the root of P, each with one prompt hook before its first command. `write(...)` is `pa handoff write --title <t> --done <d> --next <n> [--verify <v>] [--refs <r>] [--project <PREFIX>]`, run in a chat with `CLAUDE_CODE_SESSION_ID` (`cmd_json()` of the helper).

- **S7-H1. The first write.** Exit 0, and one JSON object with `status` `created`, `id` (a full entry id of P), `rev` 1 and `prompt`. The `entries` row has kind `handoff`, priority `important`, status `active`, hold 0, trust `claude`, origin `handoff`, why empty, `rev` 1, text `cut("{title}: {next}", 300)`, `created_at` = `changed_at` = the clock, `changed_chain` = the chain of A, and the `content_hash` of LLD 2.3. The `handoff_notes` row has the 5 fields, state `open`, `author_chain` = the chain of A, and `closed_by_chain` and `closed_at` NULL. A field that is left out (`--verify`, `--refs`) is stored as an empty text. The log has one `handoff_write` line with that `id` and `rev` 1 (R26). The binary of today exits 2.
- **S7-H2. Cleaning (LLD 4.2 step 1).** A field with a tab, a line break and 2 blanks in a row, and with blanks at its ends, is stored with one blank at each such place and no blank at its ends. The prompt prints the stored text.
- **S7-H3. The cut of the entry text.** A title of 80 bytes and a next step of 300 bytes give an entry text of 300 bytes or less that equals `cut("{title}: {next}", 300)`, also when a character of 2 or more bytes stands at the cut. The `handoff_notes` row holds the full fields.
- **S7-H4. A second write updates the note.** A second write of chat A for P prints `updated`, the same `id` and `rev` 2. The 5 fields and the entry text are the new values. `rev` is 2, the `content_hash` is new, `changed_at` is the new clock, the status is `active`. P has one `handoff_notes` row. A third write with equal fields prints `rev` 3 (R22).
- **S7-H5. One open note for each chain and project.** A write of chat B makes a second note with a new id (`created`, `rev` 1). A write of chat A with `--project <prefix of Q>` makes a note in the store file of Q with an id of Q, and the note of A in P stays; this also holds when Q has no store file before (R27). After the test sets the note of A in P to state `done` and its entry to `archived` (seeded: no command of this work closes a note), the next write of A for P prints `created` with a new id.
- **S7-H6. Usage errors (exit 2, no row, no log line of a write).** A title of 81 bytes; an empty title; an empty `--next`; a `--next` of 301 bytes; a `--done` of 601 bytes; a `--verify` of 301 bytes; a `--refs` of 301 bytes; no `--title`; no `--next`. With no `CLAUDE_CODE_SESSION_ID`: exit 2 and stderr holds `no_session`. In a chat whose chain has no project (the cwd is a folder that is no git repo and has 2 child git repos), with no `--project`: exit 2 and stderr holds `no_project`. With `--project` of a prefix that is not registered: exit 2 and stderr holds `no_project`. A title of 80 bytes, a `--next` of 300 bytes, a `--done` of 600 bytes and of 0 bytes are accepted.
- **S7-H7. Reserved text and secrets.** A write with a reserved string of LLD 4.2 in one field (for example `[Plot Armor]` in the title, `plot-armor:begin` in the done text, `<!--` in the refs, `[q:` in the next step, in any letter case) exits 1 with `status` `refused` and `reason` `reserved_text`. For each kind of `fake_keys()` and each of the fields `--done`, `--next`, `--verify`, `--refs` (and the title for the kind `aws`, whose text has under 80 bytes), a write with the key text in that field exits 1 with `status` `refused` and `reason` `secret:<kind>`. After each refusal: no `entries` row and no `handoff_notes` row is new, a note that existed has no change, and no file under `PA_HOME` holds the bytes of the key (`home_bytes()`).
- **S7-H8. The prompt.** `pa handoff prompt <id>` exits 0 and prints exactly the lines of LLD 6.3 for the stored fields, each line with `\n`: the lines `Done so far:`, `Check with:` and `Refs:` are left out when their field is empty. Its stdout without the last `\n` equals the `prompt` field of the write (R23). `{name}` is `cut(<projects.name>, 40)`: a project whose name has 45 bytes shows 37 bytes and `…`. With all 5 fields at their full size the prompt has 1,900 bytes or less. An id that no store file holds exits 2.
- **S7-H9. The list (R25).** `pa handoff list` in a chat of P, and `pa handoff list --project <prefix of P>` with no session, print one line `- {id} open {age} {title}` for each open note of P, the newest first, and no note of Q. The age is `0m` at once, `59m`, `1h`, `23h`, `1d` and `8d` at these ages. With no open note the output is empty and the exit code is 0. With `--all`, a note that the test set to `done` or `withdrawn` has its line with that state; with no `--all` it has no line.
- **S7-H10. `pa show` (R24).** `pa show <id> --json` of a note holds `title`, `done_so_far`, `next_step`, `verify`, `refs` and `state` with the stored values, and the entry fields as before. `pa show <id>` prints one line `<name>: <value>` for each of them. `pa show --json` of an entry of kind `task` has none of the 6 fields.
- **S7-H11. I6 in the log.** After the writes of S7-H1 and S7-H4, no line of `events.jsonl` holds the title, the done text, the next step, the verify text or the refs text (the test uses texts of 20 bytes or more that are in no id).
- **S7-H12. Another chat gets the note once.** Chat B has a start block before the write of A. After the write, the next prompt hook of B prints a per-message block whose last line is the section 6 line of the note: `- {id} [handoff by Claude, not owner-confirmed] from chat {chain8} ({age}): {title}. Next: {next_step}. Check: {verify}. Refs: {refs}. When done: pa handoff done {id}`, with ` Check: …` and ` Refs: …` left out for an empty field, and with the cuts of LLD 5.2 section 6: `cut(title, 60)`, `cut(next_step, 140)`, `cut(verify, 50)`, `cut(refs, 50)`. The next prompt hook of B prints nothing. After the second write of A (`rev` 2), the next prompt hook of B prints the line once more with the new fields. No prompt hook of A prints the note.
- **S7-H13. A new chat.** The start block of a chat C of P, started after the write, has the line of S7-H12 under `Open handoff notes:`. The start block of chat A (the author) has no such section. With the clock 6 days and 23 hours later, the start block of a new chat of P still has the full line (LLD 6.4: only a note older than 7 days is counted and not shown). With the clock 8 days later, the start block of a new chat D of P has `Open handoff notes:` with the one line `- 1 more handoff notes (pa handoff list)`.
- **S7-H14. A note of another project.** A note that A wrote with `--project <prefix of Q>` is in no block of a chat whose only project is P, and is in the start block of a new chat with its cwd in the root of Q.

## 7. Clauses for the builder (S7-K)

- **S7-K1. Files.** Step 1 writes `internal/store/recover.go` and the new test file `internal/store/s7base_recover_test.go`. Step 2 writes the new files `internal/mdsync/section.go`, `internal/mdsync/file.go`, `internal/cli/mdsync.go`, the files `internal/cli/nightly.go`, `internal/cli/startsections.go`, `internal/cli/candidates.go`, and the new test files `internal/mdsync/s7base_section_test.go` and `internal/cli/s7base_mdsync_test.go`. Step 3 writes the new file `internal/cli/handoff.go`, the files `internal/cli/show.go` and `internal/cli/cli.go`, and the new test file `internal/cli/s7base_handoff_test.go`.
- **S7-K2. One Go test for each ref id.** For each id in the `refs` of the step, the builder writes one real Go test whose name starts with `Test<ID>_` and the word of the step, with `.` written as `_`: `Test<ID>_Move…` in step 1 (`TestSEC2_1_Move…`, `TestI21_Move…`), `Test<ID>_Md…` in step 2 (`TestSEC10_4_Md…`, `TestC24_Md…`), `Test<ID>_Handoff…` in step 3 (`TestSEC6_2_Handoff…`, `TestV4_Handoff…`), in a test file of S7-K1. The test checks a rule of that LLD section, invariant or probe result on the code of the step; a test that only passes, or that skips, does not count. The word of the step keeps the names apart: step 2 and step 3 both have `SEC4.2`, `SEC5.2` and `I6`. The gate of a step runs these tests by name (`go test -v -run '^Test(<ids>)_<word>'` on `./internal/store` in step 1, on `./internal/mdsync ./internal/cli` in step 2, on `./internal/cli` in step 3) and demands a `--- PASS` line for each id of the step. The ids: step 1 `SEC2.1`, `I21`; step 2 `SEC10.4`, `SEC4.2`, `SEC15.2`, `I6`, `I20`, `C24`, `SEC5.2`, `SEC3.2` (the md-unsafe test) and `SEC4.7` (the save check); step 3 `SEC6.1`, `SEC6.2`, `SEC6.3`, `SEC4.2`, `SEC4.7`, `SEC3.1`, `SEC5.2`, `SEC5.4`, `I6`, `SEC6.4` (the age limit of 7 days), `SEC4.3` (`no_session`), `SEC4.1` (the exit codes and the target rule of a write) and `V4` (the secret scan).
- **S7-K3. Size limits (lizard).** Each function has a complexity of 15 or less, 60 lines or less and 5 parameters or less.
- **S7-K4. Released tests.** No released test changes. `tests/pa/contract/test_s3_nightly.py` demands 8 or more `nightly_part_skipped` lines: step 2 takes `md_sync` out of the list, and 8 parts remain. `pa doctor` keeps its check `md_files` with the status `skipped`. If a released test of the gate fails because `pa nightly` now writes an md file in mode `live`, the builder does not change the test and does not weaken md sync: the builder stops and reports the name of the test.
- **S7-K5. The pure part.** The package `internal/mdsync` holds the text part of md sync (to find the markers, to build the md line with the md-unsafe test of R12, to rebuild the section) and the file part (the refusals, the backup, the temp file and the rename). It does not depend on `internal/store` or `internal/cli`, also not through another package, so a later work can call it from an answer. The gate checks the `Deps` list of `go list`. Measured at commit a24c7e8: `internal/owner` depends on `internal/store`, so `internal/mdsync` cannot import `internal/owner`; it has its own test for the strings of R29.
- **S7-K6. Only `pa nightly` runs md sync** in this work. The nightly order is that of LLD G.1: recovery first, md sync after the parts before it.
- **S7-K7. One process for each md file.** md sync takes a lock file in `$PA_HOME/tmp/` for the md file. A second process waits or leaves the file to the first; S7-M16a accepts both.
- **S7-K8. No write outside the section, the backup folder and the exclude file.** md sync keeps no extended attribute of the md file (section 8). It makes the temp file in the folder of the md file and removes it after each failure.
- **S7-K9. Recovery.** The archive edge of a move does not use `store.Retire` as it is: that function closes each open conflict and makes a proposed entry `rejected`. Recovery reads no `command` and no `target` of the `consumed` row. The lock order of LLD 2.1 holds: the common file first, then one project file, never 2 project files at once.
- **S7-K10. The handoff write** runs no duplicate check (V5), no contradiction check (V6), makes no question and no conflict record, and asks for no owner quote. It runs claim recovery and the spool replay before its own work, as `pa save` does. `pa handoff done` and `--withdraw` are a later work.
- **S7-K11. Tests of the builder.** A made-up secret in a Go test is joined from pieces. A test of a race on a SQLite file or on an md file has a cap of its writes and a timeout. A Go test writes only in `t.TempDir()` and sets `HOME`, `PA_HOME` and `PA_CLAUDE_HOME` to folders in it.

## 8. Written limits

These cases stay as they are in this work. No test states them (H9):

- md sync keeps no extended attribute of an md file: the new file has none of the attributes of the old file.
- Another program can change the md file between the sha256 check and the rename. md sync cannot make this window 0. The backup holds the bytes that md sync read.
- A chat in a sibling git worktree does not load `CLAUDE.local.md` of the main repo (probe C24). It gets the critical entries in section 4 of the start block. Its subagents do not get them from a file.
- The fixed start text (LLD Appendix E) says "in the Plot Armor section of its CLAUDE.md". This work does not change it.
- The move of S7-A1 to S7-A4 and the critical entries of step 2 are seeded states: no command of this work can make them.
- A note has no `entries_fts` row on this base.
- No command of this work closes a note.

## 9. Open cases and what a command cannot prove

Open (no test; the author writes a `QUESTION:` line if a case needs one of them):

1. A claim of exactly 30 s (R7). A move link whose old entry has a prefix of no project, or of a project with no store file.
2. The log lines of a recovered archive edge, but `claim_released` (a `move` or `status` line belongs to the work that builds the move).
3. `projects.md_file` that is not NULL (R8), and a change of the md file name of a project.
4. `\r\n` at the end of a marker line or of a line between the markers (R31). A marker line with blanks at its ends. An edited heading line. A seeded entry text with a secret, or with a reserved string that R29 does not name.
5. A run under the scratch guard for a store file with no critical entry. The `sha256` of a row whose state is not `ok` (R18). A log line for `write_failed` and for `scratch_guard`.
6. A file of exactly 1,048,576 bytes. A code fence with 4 or more backticks, or inside a list.
7. A run of `pa nightly` with `PA_HOME` outside the scratch roots (no test can run there).
8. `pa handoff write` with no `--done` option; with a session id that has no `sessions` row, or whose last hook is over 24 hours old; with a reserved string and a secret in one call; the other fields of a refused output.
9. `pa handoff prompt` and `pa handoff list` with a short id, for an entry of another kind, and with `--json`. The prompt of a closed note.
10. `pa handoff done`, `--withdraw`, and each text that they print.

Not provable by a command:

- "No byte outside the section ever changes." The tests prove it for the files of the clauses, by a compare of all bytes.
- I6 for the md sections. No command of this work can store a secret in an entry, so a test cannot bring a secret to the md line builder through the program. The tests prove I6 for the handoff fields (S7-H7, S7-H11). Proposed change for a later work: the nightly gate 2 checker scans each md section.
- Probe C24. It needs a paid run of Claude Code. The tests prove the 3 rules that came from it: the file name `CLAUDE.local.md`, the md-unsafe test and the `AGENTS.md` rule.
- "Only the working model writes a note" (LLD 6.1). The program cannot see who runs the command.
- The lizard limits of S7-K3 are checked at the final check of the work, not in the gate of a step.

## 10. The gate of each step

The hidden command of step N does these things in this order. A failure of one stops the command.

1. It builds `pa` (file name `pa`) in a temp folder and runs `go vet ./...`.
2. Steps 2 and 3: it checks that `internal/mdsync` does not depend on `internal/store` or `internal/cli`, direct or through another package (S7-K5).
3. It runs the hidden tests of step N (`run_s7base.py N`).
4. It runs the Go tests of the ref ids of the step by name and demands a `--- PASS` line for each id (S7-K2).
5. It runs 3 lanes at the same time. Each lane has its own temp `HOME`, `PA_HOME` and `PA_CLAUDE_HOME`. The real `GOPATH`, `GOMODCACHE` and `GOCACHE` are kept. `PA_NO_LAUNCHD=1`, `PA_NO_SPAWN=1` and `ZENKAI_NO_OPEN=1` are set for the whole command. Lane 1 is `go test -p 1 ./internal/...`. Lane 2 runs the hidden tests of the earlier steps and released suites. Lane 3 runs released suites.

The gate runs only the released suites that use the changed code. The full released suite runs at the final check of the work.

| Step | Released suites of the gate (runner and step numbers) | Why these |
|---|---|---|
| 1 | `contract` 3, 5, 7; `s2` 1; `f6` 1; `f15` 1; `f39` 1 | They run claim recovery: the nightly run, the claim lock, `pa save`, and the answers that write 2 store files or retire an entry. |
| 2 | `contract` 3, 4, 5; `f4`; `s3` 1, 2, 4, 5; `s2` 1 to 7; `f7` 1; `f6` 1; `f15` 1; `f39` 1; `s4` 4, 5; `install_fixes` 3, 5; `notes` 1, 2; `f19` 1; `s5` 1, 2; `s5w2` 2, 6; `f41` 2; `f9` 1; `s6a` 1 | Each one runs `pa nightly`, or reads an md file or the `md_files` table (section 4 of the start block, the md flags of a save, the doctor check that stays `skipped`). Many of them use mode `live`, in which the nightly run now writes md files. |
| 3 | `contract` 1, 2, 3, 4; `f7` 1; `s2` 1 to 6; `f15` 1; `f6` 3; `f10` 2; `s6a` 6; `notes` 2; `s4` 2; `install_fixes` 5 | They run `pa show`, the command table of `cli.go` (the usage text, the project context), and the handoff lines of the start block and of the per-message block. |

The visible command of step N builds `pa`, runs `go vet ./...`, the Go tests of the packages of the step, and the example tests of the steps 1 to N.

# Part 2. Extract of the LLD and of ADR-0018, word for word

From `docs/design/lld.md` and `docs/adr/0018-levels-md-file-and-handoff-rules.md` at commit a24c7e8. The headings of this part are not LLD text. One comment line in the DDL of part B says which tables are left out.

## LLD 0, the test seams

- **Test seams** (every `pa` process reads them): `PA_HOME` (state folder, default `~/.local/state/plot-armor`), `PA_NOW` (RFC 3339; replaces the clock, but only when `PA_HOME` is under a scratch root (B.5); otherwise it is ignored and logged `pa_now_ignored`), `PA_TZ`, `PA_CLAUDE_HOME` (default `~/.claude`; holds `projects/`, `settings.json`, `commands/`), `PA_CLAUDE_BIN` (default `claude` on PATH; a stub in tests), `PA_EMBED_URL` (default `http://localhost:11434`), `PA_EMBED_MODEL` (default `bge-m3`), `PA_NO_LAUNCHD=1` (install and uninstall skip launchd), `PA_NO_SPAWN=1` (no detached `pa job run`; tests run jobs with `pa job run --drain`), `PA_SCRATCH_ROOTS` (colon list; replaces the B.5 scratch roots, honoured only when `PA_HOME` is under a B.5 root).

## LLD 2.1 Store rules

- **Files** (owner decision Q1). One project file `stores/<project_key>.db` per project, created at the first write for that project, and one common file `stores/common.db`. Every file holds the entry tables (2.3 part A) for one project; the common file holds the entries of pseudo-project 1 (prefix `ALL`) and also the machine-wide tables (2.3 part B). Each entry is a row of exactly one file; no entry belongs to two projects.
- WAL mode, `synchronous=NORMAL`, `foreign_keys=ON`. `busy_timeout`: hooks per 1.2; CLI and jobs 10,000 ms.
- One-writer rule (per file): each write is one `BEGIN IMMEDIATE` transaction of at most 50 ms of work; no model call, network call or transcript read inside it. Exempt: migration (batches of 50 entries), the nightly backup (SQLite online backup API), the `compact_marks` insert of one PreCompact (≤ 5,000 rows, one transaction) and a chain merge (9.7 rule 4).
- **Lock order.** A process that holds two write locks takes the common file first, then one project file. It never holds two project files at once.
- **Cross-file write.** WAL gives no atomic commit across files. A write that changes two files (an owner command or answer whose `consumed` row is in the common file and whose edge is in a project file; a level move, 10.3) runs in three steps: (1) **claim**: one common-file transaction inserts the `consumed` row with `state = 'claimed'` and a new ULID `claim` (the primary key refuses a second use: `quote_used`); (2) **apply**: one transaction in each target file, target of a move first, each one also inserting `applied(claim)`; the target transaction of a move or a merge also inserts one `links` row (the new id, the id to archive, `replaces`, source `move:<claim>`) for each entry that the write archives; (3) **finish**: `state = 'done'`. A refusal in step 2 deletes the claim, so nothing is consumed. **Recovery** (every write process before its own work, and `pa nightly`): for a `claimed` row older than 30 s, if every target file holds `applied(claim)` → `done`; if the first target holds it and a later one does not → apply the rest: archive, with `moved_to`, each entry that a `links` row with source `move:<claim>` names and that is still active or proposed (only the archive edge of a move can remain, and it has no checks; it makes the pending question of that entry `moot` and closes no conflict; it does this also when a conflict on that entry was made after the claim: recovery wins over the `answer_needed` test of 4.10, which runs only at claim time, and the conflict stays open and follows `moved_to`) → `done`; if no target holds it → delete the row (log `claim_released`).
- **Spool.** Hooks write only the common file. A hook that times out on the write lock writes all records of that run to one file `spool/<ulid>.json`: a JSON array `[{"type":"owner_input|receipt|key_moment|guard_block|session|compact_marks","payload":{…}}, …]`, and still prints its output. A process that gets the common-file write lock first replays spool files, oldest ULID first: a hook at most 5 files, any other `pa` process up to 200. Each replayed file is deleted after commit. A prompt hook reads the spooled receipts of its own chain before it picks items, so it never prints an item twice in one cycle (I11). Replay is idempotent (natural keys: `owner_inputs.source_id`, `receipts.id`, `guard_blocks.tool_use_id`, `key_moments.tool_use_id`, `sessions.sid`, `compact_marks(uuid, sid)`), so the replay order of files with equal time does not matter. The ±5 s text-hash dedup of 4.3 also applies at replay. A receipt replay also replays its deliveries and sets `chains.cycle = max(chains.cycle, receipt.cycle)`.
- Mode 0600 on create, checked at each open, fixed and logged (`mode_fixed`) if wrong.
- **Schema version** in each file's `PRAGMA user_version`; `pa` refuses to write when any file has a newer version (exit 3). **Upgrade, all files or none:** copy every store file to `backups/upgrade-<ts>/`; upgrade the files one by one, each in one transaction that also sets its `user_version`; if one fails, restore every file already upgraded from its copy, log `schema_upgrade_failed`, exit 3. A process that finds files with mixed versions writes nothing, runs this restore and logs it. The nightly backup also loops over every file into one set `backups/<ts>/`.
- Readers open the files they need (common, primary, linked) read-only, one after the other; no snapshot across files is promised.

## LLD 2.2 Ids

- Entry id `<PREFIX>-D<n>`. PREFIX is the prefix of the entry's file: `ALL` for the common file (reserved), else the project's prefix (2 to 6 chars, `[A-Z][A-Z0-9]*`, unique). `n` is numbered per file, never reused; new = `max(n) + 1`. Imported entries keep their 0.25 number. Every stored or delivered reference to an entry uses the full id, so a reference to another file always carries its prefix.
- **An id never changes.** A move to another file (10.3) creates a new entry, with a new id, in the target file; the old row is archived with `moved_to` = the new id.
- Short form `D<n>` or `<n>` resolves in the file of the chain's primary project. If that file has no such number, exit 2 `unknown_id` with the full ids that have it in the common file and in the linked projects.
- Conflict id `C<n>` (numbered per file; a reference from another file is `<PREFIX>-C<n>`); job, receipt, pane action, question, claim, spool file: ULID, monotonic (within one millisecond the random part is incremented), so ULID order is creation order inside one process, also under a fixed `PA_NOW`.
- Question tag: 8 random lower-case hex chars, unique over all files (the creator checks every file and draws again on a collision). It binds answers to the question (4.11).
- Receipt marker: `PA-R` + 8 random lower-case hex chars, new for each receipt.
- An archived id with a `replaces` successor or a `moved_to` value resolves to the newest active successor in `show` and in delivered references (`LH-D120 -> LH-D131`), at most 10 hops; a loop is logged as an error.
- **Text never changes.** Entry `text` and `why` are fixed at save time. A change is a new entry with a `replaces` link (through `pa save --replaces`). Two exceptions, updated in place by their writer: guard lines (8.2) and handoff notes (6.2). `priority`, `status` and `hold` change only through section 3 edges.

## LLD 2.3 DDL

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
  reasons TEXT NOT NULL,                 -- JSON array of 4.10 reasons; a link or linked_full question holds 2 words: the reason and 'project:<id>'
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
-- (this extract leaves out the tables jobs, cap_days, key_moments, guard_blocks and pane_actions)
CREATE TABLE md_files (path TEXT PRIMARY KEY, project_id INTEGER NOT NULL, sha256 TEXT, synced_at TEXT,
  state TEXT NOT NULL CHECK (state IN ('ok','markers_bad','write_failed','scratch_guard')));   -- 10.4
```

## LLD 3.2 Always-ask rule (pop-up only)

An entry never becomes active as critical or in the common file, and an active entry never becomes critical or moves into the common file, without a strict pop-up answer (4.11) on that edge. This holds for every origin and every surface: `pa save`, `pa set`, `pa confirm` and `pa restore` return `asked` with the strict question and change nothing else; the pane refuses (`popup_needed`, 11.2). In the live store typed text never applies a strict option; only the harness opt-in (4.3) accepts it, in a scratch store. Imported entries become critical or common only through the review (12.4). `set --priority critical` is refused `not_allowed` for kind handoff and trust code (guard lines). An entry is md-unsafe when its md line (10.4) has a word (a run of characters with no white space) that starts with `@` outside a closed pair of backticks: Claude Code reads such a word as a file import. The test runs on the built line, not on text and why alone, because a backtick in the text can pair with a backtick in the why. `(@x` and `"@x"` are not refused, because they are not imported. A lone backtick does not protect: a word that starts with a lone backtick and then `@` is refused too. The test runs when a question is made: an md-unsafe entry gets no critical option, so the owner never gets an option that cannot work. A command that asks for critical (`save --priority critical`, `set --priority critical`) is refused `md_unsafe_text`; the refusal says: reword it, or put the path in backticks. A question of the distiller or of `pa nightly` offers only the other options and says why. An answer on a question made before this rule is refused `md_unsafe_text`. The md line builder (10.4) has the same test: such an entry gets no md line, is delivered in start block section 4, and is counted by `pa doctor`.

## LLD 4.1 `pa save`

```
pa save --kind rule|decision|task|dead_end --text "<1-300 bytes, general wording>"
        --why "<0-300>"                (1-300 for rule and decision)
        --quote "<8-300>"              (required for rule and decision)
        [--priority critical|important|normal] [--scope project|all] [--project <PREFIX>]
        [--replaces <id>] [--depends-on <id>]… (≤ 5) [--labels a,b] (≤ 5, each [a-z0-9-]{1,24})
        [--source claude|tool]         (dead_end without a quote: whose finding it is; default claude)
```

The session must be live (4.3). The target file follows 4.7. Output: one JSON object (G.2). Exit 0 for `proposed`, `duplicate` and `conflict`; exit 1 for `refused`; exit 2 for a usage error (a missing or bad argument, a limit or enum of this box, an unknown id, `--scope all` with `--project` or with a kind other than rule or decision, `no_project`).

## LLD 4.3, session trust

**Session trust.** `pa save`, `pa answer` and every session-bound command (G.1) take the session from env `CLAUDE_CODE_SESSION_ID` (missing → exit 2 `no_session`; C19). The session must be live: a `sessions` row with `last_hook_at` at most 24 hours old (1.2 rule 5); else exit 1 `session_not_live`. No command creates a session row; only hooks and the scan do. The quote must be in that chain's owner words. The model can set the env var and so borrow another live chat's owner words; known limit (11.5).

## LLD 4.4, the verifier row V4

| # | Check | Result |
|---|---|---|
| V4 | Secret scan (B.1) on text, why, quote, labels | `refused`, `secret:<kind>` |

## LLD 4.2 Cleaning (every stored free-text field)

Applies to entry `text`, `why`, `labels`, the quote, handoff fields, guard `reason`, `shape`, `alternative`, question text, and `owner_inputs.words`:
1. Replace each char U+0000 to U+001F, U+007F, U+2028, U+2029 with one space; collapse runs of spaces; trim.
2. Reserved strings (case-insensitive substring after step 1): `[plot armor]`, `pa-r` followed by 8 hex chars, `critical (always follow)`, `all projects (common`, `index (open one`, `open handoff notes`, `waiting for the owner`, `how to use plot armor`, `plot-armor:begin`, `plot-armor:end`, `<system-reminder`, `</system-reminder`, `[q:`, `<!--`, `-->`. In a model-written field (save, handoff, question parts taken from entries) a hit refuses the write: `reason: reserved_text`. In a code-written field from tool output (guard fields) each hit is replaced with `[x]`. In owner words each hit except `[q:` is replaced with `[x]` (a typed tag stays readable for 4.11).
3. Secret masking (B.1) for stored transcript-derived text; for `pa save` and handoff fields a secret refuses the write (V4).

## LLD 4.7 Target file, candidate set and the duplicate check (V5)

- **Target file** of a save (the one rule; also used by `handoff write` without `--scope`): `--scope all` → the common file; else `--project <PREFIX>` → that project's file (any registered project, also one outside the chain's scope set: a decision about project B made in a chat of project A goes into B's file, and B's chats see it at their next message, 5.4); else the file of the chain's primary project; a chain with no primary project → exit 2 `no_project`. The priority then sets the level (10.3).
- **Candidate set** for V5 and V6. Project target T: T's file + the common file. Common target: V5 over the common file + every project file; V6 over the common file + the file of the chain's primary project. For the text check: the unmarked lines of the user Plot Armor section, and of T's section for a project target.
- **Duplicate (V5):** a candidate of the same kind whose `norm` text is equal after removing every char that is not a letter, digit or space, or whose token Jaccard ≥ 0.80. Compared with every status. If several match, precedence: active, then proposed, then rejected within 30 days, then archived; ties newest. A verified owner quote attached to an `imported_unverified` match is added as a source and clears the marker.
- **Across levels.** A project save that duplicates a common-file entry → `duplicate` of that entry (it already holds everywhere). A common save whose only duplicates are active entries of project files is not a duplicate: it continues to its `all` question (3.2), which lists those ids (`Also replaces:`); the strict answer archives them with `moved_to` = the new id (a merge, 10.3).
- **Meaning part** (owner decision on store meaning search). The 5 candidates (active or proposed, same kind) with the highest cosine against the save's vector are merged with the 5 best word candidates (Jaccard order) by RRF (9.5). The V5 rule above still decides `duplicate`. If the top merged candidate is not a V5 duplicate and its cosine is ≥ 0.90, the save gets the flag `near_duplicate:<id>`. Without a vector (Ollama down) only the word part runs. S1-e calibrates 0.90.
- **Unmarked md lines** (the weaker text check, owner decision Q1): a line inside a Plot Armor section with no valid `<!-- pa:{id} -->` marker (the owner wrote it) is compared as text. A V5 match gives the flag `md_duplicate:<file>:<line>`, a V6 hit the flag `md_conflict:<file>:<line>`. These flags hold the entry (flag question); they never refuse and never open a conflict record.
- **Level sweep** (nightly): pairs of active V5 duplicates in different files are logged `level_duplicate`; `pa doctor` reports the count. Nothing changes.

## LLD 5.1 Limits

| Block | Hook | Hard limit of the whole additionalContext |
|---|---|---|
| Start block | SessionStart | ≤ 9,899 bytes |
| Per-message block | UserPromptSubmit | ≤ 2,000 bytes |

Evidence: probe P3 (9,900 chars inline; 10,100 spill to a 2 KB preview). The limit is per hook command (C11). The start block is one hook command and is never split.

Layout of both blocks: sections are joined by one blank line, lines inside a section by `\n`, no final newline; an empty section is left out with its heading.

## LLD 5.2 Start block

**Who gets blocks.** A start block (any source) and a per-message block are built only for a main-chat event of a session with `interactive = 1` (4.3), for the scope set of its chain. A session with 0 gets nothing (`hook` result `not_interactive`): headless runs, agent runs and blind testers stay blind (HLD section 7) and get entries only through a brief (`pa brief`). The harness opt-in of 4.3 is the only exception. In capture mode (15.2) no block is printed (result `empty`). If the value is NULL at SessionStart, or the hook cannot get the lock while the project, chain or session row does not exist yet, the hook prints nothing (result `deferred`); the first `hook prompt` of that session that finds `interactive = 1` prints the start block in place of the per-message block (receipt hook `start`, source `deferred`; probe P3 shows the same 9,899-byte limit for UserPromptSubmit).

Sections in order:

| # | Section | Exact format | Max bytes and cut rule |
|---|---|---|---|
| 1 | Header | `[Plot Armor] {name} ({PREFIX}) · {nc} critical · {na} active · {np} proposed · {marker}`; name cut to 40. `nc` = active critical entries of the scope set (md-delivered ones included); `na` = other active entries; `np` = proposed entries (hold 0 and 1) | 200 |
| 2 | Standing instructions | Appendix E text | 1,831 (fixed text) |
| 3 | Waiting for the owner | only if a visible pending question exists (4.10; oldest first). Non-strict: `Waiting for the owner ({k}). Ask now, as one question: "{text}" Options: {labels joined by " / "}. Then run: pa answer {qid} --choice "<option>" --quote "<owner's answer>"`. Strict: `Waiting for the owner ({k}). Run pa ask {qid}, pass its output unchanged to AskUserQuestion, then run: pa answer {qid} --choice "<option>" --quote "<owner's answer>"`. Both + ` ({k-1} more after this one)` if k > 1 | 1,000 (non-strict full form ≤ 957: question text ≤ 700; strict form ≤ 250); short form: `Waiting for the owner ({k}): pa list --questions` |
| 4 | Critical | `Critical (always follow):` then `- {id} [{kind}] {text} \| why: {why}` for each active critical entry of the scope set that is not md-delivered (below): the primary project's first, then the common file's, then each linked project's (last linked first) | 26 (heading) + `CRIT_BLOCK_MAX` 5,200 (lines); cut rule below |
| 5 | All projects | `All projects (common file):` then `- {id} [{kind}] {text}` + marks for every active non-critical entry of the common file, newest first | 28 + `COMMON_MAX` 1,500 (3.3); never cut |
| 6 | Open handoff notes | `Open handoff notes:` then up to 3 newest open notes of the primary project not authored by this chain and at most 7 days old: `- {id} [handoff by Claude, not owner-confirmed] from chat {chain8} ({age}): {title≤60}. Next: {next_step≤140}. Check: {verify≤50}. Refs: {refs≤50}. When done: pa handoff done {id}`; more → `- {k} more handoff notes (pa handoff list)` | 3 × 480; if over: the oldest note → the count line; short form: `- {k} open handoff notes (pa handoff list)` |
| 7 | Index | `Index (open one: pa show <id>):` then line groups (below) | rest |

**md-delivered** (owner decision Q1: critical entries live in CLAUDE.md sections, 10.4). For a session, a project P is md-loaded when the session `cwd` is inside P's root and P's md file has state `ok`; the user section is md-loaded when `$PA_CLAUDE_HOME/CLAUDE.md` has state `ok`. The hook reads each md-loaded section (one file read each). An active critical entry is md-delivered when its file is md-loaded and the section holds its line with the current text (10.4); else it goes into section 4 (log `md_line_missing` when the file is md-loaded). So linked projects, chats in another worktree or a parent folder, and broken sections get the critical entries in full in the block (owner decision Q6). `receipts.md` lists the md-loaded project ids (1 = the user section).

Index groups, in order. Each line is `- {id} [{kind}] {text≤100}` + marks. Groups 1 to 3 hold non-critical entries of the primary project with status active or proposed hold 0; kind handoff never shows here.
1. important entries of kinds rule, decision, dead_end (score order);
2. normal entries of those kinds (score order);
3. tasks, newest first;
4. per linked project (role linked), last linked first: its active and proposed hold-0 non-critical entries as one-line index lines (score order; owner decision Q6).

**One place per entry**, in this order: section 4, section 5, section 6, group 4, group 1, group 2, group 3.

Marks, in this order: ` (proposed)` for proposed; ` [said by Claude]` for trust claude; ` [from tool output]` for trust tool or code; ` [imported, not reviewed]` for an imported entry that the owner has not acted on: `origin = 'migration'`, `imported_unverified = 1`, and `status_source` NULL or starting with `import:`. The mark ends with the first owner edge of the entry (3.1; each writes an owner source id into `status_source`) or with a verified owner quote (4.7, which sets `imported_unverified = 0`). One gap is known: a save by the model or by the distiller with nearly the same text and any verified owner quote also counts as such a repeat, also when the quote is about another matter (ADR-0014). No other act of the model, of a job or of `pa nightly` ends the mark of a delivered entry. A moved copy (origin `move`, 10.3) has no mark, because a move is owner input only (3.1). The mark is not part of `content_hash`. Section 4 lines carry no mark. Proposed entries never show their why.
Never in the block: archived, rejected, proposed hold 1, md-delivered entries (CLAUDE.md delivers them; probe P1), entries outside the scope set.

Score (groups 1, 2 and 4): `3 × overlap + 2 × inbound + max(0, 30 − age_days) / 10`; overlap = distinct content tokens (Appendix A) of the entry text found in the last 5 owner inputs of the chain (0 for a new chain); inbound = active entries with a `depends_on` link to it; age_days = whole days since `changed_at`. Ties: higher `num` first.

**Section 4 cut rule.** If the section 4 lines would pass `CRIT_BLOCK_MAX`, the linked projects' critical lines, last linked first, become `- {PREFIX}: {c} critical entries not shown (pa list --project {PREFIX} --priority critical)`; each cut project gets a `linked_full` question for this chain (once per project per 7 days) and logs `linked_critical_cut`. If it is still over (the primary and the user sections are both broken), the common file's lines become `- ALL: {c} critical entries not shown (pa list --project ALL --priority critical)` and `block_over` is logged. Primary-project lines are never cut: they are at most `PROJECT_MD_MAX` (a section 4 line is never longer than its md line).

Adaptive steps (each runs only while the block is over 9,899 bytes):

| Step | Action |
|---|---|
| 1 | All sections in full. |
| 2 | Group 2 → `- {k} normal entries not listed (pa list --priority normal)`. |
| 3 | Group 3 → `- {k} open tasks (pa list --kind task)`. Group 1 → `- {k} more important entries (pa recall "<words>" or pa list --priority important)`; then group 1 lines are added back in score order while the block stays ≤ 9,899 (this refill runs again after each later step). If at least one important line stays out, create a `demote` question for the primary project (once per project per 7 days). |
| 4 | Section 6 → its short form; then section 3 → its short form. |
| 5 | Group 4, last linked project first: the project's lines → `- {PREFIX}: {k} entries not shown (pa list --project {PREFIX})`; each cut project gets a `linked_full` question for this chain (once per project per 7 days) and logs `linked_index_cut`. |
| 6 | Group 4 → one line `- linked projects: {PREFIX} {n}, {PREFIX} {n}, … (pa list --project <PREFIX>)`, cut to 200 bytes; n = entries not shown. |

**Bound.** After step 6 the block is at most 200 (header) + 1,831 (section 2) + 120 (section 3 short) + 5,226 (section 4) + 1,528 (section 5) + 80 (section 6 short) + 32 (index heading) + 3 × 120 (count lines) + 200 (step 6 line) + 40 (separators) = 9,617 bytes, for any number of linked projects. So sections 4 and 5 are never cut by the steps (I19). If a block is still over 9,899 (a bug), the hook prints sections 1, 2, 4 and 5 only and logs `block_over`. While a cut stays, the count line stays in each block; the pending or answered `demote` or `linked_full` question is the owner's notice for those 7 days. Soft trigger of the `demote` question without any cut, checked by the SessionStart hook when it builds the block (same 7-day limit): more than 10 active critical entries in a project.

Chat with no project (started in a parent folder, 10.1): header `[Plot Armor] not linked to a project · {marker}`, then sections 2, 3, 4 (common-file and linked lines), 5, and index group 4.

Each start block: `chains.cycle + 1`; one receipt with that cycle (cycle start = the hook event time, also for a spooled receipt; `step` = the last step run); one `deliveries` row per item shown. Forms: `full` = a section 4 or 5 line or a section 6 note; `question` = the section 3 question; `line` = an index line. Count lines and the section 3 short form write no row.

## LLD 5.4 Per-message block

`hook prompt` first stores the owner input, then builds, in order:
1. Handoff reminder, if the prompt does not hold the fixed first line of a handoff prompt (`Continue the work from Plot Armor handoff `, 6.3) and `has_word(prompt, "do handoff")` or `has_word(prompt, "plot armor handoff")` or the prompt starts with `/pa handoff`: `Owner asked for a handoff: run pa handoff write … now, then reply with the text that pa handoff prompt <id> prints.`
2. The oldest visible pending question (4.10), not yet delivered in this cycle, in the 5.2 section 3 format (form `question`).
3. Changes from other chats: entries of the scope set's files with `changed_chain` ≠ this chain, `changed_at` after this cycle's start receipt, and status active or proposed hold 0 (pane, distiller and code changes count as other chats for every chain). In this order: critical, then important lines `- {id} [{kind}, {priority}] {text} | why: {why}` (no why for proposed; + marks; form `full`); one line `- {k} normal entries added by other chats: {id}, {id}, … (pa show <id>)` (form `line` per id); entries archived or rejected this cycle that were delivered: `- {id} {archived|rejected}` + ` (replaced by {new})` when replaced (form `notice`); new or revised open handoff notes of the primary project not authored by this chain, in the 5.2 section 6 format (form `full`); each pane action of this cycle on such an entry: `- pane: {action} {id} {value} (undo in the pane)` (form `notice`). A new critical line shows here even when its file is md-loaded, because the running chat loaded CLAUDE.md before the change.
Header: `[Plot Armor] changes from other chats · {marker}`.

Rules: cap 2,000 bytes; lines are cut from the end of the order above, and the cut lines are counted in `- {k} more changes (pa changes)` (space for this line is reserved first). An item already in `deliveries` for (chain, cycle, item, content_hash) is not shown. Nothing left → no output.

## LLD 6 Handoff note

**6.1 Triggers**

The working model decides the next chat needs its state (instruction 5), or the owner types "do handoff", "plot armor handoff" or `/pa handoff` (5.4 item 1 makes this path deterministic). Only the working model writes a note.

**6.2 `pa handoff write --title "<1-80>" --done "<0-600>" --next "<1-300>" [--verify "<0-300>"] [--refs "<0-300>"] [--project <PREFIX>]`**

- Project: the 4.7 target rule without `--scope` (`--project`, else the chain's primary project; no project → exit 2 `no_project`).
- One open `handoff_notes` row per (project, `author_chain`). If one is open, it is updated in place: `rev + 1`, new hash (so other chats see it once more).
- Entry: kind handoff, priority important, status active, trust claude, origin handoff; text = `{title}: {next}` cut to 300.
- Cleaning (4.2) and secret scan on every field: reserved text or a secret → `refused` (exit 1).
- Output: `{"status":"created|updated","id","rev","prompt"}`.

**6.3 Paste-ready prompt (`pa handoff prompt <id>` and the `prompt` field)**

Exactly these lines, a line left out when its field is empty; `{name}` cut to 40; ≤ 1,900 bytes (the fields allow at most 1,580 plus fixed text):

```
Continue the work from Plot Armor handoff {id} (project {name}).
Goal: {title}
Done so far: {done_so_far}
Next step: {next_step}
Check with: {verify}
Refs: {refs}
First run: pa show {id}
When you finish the next step, run: pa handoff done {id}
```

On demand the model replies with this text in one code block.

**6.4 Delivery and closing**

- Delivery: other chats of the project at their next message (5.4); a new chat in its start block (5.2 section 6). A note older than 7 days is only counted.
- `pa handoff done <id> [--evidence "<≤200>"] [--quote "<owner words>"]`: from a chain other than the author → state done (`closed_by_chain`, `closed_at` set), entry archived. From the author chain → allowed only with an owner quote that passes the command-quote rule (11.1; action phrase `done`) (the owner closes it there); else `refused` `author_cannot_close`. `--withdraw` from the author chain → state withdrawn, entry archived; from another chain → `refused` `not_author`. `done` or `--withdraw` on a note that is not open → `refused` `not_open`; on an entry of another kind → `refused` `not_handoff`. After a close, a write by the same chain and project makes a new note. Pane `handoff_done` = owner close. Never closed by code or time.

## LLD 10.1 Project detection and prefix

- Root: `git -C <cwd> rev-parse --path-format=absolute --git-common-dir` (timeout 2 s). If the output ends in `/.git`, root = the output without `/.git` (all worktrees of a repo share it). Otherwise (bare repo, submodule) root = `git rev-parse --show-toplevel`. If git fails, root = `cwd`.
- Parent folder: `cwd` not in a git repo and at least 2 direct child folders are git repos (example `~/CodeBase`) → the chain starts with no project.
- Prefix of a new project: the upper-case first letters of the name parts split on `-`, `_`, `.`, space, letters only (`lossless-handoff` → `LH`, `capsule-corp` → `CC`). If shorter than 2, the first 3 letters of the name; if the name has only 1 letter, that letter + `X` (`p` → `PX`). If the name has no letter, `PRJ`. A base longer than 4 letters is cut to 4. If taken (or `ALL`), append 2, 3, … 99 (total length ≤ 6). The prefix never changes once an entry exists (migration lets the owner choose first).

## LLD 10.3 Levels and moves

| Level | File | Priority | Delivered by | Cap (3.3) |
|---|---|---|---|---|
| all projects, critical | common | critical | the Plot Armor section of `$PA_CLAUDE_HOME/CLAUDE.md` (10.4) | `USER_MD_MAX` 2,000 |
| all projects | common | important, normal | start block section 5 of every interactive main chat | `COMMON_MAX` 1,500 |
| one project, critical | project | critical | the Plot Armor section of the project's md file (10.4); start block section 4 where it is not md-delivered | `PROJECT_MD_MAX` 5,200 |
| one project | project | important, normal | start block index of the project's chats; index lines in chats that link the project | adaptive steps (5.2) |

- No entry is at two levels: V5 checks the other levels on every save (4.7). The common file holds only rules and decisions (`--scope all` with another kind → exit 2).
- **Moves.** `pa set <id> --scope all` asks the `all` question (strict, 3.2); its answer moves the entry. `pa set <id> --scope project` moves a common-file entry into the file of the chain's primary project; `pa set <id> --project <PREFIX>` moves a project entry to another project (a wrong destination). A move writes a new entry in the target file (next number; same kind, text, why, priority, status, hold, trust, labels, `imported_unverified`, `created_at`; sources copied; origin `move`) and archives the old row with `moved_to` = the new id, by the 2.1 cross-file write, after the cap check (3.3), the 4.6 restore test and a V5 test of the target file (a duplicate there → refused `duplicate:<id>`). The `entry_vecs` row is copied and the `entries_fts` row of the new entry is written in the same transaction, as at a save (4.4). The moved copy of an imported entry has no `[imported, not reviewed]` mark (5.2); this holds only while each move is an owner answer. Links are not copied: a link to the old id resolves through `moved_to` (2.2). References to the old id resolve through `moved_to` (2.2). A pending question of the old entry becomes `moot`; the new entry gets a new question if a reason remains (4.10). A `set` move of an active critical entry is refused `demote_first`: the owner demotes it, moves it, and makes it critical again at the new level (strict).
- **Merge** = a move into the common file whose strict answer also archives the project duplicates listed in its question (`Also replaces`, 4.7) with `moved_to` = the new id.

## LLD 10.4 CLAUDE.md sections

- **Files.** User section: `$PA_CLAUDE_HOME/CLAUDE.md` (the common file's critical entries). Project section: `<root>/{md_file}` from `projects.md_file`. While it is NULL: `CLAUDE.local.md`, for a repo with and without a git remote. No `md_target` question is made before the review stage; when it is made, its option `CLAUDE.md` is strict (4.11). Reason: a section in a tracked `CLAUDE.md` is public after the next push of a public repo, and while it is not committed it blocks `git pull --rebase`. The md file of a project (5.2 md-delivered) is the path of its `md_files` row; with no row it is `projects.md_file`, else `CLAUDE.md`. md sync does not make a missing project file when an `AGENTS.md` or `.claude/AGENTS.md` is at the root or above it and no `CLAUDE.md`, `.claude/CLAUDE.md` or `CLAUDE.local.md` is at the root or above it (the user file does not count), because the new file would stop Claude Code from reading `AGENTS.md`: the critical entries stay in start block section 4 and `pa doctor` says so. md sync adds the line `CLAUDE.local.md` to `<root>/.git/info/exclude` when that line is not there and `<root>/.git` is a folder; when `.git` is a file (submodule, separate git folder) it writes nothing there. `pa doctor` warns when `git check-ignore` finds no rule for a `CLAUDE.local.md` with a section. A pending `critical` question whose text names another file than the target is not applied by `Save as critical`: it becomes `moot`, a new question names the target, and the result is `asked`; its other options apply as before. A project keeps the file path of its `md_files` row; when the name changes, md sync first removes the section from the old file (4.12). Probe C24 checks that Claude Code loads `CLAUDE.local.md`.
- **Section format** (exact; ` | why: {why}` is left out when why is empty; lines in `num` order):

```
<!-- plot-armor:begin generated by Plot Armor; change entries with pa, not here -->
## Plot Armor critical rules (always follow)
- {text} | why: {why} <!-- pa:{id} -->
<!-- plot-armor:end -->
```

- **md sync** runs after the commit of every change to a file's active critical set (activation, priority change, archive, reject, move, `md_target` answer), in `pa nightly`, and in each write command that runs claim recovery (2.1) for a store file with an entry whose `changed_at` ≥ the `synced_at` of its `md_files` row. Each run sets `synced_at`, also a run that writes nothing and a run that refuses. It writes nothing in mode `capture` (15.2). It writes nothing and makes no backup when the new bytes equal the old bytes, and it makes no file and no section for a store file with no active critical entry and no section. It refuses with state `write_failed` when the path is a link, has no write bit for its owner, has 2 or more hard links, is not a regular file, is over 1 MB, or has another letter case in its folder than the target name. One `pa` process at a time runs it for a file (a lock file in `$PA_HOME/tmp/`). Steps: (1) read the file; if it is absent, create it with the section only (mode 0644); (2) find exactly one begin marker and one end marker after it; each line that holds `plot-armor:begin` or `plot-armor:end` counts as a marker; if there are none, append the section at the end after one blank line; if the pair is broken, a marker line is not byte-exact, a marker is inside a code fence, or a git conflict line (`<<<<<<<`, `=======`, `>>>>>>>`) is inside the section, write nothing, set state `markers_bad`, log `md_markers_bad` (`pa doctor` fails); (3) back up the file to `backups/claude-md-<project_key>-<file name>-<ts>.md` (mode 0600 in a folder with mode 0700; 30 kept per md file path); (4) rebuild the lines between the markers: the heading, the marked lines from the store, then the unmarked lines that were there (the owner's own text, in their old order); (5) write a temp file in the same folder and rename it over the file, keeping its mode; if the sha256 of the file just before the rename is not that of the bytes of step 1, retry once, else set state `write_failed`; no temp file stays after a failure. Plot Armor never changes a byte outside its section. State `ok` and the `sha256` go to `md_files`.
- A marked line whose text differs from the store (a hand edit) is rewritten from the store at the next sync and logged `md_line_restored`.
- **Scratch guard.** When `PA_HOME` is under a scratch root and the target file is not, md sync writes nothing (state `scratch_guard`). So tests and the Stage 2 harness never touch the live CLAUDE.md files.
- **Reach.** Claude Code loads these files into every session whose cwd is inside the folder (the user file into every session), again after compaction (probe P1), and into general-purpose subagents and headless runs. A blind tester gets them too unless its runner leaves the files out (17, item 4). This is the owner's choice for critical entries.
- A section in a tracked `CLAUDE.md` is a change to the repo: it shows in `git status` and goes into the next commit.

## LLD 13, the invariants I6, I19, I20, I21

| # | Invariant | Scope |
|---|---|---|
| I6 | No secret stored: the B.1 scan over every text column of 2.3 and 2.4, views, plan files, logs and the Plot Armor md sections finds nothing (masks are not hits). | all |
| I19 | Every start block holds, in full (form `full`), every active critical entry of the scope set whose project id is not in `receipts.md` or that has an `md_line_missing` event for that receipt; exempt: lines cut by the 5.2 section 4 rule with a `linked_critical_cut` or `block_over` event for that receipt. | receipts, entries, events |
| I20 | After each md sync and at each nightly run, every Plot Armor section with state `ok` holds exactly one marked line per active critical entry of its file, with the current text and why, and no other marked line; the sha256 of the file outside the section is the same before and after each sync (`md_sync` event). | md files, md_files, entries, events |
| I21 | Each entry id is in exactly one store file, with that file's prefix; every `moved_to` names an existing entry of another file; no `consumed` row is `claimed` for more than 60 s at the nightly run. | store files |

## LLD 15.2 Install, review, switch (one order)

The steps run in this order; each refuses to start before the one above is done (`wrong_stage`; `pa migrate status` and `config.mode` show the stage).

1. `pa migrate plan` (12.2; read-only, $0). The owner confirms the ledger list.
2. `pa migrate run` (12.5): backup, import into the project files. 0.25 stays live. The owner runs this step in a terminal outside a chat; in a chat the program refuses it (11.5 layer 4). The guard hook (11.5 layer 3) denies it too, but only after step 3 installs the hooks.
3. `pa install --capture` (`config.mode = "capture"`):
   1. `pa doctor` preflight (G.1).
   2. Back up `settings.json` to `$PA_HOME/backups/settings-<ts>.json`.
   3. Add the hooks of 1.2 (exact command `<abs path>/pa hook <event>`), `commands/pa.md`, launchd `com.plotarmor.nightly` at 03:30 (skipped with `PA_NO_LAUNCHD=1`). In capture mode the hooks record sessions, chains and owner inputs and run the PreToolUse guard, but print no block, queue no distill job and write no md section; the 0.25 hooks stay.
   4. `pa doctor` again; print the settings diff and a per-chat restart list with reasons and idle times (never restarts chats; whether running sessions pick up hooks: UNVERIFIED, C10). Never adds a nudge hook.
4. Review (12.4 step 1) in an interactive chat: pop-ups need the capture hooks.
5. `pa install --switch` (`config.mode = "live"`): refused `unreviewed_rules` unless the 12.4 switch condition holds, and refused `op_not_confirmed` without a `Proceed` answer to its `operation` question (15.3). Then: import the 0.25 delta (ledger lines added or changed since step 2, mapped by 12.3; a new active rule of an active project makes the switch stop again at step 4); record and remove the 0.25 entries whose command contains `postcompact-inject.py`, `precompact-handoff.py` or `recall.py session-end` (their files stay); set the status line (11.3); run md sync for every file with critical entries; print the diff and the restart list again.
6. Fable pass and the rest of the review (12.4 steps 2 and 3): after the switch, at the owner's pace.

## LLD Appendix B.5

B.5 Scratch sessions: scratch roots = `/tmp`, `/private/tmp`, `/var/folders`, `/private/var/folders`, `$TMPDIR` (real paths). A session is scratch if its `cwd` or its project root is under a root, or the basename matches `^(lhbench|lhoo)-[0-9]{8}T[0-9]{6}-|^handoff-canary-`. If `PA_HOME` itself is under a scratch root (tests), nothing is skipped.

## LLD Appendix D. Log format (`events.jsonl`)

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
| `capture_both`, `distill_drop` | `entry_id` or `window` |
| `distill_skip` | `sid`, `window`, `why` (`bad_answer`, `no_answer`) |
| `distill_retry` | `job_id`, `sid`, `n`, `not_before` |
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

## LLD Appendix G.1 Subcommands

Common: write commands print one JSON object with `status` (Terms); read commands print text, or JSON with `--json`. Exit 0 = done, 1 = `refused` (JSON `reason`), 2 = usage error, unknown id, `no_session` or `no_project`, 3 = store busy after retries or schema version problem (2.1), 4 = internal error. Every write logs its event (Appendix D). Session-bound commands (marked S) need a live session (4.3: `no_session` exit 2, `session_not_live` exit 1).

**Project context** of a command that is not given an entry id with a prefix: `--project P` if given; else the primary project of the chain of `CLAUDE_CODE_SESSION_ID` when that session is known; else the registered project whose root holds the cwd (10.1); else exit 2 `no_project`. The same rule resolves short ids (2.2) and serves `recall`, `open`, `brief`, `list`, `show`, `changes` and `pane --json` (which shows that project and the common file). A full id never needs a context.

| Command | Arguments | Output (JSON fields or text) | Refusals (exit 1 `reason`) / edges |
| `save` (S) | 4.1 | G.2 | 4.4; `md_unsafe_text` (3.2) |
| `show <id>` | `--json` | entry fields, file, sources (quote, kind, verified), links, conflicts, handoff fields; follows `replaces` and `moved_to` | exit 2 unknown id |
| `list` | `--project P --kind k --priority p --status s --labels l --questions --limit N` (default 50) | index lines (5.2 format) or JSON array of rows (11.2 row); `--questions`: visible pending questions, one per line `{qid} {tag} {text}` | – |
| `handoff write` (S) / `prompt <id>` / `done <id>` (S) / `list` | 6.2 / – / 6.4 / `--all` | 6.2 JSON / 6.3 text / `status`, `id`, `state` / lines `- {id} {state} {age} {title}` | `secret:<kind>`, `reserved_text`, `author_cannot_close`, `not_author`, `not_open`, `not_handoff` |
| `nightly` | `--no-backup` | log only; steps in order: claim recovery (2.1), spool replay, `chain_repair` queue and drain (9.7 rule 4), question normalisation (4.10), missed SessionEnd distill jobs (7.2), index catch-up and missing entry vectors (`embed_entries`), deferred distiller questions (4.8), backup of every store file, delivery check (5.6), md sync of every file (10.4), level sweep (4.7), view refresh (12.6), purges (`owner_inputs.words` older than 30 days set to '', `compact_marks` older than 30 days), gate 2 checker if configured | – |
| `doctor` | `--json` | checks: binary version, `claude --version` ≥ 2.1.326, schema versions and modes of every store file, the exact hook entries, spool backlog, Ollama, pane availability, distiller flag isolation (C16), md file states, `origin` presence (4.3), `owner_input_skipped` counts of 7 days, `level_duplicate` count | exit 1 if any check fails |

## ADR-0018

**ADR-0018: Rules for critical entries, moves, project links and handoff notes**

Status: proposed | Date: 2026-12-29

**Context**
Stage S7 builds the levels of an entry, the Plot Armor section in a CLAUDE file, the project link question and the handoff note. A check of the design against the code and against Claude Code (probe C24) found places where the design was silent or wrong:

1. A move or a merge writes two or three store files. After a crash between them, recovery could not know which entries still had to be archived.
2. The design put the critical rules of a repo with no git remote into `CLAUDE.md`, a file that git tracks. The section would go public with a later push, and an uncommitted section blocks `git pull --rebase`.
3. Claude Code imports a file for a word that starts with `@` in a CLAUDE file. A critical rule such as "never use @types/node" would load a file into each chat.
4. A handoff prompt that the owner pastes looks like the owner's own typed words.
5. A link question shows no entry text, so the check "the owner saw the text" had nothing to compare.

**Drivers**
- A rule must not be active at two levels, and none may get lost, also after a crash.
- Nothing private goes into a tracked file without a clear choice of the owner.
- Text from the store must not make Claude Code load a file.
- Pasted text is not the owner's word.

**Options**
- **O1. All rules, `CLAUDE.local.md` for each project.** Closes each gap. The `@` rule also refuses harmless words, and the owner gets more refusals.
- **O2. O1 without the 3 strict rules (`@` words, pasted prompt, whole question).** Fewer refusals. A stored text can load a file, a pasted prompt can count as the owner's words, and a link can be answered after only a part of the question was shown.
- **O3. Keep the design.** No work. The 5 gaps stay.

**Outcome**
O1. The owner chose `CLAUDE.local.md` and the write rules on 2026-12-25, and this change on 2026-12-29. The text is in LLD 1.2, 2.1, 2.3, 3.2, 3.3, 4.3, 4.10 to 4.12, 5.4, 6.4, 10.2 to 10.4, 11.1 and the appendices.

The strongest argument against: the `@` rule refuses harmless words such as `@ts-ignore` until they are in backticks, and a sibling worktree does not load `CLAUDE.local.md`. There the start block delivers the critical rules, but subagents do not get them from a file.

Known limits until S8: a full critical level has only one way out, a `Use new` answer. The gap of ADR-0014 (the import mark) stays open.

**Confirmation**
- Hidden tests of each S7 step for each rule and each refusal.
- Probe C24 (2026-12-25, Claude Code 2.1.354): `CLAUDE.local.md` is loaded at chat start and read again after a compaction.

# Part 3. Code

The test author copies 3 files into the hidden folder as they are: `run_s7base.py` (3.1), `pa_harness.py` (3.2) and `s7base_helper.py` (3.3). The 3 example tests (3.4 to 3.6) show the form of a hidden test; the hidden tests of a clause that an example covers can start from it. A hidden test file starts with the lines of the examples that put the folder of the file on `sys.path`.

## 3.1 The hidden runner `run_s7base.py`

```python
#!/usr/bin/env python3
"""Hidden runner of the work s7-base. Usage: run_s7base.py <step> [<step> ...].

The test files of step N are test_b<N>_*.py in the folder of this file. The runner prints one line
`PASS: <name>` or `FAIL: <name>` for each test and no assertion text. A step fails when it has no
test, when a test fails or is skipped, and when a clause of the step has no test: the name of a test
starts with test_s7<clause>_ (test_s7a1_, test_s7m16a_, test_s7h14_)."""
import glob
import importlib
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))

# The clauses of each step (contract Part 1, sections 4 to 6). Each one needs a test.
CLAUSES = {
    "1": ["a%d" % n for n in range(1, 13)],
    "2": ["m%d" % n for n in range(1, 24)] + ["m16a"],
    "3": ["h%d" % n for n in range(1, 15)],
}
NAME = re.compile(r"^test_s7([amh][0-9]+a?)_")


def tests_of(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            for test in tests_of(item):
                yield test
        else:
            yield item


def run_file(path, seen):
    """Runs the tests of one file. Returns (number of tests run, all passed)."""
    name = os.path.basename(path)[:-3]
    try:
        module = importlib.import_module(name)
    except Exception:
        print("FAIL: %s" % name, flush=True)
        return 0, False
    ran, ok = 0, True
    for test in tests_of(unittest.TestLoader().loadTestsFromModule(module)):
        result = unittest.TestResult()
        test.run(result)
        ran += 1
        passed = result.wasSuccessful() and not result.skipped
        ok = ok and passed
        short = test.id().split(".")[-1]
        seen.update(NAME.findall(short))
        print("%s: %s" % ("PASS" if passed else "FAIL", short), flush=True)
    return ran, ok


def run_step(step):
    """Returns (number of tests run, all passed and each clause of the step has a test)."""
    ran, ok, seen = 0, True, set()
    for path in sorted(glob.glob(os.path.join(glob.escape(HERE), "test_b%s_*.py" % step))):
        n, passed = run_file(path, seen)
        ran, ok = ran + n, ok and passed
    for clause in CLAUSES.get(step, []):
        if clause not in seen:
            print("FAIL: no_test_of_S7-%s%s" % (clause[0].upper(), clause[1:]), flush=True)
            ok = False
    return ran, ok


def main(argv):
    sys.dont_write_bytecode = True
    sys.path.insert(0, HERE)
    all_ok = True
    for step in argv or ["1", "2", "3"]:
        ran, ok = run_step(step)
        all_ok = all_ok and ok and ran > 0       # a step with no test fails
    return 0 if all_ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
```

## 3.2 `pa_harness.py` (the released base helper, with no change)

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

## 3.3 `s7base_helper.py`

```python
"""Shared helper of the tests of the work s7-base (.zenkai/s7-base/contract.md, Part 3).

It adds to PaCase of pa_harness.py: the full environment of rule H1, a clock, chats with their hooks,
seeded store rows (entries, a half-done move, a question, a conflict) and readers for md files.

Rules: Python 3 standard library only. The binary is the file that env PA_BIN names; its file name is
`pa`. Each `pa` run gets an explicit environment in which HOME, PA_HOME and PA_CLAUDE_HOME are inside
the temp folder T of the test, and PA_SCRATCH_ROOTS is T or a list of folders inside T. So the scratch
guard of LLD 10.4 refuses each md target outside T. Each key is made up and joined from pieces.
"""
import datetime
import hashlib
import json
import os
import re
import stat
import subprocess
import uuid

from pa_harness import NOW, PaCase, project_key

BEGIN = "<!-- plot-armor:begin generated by Plot Armor; change entries with pa, not here -->"
HEADING = "## Plot Armor critical rules (always follow)"
END = "<!-- plot-armor:end -->"
ID = re.compile(r"^[A-Z][A-Z0-9]{1,5}-D[0-9]+$")

# A program with the name of the model CLI, first on PATH. No test may reach it.
TRAP = """#!/bin/sh
echo called >> "$(dirname "$0")/called"
exit 1
"""

UPPER = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
MIXED = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"


def run_of(alphabet, n, shift=0):
    return "".join(alphabet[(i * 7 + shift) % len(alphabet)] for i in range(n))


def fake_keys():
    """kind -> (a text with one made-up secret of that LLD B.1 kind, the part that must never be stored)."""
    pw = "S3cr" + "etpw1x"
    whole = {
        "aws": "AK" + "IA" + run_of(UPPER, 16, 3),
        "github": "gh" + "p_" + run_of(MIXED, 24, 5),
        "slack": "xo" + "xb-" + run_of(MIXED, 14, 1),
        "anthropic": "sk-" + "ant-" + run_of(MIXED, 20, 2),
        "openai": "sk-" + run_of(MIXED, 20, 4),
        "google": "AI" + "za" + run_of(MIXED, 35, 6),
        "stripe": "sk_" + "live_" + run_of(MIXED, 18, 7),
        "gitlab": "gl" + "pat-" + run_of(MIXED, 22, 8),
        "huggingface": "hf" + "_" + run_of(MIXED, 32, 9),
    }
    keys = {kind: ("the key " + key + " is old", key) for kind, key in whole.items()}
    keys["url"] = ("see https://user:" + pw + "@host.example for it", pw)
    keys["cli"] = ("it ran curl -" + "u bob:" + pw + " http://h", pw)
    keys["secret"] = ("the password is " + pw + " for now", pw)
    return keys


def stamp(t):
    """The stored form of a time (LLD: every stored and logged time)."""
    return t.strftime("%Y-%m-%dT%H:%M:%S.000Z")


def row_hash(row):
    """entries.content_hash (LLD 2.3) of an entries row: sha256(kind|text|why|priority|status|hold|rev)."""
    joined = "%s|%s|%s|%s|%s|%d|%d" % tuple(row[k] for k in ("kind", "text", "why", "priority", "status", "hold", "rev"))
    return hashlib.sha256(joined.encode("utf-8")).hexdigest()


def content_hash(kind, text, why, priority, status):
    """entries.content_hash of an entry with hold 0 and rev 1."""
    return row_hash({"kind": kind, "text": text, "why": why, "priority": priority, "status": status, "hold": 0, "rev": 1})


def cut(text, limit):
    """The cut of the program: `limit` bytes or less, at a character end, with the mark … when cut."""
    data = text.encode("utf-8")
    if len(data) <= limit:
        return text
    return data[:limit - 3].decode("utf-8", "ignore") + "\u2026"


def claim_id(n):
    """A made-up claim: 26 characters of the ULID alphabet."""
    return "01HZX" + "%021d" % n


def md_line(entry_id, text, why=""):
    """The marked line of an entry (LLD 10.4)."""
    return "- " + text + (" | why: " + why if why else "") + " <!-- pa:" + entry_id + " -->"


def section(*lines):
    """The bytes of a Plot Armor section with these lines after the heading."""
    return ("\n".join((BEGIN, HEADING) + lines + (END,)) + "\n").encode("utf-8")


def outside(data):
    """The bytes of an md file without its section: all before the begin marker line and all after the
    end marker line. data must hold exactly one section."""
    start = data.index(BEGIN.encode())
    end = data.index(END.encode(), start) + len(END)
    end += 1 if data[end:end + 1] == b"\n" else 0
    return data[:start] + data[end:]


def block_section(block, heading):
    """The lines after `heading` of a start block or per-message block, up to the next blank line."""
    for part in block.split("\n\n"):
        lines = part.split("\n")
        if lines[0] == heading:
            return lines[1:]
    return []


def snapshot(path):
    """What must stay the same when md sync writes nothing: kind, mode, inode, mtime, link count, bytes."""
    info = os.lstat(path)
    data = None
    if stat.S_ISREG(info.st_mode):
        with open(path, "rb") as f:
            data = f.read()
    elif stat.S_ISLNK(info.st_mode):
        data = os.readlink(path)
    return (stat.S_IFMT(info.st_mode), stat.S_IMODE(info.st_mode), info.st_ino, info.st_mtime_ns,
            info.st_nlink, data)


class S7Case(PaCase):
    """PaCase with config.mode MODE, a trap for the model CLI, a clock and the rows of this work."""

    MODE = "live"

    def setUp(self):
        super().setUp()
        if os.path.basename(self.bin) != "pa":
            self.fail("the file name of PA_BIN is not pa")
        self.trap = os.path.join(self.t, "trap")
        os.makedirs(self.trap)
        self.write(os.path.join(self.trap, "claude"), TRAP, 0o755)
        os.makedirs(self.home, mode=0o700)
        self.write(os.path.join(self.home, "config.json"), json.dumps({"mode": self.MODE}), 0o600)
        self.clock = datetime.datetime.strptime(NOW, "%Y-%m-%dT%H:%M:%SZ")
        self.scratch_roots = self.t
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)      # makes the common file

    def tearDown(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap, "called")), "a test reached the model CLI")

    # ---- running the binary ---------------------------------------------------
    def env(self, now=None, **extra):
        e = super().env(now or self.now())
        e.update(PA_NO_LAUNCHD="1", PA_TZ="UTC", PA_SCRATCH_ROOTS=self.scratch_roots,
                 PATH=self.trap + os.pathsep + e["PATH"])
        e.update(extra)
        e = {k: v for k, v in e.items() if v is not None}                 # None takes a variable out
        for name in ("HOME", "PA_HOME", "PA_CLAUDE_HOME"):
            if name in e:
                self.assert_inside(e[name])
        return e

    def assert_inside(self, path):
        """Fails when path is not inside the temp folder of this test."""
        real = os.path.realpath(path)
        self.assertTrue(real == self.t or real.startswith(self.t + os.sep), "outside the temp folder: " + path)

    def now(self):
        return self.clock.strftime("%Y-%m-%dT%H:%M:%SZ")

    def tick(self, seconds=10):
        self.clock += datetime.timedelta(seconds=seconds)

    def ago(self, seconds):
        """The stored form of the time `seconds` before the clock."""
        return stamp(self.clock - datetime.timedelta(seconds=seconds))

    def pa(self, *args, now=None, **extra):
        """Run pa at the clock. Returns (exit code, stdout, stderr). Options: cwd, stdin, variables."""
        return super().pa(*args, now=now or self.now(), **extra)

    def spawn(self, *args, **extra):
        """Start pa and do not wait. The caller waits with a timeout and stops it by its own handle."""
        return subprocess.Popen([self.bin] + list(args), cwd=self.work, env=self.env(**extra),
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE)

    def nightly(self, **extra):
        code, out, _ = self.pa("nightly", "--no-backup", **extra)
        self.assertEqual((code, out), (0, ""))

    def write(self, path, data, mode=None):
        self.assert_inside(path)
        with open(path, "wb") as f:
            f.write(data if isinstance(data, bytes) else data.encode("utf-8"))
        if mode is not None:
            os.chmod(path, mode)

    def replace(self, path, data):
        """Replace a file as another program does: a new file in another folder of T, then a rename."""
        self.assert_inside(path)
        other = os.path.join(self.t, "other-" + uuid.uuid4().hex)
        self.write(other, data)
        os.replace(other, path)

    def read(self, path):
        with open(path, "rb") as f:
            return f.read()

    # ---- chats ------------------------------------------------------------------
    def chat(self, cwd):
        """A new interactive chat with its transcript file (LLD J.1) and one typed record."""
        self.tick()
        chat = {"sid": str(uuid.uuid4()), "cwd": cwd, "n": 0}
        chat["transcript"] = self.transcript(chat["sid"], [self.record(chat, "hello there")],
                                             slug=re.sub(r"[^A-Za-z0-9]", "-", cwd))
        return chat

    def record(self, chat, text):
        chat["n"] += 1
        chat["prompt_id"] = "p%d-%s" % (chat["n"], chat["sid"][:8])
        return self.typed_record(chat["sid"], chat["cwd"], text, chat["prompt_id"],
                                 uuid="u%d-%s" % (chat["n"], chat["sid"][:8]), ts=self.ago(1))

    def hook(self, chat, event, **fields):
        """Run one hook of the chat. Returns the printed block, or "" when the hook prints nothing."""
        data = {"session_id": chat["sid"], "transcript_path": chat["transcript"], "cwd": chat["cwd"]}
        data.update(fields)
        code, out, _ = self.pa("hook", event, cwd=chat["cwd"], stdin=json.dumps(data),
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        return json.loads(out)["hookSpecificOutput"]["additionalContext"] if out.strip() else ""

    def start(self, chat):
        """The SessionStart hook. Returns the start block."""
        self.tick()
        return self.hook(chat, "session-start", hook_event_name="SessionStart", source="startup")

    def say(self, chat, text):
        """The owner types a message: the transcript record, then the prompt hook. Returns the block."""
        self.tick()
        self.transcript(chat["sid"], [self.record(chat, text)], slug=os.path.basename(os.path.dirname(chat["transcript"])))
        return self.hook(chat, "prompt", hook_event_name="UserPromptSubmit", prompt=text,
                         prompt_id=chat["prompt_id"])

    def cmd(self, chat, *args, **extra):
        """Run a pa command of the model in the chat. Returns (exit code, stdout, stderr)."""
        self.tick(5)
        return self.pa(*args, cwd=chat["cwd"], CLAUDE_CODE_SESSION_ID=chat["sid"], **extra)

    def cmd_json(self, chat, *args, **extra):
        code, out, _ = self.cmd(chat, *args, **extra)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout is not one JSON value (exit %d)" % code)

    def chain(self, chat):
        return self.rows(self.common_db(), "SELECT chain FROM sessions WHERE sid = ?", (chat["sid"],))[0]["chain"]

    # ---- seeded rows ----------------------------------------------------------
    def project(self, name, prefix, project_id=2):
        """A made-up git repo in T, registered as a project. Returns (root, store file)."""
        root = self.git_root(name)
        return root, self.seed_project(root, prefix, project_id)

    def entry(self, db, entry_id, text, **cols):
        """Seed one entry. Defaults: kind rule, priority important, status active, why ''."""
        row = dict({"kind": "rule", "priority": "important", "status": "active", "why": ""}, **cols)
        pid = int(self.rows(db, "SELECT v FROM meta WHERE k = 'project_id'")[0]["v"])
        row.setdefault("content_hash", content_hash(row["kind"], text, row["why"], row["priority"], row["status"]))
        self.seed_entry(db, entry_id, pid, int(entry_id.rsplit("-D", 1)[1]), text, **row)

    def critical(self, db, entry_id, text, why=""):
        """Seed one active critical rule: no command of this work can make one."""
        self.entry(db, entry_id, text, why=why, priority="critical")

    def entry_row(self, db, entry_id):
        rows = self.rows(db, "SELECT * FROM entries WHERE id = ?", (entry_id,))
        return rows[0] if rows else None

    def claim(self, claim, age_s):
        """A `claimed` row of the common file that is age_s seconds old at the clock. Returns its ts."""
        ts = self.ago(age_s)
        self.execute(self.common_db(), "INSERT INTO consumed (source_id, command, target, ts, state, claim) "
                     "VALUES (?, 'answer', ?, ?, 'claimed', ?)", ("popup:" + claim, "q-" + claim, ts, claim))
        return ts

    def consumed(self, claim):
        """The state of the consumed row of a claim, or None when the row is gone."""
        rows = self.rows(self.common_db(), "SELECT state FROM consumed WHERE claim = ?", (claim,))
        return rows[0]["state"] if rows else None

    def applied(self, db, claim, ts=None):
        self.execute(db, "INSERT INTO applied (claim, ts) VALUES (?, ?)", (claim, ts or self.ago(31)))

    def has_applied(self, db, claim):
        return bool(self.rows(db, "SELECT 1 FROM applied WHERE claim = ?", (claim,)))

    def move_link(self, db, new_id, old_id, claim):
        """The links row that the target transaction of a move or merge writes (LLD 2.1)."""
        self.execute(db, "INSERT INTO links (from_id, to_id, type, created_at, source) VALUES (?, ?, 'replaces', ?, ?)",
                     (new_id, old_id, self.ago(31), "move:" + claim))

    def question(self, db, entry_id, tag):
        """A pending question of an entry. tag: 8 lower-case hex characters. Returns the question id."""
        qid = "01HZQ" + "%021d" % int(tag, 16)
        self.execute(db, "INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at) "
                     "VALUES (?, ?, ?, '[\"claude_only\"]', 0, ?, '[\"Keep\",\"Drop\"]', 'pending', ?)",
                     (qid, tag, entry_id, "Keep this entry? [q:%s]" % tag, self.ago(600)))
        return qid

    def conflict(self, db, conflict_id, pair, age_s=600):
        """An open conflict record of pair = (new id, old id), opened age_s seconds before the clock."""
        self.execute(db, "INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at) "
                     "VALUES (?, ?, ?, 'contradiction', 0.9, 'polarity', 'open', ?)",
                     (conflict_id, pair[0], pair[1], self.ago(age_s)))

    def one(self, db, sql, args=()):
        """The first column of the first row, or None."""
        rows = self.rows(db, sql, args)
        return list(rows[0].values())[0] if rows else None

    # ---- md files -------------------------------------------------------------
    def user_md(self):
        return os.path.join(self.claude, "CLAUDE.md")

    def md_row(self, path):
        rows = self.rows(self.common_db(), "SELECT * FROM md_files WHERE path = ?", (path,))
        return rows[0] if rows else None

    def backups(self, key, name):
        """The backup files of one md file, oldest first. key: the project_key, or `common`."""
        folder = os.path.join(self.home, "backups")
        names = os.listdir(folder) if os.path.isdir(folder) else []
        head = "claude-md-%s-%s-" % (key, name)

        def age(n):                # (ts, suffix number): the name with no suffix is the oldest of one ts
            ts, _, more = n[len(head):-3].partition("-")
            return ts, int(more) if more.isdigit() else 1

        mine = [n for n in names if n.startswith(head) and n.endswith(".md")]
        return [os.path.join(folder, n) for n in sorted(mine, key=age)]

    def home_bytes(self):
        """The bytes of each file under PA_HOME."""
        data = b""
        for base, _, files in os.walk(self.home):
            for name in files:
                data += self.read(os.path.join(base, name)) + b"\n"
        return data


__all__ = ["BEGIN", "END", "HEADING", "ID", "S7Case", "block_section", "claim_id", "content_hash", "cut", "fake_keys",
           "md_line", "outside", "project_key", "row_hash", "section", "snapshot", "stamp"]
```

## 3.4 The visible example test of step 1, `tests/pa/examples/test_s7base_1_example.py`

```python
"""Example test of step 1 of the work s7-base (contract clauses S7-A1, S7-A6 and S7-A7 of
.zenkai/s7-base/contract.md).

A move changes 2 or 3 store files, one after the other (LLD 2.1). When the program stops after the
first file, recovery must do the rest: it archives, with `moved_to`, each entry that a `links` row
with the source `move:<claim>` names. No command of this work makes a move, so the test seeds the
half-done state.

The binary before this work sets the claim to `done` and leaves the old entry `active`.
"""
import os
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from s7base_helper import S7Case, claim_id, content_hash  # noqa: E402

TEXT, WHY = "use postgres for the billing database", "the owner chose it"


class RecoveryExample(S7Case):
    def half_done_move(self, claim, age_s):
        """A move of AB-D1 into the common file that stopped after its first target file."""
        _, db = self.project("alpha-beta", "AB")
        self.entry(db, "AB-D1", TEXT, why=WHY)
        qid = self.question(db, "AB-D1", "0a1b2c3d")
        common = self.common_db()
        self.entry(common, "ALL-D1", TEXT, why=WHY, origin="move")
        self.claim(claim, age_s)
        self.applied(common, claim)
        self.move_link(common, "ALL-D1", "AB-D1", claim)
        return db, qid

    def test_s7a1_recovery_archives_the_old_entry_of_a_half_done_move(self):
        claim = claim_id(1)
        db, qid = self.half_done_move(claim, 31)
        self.nightly()
        old = self.entry_row(db, "AB-D1")
        self.assertEqual((old["status"], old["moved_to"], old["changed_at"]), ("archived", "ALL-D1", self.ago(0)))
        self.assertEqual(old["content_hash"], content_hash("rule", TEXT, WHY, "important", "archived"))
        self.assertEqual(self.one(db, "SELECT status FROM questions WHERE id = ?", (qid,)), "moot")
        self.assertTrue(self.has_applied(db, claim))
        self.assertEqual(self.consumed(claim), "done")
        self.assertEqual(self.entry_row(self.common_db(), "ALL-D1")["status"], "active")

    def test_s7a6_a_claim_of_29_seconds_stays(self):
        claim = claim_id(2)
        db, qid = self.half_done_move(claim, 29)
        self.nightly()
        self.assertEqual(self.consumed(claim), "claimed")
        self.assertEqual((self.entry_row(db, "AB-D1")["status"], self.has_applied(db, claim)), ("active", False))
        self.assertEqual(self.one(db, "SELECT status FROM questions WHERE id = ?", (qid,)), "pending")

    def test_s7a7_a_claim_that_no_file_applied_is_released(self):
        claim = claim_id(3)
        _, db = self.project("alpha-beta", "AB")
        self.entry(db, "AB-D1", TEXT, why=WHY)
        self.claim(claim, 31)
        self.nightly()
        self.assertIsNone(self.consumed(claim))
        self.assertEqual([e.get("claim") for e in self.events("claim_released")], [claim])
        self.assertEqual(self.entry_row(db, "AB-D1")["status"], "active")


if __name__ == "__main__":
    unittest.main()
```

## 3.5 The visible example test of step 2, `tests/pa/examples/test_s7base_2_example.py`

```python
"""Example test of step 2 of the work s7-base (contract clauses S7-M1, S7-M2, S7-M9, S7-M13 and S7-M17
of .zenkai/s7-base/contract.md).

`pa nightly` runs md sync (LLD 10.4). In mode `live` it writes the Plot Armor section of each md file
from the active critical entries: the project file `<root>/CLAUDE.local.md` and the user file
`$PA_CLAUDE_HOME/CLAUDE.md`. It changes no byte outside the section and makes a backup first. No
command of this work makes a critical entry, so the test seeds the rows.

Each md target of this file is inside the temp folder of the test. The binary before this work writes
no md file.
"""
import hashlib
import os
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from pa_harness import mode, project_key  # noqa: E402
from s7base_helper import S7Case, block_section, md_line, section  # noqa: E402

RULE_1 = ("never push to main without a review", "the owner said so")
RULE_2 = ("run the tests before each commit", "")
RULE_ALL = ("answer in short sentences", "")
NOTES = b"# Notes of the owner\n\nKeep this line as it is.\n"


class MdSyncExample(S7Case):
    def seeded(self):
        root, db = self.project("alpha-beta", "AB")
        self.critical(db, "AB-D1", *RULE_1)
        self.critical(db, "AB-D2", *RULE_2)
        self.critical(self.common_db(), "ALL-D1", *RULE_ALL)
        return root, os.path.join(root, "CLAUDE.local.md")

    def test_s7m1_nightly_makes_the_project_file_and_the_user_file(self):
        root, path = self.seeded()
        self.nightly()
        want = section(md_line("AB-D1", *RULE_1), md_line("AB-D2", *RULE_2))
        self.assertTrue(os.path.isfile(path), "md sync made no project file")
        self.assertEqual((self.read(path), mode(path)), (want, 0o644))
        self.assertEqual((self.read(self.user_md()), mode(self.user_md())), (section(md_line("ALL-D1", *RULE_ALL)), 0o644))
        row = self.md_row(path)
        self.assertEqual((row["project_id"], row["state"], row["sha256"], row["synced_at"]),
                         (2, "ok", hashlib.sha256(want).hexdigest(), self.ago(0)))
        self.assertEqual(sorted(os.listdir(root)), [".git", "CLAUDE.local.md"])
        exclude = self.read(os.path.join(root, ".git", "info", "exclude")).decode().split("\n")
        self.assertEqual(exclude.count("CLAUDE.local.md"), 1)
        self.assertNotIn("md_sync", [e.get("part") for e in self.events("nightly_part_skipped")])
        # The start block reads the path of the md_files row: each line is in a loaded section.
        block = self.start(self.chat(root))
        self.assertIn(" · 3 critical · ", block.split("\n")[0])
        self.assertEqual(block_section(block, "Critical (always follow):"), [])

    def test_s7m2_a_file_with_no_marker_keeps_each_byte_and_gets_a_backup(self):
        root, path = self.seeded()
        self.write(path, NOTES, 0o640)
        self.nightly()
        want = NOTES + b"\n" + section(md_line("AB-D1", *RULE_1), md_line("AB-D2", *RULE_2))
        self.assertEqual((self.read(path), mode(path)), (want, 0o640))
        backups = self.backups(project_key(root), "CLAUDE.local.md")
        self.assertEqual([self.read(b) for b in backups], [NOTES])
        self.assertEqual((mode(backups[0]), mode(os.path.dirname(backups[0]))), (0o600, 0o700))
        self.assertEqual(self.backups("common", "CLAUDE.md"), [])            # a new file has no old bytes


if __name__ == "__main__":
    unittest.main()
```

## 3.6 The visible example test of step 3, `tests/pa/examples/test_s7base_3_example.py`

```python
"""Example test of step 3 of the work s7-base (contract clauses S7-H1, S7-H8 and S7-H12 of
.zenkai/s7-base/contract.md).

`pa handoff write` stores one open handoff note for each project and author chain (LLD 6.2) and prints
the paste-ready prompt of LLD 6.3. Another chat of the project gets the note at its next message.

The binary before this work has no `handoff` command: it exits 2.
"""
import os
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from s7base_helper import S7Case, content_hash  # noqa: E402

TITLE, DONE, NEXT, VERIFY = "Finish the parser", "The lexer is done.", "Write the parser tests", "go test ./parser"
PROMPT = "\n".join([
    "Continue the work from Plot Armor handoff AB-D1 (project alpha-beta).",
    "Goal: " + TITLE,
    "Done so far: " + DONE,
    "Next step: " + NEXT,
    "Check with: " + VERIFY,
    "First run: pa show AB-D1",
    "When you finish the next step, run: pa handoff done AB-D1",
])


class HandoffExample(S7Case):
    def written(self):
        """Chat A of project AB writes one note. Chat B started before that."""
        root, db = self.project("alpha-beta", "AB")
        a, b = self.chat(root), self.chat(root)
        self.say(a, "work on the parser")
        self.start(b)
        code, got = self.cmd_json(a, "handoff", "write", "--title", TITLE, "--done", DONE, "--next", NEXT,
                                  "--verify", VERIFY)
        return db, a, b, code, got

    def test_s7h1_write_stores_one_open_note_and_prints_the_prompt(self):
        db, a, _, code, got = self.written()
        self.assertEqual((code, got["status"], got["id"], got["rev"]), (0, "created", "AB-D1", 1))
        entry = self.entry_row(db, "AB-D1")
        text = TITLE + ": " + NEXT
        self.assertEqual([entry[k] for k in ("kind", "priority", "status", "trust", "origin", "text", "rev")],
                         ["handoff", "important", "active", "claude", "handoff", text, 1])
        self.assertEqual(entry["content_hash"], content_hash("handoff", text, "", "important", "active"))
        note = self.rows(db, "SELECT * FROM handoff_notes")
        self.assertEqual([(n["entry_id"], n["title"], n["done_so_far"], n["next_step"], n["verify"], n["refs"],
                           n["state"], n["author_chain"]) for n in note],
                         [("AB-D1", TITLE, DONE, NEXT, VERIFY, "", "open", self.chain(a))])
        self.assertEqual(got["prompt"], PROMPT)
        self.assertEqual(self.pa("handoff", "prompt", "AB-D1")[:2], (0, PROMPT + "\n"))

    def test_s7h12_another_chat_of_the_project_gets_the_note_once(self):
        _, a, b, code, _ = self.written()
        self.assertEqual(code, 0)
        block = self.say(b, "go on")
        line = ("- AB-D1 [handoff by Claude, not owner-confirmed] from chat %s (0m): %s. Next: %s. Check: %s. "
                "When done: pa handoff done AB-D1" % (self.chain(a)[:8], TITLE, NEXT, VERIFY))
        self.assertEqual(block.split("\n")[2:], [line])
        self.assertEqual(self.say(b, "go on with it"), "")
        self.assertEqual(self.say(a, "and now"), "")


if __name__ == "__main__":
    unittest.main()
```

## 3.7 Notes for the test author

- A test class extends `S7Case`. For mode `capture`, set `MODE = "capture"` in the class.
- `self.project(name, prefix, project_id)` makes a git repo in T and its store file. Use the ids 2, 3, 4 for more projects. The project name is the folder name.
- `self.critical(db, "AB-D1", text, why)` seeds an active critical rule. `self.entry(db, id, text, **columns)` seeds another entry; give `status`, `priority`, `kind`, `hold`, `changed_chain`, `status_source` or `origin` as columns.
- A sibling git worktree (S7-M19) needs one commit: run `git -C <root> commit -q --allow-empty -m init` and `git -C <root> worktree add -q <T>/roots/<name>` with `self.env()` plus `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME` and `GIT_COMMITTER_EMAIL` (made-up values), each with a timeout.
- A chain with no project (S7-H6): make a folder in T that is no git repo and has 2 child folders with `git init`, and start the chat there with `self.chat(folder)`.
- A run that waits in the pause seam: `p = self.spawn("nightly", "--no-backup", PA_MD_SYNC_PAUSE_MS="4000")`, then `p.communicate(timeout=60)`. If the wait ends with a timeout, stop the run with `p.kill()` and fail the test.
- The other program of S7-M15 and S7-M16 changes the md file with `self.replace(path, data)` only (R30). The new file has the mode 0644.
- `self.backups(key, name)` gives the backups of one md file, the oldest first: by the `<ts>`, then by the suffix number.
- A narrower scratch list (S7-M17): set `self.scratch_roots` before the run.
- The sections of a block: `block_section(block, "Critical (always follow):")` and `block_section(block, "Open handoff notes:")` give the lines of that section, or an empty list.
- `content_hash(kind, text, why, priority, status)` is the hash of an entry with hold 0 and rev 1. For another hold or rev, change the row that `self.entry_row()` gave and pass it to `row_hash(row)`.
- `self.conflict(db, "C1", (new_id, old_id), age_s)` seeds an open conflict. A conflict id is `C<n>`, numbered in its file.
- A check that compares all rows of a table reads them with `self.rows(db, "SELECT * FROM <table> ORDER BY 1")`.
