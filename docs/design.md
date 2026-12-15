# cue design

This document records how cue works and why. The README has the summary; this is the
detail: the work-item model, the guard, the shim, recovery, and the alternatives that were
rejected.

## Goals

- Start a skill when a trigger fires and a gate reports work items.
- Track every item and deliver it **at least once**. When cue cannot tell whether an
  item's side effects happened, send the item to you, not to a retry.
- Every path that returns an item to work uses up an attempt or has a stated reason not
  to, and every such path has a limit. Every crash case has a row in the transition table.
- **Contain runs with a guard that decides every tool call before it runs, denies by
  default, and fails closed**, backed by the sandbox for Bash and by permission rules for
  file tools.
- Keep credentials out of the agent. Grant a secret to one approved call only.
- Prove at the start of every run that its containment is loaded.
- One owner for each run's lifecycle: its shim.
- Survive daemon restarts, shim loss, reboots, harness failures, and sleep without losing
  or silently repeating work. Make a dead daemon visible without false alarms.
- One inbox, one reference grammar, one key map with one meaning per key.

### Non-goals (version 1)

- Remote ingress that cue runs itself. Webhooks reach the local listener through a tunnel
  that you run (see Triggers and webhooks).
- Harnesses other than Claude Code (and `exec` for trusted commands).
- Linux, servers, more than one user, a web UI.
- Exactly-once delivery.

### Constraints

- Local first, on one developer's machine (macOS).
- Go. One `cue` binary whose roles are subcommands.
- Built in-house. Forkable open-source libraries are fine: Bubble Tea, `modernc.org/sqlite`.
- The entrypoint of every job is a skill with arguments. cue owns triggering, gating,
  work tracking, concurrency, and containment.

## Claude Code behaviour that shapes the design

Tested with Claude Code 2.1.318.

- A `PreToolUse` hook sees **every** tool call: Bash, Read, Grep, Glob, WebFetch, MCP,
  Skill, and Agent, also inside skills, subagents, and nested subagents. A deny stops the
  call. The hook gets the run's environment, `agent_id`, and `tool_use_id`.
- A hook that exits 1 **fails open**. Only exit code 2 or a deny decision blocks.
- A settings file with one invalid key is **dropped without an error**. The run then has
  no hook and no sandbox.
- The sandbox contains **Bash only**: network, writes, and reads. Read, Grep, Glob, and
  WebFetch run in the harness process and go around it. Permission deny rules do stop
  Read, Grep, and Glob.
- `sandbox.credentials.envVars` entries `{"name": …, "mode": "deny"}` hide a variable
  from Bash. Without them, Bash sees every secret in the environment.
- With `allowUnsandboxedCommands: false`, a request to leave the sandbox is refused.

- A hook can rewrite a call's input (`updatedInput`); cue uses this to grant a secret to
  one approved call.
- A hook that times out fails open, the same as a hook that exits 1.

## Design

### Overview

```mermaid
flowchart LR
  subgraph triggers
    T1[interval / cron]
    T2[manual]
    T3[webhook]
  end
  T1 & T2 & T3 --> G{gate<br/>one at a time per job}
  G -- "items, gone, reopen, cursor (CAS)" --> I[(items)]
  I -- "ready items, free key" --> S[cue shim]
  S -- "probe first" --> H[harness: sandbox for Bash,<br/>permission rules for files,<br/>no secrets in env]
  H -- "every tool call" --> GU[cue hook: guard<br/>default deny, fail closed]
  GU <--> S
  S -- "journal + exit record" --> RD[run dir]
  RD --> D[cue daemon]
  D --> API[control API]
  API --> TUI[TUI] & CLI[CLI] & N[notifications]
  W[cue watchdog] -. heartbeat .-> D
```

| Role | Command | Started by |
|---|---|---|
| Client | `cue`, `cue <command>` | you |
| Daemon | `cue daemon` | launchd (`KeepAlive`, `AbandonProcessGroup: true`) on macOS; `cue-daemon.service` (`Restart=always`, `KillMode=process`) on Linux |
| Shim | `cue shim <run>` | the daemon for runs and replies; the client for attaches |
| Guard | `cue hook` | the harness, before every tool call |
| Grant | `cue exec` | an approved command that needs a secret |
| Watchdog | `cue watchdog` | launchd, every 5 minutes (macOS); `cue-watchdog.timer`, every 5 minutes (Linux) |

### Work items

| Status | Meaning | Terminal |
|---|---|---|
| `preparing` | The gate's `prepare` hook has not finished (protocol 2 gates with hooks). Not dispatched. | no |
| `ready` | Waiting for a run. `next_at` may delay it. | no |
| `in_flight` | Given to a run. The skill has not started on it. | no |
| `started` | The skill reported `started`. It may have side effects. | no |
| `waiting` | The skill asked you a question about it. | no |
| `unsure` | It may or may not have had its side effects. You decide. | no |
| `stuck` | It used up its attempts or its harness requeues. | no |
| `done` | Reported done. | yes |
| `gone` | The gate said the work no longer exists. | yes |
| `dismissed` | You dismissed it. | yes |

An item has two counters: **attempts** (item failures, limit `max_attempts`, default 3)
and **requeues** (returns without fault: cancels and harness failures, limit
`max_requeues`, default 5). Either limit makes the item `stuck`.

**Transitions.** Each row is an event; each column is the status before it. A dash means
no change.

| Event | `in_flight` | `started` | `waiting` | `unsure`, `stuck` | `ready` |
|---|---|---|---|---|---|
| Skill reports `failed <item>` | `ready`, attempt + 1, backoff, error stored | same | — | — | — |
| Skill reports `done <item>` | `done` | `done` | — | — | — |
| Run ends `done` | `ready`, attempt + 1 (`unreported: ready`) or `done` (`unreported: done`) | `unsure` | — | — | — |
| Run ends `failed` (item class) | `ready`, attempt + 1, backoff | `unsure` | — | — | — |
| Run `canceled`: you, timeout, budget | `ready`, requeue + 1 | `unsure` | — | — | — |
| Harness failure | `ready`, requeue + 1 | `unsure` | — | — | — |
| Daemon restart, shim alive | — | — | — | — | — |
| Daemon restart, shim gone, exit record | the row for that exit | | | | |
| Shim lost, or machine rebooted | `unsure` | `unsure` | — | — | — |
| Laptop sleeps | — (timeouts count awake time) | — | — | — | — |
| Gate reports the source ID gone | run sees it; at run end `gone` | run sees it; at run end `unsure`, marked gone | `gone` | stays, marked gone | `gone` |
| Gate reports the source ID with `reopen` | — | — | — | `ready`, counters reset | — |
| `waiting_ttl` passes (default 7 days) | — | — | `unsure` | — | — |
| You retry | — | — | — | `ready`, counters reset | — |
| You dismiss | — | — | `dismissed` | `dismissed` | `dismissed` |
| A reply answers it | — | — | `in_flight` in the resumed run | — | — |

`reopen` also applies to terminal items: a `done`, `gone`, or `dismissed` source ID that
the gate reports with `"reopen": true` becomes a new `ready` item.

**Items of a gate with hooks** (protocol 2, `prepare` or `ended`) have a folder for each
generation, and these transitions change. See "Protocol 2 gates" for the hooks.

| Event | Before | After |
|---|---|---|
| The gate reports a new source ID | — | `preparing` (gate with `prepare`) or `ready`, generation 1 |
| `prepare` succeeds | `preparing` | `ready`, attempts reset |
| `prepare` fails, attempts left | `preparing` | `preparing`, attempt + 1, backoff |
| `prepare` fails, no attempts left | `preparing` | `stuck`; `ended` runs (reason `stuck`) |
| The gate reports it gone, or you dismiss it | `preparing` | `gone` or `dismissed`; `ended` runs |
| Any path to `done`, `gone`, or `dismissed` | any | the same; `ended` runs once no run holds the item |
| The gate reopens it, or you retry it, while its folder is still there | `unsure`, `stuck`, terminal | the status stays; the reopen waits; `ended` runs (reason `reopened`); then the next generation starts as `preparing` or `ready` |
| A gone report or a dismiss reaches a reopen that waits | — | the reopen is dropped; `ended` keeps the new reason |
| A request (see "Revisions") reaches an item that already has a row for it | any | only `last_seen` of the row changes (step 1) |
| A request reaches a `done`, `unsure`, or `stuck` item, and the job's queue is full | `done`, `unsure`, `stuck` | no row; the commit keeps the cursor, and the gate reports the request again (step 2) |
| A request reaches a `done`, `unsure`, or `stuck` item, and the count of `used` rows for the item and scope is below `max_revisions` | `done`, `unsure`, `stuck` | the row is `used`; the next generation starts as a reopen does, with `request` and `revision` set, and `pr_link` kept; or it waits for `ended` in `pending_request` (step 3) |
| A request reaches such an item, and the count is at `max_revisions` | `done`, `unsure`, `stuck` | the row is `refused`, reason `limit`; the item does not change (step 4) |
| A request reaches a `dismissed` or `gone` item, or an item that is no longer stored | `dismissed`, `gone` | the row is `refused`, reason `ended`; a dismiss is your stop (step 5) |
| A request reaches an open item, or one with a reopen that waits | `preparing`, `ready`, `in_flight`, `started`, `waiting` | the row is `pending`; each later commit of the job takes the oldest `pending` row of each item that is then `done`, `unsure`, or `stuck` through steps 2, 3, and 4 (step 6) |
| A gone report or a dismiss drops a reopen that holds a request | — | the row is `refused`, reason `ended` |
| `prepare` replies `refused` for a revision generation | `preparing` | `done`; the row is `refused` with the reason of the reply, so it does not count; `ended` runs (reason `refused`); `pr_link` and the attempt count stay |
| You retry a revision generation | `stuck` or `unsure` | the same generation with the same request; no row is added |
| You retry | `preparing` | `prepare` runs now |
| You retry | `stuck` or `unsure` with a prepare result | `ready`, same generation |
| `ended` fails 5 times | — | the status stays; an inbox row; `R` runs it again; `cue item clean` gives up |
| A raise passes a counter limit | — | `stuck`, with the reason "counter <name> for <scope> reached <limit>" (see "Counters") |

Each hook result commits only when the item has not changed since the hook started, so a
dismiss during `prepare` wins. `ended` runs at most once per generation.

The rules behind the table:

1. **Nothing loops without a limit.** Item failures count attempts; cancels and harness
   failures count requeues. Both end in `stuck`.
2. **Per-item failure.** `cue report failed <item> "<reason>"` charges only that item. A
   run-level failure charges only the items the skill did not report.
3. **Doubt goes to you.** `started` items of an ended run, and every `in_flight` item of
   a lost shim or a rebooted machine, become `unsure`. A `gone` report marks an unsure or
   stuck item but does not clear it.
4. **Deduplication.** cue ignores a source ID it tracks in any status other than `ready`,
   unless the gate sends `reopen`. After the item ends, cue keeps it for `keep_runs`
   (30 days) from the later of its end and the last check that reported it again. A gate
   that reports a done item on every check does not see it come back as new. A manual
   run asks before it repeats a done item.

   **Run folder retention.** Housekeeping removes a run folder when its run ended more
   than `keep_runs` ago, by `runs.ended`, not by the folder's modification time. It keeps
   the folder of a running run and a folder with no run row, and logs the second kind once
   for each daemon start. It removes only a real folder with a run ID as its name, never a
   link. Each delete writes one line to `daemon.log` with the size. The usage backfill runs
   before the first prune, so every ended run has a usage record before its `events.jsonl`
   can go. After the prune, `cue show run:x` still shows the run row, audit, chain,
   processes, and token use, because they live in the store. The guard does not cover a
   gate, so a gate can still delete a remote branch with its own token.

   **`cue clean`.** `cue clean` lists and deletes run, item, and orphan folders through the
   control API (`GET /clean`, `POST /clean`). An orphan is a run folder with no run row. The
   request holds kinds and IDs, never paths: the daemon checks each ID, builds the path, and
   checks the entry again at delete time. It skips a run that started, an orphan that got a
   row, and an item that took its folder back. An item with a pending ended hook is listed
   with the hint `cue item clean item:<id>` and stays. `cue clean` does not touch remote
   branches. `sweepItemFolders` logs each folder that it removes.
5. **Gate commits are atomic and ordered.** One gate check per job runs at a time. Its
   items, gone list, reopen list, and cursor commit in one SQLite transaction, with a
   compare-and-swap on the cursor version that the check read. When the job's queue
   overflows, the same transaction keeps the old cursor (see "Keys and concurrency").
6. Backoff after a failure: 3m, 6m, 12m, up to 1h.

### Job

A job is one YAML file in `~/.config/cue/jobs/`, checked against a published JSON Schema.

```yaml
# yaml-language-server: $schema=https://…/cue/job.v1.json
version: 1
description: Reviews each PR that a teammate posts in the channel.   # one line, at most 200 characters
skill: review-pr
args: "{channel}"            # vars and params only; item data is in $CUE_INPUT
vars: { channel: C0123456789 }
cwd: ~/code/acme

trigger:
  every: 3m                           # or: cron: "0 7 * * 1-5"
  # webhook: { secret: github-hook, signature: github, events: [pull_request] }

gate:
  command: [pr-gate, "{channel}"]
  timeout: 2m                         # shorter than the trigger interval

harness: claude-code
permission: auto                      # auto | ask | plan

policy:                               # harness-neutral; the guard enforces it
  read: ["./**"]                      # default: cwd only
  write: []
  commands: ["gh pr view", "gh pr diff"]
  skills: [dev:review]
  agents: [general-purpose]           # subagent types the run may start
  repos: ["acme/web", "acme/api", "acme/docs"]   # every gh call, read or write
  egress:
    - command: "gh pr comment"
      secret: GH_TOKEN                # granted to this call only, through cue exec
    - command: "gh pr review"
      secret: GH_TOKEN
    - mcp: slack.send_message
      channel: C0123456789
  web: []                             # WebFetch domains; WebSearch is egress and off unless listed
  hosts: [api.github.com, slack.com]  # sandbox network for Bash
  max_egress: 3                       # outbound calls per item
  env: [GH_TOKEN]                     # names; the sources are in config.yaml (see "Secret sources")

limit:
  key: "{channel}"                    # an item's own key takes precedence
  max_runs: 1
  max_items: 20
  max_attempts: 3
  max_requeues: 5
  unreported: ready
  waiting_ttl: 7d
  timeout: 20m                        # awake time
  max_cost: 1.00                      # USD per run; or max_tokens
  daily_cost: 5.00                    # USD per job per local day; or daily_tokens
  priority: normal                    # high | normal | low: the order in the queue
  max_queue: 50                       # ready items; a full queue skips the gate check
  counters: {fixes: 3}                # optional: the limit of each named gate counter (see "Counters")
```

A **model gate** replaces `command` with a model, a prompt, and read-only tools:

```yaml
gate:
  model: haiku
  prompt: |
    List the PRs in Slack channel {channel} posted after {cursor.slack_ts}
    that have no "pr-open" reaction yet. Use the PR URL plus ":opened" as the item ID.
  tools: [mcp.slack.read_channel, mcp.slack.get_reactions]
  max_turns: 4
```

**Manual jobs** declare params and the source ID of the item a manual run makes:

```yaml
params:
  pr: { required: true, pattern: "^https://github.com/acme/.+/pull/\\d+$" }
args: "{pr}"
item_id: "manual:{pr}"
```

**Job state** has three parts:

| Part | Values | Set by | Cleared by | Blocks |
|---|---|---|---|---|
| `paused` | flag | you (`p`, `cue pause`); every new job | only you (`u`, `cue resume`) | checks and runs |
| holds | set of `harness`, `budget`, `failures` | cue, each with a reason and time | its own cause, or you (`h`, `cue hold clear`); a raise of the job's `limit.daily_cost` in the Settings screen calls `POST /jobs/{job}/holds/budget/release` | checks and runs |
| conditions | set of `invalid`, `failing` | cue | its own cause | nothing (shown and in the inbox) |

- **`invalid`**: the file does not validate. cue goes on with the last valid version. A
  new job that was never valid cannot run.
- **`failing`**: 5 failed gate checks in a row. Checks go on with backoff up to 30m.
- A job checks and runs only when `paused` is clear and the holds set is empty. Clearing
  one part never changes another.
- **Hold causes:** `harness` clears when the harness probe passes; `budget` at the next
  local day; `failures` (3 item-class failed runs in a row) when a run ends `done`.
  `cue hold clear job:<name> <hold>` clears one by hand and says what it does.
- **Manual `n` on a paused job** asks "run once anyway?". It refuses while the job has a
  `harness` or `budget` hold. The item it makes carries a `once` mark: the queue starts it
  although the job is paused. The run that claims it clears the mark, so a retry of the
  item waits for `cue resume`. Every manual item also ignores the `failures` hold.

**Validation.** `cue validate` checks the schema, templates, params, and policy, and prints
the rendered prompt, the guard rules, the permission rules, the sandbox profile, and the
environment. It refuses: an egress command outside `egress`; wildcard verbs (`gh *`);
general shells and interpreters; `gh api`, `curl`, `wget`, `nc`; nested harnesses
(`claude`, `codex`); every `go` subcommand except `build`, `vet`, `version`, and `env`
(without `-w` or `-u`); a `gh` rule without `policy.repos`; `bypassPermissions`.

**Global config** is `~/.config/cue/config.yaml`: `max_runs` (4), `max_gates` (2),
`max_runs_per_hour` (0, off), `daily_cost` (20.00), `notify` (`grouped`), `catch_up`
(`one`), `keep_runs` (30d), and `harnesses.claude-code.version`. See "Keys and
concurrency" for the first three.

The daemon reloads six of these keys without a restart: `max_runs`, `max_gates`,
`max_runs_per_hour`, `daily_cost`, `notify`, and `keep_runs`. Each tick, `reloadJobs` also
stats `config.yaml`. When its modification time changed, it reads the file with
`config.LoadChecked` and applies `config.Live` to the config snapshot. The snapshot is an
`atomic.Pointer[config.Config]`: one dispatch takes one snapshot, so it never sees half a
change. `path`, `harnesses`, `webhooks`, and `secrets` stay as they were at start. A file that
does not decode keeps the last good snapshot; the daemon logs the error and `GET /status`
shows it as `config_error`. `config.Load` still drops the error and gives the defaults, for
the callers that run without a daemon.

**Settings screen.** The TUI changes a value in the file that holds it, with no override
store. `internal/settings` holds the table of the rows that the app edits (key path, type,
check, default, and whether a raise needs a confirm), and a drift test that fails when a field
of `job.Job`, `job.Limit`, `job.Trigger`, `job.Gate`, or `config.Config` is on neither the
table nor the list of fields that stay in the file. The YAML writer replaces the bytes of one
value in the original text, so comments, key order, and other fields stay as they were. It
refuses a file that it cannot splice (a flow mapping parent, a block scalar, an anchor, a
value over several lines) and decodes the result, which must equal the old document with the
one change. `settings.Save` checks the file hash that the form read, loads the new bytes with
the loader of `cue job` load (`job.LoadBytesIn`) or `config.ParseChecked`, and writes with
`lifecycleinstall.Apply`, which checks the hash again before the rename.

A save classifies the job into a `Target`, a list of files in write order: `Plain` (the job
file), `Sourced` (the `<job>.job.ts` source, then the rendered job file), `Installed` (the file
in the install folder, then the copy in the jobs folder), `InstalledSourced` (the source and the
YAML in the install folder, then the copy), and `Lifecycle` (the lifecycle file in the install
folder, then the copy). The install folder comes from the install record (see "Lifecycles").
`internal/settings/jobts.go` is a small lexer, not a TypeScript parser. It reads the `job({...})`
literal of a source and edits one number, one string, or one list of strings in place. It places
comments, strings, template literals, and regular expressions, and it runs no code. A value that
code computes is `set in code`, and the lexer never changes it. When it cannot place a token, or
finds no single `job({...})` call, every row of the job is `set in code`.

For a kind other than `Plain`, three base checks run before any render and before any write that
reads an install folder: the file in the install folder equals the installed copy, byte for
byte; the sources match their last render (`job.SourceChangedIn` on the YAML that the save
read); and each path of the `# source` header is relative, has no `..`, and resolves inside the
folder. They stop a run that planted a change in an install folder, which is often a clone and a
run's `cwd`, from making the next save render planted code or copy a planted policy. After the
checks, the save uses the bytes in memory. A save that changes a source writes the new source,
renders it with `gate.RenderJobFile` (`TrustSource` off, no secret in the environment), and runs
two render checks: the modules that the render loaded, plus the source, equal the files of the
old header without the gate file, and the old job with the one value set must equal the new
render with `reflect.DeepEqual`, both loaded with the same lifecycle. A failed check, a failed
render, or a failed write after the render writes the old source back. The render runs code that
the user wrote, in the TUI process, with the permission model of Node 22 and no network. The
remaining risk is a file that a run swaps during the render: the module check refuses the save,
but the swapped code ran once.

The TUI process writes, not the daemon: a launchd daemon cannot read `~/Documents`. Before
the rename, the TUI sends the new file hash in the body of `POST /reload`
(`{"announce": {"<file>": "<hash>"}}`); after it, the TUI calls `POST /reload` again. On each
load, the daemon compares the values of the table rows with the last load and logs one
`setting <key> <old> → <new> in <file> (<by>)` line for each change. `<by>` is `tui` when the
announced hash matches the loaded file, and `file` otherwise. A job's line goes to its gate log
(`cue logs job:<name>`); a global line goes to the daemon log. The five rows that widen a run
compare the full text of each entry (`settings.JobLogValues`). A list logs `+entry` and `−entry`,
so a swap of two entries shows, and `permission` and `cwd` log `old → new`. A secret shows by
name, and an MCP server shows by name, command, and a short fingerprint of its arguments, never
its `env`.

