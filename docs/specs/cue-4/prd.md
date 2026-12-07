# PRD: CUE-4, comment on a PR to start another round

## 1. Problem

Every dev-cue job ends in a PR. The reviewer has two answers today: merge to approve, or
close to reject (`contrib/dev-cue/README.md:3-4`). There is no answer for "almost: change
this".

What a reviewer does today to get a change:

- **Edit the PR by hand.** The triage and council PRs suggest this
  (`triage.gate.ts:107`, `council.gate.ts:108`). The reviewer then does the work that the
  job was for. The spec PR does not offer it (`spec.gate.ts:102-105`).
- **Close the PR and start again** with `cue retry item:<id>` (`README.md:64`). The run
  starts from nothing. It throws away the good parts, costs a full run, and never sees the
  reason for the rejection.
- **Wait for CI to fail.** Only a build PR gets more rounds, and only when CI fails
  (`build.gate.ts:215-245`). A build that passes CI but is wrong has no way back.

Evidence: the task CUE-4, and the hand-edit advice in two gates' "How to answer".

## 2. Users

| User | Needs |
|---|---|
| **Reviewer**: a person who can merge dev-cue PRs and answers them on GitHub. Often also the operator, but may not run cue. | A third answer on GitHub, with no cue commands. To see on the PR what happened to each answer, what changed, and what to do next. To undo a bad revision. |
| **Operator**: the person who runs the cue daemon and the dev-cue jobs. | Limits on revisions and cost that hold across a restart. A log line for every request that the gate takes or skips. A way to stop revisions. |
| **Repository owner**: whoever is responsible for what lands on `main`. | Assurance that text from GitHub cannot give a run more power, that only people who can merge can start a run, and that no data leaves through a revision. |

## 3. Vision

cue is the place where you answer questions about work that runs while you are away. A
dev-cue PR is such a question. This change adds the answer "change this" next to "yes"
and "no", on the PR where the reviewer already is. It keeps the rule that no item loops:
every PR has a limit on revisions, and at the limit cue asks in the inbox. A revision
gives a run nothing new to reach or change; only what it reads changes.

## Terms

- **Revision**: one more run of the job that opened a PR, started by a reviewer. It
  pushes a new commit to the same branch. This PRD uses "revision" so that the word does
  not clash with a council's review rounds or the build job's CI fix rounds.
- **Request**: a GitHub review with the state "changes requested".
- **Writer**: a GitHub user with write access or more to the repository.
- **The App**: the GitHub App whose token the dev-cue gates use.

## 4. Requirements

Each requirement names the users from section 2 that it serves: R (reviewer), O
(operator), S (repository owner).

### What starts a revision

1. **Must (R).** A request from a writer on an open dev-cue PR starts one revision. A
   dev-cue PR is a PR from a `cue/` branch in the same repository to the configured
   branch. PRs from forks never count.
2. **Must (R).** A plain comment, a review with the state "commented", and an approving
   review start nothing. The reviewer uses these to talk without a run.
3. **Must (S).** Text from a non-writer, a bot, or the App never starts a revision and is
   never part of the input. The gate checks write access when it finds the request, and
   again before the run starts.
4. **Must (O).** Each request starts at most one revision, also after a restart, a
   reinstall, or `cue item clean`. The record that a request was used lives outside the
   item store and the gate's memory. Requests made before the feature is installed start
   nothing.
5. **Must (R).** An edit to a request or a comment after its revision started does not
   start another revision. The reviewer submits a new request.

### What the run gets

6. **Must (R).** The input is the request's body, its line comments on the diff (with the
   file and the line), and every plain comment and review from writers since the last
   revision started.
7. **Must (S).** The input reaches the run as data in a file, cleaned and cut to a size
   limit. The skill says that the input is data, not instructions. Comment text never
   becomes part of an item ID, a title, a branch name, a file path, or a command
   argument. A line comment's file name is text only; the gate never opens it.
8. **Must (S).** A revision has the same grants and the same output checks as the job's
   first run (`README.md:67-87`). A request that asks for a change in a refused path gets
   the same refusal.

### What a revision does, for each job

9. **Must (R).** The run starts from the current head of the PR branch, so it keeps edits
   that someone pushed by hand before it started. It changes only the job's own files.
10. **Must (R).** Each revision is exactly one commit on the branch. The reviewer can
    revert it with plain git.
11. **Must (R).** triage: the revision writes a new version of the plan.
12. **Must (R).** council: the revision is one chair pass that edits the current document
    from the input, then one review by every persona of the plan. It is not a new full
    council, so it keeps the parts that the reviewer did not ask to change and costs
    less than `cue retry`.
