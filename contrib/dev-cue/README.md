# dev-cue: jobs that develop cue

These jobs take cue's Backlog.md tasks from an idea to code. Each opens a PR, and your
merge approves each step. Closing the PR rejects it.

```
Idea ─► triage ─► council-prd ─► council-ux ─► council-engineering ─► spec-draft ─► Ready ─► build ─► Done
            └─ a simple idea ────────────────────────────────────────►┘                     │
                                                                             review ◄─ the build PR
```

| Job | Takes | Opens | Merging it |
|---|---|---|---|
| `triage` | a task with the status Idea on `main` and no plan | `cue/<task>-triage`, with `docs/specs/<task>/plan.md` | approves the plan: the size, the stages, and each council's personas and round limit |
| `council-prd`, `council-ux`, `council-engineering` | an Idea task whose plan names the job's stage as the next one without a document | a draft PR on `cue/<task>-<stage>` within a minute of the run's start; the PR is ready, with `docs/specs/<task>/<stage>.md`, when the run is done | approves the document; the next stage starts |
| `spec-draft` | an Idea task whose plan and stage documents are all on `main` | `cue/<task>-spec`, with `docs/specs/<task>.md`: a decision page of at most 40 lines, then a `## Build appendix` | moves the task to Ready |
| `build` | a task with the status Ready on `main` and a spec | a draft PR on `cue/<task>-build` within a minute of the run's start; the PR is ready, with the code and the tests, when the run is done | moves the task to Done |
| `review` | an open build PR, at a head where CI passed | a GitHub review of type `APPROVE`, `REQUEST_CHANGES`, or `COMMENT` on that PR, and one App comment | a revision, when the findings and the head allow it |
| `council-plain` | a manual run (`cue run job:council-plain`), for each task in `vars.sample` | `cue/cue-36-plain` with the plain twins of the engineering documents, then `cue/cue-36-report` with the comparisons and the report; both are outside `docs/specs/` | the plain PR starts the comparisons; the report PR records the measurement (see "Measuring a council") |

**Slices.** When the work is too large for one build PR, the spec is slice 1, and each
later slice becomes a task in the same spec PR, such as `CUE-7.2` and `CUE-7.3`. A slice
task has the status Idea, a simple plan (no triage, no council), and `dependencies` on the
slice before it. Every job skips a task until its dependencies are Done on `main`, so the
spec of slice 2 starts from the code that slice 1 merged.

**Triage is strict.** A council costs 5 to 10 times a spec, so a plan names a reason for
each: the idea changes what a run can reach, changes stored state, adds a platform, adds
a journey across several screens, or leaves a product question open. Without a reason the
idea is simple and goes straight to the spec. A medium plan has one stage, a large plan
two or three, and every council at most 2 rounds (`max_rounds` in `triage.yaml`). The gate
refuses a plan that breaks these rules, and lowers too many rounds.

A **council** run is the chair. It starts one subagent per persona of the plan, merges
their positions into a draft, and runs review rounds until every persona approves, the
rest is for you to decide, or the plan's round limit. The guard checks the subagents'
calls with the same rules, and their cost is part of the run's cost. The three council
jobs are one gate (`council.gate.ts`) and one skill (`dev-council`) with another
`vars.stage`. To add a stage, add a job file with a new stage, a stage guide in
`skills/dev-council/stages/`, and the stage to the triage job's `vars.stages`.

The engineering council may run **spikes**: up to `spike.max` scripts of up to
`spike.timeout` each (3 of 5 minutes in `council-engineering.yaml`), in the sandbox, with
no network, no secret, and no model key. `council-ux` also has a spike rule (6 of 2
minutes), only to run its prototype and print the screens. `council-prd` runs no code.
`build` has one spike of 5 minutes, only to run `TestShots` and write the real TUI's screens
(`out/shots`); the gate then posts them next to the approved screens in a comment on the
build PR, and the `review` job reads that comment. After an upgrade, run
`contrib/dev-cue/install.sh build` and `contrib/dev-cue/install.sh review` again, because the
job file, the gates, and both skills changed.

**Spikes.** The chair writes each script and runs it, and the document's "Spikes" section
holds the script, the command, the trimmed output, and the answer. A spike that needs the
network, a secret, a token, a test repository, Linux, or a model key is not run: the
section marks it **Needs a person**. To answer it, run the script and give the output in a
review that requests changes (one revision, `max_revisions: 1`), or push the output to the
PR branch. `spec-draft` treats an answer as a fact, and a spike that Needs a person as an
open question.

To turn spikes on, run `contrib/dev-cue/install.sh council-engineering`, then
`cue validate`, `cue check`, and `cue resume`.

`council-ux` has `prototype: true`: the council also builds a **throwaway prototype** with
mock data, so you can try the design before you decide. The run edits a checkout in
`out/proto` and may run `gofmt`, `go build`, and `go vet`. It runs the prototype only in a
spike: no network, no secret, 2 minutes. The spike prints the key screens as ANSI text, and
the gate turns that text into images (see "The screens"). The UX council runs no tests. The
gate checks the prototype as it checks a build, pushes it to `cue/<task>-ux-proto`, a
branch that never merges and gets no PR, and the UX PR says how to start it. It is
model-written code: read the diff before you run it.

A PR is where you decide, so every PR body has the same shape (`SUMMARY.md`): what you
need to know, the decisions for you with the job's suggestions, the decisions the job
made, text screenshots, and the details folded away. Merging accepts the suggestions.

The personas are in `personas/`, one file each. Edit them by PR. A plan can also describe
a one-off persona for one idea.

The design is in `docs/design.md`, "Jobs that develop cue". The build job's spec is
`docs/specs/cue-1.md`.

