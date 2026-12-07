# PRD: CUE-19, handle review feedback on your own PRs

## Problem

`listen-team-review` reviews the PRs that teammates post. It does nothing when a teammate
reviews a PR that you wrote. `/dev:listen` handled this, and the job dropped it
(`contrib/dev-listen/README.md:98-101`, "Not included"). On 2026-11-09, comments on
acmecorp/mono#1625 and acmecorp/gozilla#6929 waited until you saw them yourself. GitHub
notified you of both, and you still missed them. The cost is delay: a teammate waits for
your answer, and the PR waits to merge.

Findings that the task did not state:

- **The review job's policy allows a post, and a policy is per job.** `listen-team-review`
  grants `gh api` with `GH_TOKEN`, with no limit on the method or the path
  (`contrib/dev-listen/listen-team-review.yaml:84-85`). The guard reads the policy of the
  job, not of an item kind (`docs/design.md:371-372`). So a notify item in this job could
  post a reply on your PR. "Needs no new permission" is true, but "cannot post" is not.
- **Your own PR can already get a review item.** The gate skips Slack posts by you
  (`listen.gate.ts:192`), not posts by others about your PR. It reads the PR author but
  does not compare it with `vars.github_user` (`listen.gate.ts:239-246`). A teammate who
  posts your PR link opens a `review` item for your own PR, and later a `rereview` item can
  follow (`listen.gate.ts:271-287`).
- **An item costs a model run.** A protocol 2 item cannot reach `done` without a run
  (`docs/design.md:634`). So a notify item still starts a model run, with its cost.
- **The bot rule misses review bots that post as users.** `BOTS`
  (`listen.gate.ts:19`) matches `[bot]`, `dependabot`, `renovate`, and `github-actions`.
  Copilot's login matches none of these.

## Users

- **PR author**: the one cue user (`README.md:41-43`), who writes PRs in the repositories
  that `vars.repos` names. Needs to know soon when a person gives feedback that waits for
  them, without noise, and without a run that acts for them.
- **Reviewer teammate**: gives the feedback. Needs an answer without a reminder through
  Slack.
- **Maintainer of `contrib/dev-listen`**: keeps the jobs working. Needs one definition of
  feedback, one bot rule, one repository list, and docs that match the jobs.

## Vision

cue gives you one inbox for the work that waits for you (`README.md:38-39`). Feedback on
your own PR is work that waits for you, so it belongs in that inbox. This task brings
feedback in, and changes nothing on GitHub. A later task can let a run fix the feedback,
when the notify item has proven useful and quiet.

## Decisions

- **Notify now, fix later.** This task ships a notify item only. All three personas agree.
  The cost in the evidence is delay, and a notify item removes it. A fix run needs git
  push, replies, a higher `max_egress`, and guard tests. That is a new level of trust that
  should wait until the notify item works.
- **Notify items run under their own policy, with no write.** cue has one policy per job,
  and the review job's policy allows a post. So the notify item runs in a separate job, or
  cue gets a policy per item kind, which is a core change with its own task. The council
  suggests a separate job. The engineering stage confirms it.
- **Your own PRs get only notify items.** The review job stops opening `review` and
  `rereview` items for PRs that you wrote.

## Requirements

Each requirement traces to a user: A is the PR author, T is the reviewer teammate, M is
the maintainer.

1. **Must (A, T).** A review, a review comment, or a PR comment by another person, on an
   open PR that you wrote in a repository of `vars.repos`, opens an item in the cue inbox.
2. **Must (A).** The item shows the PR title and repository, whether the PR is approved,
   and each new comment with its author and link. You can decide what to do without opening
   GitHub first.
3. **Must (A).** No item opens for:
   - your own comments;
   - comments by bots. One bot rule serves both jobs (M). It also matches review bots that
     post as users, such as Copilot. You add a login to the rule in the job file, with no
     code change;
   - a handled thread: your reply is its latest comment, or the thread is resolved. A new
     commit alone does not handle a thread. An outdated comment with no reply still counts;
   - comments that an earlier item already showed.
4. **Must (A).** A notify item makes no change on GitHub or Slack: no push, no comment, no
   review, no reaction. The guard enforces this through the policy of the item's run. Text
   in the skill alone does not meet this requirement.