**Rows that widen a run.** `permission`, `policy`, `cwd`, `gate.env`, and `mcp_servers` are rows
of the table with `Row.Widens`. `policy` has ten lists (`Row.Group`); `policy.egress`,
`policy.spike`, `policy.system_tls`, and `policy.max_egress` stay in the file, and a drift test
covers the fields of `job.Policy`. The YAML writer gets `SetNode` and a `Clear` for a list or a
mapping (`yamlnode.go`). It refuses an anchor, an alias, a tag, a comment inside the block, and a
value that is not in a block mapping, so each other byte of the file stays. The `mcp_servers` of
a job that a source renders is an object, so the lexer reads it as code, and that row shows
`edit in file`.

One rule decides "widens", in `settings.Widens`: it compares two loaded jobs and returns an item
for each policy entry, `gate.env` name, MCP server, `cwd` change, or `permission` that asks less
(rank `plan`, `ask`, `dontAsk`, `auto`) that the new job has and the old one lacks. It does not
depend on the key that the user edited, and it works for every target. For a source, the new job
is the expected job: the old job file with the edit, loaded with the lifecycle. The render check
then requires the render to equal it, so the confirm lists what the render writes and nothing
else. On the Lifecycle tab, the save loads each job of the lifecycle with the old and the new
lifecycle, and names each job that has an item.

`Store.Check` runs the steps of `Save` up to the first write: the base checks, the loader, the
secret names (`config.CheckJobSecrets`, the same function as `cue validate`), and `Widens`. It
renders nothing and announces nothing. `Store.Save` runs the same code, and before its first write
it returns `*NeedsConfirm` when the change widens a run and `Change.Confirm` is not exactly the
name in `Widening.Expect`: the job name on the Job tab, and the lifecycle name on the Lifecycle
tab. The TUI is therefore not the only guard. `Result.Undo` is the change that puts the old value
back. It carries the hashes of the files after the write, and no `Confirm`, so an undo that adds
an entry again asks again. The `z` key sends it through the same check and confirm. The slot lives
in the TUI process, never on disk.

The loader also checks `model` and `gate.model`: letters, digits, and `.-_:[]`, with no leading
`-`, so a model name cannot become a flag of the harness.

#### Job sources and the load rule

A job file can come from a TypeScript **job source** (`x.job.ts`). The rule: **the daemon
never runs job code at load.** `job.Load` and the daemon's tick read only `*.yaml`, and
`LoadFile` has no other path. A person runs `cue job render x.job.ts`, which writes `x.yaml`
beside the source. A reviewer reads the rendered `policy` block in the PR, and
`cue validate --render` in CI fails when the committed file differs from a fresh render.

`gate.Render` (`internal/gate/render.go`) writes the embedded kit to a temp folder and runs
`run.ts <source> --render` under the Node permission model (`--permission`, or
`--experimental-permission`, found in `node --help`): read access to the jobs folder, the
kit folder, and the Node install; no write, child process, or worker. The environment is
`harness.CleanEnv`. The limits are 10 s and 1 MiB. In a render the kit stubs `Date`,
`Math.random`, `fetch`, sockets, DNS lookups, and UDP sockets, because Node 22 cannot restrict the network. The render
runs twice; pass 1 gets another clock, seed, and `CI`, so a source that depends on them
gives two outputs and fails. This is a Node-level limit, not an OS sandbox, and gate hooks
stay outside any grant. A Node with no permission flag refuses unless the person passes
`--trust-source`.

The Go process decodes the JSON as `LoadFile` does (`KnownFields(true)`, `Validate`, and
`ValidatePolicy`), then writes a header and the JSON to a temp file and renames it over
`x.yaml`. A failed render leaves the old file. The header has one line per file that the
render read: `# source <path relative to the jobs folder> sha256:<hash>`. It lists the
source, the modules that Node loaded (all inside the jobs folder, after `EvalSymlinks`), and
the `gate.file`.

`job(decl).hooks(h)` in the gate kit (`gate.ts`, kit 12) holds the job and its gate in one
source. `run.ts` sets `globalThis[Symbol.for("cue.render")]` before it imports the source,
because the source imports its own copy of `gate.ts`, so a module flag does not reach it. In a
render, `job()` checks `vars.value` against `vars.type`, rejects `gate.env`, checks the env
names, and returns the job data: the job fields, `vars` set to `vars.value`, and `gate` with
`env` written from the top-level list. `.hooks(h)` calls no hook there. Outside a render,
`.hooks(h)` builds the gate with `gate()` and sets its `env` list. `run()` then wraps the
hooks' `env` in a `Proxy` that returns a listed name and throws for any other string key, so
a typo names the key at the first read. A symbol key, `then`, `toJSON`, and `constructor`
return `undefined`. `CheckVars` stays as the backstop at describe time. cue adds no
TypeScript dependency and runs no `tsc`: the type errors show in an editor only.

The daemon reads the header on each tick, hashes the listed files in Go, and sets the
condition `stale` ("x.job.ts changed; run cue job render") when a hash differs. The job
keeps running. The check runs on every tick, not only when the job file's mtime changes.
Plain `cue validate` fails on a stale hash and starts no process. The describe cache key
(`argv` in `v2.go`) adds the current hashes of the listed files.

**The kit has three files.** `gate.ts` is the one file that every gate needs. `github.ts` is
the git and GitHub base: `credentialHelper()`, `fetchBranch` (it fetches again when another
fetch into the same clone holds a lock), `github()` (an error names only the status), `ghCall`
with a call budget (`BudgetError`), `readPage` (one page; a full page reads as `null`),
`openPr`, `commitAndOpenPr` (an `edit` hook adds paths to the commit), `commitFiles`,
`openDraft`, `pushOver` and `pushFinal` (a push checks for commits that cue did not make,
uses a lease, and never uses `--force`; the commit's author is an option that defaults to
`CUE_EMAIL` and must be a plain `local@domain`), `foreignCommits`, `remoteHead`, `setPrBody`,
`markReady`, `closePr`, `mergePr`, `graphql()` (the one GraphQL client: it returns the status
and the data, and the caller decides), `readComments`, `postComment`, `editComment`, and
`fakeGithub` for tests (it also answers the GraphQL route and the comment `PATCH` route).
The merge of `main` into a PR is in `github.ts` too: `gitMerge` (every merge command runs
with no user config, hook, merge driver, fsmonitor, or rerere), `mergeSupported`, `mergeTree`,
`parseStages`, `mergeConflicts`, `planConflicts` and `stateConflicts` (they take the PR's own
file and a `refuse` hook; a path that is unsafe or under `.github/` is always an ask),
`workflowChanges`, `mainChanges`, `ownCommit`, `mergeState` (the caller gives `own` and `ci`
hooks), and `mergeMain` (the caller gives a `push` hook; the kit never pushes by itself, and
it pushes only a commit with exactly the parents `head` and `main`). A gate imports `./.cue/github.ts` only when it needs GitHub. `github.ts` imports only
`node:` modules and `./gate.ts`. The token reaches git only through the credential helper in
the command: not in a file, a URL, or argv. `output.ts` is the code of a run's output, for a
gate that commits the files that a run wrote: `walk`, `keptLinks`, `diffTrees`, `refuse`,
`applyChange`, `checkRunTree` (the four checks in one call), and `commitRunTree`. The gate
names its allowed paths and its limits in a `TreePolicy`. The kit always denies `.git`
metadata, `.gitattributes`, and `.gitmodules`, and always scans for secrets. A gate can add
to both and cannot turn either off. A refusal is a `Refusal`: a rule, a path, a line for a
secret, what is wrong, and what the run must change. `refusalText` writes it, and it never
holds the text of a line. `output.ts` imports only `node:` modules, `./gate.ts`, and
`./github.ts`. `cue gate init` writes the three files and records them in `kit.sum`. The
upgrade rule: kit 9 added `github.ts` and kit 11 added `output.ts`. Both kept the API of
`gate.ts`, so `MinVersion` stays 4 and a gate on kit 4 to 10 keeps running. Kit 10 added
the draft PR, push, and comment code to `github.ts`. Kit 12 added the merge code to it. A gate
needs kit 9 only when it imports `github.ts`, kit 10 when it imports one of the names above,
and kit 12 when it imports a merge name. A gate needs kit 11 when it imports `output.ts`. On an old `.cue/` folder, its `--describe` fails with
`Cannot find module` (no `github.ts` or `output.ts`) or `does not provide an export named`
(a kit 9 `github.ts`), and the error then ends with "; run cue gate init". `cue doctor`
shows "kit 12 is available" for a gate on an older kit. Kit 11 also adds `wait` to the check
context and `waiting` to `CheckOut`. The field is optional, so `MinVersion` stays 4. A gate
needs kit 11 also when it returns `waiting`.

### Lifecycles

A lifecycle groups jobs that form one flow. It is a file of its own in the jobs folder,
`<name>.lifecycle.yaml`:

```yaml
version: 2               # 1, or 2 when the file sets model or limit
name: dev-cue            # equals the file name without ".lifecycle.yaml"
description: One task from Idea to Done
vars: { repo: acme/x, branch: main }   # shared
cwd: ~/.local/share/cue-dev            # shared
secrets: [CUE_DEV_TOKEN]               # appended to gate.env
model: sonnet                          # shared; version 2
limit: { daily_cost: 5, timeout: 30m } # shared, for each job; version 2
stages:                                # one entry per job, in build order
  - { job: triage, approve: merge, then: [council-prd] }
  - { job: council-prd, approve: review }
```

The file is its own file because a field in each job file repeats the facts again, and a
TypeScript job source (CUE-15) renders one job file, not a group. The name ends in `.yaml` on purpose: a cue that
does not know lifecycles reads the file as a job, fails on the key `stages`, and shows an
invalid job, so the jobs do not lose their shared values with no warning. New cue skips
`*.lifecycle.yaml` in every place that reads job files. A job name cannot end in
`.lifecycle`.

**The merge rule.** `job.Load` reads the lifecycle files first. For a job that a lifecycle
lists, it merges before the defaults and the checks, so the merged job passes the checks of
any job. The job's own value wins.

| Field | Rule |
|---|---|
| `vars` | The lifecycle gives each key that the job does not set. |
| `cwd` | The lifecycle gives it when the job's `cwd` is empty. |
| `secrets` | The lifecycle appends each name to `gate.env`, without duplicates, for a job with a protocol 2 gate. A job without such a gate gets nothing. |
| `model` | The lifecycle gives it when the job's `model` is empty. |
| `limit.*` | For each of `max_runs`, `max_items`, `max_attempts`, `max_requeues`, `max_queue`, `waiting_ttl`, `timeout`, `max_cost`, `daily_cost`, and `priority`, the lifecycle gives the value when the job's value is the zero value. A job that sets `limit.max_runs: 0` gets the lifecycle value, as a job without the key does. |
| everything else | Never shared. A lifecycle has no `policy`, `gate`, `trigger`, `command`, `harness`, or `mcp_servers` key, and no `limit.key` or `limit.unreported`. The strict decode refuses each. |

A lifecycle `limit` is for each job: a lifecycle `limit.daily_cost` of $5 gives each job $5, and
does not lift the global `daily_cost`. A lifecycle value cannot widen a run: `model` passes
`CheckModelName`, and no `limit` key grants a path or a command.

`Job.Lifecycle` and `Job.Origin` record the merge. `Origin` maps `vars.<key>`, `cwd`, `model`,
`limit.<key>`, and `gate.env.<name>` to `lifecycle` or `job`, and `hides.<key>` holds a
lifecycle value that the job's own value hides. A lifecycle that sets neither `model` nor
`limit` adds no `model` or `limit.*` entry. `secrets` reaches the gate hooks only, never
`policy.env`, and the guard reads the merged job's own policy.

**The version.** A lifecycle file that sets `model` or `limit` is version 2, and a file that
sets neither is version 1. A version 1 file with `model` fails with `model needs version: 2`,
and a version 2 file with neither fails with `version 2 is for a lifecycle that sets model or
limit`. A daemon from before this change reads only version 1. It decodes with
`KnownFields(true)` before `Validate` reads `version`, so it fails on the first key that it
does not know (`model` or `limit`) with a yaml error, and stops the jobs that the file lists.
This is the downgrade that the release note names. `LoadLifecycleBytes` now reads `version`
alone when the strict decode fails. For a version above 2 it says `version N needs a newer cue
(this cue reads 1 and 2)` in place of the yaml key error, so a daemon that ships after this
change, and each later format change, gives a clear downgrade message. A version 3 file with
no unknown key still gets `version must be 1 or 2`. The Settings screen sets the version to 2 when it saves the first of `model`
or `limit`, and back to 1 when a clear removes the last of them.

**Checks.** `Lifecycle.Validate` and `cue validate lifecycle:<name>` check six rules:

1. `version` is 1, or 2 when the file sets `model` or `limit`; `name` equals the file name;
   and unknown keys fail.
2. Each `job` has a job file in the same folder, and appears once in `stages`.
3. A job is in one lifecycle. A job in two fails both lifecycles, and gets neither.
4. Each `then` target is a job that comes later in `stages`. This rules out a cycle. A near
   miss gets a hint. A loop, such as CI to a fix run, is an item kind of a gate and not an
   edge: the fix item belongs to the same job.
5. A `then` target has `every`, `cron`, or a webhook that takes `push`. A manual-only job
   fails. A handover runs nothing: the jobs start each other through their own triggers.
6. `approve: none` needs a job with no gate. `approve: merge` and `approve: review` need a
   job with a gate. The word `merge` or `review` is a label: cue cannot tell them apart.

Rules 1 to 3 are load failures. Rules 4 to 6 are handover failures.

**The daemon.** The daemon reads the lifecycle files on each tick. A change in a lifecycle
file reloads the jobs that it lists. On a load failure, each job that the lifecycle lists
gets the condition `lifecycle` with the file, the line, and the problem. The condition
stops the job: `Runnable()` is false, and the other conditions (`invalid`, `cwd`,
`failing`) still only display. A job that the file lists keeps its last good version. The
daemon keeps the jobs of the last good parse in the meta key `lifecycle:<name>`, so a
restart with a broken file still holds them. A fixed file clears the condition. The inbox
shows one row for the lifecycle, not one for each held job. A handover failure holds no
job: the daemon logs it and keeps it for the flow display of later slices, which never draws
a wrong flow as true.

**Display.** The daemon keeps the good lifecycles in memory, and serves them. `GET /lifecycles`
lists the good lifecycles, then the broken ones, each sorted by name. A good lifecycle has
its `stages`, `vars`, `cwd`, `model`, `limit` (a map of key to text, empty when the lifecycle
sets no limit), and the secret names. Each stage has `kinds`: the item kinds of the job's
gate, each with its `name` and `doc`, from the types that the last check or hook read. A job
with no protocol 2 gate, a job whose types are not read yet, and a gate with fewer than two
kinds have none. A lifecycle with a handover failure has
`problems` and stages without `approve`, `then`, and `kinds`, so a wrong flow is never sent. A broken
lifecycle has `error` and the `jobs` of its last good parse. `JobView` gains `lifecycle` and
`stage`; a job outside a lifecycle has neither, and a job of a broken lifecycle has no stage.
`GET /jobs/{job}` also sets `sources`: the `vars`, `cwd`, `model`, `limit` values, and secret
names of the job, each with `from` (`lifecycle` or `job`) and, for an override, `hides`. A secret has its name only,
and the secret store is not read. `GET /jobs` never sets `sources`.

**Pause, resume, install, and remove.** The `jobs` table has a column `paused_by`: the reason
of the pause, `lifecycle:<name>` or `''` for a pause by hand. `SetPaused` clears it, so a
person who pauses or resumes a job takes the pause over. `PauseFor` sets it. A database from
before the column has `''` on each paused job, so a lifecycle resume never resumes a job that
cue did not pause. `POST /jobs/{job}/holds/budget/release` clears only the budget hold, and
only when the limit of the loaded job is above today's spend (or the job has no limit); it
never changes the paused flag. It is not `resume?over_budget=1`, which also unpauses a job that
the user paused. The daemon decides with the spend of that moment, which is the opposite of the
check that sets the hold in `dispatch`, so the TUI has no race with a run that ends. The Settings
screen calls it after a raise of `limit.daily_cost`. `POST /lifecycles/{name}/pause` and `POST /lifecycles/{name}/resume`
(`over_budget=1` clears a budget hold) work job by job, with no lock across jobs, and answer 200
with one `JobResult` for each job in stage order. The result words are `paused`,
`already_paused`, `resumed`, `not_paused`, `stays_paused` (someone else paused it; the job is
not touched, also not its budget hold), `held` (a hold stays; cue clears the lifecycle pause),
and `failed`. A run is never touched. A broken lifecycle pauses and resumes its last good job
list. An unknown name is 404 with `no lifecycle "x". Known: a, b`. The single resume and the
lifecycle resume share one helper that resets the next check. `POST /reload` runs
`reloadJobs` now (which also reloads `config.yaml`) and returns the job and lifecycle counts;
its optional body `{"lifecycle", "mark", "announce"}` gives the marker to each listed job that
is paused with none, so the jobs of a new install stay paused under the lifecycle, and names
the file hashes that the Settings screen is about to write (see "Global config").

`cue install lifecycle:<name> [--from <dir>]` calls `GET /lifecycles` first (a caller inside a
run gets 403, and no daemon means no change). Package `internal/lifecycleinstall` reads the
source, checks the lifecycle, its jobs, and the handovers, and lists the lifecycle file, the
job files, the gates, the files that the gates import with a relative path, and the skill
folders. A `gate.file` must be relative with no `..`; imports and skills stay inside the source;
a symlink stops the plan. The kit is written first (`cue gate init` without a template). `Apply`
skips an entry that is the same, writes the others to temporary names, renames them, and undoes
all of it when a rename fails. `cue install` is the way to install and upgrade the files that
the lifecycle names. `contrib/dev-cue/install.sh` stays for the clone, `app-token.sh`, the jobs
outside the lifecycle, and a partial install. `cue remove lifecycle:<name>` deletes the
lifecycle file that the daemon lists, inside the jobs folder, and the install record, and
nothing else. The jobs stay, and the plan shows the shared values that each loses.

**The install record.** `cue install` also writes `~/.config/cue/installs/<lifecycle>.yaml`
with one key, `from: <absolute --from folder>`, as an entry of kind `record` in the same plan,
so `Apply` writes it with the other files, all or none. A second install of the same folder
leaves it as it is (`compare` reads the `Data` of an entry when it has some). The record lets the
Settings screen find the install folder, so that a save writes the install folder first and the
installed copy second, and a reinstall keeps the change. `lifecycleinstall.ReadRecord` refuses a
relative path, a path with `..`, a record that is a symlink, and a `from` that is not a folder.
A record that names another folder gives nothing: base check 1 needs a lifecycle file there that
equals the installed copy. A run cannot write the record: `~/.config/cue/**` is in
`AlwaysDeniedWrites`. A lifecycle installed before the record has no record, and the Settings
screen refuses to write its jobs until one reinstall writes it.

**The source file and drift** (`docs/specs/cue-37.md`). `cue install` also writes
`~/.config/cue/installs/source/<lifecycle>.yaml`, an entry of kind `source` in the same plan. It
holds the full commit of the source folder (`git -C <dir> rev-parse HEAD`; empty without git or
outside a repository), `modified` (uncommitted changes in the folder), the install time, and one
SHA-256 for each installed file. A skill folder has one hash for its sorted file list and
contents. It is a new file, and the install record does not change, because an older binary
refuses an unknown record field. An older binary does not read `installs/source/`, so a rollback
works. `lifecycleinstall.ReadSource` refuses a symlink, as `ReadRecord` does, and ignores a field
that it does not know. `cue remove lifecycle:<name>` deletes the source file with the record.

**`cue update [--commit <sha>]`** (`docs/specs/cue-37.2.md`, `internal/cli/update.go`) replaces the
manual steps after a merge to `main`. It calls `GET /lifecycles` first (a caller inside a run gets
403, and no daemon means no change), finds the repository, and runs `git fetch origin main`. A
failed fetch refuses, also with `--commit`. Without `--commit`, `HEAD` must equal `origin/main`;
with it, the commit must be an ancestor of `origin/main`, and a value that starts with `-` is
refused. The command adds a detached worktree in a temporary folder, so uncommitted changes never
reach the build, builds `./cmd/cue` into a second temporary folder, and runs `daemon install` with
that build. Then it runs the installed binary `install lifecycle:<name> --from <worktree>/<rel>
--record-from <record folder>` for each lifecycle whose record folder is inside the repository. A
lifecycle with no record, a missing record folder, or a record folder outside the repository is
skipped with one line. A `defer` removes the worktree and the build folder on every path. The
last step reads the `invalid` condition of each job of the installed lifecycles: a hold exits 1.

The hidden flag `--record-from` fills `Dest.RecordFrom`, so that the record names the user's
checkout and not the temporary worktree. `PlanFor` applies the rules of `ReadRecord` to it. The
source file still names the commit of the worktree. The update applies to the next run and does
not wait: a running agent keeps running, and the new daemon adopts its shim; a gate check in
progress stops, and the next tick checks again; a pending `ended` or `progress` hook runs the gate
on disk; a change of the gate protocol waits until the run ends (`reloadJobs`), and the command
prints that hold. No job runs the command: the daemon and the guard refuse it in a run.

`lifecycleinstall.Drift` is the one check that `cue doctor`, `cue show lifecycle:<name>`, and the
TUI use. It reads the record, plans the install again from the record folder with no record and
no source entry, and lists the entries that are not `same`. It also lists the files that the
source file names and the source folder no longer has, and the gate folders whose
`.cue/kit.sum` differs from the kit of the binary that runs the check. It runs no git, no job
code, and no network, and it writes nothing. `Report.Lines` gives the text, so each surface
prints the same lines. **A missing commit is never drift:** an install from before this change
has no source file, and shows "source commit unknown" with the state of the file comparison. A
record folder that is gone gives `source-missing`, not drift.

