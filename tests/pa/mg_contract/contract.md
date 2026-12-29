# Contract: two gaps of the secret mask (`internal/owner`, work mask-gaps, step 1)

Version 1 of 2026-12-29. The code was read at commit e98938b (branch `zenkai/mask-gaps`). The design is ADR-0017 and the low-level design (LLD) sections B.1, B.1a and B.2, with V4 and I6.

This contract is for two roles that cannot see the work of the other role: the test author and the builder. Part 1 fixes the scope, the ways in, the rulings and the clauses. Part 2 is an extract, word for word, of the LLD. Part 3 is code that the test author copies: the support code of the hidden Go tests, the hidden runner and the visible example test.

If Part 1 and Part 2 disagree, Part 1 wins, but only on the points that section 3 lists. On every other point the LLD wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line. Section 7 lists the cases that are known to be open.

# Part 1. This work

## 1. Scope

The secret mask finds keys and passwords in a text. `owner.Mask` replaces each one with a mark. `owner.SecretKind` names the first one. Before this work the mask does not find 2 forms:

- a key directly after a written line break code (in JSON text the `n` of `\n` looks like a part of a longer word);
- a password with a quote mark inside (the value ends at the inner quote mark).

Step 1 (the only step) adds a second search with the 2 rules of LLD B.1a. The mask is the old search and the new search together. So the new mask never shows text that the old mask hid.

**Terms.**

- The **old mask**: the mask before this work (LLD B.1 with B.2, called the 0.25 search in B.1a). `mghOld`, `mghOldMask` and `mghOldKind` of Part 3 are a frozen copy of it.
- The **new mask**: `owner.Mask` and `owner.SecretKind` after this work.
- A **mark**: the text `[REDACTED:<kind>]`. The kinds are those of the B.1 table.
- A **row**: one line of the B.1 table. The rows have the numbers 0 to 21 in the order of the table (`mghTable` of Part 3). Row 20 is the `password is` row. Row 21 is the last row.
- A **written escape**: 2 characters, a backslash and then one lower-case letter `n`, `r`, `t`, `f` or `b`. It is not a control character. In this contract `\n` in code font is always the written escape, if the text does not say "a real line break".
- An **escape row**: a row with refused characters before the match. These are the rows 0 to 7 and 11 to 15 (aws, github, github, slack, anthropic, openai, google, jwt, stripe, stripe, gitlab, huggingface, telegram).
- A **word row**: a row whose regex starts with `\b`. These are the rows 9 (url), 10 (authorization), 17 (cookie), 18 (mysql), 19 (curl) and 20 (`password is`).
- A **safe character**: one of `[A-Za-z0-9!@#%^&*]`.
- A **key**: a made-up secret. Each one is joined from pieces at run time (`mghForms` of Part 3, the functions of the example test).

**Not in this work.**

- A key that a line break splits (f53), `\u000a` before a key, JSON text that is encoded twice. They are written limits (section 5).
- A new mask of text that is already stored.
- A change of a file other than `internal/owner/text.go`, `internal/owner/f47_mask_test.go` and the new file `internal/owner/mask_gaps_test.go`.
- A change of the B.1 table, of the B.2 value filter or of the mark.

## 2. Ways in and harness

There are 3 ways in. The test author uses all of them.

**W1. The 2 functions, from a hidden Go test.** The package `github.com/pratikgh0se/lossless-handoff/internal/owner` has `func Mask(s string) string` and `func SecretKind(s string) string`. The hidden folder holds exactly one Go file with the name `mgh_owner_test.go.txt`. The hidden command maps it into the package folder for one test run, and writes no file into the repo:

```
printf '{"Replace":{"%s/internal/owner/zz_mgh_hidden_test.go":"%s/mgh_owner_test.go.txt"}}\n' "$r" "$HIDDEN" >> "$d/overlay.json"
go test -count=1 -timeout 300s -v -overlay "$d/overlay.json" -run '^TestMGH' ./internal/owner
```

Rules of this file:

- Its package clause is `package owner_test`. It imports the package above and calls only `owner.Mask` and `owner.SecretKind`. It can not see a name of the package that is not exported.
- Each top-level name starts with `mgh` (functions, types, variables, constants) or `TestMGH` (tests). The builder uses no such name (clause MG-K2), so the names do not collide.
- It uses the Go standard library only. It reads no file, starts no process and uses no network.
- It starts with the support code of Part 3, copied as it is. Then come the tests.
- `go test` runs `go vet` checks on it: a `Printf` call with a wrong format fails the build of the test.
- The time test (MG-F) is the last test of the file.
- The command needs exit code 0, one or more lines `--- PASS: TestMGH...` and no failed test. It prints only the names of the tests with `PASS` or `FAIL`.

This way was tried on 2026-12-29 with a throwaway build of B.1a: the file compiles as an external test of the package, `go vet ./...` and `go build` do not see it, and the repo stays clean.

**W2. `pa save` (V4).** `pa save --kind task --text <text> [--why <why>] [--quote <quote>]`, run in a chat that sent one prompt hook before. V4 scans the text, the why and the quote. A secret gives exit code 1 and one JSON value on stdout with `"status":"refused"`, `"reason":"secret:<kind>"` and `"id":null`, and no `entries` row. The kind is the kind of the first secret of the field. `save()` and `assert_refused()` of the example test (Part 3) do this.

**W3. The prompt hook (stored text).** `pa hook prompt` with a `UserPromptSubmit` event stores the typed words of the owner in `owner_inputs.words` of `$PA_HOME/stores/common.db`, with the mask. Before the mask, the hook makes each control character one blank, joins blanks and trims (LLD 4.2). A written escape is not a control character: it stays as it is. `say()` of the example test does this. Use a prompt of one line with no code fence, no `>` at a line start and under 1,000 bytes.

**Harness rules.**

