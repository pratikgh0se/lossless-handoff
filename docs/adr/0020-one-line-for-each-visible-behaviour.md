# ADR-0020: One requirement line for each visible behaviour, and smaller works

Status: proposed | Date: 2026-12-31

## Context
ADR-0019 gave each of the 48 works of S7 to S9 one short requirement. The first builds showed two problems:

1. **The line is too short for the review.** The reviewer of a work reads the requirement lines and not the low-level design (LLD). In `s7-answer-seams` it found no fault in the code, but it reported approved LLD behaviour as "not asked". In `s7-md-after` two parts were taken out for the same reason. A comparison of all 48 lines with the LLD shows this gap in 44 works.
2. **The sizes were too low.** `s7-caps-plain` was planned with 390 changed lines and has 719. One review covers 500. New estimates put 14 works above 500 lines.

The comparison also found places where the LLD is silent or disagrees with itself.

## Drivers
- A review must judge the approved behaviour, and must still refuse behaviour that nobody approved.
- A work fits into one review.
- New behaviour is visible to the owner before it is built.

## Options
- **O1. New lines and the splits now.** 131 new lines, 76 works. The order and the files are known before the build. More works mean more reviews and CI runs, and the sizes are estimates.
- **O2. New lines now, a split only when a built work passes 500 lines.** Fewer works if the estimates are too high. Each late split costs a rebase and a second round of proofs, as `s7-caps-plain` did.
- **O3. Keep the lines.** No design work. Each work repeats the same dispute in its review.

## Outcome
O1.

- **Lines.** `docs/design/lld/pa.md` gets R-pa-49 to R-pa-179. Each one names behaviour of the LLD that a user, a command or the log shows. The old lines stay, with one correction (below).
- **Works.** `docs/design/model.json` has 76 works. In a split the last part keeps the old id and the old line.
- **Correction of R-pa-25.** It said that `pa done` needs the words of the owner. LLD 3.1 and G.1 say that a chat closes a task that is not critical with its evidence. The line now names only the handoff note. R-pa-113 names the task.
- **LLD 3.2 against 10.3.** The move of a critical entry had two answers. Now: a critical entry of a project file is refused `demote_first`, and a critical entry of the common file asks the `leave_critical` question.

New behaviour, which the LLD did not have:

| Behaviour | Reason |
|---|---|
| md sync waits at most 10 s for the lock of an md file, then logs `md_lock_timeout` | today a write command can wait with no limit |
| md sync removes its own temp file of a killed run after 1 hour | the file holds the critical rules |
| the `md_sync` log line counts the lines that the owner wrote | the audit asked for it |
| a write makes a new handoff note when the owner ended the old one | today the write makes the ended note active again |
| the secret scan also reads the joined handoff prompt | a private key that is split over two fields passes today |
| a hook keeps its records when the common file does not open | today the words of the owner are lost |
| a drain reads the chat and the project only from the stored job | it can keep the environment of another chat |

Not taken: a second try of md sync for a file that it refused (the night job does it), one md backup for each day, and an import label in the conflict question.

The strongest argument against: 28 more works are 28 more reviews, audits and CI runs, and most sizes are guesses. If the guesses are too high, O2 would be ready earlier.

Known limits: `s8-review-question` changes one released test (contract row IF5-G 3), and `s9-nightly-backup` can change one more. Each change asks the owner first. No live install may happen between `s9-switch-run` and `s9-switch`, because the switch then stops in the state `switching`.

## Confirmation
- `zenkai design lint` prints nothing, and each line is in the refs of exactly one work.
- The next review of `s7-answer-seams` reports no approved behaviour as "not asked".
