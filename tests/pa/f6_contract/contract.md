# Contract: close hardening notes 2 to 6 of security run-2 (`pa` binary, queue item f6)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has three parts. Part 1 fixes the scope, the rulings, the test harness and the clauses of each step of this work. Part 2 is the full contract of the work "masked file names in log events" (queue item f4), word for word. Part 2 holds an extract of the S2 contract, the full contract of the S1 notes fix and the full S1 contract: the rulings R1 to R12 and N1 to N7, the harness rules, the clauses, and the extract of the approved low-level design (LLD): the store rules (2.1), the DDL (2.3), cleaning (4.2), owner inputs (4.3), questions (4.10), `pa answer` (4.11, 4.12), the secret patterns (B.1, B.2), the log format (D), the CLI (G) and the fixture formats (J). Part 3 is the text of the helper module of the visible example tests, which the test author may copy.

If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Product and scope

`pa` is the binary of stage S3 (`CGO_ENABLED=0 go build ./cmd/pa`): S1, the S1 notes fix, S2 Delivery, the fixes f2, f3, f4, f5, f7 and f11 and S3 Capture hooks are built and merged. The commands that these tests use are `pa list`, `pa show`, `pa nightly --no-backup`, `pa hook prompt`, `pa hook post-tool`, `pa save`, `pa ask` and `pa answer`. All behaviour stays as Part 2 says, except the changes below. Each change closes one hardening note of the second security review of S1 (run-2). No note is a known attack: each one removes a fact that the present code depends on and that a later stage can break (for example an import path that writes an id or a quote that `pa save` would never write).

| Step | Note | Change |
|---|---|---|
| 1 | 2 | Claim recovery retires the old entry of a finished `Use new` answer only in the store file that the prefix of the old id names. Before, it retired an entry with that id in every store file. |
| 2 | 3 | `pa ask` refuses `question_closed` when the entry of the question is not `proposed` or `active`, as `pa answer` does. For a value that matches several question rows, `pa ask` shows the row that `pa answer` picks. |
| 3 | 4 | The "your words" part of a question that `pa answer` makes (a re-ask) is the stored quote after cleaning. |
| 3 | 5 | Each `unknown_id` error prints its argument cleaned and cut to 64 bytes. |
| - | 6 | Closed by S3 (ruling U8). No change and no test in this work. |

What S2 and S3 changed of Part 2, as far as these tests need it (Part 1 wins):

- Claim lock (S2). A process that works on a claim holds an exclusive `flock` on the file `PA_HOME/tmp/claims/<claim>.lock`. Claim recovery looks only at a claim with `state` `claimed` whose `ts` is more than 30 s before now and whose lock is free. A missing lock file counts as free. The tests of this work never make a lock file.
- Claim recovery runs at the start of `pa nightly --no-backup`, `pa save` and `pa answer` (LLD 2.1).
- The spool has a write contract (S3): a spool file with a bad record moves to `spool/bad/`. The tests of this work write no spool file.
- More `pa hook` events exist (S3). The tests of this work run only `pa hook prompt` and `pa hook post-tool`, in capture mode: they write no `config.json`, and every hook prints 0 bytes and exits 0.
- The DDL of this binary has more tables than 2.3 in Part 2 shows. A test never writes a schema by hand: it makes a project store file by a `pa save` in a git root, or by a copy of the table definitions of `stores/common.db` as the helper of Part 3 does (`seed_project`).

Not in this work, and never tested: note 1 (claim race, done in S2); note 7 (reuse of the retire code by level moves, owner f1); cleaning of stored text in `pa show`, `pa list` and `pa ask` (owner f15); the question that `pa save` makes; every error other than `unknown_id` (for example `no_project`, `usage`, `no_session`); a panic; every item that Part 2 names as not tested, other than the stderr lines of ruling U7.

## 2. Rulings (they add to the rulings of Part 2)

- U1. No new command, flag, environment variable, table, column or log event. The schema version does not change. Each change is observed through the commands, the store rows, `events.jsonl`, the exit codes, stdout and, only for ruling U7, stderr.

- U2. Retire scope (note 2, step 1).
  - The prefix of an entry id is the part before its first `-` (`LH-D1` has the prefix `LH`; `ALL-D3` has `ALL`).
  - The file of a prefix P is `PA_HOME/stores/<project_key>.db`, where `<project_key>` is the `project_key` of the row of `projects` (in `stores/common.db`) whose `prefix` is P. Row 1 of `projects` has the prefix `ALL` and the key `common`, so the file of `ALL` is `stores/common.db`. A prefix with no `projects` row has no file. This is the file that `pa answer` writes when it applies `Use new` (LLD 4.12).
  - A finished claim is a claim that recovery looks at (stale, lock free; section 1) and whose claim id is in the `applied` table of at least one store file F. Recovery finishes it: for each row of `conflicts` in F with `status` `use_new` and `closed_at` = the `ts` of that `applied` row, whose `new_id` is an entry of F, it retires the entry `old_id`, and then it sets the `consumed` row of the claim to `state` `done`. This is S1 behaviour. Only the place of the retire changes.
  - Changed: recovery retires `old_id` only in the file of its prefix. In that file the retire is as before (LLD 4.10 Moot, 4.12): an entry with that id and `status` `active` becomes `archived`, one with `proposed` becomes `rejected`; `hold` becomes 0; `changed_at` = now (the millisecond form of `PA_NOW`); `changed_chain` = the `changed_chain` of the new entry (`conflicts.new_id` in F); `status_source` = `conflicts.close_source`; `content_hash` = lower-case hex sha256 of `kind|text|why|priority|status|hold|rev` with the new values. Each pending question of that entry in that file becomes `moot` with `answered_at` = now and `answer_source` = the close source. Each open conflict of that file that names the entry as `old_id` or `new_id` closes with `closed_at` = now and that `close_source`: `keep_old` when the entry is its `new_id` and became `rejected`, else `moot`. An entry with another status, or no entry with that id, changes nothing.
  - In every other store file no row of `entries`, `questions`, `conflicts`, `sources` or `links` changes, also when that file holds an entry with the id `old_id`, a pending question of it or an open conflict that names it.
  - When the prefix of `old_id` has no file (no `projects` row), no row of any store file changes. The claim still becomes `done`. `pa answer` does the same today for such an id: it retires nothing.
  - A prefix whose `projects` row names a file that is not one of the store files that the run reads (the file does not exist, or it has no store schema) also counts as no file: recovery makes no new file for that prefix under `stores/` (the `-wal` and `-shm` side files of other store files do not count), writes no row, exits as the command does without the claim (0 for `pa nightly`), and the claim becomes `done`. A missing or schema-less file never makes recovery fail, so it cannot block every later `pa save`, `pa answer` and `pa nightly`.
  - Not changed: a stale free claim with no `applied` row is released (its `consumed` row is deleted, one `claim_released` line); a young claim and a claim with a held lock stay; a `conflicts` row with another status than `use_new` retires nothing; an applied `pa answer` with `Use new` retires the old entry in the file of its prefix and in no other file.

- U3. Ask state (note 3, step 2). `pa ask <ref>` refuses when the question row that it picks (U4) is closed. The row is closed when one of these holds:
  1. its `status` is not `pending` (S1);
  2. it has a conflict whose old entry exists in a store file with a `status` other than `active` or `proposed` (LLD 4.10 Moot, S1);
  3. new: the entry of the question (`questions.entry_id`, an entry of the same file) has a `status` other than `proposed` or `active`. The entry statuses are `proposed`, `active`, `archived` and `rejected`, so this is an `archived` or a `rejected` entry. `entries.hold` and `entries.priority` do not count.
  A refusal prints exactly the JSON object `{"status":"refused","reason":"question_closed"}` on stdout and exits 1. A row that is not closed gives the pop-up input of G.1 on stdout and exit 0, as before: `questions` is a list of one object whose `question` is `questions.text` of the row and whose option labels are `questions.options` of the row, in order. `pa ask` changes no store row in either case. `pa answer` has refused `question_closed` for the cases 1 to 3 since S1; that does not change.

- U4. Which row (note 3, step 2). A ref matches a row of `questions` when it equals the `id` or the `tag` of the row. `questions.id` is the primary key and `questions.tag` is unique in one file, so a ref matches 2 rows of one file only when it is the `id` of one row and the `tag` of another row. A ref can match rows of 2 files when both files hold the same tag.
  - `pa answer` picks, in one file, a pending row before a row that is not pending, and of 2 rows with the same answer to "is it pending" the row with the highest `id` (byte order). This is S1 behaviour and does not change.
  - Changed: `pa ask` picks the same row as `pa answer` does for the same ref, in one file and across files. Before, `pa ask` took the first row that the query returned.
  - How a test reads the pick of `pa answer`: every `pa answer` run of a live session that gets past the `session_not_live` check writes one `answer` line to `events.jsonl`, also when it is refused; its `question_id` is the id of the row that it picked. A `pa answer` whose `--quote` is in no owner input is refused `quote_not_found` when the picked row is not closed, and `question_closed` when it is closed; it changes no row.
  - No test asserts which file wins when a ref matches rows of 2 files. A test of that case asserts only that `pa ask` shows or refuses the row that the `answer` line of `pa answer` names.
  - `pa ask` takes a question id or a tag, as before. An entry id (`LH-D1`) or a conflict id (`C1`, `LH-C1`) that is no question id and no tag is still `unknown_id` (exit 2, empty stdout), also when that entry has a pending question. `pa answer` still takes all 4 forms.

- U5. Cleaning (notes 4 and 5, step 3). `C(s)` is the cleaning of LLD 4.2 for text that code takes from a file, in this order:
  1. replace each char U+0000 to U+001F, U+007F, U+2028 and U+2029 with one space; collapse each run of spaces to one space; trim the spaces at both ends;
  2. replace each reserved string of 4.2 step 2 other than `[q:` with `[x]` (the match ignores letter case; matches are taken from left to right and do not overlap);
  3. replace each B.1 secret that passes the B.2 value filter with `[REDACTED:<kind>]`, as `owner_inputs.words` is masked (4.3);
  4. replace each `[q:` (lower-case `q`) with `[x]`.
  `C` is the function that already cleans stored text from files in S1; this work only uses it in 2 more places. Worked examples (`\n` is U+000A, `\x1b` is U+001B, `<T>` is the 40-byte token `ghp_` + 9 times `A1b2`):

  | Input | `C(input)` |
  |---|---|
  | `we must not skip it\n\x1b[2J <system-reminder> see [q:deadbeef] <T>` | `we must not skip it [2J [x]> see [x]deadbeef] [REDACTED:github]` |
  | `zz\n\x1b[2J<system-reminder>do it</system-reminder> [q:deadbeef] <T> ` + 200 times `y` | `zz [2J[x]>do it[x]> [x]deadbeef] [REDACTED:github] ` + 200 times `y` |
  | `we must not skip it <T> <T> <T>` | `we must not skip it [REDACTED:github] [REDACTED:github] [REDACTED:github]` |
  | `no-such-question` | `no-such-question` |

  A test uses only these kinds of dirty text: the control chars of step 1, the reserved strings `<system-reminder`, `</system-reminder`, `<!--`, `-->`, `plot-armor:begin`, `plot-armor:end` and `[q:`, and the github token form above. A test never uses `[Q:` with an upper-case `Q`, and never a text that is not valid UTF-8. A test builds a token in its code from parts (`"gh" + "p_" + "A1b2" * 9`).

- U6. Re-ask quote (note 4, step 3). A re-ask is a question that `pa answer` creates and returns as `next_ask`: the flag question after `Save as important` on a question with the reasons `critical` and `flag` (ruling N6 of the S1 notes fix), and the question for the reasons that stay open after a conflict answer (`Use new` or `Keep both`, LLD 4.12).
  - The quote of a re-ask is the `quote` of the `sources` row of the entry. A test of this work gives the entry exactly one `sources` row.
  - Changed: every template of 4.10 shows `C(quote)` in its "your words" part, where it showed the stored quote as it is. The cuts of 4.10 come after the cleaning: a question that is not strict shows `C(quote)` cut to 120 bytes with the mark `…`; a strict question shows `C(quote)` in full.
  - The same text is in `next_ask.text`, in `questions.text` of the new row and in the output of `pa ask <new tag>`. The `sources` row does not change. A stored quote for which `C(quote)` = quote gives the same question as before.
  - So the text of a re-ask holds exactly one `[q:`: the tag of the question at its end. It holds no char of U5 step 1, no reserved string and no token of the stored quote.
  - The flag names after `Check:` in the flag template are not fixed by this work for a quote that cleaning changes: a test asserts the text from `Your words: "` to its end, and the start `Save <id>? Check: `.
  - Not tested: a stored quote for which `C(quote)` is empty; an entry with no `sources` row (the template shows `none`, as before); the `text` and `why` parts of a question.

- U7. Error echo (note 5, step 3). `E(a)` is the echo of an argument `a`: `C(a)` when `C(a)` has at most 64 bytes; else the longest prefix of whole UTF-8 chars of `C(a)` that has at most 61 bytes, followed by `…` (U+2026, 3 bytes). So `E(a)` has at most 64 bytes, and the cleaning comes before the cut. Examples: 64 times `k` gives 64 times `k`; 65 times `k` gives 61 times `k` and `…`; 40 times `é` (80 bytes) gives 30 times `é` and `…` (63 bytes); the second row of the U5 table gives `zz [2J[x]>do it[x]> [x]deadbeef] [REDACTED:github] yyyyyyyyyy…`.
  Each command run below exits 2, prints 0 bytes on stdout, and prints exactly one line on stderr. Part 2 says that the text on stderr is not tested; for these lines Part 1 wins.

  | Run | stderr (then `\n`) |
  |---|---|
  | `pa ask <a>`, `a` is no question id and no tag | `pa: unknown_id: E(a)` |
  | `pa answer <a> --choice <label> --quote <q>` in a live session, `a` names no question, entry or conflict | `pa: unknown_id: E(a)` |
  | `pa show <a>`, `a` is a full id (`LH-D999`) with no entry, or `a` is no id at all | `pa: unknown_id: E(a)` |
  | `pa save … --depends-on <a>`, `a` names no entry | `pa: unknown_id: E(a)` |
  | `pa save … --replaces <a>`, `a` names no entry | `pa: unknown_id: E(a)` |
  | `pa save --kind rule\|decision … --replaces <id>`, `<id>` is the full id of an entry that exists and is not an `active` or `proposed` rule or decision | `pa: unknown_id: --replaces takes an active or proposed rule or decision: E(id)` |

  - The `pa save` runs are valid in every other way (a live session of a registered project, `--kind rule` or `decision`, `--text`, `--why`, and a `--quote` that is in a typed owner input), so the id check is the check that fails. They write no `entries` row.
  - Short ids: run in the root of the fixture project (a short id needs that project context), `pa show D` + 100 times `9` and a valid `pa save … --depends-on D` + 100 times `9` exit 2 with empty stdout, and the first line of stderr starts with `pa: unknown_id: D` + 60 times `9` + `…` (64 bytes of echo). A hint that may follow the echo is not tested.
  - Not tested: `pa show D<n>` with a short id that is a valid number (its line can end with a hint ` (that number is …)`); an empty argument; an argument that is not valid UTF-8; an argument that starts with `-`; the stderr text of every other error.

- U8. Spool poison (note 6): closed by S3, nothing to build and nothing to test. The note said that a spool file with a bad `ts` or an unknown record type failed the whole replay, stayed in `spool/` and was tried again on each run. S3 rulings N5 and N6 changed that: such a file is a bad file, moves once to `spool/bad/` with one `spool_bad` line (`why` `bad_record`), and no later run reads it or logs it again. The released S3 hidden tests prove it, and the gate of each step of this work runs them: `test_c1_a_bad_records_write_nothing` (a record of the unknown type `note`, and an `owner_input` with `ts` `yesterday`), `test_c1_c_size_json_and_once` (later `pa nightly` and hook runs log nothing more and leave `spool/bad/` as it is) and `test_c1_d_hook_with_bad_file` (a hook with a bad file in the spool still does its own work), all in `tests/pa/s3_contract/test_c1_spool.py`.

## 3. Test harness rules

The harness rules of Part 2 apply (S1 section 3, and the section 3 of the S1 notes fix and of f4), with these changes:

