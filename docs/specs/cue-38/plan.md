---
size: large
stages: ux, engineering
rounds: 2
---

# Plan for CUE-38: Choose which kinds of PR merge automatically

## Why this size
Two reasons apply.

- **reach**: Today only build PRs that a review approved merge without a person. This task lets plan, stage, and spec PRs merge too. A merged spec is the approval to build, so a setting can start a build with write access and no person in the loop. The deny list, the review approval, and the missing CI on `backlog/` and `docs/specs/` all need a decision.
- **journey**: The setting appears in the Settings screen (CUE-20). The reason a PR waits appears in `cue show` and in the PR. The decision page (CUE-35) appears in the PR of a kind that waits. That is several screens and commands, and they must agree.

No other reason applies. The kinds follow the lifecycle that the code already shows, and the task states who the work is for and what success is. The open questions are design choices with the answer inside the engineering stage, so no `prd` stage is needed. The reviewer can add one in the PR if the question about where a person approves a spec is a product question. The task does not say where the setting is stored. If the engineering council finds that it changes a stored file in a way that breaks old ones, it must say so, and the spec must cover the upgrade path.

## ux
- Personas: user, ux-designer, product
- Focus:
  - How a person sets the six kinds in the Settings screen, and what the default is.
  - What `cue show` and the PR say for each open PR that does not merge, in one line each.
  - What the person decides in a PR that waits, and how it links to the decision page of CUE-35.
  - Where a person approves a spec that merges automatically: only the decisions that the spec marks as open, or another place.
  - Whether the size from triage sets the default for each kind.
- Scores:
  - why-visible: a person always knows why a PR waits. 10: every open PR shows one reason in `cue show` and in the PR, and no PR waits without one.
  - setting-clarity: a person reads the setting and knows what will merge. 10: each of the six kinds shows its rule in one line, and the Settings screen shows the effect of a change before it is saved.
  - approval-place: a person can still approve a build. 10: for any combination of settings, one named step exists where a person approves or stops the build.
  - safe-default: a new install never merges more than today. 10: the default for every kind except build is `never`.

## engineering
- Personas: security, go-engineer, operator
- Focus:
  - The merge rule for each kind and each setting: never, checks pass, review approved.
  - What "checks pass" means for a document PR, since CI does not run on `backlog/` and `docs/specs/`.
  - How the gate treats the deny list, a steering path, a stale head, and `cue-stop` for each kind.
  - Where the setting is stored, how an old install reads it, and what the upgrade path is.
  - How a spec that merges automatically starts a build, and what stops a loop of automatic merges.
- Scores:
  - gate-soundness: no PR merges outside its setting. 10: each kind and setting has a test, and a deny list path or a stale head blocks the merge for every kind.
  - build-containment: an automatic spec merge cannot widen what a build does. 10: a spec PR that changes the guard or the steering paths always waits for a person.
  - upgrade-safety: an existing install loses nothing. 10: with no new setting, behaviour is the same as before, and no step is needed at upgrade.
  - reason-source: one code path gives the waiting reason. 10: `cue show`, the PR text, and the merge decision all read the same function, so they cannot disagree.

## spec
The spec must cover:
- The setting, its storage, its default, and the upgrade path.
- The merge rule for each of the six kinds, and the meaning of "checks pass" for a document PR.
- The waiting reason in `cue show` and in the PR, from one source.
- The Settings screen change (CUE-20) and the decision page link (CUE-35). Both are separate tasks, so state what this task needs from each.
- Tests for each kind and setting, the deny list, and a stale head.

Split the work into slices if the council agrees. The first slice is the merge rule and the setting. The second slice is the waiting reason in `cue show` and in the PR. The third slice is the Settings screen.
