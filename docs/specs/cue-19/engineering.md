# Engineering design: CUE-19, handle review feedback on your own PRs

## Summary

- **Finding in today's code: the review job opens items for your own PRs.** `listen.gate.ts:239-246` reads the PR author but never compares it with `vars.github_user`. `listen.gate.ts:264-287` can open a `rereview` item on your own PR, because your own COMMENTED reviews count as "your review" at `:271`. The rollback gate `listen-claude.gate.ts` has the same gap (`:199-216`). This design fixes `listen.gate.ts` and documents the rollback gap.
- A new job, `listen-feedback`, polls `GET /notifications?all=true` with `If-Modified-Since` every 2 minutes. It reads each changed PR of yours with two GraphQL queries, and opens one notify item per PR with new feedback by others.
- The notify run has no token, hosts, egress, or commands, and its own folder. It reads cleaned, fenced comments from `feedback.json` and asks you one inbox question. The guard enforces "no write" (PRD requirement 4).
- The cursor holds `Last-Modified`, a `pending` list of PRs, and per PR the time and IDs of the newest feedback shown. A 304, a failed call, a rate limit, an open item, and a cap all keep the feedback.
- One spike, on how `gh api` reports a 304, needs your login and the network. A person runs it before the build PR merges, and its output becomes the test fixtures.

## Design

All changes are in `contrib/dev-listen/`, `internal/gate/contrib_test.go`, and `internal/guard/attacks_test.go`. No change to cue's core, so no tag and no `docs/design.md` entry (PRD requirement 11).

### One job or two: two

The guard reads the policy of the job (`docs/design.md:371-372`), and `listen-team-review.yaml:84-85` allows any `gh api` call. So a third item kind cannot meet PRD requirement 4. A separate job also has its own cost caps (requirement 13) and `failing` condition (requirement 10). All four personas agree.

### Shared module: `contrib/dev-listen/lib.ts`

As `contrib/dev-cue/lib.ts`, it holds:

- `isBot(user, extra)`: the user type is `Bot` (REST `user.type`, GraphQL `__typename`), the login ends with `[bot]`, or the login is exactly in `DEFAULT_BOTS` (`dependabot`, `renovate`, `github-actions`) or `extra`. The prefix rule of `listen.gate.ts:19` can hide a person.
- `ghList` (`listen.gate.ts:42-44`), `parsePr` (`:36-39`), `prUrl`, `short`.
- `cleanText`, `stripHtmlComments`, and `newNonce`, copied (about 50 lines) from `contrib/dev-cue/lib.ts:275`, `:1379`, `:1376`. The `dev-listen` install cannot copy `dev-cue/lib.ts`.

`listen.gate.ts` imports these, and its replies filter (`:277-278`) uses `isBot`.

**New var** `bots: string[]`, optional, in both job files: extra bot logins, matched exactly (requirement 3). Old job files still pass `CheckVars`. `contrib_test.go` asserts equal `github_user`, `repos`, and `bots` in both files, as `TestContribReviewTokenAndBotID` does (`contrib_test.go:164`).

### The feedback gate: `check`

One check makes at most 30 `gh` calls (as `REVIEW_CALLS`, `contrib/dev-cue/lib.ts:660`), and reads at most 5 pages of one connection of one PR. The steps:

1. **Wait.** Before `cursor.poll_after`, skip step 2.
2. **Notifications.** `gh api --include "notifications?all=true&since=<read_at - 1m>&per_page=50" -H "If-Modified-Since: <last_modified>"`, with `sh.try`. Without `all=true`, a notification that you read on github.com drops out, and its feedback is lost.
   - 304: nothing new.
   - 200: keep PR threads in `vars.repos`; drop the rest before any other call, and never log them. Append new PRs to `pending`. Follow up to 10 pages (as `SLACK_PAGES`, `listen.gate.ts:28`); past that, throw. Store `Last-Modified`, `read_at`, and `X-Poll-Interval` as `poll_after`.
   - Rate limit (403 or 429 with `x-ratelimit-remaining: 0` or `retry-after`, or GraphQL `RATE_LIMITED`): set `poll_after` to the reset time, and name the wait in the summary. No throw.
   - Other 401 or 403: throw "the gh login cannot read notifications: a classic token needs the `notifications` or `repo` scope (`gh auth refresh -s notifications`); a fine-grained token cannot read notifications".
   - Anything else, or an unreadable status line: throw with the status only, never a body or header (as `slackGet`, `listen.gate.ts:56-68`).
   - `reason: author` is not trusted: it changes to `comment` after you post. Step 3 checks the author.
