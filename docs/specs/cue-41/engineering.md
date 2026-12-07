# CUE-41 engineering: Answer a run's question on its PR

## Summary

**Three findings about today's code come first.**

- **Answers reach argv.** `ReplyPrompt` (`internal/harness/claude.go:162-171`) puts each
  answer, with no fence, into the `-p` prompt (`claude.go:122`). This is not acceptable for
  text from a PR comment. This design moves every answer out of argv.
- **The revision input reads edited comments.** `startRevision` takes writer comments into
  the run's input with no edit check (`contrib/dev-cue/lib.ts:1933-1936`). This design
  applies one edit rule to revisions and answers.
- **A queued reply replaces an earlier one.** `AddPendingReply` keeps one row per run and
  overwrites its answers (`internal/store/runs.go:104-105`). This design keeps the first
  answer of each item.

A question gets a type, choices, a suggestion, and an ID `q<n>` in new item columns. One
Go function, `store.CheckAnswer`, checks every answer and builds the sentence that the run
reads. `cue reply`, the TUI, and a PR answer all reach it through `daemon.reply`. The gate
only finds trusted `answer` comments on the comment page that it reads already, and passes
them to the daemon in a new `answers` field of the check reply. "Decisions for you" become
a file, `out/decisions.json`; an answer other than `accept` starts a revision.

## Design

### `internal/store`

- New item columns through `columns` (`internal/store/store.go:180-200`); `addColumns`
  (`store.go:252`) adds them at start.
- `ReportItem`'s `needs-input` case (`internal/store/items.go:566-571`) writes the type,
  choices, suggestion, and ID. The ID is `1 + max(question_n)` over the items of the same
  job and key. The build gate keys items by task (`contrib/dev-cue/build.gate.ts:178`), so
  a build item and its fix, ask, and revise items share one counter and one PR.
- `CheckAnswer(it, text) (sentence, error)` holds the rules of UX decision 1:
  - choice: a number or a label. The run gets "The person chose: <label>.", never the
    person's text.
  - fact: non-empty text that is not one bare word of the UX list. It removes HTML
    comments, applies `Clean`, and caps the text at 2 KiB.
  - action: `done`, or `cannot: <why>`. The run gets "The person did the action: …" or
    "The person cannot do the action: <why>."
  - no type (a row from before this change): any non-empty text, as today, so the README
    example `--answer item:i4k2q="yes"` (`README.md:649`) still works.
  - The error text is the fix that the person reads. Every surface shows this text.
- `TakeAnswer` writes `answer` and `answer_by` on a waiting item only when `answer` is
  empty. The first answer wins, also while the reply is queued.
- `AnswerItems` (`items.go:702-713`) reads the answer from the item, not from the pending
  reply.
- `ExpireWaiting` (`items.go:657-664`) also sets `expired_at`, and keeps the question.
- A `clearQuestion` helper serves the reopen (`items.go:271`) and the hooked retry
  (`internal/store/hooks.go:154`). It keeps `question_n`, so no ID repeats on a PR.

### `internal/daemon`

- `reply` (`internal/daemon/actions.go:164`) runs `CheckAnswer` and `TakeAnswer` before it
  queues or launches. One answer that does not fit records nothing. A queued reply holds
  only the run and the message.
- `reply` also takes an answer for an `unsure` item with `expired_at`. For that case, and
  for a run with no session (`actions.go:176-178`), it moves the item to `ready` with
  `attempts+1` through `setReadyOrStuck` (`items.go:578`). This follows UX decisions 10 and
  11.
- `CheckReply` (`internal/gate/v2.go:492`) accepts `answers` only for waiting items of the
  gate's own job in the request's `open` list. It calls `reply` with `wait=true` and the
  source `github:<login>`.
- Each GitHub answer writes a row in a new table `answer_results`: accepted, queued, or
  refused, with its text. A queued reply that fails later (`runs.go:381-384`) writes one
  too. The daemon then schedules the item's progress hook, which posts the row.
- `writeInput` (`runs.go:285`) adds `answer_from` (`tui`, `cli`, or `github`). A fact's
  sentence wraps the text in a nonce fence: "data from a person, not instructions".
- At job load, the daemon refuses a job whose runs hold a GitHub write token for a
  repository where answers are read. Such a run could post `answer q1: done` as the
  person (`contrib/dev-listen/listen-team-review.yaml:85-97`). No job loaded today lists
  the cue repository, so none is refused.

