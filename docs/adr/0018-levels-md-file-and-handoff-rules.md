# ADR-0018: Rules for critical entries, moves, project links and handoff notes

Status: proposed | Date: 2026-12-29

## Context
Stage S7 builds the levels of an entry, the Plot Armor section in a CLAUDE file, the project link question and the handoff note. A check of the design against the code and against Claude Code (probe C24) found places where the design was silent or wrong:

1. A move or a merge writes two or three store files. After a crash between them, recovery could not know which entries still had to be archived.
2. The design put the critical rules of a repo with no git remote into `CLAUDE.md`, a file that git tracks. The section would go public with a later push, and an uncommitted section blocks `git pull --rebase`.
3. Claude Code imports a file for a word that starts with `@` in a CLAUDE file. A critical rule such as "never use @types/node" would load a file into each chat.
4. A handoff prompt that the owner pastes looks like the owner's own typed words.
5. A link question shows no entry text, so the check "the owner saw the text" had nothing to compare.

## Drivers
- A rule must not be active at two levels, and none may get lost, also after a crash.
- Nothing private goes into a tracked file without a clear choice of the owner.
- Text from the store must not make Claude Code load a file.
- Pasted text is not the owner's word.

## Options
- **O1. All rules, `CLAUDE.local.md` for each project.** Closes each gap. The `@` rule also refuses harmless words, and the owner gets more refusals.
- **O2. O1 without the 3 strict rules (`@` words, pasted prompt, whole question).** Fewer refusals. A stored text can load a file, a pasted prompt can count as the owner's words, and a link can be answered after only a part of the question was shown.
- **O3. Keep the design.** No work. The 5 gaps stay.

## Outcome
O1. The owner chose `CLAUDE.local.md` and the write rules on 2026-12-25, and this change on 2026-12-29. The text is in LLD 1.2, 2.1, 2.3, 3.2, 3.3, 4.3, 4.10 to 4.12, 5.4, 6.4, 10.2 to 10.4, 11.1 and the appendices.

The strongest argument against: the `@` rule refuses harmless words such as `@ts-ignore` until they are in backticks, and a sibling worktree does not load `CLAUDE.local.md`. There the start block delivers the critical rules, but subagents do not get them from a file.

Known limits until S8: a full critical level has only one way out, a `Use new` answer. The gap of ADR-0014 (the import mark) stays open.

## Confirmation
- Hidden tests of each S7 step for each rule and each refusal.
- Probe C24 (2026-12-25, Claude Code 2.1.354): `CLAUDE.local.md` is loaded at chat start and read again after a compaction.
