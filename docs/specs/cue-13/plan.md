---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-13: Let the engineering council run spikes

## Why this size
- **reach**: a spike runs code with network, a secret, and possibly a model key. This changes what a council run can do, and the guard and the sandbox decide it.
- **state** does not apply: the task adds no store schema, and old job files stay valid.
- **platform** does not apply: the spike runs on this Mac, and a Linux VM or container is a tool for one spike, not a cue platform.
- **journey** does not apply: no new screens or commands.
- **product** does not apply: the task states the goal and the evidence format, and the open questions are design choices.

One reason gives medium with one `engineering` stage. The positions are likely to conflict (security against the operator), so use 2 rounds.

## engineering
- Personas: security, go-engineer, operator, maintainer
- Focus:
  - Who decides that a spike is needed: the triage plan, or the council chair during the stage.
  - What a spike may run: the commands, the time limit, writes only to `out/`, and how the guard allows this and still denies by default.
  - How a spike gets Linux on a Mac: a local VM or container, or a GitHub runner fallback.
  - Which grants a spike may get: network, a token, a test repository and its cleanup, and a model key with a budget.
  - Where the evidence goes (in the engineering document or in `docs/specs/<task>/spike.md`), and what happens to CUE-7.4.
- Scores:
  - containment: a spike cannot reach more than its grants. 10: every attack input in `internal/guard/attacks_test.go` for spike commands is refused, and writes outside `out/` fail.
  - secret-scope: a secret reaches only the one command that needs it. 10: the grant names one command, and no secret enters the council's own environment or output.
  - cleanup: a spike leaves nothing behind. 10: test repositories, webhooks, and VMs are removed even after a crash or a timeout.
  - evidence: a spike's result is checkable later. 10: the document records the question, the command, the output, and the answer, and a person can rerun it.
  - smallness: the change fits the packages that exist. 10: no new dependency and no new concept beyond a spike grant.

## spec
The spec must cover the guard rules and the policy fields for spike commands, the time limit, the `out/` write rule, and the Linux option. It must cover the grants and cleanup, the evidence format and its place, and the change to spec-draft so that a spec never asks the build to wait for a spike. It must also say how CUE-7.4 gets its spike. Split into two slices: (1) the guard and policy changes with tests, and (2) the council and spec-draft job changes with the evidence format.
