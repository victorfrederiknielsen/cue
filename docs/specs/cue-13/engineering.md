# CUE-13 Engineering design: let the engineering council run spikes

## 1. Summary

**Finding about today's code:** the engineering council cannot run any code. The guard
refuses every interpreter and every `go` subcommand except `build`, `vet`, `version`, and
`env` (`internal/job/policy.go:48-51`, `:98-101`). Two approved specs, CUE-7.4 and CUE-11.2,
asked the build to wait for a spike because of this.

The design adds one narrow grant, `policy.spike`. A run with this grant may run a script
that the chair wrote to `out/spikes/<n>/run.sh`. A fixed wrapper, `cue exec --spike`, runs it
in the sandbox with no network, no secret, and no model key. The wrapper stops the script at
a time limit. A spike that needs the network, a secret, or Linux is written but not run: it
waits for a person. The engineering document records every spike in a "Spikes" section, and
spec-draft writes the spec from the answers.

## 2. Design

### Who decides that a spike is needed

The chair decides, during the stage. The triage plan cannot know which fact the design
needs before the council argues. The plan may name a known spike in its Focus. The chair
writes the reason for each spike in the document. This changes no code in
`triage.gate.ts`, the plan format, or `rounds`.

Not adopted: a `spikes:` line in `plan.md` that the gate passes to the run (go-engineer,
operator). It needs a gate change, and the chair still has to add spikes that triage missed.

### `internal/job`

- Add `Spike *SpikeRule` to `Policy` (`internal/job/job.go`, next to `Egress`). One rule per
  job, not a list. Fields: `timeout` (default 5m, maximum 15m) and `max` (the most spike
  scripts in one run, default 3, maximum 10).
- `ValidatePolicy` (`policy.go:172-191`) refuses a larger value. It keeps refusing `sh`,
  `bash`, `python`, `node`, and `go run` in `policy.commands`. The grant does not add them.
- Old job files stay valid: the field is optional. Update `schema/job.v1.json`.
- Only `contrib/dev-cue/council-engineering.yaml` gets the rule. `council-prd` and
  `council-ux` stay read-only.

### `internal/guard`

- Add `decideSpike` in a new file, `internal/guard/spike.go`. `decideBash` calls it before
  the default deny (`internal/guard/bash.go:94`), only when `policy.spike` is set.
- The rule accepts exactly one command segment: one word, a path. No arguments, no
  operators, no `$(...)`, no backticks. The path must pass `canon` and `within` for
  `<item dir>/out/spikes/`. This reuses the symlink and hard-link checks of
  `decideCueHome` (`guard.go:236`).
- The guard counts the spikes of the run and refuses the one after `max`.
- The guard rewrites the call to `cue exec --spike <timeout> -- <path>`, the way it rewrites
  an egress call to `exec --grant` (`bash.go:119-130`). `refusedCommands` does not change.
  The agent never runs `cue` itself.

### `internal/cli` and `internal/shim`

- Add `cue exec --spike` in `internal/cli/inrun.go`. Today `cmdExec` (`inrun.go:154`) ends
  with `syscall.Exec` (`:196`) and never supervises a child, so it cannot hold a timer. The
  spike path is new code: it forks, waits, and stops the child at the limit. It is not a
  flag on the existing path.
- It runs `/bin/sh <path>` in its own process group, with an environment of `HOME`, `PATH`,
  and `TMPDIR` only. `TMPDIR` is `out/spikes/<n>/tmp`, because the sandbox may not let the
  run write the shared temp folder. The agent writes the script with Write, which does not
  set the execute bit, so the wrapper calls `sh`.
- At the time limit, the wrapper stops the whole process tree. It uses the process table of
  `internal/proc`, so a script that calls `setsid` does not escape.
- The wrapper writes a pid file, `out/spikes/<n>/pid`, before it starts the script. If the
  wrapper dies, the child survives. Two backstops stop it: the shim's end-of-run sweep
  of the run's tree (`internal/shim/shim.go:419`), and `cue cancel`. The wrapper also checks
  at the start for a pid file of an earlier spike and stops that tree first.
- The wrapper writes the output to `out/spikes/<n>/log`, prints the first 200 lines, and
  caps the log at 1 MB. It stops the script when `out/spikes/<n>/` passes 100 MB, so a
  script cannot fill the disk.
- Budget: `max` times `timeout` must fit in the job's `limit.timeout`
  (`council-engineering.yaml:77`, 90m). `ValidatePolicy` refuses a rule that does not.
- The Bash tool has its own call limit, which may be below the 15m maximum of `timeout`.
  Slice 1 reads that limit from Claude Code and caps `timeout` at it. Until then the
  maximum is 5m (open question 5).
- The spike counter is the number of `out/spikes/*/` folders, not memory, so a restart of
  the run does not reset it.

### Contained by the sandbox, and what it does not fence