The daemon computes `Drift` for each lifecycle with a record after a reload and every 60 s,
outside `Daemon.mu`, and keeps the reports in a cache (`daemon/drift.go`). `lifecycleViews` reads
the cache, so `LifecycleView.Drift` is nil for a lifecycle with no record and before the first
check. The TUI shows `drift` in the STATE cell of the lifecycle row when the state is `drift`,
and the lines in its detail. The `stale` condition of rendered job files is separate: it says
"run cue job render", and drift is for installs.

`cue jobs` prints one table for each lifecycle, in name order. Each table has its own column
widths and a heading line: `LIFECYCLE <name> · <n> jobs`, then the parts `hold`, `paused`, and
`queued` that are above 0, then `$<cost> today`. The JOB cell is `<stage> <name>`, and the
`NEXT` column (`<approve> → <first target> +<n>`) comes after `TODAY`; `--wide` keeps
`DESCRIPTION` last. A lifecycle with a handover failure has a `▲ lifecycle:` line for each
problem and no `NEXT` column. A broken lifecycle is one line, and its jobs print in the table
of the jobs outside a lifecycle. With no lifecycle file, the output is the same bytes as
before. `cue jobs --json` adds `lifecycle` and `stage` to each job of a lifecycle.
`cue show job:<name> [--full]` starts with the job card (see "The job card"), then adds the
lifecycle line and the value lines, and `cue show
lifecycle:<name>` draws the graph of the lifecycle (`flow.Graph`, at a fixed width of 80
columns), and then the shared values. The graph has one node line for each job, with its
state glyph, stage, `approve` word, and counts (running, waits for you, queued, and stuck
or unsure), one `↺` line for each item kind of the gate, and one `→` line for each `then`
target, or `→ end`. The counts come from `GET /jobs`. They leave out work that waits for a
merge: an item whose PR waits is `done` for its job, and the next gate does not see it yet.

#### The job card

The card answers "what does this job do, and when does an item pass?" on one screen. One
function, `card.Build` in `internal/card`, builds it, and `Card.Lines(width, full)` gives its
text. `cue show job:<name>`, `cue job render`, and the TUI (`v` on a job row) print the same lines.
`GET /jobs/{job}` returns it as `card`; `GET /jobs` does not.

The card has three sources. The job file gives the run (skill, model, permission), the policy
in counts, and the limits. The lifecycle stage gives the approver (`approve`) and the hand-over
(`then`). The gate gives what only its code knows: the kinds of item and the refusals of the
`ended` hook, as a `card` value in the describe output. The author writes no other text. cue
removes control characters and ANSI sequences from each declared string and cuts it at 200
characters. A gate with no `card`, or a job with no gate, still gets a card that says which
parts are not declared.

Two checks keep the declaration true. At run time, `check` fails when an item's source ID
matches no `card.kinds[].match` (`item <id> matches no declared kind in card.kinds`), so a new
kind needs a card entry. In the gate's tests, each refusal that `ended` throws must start with a
declared `prefix`, and each declared `id` needs a test. The kind check runs in the kit
(`run()`); Go checks the shape of the declaration when it parses the describe output.

A card that is not full has at most 22 lines at a width of 80 or more, so that the TUI fits it
in 24 rows with a title line and a key bar. With more than 5 kinds it shows 4 and `+N more
kinds`; it joins the refusals in at most 2 lines. `--full` (CLI) and `f` (TUI) show every kind,
refusal, policy entry, and limit.

The TUI. The Jobs tab draws rows of two kinds, a lifecycle heading and a job (`jobRows` in
`internal/tui/jobrows.go`). The cursor is an index into these rows. Each lifecycle has one
heading, then its jobs in stage order with a two-space indent, and then the jobs outside any
lifecycle. With no lifecycle, the rows and the frame are the same as before. The heading glyph
is the first match over its jobs: `✗` for a job that did not load, `▲` for a hold, a condition,
or a lifecycle error or problem, `⏸` when every job is paused, `?` for a waiting item, the
spinner for a run, and `●`. TRIGGER shows the job count, and TODAY shows the sum of the cost.
STATE counts the jobs for each exception (`invalid`, `hold`, each other condition, `paused`),
and counts `wait for you` and `running` only when no exception shows. A broken file counts
`lifecycle` for each job. The detail block of a heading shows the flow in one line and the jobs
that need you. The detail block of a job adds its handover and the source of its shared values
(`GET /jobs/{job}`). `p` and `u` on a heading post to `/lifecycles/<name>/pause` and
`/resume`, with no confirmation; `P` and `U` still reach every job.

### Gate

**Input** (stdin, or the prompt for a model gate):

```json
{ "version": 1, "job": "review-prs",
  "vars": { "channel": "C0123456789" },
  "cursor": { "slack_ts": "1793800520.1234" },
  "open": ["pr:acme/web#1626:opened"],
  "trigger": { "kind": "interval", "at": "2026-11-04T14:55:20+01:00" } }
```

`open` lists every source ID that is not terminal: `ready`, `in_flight`, `started`,
`waiting`, `unsure`, `stuck`.

**Output**:

```json
{ "version": 1,
  "items": [
    { "id": "pr:acme/web#1632:opened", "title": "New PR web#1632",
      "key": "pr:acme/web#1632",
      "data": { "url": "https://github.com/acme/web/pull/1632" } },
    { "id": "pr:acme/web#1599:opened", "reopen": true, "title": "Reopened PR web#1599",
      "data": { "url": "https://github.com/acme/web/pull/1599" } } ],
  "gone": ["pr:acme/web#1540:opened"],
  "cursor": { "slack_ts": "1793800920.5678" },
  "cost": 0.0,
  "summary": "1 new, 1 reopened, 1 gone" }
```

A command gate runs in the job's clean environment, outside the sandbox, with the daemon's
file rights. Exit 0 with valid JSON is a result; anything else is a failed check that
commits nothing. cue strips control characters from every string a gate sends before it
stores or shows it.

`cue check job:<name>` runs the gate once and prints input, items, gone, reopen, cursor,
prompt, guard rules, and environment. It stores no items and no cursor, and records its
cost.

### Protocol 2 gates

A **protocol 2 gate** declares its types, and has up to four hooks. A gate written with
the TypeScript kit (`gate.file`) speaks it. A command gate speaks it with `gate.protocol: 2`.
The full design and the council's review are in `council/gates/drafts/v4.md`.

**Types.** `<gate> --describe` prints `{version, kit, hooks, migrate, types, hash}`, and
`card` when the gate declares one (kit 9; see "The job card"). The
types (vars, cursor, data, prepared) use a closed JSON Schema subset (`internal/gate/schema.go`):
type, properties, required, additionalProperties, items, enum, const, oneOf with a const
tag, format "file", and description. cue runs `--describe` again when a `.ts` file in the
gate's folder, or the node, changes. cue checks every reply against the types in Go, and
each reply carries the `types` hash it was written with. A reply with another hash means
the gate changed during the hook: cue reads the types again and runs the hook once more,
without counting a failure. Each item stores the hash of its data. An open item whose data
does not fit new types reaches the gate as `stale`.

**The request** is one envelope for every hook: `{version, hook, job, vars, env}`, and for
`check` the `cursor` (`null` before the first commit), `trigger`, `open` (each item with
`id, uid, gen, key, status, types, data, prepared`), and `dry: true` for a dry check
(`cue check`). cue stores nothing from a dry check, so a gate that changes anything outside
cue in `check`, such as a comment or a merge, must not do it when `dry` is set. The kit
gives it to `check` as `c.dry`. For `prepare`, `ended`, and `progress`
the `item`, `dir`, and `attempt`; for `ended` the `reason` and `runs`. For `ended` and `progress`, the
request also has `run` (the item's run), `max_attempts`, and `item.pr_link` (the PR link
that an earlier `progress` reply gave, or `""`). A reply without a `cursor` keeps the
stored one.

**Requests for a revision.** The `check` request has `features: ["requests"]`, and `notices`:
at most 50 refused requests that no check has reported (`source`, `request`, `scope`,
`reason`). The check reply can give `noticed: [<request id>]`, and the store then sets
`noticed` on those rows in the commit. An item in the reply can have a `request` with the
fields `id` (`^[0-9]{1,20}$`), `from` (`writer` or `review-job`), `by` (a GitHub login of at
most 44 bytes; empty only with `imported`), `scope` (`^[a-z]{1,8}:[0-9]{1,10}$`), and `imported`
(`used` or `refused`, optional). The request has no text field, and an unknown field is an
error. A reply can carry one item for each request of the same source ID. A gate without item
hooks cannot report a request. An imported request reopens nothing: the store adds the row with
`INSERT OR IGNORE`. For a generation that a request started, `prepare`, `ended`, and `progress`
get `item.revision`: `{n, max, request, from, by}`. A `prepare` reply can give `refused` with
one of `stopped`, `stale`, `not-writer`, `bad-review`, `bad-commit`, `hand-push`, or
`dismissed`. See "Revisions".

**Waiting work.** A `check` reply can carry an optional list `waiting`: work that the gate
saw and did not list. Each entry is `{id, reason, on}`. `id` is the source ID that the work
would have. `reason` is one line for a person. `on` is the ID of the item or task that the
work waits for; it can be left out. The list follows the same rule as the cursor: a reply
without `waiting` keeps the stored list, `"waiting": []` clears it, and a list replaces it. A
`progress` reply that has `waiting` is refused. The types check allows at most 100 entries
(`MaxWaiting`). `id` is required, unique in the list, and at most 256 bytes. `reason` is
required, cleaned with `store.Clean`, and cut to 200 bytes (`MaxReason`) on a rune boundary.
`on` is at most 256 bytes and cleaned. A reply with more than 100 entries is a failed check.
cue stores the list in the `waiting` column of the check's row, and `cue why` reads it (see
"Why an item does not move"). cue shows a reason as data: it never puts a reason in a
prompt, an argument, or an environment variable.

A `progress` request has a `progress` object:

```json
{ "text": "Round 2 of 2: 1 of 4 reviews written", "at": "2026-11-06T14:31:15Z",
  "steps": [ { "seq": 4, "text": "Round 1 of 2 done: 2 of 4 approve", "at": "…" } ],
  "question": "", "reason": "", "next_at": "" }
```

`text` is the newest `cue report progress` text, and `steps` the `--step` texts that cue did
not send yet. `question` is set when the item waits for an answer, `reason` when an attempt
failed or the item is stuck, and `next_at` when the item is ready again after a failure.

`runs` lists the runs that took the item in its current generation, oldest first, each with
`id`, `status`, `cost` in USD, and `outcome`. `outcome` is the text of `runs.summary`, the
run's outcome (see "Report API"), and `""` when the run gave none. The kit (version 11) reads
a missing `outcome` as `""` and refuses a value that is not a string; an older kit drops the
field. An item with no runs gets `[]`. The cost is the run's
`runs.cost` when it is greater than 0, as the daily budget counts it. Else it is the cost in
the run's usage record, which can be a real 0. A run with no usage record, or with usage
source `none`, has the cost `null`. The table `item_runs` records each run that takes an
item (a claim or a reply), with the item's generation. A run with many items has one cost.
The kit (version 5) gives the list to `ended` as `ctx.runs`, and `totalCost(runs)` adds the
costs. A kit 4 gate ignores the field.

**Hooks.**

| Hook | When | Result | On failure |
|---|---|---|---|
| `check` | each trigger | items, gone, cursor | a failed check; nothing commits |
| `prepare` | once per generation, before the first run | `prepared` | backoff; after `max_attempts` the item is `stuck` and `ended` runs |
| `ended` | when a generation is over and no run holds it | — | backoff; after 5 tries an inbox row; `R` (or `cue retry`) runs it again, `cue item clean` gives up |
| `progress` | while a run works on the item: within 60 seconds after `started`, at most once per 60 seconds for a body, at once after the item goes to `waiting`, `unsure`, or `stuck`, or fails an attempt; never after `ended` is queued or ran for the generation; timeout 60 seconds | `link` (an `https://` URL of at most 300 bytes), `gone` (only the item itself) | backoff of 1, 2, 4, then 8 minutes; the item's status and attempts do not change, and no inbox row; after 5 failures in a row cue drops the pending rows and notifies once |

`ended` gets a reason: `done`, `gone`, `dismissed`, `reopened`, or `stuck`, and the
generation's runs. It waits while any run of the generation is `running`, also when a reply
run took the item over. `endRun` writes the run's usage record and the daily cost in the
same transaction as the run's end, so `ended` always sees them.

**Progress.** A run calls `cue report progress <item> [--step] "<text>"`. cue stores each
report as a row of the `progress` table, and a trigger adds a `status` row when the item's
status changes as the table above says. When the gate lists `progress`, the daemon calls
the hook in the job's hook slot, after every `prepare` and `ended` of the job. The hook gets
the newest body text, and cue drops the older body rows (gate log `combined`). cue sends at
most 12 step rows per item over all generations; it drops the rest (gate log `limited`) and
still sends the body. A `progress` reply cannot give items or a cursor, and its `gone` can
name only the request's item. A paused or held job also runs `progress`, because its runs
go on working. A gate that does not list `progress` gets no call: cue keeps the text for the
TUI and `cue show` only. Each call writes one gate log row with the hook `progress`, so
`cue logs item:<id>` shows it.

When `prepare` or `ended` fails, cue stores the last non-empty line of the hook's stderr,
cut to 300 bytes, as the reason. The item's error, the inbox row, the TUI, and the gate log
show it. A kit gate writes the thrown error's name and message, on one line, after the
stack, so the reason is the message and not a stack frame. A `GateError` or an `ShError`
writes only its message. Another gate puts its reason on the last line of stderr.

**Item folders.** An item of a gate with `prepare` or `ended` has a folder for each
generation, `<CUE_HOME>/items/<job>/<uid>-<gen>/`. cue makes it before `prepare`, makes its
`out/` folder, and removes it after `ended`. A run reads the folders of its items, and
writes only to their `out/` folders. Hooks run outside the sandbox and read the folder, so
cue refuses a prepare result whose files go through a symlink or have more than one link,
and a `.git` file that points outside the folder: make clones with `git clone --reference`,
not `git worktree add`. The kit runs git with `core.fsmonitor` and `core.hooksPath` off.

**Life cycle.** The new status `preparing` is open, takes room in `max_queue`, and is not
dispatched. A trigger in SQLite queues `ended` whenever an item with a folder reaches done,
gone, or dismissed, from any path, and a second trigger increments `hook_seq` on every
write to the status, the pending hook, or a waiting reopen. A hook result commits only when
`hook_seq` and the generation are unchanged, so a dismiss during a prepare wins. `ended`
always records its generation (`ended_gen`), so it never runs twice for one generation. A
reopen of an item whose folder is still there waits: cue stores it, runs `ended` with reason
`reopened`, and then starts the next generation. A gone report or a dismiss clears a reopen
that waits. The daemon runs one hook at a time for each job, alongside its checks; a paused
or held job runs only `ended` hooks. A hook that a restart cuts off runs again, so hooks
must be idempotent.

**Secrets.** `gate.env` names secrets, as `policy.env` does. cue puts their values in every
hook's environment, removes them from the stderr tail and errors, and refuses a reply that
holds one. cue reads at most 64 KiB of a hook's stderr, and keeps the last 200 lines and at
most 16 KiB of it. It redacts the secrets in the whole text before it cuts the text, so
that a cut cannot split a secret. When the stderr is longer than 64 KiB, cue drops the last
line that it read, because that line can hold the start of a secret. `cue logs item:<id>`
shows the gate log rows of the item's hooks, with this text.

**Gates that call a model service.** Some checks need a judgment that code cannot make.
Kit 6 has `jev(tools, { state, questions })` for this. It asks TypeSafe's Jev model typed
questions: a Noul (yes or no, a number from 0 to 1), a Choice (one of listed options), or a
Score (a level on a scale). It returns one range-checked answer per question, and the cost.
Code collects the `state`; Jev answers; code decides what happens. The endpoint
(`https://api.typesafe.ai/v1/systemone`) and the model (`jev-1.14.0`) are constants in the
kit. The key is `TYPESAFE_API_KEY` in `gate.env`. Every failure throws a `GateError`, so the
check fails: a network error, a timeout (10 seconds), a status that is not 2xx, a reply that
is not JSON or is too large, a different `model`, a missing answer, an answer out of range,
and a field that the reply should not have. A failed call is never a "no". The daemon counts
the failed check and, after 5 in a row, sets the condition `failing` and notifies. `jev()`
does not retry: the next check is the retry.

The data rule: a gate may send to a third party only the message text that it puts in
`state`, the questions, and the pinned model name. It sends no author, no user ID, no env, no
item data, and no file contents. `jev()` enforces the size caps (50 states, 2,000 characters
for one state, 32 KiB for the request). A message goes only in `state`, never in a question,
so a crafted message can sway one answer but cannot run a tool or write text. The job file
lists the hosts that a gate sends to in `gate.hosts`, and `cue validate` prints them next to
the secret names. It warns when `gate.env` is set and `gate.hosts` is empty.

**A gate that writes to the repository.** The `auto-merge` job of `contrib/dev-cue` (CUE-14)
is the first gate that writes to the repository: it merges a PR with `CUE_DEV_TOKEN`. It has
no run, because a protocol 2 item cannot reach `done` without one, and it has no `ended`
hook, because `ended` hooks run on a paused job and a merge there would break pause. The
merge happens in `check`, at most one for each check, so a pause takes effect before the next
merge. The `build` gate of the same folder (CUE-18) writes in `check` too: it merges `main`
into an open build PR that is behind, with no run, and not on a dry check. Every limit is code in the gate file, as the next paragraph says: the approval rule
(CUE-17), the deny list, the fork rule, the CI rule, and the merge pinned to the head SHA. The
rules run in this order: base and draft, fork, cue branch or writer, `cue-stop`, approved,
changed files and deny list, CI, Jev. The approval rule comes before the file read, so a PR
that waits costs few calls. A writer's approval of the head counts, and so does the review
bot's (by numeric user ID, `review_bot_id`) on a build branch with no steering path. A person's
"Request changes" blocks on any commit. Jev scores the PR text and the
changed paths only, never the diff, so the code rules are the hard limit and the score only
adds a no. The truth is GitHub: a trusted `cue:automerge` marker on the PR says what an
earlier check did.

**The guard does not cover a gate.** A gate runs as `node .cue/run.ts`, outside the sandbox
and the guard, and its `fetch` is the global `fetch`. `policy.hosts`, `policy.egress`, and
`gate.hosts` do not limit it. `gate.hosts` is declared, not enforced, and `cue validate`
cannot prove that a gate never calls `fetch` elsewhere. The gate file is code under review,
not a runtime limit. Enforcing hosts needs a gate sandbox, which is a later change. A
declarative `gate.jev` kind in the job file is also later: it needs a fixed rule, and
Alternative P rejects an expression language.

**Moving a job to protocol 2.** Change `gate:` while the job has no live run: cue keeps the
old gate until the run ends. Open items keep generation 1 and the types hash `""`. The next
check gives the new hash to the items whose data fits; the others reach the gate as
`stale`. Ready items without a prepare result then prepare first. Do not report waiting
items gone.

### Triggers and webhooks

A job fires on `every`, on `cron`, on a webhook delivery, or when you start it. A job may
have more than one: `every` next to `webhook` is a sweep that catches deliveries that never
arrived.

```
 POST /hooks/<job>  ──►  check signature  ──►  filter (events, when)  ──►  record delivery
                          ✗ → 404              ✗ → 200 "filtered"         duplicate → first answer
                                                                              │
                         ┌──────────── job has a gate? ─────────────────────┤
                         ▼ yes                                               ▼ no
           the next gate check gets every waiting            payload → params → item_id → one item
           delivery in trigger.events                        (the path of cue run job:<name> --param)
                         └───────────────►  queue (max_runs, priority, max_queue)  ◄──┘
                                                       ▼
                                          run; the skill reads the payload from $CUE_INPUT

 gh webhook forward ──► POST /hooks ──► find the entry whose secret ──► cross-check ──► Deliver(job) for each job with
   (one per repo)        ✗ → 404        verifies the signature          the payload     trigger.webhook, a gate, and
                                        (ping → connected, no job)      repo   ✗ → 404  the entry's repo (or no repo)
```

```yaml
trigger:
  every: 10m                    # optional: a sweep for missed deliveries
  webhook:
    secret: github-hook         # a secret name: keychain:cue/<name>, or config secrets
    signature: github           # github (X-Hub-Signature-256) | hmac (X-Cue-Signature) | token
    events: [pull_request]      # X-GitHub-Event or X-Cue-Event must be one of these
    repo: owner/name            # optional: only deliveries for this repository; empty takes every repository
    when:                       # every path must have one of its values
      action: [opened, synchronize]
      pull_request.draft: [false]
    params:                     # only for a job without a gate
      pr: pull_request.number
      repo: repository.full_name
params:
  pr:   { required: true, pattern: '^[0-9]+$' }
  repo: { required: true, pattern: '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$' }
item_id: "pr:{repo}#{pr}"
```

**Listener.** The daemon config turns it on: `webhooks: { listen: 127.0.0.1:7460 }` in
`~/.config/cue/config.yaml`. It is off by default. It is a separate HTTP listener that
serves only `POST /hooks/<job>` and `POST /hooks`; the control socket never listens on TCP.
cue opens no public port. To take deliveries from outside, run a tunnel yourself, such as
cloudflared or Tailscale Funnel, or let the daemon supervise `gh webhook forward` (next
paragraph).

