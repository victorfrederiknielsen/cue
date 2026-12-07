# UX for CUE-6: Show a run's progress in its PR

This document says what a person sees on GitHub and in cue while a dev-cue run works:
the draft PR, its body, its comments, and the progress line in cue's TUI and CLI. It
starts from the task CUE-6 and the plan. There is no PRD for this task. The task's
description is the requirements.

The engineering stage decides the hook, the rate limits, and the security limits. This
document gives the numbers that a person sees, as proposals for that stage.

## Audience

Today one person is both the operator of cue and the reviewer of dev-cue PRs. They start
a council or a build, leave the laptop, and want to know on GitHub how far the run is,
and whether it needs them. Journey 1 is that person on GitHub. Journey 3 is the same
person in cue.

## Terms

| Term | Meaning |
|---|---|
| progress | A one-line text that a run reports while it works, such as `Round 2 of 3: 4 of 5 approve; open: Ubuntu first?`. |
| step | A unit of work that ends with a result: a council round, or a build phase such as "tests pass" or "CI fix 1". A step posts one comment. |
| round | A council round only. "Round 2 of 3" counts council rounds. CI fix attempts in a build are steps, not rounds. |
| attempt | One try at the item, as in cue today (`max_attempts`, `docs/design.md:109`). "Attempt 2 of 3". |
| summary | The run's final briefing in `out/summary.md` (`contrib/dev-cue/SUMMARY.md`). Not the same as progress. The verb `cue report summary` (`docs/design.md:885`) keeps its meaning: one line for the whole run. |
| state | The PR's state word. It comes from the item's status in cue. See the state table. |
| stage | Not used for progress. "Stage" already means prd, ux, or engineering. |

## Success criteria

A person can check each of these on a real council run:

1. A draft PR exists within one minute after the run reports `started`.
2. At any time, the first line of the PR body gives the state and the time of the last
   update. The second line says what the person does now.
3. A two-round council sends at most four GitHub notifications when nothing goes wrong:
   the draft, two step comments, and the ready notice.
4. Every end of an item gives a defined PR state. No draft says "Working" after its item
   is stuck, unsure, gone, or dismissed.
5. The final body is the summary in the format of `SUMMARY.md`, with no progress text.
6. The TUI's detail block, `cue show item:<id>`, and the PR body show the same progress
   text.
7. A failed progress update never stops or fails the run.

## The state table

One state word per item status. The PR body, the PR comments, the TUI, and the CLI use
the same word. The TUI colour keeps its meaning from `README.md:138`.

| Item status in cue (`docs/design.md:96-107`) | State word on the PR | What the TUI shows | Draft PR |
|---|---|---|---|
| `in_flight`, `started` | Working | the run, blue `⠋` | draft; body edited |
| `ready` after a failed attempt, with attempts left | Retrying | the failed run, red `✗`, with its reason and `next attempt 14:55` | draft; body edited |
| `waiting` | Waiting for you | the run, amber `?` | draft; body edited; one comment |
| `unsure` | Unsure | the inbox row, violet | draft; body edited; one comment |
| `stuck` | Stuck | the inbox row, red | draft; body edited; one comment |
| `done` | Ready for review | the run, green `✓` | marked ready; final body |
| `gone`, `dismissed` | Closed | dim | closed; one comment |

"Retrying" says that cue goes on by itself. In the TUI the failed run stays red, because
the attempt is broken, and the detail block adds when the next attempt starts. The PR and
the TUI then say the same thing: one attempt failed, and the next one comes.

"Waiting for you" is the amber meaning in the README. We use it, not "needs input".
`needs-input` stays the name of the report verb only.

## Journeys

### Journey 1: the reviewer follows a council run on GitHub

1. A council run starts and reports `started`. Within one minute, a draft PR opens on
   the branch `cue/cue-6-ux`. GitHub notifies the watchers once, for the new draft.
   (Task: "the PR exists from the first minute".)
2. The reviewer opens the PR. The first line gives the state, and the second line says
   what to do: nothing yet. See mock-up B1.
3. The diff holds a placeholder document. The body says not to review the diff yet,
   because the final push replaces it. Line comments on the placeholder can disappear.
