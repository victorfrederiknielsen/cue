---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-12: Gates that ask Jev typed questions

## Why this size
One reason applies: **reach**. A gate that calls Jev sends the text of Slack messages to a third party (TypeSafe). It also adds two secrets (`TYPESAFE_API_KEY` and a Slack token) and a new egress path for a gate. The task asks for a decision on what a gate may send.

No other reason applies. The store schema, the daemon, and the job file format do not change (the first step is only a `jev()` helper in the TypeScript gate kit). No platform or install path is added. The task is one journey step at most, and its product questions (who, scope, success) are answered in the text. The declarative `gate.jev` kind is a later step, not part of this work.

## engineering
- Personas: security, go-engineer, operator, maintainer
- Focus:
  - What may a gate send to TypeSafe, and how does `cue validate` say so?
  - How does the gate get `TYPESAFE_API_KEY` and a Slack token, and where does each secret live?
  - How does the `jev()` helper fail: a failed call must be a failed check, never a "no"?
  - How does the helper pin the model version, log the `model` field, and allow fake answers in a test?
  - How does `listen-team-review` move from `claude -p` to Slack API plus a regular expression plus Jev, and what proof is still needed before it ships?
- Scores:
  - data-egress: what leaves the machine is named and limited. 10: `cue validate` shows every field that a gate sends, and nothing else can leave.
  - failure-safety: a broken call never looks like an answer. 10: every failure mode (network, auth, bad reply, timeout) gives a failed check, and a test proves each.
  - hostile-text: a crafted message has a bounded effect. 10: the worst case is one extra run or one missed run, with a stated limit on how often.
  - secret-handling: keys reach the gate and nothing else. 10: no key appears in logs, items, or the PR, and the guard's rules cover both keys.
  - testability: a gate test runs without the network. 10: a test gives fake answers through the kit and checks the items and the thresholds.

## spec
The spec must cover:
- The `jev()` helper API in `internal/gate/kit/gate.ts`: inputs (state, typed questions), outputs (numbers and option names), pinned model, logging, and fake answers for tests.
- The data rule: what a gate may send, how `cue validate` reports it, and the secrets and egress that the gate needs.
- The `listen-team-review` rewrite: Slack API read, link regular expression, Jev questions, thresholds (0.7 yes, 0.3 no, and what happens between).
- More proof before the build: more real messages and hard cases that the question's criteria do not name.
- Out of scope: `gate.jev` as a declarative kind. The spec records it as a follow-up task.

Split into two slices: (1) the helper with tests and failure handling, (2) the `listen-team-review` move with the data and secret rules.