- **H1. A full, explicit environment for each `pa` run.** Each test has its own temp folder T (a real path). Each `pa` run gets exactly these variables: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_TZ=UTC`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, and `PATH` = a folder of T that holds a trap program with the name of the model CLI, then the caller's `PATH`; plus `CLAUDE_CODE_SESSION_ID` for `pa save` and `CLAUDE_CODE_ENTRYPOINT=cli` for a hook. A helper never passes `os.environ` or a copy of it to a `pa` run.
- **H2.** No test calls a real model, the network, launchd, the real `~/.claude`, `~/.local` or `~/Library/LaunchAgents`. A call of the trap fails the test. Every gate costs $0.
- **H3.** Every subprocess call has a timeout. No test uses `pkill`, `killall` or a pattern.
- **H4.** Python 3 standard library only (`unittest`; there is no pytest). The binary is the file that `PA_BIN` names. Its file name is `pa`. No test builds it or copies it to another name.
- **H5. Keys.** No test file holds a string that a secret scanner takes for a real credential. A test joins each key from pieces at run time, in the way of `mghForms` and of the example test. A password of a quote test is joined from pieces too.
- **H6.** A setup call is checked for its exit code only. A test reads only rows that it made.
- **H7. Time.** The hidden Go tests take 90 s or less of wall time at a normal load; the time test is 60 s or less of that. The hidden Python tests take 30 s or less. At load average 50 the Go tests of a throwaway build needed 115 s; the limit of the command is 300 s.
- **H8. Texts for a comparison with the old mask** (MG-D, MG-E) are valid UTF-8, have no byte 0 and have under 4,000 bytes: `mghOld` is slow on some long texts.
- **H9. No test of a written limit.** A test states a case of section 5 only in the form of clause MG-D1 ("the output shows no byte that the old mask hid"). It never states that such a text stays readable, and never that it is masked. A later fix of a limit must not fail a test of this work.

**Hidden files.** `mgh_owner_test.go.txt` (W1); `run_mg.py` (the runner, text in Part 3), `test_m1_*.py` (the tests of W2 and W3) and a helper of the author's choice, all in the hidden folder. The hidden folder has no access to `tests/pa/examples/`: the example test of Part 3 has its harness inside, and the author copies it. `run_mg.py` prints `PASS: <name>` or `FAIL: <name>` for each test and no assertion text; a run with no test fails.

## 3. Rulings

LLD B.1a is short. These rulings fix the reading of each point that it leaves open. A point with the word "open" is not tested (section 7).

- **R1. Lower-case only.** The letter of a written escape is lower-case. A backslash and an upper-case letter (`\N`), another letter (`\v`, `\a`, `\e`, `\s`) or a letter with no backslash is no written escape. For an escape row, and for the rows 18 and 19 (their regex has no `(?i)`), such a letter before the match gives the old output. For the rows 10, 17 and 20 the regex has `(?i)`, and the LLD does not say if `(?i)` applies to the letter of `\\[nrtfb]`: a backslash and an upper-case letter `N`, `R`, `T`, `F` or `B` before these rows is open.
- **R2. Backslashes before the escape.** A backslash before the backslash of the written escape changes nothing: `\\n` and `\\\n` before a key give the same mark as `\n`.
- **R3. Only the before rule changes.** Rule (a) changes the refused characters before the match. The refused characters after a telegram match stay.
- **R4. The text is not changed.** The mask does not decode the text. The output is the input with each hidden part replaced by one mark: the written escape stays in the output, in front of the mark.
- **R5. The url row.** The old mask already finds a url directly after a written escape, because the letter can be the first letter of the scheme. For such a text the new output is the old output.
- **R6. The cookie end.** The end rule applies only when the cookie name stands directly after the letter of a written escape (`\ncookie:`, `\tCookie:`). Then the value is the longest run of 8 or more characters of the 0.25 value class that has no backslash: it ends before the next backslash, or where the 0.25 value ends when no backslash follows. When fewer than 8 such characters stand before the next backslash, the case is open. When `set-`, a blank or a quote mark stands between the escape and `cookie`, the old mask finds the cookie, and its span to the end of the line stays (clause MG-D1): the output is the old output.
- **R7. Rule 1 (quoted value with an escape).** The value is the text between the quote marks, as it is written, with its backslashes. B.2 runs on this text. The mark replaces the text between the quote marks; the quote marks stay. Rule 1 has no check "with each quote mark taken out": that check is part of rule 3.
- **R8. Rule 2 (quote mark inside an unquoted value).** The value characters are those of the 0.25 unquoted form: `[^\s"'\x60,;]`. A quote mark is added only when one or more value characters follow it, because the character after it must be a safe character. "3 or more chars before that quote" counts from the first character of the value, with each earlier added quote mark.
- **R9. Rule 2 on the `password is` row.** The limit of 8 to 200 characters applies to the longer value. So a longer value is found also when the part before the first quote mark has under 8 characters (`password is hun'ter2xyz`). A longer value of over 200 characters is not used: the 0.25 match stays. The case in which an opening quote mark stands before the value (`password is "hunter's2pw"`) is open.
- **R10. Rule 3 is all or nothing.** The longer value is the value with each quote mark that rule 2 adds. It is used as a whole or not at all. If it is not used, the result at this place is the result of the old mask, and the search goes on after the end of the 0.25 match.
- **R11. Kinds.** A new span of rule 1, 2 or (b) has the kind of its row. Where spans join, the mark has the kind of the earlier span (B.1). So a mark of the new mask can have another kind than the mark of the old mask at that place. The comparison of MG-D1 does not read the kind.
- **R12. "Inside" is `mghInside`.** "Each span of the old mask lies inside a span of the new mask" is tested through the output only, in the exact way of clause MG-D1.
- **R13. "No written escape and no quote inside a value" is `mghPlain`.** Clause MG-E1 gives the exact class of texts.
- **R14. Time.** The new search must be in line with the length of the text, as the old one is since f47. A literal build of rule 3 is not: for a text such as `token=fn(a'` repeated, each match reads the text to its end, fails B.2 and starts again (measured on a throwaway build: over 150 s for 200 KB; the old mask takes 0.1 s). Clause MG-F2 demands under 2 s of CPU time. Clause MG-K4 gives the builder a way.

## 4. Clauses

In each clause, "gives the mark" means: `owner.Mask(text)` is the text with the named part replaced by `[REDACTED:<kind>]`, byte for byte, and `owner.SecretKind(text)` is `<kind>`. "Gives the old output" means: `owner.Mask(text) == mghOldMask(text)` and `owner.SecretKind(text) == mghOldKind(text)`. "Stays readable" means: `owner.Mask(text) == text` and `owner.SecretKind(text) == ""`.

`K` is the key of an escape row (`mghForms[i].key`, for each `i` of `mghEscRows`). `E` is one of the 5 written escapes (`mghEscapes`). `PW` is `mghPw`.

### MG-A. Written escape before a key (B.1a rule (a))

- **MG-A1.** For each escape row and each `E`: `<pre>` + `E` + `K` + `<post>` gives the mark of the row kind in place of `K`. `<pre>` is one of: empty, `x`, `{"text":"line one`. `<post>` is one of: empty, ` z`, `\nnext` (a written escape), `"}`. The same holds with `\\n` and with `\\\t` in place of `E` (R2).
- **MG-A2. The letter alone still refuses.** For each escape row and each `L` of `n`, `r`, `t`, `f`, `b`, `\N`, `\R`, `\T`, `\F`, `\B`, `\v`, `\a`, `\e`, `\s`, `/n` and `\ n` (backslash, blank, n): `x` + `L` + `K` + ` z` gives the old output. For each row but the telegram row, `K` is in the output. These words stay readable, with `B` = 16 characters of `[A-Za-z0-9]`: `task-B`, `risk-B`, `risk-ant-B`, `\task-B`, `C:\risk-B`, `the task-B list`.
- **MG-A3. A start after a refused match.** For each escape row and each `E`: the output of `a` + `K` + `E` + `K` ends with `E` + the mark of the row kind.

### MG-B. Written escape before a word row (B.1a rule (b))

`W` is the key text of a word row (`mghForms[i].key` for `i` of `mghWordRows`: rows 10, 17, 18, 19, 20) and `H` is the part that the mask hides (`mghForms[i].hid`).

- **MG-B1.** For each of these rows and each `E`, and for `\\n`: `x` + `E` + `W` gives the mark of the row kind in place of `H`. The kinds are `secret` (10), `cookie` (17), `cli` (18, 19) and `secret` (20).
- **MG-B2.** For each of these rows and each `L` of `n`, `r`, `t`, `f`, `b`, `_`, `9`: `x` + `L` + `W` stays readable. For the rows 18 and 19, `x\N` + `W` stays readable (R1).
- **MG-B3. The url row.** For each `E`: `x` + `E` + the key text of row 9 gives the old output (R5).
- **MG-B4. The cookie end.** `V` is a cookie value of 8 or more characters with no backslash, no quote mark and no real line break, for example `sid=` + 12 characters of `[A-Za-z0-9]`.
  - `x\ncookie: V\nnext words here` gives `x\ncookie: [REDACTED:cookie]\nnext words here`.
  - `x\tCookie: V; a=b\\nnext` gives `x\tCookie: [REDACTED:cookie]\\nnext`.
  - `x\ncookie: V; path=/ "q" \n` gives `x\ncookie: [REDACTED:cookie]"q" \n` (the 0.25 end at the quote mark).
  - `x\ncookie: V and more` + a real line break + `next` gives `x\ncookie: [REDACTED:cookie]` + the real line break + `next`.
  - `x\nset-cookie: V\nnext words here`, `x\n cookie: V\nnext words here` and `x cookie: V\nnext` give the old output, which ends with the mark (R6).

### MG-C. Quote mark inside a password (B.1a rules 1, 2, 3)

`M` is `[REDACTED:secret]`. `NAME` is each of `password`, `passwd`, `passphrase`, `secret`, `secret_key`, `token`, `api_key`, `apikey`, `access-key`, `private_key`.

- **MG-C1. Rule 1.** `NAME = "hun\"ter2!x" z` gives `NAME = "M" z`. `NAME: 'hun\'ter2!x' z` gives `NAME: 'M' z`. `token="abc\"def" z` gives `token="M" z`. `{"token": "ab\"cd\"ef12"}` gives `{"token": "M"}`. `token="a\\b\"c d 1" z` gives `token="M" z`.
- **MG-C2. Rule 1, the fallbacks.** Each of these texts gives the old output: `token="hunter2!x\"` (no closing quote mark; the old output is `token="M"`), `token="{{abcdef\"}}"` (the value of rule 1 fails B.2; the old output is `token="M"}}"`), `token="ab\"" z`, `token="abc\"de" z` (7 characters), `token="${VAR}" z`, `token="ab\\" z="12345678"`, `password = "hunter2!x" and token: os.environ`.
- **MG-C3. Rule 2, the last row.** With `Q` = `'` and with `Q` = `"`:
  - `password=hunQter2!x z` gives `password=M z`. `token: hunQter2!x, z` gives `token: M, z`.
  - `password=hunter2!xQabc z` gives `password=M z` (the old mask shows `Qabc`).
  - `password=abcQdefg1 z` gives `password=M z` (the old mask hides nothing here).
  - `password=hunQter'2!x"y z` gives `password=M z` (the rule repeats).
  - Each of these gives the old output: `password=huQnter2!x z` (2 characters before the quote mark), `password=hunQ-ter2!x z`, `password=hun-Qter2!x z`, `password=hun$Qter2!x z`, `password=hun.Qter2!x z` (no safe character on one side), `password=hunter2!xQ z`, `password=hunter2!xQ` (nothing after the quote mark).
- **MG-C4. Rule 2, the `password is` row.** With `Q` as above:
  - `password is hunQter2xyz z` gives `password is M z`. `passphrase => hunter2!xQabc z` gives `passphrase => M z`.
  - Each of these gives the old output: `password is huQnter2xyz z`, `password is abcQde z` (6 characters), `password is hunter2!xQ z`.
  - With `L198` = `mghBody(mghAlnum, 198, 0)` (198 characters with letters and digits; a run of letters only or of digits only fails B.2 and gives another result): `password is L198'x z` gives `password is M z` (200 characters). `password is L198'xyz z` gives the old output `password is M'xyz z` (202 characters, R9).
- **MG-C5. Rule 3, texts that stay readable.** Each of these stays readable: `token = f"abc{x}"`, `token=notes.md's`, `password: shouldn't`, `password: don't`, `token=func(a'b12345) z`, `password=abc'defgh z`, `password is abc'defgh z`, `api_key = os.environ['KEY']`. The longest value alone decides (R10), so `token={{abc'defg1"h}} z` stays readable too.
- **MG-C6. Rule 3, the search goes on.** `token=notes.md's token=PW` gives `token=notes.md's token=M`. `password: shouldn't password=PW` gives `password: shouldn't password=M`.

### MG-D. The new mask hides each byte that the old mask hid

- **MG-D1. The comparison.** For a text `s` (H8), `out = owner.Mask(s)` shows no byte that the old mask hid when `mghInside(s, out)` is true. The exact way: each byte of `s` inside a span of `mghOld(s)` becomes the byte 0; `out` is cut at each mark (`\[REDACTED:[a-z]+\]`); the cut parts must stand in the changed `s` in that order, the first at the start and the last at the end, with one or more bytes between two parts. A byte 0 is in no cut part, so each byte that the old mask hid is under a mark. The comparison reads only `s`, the frozen copy and `out`. It does not read the kind of a mark.
- **MG-D2. The 5 texts.** `mghInside` is true for each of these 5 texts. Here `\n` and `\"` are written: a backslash and a letter or a quote mark. An early literal build of B.1a failed each of them.
  1. `x\nauthorization: basic Authorization: Bearer abcdefgh12345`
  2. `x\npassword is password is hunter2hunter2`
  3. `x\n` + `J1.J2.J1.J2.c2lnbmF0dXJl`, with `J1` = `ey` + `JhbGci` and `J2` = `ey` + `JzdWIi`
  4. `x\ncurl -u curl:xyz -u bob:secretpw`
  5. `token="{{abcdef\"}}"`
- **MG-D3. The forms.** `mghInside` is true for each text of this list, for each form `f` and `g` of `mghForms` and each `e` of: empty, `a`, `\\n`, `'`, `"`, `\"` and the 5 written escapes: `e + f.key`; `x + e + f.key + e + f.key`; `a + f.key + e + f.key + " " + f.start + f.tail`; `f.start + e + f.start + f.tail + e`; `g.start + e + f.key + e + g.key`.
- **MG-D4. Random texts.** `mghInside` is true for each of 40,000 texts: for each seed 6401 to 6408, `r := rand.New(rand.NewSource(seed))` and 5,000 calls of `mghText(r, false)`. The test also counts the texts whose output is not `mghOldMask(s)`, and fails when the count is under 400 (a throwaway build of B.1a gives 13,152): this proves that the texts reach the new search.

### MG-E. A text with no new form gives the old output

- **MG-E1.** A text is **plain** when `mghPlain(s)` is true: it has no backslash, and no `"` or `'` that has a safe character directly before it and directly after it. For each plain text, the new mask gives the old output (output and kind).
- **MG-E2. The texts.** For each form `f`: `f.key`, `f.start`, `f.start + f.tail`, `"a" + f.key`, `f.key + " " + f.key`, `"n" + f.key`, `"x " + f.key + "."`, each one if it is plain. And 40,000 calls: for each seed 6501 to 6504, 10,000 calls of `mghText(r, true)`; a text that is not plain is left out. The test fails when under 15,000 texts are plain or under 5,000 of them have a secret (a throwaway build gives 35,119 and 16,379).

### MG-F. Time

The limit is 2 s of CPU time of the test program for one call of `owner.Mask` on one text of 200 KB or more (`200 << 10` bytes). The test reads the CPU time (user and system) with `syscall.Getrusage(syscall.RUSAGE_SELF, ...)` directly before and directly after the call, and runs no other test code during the call. A text gets 3 tries; the lowest value counts. The test runs the call in a goroutine and waits 20 s of wall time: a call that is not back after 20 s fails the test at once (the search that it gave up ends with the test program, so `TestMGHZTime` is the last test of the file and stops at the first slow text). The test compares no output.

A run is `pre` + `piece` repeated + `post`, with `size/len(piece) + 1` pieces.

- **MG-F1. Repeated key starts, old and with a written escape.** For each form `f` of `mghForms`, these 6 runs (`pre`, `piece`, `post`): (empty, `f.start`, empty); (`a`, `f.start`, `f.tail + "- " + f.key`); (empty, `f.key + "_"`, `" " + f.key`); (`x`, `\n` + `f.start`, `f.tail`); (empty, `\n` + `f.key`, empty); (empty, `f.start` + `\t`, `f.tail`).
- **MG-F2. Repeated quote forms.** For each of these 13 pieces, the run with no `pre` and no `post`, and the run with the `post` `}} ` + `PW`: `token=fn(a'`, `token=ab1'`, `token={{a'`, `token=f'n(ab'`, `password=abc'x ` (with the blank), `password is ab1'`, `password is ab1'cd ` (with the blank), `token="a\"`, `token='a\'`, `token="\`, `token="ab\" ` (with the blank), `token=abc'`, `password=a1"b2'`.

On a throwaway build of B.1a with the way of MG-K4, the slowest of these 158 texts took 0.63 s of wall time (`a` + `curl ` repeated) on the build Mac.

### MG-G. Through the real program

- **MG-G1. `pa save` refuses each new form (V4).** In a chat that said one sentence before, each of these saves of kind `task` gives exit code 1, `status` `refused`, `reason` `secret:<kind>`, `id` null, and no `entries` row in any store file:
  - text with a key of an escape row directly after a written escape (`secret:aws` for an aws key, and so on);
  - why with such a key;
  - text with the curl form of MG-B1 after a written escape (`secret:cli`);
  - quote with the `password is` form after a written escape (`secret:secret`);
  - text with the rule 1 form `password = "hun\"ter2!x9"` (`secret:secret`);
  - text and why with a rule 2 form (`password=hun'ter2!x9`, `password is hun"ter2!x9`) (`secret:secret`).
  A text, a why and a quote have 300 bytes at most, and a quote 8 bytes or more: keep each field under 100 bytes.
- **MG-G2. `pa save` keeps readable text.** A save of kind `task` with the text `keep token=notes.md's as it is`, `the line password: shouldn't stay` or `the word task-B is no key` (`B` as in MG-A2) has exit code 0, a status that is not `refused`, and an `entries` row with that text.
- **MG-G3. The prompt hook stores masked words.** After one prompt hook with the typed text `the log shows x\n` + an aws key + ` and password=` + a rule 2 password + ` for now`, the `owner_inputs` row of that prompt has the `words` `the log shows x\n[REDACTED:aws] and password=[REDACTED:secret] for now`, and no file under `$PA_HOME` holds the bytes of the key or of the password. The same holds for a key of another escape row and for a word row form.
- **The place of a value in these texts.** The value class of the rows 18, 19, 20 and 21 holds the backslash: a written escape directly after such a value is part of the hidden text (`x\npassword is PW\nnext` gives `x\npassword is [REDACTED:secret]`). Only the cookie row ends before a backslash (R6). Put a blank after the value.

The author may add cases of the same kinds through W2 and W3. Each one uses a form whose exact output a clause of MG-A to MG-C fixes.

## 5. Written limits (LLD B.1a, "Known limits" and "Known wrong masks")

These cases stay as the LLD writes them. A test may state each one only as "`mghInside` is true" (H9):

- a key or a password that a real line break splits (f53);
- `\u000a` (or another `\u` code) before a key;
- an unquoted password with a written `\"` or `\'` inside (`password=hun\"ter2!x`);
- a name and a value in JSON text that is encoded twice (`\"password\":\"...\"`);
- a word with an apostrophe and a further sign after a name such as `password:` (`password: doesn't-matter`): the new mask can hide it;
- a quoted value that ends in a backslash (`token="C:\dir12\" and "more text"`): the new mask can hide the text up to the next quote mark of that line.

## 6. Clauses for the builder (MG-K)

- **MG-K1. The oracle of `internal/owner/f47_mask_test.go` stays, byte for byte:** the lines from `type f47Secret struct {` to the closing `}` of `func f47OldMask` (the type, the constants, `f47Row`, `f47Table`, the 3 regexes, `f47ValueOK`, `f47Span`, `f47Stat`, `f47Old`, `f47OldMask`). The gate compares the SHA-256 of these 128 lines with `34fd33d4c18e28dc31928d3aae3cc5e3990177dc4ac41ab1be47ea139a2e600d`; a line of this block that changes, also by `gofmt` or by a moved comment, fails the gate with `FAIL: f47_oracle_changed`. `f47Forms`, `f47Long`, `f47Text`, the seeds and each count that a test demands (`n < 30000`, `longRows != 10 || longTexts != 108 || inside != 18`, `atBorder < 195`, the counts of the random test and of the time test, `f47Limit`) stay too. The gate also checks that the 4 test functions, these counts and `f47Limit` are still there (`FAIL: f47_tests_changed`). `TestF47TableFrozen` stays as it is and passes: the 0.25 search keeps the table and the value filter with no change.
- **MG-K1a. What changes in that file.** `f47Same`, the border texts, the long refused matches, the table of hard cases, `TestF47Random` and `TestF47Time` (`f47CheckLong`) demand that `findSecrets`, `mask` and `SecretKind` give exactly the result of the oracle. Change a check to "each span of the oracle lies inside a span of the new mask" only where B.1a needs it: for a text that is not plain (MG-E1). For a plain text the check stays "equal". Tried on a throwaway build: with this change, and with a `findSecrets` that gives a span of both searches once, each test of the file passes and no count changes.
- **MG-K2. Names.** No file of the repo has a top-level name that starts with `mgh` or `TestMGH`, and `internal/owner/` has no file `zz_mgh_hidden_test.go`. The tests of the builder are in `internal/owner/mask_gaps_test.go`.
- **MG-K3. The 2 functions stay:** `func Mask(s string) string` and `func SecretKind(s string) string` in the package `owner`, with no new argument and no new result.
- **MG-K4. Time (R14).** Rule 3 must not read a long value again for each match. A way that was tried: (1) the end of a quote chain depends only on the place of the quote mark, once 3 characters stand before the first one, so keep it in a table for the search; (2) check the cheap parts of B.2 first, on the start of the value and on its end (the code start `[A-Za-z_][\w.]*[(\[]`, the form `{{...}}`), before a pass over the whole value. A cookie value after a written escape needs the same care: do not match the 0.25 value to the end of the line and then cut it.
- **MG-K5. Released tests.** No released test changes but those of `internal/owner/f47_mask_test.go`. Tried on a throwaway build: `go test ./internal/...` fails only in `TestF47HardCases`, `TestF47Random` and `TestF47Time` before MG-K1a, and the Python suites of the gate pass with no change.
- **MG-K6. `findSecrets` and the callers.** No caller of `Mask`, `Clean` or `SecretKind` changes. `pa save` (V4) and each stored text get the new mask through these functions.

## 7. Open points and what a command cannot prove

Open (no test; the author writes a `QUESTION:` line if a case needs one of them):

1. A backslash and an upper-case `N`, `R`, `T`, `F` or `B` before the rows 10, 17 and 20 (R1).
2. A cookie after a written escape with under 8 value characters before the next backslash (R6).
3. Rule 2 on the `password is` row with an opening quote mark before the value (R9).
4. A value of rule 1 with over 200 units, and a text in which the forms of rule 1 and rule 2 start at the same place in 2 ways.
5. The kind of a mark where a new span and an old span of another kind join (R11).
6. Invalid UTF-8 and the byte 0 in a text with a new form. (For a text with no backslash and no quote mark, the released tests of `f47_mask_test.go` cover each byte value.)

Not provable by a command:

- "The 0.25 search runs with no change" as a fact about the code. The commands prove its effect: MG-D (no byte that the old mask hid is shown) and MG-E (a plain text gives the old output).
- "No text that is already stored is masked again": no command of this work reads old rows.
- I6 ("no secret stored") for every text column. MG-G3 proves one stored path; the released suites of the gate prove the other paths with the old forms.

# Part 2. Extract of the LLD, word for word

From `docs/design/lld.md` at commit e98938b. "0.25" is the release before this work.

## Appendix B, the note on regexes

Regexes are Python `re` syntax as in 0.25. Go RE2 has no look-around: implement `(?<![…])X` as "X where the char before is not in the class or is the start", and `(?!…)` likewise.

## B.1, B.1a and B.2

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

B.1a Additions to the table (ADR-0017). The mask runs two searches on the same text: the 0.25 search (the table and the rules above, with no change) and the search with the 2 rules below. The spans of both searches go together through the overlap rule of B.1. So each 0.25 span lies inside a span of the new mask.
- **Written escape.** A written escape is a backslash and then one lower-case letter `n`, `r`, `t`, `f` or `b`; a backslash before that backslash changes nothing. (a) For a row with refused chars before the match, the letter of a written escape directly before the match does not refuse it, and the search after a refused match does not skip such a start. (b) For a row that starts with `\b` (url, authorization, cookie, both cli rows, `password is`), the start `\b` becomes `(?:\b|\\[nrtfb])`; a cookie value that is found after a written escape also ends before the next backslash. The text itself is not changed before the search. No other part of a row changes.
- **Quote inside a password.** (1) Last row only: before the 0.25 quoted forms, try `"(?:[^"\\\n]|\\[^\n]){1,200}"` and the same form with `'`. If this form does not match, or its value does not pass B.2, use the 0.25 forms at the same place. (2) Last row and `password is` row, unquoted value: a `"` or `'` and the value chars after it are added to the value, and this repeats, while 3 or more chars of the value stand before that quote, counted from the value start, and the char directly before it and the char directly after it are each from `[A-Za-z0-9!@#%^&*]`. For the `password is` row the limit of 8 to 200 chars applies to the longer value. (3) The longer value is used only if it passes B.2 as it is and also with each `"` and `'` taken out. If not, the 0.25 match is used with its 0.25 end, and the search goes on after that end.

Known limits: a key or password that a line break splits (f53: a part that a row matches alone is masked, each other part stays readable); `\u000a` before a key; an unquoted password with a written `\"` inside JSON text; a name and value in JSON text that is encoded twice (`\"password\":\"…\"`). Known wrong masks: a word with an apostrophe and a further sign after a name such as `password:` (`doesn't-matter`); a quoted value that ends in a backslash takes the text up to the next quote on that line.

B.2 Value filter (`_value_ok`): true when the value has 8+ chars, is not only digits, does not fully match `[A-Za-z_.]+`, does not match `[A-Za-z_][\w.]*[(\[]` at its start, and does not fully match `\$\{?\w+\}?|<[A-Za-z_ -]*>|\{\{.*\}\}`.

## Section 4.2 (cleaning of every stored free-text field), step 3

3. Secret masking (B.1) for stored transcript-derived text; for `pa save` and handoff fields a secret refuses the write (V4).

## The verifier row V4 (`pa save`)

| # | Check | Result |
|---|---|---|
| V4 | Secret scan (B.1) on text, why, quote, labels | `refused`, `secret:<kind>` |

## The invariant I6

| I6 | No secret stored: the B.1 scan over every text column of 2.3 and 2.4, views, plan files, logs and the Plot Armor md sections finds nothing (masks are not hits). | all |

# Part 3. Code

## 3.1 Support code of `mgh_owner_test.go.txt`

Copy it as it is to the start of the hidden Go file. Add to its import block the imports that the tests need (`fmt`, `syscall`, `testing`, `time` and `github.com/pratikgh0se/lossless-handoff/internal/owner`). `mghTable`, `mghValueOK`, `mghOld` and `mghOldMask` are the frozen copy of the old mask: do not change them. Each key of `mghForms` is joined from pieces; `f.hid` is the part of `f.key` that the mask hides (for a row of group 0 it is the whole key).

```go
package owner_test

// Support code of the hidden Go tests of the work mask-gaps. Copy it as it is.
// Each name starts with mgh. It uses only owner.Mask and owner.SecretKind.
//
// mghOld is a frozen copy of the mask before this work (LLD B.1, 0.25). It is
// the reference of the clauses MG-D and MG-E: do not change it.

import (
	"cmp"
	"math/rand"
	"regexp"
	"slices"
	"strings"
)

type mghSecret struct {
	kind          string
	re            *regexp.Regexp
	group         int
	before, after string
}

const (
	mghDigits = "0123456789"
	mghAlnum  = mghDigits + "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	mghToken  = mghAlnum + "_-"
)

func mghRow(kind, re string, group int, before string) mghSecret {
	return mghSecret{kind: kind, re: regexp.MustCompile(re), group: group, before: before}
}

// mghTable is the table of B.1 before this work, row for row (rows 0 to 21).
var mghTable = []mghSecret{
	mghRow("aws", `(?:AKIA|ASIA)[0-9A-Z]{16}`, 0, mghToken),
	mghRow("github", `gh[pousr]_[A-Za-z0-9]{20,}`, 0, mghToken),
	mghRow("github", `github_pat_[A-Za-z0-9_]{20,}`, 0, mghToken),
	mghRow("slack", `xox[abprs]-[A-Za-z0-9-]{10,}`, 0, mghToken),
	mghRow("anthropic", `sk-ant-[A-Za-z0-9_-]{16,}`, 0, mghToken),
	mghRow("openai", `sk-[A-Za-z0-9_-]{16,}`, 0, mghToken),
	mghRow("google", `AIza[0-9A-Za-z_-]{35}`, 0, mghToken),
	mghRow("jwt", `eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`, 0, mghToken),
	mghRow("pem", `(?s)-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----.*?-----END [A-Z0-9 ]{0,40}PRIVATE KEY-----`, 0, ""),
	mghRow("url", `(?i)\b[a-z][a-z0-9+.-]{1,20}://[^\s/:@]{1,100}:([^\s/@]{3,200})@`, 1, ""),
	mghRow("secret", `(?i)\bauthorization["']?\s*[:=]\s*["']?(?:bearer|basic)\s+([A-Za-z0-9._~+/=-]{8,})`, 1, ""),
	mghRow("stripe", `(?:[sr]k|pk)_(?:live|test)_[A-Za-z0-9]{16,}`, 0, mghToken),
	mghRow("stripe", `whsec_[A-Za-z0-9]{24,}`, 0, mghToken),
	mghRow("gitlab", `gl(?:pat|dt|rt|cbt|ptt)-[A-Za-z0-9_-]{20,}`, 0, mghToken),
	mghRow("huggingface", `hf_[A-Za-z0-9]{30,}`, 0, mghToken),
	{kind: "telegram", re: regexp.MustCompile(`\d{8,10}:AA[A-Za-z0-9_-]{33}`), before: mghAlnum, after: mghToken},
	mghRow("slack", `https://hooks\.slack\.com/(?:services|workflows|triggers)/([A-Za-z0-9/_-]{20,})`, 1, ""),
	mghRow("cookie", `(?i)\b(?:set-)?cookie["']?[ \t]*:[ \t]*([^\n"']{8,})`, 1, ""),
	mghRow("cli", `\b(?:mysql|mysqldump|mysqladmin|mariadb)\b[^\n|;&]{0,200}?\s-p([^\s"']{3,200})`, 1, ""),
	mghRow("cli", `\bcurl\b[^\n|;&]{0,300}?\s(?:-u|--user)[ =]+["']?[^\s:"']{1,100}:([^\s"']{3,200})`, 1, ""),
	mghRow("secret", "(?i)\\b(?:password|passwd|passphrase|passcode)[ \\t]+(?:is|was|:|=>|->)[ \\t]+[\"'\\x60]?([^\\s\"'\\x60,;]{8,200})", 1, ""),
	mghRow("secret", "(?i)(?:password|passwd|passphrase|secret(?:[_-]?key)?|token|api[_-]?key|apikey|access[_-]?key|private[_-]?key)[\"']?\\s*[:=][ \\t]*(?:bearer[ \\t]+)?(\"[^\"\\n]{1,200}\"|'[^'\\n]{1,200}'|[^\\s\"'\\x60,;]+)", 1, ""),
}

