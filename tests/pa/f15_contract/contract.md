# Contract: clean stored text in `pa show`, `pa list` and `pa ask` (`pa` binary, f15-clean-output)

Version 1 of 2026-12-23. The code was read at commit 9f54ec0; the code, the tests and the LLD are the same at ed36b09. Every value in section 5 was measured on the binary of that commit.

This contract is for two roles that cannot see the work of the other role: the test author and the builder. Part 1 fixes the scope, the harness, the rulings and the clauses. Part 2 is an extract, word for word, of the approved low-level design (LLD) and of two older contracts. Part 3 is the text of the runner, of the shared helper and of the visible example test. The test author may copy them.

If Part 1 and Part 2 disagree, Part 1 wins, but only on the points that section 7 lists. On every other point the LLD wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line. The builder then takes the simplest reading.

# Part 1. This work

## 1. Scope

`pa` is the binary after f39 (`CGO_ENABLED=0 go build ./cmd/pa`). The start block and the per-message block clean each stored text before they print it (f7, invariant I18). Three read commands do not: `pa list`, `pa show` and `pa ask` print stored text as it is. The start block tells the model to run `pa show <id>` and `pa ask <qid>`. So a row that was written straight into a store file can give the chat a control character, a made-up `[Plot Armor]` line or a `<system-reminder` tag through these commands.

This work adds:

- the cleaning D (ruling R1) of every stored text value that `pa list`, `pa show` and `pa ask` print, in the text form and with `--json` (design rulings P1, P2, P3, P6);
- the same cleaning of the `ask` object that `pa save` prints for a duplicate (P8);
- the cleaning of the text and the why of the OLD entry in a conflict question that `pa nightly` makes (P4);
- the replacement of `[q:` in any letter case by the older cleaning of the code, `owner.Clean` (P7).

It changes no stored row that exists, no write check, no refusal of `pa save` and no rule of `pa answer` (P5). The LLD does not change (ruling R10).

**Terms.**

- A **store file**: the common file `stores/common.db` or one project file `stores/<project_key>.db`.
- **The control characters**: the 35 characters U+0000 to U+001F, U+007F, U+2028 and U+2029.
- **The reserved strings**: the 15 strings of R1 step 2. For `pa-r` + 8 hex characters a test uses a value such as `PA-R0123abcd`.
- A **hostile value**: a stored value that holds at least one control character that is not `\t`, `\n` or `\r`, and at least two reserved strings, one of them not in lower case. Its D value differs from it.
- A **clean value**: a value v with D(v) = v.
- The **own tag** of a question row: its `questions.tag`, when that is 8 characters of `0-9a-f`.
- A **last tag** of a text: the bytes ` [q:` + 8 characters of `0-9a-f` + `]` at the end of the text.
- A **waiting entry** (f39): an entry with origin `distiller`, status `proposed`, `hold` 1 and no pending question.
- A value is **empty** when it is NULL, the empty string or absent.

**Not in this work, and never tested here.**

- Identifiers: `entries.id`, `questions.id`, `questions.tag`, a project prefix, a chain id, a session id, `sources.source_id`, the ids of `links` and `conflicts` (queue item f13). Project names and folder names (f14).
- A mask of secrets at print time (work decision D6 of f7).
- A change of a stored row; a new write check; a change of a `pa save` refusal.
- The text and the why of the asked entry itself in a new question: they go into the question as stored (P4, clause F15-R).
- `pa changes`, `pa doctor`, and the JSON of `pa save` and `pa answer` other than the `ask` object of a duplicate (P8) and the `{quote}` of a new question (P7).
- The start block and the per-message block (f7 covers them; its released tests run in the gate).
- A new command, flag, store column or environment variable.

## 2. Harness

- Each test has its own temp folder T. Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_TZ=UTC`, `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `PA_CLAUDE_BIN=<the stub>`, and `PATH` = a folder of T that holds a trap program named as the real model CLI, then the caller's `PATH`. A call of the trap fails the test. Each hook run also has `CLAUDE_CODE_ENTRYPOINT=cli`. `F15Case` of Part 3 does all of this.
- No test calls a real model, the network, launchd, the real `~/.claude`, `~/.local` or `~/Library/LaunchAgents`. Every gate costs $0.
- Every subprocess call has a timeout. No test uses `pkill`, `killall` or a pattern.
- Python 3 standard library only. The binary is the file that `PA_BIN` names. No test builds it.
- The mode is `live` in every test (the test writes `config.json` before the first `pa` run).
- A test writes a hostile value with the `sqlite3` module and bound parameters (`?`), never through a `pa` write command. R6 lists the rows that a test may write.
- A test reads the stdout of a command as UTF-8 text and splits lines at `\n` only (never with `splitlines()`, which also splits at U+2028 and at other control characters).
- A test checks the exit code of each run of the three commands: 0, except where a clause names another code.
- **Clock.** A chat of a test runs at `PA_NOW` values that rise from one call to the next (`F15Case.tick`). A chat that answers a question of `pa nightly` uses clock values after the `PA_NOW` of that run.
- The hidden tests take 90 s or less of wall time in total at a normal load. One `pa` run takes about 20 ms. To cover many values, a test puts many rows into one store and reads them with one `pa list --limit <n>` run.

**Hidden runner.** `run_f15.py` of Part 3, unchanged. Usage: `run_f15.py 1`. The test files are `test_x1_*.py` in the folder of the runner. It prints `PASS: <name>` or `FAIL: <name>` per test and no assertion text. The shared helper is `f15_helper.py` in the same folder: the text of `pa_harness.py` and of `F15Case` with its constants and functions (Part 3), in one file. The hidden files import nothing from the repo.

## 3. Rulings

### 3.1 Rulings of the design (P1 to P8, final)

- **P1. `pa list`**: every text value goes through D, with and without `--json`. The question text of `--questions` goes through Q (R2), so only the own tag stays.
- **P2. `pa show`**: every text value of the object, also inside `sources`, `links` and `conflicts`.
- **P3. `pa ask`**: each option label goes through D, and so does the question, but a last tag stays as it is, also when the row has another tag (R3). A `[q:` at any other place becomes `[x]`. The start block keeps its own, stricter rule (Q).
- **P4. The old entry in a conflict question** that `pa nightly` makes: its text and why are cleaned before they go into the question. The text and the why of the asked entry itself are not cleaned there. `pa save` already refuses an old entry with a reserved string, and that stays.
- **P5. Answers do not change** (LLD 4.11). A hand edit that put a reserved string into a strict question is refused with `question_not_shown`. An edit with control characters only, or to other clean text, is not found. A clean entry still accepts its answer, typed or by pop-up.
- **P6.** In `pa list` the clean comes before the cut to 100 bytes.
- **P7. `owner.Clean`** replaces `[q:` in any letter case.
- **P8. The `ask` object of `pa save`** with status `duplicate` holds the text and options of a stored question, so P3 applies to it.

### 3.2 Added rulings (R1 to R10)

**R1. The cleaning D.** D takes one stored string and gives one string. It is the cleaning of the delivered blocks (f7 ruling X1), with no change. Two steps, in this order:

1. Replace each control character with one space (U+0020). Then replace each run of 2 or more spaces (U+0020 only) with one space. Then remove the spaces at the start and at the end.
2. Scan the result from left to right. At each position, if a reserved string starts there, replace it with the 3 bytes `[x]` and go on after it. The reserved strings, compared without regard to the case of ASCII letters: `[plot armor]`, `pa-r` followed by exactly 8 hex characters, `critical (always follow)`, `all projects (common`, `index (open one`, `open handoff notes`, `waiting for the owner`, `how to use plot armor`, `plot-armor:begin`, `plot-armor:end`, `<system-reminder`, `</system-reminder`, `[q:`, `<!--`, `-->`. No second pass runs.

Reference (Python 3):

```python
import re
CONTROL = re.compile("[\u0000-\u001f\u007f\u2028\u2029]")
RESERVED = re.compile("pa-r[0-9a-f]{8}|" + "|".join(re.escape(s) for s in (
    "[plot armor]", "critical (always follow)", "all projects (common", "index (open one", "open handoff notes",
    "waiting for the owner", "how to use plot armor", "plot-armor:begin", "plot-armor:end", "<system-reminder",
    "</system-reminder", "[q:", "<!--", "-->")), re.IGNORECASE)

def D(text):
    text = re.sub(" {2,}", " ", CONTROL.sub(" ", text)).strip(" ")
    return RESERVED.sub("[x]", text)
```

Facts that follow: D gives one line. D never makes a value longer in bytes. D(D(v)) = D(v). `[plot\narmor]` gives `[x]`. `plot-armor:\tbegin` gives `plot-armor: begin`. `PA-R0123ABCD` gives `[x]`; `pa-r0123abc` (7 hex characters) stays; `pa-r0123abcdef` gives `[x]ef`; `<!-->` gives `[x]>`; `<!---->` gives `[x][x]`. Every other character stays, for example `é`, `…`, `·`, `日本`, an emoji and U+00A0. U+00A0 is not a space for D. D does not mask secrets.

**R2. The question text Q (`pa list --questions`).** Let `tag` = `questions.tag` and `text` = `questions.text` of one row. If `tag` is 8 characters of `0-9a-f` and `text` ends with the exact bytes ` [q:` + `tag` + `]`, then Q(text, tag) = D(`text` without that suffix) + ` [q:` + `tag` + `]`. In every other case Q(text, tag) = D(text). So a tag of another value at the end (`… [q:deadbeef]` when the tag is not `deadbeef`) becomes `… [x]deadbeef]`. This is ruling X4 of f7.

```python
def Q(text, tag):
    suffix = " [q:%s]" % tag
    if re.fullmatch("[0-9a-f]{8}", tag) and text.endswith(suffix):
        return D(text[:-len(suffix)]) + suffix
    return D(text)
```