4. During round 1, the run reports progress, such as "Round 1 of 2: 3 of 4 positions
   written". cue edits the body. An edited body sends no notification.
5. Round 1 ends. The run reports a step. cue edits the body and posts one comment
   (mock-up C1). GitHub notifies the watchers once. (Task: "A comment per round keeps the
   history".)
6. Round 2 ends. cue posts one more comment.
7. The run reports `done`. The `ended` hook writes the final document and the summary.
   The body becomes the summary in the format of `SUMMARY.md`, and the PR is marked ready
   for review (mock-up B5). GitHub notifies the watchers that the PR is ready. cue posts no
   "done" comment, because the ready notice already says it.
8. The reviewer reads the summary and merges or closes the PR, as today.

**Failure paths**

- **An attempt fails, and attempts are left.** The item goes back to `ready` with a
  backoff (`docs/design.md:118`). The body says "Retrying", the reason, and when the next
  attempt starts (mock-up B3). No comment, because the person does not need to act.
- **The item is stuck.** All attempts are used. The body says "Stuck", the reason, and
  how to retry in cue. cue posts one comment, because the person must act (mock-up B4).
  The PR stays a draft.
- **The item is unsure.** cue does not know whether the run had its side effects. The
  body says "Unsure" and what to decide in cue. cue posts one comment.
- **The item is gone or dismissed.** cue closes the draft with one comment that gives
  the reason (mock-up C3).
- **The reviewer closes the draft during the run.** Closing a PR rejects it today
  (`contrib/dev-cue/SUMMARY.md:3-4`). So closing the draft dismisses the item. The run
  stops at its next `cue report`, and cue posts the closing comment (mock-up C3). The B1
  body says this before it happens. How cue learns that the PR is closed is for the
  engineering stage.
- **A retry or a reopen.** The next attempt uses the same branch and the same PR. The
  body says "Attempt 2 of 3". If the PR is closed, a reopen opens a new draft.
- **A progress update to GitHub fails** (network, token, or limit). The run goes on. The
  PR body is out of date until the next update that works. cue logs the failure, and the
  TUI shows when the PR was last updated. The final body from `ended` is the update that
  cue guarantees, with its retries and its inbox row as today (`docs/design.md:357`).
- **`ended` fails.** After its tries, `ended` makes the inbox row `ended_failed`, with
  `R retry` (`internal/tui/view.go:283-284`). The row shows the PR link. The draft keeps
  its last body, because GitHub is often the reason that `ended` failed. The "updated"
  time on the first line shows that the body is old.
- **Someone marks the draft ready by hand during the run.** cue does not undo it. The
  draft body warns before it happens (mock-up B1). The `ended` hook writes the final body
  as usual.

### Journey 2: a run waits for an answer

1. A council run asks a question with `cue report needs-input`. The item is `waiting`.
2. The PR body says "Waiting for you", the question, and where to answer: the cue inbox,
   or `cue reply` (mock-up B2). cue posts one comment with the question, so a person who
   is away from the laptop gets one notice (mock-up C2).
3. The person answers in cue. The PR is not a place to answer until CUE-4.
4. The reply resumes the run. The body says "Working" again.

**Failure path.** `waiting_ttl` passes (default 7 days, `docs/design.md:130`). The item
is `unsure`. The body says "Unsure", and cue posts one comment.

### Journey 3: the person follows the run in cue

1. The person opens the Runs tab. A running council run shows its latest progress in the
   detail block, under the run's meta line (mock-up S1).
2. The detail block shows the PR link and the time of the last PR update. The link is
   clickable (OSC 8), as links in the Message tab are today. There is no new key.
3. `cue show item:<id>` prints the same progress line and the PR URL (mock-up L2).
4. `cue logs item:<id>` shows one row for each update: sent, combined, limited, failed
   with its reason, or dropped (mock-up L3).

**Failure paths**

- **The PR is not updated for a long time.** The detail block shows "PR updated 14m ago"
  next to the progress, so the person can tell a slow PR from a slow run.
- **The daemon restarts, crashes, or the machine reboots.** The latest progress is on
  disk. After the restart, the TUI and `cue show` show the same progress line as before.
  cue sends only the latest body, once. A hook that runs again (`docs/design.md:384`)
  gives the same body and posts no second step comment.
- **GitHub's write limit is reached.** All runs share one token. cue waits, and the
  detail block says when the next update goes (mock-up S3). `ended` goes before waiting
  progress updates.

### Journey 4: a build run (`build.gate.ts`)

This is journey 1 with steps instead of rounds. A build posts one comment per step, such
as "Code written, tests pass", then "CI fix 1 of 3". The body's first line counts the
steps that the skill names. The final body is the build summary, and the PR is marked
ready. A CI fix after `ended` is out of scope here.

## Commands

### `cue report progress`

```
cue report progress <item> "<text>"
cue report progress <item> --step "<text>"
```

- Without `--step`: cue stores the text as the item's progress and edits the PR body.
- With `--step`: the same, and cue posts one comment on the PR. A skill uses `--step` at
  the end of a council round or a build step.
- The text is one line. cue cuts it at 200 characters and adds `…`.
- Output: `ok`. cue answers `ok` also when it combines the update with a later one, when
  GitHub cannot be reached, and when the job's gate has no progress hook. So an upgrade of
  cue before the gates breaks no run.
- `gone: <item> (the work no longer exists; stop it)` follows `ok`, as for the other
  verbs (`internal/cli/inrun.go:110-112`).

Errors:

| Case | Output | Exit |
|---|---|---|
| No item or no text | `cue report progress needs an item and a text` | 1 |
| The item is not in this run | `cue report progress: item:i7m2q is not in this run` | 1 |
| The daemon does not answer | `cue report progress: not sent (<error>). Go on with the work.` | 0 |

The other verbs tell the run to stop when the daemon does not answer
(`internal/cli/inrun.go:106`). `progress` does not, because it has no side effects.

The usage line at `internal/cli/inrun.go:79` is already wider than 80 columns. Print one
verb per line:

```
usage: cue report <verb> ...
  probe
  started <item>
  progress <item> [--step] <text>
  done <item>
  failed <item> <reason>
  needs-input <item> <question>
  summary <text>
```

### What the skills report

| Skill | When | Command |
|---|---|---|
| council | after `started` | `cue report progress <ref> "Round 1 of 2: writing positions"` |
| council | a persona's file is written | `cue report progress <ref> "Round 1 of 2: 3 of 4 positions written"` |
| council | a round ends | `cue report progress <ref> --step "Round 1 of 2 done: 2 of 4 approve; open: …"` |
| build | a step ends | `cue report progress <ref> --step "Tests pass; CI running"` |

### Changes to existing commands

- `cue show item:<id>` adds two lines, `progress` and `pr`, after `run` (mock-up L2).
- `cue logs item:<id>` adds one row per progress update (mock-up L3).
- `cue items` does not change. The progress text is too long for its table.

## Mock-ups: the PR

All text is real. `<text>` stands for a value that the person types.

Rules for all text that cue writes on GitHub:

- Times are UTC, with the zone.
- No costs. A PR can be public, and the cost stays in cue.
- Progress text, reasons, and questions follow the rules of `SUMMARY.md`: no secrets, no
  tokens, and no paths outside the repository.
- cue escapes `@`, so a run's text never notifies a person on GitHub.

### B1. The draft body while the run works

```markdown
**Working** · round 1 of 2 · attempt 1 of 3 · updated 14:31 UTC
Round 1 of 2: 3 of 4 positions written

You do not need to do anything yet. GitHub tells you when this PR is ready for review.

- The diff is a placeholder. The final push replaces it, so do not review or comment on
  lines yet.
- The run does not read comments on this PR yet (CUE-4).
- A run still writes to this branch. Do not mark this PR ready or merge it.
- Closing this PR stops the run and dismisses the item in cue.

_Written by the cue job council-ux for item i7m2q, run r4k9x._
```

### B2. Waiting for you

```markdown
**Waiting for you** · round 1 of 2 · attempt 1 of 3 · updated 14:40 UTC
The run asks: Is Ubuntu the first Linux target, or Fedora?

Answer in cue: press `r` on its inbox row, or run
`cue reply run:r4k9x --answer item:i7m2q=<text>`. The run goes on after your answer.

_Written by the cue job council-ux for item i7m2q, run r4k9x._
```

### B3. Retrying

```markdown
**Retrying** · attempt 1 of 3 failed · next attempt 14:55 UTC · updated 14:52 UTC
The attempt failed: the council wrote no out/doc.md.

You do not need to do anything. cue starts attempt 2 of 3 by itself.

_Written by the cue job council-ux for item i7m2q, run r4k9x._
```

### B4. Stuck

```markdown
**Stuck** · 3 of 3 attempts failed · updated 15:20 UTC
The last attempt failed: the plan names no ux section.

cue does not try again. To try again, retry the item in cue: press `R` on its inbox row,
or run `cue retry item:i7m2q`. To stop, dismiss it: press `d`, or run
`cue dismiss item:i7m2q`. Dismissing closes this PR.

_Written by the cue job council-ux for item i7m2q, run r4k9x._
```

`Unsure` has the same form, with this text: "cue does not know whether the run finished
its work. Run the item again or dismiss it in cue: press `R` or `d` on its inbox row."
The inbox labels `R` "run again" for an unsure row (`internal/tui/view.go:274`).

### B5. Ready for review: the final body

The final body is `prBody` (`contrib/dev-cue/lib.ts:164-169`) as today: the run's
`summary.md`, then "How to answer", then the footer. No progress text stays in the body.
The history stays in the step comments, and the summary's "Details" section says how many
rounds ran. GitHub shows the ready state, so the final body needs no state line.

```markdown
## What you need to know
- The PR opens as a draft in the first minute and shows the run's state at the top.
- …

## How to answer
- Merge to approve the document in `docs/specs/cue-6/ux.md`, …
- Edit the document in this PR first to change a decision.
- Close to reject the document.

_Written by the cue job council-ux for item i7m2q._
```

### C1. A step comment

```markdown
**Round 1 of 2 done** · attempt 1 of 3 · 2 of 4 approve
Open: does a closed draft stop the run?

_cue run r4k9x, council-ux, item i7m2q_
```

Every comment from cue starts with a bold state or step, and ends with the italic
`cue run` footer. A reader, and later CUE-4, can tell cue's comments from people's
comments by that footer. The attempt is in every step comment, so the comments of a
retry do not look like copies.

### C2. A comment for "Waiting for you"

```markdown
**Waiting for you** · The run asks: Is Ubuntu the first Linux target, or Fedora?
Answer in cue: press `r` on its inbox row, or run
`cue reply run:r4k9x --answer item:i7m2q=<text>`.

_cue run r4k9x, council-ux, item i7m2q_
```

"Stuck" and "Unsure" comments have the same form, with the text from B4.

### C3. The closing comment

| Cause | Comment |
|---|---|
| dismissed in cue | **Closed** · You dismissed item i7m2q in cue. The run stopped, and no document is written. |
| the PR closed by hand | **Closed** · This PR was closed, so cue dismissed item i7m2q and stopped the run. |
| gone | **Closed** · The task CUE-6 no longer exists on the base branch, so cue stopped the run. |

Each comment ends with the `cue run` footer.

## Screens

### S1. Runs tab, a running council run selected, 80x24

The detail block gets two lines: the progress line and the PR line. The PR link is teal,
the accent that no state colour uses.

```
cue  6 jobs · 2/4 running · 1 queued                             ◆ 1 in inbox  i
────────────────────────────────────────────────────────────────────────────────
  Jobs   [Runs · 2 running]

       WHEN  JOB          WHAT                          STATUS     TOOK     COST
▌⠋  41m ago  council-ux   CUE-6 Show a run's progress…  running     41m    $3.10
 ⠋  12m ago  build        CUE-3 Add a Linux service     running     12m    $0.88
 ✓   1h ago  council-prd  CUE-5 Stream a run's events   done        52m    $4.02
 ✓   2h ago  triage       CUE-6 Show a run's progress…  done         3m    $0.31
 ✓   2h ago  triage       CUE-5 Stream a run's events   done         4m    $0.29
 ✗   3h ago  build        CUE-2 Sign release archives   failed      18m    $1.40
 ✓   3h ago  spec-draft   CUE-4 Start a round from re…  done         9m    $0.70
 ✓   4h ago  council-ux   CUE-4 Start a round from re…  done        61m    $5.12
 ✓   5h ago  triage       CUE-4 Start a round from re…  done         3m    $0.30
 ✓   6h ago  build        CUE-1 Install with Homebrew   done        44m    $2.95
 ✓   7h ago  spec-draft   CUE-3 Add a Linux service     done        11m    $0.82
   ↓ 6 more
 CUE-6 Show a run's progress in its PR
 run r4k9x · council-ux · started 14:02 · 41m so far · $3.10
   Round 2 of 2: 1 of 4 reviews written
   PR #142 draft · updated 3m ago

────────────────────────────────────────────────────────────────────────────────
[⏎] open  [T] take over  [x] cancel  tab jobs  / filter  s stats  ? keys  q quit
```

The keys do not change. The Runs tab puts `⏎ open` first (`internal/tui/view.go:189`),
and a running run adds `T take over` and `x cancel` (`internal/tui/view.go:305`).

### S2. The same at 100x30

```
cue  6 jobs · 2/4 running · 1 queued                                                 ◆ 1 in inbox  i
────────────────────────────────────────────────────────────────────────────────────────────────────
  Jobs   [Runs · 2 running]

       WHEN  JOB          WHAT                                        STATUS     TOOK     COST
▌⠋  41m ago  council-ux   CUE-6 Show a run's progress in its PR       running     41m   $3.10
 ⠋  12m ago  build        CUE-3 Add a Linux service                   running     12m   $0.88
 ✓   1h ago  council-prd  CUE-5 Stream a run's events                 done        52m   $4.02
 ✓   2h ago  triage       CUE-6 Show a run's progress in its PR       done         3m   $0.31
 ✓   2h ago  triage       CUE-5 Stream a run's events                 done         4m   $0.29
 ✗   3h ago  build        CUE-2 Sign release archives                 failed      18m   $1.40
 ✓   3h ago  spec-draft   CUE-4 Start a round from review comments    done         9m   $0.70
 ✓   4h ago  council-ux   CUE-4 Start a round from review comments    done        61m   $5.12
 ✓   5h ago  triage       CUE-4 Start a round from review comments    done         3m   $0.30
 ✓   6h ago  build        CUE-1 Install with Homebrew                 done        44m   $2.95
 ✓   7h ago  spec-draft   CUE-3 Add a Linux service                   done        11m   $0.82
 ✓   8h ago  triage       CUE-3 Add a Linux service                   done         2m   $0.28
   ↓ 3 more



 CUE-6 Show a run's progress in its PR
 run r4k9x · council-ux · started 14:02 · 41m so far · $3.10
   Round 2 of 2: 1 of 4 reviews written; open: does a closed draft stop the run?
   PR #142 draft · updated 3m ago
────────────────────────────────────────────────────────────────────────────────────────────────────
[⏎] open  [T] take over  [x] cancel                      tab jobs  / filter  s stats  ? keys  q quit
```

### S3. The detail block when a PR update does not go through

A failed update:

```
 CUE-6 Show a run's progress in its PR
 run r4k9x · council-ux · started 14:02 · 41m so far · $3.10
   Round 2 of 2: 1 of 4 reviews written
   PR #142 draft · updated 14m ago · last update failed: HTTP 403
```

The failure text is red, because it is broken. The run glyph stays blue, because the run
works.

GitHub's write limit:

```
 CUE-6 Show a run's progress in its PR
 run r4k9x · council-ux · started 14:02 · 41m so far · $3.10
   Round 2 of 2: 1 of 4 reviews written
   PR #142 draft · updated 6m ago · next update 14:50 (GitHub limit)
```

The limit text is dim. It is not amber, because amber means that cue waits for you, and
here cue waits for GitHub. It is not red, because nothing is broken.

### S4. A retrying item

```
 CUE-6 Show a run's progress in its PR
 run r4k9x · council-ux · started 14:02 · took 38m · $2.71
   ✗ the council wrote no out/doc.md · next attempt 14:55
   PR #142 draft · updated 14:52
```

### Order in the detail block

`runDock` (`internal/tui/runs.go:175-188`) shows one body line today: the question, the
reason, or the summary. Progress goes in the same switch, after the question and the
reason, and before the summary, because a question or a failure is more urgent. A failed
run with attempts left adds `· next attempt <time>` to its reason. The PR line comes after
the body, for every run whose item has a PR.

## CLI mock-ups

### L2. `cue show item:i7m2q`

```
item:i7m2q  started  (council-ux)
source    CUE-6:ux
title     CUE-6 Show a run's progress in its PR
key       CUE-6:ux
tries     0 attempts, 0 requeues
run       run:r4k9x
progress  Round 2 of 2: 1 of 4 reviews written (3m ago)
pr        https://github.com/acme/cue/pull/142 (draft, updated 3m ago)
data      {"task":"CUE-6","stage":"ux",...}
```

### L3. `cue logs item:i7m2q`

```
14:02:41  progress  sent       body   Round 1 of 2: writing positions
14:09:02  progress  combined   body   Round 1 of 2: 2 of 4 positions written
14:09:40  progress  sent       body   Round 1 of 2: 3 of 4 positions written
14:31:15  progress  sent       step   Round 1 of 2 done: 2 of 4 approve
14:44:03  progress  failed     body   HTTP 403: resource not accessible by integration
14:46:10  progress  limited    body   GitHub limit; next update 14:50
15:20:00  ended     done              https://github.com/acme/cue/pull/142
15:20:01  progress  dropped    body   after ended
```

- "combined": cue replaced a waiting update with a newer one.
- "limited": cue waits for GitHub's write limit.
- "dropped": cue does not send the update, after `ended` or over the comment limit.

## Rules check

- **One meaning per colour and glyph.** The state words map to the existing colours:
  blue works, amber waits for you, violet is unsure, red is broken, green is active, and
  dim is settled. A retrying item shows its failed run in red, with the next attempt in
  the detail block. A GitHub limit is dim, not amber.
- **Only valid keys in the key bar.** No new key. The PR link is clickable text in the
  detail block. The key bars in S1 and S2 are the ones that `internal/tui/view.go:189`
  and `:305` give for a running run.
- **The detail block at the bottom.** The progress and PR lines go into the existing
  block above the keys. They show only what the row does not.
- **No line wider than the screen.** S1 is at most 80 columns, and S2 at most 100. The
  progress line is cut to the screen width with `…`. The `cue report` usage gets one verb
  per line.
- **Teal accent for links only.** The PR link uses the teal accent that no state colour
  uses.

## Limits that the person sees (proposals for engineering)

| Limit | Proposal |
|---|---|
| Progress text | one line, at most 200 characters |
| Step comments per item | at most 12 over all attempts. Over the limit, cue still edits the body, and logs the comment as dropped. |
| Comments for waiting, unsure, stuck, and closed | not counted in the limit, because the person must act on them |
| Body edits | at most one per minute per item. A newer update replaces a waiting one. |
| GitHub writes for all jobs | one shared limit for the token. `ended` goes first. |
| After `ended` | cue drops waiting updates and logs them as dropped |

## Out of scope

- Answering a question or giving review notes on the PR. That is CUE-4.
- Live logs, costs, or a percent bar on the PR.
- Progress for the triage and spec-draft jobs. They are short, and their PR opens at the
  end as today.
- Progress in the Run screen's Message tab. The Runs tab and `cue show` are enough for
  now.

## Open questions

1. **Is one comment per round worth a notification each time?** Suggestion: yes. A
   council has at most 2 or 3 rounds, and the task asks for a comment per round. A person
   who wants less can unsubscribe from the draft.
2. **What does the draft's placeholder diff hold?** GitHub needs a diff to open a PR.
   Suggestion for engineering: the council pushes a placeholder at
   `docs/specs/<task>/<stage>.md` that says "The council writes this document. See the PR
   body." The build pushes the task's status change.
3. **How do cue's comments and CUE-4's review comments share one conversation?**
   Suggestion: every cue comment ends with the `cue run` footer (mock-up C1). CUE-4 skips
   comments with that footer, and its own replies use the same form.