var (
	mghLettersOnly = regexp.MustCompile(`^[A-Za-z_.]+$`)
	mghCodeStart   = regexp.MustCompile(`^[A-Za-z_][\w.]*[(\[]`)
	mghPlaceholder = regexp.MustCompile(`^(?:\$\{?\w+\}?|<[A-Za-z_ -]*>|\{\{.*\}\})$`)
)

// mghValueOK is the value filter of B.2.
func mghValueOK(v string) bool {
	return len([]rune(v)) >= 8 && strings.Trim(v, mghDigits) != "" && !mghLettersOnly.MatchString(v) &&
		!mghCodeStart.MatchString(v) && !mghPlaceholder.MatchString(v)
}

type mghSpan struct {
	from, to int
	kind     string
}

// mghOld gives the spans of the mask before this work, joined: the spans are
// in order, they do not overlap, and each has the kind that the old mask
// prints. Its time grows with the square of some long texts: use it on a text
// of under 4,000 bytes only.
func mghOld(s string) []mghSpan {
	var spans []mghSpan
	for _, p := range mghTable {
		for pos := 0; pos < len(s); {
			m := p.re.FindStringSubmatchIndex(s[pos:])
			if m == nil {
				break
			}
			start, end := pos+m[0], pos+m[1]
			if (start > 0 && strings.IndexByte(p.before, s[start-1]) >= 0) ||
				(end < len(s) && strings.IndexByte(p.after, s[end]) >= 0) {
				pos = start + 1
				continue
			}
			from, to := pos+m[2*p.group], pos+m[2*p.group+1]
			pos = end
			if p.kind == "secret" {
				if to-from >= 2 && (s[from] == '"' || s[from] == '\'') && s[to-1] == s[from] {
					from, to = from+1, to-1
				}
				if !mghValueOK(s[from:to]) {
					continue
				}
			}
			if v := s[from:to]; strings.HasPrefix(v, "[REDACTED") || strings.HasPrefix(v, "[redacted]") {
				continue
			}
			spans = append(spans, mghSpan{from, to, p.kind})
		}
	}
	slices.SortStableFunc(spans, func(a, b mghSpan) int { return cmp.Or(a.from-b.from, b.to-a.to) })
	var joined []mghSpan
	for i := 0; i < len(spans); {
		sp := spans[i]
		for i++; i < len(spans) && spans[i].from < sp.to; i++ {
			sp.to = max(sp.to, spans[i].to)
		}
		joined = append(joined, sp)
	}
	return joined
}