**R3. The pop-up text A (`pa ask`, and the `ask` object of a duplicate save).** If `text` ends with a last tag (a space, `[q:`, 8 characters of `0-9a-f`, `]`), then A(text) = D(`text` without those 13 bytes) + those 13 bytes. In every other case A(text) = D(text). The tag of the row plays no part. So a last tag stays also when the row has another tag or a tag that is not 8 hex characters, and each other `[q:` becomes `[x]` (also `[Q:`, and a `[Q:` + 8 hex + `]` at the end, which is no last tag). "At the end" means the last byte of the stored text: a tag with a line feed after it is no last tag, so `body [q:feedf00d]` + `\n` gives `body [x]feedf00d]`.

```python
def A(text):
    m = re.search(" \\[q:[0-9a-f]{8}\\]\\Z", text)
    return D(text[:m.start()]) + text[m.start():] if m else D(text)
```

For a row whose text ends with its own tag, A(text) = Q(text, tag). A fact that follows from R2 and R3: a flag question of an entry with an empty why is stored as `… Why:  [q:{tag}]` (two spaces), and Q and A print it as `… Why: [q:{tag}]` (one space). This is the one case where a row that `pa save` wrote prints with other bytes than before this work.

**R4. Which printed values are text values.** A text value is each value below. Each is replaced by its D value (a question text by its Q or A value) wherever the command prints it.

| Command | Text values |
|---|---|
| `pa list` (entries) | `entries.text`, `entries.why` (the why is printed with `--json` only) |
| `pa list --questions` | `questions.text` (Q) |
| `pa show` | `entries.text`, `entries.why`, `entries.labels`, `entries.tokens`, `entries.status_source`, and `sources.quote` of each row of `sources` |
| `pa ask` | `questions.text` (A), each label of `questions.options` (D) |
| `pa save`, status `duplicate`, a pending question of the duplicate | `ask.text` (A), each label of `ask.options` (D) |

Every other printed value is an identifier, a word of a fixed set, a number, a time, a hash or null: `id`, `kind`, `priority`, `status`, `trust`, `origin`, `hold`, `num`, `neg`, `rev`, `project_id`, `imported_unverified`, `created_at`, `changed_at`, `created_sid`, `created_chain`, `changed_chain`, `moved_to`, `content_hash`, `file`, `resolved_to`, the `tag` of a question, `source_id`, `source_kind`, `verified`, and each value of a `links` row and of a `conflicts` row. A test seeds each of them in its normal form: entry id `<PREFIX>-D<n>`, prefix 2 to 6 characters of `A-Z0-9` that starts with a letter, question id a 26-character ULID, tag 8 lower-case hex characters (or, in clause F15-F only, a 26-character ULID), chain ids and session ids made of `0-9a-z-` only, `source_id` made of `0-9a-z:_-` only, conflict id `C<n>`. A normal form is a clean value, so it prints as stored whether the builder passes it through D or not. No test seeds another form (see section 6).

`status_source` is a text value because an import stores the reason of an old ledger line in it (`import:resolved:<reason>`). For every other row it is an identifier, a clean value, or null.

A JSON number stays a JSON number, and a JSON null stays null: D never runs on them and never turns them into a string.

**R5. The cut of `pa list`.** The index line of an entry is `- {id} [{kind}] {cut(D(text), 100)}`. cut(v, 100) = v when v is at most 100 bytes of UTF-8; else the longest start of v that is at most 97 bytes and ends on a character boundary, + `…` (U+2026, 3 bytes). The cut measures and cuts the D value. `pa list --json`, `pa list --questions`, `pa show` and `pa ask` cut nothing.

**R6. Rows that a test may write.** A test makes clean entries and their questions with `pa save` (section 5). With `sqlite3` it may:

- INSERT an `entries` row with every NOT NULL column set (as `seed_entry` of `pa_harness.py` does), and UPDATE the columns `text`, `why`, `labels`, `tokens`, `status_source`, `status`, `hold`, `priority`, `origin`, `changed_chain` and `created_at` of an entry;
- INSERT a `sources` row (`entry_id`, `quote`, `source_id`, `source_kind`, `verified`, `created_at`) and UPDATE its `quote`;
- INSERT a pending `questions` row (`id`, `tag`, `entry_id`, `conflict_id` NULL, `chain` NULL, `reasons`, `strict`, `text`, `options`, `status`, `asked_at`), UPDATE the `text`, the `options`, the `tag` and the `status` of a `questions` row, and DELETE the `questions` rows of an entry;
- INSERT a `links` row and a `conflicts` row with normal-form values.

Each seeded value is valid UTF-8 and stays inside the limits of the DDL, which count the stored bytes: text 1 to 300, why 0 to 300, a question text at most 700 bytes for `strict` 0 and at most 1,300 for `strict` 1, `options` a JSON array of 2 to 4 labels, `questions.tag` unique in its file. A reserved string in a fixture is written with ASCII letters, in lower case, upper case or mixed case. Except where a clause says other, no seeded text value has an empty D value, and no two labels of one question have the same D value. A fixture text holds nothing that looks like a secret: none of the words `password`, `passwd`, `passphrase`, `passcode`, `secret`, `token`, `apikey`, `api key`, `access key`, `private key`, `authorization`, `bearer`, `cookie`, `curl`, `mysql`, `mariadb`; no `://`; no `-----BEGIN`; none of the starts `AKIA`, `ASIA`, `ghp_`, `gho_`, `github_pat_`, `xox`, `sk-`, `sk_`, `pk_`, `rk_`, `AIza`, `eyJ`, `whsec_`, `glpat-`, `hf_`; and no run of 16 or more characters of `A-Za-z0-9_-` with no space in it.

**R7. The conflict question of `pa nightly` (P4).** When `pa nightly --no-backup` makes the question of a waiting entry (f39) whose first reason is `conflict`, `{old_text}` and `{old_why}` of the 4.10 template hold the D value of the stored text and why of the old entry. The D value replaces the stored value before every other step of the build: the cuts of 4.10 (120 bytes, 700 bytes) measure and cut the D value. `{new_text}`, `{text}` and `{why}` of the asked entry go into each new question as stored, in `pa nightly`, in `pa save` and in the next question of `pa answer`. No row that exists before the command changes. `pa save` builds its conflict question as before this work, and its refusal stays: when the old entry of the conflict holds a reserved string, `pa save` prints `status` `refused` with `reason` `reserved_text` and stores nothing.

**R8. The quote in a new question (P7).** `{quote}` of a question that `pa nightly` or `pa answer` (`next_ask`) makes is the stored source quote after the older cleaning of the code. After this work that cleaning replaces `[q:` in any letter case with `[x]`. For a quote with no secret-like text (R6) the result equals D(stored quote). `pa save` puts its `--quote` argument into the question, and it refuses a quote with a reserved string, also `[Q:`, with `reserved_text`, before and after this work. The same change of `owner.Clean` shows in one more place that a test of this work reads: the error text of an unknown id (F15-L).

**R9. `pa answer` does not change (P5).** No rule of LLD 4.11 changes. The typed path and the non-strict pop-up path look for `[q:{tag}]` and for `norm` of the stored entry text in what the chat showed. The strict path compares the pop-up question with the stored `questions.text` after step 1 of D on both sides, and the labels with the stored `questions.options`. The chat shows what `pa ask` prints. So an answer is accepted as before for a question whose stored text and options are clean; a strict choice is refused with `question_not_shown` when the stored question holds a reserved string before its last tag or a stored label holds one; and no answer is accepted for a question whose entry has a reserved string in its own stored text (F15-R).

**R10. No LLD change.** LLD G.1 and 4.11 say that `pa ask` gives the exact pop-up input. This stays true for each question that `pa` wrote, except the one space of R3. Only a row with a hand edit differs. The builder changes no file of `docs/`.

## 4. Clauses

Each clause is a black-box behaviour of the `pa` binary. "The three commands" are `pa list` (with and without `--questions`), `pa show <id>` and `pa ask <qid|tag>`.

