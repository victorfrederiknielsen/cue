---
id: CUE-41
title: "Answer a run's question on its PR"
status: Ready
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

A run that needs a fact from a person asks a question, and the item waits. 27 items asked
a question in five days (board-review 14, build 9, listen-team-review 2). The questions
have 321 characters on average, and the answers 196. The person answers with `cue reply`
in a terminal, or in the TUI inbox.

Problems seen:

- 2026-11-06: "How would I answer this in a PR on github? … Do I pick it up with the agent
  by finding the session". The PR is where the person reads the work, and the question is
  not there.
- 2026-11-07: the reply "done" closed a build with no PR. The run read the answer as a
  statement about the item, not as an instruction.
- 2026-11-05: a "yeah" answer was guessed.
- The spec-draft runs end with "Decisions for you: 1. …" in free text. No field holds
  them, so they do not reach the inbox as questions.

Typical build questions ask for a fact or a change outside the run's reach: "The spec
still has the placeholder BOT_ID…", "the domain is not in policy.web of the build job".

Add:

- A question appears as a comment on the item's PR, with the choices when the run gave
  them. A reply to that comment by a trusted author is the answer (the trust rules of
  revisions, CUE-4).
- A question has a type: a choice, a fact, or "do this and tell me when it is done". The
  reply form in the TUI and the PR comment follow the type, so "done" has one meaning.
- "Decisions for you" in a spec or stage document are questions with a suggested answer,
  and the PR shows them as a list that the person can settle there.

## Open questions

- An item with a question and no PR yet (a build that has not pushed): where does the
  question go?
- Does an answer on the PR resume the same session (as `cue reply` does), or start a
  revision?
- Text from a PR comment is third-party input. It reaches the run only as an answer, with
  the same limits as a revision request.

## Source

The `items` table and the user's sessions, 2026-11-05 to 2026-11-09.
