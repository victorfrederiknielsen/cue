# CUE-41 UX: Answer a run's question on its PR

This document says how a person answers a run's question on GitHub, in the TUI, and with
`cue reply`, and how each surface shows the result. It has no PRD; it starts from the task
and the plan.

**Today:** the question already reaches the PR. `statusComment`
(`contrib/dev-cue/lib.ts:2328`) posts "**Waiting for you** · The run asks: …". But its help
text, `waitHelp` (`lib.ts:2257-2260`), sends the person to the terminal. A question is one
free-text column with no type (`internal/store/items.go:566-571`). `cue reply` and the TUI
form accept any text (`internal/cli/cli.go:822`, `internal/tui/tui.go:1259-1266`).

## Decisions

1. **Three question types.** Each type has a fixed reply form. One reply word has one
   meaning.

   | Type | The run asks for | An answer is | Not an answer |
   |---|---|---|---|
   | choice | one of 2 to 9 options | the option's number, or its label (case does not matter) | any other text, such as "yeah" |
   | fact | a value that only a person knows | free text | empty text, or one bare word from the fixed list: `yes`, `no`, `ok`, `yeah`, `sure`, `done`, `thanks` |
   | action | the person does something outside the run's reach | `done`, or `cannot: <why>` | any other text |

   A yes/no question is a choice with the options `yes` and `no`. `done` is an answer only
   to an action. An old question with no type is a fact.
2. **What the run reads.** cue gives the run a sentence, not the bare word. For an action:
   "The person did the action: <action>." or "The person cannot do the action: <why>." This
   closes the 2026-11-07 failure, where "done" read as "the item is done".
3. **Question IDs.** Each question on a PR has a short ID, `q1`, `q2`, …, in the order that
   cue posts them. Each decision in a PR summary has an ID `d1`, `d2`, …. An ID is unique
   only within its PR, so the TUI and `cue reply` show it with the PR: `PR #212 q1`.
4. **cue reads a PR comment only when its first line starts with `answer`.** Case does not
   matter. GitHub PR comments have no reply threads, and a reviewer writes other comments
   too. cue ignores every other comment, and replies to none of them. One comment may
   answer several IDs, one per line: `answer q1: 3`.
5. **Trust.** cue reads an answer only from a person with write access, under the rule of
   revisions (`requestFrom`, `lib.ts:1347`; CUE-4). cue refuses a comment from a person
   without write access, and a comment that was edited before cue read it. cue never reads
   or replies to a comment from a bot, or from itself.
6. **An answer is final when cue reads it.** The person can delete the comment before cue
   reads it. After that, an edit or a delete changes nothing. The question comment says so.
   To change a wrong answer on a ready PR, the person requests changes in a review (CUE-4).
7. **First answer wins**, on any surface (`items.go:704`). The PR shows the answer that cue
   used and its source.
8. **Every `answer` comment gets one visible result on the PR.** For an accepted answer,
   cue edits the question comment to **Answered** and posts one receipt comment. For an
   `answer` comment that cue refuses, cue posts one **Not an answer** comment with the
   reason and the right form. An `answer` comment with no ID, or with an ID that does not
   wait, gets **Not an answer** with the list of IDs that wait. cue posts at most one
   reply to each comment.
9. **Resume, not revision.** An answer to a question resumes the run's session, as
   `cue reply` does (`internal/daemon/runs.go:439-441`). A run with several waiting
   questions resumes with the answers that it has, as a partial `cue reply` does today
   (`tui.go:1265`). The receipt names the questions that still wait. If the session cannot
   resume, the item runs again with the answer, and the PR says so. An answer to a decision
   `d<n>` is different: the PR is ready, so it starts a revision.
10. **An answer after expiry restarts the item.** When `waiting_ttl` ends
    (`internal/job/job.go:305`, 7 days by default), the question comment shows
    **Expired**. A trusted `answer` comment after that starts the item again with the
    answer. The person needs no terminal.
11. **Limits.** A run again after a failed resume or after expiry counts against the job's
    `max_attempts`, and keeps its `max_cost` (`internal/harness/claude.go:132-134`). So does
    a run that asks the same question again. When `max_attempts` is reached, cue posts
    **Not an answer**: "This item has no attempts left."
12. **State survives a restart.** The type, the choices, the suggestion, the ID, the ID of
    the question comment, and the last comment that cue read live in the items table, not in
    the gate's memory. After a daemon restart, cue reads the comments that came while it was
    down, and posts no comment twice. Engineering picks the mechanism.
