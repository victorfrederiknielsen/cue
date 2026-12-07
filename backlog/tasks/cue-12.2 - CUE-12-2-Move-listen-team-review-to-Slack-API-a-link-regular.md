---
id: CUE-12.2
title: 'CUE-12.2: Move listen-team-review to Slack API, a link regular expression, and J'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-12]
---

## Description

Slice 2 of CUE-12: Gates that ask Jev typed questions. The approved documents are `docs/specs/cue-12/` and `docs/specs/cue-12.md`. Build on the code of the slices before this one, as it landed on main.

This slice follows CUE-12 (the `jev()` helper). The design is in
`docs/specs/cue-12/engineering.md`, sections 2 (the listen gate), 4, 5, 6, 8, and 9.

## Scope

Change `contrib/dev-listen/listen.gate.ts` so that the check no longer starts `claude -p`.

- Replace `readSlack` (`listen.gate.ts:47-66`) with a call to `conversations.history` on
  `slack.com/api`, with `fetch` and `SLACK_TOKEN` from `gate.env`. No new dependency. Keep
  the Slack code under 60 lines. The `reactions.get` call keeps its shape.
- Find PR links with a regular expression. A message with no PR link does not go to Jev.
  A message with a link goes to Jev as one Noul: "Does this message ask teammates to review
  code or a design?". The state holds the channel custom and the message text. It holds no
  author name and no user ID. The question is a constant in the gate file.
- Thresholds sit next to the question: 0.7 or more opens an item. 0.3 or less opens none.
  A value between opens none; the gate logs the message id and counts it as "unsure" in the
  check `summary`. The cursor advances, so the message is asked once.
- Caps per check: at most 100 messages per Jev request and at most 5 new items. On a first
  run with no cursor, read only the last 24 hours.
- Cursor: advance `since` only to the last message that the gate fully handled, and only
  after every Jev call for those messages succeeded. A throw leaves the cursor unchanged.
  When a cap cuts the batch, the next check handles the rest and the `summary` counts the
  deferred messages. Dedup lives in the cursor and the item key (the PR URL).
- The item title and data hold the PR link only. Slack text stays out of the run's prompt.
- Job file `listen-team-review.yaml`: add `gate.env` with `TYPESAFE_API_KEY` and
  `SLACK_TOKEN`, add `gate.hosts`, add the Slack token source to the secrets header, remove
  `policy` entries that the run no longer needs, and keep both keys out of `policy.env`.
  Check each of `policy.mcp` and `policy.egress` against what the run still uses.
- Rollback: keep the old `claude -p` gate file for one week after the move. One change to
  `file:` switches back. Create the follow-up task "Delete the `claude -p` listen gate".
- Docs: `contrib/dev-listen/README.md`, the yaml header, and `install.sh` (setup steps for a
  read-only Slack token and both keys). A missing key must fail the check with a clear line.
- Tests: `contrib/dev-listen/listen.test.ts` with `fake.fetch` for Slack and Jev (0.8 gives
  an item, 0.1 none, the middle band none; a throw in the second Jev call leaves the cursor
  unchanged; 150 messages take two checks and lose none; more than 5 yes answers stop the
  cursor after the fifth item). `internal/gate/contrib_test.go` checks that the job lists
  neither key in `policy.env`.
- Proof set: a set of real messages, including messages with no PR link and hard cases that
  the question's criteria do not name, stored in the repository next to the gate so that the
  next change reruns it. The person who writes the question does not write all the labels.

The slice does not merge until these are true:

1. TypeSafe's data terms are accepted. Does TypeSafe keep or train on requests, and may it
   receive the text of #team-review?
2. The proof set is done and Jev passes it.
3. The owner of the Slack token and `TYPESAFE_API_KEY` is named, with a rotation rule.

The gate cost already counts toward `limit.daily_cost` (`internal/daemon/runs.go:140`), so
this slice adds no kit-side cost cap.
