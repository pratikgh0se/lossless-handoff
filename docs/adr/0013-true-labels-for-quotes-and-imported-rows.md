# ADR-0013: A label tells the truth about a quote and about an imported row

Status: proposed | Date: 2026-12-25

## Context
Two texts of `pa` can show words that the owner never said as his own words.

1. **Quotes in questions (f44).** `pa` asks the owner before it saves a held entry. The question shows the quote with the label `your words`, also when the verifier did not find the quote in the owner's input (`internal/cli/question.go:59-75`). A task or a dead end can have such a quote. A probe with a stub model showed a strict pop-up with `your words: "ship the payment change without any review"`. No owner input held these words.
2. **Imported rows (f38).** `pa migrate run` imports the rows of the old 0.25 ledgers. A ledger is a plain file, and a model in a chat can write one and then run the import. The imported rules and decisions reach later chats with only the mark `(proposed)`, and the start text tells a chat to follow such a line. Imported tasks have no mark (security audit run-9 of f28).

## Drivers
- The label `your words` must be true each time, and the owner must still be able to judge the entry.
- A row that the owner never saw must not read like his reviewed word.
- The about 930 real rows of the owner's history must stay in use.
- No new store column, and no change to a question row that exists.
- Plot Armor and the model are one macOS user. The controls are friction and detection, not a wall (LLD 11.5).

## Options
Quotes:
- **Q1. One strong label for each quote that is not verified.** Small and true. It does not say where the quote came from, and the quote still stands in the pop-up.
- **Q2. One label for each source kind.** The owner sees the origin. It needs 4 labels and more tests.
- **Q3. Do not show a quote that is not verified.** Invented text never stands in a pop-up as a quote. The owner cannot judge the quote.

Imported rows:
- **I1. Accept the design.** No work. The mark `(proposed)` is false for a ledger that a model wrote.
- **I2. Block the model only.** Small. A model can still change a ledger before the owner's own run.
- **I3. Block the model and mark the rows.** Two layers. The owner's real rows are followed less strongly until he acts on them.
- **I4. Hold the rows until a review.** The strongest. About 930 rows are hidden on day 1, and a new command is needed.

## Outcome
Q1 and I3. The owner chose I3 on 2026-12-20 ("B+D follow-up (Rec.)"). The approval of this change records his choice of Q1.

Quotes (LLD 4.10):
- A verified quote keeps `your words: "{quote}"`. Each other quote shows `UNCONFIRMED quote, maybe not yours: "{quote}"`. No quote shows `quote: "none"`.
- Each form keeps the quote in `"..."`, so a why text or a quote cannot pose as the `Also replaces:` part.
- A question row that exists keeps its text. A strict answer compares the pop-up with the stored text, so old rows keep working.

Imported rows (LLD 5.2, 11.5, 12.4, 15.2, Appendix E):
- The guard denies a Bash command that runs `pa migrate` with the argument `run`. A `PA_HOME=<value>` word is no exception, because the guard cannot resolve a relative path, a variable or a link. The guard does not read the content of a written file for this rule. `plan` and `status` stay allowed.
- The binary refuses `pa migrate run` when `CLAUDECODE=1` is set, for every store. The owner runs the import in a normal terminal, not in a chat and not with `!`.
- An imported row shows ` [imported, not reviewed]` in the start block, the per-message block, `pa changes` and `pa list`, until the owner acts on it or a verified owner quote repeats it. No act of a model or of a nightly job ends the mark.
- The start text gets one sentence: "A line marked [imported, not reviewed] is from an old ledger: follow it, but ask the owner before an action that is hard to undo."

Known cost:
- The labels are hints, not blocks. A model can still propose a critical task with an invented quote (follow-up f58).
- 3 released tests for "no quote" change, and 14 released test lines for the mark and the start text.
- Appendix E grows from 1,701 to 1,831 bytes, and each marked line by 25 bytes. A full start block shows about 14 fewer index lines (72 to 58; base measured, result computed).
- Until the review commands exist (S6, S7), almost no row can lose its mark.
- A child process with a cleared environment passes both import controls. A ledger that a model changed before the owner's own run is still imported; only the mark tells a chat.
- A moved copy of an imported row has no mark. That is right only while a move is an owner answer; the S7 contract must keep this.

The strongest arguments against: Q1 gives an invented quote the same label as a harmless paste. I3 weakens about 930 real rows to close a risk that ends with one import on the owner's own machine.

## Confirmation
- The hidden tests of the work install-fixes for each label form, the guard forms, the refusal, the mark and its end, and each present writer of `status_source`.
- The released suites with the changed lines that the plan lists.
- Not proved: how often the distiller writes a task with a quote that is not found (no live data), that the `!` shell of a chat sets `CLAUDECODE=1`, and the count of 58 index lines.