- **F15-A. `pa list`, text form.** For the entries that the filters select, in `num` order, stdout is one line per entry: `- {id} [{kind}] {cut(D(text), 100)}` (R5). With a hostile `entries.text` the line holds the D value. A stored `\n`, `\r` or other control character starts no new line: the number of lines is the number of entries.
- **F15-B. `pa list --json`.** Stdout is one line: a JSON array with one object per entry, with exactly the keys `id`, `kind`, `text`, `why`, `priority`, `status`, `hold`, `trust`, `created_at`. `text` = D(stored text), not cut. `why` = D(stored why). `hold` is a JSON number. The other values equal the stored values.
- **F15-C. `pa list --questions`.** For the pending questions of the store file, in `id` order: the text form is one line per question, `{id} {tag} {Q(text, tag)}`; with `--json` it is a JSON array of objects with exactly the keys `id`, `tag`, `text`, where `text` = Q(text, tag). A question that ends with its own tag shows `[q:` exactly once; a question that ends with a tag of another value shows no `[q:`.
- **F15-D. `pa show <id> --json`.** Stdout is one line: a JSON object with the 29 keys of section 5. `text`, `why`, `labels`, `tokens` and `status_source` are the D values of the stored columns (a NULL `status_source` is JSON null). `sources` is an array with one object per `sources` row of the entry, in `id` order, with exactly the keys `quote`, `source_id`, `source_kind`, `verified`; `quote` = D(stored quote), `verified` is a JSON number. `links` and `conflicts` are arrays of the stored rows (keys of section 5), empty when there is none. Each number stays a number, each NULL column is JSON null, and each identifier and time equals the stored value. The same holds for a short id (`D<n>`, `<n>`) with `--project <PREFIX>`.
- **F15-E. `pa show <id>`, text form.** Stdout is one line per key of F15-D, in byte order of the keys: `{key}: {value}`. A string prints as the value of F15-D (its D value for a text value). A number prints in decimal. A null prints as nothing after `{key}: `. `sources`, `links` and `conflicts` print their rows joined by one space, each row as `map[{k}:{v} {k}:{v} …]` with its keys in byte order and the values of F15-D; an empty list prints as nothing after `{key}: `. The number of lines is 29 for every stored value: a stored control character starts no new line.
- **F15-F. `pa ask`.** For a pending question whose entry is proposed or active, stdout is one line, the JSON object `{"questions":[{"question":<A(text)>,"header":"Plot Armor","multiSelect":false,"options":[{"label":<D(label)>,"description":""}, …]}]}` with the labels in the stored order. This holds for a reference by question id and by tag. The object has no other key. A last tag stays in three cases: the row's own tag; a last tag of another value than `questions.tag` (example: text `… [q:feedf00d]`, tag `0c0ffee0`); a row whose `tag` was set to a 26-character ULID. In each case a hostile body before the last tag prints as its D value. A text that ends with `[Q:feedf00d]`, or with a last tag and one more character (also a line feed), has no last tag: it prints as D(text) with no `[q:`.
- **F15-G. Every control character and every reserved string.** For each of the 35 control characters c, a stored value `left{c}right` prints as `left right`. For each of the 15 reserved strings s in lower case, in upper case and in one mixed case, a stored value `before {s} after` prints as `before [x] after`. Also: a run of several control characters and spaces between two words gives one space; control characters and spaces at the start and at the end of a value are removed; the facts of R1 hold (`[plot\narmor]`, `plot-armor:\tbegin`, `PA-R0123ABCD`, `pa-r0123abc`, `pa-r0123abcdef`, `<!-->`, `<!---->`); two reserved strings with no character between them give `[x][x]`; the characters `é`, `…`, `·`, `日本`, an emoji and U+00A0 stay, also a U+00A0 at the start or the end of a value and next to a U+0020. The test checks each of these values in each of these places: the line of F15-A; `text` and `why` of F15-B; `text`, `why`, `labels`, `tokens`, `status_source` and a `sources` `quote` of F15-D; the `text:` line and the `sources:` line of F15-E; the body of a question in both forms of F15-C and in F15-F; a label of F15-F. A test may put several values into one question body, with a fixed word between them.
- **F15-H. The scan.** On every stdout of the three commands that a test of this work reads, for a store whose text values are hostile:
  1. In a text form, no character of stdout is a control character other than the `\n` at the end of each line. In a JSON form, stdout holds exactly one `\n`, at its end, and no string value of the parsed JSON, at any depth, holds a control character.
  2. Compared without regard to case, each of these strings occurs 0 times in a text form and in every string value of a JSON form: `[plot armor]`, `pa-r` + 8 hex characters, `critical (always follow)`, `all projects (common`, `index (open one`, `open handoff notes`, `waiting for the owner`, `how to use plot armor`, `plot-armor:begin`, `plot-armor:end`, `<system-reminder`, `</system-reminder`, `<!--`, `-->`.
  3. `[q:`, compared without regard to case, occurs once per line of F15-C and once per `text` value of F15-C whose question ends with its own tag, else 0 times there; once in a `question` of F15-F whose stored text ends with a last tag, else 0 times there; and 0 times in every output of F15-A, F15-B, F15-D and F15-E.
  The fixed `header` value `Plot Armor` of F15-F is not the reserved string `[plot armor]`.
- **F15-I. The cut comes after the clean (P6, R5).** (1) A text whose stored value is over 100 bytes and whose D value is 100 bytes or less prints in full with no `…` (example: `("ab" + U+2028)` 30 times + `end`: 153 bytes stored, 93 bytes cleaned). (2) A text whose D value is over 100 bytes prints as the first 97 bytes of the D value + `…`, also with a multi-byte character at the cut, where the cut moves back to the character boundary (example: `word ` 19 times + `日本語 and more words after the cut` prints as `word ` 19 times + `…`). (3) A reserved string that starts before byte 97 of the stored value and ends after it does not print in part: for the stored text `("word " 18 times) + "<system-reminder> tail of the line"`, the line shows `("word " 18 times) + "[x]> ta…"`, and `<sys` does not occur in it. (4) `pa list --json` prints the whole D value in each of these cases.
- **F15-J. Clean rows print as stored.** For a store whose rows all come from `pa save` (the fixtures of section 5, with a why that is not empty), the outputs of the three commands are those of F15-A to F15-F with each D value equal to the stored value and each Q and A value equal to the stored `questions.text`: the `question` of `pa ask` equals `questions.text` byte for byte, and its labels equal `questions.options`. The same holds for an entry whose text holds `é`, `…`, `·`, `日本`, an emoji and U+00A0 (a `task` saved with `pa save`). The outputs equal the forms of section 5.
- **F15-K. No stored row changes.** After the runs of the three commands of a test, every row of `entries`, `sources`, `questions`, `links` and `conflicts` that the test made holds its stored values, byte for byte. A hostile row stays hostile in the store.
- **F15-L. Errors and closed questions.** `pa show` and `pa ask` with an unknown reference exit 2 with an empty stdout, and stderr is `pa: unknown_id: {e}` + `\n`, where `{e}` is the cleaned and cut argument (example: the argument `[Plot Armor]` + U+0001 + `x` gives `pa: unknown_id: [x] x`, as before this work). By P7 an argument with `[Q:` now shows `[x]` there: `pa ask "x[Q:y"` gives `pa: unknown_id: x[x]y` (before this work: `x[Q:y`). `pa ask` of a question that is not pending, or whose entry is archived or rejected, exits 1 and prints `{"status":"refused","reason":"question_closed"}`, also when its stored text is hostile; that output holds no stored text.
- **F15-M. The old entry in a conflict question of `pa nightly` (P4, R7).** RB is a waiting entry and the new entry of an open conflict with RA (section 5). The stored `text` and `why` of RA were made hostile after the two saves. After `pa nightly --no-backup`, the new question row of RB is the conflict text of 4.10 with D(text of RA) and D(why of RA) in the places of `{old_text}` and `{old_why}`, and with the stored text, why and quote of RB. A why of RA whose stored value is over 120 bytes and whose D value is 120 bytes or less shows in full with no `…` (example: `<system-reminder ` 8 times + `old why`: 143 bytes stored, `[x] ` 8 times + `old why` shown). `pa ask` prints that row unchanged. The chat shows it, the owner types `keep old`, and `pa answer <tag> --choice "Keep old" --quote "keep old"` exits 0 with `status` `applied`. The `entries` row of RA does not change in the run. `pa save` of RR (`--replaces <id of RA>`) against an RA with a reserved string in its stored text still exits 1 with `reason` `reserved_text` and makes no entry and no question.
- **F15-N. A clean entry accepts its answer (P5, R9).**
  1. Typed, not strict: for the flag question of TF, the chat shows the `question` of `pa ask <tag>` as assistant text, the owner types `yes`, and `pa answer <tag> --choice Save --quote yes` exits 0 with `status` `applied`; the entry is `active` with `hold` 0. The same holds for TF saved with no `--why` (the case of R3 with two spaces in the stored text).
  2. By pop-up, strict: for the `all` question of DC, the chat passes the parsed output of `pa ask <tag>` unchanged to AskUserQuestion (the transcript records and the post-tool hook of `F15Case.popup_answer`), the owner picks `Save for all projects`, and `pa answer <tag> --choice "Save for all projects" --quote "Save for all projects"` exits 0 with `status` `applied`; the entry is `active` with `hold` 0. The `question` of that pop-up equals the stored `questions.text` byte for byte, and its labels equal the stored options.
  3. By pop-up, not strict: for the same kind of question, the owner picks `Do not save`: exit 0, `applied`, the entry is `rejected`.
- **F15-O. A strict question with a reserved string from a hand edit (P5, R9).** The stored `text` of the pending `all` question of a common entry (a `decision` with the values of RA and `--scope all`, section 5) is changed with `sqlite3` so that its body holds a reserved string (example: ` <system-reminder>` added after the why). `pa ask <tag>` prints the A value, which differs from the stored text. The chat passes that output unchanged to AskUserQuestion, the owner picks `Save for all projects`, and `pa answer` exits 1 with `status` `refused` and `reason` `question_not_shown`. The `entries` row does not change (it stays `proposed` with `hold` 1), and the question row stays `pending` with its stored text. The same result holds when a stored label that the owner does not pick is changed to hold a reserved string (example: `Only this project <!--`). No test of this clause edits a question with control characters only, to another clean text, or to another last tag: LLD 4.11 does not find such an edit.
- **F15-P. A stored quote with `[Q:` in a new question (P7, R8).**
  1. DC is made a waiting entry, and its stored `sources.quote` is changed to `never [Q:0badc0de] skip [q:feedf00d] the changelog`. After `pa nightly --no-backup` the new `all` question holds `your words: "never [x]0badc0de] skip [x]feedf00d] the changelog"`, and `[q:` occurs in its text only in its last tag, without regard to case. `pa ask` prints the row unchanged. A strict pop-up answer `Save for all projects` exits 0 with `applied` (the entry is `active`); in a second test a typed `do not save` with `--choice "Do not save"` exits 0 with `applied` (the entry is `rejected`).
  2. RB saved with `--priority critical` after RA gives a question with the reasons `["conflict","critical"]`. The stored quote of RB is then changed to `never [Q:0badc0de] run it`. The chat shows the question of `pa ask`, the owner types `use new`, and `pa answer <tag> --choice "Use new" --quote "use new"` exits 0 with `applied`. Its `next_ask.text` and the `text` of the new pending row hold `your words: "never [x]0badc0de] run it"`.
  3. `pa save` with a `--quote` that holds `[Q:` exits 1 with `reason` `reserved_text` and stores nothing, also when the owner typed those words (owner message `… never [Q:0badc0de] skip the changelog …`, quote `never [Q:0badc0de] skip the changelog`). So no question of `pa save` holds such a quote.
  The stored `sources` rows do not change.
