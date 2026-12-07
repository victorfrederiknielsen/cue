---
id: CUE-11.2
title: 'Push: start gate checks from GitHub webhook deliveries'
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: [CUE-11]
---

## Description

Slice 2 of CUE-11: Start gate checks when a repository changes. The approved documents are `docs/specs/cue-11/` and `docs/specs/cue-11.md`. Build on the code of the slices before this one, as it landed on main.

Slice 2 of CUE-11. It builds on slice 1, which adds the measurement columns. The design is
in `docs/specs/cue-11/engineering.md`, sections 2 to 7.

Before the code, the build runs `gh webhook forward` once on a test repository and records
the facts in the spec's notes: the rights it needs, whether it needs an extension, and how
it reconnects after a sleep. If it does not fit, stop and ask the reviewer. Slice 3, a
polling watcher, would then replace this slice.

Scope:

- A fan-out route, `POST /hooks`, next to `POST /hooks/{job}` (`internal/daemon/webhook.go`).
  It verifies the signature once with a forwarder secret that cue makes and keeps in a 0600
  file. It then calls `Deliver` for every job whose `trigger.webhook` filters accept the
  delivery. A bad signature gets the same 404 as every other refusal.
- A forwarder supervisor in `internal/daemon/forward.go`. It starts `gh webhook forward`
  for each entry of the new optional config key `webhooks.forward`, with a fixed argument
  list, no shell, and backoff on restart. `cue webhook forward status` shows its state.
- A resync check, kind `resync`, after a sleep, a daemon start, or a forwarder restart. It
  runs with a random delay of 0 to 30 seconds and at most once per job per 5 minutes. The
  kind is added to `internal/gate/kit/gate.ts`.
- A check cap of 12 webhook checks per job per hour in `dueGate` (`internal/daemon/daemon.go`),
  counted from `gate_checks`. Deliveries over the cap stay pending for the next sweep.
- The sweep: each dev-cue job gets `trigger.webhook` and `every: 30m`. While a forwarder is
  down, the daemon treats `every` as at most 5 minutes for the jobs of its repository.
- `cue stats` shows the missed-event count: interval checks that started a run with
  `announced = 0`.
- Docs: `docs/design.md` (Triggers and webhooks), `README.md`, `AGENTS.md`, and
  `contrib/dev-cue/README.md` with the setup steps.

Security section, with the attack inputs for `internal/guard/attacks_test.go`: a run that
writes to the daemon config, and a run that reads the forwarder secret file. Add to
`webhook_test.go`: a bad signature, a body over 1 MB, a non-JSON body, a replayed delivery
ID, and a forged flood that stays under the cap.

Required tests: the backstop (a change with no delivery still starts a run on the sweep,
also with the forwarder down), sleep, daemon start, flapping, burst, cap, supervisor with a
fake `gh`, and an end-to-end check that starts within 2 seconds of a signed post.

The open questions of the engineering design (1 to 7) apply to this slice.