13. **No PR yet.** The question goes to the TUI inbox and `cue reply`. The inbox detail
    says "no PR yet". When the draft PR opens, cue posts each open question there, or
    shows "answered in cue" when it has an answer already. A job with no PR at all (such as
    board-review) stays inbox-only.

## Journeys

### 1. A PR reviewer answers on GitHub (task: "A question appears as a comment on the item's PR")

1. A run calls `cue report needs-input` with a type. The item waits.
2. cue posts the question comment on the item's PR. GitHub notifies the person.
3. The person reads the comment. It shows the question, the answer form, the suggested
   answer, how soon cue reads answers, the expiry date, and that an answer is final.
4. The person posts a new comment: `answer q1: 3`.
5. cue reads the comment at the next check. It checks the author and the form.
6. cue edits the question comment to **Answered** and posts the receipt: "Answer received
   for q1: 3 (both), from @login on GitHub. Run r7k2m resumes."
7. The resumed run posts its usual step comments. The PR body goes from "Waiting for you" to
   "Working".

Failure paths:

- **The reply does not fit the type** (`answer q1: yeah`). cue posts **Not an answer**:
  "q1 asks for one of 1, 2, 3. Post a new comment: `answer q1: <number or label>`." The
  item keeps waiting.
- **The person writes "yes" without `answer`.** cue ignores it, and the question stays
  **Waiting for you**. This is a risk; see "Risks".
- **The author has no write access.** cue posts **Not an answer** with the reason of
  `NO_REQUEST_TEXT` (`lib.ts:1327`). The item keeps waiting.
- **The comment was edited before cue read it.** cue posts **Not an answer**: "cue does not
  read an edited comment. Post a new comment."
- **Someone answered first in the TUI.** The question comment already says **Answered** in
  the TUI. A later PR answer gets: "q1 has an answer already: 3, in the TUI."
- **The question expired.** The question comment says **Expired**. A trusted answer starts
  the item again (decision 10).
- **The PR is closed while a question waits.** The item stops waiting at once, and the
  question comment changes to the closed text (`lib.ts:2346`).
- **The session cannot resume.** The receipt says: "cue could not resume run r7k2m. The
  item runs again with your answer."

### 2. A person answers in the TUI (task: "The reply form in the TUI … follow the type")

1. The inbox opens on the waiting row. The detail block lists every waiting question of
   the run, each with its ID, type, PR (or "no PR yet"), and expiry.
2. The person presses `r`. The reply form shows each waiting question with its type.
3. A choice shows the numbered options, with the suggestion marked. A fact shows a text
   field. An action shows `done` and `cannot`, and a note field for `cannot`.
4. The person presses `⏎`. The form checks every field against its type.
5. A field that does not fit shows a red `✗` line under the form. The form stays open, with
   the focus on that field. An empty field shows "q2 stays open" before the send.
6. cue records the answers and resumes the run. The row shows a green `✓ answered`, and the
   detail block shows each answer. On the PR, the question comment shows **Answered** "in
   the TUI".

### 3. A person answers with `cue reply`

1. The person runs `cue reply run:r7k2m` with no `--answer`. cue prints each waiting
   question with its ID, item, type, and answer form.
2. The person runs `cue reply run:r7k2m --answer q1=3`. `q<n>` works when all the run's
   waiting questions are on one PR. Otherwise the person gives the item: `item:x2=3`.
3. A reply that does not fit gets an error with the fix, and cue records nothing.

### 4. A reviewer settles "Decisions for you" (task: "the PR shows them as a list")

1. The PR summary lists each decision with its ID, the question, and the suggestion.
2. Merging the PR accepts every suggestion that is not settled (rule of
   `contrib/dev-cue/SUMMARY.md:24`).
3. To settle one in place, the reviewer posts `answer d2: accept` or `answer d2: <other
   answer>`. One comment may settle several.
4. cue edits the list: the line shows "settled: <answer>, @login".
5. When a comment has at least one answer that is not `accept`, cue starts one revision
   with those answers, within `max_revisions`. The revision's outcome comment says which
   decisions it applied.

Failure path: revisions are off for the job (no `app_id`), or `max_revisions` is reached.
cue posts **Not an answer**: "This PR takes no more revisions. Request changes in a review,
or edit the document."

## Commands

