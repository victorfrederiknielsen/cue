---
id: CUE-45
title: 'Webhook routing for more than one repository'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

On 2026-11-08 the user asked "Can we run multiple repos?" The forwarder of CUE-11.2
(`webhooks.forward`) brings the deliveries of one repository to the route `POST /hooks`,
and a delivery starts a check of the gates that listen. With two repositories on one
daemon (cue and cue-board ran side by side that week), every delivery would start the
gates of both. The assistant proposed a `repo` key for a job, and no task was filed.

The webhook load is real: 2,771 of 11,259 gate checks in five days came from a webhook,
and 97% of all checks returned "quiet". A delivery for another repository would add
checks that can never find work.

Add:

- `webhooks.forward` takes a list of repositories, with one forwarder process for each.
- A job, or its lifecycle, names the repository that it works on. A delivery starts only
  the gates of that repository.
- The per-hour cap counts for each repository, so one busy repository does not drop the
  deliveries of another (the cap dropped a review twice on 2026-11-08).
- `cue doctor` shows each forwarder and its last delivery.

The rules for deliveries stay: a delivery never reaches an argument, an environment
variable, or a prompt, and every refusal gets the same 404.

## Open questions

- The repository name in a delivery is third-party input. The daemon compares it with the
  validated config and uses it for nothing else.
- Can the daemon also route on the event type, so a push does not start a gate that only
  reads reviews? That would lower the share of "quiet" checks.
- Events for a team without a central server, and claiming a task by assignee, were raised
  on 2026-11-06. Are they in scope here or a separate task?

## Source

The user's sessions and the `gate_checks` table, 2026-11-05 to 2026-11-09.