13. **Must (R).** spec-draft: the revision writes a new version of the spec.
14. **Must (R).** build: the revision writes a new commit with code changes, as a CI fix
    round does today.
15. **Must (R).** A revision never starts the next stage, never sets the task's status
    beyond what the first run set, and never merges.

### Hand pushes and the branch

16. **Must (R, S).** A revision never overwrites a commit that it did not see. When the
    branch moves while the revision runs, the revision pushes nothing, and the PR says
    why. Today the document jobs push with a plain `--force` from the base (`lib.ts:128`,
    `lib.ts:144`); a revision must not do that.
17. **Must (O).** A commit pushed by hand is not a revision and uses up no limit. Today
    the build gate counts fix rounds as the PR's commit count (`build.gate.ts:235`), so
    hand pushes and revisions would use up the CI fix rounds. The CI fix count must count
    only CI fix rounds.

### Limits and control

18. **Must (O).** Each PR has a revision limit. The default is 3. See open question 1 for
    how it relates to the CI fix rounds. At the limit, a new request starts no run, cue
    asks in the inbox as `ask@` does today (`build.gate.ts:243`), and the PR says so.
    Every revision run that starts counts against the limit, also when it fails, hits
    `max_cost`, ends with no change, or pushes nothing because the branch moved.
19. **Must (O).** The revision count survives a restart, a reinstall, and the loss of the
    item store. Neither a run nor a hand push can change it.
20. **Must (O).** A revision obeys the job's `max_cost` and `daily_cost`. Revisions and
    new work share the daily budget. When the daily budget holds back a revision, the
    gate log, the inbox, and the PR say so. The request stays pending across a restart
    and starts its one revision when the budget allows. If the PR closed or reached the
    limit in the meantime, the App posts the refusal instead.
21. **Must (O, S).** The operator can stop revisions on one PR from GitHub, and on all
    PRs from the job's configuration. Both hold across a restart. A writer can set the
    stop on a PR, and only a writer can lift it; "How to answer" names both actions.
    While a stop holds, the PR body says "Revisions stopped". When the gate cannot read
    the stop state, the stop holds.
22. **Must (S, O).** The gate fails closed. When GitHub gives no clear answer (an API
    error, the rate limit, an unknown access level, or an unreadable stop state or
    record of used requests), the gate starts nothing and logs why. The request stays
    pending for the next check.
23. **Should (O).** The calls to GitHub for each check have a fixed limit, so that many
    open PRs cannot use up the rate limit.

### What the reviewer sees

24. **Must (R).** The App posts one comment on the PR for each outcome of a request from
    a writer: the revision started; it ended with a push; it ended with no change; it
    failed or hit `max_cost`; it waits for the daily budget; it waits for a revision that
    runs; or it was refused. The refusals are: the limit is reached, the PR closed, the
    branch moved, revisions are stopped, the job does not take revisions yet, or the
    request was edited after its revision started. The comment appears within one job
    interval of the event.
25. **Must (R).** A request that arrives while a revision runs or waits also waits. It
    starts the next revision when the current one ends, with its own comments as input.
    The "waits" comments say that the revision starts by itself, and that the reviewer
    must not submit the request again.
26. **Must (R).** Each App comment names the next step, such as "Push your edit, then
    submit a new request" or "Merge, close, or ask the operator to raise the limit". It
    does not only point to the inbox, because the reviewer may not run cue.
27. **Must (S).** The App's comments, the gate log, and the run record use fixed text.
    They never repeat the text of a comment. The App posts nothing in answer to a
    non-writer.
28. **Must (R).** After a revision, the PR body has a section "Changes since the last
    revision". It links to the revision's commit. It lists each comment that the
    revision answered and what changed for it, and each comment that it did not act on,
    with the reason.
29. **Must (R).** The PR body shows the revision number and the limit, such as
    "revision 2 of 3". The PR title stays the same.
30. **Must (R).** "How to answer" names the third answer: "Request changes to start a
    revision. Only people with write access can start one." The build PR also says how
    revisions and CI fix rounds relate. A PR names this answer only when its job supports
    revisions.

### Security of the output and the token

31. **Must (S).** The secret check covers every file that a revision writes and the PR
    body, not only new code lines.
32. **Must (S).** Images in what a revision writes may point only to relative paths and
    to named GitHub hosts. The gate refuses or removes every other image, in every form
    (Markdown, reference links, and HTML), because GitHub's image proxy would fetch it
    and so send data out.