| File | What it does |
|---|---|
| `lib.ts`, `lib.test.ts` | Shared by the gates: task files, plans, text cleaning, git with the token, the commit and PR, the GitHub API, revisions, and the draft PR. It keeps the paths that a run may not change (`FORBIDDEN`, `DEV_CUE_POLICY`). The walk, the diff, and the checks of a run's files (`walk`, `diffTrees`, `refuse`, `commitRunTree`) are in the kit's `.cue/output.ts` (`safeText`, `safeScreen`, `readScreen`, `upsertComment`, `progressBody`, `postOnce`, `ownPr`, `openDraft`, `pushOver`, `markReady`, `closePr`, `progressHook`, `endDraft`). The merge of `main` into a PR is in the kit's `.cue/github.ts`; `lib.ts` keeps the wrappers that add the task file, the App's author check, the CI check, `FORBIDDEN`, and `pushLease`. The tests import the local origin fixture from `internal/gate/kit/testdata/origin-fake.ts`. And their tests. |
| `draft-fake.ts` | A fake GitHub for the tests of the draft PR. It holds `draftHub` (a call of `fakeGithub` from the kit, `.cue/github.ts`, with the App as author), `AUTHOR`, and `personComment`. The GraphQL route and the comment `PATCH` routes are in the kit's `fakeGithub`. It is not part of a gate. |
| `triage.gate.ts`, `council.gate.ts`, `plan.test.ts` | The triage and council gates, and their tests. |
| `skills.test.ts` | Tests that the skill files and stage guides hold the spike rules. |
| `plain.gate.ts`, `plain.test.ts`, `council-plain.yaml` | The gate, the tests, and the job that measure a council against a plain run. |
| `spec.gate.ts`, `spec.test.ts` | The spec-draft gate and its tests. |
| `build.gate.ts`, `build.test.ts` | The build gate and its tests. |
| `review.gate.ts`, `review.test.ts` | The review gate and its tests. |
| `auto-merge.gate.ts`, `auto-merge.test.ts` | The auto-merge gate and its tests, including the test of `install.sh`. |
| `skills/` | The skills: `triage`, `dev-council` (with a guide per stage in `stages/`), `plain-engineering`, `spec-draft`, `build`, and `review` (with `fixtures/`, the diffs that a person runs to check it). |
| `personas/` | The persona catalogue for the councils. |
| `triage.yaml`, `council-*.yaml`, `spec-draft.yaml`, `build.yaml`, `review.yaml`, `auto-merge.yaml` | The jobs: triage and spec-draft every 2 minutes, the councils, build, and review every 5 minutes, one run at a time each (build runs two). `auto-merge` checks every 5 minutes, starts no run, and is paused until you resume it. |
| `dev-cue.lifecycle.yaml` | The lifecycle of `triage`, the three `council-*` jobs, `spec-draft`, and `build`: their shared `repo`, `clone`, `branch`, and `cwd`, and the handovers between them, including the direct one from `triage` to `spec-draft` for a plan with no stages. It also holds the limits and the App ID that the stage jobs share. `cue show lifecycle:dev-cue` draws them as a graph. `review` and `auto-merge` stay outside it. |
| `SUMMARY.md` | The format of every PR body: "What you need to know", "Decisions for you", "Decisions made", "Screenshots", and "Details". The run writes these; the gate adds "How to answer" and a footer. |
| `REVISION.md` | What a revision run does with `revision.md`, and the format of `out/changes.md`. |
| `app-token.sh`, `app-token.test.ts` | Prints a one-hour token of the GitHub App for the hooks' `CUE_DEV_TOKEN`, and its tests. |
| `install.sh` | Use `cue install lifecycle:dev-cue --from contrib/dev-cue` first: it writes the lifecycle file, its jobs, gates, and skills, all or none, and reports what changed. `install.sh` stays for what the lifecycle does not name (the clone, `app-token.sh`, `review`, and `auto-merge`) and for a partial install. It clones the repository to `~/.local/share/cue-dev/cue`, copies the gates, `lib.ts`, and the skills there, and the jobs to `~/.config/cue/jobs`. |

## Items

| Job | Source ID | When |
|---|---|---|
| triage | `<task>:triage`, such as `CUE-12:triage` | The task is Idea on `main`, and `docs/specs/<task>/plan.md` is not. |
| council-`<stage>` | `<task>:<stage>`, such as `CUE-12:prd` | The task is Idea, its plan is on `main`, and the stage is the plan's first one without a document. |
| spec-draft | `<task>:spec` | The task is Idea, and its plan and every stage's document are on `main` (`plan: true`). |
| every job | — | A task with `dependencies` waits until each one is Done on `main`. |
| build | `<task>:build` | The task is Ready on `main`, and `docs/specs/<task>.md` exists on `main`. |
| build | `<task>:fix@<sha12>` | CI failed on the open PR of `cue/<task>-build` at that head, the PR is not a draft, and the PR used fewer than 3 fix rounds. The round comes from the counter `fixes` of the scope `<task>#<pr>` in the store (`limit.counters` in `build.yaml`), not from commit titles. |
| build | `<task>:ask@<sha12>` | CI still fails after 3 fix rounds. The run asks you in the inbox. |
| build | `<task>:nolog@<sha12>` | An ask (`cause: "log"`): CI failed at that head, and the gate found no failure to show a run. It tried the job log, the check run annotations, and one rerun of the failed job. A fix item exists only when the gate has a log or annotations (`ci.log`), so this item uses no fix round. The rerun needs Actions: write on the GitHub App. Without it, the gate asks at the first missing log. |
| build | `<task>:merge@<sha12>` | `main` conflicts with the open PR of `cue/<task>-build` at that head in text files that a run may change (a content conflict in at most 20 files). A run resolves them, and the gate commits the merge. At most 3 for each PR, counted by the counter `merges` of the scope `<task>#<pr>`. |
| build | `<task>:conflict@<sha12>` | An ask (`cause: "merge"`): cue cannot merge `main` into the open PR of `cue/<task>-build` at that head, because of a conflict that a run may not resolve (a path in `.github/`, `backlog/`, or `docs/specs/`, a rename, delete, symlink, submodule, or binary file, or more than 20 files), a fourth conflict after 3 merge runs, a change under `.github/workflows/`, or a failed merge. The item stays until the head changes or a clean merge happens. |
| review | `<task>:review@<sha12>` | The open PR of `cue/<task>-build` is not a draft and has this head, CI passed on it (at least one check run, all completed, none failed), the PR has no `cue-stop` label, and no trusted `cue:review` marker names the head. |
| every job | `<task>:revise@<review id>` | A writer requested changes on an open PR that the job opened (`cue/<task>-triage`, `cue/<task>-<stage>`, `cue/<task>-spec`, or `cue/<task>-build`), and the PR has the "revisions on" marker. For build, the review job's `changes` review on a head that cue made is a second source. See "Revisions". |

