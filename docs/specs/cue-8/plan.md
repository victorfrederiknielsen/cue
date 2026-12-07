---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-8: Review open build PRs

## Why this size
- **reach**: the idea lets a model's output start a run. Today only a writer's request
  for changes starts a revision. The review job adds a new trusted trigger, and possibly
  a second GitHub App key, so it changes who can start a run and which secrets the hooks
  hold.

No other reason applies. The task answers the product questions itself: the audience is
the person who reviews build PRs, the scope is the five bullets, and merging stays the
person's decision. The marker record and the loop limit follow the patterns that
"Revisions" in `contrib/dev-cue/README.md` already shows, so they are not a **state**
reason. The job adds no journey across screens and no platform.

## engineering
- Personas: security, maintainer, operator, user (as the writer who reads and merges
  build PRs)
- Focus:
  1. How does the gate tell the review job's request for changes from any other bot or
     non-writer request, so that the review job gains the power to start a revision and
     nobody else does? Compare a marker that the App posts with a second identity.
  2. How is the approval made, given that the App authors the PR: a second App, or a
     comment and a label? What does each cost to install and to keep, and what does the
     approval let happen (auto-merge or not)?
  3. The reviewer reads a diff that a model wrote. How does the design stop that diff
     from steering the review, such as text in the code that says "approve this"?
  4. How does the loop of review, revision, and review stop: does the review job need its
     own limit beside `max_revisions` and `cue-stop`, and what does the person see at the
     limit (a `stuck` item)?
  5. Where does the rule between a substantial finding and a nit live, and how is it kept
     stable from run to run?
- Scores:
  - trigger-trust: only the review job and writers can start a revision. 10: a test shows
    that a bot, a non-writer, or an edited marker starts nothing.
  - injection: the reviewed diff cannot change the verdict by its text. 10: the design
    names the defence and a test case with a planted instruction.
  - loop-bound: the loop always ends. 10: every path ends in a merge, a close, a stop
    label, or a `stuck` item with a count that the PR shows.
  - setup-cost: the operator's extra work. 10: no new App, key, or permission, or each one
    has a numbered install step and works when it is absent.
  - verdict-stability: the same diff gets the same verdict. 10: the skill has the rule
    with examples of each class, and a borderline case is a nit.

## spec
The spec must cover:
- The `review` job file, its gate, and its skill, with the item source ID (such as
  `<task>:review@<sha12>`) and when the item is `gone`.
- The trigger rule for a revision after the change, and its tests against a bot, a
  non-writer, and an edited marker.
- The approval path that the council chose, and the install steps for any new identity.
- The finding classes with examples, and the format of the review that the `ended` hook
  posts with line comments.
- The loop limit, the `stuck` item, and the README and `docs/design.md` changes.

Split into slices if the approval path needs a second App: slice 1 is review and request
changes only; slice 2 adds the approval.
