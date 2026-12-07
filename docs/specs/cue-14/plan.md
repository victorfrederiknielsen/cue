---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-14: Merge PRs while you are away

## Why this size
One reason applies: **reach**. The job merges PRs into `main` with no person and no model run. It gives a gate (which runs outside the guard and the sandbox) the power to write to the repository. That decides which files a PR may change before it merges, and it extends what a gate may send to a third party (the PR text to Jev).

The other reasons do not apply. **state**: the job is a new job file and gate, with no store schema change. **platform**: it adds no platform or service manager. **journey**: the only commands are `cue resume` and `cue pause`. **product**: the task states who it is for (the maintainer, while away) and what success means (every PR that is not clearly broken or dangerous merges). The open questions are design choices that an engineering document can settle.

## engineering
- Personas: security, maintainer, go-engineer
- Focus:
  - What Jev receives (title, body, diff stat, paths, or the diff) under the data rule in `docs/design.md`, and how a crafted PR cannot sway the score past the hard rules.
  - Which PRs never merge by score alone: forks, `.github/`, the guard, the sandbox settings, and the job files of `auto-merge` itself.
  - The CI rule: wait for green when CI runs, and the behaviour while GitHub Actions cannot run.
  - Where the merge happens (the gate or a run), the credential that it uses, and how the gate stays idempotent and single-merge.
  - Turning it on and off: `cue resume` and `cue pause`, and whether a time limit pauses the job itself.
- Scores:
  - containment: a bad or crafted PR cannot merge. 10: every path on the deny list waits for a person, whatever the score, and a test shows each.
  - data-minimal: Jev gets only what the data rule allows. 10: the request holds PR text and paths only, within the size caps, with no author, env, or file contents.
  - recoverable: a wrong merge costs little. 10: each merge is a merge commit that one revert undoes, and the PR comment records question, score, threshold, and decision.
  - away-safe: the job stops when the person returns or when it fails. 10: pause takes effect before the next merge, and 5 failed Jev calls stop merges and notify.
  - idempotent: a repeated check never merges twice or comments twice. 10: a replayed PR event gives the same comment and no second merge.

## spec
The spec must cover the job file, the gate (`jev()` question, threshold, deny paths, fork and branch filter), the merge call and its credential, the PR comment format, CI handling, pause and resume, and the tests (gate unit tests with a fake Jev, deny-path cases, and an e2e case on a sample daemon). It must name the docs to change (`docs/design.md`, `README.md`). One slice is enough.
