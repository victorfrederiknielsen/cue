---
id: CUE-17
title: 'Merge only PRs that a review approved'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: []
---

## Description

The `review` job (CUE-8) and the `auto-merge` job (CUE-14) ignore each other:

- `auto-merge` reads no review. Its rules are the base, the draft state, the fork, the
  author, `cue-stop`, the deny list, CI, and the Jev score.
- When CI passes on a build PR, both jobs start. `auto-merge` needs one Jev call; `review`
  prepares a checkout and runs a model for minutes. So a build PR that passes the rules
  merges before its review arrives. A "changes" verdict then starts a revision on a PR that
  is already merged.
- A person's "Request changes" review does not stop `auto-merge` either.

The `review` job cannot approve today. The App `vic-cue` opens the build PRs, and the review
job posts with the same App, and GitHub refuses an approval from the PR's author. So the
review is a comment, with its verdict in a `cue:review` marker. `main` has no branch
protection (a private repository on the free plan), so GitHub enforces no approval; the
`auto-merge` gate is the only check.

Use a second GitHub App for reviews, so that a review is a real approval:

- **A review App**, such as `vic-cue-review`, with only the permissions that a review needs:
  read the code, and write pull request reviews. Its key and token work as for `vic-cue`
  (`app-token.sh`), as a separate secret.
- **The `review` job posts with the review App.** A pass verdict (nits only) is a review of
  type `APPROVE`; a "changes" verdict is `REQUEST_CHANGES`. Each review names the head commit
  that it reviewed. The review job's "Request changes" then starts a build revision through
  the same `pull_request_review` webhook as a person's review.
- **`auto-merge` merges only an approved PR.** It merges when the newest review on the
  current head commit is an `APPROVE` from the review App or from a writer, and no
  `REQUEST_CHANGES` review is newer. A PR with no approval waits. Without branch protection,
  GitHub does not dismiss an approval when the head moves, so the gate checks that the
  approval's commit is the head.
- **The other rules stay.** CI, `cue-stop`, the fork and author rules, and the Jev score
  still apply.

## Open questions

- **A person's approval.** Is an `APPROVE` from a writer enough for `auto-merge`? Suggest:
  yes, because the gate already trusts writers.
- **PRs that the review job does not review.** It reviews only `cue/*-build` PRs, so task,
  plan, council, and spec PRs never get an approval and never merge on their own. Is that
  the intent, or does the review job review them too?
- **The deny list.** Does a PR that changes a path on the deny list still wait for a person
  when the review App approved it? Suggest: yes. An approval from a model must not change
  the guard, the jobs, or the workflows.
- **Setup and migration.** Who creates the review App, which permissions it gets, and what
  `auto-merge` does while the App is not set up: merge nothing, or keep the current rules.
- **The Jev score.** Does it still apply when the review App approved the PR, or does the
  approval replace it?