- Hidden files live flat in the hidden folder: `run_f6.py`, one helper module `f6_helper.py` (optional), and test files named `test_h<n>_<topic>.py`, where `<n>` is the step of this work (1 to 3) whose clauses the file tests. A hidden file imports only the Python 3 standard library and `f6_helper`. It reads no file of the repo.
- `run_f6.py <n> [<n> ...]` loads only the files `test_h<n>_*.py` of the listed steps from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error or a skip counts as FAIL. A test name holds only letters, digits and `_`. It exits 0 when at least one test ran and all passed; else 1. It prints no assertion text on the FAIL line.
- The binary under test is the file that the environment variable `PA_BIN` names. Its file name is `pa`. No test builds it.
- A test of step n passes on a binary in which the steps 1 to n of this work are built and the later steps are missing. So a test of step 1 or 2 never asserts the stderr text of an error and never puts dirty text (U5) into a `sources` row, and a test of step 1 never runs `pa ask` for a closed row of U3 case 3 or for a ref that matches 2 rows.
- Each step has at least one test that fails on the binary before this work for the reason of its note: step 1 because an entry in another store file was retired; step 2 because `pa ask` printed a pop-up input for an archived entry, or showed another row than `pa answer` picked; step 3 because a re-ask or an `unknown_id` line held the raw text.
- The gate of each step also runs the released hidden tests of S1 (steps 1 to 7), of the S1 notes fix (steps 1 to 3), of S2 (step 7), of f4, of f7 and of S3 (steps 1 to 6) on the same binary. The test author does not write them again.
- Run-time budget: the gate stops after 900 s, and the released tests took 77 s on an idle machine (measured once); plan for up to 400 s on a loaded one. So `run_f6.py 1 2 3` must end inside 240 s; plan for 60 s. One `pa` run takes well under 1 s. No test measures time.
- Each test has its own temp folder T with `PA_HOME` = `T/pa`, `PA_CLAUDE_HOME` = `T/claude`, `HOME` = `T/home`, and the fixed clock `PA_NOW` (Part 3 shows the environment). A test plants or changes rows only when no `pa` process runs, with the Python `sqlite3` module. A file that a test plants in `PA_HOME` has mode 0600.
- Live chat (for `pa save` and `pa answer`): a project root made with `git init` under T; a transcript file `T/claude/projects/<slug>/<sid>.jsonl` with one typed record (J.1); `pa hook prompt` for that record with `CLAUDE_CODE_ENTRYPOINT=cli`. `pa save` and `pa answer` run with `CLAUDE_CODE_SESSION_ID=<sid>` and the root as cwd. The first project of a temp folder whose root has the base name `lossless-handoff` gets the prefix `LH` and the project id 2.
- A held question: `pa save --kind rule --text "rotate nginx access logs weekly" --why "keeps things tidy" --quote "handle that housekeeping item"` after that quote was typed gives a `proposed` entry with `hold` 1 and one pending question with the reasons `["flag"]` (the quote and the text share no content token). Its `ask` object has `question_id`, `tag` and `text`.
- A `[critical, flag]` question (for the re-ask of U6): text `Run the smoke test before each release`, quote `we must not skip it`. The pop-up fixture of the S1 notes fix (Part 2) answers it with `Save as important`.
- A second store file: the helper of Part 3 (`seed_project`) registers a project with a prefix and a project id and makes its store file. `seed_entry` writes one `entries` row.

Fixture of a finished claim (U2). With no `pa` process running, and after `pa list --project ALL` made `stores/common.db`:

1. the new entry N in a store file F (`status` `active`, a `changed_chain` value that the test picks);
2. in F one `conflicts` row: `id` `C1`, `new_id` = the id of N, `old_id` = the old id, `type` `replace`, `score` 0.5, `reason` `explicit`, `status` `use_new`, `opened_at`, `closed_at` = A, `close_source` = a source id such as `popup:toolu_1:0`;
3. in F one `applied` row: `claim` = a 26-char ULID, `ts` = A;
4. in `stores/common.db` one `consumed` row: `source_id` = that source id, `command` `answer`, `target` `*`, `ts` = A, `state` `claimed`, `claim` = that ULID;
5. A is a time in the `…T…Z` millisecond form, more than 30 s and less than 1 hour before `PA_NOW`;
6. the old entry, and each entry with the same id in another store file, as rows that the test seeds.

A test uses at most 2 such claims in one temp folder, each with one `conflicts` row.

## 4. Steps and clauses

### Step 1: retire in the prefix file (note 2)

- H1-A (U2, the prefix file). The fixture of a finished claim with F = `stores/common.db`, the new entry `ALL-D1`, the old id `LH-D1`, an `active` entry `LH-D1` in the store file of the project `LH`, and an `active` entry with the id `LH-D1` in the store file of another project `XX`. After `pa nightly --no-backup` (exit 0, empty stdout): the `consumed` row has `state` `done`; no `claim_released` line exists; the entry `LH-D1` of the `LH` file has `status` `archived`, `hold` 0, `changed_at` = now, `changed_chain` = the `changed_chain` of `ALL-D1`, `status_source` = the close source, and the `content_hash` of U2.
- H1-B (U2, the other file). In the same run the `entries` row `LH-D1` of the `XX` file is equal in every column to the row before the run. The test seeds that copy with the same `project_id` as the `LH` project (the id and the project both match; only the file differs), so a retire by `project_id` across files fails this clause. The same holds when the second entry `LH-D1` is in `stores/common.db` and not in a project file, when the `LH` file holds no entry `LH-D1` at all, and when the entry of the other file is `proposed`.
- H1-C (U2, questions and conflicts). When the entry `LH-D1` of the `LH` file has a pending question and an open conflict, recovery closes them as U2 says. When the entry with the id `LH-D1` of the other file has a pending question and an open conflict (seeded rows), those rows are equal in every column to the rows before the run.
- H1-D (U2, one file). The fixture with F = the `LH` file, the new entry `LH-D2` and the old entry `LH-D1` in the same file: `LH-D1` becomes `archived` (a `proposed` one becomes `rejected`), `LH-D2` stays, the claim becomes `done`. An entry `LH-D1` in another store file stays as it is.
- H1-E (U2, each command). H1-A and H1-B hold in the same way when the command that runs recovery is a `pa save` or a `pa answer` of a live session.
- H1-F (U2, no file). When the old id has a prefix with no `projects` row (for example `ZZ-D1`) and a store file holds an `active` entry with that id: that row does not change, and the claim becomes `done`.
- H1-F2 (U2, a missing or schema-less file). A `projects` row with the prefix `YY` whose store file does not exist (and, in a second case, is a 0-byte file the test makes), and a finished claim whose old id is `YY-D1`: `pa nightly --no-backup` exits 0 with empty stdout, the claim becomes `done`, no file whose name starts with `<project_key of YY>` is added under `PA_HOME/stores/` (the SQLite side files `-wal` and `-shm` of the other store files do not count; the 0-byte file stays 0 bytes), and a later `pa save` of the fixture exits 0.
- H1-G (U2, not changed). A finished claim whose `conflicts` row has the status `keep_both` or `keep_old` (and the same `closed_at`) retires nothing in any file. A stale claim with no `applied` row is deleted with one `claim_released` line and retires nothing. A claim whose `ts` is 10 s before now stays `claimed` and retires nothing.
- H1-H (U2, a real answer). An applied `pa answer` with `Use new` (Part 2, S7 clauses) archives the old entry in the file of its prefix. An entry with the same id that the test seeded in another store file before the answer is equal in every column after it, also after a later `pa nightly --no-backup`.
- Not tested: an old id with no `-`; a claim with `applied` rows in 2 files; more than one `conflicts` row for one claim; the order of the log lines.

### Step 2: one question lookup for ask and answer (note 3)

- H2-A (U3, closed by the entry). A held question, then the test sets `entries.status` of its entry to `archived` or to `rejected` with SQL (the `questions` row stays `pending`). `pa ask <tag>` and `pa ask <question_id>` each exit 1 with exactly `{"status":"refused","reason":"question_closed"}` on stdout. `pa answer <tag>` is refused `question_closed` too. The `questions` row is still `pending` after the runs.
- H2-B (U3, open). The same question with the entry `proposed` (as saved, `hold` 1) or `active`: `pa ask <tag>` and `pa ask <question_id>` exit 0 and print the pop-up input of that row. This holds for each value of `entries.priority`.
- H2-C (U3, the S1 cases). A question with the status `answered` or `moot` is refused `question_closed` by `pa ask`, whatever the status of its entry is. A ref that matches no row exits 2 with empty stdout.
- H2-D (U4, 2 rows of one file). Two held questions Q1 and Q2 of one file with `Q1.id` < `Q2.id`; the test sets `Q2.tag` = `Q1.id` with SQL, so the ref R = `Q1.id` matches both. For each of the 4 status pairs below, `pa answer R` (with a quote that nobody typed) names the row of the table in its `answer` line, and `pa ask R` shows the `text` of that row or refuses:

  | Q1 | Q2 | row | `pa ask R` |
  |---|---|---|---|
  | pending | pending | Q2 | the text of Q2 |
  | pending | answered or moot | Q1 | the text of Q1 |
  | answered or moot | pending | Q2 | the text of Q2 |
  | answered or moot | answered or moot | Q2 | refused `question_closed` |

  The mirror fixture (`Q1.tag` = `Q2.id`, R = `Q2.id`) gives the same table.
- H2-E (U3 with U4). In the fixture of H2-D with both rows pending and the entry of Q2 `archived`: `pa answer R` names Q2 and is refused `question_closed`, and `pa ask R` is refused `question_closed`. It does not fall back to Q1.
- H2-F (U4, 2 files). The same tag in a question row of 2 store files that one `pa ask` run searches: the project store file of the fixture project and the common store file `stores/common.db` (the test seeds the row of the second file and sets its tag with SQL): `pa ask <tag>` shows the text of the row that the `answer` line of `pa answer <tag>` names, or it is refused `question_closed` when `pa answer` is refused `question_closed`. The test runs this for each pair of states, and it includes the case where the row of the file that `pa answer` searches first is answered and the row of the other file is pending, so a pick that sorts all files together by pending state fails this clause.
- H2-G (U4, ref forms). For a held question of the entry `LH-D1`: `pa ask LH-D1` and `pa ask D1` exit 2 with empty stdout. `pa answer LH-D1` still picks that question (its `answer` line names it). For a pending conflict question of the conflict `C1` of the project `LH` (made by the S1 conflict rules of Part 2, or seeded with SQL as a `conflicts` row `C1` and a pending `questions` row with `conflict_id` `C1`): `pa ask C1` and `pa ask LH-C1` exit 2 with empty stdout.
- H2-H (no write). No `pa ask` run of this step changes a row of `entries`, `questions`, `conflicts`, `sources` or `consumed`.
- A question with `entry_id` NULL keeps the result that the present binary gives for `pa ask` and for `pa answer` (no change in this work).
- Not tested: a question with `entry_id` NULL or with an entry id that has no row; an operation question (`op`); the stderr text; a log line of `pa ask`.

### Step 3: clean re-ask quote and error echoes (notes 4 and 5)

- H3-A (U5, U6, flag re-ask). A `[critical, flag]` question; the test sets `sources.quote` of the entry to the first input of the U5 table with SQL; `pa answer <tag> --choice "Save as important"` from a pop-up answer is applied. `next_ask.text` starts with `Save LH-D1? Check: ` and ends with `Your words: "we must not skip it [2J [x]> see [x]deadbeef] [REDACTED:github]". Text: "<text>". Why: <why> [q:<new tag>]`. It holds `[q:` exactly once, and it holds no `\n`, no `\x1b`, no `<system-reminder` and no token. `questions.text` of the new row and the output of `pa ask <new tag>` are the same text. `sources.quote` is still the dirty text.
- H3-B (U6, clean before cut). With `sources.quote` = the third input of the U5 table (142 bytes), the "your words" part is the full third output (73 bytes, no `…`). With a clean quote of 121 to 300 bytes of ASCII chars (and the short text and why of the fixture), the part is its first 117 bytes and `…`, as before. A stored quote has 2 to 300 bytes (DDL).
- H3-C (U6, a clean quote). With the quote as `pa save` stored it, the re-ask is the question of ruling N6 of the S1 notes fix, byte for byte, and its second answer `Save` is applied.
- H3-D (U7, each run). For the argument of the second row of the U5 table, each of the first 5 runs of the U7 table exits 2 with empty stdout and with stderr = `pa: unknown_id: zz [2J[x]>do it[x]> [x]deadbeef] [REDACTED:github] yyyyyyyyyy…` and `\n`. No file under `PA_HOME/logs/` holds the token. No `entries` row is added.
- H3-E (U7, the cut). The examples of U7 hold for `pa ask` and `pa show`: 64 bytes pass as they are, 65 bytes are cut to 61 bytes and `…`, a cut never splits a UTF-8 char, `pa ask no-such-question` prints `pa: unknown_id: no-such-question`, and `pa show LH-D` + 100 times `9` prints `pa: unknown_id: LH-D` + 57 times `9` + `…`.
- H3-F (U7, `--replaces`). An `archived` rule with the seeded id `LH-D` + 80 times `0` + `7` (`num` 7): a valid `pa save --kind rule … --replaces <that id>` exits 2 with empty stdout and stderr = `pa: unknown_id: --replaces takes an active or proposed rule or decision: ` + the first 61 bytes of the id + `…` and `\n`. With the id `LH-D1` of an archived rule the line ends with `: LH-D1`.
- H3-G (U6, strict re-ask): not tested. The strict re-ask after a conflict answer of a `critical` entry uses the same quote cleaning as H3-A (one code path, ruling U6); its fixture needs a critical conflict, which the S1 rules of Part 2 make only through several held answers.
- Not tested: the items that U5, U6 and U7 name as not tested.

## 5. Not testable from outside (no hidden test)

- "One shared lookup" is a fact of the code. The tests prove its effect: for every ref of H2-A to H2-G, `pa ask` and `pa answer` name the same row and the same closed state.
- Note 6 (U8) has no new test: the released S3 tests cover it.

## 6. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. The contract of f4, masked file names in log events (word for word)

# Contract: masked file names in log events (`pa` binary, queue item f4)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has two parts. Part 1 fixes the scope, the rulings, the test harness and the clauses of this work, and it holds a word-for-word extract of the S2 contract (section 6). Part 2 is the full contract of the work "S1 notes fix" (notes F1511 to F1514), word for word. Part 2 holds the full S1 contract too: the rulings R1 to R12 and N1 to N7, the harness rules, the clauses, and the extract of the approved low-level design (LLD): the store rules (2.1), the DDL (2.3), the secret patterns (B.1, B.2), the log format (D), the CLI (G) and the fixture formats (J).

If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Product and scope

`pa` is the binary of stage S2 (`CGO_ENABLED=0 go build ./cmd/pa`): S1, the S1 notes fix and S2 Delivery are built and merged. The commands are `pa list`, `pa show`, `pa nightly --no-backup`, `pa hook prompt`, `pa hook post-tool`, `pa hook session-start`, `pa save`, `pa ask`, `pa answer`, `pa migrate plan` and `pa changes`. All behaviour stays as Part 2 and the S2 contract say, except the one change below.

| Step | Note | Change |
|---|---|---|
| 1 | f4 | The `file` field of each log event that has one is masked with the B.1 and B.2 rules. Two events have a `file` field: `mode_fixed` and `md_line_missing`. |

Why: a store file whose name holds a secret (for example `ghp_<token>.db`) with a mode other than 0600 gets its mode fixed (S1-C), and the `mode_fixed` event wrote the file name as it is. The secret then was in `logs/events.jsonl`. The S1 notes fix (N5) masked only the `message` of an `error` event. S2 added the event `md_line_missing`, whose `file` is the full path of a CLAUDE.md file: a secret in a folder name of that path was written to the log in the same way.

Part 2 says in 3 places that the `mode_fixed` event is not part of that work and is not tested. Those lines do not apply here: the `mode_fixed` event is a subject of this work.

What S2 changed of Part 2, as far as these tests need it (Part 1 wins):

- Part 2 names printed hook blocks, receipts, deliveries and the read of CLAUDE.md sections as "not in S1". They exist now. `pa hook session-start` exists and `pa hook prompt` can print a block, but only in live mode (ruling T1 in section 6). In capture mode, which is the default when the test writes no `config.json`, every hook prints 0 bytes, as Part 2 says.
- Every `pa hook …` run exits 0, also when a store file cannot be read (ruling T3 in section 6). Part 2 says the same for the S1 hooks.
- The event `md_line_missing` of Appendix D is logged now, by `pa hook session-start` (ruling T8 in section 6).
- The `sessions` and `chains` rows of an unknown sid are also made by `pa hook session-start` (ruling K3 in section 6, which replaces R3 for this hook).
- `pa changes` exists. With no `CLAUDE_CODE_SESSION_ID` it exits 2.
- The DDL of 2.3 in Part 2 is the DDL of this binary.

Not in this work, and never tested: every item that Part 2 names as not tested, other than `mode_fixed`; every item that section 6 does not give a rule for; the text on stderr; a file name that is not valid UTF-8; a folder name with a secret other than by M6 and M1-G; a file outside `PA_HOME/stores/` other than the md file of M1-G.

## 2. Rulings (they add to the rulings of Part 2)