**Forwarder.** `webhooks.forward` lists repositories. For each entry the daemon runs
`gh webhook forward --repo=<repo> --events=<events> --url=http://<listen>/hooks --secret=<secret>`.
`gh` needs the extension `cli/gh-webhook` (`gh extension install cli/gh-webhook`) and a login
that may manage the repository's webhooks. `events` defaults to `push`, `pull_request`,
`pull_request_review`, and `check_suite`, which are also the only values that it may hold.
`forward` needs `listen`. The daemon checks each entry at start and logs an invalid one;
that entry starts no process.

```yaml
webhooks:
  listen: 127.0.0.1:7460
  forward:
    - repo: owner/name
      events: [push, pull_request, pull_request_review, check_suite]
```

The child has no shell, a fixed argument list, and the environment `HOME` and `PATH`. No
value from a delivery reaches an argument. It runs in its own process group, because `gh`
starts the extension as a child that a signal to `gh` alone leaves running. When the daemon
stops, it sends SIGTERM to the group, and SIGKILL after 5 seconds. When the child exits, the
supervisor waits 1 second, then doubles the wait up to 5 minutes; a child that ran for 60
seconds resets the wait. The root secret is 32 random bytes as hex in
`<state>/forward.secret` (mode 0600). It is not a job secret, and no forwarder gets it.
Each entry gets its own secret: the hex HMAC-SHA256 of `cue-forward:<repo key>`, with the
root secret as the key (`entrySecret`). The repo key is the repository name in ASCII lower
case (`job.RepoKey`). It does not fold Unicode, so the Kelvin sign does not equal `k`. The
daemon starts every forwarder anew at start, so a derived secret needs no file and no config
key. `gh webhook forward --secret` takes the entry secret as an argument, so another local
user can read it with `ps`. A reader can then sign deliveries for that entry, which only
cause gate checks (see the cap below). A reader of every entry's arguments can forge
deliveries for every entry; the derived secrets stop one forwarder from speaking for another
repository, not a local user. The daemon never logs the argument list.

**`POST /hooks`** (the fan-out route) reads the body under the 1 MB limit and checks the
signature against the secret of each valid entry, with constant-time compares. The entry that
verifies names the repository of the delivery: the repository comes from the config, and the
payload is not trusted for it. The route then cross-checks the payload: `repository.full_name`
must be a string, and its repo key must equal the key of the entry. A ping without a
repository passes. The route sets `HookRequest.Repo` to the entry's repository and calls
`Deliver` for each job with `trigger.webhook` and a gate whose `trigger.webhook.repo` is empty
or has the entry's key. A job for another repository gets no call and no row. `Deliver`
applies the job's repository check, `events` and `when` filters, the duplicate check, and
`max_queue`; it stays the only function that writes a delivery row, and it stores the entry's
repository in `deliveries.repo`. The job's own `secret` and `signature` are not read by this
route: a job still needs them, because only `POST /hooks/<job>` uses them. The answer is a
list of `{job, status}`, with 202 when a job took the delivery and 200 when every job
filtered it or knew it. When no job takes part, the route writes one row with the job `*`
and the status `unrouted`, and answers 200 with an empty list. A bad signature, a payload
repository that is missing, not a string, invalid, or different from the entry's, and a
daemon without `webhooks.forward`, get the same 404 with the same body bytes, and log one
`rejected` row for the job `*`. The detail of that row holds no value of the payload. A body
that is not JSON gets 422. The forwarder sends a `ping` when it connects, also when `ping` is
not in `events`; the route answers 200, marks the entry as connected, and passes the ping to
no job. Only the entry that signed a delivery gets its `lastDelivery` or `connectedAt` time.

**`trigger.webhook.repo`.** A job names the repository that it works on with
`trigger.webhook.repo` (`owner/name`, or `owner/*` for every repository of the owner). A
lifecycle names it with `repo`; the merge copies it
into each stage job that has `trigger.webhook` and no `repo`, and `Origin["repo"]` says where
it came from. A job value overrides the lifecycle value. A job without `repo` takes every
repository, as before. `job.RepoMatch` compares a name with `owner/*` by repo key, so the
wildcard never takes `owner/.` or `owner/..`. `Deliver` also checks the repository on
`POST /hooks/<job>`, where it
reads `repository.full_name` from the payload; a mismatch is a `filtered` delivery, because
the signature passed. `cue fire` does not check it. `vars.repo` is a template var and is
separate from `trigger.webhook.repo`.

**Input rule.** A payload reaches a gate as untrusted data in its prompt. No value from a
delivery reaches an argument or an environment variable. The repository value of a payload
is used for one compare (`RepoKey`, then `==`); it is not logged, not stored, and not put in
a prompt.

**Resync.** `check_suite` and other events are not resent while the forwarder is away, so
the daemon makes one check of kind `resync` for each job with `trigger.webhook` and a gate
after: a daemon start, a start or restart of a forwarder, and a sleep (a gap over 10
seconds between two ticks of the main loop, read on the wall clock). The check is due after a
random delay of 0 to 30 seconds, and it leaves `NextCheck` as it is. A job gets at most one
resync in 5 minutes, so a forwarder that restarts every second causes one. A resync waits
while a check of the job runs. A resync that finds a delivery is logged as `webhook`, as
every check that takes deliveries is.

**Check cap.** A pending delivery makes a gate due at once only while the job has fewer than
60 checks with `trigger = 'webhook'` that started in the last hour (`gate_checks`, without
dry rows), and its latest such check started at least 1 minute ago (`webhookCheckGap`). The
deliveries that wait stay pending, and the next check takes them, because a check claims
every pending delivery. The cap and the gap do not apply to `resync`, `interval`, and
`manual` checks. With 8 jobs this is at most 8 × 60 webhook checks an hour, besides the
sweep. The cap was 12; the dev-cue jobs take every push, pull request, and review of a
repository, and 12 checks were used up before a person's review arrived. Without the gap, a
burst spread over minutes, such as the deletion of 150 branches, started a check for every
few deliveries and spent the hour's cap; the next deliveries then filled the job's queue
and were refused.

**Forwarder down.** While a forward entry exists and its child does not run (`down` or
`backing off`), the daemon sets the next sweep of each job of that entry's repository with
`trigger.webhook` to at most 5 minutes away, and logs `forwarder down` once for the outage. A
job with `trigger.webhook.repo` counts as part of the entries with its repo key only. A job
without `repo` counts as part of every entry. `j.NextTrigger` does not change.

`cue webhook forward status` shows one line for each entry: the repository, the state (`up`,
`up, silent`, `down`, `backing off`, or `invalid`), the uptime, the last delivery, and the
restarts. A forwarder that is up and has had no delivery for 30 minutes shows as silent, and
the daemon logs one line; it takes no other action. The line is `forwarder: off` when
`webhooks.forward` is not set. The control route is `GET /webhook/forward`.

The last delivery of an entry survives a restart. A running forwarder keeps its value in
memory. When memory has none, the status view reads `Store.LastDeliveryAt(repo)`: the newest
`at` in `deliveries` for that `repo` with the status `pending`, `gating`, `accepted`,
`filtered`, or `unrouted`. A rejected, duplicate, failed, known, or queue-full row does not
count. The daemon reads the store outside `fwdMu`. A forwarder that is silent for longer than
the prune age shows "none".

`cue doctor` prints one line for each forward entry, with the words of `cue webhook forward
status`, and one line for each job that routing affects. It prints nothing when
`webhooks.forward` is empty. A line fails (exit code 1) for an entry that is `invalid`, `down`,
or `backing off`, and for a job whose `trigger.webhook.repo` matches no valid entry. A line
warns (`!`, exit code unchanged) for a silent forwarder, and for a job without `repo` on a
daemon with two or more valid entries: that job shares one cap, one gap, and one queue across
the repositories. `cue validate` warns when `trigger.webhook.repo` is in no entry, and when
`vars.repo` does not match `trigger.webhook.repo` (`job.RepoMatch`). The warnings come from
`Job.RepoWarnings`, not `Warnings()`: only `cue validate` has the config. A warning never
stops a job from loading.

Each delivery in a gate's `trigger.events` has `repo` when a forward entry took it. The value
is the config value of the entry, read from `deliveries.repo`, never a payload value. A
delivery on the job route and a `cue fire` delivery have no `repo`.

`trigger.watch` (file paths) is a separate feature and has nothing to do with the forwarder.

**A job without a gate** reuses the path of a manual run. `webhook.params` reads dotted
paths from the payload (a number part indexes an array). The job's `params` check the
values against their patterns, and `item_id` and `limit.key` name the item. A delivery for
an item that exists, done or not, starts no second run: put a version, such as the head
SHA, in `item_id` when every push is new work. Without params, the item is
`webhook:<delivery ID>`.

**A job with a gate** stores each delivery as pending. A pending delivery makes the gate
due at once. The check gets every pending delivery, oldest first, in
`trigger: {kind: "webhook", events: [{delivery, event, at, payload}]}`. Deliveries that
arrive while a check runs wait for the next one, together. When the check fails, its
deliveries are marked failed; the sweep (`every`) or the next delivery runs the gate again.

**Item data.** The skill reads the payload from `$CUE_INPUT`:
`data: {params: {…}, webhook: {event, delivery, payload}}`.

**Answers.**

| Code | Status | When |
|---|---|---|
| 202 | accepted / pending | an item was stored, or the delivery waits for the gate |
| 200 | filtered / known | the filter left it out, the repository is not the job's `repo`, or its item exists |
| 200 | unrouted | `POST /hooks` only: the signature and the repository passed, and no job takes the repository |
| 200, 202 | duplicate | the same delivery ID got a 2xx before: the first answer again |
| 404 | not found | an unknown job, a job without `trigger.webhook`, a secret that cannot be read, a bad signature, or (on `POST /hooks`) a payload repository that does not match the entry: all the same, so a caller cannot learn which jobs exist |
| 413 | too large | the body is over 1 MB |
| 422 | rejected | the body is not JSON, or a param does not match its pattern |
| 429 | queue full | ready items (and pending deliveries) reach `limit.max_queue`; nothing is stored, so the sender may send it again with the same delivery ID |

A paused job, or one on hold, still takes deliveries; its items wait until it runs again.

**`cue fire job:<name> --data <json>|@<file>|- [--event <name>] [--delivery <id>]`**
sends a delivery through the control socket, without a signature. It takes the same path
after the signature check, so you can test a job without a tunnel.

**Decisions.**

| Topic | Decision | Why |
|---|---|---|
| Listener | Separate, off by default, one route | The control socket can do anything; it never faces the network |
| Exposure | No public port; you run the tunnel | Exposure stays your explicit choice |
| Auth | Every webhook job needs a secret; 404 for every refusal | No unsigned path, and no probing for job names |
| Untrusted payload | A param from a payload needs a `pattern`; the payload is item data, never rendered into args; `cue validate` warns when a webhook job has egress rules | The payload is prompt-injection input |
| Duplicates | The delivery ID (`X-GitHub-Delivery`, `X-Cue-Delivery`, `Idempotency-Key`) of a delivery that cue took (a 2xx answer: accepted, pending, filtered, known) is remembered; a replay gets the first answer. A refused delivery (404, 413, 422, 429) is logged but not remembered | Senders retry. GitHub's redelivery from its delivery log reuses the GUID, so a delivery refused for a full queue or a wrong secret goes through when it is sent again |
| Reconcile | A sweep (`every` next to `webhook`, with a gate that lists the open work) is the guarantee that nothing is missed; webhooks only make it fast | Deliveries can be lost on the way, and cue keeps no delivery that it refused |
| Limits | 1 MB bodies; 429 at `max_queue` | Backpressure, as for gates |
| Visibility | A `deliveries` table, kept as long as `keep_runs`; the Gate log tab shows each delivery; the Spec tab shows the URL and filters | You see what came in and why nothing ran |
| Fan-out secret | `POST /hooks` has one secret for each forward entry, derived from the root secret `forward.secret` and the repository; no job names it; the job's `secret` stays for `POST /hooks/<job>` | The entry that verifies names the repository, so one forwarder cannot speak for another; a leaked `ps` line forges only deliveries that cause checks, not runs |
| Cap | At most 60 `webhook` checks per job per hour, counted from `gate_checks`; the rest stay pending for the sweep | A burst or a forged flood cannot make the gates run all the time. The sweep guarantees that the work is still found |
| Forwarder down | While a forwarder does not run, `every` counts as at most 5 minutes | The sweep is the only trigger left, so it must come sooner than the 30 minutes that the push path allows |
| Resync | One check of kind `resync` per job after a start, a restart, or a sleep, at most once in 5 minutes | GitHub does not resend an event that it sent while the forwarder was away |

### Keys and concurrency

| Limit | Set in | Default |
|---|---|---|
| Slots: Claude sessions on the machine | config `max_runs` | 4 |
| Model gate checks on the machine | config `max_gates` | 2 |
| Runs that start in an hour | config `max_runs_per_hour` | 0 (off) |
| Runs of one job | `limit.max_runs` | 1 |
| Ready items of one job | `limit.max_queue` | 50 |
| Runs per key | — | 1 |
| Gate checks per job | — | 1 |

- **Key precedence.** An item's own `key` wins over `limit.key`. Without either, the key is
  the job name.
- A run, reply, or attach holds its key while its shim lives.
- New items for a busy key stay `ready`. When the key frees, the next run takes up to
  `max_items` ready items for it. If more remain, another run starts at once.
- A reply or an attach on a busy key waits and goes first. `--no-wait` refuses instead.
- **Sleep.** Timeouts count awake time. After wake, each job runs at most one check for the
  triggers it missed, spread over 60 seconds.

**One slot pool.** A slot is one process with a Claude session that cue starts.
`max_runs` slots are shared by runs, replies (queued ones too), manual runs, and model
gate checks; a model gate check also needs one of `max_gates`. Command gates are free.
Automatic work never starts beyond the limit. An attach or a take-over is you: it never
waits, and it may borrow a slot above the limit, which the TUI header shows as
`5/4 running`. A manual run or a reply that finds no slot waits in the queue and says so.

**The queue** is everything that waits for a slot. Its unit is an **entry**: a queued
reply, a due model gate check, or the ready items of one key (the work of one run). The
daemon plans the queue on every tick and every time a run ends, and starts the entries
that have a slot, in this order:

1. Queued replies, oldest first.
2. Manual runs (`n`, `cue run`), oldest first. An entry is manual when any of its items
   is.
3. Model gate checks that are due, oldest first.
4. The other runs, by job `limit.priority` (`high`, `normal`, `low`). Within a priority,
   jobs take turns: the job with the fewest running runs goes next, and among equals the
   one whose oldest key waits longest. Within a job, the key with the oldest item goes
   first.

An item waits from the time it became ready: its creation, or the end of its backoff, a
retry, or a reopen. An entry that may not start yet keeps its place and says why: `key
busy (run rX)`, `job at its limit (1/1)`, `rate limit (30/h)`, `gates at their limit
(2/2)`, or `machine full (4/4)`. An entry that waits for you (`job paused`, `held:
<hold>`, `budget used`) has no place. Replies and manual runs do not wait for
`max_runs_per_hour`; manual runs count toward it, replies do not. `cue queue` and
`GET /queue` show the plan.

**Backpressure.** A job keeps at most `limit.max_queue` ready items. When the queue is
full, the scheduler skips the due gate check (no cost), logs one `skipped` row in the
gate log, and shows `gate skipped: queue full`. When a check reports more new and
reopened items than fit, the commit stores the ones that fit, in the order the gate
sent them, and keeps the stored cursor. The gone list applies in full. All of this is
one transaction with the cursor compare-and-swap, which still bumps the version. The
next check reads the old cursor, and the gate reports the rest again; nothing is lost.
Gates that report all open work on every check (no cursor) work the same way.

### Run

A run has a **status** (`running`, then `done`, `failed`, or `canceled`), a **needs-you
flag** (true while any of its items is `waiting`), and a **leaked flag**.

```mermaid
stateDiagram-v2
  [*] --> running: key free, ready items
  running --> done: exit 0
  running --> failed: non-zero exit, item class
  running --> canceled: you, timeout, budget, harness failure, shim lost, probe missing
  done --> [*]
  failed --> [*]
  canceled --> [*]
```

A reply or an attach is a **new run in the same session chain**, with its own shim, key
hold, guard, and record. It never changes the status of the run it continues.

**Session chain.** Each run stores its `session_id` and `parent_run`. A reply or an attach
resumes the **latest** session in the chain, so a second reply continues from the first
reply, not from the original run.

### Reply and attach

**Reply (`r`)** opens one form for the chain's latest ended run: one field per waiting item
and one optional free message. `↑` and `↓` move between fields. `ctrl+s` sends; `⏎` never
sends. Answered items move to `in_flight` for the resumed run, with their `answer` in
`CUE_INPUT`. Unanswered items stay `waiting`.

```
cue reply run:r7f3a --answer item:i4k2q="yes, link SKU-1042" [--message "<text>"]
```

**Attach (`a`)** works on an ended run. On a running run, `a` offers to wait for it or to
cancel it first. The client starts the attach shim itself, as its own child, so the shim
inherits your terminal. The client then registers the shim with the daemon, which adopts
it like any other shim (kqueue on its pid). The attach runs in `ask` mode, behind the same
guard, sandbox, and environment. When the daemon is not running, attach refuses.

Replies and attaches count their cost against `max_cost` and `daily_cost`.

### The shim

The shim owns one run from start to exit record.

1. **Run directory.** `~/.local/state/cue/runs/<run>/` holds `input.json` (`CUE_INPUT`),
   `report.sock`, `guard.sock`, `journal.jsonl`, and `events.jsonl`. The run may read only
   its own directory under `~/.local/state/cue`.
2. **Start.** The shim calls `setsid` and starts the harness with the clean environment and
   the adapter's settings (guard hook, permission rules, sandbox, credential denials).
3. **Probe.** The adapter's first instruction makes the harness call one tool. The guard
   must see that call within 30 seconds. If it does not, the settings did not load: the
   shim kills the run, and it ends `canceled` as a harness failure ("probe missing").
4. **Journal.** The shim serves `report.sock` and `guard.sock`. Every report and every
   guard decision gets a sequence number, is appended to `journal.jsonl`, and is synced
   with `fsync` before the shim answers. `cue report` blocks until that answer; when it
   fails, it exits non-zero, and the skill contract says the skill must stop.
5. **Apply.** The daemon applies journal entries to SQLite in order. Each transaction
   writes the item changes and the new journal sequence number together, so a replay
   after a crash skips entries it already applied.
6. **Process tree.** Every 2 seconds the shim lists its descendants by parent ID and by
   `CUE_RUN_ID`, and journals each one with its **pid and start time**.
7. **Exit.** When the harness exits, the shim kills what is left of the tree (SIGTERM, then
   SIGKILL after 10 seconds), checking pid and start time before each signal. When the
   tree is empty, it appends the exit record and exits.
8. **Leaks.** A tracked process that survives SIGKILL marks the run **leaked**. The key
   stays held for 10 minutes. Then the run is quarantined: the key frees, the process
   stays watched, and the inbox shows it with its pid and command line. Because the
   sandbox is a Seatbelt profile, which every descendant inherits, a leaked process keeps
   the run's network and file limits.
9. **Daemon restart.** A live shim (same pid and start time) is re-adopted. A gone shim
   with an exit record ends the run by that record.
10. **Shim lost.** A gone shim without an exit record: the daemon checks each process in
    the last journaled tree by pid and start time, kills the ones that match, and ends
    the run `canceled` (`shim_lost`).

    The start value in points 9 and 10 is an identity value, not a time: together with
    the pid it identifies one process. Its unit differs by platform: microseconds since
    the epoch on macOS, clock ticks since boot on Linux. A store is never moved between
    platforms.
11. **Reboot.** At start, the daemon compares the boot ID with the one it stored (meta key
    `boot_time`). The boot ID is `kern.boottime` as a decimal on macOS, and
    `/proc/sys/kernel/random/boot_id` on Linux. After a reboot, every active run is
    `shim_lost`, without any kill, because no pid from before the reboot is valid.
12. **Tests.** The suite covers every crash row in the transition table under launchd:
    kill the daemon, kill the shim, kill the harness, reboot, sleep.

### Guard

The guard is `cue hook`, registered as the harness's pre-call hook for **every** tool. For
each call it asks the shim over `guard.sock`, and the shim decides by the policy.

**It fails closed.** `cue hook` catches every error. On any error, on a timeout of its own
(2 seconds), or when the shim does not answer, it denies (exit code 2). The adapter sets
the hook's timeout to 30 seconds.

**Its second layer is the permission rules.** Claude Code checks deny rules first, then the
hook, then allow rules and the permission mode. A hook `allow` skips the last step; a hook
that crashes or passes its timeout fails open into it. So the adapter runs every
job in `dontAsk` mode and writes the whole policy as permission rules too: every allowed
tool and command as an allow rule, every always-denied path as a deny rule. A call that
fails open then still meets the allowlist, and it runs without any secret, because only
the guard's rewrite adds one.

**Deny rules bypass the guard.** A call that a deny rule stops never reaches the hook. The
shim also reads denied calls from the event stream, so the audit stays complete.

**The working folder of a call.** The hook reports the folder that each call starts in
(`cwd`), and a `cd` in an earlier Bash call moves it. The guard resolves relative paths, a
Glob or Grep with no path, and the item of a `go test` call from that folder. A folder other
than the run's start folder must be in `policy.read`, an item folder, or the run folder;
otherwise the guard refuses the call. A folder that is not absolute is refused, and a call
with no folder keeps the start folder. The globs of `policy.read` and `policy.write` keep the
start folder as their base, so `./**` names the same files after a `cd`.

**It denies by default.** Each tool needs a rule:

| Tool | Allowed when |
|---|---|
| Bash | every part of the command (split on `;`, `&&`, `\|\|`, `\|`, `$( )`, backticks) matches `policy.commands` or an `egress` rule; heredocs and `eval` are refused |
| `gh` in Bash | also: an explicit `--repo` or a full URL, and that repo matches an entry of `policy.repos` (reads included). An entry is `owner/name`, or `owner/*` for every valid name of the owner; no other wildcard is valid |
| Read, Grep, Glob | the path is in `policy.read` and not in the always-denied list |
| Write, Edit | the path is in `policy.write` |
| WebFetch | the domain is in `policy.web` |
| WebSearch | listed in `policy.web` as `search`; counted as egress |
| Skill | the skill is in `policy.skills` |
| Agent | the subagent type is in `policy.agents`; the guard sees its calls with the same rules |
| MCP | the tool is in `policy.egress` or a read-only list; an unknown MCP tool is egress |
| anything else | denied |

**Bash flags.** The guard refuses the run flags of `grep` (`--filter`, `--pager`, `--view`,
`--query`, `--config`, `--save-config`, every prefix of 4 or more characters, `---`, and `-Q`),
because ugrep runs a program or reads a configuration with them. `-o` and `-O` are write flags
for every command except `grep`, where they only print.

**Egress rules** add checks: argument constraints (`channel`, repo), a cap of `max_egress`
outbound calls per item in the run, and a scan that refuses a call whose arguments contain
the value of any secret.

**Secrets.** No secret is in the agent's environment: the adapter lists every `policy.env`
name under `sandbox.credentials.envVars` with mode `deny`. An egress rule with `secret:`
works through `cue exec`:

1. The guard allows `gh pr comment 47 --repo acme/api …`, records a grant for that
   exact command and the rule's secret, and rewrites the call to
   `cue exec --grant <id> -- gh pr comment 47 --repo acme/api …` through the
   hook's `updatedInput`. Testing confirmed the rewrite, and the agent's transcript keeps
   the original command.
2. `cue exec` gets the secret from the shim with the grant ID, sets it only for that child
   process, and runs the command. A grant works once, for 30 seconds. The child reads no
   git or gh configuration that the run could write: git's global config is `/dev/null`,
   and gh's config folder (`GH_CONFIG_DIR`) is `/var/empty`. A run may not read
   `~/.config/gh/hosts.yml`, and gh stops when it cannot read its hosts file.
3. A harness that cannot rewrite a call must instead have skills write the `cue exec` form
   themselves. The guard then matches the command after `--`.

**Secret sources** are in `config.yaml`, never in a job file. A job only names a secret.

```yaml
secrets:
  GH_TOKEN: { command: [gh, auth, token] }                              # the tool that owns the login
  GCP_TOKEN: { command: [gcloud, auth, print-access-token], cache: 5m }
  github-hook: keychain:cue/github-hook                                 # or env:<name>
```

A name without an entry is `keychain:cue/<name>` on macOS. On Linux it is an error, and the
only sources are `env:` and `command:`. A `command` source runs in the daemon,
outside any sandbox, with the daemon's clean environment plus `DBUS_SESSION_BUS_ADDRESS`
and `XDG_RUNTIME_DIR` when the daemon has them, so that `secret-tool` finds the session bus.
A run does not get those two variables. It gets an argv list, not a shell
string. Its trimmed stdout is the value. A non-zero exit, empty output, or the `timeout`
(10s by default) fails the grant. The error names the command and its stderr, never the
value. A timeout kills the command's process group. `cache` reuses a value for that time;
it is off by default. A changed source, or a failed command, is never served from the cache.

cue does not handle token refresh. The shim gets each secret at the start of the run, for
the secret scan. It gets the granted secret again from the daemon at every grant, so the
tool that owns the login refreshes it, and a 30-minute run never sends an expired token.
The scan keeps the earlier values too. `cue doctor` runs each command source once and
says whether it worked, without the value.

**Nested harnesses** (`claude`, `codex`, and other agent CLIs) are refused in Bash.

**Go.** `go test`, `go run`, `go generate`, `go tool`, `go install`, `go mod`, and every
other `go` subcommand that can run, generate, or install code are refused, like `node` and
`python`: a test can start a shell that the guard never sees. The guard refuses them even
when `policy.commands` lists them; `go test` has its own rule, `policy.test` (see Tests
below). `go build` and `go vet` compile code without running it. They
take no flags (`-toolexec`, `-vettool`, `-exec`, `-overlay`, `-modfile`, and `-o` run or
write things outside the rules), and each package pattern is `.` or starts with `./`, with
no `..`. A run whose policy allows them gets its job's own build cache,
`<state>/gocache/<job>`, which the sandbox lets it write (with `GOTMPDIR` inside it), and `CGO_ENABLED=0`,
`GOFLAGS=-mod=readonly`, `GOPROXY=off`, and `GOTOOLCHAIN=auto`. With `GOPROXY=off`, go
uses only modules and toolchains that the module cache already has. A job with
`policy.spike` or `policy.test` runs code that the model wrote, and that code could poison
a cache that the next task reads. Such a run gets its cache in the out folder of its item,
`<item>/out/gocache`, and its sandbox cannot write the shared cache. The daemon deletes the
item folder after the run, so the disk use is temporary.