// mghOldMask is the output of the mask before this work.
func mghOldMask(s string) string {
	var out strings.Builder
	done := 0
	for _, sp := range mghOld(s) {
		out.WriteString(s[done:sp.from] + "[REDACTED:" + sp.kind + "]")
		done = sp.to
	}
	return out.String() + s[done:]
}

// mghOldKind is the SecretKind of the mask before this work.
func mghOldKind(s string) string {
	if spans := mghOld(s); len(spans) > 0 {
		return spans[0].kind
	}
	return ""
}

var mghMark = regexp.MustCompile(`\[REDACTED:[a-z]+\]`)

// mghInside reports that out, the output of the new mask for s, shows no byte
// that the old mask hid (clause MG-D1). The way: each byte of s that the old
// mask hid becomes the byte 0; out is cut at each mark `[REDACTED:<kind>]`;
// the cut parts must stand in the changed s in that order, the first at the
// start and the last at the end, with one or more bytes between two parts.
// A byte 0 can only stand between two parts, so it is under a mark.
// s must be valid UTF-8 with no byte 0.
func mghInside(s, out string) bool {
	b := []byte(s)
	for _, sp := range mghOld(s) {
		for i := sp.from; i < sp.to; i++ {
			b[i] = 0
		}
	}
	parts := mghMark.Split(out, -1)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	re, err := regexp.Compile(`(?s)^` + strings.Join(parts, `.+`) + `$`)
	return err == nil && re.Match(b)
}