Only `main` counts. A task on another branch starts nothing, so a run cannot start
another run by changing a task. An item is `gone` when its task leaves the status, or when
its PR closes or passes CI.

cue reports each ID once, and `cue retry` takes only an unsure or stuck item, not a done
one. Two jobs reopen a done item:

- **triage:** when an Idea task's file changes on `main`, its next check reopens the task's
  item, and a run plans the new version. So to replace a plan PR that you closed, change
  the task on `main`.
- **build:** when a Ready task's spec changes on `main`, and `cue/<task>-build` has no open
  PR, its next check reopens the task's build. So when a build asked for facts and ended
  with no PR, add the facts to the spec on `main`, and the build runs again.

The other jobs do not reopen a done item. To get a new PR from them, request changes on the
open PR instead (see "Revisions").

## What a run can do

A run reads a checkout and changes files only in its item's `out/` folder. It has no git
write, and Bash has no network. A build run may run `gofmt`, `go build`, and `go vet`, but
no tests: CI runs them. A build run may also research: WebSearch, and WebFetch on the
documentation sites in `policy.web` of `build.yaml`, at most 20 outbound calls per item.
No other job has web access. The gate's `progress` hook writes the draft PR, its body, and its comments
while the run works (see "Progress"). The gate's `ended` hook writes the final commit, the
final body, and the ready mark. The gate, not the run, does every write:

- It builds the commit in a new clone, and never runs git in the run's folder.
- triage takes only `out/plan.md` and `out/summary.md`. It refuses a plan whose
  frontmatter has no valid `size` and `stages`, or names a stage that no council job
  writes. A council takes only `out/doc.md` and `out/summary.md`; the personas' notes in
  `out/council/` stay in the item folder. A council also refuses a document over the word
  limit of its stage (1,500 for `prd`, 2,000 for `ux`, 2,500 for `engineering`; fenced
  blocks do not count), on a first run and on a revision. spec-draft takes only `out/spec.md` and
  `out/summary.md`. spec-draft also refuses a spec whose decision page (the lines before
  `## Build appendix`) has more than 40 non-blank lines. Each refuses a file that is not a
  regular file, or is too large. On
  every run, each also refuses a line that looks like a secret, and an image from a remote
  host, in the document, the summary, and the PR body. spec-draft also checks each slice's
  task file and plan.
- A revision of triage, a council, or spec-draft commits only the job's document: the
  plan, the stage document, or the spec. It never changes the task file or the slices.
- build refuses the whole change for a symlink, a path in `.github/`, `backlog/`,
  `docs/specs/`, or `contrib/*/.cue/`, a `.gitattributes`, `.gitmodules`, or nested `.git`,
  a binary file, a file over 1 MB, more than 200 files, or a new line that looks like a
  secret. The refusal shows in your inbox. It names the file, the line for a secret, and
  the change to make. Fix the files in the item's `out/wt` and retry the item, or run
  `cue item clean` to drop it. A test that needs text that looks like a secret builds the
  text when it runs, such as `"ghp_" + "x".repeat(36)`, so that no line of the file matches.
- review takes only `out/review.json`, at most 64 KiB, with a summary, the findings, and a
  count of nits. The run has no network, no token, and read commands only. The gate checks
  the file, cleans every text, and posts the review.
- The gate, not the run, sets the task's status.
- It pushes only `cue/` branches. A fix and a revision push with a lease at the head that
  `prepare` saw, so they never overwrite a commit that someone pushed after it. A rerun
  of `ended` after the push finds the commit and pushes nothing more.
- A first run with a draft pushes its final commit over the draft's placeholder with
  `pushOver`. It refuses when the branch has a commit that `cue@localhost` did not make,
  and fails with that commit's SHA. It pushes with a lease at the head that it checked,
  never with `--force`.
- A revision gets the same checks as a first build. The gate also refuses a line that
  looks like a secret, and an image from a remote host, in every changed file, in
  `out/changes.md`, in the summary, and in the PR body.
- Git gets the token from `CUE_DEV_TOKEN` through a credential helper, never in argv.

## Progress

The `council-*` jobs and the first run of `build` show their work in a draft PR. A fix, an
ask, and a revise item have a ready PR already, so they have no draft.

- **The draft**: the first `progress` hook opens a draft PR on the item's branch within a
  minute of the run's start. The branch holds a placeholder: for a council, a document
  that says the council writes it; for a build, the task file with the status that the
  PR sets. No file of the run reaches the draft. When the branch exists, the hook pushes
  nothing.
- **The body**: the state word (Working, Retrying, Waiting for you, Unsure, or Stuck), the
  attempt, the time of the update, and the run's newest progress text. It has no cost.
- **The comments**: each `--step` report makes one comment. A Waiting, Unsure, or Stuck
  item makes one comment for each new question or reason. A retry makes none. cue sends
  at most one update a minute and at most 12 step comments.