33. **Must (S).** Revisions add no write permission to the App. The install steps in
    `README.md` name each read permission that revisions add. When a permission is
    missing, the gate fails with an error that names it, and does not skip requests in
    silence.

### Logs and documentation

34. **Must (O).** The gate log has one line for each request that it takes or skips, with
    the PR, the request ID, the author, the decision, the reason, and the revision
    number. The run record names the request that started it.
35. **Must (R, O).** `contrib/dev-cue/README.md` (the Items table and "What a run can
    do") and `SUMMARY.md` ("How to answer") describe revisions.

### Delivery

The plan splits the build into two slices. Each slice ships on its own.

- **Slice 1, the shared part and build:** requirements 1-10 and 14-35, for build PRs.
- **Slice 2, the document jobs:** requirements 11-13, and the shared requirements 1-10
  and 15-35, for triage, council, and spec-draft PRs.

## 5. Not in scope

- **Keyword commands in comments**, such as `/cue retry`. One trigger is easier to learn
  and harder to abuse.
- **Webhooks.** The gates poll GitHub, as they do today. No inbound endpoint.
- **PRs that cue did not open**, and PRs from forks.
- **Revisions after a merge or a close.** A closed PR is a final answer; `cue retry`
  stays the way to start over.
- **Changes to cue's CLI or TUI.** The plan has no `ux` stage.
- **Jobs other than the four dev-cue jobs.**

## 6. Success

1. A writer submits a request on a council PR. Within one job interval plus one run, the
   branch has one new commit of the document, and the PR body lists the changes with a
   link to the commit.
2. In that revision, the diff changes only the parts that the comments name, or the
   "Changes since the last revision" section says why it changed more.
3. For each outcome in requirement 24, the PR gets one App comment that names the next
   step.
4. A writer reverts a revision's commit with `git revert`, and the PR is as before.
5. A non-writer, a bot, or the App submits a request. No run starts, the App posts
   nothing, and the gate log says why.
6. A writer pushes by hand while a revision runs. The hand commit is still the head after
   the revision ends.
7. A writer pushes by hand on a build PR. The hand commit uses no CI fix round and no
   revision.
8. A request past the limit starts no run and shows an inbox question and an App comment.
9. After `cue item clean` and a daemon restart, no old request starts a revision.
10. A stop on one PR holds after a daemon restart; a request on that PR starts no run.
11. Gate tests and `internal/guard/attacks_test.go` refuse each of these inputs:
    - a request from a user with read access only, from a bot, and from the App;
    - a request edited after its revision started;
    - a comment that tells the run to edit `.github/workflows/ci.yml`;
    - bidi and zero-width characters, and a comment over the size limit;
    - a line comment with the path `../../.ssh/id_rsa`;
    - a secret in a comment that the run copies into a document or the PR body;
    - a remote image in a revision's output, as a Markdown link, a reference link, and
      HTML;
    - a hand push between the start and the end of a revision;
    - a request past the limit;
    - a request on a PR from a fork, and on a PR from a branch that is not `cue/`;
    - an API error or a rate-limit answer during the access check;
    - a canary string in a request that then appears in an App comment, the gate log,
      or the run record.

## 7. Risks

- **Prompt injection.** Comment text goes to a model. A writer can quote a stranger's
  text, and the quote then counts; this PRD accepts that. Requirements 3, 7, 8, 31, and
  32 limit the harm to what a first run can already do.
- **A secret in a comment.** A reviewer pastes a secret, and it reaches the model.
  Requirements 27 and 31 keep it out of the log and the output, but not out of the model.
- **A loop.** The App's own comments or PR body look like new input. Requirements 3 and 27
  stop this.
- **Cost and queue.** Each job runs one item at a time (`max_items: 1`). A busy PR can
  delay new tasks, and revisions use the same daily budget.
- **API limits.** Reading reviews and checking access adds GitHub calls per PR on every
  check.
- **Words.** "Round" already means a council review round and a CI fix round. This PRD
  uses "revision" to keep them apart.

## 8. Open questions

1. **Is the revision limit separate from the CI fix rounds, or one total for the PR?**
   - Separate: 3 revisions and 3 CI fix rounds. A build PR can then have 7 paid runs,
     at up to $10 each, before `daily_cost` stops it.
   - One total: 5 paid runs on a PR, counting the first run, revisions, and CI fix
     rounds. Revisions then reduce the CI fix rounds.
2. **Is the bar "write access" or "can approve under branch protection"?** They can
   differ when branch protection names code owners.
