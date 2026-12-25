# ADR-0014: A model can end the import mark with a repeat save

Status: proposed | Date: 2026-12-25

## Context
ADR-0013 says that no act of a model ends the mark `[imported, not reviewed]`. The final review of the work install-fixes showed that this is false. A save with nearly the same text as an imported entry is a duplicate (LLD 4.7). If it has a verified owner quote, it clears the mark, and nothing checks that the quote is about that entry. In the probe the owner typed only "hello there". One `pa save` with the text of the imported entry and this quote ended the mark. The rule of 4.7 is older than this work.

LLD 12.4 also says that two layers stop the import in a chat. At the first import the hooks are not installed yet, so only the refusal of the program works then.

## Options
- **G1. Accept the gap for now and state it.** No code. A model can give an old line the look of a repeated line. It can already save a new `(proposed)` line with such a quote, so it gains no new power.
- **G2. Clear the mark only when the quote supports the text.** Closes most of the gap. Until the review commands exist, a repeat is the only way for the owner to end a mark, and "confirm D1" does not contain the words of the entry, so the owner's own act would fail.

## Outcome
G1. LLD 5.2 and 12.4 now state both facts. This record corrects the sentence of ADR-0013 on the end of the mark. A follow-up applies G2 when the review commands exist (S6 or S7).

The strongest argument against: a mark that a model can remove is a weaker promise than the one that the owner approved.

## Confirmation
- The probe of the final review (finding F326) is the first test of the follow-up.
