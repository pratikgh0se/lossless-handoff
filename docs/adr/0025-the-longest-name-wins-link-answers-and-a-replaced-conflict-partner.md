# ADR-0025: Names inside names, replaced lines that ask again, and what a review question shows

Status: proposed | Date: 2027-01-01

## Context
The list of collected points gives 70 rows in `sort.md`. ADR-0021 to ADR-0024 and the built code settle 34 of them. 33 are known limits, each with its reason. Three can still lead to a wrong order or a wrong rule. The first two are in code of a work that is not merged. The third is in `s9-delta-changed`, which goes to main first; its repair goes into the next work of the delta, `s9-import-delta`, and no import runs on real data before the switch.

1. **A project name inside another project name (LLD 11.1, audit run-52).** With the projects `scrap` and `scrap.it`, the owner types `link scrap.it`. The words also pass as an order to link `scrap`, because the name `scrap` stands in front of the dot and the rest `it` is a permitted word. In the same way `link the app` passes for the project `app` and for the project `the app`. The program that asks then chooses the project, not the owner. The same test guards `pa set --project`, so `move D17 to scrap.it` can move the entry to `scrap`. ADR-0024 took out only a name that is equal to another name.
2. **Words about another project as the answer to a link question (LLD 4.11, audit run-55).** A `link` question about the project `foo` waits. The owner types `link bar`. The answer test reads the word `link` and takes the option `Link foo`. The chat then gets the rules of `foo`, which the owner did not ask for. A `linked_full` question has the same test: `unlink bar` can take the option `Unlink foo`.
3. **A held entry whose conflict partner was replaced (LLD 4.10, 12.5, critic of run-45).** A new rule E contradicts the imported entry D1. E waits for the answer of the owner and is not delivered. Then a line of the 0.25 ledger changes, and the delta import replaces D1 by a new entry. The archive of D1 closes the conflict, and E becomes free with no new check. If the new text still contradicts E, both rules are delivered and the owner is not asked.

What the review found on `Use new` over a critical rule needs no change: R-pa-123 has it already.

The audits and the builds of 2027-01-01 gave five points more, all in works that are not merged:

4. **A review question does not name the rule that its answer archives (LLD 4.10, 12.5, audit run-58).** A ledger line changes, and the owner already acted on the old entry. The review question shows only the new text. An answer that keeps it also archives the old entry, and the owner does not see this. If the owner replaced the old entry after the question was made, the answer archives that newer rule.
5. **The copies of a rule in other projects (LLD 10.3, 12.4, build of `s9-review`).** The answer `All projects` is a merge, and a merge archives the copies that its question lists. The text of the question has no list. And a rule and its opposite ("push to main", "never push to main") have the same tokens, so the opposite rule counts as a copy.
6. **A rule that the owner changed with a command (LLD 12.4, build of `s9-review-batch`).** The review does not show such a rule again, because the owner acted on it. But the switch condition asks for a `review` answer of each rule. So one such rule would block the switch for ever.
7. **The 30 minutes of an operation (LLD 15.3, audit run-59).** The text says that the answer is less than 30 minutes old, and not if this is the click of the owner or its use by the program. A click of last week could permit a run today.
8. **`Keep them` and a changed line (LLD 12.4, 12.5, build of `s9-review-rest`).** `Keep them` takes each imported rule with no review answer. The new entry of a changed line is one of them, also when its own review question waits. The new rule would be active, the old rule would stay active next to it, and the question would be gone.

## Drivers
- The words of the owner order only what the owner means.
- No rule is delivered that contradicts another rule with no question to the owner.
- The owner wants the product soon. Each changed line costs one more build, gate and review.
- The first commands that use these tests (`pa link`, `pa set --project`) must be right when they go to main.