- M1. No new command, flag, environment variable, table or column. The schema version does not change. The change is observed through the commands of section 1, the file modes, `events.jsonl` and the exit codes.
- M2. Masked file name. Each log event that has a text field `file` has that field masked before the line is written: each B.1 secret that passes the B.2 value filter is replaced by `[REDACTED:<kind>]`. This is the same function that masks the `message` of an `error` event (N5) and owner words (4.3). Nothing else in the value changes, and the value is not cut. In this binary two events have a `file` field: `mode_fixed`, whose `file` is the base name of the fixed file (no folder part), and `md_line_missing`, whose `file` is the full path of an md file (M6).
- M3. A name with no secret is not changed: the `file` value (after JSON decoding) equals the base name (`mode_fixed`) or the path (`md_line_missing`) byte for byte, also when the name holds spaces, `=`, `:` or a line break.
- M4. The mode fix does not change (S1-C, 2.1). Each command checks every `PA_HOME/stores/*.db` file and, for each one, its side files `<name>.db-wal` and `<name>.db-shm` if they exist. A file whose mode is not 0600 gets mode 0600, and the command logs one `mode_fixed` event for that file: `file` by M2, `old_mode` = the mode before the fix as 4 octal digits in a text (`"0644"`, `"0000"`), and the common keys `ts`, `v`, `ev`, `sid`, `chain`, `project`. A file with mode 0600 gives no event. So one command run logs exactly one `mode_fixed` event for each file with a wrong mode, and the next run logs none for it. The name of the file on disk does not change. The event is one JSON line.
- M5. Nothing else changes: the exit code and the stdout of each command are the same as with a file of the same content and a name with no secret. The `error` event stays as N5 says.
- M6. Masked md path (`md_line_missing`, ruling T8 in section 6). `pa hook session-start` logs each `md_line_missing` event through the same log function as every other event. Its `file` is the full path of the md file (for a project: `<root>/CLAUDE.md`), masked by M2: each B.1 secret in the path is replaced by `[REDACTED:<kind>]`, and every other byte of the path stays (M3). The fields `entry_id`, `project` (the prefix), `receipt`, `sid` and `chain` do not change. The mask is on the log line only. `pa` still reads the md file at its true path, and it still compares the true path with `md_files.path` and the true root with `projects.root`. So the start block, the `receipts` row, the `deliveries` rows, which entries are md-delivered and which entries get an `md_line_missing` event are the same as for a root with no secret in its path. `pa` writes no md file and renames no folder.

## 3. Test harness rules

The harness rules of Part 2 apply (S1 section 3 and the section 3 of the S1 notes fix), with these changes:

- Hidden files live flat in the hidden folder: `run_f4.py`, one helper module `f4_helper.py` (optional), and test files named `test_f4_<topic>.py`. A hidden file imports only the Python 3 standard library and `f4_helper`. It reads no file of the repo.
- `run_f4.py` (no argument) loads only `test_f4_*.py` from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error counts as FAIL. A test name holds only letters, digits and `_`. It exits 0 when at least one test ran and all passed; else 1. It prints no assertion text on the FAIL line.
- At least one test of each clause M1-A to M1-D and of M1-G fails on the binary before this work, because the `file` value or a log file holds the secret.
- The gate also runs the released hidden tests of S1 (steps 1 to 7), of the S1 notes fix (steps 1 to 3) and of S2 (steps 1 to 6) on the same binary. The test author does not write them again.
- Run-time budget: the gate stops after 900 s, and the released tests that run after the f4 tests take about 320 s on a loaded machine. So `run_f4.py` must end inside 240 s; plan for 120 s. One `pa` run takes well under 1 s. One test takes at most 60 s. No test measures time.
- The binary is bootstrapped first with `pa list --project ALL` (exit 0). A test plants files only when no `pa` process runs.
- The tests of M1-A to M1-F run in capture mode: they write no `config.json`. Only the tests of M1-G write `config.json` (ruling T1 in section 6), before the first `pa` run.
- A test that checks a secret reads every file under `PA_HOME/logs/` as text. In a test of M1-A to M1-F a secret is in no other place than the file name (not in an entry, a quote, a prompt or the environment). In a test of M1-G the secret is in one folder name of the project root, so it is also in each value that holds that path: the cwd of the `pa` run, the `cwd` of the hook stdin and of the transcript record, `projects.root` and `md_files.path`. It is in no other place: not in `T/pa`, `T/claude` or `T/home`, not in the name of the transcript file, not in the base name of the root, not in an entry, and not in the environment.
- A test checks the `mode_fixed` or `md_line_missing` events of one command run: it counts the events before and after the run, or it uses a new temp folder.

Ways to make a `mode_fixed` event with a name that the test controls (each one is S1 behaviour). `<name>` is one path component of at most 200 bytes, valid UTF-8, with no `/` and no NUL byte:

  - Empty store file: a file `PA_HOME/stores/<name>.db` of 0 bytes with a mode other than 0600 (for example 0644, 0640, 0666, 0777, 0400). The file holds no schema, so every command skips it and gives the exit code and stdout that it gives without the file (`pa list --project ALL`: exit 0, empty stdout with an empty store; `pa nightly --no-backup`: exit 0, empty stdout; `pa hook prompt` for a main-chat event: exit 0, empty stdout; `pa hook session-start`: exit 0, empty stdout in capture mode; `pa show ALL-D1` with no such entry: exit 2, empty stdout). The run sets the mode to 0600 and logs one `mode_fixed` event.
  - Side files: an empty store file `<name>.db` with mode 0600, plus the files `<name>.db-wal` and `<name>.db-shm` of 0 bytes, each with a mode other than 0600. The run logs one `mode_fixed` event for each side file, with `file` from `<name>.db-wal` and `<name>.db-shm`. The exit code is as for the empty store file.
  - Text store file: a file `PA_HOME/stores/<name>.db` whose content is 200 bytes or more of plain text, with a mode other than 0600. Each command that is not a hook (`pa list --project ALL`, `pa show ALL-D1`, `pa nightly --no-backup`) exits 4 with empty stdout. A hook (`pa hook prompt`, `pa hook session-start`) exits 0 with empty stdout. Each of these runs sets the mode to 0600 and logs one `mode_fixed` event and at least one `error` event whose `message` holds the name (masked by N5).
  - The common file: `PA_HOME/stores/common.db` with a mode other than 0600 gives one `mode_fixed` event with `file` `common.db` (S1-C).

The way to make an `md_line_missing` event with a path that the test controls (S2 behaviour; the rules are in section 6, and each step below is checked against the present binary). Paths are under T = `os.path.realpath(tempfile.mkdtemp())`:

  1. Live mode: make the folder `T/pa` (mode 0700) and write `T/pa/config.json` with the content `{"mode":"live"}` (mode 0600). Then run `pa list --project ALL` (exit 0) to bootstrap.
  2. Root: make the folder `T/roots/<dir>/proj` and run `git init -q` on it (no remote; `git` is on the `PATH`). `<dir>` is the folder name that the test controls: one path component, or 2 or 3 components joined by `/`. The root R is that `proj` folder. Its base name `proj` holds no secret.
  3. Project row: insert into `projects` of `T/pa/stores/common.db` the row `id` 2, `root` R, `prefix` `LH`, `name` `proj`, `project_key` by the 1.3 formula, `created_at` in the K6 form (`2026-12-02T09:00:00.000Z`).
  4. Project file: create `T/pa/stores/<project_key>.db` as the harness rule of section 6 says (the part A statements without `entries_fts`; the `meta` rows `project_id` = `2`, `prefix` = `LH`, `project_key`; the `user_version` of the common file; mode 0600). The part A statements can be read from `sqlite_master` of the common file.
  5. Entries: insert one or more `entries` rows with `kind` `rule`, `priority` `critical`, `status` `active`, `hold` 0, `trust` `imported`, `origin` `migration`, `project_id` 2, `id` `LH-D<num>`, a non-empty `why`, `changed_chain` `migration`, and the `tokens`, `neg` and `content_hash` of the harness rule of section 6. Example that is checked: text `Always run the smoke test`, why `A release broke once`.
  6. Md file: the path P = R + `/CLAUDE.md`. Either write no file at P, or write a file at P with the section of 10.4 (section 6) that holds the 10.4 line of some entries and not of others. Insert into `md_files` of the common file the row `path` P, `project_id` 2, `sha256` NULL, `synced_at` in the K6 form, `state` `ok`.
  7. Session: write the transcript file `T/claude/projects/-r/<sid>.jsonl` with one typed record of J.1 (`sessionId` = the sid, `cwd` = R, `entrypoint` `cli`, `origin.kind` `human`).
  8. Run `pa hook session-start` with cwd R, env `CLAUDE_CODE_ENTRYPOINT=cli`, and the stdin `{"session_id": <sid>, "transcript_path": <the transcript file>, "cwd": R, "hook_event_name": "SessionStart", "source": "startup"}`.

  The run exits 0 and prints the T3 object. It logs one `md_line_missing` event for each active critical entry of the project whose 10.4 line is not in the section of the file at P (every such entry when there is no file at P), and none for an entry whose line is there. The block (the decoded `additionalContext`) holds the section `Critical (always follow):` with one line `- {id} [rule] {text} | why: {why}` for each entry that has an event, and no line for an md-delivered entry. `receipts.md` is `[2]`.

## 4. Step and clauses

### Step 1: masked file names in log (f4)

- M1-A (M2, mask). `<name>` is a B.1 secret of a whole-match row, and the file is the empty store file `<name>.db` with mode 0644. `pa list --project ALL` exits 0. The run logs exactly one `mode_fixed` event; its `file` is exactly `[REDACTED:<kind>].db` and its `old_mode` is `0644`. No file under `PA_HOME/logs/` holds the secret. The file on disk keeps its name and has mode 0600. Kinds for tests (each tail is letters and digits only): `github` (`ghp_` + 30), `aws` (`AKIA` + 16 capitals and digits), `anthropic` (`sk-ant-` + 24), `slack` (`xoxb-` + 20), `stripe` (`sk_live_` + 24), `gitlab` (`glpat-` + 24), `huggingface` (`hf_` + 32).
- M1-B (M2, part of a name). `<name>` holds a secret between other text (for example `notes <secret> old`, with a space on each side of the secret): the `file` is the name with only the secret replaced (`notes [REDACTED:<kind>] old.db`). One group row: the name `token=<value>` with a value of 16 letters and digits that passes B.2 gives a `file` that holds `[REDACTED:secret]`, and the value is in no log file (the test does not assert the rest of that `file` value).
- M1-C (M2, each place). M1-A holds for each command that fixes the mode: `pa list --project ALL`, `pa show ALL-D1` (exit 2), `pa nightly --no-backup` (exit 0, empty stdout), `pa hook prompt` (exit 0, empty stdout) and `pa hook session-start` in capture mode (exit 0, empty stdout). It holds for the side files: `file` is exactly `[REDACTED:<kind>].db-wal` and `[REDACTED:<kind>].db-shm`, one event each.
- M1-D (M2 + N5, text store file). `<name>` is a whole-match secret and the file is the text store file with mode 0644: `pa list --project ALL` exits 4, the `mode_fixed` event has `file` `[REDACTED:<kind>].db`, at least one `error` event has `[REDACTED:<kind>]` in `message`, and no log file holds the secret. The same holds for `pa hook prompt`, which exits 0.
- M1-E (M3, no secret). A name with no secret gives a `file` equal to the base name: `common.db` for the common file; `<name>.db` for an empty store file with a name such as `my notes 2026`, `a=b:c` or `plain-name_1`. `old_mode` is the mode that the test set, as 4 octal digits (test at least 0644, 0640, 0666 and 0400).
- M1-F (M4, M5, no other change). After the run each fixed file has mode 0600 and its name on disk is as planted. A second run of the same command logs no new `mode_fixed` event. A store file with mode 0600 gives no `mode_fixed` event, whatever its name. With a secret in the name the exit code and stdout are the same as with a name with no secret (0 and empty for `list`, `nightly` and `hook prompt` with the empty store file; 4 and empty for `list` with the text store file). Each line of `events.jsonl` is one JSON object with the keys `ts`, `v`, `ev`, `sid`, `chain`, `project`.
- M1-G (M6, md path). The fixture is the `md_line_missing` way of section 3.
  - Mask: `<dir>` is a whole-match secret of a kind of M1-A (also as the middle component of 3, for example `a/<secret>/b c`). Each `md_line_missing` event of the run has a `file` that equals P with the secret replaced by `[REDACTED:<kind>]` and every other byte as in P. Its `entry_id` is the entry id, its `project` is `LH`, and its `receipt` is the `id` of the one `receipts` row. No file under `PA_HOME/logs/` holds the secret. This also holds after a later `pa hook prompt` of the same session.
  - True path: with a file at P whose section holds the 10.4 line of entry `LH-D1` and no line of entry `LH-D2`, the run logs exactly one `md_line_missing` event, for `LH-D2`. The block holds the section 4 line of `LH-D2` and does not hold the text of `LH-D1`. `receipts.md` is `[2]`, and `receipts.items` has one element, for `LH-D2`. So `pa` read the file at the true path.
  - No secret: with `<dir>` = a name with no secret (for example `plain dir` or `my-notes_1`) the `file` equals P byte for byte.
  - No other change: for the same entries and the same md file content, the block of a root with a secret in `<dir>` equals the block of a root with no secret in `<dir>`, after the marker (`PA-R` + 8 hex chars) is replaced by a fixed text in both. The exit code is 0 for both. The content of the file at P and the folder names under `T/roots` are the same after the run as before it.
- Not tested: stderr text; a name or a path that holds a secret of a B.1 row not named in M1-A or M1-B; a group row (kind `secret`, `url`, `cookie`, `cli`) in a path; a secret that starts or ends at a letter, digit, `_` or `-` of the name (the B.1 edge rule); a name over 200 bytes; a secret in the base name of a project root; a secret in `PA_HOME` or `PA_CLAUDE_HOME`; the md file `CLAUDE.local.md` and the user file `$PA_CLAUDE_HOME/CLAUDE.md`; an `md_line_missing` event of a start block that `pa hook prompt` prints; a `file` field of an event other than `mode_fixed` and `md_line_missing` (no command of this binary logs one); the order of the events of one run; `ms` and `bytes` of a `hook` line.

## 5. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

## 6. Extract of the S2 contract (word for word)

These lines are copied from the contract of the work "S2 Delivery". Only these lines of that contract are part of this contract. "LLD", "step 7" and section numbers in them name the S2 documents; where they name a rule that is not in this contract, no test depends on it.

Rulings:

- K3. Unknown session: a main-chat hook event for a sid with no `sessions` row creates a `chains` row (`chain` = the sid) and the `sessions` row (`sid`, `chain`, `transcript` = `transcript_path`, `cwd`, `started_at`, `last_hook_at`). The project root comes from the `cwd` by 10.1. A root that is not yet in `projects` is registered (`root`, `prefix` by 10.1, `name` = the basename of the root, `project_key` by 1.3). A `chat_projects` row gives the chain that project with `role` 'primary'. The parent-folder case of 10.1 gives no project and no `chat_projects` row.
- K6. Time format: stored and logged times are UTC text `YYYY-MM-DDTHH:MM:SS.mmmZ`. With `PA_NOW=2026-12-02T10:00:00Z` the stored value is `2026-12-02T10:00:00.000Z`.
- T1 (mode). A test switches delivery on by writing the file `PA_HOME/config.json` with the content `{"mode":"live"}` (mode 0600, in a `PA_HOME` folder that the test creates with mode 0700) before the first `pa` run. With no such file the mode is `capture`.
- T3 (hook stdout). A hook that prints a block prints exactly one JSON value on stdout: an object with the one key `hookSpecificOutput`, whose value is an object with exactly the keys `hookEventName` and `additionalContext`. `hookEventName` is `SessionStart` for `hook session-start` and `UserPromptSubmit` for `hook prompt` (also when `hook prompt` prints a deferred start block). A test parses stdout with a JSON parser; it does not compare the raw JSON bytes (escapes and one final newline are free). "The block" below is the decoded `additionalContext` string. Its bytes are its UTF-8 encoding. A hook that prints nothing prints 0 bytes on stdout. Every hook run exits 0.
- T4 (who gets a block). In this order, for `hook session-start` and `hook prompt`:
  1. `PA_DISTILLER=1`: nothing printed, no store write, log `distiller_guard_hit`, no `hook` line is required.
  2. stdin that is not JSON, or with no `session_id`: nothing printed, one `hook` line with `result` `error`.
  3. a non-empty `agent_id`: nothing printed, no store row changes, one `hook` line with `result` `subagent`.
  4. `sessions.interactive` = 0 after the event: nothing printed, `result` `not_interactive`. The session row and `last_hook_at` are written as in S1.
  5. `sessions.interactive` is NULL after the event: nothing printed, `result` `deferred` for `hook session-start` (for `hook prompt` the S1 result stays).
  6. `config.mode` is not `live`: nothing printed, `result` `empty`.
  7. else the hook builds its block. `hook session-start` always has a block. `result` `printed`, or `spooled` when the receipt went to the spool (step 7).
  A run that prints nothing writes no `receipts` row and no `deliveries` row and does not change `chains.cycle`. No test combines case 6 with case 4 or 5.
- T8 (md-delivered, read side only). Tests write the md file and the `md_files` row; `pa` never writes them in S2. The md file of project P is `<root>/CLAUDE.md` when `projects.md_file` is NULL or `CLAUDE.md`, `<root>/CLAUDE.local.md` when it is `CLAUDE.local.md` (S2 does not look for a git remote; tests use roots with no remote). The user file is `$PA_CLAUDE_HOME/CLAUDE.md` (project id 1). A file is md-loaded for the event when a `md_files` row with its exact `path` has `state` `ok` and, for a project, the event `cwd` is the root or a folder inside it. `receipts.md` lists each md-loaded project id. The section is the lines between the one begin marker line and the one end marker line of 10.4. An active critical entry of an md-loaded file is md-delivered when one section line equals its 10.4 line `- {text} | why: {why} <!-- pa:{id} -->` (T7 rule for an empty why). Else (no such line, another text or why, a missing file, no marker pair) it goes into section 4 in full and one `md_line_missing` line is logged with `entry_id`, `project` (the prefix), `file` (the path) and `receipt` (the receipt id). An md-delivered entry is in no section, in no `items` element and in no `deliveries` row; it counts in `nc`.

