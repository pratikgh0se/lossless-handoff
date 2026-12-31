# ADR-0022: A project that no import made starts at D1, and pasted text in a pop-up is pasted text

Status: proposed | Date: 2026-12-31

## Context
1. **Numbers (LLD 2.2, R-pa-124).** While 0.25 and Plot Armor run side by side, 0.25 still adds lines to its ledgers. An import therefore keeps free numbers: new entries of an imported project start 1,000 above the highest old number. The design gives the same floor of 1,000 to each project file that no import made. So the first rule of a new project gets the number 1,001. A trial with 6 changed lines ran all released tests: 10 of 160 jobs fail, about 50 test cases, because they expect `D1`. The work `s9-import-floor` cannot be built as written, and 21 later works need it.
2. **Pasted text (LLD 4.3, 4.11).** A typed message with a pasted handoff prompt proves no rule and answers no question. The audit of `s7-prompt-rules` found that the free-text field of a pop-up has no such rule in the design. `pa answer` can read a word such as `save` in the pasted prompt as the choice of the owner. The mark also needs the exact line: a line break inside it is enough to miss it.

## Drivers
- A released test changes only with a yes of the owner.
- Entries keep their number for ever, so the rule must be right before the first import.
- Text that the owner pastes is not a decision of the owner.

## Options for the numbers
- **O1. No floor for a project file that no import made.** The released tests stay. The import has a rule for a taken number already: the old line gets a new number, and the program keeps the pair of numbers. Cost: if a project gets its first 0.25 ledger after the first import, some of its lines get another number than in 0.25. A number in an old chat text can then name another entry.
- **O2. The floor of 1,000 only after an import, while 0.25 runs.** The numbers stay equal in that case too. Cost: one more condition that depends on the stage, and a new project of these days starts at 1,001 for ever.
- **O3. The floor for each new project, as written.** Cost: about 50 released tests change, and each new project starts at 1,001 for ever.

## Outcome
O1 for the numbers, and one rule for pasted text:

- **R-pa-124:** a project file that no import made has no floor. Its first entry is `D1`. If an import comes later and a number is taken, the ledger line gets a new number above the floor (R-pa-132).
- **R-pa-182 (new, in the work `s7-moved-follow`):** a free-text answer of a pop-up is tested for pasted text as a typed message is. Text that this test finds proves no rule and answers no question. A typed message that holds the fixed line brings no handoff reminder. The test is best effort: a short pasted text without the fixed line still counts as words of the owner, as in a typed message. The fixed line of a handoff prompt counts also with another letter case or other white space. An answer that is a label of the pop-up never counts as pasted text.

What the owner notices: new projects start at `D1`, as today. A long text (over 2,000 bytes or over 30 lines) in the free-text field of a pop-up answers no question; the model asks again.

The strongest argument against O1: in the days of capture a new project can get two different entries with the name `D3`, one in 0.25 and one in Plot Armor. After the switch, `D3` from an old chat text then names the entry of Plot Armor, with no warning, because the 0.25 line gets the new number. A later work can add a hint for such a number. This cost is accepted: it needs a new project folder in the days of capture, `import_map` keeps the pair, and O2 removes it only with a rule that depends on the stage and with 1,001 as the first number of these projects.

## Confirmation
- `zenkai design lint` prints nothing, and each line is in the refs of exactly one work.
- All released tests pass with `s9-import-floor`, and none of them changes for the numbers.