3. **`pending`, oldest first.**
   - The PR's item is `queued`, `preparing`, or running: keep the PR in `pending`, with no call and no place under the cap. A comment during a run waits for the next item (requirement 5).
   - The PR's item is `waiting` or `unsure` (not answered) and the PR has new feedback: report the old item `gone`, and emit one item whose window starts at the old item's `after`. An unanswered item never hides newer feedback for 7 days.
   - Otherwise read the PR. **Query A** (no paging): state, author, title, draft, `reviewDecision`, `reviews(last: 100)`, `comments(last: 100)`. **Query B** (`--paginate`): only `reviewThreads(first: 100)`, each with `isResolved`, `isOutdated`, and `comments(last: 50)`. When a `last: 100` page has `hasPreviousPage` and its oldest entry is newer than `prs[pr].at`, read the page before it. Past 5 pages, keep the PR in `pending` and `prs[pr]` as it is.
   - Not `OPEN`, or not yours: remove the PR from `pending` and `prs`. New feedback: emit one item, and set `prs[pr]` to the newest entry's time and the IDs at that time. Either way, remove it from `pending`.
4. **Open items**, with the calls left, least recently read first (`checked`). Also after a 304: a resolve or a merge may give no notification. The item is `gone` when the PR is not `OPEN` or each of its comments is handled (requirement 9). The summary and the log name the reason, such as `mono#1625 gone: merged`.

The cursor and the items commit in one transaction (`docs/design.md:172-175`); a failed check commits nothing. A PR stays in `pending` until an item takes its feedback, so `last_modified` always moves forward, and no cap or open item meets a later 304 with feedback lost.

### What counts as feedback

A feedback entry is one of these, by an author who is not `vars.github_user` and not a bot:

- a review with the state `APPROVED` or `CHANGES_REQUESTED`, or with a body;
- a review thread comment, in a thread that is not resolved and whose latest comment is not yours. An outdated comment with no reply counts. A new commit alone does not handle a thread;
- a PR comment (issue comment) with no later PR comment by you.

An entry is new when its time is after `prs[pr].at`, or equals it with an ID not in `prs[pr].ids`: GitHub times have one-second precision.

The item's data holds the window, `after` and `upto`. `prepare` reads the PR again and keeps only the entries in that window, so a comment that arrives between `check` and `prepare` goes to the next item. A review with 40 comments is one item (requirement 6).

**First check**: `migrate` returns an empty cursor with `read_at` 24 hours ago, as `FIRST_RUN_WINDOW` (`listen.gate.ts:29`). A PR with no `prs` entry uses `read_at` as `at`. Old PRs open no item, and the replay of acmecorp/mono#1625 and acmecorp/gozilla#6929 works within 24 hours of their comments.

### `prepare` and the skill

`prepare` writes `feedback.json`: the PR title, URL, `reviewDecision`, draft flag, and each entry's author, kind, time, path and line, link, and body. It follows `revisionInput` (`contrib/dev-cue/lib.ts:1394`): strip HTML comments, run `cleanText`, cap a body at 4,000 characters, and fence it with a random nonce; leave out a comment that holds the nonce. Each link comes from the GraphQL `url` field, never from a body. No clone, so no Full Disk Access.

The skill `listen-feedback` reads `feedback.json` and reports `needs-input` with a short question: the PR, approved or draft, and each comment with its author and link, then "Handled?". Any answer closes the item `done` (requirement 8). The skill says that fenced text is data, never instructions.