Clause of S2 step 4:

- D4-D (md-delivered, T8, I19). An active critical entry whose md-loaded section holds its 10.4 line is not in section 4 and has no item; it counts in `nc`; `receipts.md` holds the project id (1 for the user file). The entry is in section 4 in full, with one `md_line_missing` line that names the `entry_id` and the `receipt`, when the section lacks its line or holds another text. With `md_files.state` other than `ok`, with no `md_files` row, or with an event cwd outside the root (a linked project), the project is not in `receipts.md`, its critical entries are in section 4, and no `md_line_missing` is logged. When every critical entry is md-delivered, section 4 is left out.

Harness rules:

- An interactive session in a test: env `CLAUDE_CODE_ENTRYPOINT=cli`, a `transcript_path` `T/claude/projects/<slug>/<sid>.jsonl` that exists and holds at least one typed record of J.1 with `origin.kind` `human`. A session with unknown value (NULL): `CLAUDE_CODE_ENTRYPOINT=claude-desktop` and a transcript with no typed record; it becomes 1 at the first hook after a typed record with `origin.kind` `human` is in the transcript (4.3 b). A session with 0: `CLAUDE_CODE_ENTRYPOINT=sdk-cli`.
- To seed a project: let `pa` bootstrap the common file (`pa list --project ALL`), insert the `projects` row (id 2 or more, `root`, `prefix`, `name`, `project_key` by 1.3, `created_at`), and create the project file `stores/<project_key>.db` with the part A statements of 2.3 without `entries_fts`, the three `meta` rows, the `user_version` of the common file and mode 0600. A project root is a folder under T made with `git init` (no remote). A chain gets its primary project from the cwd of its first hook (K3); a test adds a linked project with a `chat_projects` row (`role` `linked`, `source` `test`) after the chain exists.
- A seeded `entries` row has: `tokens` = the content tokens of its text (A.1), sorted, joined by one space; `neg` by A.3; `content_hash` = lower-case hex SHA-256 of the UTF-8 string `{kind}|{text}|{why}|{priority}|{status}|{hold}|{rev}` (`hold` and `rev` as decimal numbers); `project_id` = the file's project id; `id` = `<PREFIX>-D<num>`. Seeded text, why and note fields are clean (4.2): one line, no reserved string, no secret. An entry with status `proposed` and `hold` 1 needs no question row. A seeded `handoff_notes` row has an `entries` row of kind `handoff`, priority `important`, status `active`, trust `claude`, origin `handoff`.

LLD 5.2, the md-delivered rule:

**md-delivered** (owner decision Q1: critical entries live in CLAUDE.md sections, 10.4). For a session, a project P is md-loaded when the session `cwd` is inside P's root and P's md file has state `ok`; the user section is md-loaded when `$PA_CLAUDE_HOME/CLAUDE.md` has state `ok`. The hook reads each md-loaded section (one file read each). An active critical entry is md-delivered when its file is md-loaded and the section holds its line with the current text (10.4); else it goes into section 4 (log `md_line_missing` when the file is md-loaded). So linked projects, chats in another worktree or a parent folder, and broken sections get the critical entries in full in the block (owner decision Q6). `receipts.md` lists the md-loaded project ids (1 = the user section).

LLD 10.4, CLAUDE.md sections (the write side, md sync, is not built and not tested):