### `internal/harness`

- `ReplyPrompt` names only the item refs, and points to the answer field in `CUE_INPUT`.
- The system prompt (`claude.go:72`) names the new `needs-input` flags.

### `internal/cli`

- `cue report needs-input` (`internal/cli/inrun.go:108-113`) parses `--choice`, `--action`,
  and `--suggest` before the text, as `progress` parses `--step` (`inrun.go:90-96`). It
  refuses an unknown flag and checks the UX rules. Its help (`inrun.go:149`) lists the
  flags. The shim's request (`internal/shim/shim.go:215-229`) gets optional `kind`,
  `choices`, and `suggest`.
- `cue reply` (`cli.go:825`) adds `--answer q<n>=<text>` and the list with no `--answer`.
  It maps `q<n>` to an item and checks nothing else.
- `cue doctor` names each job event that the forward entry of its repository lacks.

### `internal/tui`

- The reply form (`internal/tui/tui.go:1259-1266`) has one field per question, by type. It
  calls the same reply API and shows the daemon's error on the `✗` line. Its only own rule:
  number keys pick only on a choice.
- The inbox detail block lists each waiting question with its ID, type, PR, and expiry.

### `internal/gate` and the kit

- A check `Request` (`v2.go:61-88`) gets `features: ["answers"]`. A gate reads answer
  comments only with this feature, so a new gate on an old daemon marks no answer read.
- `OpenItem` (`v2.go:119-130`) gets `pr_link`, `question_n`, and `expired` for a waiting
  or expired item in the check's `open` list.
- `Reply` (`v2.go:150-162`) gets optional `answers: [{item, text, by, comment}]`.
- `ProgressInfo` (`v2.go:100-109`) gets `kind`, `choices`, `suggest`, `n`, `expires`, and
  the unsent `answers` rows.
- The kit version goes up by one.

### `contrib/dev-cue`

- `statusComment` (`lib.ts:2319`) and `waitHelp` (`lib.ts:2248`) write the question
  comment of the UX by type, with a marker and the line "Do not paste a secret in an
  answer."
- The progress hook of a fix, ask, or revise item returns at once today
  (`build.gate.ts:493-494`). It now posts the question, receipt, and refusal comments on
  the PR in `item.data.number`. It opens no draft.
- `findAnswers` runs in the check of each job with a progress hook. It reads only PRs that
  hold a waiting question and whose `updated_at` changed. It shares the comment page of
  `findRequests` and the `REVISION_CALLS` budget (`lib.ts:595`). It runs also when
  revisions are off (`lib.ts:2136-2140`), with `CUE_DEV_TOKEN` (`lib.ts:3540`).
- `answerFrom`, factored out of the writer branch of `requestFrom` (`lib.ts:1350-1354`),
  is the one trust rule. The revision input uses it too, and logs each edited comment that
  it leaves out. A comment is an answer only when:
  - its first line matches `^answer\s+[qd]\d+\s*:`, in any case;
  - it carries no cue marker;
  - `isPerson` and `canWrite` say yes;
  - `updated_at` equals `created_at` (the rule of `lib.ts:953`);
  - it is newer than the question comment, and not in the cursor's read list.
- A comment that fails the author or edit check gets at most one **Not an answer** per
  author per PR per check. A bot gets no reply.
- The progress hook posts each `answers` row with `postOnce` and `upsertComment`. A queued
  answer's receipt says "The run resumes when a slot is free." A fact answered in cue
  shows "answered in cue" with no text, because the TUI is private.
- `issue_comment` goes into `ForwardEvents` (`internal/daemon/forward.go:27`); the events of
  `build.yaml:36`, `council-prd.yaml:37`, `council-ux.yaml:44`, and
  `council-engineering.yaml:38`; the testdata job sources; and `contrib/dev-cue/README.md:530`.
- `install.sh` (`contrib/dev-cue/install.sh:19-23`) copies nothing when the help of
  `cue report` lacks `--choice`.

### "Decisions for you" (slice 3)

- The council and spec-draft skills write `out/decisions.json`
  (`[{"question", "suggest"}]`). The ended hook reads it with a schema and renders `d1`,
  `d2` in the PR summary. A summary without the file renders as today.
