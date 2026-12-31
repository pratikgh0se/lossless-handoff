# ADR-0021: A typed order holds the command and nothing else, and which commands write nothing

Status: proposed | Date: 2026-12-31

## Context
Two rules of the design do not hold in practice.

1. **Typed orders (LLD 11.1).** The owner can type `end D17`, and the program must know if a message is an order. The rule looks for the action word and the number, and it has a list of negative words. The audit and a second review ran the built rule. These messages count as an order, and they are none:

   | Message | Counts as |
   |---|---|
   | `don't touch D17`, `no, D17 is right`, `don't reject D17` | reject D17 |
   | `end D18, keep D17`, `maybe end D17`, `we shouldn't end D17` | end D17 |
   | `ok, 17 tests pass now` | confirm D17 |

   A wrong `reject` cannot be taken back before stage S10. No command uses the rule yet.
2. **Commands that write nothing (R-pa-18).** The line says that `pa list`, `pa show`, `pa ask` and `pa statusline` write no file. LLD 11.3 says it only for `pa statusline`. 85 released test files run `pa list` to make a store, and some check that it repairs a file mode. So the work `s8-door` cannot be built.

## Drivers
- The owner chose strict typed orders on 2026-12-29, because the program cannot know if a message is an order or only talks about a rule.
- A wrong order changes a stored rule. A wrong refusal costs one more message.
- A released test changes only with a yes of the owner.

## Options
- **O1. More word lists.** Add the missing negative words and a rule for a second number. Small change. The second review found more holes at once, for example `maybe end D17`, and each new list has the same problem.
- **O2. An order and nothing else.** After the command words, the id and the project name, only a few fixed small words may stay, such as `please` and `now`. Each other word means that the message is no order. No open list of dangerous words. Some natural messages are refused.
- **O3. No typed orders before S10.** Each change needs a pop-up. No wrong order is possible, but `/pa end D17` stops to work and the approved design loses a feature.

## Outcome
O2.

- **Test 3b of LLD 11.1**, line R-pa-180, in the new small work `s8-rule-strict`. The first work that uses the rule (`s8-edges`) needs it. All required test cases of 11.1 that exist today keep their result, and new ones are added for the table and for the forms that pass (`Please end D17.`, `no, don't save D31`). The own tests of `s8-rule` that this rule makes refused (`D17 is important`, `D17 is done`, `reject D17, not needed`, `no link EA, never` and the 4 length cases with filler words) change in `s8-rule-strict`.
- **`no` alone is no `reject`.** `no, D17` is refused, because it is the start of `no, D17 is right`. The owner types `reject D17`. In the same way `yes 17` confirms nothing: it can be the answer to a question about a number.
- **R-pa-18** now asks for "writes nothing" only from `pa statusline`. `pa list`, `pa show` and `pa ask` start no recovery and apply no waiting hook records, as they do today. They make a missing store and repair a file mode. The two helper files that SQLite makes do not count. R-pa-23 and LLD 2.1 say the same.
- **The answer of a move** gives the new id (`new_id`, R-pa-181), as `pa set` does. Without it the chat does not learn the new id.
- **Four lines get the words of the LLD** (R-pa-53, 54, 64 and 67). No behaviour changes.

What the owner notices: `end D17, it duplicates D12`, `end D17 and D18`, `D42 is critical` and `just end D17` are refused. The program says: type the command alone, for example `end D17`.

The strongest argument against: people give a reason with an order, and each such message now needs a second try. The answer: the refusal names the exact form, the pop-up path stays, and a wrong order can remove a rule without a notice at the right moment.

What can still count as an order with no such intention: a message of only these small words, for example `ok, D17` (confirm) or `the end. now D17` (end). This is accepted, because the message names the entry and holds nothing that says otherwise.

Not taken: a way to take back a `reject` before S10 (a new edge in the status rules; it can come later), and the same strict test for typed answers to a question that was shown (LLD 4.11 already limits them to the options of that question).

## Confirmation
- `zenkai design lint` prints nothing, and each line is in the refs of exactly one work.
- The table above is in the tests of `s8-rule-strict`, and each row is refused.