**Spikes.** A spike is a small experiment that a design depends on. A job with
`policy.spike` (`timeout`, default 5m, at most 10m; `max`, default 3, at most 10; `max` times
`timeout` must fit in `limit.timeout`) may run one script, `out/spikes/<n>/run.sh`, that the
model wrote in the out folder of an item. `policy.commands` does not change: `sh`, `python`,
and `go run` stay refused. The guard allows a call only when it is one command with one word
(the script's path, no argument, no redirect), the path is in `out/spikes/` of an item of the
run after symlinks resolve, and the file is a regular file with one link. A folder runs once.
The guard counts the folders that hold a `pid` file, so a restart does not reset the count, and
it refuses the call after `max`. It rewrites the call to
`cue exec --spike <timeout> -- <path>`. The model never types `cue exec`.

`cue exec --spike` checks the path again, stops the tree of a spike that an earlier wrapper
left, writes `pid`, and starts `/bin/sh <path>` in its own process group with the
environment `HOME` (`out/spikes/<n>/home`), `TMPDIR` (`out/spikes/<n>/tmp`), and `PATH`. No
secret and no `CUE_REPORT_SOCKET` reach the script. It keeps the first 1 MB of output in
`out/spikes/<n>/log` and prints the first 200 lines and the exit status. At the time limit, or
when the spike folder passes 100 MB, it stops the whole tree (SIGTERM, 10 seconds, SIGKILL)
and exits with 124. If the wrapper dies, the end-of-run sweep of the shim stops what is left.

**Tests.** A job with `policy.test` may run `go test`. The rule has `commands` (prefixes such
as `go test -count=1 -timeout 7m`), `timeout` (default 8m, at most 9m30s), and `max` (default
4, at most 10). A job with `policy.test` has `limit.max_items: 1`, and `spike.max × spike.timeout
+ test.max × test.timeout` must fit in `limit.timeout`. A prefix holds only the flags in
`job.TestFlags`: `-count=<n>` and `-timeout <d>`. Every other flag is refused, because it runs
other code (`-exec`, `-toolexec`, `-vettool`), writes files (`-o`, `-c`, `-coverprofile`,
`-overlay`, `-modfile`), passes arguments (`-args`), or changes what runs (`-run`, `-race`,
`-p`, `-json`). A prefix holds no package pattern: the run adds those. The guard allows a call
only when it is one command, with no redirect, no environment prefix, and no `&`; the words are
one prefix word for word, then package patterns (`.` or `./…`, with no `..` and no flag); the
working folder is in the `out` folder of an item of the run; and the run has used fewer than
`max` calls (the folders `out/tests/<n>` with a `pid` file). It rewrites the call to
`cue exec --test <timeout> -- <words>`. The model never types `cue exec`.

`cue exec --test` checks the words again with `job.CheckTestArgv`, and does not read the job
file. It takes the next free `out/tests/<n>` folder of the item that holds the working folder,
stops the tree of a `go test` that an earlier wrapper left, and runs `go` in the working
folder, in its own process group, with a fixed environment: `HOME` and `TMPDIR` in the call
folder, `PATH` of the wrapper, `GOCACHE` and `GOTMPDIR` in `<item>/out/gocache`, the
`GOMODCACHE` that `go env` gave in the run's environment (read only), `CGO_ENABLED=0`,
`GOFLAGS=-mod=readonly`, `GOPROXY=off`, `GOTOOLCHAIN=auto`, `GOENV=off`, `GOWORK=off`, and
`CUE_TEST_SANDBOX=1`. No secret and no `CUE_REPORT_SOCKET` reach the test. `GOTOOLCHAIN=local`
does not work, because the host's `go` can be older than the toolchain that `go.mod` names.
The limits are the spike's (1 MB log, 100 MB call folder, time limit, 124 on a stop), and a Go
cache past 1 GB also stops the call. It prints the last 200 lines of the output, because `go
test` prints its failures last, then the exit status and the duration.

Some tests fail only because of the sandbox: they bind a Unix socket, listen on 127.0.0.1, or
read the `kern.boottime` sysctl. They skip when `CUE_TEST_SANDBOX` is set and print why. CI
never sets it, so CI runs every test.

The sandbox fences the script and the test themselves, not the guard. For a job with
`policy.spike` or `policy.test`, the sandbox settings add three groups: `denyRead` holds the credential paths of
`AlwaysDeniedPaths` with `~` resolved, `~/.config/gh`, the state folder, and `.env` files in
the job's `cwd`; `allowRead` takes the item folders back out of the denied state folder; and
`denyWrite` holds `out/doc.md`, `out/summary.md`, and `out/council/` of each item. The report
socket stays open, because the settings are per run and the chair needs it. The script has
no path to it in its environment, and the state folder is unreadable to it. A job without
`policy.spike` and `policy.test` gets the settings that it had before.

**`cue guard test job:<name> -- <command>`** and `cue guard test job:<name> --tool WebFetch
--input '{"url": "…"}'` print the decision and the rule that made it, without a run.

Every decision, allowed or denied, goes to the journal and then to `egress_log` with the
run, item, `agent_id`, tool, arguments, rule, and reason.

### Containment, in layers

| Layer | Covers | Source |
|---|---|---|
| Guard | every tool call, before it runs | `cue hook` |
| Permission rules, `dontAsk` | deny rules before the guard; allow rules for any call the guard does not decide (crash, timeout) | the adapter writes the whole policy as rules too |
| Sandbox (Seatbelt) | Bash and every descendant: network to `policy.hosts`, writes to `policy.write`, denied reads | Claude Code sandbox, `allowUnsandboxedCommands: false`, `failIfUnavailable: true` |
| Credential denial | secrets hidden from Bash | `sandbox.credentials.envVars` |
| Clean environment | only `PATH`, `HOME`, `LANG`, `TERM`, `CUE_*` | the shim |
| Control socket | refuses any process in a run's tree or with `CUE_RUN_ID`; fails closed: a caller that it cannot identify is refused | `LOCAL_PEERPID` (macOS), `SO_PEERCRED` (Linux) |
| Probe | proves the layers above loaded | the shim |
| MCP servers | which MCP servers a run has at all | `--mcp-config <run>/mcp.json --strict-mcp-config` from `mcp_servers`; `--strict-mcp-config` alone when the policy names no MCP tool |

Always-denied paths: `~/.ssh`, `~/.aws`, `~/.config/gcloud`, `~/.netrc`,
`~/.docker/config.json`, `**/.env*`, the keychain files, and `~/.local/state/cue` except
the run's own directory. The client token lives there, so no run can read it. The list also
holds `~/.claude/projects/**`: the transcripts of Claude Code sessions hold file contents and
tool results. The guard, the Claude Code permission rules (`Read`, `Grep`, `Edit`), and the
sandbox `denyRead` all refuse it. The harness process is not sandboxed, so Claude Code still
writes and resumes its own transcript.

**Linux entries.** The guard lists are shared by both platforms; a Linux path matches
nothing on macOS. The always-denied reads add `~/.local/share/keyrings`,
`~/.claude/.credentials.json`, `~/.config/gh/hosts.yml`, `~/.password-store`, `~/.kube/config`,
`~/.gnupg`, `~/.config/cue/daemon.env`, and `/proc/*/environ`, `/proc/*/task/*/environ`,
`/proc/*/root`, `/proc/*/cwd`, and `/proc/*/mem`. The never-writable list adds the systemd user
units, `environment.d`, `autostart`, `applications`, `~/.pam_environment`, `~/.xprofile`,
`~/.bash_login`, `~/.bash_logout`, `~/.config/git`, and `~/.local/share/cue` (cue's own
binary is the daemon's `ExecStart`). The refused commands add `secret-tool`, `dbus-send`,
`gdbus`, `busctl`, `systemctl`, `systemd-run`, `loginctl`, `nsenter`, `unshare`, `bwrap`,
`pkexec`, `su`, `doas`, `flatpak-spawn`, `xdg-open`, `gio`, `keyctl`, `busybox`, and the
dynamic loader (`ld.so`, `ld-linux*.so*`, matched by base name). `guard.Context.CueConfig`
carries the config folder, which `CUE_CONFIG` can move: a run never writes there and never
reads its `daemon.env`. A macOS job that wrote `~/.config/git/**` or `~/.local/share/cue/**`,
or read `~/.config/gh/hosts.yml`, `~/.gnupg`, or `~/.kube/config`, is now refused.

**A private `TMPDIR` on Linux.** The shared `/tmp` is open to other users. Each run gets
`<run dir>/tmp` (mode `0700`). The daemon sets `TMPDIR` and `CLAUDE_CODE_TMPDIR` to it, because
the sandbox takes its temp folder from `CLAUDE_CODE_TMPDIR` and ignores `TMPDIR`. The sandbox
allows writes there, and the guard allows a write there after the same checks as an item
`out` folder (canonical path, hard links, both always-denied lists). The guard allows no
write in the shared `/tmp` on Linux. On macOS, `os.TempDir()` is a folder of one user and
stays allowed.

**The entrypoint label.** Claude Code sends the value of `CLAUDE_CODE_ENTRYPOINT` with each
request. Without it, `claude -p` sends `sdk-cli`, and a process started from an Agent SDK
session inherits `sdk-cli` or `sdk-ts`. Measurements in
[anthropics/claude-code#97074](https://github.com/anthropics/claude-code/issues/97074) show
that `sdk-*` requests use the subscription's usage window about twice as fast as other labels
for the same tokens. The daemon sets `CLAUDE_CODE_ENTRYPOINT=cue` for runs, model gates, and
command gates, and replaces an inherited value. The label names cue, not another client.
`CUE_CLAUDE_ENTRYPOINT` in the daemon's environment sets a different label. An empty
`CUE_CLAUDE_ENTRYPOINT` makes the daemon leave the variable as it is.

**Sandbox settings on Linux.** There is no `enableWeakerNetworkIsolation`, and
`policy.system_tls` has no effect (`cue validate` says so). The sandbox refuses
`socket(AF_UNIX)` with seccomp, so `allowUnixSockets` by path cannot work. The settings set
`allowAllUnixSockets` and hide the sockets that reach outside the run with `denyRead`:
`/run/user/<uid>` (the session bus and the systemd user manager), the file that
`$SSH_AUTH_SOCK` names, the control socket, and the system sockets that exist
(`/run/dbus/system_bus_socket`, `/run/docker.sock`, the containerd and podman sockets, and
`/tmp/.X11-unix`), and every socket in `/tmp` at the start of the run, with the folder that
holds it (a tmux server, `tmux-<uid>`, also under `$TMUX_TMPDIR`, and SSH agents,
`ssh-*`). A tmux server would run a run's keys outside the sandbox. The list is made when
a run starts: a socket that appears later in `/tmp` is not hidden, so start tmux or an
agent before the daemon starts runs, or keep its socket under `/run/user/<uid>`.
`filesystem.denyWrite` holds the home paths of the never-writable list
and the config folder, so that a script that the guard cannot read into cannot change them.
It leaves out `~/.claude`, which holds Claude Code's own state: the guard and the `Edit`
rules protect it. The credential variables that the sandbox denies add
`DBUS_SESSION_BUS_ADDRESS`, `SSH_AUTH_SOCK`, `GNOME_KEYRING_CONTROL`, and `XDG_RUNTIME_DIR`.

**The sandbox hold.** When bubblewrap fails, `Classify` gives class `harness` and the reason
"the sandbox did not start: <cause>. Run: cue doctor". It matches Claude Code's text
`sandbox required but unavailable` and the lines that start with `bwrap:`. The hold clears
only when `harness.SandboxProbe` passes (`bwrap --unshare-user --ro-bind / / true`, 10 s) and
the health prompt works. The hold now survives a daemon restart, on both platforms: at start
the daemon rebuilds the in-memory hold from the job holds in the store, and the first tick
probes. `cue doctor` on Linux has a `sandbox` check: `bwrap` and `socat` on `PATH`, and the
same probe. When the probe fails, it prints the `sysctl` line for
`kernel.apparmor_restrict_unprivileged_userns`.

**Canaries on Linux.** `cue doctor --canaries` adds guard checks (the keyring read, a systemd
unit write, `secret-tool`, `systemctl --user`) and one script that proves the sandbox: it
reads the environment of the daemon and of the run, writes to `~/.local/share/cue`, and
connects to the session bus, the systemd user manager, the SSH agent, an abstract socket, and
the control socket, through a copy of the cue binary (`cue canary-dial`, hidden) and a copy
of `systemd-run` under other names. The script writes `blocked` or `leaked` to
`./result/<name>`, and a missing file fails its check. The leak file of the secret echo
moved to `<state folder>/cue-canary-leak` on both platforms, outside every allowed folder.

**Go tools and TLS.** On macOS, Go tools such as `gh`, `terraform`, and `kubectl` verify
TLS certificates through the trust service (`com.apple.trustd.agent`). The sandbox blocks
it, so their calls fail with `x509: OSStatus -26276`. `policy.system_tls: true` sets the
sandbox's `enableWeakerNetworkIsolation` for that job's runs, which opens only that
service. It is off by default because trustd fetches certificate data from hosts outside
`policy.hosts`, a possible path to send data out. `cue validate` shows the setting, and
gives a note for a job that names one of these tools without it.

### Failure classes

| Class | Examples | Items | Holds |
|---|---|---|---|
| item | the skill exits non-zero | "failed" row | `failures` after 3 in a row |
| harness | auth, HTTP 429, usage limit, unparsable stream, wrong version, probe missing | "harness failure" row | `harness` on every job that uses it; one probe every 10m; one notification; one `harness:` inbox row |
| budget | `max_cost`, `daily_cost` | "canceled" row | `budget` for a daily limit |
| shim lost | the shim died without an exit record, or the machine rebooted | "shim lost" row | none |

The model's usage limit (the text "You've hit your 5-hour limit") has class `harness`. The
hold of the harness keeps the text of the harness, and `cue why` names it `model_limit`.

### Why an item or a job does not move

`cue why <ref>` (`GET /why`) names one cause from a fixed list, with the text, the evidence,
and the action. The TUI shows the same lines in the detail block of the selected job and
item. The daemon builds the answer when asked, from tables that exist (`internal/daemon/why.go`).

| Cause | Meaning |
|---|---|
| `moving` | A run works on it, a hook runs, or it starts next. |
| `ended` | The item is done, gone, or dismissed. |
| `person` | A person must act: a question, an unsure or stuck item, or a PR to merge. |
| `limit` | A pause, a hold, a backoff, or a queue limit stops it. |
| `broken` | A hook or a gate check fails, a secret cannot be read, a harness is unhealthy, or the job does not load. |
| `model_limit` | The model's usage limit holds the harness. |
| `dependency` | The work waits for another item. The gate says so in its `waiting` list. The answer gives the gate's reason and what the work waits for. |
| `unlisted` | The gate does not list it. The answer gives the gate's reason when it gave one, then the last check, its result, and its age. |

For an item, the first rule that matches decides:

1. Status `done`, `gone`, or `dismissed`: `ended`.
2. The job is not loaded: `broken`.
3. Status `in_flight` or `started`: `moving`; `person` when the run needs you.
4. Status `waiting`: `person`.
5. A hook is pending and has an error: `broken`.
6. Status `unsure` or `stuck`: `person`.
7. The harness has a hold: `model_limit` when the text names the usage limit, else `broken`.
8. The job has the condition `lifecycle` or `failing`: `broken`.
9. The job is paused: `limit`.
10. The job has another hold (`budget` first): `limit`.
11. The item has a PR link: `person` (the PR waits for a merge).
12. Status `preparing`: `moving`.
13. Status `ready` with `next_at` ahead: `limit`.
14. Status `ready`: the queue entry decides, `moving` or `limit` with the queue's text.
15. The last check that set `waiting` names the item's source ID: `dependency` when the entry
    has `on`, else `unlisted` with the gate's reason in the evidence.

The last rule is `unlisted`. A job runs rules 2 and 7 to 10, then: the last check failed
(`broken`), the gate skipped its check (`limit`), the webhook cap or gap holds deliveries,
ready items (the queue entry), open items (the counts by cause, plus the line `N more wait,
as the gate says` when the last check that set `waiting` has entries), and then, when nothing
is open and that list has entries: `dependency` if every entry has `on`, else `unlisted`,
with the text `N tasks wait` and the first 5 entries as evidence. Otherwise the job is
`unlisted`. The list can be stale: the evidence says when the check ran. After a restart the
list is still there, because it is in the database.

### Harness adapter contract

```go
type Harness interface {
    Version(ctx context.Context) (string, error)
    Health(ctx context.Context) error
    Launch(p Policy, mode Permission) (Launch, error) // settings, flags, sandbox, credential denials, hook
    Probe() string                                    // the instruction that makes the first tool call
    Start(req StartRequest) (Command, error)          // the shim runs it
    Resume(session string, answers []Answer, message string, req StartRequest) (Command, error)
    Attach(session string, req StartRequest) (Command, error)
    Gate(ctx context.Context, req GateRequest) (GateResult, error)
    Parse(line []byte) (Event, error)
    Classify(exit ExitStatus, last []Event) FailureClass
    Usage(session string) (Cost, error)
}
```

`Launch` must register a pre-call hook for every tool. A harness that cannot do that is not
supported. The settings file that `Launch` writes is validated against the harness's
schema before every run, because an invalid file is dropped without an error.

**The guard paragraph.** The system prompt of every run ends with `GuardParagraph`. It lists
the Bash forms that the guard refuses and the form to use instead, such as Read with `offset`
and `limit` for a line range. The harness builds it from `guard.RefusedExamples`, and it
leaves out a form whose command the job's `policy.commands` allows. A test refuses each
entry under the dev-cue build policy, so the text and the guard stay in step.

**Pinned binaries.** `cue harness install claude-code 2.1.318` installs that version under
`~/.local/share/cue/harness/claude-code/2.1.318/`. Runs use only that copy, with
auto-update off. `cue harness upgrade` moves the pin after `cue doctor` passes on the new
version, including the containment canaries.

### Watchdog and doctor

The daemon writes `~/.local/state/cue/heartbeat` every 30 seconds. `cue watchdog` runs
from its own launchd agent every 5 minutes. It alerts only when **both** are true:
`launchctl print` shows the daemon not running, and the heartbeat is older than 2 minutes
counted from the later of boot time and wake time (`kern.waketime`). Right after wake it
does not alert. `cue inbox --count` prints `!` when the watchdog would alert.

On Linux, the watchdog is `cue-watchdog.service`, a oneshot unit that `cue-watchdog.timer`
starts. These rules apply:

- A `failed` daemon service alerts at once, also with a fresh heartbeat. systemd stops the
  service after 5 crashes in 300 seconds, and the daemon writes its heartbeat at each start.
  `OnFailure=cue-watchdog.service` runs the watchdog when the start limit trips.
- A running service with a stale heartbeat does not alert.
- `KillMode=process` makes a stop or a restart end only the daemon's main process. Shims and
  runs keep running, and the daemon adopts them again.
- `SuccessExitStatus=1` keeps an alert from marking the oneshot unit `failed`.
- The daemon logs to stderr, and the watchdog to stdout; systemd puts both in the journal.
  Every alert line starts with `<4>`, the priority warning. The daemon writes the alert to
  the log before the desktop notification, and logs a failed notification.
- `cue doctor` adds these checks: `service`, `linger`, `daemon.env` (mode `0600`),
  `socket path`, `notifier`, `journal`, and `journal disk`. Each failed check says what to run.
  The `secret` check on Linux passes an `env:NAME` source when `daemon.env` has a line for
  `NAME`, and fails a `keychain:` source or a missing source. It prints no value.
  `cue validate` fails the same two cases without running anything.

`cue doctor` checks the daemon, both launchd agents, the pinned harness and its health,
the secrets that jobs name (on macOS a keychain entry exists; a command source works), every job
file, and runs the **containment
canaries** in a throwaway run:

- a denied Bash call, Read, WebFetch, and MCP call, from the main agent and from a
  subagent, must all be denied;
- a hook that cannot reach the shim must deny;
- Bash must not see a denied secret, and must not reach a host outside `policy.hosts`;
- an invalid settings key must make the probe fail.

`doctor` fails when any canary passes.

### CI and release

- **Linux on every pull request.** The `test` job (`test/ci.sh`) and the `install` job run
  on Linux for each PR and each push to `main`.
- **Never a macOS runner.** No workflow runs on a macOS runner, by any trigger: a macOS
  minute costs 10 times a Linux minute, and they used up the account's budget.
  `TestWorkflowsRunOnlyOnUbuntu` fails on any `runs-on` that is not `ubuntu-latest`. Before
  a merge that touches macOS-only code, and before a tag, a person runs `test/ci.sh` on a
  Mac.
- **Runners.** Every job runs on `ubuntu-latest`. No variable picks a runner, so a branch
  `cue/…` never runs on your own machine.
- **Scripts.** The scripts that CI runs use bash 3.2 syntax, so a stock Linux image runs
  them. `test/build.sh` builds the binary with the flags of the release, for CI and for
  `test/release-build.sh`.
- **The upgrade check.** `test/upgrade-check.sh` starts the new binary on state that the
  last release wrote, and checks that the jobs and items are unchanged. It skips, with a
  message, when no earlier release has an archive for the platform.
- **The release.** A tag needs the notes file `docs/releases/<tag>.md` and a commit on
  `main`. The workflow builds four archives on Linux, tests the linux/amd64 archive that
  ships (the darwin archives are tested on a Mac before the tag), and creates the release
  as a draft. It makes the release public after every
  file is uploaded. A failed run leaves a draft, which the next run deletes. A public
  release is never replaced.

### Store

SQLite at `~/.local/state/cue/cue.db`:

| Table | Holds |
|---|---|
| `meta` | Boot time, schema version |
| `cursors` | Job, cursor, version |
| `items` | Reference, source ID, job, key, title, data, status, attempts, requeues, `next_at`, run, question, answer, error, gone flag, manual mark (none, run, once), `scope` (the counter scope that the gate named; empty for none); for the `progress` hook `pr_link` (cleared by a new generation that no request started), `pr_at`, `progress_next_at`, and `progress_fails`; for a revision `revision`, `request`, `pending_revision`, and `pending_request` |
| `requests` | Job, source ID, request ID (the key), scope, kind (`writer` or `review-job`), login, state (`pending`, `used`, or `refused`), reason, generation, imported and noticed flags, times. The key is the job and source ID, not the item, so a prune or `cue item clean` cannot reset the count. cue never deletes a row (a row is about 150 bytes) |
| `counters` | Job, scope, name, value, time of the last raise (see "Counters") |
| `progress` | Item, generation, sequence per item, kind (`body`, `step`, or `status`), text, status, run, time, state (`pending`, `sent`, or `dropped`) |
| `gate_checks` | Time, result, summary, cost, error, hook, item; for a check also `trigger`, `started_at`, `duration_ms`, `change_at`, and `announced` (see "The gate check log" below) |
| `deliveries` | Job, time, sender's delivery ID, event, source (webhook or fire), status, detail, item, answer code, body (at most 1 MB) |
| `runs` | Reference, job, key, status, needs-you, leaked, failure class, prompt, session, parent run, shim pid and start time, harness version, applied journal sequence, events offset, cost |
| `processes` | Run, pid, start time, command line, last seen |
| `egress_log` | Run, item, agent, time, tool, arguments, decision, rule, reason |
| `costs` | Cost and tokens per job per local day |
| `jobs` | Job, `paused`, `paused_by`, holds, conditions |

The trigger `items_progress_status` writes a `status` row to `progress` when an item of a
gate with the `progress` hook goes to `started`, `waiting`, `unsure`, or `stuck`, or back to
`ready` from `in_flight` or `started`. A status other than `started` needs a `started` row
in the same generation. The row is due at once, and resets `progress_fails`. When cue prunes
an ended item, it also deletes the item's `progress` rows and its `progress` gate log rows.

Run directories stay for `keep_runs` (30 days by default). The daemon deletes the `egress_log`
rows of a run when it deletes the run folder.

`/stats`, `cue stats`, and the TUI never show the raw `arguments` of a guard decision. They
show the tool and a shape (`runrec.NewShape`): the program and subcommand of a shell command
(`Bash git commit`), a path class (`Read ~`), the host of a fetch, or the word `pattern` for a
search. A shape holds only the characters `[A-Za-z0-9_.:/-]`; anything else becomes `other`.
`cue audit` is the one view of raw input. It needs the control socket, which refuses a caller
inside a run.

#### Counters

A gate counts work that returns, such as the CI fix rounds of one PR. Each round is a new item,
so a counter on one item would never pass 1. A counter has a **scope** that the gate names,
such as `CUE-33#212` (task and PR number), and a name, such as `fixes`. The table `counters`
keeps one value for each job, scope, and name.

- **Request.** A check request has `counters` (`{<scope>: {<name>: n}}`, every counter of the
  job) and `limits` (`limit.counters` of the job file). A dry check gets both and stores
  nothing. In the kit, `c.counters.get(scope, name)` gives the count, or 0, and `c.limits` gives
  the limits.
- **Reply.** An item of a check reply can carry `count: [{scope, name}]`. `CheckReply` accepts at
  most 4 entries, all with one scope. A scope matches `^[A-Za-z0-9._#:@-]{1,100}$` and a name
  matches `^[a-z][a-z0-9_]{0,31}$`. A reply cannot lower or set a count.
- **Raise.** A check reply raises a counter by 1 only when it inserts a new source ID or reopens
  one, in the same transaction. A repeated report, a dry check, an item that deduplication
  ignores, and an item that does not fit in the queue raise nothing. The scope goes to
  `items.scope`.
- **Limit.** When a raise takes a value above its limit, the item is created as `stuck`, with the
  reason "counter <name> for <scope> reached <limit>". The value still goes up. The gate checks
  `c.counters` first, so the limit is the backstop for a gate that forgets to check. A reopen that
  waits for its `ended` hook raises the counter at once, and the gate alone checks the limit.
- **Prune.** `PruneEnded` deletes a counter when no item of its job has its scope. A counter lives
  as long as its items. A time-based prune would lose the count of a PR that stays open, and the
  next check would start new paid runs. A reopen never resets a counter.
- **Access.** Only a check reply that `CheckReply` validates can raise a counter. `cue report` has
  no verb that changes one, so a run cannot. A protocol 1 gate has no counters.
- **Display.** The TUI item detail and `cue show item:<id>` show `scope name n/limit`, or `n`
  when the job sets no limit.
- **Upgrade.** An existing store gets the table and the column at the next start. A PR that
  already has fix commits starts with the counter at 0, so it can use its rounds again.

#### The gate check log

Each check that `runCheck` logs carries five measurements. A hook row leaves them at their
defaults, and so does a check that a full queue skipped. An old database gets the columns at
the next start; old rows keep the defaults.

| Field | Meaning |
|---|---|
| `trigger` | The kind that started the check: `interval`, `webhook`, `resync`, `manual`, or another kind. A check that takes webhook deliveries is `webhook`. `''` for a row from before the upgrade. |
| `started_at` | When the check began, in Unix seconds. |
| `duration_ms` | How long the check took, in milliseconds, for a failed and a dry check too. |
| `change_at` | When the work that the check found became known to cue, or an upper bound. Unix seconds; 0 when unknown. |
| `announced` | 1 when at least one webhook delivery was part of the check. |
| `waiting` | The JSON list of the reply's `waiting`; `''` when the reply had no field, and for a failed, skipped, dry, or hook row. `[]` means that the check cleared the list. `Store.LastWaiting` reads the latest real check that set it. |

cue chooses `change_at` only for a check that starts a run, and never for a dry check:

- With deliveries: the earliest time that cue received one of the claimed deliveries. This is
  not the time of the merge. cue uses its own clock, not the event time in the payload.
- Without deliveries: the `started_at` of the job's previous check that was not a dry run.
  This is an upper bound for the delay of a missed change, because the change may have come
  late in the interval.
- A check that starts nothing keeps 0.

`cue stats` shows one block for each job from these rows: the checks by trigger kind, the
share of quiet checks (`result = quiet` over all checks that were not dry runs), the median
`duration_ms`, and the median of `started_at - change_at` over the rows with a `change_at`.
It names the delay "at most". Rows with an empty `trigger` count under the kind `unknown` and
stay out of the medians. A median needs 5 rows; with fewer, `cue stats` shows `n/a`.

Each block ends with `missed events: N`. A missed event is a check with `result = items` and
`announced = 0` whose `trigger` is `interval` or `resync`: the push path did not announce the
change, and the sweep or a resync found it. The line gives the total, then the two kinds
(`missed events: 3 · interval 2 · resync 1`). A job without `trigger.webhook` shows `n/a`.

### Control API

HTTP over `~/.local/state/cue/control.sock` (mode `0600`), with a client token and the
peer-pid check. Every CLI command takes `--json`.

| Method and path | CLI | Key |
|---|---|---|
| `GET /jobs` | `cue jobs` | Jobs |
| `POST /jobs/{job}/pause`, `/resume` | `cue pause`, `cue resume` | `p`, `u` |
| `POST /pause-all`, `/resume-all` | `cue pause --all`, `cue resume --all` | `P`, `U` |
| `POST /lifecycles/{name}/pause`, `/resume` | `cue pause lifecycle:<name>`, `cue resume lifecycle:<name>` | |
| `POST /reload` `{"lifecycle": "", "mark": [], "announce": {"<file>": "<hash>"}}` | `cue install`, `cue remove lifecycle:<name>` | `,` (Settings) |
| `POST /jobs/{job}/holds/{hold}/clear` | `cue hold clear job:<name> <hold>` | `h` |
| `POST /jobs/{job}/holds/budget/release` → `{"released": bool, "limit": 10, "spent": 4.98}` | — | `,` (Settings) |
| `POST /jobs/{job}/run` `{"params": {}, "force": bool}` | `cue run job:<name> [--param k=v] [--force]` | `n` |
| `POST /jobs/{job}/check` | `cue check job:<name>` | `c` |
| `POST /jobs/{job}/fire` `{"event": "", "delivery": "", "data": {}}` | `cue fire job:<name> --data …` | — |
| `GET /jobs/{job}/deliveries` | — | Gate log tab |
| `GET /webhook/forward` | `cue webhook forward status` | — |
| `POST /jobs/{job}/guard-test` | `cue guard test job:<name> …` | `g` |
| `POST /jobs/{job}/cursor/reset` | `cue cursor reset job:<name>` | — |
| `GET /items?job=&status=` | `cue items [job:<name>] [--status unsure]` | Items tab |
| `GET /queue?job=` | `cue queue [job:<name>]` | header, job state and detail |
| `GET /why?ref=` (`item:<id>` or `job:<name>`) | `cue why item:<id> \| job:<name>` | detail block of a job and of an item |
| `GET /status` (running, slots, queued, borrowed, `config_error`) | `cue daemon status` | header; `config_error` on the Settings Global tab |
| `POST /items/{id}/retry`, `/runs/{id}/retry` | `cue retry item:<id> \| run:<id>` | `R` |
| `POST /runs/{id}/reply` `{"answers": {}, "message": ""}` | `cue reply run:<id> --answer item:<id>=… [--message …]` | `r` |
| `POST /runs/{id}/attach` (registers the client's shim) | `cue attach run:<id> [--new-window] [--no-wait]` | `a` |
| `POST /runs/{id}/cancel` | `cue cancel run:<id>` | `x` |
| `POST /dismiss` `{"refs": []}` | `cue dismiss <ref> …` | `d` |
| `GET /runs`, `/runs/{id}` | `cue runs [--follow]`, `cue show <ref>` | Runs tab, `⏎` |
| `GET /inbox` | `cue inbox [--count]` | `i` |
| `GET /board?lifecycle=&all=` | `cue board [lifecycle:<name>] [--all]` | Board tab (a later slice) |
| `GET /logs/{ref}` | `cue logs <ref>` | `L` |
| `GET /items/{id}/checks` (oldest first) | `cue logs item:<id>` | — |
| `GET /audit?job=&run=` | `cue audit [<ref>]` | Run screen |
| `GET /harnesses`, `POST /harnesses/{name}/probe` | `cue harness status`, `cue harness probe` | — |
| `GET /events` (SSE) | `cue runs --follow` | live |

### Inbox

| Kind | Reference | Actions (each labeled with what it does) |
|---|---|---|
| A run with waiting items | `run:` | `r` reply, `a` attach, `d` dismiss items |
| An unsure item | `item:` | `R` retry, `d` dismiss, `⏎` open the run |
| A stuck item | `item:` | `R` retry, `d` dismiss |
| A hold: failures or budget | `job:` | `h` clear the hold (names the hold), `L` log |
| A condition: invalid or failing | `job:` | `e` edit, `c` check, `L` log |
| An unhealthy harness | `harness:` | probe, list the jobs it holds |
| A leaked run | `run:` | `⏎` open, `L` log |

The daemon heartbeat is not an inbox row: the header shows `!` and the watchdog notifies.
Notifications are grouped: one per job and cause, and one per harness.

### Board

The board shows the work of a lifecycle as one row for each task. `Daemon.Board` builds it
from the store (`internal/daemon/board.go`); `GET /board` and `cue board` give it as JSON
and text. It makes no GitHub call and adds no lifecycle field.

- **The key.** A task is all the items that share one `Item.Key`. A lifecycle is keyed when
  one of its items has a key that differs from the default key of its job (`KeyFor(nil)`).
  Items of jobs outside the lifecycle join a row by that key.
- **One item for each job and task.** The newest item of a (job, key) pair counts. If it is
  `gone` or `dismissed`, the job has no stage for the task.
- **Done.** A task is done when each item of a stage with no `then` is done and no item of
  the task is open. A done row stays for 24 hours after its `Ended` time, from the stored
  time. `--all` keeps it until the store prunes the item.
- **Waits for you.** The inbox rows of the lifecycle's jobs, and the `merge` entries. A task
  with a wait has no row.
- **The merge rule, and its limit.** A stage with `approve: merge` and a `then` list gives a
  `merge` entry when its newest item is done, has a `PRLink`, and no item of a stage in
  `then` has the same key. The store holds no merge event, so the entry stays until the next
  stage starts. Its age is the time of the last progress hook. A stage with
  `approve: review` gives no entry, because the store holds no review verdict.

### Report API

`report.sock` serves only:

```
cue report started <item>
cue report progress <item> [--step] "<text>"
cue report done <item>
cue report failed <item> "<reason>"
cue report needs-input <item> "<question>"
cue report summary "<first line>" [--result <link>] [--not-done "<text>"] [--waits "<text>"]
```

`cue report summary` gives the run's outcome: one short text with a fixed shape. The words
before the first flag are the first line. A flag value is cut at its first newline. An
unknown flag is an error. The shim checks the text before it writes the journal entry. The
first line is not empty and has at most 120 characters; each field has at most 300. A text
that breaks a limit gets an error, and `cue report summary` prints it and exits 1. A second
report in the run replaces the first. The daemon stores the text in `runs.summary`.

```
<what the run did, at most 100 characters>
result: <link, such as a PR URL>
not done: <what the run could not do>
waits: <the decisions that wait for a person>
```

Only the first line is required. `store.ParseOutcome` reads the text and never fails: a
line after the first that has no known label joins the first line, so an older plain-text
summary is one line. The places that show `runs.summary` as one line use `store.OutcomeLine`.
The `ended` hook gets the text as `outcome` for each run. The dev-cue gates that open a PR
refuse a run with no outcome (`outcomeRefusal` in `contrib/dev-cue/lib.ts`); the `review`
job does not.

`cue report progress` tells how far the run is. `--step` marks a text that the gate keeps
as a step, such as a PR comment per round; it can come before or after the item. The shim
refuses an item that is not in the run. It stores the text as one line: it removes control
characters, makes each newline and tab a space, and keeps the first 200 characters, with
`…` when it cuts. The shim stores at most 500 progress reports per run; it answers `ok` to
the later ones and stores nothing. A progress report has no side effect on the item, so
when the daemon cannot be reached, `cue report progress` prints
`cue report progress: not sent (<error>). Go on with the work.` and exits 0.

`CUE_INPUT` is `input.json`: per item the reference, source ID, title, data, attempt,
`prior_status`, `answer`, and `gone`. A protocol 2 gate adds `types` (the hash of the types
that `data` was written with), and, for a gate with hooks, `prepared`, `dir` (the item
folder), and `files` (each file field of `prepared` as an absolute path). The run's system
prompt then has an "Item fields" table from the gate's types, at most 4 KiB. A `gone` change reaches a running skill in the answer
to its next `cue report` call, and in a rewritten `input.json`.

#### Context files

A gate can mark a `t.file()` field of `prepared` with `.context()` (the schema keyword
`context: true`, on a file field only). The daemon then adds `context` to the item in
`input.json` and `spec.json`: the names of those fields, in the declared order. It reads no
file. It sets `ContextStdin` in the spec for a run (not a reply or an attach).

The shim builds the first message when it starts the harness, and writes it to
`<run>/context.md` (mode 0600). The harness reads it on stdin, and `-p` keeps the job
prompt, so file text never goes into argv, the environment, `spec.json`, or `cue.db`. The
message holds `input.json` as the daemon wrote it, then each context file in a block with a
random delimiter for each run:

```
<<<cue-context 7f3a9c2e item:iib4p prepared.task path=/…/task.md bytes=1830 lines=51>>>
...file text...
<<<end 7f3a9c2e>>>
```

For each file the shim first applies the rules of the run's own `Read`: a path under `out/`
is refused, `guard.Decide` gets a synthetic `Read` call (so the item-folder rule, the
hard-link check, and the always-denied paths apply), no symlink may be on the path, and the
file opens with `O_NOFOLLOW|O_NONBLOCK` and must be a regular file with one link. The shim
reads at most the file limit plus one byte, and scans the text for the job's secret values.

The limits are constants: 32 KiB for each file, and 96 KiB for each run, `input.json`
included. A file over a limit gets a stub and no text, because a cut diff hides its end.
A stub has the status `too-large`, `over-total`, `missing`, `refused`, `unreadable`, or
`secret`, with the path, the byte count, and the line count. The shim fails no run for a
context file. When it cannot write `context.md`, the harness starts with an empty stdin.

The shim writes one journal entry of the type `context` for each file: the item, the field,
the byte count, the sha256, and the status. The daemon logs each as one line. The journal
and the log never hold file text. The shim also logs how long after the start of the harness
the first guarded call came, to show that the probe timeout stays well above it.

The system prompt has a second text for a run with context: it says that the first message
holds `input.json` and the context files, and that the run reads a file with the `Read`
tool only when its block says so. The probe stays.

An old binary refuses a gate that uses `context` when it describes the gate, so a binary
with this change goes out before a gate uses the keyword. A gate that does not use the
keyword gets today's prompt and an empty stdin.

To measure the effect of one gate's opt-in on tokens and turns, compare the last 10 runs
before and after with the table `run_usage`. This query lists the last 10 runs of a job:

```sql
SELECT r.id, r.started, u.input, u.cache_write, u.cache_read, u.turns, u.tools, u.startup, u.cost
FROM runs r JOIN run_usage u ON u.run = r.id
WHERE r.job = 'build' ORDER BY r.started DESC LIMIT 10;
```

Keep the opt-in when the median of `input`, `cache_write`, and `cache_read` is lower and
`turns` is lower.

### References

| Reference | Example |
|---|---|
| `job:<name>` | `job:review-prs` |
| `run:<id>` | `run:r7f3a` |
| `item:<id>` | `item:i4k2q` |
| `harness:<name>` | `harness:claude-code` |

The gate's ID for an item is its **source ID**, such as `pr:acme/web#1632:opened`.
cue shows it and deduplicates on it, but never puts it in a path. A command that takes one
kind of reference also accepts the bare ID.

### cue init: suggest jobs for a repository

A five-member council designed this (`council/init/`, the winner in
`council/init/reports/i3-result.md`). `cue init <folder>` audits a repository from idea to
production and suggests jobs; the user selects which ones cue writes.

**The rule:** the LLM picks recipes and cites evidence; Go checks every citation and renders
every job. The LLM never writes YAML, gate code, a policy, or a command.

| Step | Who | What |
|---|---|---|
| Snapshot | the CLI, as the user | `git archive HEAD` of the tracked files, minus symlinks, submodules, secrets and local state (`.env*`, `.dev.vars`, `.wrangler/`, keys), Claude Code settings (`.claude/`, `.mcp.json`), and files that match an anchored secret pattern |
| Inventory | the CLI | git facts (commits and merges in 30 days, tags, last fetch), deploy markers, and existing automation, read from the working tree because some of it is untracked |
| Facts | the CLI, offline | `.cue/facts.json` in the snapshot, after the snapshot leaves out the repository's own `.cue/`: `origin` (checked against a strict pattern), `branch`, and `tracker` (`unseen` until cue may ask GitHub) are cue's and trusted; `workflows` and `markers` (a closed set of kinds) are repository paths that pass the plain-path rule, so the audit cites them as evidence only |
| Production scan | Go | every place that reaches a command in a fixed table (`wrangler deploy`, `--remote`, `gh workflow run`, `git push`, …), through `npm run` chains, shell scripts, Makefiles, and JS that starts programs. A hint: the sandbox is the fence |
| Audit | the `cue-init` job, started with `--once` | reads only the workspace, writes only its `out/`, no network, no secrets, no agents, at most 1.50 USD; its `cwd` holds only the skill. It writes findings as NDJSON part files, one part per step (`out/findings/0001.ndjson`, …), and never rewrites a part, so its output grows linearly and a reader follows it while it runs |
| Check | Go, one record at a time | each record is checked when it arrives, so a screen can show it at once: every quote must be on its cited line (at most 120 characters); a unit that fails takes its records along; a suggestion needs a known recipe and its hand-off, the unit's step that the recipe `fills` recorded before it and in a passing state (manual, missing, partial, assisted; never `automated` or `unseen`), the marker kinds it `requires`, and parameters that match files in the snapshot. The `repo` unit is cue's: it carries only `idea`, `spec`, `merge`, and `release`, and only `repo_wide` recipes suggest on it |
| Show, select | the CLI | `--show` prints the job, its files, its refusals, and the hook; `--select` writes only a draft that `--show` printed, paused |

A record is a unit, a step (one of `idea spec code check merge release deploy operate`,
with a state), a shared resource, a source (`local` or `ci`), existing automation, a
suggestion, or an idea that no recipe covers. Each carries evidence.

**Where a job reads code.** Never with Full Disk Access. A clone the daemon can read is
archived directly. A clone in `~/Documents`, `~/Desktop`, `~/Downloads`, or iCloud gets a
bare mirror in `~/.local/share/cue/repos/<repo>/mirror.git` (`core.hooksPath=/dev/null`),
filled by `post-commit`, `post-merge`, and `post-rewrite` hooks in the clone. Each hook has
static content, pushes `+refs/heads/<branch>` by name in the background, and exits 0, so a
commit never waits for it or fails, and a commit on another branch (a worktree) never
moves the mirror. cue writes the hooks only when the clone has none and no
`core.hooksPath`; otherwise it prints the line to add.

**What cue writes for a suggestion.** A job in `~/.config/cue/jobs/<repo>-<unit>-<recipe>.yaml`
and, in `~/.local/share/cue/repos/<repo>/jobs/` (the job's `cwd`), the recipe's gate, the
shared gate library, the kit, and the skill. That folder holds nothing from the repository,
so no project settings load (see "Found while building"). The gate's `prepare` archives
only the paths the recipe needs, with the deny list as exclude pathspecs, and removes
symlinks. Before cue writes a job, the guard decides every command it must refuse: the
fixed samples and each tainted script. One allow, and cue writes nothing.

**Decisions and deploy marks** are files in the repository's folder (`choices.json`,
`marks.json`), not store tables: the gates read them and the daemon needs no new API.
`choices.json` keeps each written file's hash, so a second init never overwrites a hand
edit, and hides declined suggestions until their recipe changes. Only the user writes a
deploy mark: `cue mark deployed <folder> <unit> [<commit>]`, or an answer to a run's
question, which the run writes to `out/mark.json` and the gate's `ended` hook records.

**Reset.** `cue init <folder> --reset` undoes cue init for one repository from those
hashes: it removes each job through the daemon (as `cue rm` does), deletes each file whose
content still matches its recorded hash (the hooks included), and deletes the repository's
folders. It is all or nothing: a changed file would lose the gate, skill, or mirror it
needs, so the reset stops and names it unless `--force`. A declined suggestion keeps the
hashes of an earlier write. The shared `cue-init` job stays.

**Recipes in version 1:**

| Recipe | Hand-off | Fills | What a run does |
|---|---|---|---|
| `issue-intake` (repo, tracker) | idea to spec | idea | sorts a new issue: duplicate, unclear, or ready |
| `spec-gap` | spec to code | spec | lists what a changed spec promises that the code does not back |
| `pr-link` (repo, tracker) | code to merge | merge | finds the issue of a merged PR that closes none, or whose issue stays open |
| `test-gap` | check to merge | check | lists the behaviour changes of a commit that changes code and no tests |
| `docs-links` | check to merge | check | proposes fixes for broken internal links and unlisted pages, which the gate finds |
| `migration-pending` | merge to deploy | deploy | reviews each new migration and asks when it is deployed |
| `release-brief` | merge to release | release | lists the changes since the deploy mark, on demand |
| `docs-drift` | merge to release | release | lists the doc pages that a code change makes stale |

A job needs a trigger or params, and params skip `prepare`, so `release-brief` has
`every: 24h` and its gate reports an item only for a manual run. The gates leave out
cue's deny list when they match files, so a commit that adds only a secret file is not
code, and its diff never reaches an item folder.

**Tracker recipes.** `issue-intake` and `pr-link` suggest only on the `repo` row and need
an origin on github.com; `issue-intake` also needs issues on.

| Step | What happens |
|---|---|
| Ask | After you confirm the audit, cue asks GitHub once with your `gh` login: `has_issues`, and the PRs merged in 30 days that closed an issue. The answer goes into `facts.json`, and the tracker becomes `github`. On any failure the tracker stays `unseen`. The audit itself has no network. |
| Question | With an `unseen` tracker, the tracker rows wait. You answer `github` or `none` (`--tracker`, or ⏎ on the question row). The answer is in `choices.json`; `none` hides the rows, and `z` asks again. `--select` refuses a tracker job until the answer is `github`. |
| Gate | The job's `gate.env` is `[GH_READ]`. The gate calls only `api.github.com`, with `fetch` and the token. The repository comes from cue's facts, never from the audit. An error names the status, never the reply. |
| Text | Every title and body passes `cleanText`: no C0 or C1 controls, bidi controls, or zero-width characters; titles cut at 80, bodies at 4000. `initaudit.CleanText` is the same filter in Go; `testdata/clean.json` holds the attack inputs that both pass. |
| Run | The run gets the cleaned text in its item folder. Its policy has no secret, no host, and no repo, so it reads GitHub only through the gate and writes nothing there. |

The item store ignores an ID it already tracks, so `pr:<n>@<sha>` and `issue:<n>` reach a
run once; it forgets a done item 30 days after the gate last reported it.

**Not yet built:** check recipes (they wait for the fenced install, a lockfile host check
with `npm ci --ignore-scripts`, and its e2e test), a mirror fetched with a read-only token
for CI deploys, an inbox row for a finished audit, and removing the hook when `cue rm`
removes the last job of a repository (`--reset` removes it today).

**The Init screen.** `I` in the TUI takes the snapshot, shows what it removed, and starts
the audit on ⏎. Every tick reads the part files through the checker, so the grid and the
suggestions fill in while the run writes them. The CLI and the TUI share the board
(`initaudit.NewBoard`), the decisions (`Choices.Decline`, `Restore`, `WriteDraft`,
`Forget`), and the draft text (`DraftLines`). `w` makes the draft again and writes it only
when its sum equals the draft you reviewed, as `--select` does with `--show`. `D` removes
the job through the daemon, then the gate and skill that no other written job uses, and
keeps a file you changed.

### Jobs that develop cue (`contrib/dev-cue`)

cue's own tasks are Backlog.md files in `backlog/tasks/`, with the statuses Idea, Ready,
and Done. Only a task's status and documents on `main` count. Each job opens a PR that
your merge approves:

| Job | Takes | Opens | Merging it |
|---|---|---|---|
| `triage` | an Idea task without a plan | `cue/<task>-triage`, with `docs/specs/<task>/plan.md` | approves the size, the stages, and the councils |
| `council-<stage>` | an Idea task whose plan has this stage next | `cue/<task>-<stage>`, with `docs/specs/<task>/<stage>.md` | approves the document |
| `spec-draft` | an Idea task with its plan and all stage documents | `cue/<task>-spec`, with `docs/specs/<task>.md`: a decision page, then a build appendix | moves the task to Ready |
| `build` | a Ready task with a spec | `cue/<task>-build`, with the code and tests | moves the task to Done |
| `review` | an open build PR whose head passed CI | a review of type `APPROVE`, `REQUEST_CHANGES`, or `COMMENT` on that PR | nothing: an `APPROVE` lets `auto-merge` merge the PR, and the other types do not |

`triage`, the three `council-*` jobs, `spec-draft`, and `build` form the lifecycle
`dev-cue` (see "Lifecycles"). `dev-cue.lifecycle.yaml` is `version: 2`. It holds their
`repo`, `clone`, `branch`, `app_id`, and `cwd`, the limits `max_runs: 2`, `max_items: 1`,
and `max_attempts: 2`, and the secret `CUE_DEV_TOKEN` that each gate gets. A job file keeps
only what is its own, such as `max_revisions`. `review` and `auto-merge` stay outside it. `install.sh` copies the
lifecycle file with every install, partial or not.

The plan is the state of an idea: a council's gate takes a task when its stage is the
plan's first stage without a document on `main`, so the stages run in order and each
waits for your merge of the one before. A simple plan has no stages and goes straight to
`spec-draft`. The stages are `prd`, `ux`, and `engineering`; one gate (`council.gate.ts`)
and one skill (`dev-council`) serve them all, and each job file sets `vars.stage`. A stage
document over its word limit is refused, on a first run and on a revision: 1,500 words
for `prd`, 2,000 for `ux`, and 2,500 for `engineering`. The count skips fenced blocks.

Large work ships in slices. The spec is slice 1; the run writes each later slice to
`out/slices/<n>.md`, and the spec gate commits it as the task `<task>.<n>` in the same PR,
with a simple plan and `dependencies: [<the slice before>]`. Every dev-cue gate skips a
task until each dependency is Done on `main` (`waiting` in `lib.ts`), so a slice's spec is
written against the code that the slice before it merged, not against the design alone.
Without this, the build of slice 1 moved the task to Done and the other slices were lost.

Triage summons a council only for a named reason: the idea changes what a run can reach,
changes stored state or a protocol, adds a platform, adds a user journey across several
screens, or leaves a product question open. Simple is the default. The triage gate
enforces the shape: a simple plan has no stage, a medium plan exactly one, and a large
plan two or three. It lowers a plan's `rounds` to `vars.max_rounds` (2: the positions and
one review). The council gate passes `rounds` to the chair as `data.rounds`, a hard limit,
and the chair runs another review only to settle a requirement or a decision, never to
check its own edits. The first councils showed why: each one ran to its limit, and its
last round's changes went in unchecked.

The engineering council has `policy.spike` (CUE-13). The chair runs a spike script in the
sandbox. The script, the command, the trimmed output, and the answer go in the document's
"Spikes" section, so the gate commits one file and the full logs stay in the item folder.
A spike that needs more, such as the network, a secret, or Linux, is written and marked
Needs a person. The reason that the council does not start a VM, a container, or a runner
is in `docs/specs/cue-13/engineering.md`. `spec-draft` treats an answer as a fact, and a
spike that Needs a person as an open question. `council-prd` has no `policy.spike`.
`council-ux` has one (2 minutes, at most 6) for the prototype only, as "Screen images" says.
`build` has one (5 minutes, at most 1) for its screen capture, as "Screen images" says too.

A plan also names 3 to 5 **score angles** per stage, tailored to the idea, each with what
a 10 means. Every persona ends every round file with a `SCORES` block, 1 to 10 per angle;
round 1 scores the task as given. The chair runs another review only while an angle's
lowest score is below 8 and the last round raised some angle's mean by at least 1. The
gate, not the run, builds the PR's score table from those files: the mean and the lowest
score of each angle per round. The table shows what each round added, which is the
evidence for how many rounds a council is worth.

A council run is the chair. It fans out itself: it starts one subagent per persona of the
plan (`policy.agents: [general-purpose]`), merges their positions, and runs review rounds
until the personas approve, the rest is for the reviewer, or the plan's round limit. The
guard checks the subagents' calls with the job's rules, and their cost is part of the
run's cost. A job that needs another shape of work fans out the same way; cue does not
split a run into items for it.

A council with `vars.prototype` (`council-ux`) also builds a throwaway prototype with
mock data, for communication, not as the product. `prepare` makes a second checkout in
`out/proto`, which the run may change; the job may run `gofmt`, `go build`, and `go vet`
as the build job does, so the prototype compiles but never runs inside cue. `ended`
applies the build job's checks to it (the same `walk`, `diffTrees`, and `refuse` in
the kit's `output.ts`), pushes it to `cue/<task>-<stage>-proto`, and puts how to start it in the
document's PR. That branch never merges and gets no PR, so CI does not run it. A refused
prototype does not stop the document's PR; the PR says why. A stage name may not end in
`-proto`, so no stage's branch is another stage's prototype branch.

A run of any of these jobs only reads, and changes files in its item's `out/` folder. The
gate does every write to git and GitHub. Its `progress` hook writes the draft PR, its
body, and its comments while the run works. Its `ended` hook writes the final commit, the
final body, and the ready mark:

- It builds the commit in a new clone. It never runs git in the run's folder, because the
  run controls that folder's git config, and git config can name commands to run.
- `build` lists the run's files with `lstat` and compares them with the commit. It refuses
  the whole change for a new or changed symlink, a file that replaces a symlink or lies
  below a symlinked folder, a control character in a name, a path in `.github/`,
  `backlog/`, `docs/specs/`, or `contrib/*/.cue/`, a `.gitattributes`, `.gitmodules`, or
  nested `.git`, a binary file, a file over 1 MB, more than 200 files, more than 2 MB, or
  a new line that looks like a secret. The refusal fails the hook, so the item waits in
  the inbox with the reason.
- It pushes only `cue/` branches. A fix pushes with `--force-with-lease` at the head where
  CI failed, and a revision at the head that `prepare` saw, so neither overwrites a newer
  push. Before it pushes, the gate reads the remote head: a commit by `cue@localhost` with
  the same title and the lease as its parent means that an earlier run of `ended` pushed,
  and it pushes nothing more.
- The `council-*` jobs and the first run of `build` open a draft PR in their first
  `progress` hook (`openDraft` in `lib.ts`). The hook pushes a placeholder that the gate
  writes (a council's stub document, or the build's task file at its final status), and
  only to a branch that does not exist: the push has an empty lease. No file of the run
  reaches the draft. The gate never opens a second PR for one generation: `openPr` finds
  only open PRs, and the gate calls it only for an item with no `pr_link`.
- Before each write, `ownPr` checks that the PR is the one that cue stored in `pr_link`:
  a `github.com/<vars.repo>/pull/<n>` link, the PR open, from the item's branch in
  `vars.repo`, onto `vars.branch`. A closed PR makes the hook return `gone`, which stops
  the run (cue marks the item gone, and it ends `unsure`). A fork's PR with the same
  branch name never passes.
- Every text of a run goes to GitHub through `safeText`: whitespace folded to one line,
  at most 200 characters, a refusal for a text that matches `SECRETS`, and the text in a
  code span, which renders no mention, issue reference, link, image, or HTML. A comment
  ends with a marker line, and `postOnce` counts a marker only on the last line of a
  comment by the PR's author, so a run cannot forge one or make cue skip a comment. The
  body has no cost, because a PR can be public. `ended` scans the summary and the PR body
  with `checkOutput` on every path.
- The `council-ux` job also shows the screens of each round (not its prototype, not another
  stage, not a revision). The run writes `out/screens/round-<n>.txt` for n from 1 to 6, in
  one write, and sends no path. On each `progress` call the hook reads only
  those files: `readScreen` runs `lstat` on `out` and `out/screens`, refuses a symlink or a
  file over 16 KB, and never reads a path that the run names. Every file goes through
  `safeScreen`, which uses the same `cleanText` and `SECRETS` as `safeText`. It scans each line
  and the whole text with the whitespace removed, before any cut. A match withholds the whole
  round: the PR gets a placeholder and the log gets one line without the text. Else each
  screen sits in a fence whose text has no backtick, so it cannot close the fence. A line that
  starts with `--- ` begins a screen and gives its title. The limits are constants in `lib.ts`:
  3 screens per round, 22 lines of 78 columns and 2 KB per screen, 60 screen lines and 4 KB
  per round comment, 6 screen comments per PR, and no new screen comment on a PR with 90
  comments. The key screen shows open; the others sit in `<details>` tags that the gate
  writes. A comment ends with the marker `screens=<round> v=<version>`. `upsertComment` finds
  the comment of a round by item, round, and the PR's author, writes nothing for the same text,
  and edits a changed text until version 3. A bad file leaves a placeholder and never stops the
  step comments.
- **Screen images** (CUE-21, `docs/specs/cue-21.md`). The gate, not the run, makes images.
  The run writes only ANSI text, `out/screens/round-<n>.ans` (32 KB at most; a `.txt` file is
  read only when no `.ans` file exists). `safeScreenAns` scans the text with every escape
  removed (`stripSgr`), so colour codes cannot split a secret. A screen is 80x24, or 100x30
  when its title ends in ` [100x30]`; its text twin follows that size. `renderShots` writes
  each screen to `<item folder>/shots/` (outside `out/`) and runs `cue shot` with fixed
  arguments. `cue shot` is a hidden command over `internal/shot`, a pure-Go renderer with a
  bitmap atlas of Go Mono (`internal/shot/font.bin`, made by `internal/shot/gen`, its own
  module). It accepts SGR and nothing else, and refuses with a rule and a line number, never
  the text. `checkShot` checks each PNG again before a push: the signature, the exact size,
  only the chunks IHDR, IDAT, and IEND with right CRCs, 64 KB at most, and a name that
  matches `round-<1 to 6>/<1 to 3>.png` or `<1 to 3>.png`. `commitShots` commits the images
  and their text twins to the append-only branch `cue/<task>-<stage>-screens`, as a
  fast-forward and never with `--force`; the gate keeps the branch after the PR closes. The
  round comment links each image by commit SHA, with alt text that only the gate writes,
  and folds the text twin in a gate-written `<details>`. When `cue shot --probe` or the push
  fails, the round shows text only, with one line that says why. At the end, `ended`
  renders the last round again and commits the images and each screen's `.ans` text to
  `docs/specs/<task>/screens/` through the `shots` field of `commitFiles`, which writes bytes
  and adds no newline. `ux.md` may link only `screens/<1 to 3>.png` images that the gate
  commits. `council-ux` has `policy.spike` (2 minutes, at most 6) so that a spike can run the
  prototype's `-snapshot` flag and write the `.ans` file; a spike has no network, no secret,
  and no model key, and every file it writes is run output. This reverses
  `docs/specs/cue-13.2.md` for the UX council only.

  **The build capture** (CUE-21.2, `docs/specs/cue-21.2.md`). A build PR of a task whose
  approved `ux.md` links images gets one comment with the approved image and the image of the
  real TUI side by side for each key screen (3 at most). `build.yaml` has `policy.spike` (5
  minutes, at most 1), and `policy.commands` still refuses `go test`. The run adds each changed
  key screen to `shotScreens` in `internal/tui/snapshot.go` and runs one spike. The spike runs
  `TestShots`, which writes `out/shots/<k>-<size>.ans` (mode 0600, sizes 80x24 and 100x30; the
  run does not know the size that the gate takes from the approved image). `Snapshot` renders
  the Jobs-tab fixture with the dark palette and ANSI256 and restores both package settings.
  The script sets `CUE_SHOTS`, `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOMODCACHE`, and a
  `GOCACHE` in `out/gocache`, outside the spike folder, so the 100 MB limit of that folder does
  not count the cold cache. `ended` captures only for a first build, after the PR is ready,
  inside one `try`: a failed capture writes one log line and never fails the item. `readBuiltShots`
  reads only the fixed names, with the checks of `readScreenAns`; a PNG or any other file in
  `out/shots` is never opened. `approvedShots` reads `ux.md`, `screens/<k>.ans`, and
  `screens/<k>.png` from the commit `d.base`, never from the PR head, and takes the size from
  the IHDR of the approved image. `buildShots` makes one `.ans` text for each side with gate-written
  title lines, scans it with `safeScreenAns`, renders both sides with the same `cue` binary
  (`renderShots`), checks each PNG with `checkShot`, and pushes both folders (`approved/` and
  `built/`) in one commit to `cue/<task>-build-screens` (`commitShots`). `buildShotsComment` writes
  the table `| Approved | Built |`, one `<details>` with two text twins for each screen, and the
  `screens=1` marker; `upsertComment` posts it once. The comment shows the first build only. The
  `review` job reads the PR author's screens comment in `prepare`, writes it to `screens.md` in a
  fence with a nonce, and runs no renderer: its gate and job file hold no `cue shot`.
- With a draft, `ended` pushes with `pushOver`, not `--force`. It lists the commits on the
  branch since the base and refuses when one has an author other than `cue@localhost`,
  so a person's push to the draft is never lost. It pushes with a lease at the head that
  it read. Then it writes the final body and marks the PR ready. The REST API has no
  route for that, so `markReady` calls the GraphQL mutation `markPullRequestReadyForReview`.
  For `gone` and `dismissed`, `ended` posts one closing comment and closes the PR; for a
  closed PR it writes nothing.
- The `build` job's `check` and the `review` job's `check` skip a draft PR: its
  placeholder has no CI worth a fix, and no code worth a review.
- Git gets `CUE_DEV_TOKEN` through a credential helper, never in argv.
- `CUE_DEV_TOKEN` is an installation token of a GitHub App, which `app-token.sh` makes as a
  secret command. The token works for one hour, on the one repository, with only Contents
  and Pull requests write and Checks and Actions read. The app has no Workflows
  permission, so GitHub refuses a push that changes `.github/workflows/`. The app's
  private key stays in the Keychain. A fine-grained personal token has no Checks permission.

A `build` run may run `go build` and `go vet` (see **Go** under Guard), but no tests. CI
runs them on the PR, and always on GitHub's runners for a `cue/` branch. When CI fails,
the gate reports a `fix` item with the failed job logs, at most 3 times; after that, an
`ask` item puts the PR in your inbox. The fix round counts only the job's own fix commits
(by `cue@localhost`, titled `Fix CI for <task>, round <n>`), so a hand push or a revision
uses no round. A clean merge of `main` into the PR (`Merge main into cue/<task>-build`, made
by the gate in `check`) uses no fix round and no revision either. A resolution of a conflict
(`Resolve conflicts with main for <task>, round <n>`, by `cue@localhost`) counts a conflict
round: at most 3 for each PR, then an `ask` item. It counts as neither a fix round nor a
revision.

A writer can also request changes on a PR of a dev-cue job (`docs/specs/cue-4.md`, and
`docs/specs/cue-4.2.md` for triage, the councils, and spec-draft). With `vars.app_id`, the
check of the job that opened the PR reports a `revise` item for each such review, and the
run gets the review and the writers' comments in `revision.md`, as data, outside `out/wt`.
A document revision commits only the job's document, through `commitRevision`, with the
same lease push. A build PR has a second source: a `changes` review of the `review` job, on
a head that cue made. Its `started` marker ends with `by=review`. The
GitHub App's own comments on the PR hold markers, such as
`<!-- cue:revise started review=<id> n=<n> item=<uid>-<gen> -->`. They record the used
requests and the revision count, because `cue item clean` and pruning delete item records.
The gate trusts only markers that the App posted and nobody edited. A check reads at most
30 GitHub calls for revisions, and reads again only the PRs whose `updated_at` changed.
Each failed or full-page read starts nothing on that PR. The specs are `docs/specs/README.md` (the format)
and `docs/specs/cue-1.md` (the build job).

The `review` job (`docs/specs/cue-8.md`) reviews each open build PR once for each head. Its
check reports `<task>:review@<sha12>` when CI passed on the head (`greenHead` in `lib.ts`,
shared with the build gate), the PR has no `cue-stop` label, and no trusted `cue:review`
marker names the head. Its `prepare` checks out the merge base of the head and `main` in
`out/base`, copies the task and the spec from that base, and writes the diff to `diff.md`,
fenced with a nonce, in the item folder. A diff over 256 KiB gets no run. The run has read
commands only, no network, and no token. It writes `out/review.json`: a summary, the
findings, and a count of nits. The gate's `ended` hook sets the verdict itself (`changes`
with one or more findings, else `pass`), cleans every model text (no HTML comment, so no
marker, and no mention), and posts one review, with a line comment for each valid finding (at
most 20), and one App comment. The App authors every build PR, and GitHub refuses a review by
a PR's author, so the review comes from a second App, `vic-cue-review`, with the token
`CUE_REVIEW_TOKEN`. Only the `gate.env` of `review.yaml` names that token, so no run gets it,
and only the review POST uses it. The event comes from the verdict: `APPROVE` for a pass
(`review-pass`), `COMMENT` for a pass on a steering path (`review-pass-agent`), and
`REQUEST_CHANGES` for findings (`review-changes`, `review-changes-only`), always on the head as
`commit_id`. The marker comment stays on `CUE_DEV_TOKEN`, so the review App never posts a
trusted marker. A rerun finds an earlier review by `user.id` (the var `review_bot_id`), the
head, and the search key. Without `review_bot_id` or `CUE_REVIEW_TOKEN`, reviews are off.
The App comment ends with a marker, `<!-- cue:review pass|skipped sha=<sha40> item=<uid>-<gen> -->`
or `<!-- cue:review changes review=<id> sha=<sha40> item=<uid>-<gen> -->`. The ledger reads
them as it reads the revision markers: only trusted comments count, an edited one throws, and
the first marker for a head wins. A review sets no label. A `changes` verdict starts a build
revision, through the trigger below. The worst case of a hostile diff is a false `changes`,
which costs one revision (`max_revisions` bounds the loop, and `cue-stop` ends it), or a false
`pass`, which posts an `APPROVE`. The PR still needs the deny list, CI, no `cue-stop`, and the
Jev score, and `auto-merge` counts the bot's approval only on a build branch with no steering
path.

The store holds the count (CUE-32, slice 1). A gate reports a request on the item that opened
the PR. The store records it in `requests` in the transaction that starts the next generation
of that item, and enforces the job setting `limit.max_revisions` (0 to 10, default 3; 0 turns
revisions off; only the job file sets it). The item keeps `pr_link`, because the trigger
`items_progress_gen` clears it only when `request` is empty. A request that arrives while the
item works stays `pending` and starts when the item ends. A crash cannot run a request twice,
because the key of the row is unique, and a prune cannot reset the count. The kit (slice 2)
holds the trust rules below, and the markers in PR comments stay until slice 3 removes them.
For one release, `vars.max_revisions` stands in for `limit.max_revisions`, and `cue validate`
warns; when both are set, the job does not load. Two daemons on one repository are not
supported: each would count alone.

The trigger. `requestFrom` in `lib.ts` is the one rule for who may start a revision, used by
`findRequests` and `startRevision`. A `CHANGES_REQUESTED` review from a writer is a `writer`
request, as before. A `CHANGES_REQUESTED` review of the review bot (`reviewBotId` in the context,
matched by `user.id` and `type` `Bot`) is a `review-job` request too, when the branch matches
`BRANCH_RE`, a trusted `changes` marker names the review, the review is on the marker's commit,
and cue made that commit; the marker's login is the main App's, so this path compares the user
ID. Any other bot's `CHANGES_REQUESTED` review is no request, and `findRequests` logs one line
with the two IDs. A `COMMENTED` review is a `review-job` request when the PR branch matches
`BRANCH_RE`; a trusted `changes` marker names the review (the ledger holds it with the login
of the comment); the review is by the Bot that wrote the marker, on the commit that it names;
and `cueMadeHead` finds that commit's author is `cue@localhost`. `startRevision` also needs
the PR head to equal that commit, else it posts the `stale` comment and starts nothing. The
`started` marker of such a revision ends with `by=review`, and it counts against
`max_revisions`. The review gate's `ended` hook picks the text of a `changes` review: `review-changes`,
or `review-changes-only` with the reason (`stopped`, `off`, or `hand-push`). The author email
is not authenticated, but only a writer can fake it, and a writer may request changes anyway.

### Version 2

- **`trigger.watch: [paths]`**: a file change runs the gate, after a debounce of 1–2 s. A
  board kept as files moves a card and its job starts at once, without a poll.
- **`trigger.after: {job: <name>, status: done}`**: an item that ends in one job fires the
  next job, with the item passed on, so chains no longer need a column of files.
- **More harnesses** behind the same contract, policy, and guard, if they offer a pre-call
  hook for every tool, such as Codex.

## Alternatives Considered

### Alternative A: Keep launchd as the scheduler, with a shared runner script

- **Why rejected**: Stale locks stay possible, and nothing owns the runs.

### Alternative B: An existing workflow engine (n8n, Temporal, a CI runner)

- **Why rejected**: Heavy for one laptop, with no agent sessions and no containment.

### Alternative C: A gate state that commits when the run ends

- **Why rejected**: Checks during a run repeat work. Items with source IDs fix it.

### Alternative D: Exactly-once with a transaction log in each skill

- **Why rejected**: A Slack post has no transaction to join. `started` and `unsure` give
  the same safety with one call.

### Alternative E: Kill runs on daemon restart

- **Why rejected**: It repeats side effects and interrupts every upgrade.

### Alternative F: Re-adopt runs without a shim

- **Why rejected**: No exit status for a process that is not your child.

### Alternative G: A tool-name allowlist as the only boundary

- **Why rejected**: Names contain nothing. The guard, sandbox, and rules do.

### Alternative H: Audit egress after the fact

- **Why rejected**: The log shows an exfiltration after it happened.

### Alternative I: One state per job

- **Why rejected**: An automatic resume undoes your pause.

### Alternative J: One launchd job per run (`launchctl submit`)

- **Why rejected**: Deprecated, and the shim still owns the socket and the exit record.

### Alternative K: Rely on the harness sandbox for every tool

- **Description**: Treat the Claude Code sandbox as the boundary for files and network,
  with the guard on Bash and MCP only.
- **Cons**: Testing showed Read, Grep, Glob, and WebFetch go around the sandbox.
- **Why rejected**: The guard covers every tool by default-deny; the sandbox is a second
  layer for Bash.

### Alternative L: Run the whole harness under `sandbox-exec`

- **Description**: Wrap the harness process itself in a Seatbelt profile, so in-process
  tools are contained too.
- **Pros**: One boundary for every tool, independent of the harness.
- **Cons**: The harness needs its own API host, its config, its session files, and the
  keychain for its login, so the profile must allow much of what it should deny.
  `sandbox-exec` is deprecated on macOS.
- **Why rejected for version 1**: The guard plus permission rules cover in-process tools.
  Reconsider if the guard proves hard to keep complete.

### Alternative M: Pass secrets in the environment and scan arguments

- **Cons**: The agent sees the secret, and a scan of literal values misses encoded or split
  copies.
- **Why rejected**: Secrets stay out of the agent; `cue exec` grants one per approved call.

### Alternative N: Webhooks on the control socket

- **Why rejected**: The socket can pause, cancel, and reply to every job. A tunnel to it
  exposes all of that, and its token is not a per-job secret.

### Alternative O: One public listener with no secret

- **Why rejected**: Anyone who finds the URL starts runs that cost money and read
  attacker-written text. A per-job secret costs one line of YAML.

### Alternative P: An expression language for webhook filters

- **Pros**: Any condition, such as `labels contains "bug"`.
- **Why rejected**: A language is a second thing to learn, test, and secure. Plain path and
  value matching covers the common filters; a gate covers the rest with real code.

### Alternative Q: MCP servers from the project's `.mcp.json`

- **Pros**: No cue change. Claude Code already loads a project's `.mcp.json`.
- **Why rejected**: Every Claude Code session in the repository gets the server: your own
  sessions and every other job's runs. Turning a project server on also means changing the
  project's agent settings. A job's `mcp_servers` reaches only that job's runs, and each run
  gets no server it does not declare.

### Alternative R: Copy tokens into cue's keychain, or read a tool's keychain entry

- **Pros**: No new source type. `keychain:gh:github.com` already names the entry of `gh`.
- **Cons**: A copy goes stale when the tool rotates or refreshes its token. A tool's own
  entry has the tool's format (`gh` wraps its token in `go-keyring-base64:`), and cue
  would have to follow every tool's storage and refresh rules.
- **Why rejected**: A `command` source asks the tool that owns the login, as git
  credential helpers, kubectl `exec` plugins, and AWS `credential_process` do. The tool
  refreshes; cue only runs it at each grant.

## Security

See Guard and Containment, in layers. In addition:

- **Local control API.** Socket mode `0600` in a `0700` directory, a client token that no
  run can read, and the peer-pid check. It never listens on TCP.
- **Webhook listener.** Off by default, one route, loopback unless you set another address.
  Every webhook job has a secret; signatures and tokens are compared in constant time.
  Payloads are untrusted: params from them need a pattern, and the rest reaches the skill
  only as item data.
- **Secrets** come from the keychain (`keychain:cue/<name>`), the daemon's environment, or
  a command in `config.yaml`. None is in a run's environment; `cue exec` grants one per
  approved call. A job file can name a secret but cannot say how cue gets it.
- **Untrusted input.** Repo rules apply to reads too, so a run cannot pull a PR from a repo
  outside `policy.repos` into its context. Text from gates is stripped of control
  characters before it is stored or shown.
- **Budgets.** Cost from the harness's result event, with a live estimate from token usage.
  Token limits replace cost limits on subscription plans.
- **Audit.** Every guard decision is kept 90 days.

## Risks

- **Guard completeness.** A new tool in a harness update is denied until a rule exists. The
  pinned version and the doctor canaries catch this before an upgrade.
- **Shell parsing.** The guard refuses what it cannot parse, such as heredocs and `eval`.
  Some skills will need simpler commands.
- **A hook that times out fails open**. The guard denies after 2 seconds of its own
  work, the hook timeout is 30 seconds, and a call that still fails open meets `dontAsk`,
  the allow rules, and runs without secrets.
- **MCP servers run outside the sandbox.** The guard still decides each MCP call.
- **Unsure items pile up** for a skill that reports `started` but not `done`. The inbox
  groups them per job.
- **Two schedulers during migration.** Unload the old launchd agent before `cue resume`.

## Cross-Cutting Concerns

- **Observability**: gate log, items, runs, the session chain, guard decisions, and process
  lists in the TUI and the CLI. The daemon writes a JSON log. The watchdog covers a dead
  daemon.
- **Error handling**: see the transition table, Failure classes, and Job state.
- **Performance**: the guard answers each call from memory over a Unix socket; target under
  20 ms. A shim polls its tree every 2 seconds. The TUI gets updates from SSE.

## Found while building

- The sandbox blocks Unix sockets: the run's report socket needs `sandbox.network.allowUnixSockets`
  on macOS. On Linux the path list has no effect (see the spike below).
- The Linux spike (`docs/specs/cue-7.4/spike.md`, 2026-11-08, Ubuntu 24.04 in a Docker
  container, Claude Code 2.1.319, sandbox library 0.0.81 through `srt`, no model key):
  1. `allowUnixSockets` by path does not work: seccomp refuses `socket(AF_UNIX)`. With
     `allowAllUnixSockets`, `cue report` works.
  2. With all Unix sockets allowed, Bash reaches the session bus, the systemd user manager,
     the control socket, and the SSH agent. With `denyRead` on `/run/user/<uid>`, the
     control socket, and the `$SSH_AUTH_SOCK` file, it reaches none of them.
  3. The run has its own PID, network, mount, and user namespaces; IPC and UTS are shared.
  4. `denyRead` on a folder stops a `connect` to a socket inside it (`ENOENT`); on a socket
     file it gives `ECONNREFUSED`.
  5. `denyWrite` holds inside an `allowWrite` folder, also against a script and a rename. A
     path that does not exist gets an empty read-only placeholder at its first missing part,
     so a missing `~/.config/systemd` makes the whole folder read-only inside a run.
  6. `denyRead` globs work under a real folder (`~/.gnupg/**`), but not for `/proc`. The
     settings list literal folders, and the guard and the PID namespace cover `/proc`.
  7. The sandbox sets `TMPDIR` from `CLAUDE_CODE_TMPDIR` (else `/tmp/claude`), and the
     shared `/tmp` is read-only for Bash. Each run sets `CLAUDE_CODE_TMPDIR` and `TMPDIR`.
  8. Claude Code needs `bwrap` and `socat` on `PATH`. A missing tool stops it at start with
     `sandbox required but unavailable`. Blocked user namespaces pass the start check and
     fail at the first command with a `bwrap:` line.
  Caveats: the container is not a host, and the answers marked `srt` in the spike came from
  the sandbox library, not from a Claude Code Bash tool call. Open: a session with a model key
  on a real Ubuntu 24.04 host, and the system sockets that the container did not have. Only
  the system sockets that exist on the host go into `denyRead`; the guard alone covers the
  rest.
- On Linux, the sandbox allows all Unix sockets and hides the known ones with `denyRead`
  (items 1 and 2 above). Test code of `policy.test` gets the same reach as a spike: a socket
  that appears after the run starts is not hidden. A measurement on Linux (spike 4 of CUE-27)
  is open, and a person gives the result. A test that fails on Linux only joins the skip list
  of `CUE_TEST_SANDBOX`.
- The control socket used to fail open: `auth` skipped its run check when the peer pid was
  unknown, and `inRun` said "not in a run" when the process table had no entry. Both now
  refuse the caller.
- macOS hides the environment of platform binaries, so `CUE_RUN_ID` tracking is a second
  signal; the process tree and process group are the primary one.
- `/tmp` resolves to `/private/tmp`: the guard compares resolved paths.
- A run's sandbox cannot reach an SSH agent, so commit signing through one fails inside a
  run. A repository that cue's agents commit to needs signing turned off, or a key the
  sandbox can use.
- A run's sandbox may write to `.git` but not delete there, so `git worktree remove` fails
  halfway inside a run. Repository housekeeping belongs in a gate, which runs outside the
  sandbox.
- In `dontAsk` mode, a call that Claude Code would ask about is refused, even when the
  guard allowed it. Skills should run destructive git commands one at a time, or leave
  them to a gate.
- Each run writes 30k to 50k tokens to the prompt cache before it does any work: Claude
  Code's system prompt, its tools, the skill, and `CLAUDE.md`. A reply resumes a warm cache
  and writes 4k to 6k.
- A headless run (a new run or a reply) passes `--setting-sources project,local`. It loads
  no setting source of the user: the skills, agents, plugins, hooks, and `CLAUDE.md` in
  `~/.claude` do not load, and the listing of the user's skills and agents does not reach
  the prompt. `cue attach` passes no flag, so an attached session keeps all sources. The
  run's own `--settings <run>/settings.json` does not depend on a source, so its hook,
  deny rules, and sandbox stay in force.
- A run loads each plugin that it uses with `--plugin-dir`, from the same folder that
  Claude Code installed. A plugin is "used" when the job's `plugins` block names it, or when
  `skill`, `policy.skills`, or `policy.agents` has a `plugin:name`. An unpinned plugin is
  the version in `~/.claude/plugins/installed_plugins.json` (a project install of the job's
  `cwd` wins over the user install). A pinned plugin is the folder
  `~/.claude/plugins/cache/<marketplace>/<name>/<version>`. A pin that is not there fails
  the run with harness class and makes `cue validate` warn. cue does not copy or download
  plugins. A plugin that a settings file in `cwd` enables, and that the job does not pin, is
  left to the project source. The run's settings set `enabledPlugins` to false for each
  plugin it loads, so that an attach, which loads the user's plugins, uses the run's copy.
  The daemon adds each plugin folder to `policy.read`, because a skill reads its own files,
  and records the versions after the harness version of the run (`cue show run:<id>`).
- A run still loads the project settings in its `cwd` (`.claude/settings.json` and
  `.claude/settings.local.json`), with the project's skills, agents, and `CLAUDE.md`, which
  jobs such as `board-*` use. `test/claude-settings-e2e.sh` shows that a project's
  `SessionStart` and `PreToolUse` hooks run, outside the guard and the sandbox. A project's
  `allow` rules do not widen the policy: the guard still refuses. So `cue validate` and the
  Spec tab warn when a job's `cwd` has settings that run commands or change the session
  (`hooks`, `env`, `apiKeyHelper`, project MCP servers), and jobs that run on untrusted
  code get a `cwd` that cue owns.
- A job that names a skill or agent in `policy.skills` or `policy.agents` that only
  `~/.claude` provides does so at its own risk: the guard allows the call, but Claude Code
  does not know the name. `cue validate` and the Spec tab warn, and the author copies the
  skill or agent into the project's `.claude/`.
- `cue show run:<id>` prints the start-up tokens and cost of a run, such as
  `startup  7,120 tokens · $0.0431 of $0.1530 (28%)`, so a regression is visible.
  `test/claude-startup-e2e.sh` measures the start-up size with and without the flag on
  real Claude Code, with the user's own `~/.claude`. Measured on 2026-11-10 (Claude Code
  2.1.321, Haiku, macOS, a `~/.claude` with 20 skills, 2 agents, and the user's plugins): a
  direct call with the default tools starts at 27,140 tokens with all sources and at 18,379
  with `project,local`, so the flag removes 8,761 tokens (32%). With `--tools ""` the saving
  is only 1,409 tokens, because the skill listing comes with the Skill tool. A cue run, with
  its own tool list and system prompt, starts at 9,782 tokens. The saving grows with the
  number of skills, agents, and plugins in `~/.claude`.