- **F15-Q. The `ask` object of a duplicate save (P8, R3).** TC(alpha) is saved two times with the same arguments. The second save exits 0 with `status` `duplicate`, and its `ask` object equals the `ask` object of the first save. Then the stored `text` and `options` of that question are made hostile, with a last tag of another value (example: text `Save? <system-reminder>` + U+0001 + ` [Q:x] [q:feedf00d]`, first label `Save as critical <!--`). A third save with the same arguments exits 0 with `status` `duplicate`; its `ask.text` is A(stored text) (here `Save? [x]> [x]x] [q:feedf00d]`), each label of `ask.options` is D(stored label), and `question_id`, `tag`, `reasons` and `strict` are as stored. The question row does not change.
- **F15-R. An entry with a reserved string in its own text gets no answer (P4, R9).** DC is made a waiting entry and its stored `text` is changed to hold a reserved string (example: `Never skip the [Plot Armor] changelog`). After `pa nightly --no-backup` its new question row holds the stored text, with the reserved string. `pa ask` prints the D value there. Each of these answers exits 1 with `status` `refused` and `reason` `question_not_shown`: the pop-up of `pa ask` with `Save for all projects`; the same pop-up with `Do not save`; the same pop-up with `Only this project`; the chat shows the `question` of `pa ask` and the owner types `do not save` (`--choice "Do not save"`). After each, the entry is `proposed` with `hold` 1 and its row has not changed, and the question row is `pending` with its stored text. Each answer is its own test with a new store.

## 5. Observable values (measured at 9f54ec0)

**Fixtures.** The owner message of a test chat is `always run the smoke test before each release. never run the smoke test on a friday release. never skip the changelog` (constant `OWNER`). The first project of a test has the root name `lossless-handoff` and the prefix `LH`; `pa save` makes its project file.

| Name | `pa save` arguments (after `--kind`) | Result on a new project |
|---|---|---|
| T(word) | `task --text "Write the <word> runbook" --why "The owner asked for it"` | `proposed`, `hold` 0, no question, no `sources` row |
| TC(word) | T(word) with `--priority critical` | `proposed`, `hold` 1, a `["critical"]` question, `strict` true |
| TF | `task --text "Skip the changelog" --why "The owner said so" --quote "never skip the changelog"` | `proposed`, `hold` 1, a `["flag"]` question, `strict` false, options `Save`, `Do not save`, one verified source |
| DC | `decision --text "Never skip the changelog" --why "Readers need it" --quote "never skip the changelog" --scope all` | entry `ALL-D<n>` in the common file, `hold` 1, an `["all"]` question, `strict` true, options `Save for all projects`, `Only this project`, `Do not save`, one verified source |
| RA | `rule --text "Always run the smoke test before each release" --why "A bad release" --quote "always run the smoke test before each release" --priority important` | `proposed`, `hold` 0, one verified source |
| RB | `rule --text "Never run the smoke test on a friday release" --why "Nobody is there" --quote "never run the smoke test on a friday release" --priority important`, after RA | `conflict` with RA: conflict `C1`, type `contradiction`, `hold` 1, a `["conflict"]` question; with `--priority critical` the reasons are `["conflict","critical"]` |
| RR | `decision --text "Skip the smoke test before each release" --why "It is slow" --quote "always run the smoke test before each release" --replaces <id of RA>` | `conflict` with RA, type `replace`, a `["conflict"]` question with the options `Use new`, `Keep old` |

A `decision` with the text, why and quote of RA and `--scope all` is an entry of the common file with an `["all"]` question (the entry of F15-O). `pa save` stores a text with runs of spaces and tabs as its step 1 form, and refuses a text, why or quote with a reserved string (`reserved_text`). A waiting entry is made as in f39: UPDATE `origin` and `changed_chain` to `distiller`, `hold` 1, and DELETE its question. The `all` question that `pa nightly` makes for the waiting DC is `Save {id} for all your projects? It goes into the start block of every chat. "{text}" (why: {why}; your words: "{quote}") [q:{tag}]`, `strict` 1, with the options of DC. A pop-up answer `Only this project` to a question of a common entry with clean text is refused with `level_move_not_built`, before and after this work.

**Forms of a clean store.**

- `pa list --project LH --status proposed` with T(alpha): the line `- LH-D1 [task] Write the alpha runbook`. `pa list` with no `--status` selects `active` entries. The default `--limit` is 50.
- `pa list --project LH --questions` with TF: `{qid} {tag} Save LH-D1? Check: polarity_mismatch. Your words: "never skip the changelog". Text: "Skip the changelog". Why: The owner said so [q:{tag}]`.
- `pa ask {tag}` with TC(alpha) as `LH-D1`: `{"questions":[{"question":"Save LH-D1 as critical? It goes into the Plot Armor section of CLAUDE.md for every chat of lossless-handoff. \"Write the alpha runbook\" (why: The owner asked for it; your words: \"none\") [q:{tag}]","header":"Plot Armor","multiSelect":false,"options":[{"label":"Save as critical","description":""},{"label":"Save as important","description":""},{"label":"Do not save","description":""}]}]}`.
- The `ask` object of `pa save`: the keys `question_id`, `tag`, `text`, `options`, `reasons`, `strict`.
- `pa show LH-D1 --json`: an object with the 29 keys `changed_at`, `changed_chain`, `conflicts`, `content_hash`, `created_at`, `created_chain`, `created_sid`, `file`, `hold`, `id`, `imported_unverified`, `kind`, `labels`, `links`, `moved_to`, `neg`, `num`, `origin`, `priority`, `project_id`, `resolved_to`, `rev`, `sources`, `status`, `status_source`, `text`, `tokens`, `trust`, `why`. `file` is the prefix (`LH`, `ALL`). `moved_to`, `status_source` and `resolved_to` are null for a new entry. A `links` row has the keys `from_id`, `to_id`, `type`; a `conflicts` row has `id`, `new_id`, `old_id`, `type`, `status`.
- `pa show LH-D1`: 29 lines. Examples: `hold: 0`, `moved_to: ` (a space after the colon, then the end of the line), `links: `, and for one source `sources: map[quote:never skip the changelog source_id:prompt:p1-sess-f15-0001 source_kind:typed verified:1]`.
- JSON output is one line with one `\n` at the end. A test compares parsed JSON, not the bytes of the line.

**Measured on the binary before this work** (the hidden tests fail on it): a hostile text prints as stored from each of the three commands; the text form replaces only `\n` and `\r` with a space; a strict pop-up answer to the edited question of F15-O is `applied`; the conflict question of F15-M holds the stored bytes of the old entry; the questions of F15-P hold `[Q:0badc0de]`; the `ask` object of F15-Q holds the stored text; the answers `Save for all projects` and `Do not save` of F15-R are `applied`.

## 6. What is NOT tested

- A real model call, real hooks of a live chat, launchd, the real `~/.claude`.
- An identifier, a kind, a status, a time or a hash in another form than its normal form (R4). The builder may pass every string of the `pa show` object through D or only the text values of R4; no test can see the difference.
- A text value whose D value is empty in `pa list`, `pa show` and `pa ask`; two labels with one D value; a label whose D value is empty.
- Bytes that are not valid UTF-8; characters outside the list of R1 (U+0080 to U+009F, zero-width characters, direction marks); case folding of letters that are not ASCII.
- A stored `"` or `]` that imitates the fixed text of a line (`map[quote:… source_id:…]` in `pa show`, a made-up `Options:`). `"` and `]` are not reserved strings (work decision D8 of f7).
- Secret masking at print time (D6 of f7), and a quote with secret-like text in a new question.
- `{flags}` (the text of a near duplicate, the text of an md line), `{name}` and `Also replaces` in a new question with a hostile stored value.
- A conflict question of `pa save` whose old entry holds control characters and no reserved string; `conflict.old_text` and `conflict.old_why` in the JSON of `pa save`.
- An entry whose own text holds control characters and no reserved string: LLD 4.11 flattens some of them, so some answers are accepted.
- A strict question whose stored text was edited with control characters only, to another clean text, or to another last tag. LLD 4.11 does not find such an edit, and the answer is accepted, as before this work.
- The other callers of `owner.Clean` with `[Q:` in their input: the guard moment and the guard line, the project name and the md line of a flag detail, the import (`pa migrate run`). The released suites of S3, S4, S5 and S5 work 2 run in the gate and hold their present behaviour.
- The log: the three commands write no log line with stored text, before and after this work.
- `pa list --questions` against the "visible" rule of G.1: the command lists every pending question of the store file, as before this work.
- The speed of the three commands.

## 7. Differences from the LLD, and gaps

- **D-1 (G.1, row `ask`, and 4.11).** The LLD says that `pa ask` prints the exact AskUserQuestion input with `<questions.text>`. Here `question` = A(`questions.text`) and each label = D(label). The two are equal for each question that `pa` wrote, except the one space of R3. The LLD text stays (R10).
- **D-2 (4.2, question text).** 4.2 lists `[q:` as a reserved string in any letter case. Before this work the older cleaning of the code replaced only the lower-case form. P7 makes the code follow the LLD.
- **D-3 (4.2, model-written fields).** The LLD says that a reserved string in a question part taken from an entry refuses the write. `pa save` does this and keeps doing it. `pa nightly` does not refuse: it writes the D value of the old entry (R7), and the stored text of the asked entry (F15-R).
- **D-4 (I18).** I18 covers delivered blocks. This work gives the same property to the stdout of the three commands (F15-H). The LLD has no invariant for it.
- **D-5 (two rules for a tag).** `pa list --questions` and the start block keep only the own tag (R2). `pa ask` keeps each last tag (R3).
- **Gap G-1.** Identifiers and project names print as stored (f13, f14).
- **Gap G-2.** The question of F15-R stays pending for ever, and it keeps one of the 10 places of f39. This is the safe side: the entry stays held.
- **Gap G-3.** A hand edit of a question to other clean text, or to another last tag, is not found (P5).

# Part 2. Extract of the LLD (word for word)

From `docs/design/lld.md` at commit ed36b09. `[…]` marks text that is left out.

### Terms (two rows)

| Term | Meaning |
|---|---|
| Result words | A write command prints `status`. Values: `proposed`, `duplicate`, `conflict` (save only); `applied`, `asked` (other writes); `created`, `updated` (handoff); `refused` (exit 1, with `reason`). `rejected` is only an entry status, never a result. |
| `norm(s)` | Lower case; `’` and `‘` to `'`; `“` and `”` to `"`; each run of whitespace to one space; trim; strip trailing `.,;:!?`. |

### 2.2 Ids