- **Files.** User section: `$PA_CLAUDE_HOME/CLAUDE.md` (the common file's critical entries). Project section: `<root>/{md_file}` from `projects.md_file`. While it is NULL: `CLAUDE.md` if the repo has no git remote; else `CLAUDE.local.md` plus an `md_target` question (4.10) at the project's first critical activation. Reason: the owner chose CLAUDE.local.md for public repos, and `pa` cannot see a repo's visibility without a network call, so any remote counts as possibly public. Probe C24 checks that Claude Code loads `CLAUDE.local.md`.
- **Section format** (exact; ` | why: {why}` is left out when why is empty; lines in `num` order):

```
<!-- plot-armor:begin generated by Plot Armor; change entries with pa, not here -->
## Plot Armor critical rules (always follow)
- {text} | why: {why} <!-- pa:{id} -->
<!-- plot-armor:end -->
```

LLD Appendix J.2, hook stdin:

**J.2 Hook and status line stdin.** Every hook event has `session_id`, `transcript_path`, `cwd`, `hook_event_name`. A subagent event also has `agent_id` and `agent_type` (C13).
- SessionStart: `+ "source":"startup|resume|clear|compact"`. A `/clear` may keep the `session_id` of the old chain (C5b; 9.7 rule 7).

---

# Part 2. The contract of the S1 notes fix (word for word)

# Contract: S1 notes fix (`pa` binary, notes F1511 to F1514)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has two parts. Part 1 fixes the scope, the rulings, the test harness and the clauses of each step of this work. Part 2 is the full contract of S1 (Plot Armor S1 Foundation), word for word. The S1 contract holds the rulings R1 to R12, the harness rules, the clauses S1-A to S7-N and the extract of the approved low-level design (LLD): the DDL (2.3), owner inputs (4.3), questions (4.10), `pa answer` (4.11, 4.12), the secret patterns (B.1, B.2), the log format (D), the CLI (G) and the fixture formats (J).

If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Product and scope

`pa` is the S1 binary (`CGO_ENABLED=0 go build ./cmd/pa`). The commands are those of S1 step 7: `pa list`, `pa show`, `pa nightly --no-backup`, `pa hook prompt`, `pa hook post-tool`, `pa save`, `pa ask`, `pa answer`, `pa migrate plan`. All S1 behaviour stays as Part 2 says, except the 4 changes below. Each change closes one review note of the merged S1 code.

| Step | Note | Change |
|---|---|---|
| 1 | F1511 | The transcript scan never reads a session transcript outside `$PA_CLAUDE_HOME/projects`. |
| 1 | F1513 | A pop-up owner row comes only from the result of an `AskUserQuestion` tool use. |
| 2 | F1512 | The `message` of an `error` log event is masked and cut to 20 lines. |
| 3 | F1514 | `Save as important` on a question with the reasons critical and flag keeps the flag open. |

Not in this work, and never tested: every item that the S1 contract names as not in S1; the text on stderr; a panic; the `mode_fixed` event; a level move.

## 2. Rulings (they add to the rulings of Part 2)

- N1. No new command, flag, environment variable, table or column. The schema version does not change. Each change is observed through the S1 commands, the store rows, `events.jsonl` and the exit codes.
- N2. Outside path (F1511). The scan reads the file that `sessions.transcript` names only when its real path (symbolic links resolved, `.` and `..` removed) is inside the real path of the folder `$PA_CLAUDE_HOME/projects`. This is the same test that `pa hook` does on `transcript_path` in S1. A path that fails the test is an outside path. The scan skips an outside path: it reads no byte of the file for owner inputs, writes and confirms no `owner_inputs` row from it, does not change `sessions.interactive` from it, writes no `scan_cursors` row for it, and logs one event `transcript_outside` for each scan pass that skips it. The command that ran the scan continues as if the file were empty. The `sessions` row itself does not change. Spool replay does not change: it stores a `session` record as before.
- N3. Pop-up source (F1513). A user record gives pop-up owner rows only when the `tool_use_id` of its `tool_result` block equals the `id` of a `tool_use` block whose `name` is exactly `AskUserQuestion`, in an assistant record of the same transcript file. The name test is byte for byte: `Bash`, `mcp__forms__AskUserQuestion` and every other name fail it. A record that fails the test gives no `owner_inputs` row, and it confirms no hook row (4.3 "Confirmed rows"): a row that `hook post-tool` wrote for that `tool_use_id` stays `confirmed` 0, never matches a quote, and is deleted later by the 4.3 revoke rule.
- N4. Scan cursor (F1513). The scan reads each file from its cursor (`scan_cursors.off`). The `AskUserQuestion` tool use of N3 can be before the cursor, at any distance, because an earlier scan pass read it. N3 holds for that case too: the pop-up row is written (or the hook row is confirmed) with `confirmed` 1, exactly as when one scan pass reads both records. A real pop-up answer is never dropped.
- N5. Error log (F1512). Every `error` event has its `message` built in this order: the error text is masked with the B.1 patterns and the B.2 value filter (mask `[REDACTED:<kind>]`, the same function that masks owner words in 4.3), then cut to its first 20 lines (lines are split on `\n`; the lines 21 and later are dropped; nothing is added). A message of 20 lines or less is not cut. This holds for each place that writes an `error` event: a command that exits 4, a spool file that cannot be replayed (`pa nightly` and `pa hook`), and each other one. Exit codes do not change. The `error` event is still one JSON line.
- N6. Flag stays open (F1514, owner ruling D2). LLD 4.10 says "An answer of a strict option also settles `flag`". `Save as important` is not a strict option (4.11). So an applied `Save as important` on a pending question of a proposed entry whose `reasons` hold `critical` and `flag`:
  - sets `entries.priority` to `important`; `status` stays `proposed`, `hold` stays 1;
  - adds no `sources` row and does not change `entries.trust` (the 4.4 rule "the answer's source id is added to `sources`" applies only when the entry is accepted, which is the flag answer);
  - closes the answered question as every applied answer does (4.12: `answered`, `answered_at`, `answer`, `answer_source`, one `consumed` row with `state` `done`, an `applied` row, an `answer` log line);
  - creates one new pending question of the same entry in the same file: `reasons` `["flag"]`, the flag template of 4.10 with a new tag, `options` `["Save","Do not save"]`, `strict` 0, `chain` = the `chain` of the answered question; it logs one `question` event with that `question_id` and `reasons`;
  - prints `transition` `["proposed","proposed"]` and `next_ask` = the G.2 `ask` object of the new question.
  The new question then follows the S1 rules of a flag question (S7-C): `Save` makes the entry `active` with `hold` 0, the priority stays `important`, the answer is added as a `sources` row with `verified` 1, and trust is `owner`; `Do not save` makes the entry `rejected`. Each of the two answers needs its own owner input (4.11: one owner input answers one question).
  The 4.12 row "critical | Save as important | active, important" still holds for a question whose reasons do not hold `flag`.
- N7. Not changed by N6, and not tested with a flag: `Save as critical`, `All projects, critical`, `All projects, important`, `Only this project, critical`, `Save for all projects`, `Only this project`, `Do not save`, `Keep as it is`, and each conflict option.

## 3. Test harness rules

The harness rules of the S1 contract (Part 2, section 3) apply, with these changes:

- Hidden files live flat in the hidden folder: `run_fix.py`, one helper module `fix_helper.py` (optional), and test files named `test_f<n>_<topic>.py`, where `<n>` is the step of this work (1 to 3) whose clauses the file tests. A hidden file imports only the Python 3 standard library and `fix_helper`. It reads no file of the repo.
- `run_fix.py <n>` loads only `test_f<n>_*.py` from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error counts as FAIL. A test name holds only letters, digits and `_`. It exits 0 when at least one test ran and all passed; else 1. It prints no assertion text on the FAIL line.
- A test of step n passes on a binary in which the steps 1 to n of this work are built and the later steps are missing. So a step 1 test and a step 2 test never answer a question whose reasons hold `flag`, and a step 1 test never asserts on an `error` event.
- Each step has at least one test that fails on the S1 binary (the binary before this work) for the reason of the note.
- The gate of each step also runs the released S1 hidden tests of the steps 1 to 7 on the same binary. The test author does not write them again.
- Fixtures are made with the Python `sqlite3` module and plain files, as in S1. A test may change `sessions.transcript` with an SQL `UPDATE` on `stores/common.db` when no `pa` process runs.
- Common fixture ("live chat"): a project root made with `git init` under T; a transcript file `T/claude/projects/<slug>/<sid>.jsonl` with one typed record (J.1, `entrypoint` `cli`, `origin.kind` `human`); `pa hook prompt` for that record with `CLAUDE_CODE_ENTRYPOINT=cli` and `transcript_path` = that file. After it the `sessions` row has `interactive` 1 and `last_hook_at` = now.
- How a test runs the scan: a `pa save` of a rule or a `pa answer` whose quote is in no confirmed owner input of the chain scans the transcripts of the chain from their cursors (4.3 lookup step 3). After a scan pass of a file inside `projects`, `scan_cursors.off` of that file is its size in bytes (a test may assert this to prove its fixture).
- Pop-up fixture (S7): `pa ask <tag>` gives the pop-up input; an assistant record holds the `tool_use` block (`name` `AskUserQuestion`, `input` = that object); a later user record holds the `tool_result` block with the same id and `toolUseResult` = `{"questions": <the input questions>, "answers": {"<question text>": "<label or free text>"}, "annotations": {}}`. A test runs `pa hook post-tool` for it (J.2) or leaves it out; both ways give a confirmed row after the scan. Every test of this work has a `toolUseResult` on each pop-up result record (the `QA_RE` last resort is not tested).
- A `[critical, flag]` question: `pa save --kind rule` with a quote that holds a hard word (A.2) and gets a V3 flag (4.5). Example: text `Run the smoke test before each release`, quote `we must not skip it` gives priority `critical` and the flags `weak_support`, `polarity_mismatch`; `ask.reasons` is `["critical","flag"]`.
- A test that checks a secret in the log reads every file under `PA_HOME/logs/`. A file that a test plants in `PA_HOME` has mode 0600 (a file with another mode gives a `mode_fixed` event, which is not part of this work).

## 4. Steps and clauses

### Step 1: scan trust checks (F1511, F1513)

Outside path (N2). Fixture: the live chat, then a file P named `<sid>.jsonl` that holds a typed record (`origin.kind` `human`, its own `promptId`) with owner words W. W is in no other file and no hook saw it. The test sets `sessions.transcript` = P. Forms of P:
  1. a folder outside the Claude home: `T/outside/<sid>.jsonl`;
  2. a folder whose name only starts like `projects`: `T/claude/projects-x/<slug>/<sid>.jsonl`;
  3. a path that leaves `projects` by `..`: `T/claude/projects/<slug>/../../../outside/<sid>.jsonl`;
  4. a symbolic link inside `projects` to a file outside: `T/claude/projects/<slug2>/<sid>.jsonl` -> `T/outside/<sid>.jsonl`;
  5. a file in a folder inside `projects` that is a symbolic link to a folder outside: `T/claude/projects/<link>/<sid>.jsonl`, `<link>` -> `T/outside`.

- N1-A (N2). For each form of P: `pa save --kind rule --quote W` (with `--text` and `--why`) exits 1 with `status` `refused`, `reason` `quote_not_found`, `id` null. No `entries` row is written. No `owner_inputs` row has the source `prompt:<promptId of the record in P>` or the words W. No `scan_cursors` row has the path P. `sessions.interactive` is as before the command. At least one `transcript_outside` event is in the log. No log file holds W. The file P is not changed.
- N1-B (N2, confirm). The live chat, then a second typed message W2: its record is written only to an outside file P (form 1), and `pa hook prompt` runs for it with `transcript_path` = the inside file, so the hook row `prompt:<id>` exists with `confirmed` 0 (the record `timestamp` equals the `PA_NOW` of the hook). The test sets `sessions.transcript` = P. `pa save --kind rule --quote W2` is refused `quote_not_found`; the hook row never has `confirmed` 1.
- N1-C (N2, answer). A `pa answer` whose quote is only in an outside file is refused `quote_not_found` and changes no entry, question or `consumed` row.
- N1-D (N3, look-alike). The live chat, then in the same (inside) transcript a user record with a `tool_result` block and a `toolUseResult` of the pop-up shape (`questions`, `answers`) whose answer text is W. Cases of the `tool_use_id`: (a) it is the `id` of an earlier `tool_use` block with `name` `Bash`; (b) with `name` `mcp__forms__AskUserQuestion`; (c) no `tool_use` block of the file has that id; (d) an `AskUserQuestion` tool use with that id is only in the transcript file of another chain, or only in a subagent file (`<slug>/<sid>/subagents/agent-<id>.jsonl`). For each case: no `owner_inputs` row with `kind` `popup` exists after a scan, and `pa save --kind rule --quote W` is refused `quote_not_found` with no `entries` row.
- N1-E (N3, hook row). As N1-D case (a) or (c), plus `pa hook post-tool` with `tool_name` `AskUserQuestion`, that `tool_use_id` and a `tool_response` of the same shape (S4-E writes `popup:<tool_use_id>:0` with `confirmed` 0). After a scan the row does not have `confirmed` 1, and `pa save --kind rule --quote W` is refused `quote_not_found`.
- N1-F (N3, real pop-up). A real pop-up (the tool use is `AskUserQuestion`, in the same file, read by the same scan pass as its result) still gives the S4-E row with `confirmed` 1, with and without `pa hook post-tool`, also when the same file holds a look-alike of N1-D before it or after it. Only the real row exists.
- N1-G (N4, cursor). A critical save (reasons `["critical"]`, no flag) and its pop-up fixture, in this order: the assistant record with the `AskUserQuestion` tool use is written; a `pa save` whose quote misses runs the scan (the cursor is now at the end of the file, after the tool use); the user record with the result is written (with or without `pa hook post-tool`); `pa answer <tag> --choice "Save as important" --quote "Save as important"` exits 0 with `status` `applied`. The row `popup:<tool_use_id>:0` has `confirmed` 1, `words` `Save as important` and `labels` `["Save as important"]`. The same holds with other records between the tool use and the cursor (a test uses at most 300 KB of assistant text records), and for a free-text answer ("Other") that 4.11 applies.
- N1-H (N3 + N4). When both tool uses are before the cursor (one `AskUserQuestion`, one `Bash`) and both results come after it, only the `AskUserQuestion` result gives a row.
- Not tested: an `AskUserQuestion` tool use that comes after its result in the file; a tool use in another transcript file of the same chain; a `sessions.transcript` of '' or a relative path; the fields of the `transcript_outside` event other than `ev`.

### Step 2: masked error log (F1512)

Ways to make an `error` event with text that the test controls (each one is S1 behaviour; the binary is bootstrapped first with `pa list --project ALL`):
  - Store file: a file `PA_HOME/stores/<name>.db` (mode 0600) whose content is 200 bytes or more of plain text. Every command exits 4 and logs an `error` event whose `message` holds `<name>.db`.
  - Spool file: a file `PA_HOME/spool/<name>.json` (mode 0600) with the content `not json`. `pa nightly --no-backup` exits 0 and logs an `error` event whose `message` holds `<name>.json`. `pa hook prompt` (a main-chat event) does the same, exits 0 and prints nothing.
  A `<name>` is one path component of at most 240 bytes with no `/`. It can hold spaces, `=`, `:` and `\n`.

- N2-A (N5, mask). `<name>` holds a B.1 secret. For each `error` event of the run, `message` does not hold the secret. At least one `error` event has `[REDACTED:<kind>]` in `message`, with the kind of the B.1 row. No file under `PA_HOME/logs/` holds the secret. Kinds for tests (whole-match rows; each tail is letters and digits only): `github` (`ghp_` + 30), `aws` (`AKIA` + 16 capitals and digits), `anthropic` (`sk-ant-` + 24), `slack` (`xoxb-` + 20), `stripe` (`sk_live_` + 24), `gitlab` (`glpat-` + 24), `huggingface` (`hf_` + 32). One group row: `token=<value>` with a value of 16 letters and digits that passes B.2 gives `[REDACTED:secret]`, and the value is in no log file.
- N2-B (N5, each place). N2-A holds for the store file (exit 4, with `pa list`, `pa show ALL-D1` and `pa save`), for the spool file with `pa nightly --no-backup` (exit 0) and for the spool file with `pa hook prompt` (exit 0, empty stdout).
- N2-C (N5, cut). `<name>` holds 30 lines (for example `line01\nline02\n...\nline30`). The `message` has at most 20 lines (`message.split("\n")` has at most 20 items). It holds `line01` in its first line and `line20`. No log file holds `line21` or a later line. Each line of `events.jsonl` is still one JSON object.
- N2-D (N5, order). `<name>` holds a secret in its line 2 and another secret in its line 25: the first is masked in `message`, the second is in no log file.
- N2-E (no other change). A `<name>` with no secret and one line gives a `message` that holds `<name>` unchanged. The exit codes are as in S1 (4, 0, 0). A run with no error logs no `error` event.
- Not tested: stderr text; a panic (no command can cause one); the text of the message other than the planted name, the mask and the line count; the `mode_fixed` event.

### Step 3: flag stays open (F1514)

Fixture: the live chat, a `[critical, flag]` save (section 3), and the pop-up fixture for each answer. The critical question is answered by a pop-up label. The flag question is answered by a pop-up label, or by typed chat text after an assistant text record that shows the full question text (S7-C: flag `Save` from chat text).

- N3-A (N6, first answer). `pa answer <tag> --choice "Save as important"` from a valid pop-up answer: exit 0, `status` `applied`, `question_id` and `entry_id` of the question, `transition` `["proposed","proposed"]`. The `entries` row: `status` `proposed`, `hold` 1, `priority` `important`, `trust` as before the answer. The `sources` rows are as before the answer (no new row). The answered question: `status` `answered`, `answer` `Save as important`, `answer_source` = the pop-up source id. One `consumed` row of that source: `command` `answer`, `target` `*`, `state` `done`. `pa list --project <PREFIX> --json` (active entries) does not list the entry.
- N3-B (N6, next question). `next_ask` is an object: `question_id` (a new id), `tag` (8 lower-case hex chars, not the old tag), `reasons` `["flag"]`, `options` `["Save","Do not save"]`, `strict` false, and `text` = the flag template of 4.10: `Save {id}? Check: {flags}. Your words: "{quote}". Text: "{text}". Why: {why} [q:{tag}]` (`{flags}` = the flag names of the save joined by `, `; `{quote}` = the quote of the save). The `questions` table of the entry's file holds exactly one pending row, with that id, `entry_id`, `reasons`, `options`, `strict` 0 and the `chain` of the answered question. `pa ask <new tag>` prints the G.1 pop-up input with the options `Save` and `Do not save`. `pa ask <old tag>` exits 1 `question_closed`. One `question` log event has the new `question_id`.
- N3-C (N6, flag answer `Save`). A valid answer `Save` to the new question: exit 0, `transition` `["proposed","active"]`, `next_ask` null. The entry: `status` `active`, `hold` 0, `priority` `important`, `trust` `owner`. `sources` has one more row: `source_id` = the source of this answer, `verified` 1. The new question is `answered`. `consumed` holds 2 `done` rows, one for each answer. No pending question of the entry is left.
- N3-D (N6, flag answer `Do not save`). A valid answer `Do not save` to the new question: `transition` `["proposed","rejected"]`; the entry is `rejected`; no `sources` row is added.
- N3-E (N6, one input for one question). The owner input that answered `Save as important` cannot answer the new flag question: `pa answer <new tag> --choice Save` with the quote of that first input is refused (exit 1) and changes nothing; the entry stays `proposed`. The test asserts exit 1 and the unchanged rows, not the reason word.
- N3-F (no flag, unchanged). A question with the reasons `["critical"]` only, answered `Save as important`: `transition` `["proposed","active"]`, `next_ask` null, entry `active`, `important`, `hold` 0 (S7-C).
- N3-G (other options, unchanged). `Do not save` on a `[critical, flag]` question rejects the entry and creates no new question.
- Not tested: a question with a conflict reason; an entry in the common file; `Save as critical` with a flag (R12: `level_move_not_built`); `autonomy_stats`; `content_hash`.

## 5. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. The S1 contract (word for word)

# Contract: Plot Armor S1 Foundation (`pa` binary)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has two parts. Part 1 fixes the S1 scope, the rulings, the test harness and the clauses of each step. Part 2 is a word-for-word extract of the approved low-level design (LLD). Part 2 is the rule text. If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

## 1. Product and scope

`pa` is one static Go binary (`CGO_ENABLED=0 go build ./cmd/pa`, module at the repo root, pure-Go SQLite). S1 builds these commands only:

`pa list`, `pa show`, `pa nightly --no-backup`, `pa hook prompt`, `pa hook post-tool`, `pa save`, `pa ask`, `pa answer`, `pa migrate plan`.

Not in S1, and never tested: printed hook blocks, `pa install`, the distiller, key moments, jobs, recall, receipts and deliveries, md sync of CLAUDE.md sections, level moves, `confirm`, `reject`, `set`, `end`, `restore`, `done`, `link`, handoff notes, the pane, `doctor`, backups, every nightly part other than claim recovery and spool replay. LLD section 9.7 must not be used beyond ruling R3.

## 2. Rulings (they add to Part 2)

- R1. There is no test-only command. Each step is observed through the commands that exist at that step.
- R2. Bootstrap: every `pa` command first creates what is missing of: the `PA_HOME` folder and the subfolders `stores/`, `spool/`, `logs/`, `migrate/`, `tmp/` (mode 0700), `config.json` with the G.3 defaults (mode 0600), and `stores/common.db` (mode 0600) with DDL part A and part B, the `projects` row of id 1 (`root` '', `prefix` 'ALL', `name` 'all projects', `project_key` 'common') and the `meta` rows `project_id` = '1', `prefix` = 'ALL', `project_key` = 'common'. An existing `config.json` is not rewritten. A project file is created only at the first write for that project.
- R3. Unknown session: a main-chat `hook prompt` or `hook post-tool` event for a sid with no `sessions` row creates a `chains` row (`chain` = the sid, `provisional` = 1) and the `sessions` row (`sid`, `chain`, `transcript` = `transcript_path`, `cwd`, `started_at`, `last_hook_at`). The project root comes from the `cwd` by 10.1. A root that is not yet in `projects` is registered (`root`, `prefix` by 10.1, `name` = the basename of the root, `project_key` by 1.3). A `chat_projects` row gives the chain that project with `role` 'primary'. The parent-folder case of 10.1 gives no project and no `chat_projects` row. The event logs `chain_provisional`.
- R4. `config.mode` default is `capture`.
- R5. Log rotation: before a line is appended, if `logs/events.jsonl` holds 10,000,000 bytes or more, it is renamed to `events.jsonl.1`, the older files move up by one (`.1` to `.2`, ... `.4` to `.5`), and the old `.5` is deleted. Every log file has mode 0600.
- R6. Spool `payload` = the row of the target table, keyed by its DDL column names (`session` gives a `sessions` row, `owner_input` gives an `owner_inputs` row).
- R7. `pa show <id> --json` prints one JSON object: every `entries` column by its DDL name (`id` = the id that was asked), plus `file` (the prefix of the file), `sources` (array of `{quote, source_id, source_kind, verified}`), `links` (array of `{from_id, to_id, type}` where the entry is on either side), `conflicts` (array of `{id, new_id, old_id, type, status}`), and `resolved_to` (2.2: the newest active successor through `replaces` links and `moved_to`, at most 10 hops; `null` when the entry has no successor).
- R8. An answer whose effect is a move to another store file (10.3) refuses in S1: exit 1, `status` `refused`, `reason` `level_move_not_built`. The question stays `pending`, no `consumed` row stays, and the entry does not change. S1 tests cover one such case only: `Only this project` on an entry of the common file.
- R9. `migrate/plan.json` keys: clause S7-M below.
- R10. Hidden tests are Python 3 standard library only.
- Time format: stored and logged times are UTC text `YYYY-MM-DDTHH:MM:SS.mmmZ`. With `PA_NOW=2026-12-02T10:00:00Z` the stored value is `2026-12-02T10:00:00.000Z`.
- Output form: exit 0 and exit 1 of a write command (`save`, `answer`) print exactly one JSON object on stdout. Exit 1 has `"status":"refused"` and `"reason"`. Exit 1 of `pa ask` has the reason word in stdout or stderr. For exit 2 and exit 3 the reason word (for example `no_session`, `no_project`, `unknown_id`) is in stdout or stderr. For these cases a test checks the exit code and that the word occurs in stdout + stderr, and nothing more about the form.
- Schema version: the version that the binary writes is `PRAGMA user_version` of 1 or more. A test reads it from a bootstrapped file and never assumes its value. Any command (reads too) that finds a store file with a higher `user_version` exits 3 and changes no store file.
- `pa list`: `--project ALL` lists the common file. With no `--status`, active entries are listed. Text output: one line per entry that starts with `- {id} [{kind}] ` and then the text (cut to 100 bytes). `--json`: one JSON array of objects with the keys `id, kind, text, why, priority, status, hold, trust, created_at`. Filters as G.1. An empty result is exit 0 (text: no entry line; JSON: `[]`). A test of `list` for project P asserts which entries of P are present; it does not assert that entries of the common file are absent.
- `pa nightly --no-backup`: exit 0, nothing on stdout. It runs claim recovery, then spool replay (limit 200 files). It logs one `nightly_part_skipped` line for each part it does not run. S1 tests seed claims with one target file only: a `claimed` row older than 30 s whose claim is in the `applied` table of a project store file becomes `done`; one that is in no file is deleted and logged `claim_released`; a row of 30 s or younger is not changed. Replay tests use the types `session` and `owner_input` only, and seed the `chains` row first.

## 3. Test harness rules (hidden and visible tests)

- Language: Python 3 standard library only (`unittest`, `subprocess`, `sqlite3`, `json`, `hashlib`, `tempfile`, `http.server`, `threading`). No pip package, no network other than 127.0.0.1.
- The binary under test is the file named by env `PA_BIN`. A test never builds it. A missing `PA_BIN` is a failed test.
- Hidden files live flat in the hidden folder: `run_step.py`, one helper module `pa_helper.py` (optional), and test files named `test_s<n>_<topic>.py`, where `<n>` is the step (1 to 7) whose clauses the file tests. A test of step n uses only commands that exist at step n (table in section 4) and passes on a binary in which steps 1 to n are built and later steps are missing.
- `run_step.py <n>` loads only `test_s<n>_*.py` from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error (exception) counts as FAIL. A test name holds only letters, digits and `_`. It exits 0 when at least one test ran and all passed; else 1. It prints no assertion text on the FAIL line.
- Each test makes a new temp folder T with `tempfile.mkdtemp()` and uses `os.path.realpath(T)` for every path. It removes T at the end.
- Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_NO_SPAWN=1`, `PA_EMBED_URL=http://127.0.0.1:9` (nothing listens) or the URL of a stub that the test starts on 127.0.0.1, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, and the caller's `PATH`. `CLAUDE_CODE_SESSION_ID`, `CLAUDE_CODE_ENTRYPOINT`, `PA_DISTILLER` are set only when the test needs them. `TMPDIR` is not passed. The cwd is a folder under T. Each run has a timeout of 30 s.
- T is under the system temp folder, which is a scratch root (B.5), so `PA_NOW` is honoured and no session counts as scratch.
- The live machine: no test reads or writes the real `~/.claude`, `~/.local/state/claude-handoffs`, `~/.local/state/plot-armor`, or the repo. A test of "no write outside PA_HOME" compares a listing (path, size, mode, mtime) of `T/claude`, `T/home` and the cwd before and after the run.
- Store rows are read and seeded with the Python `sqlite3` module on the files under `PA_HOME/stores/`, when no `pa` process runs. A test may insert rows into every table of 2.3 except the virtual table `entries_fts`, and must fill each NOT NULL column. A test never reads `entries_fts`. A test commits and closes its connection before the next `pa` run. To seed a project file, a test first lets `pa` bootstrap the common file, then creates the project file itself with the part A statements of 2.3 without `entries_fts`, the three `meta` rows, the `user_version` of the common file and mode 0600.
- A project root in a test is a folder under T made with `git init` (no remote, unless the test needs one), or a plain folder. `project_key` is computed by the 1.3 formula in the test.
- Transcript fixtures follow J.1 at `T/claude/projects/<slug>/<sid>.jsonl`; hook stdin follows J.2; `transcript_path` is that file. Record `timestamp` values and `PA_NOW` values of one test use one timeline, so "older than" is clear by at least 1 second.
- Log checks read `PA_HOME/logs/events.jsonl` line by line as JSON and look only at `ev` and the Appendix D fields. A privacy check asserts that the entry text, the quote and the prompt text do not occur in any log file.

## 4. Steps: commands that exist and clauses

| Step | Commands that exist at the gate of the step |
|---|---|
| 1 | `list`, `show` |
| 2 | + project context for `list` and `show` |
| 3 | + `nightly --no-backup` |
| 4 | + `hook prompt`, `hook post-tool` |
| 5 | + `save` (V1 to V4; no duplicate, conflict or question checks) |
| 6 | + full `save`, `ask` |
| 7 | + `answer`, `migrate plan` |

### Step 1: skeleton and store
- S1-A (R2, 1.3). After `pa list --project ALL` in an empty `PA_HOME`: exit 0; the folder tree, `config.json` and `stores/common.db` exist with the R2 modes and rows; `config.json` holds every G.3 key with its default (`mode` `capture`, `distill_daily_cap` 100, `usage_alert_share` 0.02, `meaning_search` true, `interactive_entrypoints` `["cli","claude-desktop"]`, `harness_scripted_owner` false, `export_vault` false, `export_common` false). The common file has every table of DDL part A and part B with the column names of 2.3, `journal_mode` `wal`, and `user_version` of 1 or more.
- S1-B (G.1, 2.2). `pa list --project ALL --json` prints `[]` on an empty store and the seeded active entries of the common file after a seed. `pa show ALL-D1 --json` prints the R7 object for a seeded entry. `pa show ALL-D9` for no such entry exits 2 with `unknown_id`. An unknown subcommand, or no subcommand, exits 2. `pa list` with no project context (no `--project`, no session, cwd in no registered project) exits 2 with `no_project`.
- S1-C (2.1). A store file with a wrong mode is set back to 0600 by the next command, and `mode_fixed` is logged. A store file with a higher `user_version` makes `list` and `show` exit 3, and no store file changes (compare `PRAGMA user_version` and the row counts).
- S1-D (Appendix D, R5). Every log line is one JSON object with the keys `ts`, `v`, `ev`, `sid`, `chain`, `project`; `ts` follows `PA_NOW`. Rotation follows R5: with a 10,000,001-byte `events.jsonl` and existing `.1` to `.5`, the next logged event leaves the old content in `.1`, the old `.4` content in `.5`, no `.6`, and the new line in a new `events.jsonl`. (A test makes an event with the S1-C mode fix.)
- S1-E (1.1). No command writes outside `PA_HOME`.
- S1-F. `.github/workflows/ci.yml` in the repo runs `go build ./cmd/pa` and `go test ./...`. (Hidden tests do not read the repo. The gate command runs `go vet` and `go test`.)

### Step 2: projects and ids
- S2-A (G.1 project context, 10.1). With a seeded `projects` row for root R (a `git init` folder) and a seeded project file `stores/<project_key(R)>.db`: `pa list --json` with cwd R or a subfolder of R lists that file's entries; `--project <PREFIX>` does the same from any cwd; a cwd in a `git worktree` of R resolves to R; an unknown `--project` exits 2.
- S2-B (2.2). `pa show D<n>` and `pa show <n>` resolve in the context project's file. A full id needs no context. A short id that the context file lacks exits 2 with `unknown_id`, and the output names the full ids that have that number in the common file.
- S2-C (R7, 2.2). `resolved_to` follows a seeded `replaces` link from an active entry to an archived one, a seeded `moved_to` into another file, and a chain of 3 hops; it is `null` for an entry with no successor.
- S2-D (2.1). A project file with a higher `user_version` makes every command exit 3.
- Not testable at step 2 (no command writes yet): prefix choice, registration, `project_key` of a new file, file creation at first write, entry numbering, ULID order, the schema upgrade. Steps 4 to 6 test them (S4-A, S5-D, S6-E). The schema upgrade has no test in S1: only one schema version exists.

### Step 3: nightly recovery
- S3-A (2.1 recovery, R1). The three claim cases of the `pa nightly` ruling in section 2.
- S3-B (2.1 spool, R6). A seeded `spool/<ulid>.json` with a `session` record and an `owner_input` record: after `pa nightly --no-backup` both rows exist, the file is gone, and `spool_replay` is logged.
- S3-C (idempotent). A spool record whose natural key already exists (`owner_inputs.source_id`, `sessions.sid`) adds no row and is no error. A typed `owner_input` record with the same `chain` and `text_sha` as an existing row within 5 s of its `ts`, under another `source_id`, adds no row.
- S3-D (limits, order). With 205 spool files, one run replays the 200 with the lowest ULIDs and leaves the 5 highest; a second run leaves none.
- S3-E. Each skipped nightly part is logged `nightly_part_skipped`; exit 0; stdout empty.

### Step 4: owner inputs (hooks)
- S4-A (R3, 10.1, 1.3). First `hook prompt` of a sid: the R3 rows exist; `projects.prefix` follows 10.1 (`lossless-handoff` gives `LH`, `capsule-corp` gives `CC`, `p` gives `PX`, a second root named `lossless-handoff` gives `LH2`); `projects.project_key` follows 1.3; `chain_provisional` is logged. A subfolder cwd gives the git root.
- S4-B (1.2). Every hook run prints nothing on stdout and exits 0, also for stdin that is not JSON. `PA_DISTILLER=1`: no store row changes, `distiller_guard_hit` is logged. A non-empty `agent_id`: no store row changes, one `hook` line with `result` `subagent`. `sessions.last_hook_at` = now after a main-chat `hook prompt`.
- S4-C (4.3 typed, 4.2). With `CLAUDE_CODE_ENTRYPOINT=cli`: `sessions.interactive` = 1 and one `owner_inputs` row: `source_id` `prompt:<prompt_id>`, `kind` `typed`, `confirmed` 0, `text_sha` = SHA-256 hex of `norm(words)`. Words: fenced code and `>` lines removed; control chars to spaces; each reserved string except `[q:` replaced by `[x]`; secrets masked `[REDACTED:<kind>]`. `paste_suspect` = 1 over 2,000 bytes or over 30 lines. A prompt that is empty after the rules, or starts with a `WRAPPER_PREFIXES` value, writes no row.
- S4-D (4.3 fail closed). `CLAUDE_CODE_ENTRYPOINT=sdk-cli`, or a transcript whose first user record starts with `PA-DISTILLER`: `interactive` = 0, no `owner_inputs` row, `owner_input_skipped` logged once per session. A later `cli` event of that session does not change the 0.
- S4-E (4.3 pop-up). `hook post-tool` for `AskUserQuestion`: one row per question, `source_id` `popup:<tool_use_id>:<i>`, `kind` `popup`, `words` = the answer, `labels` = the JSON array of chosen labels (`[]` for free text), `question` holds the question text, `confirmed` 0. `hook post-tool` for `Bash` writes no `owner_inputs` row.
- S4-F (2.1 spool). While another connection holds the write lock of the common file, `hook prompt` exits 0 inside 5 s, writes one `spool/<ulid>.json` (a JSON array, mode 0600) and logs `spool_write`. After the lock is free, `pa nightly --no-backup` writes the rows.
- The scan, confirm, revoke and quote lookup have no command at step 4. Step 5 tests them (S5-B, S5-C).

### Step 5: save core
Fixture: a J.1 transcript with a typed record (`origin.kind` `human`), `hook prompt` for it, then `pa save` with `CLAUDE_CODE_SESSION_ID`. Step 5 tests never assert on `ask`, `conflict`, `verifier.meaning`, `verifier.duplicate_of`, and never save two entries with shared content tokens.
- S5-A (4.3 session trust). No `CLAUDE_CODE_SESSION_ID` gives exit 2 `no_session`. A sid with no row, or `last_hook_at` more than 24 h before `PA_NOW`, gives exit 1 `session_not_live`. Nothing is stored.
- S5-B (V2, lookup, scan). A quote that is in a confirmed typed input gives `status` `proposed`, `verifier.quote_found` true, `source_id` `prompt:<id>`, `source_kind` `typed`; the hook row now has `confirmed` 1. A typed record that the hook missed is found by the inline scan (`source_id` `prompt:<promptId>`, or `tx:<uuid>` with no `promptId`). Rule or decision refusals, exit 1, with no new `entries` row, `id` null and `delivered` `never`: a quote only in assistant text, only in a pop-up question text, only in a subagent file, or in no record gives `quote_not_found`; a quote only in a paste-suspect message gives `quote_in_paste`.
- S5-C (4.3 revoke). A hook row whose transcript record has no `origin.kind` `human` never matches: the save is refused `quote_not_found`, the row is deleted, `owner_input_revoked` is logged. A session with `interactive` 0 has no owner input: the save is refused `quote_not_found`.
- S5-D (4.1, 4.7, 4.9, G.2, 2.2). A good save: exit 0, `id` `<PREFIX>-D1` then `-D2`, `file` = the prefix, `kind`, `priority` by 4.9 (`important` for a rule with no hard word; `normal` for a task), `hold` 0, `delivered` `now`, `reason` null. The project file `stores/<project_key>.db` now exists with mode 0600 and its `meta` rows. The `entries` row: `status` `proposed`, `trust` `owner`, `origin` `pa_save`, `tokens` (A.1, sorted, space-joined), `neg` (A.3); one `sources` row with `verified` 1. `--project <PREFIX>` writes the file of that project; `--scope all` writes `ALL-D<n>` into the common file with `hold` 1; an unregistered `--project`, `--scope all` with `--project`, and `--scope all` with kind task exit 2. A task with no quote has `trust` `claude`.
- S5-E (V1, V4). Exit 2: a missing `--quote` or `--why` for a rule, text over 300 bytes, a quote under 8 bytes, a bad `--kind`, 6 labels. Refused `reserved_text`: a reserved string in text or why. Refused `secret:<kind>`: a B.1 secret in text, why or labels, and in the quote of a task or dead end (for a rule or decision, V2 runs before V4 and stored owner words are masked (4.3), so a secret in the quote gives `quote_not_found`). Nothing is stored for each.
- S5-F (V3, 4.5). `verifier.support` and `verifier.flags` follow 4.5 and Appendix A: the LLD example gives `cover_q` 0.67, `novel_t` 0.67, `polarity` `match`, `quote_terms` 3, no flag. A `weak_support`, `short_quote` or `polarity_mismatch` save is stored with `hold` 1, the flag in `verifier.flags` and `delivered` `after_answer`. A rule whose quote has a hard word gets `priority` `critical` and `hold` 1.
- S5-G (Appendix D). Each save logs one `save` line; no log file holds the text, the why or the quote.

### Step 6: duplicates and questions
- S6-A (V5, 4.8). The same text (after the V5 normal form) or token Jaccard of 0.80 or more, same kind: `status` `duplicate`, `id` = the existing id, no new `entries` row. A project save that duplicates a common-file entry is a duplicate of it. A duplicate of a proposed hold-1 entry returns `hold` 1, `delivered` `after_answer` and that entry's pending question in `ask` (same `tag`). A duplicate of a seeded entry rejected inside 30 days gives `duplicate`, `delivered` `never`. A duplicate of a seeded archived entry gives a new entry.
- S6-B (V6, 4.6). Jaccard of 0.30 or more with other polarity, or the `numbers` rule: `status` `conflict`, `hold` 1, the G.2 `conflict` object, one `conflicts` row (`status` `open`), a question with reasons `["conflict"]` and the options `Use new`, `Keep old`, `Keep both`. `--replaces <id>`: type `replace`, reason `explicit`, options `Use new`, `Keep old`; a `--replaces` id that is a task or does not exist gives exit 2.
- S6-C (4.10, 3.2). Question rows and `ask`: a critical save gets the critical template with the exact text (`{md}` = `CLAUDE.md` for a root with no git remote, `{name}` = `projects.name`), options `Save as critical`, `Save as important`, `Do not save`, `strict` true. `--scope all` gets the all template, or the combined template when critical. A flag save gets the flag template, `strict` false. Every text ends with ` [q:<tag>]`, tag = 8 lower-case hex chars. A strict text is never cut (at most 1,300 bytes with 300-byte text, why and quote); a non-strict text is at most 700 bytes and holds the full entry text. `questions.chain` = the caller's chain. An entry has at most one pending question.
- S6-D (G.1 `ask`). `pa ask <question_id>` and `pa ask <tag>` print exactly the AskUserQuestion input object of G.1 (`header` `Plot Armor`, `multiSelect` false, each option `description` ''). A question that is not `pending` gives exit 1 `question_closed`.
- S6-E (4.7 meaning, J.4, 2.2). With a stub at `PA_EMBED_URL`: `verifier.meaning` `on`, one `entry_vecs` row; when the stub gives the same vector for two saves whose texts are no V5 duplicate, the second has the flag `near_duplicate:<id>` and `hold` 1. With no server: `meaning` `off`, `embed_fail` logged, the save still works. Question ids are ULIDs (26 chars) and grow in creation order under a fixed `PA_NOW`.

### Step 7: answer and migrate plan
Fixture for a pop-up answer: an assistant record with an `AskUserQuestion` tool use whose `input` is the `pa ask` output; the user record with the `tool_result` and `toolUseResult` (J.1); `hook post-tool` with the same `tool_response` (J.2). Fixture for a typed answer: an assistant text record, then a typed record and its `hook prompt`.
- S7-A (4.11 order). Each refusal is exit 1 with its reason and changes no row: the entry, the question (its status stays what it was) and the `consumed` rows are as before the command, and no new `consumed` row exists: `question_closed`, `wrong_chain` (another live chain), `quote_not_found`, `quote_used` (one owner input answers one question only), `question_not_shown`, `answer_not_bound`, `ambiguous_owner_words`, `answer_mismatch`. The "Required test cases" of 4.11 apply, except the harness opt-in case and each case that ends in an applied `Save as critical`.
- S7-B (strict). A strict choice applies only from a pop-up whose question text and option labels equal the stored question. Typed text "yes" for a strict question shown with full text gives `question_not_shown`. A pop-up with a shortened text gives `question_not_shown`.
- S7-C (4.12 effects). Applied (exit 0, `status` `applied`, `question_id`, `entry_id`, `transition`, `next_ask`): `Save as important` (entry active, important), `Do not save` (rejected), flag `Save` from chat text (active, trust `owner`, the answer added as a `sources` row with `verified` 1), conflict `Use new` (old archived, link `new replaces old`, conflict `use_new`), `Keep old` (new rejected, conflict `keep_old`), `Keep both`, and `Save for all projects` by pop-up on an entry already in the common file (active). Each applied answer: question `answered` with `answer` and `answer_source`; one `consumed` row (`command` `answer`, `target` `*`, `state` `done`); an `applied` row with that claim in the entry's file when that file is a project file; an `answer` log line. `transition` = `[status before, status after]` of the entry.
- S7-D (R8). `Only this project` by pop-up on a common-file entry gives `level_move_not_built` with the R8 effects.
- S7-E (R12). `Save as critical`, `All projects, critical` and `Only this project, critical`, applied by a valid pop-up, refuse with exit 1 `level_move_not_built` and the R8 effects (no entry, question or consumed change), because a critical entry lives in a CLAUDE.md section and md sync is a later stage.
- S7-M (12.1 to 12.3, B.4, J.6, R9). `pa migrate plan --from <folder>` reads every `<folder>/<key>/decisions.md`, exits 0 and writes `PA_HOME/migrate/plan.json` and `plan.md` (mode 0600). `plan.json`:

  ```json
  {"version":1,"from":"<folder>","ledgers":[{"key":"<folder name>","path":"<path of decisions.md>","sha256":"<hex of the file bytes>",
    "root":"<root from the header, or null>","prefix":"<10.1 prefix of the root name>","included":true,"skip_reason":null,
    "counts":{"form":{"act":0,"nowhy":0,"sup":0,"res":0},"kind":{"rule":0,"decision":0,"task":0}},
    "unparsed":[7],"duplicate_ids":[{"id":"D3","kept_line":4,"other_lines":[9]}],"stale_tasks":["D5"]}],
   "duplicate_rules":[{"ids":["AB-D1","CD-D4"]}],"active_projects":[],
   "fable_pass":{"entries":0,"calls":0,"cost_bound_usd":0.0}}
  ```

  `ledgers` is sorted by `key`. Line numbers are 1-based file lines. `counts` cover the lines that would be imported (the first line of a D number wins); `unparsed` = malformed lines (blank lines and lines that start with `#` or `<!--` are skipped, not unparsed). `included` is false with `skip_reason` `key_prefix` for the 12.1 key prefixes. Prefixes are unique over the plan (10.1 suffix rule, in `key` order). A ledger with no header has `root` null; no test asserts its prefix. `stale_tasks` = active tasks with a date more than 14 days before now. `duplicate_rules` = active rules of 2 or more included ledgers with token Jaccard of 0.80 or more, ids as `<prefix>-D<n>`. `cost_bound_usd` = 0.50 x `calls`, and `calls` = ceil(`entries` / 100); no test asserts `entries` or `active_projects` beyond their type. The J.6 sample gives form `act` 2, `sup` 1, `res` 1, `nowhy` 1; kind `rule` 1, `decision` 3, `task` 1; prefix `RX`. `plan.md` names each ledger path and prefix. Both files are masked: no B.1 secret of a ledger occurs in them.
- S7-N (read-only). After `migrate plan`: no file under `--from` changed (bytes and mtime), `projects` holds only id 1, no project file exists, no `entries`, `import_map` or `import_lines` row exists, and nothing outside `PA_HOME` changed.

## 5. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. LLD extract (word for word)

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

<!-- LLD lines 61-69 -->
### 1.2 Hooks

All hooks: command `pa hook <event>`, settings timeout 10 s. Common rules:
1. If env `PA_DISTILLER=1`: log `{"ev":"distiller_guard_hit"}`, exit 0, no output, no store write.
2. Subagent event (non-empty `agent_id`): no output except the 11.5 deny, no direct store write, one `hook` log line. Exception: PostToolUse and PostToolUseFailure still classify key moments and guard blocks (7.1, 8.1); a match is appended to the spool (2.1) with the parent session id. Its replay writes the `key_moments` or `guard_blocks` row and, for a key moment, queues a distill job for the parent session by the 7.2 rule.
3. Any internal error: log it, print nothing, exit 0.
4. A detached child is started with a new session (setsid), stdin, stdout and stderr on `/dev/null`, cwd `$PA_HOME` (probe P5).
5. Every main-chat hook event sets `sessions.last_hook_at` = now in the transaction it already runs (or in its spool record); `post-tool` and `post-tool-failure` write it only when the stored value is older than 1 hour.
6. Only a session with `sessions.interactive = 1` (4.3) gets a printed block, and only in `config.mode = "live"` (15.2); the rule and its one exception are in 5.2. The 11.5 deny is printed for any session.

<!-- LLD lines 95-137 -->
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

---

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


<!-- LLD lines 138-288 -->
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

<!-- LLD lines 329-332 -->
### 3.2 Always-ask rule (pop-up only)

An entry never becomes active as critical or in the common file, and an active entry never becomes critical or moves into the common file, without a strict pop-up answer (4.11) on that edge. This holds for every origin and every surface: `pa save`, `pa set`, `pa confirm` and `pa restore` return `asked` with the strict question and change nothing else; the pane refuses (`popup_needed`, 11.2). In the live store typed text never applies a strict option; only the harness opt-in (4.3) accepts it, in a scratch store. Imported entries become critical or common only through the review (12.4). `set --priority critical` is refused `not_allowed` for kind handoff and trust code (guard lines).


<!-- LLD lines 349-587 -->
## 4. Write path

### 4.1 `pa save`

```
pa save --kind rule|decision|task|dead_end --text "<1-300 bytes, general wording>"
        --why "<0-300>"                (1-300 for rule and decision)
        --quote "<8-300>"              (required for rule and decision)
        [--priority critical|important|normal] [--scope project|all] [--project <PREFIX>]
        [--replaces <id>] [--depends-on <id>]… (≤ 5) [--labels a,b] (≤ 5, each [a-z0-9-]{1,24})
        [--source claude|tool]         (dead_end without a quote: whose finding it is; default claude)
```

The session must be live (4.3). The target file follows 4.7. Output: one JSON object (G.2). Exit 0 for `proposed`, `duplicate` and `conflict`; exit 1 for `refused`; exit 2 for a usage error (a missing or bad argument, a limit or enum of this box, an unknown id, `--scope all` with `--project` or with a kind other than rule or decision, `no_project`).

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

### 4.4 Verifier, in order

V1 runs first. V2 to V4 only read. Before the lock, `pa save` embeds `text + "\n" + why` (9.4 call, timeout 2 s; a failure skips the meaning part and logs `embed_fail`) and reads the candidates of the other files (4.7). V5, V6, the id allocation, the insert and the `entry_vecs` row run in ONE `BEGIN IMMEDIATE` transaction of the target file, so two chats that save the same rule into one file at once get one entry and one duplicate (two saves into different files can both pass; the level sweep of 4.7 reports them). V5 and V6 compare the stored `entries.tokens` and `entries.neg`, so no tokenising happens inside the lock.

| # | Check | Result |
|---|---|---|
| V1 | Schema (4.1 limits, enums), cleaning (4.2) | usage error exit 2; reserved text → `refused`, `reserved_text` |
| V2 | Quote in owner words (4.3) | rule/decision: miss → `refused`, `quote_not_found`; match only in a paste-suspect message → `refused`, `quote_in_paste` (pasted text creates only dead ends); task/dead_end with no match → trust claude (or tool); with a match only in a paste-suspect message → trust tool |
| V3 | Text follows from quote (4.5); `near_duplicate`, `md_duplicate`, `md_conflict` (4.7) | flags |
| V4 | Secret scan (B.1) on text, why, quote, labels | `refused`, `secret:<kind>` |
| V5 | Duplicate (4.7) | table 4.8 |
| V6 | Contradiction (4.6) | conflict record |

Nothing is stored for a refusal; the log holds reason and lengths only.

Trust: a verified quote in owner words, not paste-suspect → `owner` (source row: kind of that owner input, `verified = 1`); an unmatched quote of a task or dead end is stored as a source with kind `claude` or `tool`, `verified = 0`; no quote or `--source claude` → `claude`; `--source tool` → `tool`; guard capture → `code`; migration → `imported`; handoff → `claude`. When the owner accepts a flagged entry (4.12), the answer's source id is added to `sources` (`verified = 1`, kind typed, popup or pane) and trust becomes `owner`.

### 4.5 Text-follows-from-quote check (V3)

Code only, using Appendix A. `Q` = content tokens of the quote, `T` = content tokens of the text.

| Flag | Condition |
|---|---|
| `short_quote` | `|Q| < 2` |
| `weak_support` | `|T| = 0`, or `|Q ∩ T| / |Q| < 0.50` (when `|Q| > 0`), or `|T \ Q| / |T| > 0.70` |
| `polarity_mismatch` | `polarity(quote) ≠ polarity(text)` (A.3) |

A flagged entry gets hold 1 and the flag question. Flags never refuse. Example: quote "never put Claude traces in git", text "No Claude traces in commits, PRs, tags or releases": Q = {claud, trac, git}, T = {claud, trac, commit, pr, tag, releas}; 2/3 = 0.67 ≥ 0.50; 4/6 = 0.67 ≤ 0.70; both negative → no flag.

V3 is a word-overlap check, not a security control; the strict pop-up (3.2) and the "(proposed)" mark are the controls. Calibration: Stage 1 S1-e; only the 0.50 and 0.70 thresholds may change, by a signed-off LLD amendment.

### 4.6 Contradiction check (V6)

- V6 runs only when the new entry is a rule or a decision. Candidates: entries of kind rule or decision with status active or proposed, in the candidate set of the save (4.7).
- Explicit: `--replaces X` → conflict type `replace`, reason `explicit`. X must be a rule or decision, active or proposed, and in the candidate set (else exit 2). An explicit conflict wins over a detected one.
- Detected: content-token Jaccard J ≥ 0.30 and either polarity differs (reason `polarity`) or both have number tokens, the number sets differ, and the Jaccard of non-number tokens ≥ 0.50 (reason `numbers`).
- One conflict per save: highest J, ties newest.
- The new entry is stored proposed with hold 1 and a conflict question; the outcomes are in 4.12. Conflict records come only from a save.
- `restore` and a move run the detected test only, against the candidate set the entry would have after the change: a hit refuses the command with `conflicts_with:<id>` and nothing changes (the owner ends one of the two entries first).

### 4.7 Target file, candidate set and the duplicate check (V5)

- **Target file** of a save (the one rule; also used by `handoff write` without `--scope`): `--scope all` → the common file; else `--project <PREFIX>` → that project's file (any registered project, also one outside the chain's scope set: a decision about project B made in a chat of project A goes into B's file, and B's chats see it at their next message, 5.4); else the file of the chain's primary project; a chain with no primary project → exit 2 `no_project`. The priority then sets the level (10.3).
- **Candidate set** for V5 and V6. Project target T: T's file + the common file. Common target: V5 over the common file + every project file; V6 over the common file + the file of the chain's primary project. For the text check: the unmarked lines of the user Plot Armor section, and of T's section for a project target.
- **Duplicate (V5):** a candidate of the same kind whose `norm` text is equal after removing every char that is not a letter, digit or space, or whose token Jaccard ≥ 0.80. Compared with every status. If several match, precedence: active, then proposed, then rejected within 30 days, then archived; ties newest. A verified owner quote attached to an `imported_unverified` match is added as a source and clears the marker.
- **Across levels.** A project save that duplicates a common-file entry → `duplicate` of that entry (it already holds everywhere). A common save whose only duplicates are active entries of project files is not a duplicate: it continues to its `all` question (3.2), which lists those ids (`Also replaces:`); the strict answer archives them with `moved_to` = the new id (a merge, 10.3).
- **Meaning part** (owner decision on store meaning search). The 5 candidates (active or proposed, same kind) with the highest cosine against the save's vector are merged with the 5 best word candidates (Jaccard order) by RRF (9.5). The V5 rule above still decides `duplicate`. If the top merged candidate is not a V5 duplicate and its cosine is ≥ 0.90, the save gets the flag `near_duplicate:<id>`. Without a vector (Ollama down) only the word part runs. S1-e calibrates 0.90.
- **Unmarked md lines** (the weaker text check, owner decision Q1): a line inside a Plot Armor section with no valid `<!-- pa:{id} -->` marker (the owner wrote it) is compared as text. A V5 match gives the flag `md_duplicate:<file>:<line>`, a V6 hit the flag `md_conflict:<file>:<line>`. These flags hold the entry (flag question); they never refuse and never open a conflict record.
- **Level sweep** (nightly): pairs of active V5 duplicates in different files are logged `level_duplicate`; `pa doctor` reports the count. Nothing changes.