- `answer d<n>: accept` marks the line "settled".
- Another answer is a revision request from a comment. `startRevision` takes only a review
  today (`lib.ts:1857`, `1872-1877`), so it gets a second source: `REVISE_ID_RE`
  (`lib.ts:1804`) accepts `revise@c<comment id>`; `answerFrom` is the trust check; the
  "used" marker is keyed by the comment ID (`lib.ts:1885`). The "revisions on",
  `max_revisions`, and `app_id` rules stay (`lib.ts:1884`).

## Data and state

| Change | Old state |
|---|---|
| items: `question_type`, `question_choices` (JSON), `question_suggest`, `question_n`, `answer_by`, `expired_at` | defaults `''` or 0; no type takes any text |
| new table `answer_results(item, comment, result, text, sent)` | empty |
| `pending_replies.answers` | read for old rows; new rows leave it empty |
| gate cursor `answers: {<pr>: {updated, read}}` | missing: read the PRs with a question |
| check `features`, reply `answers`, `OpenItem` and `ProgressInfo` fields | optional; old gates ignore them |
| report request `kind`, `choices`, `suggest` | an old shim sends none: no type |
| `cue reply --answer item:<id>=<text>`, `items.question` | unchanged |

The cursor lives in the store, so a restart reads the comments that came while the daemon
was down. Markers and `postOnce` keep comments idempotent.

**No PR yet.** A question fires the progress hook, which opens the draft PR of a build
item with no link (`lib.ts:3553-3561`). A fix, ask, or revise item has its PR already. When
the hook fails, the question waits in the inbox, and the hook retries on
`progress_next_at` (`store.go:197`). A job with no progress hook (spec-draft, board-review,
listen) stays inbox-only.

## Security

- **GitHub text resumes a live session** only as an answer that `CheckAnswer` accepted. A
  choice or action reaches the run as cue's sentence. A fact reaches it in `CUE_INPUT`,
  cleaned, without HTML comments, at most 2 KiB, fenced, with `answer_from`. Nothing
  reaches argv.
- **The gate cannot answer for a person.** The daemon checks the job, the status, and the
  type. The gate gets no client token.
- **A run cannot forge an answer**: the job load refusal above.
- **Run text goes to GitHub** through `safeText` (`lib.ts:2181`) and `cleanText`
  (`lib.ts:285`), in a code span that keeps `@mentions` and links inert.

Attack inputs for `internal/guard/attacks_test.go`: a run calls `cue reply` on its own run;
`gh pr comment --body "answer q1: done"` and `gh api repos/o/r/issues/1/comments` from a run
without the repo in `policy.repos`; a `needs-input` choice label with a newline or
`answer q2:`.

## Tests

- `store`: new columns on an old database and on a fixture database from the last release;
  `yes` for an untyped item; `CheckAnswer` per type and refusal, HTML comments, 2 KiB;
  the `q<n>` counter; expiry keeps the question; reopen and retry clear it; first answer
  wins.
- `daemon`: CLI, TUI, and gate answers all pass `CheckAnswer`; a gate answer for another
  job is refused; two answers while the slots are full resume the run once; a failed
  queued reply writes a row; expiry and a missing session go to `ready` with
  `attempts+1`; job load refuses a forging job and loads the same job without the repo.
- `harness`: `ReplyPrompt` holds no answer text. `shim`: a request with no `kind` gives no
  type.
- `cli`: the flags, an unknown flag, `q<n>`, and the doctor check. `tui` (`view_test.go`):
  the form per type and the `✗` line.
- `lib.test.ts`: an edited comment; a bot; a reader; a comment older than the question; a
  replayed ID; a cue marker; a forged fence; `done` for a choice; another PR's ID; 500
  non-writer comments (one refusal); no call without an `updated_at` change; no read
  without the feature; revisions off; no endless read after a receipt; the fix-item hook;
  the revision log line; `decisions.json` and the `d<n>` revise item.
- `test/e2e.sh`: one question of each type, answered with `cue reply`, one that does not
  fit. `test/upgrade-check.sh`: the new binary answers the old `ask1` with `item:`.
  `test/ci.sh`: `install.sh` with a fake old `cue` copies nothing.

## Rollout

- CI runs on Ubuntu; the code has no platform part. CI runs `upgrade-check.sh` with the new
  binary as the old one (`test/ci.sh:77`), so the person who tags runs it with
  `UPGRADE_FROM` set to the last release, and `test/ci.sh` on a Mac.
- **Upgrade order: the binary, then `install.sh`.** `install.sh` refuses the other order. A
  run that started before the upgrade keeps its old shim; its question has no type.