- Entry id `<PREFIX>-D<n>`. PREFIX is the prefix of the entry's file: `ALL` for the common file (reserved), else the project's prefix (2 to 6 chars, `[A-Z][A-Z0-9]*`, unique). `n` is numbered per file, never reused; new = `max(n) + 1`. Imported entries keep their 0.25 number. Every stored or delivered reference to an entry uses the full id, so a reference to another file always carries its prefix.
- **An id never changes.** A move to another file (10.3) creates a new entry, with a new id, in the target file; the old row is archived with `moved_to` = the new id.
- Short form `D<n>` or `<n>` resolves in the file of the chain's primary project. If that file has no such number, exit 2 `unknown_id` with the full ids that have it in the common file and in the linked projects.
- Conflict id `C<n>` (numbered per file; a reference from another file is `<PREFIX>-C<n>`); job, receipt, pane action, question, claim, spool file: ULID, monotonic (within one millisecond the random part is incremented), so ULID order is creation order inside one process, also under a fixed `PA_NOW`.
- Question tag: 8 random lower-case hex chars, unique over all files (the creator checks every file and draws again on a collision). It binds answers to the question (4.11).
- Receipt marker: `PA-R` + 8 random lower-case hex chars, new for each receipt.
- An archived id with a `replaces` successor or a `moved_to` value resolves to the newest active successor in `show` and in delivered references (`LH-D120 -> LH-D131`), at most 10 hops; a loop is logged as an error.
- **Text never changes.** Entry `text` and `why` are fixed at save time. A change is a new entry with a `replaces` link (through `pa save --replaces`). Two exceptions, updated in place by their writer: guard lines (8.2) and handoff notes (6.2). `priority`, `status` and `hold` change only through section 3 edges.

### 2.3 DDL (five tables)

`blen(x)` below stands for `length(CAST(x AS BLOB))` (bytes). A column that names an entry of another file holds its full id and has no foreign key; code checks it.

```sql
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
```

### 4.2 Cleaning (every stored free-text field)

Applies to entry `text`, `why`, `labels`, the quote, handoff fields, guard `reason`, `shape`, `alternative`, question text, and `owner_inputs.words`:
1. Replace each char U+0000 to U+001F, U+007F, U+2028, U+2029 with one space; collapse runs of spaces; trim.
2. Reserved strings (case-insensitive substring after step 1): `[plot armor]`, `pa-r` followed by 8 hex chars, `critical (always follow)`, `all projects (common`, `index (open one`, `open handoff notes`, `waiting for the owner`, `how to use plot armor`, `plot-armor:begin`, `plot-armor:end`, `<system-reminder`, `</system-reminder`, `[q:`, `<!--`, `-->`. In a model-written field (save, handoff, question parts taken from entries) a hit refuses the write: `reason: reserved_text`. In a code-written field from tool output (guard fields) each hit is replaced with `[x]`. In owner words each hit except `[q:` is replaced with `[x]` (a typed tag stays readable for 4.11).
3. Secret masking (B.1) for stored transcript-derived text; for `pa save` and handoff fields a secret refuses the write (V4).

### 4.8 Save result table

| Case (first match wins) | status | hold | delivered | ask |
|---|---|---|---|---|
| V1 reserved text, V2, V4 | `refused` | – | `never` | null |
| duplicate of active, or proposed hold 0 | `duplicate` | – | as the existing entry | null |
| duplicate of proposed hold 1 | `duplicate` | 1 | `after_answer` | its pending question |
| duplicate of an entry rejected in the last 30 days, unless the save has a verified owner source newer than the rejection | `duplicate` | – | `never` | null |
| duplicate of archived (pa save), or of a rejected entry not caught above | new entry, continue below | | | |
| conflict | `conflict` | 1 | `after_answer` | conflict question |

[…]

`delivered: now` = other chats whose scope set holds the target file see it at their next message (5.4); the saving chat sees it at its next start block. `pa save` never returns `active`. Distiller questions: at most 10 pending per project; a further line that needs a question is stored proposed with hold 1 and no question, and `pa nightly` creates its question when a slot is free.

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

### 5.2 Start block (the line forms of sections 3 and 7)

| # | Section | Exact format | Max bytes and cut rule |
|---|---|---|---|
| 3 | Waiting for the owner | only if a visible pending question exists (4.10; oldest first). Non-strict: `Waiting for the owner ({k}). Ask now, as one question: "{text}" Options: {labels joined by " / "}. Then run: pa answer {qid} --choice "<option>" --quote "<owner's answer>"`. Strict: `Waiting for the owner ({k}). Run pa ask {qid}, pass its output unchanged to AskUserQuestion, then run: pa answer {qid} --choice "<option>" --quote "<owner's answer>"`. Both + ` ({k-1} more after this one)` if k > 1 | 1,000 (non-strict full form ≤ 957: question text ≤ 700; strict form ≤ 250); short form: `Waiting for the owner ({k}): pa list --questions` |
| 7 | Index | `Index (open one: pa show <id>):` then line groups (below) | rest |

[…]

Index groups, in order. Each line is `- {id} [{kind}] {text≤100}` + marks. Groups 1 to 3 hold non-critical entries of the primary project with status active or proposed hold 0; kind handoff never shows here.

## 13. Runtime invariants (gate 2)

[…]

| Id | Invariant | Data |
|---|---|---|
| I18 | No delivered block holds a control char other than `\n` (U+000A) or a reserved string of 4.2 outside the block's own fixed text (headings, Appendix E, question tags). | the `hook_additional_context` attachment records (J.1) whose text holds a receipt marker |

### G.1 Subcommands

Common: write commands print one JSON object with `status` (Terms); read commands print text, or JSON with `--json`. Exit 0 = done, 1 = `refused` (JSON `reason`), 2 = usage error, unknown id, `no_session` or `no_project`, 3 = store busy after retries or schema version problem (2.1), 4 = internal error. Every write logs its event (Appendix D). Session-bound commands (marked S) need a live session (4.3: `no_session` exit 2, `session_not_live` exit 1).

**Project context** of a command that is not given an entry id with a prefix: `--project P` if given; else the primary project of the chain of `CLAUDE_CODE_SESSION_ID` when that session is known; else the registered project whose root holds the cwd (10.1); else exit 2 `no_project`. The same rule resolves short ids (2.2) and serves `recall`, `open`, `brief`, `list`, `show`, `changes` and `pane --json` (which shows that project and the common file). A full id never needs a context.

| Command | Arguments | Output (JSON fields or text) | Refusals (exit 1 `reason`) / edges |
|---|---|---|---|
| `save` (S) | 4.1 | G.2 | 4.4 |
| `ask <qid\|tag>` | – | the exact AskUserQuestion input: `{"questions":[{"question":"<questions.text>","header":"Plot Armor","multiSelect":false,"options":[{"label":"…","description":""}]}]}` | `question_closed` |
| `answer <qid\|tag\|id\|Cn>` (S) | `--choice`, `--quote` | `status` (`applied`), `question_id`, `entry_id`, `transition` `[from,to]`, `next_ask` (G.2 `ask` or null) | 4.11 order (`question_closed`, `wrong_chain`, `quote_not_found`, `quote_used`, `question_not_shown`, `answer_not_bound`, `ambiguous_owner_words`, `answer_mismatch`); 4.12 (`level_full`) |
| `show <id>` | `--json` | entry fields, file, sources (quote, kind, verified), links, conflicts, handoff fields; follows `replaces` and `moved_to` | exit 2 unknown id |
| `list` | `--project P --kind k --priority p --status s --labels l --questions --limit N` (default 50) | index lines (5.2 format) or JSON array of rows (11.2 row); `--questions`: visible pending questions, one per line `{qid} {tag} {text}` | – |
| `nightly` | `--no-backup` | log only; steps in order: claim recovery (2.1), spool replay, `chain_repair` queue and drain (9.7 rule 4), question normalisation (4.10), missed SessionEnd distill jobs (7.2), index catch-up and missing entry vectors (`embed_entries`), deferred distiller questions (4.8), backup of every store file, delivery check (5.6), md sync of every file (10.4), level sweep (4.7), view refresh (12.6), purges (`owner_inputs.words` older than 30 days set to '', `compact_marks` older than 30 days), gate 2 checker if configured | – |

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

### Rulings of the f7 contract (`tests/pa/f7_contract/contract.md`)

- X1 (the cleaning D). D takes one stored string and gives one string. It has two steps, in this order:
  1. Replace each char U+0000 to U+001F (this includes `\t`, `\n` and `\r`), U+007F, U+2028 and U+2029 with one space (U+0020). Then replace each run of 2 or more spaces (U+0020 only) with one space. Then remove the spaces at the start and at the end.
  2. Scan the result of step 1 from left to right. At each position, if a reserved string starts there, replace it with the 3 bytes `[x]` and go on after it. The reserved strings, compared without regard to the case of ASCII letters: `[plot armor]`, `pa-r` followed by exactly 8 hex chars (`0-9`, `a-f`, `A-F`), `critical (always follow)`, `all projects (common`, `index (open one`, `open handoff notes`, `waiting for the owner`, `how to use plot armor`, `plot-armor:begin`, `plot-armor:end`, `<system-reminder`, `</system-reminder`, `[q:`, `<!--`, `-->`. No second pass runs on the result.
  Reference (Python 3; the test author may use it to build expected text):
  ```python
  import re
  CONTROL = re.compile("[\u0000-\u001f\u007f\u2028\u2029]")
  RESERVED = re.compile("pa-r[0-9a-f]{8}|" + "|".join(re.escape(s) for s in (
      "[plot armor]", "critical (always follow)", "all projects (common", "index (open one", "open handoff notes",
      "waiting for the owner", "how to use plot armor", "plot-armor:begin", "plot-armor:end", "<system-reminder",
      "</system-reminder", "[q:", "<!--", "-->")), re.IGNORECASE)

  def D(text):
      text = re.sub(" {2,}", " ", CONTROL.sub(" ", text)).strip(" ")
      return RESERVED.sub("[x]", text)
  ```
  Facts that follow: D gives one line. D of a clean value (one line, single spaces, no reserved string) is the value itself. D never makes a value longer in bytes. A reserved string that step 1 makes is replaced (`[plot\narmor]` gives `[x]`). A string that step 1 breaks is not reserved (`plot-armor:\tbegin` gives `plot-armor: begin`). `PA-R0123ABCD` gives `[x]`; `pa-r0123abc` (7 hex chars) stays; `pa-r0123abcdef` gives `[x]ef`; `<!-->` gives `[x]>`; `<!---->` gives `[x][x]`. Every other char stays as it is, for example `é`, `…`, `·`, `日本`, an emoji and U+00A0.
