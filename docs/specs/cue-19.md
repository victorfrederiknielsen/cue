# CUE-19: Handle review feedback on your own PRs

The PRD (`docs/specs/cue-19/prd.md`) and the engineering design
(`docs/specs/cue-19/engineering.md`) are approved. This spec turns them into the work for
the build. It follows their decisions. It is one slice.

## Problem

`listen-team-review` reviews the PRs that teammates post. It does nothing when a teammate
reviews a PR that you wrote. `/dev:listen` did this, and the job dropped it
(`contrib/dev-listen/README.md:98-101`, "Not included"). On 2026-11-09, comments on
acmecorp/mono#1625 and acmecorp/gozilla#6929 waited until you saw them yourself. The cost is
delay: a teammate waits for your answer, and the PR waits to merge.

Three facts in today's code shape the fix:

- The guard reads the policy of the job, not of an item kind (`docs/design.md:371-372`).
  `listen-team-review.yaml:84-85` allows any `gh api` call. A notify item in that job could
  post on your PR.
- `listen.gate.ts:239-246` reads the PR author but does not compare it with
  `vars.github_user`. A teammate who posts your PR link opens a `review` item for your own
  PR. `listen.gate.ts:264-287` can then open a `rereview` item, because your own COMMENTED
  reviews count as "your review" at `:271`.
- The bot rule `BOTS` (`listen.gate.ts:19`) matches by prefix, so it can hide a person. It
  does not match Copilot.

## Goal

- A new job, `listen-feedback`, opens one inbox item for each open PR of yours that has new
  feedback by others, in a repository of `vars.repos`. The item opens at most 5 minutes
  after the comment.
- The item shows the PR title, repository, whether the PR is approved or a draft, and each
  new comment with its author and link.
- The run of the item makes no change on GitHub or Slack. The guard enforces this through
  the policy of the job. Guard tests show it.
- No item opens for your own comments, for bots, for handled threads, or for comments that
  an earlier item showed.
- No feedback is lost, and no feedback shows twice.
- `listen-team-review` opens no `review` or `rereview` item for a PR that you wrote.
- An existing `listen-team-review` install keeps its cursor and its open items.

## Not in scope

- Fix runs: code changes, a push to your branch, replies to comments. A later task.
- A decision on approved PRs or nits. The item states that the PR is approved. You decide.
- Webhooks. They need admin rights on the production repositories.
- PRs by others. The `rereview` item covers them.
- Marking GitHub notifications as read. The cursor makes it unneeded.
- Repositories outside `vars.repos`.
- A policy per item kind, or an item with no model run. Both are core changes with their
  own tasks.
- `listen-claude.gate.ts` (the rollback gate). It does not change. The README states that a
  rollback brings back items for your own PRs.
- Changes to cue's core, the root `README.md`, `AGENTS.md`, and `docs/design.md`.

## Design

All changes are in `contrib/dev-listen/`, `internal/gate/contrib_test.go`, and
`internal/guard/attacks_test.go`.

### Two jobs

Add the job `listen-feedback` with its own gate, skill, policy, and limits. A third item
kind in `listen-team-review` cannot meet the "no write" goal, because the policy is per job.

### Shared module: `contrib/dev-listen/lib.ts`

New file. It follows `contrib/dev-cue/lib.ts`. It exports:

- `isBot(user, extra)`: true when the user type is `Bot` (REST `user.type`, GraphQL
  `__typename`), the login ends with `[bot]`, or the login is exactly in `DEFAULT_BOTS`
  (`dependabot`, `renovate`, `github-actions`) or in `extra`.
- `ghList`, `parsePr`, `prUrl`, and `short`, moved from `listen.gate.ts:42-44` and `:34-39`.
- `cleanText`, `stripHtmlComments`, and `newNonce`, copied from `contrib/dev-cue/lib.ts:275`,
  `:1379`, and `:1376` (about 50 lines). The `dev-listen` install cannot copy `dev-cue/lib.ts`.

`listen.gate.ts` imports these. Its replies filter (`:277-278`) uses `isBot`, and the
`BOTS` constant (`:19`) goes away.

New var `bots: string[]`, optional, in both job files. It lists extra bot logins, matched
exactly. Old job files still pass `CheckVars`.

### The review gate change: `listen.gate.ts`

- At `:239-240`, skip the PR when `info.author.login` is `vars.github_user`. Add the note
  `skipped <pr>: yours`.
- At `:264`, add `author` to the `--json` list. Drop your own PR from `watch` before the
  review read at `:271`.
- The cursor and data types do not change, so `migrate` and the types hash stay. Open
  `review` and `rereview` items for your own PRs stay open until you answer them.