// mghPlain reports that s has no written escape and no quote inside a value
// in the sense of clause MG-E1: no backslash, and no `"` or `'` that has a
// char of [A-Za-z0-9!@#%^&*] directly before it and directly after it.
func mghPlain(s string) bool {
	const safe = mghAlnum + "!@#%^&*"
	if strings.Contains(s, `\`) {
		return false
	}
	for i := 1; i+1 < len(s); i++ {
		if (s[i] == '"' || s[i] == '\'') && strings.IndexByte(safe, s[i-1]) >= 0 && strings.IndexByte(safe, s[i+1]) >= 0 {
			return false
		}
	}
	return true
}

// mghBody is n bytes that cycle through class, from its byte number shift.
func mghBody(class string, n, shift int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = class[(shift+i*7)%len(class)]
	}
	return string(b)
}

// mghForm is the made-up key text of one row of mghTable. No whole key is a
// literal: each one is joined from pieces when the test runs.
type mghForm struct {
	kind  string
	start string   // the start of the key form; a time test repeats it
	tail  string   // text that ends a run of repeated starts as a key
	key   string   // a text that the row finds when it stands alone
	hid   string   // the part of key that the mask hides
	parts []string // more pieces for the random texts
}

const (
	mghUpper  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ" + mghDigits
	mghValue  = mghAlnum + "._~+/=-"
	mghHooks  = "https://hooks." + "slack.com/"
	mghPEMEnd = "PRIVATE " + "KEY-----"
)

// mghPw is a made-up password with no quote and no backslash.
var mghPw = "S3cr" + "etpw1x"

// mghForms has one element for each row of mghTable, in the order of the table.
var mghForms = func() []mghForm {
	tg := "1234" + "5678"
	pw := mghPw
	pem := "-----BEGIN RSA " + mghPEMEnd + "\nabc\n-----END RSA " + mghPEMEnd
	whole := func(kind, start, tail, key string, parts ...string) mghForm {
		return mghForm{kind, start, tail, key, key, parts}
	}
	part := func(kind, start, tail, key, hid string, parts ...string) mghForm {
		return mghForm{kind, start, tail, key, hid, parts}
	}
	bearer := mghBody(mghValue, 12, 5)
	hook := "T0/B0/" + mghBody(mghAlnum, 20, 5)
	return []mghForm{
		whole("aws", "AK"+"IA", mghBody(mghUpper, 16, 0), "AK"+"IA"+mghBody(mghUpper, 16, 3),
			"AS"+"IA", mghBody(mghUpper, 15, 1), mghBody(mghUpper, 17, 2), "A", "9", "a"),
		whole("github", "gh"+"p_", mghBody(mghAlnum, 20, 0), "gh"+"o_"+mghBody(mghAlnum, 20, 5),
			"gh"+"s_", "gh"+"x_", mghBody(mghAlnum, 19, 1), mghBody(mghAlnum, 26, 2), "_", "gh"),
		whole("github", "github_"+"pat_", mghBody(mghAlnum, 20, 0), "github_"+"pat_"+mghBody(mghAlnum+"_", 22, 5),
			"github_", "pat_", mghBody(mghAlnum, 19, 1), mghBody(mghAlnum, 9, 2), "_"),
		whole("slack", "xo"+"xb-", mghBody(mghAlnum, 10, 0), "xo"+"xp-"+mghBody(mghAlnum+"-", 12, 5),
			"xo"+"xa-", "xox", mghBody(mghAlnum, 9, 1), mghBody(mghAlnum, 4, 2), "-", "b-"),
		whole("anthropic", "sk-"+"ant-", mghBody(mghAlnum, 16, 0), "sk-"+"ant-"+mghBody(mghToken, 18, 5),
			"sk-", "ant-", mghBody(mghAlnum, 15, 1), mghBody(mghAlnum, 8, 2), "-", "_"),
		whole("openai", "sk-", mghBody(mghAlnum, 16, 0), "sk-"+mghBody(mghToken, 17, 5),
			"sk", mghBody(mghAlnum, 15, 1), mghBody(mghAlnum, 8, 2), mghBody(mghAlnum, 13, 3), "-", "_"),
		whole("google", "AI"+"za", mghBody(mghToken, 35, 0), "AI"+"za"+mghBody(mghToken, 35, 5),
			mghBody(mghAlnum, 34, 1), mghBody(mghAlnum, 36, 2), mghBody(mghAlnum, 31, 3), "-", "_", "A"),
		whole("jwt", "ey"+"J", ".a.b", "ey"+"Jab.cd.ef",
			".", ".", "a", "bc", "-", "_", "ey"+"J0", "..", "x", "ey"+"J."),
		whole("pem", "-----BEGIN "+mghPEMEnd, "\nabc\n-----END "+mghPEMEnd, pem,
			"-----BEGIN ", "-----END ", mghPEMEnd, "RSA ", "EC ", "\n", "abc", mghBody(mghUpper, 40, 0)+" ", mghBody(mghUpper, 41, 0)),
		part("url", "http://a:", "pw1@", "https://user:"+pw+"@host", pw,
			"http://", "s3://", "a+b.c-d://", "x://", "user", ":", "@", "pw1", "p", "/", " ", "host", mghBody(mghAlnum, 100, 0), mghBody(mghAlnum, 21, 0), "x"),
		part("secret", "authorization: bearer ", mghBody(mghValue, 8, 0), "Authorization: Bearer "+bearer, bearer,
			"authorization", "Authorization", `"`, "'", ":", "=", " ", "  ", "bearer", "Basic", "\n", mghBody(mghValue, 7, 1), "x", "_"),
		whole("stripe", "sk_"+"live_", mghBody(mghAlnum, 16, 0), "rk_"+"test_"+mghBody(mghAlnum, 18, 5),
			"sk_", "pk_", "rk_", "live_", "test_", mghBody(mghAlnum, 15, 1), mghBody(mghAlnum, 7, 2), "_"),
		whole("stripe", "wh"+"sec_", mghBody(mghAlnum, 24, 0), "wh"+"sec_"+mghBody(mghAlnum, 25, 5),
			mghBody(mghAlnum, 23, 1), mghBody(mghAlnum, 12, 2), "_", "wh"),
		whole("gitlab", "gl"+"pat-", mghBody(mghAlnum, 20, 0), "gl"+"dt-"+mghBody(mghToken, 22, 5),
			"gl"+"rt-", "gl"+"cbt-", "gl"+"ptt-", "gl", mghBody(mghAlnum, 19, 1), mghBody(mghAlnum, 9, 2), "-", "_"),
		whole("huggingface", "hf"+"_", mghBody(mghAlnum, 30, 0), "hf"+"_"+mghBody(mghAlnum, 31, 5),
			mghBody(mghAlnum, 29, 1), mghBody(mghAlnum, 14, 2), "_", "hf"),
		whole("telegram", tg+":AA", mghBody(mghAlnum, 33, 0), tg+":AA"+mghBody(mghToken, 33, 5),
			tg, tg+"9", tg+"90", tg[:7], tg+"901", ":AA", mghBody(mghAlnum, 33, 1), mghBody(mghAlnum, 32, 2),
			mghBody(mghAlnum, 34, 3), mghBody(mghAlnum, 24, 4)+"-", mghBody(mghAlnum, 22, 4)+"_", mghBody(mghAlnum, 23, 6)+"-",
			"_", "-", ":", "9", "x", "A"),
		part("slack", mghHooks+"services/", mghBody(mghAlnum, 20, 0), mghHooks+"workflows/"+hook, hook,
			mghHooks, "services/", "triggers/", "workflows/", mghBody(mghAlnum, 19, 1), "T0/B0/", "/", "x"),
		part("cookie", "cookie: ", "sid=abc12345", "Cookie: sid=abc12345; Path=/", "sid=abc12345; Path=/",
			"cookie", "Cookie", "set-", `"`, "'", ":", " ", "\t", "\n", "sid=abcdef12", "short", "x", "_"),
		part("cli", "mysql ", "-u root -p"+pw, "mysql -u root -p"+pw+" db", pw,
			"mysql", "mysqldump", "mysqladmin", "mariadb", " ", " -u root", " -p", "-p", "pw1", pw, "|", ";", "&", "\n", `"`,
			mghBody(mghAlnum, 200, 0), mghBody(mghAlnum, 201, 0), mghBody(mghAlnum, 199, 0), "x", "_"),
		part("cli", "curl ", "-u user:"+pw, "curl -"+"u user:"+pw+" http://x", pw,
			"curl", " ", " -u", " --user", "=", "user", ":", "pw1x", pw, `"`, "'", "|", ";", "\n", " -u ", mghBody(mghAlnum, 100, 0),
			mghBody(mghAlnum, 101, 0), mghBody(mghAlnum, 200, 0), "x"),
		part("secret", "password is ", pw, "password is "+pw, pw,
			"password", "Passwd", "passphrase", "passcode", " ", "\t", "is", "was", ":", "=>", "->", `"`, "'", "`", pw, pw[:7],
			mghBody(mghAlnum, 200, 0), mghBody(mghAlnum, 201, 0), ",", ";", "x", "my", "_"),
		part("secret", "token=", pw, "api_key="+pw, pw,
			"password", "Secret", "secret_key", "secret-key", "token", "api_key", "apikey", "api-key", "access_key", "private-key",
			`"`, "'", " ", "\t", "\n", ":", "=", "bearer", "Bearer ", `"quoted val 1"`, "'q v 22 x'", "hunter2!x", "12345678", "abcdefgh",
			"os.environ", "func(arg)x", "${VARNAME}", "$VARNAME1", "<your-key>", "{{ value }}", "[REDACTED:secret]", "[redacted]",
			"[REDACTED", "a1b2c3d4", "short", "\u00e91\u00e92\u00e93", "\u00e91\u00e92\u00e93\u00e94", ",", ";", "`", "x", mghBody(mghAlnum, 200, 0), mghBody(mghAlnum, 201, 0)),
	}
}()

