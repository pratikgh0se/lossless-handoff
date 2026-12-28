# ADR-0017: Close two gaps of the secret mask, and keep one as a written limit

Status: proposed | Date: 2026-12-29

## Context
The secret mask (LLD B.1) hides keys and passwords before a text is stored, searched or shown. Reviews of S5 and S6 found 3 forms that it does not hide:

1. **f64:** a key directly after a written line break code. In JSON text, the `n` of `\n` looks like a part of a longer word.
2. **f60:** a password that contains a quote mark. The value ends at the inner quote.
3. **f53:** a key that a line break splits. When the first part is long enough, it is masked and only an unusable rest stays. When the first part is too short, both parts stay readable.

Measured on 2026-12-29 on the local chats: about 17,750 chat files, 2.4 billion characters. The script printed counts and character shapes only. The numbers are different texts per group of chats (main chats, subagent chats); a text can be in both groups. A few come from the review of this ADR.

| Rule | New matches: main | New matches: subagent | What the shapes show |
|---|---|---|---|
| f64, keys | 5 | 3 | key forms |
| f64, headers and commands | 6 | 27 | many are code with a variable; some have the form of a real header |
| f60, final rule | 6 | 6 | made-up test values, a file path, words with an apostrophe |
| f60, each inner quote (not taken) | 75 | 360 | most of the samples are code |
| f53, join of two parts | 0 | 0 | no case |

## Drivers
- A key or password must not stay readable in the store, in the chat index or in a model call.
- Normal text and code must stay readable: a wrong mask loses text for good.
- `pa save` refuses a text with a secret, so a wrong match also blocks a save.

## Options
- **O1. Rules for all 3 gaps.** Also hides a split key whose first part is short. That rule found no case, needs the most text to be exact, and hides normal words such as `ASIAPACIFIC REGION001`.
- **O2. Rules for f64 and f60; f53 stays a written limit.** Less code and fewer wrong masks. A split key with a short first part stays readable.
- **O3. Wide rules: each inner quote belongs to the value.** Finds more odd passwords. Most of the extra masks hide code.

## Outcome
O2, with the text of LLD B.1a. The mask is the union of the old search and the new search, so it never shows text that was hidden before.

The strongest argument against: a stored key cannot be masked later, and a leak into a model call cannot be undone. A split key with a short first part is readable for anybody who joins the two parts. The chats hold few real keys, so 0 cases does not prove that the case never comes.

Known cost: the search takes about 2 times as long. A prototype with the added rules took at most 251 ms on 200 KB of repeated key text; two searches were not timed together.

## Confirmation
- Hidden tests of the work mask-gaps for each rule and each known limit.
- A test with a frozen copy of the old mask: each old span lies inside a new span.
- The time test on 200 KB of repeated key text stays under 2 s.