### `cue report needs-input` (the run uses it)

```
cue report needs-input <item> [--choice <label>]... [--action] [--suggest <label>] <question>
```

- No flag: a fact. This keeps old skills working.
- `--choice` two to nine times: a choice. `--suggest` names one of the labels.
- `--action`: an action. The question text says what to do.
- `--choice` with `--action`: error "a question is a choice or an action, not both".
- One `--choice`, or more than nine: error "a choice has 2 to 9 options".

### `cue reply`

```
cue reply run:<id>                          # prints the waiting questions and their forms
cue reply run:<id> --answer <q<n>|item:<id>>=<text> [--answer …] [--message <text>] [--wait]
```

Output with no `--answer`:

```
PR #212 q1  item:x2  CUE-38 build · choice · suggested: 3
    Which domain does the build job need in policy.web?
      1 api.github.com   2 uploads.github.com   3 both
    answer with: --answer q1=<1-3 or label>
PR #212 q3  item:x3  CUE-38 build · action
    Add CUE_APP_KEY to the keychain, then tell the run.
    answer with: --answer q3=done   or   --answer q3="cannot: <why>"
```

Errors, and cue records nothing:

```
cue: q1 asks for one of 1 api.github.com, 2 uploads.github.com, 3 both
     run: cue reply run:r7k2m --answer q1=3
cue: q3 is an action: answer done, or "cannot: <why>"
cue: q2 asks for a fact; "ok" is not a fact. Give the value.
cue: q1 has an answer already: 3, on GitHub by @login
cue: q1 is on two PRs in this run; give the item: item:x2 or item:x7
```

## PR comments

These are GitHub Markdown, shown as text.

### The question comment (choice)

```
**Waiting for you** · q1 · choice
The run asks: Which domain does the build job need in policy.web?

1. api.github.com
2. uploads.github.com
3. both (suggested)

Answer with a new comment: `answer q1: <number or label>`.
Only a person with write access can answer. cue reads answers within 30 minutes.
An answer is final when cue reads it. Delete the comment before then to take it back.
This question expires on 16 Nov. An answer after that starts the item again.
Or answer in cue: press `r` on its inbox row.

_cue run r7k2m, build, item CUE-38:build_
```

cue takes "within 30 minutes" from its settings, so the stated bound holds. A fact says
"Answer with a new comment: `answer q2: <the value>`." An action says "Do this, then post
`answer q3: done`. If you cannot, post `answer q3: cannot: <why>`."

### After an answer

The question comment's first line changes to:

```
**Answered** · q1 · choice · 3 (both), by @login on GitHub
```

The receipt comment:

```
**Answer received** · q1: 3 (both), from @login on GitHub. Run r7k2m resumes.
Still waiting: q2, q3.
```

### Not an answer

```
**Not an answer** · q1 asks for one of 1, 2, 3. "yeah" is not one of them.
Post a new comment: `answer q1: <number or label>`.
```

```
**Not an answer** · q4 does not wait on this PR. Waiting: q2, q3.
```

### Decisions for you, in the PR summary

```
## Decisions for you
Merging accepts every suggestion that is not settled. To settle one here, post
`answer d<n>: accept` or `answer d<n>: <your answer>`. An answer that is not accept
starts a revision.

- d1 · May a choice allow "other"? Suggested: no; ask a fact.
- d2 · Does an action get a longer waiting_ttl? Suggested: no. **Settled: no, @login**
```

## Screens

### The typed reply form (key screen)

```
 cue · inbox › reply to run r7k2m                                   3 questions
────────────────────────────────────────────────────────────────────────────────
 One reply answers every question and resumes the run.

 q1  CUE-38 build · choice
 ? Which domain does the build job need in policy.web?
     1  api.github.com
     2  uploads.github.com
   › 3  both                                                         suggested

 q2  CUE-38 build · fact
 ? The spec still has the placeholder BOT_ID. What is the bot's user ID?
   > ok

 q3  CUE-38 build · action
 ? Add CUE_APP_KEY to the keychain, then tell the run.
   › done      I did it
     cannot    I cannot do it; say why

 ✗ q2: "ok" is not a fact. Type the value.



 type the answer  tab next question  ⏎ send  esc cancel
```

![The typed reply form](screens/1.png)

The mock-up shows the form after `⏎` with an answer that does not fit: the `✗` line in red,
the form still open, and the focus on the field that does not fit.