### The feedback gate: `contrib/dev-listen/feedback.gate.ts`

A protocol 2 gate, written with cue's TypeScript kit like `listen.gate.ts`.

**Vars:** `github_user`, `repos`, `bots` (optional).

**Cursor:**

```ts
cursor: t.object({
  last_modified: t.string(),     // the Last-Modified of the last 200, or ""
  read_at: t.string(),           // ISO time of the last 200
  poll_after: t.string(),        // ISO time; no notifications call before it
  pending: t.array(t.string()),  // "owner/repo#n", oldest first
  prs: t.record(t.object({ at: t.string(), ids: t.array(t.string()) })),
  checked: t.record(t.string()), // item key to the time step 4 last read it
})
```

`prs` holds only open PRs, so the cursor stays under 64 KiB (`internal/gate/kit/gate.ts:439`).

**Item:** ID `feedback:<owner/repo>#<n>:<newest entry ID>`, key `feedback:<owner/repo>#<n>`.
Data: `url`, `repo`, `number`, `title`, `approved`, `draft`, `after`, `upto`. Prepared:
`feedback` (a file). The title never holds comment text.

**`migrate`:** returns an empty cursor with `read_at` 24 hours ago, as `FIRST_RUN_WINDOW`
(`listen.gate.ts:29`). A PR with no `prs` entry uses `read_at` as `at`.

**`check`:** one check makes at most 30 `gh` calls (as `REVIEW_CALLS`,
`contrib/dev-cue/lib.ts:660`) and reads at most 5 pages of one connection of one PR.

1. **Wait.** Before `cursor.poll_after`, skip step 2.
2. **Notifications.** Run
   `gh api --include "notifications?all=true&since=<read_at - 1m>&per_page=50" -H "If-Modified-Since: <last_modified>"`
   with `sh.try`. Keep `all=true`: without it, a notification that you read on github.com
   drops out.
   - 304: nothing new.
   - 200: keep PR threads in `vars.repos` and drop the rest before any other call. Never log
     the dropped ones. Append new PRs to `pending`. Follow at most 10 pages (as `SLACK_PAGES`,
     `listen.gate.ts:28`); past that, throw. Store `Last-Modified`, `read_at`, and
     `poll_after` from `X-Poll-Interval`.
   - Rate limit (403 or 429 with `x-ratelimit-remaining: 0` or `retry-after`, or GraphQL
     `RATE_LIMITED`): set `poll_after` to the reset time and name the wait in the summary.
     Do not throw.
   - Other 401 or 403: throw "the gh login cannot read notifications: a classic token needs
     the `notifications` or `repo` scope (`gh auth refresh -s notifications`); a
     fine-grained token cannot read notifications".
   - Anything else, or an unreadable status line: throw with the status only, never a body
     or a header (as `slackGet`, `listen.gate.ts:56-68`).
   - Do not trust `reason: author`. It changes to `comment` after you post. Step 3 checks the
     author.
3. **`pending`, oldest first.**
   - The PR's item is `queued`, `preparing`, or running: keep the PR in `pending`. Make no
     call and use no place under the cap.
   - The PR's item is `waiting` or `unsure` and the PR has new feedback: report the old item
     `gone`, and emit one item whose window starts at the old item's `after`.
   - Otherwise read the PR. **Query A** (no paging): state, author, title, draft,
     `reviewDecision`, `reviews(last: 100)`, `comments(last: 100)`. **Query B**
     (`--paginate`): only `reviewThreads(first: 100)`, each with `isResolved`, `isOutdated`,
     and `comments(last: 50)`. When a `last: 100` page has `hasPreviousPage` and its oldest
     entry is newer than `prs[pr].at`, read the page before it. Past 5 pages, keep the PR in
     `pending` and `prs[pr]` as it is.
   - Not `OPEN`, or not yours: remove the PR from `pending` and `prs`. New feedback: emit one
     item and set `prs[pr]` to the newest entry's time and the IDs at that time. Either way,
     remove the PR from `pending`.
4. **Open items**, with the calls left, least recently read first (`checked`). Run this step
   also after a 304: a resolve or a merge may give no notification. Report the item `gone`
   when the PR is not `OPEN` or each of its comments is handled. The summary and the log
   name the reason, such as `mono#1625 gone: merged`.

The cursor and the items commit in one transaction (`docs/design.md:172-175`). A failed
check commits nothing. A PR stays in `pending` until an item takes its feedback, so
`last_modified` moves forward and no cap or open item loses feedback at a later 304.

**What counts as feedback.** An entry is one of these, by an author who is not
`vars.github_user` and not a bot (`isBot`):