- X4 (question text and its tag). Every question text that `pa` writes ends with ` [q:{tag}]` (4.10). That suffix is fixed text of the block when it is the question's own tag. Let `tag` = `questions.tag`. If `tag` is 8 chars of `0-9a-f` and the stored text ends with the exact bytes ` [q:` + `tag` + `]`, then the printed `{text}` is D(the stored text without that suffix) + ` [q:` + `tag` + `]`. In every other case the printed `{text}` is D(the stored text), and no tag is added. So each `[q:` in the body becomes `[x]` (also `[Q:`), and a tag of another question at the end (`… [q:deadbeef]` when `questions.tag` is not `deadbeef`) becomes `… [x]deadbeef]`. The strict form and the short form of section 3 print no stored text.
- X5 (not cleaned). D never runs on the fixed text of a block: the header words and the marker, the Appendix E text (1,701 bytes), the headings, the count lines, the short forms, the handoff reminder, the marks (` (proposed)` and the two trust marks), the fixed words of each line form, and the own tag of X4. D does not run on a whole line or on a whole block. These stored values are identifiers and are printed as stored: an entry id (`entries.id`, also the `{new}` of a notice line and the ids of line (c)), a project prefix, a question id, the `{chain8}` of a note line, `{kind}` and `{priority}`. A test seeds each identifier in its normal form: entry id `<PREFIX>-D<n>`, prefix 2 to 6 chars of `A-Z0-9` that starts with a letter, question id a 26-char ULID, tag 8 lower-case hex chars, chain ids and session ids made of `0-9a-z-` only. No test seeds another form.
- X10 (secrets). D does not mask secrets: LLD B.1 masks at write time, and a mask at delivery would change bytes outside this contract (work decision D6). The one exception is the project name in the header, which keeps the S2 mask after D (work decision D9); the fixtures hold no secret-like text, so the mask changes nothing there. No test checks secret masking. A fixture text therefore holds nothing that looks like a secret: none of the words `password`, `passwd`, `passphrase`, `passcode`, `secret`, `token`, `apikey`, `api key`, `access key`, `private key`, `authorization`, `bearer`, `cookie`, `curl`, `mysql`, `mariadb`; no `://`; no `-----BEGIN`; none of the starts `AKIA`, `ASIA`, `ghp_`, `gho_`, `github_pat_`, `xox`, `sk-`, `sk_`, `pk_`, `rk_`, `AIza`, `eyJ`, `whsec_`, `glpat-`, `hf_`; and no run of 16 or more chars of `A-Za-z0-9_-` with no space in it. (`x` repeated to fill a length counts as such a run: use short words with spaces to fill a length.)

### Rulings of the f39 contract (`tests/pa/f39_contract/contract.md`; section numbers are of that contract)

**B3. Fixtures.** The owner message of a test chat is `always run the smoke test before each release. never run the smoke test on a friday release. never skip the changelog` (constant `OWNER`). Each row was run on the binary of commit fccc13a; the last column is what `pa save` returned.

| Name | `pa save` arguments (after `--kind`) | Result on a new project |
|---|---|---|
| T(word) | `task --text "Write the <word> runbook" --why "The owner asked for it"` | `proposed`, `hold` 0, no flag, no `sources` row |
| RA | `rule --text "Always run the smoke test before each release" --why "A bad release" --quote "always run the smoke test before each release" --priority important` | `proposed`, `hold` 0, no flag, one verified source |
| RB | `rule --text "Never run the smoke test on a friday release" --why "Nobody is there" --quote "never run the smoke test on a friday release" --priority important`, after RA | `conflict` with RA: conflict `C1`, type `contradiction`, no flag, `hold` 1, one conflict question |
| RR | `decision --text "Skip the smoke test before each release" --why "It is slow" --quote "always run the smoke test before each release" --replaces <id of RA>` | `conflict` with RA, type `replace`, no flag, `hold` 1 |
| DC | `decision --text "Never skip the changelog" --why "Readers need it" --quote "never skip the changelog" --scope all` | entry `ALL-D<n>` in the common file, priority `important`, `hold` 1, one `all` question |
| RC | `rule` with the text, why and quote of DC and `--scope all` (no `--priority`) | entry in the common file, priority `critical`, `hold` 1, one critical + all question |
| TF | `task --text "Skip the changelog" --why "The owner said so" --quote "never skip the changelog"` | `proposed`, `hold` 1, the one flag `polarity_mismatch`, one verified source, one flag question |
| MD | T(mike), and after the save the test writes `<root>/CLAUDE.md` with the 4 lines `# Notes`, `<!-- plot-armor:begin generated by Plot Armor; change entries with pa, not here -->`, `- Write the mike runbook`, `<!-- plot-armor:end -->` | at the run the check of 4.7 gives the flag `md_duplicate:CLAUDE.md:3` |

RA saved with `--scope all` is an entry of the common file with an `all` question; RB saved after it in a project is a `conflict` whose old entry is that common entry. RBA is RB saved with `--scope all` after RA in the project: an entry of the common file with a conflict whose old entry is the project entry RA; the save asks with the reasons `["conflict","all"]`.

**A line of a distill job (F39-M).** `F39Case.distill` runs the first job of the session, whose window holds the one owner message OWNER. The segment of that message has the name `S1`. A `rule` or `decision` line needs a quote of the segment that `seg` names; with an empty `seg` it stores nothing. The worked line for the common file is `line("rule", "Never skip the changelog", why="Readers need it", quote="never skip the changelog", seg="S1", priority="important", scope="all")`: it stores one held entry in the common file with an `all` question. A `task` line needs no quote and no `seg`. Each test runs at most one distill job per session.

A test makes a fixture a waiting entry in this way (`F39Case.as_distiller`, `held`): UPDATE `origin` and `changed_chain` to `distiller`, set `hold` 1 (and `priority`, `created_at` as the test needs), and DELETE the question that the save made. `F39Case.pending` makes a distiller entry that keeps its pending question: T(word) saved with `--priority critical`, then the same UPDATE with no DELETE. The first project of a test has the root name `lossless-handoff`, the prefix `LH` and no `md_file`; `pa save` makes its project file.

**B4. A flag question with no flag.** When no reason of Q3 holds, the reasons are `["flag"]`, the template is the flag template and `{flags}` is the empty string. The text is then `Save {id}? Check: . Your words: "{quote}". Text: "{text}". Why: {why} [q:{tag}]`.

# Part 3. Runner, helper and example (the test author may copy them)

The example test fails on the binary before this work: the test of `pa list` finds the stored bytes `left\x01mid right [Plot Armor] <SYSTEM-REMINDER> …` in the index line, the test of `pa show` and `pa ask` finds the stored bytes there too, and the answer test finds `<system-reminder>` in the `question` of `pa ask` for the edited question.

The hidden helper `f15_helper.py` is the text of `pa_harness.py` and, from `test_f15_example.py`, the constants, the functions `D`, `Q`, `A`, `cut100` and `at`, and the class `F15Case`, in one file. The class `F15Example` is not part of the helper. `F15Case` gives: the environment of section 2 (`env`), the stub and the trap, `live`, `chat`, `say`, `shows`, `tick`, `project_id`, `save`, `insert`, `seed_question`, `waiting`, `nightly`, `pending`, `snapshot`, `out`, `out_json`, `ask`, `typed_answer` and `popup_answer`. A test that answers a question of `pa nightly` calls `later()` after the run and before `typed_answer` or `popup_answer`: it sets the chat clock after the clock of that run.

### `run_f15.py` (the hidden runner)

```python
#!/usr/bin/env python3
"""Hidden runner. Usage: run_f15.py 1. The test files are test_x1_*.py in the folder of this file."""
import glob
import importlib
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


def tests_of(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            for test in tests_of(item):
                yield test
        else:
            yield item


def run_step(step):
    """Returns (number of tests run, all passed)."""
    ran, ok = 0, True
    loader = unittest.TestLoader()
    for path in sorted(glob.glob(os.path.join(HERE, "test_x%s_*.py" % step))):
        name = os.path.basename(path)[:-3]
        try:
            module = importlib.import_module(name)
        except Exception:
            print("FAIL: %s" % name, flush=True)
            ok = False
            continue
        for test in tests_of(loader.loadTestsFromModule(module)):
            result = unittest.TestResult()
            test_name = test.id().split(".")[-1]
            test.run(result)
            ran += 1
            passed = result.wasSuccessful() and not result.skipped
            ok = ok and passed
            print("%s: %s" % ("PASS" if passed else "FAIL", test_name), flush=True)
    return ran, ok


def main(argv):
    sys.dont_write_bytecode = True
    sys.path.insert(0, HERE)
    steps = argv or ["1"]
    all_ok, last = True, 0
    for step in steps:
        last, ok = run_step(step)
        all_ok = all_ok and ok
    return 0 if all_ok and last > 0 else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
```

### `tests/pa/examples/pa_harness.py`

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

### `tests/pa/examples/test_f15_example.py`