5. **Must (A, T).** No feedback is lost. A comment that arrives while an item for the same
   PR is open goes into the next item.
6. **Must (A).** One PR has at most one open notify item. One comment shows in exactly one
   item. A burst of comments, such as a review with 40 comments, gives one item. The review
   job opens no `review` or `rereview` item for a PR that you wrote.
7. **Must (A).** When the job cannot read GitHub, it shows this in `cue check` and in the
   job's condition. A token that lacks the access gives an error that names what is missing
   and how to add it.
8. **Must (A).** You close an item with one inbox answer. The same comments never open
   another item.
9. **Must (A).** An open item closes without an answer when the PR closes or merges, or
   when each of its threads is handled (requirement 3). The item states why it closed.
10. **Must (M).** A failure to read your PRs' feedback does not stop the review items, and
    the reverse.
11. **Must (M).** The docs change in the same PR:
    - `contrib/dev-listen/README.md`: the title, the file table, the Items table, the
      install steps, and "Not included". "Not included" states what still differs from
      `/dev:listen`: no fix run, no reply on your behalf, and no reaction to a reply
      without new commits.
    - The header and `description` of `listen-team-review.yaml`, and the job file of the
      notify job.
    - The root `README.md`, `AGENTS.md`, and `docs/design.md` do not change. A core change,
      such as a policy per item kind, needs a `docs/design.md` entry.
12. **Must (M).** An existing `listen-team-review` install keeps its cursor and open items.
    The only manual step is `install.sh`.
13. **Must (A, M).** A notify run has its own cost cap, lower than the review run's cap. The
    job file sets it.
14. **Should (A).** An item opens at most 5 minutes after the comment.

## Not in scope

- **Fix runs**: code changes, push to your branch, replies to comments. A later task, with
  its own policy and guard tests. The plan asks for two slices if the PRD picks fix; it
  picks notify, so there is one slice.
- **A decision on approved PRs and nits.** The item states that the PR is approved. You
  decide. With no fix run, there is no decision for a run to make.
- **Webhooks.** They need admin rights on the production repositories (task).
- **PRs by others.** The `rereview` item covers feedback on PRs that you review.
- **Marking GitHub notifications as read.** The task says the cursor makes it unneeded.
- **Repositories outside `vars.repos`.** One repository list keeps the jobs simple.

## Success

- **Replay.** The job, run against the real comments of acmecorp/mono#1625 and
  acmecorp/gozilla#6929, opens one item for each PR.
- **Delay.** In the first two weeks, each item opens at most 5 minutes after its newest
  comment. Check: the comment time against the item's create time.
- **Noise.** In the first two weeks, no item holds only bot comments, only your own
  comments, or only handled threads.
- **No writes.** No notify run makes a write call to GitHub or Slack. Check: the guard log.
- **Cost.** The total cost of notify runs in the first two weeks, from the run log, stays
  under the cap times the item count, and is small next to the review runs.
- **Use.** In the first two weeks, the median time from an item's creation to your answer,
  or to its close by requirement 9, is under one working day. If it is not, remove the
  notify job.

## Risks

- **You do not look at the inbox.** GitHub notifications were missed. If you do not look
  at the cue inbox more often, the item adds nothing. The use check shows this.
- **Run cost.** Each item starts a model run. A busy week costs money for text that you
  could read on GitHub. Requirement 13 caps it.
- **Bot rule drift.** A new review bot posts as a user and adds noise until you add its
  login. If the rule hides a person by mistake, you miss feedback.
- **Two jobs to keep.** A separate job adds a job file, a policy, and an install step. It
  is the price of requirement 4 without a core change.
- **Scope growth toward fix.** A fix run stays a later task.

## Open questions

1. **Draft PRs: in or out?** Suggestion: in. A comment on a draft still waits for you.
2. **Is a model run for each item acceptable, or must a gate put an item in the inbox with
   no run?** Suggestion: accept a run with a small model and the cap of requirement 13. A
   run with no model is a change to cue's core and needs its own task.
3. **A separate job, or a policy per item kind in cue's core?** Suggestion: a separate job.
   It needs no core change, and a failure in one job cannot stop the other.
