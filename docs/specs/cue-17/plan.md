---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-17: Merge only PRs that a review approved

## Why this size
One reason applies: **reach**. The change decides which PRs merge without a person, and it adds a second GitHub App with its own key and token. That changes what a run can do. It is a trust boundary.

No other reason applies. The store schema and job files do not change, and the `pull_request_review` webhook already exists. It adds no platform and no new user screen. The open questions each come with a suggestion, so the task answers the product question.

## engineering
- Personas: security, go-engineer, operator
- Focus:
  - What the `auto-merge` gate checks: the newest review on the head commit, and no newer `REQUEST_CHANGES`.
  - How the gate treats an approval from the review App, from a writer, and from a stale head commit.
  - How the review App is scoped, how its key and token are stored, and how the `review` job gets its token.
  - What `auto-merge` does while the review App is not set up, and the steps to set it up.
  - Whether the deny list and the Jev score still apply after an approval.
- Scores:
  - gate-soundness: no PR merges without a current approval. 10: stale heads, newer `REQUEST_CHANGES`, and missing reviews each have a test, and each blocks the merge.
  - app-containment: the review App has least privilege. 10: it can read code and write reviews only, and its key is a separate secret that the guard keeps from a run.
  - rollout-safety: the change ships without a window of wrong behaviour. 10: an unset review App makes `auto-merge` wait, and setup has one ordered procedure.
  - model-limits: a model approval cannot change the guard. 10: a PR on the deny list always waits for a person.

## spec
The spec must cover:
- The new gate rule, with the answers to the five open questions.
- The `review` job's change to post `APPROVE` or `REQUEST_CHANGES` with the reviewed commit.
- The review App's permissions, secret, and setup steps.
- Tests for the gate cases above.

Do not split the work into slices unless the council finds that the App setup is a separate step. If so, make the gate rule one slice and the `review` job change a second slice.