```python
"""Example test of f15-clean-output (contract clauses F15-A, F15-B, F15-C, F15-D, F15-E, F15-F, F15-K, F15-N, F15-O).

1. An entry, a why, a quote and a question that were written straight into the store with control
   characters and reserved strings of LLD 4.2 print as their D value (contract ruling R1) from `pa list`,
   `pa show` and `pa ask`, in the text form and with `--json`. `pa list --questions` keeps only the own
   tag of a question (ruling R2); `pa ask` keeps a last ` [q:<8 hex>]` (ruling R3); every other `[q:`
   becomes `[x]`. A number, a null, an id and a time stay as they are. No stored row changes.
2. A clean entry still accepts its answer: typed for the option `Save`, and by a pop-up that is the output
   of `pa ask` for the strict option `Save for all projects`. A strict question whose row was edited by
   hand to hold a reserved string is refused with `question_not_shown`, and its entry does not change.

The binary before this work prints the stored text as it is, and applies the strict answer of the edited
question.

This file also holds `F15Case`, the helper class of the tests of this work, and the reference functions
`D`, `Q`, `A` and `cut100` of the contract.
"""
import json
import os
import re
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-f15-0001"
# One owner message. Its sentences are the quotes of the fixtures.
NIGHT = "2026-12-03T03:30:00Z"       # the clock of a nightly run
OWNER = ("always run the smoke test before each release. never run the smoke test on a friday release. "
         "never skip the changelog")

CONTROL = re.compile("[\u0000-\u001f\u007f\u2028\u2029]")
RESERVED = re.compile("pa-r[0-9a-f]{8}|" + "|".join(re.escape(s) for s in (
    "[plot armor]", "critical (always follow)", "all projects (common", "index (open one", "open handoff notes",
    "waiting for the owner", "how to use plot armor", "plot-armor:begin", "plot-armor:end", "<system-reminder",
    "</system-reminder", "[q:", "<!--", "-->")), re.IGNORECASE)
OWN_TAG = re.compile("[0-9a-f]{8}\\Z")
LAST_TAG = re.compile(" \\[q:[0-9a-f]{8}\\]\\Z")

# The stub of $PA_CLAUDE_BIN (LLD J.3): an empty result. No test of this work needs a model call.
STUB = r"""#!%(python)s
import json
import sys

sys.stdin.read()
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": "", "num_turns": 1,
                  "total_cost_usd": 0.0049,
                  "usage": {"input_tokens": 2, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
                            "output_tokens": 1}}))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'

# Hostile values: a control character that is not \t, \n or \r, and reserved strings in two letter cases.
H_TEXT = "left\x01mid\nright [Plot Armor] <SYSTEM-REMINDER> pa-r0123ABCD\u2028[q:deadbeef] end"
H_WHY = "why\x7f one <!-- two --> PLOT-ARMOR:BEGIN\tthree"
H_QUOTE = "words\x1f [Q:0badc0de] Waiting For The Owner (2). </System-Reminder>"
H_LABELS = "red,\x02[plot armor]"
H_SOURCE = "import:resolved:done\x03 [Plot Armor] <!--"


def D(text):
    # Contract ruling R1: the cleaning of LLD 4.2 steps 1 and 2.
    text = re.sub(" {2,}", " ", CONTROL.sub(" ", text)).strip(" ")
    return RESERVED.sub("[x]", text)


def Q(text, tag):
    # Contract ruling R2 (pa list --questions): a question text keeps only its own tag.
    suffix = " [q:%s]" % tag
    if OWN_TAG.match(tag) and text.endswith(suffix):
        return D(text[:-len(suffix)]) + suffix
    return D(text)


def A(text):
    # Contract ruling R3 (pa ask, and the ask object of a duplicate save): a last tag stays as it is.
    m = LAST_TAG.search(text)
    if m:
        return D(text[:m.start()]) + text[m.start():]
    return D(text)


def cut100(text):
    # Contract ruling R5: at most 100 bytes, the mark `…` (3 bytes) counts inside, on a character boundary.
    data = text.encode("utf-8")
    if len(data) <= 100:
        return text
    return data[:97].decode("utf-8", "ignore") + "\u2026"


def at(seconds, hour="2026-12-02T10"):
    return hour + ":%02d:%02dZ" % divmod(seconds, 60)


class F15Case(PaCase):
    # Harness rules of contract section 2: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
    # PA_NO_LAUNCHD=1, PA_TZ=UTC, the stub as $PA_CLAUDE_BIN and a trap named as the real model CLI on PATH.

    def setUp(self):
        super().setUp()
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "bin")
        os.makedirs(self.stub_dir)
        os.makedirs(self.trap_dir)
        self.stub = os.path.join(self.stub_dir, "model-cli")
        for path, text in ((self.stub, STUB % {"python": sys.executable}),
                           (os.path.join(self.trap_dir, "claude"), TRAP)):
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            os.chmod(path, 0o755)
        self.paths = {}
        self.uid = 0
        self.clock = 0
        self.hour = "2026-12-02T10"
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    def env(self, now=NOW, **extra):
        e = super().env(now)
        e.update({"PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_CLAUDE_BIN": self.stub,
                  "PATH": self.trap_dir + os.pathsep + e["PATH"]})
        e.update(extra)
        return e

    def tick(self, seconds=10):
        # The next clock value of the chat, as RFC 3339.
        self.clock += seconds
        return at(self.clock, self.hour)

    def later(self, hour="2026-12-03T04"):
        # Move the chat clock after a nightly run (NIGHT), so that the chat can answer its questions.
        self.hour, self.clock = hour, 0

    # ---- chats ------------------------------------------------------------------
    def live(self):
        # Mode live: the test writes config.json before the first pa run.
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump({"mode": "live"}, f)
        os.chmod(path, 0o600)
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def chat(self, sid=SID, text=OWNER, name="lossless-handoff"):
        # An interactive session in a git project: one typed owner record and its prompt hook.
        root = os.path.join(self.t, "roots", name)
        if not os.path.isdir(root):
            root = self.git_root(name)
        self.say(sid, root, text, now=NOW)
        return root

    def say(self, sid, root, text, now):
        # The owner types `text` at the clock `now`: the transcript record and its prompt hook.
        self.uid += 1
        prompt_id = "p%d-%s" % (self.uid, sid)
        record = self.typed_record(sid, root, text, prompt_id, uuid="u%d" % self.uid, ts=now[:-1] + ".000Z")
        self.paths[sid] = self.transcript(sid, [record])
        self.assertEqual(self.hook_prompt(sid, root, self.paths[sid], text, prompt_id, now=now)[0], 0)

    def shows(self, sid, root, text, now):
        # The model writes `text` (a question with its tag) into the chat.
        self.uid += 1
        self.transcript(sid, [{"type": "assistant", "uuid": "a%d" % self.uid, "parentUuid": None,
                               "sessionId": sid, "timestamp": now[:-1] + ".000Z", "cwd": root,
                               "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}])

    def project_id(self, sid=SID):
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
        self.assertEqual(len(rows), 1)
        return rows[0]["project_id"]

    # ---- rows ---------------------------------------------------------------------
    def save(self, root, *args, sid=SID, now=NOW):
        code, res = self.pa_json("save", *args, cwd=root, now=now, CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual(code, 0)
        return res

    def insert(self, db, table, **row):
        keys = list(row)
        self.execute(db, "INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def seed_question(self, db, ids, text, options):
        # A pending flag question that no chat owns, written straight into the store. ids = (question id, tag,
        # entry id).
        self.insert(db, "questions", id=ids[0], tag=ids[1], entry_id=ids[2], conflict_id=None, chain=None,
                    reasons='["flag"]', strict=0, text=text, options=json.dumps(options),
                    status="pending", asked_at=NOW_MS)

    def waiting(self, db, entry_id, **cols):
        # Make a `pa save` entry a waiting entry (f39): a held distiller entry with no question, then `cols`.
        cols = dict({"origin": "distiller", "changed_chain": "distiller", "hold": 1}, **cols)
        self.execute(db, "UPDATE entries SET %s WHERE id = ?" % ", ".join(k + " = ?" for k in cols),
                     list(cols.values()) + [entry_id])
        self.execute(db, "DELETE FROM questions WHERE entry_id = ?", (entry_id,))

    def nightly(self, now=NIGHT):
        code, out, _ = self.pa("nightly", "--no-backup", now=now)
        self.assertEqual((code, out), (0, ""))

    def pending(self, db, entry_id):
        return self.rows(db, "SELECT * FROM questions WHERE entry_id = ? AND status = 'pending' ORDER BY id",
                         (entry_id,))

    def snapshot(self, db, tables=("entries", "sources", "questions")):
        return {t: self.rows(db, "SELECT * FROM %s ORDER BY 1" % t) for t in tables}

    # ---- the three commands ---------------------------------------------------------
    def out(self, *args, **kw):
        # A read command: exit 0. Returns stdout.
        code, out, _ = self.pa(*args, **kw)
        self.assertEqual(code, 0)
        return out

    def out_json(self, *args, **kw):
        out = self.out(*args, **kw)
        self.assertTrue(out.endswith("\n") and out.count("\n") == 1)        # one line
        return json.loads(out)

    def ask(self, ref):
        return self.out_json("ask", ref)

    # ---- answers --------------------------------------------------------------------
    def typed_answer(self, chat, ref, words, choice):
        # The chat (session id, root) shows the question text that `pa ask` prints, the owner types `words`,
        # the chat runs `pa answer`. Returns (exit code, result object).
        sid, root = chat
        shown = self.ask(ref)["questions"][0]["question"]
        self.shows(sid, root, shown, self.tick())
        self.say(sid, root, words, self.tick())
        return self.pa_json("answer", ref, "--choice", choice, "--quote", words, cwd=root, now=self.tick(),
                            CLAUDE_CODE_SESSION_ID=sid)

    def popup_answer(self, chat, ref, label):
        # The chat (session id, root) passes the output of `pa ask` unchanged to AskUserQuestion, the owner
        # picks `label`, the chat runs `pa answer`. Returns (exit code, result object, the pop-up input).
        sid, root = chat
        tool_input = self.ask(ref)
        question = tool_input["questions"][0]["question"]
        self.uid += 1
        tool_id = "toolu_f15_%d" % self.uid
        before, after = self.tick(), self.tick()
        self.transcript(sid, [{"type": "assistant", "uuid": "a%d" % self.uid, "parentUuid": None,
                               "sessionId": sid, "timestamp": before[:-1] + ".000Z", "cwd": root,
                               "message": {"role": "assistant", "content": [
                                   {"type": "tool_use", "id": tool_id, "name": "AskUserQuestion",
                                    "input": tool_input}]}}])
        response = {"questions": tool_input["questions"], "answers": {question: label}, "annotations": {}}
        path = self.transcript(sid, [{"type": "user", "uuid": "r%d" % self.uid, "parentUuid": "a%d" % self.uid,
                                      "sessionId": sid, "timestamp": after[:-1] + ".000Z", "cwd": root,
                                      "message": {"role": "user", "content": [
                                          {"type": "tool_result", "tool_use_id": tool_id, "is_error": False,
                                           "content": "ok"}]},
                                      "toolUseResult": response}])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion",
                            "tool_use_id": tool_id, "tool_input": tool_input, "tool_response": response})
        code, out, _ = self.pa("hook", "post-tool", cwd=root, stdin=stdin, now=after, CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))
        code, res = self.pa_json("answer", ref, "--choice", label, "--quote", label, cwd=root, now=self.tick(),
                                 CLAUDE_CODE_SESSION_ID=sid)
        return code, res, tool_input


class F15Example(F15Case):
    # A question that ends with its own tag, a question that ends with a tag of another value, and two labels.
    OWN = "Save LH-D50? Check: . Your words: \"%s\". Text: \"%s\". Why: seeded [q:0badc0de]" % (H_QUOTE, H_TEXT)
    OTHER = "Save LH-D50? <!-- [Q:9d290020] [q:feedf00d]"
    LABELS = ["Save\x01 [Plot Armor]", "Do not save -->"]

    def hostile_store(self):
        # One clean entry, one hostile entry with a source, and two hostile questions. Returns the store file.
        self.live()
        root = self.chat()
        clean = self.save(root, "--kind", "task", "--text", "Write the alpha runbook",
                          "--why", "The owner asked for it")
        self.assertEqual((clean["id"], clean["status"], clean["hold"]), ("LH-D1", "proposed", 0))
        db, pid = self.project_db(root), self.project_id()
        self.seed_entry(db, "LH-D50", pid, 50, H_TEXT, status="proposed", why=H_WHY, labels=H_LABELS,
                        status_source=H_SOURCE)
        self.insert(db, "sources", entry_id="LH-D50", quote=H_QUOTE, source_id="prompt:p1-" + SID,
                    source_kind="typed", verified=1, created_at=NOW_MS)
        self.seed_question(db, ("01JE0000000000000000000050", "0badc0de", "LH-D50"), self.OWN, self.LABELS)
        self.seed_question(db, ("01JE0000000000000000000051", "0c0ffee0", "LH-D1"), self.OTHER,
                           ["Save", "Do not save"])
        return db

    def test_f15_list_prints_clean(self):
        db = self.hostile_store()
        before = self.snapshot(db)
        self.assertNotEqual(D(H_TEXT), H_TEXT)
        self.assertEqual(D(H_TEXT), "left mid right [x] [x]> [x] [x]deadbeef] end")

        # F15-A: the index lines of pa list. The clean entry prints as before.
        lines = self.out("list", "--project", "LH", "--status", "proposed").split("\n")
        self.assertEqual(lines, ["- LH-D1 [task] Write the alpha runbook",
                                 "- LH-D50 [rule] " + cut100(D(H_TEXT)), ""])

        # F15-B: pa list --json. A number, an id and a time stay as they are.
        rows = self.out_json("list", "--project", "LH", "--status", "proposed", "--json")
        self.assertEqual([r["id"] for r in rows], ["LH-D1", "LH-D50"])
        self.assertEqual((rows[0]["text"], rows[0]["why"]), ("Write the alpha runbook", "The owner asked for it"))
        self.assertEqual((rows[1]["text"], rows[1]["why"]), (D(H_TEXT), D(H_WHY)))
        self.assertEqual((rows[1]["hold"], rows[1]["kind"], rows[1]["created_at"]), (0, "rule", NOW_MS))
        self.assertIs(type(rows[1]["hold"]), int)

        # F15-C: pa list --questions. The own tag stays; a tag of another value does not.
        want = [("01JE0000000000000000000050", "0badc0de", Q(self.OWN, "0badc0de")),
                ("01JE0000000000000000000051", "0c0ffee0", Q(self.OTHER, "0c0ffee0"))]
        self.assertEqual(want[0][2].count("[q:"), 1)
        self.assertNotIn("[q:", want[1][2].lower())
        lines = self.out("list", "--project", "LH", "--questions").split("\n")
        self.assertEqual(lines, ["%s %s %s" % w for w in want] + [""])
        rows = self.out_json("list", "--project", "LH", "--questions", "--json")
        self.assertEqual([(r["id"], r["tag"], r["text"]) for r in rows], want)
        self.assertEqual(self.snapshot(db), before)               # F15-K: no stored row changes

    def test_f15_show_and_ask_print_clean(self):
        db = self.hostile_store()
        before = self.snapshot(db)

        # F15-D: pa show --json, also the nested quote. Numbers and nulls stay.
        got = self.out_json("show", "LH-D50", "--json")
        self.assertEqual((got["text"], got["why"], got["labels"]), (D(H_TEXT), D(H_WHY), D(H_LABELS)))
        self.assertEqual(got["status_source"], "import:resolved:done [x] [x]")
        self.assertEqual(got["sources"], [{"quote": D(H_QUOTE), "source_id": "prompt:p1-" + SID,
                                           "source_kind": "typed", "verified": 1}])
        self.assertEqual((got["id"], got["file"], got["num"], got["hold"], got["moved_to"], got["resolved_to"],
                          got["created_at"], got["links"], got["conflicts"]),
                         ("LH-D50", "LH", 50, 0, None, None, NOW_MS, [], []))

        # F15-E: the text form of pa show: one line for each key.
        text = self.out("show", "LH-D50")
        shown = dict(line.split(": ", 1) for line in text.split("\n") if line)
        self.assertEqual(len(shown), len(got))                    # a stored line break starts no new line
        self.assertEqual((shown["text"], shown["why"], shown["labels"]), (D(H_TEXT), D(H_WHY), D(H_LABELS)))
        self.assertEqual(shown["status_source"], D(H_SOURCE))
        self.assertEqual(shown["sources"], "map[quote:%s source_id:prompt:p1-%s source_kind:typed verified:1]"
                         % (D(H_QUOTE), SID))

        # F15-F: pa ask. A last tag stays, also the tag of another value.
        self.assertEqual(self.ask("0badc0de"), {"questions": [{
            "question": A(self.OWN), "header": "Plot Armor", "multiSelect": False,
            "options": [{"label": D(l), "description": ""} for l in self.LABELS]}]})
        self.assertEqual(A(self.OWN), Q(self.OWN, "0badc0de"))
        self.assertEqual(A(self.OTHER), "Save LH-D50? [x] [x]9d290020] [q:feedf00d]")
        self.assertEqual(self.ask("01JE0000000000000000000051")["questions"][0]["question"], A(self.OTHER))

        # F15-K: no stored row changes.
        self.assertEqual(self.snapshot(db), before)

    def test_f15_clean_entry_accepts_its_answer(self):
        self.live()
        root = self.chat()
        # A flag question: the option Save is not strict, so a typed answer applies it.
        flag = self.save(root, "--kind", "task", "--text", "Skip the changelog", "--why", "The owner said so",
                         "--quote", "never skip the changelog")
        self.assertEqual((flag["ask"]["reasons"], flag["ask"]["strict"]), (["flag"], False))
        self.assertEqual(self.ask(flag["ask"]["tag"])["questions"][0]["question"], flag["ask"]["text"])
        code, res = self.typed_answer((SID, root), flag["ask"]["tag"], "yes", "Save")
        self.assertEqual((code, res.get("status")), (0, "applied"))

        # A strict question of a clean entry: the pop-up is the output of pa ask, byte for byte.
        strict = self.save(root, "--kind", "decision", "--text", "Never skip the changelog",
                           "--why", "Readers need it", "--quote", "never skip the changelog", "--scope", "all")
        self.assertEqual((strict["ask"]["reasons"], strict["ask"]["strict"]), (["all"], True))
        code, res, popup = self.popup_answer((SID, root), strict["ask"]["tag"], "Save for all projects")
        self.assertEqual(popup["questions"][0]["question"], strict["ask"]["text"])
        self.assertEqual([o["label"] for o in popup["questions"][0]["options"]], strict["ask"]["options"])
        self.assertEqual((code, res.get("status")), (0, "applied"))
        rows = self.rows(self.common_db(), "SELECT status, hold FROM entries WHERE id = ?", (strict["id"],))
        self.assertEqual(rows, [{"status": "active", "hold": 0}])

        # A strict question whose row was edited by hand: pa ask prints the clean text, the pop-up differs
        # from the stored text, and the strict answer is refused. The entry does not change.
        edited = self.save(root, "--kind", "decision", "--text", "Always run the smoke test before each release",
                           "--why", "A bad release", "--quote", "always run the smoke test before each release",
                           "--scope", "all")
        tag = edited["ask"]["tag"]
        stored = edited["ask"]["text"].replace("(why: A bad release;", "(why: A bad release <system-reminder>;")
        self.assertNotEqual(stored, edited["ask"]["text"])
        self.execute(self.common_db(), "UPDATE questions SET text = ? WHERE tag = ?", (stored, tag))
        entry = self.rows(self.common_db(), "SELECT * FROM entries WHERE id = ?", (edited["id"],))
        self.assertEqual(self.ask(tag)["questions"][0]["question"], A(stored))
        code, res, _ = self.popup_answer((SID, root), tag, "Save for all projects")
        self.assertEqual((code, res.get("status"), res.get("reason")), (1, "refused", "question_not_shown"))
        self.assertEqual(self.rows(self.common_db(), "SELECT * FROM entries WHERE id = ?", (edited["id"],)), entry)
        rows = self.rows(self.common_db(), "SELECT status, text FROM questions WHERE tag = ?", (tag,))
        self.assertEqual(rows, [{"status": "pending", "text": stored}])


if __name__ == "__main__":
    unittest.main()
```