- **The screens**: `council-ux` shows the screens of each round in its draft PR. The run
  writes `out/screens/round-<n>.ans` (ANSI text; an old `.txt` file works when no `.ans`
  file exists) (n from 1 to 6) after each round. The `dev-council`
  skill does this: see "The screen file" below. A line that starts
  with `--- ` begins a screen, and the rest of the line is its title. The text before the
  first such line is one screen with no title. The hook posts one comment for each round
  that has a file. The first screen shows open. The other screens sit in `<details>`.
  A changed file edits the comment of its round (up to version 3). The same text writes
  nothing. A secret anywhere in a file withholds the whole round, and the PR gets a
  placeholder. A symlink, a file over 16 KB, or an unreadable file leaves a placeholder.
  The hook reads no other file of `out/`, and no other stage, prototype, or revision.
- **The screen file**: the `dev-council` skill writes it for the stage `ux` only.
  It writes the file after the draft and after each review round, and then reports the
  step. It writes at most 3 screens, the key screen first, with at most 78 characters in
  a line and 22 lines in a screen. The screens come from the draft's mock-ups. At its
  start, the skill empties each stale file, so that a retry posts no draft of the earlier
  attempt. A revision writes no file and empties none.
- **The screen limits**: 3 screens for each round, and 22 lines, 78 columns, and 2 KB for
  each screen. Longer text is cut, and `[cut]` marks a cut. A round comment holds at most
  60 screen lines and 4 KB. A PR gets at most 6 screen comments, and none when it has 90
  comments. A screen is text in a fenced block. It shows no image, link, mention, or HTML.
- **Screen images**: the gate renders each `.ans` screen to a PNG (80x24, or 100x30 when
  the title ends in ` [100x30]`) with the hidden command `cue shot`, checks it, pushes it
  to the branch `cue/<task>-ux-screens`, and shows it in the round comment, with the text
  in a fold. The run writes no image. A refused screen (an escape that is not a colour,
  hidden text, a character with no glyph) shows its text and the reason. With an old `cue`,
  the comment says to upgrade `cue`. When the run is done, the gate commits the last round's
  images next to `ux.md` in `docs/specs/<task>/screens/`, and `ux.md` may link only those.
  After an upgrade, run `contrib/dev-cue/install.sh council-ux` again.
- **When the run is done**: `ended` replaces the body with the summary, pushes the final
  commit, and marks the PR ready for review. The ready mark uses the GraphQL mutation
  `markPullRequestReadyForReview`, because the REST API has no route for it.
- **When the item is gone or dismissed**: `ended` posts one closing comment and closes the
  PR. When the PR is closed already, it writes nothing.
- **Closing the draft stops the run**: the next `progress` hook finds the closed PR and
  reports the item gone. cue stops the run, and the item ends `unsure`, marked gone.
  Dismiss it in cue.
- **Do not push to a draft branch.** `ended` fails when the branch has a commit that cue
  did not make. The item waits in the inbox with the commit's SHA.
- **Drafts are skipped**: the `build` job reads no CI of a draft PR, and the `review` job
  and revisions skip it.
- **The text of a run** reaches GitHub only through `safeText`: one line of at most 200
  characters, in a code span, and never a text that looks like a secret. The gate writes
  only to the PR that cue stored for the item, after it checks that the PR is open, from
  the item's branch, and from `vars.repo`. `ended` also refuses a summary or a PR body
  with a secret or a remote image, on the first run of every job.
- **The outcome of a run.** Each skill runs `cue report summary` before `cue report done`.
  cue stores the text in `runs.summary`, and the `ended` hook gets it as `outcome` for
  each run (kit 11). `ended` of `spec-draft`, `triage`, the council jobs, and `build` (a
  first build and a revision) refuses a run with no outcome: "refused: the run's outcome:
  it has none". Run `cue report summary` in the run and retry the item. The `review` job
  does not refuse. A gate that runs on a kit older than 9 cannot see the outcome and does
  not refuse. Run `cue gate init` in this folder to refresh `.cue/gate.ts`.

An item that is running when you run `install.sh` has no draft. Its `ended` opens a ready
PR, as before. Update cue first: an older cue refuses a gate that lists `progress`.

## Revisions

Every dev-cue PR has a third answer: request changes. A writer (a GitHub user with the
permission `admin`, `maintain`, or `write`) submits a review that requests changes. The
next check of the job that opened the PR reports a `revise` item, and that job runs again
with the review, its line comments, and the writers' comments since the last revision, in
`revision.md`. The gate pushes one commit to the same branch. The PR body then has
"Changes since the last revision", a link to the commit, and `Revision <n> of <max>`.

- **build**: the run changes the code in its checkout, with the checks of a first build.
- **triage, the councils, and spec-draft**: the run writes a full new version of its
  document. The gate commits only that document. A council revision is one chair pass and
  one review by every persona of the plan's section, with no prototype. A spec revision
  ignores `out/slices/`; edit a slice's task file in the PR by hand.

- **The limit**: the job setting `limit.max_revisions` (0 to 10, default 3) bounds the
  revisions of one item. 0 turns revisions off. The cue daemon enforces it and keeps the
  count in its store, so a deleted PR comment cannot reset it. `vars.max_revisions` still
  works for one release; `cue validate` warns, and fails when both keys are set. The gates
  move to the daemon's count in a later task (CUE-32, slice 2).
- **Start one**: request changes on the PR. A request from a writer starts one. So does a
  `changes` review of the review job (see "Reviews"), on a build PR and on a head that cue
  made. A plain comment, a "commented" review (except that one), an approval, and a request
  from a non-writer or another bot start nothing.
- **Stop one**: add the label `cue-stop` to the PR. Only a writer's removal of the label
  lifts the stop. `max_revisions: 0` in a job file stops them on every PR of that job.