The key bar follows the field that has focus. On a choice or an action, it shows
`↑↓ choose  1-3 pick`; on a text field, it shows `type the answer`. A number key is valid
only on a choice, so the bar never shows a key that does nothing.

### The inbox detail block

```
cue  2 jobs                                                         ◆ 2 in inbox
────────────────────────────────────────────────────────────────────────────────
 Inbox

   KIND          JOB         WHAT                                          AGE
▌? question      build       Which domain does the build job need i…  +2   12m
 ? question      council-ux  Run the spike script and paste its output.     2h






 q1 · choice · PR #212 · expires 16 Nov
 ? Which domain does the build job need in policy.web?
   1 api.github.com  2 uploads.github.com  3 both (suggested)
 q2 · fact · PR #212 · expires 16 Nov
 ? The spec still has the placeholder BOT_ID. What is the bot's user ID?
 q3 · action · PR #212 · expires 16 Nov
 ? Add CUE_APP_KEY to the keychain, then tell the run.
   answer: done, or cannot and why

────────────────────────────────────────────────────────────────────────────────
[r] reply  [d] dismiss     / filter  esc jobs  ? keys
```

![The inbox detail block](screens/2.png)

The detail block lists every waiting question of the run, because `r` answers them all in
one form. `+2` on the row says that two more questions wait. For an item with no PR, the
line says `q1 · fact · no PR yet`. The type is a word, not a new glyph or colour. The `?`
stays amber: it waits for you.

## Words

| Term | Meaning |
|---|---|
| question | what a run asks a person; it has an ID `q<n>` and a type |
| choice, fact, action | the three types |
| answer | text that fits the type; nothing else is an answer |
| not an answer | an `answer` comment that does not fit, or comes from an author that cue does not trust |
| decision | a "Decisions for you" line with a suggestion; ID `d<n>` |
| settled | a decision that has an answer |
| suggested | the answer that the run proposes; for a decision, merging accepts it |
| receipt | the comment that says cue recorded an answer |
| expired | a question that waited longer than `waiting_ttl` |

"done" means "I did the action" on every surface, and only for an action. `cue report done`
keeps its meaning for the run: it is not a reply word.

## Risks

- **A comment without `answer`.** A person who writes "yes" gets no reply, and the question
  keeps waiting. The question comment shows the form, and the PR body keeps "Waiting for
  you". Engineering may add a light hint later; this design does not guess.
- **A wrong answer resumes the run.** The answer is final when cue reads it. The question
  comment says so before the person answers.
- **A slow receipt.** The person may think that the answer is lost. The question comment
  states the real bound.

## Rules check

- **One meaning per key.** `r` replies, `d` dismisses (`internal/tui/view.go:313`); the form
  adds no `d` key. Number keys pick only on a choice.
- **Only valid keys in the key bar.** The bar follows the focused field.
- **One meaning per colour and glyph.** Amber `?` waits; red `✗` is a refusal (broken
  input); green `✓` is an answer that cue recorded. The type is a word.
- **The detail block at the bottom.** The question IDs, types, PR, and expiry are in the
  detail block, not in the row.
- **No line wider than the screen.** The mock-ups fit 80 columns. At 100x30 the layout does
  not change, so the document shows each screen once.

## Prototype

The prototype changes the TUI only. `go run ./cmd/cue-dev -mock` starts it with fake jobs,
runs, and items: three waiting questions, one of each type, and one item with no PR. It
shows the typed reply form, the key bar per field, the refusal line, the inbox detail with
every waiting question, and the `✓ answered` row after a send. It does not post PR
comments, check trust, or talk to a daemon. See `proto-run.md` in the PR.

## Open questions

1. **Does an action get a longer `waiting_ttl`?** Suggestion: no. The same TTL, shown on
   the PR, is easier to read.
2. **May a choice allow "other"?** Suggestion: not in this change. A run that needs free
   text asks a fact.
3. **How soon does cue read a PR answer?** The build job reacts to `pull_request`, review,
   and CI events, not to comments (`contrib/dev-cue/build.yaml:36`). So today the sweep
   (30 minutes) sets the bound. Suggestion: engineering adds the comment event, within the
   revision call budget (`REVISION_CALLS = 30`, `lib.ts:661`), with no extra call when
   nothing waits.
4. **Does a plain "yes" with no `answer` get a hint?** Suggestion: no in this change. A
   hint on every review comment is noise, and a bot loop is a risk.