// mghEscRows are the rows of clause MG-A (a row with refused chars before the
// match); mghWordRows are the rows of clause MG-B that the old mask does not
// find after a written escape (the url row is found by the old mask too).
var (
	mghEscRows  = []int{0, 1, 2, 3, 4, 5, 6, 7, 11, 12, 13, 14, 15}
	mghWordRows = []int{10, 17, 18, 19, 20}
)

// mghEscapes are the written escapes: a backslash and one of n, r, t, f, b.
var mghEscapes = []string{`\n`, `\r`, `\t`, `\f`, `\b`}

// mghShared are pieces that each random text can hold.
var mghShared = []string{" ", " ", "\n", ".", ".", "-", "_", ":", "a", "Z", "0", `"`, "/", "@", "=", "x "}

// mghNew are the pieces of the forms of B.1a: written escapes, quotes, names
// and values with a quote inside.
var mghNew = []string{`\n`, `\n`, `\n`, `\r`, `\t`, `\f`, `\b`, `\\n`, `\`, `\\`, `\"`, `\'`, `"`, `'`, `'`, "n", "t",
	"password=", "password: ", "token=", `token="`, "api_key='", "password is ", "passwd => ",
	"hun'ter2!x", `hun"ter2!x`, "notes.md's", "shouldn't", `f"abc{x}"`, "abc'defg1", "func(a'b12345)", `{{abcdef\"}}`,
	"ab1'", "a'b", "!x'", "'9z", `x\n`, `\ncookie: `, `\ncurl -u u:`, `\nmysql -p`, `\nauthorization: basic `}