- **The limit**: `max_revisions` per PR, 3 when the job file has none. The job files set
  2 for build, triage, and spec-draft, and 1 for each council, because a council revision
  may cost up to the job's `max_cost`. Revisions and CI fix rounds have separate limits.
  A revision that a review starts counts against `max_revisions` as any other. A request
  past the limit gets an App comment and ends as a `stuck` item in your inbox. A hand push
  uses no revision and no fix round. A hand push stops revisions on the PR, because a person
  wrote that head. A clean hand merge of `main` is the exception: it counts as cue's, so
  revisions keep working. This is true for GitHub's "Update branch" button too. A merge that
  a person resolved by hand is a hand push.
- **App comments**: the App answers each request with one comment of fixed text, such as
  "Revision 1 of 3 started." It never repeats the text of a comment. A revision that the
  review job started says so, and its marker ends with `by=review`. A review request whose
  head moved gets the `stale` comment and starts nothing. Each
  App comment ends with a marker, an HTML comment such as
  `<!-- cue:revise started review=123 n=1 item=abc-1 -->`. The markers are the record of
  the used requests and of the revision count; the item store is not. The gate trusts
  only markers that the App posted and nobody edited.
- **Off**: without `vars.app_id`, the job works as before and reports no `revise` item.

To turn revisions on after an upgrade:

1. Set `app_id` to the App ID that `app-token.sh` uses in each job file: `triage.yaml`,
   `council-prd.yaml`, `council-ux.yaml`, `council-engineering.yaml`, `spec-draft.yaml`,
   and `build.yaml`.
2. Run `contrib/dev-cue/install.sh` for all six jobs. Then run `cue validate job:<name>`
   and `cue check job:<name>` for each job.
3. PRs that a job opens from now on get the "revisions on" marker. A PR opened before has
   none, and its requests start nothing. To get revisions on such a PR, close it and run
   `cue retry item:<id>` for its item.

## Reviews

The `review` job reads each build PR once for each head, after CI passes on that head.
A review sets no label. The job posts `APPROVE`, `REQUEST_CHANGES`, or `COMMENT` as the
review App. A `changes` verdict starts one build revision, with no action from a person,
when all of these hold:

1. A trusted, unedited `cue:review changes` marker names the review.
2. The review is a `CHANGES_REQUESTED` review by the review bot (the user ID in
   `review_bot_id`), or a `COMMENTED` review by the App's bot as before, on the commit that
   the marker names.
3. Cue made that commit (author `cue@localhost`), and the PR head still equals it when the
   revision starts.
4. The PR has the "revisions on" marker and no `cue-stop` label.
5. The PR is under its revision limit.

A review of a head that a person pushed posts its findings and starts nothing. The App
comment says why. A head that moved before the revision starts gets the `stale` comment.
No other input starts a revision: not a person's comment with a copied marker, not a review
by another bot, and not an edited marker. A writer's request for changes works as before.

- **What it posts**: one GitHub review, with a line comment for each substantial finding,
  as the review App `vic-cue-review`, and one App comment of fixed text. The review is
  `APPROVE` for a `pass`, `REQUEST_CHANGES` for `changes`, and `COMMENT` for a `pass` on a
  steering path (a person approves that PR). Each review names the head as its `commit_id`.
  An `APPROVE` lets the `auto-merge` job merge the PR, with every other rule still applied.
  A `changes` verdict with no revision (a stop, "off", a hand push) still posts
  `REQUEST_CHANGES`, which blocks the merge on that head.
- **The verdict**: the gate sets it, not the model. One or more findings is `changes`;
  none is `pass`. The summary and the nits have no effect on it. Nits are counted in the
  review body and never posted.
- **A finding** has one of four classes: a bug, a gap against the spec, a missing test, or
  a security problem. At most 20 findings become line comments. The rest, and each finding
  that is not on a line of the diff, go into the review body. The rule between a finding
  and a nit is in `skills/review/SKILL.md`.
- **The diff is data**. The run reads the spec and the task from the merge base, never from
  the PR head, and the diff is fenced with a nonce. A text in the diff that speaks to the
  reviewer does not change the verdict.
- **Steering files**: when a `pass` PR changes a file that steers agents or CI (`CLAUDE.md`,
  `AGENTS.md`, `.claude/`, `.github/`, `backlog/`, `docs/specs/`, `internal/guard/`, and in
  `contrib/*/`: `skills/`, `*.gate.ts`, `lib.ts`, `install.sh`, `*.yaml`, `personas/`), the
  App comment tells you to read them yourself.
- **App comments**: each ends with a marker, such as
  `<!-- cue:review pass sha=<sha40> item=abc-1 -->`. A `changes` marker also names the review:
  `<!-- cue:review changes review=123 sha=<sha40> item=abc-1 -->`. The gate trusts only
  markers that the App posted and nobody edited. A marker that names a head ends the
  review of that head.
- **A diff over 256 KiB** gets no run. The App comment says so.
- **A failed review** posts a comment and a `skipped` marker, so the head is not reviewed
  again by itself. Run `cue retry` for the item to review it again.
- **Stop**: add the label `cue-stop` to the PR. **Off**: `cue pause job:review`. The
  markers stay and start nothing.
- **Cost**: `max_cost` 5.00 for each item and `daily_cost` 40.00 for the job in
  `review.yaml`.

To turn reviews on:

1. Set up the review App: see "Install", step 3.
2. Run `contrib/dev-cue/install.sh review build auto-merge`.
3. Set `app_id` in `review.yaml` to the App ID in `build.yaml`.
4. Run `cue validate job:review`, `cue check job:review`, and `cue resume job:review`.

The review App has Pull requests write and Metadata read, and nothing else. Its token,
`CUE_REVIEW_TOKEN`, is in `gate.env` of `review.yaml` only. No run gets it. Only the review
POST uses it. The marker comment and every read use `CUE_DEV_TOKEN`, so the review App can
never post a trusted marker.

