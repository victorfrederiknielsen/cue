---
id: CUE-19
title: 'Handle review feedback on your own PRs'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

`listen-team-review` reviews the PRs that teammates post. It does nothing when a teammate
reviews one of your own PRs. `/dev:listen` did this, and the job dropped it
(`contrib/dev-listen/README.md`, "Not included"). On 2026-11-09, a teammate's comments on
acmecorp/mono#1625 and acmecorp/gozilla#6929 waited until you saw them yourself.

Add a job, or a third item kind in `listen.gate.ts`, for feedback on your own PRs:

- **Source: GitHub notifications, with your own `gh` token.** One call,
  `GET /notifications`, lists each PR of yours that changed, in every repository
  (`reason: author`). It needs no GitHub App and no webhook on a production repository.
  Checked on 2026-11-09: both PRs above show with `reason: author`.
- **Polling.** GitHub asks for at most one call every 60 seconds (`X-Poll-Interval: 60`).
  A call with `If-Modified-Since` gets `304` when nothing changed, and that call does not
  count against the rate limit.
- **Item.** One item per PR and new feedback: the review comments, reviews, and PR
  comments by others since the last item, without bots and without your own comments. The
  key is the PR, so a new comment during a run waits for the next item.
- **Scope.** Open PRs that you wrote, in the repositories that `vars.repos` names.
  Marking the notification as read is not needed: the cursor holds the last comment time
  of each PR.

## Open questions

- **Notify or fix.** A notify item only lists the comments, so it needs no new permission. A
  fix run, as `/dev:listen` did, changes code, pushes to your branch, and replies to each
  comment. That needs git push and comment replies in the policy, and guard tests for them.
- **Approved PRs.** A nit on an approved PR may need no change. Whether the run decides,
  or always asks you.
- **One job or two.** A new item kind in `listen-team-review`, or a separate job with its
  own gate, limits, and policy.
- **Webhooks later.** A repository webhook needs admin rights on the production
  repositories, so this task does not use one.