// mghUnit is a key form of f, whole, cut or doubled, with a random byte in
// front of it and after it.
func mghUnit(r *rand.Rand, f mghForm) string {
	edge := func() string {
		switch r.Intn(8) {
		case 0, 1:
			return string(mghToken[r.Intn(len(mghToken))])
		case 2:
			return mghShared[r.Intn(len(mghShared))]
		case 3, 4:
			return mghNew[r.Intn(len(mghNew))]
		}
		return ""
	}
	var mid string
	switch r.Intn(8) {
	case 0:
		mid = f.start + f.tail
	case 1:
		mid = f.start + f.start + f.tail
	case 2:
		mid = f.key[:r.Intn(len(f.key)+1)]
	case 3:
		mid = f.key[:r.Intn(len(f.key)+1)] + f.key
	case 4:
		mid = f.key + f.parts[r.Intn(len(f.parts))]
	case 5:
		mid = f.parts[r.Intn(len(f.parts))] + f.key
	default:
		mid = f.key
	}
	return edge() + mid + edge()
}

// mghText is one random text from pieces of the key forms. With plain true it
// has no piece of mghNew. The text is valid UTF-8 with no byte 0 and has under
// 4,000 bytes.
func mghText(r *rand.Rand, plain bool) string {
	var rows []mghForm
	switch r.Intn(10) {
	case 0: // all rows
		rows = mghForms
	case 1, 2: // two rows
		rows = []mghForm{mghForms[r.Intn(len(mghForms))], mghForms[r.Intn(len(mghForms))]}
	default: // one row
		rows = []mghForm{mghForms[r.Intn(len(mghForms))]}
	}
	var pool []string
	for _, f := range rows {
		pool = append(pool, f.start, f.start, f.tail, f.key)
		pool = append(pool, f.parts...)
	}
	if len(rows) < len(mghForms) {
		pool = append(pool, mghShared...)
	}
	units := r.Intn(3) // 0 = pieces only, 1 = pieces and units, 2 = units only
	var b strings.Builder
	for n := 1 + r.Intn(12); n > 0 && b.Len() < 700; n-- {
		if !plain && r.Intn(3) == 0 {
			b.WriteString(mghNew[r.Intn(len(mghNew))])
		}
		if units == 2 || (units == 1 && r.Intn(2) == 0) {
			u := mghUnit(r, rows[r.Intn(len(rows))])
			if plain && !mghPlain(u) {
				continue
			}
			b.WriteString(u)
			continue
		}
		piece := pool[r.Intn(len(pool))]
		switch r.Intn(12) {
		case 0: // a cut piece
			piece = piece[:r.Intn(len(piece)+1)]
		case 1: // one byte of the refused sets
			piece = string(mghToken[r.Intn(len(mghToken))])
		}
		b.WriteString(strings.ToValidUTF8(piece, "?"))
	}
	return b.String()
}
```

## 3.2 The form of a test in that file

An example of 2 tests. The author writes the tests of the clauses MG-A to MG-F in this form.

```go
// ... the support code above, then:

// MG-A1: a key directly after a written escape gets the mark of its row.
func TestMGHA1EscapeBeforeKey(t *testing.T) {
	for _, i := range mghEscRows {
		f := mghForms[i]
		for _, e := range mghEscapes {
			in, want := "x"+e+f.key+" z", "x"+e+"[REDACTED:"+f.kind+"] z"
			if got := owner.Mask(in); got != want {
				t.Errorf("row %d: Mask(%q)\n got  %q\n want %q", i, in, got, want)
			}
			if got := owner.SecretKind(in); got != f.kind {
				t.Errorf("row %d: SecretKind(%q) = %q, want %q", i, in, got, f.kind)
			}
		}
	}
}

// MG-D2: the output shows no byte that the old mask hid.
func TestMGHD2FiveTexts(t *testing.T) {
	s := `x\npassword is password is hunter2hunter2`
	if out := owner.Mask(s); !mghInside(s, out) {
		t.Errorf("Mask(%q)\n got %q\n old %q", s, out, mghOldMask(s))
	}
}
```

## 3.3 The hidden runner `run_mg.py`

```python
#!/usr/bin/env python3
"""Hidden runner of the work mask-gaps. Usage: run_mg.py. It runs the files test_m1_*.py of its folder."""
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


def main():
    sys.dont_write_bytecode = True
    sys.path.insert(0, HERE)
    ran, ok = 0, True
    loader = unittest.TestLoader()
    for path in sorted(glob.glob(os.path.join(glob.escape(HERE), "test_m1_*.py"))):
        name = os.path.basename(path)[:-3]
        try:
            module = importlib.import_module(name)
        except Exception:
            print("FAIL: %s" % name, flush=True)
            ok = False
            continue
        for test in tests_of(loader.loadTestsFromModule(module)):
            result = unittest.TestResult()
            test.run(result)
            ran += 1
            passed = result.wasSuccessful() and not result.skipped
            ok = ok and passed
            print("%s: %s" % ("PASS" if passed else "FAIL", test.id().split(".")[-1]), flush=True)
    return 0 if ok and ran > 0 else 1      # a run with no test fails


if __name__ == "__main__":
    sys.exit(main())
```

## 3.4 The visible example test `tests/pa/examples/test_mg_1_example.py`

The hidden folder can not read this file: copy the harness (`MgCase` and the functions before it) into the hidden helper or into `test_m1_*.py`.

```python
"""Example test of the work mask-gaps (contract clauses MG-G1 and MG-G2 of .zenkai/mask-gaps/contract.md).

The secret mask (LLD B.1, B.1a) also finds a key directly after a written escape and a password with a
quote mark inside. This file tests the 2 ways through the real program:

1. `pa save` refuses a text, a why and a task quote with each new form: status `refused`, reason
   `secret:<kind>` (V4). A text that B.1a keeps readable is saved.
2. The prompt hook stores the words of the owner with the mask. No file under PA_HOME holds the key.

A written escape is 2 characters: a backslash and one of the letters n, r, t, f, b. In this file `ESC_N`
is the written `\\n`. It is not a line break.

The binary before this work finds none of the new forms: it saves each text of test 1 and stores the
key of test 2 as it is.

Rules: Python 3 standard library only. The binary is the file that env PA_BIN names; its file name is
`pa`. Each `pa` run gets a full, explicit environment with a temp HOME, PA_HOME and PA_CLAUDE_HOME.
Each key is made up and joined from pieces at run time: no key is in this file.
"""
import datetime
import json
import os
import re
import shutil
import sqlite3
import subprocess
import tempfile
import unittest
import uuid