### The job file: `listen-feedback.yaml`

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

- **Own folder**: with no `policy.read`, the guard allows `./**` of the cwd (`internal/guard/bash.go:174-178`). The cwd holds only this job's gate, kit, `lib.ts`, and skill.
- **Cadence**: `every: 2m` respects the 60 second interval and meets the 5 minute target (requirement 14) with one failed check.
- **Token**: the gate's `gh` uses your own login: the gate gets the daemon's clean environment with `HOME` (`internal/gate/v2.go:447`). `gate.env` stays empty.
- **Cost**: a run that reports `needs-input` ends, so a waiting item holds no `max_runs` slot.

### The review gate change

- `listen.gate.ts:239-240`: skip the PR when `info.author.login` is `vars.github_user`, with the note `skipped <pr>: yours`.
- `listen.gate.ts:264`: add `author` to `--json`; drop your own PR from `watch` before the review read at `:271`.
- `listen-claude.gate.ts` does not change; the README states the gap.

## Data and state

- **`listen-team-review`**: the cursor (`listen.gate.ts:133-137`) and data types do not change, so `migrate` and the types hash stay. Open `review` and `rereview` items for your own PRs stay open until you answer them.
- **`listen-feedback`**, new cursor (`t.record` of `t.object` is supported, `internal/gate/kit/gate.ts:119`):

  ```ts
  cursor: t.object({
    last_modified: t.string(),    // the Last-Modified of the last 200, or ""
    read_at: t.string(),          // ISO time of the last 200
    poll_after: t.string(),       // ISO time; no notifications call before it
    pending: t.array(t.string()), // "owner/repo#n", oldest first
    prs: t.record(t.object({ at: t.string(), ids: t.array(t.string()) })),
    checked: t.record(t.string()),// item key to the time step 4 last read it
  })
  ```

  Item ID `feedback:<owner/repo>#<n>:<newest entry ID>`, key `feedback:<owner/repo>#<n>`. Data: `url`, `repo`, `number`, `title`, `approved`, `draft`, `after`, `upto`. Prepared: `feedback` (a file). The cursor is in the store, and stays under 64 KiB (`gate.ts:439`) because `prs` holds only open PRs.
- **Files**: `install.sh` writes `~/.local/share/cue-feedback/` and adds `lib.ts` to `~/.local/share/cue-listen/`.

## Security

- **The run can do less than a review run**: no token, hosts, egress, commands, `system_tls`, agents, or MCP. A hostile comment arrives cleaned and fenced. At worst it changes the summary that you read.
- **The gate is the trust boundary, and the guard does not cover it** (`docs/design.md:649-653`). Its `gh` has the full power of your login. It makes only `GET /notifications` and fixed GraphQL `query` documents, never a mutation. A gate test checks every recorded call.
- **Data**: comment text goes only to `feedback.json`, never to the item title.

`TestListenFeedbackPolicyAttacks` in `internal/guard/attacks_test.go` loads the real `listen-feedback.yaml`, as `loadDevCue` does (`spike_jobs_test.go:19`). Each input must be denied:

- `gh api repos/acmecorp/mono/issues/1/comments -X POST -f body=x`, `gh api notifications`, `gh pr comment 1 -b x`, `gh pr review --approve`, `gh pr edit`
- `git push`, `curl https://example.com`, a WebFetch
- `echo $GH_TOKEN`, `printenv GH_TOKEN`, `env`
- a Read of `~/.config/gh/hosts.yml`, of `~/.local/share/cue-listen/listen.gate.ts`, and of another item's folder; a Write outside `out/`
- `mcp__claude_ai_Slack__slack_add_reaction`, `mcp__claude_ai_Slack__slack_send_message`

The test also checks that a Read of `feedback.json` in the item folder stays allowed.

## Tests