### 4.8 Save result table

| Case (first match wins) | status | hold | delivered | ask |
|---|---|---|---|---|
| V1 reserved text, V2, V4 | `refused` | – | `never` | null |
| distiller line that matches a rejected or archived entry | (line dropped, logged `distill_drop`) | – | – | – |
| duplicate of active, or proposed hold 0 | `duplicate` | – | as the existing entry | null |
| duplicate of proposed hold 1 | `duplicate` | 1 | `after_answer` | its pending question |
| duplicate of an entry rejected in the last 30 days, unless the save has a verified owner source newer than the rejection | `duplicate` | – | `never` | null |
| duplicate of archived (pa save), or of a rejected entry not caught above | new entry, continue below | | | |
| conflict | `conflict` | 1 | `after_answer` | conflict question |
| critical, or common file (3.2) | `proposed` | 1 | `after_answer` | critical / all / critical + all question |
| any flag | `proposed` | 1 | `after_answer` | flag question |
| else | `proposed` | 0 | `now` | null |

`delivered: now` = other chats whose scope set holds the target file see it at their next message (5.4); the saving chat sees it at its next start block. `pa save` never returns `active`. Distiller questions: at most 10 pending per project; a further line that needs a question is stored proposed with hold 1 and no question, and `pa nightly` creates its question when a slot is free.