NOW = "2026-12-02T10:00:00Z"
BASE = "use postgres for the billing database"
ESC_N = "\\" + "n"          # a written line break code: a backslash and the letter n
ESC_T = "\\" + "t"

# A program with the name of the model CLI, first on PATH. No test may reach it.
TRAP = """#!/bin/sh
echo called >> "$(dirname "$0")/called"
exit 1
"""


def run_of(alphabet, n, shift=0):
    return "".join(alphabet[(i * 7 + shift) % len(alphabet)] for i in range(n))


UPPER = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
MIXED = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"


def aws_key():
    return "AK" + "IA" + run_of(UPPER, 16, 3)


def github_key():
    return "gh" + "p_" + run_of(MIXED, 24, 5)


def pw():
    """A made-up password with no quote mark and no backslash."""
    return "S3cr" + "etpw1x"


def quoted_pw(quote):
    """A made-up password with one quote mark inside: 3 characters, the quote mark, 7 characters."""
    return "hun" + quote + "ter2" + "!x9"


def ms(text):
    return text[:19] + ".000Z"


class MgCase(unittest.TestCase):
    """One temp folder T for each test: T/pa (PA_HOME), T/claude (PA_CLAUDE_HOME), T/home (HOME), T/work."""

    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin) and os.path.basename(self.bin) == "pa"):
            self.fail("PA_BIN does not name the pa binary")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-mg-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.pa_home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.home = os.path.join(self.t, "home")
        self.trap = os.path.join(self.t, "trap")
        self.root = os.path.join(self.t, "work", "lossless-handoff")
        for d in (self.claude, self.home, self.trap, self.root):
            os.makedirs(d)
        trap = os.path.join(self.trap, "claude")
        with open(trap, "w") as f:
            f.write(TRAP)
        os.chmod(trap, 0o755)
        subprocess.run(["git", "init", "-q", self.root], check=True, capture_output=True, timeout=30,
                       env=self.env(NOW))
        self.clock = datetime.datetime.strptime(NOW, "%Y-%m-%dT%H:%M:%SZ")
        self.sid = str(uuid.uuid4())
        slug = re.sub(r"[^A-Za-z0-9]", "-", self.root)
        self.transcript = os.path.join(self.claude, "projects", slug, self.sid + ".jsonl")
        os.makedirs(os.path.dirname(self.transcript))
        open(self.transcript, "a").close()
        self.parent = None

    def tearDown(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap, "called")), "a test reached the model CLI")

    # ---- running the binary ---------------------------------------------------
    def env(self, now, **extra):
        e = {
            "PA_HOME": self.pa_home, "PA_CLAUDE_HOME": self.claude, "HOME": self.home, "PA_NOW": now,
            "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
            "PATH": self.trap + os.pathsep + os.environ.get("PATH", "/usr/bin:/bin"),
        }
        e.update(extra)
        return e

    def now(self):
        return self.clock.strftime("%Y-%m-%dT%H:%M:%SZ")

    def tick(self, seconds=10):
        self.clock += datetime.timedelta(seconds=seconds)

    def pa(self, *args, stdin="", **extra):
        """Run pa in the project root. Returns (exit code, stdout, stderr)."""
        p = subprocess.run([self.bin] + list(args), input=stdin.encode("utf-8"), capture_output=True,
                           cwd=self.root, env=self.env(self.now(), **extra), timeout=30)
        return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")

    # ---- the chat ---------------------------------------------------------------
    def say(self, text):
        """The owner types a message: a transcript record (LLD J.1), then the prompt hook (LLD J.2)."""
        self.tick()
        prompt_id, rid = str(uuid.uuid4()), str(uuid.uuid4())
        stamp = (self.clock - datetime.timedelta(seconds=1)).strftime("%Y-%m-%dT%H:%M:%S.000Z")
        record = {"type": "user", "uuid": rid, "parentUuid": self.parent, "sessionId": self.sid, "timestamp": stamp,
                  "cwd": self.root, "message": {"role": "user", "content": text}, "entrypoint": "cli",
                  "promptSource": "typed", "promptId": prompt_id, "origin": {"kind": "human"}}
        with open(self.transcript, "a", encoding="utf-8") as f:
            f.write(json.dumps(record) + "\n")
        self.parent = rid
        event = {"session_id": self.sid, "transcript_path": self.transcript, "cwd": self.root,
                 "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id}
        code, out, _ = self.pa("hook", "prompt", stdin=json.dumps(event), CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))
        return prompt_id

    def save(self, kind, text, why=None, quote=None):
        """Run `pa save` in the chat. Returns (exit code, the JSON value of stdout)."""
        self.tick(5)
        args = ["save", "--kind", kind, "--text", text]
        if why is not None:
            args += ["--why", why]
        if quote is not None:
            args += ["--quote", quote]
        code, out, _ = self.pa(*args, CLAUDE_CODE_SESSION_ID=self.sid)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout of pa save is not one JSON value (exit %d)" % code)

    # ---- reading ----------------------------------------------------------------
    def rows(self, db, sql, args=()):
        con = sqlite3.connect(db, timeout=10)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def entries(self):
        out = []
        stores = os.path.join(self.pa_home, "stores")
        for name in sorted(os.listdir(stores)):
            path = os.path.join(stores, name)
            if name.endswith(".db") and self.rows(path, "SELECT name FROM sqlite_master WHERE name = 'entries'"):
                out.extend(self.rows(path, "SELECT * FROM entries"))
        return out

    def home_bytes(self):
        """The bytes of each file under PA_HOME."""
        data = b""
        for base, _, files in os.walk(self.pa_home):
            for name in files:
                with open(os.path.join(base, name), "rb") as f:
                    data += f.read() + b"\n"
        return data

    def assert_refused(self, got, kind):
        code, value = got
        self.assertEqual(code, 1)
        self.assertEqual((value["status"], value["reason"], value["id"]), ("refused", "secret:" + kind, None))
        self.assertEqual(self.entries(), [])


class MaskGapsExample(MgCase):
    def test_mg_g1_save_refuses_a_key_after_a_written_escape(self):
        self.say(BASE)
        # (a) a row with refused characters before the match: the letter of the escape does not refuse it.
        self.assert_refused(self.save("task", "the log line is x" + ESC_N + aws_key()), "aws")
        self.assert_refused(self.save("task", BASE, why="see x" + ESC_T + github_key() + " there"), "github")
        # (b) a row that starts at a word start: the word can start after the escape.
        self.assert_refused(self.save("task", "it ran x" + ESC_N + "curl -" + "u bob:" + pw() + " http://h"), "cli")
        self.assert_refused(self.save("task", BASE, quote="x" + ESC_N + "password is " + pw() + " now"), "secret")

    def test_mg_g1_save_refuses_a_password_with_a_quote_inside(self):
        self.say(BASE)
        # Rule 1: a quoted value with a written escape of its own quote mark.
        self.assert_refused(self.save("task", 'set password = "hun\\"ter2' + '!x9" in the file'), "secret")
        # Rule 2: an unquoted value with a quote mark inside.
        self.assert_refused(self.save("task", "the password=" + quoted_pw("'") + " is old"), "secret")
        self.assert_refused(self.save("task", BASE, why="password is " + quoted_pw('"') + " for now"), "secret")

    def test_mg_g1_save_keeps_readable_text(self):
        self.say(BASE)
        for text in ("keep token=notes.md's as it is", "the line password: shouldn't stay",
                     "the word task-" + run_of(MIXED, 16, 2) + " is no key"):
            code, value = self.save("task", text)
            self.assertEqual(code, 0, text)
            self.assertNotEqual(value["status"], "refused", text)
        self.assertEqual(sorted(e["text"] for e in self.entries()),
                         sorted(["keep token=notes.md's as it is", "the line password: shouldn't stay",
                                 "the word task-" + run_of(MIXED, 16, 2) + " is no key"]))

    def test_mg_g2_prompt_hook_stores_masked_words(self):
        key, password = aws_key(), quoted_pw("'")
        typed = "the log shows x" + ESC_N + key + " and password=" + password + " for now"
        prompt_id = self.say(typed)
        rows = self.rows(os.path.join(self.pa_home, "stores", "common.db"),
                         "SELECT words FROM owner_inputs WHERE source_id = ?", ("prompt:" + prompt_id,))
        self.assertEqual([r["words"] for r in rows],
                         ["the log shows x" + ESC_N + "[REDACTED:aws] and password=[REDACTED:secret] for now"])
        data = self.home_bytes()
        self.assertTrue(data)
        self.assertNotIn(key.encode(), data)
        self.assertNotIn(password.encode(), data)


if __name__ == "__main__":
    unittest.main()
```