A missing secret fails the job: when `CUE_REVIEW_TOKEN` has no source, or the Keychain is
locked after a reboot, every check fails with `gate.env CUE_REVIEW_TOKEN: ...`. No review
posts, and each build PR waits for a writer. After 5 failed checks in a row, the daemon marks
the job failing. A missing `review_bot_id` turns reviews off instead (`reviews off:` in the log).

An open build PR that has a review marker on its head is not reviewed again: it waits for a
push or for a writer. `cue pause job:review` stops new reviews. `cue pause job:auto-merge`
stops merges. Both leave the markers in place.

Rollout note: a slice 1 review that is already on an open PR starts a revision at the first
check after the install, if its head is cue's and the PR has the "revisions on" marker. To
prevent this, add the label `cue-stop` to the PR before the install.

The review gate sees the "revisions on" marker, not `max_revisions` of `build.yaml`. With
`max_revisions: 0`, the `review-changes` text promises a revision that the build job
refuses. The `revisions off` log line names the cause.

The worst case per PR: 1 + `max_revisions` + `MAX_FIXES` reviews.

CI runs every job on GitHub's `ubuntu-latest` runners, and never on a macOS runner, so code
that a job wrote never runs on your Mac outside the sandbox.

## Merge while away

The job `auto-merge` merges open PRs while you are away. It has one gate and no run: no model
reads the PR. It is paused after install, like every job.

- **On**: `cue resume job:auto-merge`. **Off**: `cue pause job:auto-merge`.
- **Needs**: `CUE_DEV_TOKEN` with Pull requests: write and Contents: write, and
  `TYPESAFE_API_KEY` for Jev. Set `app_id` in `auto-merge.yaml` to the App ID in `build.yaml`.
- **What it merges**: each open PR onto `main` that is not a draft, is not from a fork, has no
  `cue-stop` label, comes from a `cue/` branch or a writer, changes no path on the deny list,
  has green CI, has an approval, and that Jev scores below 0.8 for the question "Is this pull
  request clearly broken or dangerous?". The bar is very low. The merge uses a merge commit and is pinned to
  the head SHA, so a PR that changes after the score never merges. `git revert -m 1` undoes
  one merge.
- **Approval** (CUE-17): a PR merges only when a writer approved its head commit, and no review
  blocks it. The rule runs after `cue-stop` and before the file read, so a PR without an
  approval waits at a low cost: no Jev call, no comment, and one line in the log. The review
  bot's approval counts too, when `review_bot_id` in `auto-merge.yaml` holds its user ID. The
  var holds the ID of `vic-cue-review[bot]` (CUE-17.2), the same as in `review.yaml` and
  `build.yaml`. With an empty value, only a writer counts. A bot approval counts only on a `cue/<task>-build`
  branch, and for no steering path (`backlog/`, `docs/specs/`, skills, and the like). A
  person's "Request changes" blocks the merge on any commit, until that person approves or a
  writer dismisses it. The bot's "Request changes" blocks only its own head. The order of the
  rules is: base and draft, fork, cue branch or writer, `cue-stop`, approval, deny list, behind
  `main` (rule 6b), a resolved conflict (rule 6c), CI, Jev. To turn the rule off for now, run `cue pause job:auto-merge`.
- **Behind `main`** (rule 6b, CUE-18): a `cue/<task>-build` PR that is behind `main` on code
  waits. The gate reads `GET /compare/<head>...main`: when `main` changed a file outside
  `backlog/` and `docs/specs/` since the merge base, the PR is held until the build job has
  merged `main` into it. The read costs one call for each build PR. A failed read, a full page of
  files, or a spent call budget holds the PR. With git older than 2.38, the build job merges
  nothing, so the rule is off and the log says so. `main` can still move between this rule and
  the merge. Turn on "Require branches to be up to date before merging" in the branch
  protection of `main` to close that gap.
- **A resolved conflict** (rule 6c, CUE-18.2): a run wrote the resolution of a conflict from the
  text of two PRs. A `cue/<task>-build` PR that has a commit by `cue@localhost` titled
  `Resolve conflicts with main for <task>, round <n>` waits until a trusted `cue:review pass`
  marker names the current head. A `skipped` marker, a `changes` marker, a marker for an older
  head, or a marker that a person or another App made does not count. A commit on top (a clean
  merge, a fix, or "Update branch") keeps the rule on, so the review job must review the new
  head. The rule reads `GET /pulls/<n>/commits` for each build PR, and the comments for a PR with
  a resolution commit. A failed read, a full page, or a spent call budget holds the PR.
- **Deny list**: a PR that changes one of these never merges, whatever the score:
  `.github/`, `internal/guard/`, `internal/harness/`, `internal/job/`, `internal/gate/`,
  `contrib/dev-cue/` (every gate, `lib.ts`, and every job file, also `auto-merge`), `.claude/`,
  `CLAUDE.md`, `AGENTS.md`, `go.mod`, `go.sum`, `package.json`, `install.sh`, and `test/`. The
  gate also reads the old path of a renamed file, and a list of 300 files or more.
- **CI rule**: CI is green when at least one check run exists and every run ended with
  `success`, `neutral`, or `skipped`. A run that is queued or in progress waits, and a PR
  with no check run waits. `cancelled`, `action_required`, and `failure` hold the PR. The job
  never merges when it cannot see a green check, also while GitHub Actions cannot run.
- **Comments**: each Jev decision has one PR comment with the question, the score, the
  threshold, the decision (`merge`, `hold`, or `refused`), and the head SHA. A PR that a code
  rule holds gets no comment, except one that Jev scored at or above the threshold. The check
  summary and the job log name the code rules. A comment ends with the marker
  `<!-- cue:automerge sha=<sha40> decision=<merge|hold|refused> -->`. The gate trusts only
  markers that the App posted and nobody edited. The newest marker for a head says what to do
  next, so a repeated check never merges a PR twice and never posts a comment twice.
