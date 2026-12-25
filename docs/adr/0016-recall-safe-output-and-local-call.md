# ADR-0016: Safe output of old chat text, and a model call that stays on this machine

Status: proposed | Date: 2026-12-25

## Context
Two plan reviews of the stage S6 (ADR-0015) found points where the approved text is silent or gives a wrong result:

1. Old chat text is untrusted. It can hold control characters, invisible characters, or a line that looks like the heading of an owner message.
2. The query tokeniser makes `don't` into `dont`, and the word index stores `don` and `t`. So a search for `don't` finds nothing (probe).
3. The rule "local address only" says nothing about a proxy. A probe showed that the present call sends the request for one spelling of the local name through `HTTP_PROXY`.
4. The index could read a link that points out of the chat folder.
5. The nightly run starts a drain, and that drain can take the index jobs of the same run.
6. `pa brief` prints entry text; a line break in an entry could make a second line with no import mark.

## Drivers
- Stored text must not pose as a message of the owner or as a reviewed entry.
- No chat text leaves this machine.
- A word that stands in a message must be found.
- Paths and code must stay readable in the output.

## Options
- **O1. Fix each point in the design now.** 8 short additions. The steps are built one time. The start of the build moves by one approval.
- **O2. Build as approved and fix later.** The build starts at once. Hidden tests would fix the unsafe output form, and a later change must open released tests again.
- **O3. As O1, and also replace reserved strings such as `-->` in the output of `pa recall` and `pa open`.** One more guard against text that poses as markup. Code and web pages in old chats become hard to read, because these strings are common there.

## Outcome
O1.

- Output (9.2, 9.8): control, separator, bidi and invisible characters become blanks. A text line in the form of a heading gets `| ` in front. An entry of the brief is one line.
- Search (J.5): an apostrophe splits a word, as in the word index.
- Files (9.1): only regular files inside the chat folder, no links. A project does not show a chat that the owner declined for it.
- Model call (9.4): no proxy, and the resolved address must be this machine.
- Jobs (9.6): the nightly run makes and claims its own jobs in one step. A busy store file is tried again later.
- A note on stderr says when the first index is still being built.

Known cost:
- An emoji that is built from several parts can show as its parts, because the joining character becomes a blank.
- Reserved strings such as `-->` stay in the output of `pa recall` and `pa open` (O3 not taken). A model that reads old chat text must treat it as old text.

The strongest argument against: the cleaning is one more rule for untrusted text beside the rule of `pa list`, so two rules must stay correct.

## Confirmation
- The hidden tests of the works s6a-word-recall and s6b-meaning-recall.
- Not proved by a hidden test: the check of the resolved address for each address form (a Go test of the builder covers it).