## Options
The options O1 to O4 are about the points 1 to 3. For each of the points 4 to 8 there are two ways: the correction below, or a known limit. A known limit costs nothing now. It is not taken, because point 4 archives a rule with no sign, point 5 can archive a rule that says the opposite, point 6 can block the switch, point 7 makes a paid run possible with an old click, and point 8 leaves two versions of one rule active.
- **O1. Three new lines in two built works: R-pa-195 and R-pa-196 in `s8-link`, R-pa-197 in `s9-import-delta`.** `s8-edges` is not opened again. `s8-link` gets the two files of the name test, and `s8-set-move` now needs `s8-link`. Cost: one more round of build, gate and review for 2 works; 3 new lines; 4 places in the LLD. The strongest argument against it: the rule for a move is then proved in a work that is named for links, and `s8-link` writes two files of `s8-edges`. A reviewer of `s8-set-move` must know that the rule comes from another work.
- **O2. As O1, but the name rule is a change of R-pa-188 in `s8-edges`.** The rule stays in the work that owns the name test. Cost: one more round for 3 works. `s8-edges` is one of them, and 29 later works need it, directly or through another work (the count of ADR-0024). The strongest argument against it: it delays the most works for a case that needs two projects with nested names, and it gives no better result than O1.
- **O3. Only the two lines for `s8-link`; the delta point stays a known limit.** Cost: one more round for 1 work. The strongest argument against it: point 3 is the only one of the three that delivers a wrong rule with no act of anybody, and the delta runs before each review sitting and at the switch. After the switch nobody looks at that pair again.
- **O4. Correct nothing now, and take the points after the 70 works.** Cost: nothing now. The strongest argument against it: `pa link` and `pa set --project` go to main with a test that can choose the wrong project, and a later correction opens merged works again, which costs more than a round of a work that is not merged.

## Owner points
- If one project name is inside another (`scrap` and `scrap.it`), typed words go to the project with the longer name. For the other project you type its name alone or its prefix.
- While a link question waits, words that name another project answer nothing, also with `no` or `later`. The program asks again with a pop-up. A project with a common word as its prefix (`GO`) does the same for `yes, go`.
- When an old 0.25 line changes and still contradicts a waiting rule, you get one more conflict question for that rule, with the new text.
- A review question about a changed line shows the old rule that your answer ends. If many old rules do not fit, the last ones show only their id. If the old rule changed since the question, the program asks again.
- The question "for all your projects?" lists the copies in other projects, and `All projects` archives them. A rule that says the opposite is never in the list.
- For the switch, a rule that you changed with a command counts as reviewed; a changed rule that you acted on before is not part of `Keep them`; a `Proceed` is good for 30 minutes from your click.

## Outcome
O1:
- **Point 1: R-pa-195 (new, `s8-link`).** A match of a project name or prefix does not count when it lies inside a longer match of the name or the prefix of another registered project. So the longest name wins. With no match that counts, the order is refused with `quote_not_owner_command`. The other project counts for this test at each place in the words and with each time of registration, because a refusal costs only one more message. `s8-set-move` needs `s8-link`, so `pa set --project` is not on main without the rule.
- **Point 2: R-pa-196 (new, `s8-link`).** For a `link` or a `linked_full` question, the program looks for the names of other registered projects in the words. A name that lies inside the name of the project of the question, or inside a phrase of the option, does not count. If a name counts, the answer is refused with `ambiguous_owner_words`, and no role changes. A label of the pop-up gets no such test. A name that is no name for an order (ADR-0023, for example `ok` or `no`) is not tested, so `yes` and `no` still answer.
- **Point 3: R-pa-197 (new, `s9-import-delta`).** When the delta, or the answer to its review question, replaces the old entry of an open conflict, it compares the waiting entry with the new entry in the same transaction, with the test for a detected contradiction (LLD 4.6). On a hit the waiting entry gets a new conflict and a new conflict question with the new text, and it stays held. With no hit the rules of today apply: a question for the reasons that stay, else the hold ends. LLD 4.6 now names this as the one case in which a conflict does not come from a save.
- **Point 4: R-pa-198 (new, `s9-import-delta`).** The question names each entry that the answer archives, with its id and its full text; the last ones only with their id when the texts do not fit in 1,300 bytes. If another entry stands there at the time of the answer, nothing is applied and a new question names it.
- **Point 5: LLD 4.10 and 12.4 (`s9-review`, R-pa-156 as today).** The question lists the ids of the copies, as LLD 4.7 does. A copy that contradicts the rule by the detected test of LLD 4.6 is no copy.
- **Point 6: R-pa-159 (changed, `s9-review-rest`).** A change by a command of the owner on this one entry counts as a review.
- **Point 7: LLD 15.3 (`s9-operation`, R-pa-150 as today).** The time counts from the pick in the pop-up.
- **Point 8: R-pa-157 (changed, `s9-review-rest`).** The rest of a project does not hold the new entry of a changed line whose own review question waits.