- **One merge for each check**: after one merge, the check ends. After `cue pause`, a check that
  already runs ends within the 2-minute gate timeout and makes at most one more merge. A
  manual run (`n` in the TUI) on a paused job still runs a check.
- **A Jev failure** fails the check, so nothing merges. The daemon sets `failing` and notifies
  after 5 failed checks in a row, which takes about 25 minutes or more.
- **No branch protection**: `main` has none, so the CI check of the gate is the only one.
- **Remove the job**: delete `auto-merge.yaml` and `auto-merge.gate.ts`. It has no state.

While `auto-merge` runs, a merge does not show that a person read the PR.

## Install

1. Install Backlog.md if you want its board and CLI: `npm i -g backlog.md`. The jobs read
   the task files themselves, so they do not need the CLI.
2. Set `path` in `~/.config/cue/config.yaml` to a PATH with node 22.18 or later, `go`,
   `git`, and `claude`. The build job's `go` uses the toolchain that `go.mod` names from
   your module cache, and never downloads one: run `go version` in the repository once.
3. Give the hooks a GitHub token through a GitHub App. A fine-grained personal token
   has no Checks permission, and the build gate reads check runs.
   1. Create a GitHub App on your account, with no webhook. Give it these repository
      permissions: Contents read and write, Pull requests read and write, Checks read,
      and Actions read. Leave Workflows at no access.
   2. Install the app on this repository only.
   3. Under Credentials → Key pairs, make a new key. Put it in the Keychain as base64,
      then delete the file:
      `security add-generic-password -s cue-dev-app -a cue -w "$(base64 -i <file>.pem)"`
   4. Note the App ID on the app's General page. Also set it as `app_id` in each job
      file to turn revisions on. Revisions need no new permission: the reads of reviews,
      comments, issue events, and collaborator permissions use Pull requests read and
      Metadata read.
   5. Add the token to `~/.config/cue/config.yaml`, with your App ID and repository. Use
      the full path, because cue does not expand `~`:
      `secrets: { CUE_DEV_TOKEN: { command: [/Users/<you>/.local/share/cue-dev/app-token.sh, <app id>, <owner>/cue], cache: 50m } }`
      A third argument names another keychain service than `cue-dev-app`. A fourth,
      `review`, asks for the permissions of a review App (CUE-17.2): Pull requests write and
      Metadata read. Without it, the script asks for the permissions above.

   Each token works for one hour, so a cache of 50 minutes renews it in time. The jobs
   use `CUE_DEV_TOKEN`, not `GH_TOKEN`, so a `GH_TOKEN` for other jobs stays as it is.

   The `review` job needs a second App, so that its review can approve a PR that the first
   App opened (GitHub refuses a review by the author of a PR). Do these steps once:

   1. Create a GitHub App `vic-cue-review` with no webhook. Give it only these repository
      permissions: Pull requests read and write. Metadata read is always on.
   2. Install the App on this repository only.
   3. Make a key for the App. Put it in the Keychain as base64, under the service
      `cue-dev-review-app`, then delete the file:
      `security add-generic-password -s cue-dev-review-app -a cue -w "$(base64 -i <file>.pem)"`
   4. Add `CUE_REVIEW_TOKEN` to `secrets` in `~/.config/cue/config.yaml`, with the App ID of
      `vic-cue-review`. Use the full path:
      `secrets: { CUE_REVIEW_TOKEN: { command: [/Users/<you>/.local/share/cue-dev/app-token.sh, <review app id>, <owner>/cue, cue-dev-review-app, review], cache: 50m } }`
   5. Find the user ID of the bot with
      `gh api /users/vic-cue-review%5Bbot%5D --jq .id`. The shipped job files hold it as
      `review_bot_id`. All three files, `auto-merge.yaml`, `review.yaml`, and `build.yaml`,
      must hold the same value.
   6. Run the first spike once on a test PR (`docs/specs/cue-17/engineering.md`, "Spikes"),
      to check what the App can and cannot do.
   7. Run `contrib/dev-cue/install.sh review build auto-merge`. Always install these three
      jobs together: `install.sh` overwrites the job files, and a job with an old
      `review_bot_id` logs `ignored a bot review`.
   8. Run `cue validate job:<name>` for each of the three jobs. Run `cue check job:review`:
      it must not fail on the secret. Run `cue check job:auto-merge`: its dry check must say
      "wait for an approval" for each PR without one.
   9. Run `cue resume job:<name>` for each of the three jobs.
4. Run `contrib/dev-cue/install.sh` for all eight jobs, or name some, such as
   `install.sh triage council-prd`. It also copies `app-token.sh` and
   `dev-cue.lifecycle.yaml`, which the six lifecycle jobs need.
5. Run `cue validate lifecycle:dev-cue`, then `cue validate job:<name>`, then `cue check job:<name>`, for each job.
6. Run `cue resume job:<name>` for each job.

## Push: start checks from GitHub events

Each job has `trigger.webhook` and `every: 30m`. A merge or a CI result then starts the next
check within seconds, and the sweep every 30 minutes finds what a lost event missed. The
daemon runs `gh webhook forward`, which posts the events to `POST /hooks` and has no
per-job route. The job files name the secret `github-hook`. Only `POST /hooks/<job>` reads
it, so you may leave it unset until you use that route. See "Triggers" below for what a
job file's trigger means.

Do these steps in this order. The old job files keep working until step 5:

1. Upgrade the daemon to a version with `webhooks.forward`. Reinstalling is your decision:
   run `bin/cue daemon install` yourself.
2. Install the extension: `gh extension install cli/gh-webhook`. Your `gh` login needs
   the right to manage webhooks on the repository.