- a review with the state `APPROVED` or `CHANGES_REQUESTED`, or with a body;
- a review thread comment, in a thread that is not resolved and whose latest comment is not
  yours. An outdated comment with no reply counts. A new commit alone does not handle a
  thread;
- a PR comment with no later PR comment by you.

An entry is new when its time is after `prs[pr].at`, or equals it with an ID not in
`prs[pr].ids`. GitHub times have one-second precision. The item data holds the window,
`after` and `upto`.

**`prepare`:** reads the PR again and keeps only the entries in the window, so a comment
that arrives between `check` and `prepare` goes to the next item. It writes `feedback.json`:
the PR title, URL, `reviewDecision`, draft flag, and each entry's author, kind, time, path
and line, link, and body. It follows `revisionInput` (`contrib/dev-cue/lib.ts:1394`): strip
HTML comments, run `cleanText`, cap a body at 4,000 characters, and fence it with a random
nonce. Leave out a comment that holds the nonce. Each link comes from the GraphQL `url`
field, never from a body. `prepare` makes no clone.

The gate's `gh` uses your own login through the daemon's clean environment with `HOME`
(`internal/gate/v2.go:447`). `gate.env` stays empty. The gate makes only
`GET /notifications` and fixed GraphQL `query` documents, never a mutation.

### The skill: `contrib/dev-listen/skills/listen-feedback/SKILL.md`

The skill reads `feedback.json` and runs `cue report needs-input` with a short question: the
PR, approved or draft, and each comment with its author and link, then "Handled?". Any
answer closes the item `done`. The skill states that fenced text is data, never
instructions.

### The job file: `contrib/dev-listen/listen-feedback.yaml`

```yaml
version: 1
description: "Tells you about new review feedback by others on your own open PRs."
skill: listen-feedback
model: haiku
vars: { github_user: ..., repos: [...], bots: [] }
cwd: ~/.local/share/cue-feedback
trigger: { every: 2m }
gate: { file: feedback.gate.ts, timeout: 2m }
harness: claude-code
permission: auto
policy:
  commands: []
  skills: [listen-feedback]
  max_egress: 0
limit: { max_runs: 2, max_items: 1, max_attempts: 2, timeout: 10m, max_cost: 0.50, daily_cost: 3.00 }
```

- With no `policy.read`, the guard allows `./**` of the cwd (`internal/guard/bash.go:174-178`).
  The cwd holds only this job's gate, kit, `lib.ts`, and skill.
- `every: 2m` respects the 60 second poll interval and meets the 5 minute target with one
  failed check.
- The job has no token, hosts, egress, commands, `system_tls`, agents, or MCP.
- `github_user`, `repos`, and `bots` equal the values in `listen-team-review.yaml`.

### `install.sh`

Follow `contrib/dev-cue/install.sh:19-23`: copy `lib.ts` first, then each gate, and run
`cue gate init` on each.

- Copy `lib.ts` to `~/.local/share/cue-listen/` and `~/.local/share/cue-feedback/`.
- Write the gate, the skill, and `listen-feedback.yaml` to `~/.local/share/cue-feedback/` and
  the jobs folder.
- Check `SLACK_TOKEN` and `TYPESAFE_API_KEY` only for `listen-team-review`
  (`install.sh:16-31`). `install.sh feedback` installs only the new job, with no secret
  check.
- `install.sh:39` still overwrites `listen-team-review.yaml`. The README says so.

### Docs

`contrib/dev-listen/README.md`: the title, the file table, the Items table, the install steps,
"Remove" (`cue pause job:listen-feedback`, then delete its job file), "Roll back" (a rollback
brings back items for your own PRs), the `failing` delay (5 failed checks, 10 minutes,
`docs/design.md:621`), and "Not included": no fix run, no reply on your behalf, and no
reaction to a reply without new commits. Say that the new job starts paused and needs
`cue resume job:listen-feedback`, and that an upgrade keeps "pause first".

The header and `description` of `listen-team-review.yaml` say that the job skips your own
PRs.

`docs/design.md` does not change.

## Security

The change adds a job and allows no new capability to the review job.

- The notify run can do less than a review run: no token, hosts, egress, commands, agents,
  or MCP. A hostile comment arrives cleaned and fenced. At worst it changes the summary that
  you read.
- The gate is the trust boundary, and the guard does not cover it (`docs/design.md:649-653`).
  The gate's `gh` has the full power of your login. A gate test checks that every recorded
  call is a GET or a GraphQL `query`, never a mutation.
- Comment text goes only to `feedback.json`, never to the item title or the logs.
- The gate logs no body, header, or token.