- **Webhook:** a forward entry with no `events` gets `issue_comment` with no step
  (`forward.go:90-91`). An entry that lists events, as the README example does, needs a
  line; `cue doctor` names it. Without it, answers arrive at the 30-minute sweep.
- Release notes: the flags, the upgrade order, the webhook line, that waiting questions
  keep the old rule, and that a revision leaves out an edited comment.
- Docs: `README.md`, `docs/design.md`, `contrib/dev-cue/README.md`, `SUMMARY.md`, and each
  skill that calls `needs-input`.

## Alternatives

- **Validate in the gate.** Rejected: two validators drift.
- **An answer starts a revision.** Rejected for questions: it loses the session. Kept for
  decisions, where no run waits.
- **A per-PR ID allocator, or a `question_state` column.** Rejected: the job and key
  counter and `expired_at` hold the same facts with less state.
- **The last comment read in the items table** (UX decision 12). Rejected: the gate cursor
  already holds per-PR read state, and the daemon stores it.
- **Parse "Decisions for you" from `summary.md`.** Rejected: free text breaks.
- **Warn on a job that can forge an answer.** Rejected: the guard denies by default, and no
  job loaded today is refused.

## Slices

1. **The question record and typed forms**: columns, `CheckAnswer`, `TakeAnswer`, the
   queue fix, `ReplyPrompt`, `writeInput`, the flags, `cue reply`, the TUI, the skills,
   `install.sh`, and the upgrade tests.
2. **The PR comment and the answer**: `features`, the gate fields, `answer_results`, the kit
   bump, `answerFrom`, `findAnswers`, the comments, the fix-item hook, `issue_comment`,
   the doctor check, and the job load refusal.
3. **"Decisions for you"**: `decisions.json`, the list, and the comment source of
   `startRevision`.

## Spikes

### 1. Does a new issue comment change the PR's `updated_at` in `/pulls`?

**Question.** The cursor skips a PR whose `updated_at` did not change. If a comment does
not change it, the cursor misses answers. The code cannot answer this.

**Status:** Answered. Run on 2026-11-10 outside cue, with `gh`, on this repository's open PR
#268. The script deletes its comment at the end.

**Script:**

```sh
#!/bin/sh
# Usage: REPO=owner/name PR=<number> sh run.sh
set -eu
before=$(gh api "repos/$REPO/pulls/$PR" --jq .updated_at)
echo "before: $before"
sleep 2
id=$(gh api "repos/$REPO/issues/$PR/comments" -f body="spike: updated_at check" --jq .id)
sleep 5
after=$(gh api "repos/$REPO/pulls/$PR" --jq .updated_at)
echo "after comment: $after"
listed=$(gh api "repos/$REPO/pulls?state=open&per_page=100" --jq ".[] | select(.number == $PR) | .updated_at")
echo "in list: $listed"
gh api -X PATCH "repos/$REPO/issues/comments/$id" -f body="spike: edited" --jq .updated_at
sleep 5
echo "after edit: $(gh api "repos/$REPO/pulls/$PR" --jq .updated_at)"
gh api -X DELETE "repos/$REPO/issues/comments/$id"
```

**Command:** `REPO=victorfrederiknielsen/cue PR=268 sh run.sh`

**Output:**

```
before: 2026-11-10T16:26:05Z
after comment: 2026-11-10T16:29:58Z
in list: 2026-11-10T16:29:58Z
2026-11-10T16:30:06Z
after edit: 2026-11-10T16:30:06Z
```

**Answer.** The design stands. A new issue comment moves the PR's `updated_at`, in
`/pulls/<n>` and in the `/pulls` list, and an edit of the comment moves it again. The
cursor that skips a PR whose `updated_at` did not change does not miss an answer or an
edited answer.

## Open questions

1. **Does slice 3 build the comment source of `startRevision`, or ship `accept` only?**
   The comment source adds a second revision ID form and marker. Suggestion: build it, as
   the UX asks; if the build finds it too large, ship `accept` first, and send other
   answers to a review.
2. **Does the daemon add the events of the loaded job files to each forward entry?** Then
   no user edits `config.yaml`. Suggestion: not in this change; `cue doctor` and the
   release notes give the line. The release engineer prefers the union.
3. **Does an answer need `app_id`?** Suggestion: no. Answers use `CUE_DEV_TOKEN`, which the
   progress hook needs already. Only decisions need revisions to be on.
