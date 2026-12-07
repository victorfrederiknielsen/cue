---
id: CUE-12
title: 'Gates that ask Jev typed questions'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

Some gates need a judgment that code cannot make, such as "Does this Slack message ask
for a PR review?". Today such a gate starts a language model:

- A model gate (`gate.model`) runs `claude -p` with tools, outside the sandbox and the
  guard (`internal/gate/gate.go`).
- The `listen-team-review` gate runs `claude -p --model haiku` with the Slack tools on
  every check. On 2026-11-06 it ran 192 checks in 24 hours. All of them were quiet, and
  they cost $0.43 in total.

Jev, the model of TypeSafe (https://docs.typesafe.ai), answers typed questions about a
state that the caller sends: a Noul (a yes/no question, answered with a probability), a
Choice (one of a set of options), or a Score (a level on a scale). It answers with
numbers and option names only, never with free text. It costs $0.042 per million input
tokens, and output tokens are free. A check with 4,000 tokens costs about $0.0002.

Let a gate ask Jev:

- Code collects the state, Jev answers the questions, and code turns the answers into
  items and decides what happens. The questions and thresholds are in one place.
- Start with a `jev()` helper in the TypeScript gate kit (`internal/gate/kit/gate.ts`),
  so that a protocol 2 gate can call it from `check`, and a test can give fake answers.
  The daemon needs no change for this.
- The first user is `listen-team-review`. Code reads the channel through the Slack API
  and finds the PR links with a regular expression. Jev answers what code cannot, such as
  whether a message asks for a review or only says that a PR merged. Claude runs only
  when a run starts.

## Open questions

- **A declarative gate kind.** Later, a `gate.jev` in the job file: a command that gives
  the state, the questions, and one fixed rule, such as "one item per entry whose answer
  is above 0.7". The rule must stay fixed: `docs/design.md` rejects an expression
  language for filters (Alternative P).
- **Data.** The state goes to TypeSafe, a third party. For `listen-team-review` that is
  the text of Slack messages. Decide what a gate may send, and say it in `cue validate`.
- **Secrets.** `TYPESAFE_API_KEY` for the gate, and a Slack token for the listen gate.
  Today the gate reaches Slack only through Claude's Slack tools.
- **Hostile text.** A message can sway an answer, but it cannot run a tool or write text.
  The worst case is a run that starts or a run that does not. Decide whether that needs
  more than the guard of the run itself.
- **The model version.** An alias such as `jev-latest` can change answers when a new
  release ships. Use a pinned version, such as `jev-1.14.0`, and log the `model` field of
  each answer.
- **Failures.** A failed call must count as a failed check, never as a "no".
- **More proof.** The trial below is small, and the person who wrote the labels also
  wrote the question. Before the build, try more real messages, and hard cases that the
  question's criteria do not name.

## Trial, 2026-11-06

One request to `jev-1.14.0` with 21 messages, one Noul per message: "Does this message ask
teammates to review code or a design?". The state named the channel's custom: teammates
post a link to their own pull request when they want a review. The request sent only the
message text, without authors. A Noul of 0.7 or more counted as yes, 0.3 or less as no.

- **The messages.** 15 real messages from #team-review: 6 review requests and 9 others
  (stand-up notes, links to labs, a dashboard, questions). 6 made-up hard cases: a PR link
  that is not a review request ("merged", "broke staging", "closing", "shipped"), a review
  request without a PR link, and a short one with a link.
- **Jev: 21 of 21 right**, none between the thresholds. The lowest yes was 0.79 (a PR
  title and its link); the highest no was 0.10.
- **A regular expression for PR links: 16 of 21 right.** It was right on all 15 real
  messages, and wrong on 5 of the 6 hard cases: the 4 PR links that were not requests,
  and the request without a link.
- **Cost and time.** 3,281 input tokens, $0.000138 for the whole request, 296 ms. A
  quiet check of `listen-team-review` costs about $0.002 today.
- **Caveat.** The `false` criterion named the same kinds of message as the hard cases
  (merged, shipped, broke, closed), so those cases tested the criteria as much as the
  model.