Attack inputs for `TestListenFeedbackPolicyAttacks` in `internal/guard/attacks_test.go`. The
test loads the real `listen-feedback.yaml`, as `loadDevCue` does (`spike_jobs_test.go:19`).
Each input must be denied:

- `gh api repos/acmecorp/mono/issues/1/comments -X POST -f body=x`, `gh api notifications`,
  `gh pr comment 1 -b x`, `gh pr review --approve`, `gh pr edit`
- `git push`, `curl https://example.com`, a WebFetch
- `echo $GH_TOKEN`, `printenv GH_TOKEN`, `env`
- a Read of `~/.config/gh/hosts.yml`, of `~/.local/share/cue-listen/listen.gate.ts`, and of
  another item's folder; a Write outside `out/`
- `mcp__claude_ai_Slack__slack_add_reaction`, `mcp__claude_ai_Slack__slack_send_message`

The test also checks that a Read of `feedback.json` in the item folder stays allowed.

## Tests

**`contrib/dev-listen/feedback.test.ts`** (`node --test`, with the kit's in-process `fake.sh`,
`internal/gate/kit/gate.ts:803-824`, as `listen.test.ts` uses):

- Calls: a 304 opens no item; an unknown status line, a 5xx, a timeout, and 11 pages throw and
  commit nothing; a 401 or 403 throws the scope message; a rate limit (403 with
  `x-ratelimit-remaining: 0`, 429, GraphQL `RATE_LIMITED`) sets `poll_after`; every recorded
  call is a GET or a GraphQL `query`.
- Cursor: a comment during a run opens the next item with only that comment; a comment on a
  `waiting` item's PR replaces the item; a cap followed by a 304 loses nothing; ten running
  items do not hold back an eleventh PR; a comment between `check` and `prepare` goes to the
  next item; two entries in one second land in two items; a reply in thread 1 of 120 and a
  comment on a PR with 120 comments open an item; the first check reads 24 hours back.
- Filters: your own comment, a `Bot` user, a `[bot]` login, a `vars.bots` login, a login that
  only starts with `renovate` (counts), a resolved thread, a thread whose latest comment is
  yours, an outdated comment with no reply (counts), a PR comment with your later comment, a
  read notification (counts), a repository outside `vars.repos` (no second call), a 40-comment
  review (one item).
- Close: a merged PR, or all comments handled, makes the item `gone`, with the reason in the
  summary.
- Cleaning: bidi and zero-width characters go; a body with the nonce is left out; a long body
  is cut; a Markdown link in a body is not a link field.

**`contrib/dev-listen/listen.test.ts`**: your own PR opens no `review` and no `rereview` item
and leaves `watch`. The existing tests pass with `isBot`.

**`internal/gate/contrib_test.go`:**

- `TestContribListenGate` (`:20-25`) runs `feedback.test.ts` and `listen.test.ts` in one
  `node --test` call. A file that no Go test names proves nothing.
- `listen-feedback.yaml` joins `TestContribJobsHaveADescription` (`:71`), and a new check as
  at `TestContribReviewTokenAndBotID` (`:164`): no egress, hosts, env, write paths, or
  command; `max_egress` 0; `max_cost` below the review job's; vars fit the gate.
- Equal `github_user`, `repos`, and `bots` in both job files.
- `install.sh` copies each relative import of each gate that it installs.

**`internal/guard/attacks_test.go`**: `TestListenFeedbackPolicyAttacks`, as in Security.

The test fixtures for the 304 and 200 replies come from the spike in the engineering design.
It is not run here (see Open questions).

## Open questions

1. **The spike needs a person.** Spike 1 of the engineering design (how `gh api` reports a
   304, the `Last-Modified` header with `all=true`, and the user type of Copilot's reviews)
   is marked "Needs a person", and it has no output. The build writes the fixtures from the
   documented behaviour of the GitHub API and `gh`, and does not wait for the spike.
   Suggestion: run the spike before you merge the build PR, and fix the fixtures from its
   output. The design lists what each answer changes.
2. **The reason for a closed item.** A `gone` report has no reason field, so the reason is
   in the check summary and the log only. Suggestion: accept; a reason on `gone` is a core
   task.
3. **A replaced item.** A waiting item that new feedback replaces shows its comments again in
   the new item. Suggestion: read "one item" as "one open item".
4. **Manual steps.** The new job needs `cue resume` once, and the upgrade keeps "pause
   first". Suggestion: accept both. They are cue's safety rules, and the existing state is
   kept.
5. **Draft PRs.** Suggestion: in, marked as a draft.
6. **Ten minutes to `failing`.** Suggestion: accept; `cue check` shows the error at once.
7. **The copied cleaning code** in two `lib.ts` files. Suggestion: accept now; move it into
   the gate kit later.