Cost, counted: 4 new lines, 2 changed lines, 9 changed lines in `lld.md`, 3 changed works in `model.json`, and one more round of build for `s8-link` and `s9-import-delta`. `s9-review`, `s9-review-rest` and `s9-operation` are built with these texts and wait for their first review. No released test changes: no merged work calls the name test, the merged tests of the link answer type only words such as `yes`, `link` and `no link`, and the delta of main replaces no entry (`changes.md` gives the proof for each line).

The strongest argument against the points 4 to 8: a review question becomes longer, up to about 300 bytes for each replaced entry, and the owner reads more in each review. It is accepted, because it occurs only for a changed line on which the owner acted already.

The strongest argument against O1 as a whole: all three cases are rare. Point 1 needs two projects with nested names. Point 2 needs a program that sends the wrong words as an answer. Point 3 needs an open conflict at the moment when a ledger line changes. A link and a move can be taken back. Two built works still pay one more round each. It is accepted because a wrong link puts the rules of another project into the chat with no sign, because point 3 delivers two rules that contradict each other and no later step finds the pair, and because the two works that get the lines are not merged, so the round is the cheapest one that these points will ever have.

Not solved:
- Known limit: a held entry in the common file that waits on a replaced project entry gets no new comparison. It always keeps its question for all projects, which the owner answers in a pop-up with the full text.
- Known limit: the word `link` inside a sentence, for example "later, check this link", still answers a `link` question when that question is the newest one that was shown (run-32). ADR-0021 did not take the strict test for typed answers. The owner can take the link back.
- With the projects `scrap` and `scrap.it`, the words `link scrap` still link `scrap`, also when the owner meant the longer name and did not finish it.
- A project whose name is inside the name of another project takes a typed order only by its prefix when the words hold the longer name. If it has no prefix that counts (ADR-0023), only the answer to its `link` question can link it.
- With the projects `app` and `the app`, `move D17 to the app` now passes only for `the app`. An owner who means `app` and writes an article gets the other project.
- `pa restore` has behaviour that no line names (its question reason, its options, one refusal). It is left, because the lines are silent and not wrong, as in point 10 of ADR-0024.

What the review settled: `s8-set-move` keeps the new need, because the build tool has no record of that work yet, so no round is repeated. The `linked_full` question stays in R-pa-196, because it is the same code with the same defect. The estimates are 380 lines for `s8-link` (320 before) and 300 for `s9-import-delta` (220 before).

## Confirmation
- `zenkai design lint` prints nothing, and each line is in the refs of exactly one work.
- The Go tests of `s8-link` prove the cases of LLD 11.1 and 4.11: `link scrap.it` is refused for `scrap` and passes for `scrap.it`, and neither `link bar` nor `link foo bar` (with a project `foo bar`) is an answer to the question about `foo`.
- The Go tests of `s9-import-delta` prove both ways: a changed line that still contradicts the waiting entry gives a new conflict question, and one that does not gives none.
- All released tests pass with no change.