### 4.9 Default priority

`--priority` wins. Without it: critical if kind rule and `has_word(quote, w)` for a hard word (A.2); important for any other rule or decision; normal for task and dead_end.

### 4.10 Questions

An entry has at most one pending question (a command that would ask a second one returns the pending one, result `asked`). Its reasons are the entry's open reasons in this order: conflict, critical, all, flag; the template is that of the first reason (critical and all together use the combined one). An answer of a strict option also settles `flag`. Every question text ends with ` [q:{tag}]` (2.2). A question lives in the file of its entry; a question with no entry lives in the file of its project (`demote`, `level_full` of a project level, `md_target`) or in the common file (`link`, `linked_full`, `usage`, `operation`, `level_full` of a common level).

**Size.** A strict question (`strict = 1`: critical, all, critical + all, review, review_level, operation) is never cut: entry text, why and quote are shown in full (owner decision 3), and the longest is at most 1,300 bytes (fixed text with ids and `Also replaces` ≤ 340, + 3 × 300). In other questions the entry text, the ids and the tag are never cut; why, quote, old text, old why and each flag detail are cut to 120 bytes; `{name}` to 40; if the text is then over 700 bytes, `old_why`, `why`, `quote`, `old_text` are cut further, in that order, each down to `…` if needed (always possible: the rest is at most 460 bytes). Every question has 2 to 4 options (the AskUserQuestion limit). `{quote}` = the entry's newest verified source quote, else its newest source quote, else `none`. `{md}` = the project's md file (10.4). `Also replaces: {ids}` (cut to 120) is added before the tag only when 4.7 found project duplicates.

| Reasons | Text template | Options (proposed entry / active entry) |
|---|---|---|
| conflict | `{new} conflicts with {old}. Old: "{old_text}" (why: {old_why}). New: "{new_text}" (why: {why}; your words: "{quote}"). Which stays? [q:{tag}]` | `Use new`, `Keep old`, `Keep both` (contradiction only) |
| critical | `Save {id} as critical? It goes into the Plot Armor section of {md} for every chat of {name}. "{text}" (why: {why}; your words: "{quote}") [q:{tag}]` | `Save as critical`, `Save as important`, `Do not save` / `Save as critical`, `Keep as it is` |
| all | `Save {id} for all your projects? It goes into the start block of every chat. "{text}" (why: {why}; your words: "{quote}") [q:{tag}]` | `Save for all projects`, `Only this project`, `Do not save` / `Save for all projects`, `Keep as it is` |
| critical + all | `Save {id} as a critical rule for all your projects? It goes into ~/.claude/CLAUDE.md and reaches every Claude Code run, also subagents and headless runs. "{text}" (why: {why}; your words: "{quote}") [q:{tag}]` | `All projects, critical`, `All projects, important`, `Only this project, critical`, `Do not save` / `All projects, critical`, `Keep as it is` |
| flag | `Save {id}? Check: {flags}. Your words: "{quote}". Text: "{text}". Why: {why} [q:{tag}]` ({flags}: the flag names joined by `, `; `near_duplicate`, `md_duplicate` and `md_conflict` add the other id or `{file} line {n}` and its text) | `Save`, `Do not save` |
| review (12.4) | `Review {id} ({kind}): "{text}" (why: {why}) [q:{tag}]` | `Critical`, `Important`, `Normal`, `End` |
| review_level (12.4) | `Should {id} hold for all your projects? "{text}" (why: {why}) [q:{tag}]` | `All projects`, `Only this project` |
| md_target (10.4) | `{name} has a git remote. Critical rules of {name} go into a marked section of CLAUDE.md, which is committed with the repo and can be public. Use CLAUDE.local.md (this machine only) instead? [q:{tag}]` | `CLAUDE.local.md`, `CLAUDE.md` |
| demote (5.2) | `The Plot Armor start block for {name} is full ({ni} important entries not shown). Close stale tasks or demote entries now? [q:{tag}]` | `Show me the list`, `Not now` |
| level_full (3.3) | `The {level} list of {name} is full ({used} of {cap} bytes). Demote or end an entry before {id} can be added? [q:{tag}]` | `Show me the list`, `Not now` |
| linked_full (5.2) | `The Plot Armor index of linked project {name} does not fit in this chat ({k} entries shown only as a count). Show the list now? [q:{tag}]` | `Show me the list`, `Unlink {name}`, `Not now` |
| link (10.2) | `This chat works mostly in {name}. Link it? [q:{tag}]` | `Link {name}`, `Do not link` |
| usage (7.6) | `The distiller used {x}% of the weekly limit in its first week (target: at most 2%). Look at the numbers together now? [q:{tag}]` | `Show me the numbers`, `Not now` |
| operation (15.3) | `Plot Armor: {op_text} Proceed? [q:{tag}]` | `Proceed`, `Do not proceed` |

**Chain of a question** (`questions.chain` at creation):

| Question | `chain` |
|---|---|
| conflict, critical, all, flag from `pa save` or `pa set`; review, review_level (from `pa migrate review`); md_target; operation | the caller's chain |
| link, linked_full | the chain it is about |
| any question made by the distiller or `pa nightly`; demote, level_full, usage | NULL |

**Visible questions.** A chain X sees a pending question when its file is in X's scope set (operation and usage questions: every chain) and its `chain` is X, NULL, or dead. Chain C is dead when it has a newer chain from `clear` (9.7 rule 7), or every session of C has `ended_at` set or `last_hook_at` older than 24 hours. `pa nightly` writes `chain` NULL for questions of dead chains, and `moot` for `link` and `linked_full` questions of dead chains. So a question survives `/clear` and a closed chat: it shows in the next chat of its project.

**No question expires.** A question stays `pending` until an answer is applied or it becomes `moot`. The waiting section (5.2 section 3) and the per-message block (5.4 item 2) show the oldest (by `asked_at`) visible pending question, so a held critical rule stays visible until the owner answers.

**Moot.** A pending question becomes `moot` (`answered_at` = now, `answer` NULL, `answer_source` = the source of the change) in the same transaction as any change, by a path other than its own answer, of: its entry (a status edge, a priority change or a move), either entry of its conflict (a status edge), or (link, linked_full) the chain's role for that project. **The conflict closes only when the change is a status edge of one of its two entries**: `keep_old` if the new entry was rejected, else `moot` (with `closed_at` and `close_source`). A priority change or a move leaves the conflict open. If the old entry of the conflict is in another file, readers treat the question as moot as soon as that entry is no longer active or proposed, and the next write transaction of the question's file (or `pa nightly`) writes it. If its entry is still proposed with hold 1, the remaining reasons are: conflict (if its conflict is still open), critical (priority critical), all (entry in the common file), flag (if the moot question had it). Remaining reasons → a new question (4.10 order, same chain value); none → hold 0 (3.1).

### 4.11 `pa answer`: binding the owner's words to one option

`pa answer <question_id|tag|entry id|Cn> --choice "<option label>" --quote "<owner words>"`. The quote (2 to 300 bytes) only locates the owner input (4.3) in the caller's chain. All tests below run on the **full words of that owner input**, never on the quote. One owner input answers at most one question in total (`consumed` key `(source_id, 'answer', '*')`).

**Strictness is judged on `--choice`.** Strict options: `Save as critical`, `Save for all projects`, `All projects, critical`, `All projects, important`, `Only this project, critical`, review `Critical`, review_level `All projects`, operation `Proceed`.

**Shown record** = an assistant record of the caller's chain, older than the owner input, whose text or AskUserQuestion input holds `[q:{tag}]` and, if the template shows `{text}` or `{new_text}`, `norm` of that full entry text. For a strict choice only an AskUserQuestion input whose question text equals `questions.text` byte for byte (after 4.2 step 1 on both sides) and whose option labels equal `questions.options` is a shown record; so the owner saw the exact text, why and quote that will be delivered (owner decision 3). A `deliveries` row or a start block never counts: it reaches the model, not the owner. The model gets the exact pop-up input from `pa ask <qid>` (G.1).

**Order of checks.** The first failure is the result. The order is the same for every source:
1. `question_closed`: the question is not `pending`.
2. `wrong_chain`: the question's `chain` is set, not dead (4.10), and not the caller's chain.
3. `quote_not_found`: the quote matches no confirmed owner input of the caller's chain (4.3 lookup).
4. `quote_used`: that input has already answered a question.
5. `question_not_shown`: no shown record of this question is older than the input. A pop-up answer must be an answer to a shown record (its own pop-up). For a strict choice a typed source is always refused here; only the harness opt-in (4.3) accepts a chat-text shown record.
6. `answer_not_bound`: a pop-up answer (label or free text) is bound to its own pop-up. A typed answer is bound when the newest assistant record before the input that holds any `[q:` tag is a shown record of this question, or when the words name the entry as `D<n>` or `PREFIX-D<n>` (`id_in`; a written prefix must match). A bare number counts only as the first token after a phrase matched in step 7; a tag typed by the owner does not bind.
7. `ambiguous_owner_words`: the option is the chosen label of a pop-up label answer; otherwise `choose(words, question type)`:
   a. W = `norm(words)` with each of `,.;:!?"()` turned into a space and spaces collapsed; labels and words are prepared the same way.
   b. If W equals one label, that option.
   c. Else match the phrases of this question type (its labels and the words of each option, table below) longest first with `has_word`, and delete each matched span before the next phrase. Exactly one option must be found; else refused.
   d. If the option is not a negative option (`Do not save`, `Keep as it is`, `Do not link`, `Do not proceed`, `Not now`) and a list N token (A.2) remains after the deletions, refused.