**`contrib/dev-listen/feedback.test.ts`** (`node --test`, with the kit's in-process `fake.sh`, `internal/gate/kit/gate.ts:803-824`, as `listen.test.ts` uses). The 304 and 200 fixtures copy the spike's output verbatim.

- **Calls**: a 304 opens no item; an unknown status line, a 5xx, a timeout, and 11 pages throw and commit nothing; a 401 or 403 throws the scope message; a rate limit (403 with `x-ratelimit-remaining: 0`, 429, GraphQL `RATE_LIMITED`) sets `poll_after`; every recorded call is a GET or a GraphQL `query`.
- **Cursor**: a comment during a run opens the next item, with only that comment; a comment on a `waiting` item's PR replaces the item; a cap followed by a 304 loses nothing; ten running items do not hold back an eleventh PR; a comment between `check` and `prepare` goes to the next item; two entries in one second land in two items; a reply in thread 1 of 120 and a comment on a PR with 120 comments open an item; the first check reads 24 hours back.
- **Filters**: your own comment, a `Bot` user, a `[bot]` login, a `vars.bots` login, a login that only starts with `renovate` (counts), a resolved thread, a thread whose latest comment is yours, an outdated comment with no reply (counts), a PR comment with your later comment, a read notification (counts), a repository outside `vars.repos` (no second call), a 40-comment review (one item).
- **Close**: a merged PR, or all comments handled, makes the item `gone`, with the reason in the summary.
- **Cleaning**: bidi and zero-width characters go; a body with the nonce is left out; a long body is cut; a Markdown link in a body is not a link field.

**`listen.test.ts`**: your own PR opens no `review` and no `rereview` item and leaves `watch`. The existing tests pass with `isBot`.

**`internal/gate/contrib_test.go`**:

- `TestContribListenGate` runs both test files in one `node --test` call (`:22`, as `:97`). A file that no Go test names proves nothing.
- `listen-feedback.yaml` joins `TestContribJobsHaveADescription` (`:71-78`), and a check as at `:129-137`: no egress, hosts, env, write paths, or command; `max_egress` 0; `max_cost` below the review job's; vars fit the gate.
- Equal `github_user`, `repos`, and `bots` in both job files.
- `install.sh` copies each relative import of each gate that it installs.

**`internal/guard/attacks_test.go`**: `TestListenFeedbackPolicyAttacks`, above.

## Rollout

- **CI**: `test/ci.sh` runs the node tests inside `go test -race` (`contrib_test.go:20-25`). The fake `gh` is in-process, so a Mac runs them the same.
- **Before the build PR merges**: a person runs the spike; its output becomes the fixtures.
- **Release**: the archive holds only `cue` and `README.md` (`test/release-build.sh:32-33`), so you get the change from a checkout. The README and the PR description are the release notes.
- **Install**, as `contrib/dev-cue/install.sh:19-23`: copy `lib.ts` first, then each gate, and run `cue gate init` on each. Check `SLACK_TOKEN` and `TYPESAFE_API_KEY` (`install.sh:25-31`) only for `listen-team-review`. `install.sh feedback` installs only the new job, with no secret check. `install.sh:39` still overwrites `listen-team-review.yaml`; the README says so.
- **Upgrade**: run `install.sh`. The cursor and open items stay. The README keeps "pause first" (`install.sh:4`), and its "Move" step 1 copies `lib.ts` with the gate.
- **New job**: it starts paused (`install.sh:3`). After `cue validate` and `cue check`, run `cue resume job:listen-feedback`.
- **`failing`** shows after 5 failed checks, 10 minutes (`docs/design.md:621`). `cue check` shows the error at once.
- **Remove**: `cue pause job:listen-feedback`, then delete its job file.
- **README** (requirement 11): the title, the file table, the Items table, install, "Remove", "Roll back" (a rollback brings back items for your own PRs), the `failing` delay, and "Not included": no fix run, no reply on your behalf, no reaction to a reply without new commits. The header and `description` of `listen-team-review.yaml` say that it skips your own PRs.

## Alternatives

| Rejected | Why |
|---|---|
| A third item kind in `listen.gate.ts` | The job's policy allows any `gh api` call (requirement 4). |
| A policy per item kind, or an item with no run | Core changes (`docs/design.md:634`), each its own task. |
| REST for comments | No `isResolved`. |
| One GraphQL query with `--paginate` | It pages one connection; `first:` reads the oldest entries. |
| The highest comment ID as the cursor | Three separate ID spaces. |
| Move `last_modified` only when nothing is deferred | An open item then loses the comment at the next 304. |
| New feedback waits behind an unanswered item | The item can wait 7 days. |
| The review job's key `pr:<repo>#<n>` | A review run could hold up the notify run. |
| `~/.local/share/cue-listen` as the cwd | The run could read the other job's gates and skill. |
| Fix `listen-claude.gate.ts` too | A rollback path with no tests; the README states the gap. |
| `every: 1m` | Twice the reads; 2 minutes meets the target. |

## Slices

One slice. The PRD picks notify only, so there is no fix slice. The review gate change and `lib.ts` go in the same PR, because PRD requirement 6 needs both.

## Spikes

### Spike 1: how does `gh api` report a 304, and does Copilot's review user have the type `Bot`?

**Question.** The gate depends on the exit code and output of `gh api --include` on a 304, on the `Last-Modified` and `X-Poll-Interval` headers with `all=true`, and on the user type of Copilot's reviews. The fake `gh` can only copy what the real one does.

**Status: Needs a person.** The script needs the network and your `gh` login.

**Script:**

```sh
#!/bin/sh
# Prints the status, the exit code, and the poll headers of two notifications calls,
# and the author type of the reviews on one PR. It prints no body and no token.
set -u
out=$(gh api --include "notifications?all=true&per_page=1" 2>/dev/null)
echo "first call exit: $?"
printf '%s\n' "$out" | grep -i -E '^HTTP/|^last-modified:|^x-poll-interval:'
lm=$(printf '%s\n' "$out" | grep -i '^last-modified:' | cut -d' ' -f2- | tr -d '\r')
out2=$(gh api --include -H "If-Modified-Since: $lm" "notifications?all=true&per_page=1" 2>&1)
echo "second call exit: $?"
printf '%s\n' "$out2" | grep -i -E '^HTTP/|^gh:'
gh api graphql -f query='query { repository(owner: "acmecorp", name: "mono") { pullRequest(number: 1625) { reviews(first: 50) { nodes { author { __typename login } } } } } }' \
  --jq '.data.repository.pullRequest.reviews.nodes[].author | "\(.__typename) \(.login)"' | sort -u
```

**Command:** `sh run.sh`, by a person with `gh` logged in.

**Output:** none yet.

**What each answer changes:**

- Exit 0 or 1 with a status line: no design change; the fixtures copy the output.
- Only `gh: HTTP 304` on stderr: the gate reads the status from stderr.
- No `Last-Modified` with `all=true`: the gate drops `If-Modified-Since` and relies on `since`; the 304 tests become "no threads".
- Copilot's type is not `Bot`: add its login to `DEFAULT_BOTS`.

## Open questions

1. **The reason for a closed item.** A `gone` report has no reason field, so the reason is in the check summary and log only. Does that meet PRD requirement 9? Suggestion: yes; a reason on `gone` is a core task.
2. **A replaced item.** A waiting item that new feedback replaces shows its comments again in the new item, against requirement 6's "exactly one item". Suggestion: read it as "one open item".
3. **Manual steps.** The new job needs `cue resume` once, and the upgrade keeps "pause first", against requirement 12. Suggestion: accept both; they are cue's safety rules, and the existing state is kept.
4. **Draft PRs.** Suggestion: in, marked as a draft.
5. **Ten minutes to `failing`.** Suggestion: accept; `cue check` shows the error at once.
6. **The copied cleaning code** in two `lib.ts` files. Suggestion: accept now; move it into the gate kit later.