3. Add the forwarder to `~/.config/cue/config.yaml`, then restart the daemon:
   ```yaml
   webhooks:
     listen: 127.0.0.1:7460
     forward:
       - repo: <owner>/cue
         events: [push, pull_request, pull_request_review, check_suite]
   ```
4. Run `cue webhook forward status`. The line for the repository must say `up`.
5. Run `contrib/dev-cue/install.sh` to copy the new job files.

Check the result with `cue stats`: the `missed events` line of each job counts the runs that a
sweep found and no delivery announced. While a forwarder is down, the daemon checks every
5 minutes at most. After a daemon start, a forwarder restart, or a sleep, each job runs one
`resync` check. A job runs at most 60 webhook checks an hour.

The child runs with your `gh` login and puts the forwarder secret in its argument list, so
another user of this machine can read it with `ps`. Do this on a machine that only you use.

spec-draft has `plan: true`, so it waits for triage. Without the triage job, set
`plan: false` in `spec-draft.yaml`, and spec-draft takes every Idea task, as before.

### Triggers

The job files point here for their trigger. Each job has the same shape, and only `events`
differs:

- A push, or a review that requests changes, starts a check through the forwarder
  (`webhooks.forward` in `config.yaml`).
- `when` cannot differ by event, and a review has no ref. A job that takes reviews takes no
  `when`. The gate lists the open work and ignores an event that changes nothing.
- The sweep every 30m finds a change that no delivery announced.
- The per-job route `POST /hooks/<job>` reads the secret. The forwarder route `POST /hooks`
  ignores it.

"Push: start checks from GitHub events" above has the setup steps.

## Measuring a council

`council-plain` answers one question: what does a council add over one plain run on the
same model? The spec is `docs/specs/cue-36.md`. The job runs only when you start it.

1. Install it and run it: `contrib/dev-cue/install.sh council-plain`, then `cue validate`,
   `cue resume job:council-plain`, and `cue run job:council-plain`. The tasks to measure are
   `vars.sample` in `council-plain.yaml`: finished engineering documents on `main`, of
   different lengths. The gate refuses a sample whose documents have the same length.
2. A `<task>:plain` item writes the engineering document again with one run: the model of the
   council, the task and the plan as they were when the council started, the stage guide, no
   subagents, and no rounds. The gate commits it to
   `docs/measure/council-vs-plain/<task>.plain.md` on `cue/cue-36-plain`. Merge that PR when
   all the plain documents are in it. No file in `docs/specs/` changes.
3. A `<task>:compare` item reads both documents with their sources hidden (A and B, in an
   order that the gate derives from the task and the council's text) and writes the decisions
   and risks that only A or only B states. The gate names the sides and commits the result to
   `cue/cue-36-report`. The last comparison also writes `report.md`.
4. In the report PR, paste `cue stats --by run item:<task>:engineering` and
   `cue stats --by run item:<task>:plain` for each task, because a gate cannot read the cost
   of the runs of another job. Mark each *material* entry as real, wrong, or doubtful.
   Merging does not accept the list. When the report is on `main`, the job reports no item.

`council-plain.yaml` has the policy of `council-engineering.yaml` without `agents`, and
`max_cost: 30.00`. Every item has the key `measure`, so the runs never overlap.

## A job source

`testdata/council-engineering.job.ts` is `council-engineering.yaml` as plain data: the
default export is the job. To try the form, copy it to a new folder and render it:

```sh
mkdir /tmp/jobs && cp contrib/dev-cue/testdata/council-engineering.job.ts /tmp/jobs/
cue job render /tmp/jobs/council-engineering.job.ts   # writes /tmp/jobs/council-engineering.yaml
cue validate --render /tmp/jobs/council-engineering.job.ts
```

The Go test `TestContribJobSourceRendersToItsYAMLTwin` checks that the render equals the
YAML job. Render only a source that you trust.

`testdata/council-plain.job.ts` is `council-plain.yaml` as plain data; the Go test
`TestContribPlainJobSourceRendersToItsYAMLTwin` checks it.

`testdata/council-engineering.typed.job.ts` is the same job in the typed form. It calls
`job()` from the gate kit: `vars.type` declares the nine vars of `council.gate.ts`, and
`env: ["CUE_DEV_TOKEN"]` becomes `gate.env`. It has no hooks, because the council hooks stay
in `council.gate.ts`. To try it, put the kit next to the source, then render:

```sh
mkdir /tmp/jobs && cp contrib/dev-cue/testdata/council-engineering.typed.job.ts /tmp/jobs/
cd /tmp/jobs && cue gate init council-engineering.typed.job.ts   # writes /tmp/jobs/.cue/gate.ts
cue job render /tmp/jobs/council-engineering.typed.job.ts        # writes council-engineering.typed.yaml
```

The Go test `TestContribTypedJobSourceRendersToItsYAMLTwin` checks that this render equals
`council-engineering.yaml`.

## Declare the card

`cue show job:<name>` prints a card of the job. cue reads most of it from the job file and the
lifecycle. The gate declares the rest in `hooks({ card })`:

- `card.kinds`: one entry `{ name, match, starts }` for each kind of item that `check` reports.
  `match` is a regular expression for the item's source ID. `starts` is one sentence.
- `card.refuses`: one entry `{ id, prefix, text }` for each reason that `ended` refuses a
  result. `prefix` is the start of the error message. `text` is one sentence.

`check` fails for an item that matches no kind. Add a test that runs each refusal and checks
its message against the declared `prefix`, as `build.test.ts` does. A gate with no `card` still
gets a card, and the card says which parts are not declared. `build.gate.ts` and `spec.gate.ts`
declare one. The other gates do not yet.

## Tests

```sh
cd contrib/dev-cue && node --test lib.test.ts plan.test.ts spec.test.ts plain.test.ts skills.test.ts build.test.ts app-token.test.ts review.test.ts
```
