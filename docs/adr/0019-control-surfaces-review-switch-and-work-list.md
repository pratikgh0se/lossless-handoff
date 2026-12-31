# ADR-0019: Rules for typed orders, the review of old entries, the switch and the md file

Status: proposed | Date: 2026-12-31

## Context
Stages S7 (rest), S8 and S9 are ready to build. A check of the design against the code, and a security audit of S7 part 1, found places where the design was silent or wrong:

1. **Import mark (ADR-0014).** A model can end the mark `[imported, not reviewed]` with one `pa save` that repeats the text.
2. **Typed orders.** A question or a pasted line such as "end D42" could count as an order of the owner. A critical rule could leave its level with no pop-up.
3. **Pane.** The design put the pane into the first live version. It needs a mockup, a probe and four works of its own.
4. **Review of the old rules.** The design asked about each of 233 rules in 59 pop-ups (measured on 2026-12-29).
5. **Import and rollback.** Two entries could get one number while 0.25 is live. The rollback copied a shortened text over the 0.25 ledgers: 39 of 245 lines of this project would be cut (measured).
6. **Switch.** The design did not say in which order the hooks change, or what happens after a crash in the middle.
7. **Private rules in a tracked file.** `pa` writes critical rules into `CLAUDE.local.md` also when git tracks that file. They can then go into a commit.
8. **Words with `@`.** Three forms pass the present test. It is not known if Claude Code loads a file for them.

## Drivers
- Only an act of the owner changes what the owner decided.
- No rule gets lost in the import, the switch or the way back, also after a crash.
- Nothing private goes into a file that git can publish.
- The works are small enough to build at the same time.

## Options
- **O1. All changes in one design change.** One text for S7 to S9. One answer, and each section changes one time. It is long, and a detail can hide in it.
- **O2. One change for each stage.** Shorter texts that are easier to read. The later stages wait, and S8 and S9 change the same sections two times.
- **O3. Keep the design.** No work. Gap 1 makes the mark worthless, and gap 5 can damage data.

## Outcome
O1. The owner chose the S8 and S9 parts on 2026-12-29. The main rules:

- **Import mark.** No save ends it. Only an owner act on that entry does. This ends the gap of ADR-0014. The reason text of an entry names `pa confirm`, which a later work builds. Until then `pa answer` is the only owner act. So this fix alone is enough for capture mode, and not for the switch to live mode.
- **Typed orders are strict.** The entry number and the action stand in the first 8 words of a message with at most 40 words and no question mark. A critical rule leaves its level only by a pop-up.
- **The pane is stage S10, after the switch.** Until then there is no undo of a confirm, a reject or a conflict answer.
- **The review goes project by project.** In a project that the owner uses, rules with a hard word come one by one. Only then one pop-up can keep the others, with the mark `[imported, kept, not read]`.
- **Gates before the switch.** Gates 1 to 3, a rehearsal on a copy and 7 days of capture. The benchmark runs during live use.
- **The switch puts live mode on first and then removes the 0.25 hooks.** A crash can give two blocks, but never none. The rollback only adds lines to the 0.25 ledgers.
- **Private file.** `pa` writes a rule into `CLAUDE.local.md` only when `git check-ignore` says that git ignores it. If not, it removes its lines from the file, and the start block delivers the rules.
- **`@` words.** An `@` is accepted after a letter or a digit, after `(` or `"` at the start of a word, and in backticks. Each other `@` is refused. No probe covers the form after a letter: it is assumed to be safe.
- **Works.** `docs/design/model.json` lists 48 works for S7 to S9, each with its files and the works that must come first. `docs/design/lld/pa.md` gives each work one requirement. The sizes are assumed; a work that grows over 500 lines is split.
- **Released tests.** Five S7 works and `s8-import-mark` change released tests. They change only the tests that the owner approved by name on 2026-12-29. Each other change of a released test asks first.

Not in the list, because each one needs a later answer of the owner or lives outside this repository: the tools of gates 1 to 3, the review pass by a model, the answer that moves the rules into `CLAUDE.md` (never asked in 1.0), and the pane. The live install, each paid run and the switch each ask again.

One idea of the audit is not taken: recovery does not compare the text of an old entry before it archives it. The text of a rule or a decision never changes after the save.

The strongest argument against: the switch now comes before the benchmark and the check of the kill rule. So the owner reviews old rules for a product that is not proved to be better, one pop-up activates rules that nobody read, and no undo exists before S10.

Other costs: the `@` rule refuses harmless text such as `node_modules/@types/node` until it is in backticks. The private-file rule needs a working `git` program: if git fails, subagents do not get the critical rules from the file.

Known limits: `~/.claude/CLAUDE.md` gets no private test, so a repo that holds that folder can publish the critical rules for all projects. The fixed text of the start block (Appendix E) still names `CLAUDE.md`, not `CLAUDE.local.md`. Released tests pin that text, so its change asks the owner first.

## Confirmation
- `s8-import-mark`: the probe of finding F326 no longer ends the mark.
- `s7-md-health`: a tracked `CLAUDE.local.md`, a `!` rule and a missing `git` each give a file with no rule in it, and each unsafe `@` form is refused.
- `s9-rehearsal`: the switch and the way back run on a copy of the real store, with a kill at each step.