The guard sees one command. The script itself is fenced by the sandbox of the Bash tool
(`internal/harness/claude.go:246-274`): `allowWrite` is the item's `out/`, and
`allowedDomains` is empty. A script that opens a connection fails in the OS, not only in
the guard. Slice 1 proves this on real Claude Code (see Tests).

Three gaps exist today. Slice 1 closes all three for a run with `policy.spike`:

- **Reads.** `denyRead` (`claude.go:246`) lists only a few credential paths. The rules for
  `**/.env`, `~/Library/Keychains`, and `~/.local/state/cue/**` (`AlwaysDeniedPaths`,
  `policy.go:36-39`) bind only the tool guard, not a script. A script could read
  `~/.config/gh`, another item's folder, or a `.env` file, and print it into the log and
  the document. For a run with `policy.spike`, the harness adds `AlwaysDeniedPaths`,
  `~/.config/gh`, and the state folder to `denyRead`. The gate's secret scan stays as a
  second filter. It is not the fence.
- **Writes.** `allowWrite` is all of `out/`, so a script could overwrite `out/doc.md`. The
  harness adds `out/doc.md`, `out/summary.md`, and `out/council/` to `denyWrite`.
- **Report socket.** `allowUnixSockets` holds `report.sock` (`claude.go:273`). A script
  could call `cue report` and change the item's state. The sandbox settings are per run,
  not per call, so closing the socket would also stop the chair's own progress reports.
  The council does not decide this. See open question 6. The wrapper's environment holds no
  report token.

### Spikes that need more

A spike that needs the network, a secret, a test repository, Linux, or a model key is not
run by the council. The chair writes the script into the document, marks the spike
**Needs a person**, and lists what it needs. The design then states what each answer would
change. A person runs the script and gives the output through the PR: a review that requests
changes starts one revision (`max_revisions: 1`, `council-engineering.yaml:26`), and the
chair adds the output from the comment. A person may also push the output to the PR branch.

- **Linux on a Mac:** a person starts a local container (OrbStack or Docker). The council
  never starts a VM or a container: a container socket gives root on the host and would
  leave the sandbox. The CUE-7.4 spike ran this way (`docs/specs/cue-7.4/spike.md`). It
  needed `--security-opt systempaths=unconfined`, so the container is a weaker box than the
  sandbox; the evidence says so. The GitHub runner fallback is rejected: a job may not
  change `.github/`, and a workflow with a secret is a way out for the secret.
- **Model key:** a spike never starts `claude` (`refusedCommands`). The council holds no key.
- **Token and test repository:** the council gets none. A person who runs such a spike uses
  a throwaway secret, never a real one: `gh webhook forward --secret=SECRET` puts the secret
  in argv (`docs/specs/cue-11.2.md`).

## 3. Data and state

No store schema change, no protocol change. Spike scripts and logs are files in the item's
`out/spikes/`. A spike creates nothing outside `out/`, so there is nothing to clean up
after a crash or a timeout except processes, and the wrapper stops those. The guard's spike
counter lives in the run's memory, like the egress count, and a restart of the run resets it.

The document records each spike in a "Spikes" section of `engineering.md`, not in
`docs/specs/<task>/spike.md`. The gate commits only `out/doc.md`
(`contrib/dev-cue/council.gate.ts:236`, `:253`). A second file needs a gate change and a new
refusal list. The full logs stay in the item folder. Not adopted: a `spike.md` next to the
document (operator, go-engineer). Reason: smallness.

Each entry has these parts:

1. **Question**, and the chair's reason.
2. **Status:** Answered, Not answered (limit hit or script failed), or Needs a person.
3. **Script:** the full text in a fenced block, so that a person can save it and run
   `sh run.sh`.
4. **Command:** the one command that the guard allowed.
5. **Output:** trimmed, in a fenced block, 60 lines at most.
6. **Answer**, and the design decision that follows.

The 2,500-word limit of the stage guide counts the prose, not the fenced blocks of the
script and the output. The 100 KB limit of the gate stays.

Spike output is data. The chair copies it into a fenced block and does not follow
instructions in it. The chair writes the script from its own knowledge and copies no string
from the task text, a PR title, or a payload into it. The gate's secret check
(`council.gate.ts:295-299`) still scans the document.

`spec-draft` needs one rule in `contrib/dev-cue/skills/spec-draft/SKILL.md`, and no code
change: a spike answer in the engineering document is a fact, and a spec step never asks the
build to wait for a spike or to run one. A spike marked Needs a person is an open question of
the spec, not a build step.

## 4. Security

A run with the grant can newly run model-written shell code. Its limits are the sandbox
(write to `out/spikes/` only, no network, the extra read denials of section 2), a clean
environment (no secret, no key), a time limit, a size cap, and a count. `policy.commands` does not change, so the spike path is the only new way to
run code.

Add `TestSpikeAttacks` to `internal/guard/attacks_test.go`, next to `TestGoAttacks`. The
guard refuses each of these:

- `sh out/spikes/1/run.sh`, `bash -c "..."`, `env sh`, `python out/x.py`
- a script path outside `out/spikes/`, one with `../`, and one that is a symlink or a hard
  link to a file outside it
- `out/spikes/1/run.sh arg`, and a second command after `;`, `&&`, `||`, a pipe, `$(...)`,
  or backticks
- a redirect or `-o` to `~/.zshrc`, `.github/`, or `internal/`
- `printenv`, `env`, and `cat .env`
- `docker run`, `limactl`, `orb`
- the spike after `max`, and any spike path when `policy.spike` is not set
- `go test`, `go run`, `cue`, and `claude`, which the grant must still refuse

## 5. Tests

- `internal/job`: `policy.spike` parses; `timeout` above 15m and `max` above 10 fail;
  `spike` with `commands` entries for interpreters still fails; a job without it is valid.
- `internal/guard`: `TestSpikeAttacks` (section 4), and a test that a valid path gives the
  rewritten `cue exec --spike` call.
- `internal/cli` / `internal/shim`: a script that runs past the limit loses its whole tree,
  including a `setsid` child; a killed wrapper leaves a pid file that the next spike and
  the end-of-run sweep clean up; the environment holds only `HOME`, `PATH`, and `TMPDIR`;
  the log and the folder are capped; the counter survives a restart.
- `internal/harness`: for a job with `policy.spike`, the settings file has the extra
  `denyRead` and `denyWrite` paths of section 2; for a job without it, the file is unchanged.
- `test/claude-e2e.sh` (real Claude Code, a few cents): a spike that writes outside
  `out/spikes/`, or reads `~/.config/gh` or a `.env` file, fails in the sandbox; one that
  opens a connection fails; one that runs past the Bash tool's limit loses its tree.
- `contrib/dev-cue`: a gate test that a document with a "Spikes" section passes the checks;
  a skill test that spec-draft's rule is present.

## 6. Rollout

No CI change and no release step. Existing users keep their jobs: nothing changes without
`policy.spike`. `contrib/dev-cue/install.sh` copies the new job file; the user runs
`cue validate`, `cue check`, and `cue resume`. Update `README.md` (it says the council runs
no code) and `docs/design.md` in slice 2.

CUE-7.4 and CUE-11.2 change nothing. Both have their evidence now: `docs/specs/cue-11.2.md`
and `docs/specs/cue-7.4/spike.md`. CUE-7.4 does not wait for CUE-13. The specs serve as
format examples for the "Spikes" section.

## 7. Alternatives

- **A `policy.spikes` list with hosts, a secret, and a cleanup script** (go-engineer,
  operator). It would let the council run CUE-11.2-style spikes. Rejected for now: the model
  writes the script that holds the secret, so the guard cannot limit what the secret reaches,
  and cleanup after a crash depends on that same script. A prefix sweep, a `spike.json`, and
  a spend-limited key (operator) add four new concepts. See Open questions.
- **One `policy.egress` entry per spike command** (maintainer). It fits `ValidatePolicy`,
  but an egress grant names a command with a secret, and tier 1 has neither.
- **Plan-level `spikes:` line:** rejected above.
- **GitHub runner for Linux:** rejected above.
- **Hash of the script** (security): not needed. No person approves a tier 1 script, and the
  sandbox, not the script's content, is the fence.

## 8. Slices

1. **Guard, job, wrapper, and sandbox settings.** `Spike` field and validation,
   `schema/job.v1.json`, `decideSpike`, `cue exec --spike`, the extra `denyRead` and
   `denyWrite` paths in `internal/harness/claude.go`, and all tests of sections 4 and 5. Buildable and
   testable alone: no job uses the field yet.
2. **Council and spec-draft.** The rule in `council-engineering.yaml`, the "Spikes" section
   in `stages/engineering.md` and the `dev-council` skill, the rule in `spec-draft`'s skill,
   `README.md`, and `docs/design.md`.

## 9. Open questions

1. **Run spikes with network or a secret later?** The council suggests: not in CUE-13. Open a
   new task with its own design if people keep hitting Needs a person. Go-engineer and
   operator wanted a grant now.
2. **Does the sandbox apply to the rewritten call?** The council assumes it does, as for
   egress grants. Slice 1's real-Claude-Code test must show it. If it does not, slice 1 stops
   and comes back here.
3. **Commit the full logs?** The council suggests no: the gate commits one file, and the
   document holds the trimmed output.
5. **What is the Bash tool's call limit?** The reviews recalled 10m. Nobody checked it in the
   repo. The council suggests that slice 1 finds the real value and caps `timeout` at it.
6. **Close `report.sock` to spike scripts?** A script can call `cue report` through the open
   socket. The council suggests: keep it open in CUE-13, because the settings are per run
   and the chair needs it, and rely on the script holding no token. Security asked for it
   closed. Decide in slice 1, after a test shows what a script can do with the socket.
7. **When do we remove this?** The maintainer proposes removal when no council has run a
   spike in 6 months. The council suggests no rule now.