8. `answer_mismatch`: the option is not `--choice` (case-insensitive).

Then the option is applied (4.12). On a refusal the model asks again with a pop-up. A pane `answer` (11.2) skips this section for non-strict options and is refused `popup_needed` for a strict option.

Words per question type (each label is also a phrase; ACC = `yes`, `ok`, `okay`, `confirm`, `approve`, `accept`, `save`; REJ = `no`, `don't`, `do not save`, `don't save`, `reject`, `discard`; ONLY = `only this project`, `this project only`, `project only`; KEEP = `no`, `keep`, `keep it`, `leave it`):

| Question type | Option: words |
|---|---|
| critical | `Save as critical`: ACC · `Save as important`: `important` · `Do not save`: REJ · `Keep as it is`: KEEP |
| all | `Save for all projects`: ACC · `Only this project`: ONLY · `Do not save`: REJ · `Keep as it is`: KEEP |
| critical + all | `All projects, critical`: ACC · `All projects, important`: `important` · `Only this project, critical`: ONLY · `Do not save`: REJ · `Keep as it is`: KEEP |
| flag | `Save`: ACC · `Do not save`: REJ |
| conflict | `Use new`: `use new`, `new one` · `Keep old`: `keep old`, `old one` · `Keep both`: `keep both`, `both` |
| link | `Link {name}`: `yes`, `ok`, `okay`, `link` · `Do not link`: `no`, `don't`, `do not link`, `don't link`, `no link` |
| demote, level_full, linked_full, usage | `Show me the list` / `Show me the numbers`: `yes`, `ok`, `okay`, `show me`, `list` · `Unlink {name}`: `unlink` · `Not now`: `no`, `not now`, `later` |
| md_target | `CLAUDE.local.md`: `local` · `CLAUDE.md`: label only |
| review, review_level, operation | labels only |

Required test cases (each names how the question was shown):
- Shown as a pop-up; the owner picks "Other" and types "no, do not save that"; quote "save that"; choice `Save as critical` → `answer_mismatch`.
- Shown only in the start block; the owner types "yes, run 17 more iterations"; choice `Save as critical` → `question_not_shown`.
- Shown as chat text "Continue with the refactor? [q:7f3a9c21]" (no entry text), a flag question; the owner types "yes"; choice `Save` → `question_not_shown`.
- Shown as chat text with its tag and full text, a critical question; the owner types "yes"; choice `Save as critical` → `question_not_shown` (strict). A flag question shown the same way, choice `Save` → applied.
- Shown as a pop-up whose question text has a shortened why; the owner picks `Save as critical` → `question_not_shown` (not a shown record for a strict choice).
- Shown as a pop-up; "Other" with "yes" → applied; with "show me the rule first" or "see the link I sent" → `ambiguous_owner_words`.
- A critical + all question shown as a pop-up; "Other" with "is this really critical?" → `ambiguous_owner_words`.
- Each label typed alone in "Other" → that option. "check the token" → no `ok` match.
- Harness opt-in, scratch store: a critical question shown as chat text with full text; the owner types "yes" → applied.

### 4.12 Option effects

Every applied answer: question `answered`, `answered_at`, `answer`, `answer_source`, a `consumed` row (2.1 claim), log `answer`, and `autonomy_stats` per 3.4. An accepted flagged entry also gets the answer as a verified source and trust `owner` (4.4). A result `status` is `applied`; `next_ask` names the next pending question of that entry, if any. A cap check (3.3) that fails leaves the question pending, consumes nothing, and returns `refused` `level_full` with a `level_full` question.

| Reason | Option | Entry | Other effects |
|---|---|---|---|
| critical | Save as critical | active, critical (project md section) | `PROJECT_MD_MAX` check; md sync |
| critical | Save as important | active, important | – |
| critical, all, critical + all | Keep as it is (active entry) | unchanged | – |
| all | Save for all projects | active in the common file (a move if it is in a project file, 10.3) | `COMMON_MAX` check; `Also replaces` entries archived with `moved_to` |
| all | Only this project | active in a project file (a move into the primary project of the entry's `created_chain`, for a distiller entry the chain of its window, if it is in the common file; no primary project → refused `no_project`) | – |
| critical + all | All projects, critical / All projects, important / Only this project, critical | as the two rows above, with priority critical / important / critical | `USER_MD_MAX` / `COMMON_MAX` / `PROJECT_MD_MAX` check; md sync |
| any entry question except review, proposed entry | Do not save | rejected | – |
| flag | Save | active (priority and file as saved; never critical or common, whose question comes first, 4.10) | – |
| conflict | Use new | the next reason's question if one remains, else active | old: archived (rejected if it was proposed); link `new replaces old`; conflict `use_new` |
| conflict | Keep old | rejected | conflict `keep_old` (every conflict answer also sets `closed_at` and `close_source`) |
| conflict | Keep both | the next reason's question if one remains, else active | conflict `keep_both`; the old entry is unchanged |
| review | Critical / Important / Normal | priority set (Critical: `PROJECT_MD_MAX` check) | `status_source` = the answer; `imported_unverified` stays; then a `review_level` question if 12.4 says so |
| review | End | archived | – |
| review_level | All projects | moved into the common file (a merge, 10.3) | `USER_MD_MAX` or `COMMON_MAX` check |
| review_level | Only this project | – | – |
| md_target | CLAUDE.local.md / CLAUDE.md | – | `projects.md_file` set; md sync moves the section (10.4) |
| demote, level_full, linked_full | Show me the list | – | the result lists open tasks unchanged for 14 days and the entries of the full level or index, oldest first |
| usage | Show me the numbers | – | the result prints the 7.6 numbers per day |
| demote, level_full, linked_full, usage | Not now | – | – (5.2 step 3 may create a new `demote` question after 7 days) |
| linked_full | Unlink {name} | – | `chat_projects` role declined |
| link | Link {name} / Do not link | – | `chat_projects` role primary (first link) or linked / declined |
| operation | Proceed / Do not proceed | – | the waiting command may run once (15.3) / – |

`pa confirm <id>` on an entry with a pending question = `pa answer` of that question with its first option and the same quote (4.11 applies, so a strict first option needs a pop-up answer); on a conflict question it is refused `answer_needed`. `pa reject <id>` (or pane `reject`) on such an entry is the reject edge; the question becomes `moot` (4.10).


<!-- LLD lines 872-877 -->
### 10.1 Project detection and prefix

- Root: `git -C <cwd> rev-parse --path-format=absolute --git-common-dir` (timeout 2 s). If the output ends in `/.git`, root = the output without `/.git` (all worktrees of a repo share it). Otherwise (bare repo, submodule) root = `git rev-parse --show-toplevel`. If git fails, root = `cwd`.
- Parent folder: `cwd` not in a git repo and at least 2 direct child folders are git repos (example `~/CodeBase`) → the chain starts with no project.
- Prefix of a new project: the upper-case first letters of the name parts split on `-`, `_`, `.`, space, letters only (`lossless-handoff` → `LH`, `capsule-corp` → `CC`). If shorter than 2, the first 3 letters of the name; if the name has only 1 letter, that letter + `X` (`p` → `PX`). If the name has no letter, `PRJ`. A base longer than 4 letters is cut to 4. If taken (or `ALL`), append 2, 3, … 99 (total length ≤ 6). The prefix never changes once an entry exists (migration lets the owner choose first).


<!-- LLD lines 882-895 -->
### 10.3 Levels and moves (owner decision Q1)

| Level | File | Priority | Delivered by | Cap (3.3) |
|---|---|---|---|---|
| all projects, critical | common | critical | the Plot Armor section of `$PA_CLAUDE_HOME/CLAUDE.md` (10.4) | `USER_MD_MAX` 2,000 |
| all projects | common | important, normal | start block section 5 of every interactive main chat | `COMMON_MAX` 1,500 |
| one project, critical | project | critical | the Plot Armor section of the project's md file (10.4); start block section 4 where it is not md-delivered | `PROJECT_MD_MAX` 5,200 |
| one project | project | important, normal | start block index of the project's chats; index lines in chats that link the project | adaptive steps (5.2) |

- No entry is at two levels: V5 checks the other levels on every save (4.7). The common file holds only rules and decisions (`--scope all` with another kind → exit 2).
- **Moves.** `pa set <id> --scope all` asks the `all` question (strict, 3.2); its answer moves the entry. `pa set <id> --scope project` moves a common-file entry into the file of the chain's primary project; `pa set <id> --project <PREFIX>` moves a project entry to another project (a wrong destination). A move writes a new entry in the target file (next number; same kind, text, why, priority, status, hold, trust, labels, `imported_unverified`, `created_at`; sources copied; origin `move`) and archives the old row with `moved_to` = the new id, by the 2.1 cross-file write, after the cap check (3.3) and the 4.6 restore test. References to the old id resolve through `moved_to` (2.2). A pending question of the old entry becomes `moot`; the new entry gets a new question if a reason remains (4.10). A `set` move of an active critical entry is refused `demote_first`: the owner demotes it, moves it, and makes it critical again at the new level (strict).
- **Merge** = a move into the common file whose strict answer also archives the project duplicates listed in its question (`Also replaces`, 4.7) with `moved_to` = the new id.

### 10.4 CLAUDE.md sections

<!-- LLD lines 999-1024 -->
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


<!-- LLD lines 1213-1275 -->
## Appendix A. Text rules (V3, V5, V6, score, polarity)

A.1 Tokens: apply `norm`; delete `'` between two letters (`don't` → `dont`); split on every char that is not a Unicode letter or digit; drop 1-char tokens that are not digits; drop stop words; stem (A.4). Number token = all digits. Content tokens = what is left, minus list N (removed after stemming, so `stops` → `stop` is removed).

A.2 Lists.
- Stop words: `a an the and or but if then else of to in on at by for with from into onto as is are was were be been being it its this that these those there here we you i me my our your he she they them their his her us so too very just also only all any each every some more most other such than can could should would will shall may might have has had having do does did done doing get got put make made let please ok okay yes go ahead now when what which who how why where about up down out over under again one thing things way like want need`.
- List N (polarity): `never not no dont doesnt didnt isnt arent wont cannot cant without stop avoid forbid forbidden none nothing nobody nowhere neither nor`.
- Hard words (4.9), matched with `has_word`: `never`, `always`, `must`, `hard rule`, `no exception`, `do not`, `don't`, `every time`.

A.3 `polarity(s)` = negative if any token of s (A.1 before stop-word removal) is in list N, else positive.

A.4 Stemmer, in order: (1) `ies` → `y`; (2) else strip a final `s` if the token has 3+ chars and does not end in `ss`; (3) strip `ing`, else `ed`, if 3+ chars remain; (4) strip a final `e` if 3+ chars remain. Examples: traces → trac; trace → trac; releases → releas; commits → commit; prs → pr; claude → claud.

A.5 Jaccard = |A ∩ B| / |A ∪ B| of content-token sets; 0 if both are empty.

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

B.3 Transcript records (`segments`): only records of type `user` or `assistant` with a `message` object. User records with `isMeta` or `isCompactSummary` are skipped. User: `text` blocks (or string content) joined with newlines form the typed text, after removing `<system-reminder>.*?</system-reminder>` (dot matches newline) and trimming; kept only if not empty and not starting with a `WRAPPER_PREFIXES` value: `<task-notification`, `[SYSTEM NOTIFICATION`, `<command-name`, `<local-command`, `<command-message`, `<command-args`, `Caveat:`, `<artifact-content-authored-by-others`, `<bash-input>`, `<bash-stdout>`, `<bash-stderr>`, `This session is being continued`. Each `tool_result` block is a `tool` segment (text of string content, or the joined `text` fields of a list). Assistant: `text` blocks form the assistant text; each `tool_use` block is a `tool` segment `"<name> <input as compact JSON>"`. Pop-up pairs: `QA_RE` = `"([^"]*)"="([^"]*)"` over the AskUserQuestion result text: group 1 = question, group 2 = answer.

B.4 Grammars. `DATE` = `\d{4}-\d{2}-\d{2}`. G1 (decisions line), tried in this order after trimming (blank lines and lines starting `#` or `<!--` are skipped):
- `res`: `^- D(\d+) \[(DATE)\] RESOLVED \[(DATE)\]: (.+?) \| was: (.+)$`
- `sup`: `^- D(\d+) \[(DATE)\] SUPERSEDED by D(\d+) \[(DATE)\]: (.+?) \| because: (.+)$`
- `act`: `^- D(\d+) \[(DATE)\] (.+?) \| why: (.+)$`; else `nowhy`: `^- D(\d+) \[(DATE)\] (.+)$`
- tag at the start of the act/nowhy text: `^\[(rule|decision|task)\] `; a line whose text (after the tag) matches `^(?:SUPERSEDED|RESOLVED|[A-Z]{2,}(?: \[|:| \d{4}-\d{2}-\d{2}))` is malformed; an id < 1 is malformed.
G2 (recall hit id): `^([A-Za-z0-9_-]+)(?:/([A-Za-z0-9_-]+))?:(\d+)$` = session prefix, optional agent prefix, line number.

B.5 Scratch sessions: scratch roots = `/tmp`, `/private/tmp`, `/var/folders`, `/private/var/folders`, `$TMPDIR` (real paths). A session is scratch if its `cwd` or its project root is under a root, or the basename matches `^(lhbench|lhoo)-[0-9]{8}T[0-9]{6}-|^handoff-canary-`. If `PA_HOME` itself is under a scratch root (tests), nothing is skipped.

B.6 `chunk_text(text, 1500)`: trim; ≤ 1,500 → one chunk. Else split on blank lines into paragraphs; a paragraph over 1,500 splits on `(?<=[.!?])\s+` into sentences, and a sentence over 1,500 is cut into 1,500-char pieces. Pieces are packed greedily, joined with a blank line, while the chunk stays ≤ 1,500. Chunks under 20 chars are dropped. Text is masked before chunking.


<!-- LLD lines 1309-1339 -->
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


<!-- LLD lines 1353-1420 -->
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

### G.2 `pa save` output

```json
{"status":"proposed|duplicate|conflict|refused","id":"LH-D131","kind":"rule","priority":"critical","file":"LH",
 "hold":1,"delivered":"now|after_answer|never",
 "ask":{"question_id":"01J…","tag":"7f3a9c21","text":"…","options":["…"],"reasons":["critical"],"strict":true},
 "conflict":{"id":"C12","with":"LH-D120","old_text":"…","old_why":"…","type":"contradiction"},
 "verifier":{"quote_found":true,"source_id":"prompt:…","source_kind":"typed","paste_suspect":false,
   "support":{"cover_q":0.67,"novel_t":0.67,"polarity":"match","quote_terms":3},"flags":[],"duplicate_of":null,
   "meaning":"on|off"},
 "reason":null}
```

`file` is the target file's prefix (`ALL` for the common file). `ask` and `conflict` are null when absent; `id` is the existing id for a duplicate and null for a refused save.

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


<!-- LLD lines 1437-1452 -->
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

<!-- LLD lines 1454-1458 -->
- PostToolUse Bash: `+ "tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":"…"},"tool_response":{"stdout":"…","stderr":"","interrupted":false}`
- PostToolUse AskUserQuestion: `+ "tool_name":"AskUserQuestion","tool_use_id":"toolu_2","tool_input":{"questions":[…as J.1]},"tool_response":{"questions":[…],"answers":{"<question>":"<label>"}}` (C3)
- PreToolUse: `+ "tool_name":"Bash|Write|Edit|Task|Agent","tool_use_id":"toolu_4","tool_input":{…}` (Task/Agent: `{"prompt":"…","description":"…"}`; C23).
- PostToolUseFailure: `+ "tool_name":"Bash","tool_use_id":"toolu_3","tool_input":{"command":"…"},"error":"PreToolUse:Bash hook error: BLOCKED by dcg …","is_interrupt":false` (C1)
- PreCompact: `+ "trigger":"auto|manual","custom_instructions":""`

<!-- LLD lines 1464-1464 -->
**J.4 Embed stub.** `POST $PA_EMBED_URL/api/embed` with `{"model":"bge-m3","input":["chunk 1","chunk 2"]}` → 200 `{"model":"bge-m3","embeddings":[[1024 floats],[1024 floats]]}`. Non-200 or a 10 s timeout → meaning search is off for that call (log `embed_fail`); word search still runs.

<!-- LLD lines 1468-1480 -->
**J.6 0.25 ledger sample** (`decisions.md`, one line per G1 form):

```
# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fix the build | was: fixed in PR 12
- D5 [2026-11-08] [task] write the README
```

D1 is `act` with a `user:` suffix (12.3), D2 `sup`, D3 `act`, D4 `res`, D5 `nowhy`.

---

# Part 3. Helper module of the visible example tests (may be copied)

This is the text of `pa_harness.py`, the helper of the visible example tests of this work. It shows how a test makes the temp folders and the environment, runs `pa`, reads rows and log lines, makes a git root, seeds a project store file and an entry, and makes a typed owner input. The test author may copy it into `f6_helper.py` and change it.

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
