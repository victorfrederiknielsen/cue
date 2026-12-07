---
id: CUE-45.2
title: 'Webhook routing: status display and fairness proof'
status: Done
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-45]
---

## Description

Slice 2 of CUE-45: Webhook routing for more than one repository. The approved documents are `docs/specs/cue-45/` and `docs/specs/cue-45.md`. Build on the code of the slices before this one, as it landed on main.

This slice follows slice 1 (`CUE-45`: the `repo` key and routing). It needs the
`deliveries.repo` column from slice 1. It covers the sections "internal/daemon and
internal/cli: status", "The gate input", "Fairness", and "Tests" of
`docs/specs/cue-45/engineering.md`.

Add `Store.LastDeliveryAt(repo)`. It reads `MAX(at)` from `deliveries` where `repo` matches
and the status is `pending`, `gating`, `accepted`, `filtered`, or `unrouted`.
`ForwardEntryView.LastDelivery` (`internal/daemon/forward.go:71`) falls back to it when the
memory value is zero, so the last delivery survives a restart.

`cmdDoctor` (`internal/cli/system.go:214`) reads `GET /webhook/forward` and prints one line
for each forward entry, with the words of `cue webhook forward status`
(`internal/cli/webhook.go:29`). An entry that is invalid, down, or backing off, and a job
whose `repo` is in no entry, make `cue doctor` fail. A silent forwarder, and a job without
`repo` on a daemon with two or more entries, give a warning. `cue validate` warns when a
job `repo` is in no entry, and when a job sets both `vars.repo` and `trigger.webhook.repo`
with different values. A warning never stops a job from loading.

Add `repo` to each delivery in the gate input (`internal/gate/gate.go`, `ClaimDeliveries` in
`internal/daemon/runs.go:105-114`). The value comes from the `deliveries.repo` column, which
holds the config value. It is an additive field.

Tests: a golden output for `cue doctor` with one entry up, one backing off, and a job whose
`repo` is in no entry. A restart test: `LastDeliveryAt` gives the last delivery after a new
daemon starts on the same store. A fairness test, copied from `push_test.go:325` for A: a
delivery every 5 seconds for an hour, then one delivery for B. B's check starts at once and
B gets no `queue full`.
