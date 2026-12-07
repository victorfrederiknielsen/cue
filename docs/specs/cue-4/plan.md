---
size: large
stages: prd, engineering
---

# Plan for CUE-4: Comment on a PR to start another round

## Why this size
The change touches every dev-cue gate (triage, council, spec-draft, build) and `lib.ts`. It also crosses the security model: text from GitHub becomes input to an agent run. Two kinds of questions are open. The product questions are which comments count, what "another round" means for each job, and how the reviewer sees the result. The engineering questions are how a gate finds the comments, checks who wrote them, and pushes to the same branch without a loop. Nothing in cue's CLI or TUI changes, so there is no `ux` stage.

## prd
- Personas: product, user (as a reviewer who answers dev-cue PRs on GitHub), operator, security
- Rounds: at most 3
- Focus:
  - What starts a round: any comment, a "request changes" review, a keyword, or a mix. What a reviewer does to comment without starting a round.
  - Which comments make up the input: all of them since the last round, or only the newest review. Do line comments on the diff count?
  - What a round means for each job. For triage, is it a new plan? For a council, is it a full council or one editor pass? For spec-draft, is it a new spec? For build, how does a round relate to the CI fix rounds and to the limit of 3?
  - The round limit: is it one limit per PR or per job, and what happens at the limit (an inbox question, as `ask@` does today)?
  - How the reviewer learns that a round started, ended, or was refused, and what "what changed since the last round" in the PR body contains.
  - What happens when someone pushes to the branch by hand between rounds.

## engineering
- Personas: go-engineer, security, maintainer, operator
- Rounds: at most 3
- Focus:
  - How a gate finds new comments and reviews: polling the GitHub API in the job's source, the item ID (such as `<task>:round@<comment id>`), and how cue reports each one once.
  - How the gate checks that the author can merge the PR (the permission API), and what the GitHub App token needs for that.
  - How the comment text reaches the run: cleaning, size limits, and framing as data, not instructions. What the guard and skills must say about it.
  - How each gate builds the commit on the existing `cue/` branch, never overwrites a commit pushed after the round started, and updates the PR body.
  - Where the round count lives (the PR, the branch, or the item store), and how it survives a restart.
  - The shared code in `lib.ts` versus code per gate, and the tests in `plan.test.ts`, `spec.test.ts`, and `build.test.ts`.

## spec
The spec must cover the trigger and the comment filter, the item IDs, the permission check, the input format for the runs, the changes to each gate and skill, the round limit and what happens at it, the PR body section "Changes since the last round", and the tests. It must also update `contrib/dev-cue/README.md` (the Items table and "What a run can do") and `SUMMARY.md` ("How to answer").

Split the build into two slices:
1. The shared part and the build job: comments on a build PR start a round, next to the CI fix rounds. This path is closest to what exists today.
2. Triage, council, and spec-draft PRs: a round makes a new version of the document.
