# cue

[![CI](https://github.com/victorfrederiknielsen/cue/actions/workflows/ci.yml/badge.svg)](https://github.com/victorfrederiknielsen/cue/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

cue is a daemon that runs Claude Code skills for you, unattended, on your own machine. You
tell it where to find work, such as new pull requests or failed builds, and which skill
handles each piece. cue runs the skill, follows each piece of work until it is done, and
puts anything that needs your decision in one inbox.

A guard checks every tool call before it runs, so an agent can do only what its job allows.

You follow it all in one terminal app: what needs you, what runs, and what it costs.

> **Status:** cue is early software. It runs on macOS and Linux, for one user on one
> machine. No release is published yet, so you build it from source. Expect changes to
> job files and commands before version 1.0.

- [What it looks like](#what-it-looks-like)
- [Why cue](#why-cue)
- [Install](#install)
- [Your first job](#your-first-job)
- [How it works](#how-it-works)
- [Safety](#safety)
- [Day to day](#day-to-day)
- [Learn more](#learn-more)

## What it looks like

Run `cue` to open the app. It opens on the **Inbox** when something needs you:

```
cue  6 jobs · 1 queued                                                          ◆ 4 in inbox
──────────────────────────────────────────────────────────────────────────────────────────────
 Inbox

   KIND          JOB            TITLE                     WHAT                                 AGE
▌? question      review-prs     Refactor auth middleware  Approve with the open nit on line…   11s
 ! stuck         triage-issues  Login button misaligned   the run ended without reporting t…   10s
 ! stuck         review-prs     WIP: rate limits          the PR is a draft                    11s
 ✗ invalid       broken         broken.yaml               policy.commands "curl" sends …  +1

 Refactor auth middleware
 asked 11s ago · acme/web#1202 · run ryny8
   ? Approve with the open nit on line 42?
──────────────────────────────────────────────────────────────────────────────────────────────
[r] reply  [⏎] open run  [d] dismiss     / filter  esc jobs  ? keys
```

Here a run asked a question, two pieces of work are stuck, and one job file does not load.
Press `r` to answer the question, and the run continues with your answer.

The **Jobs** tab lists your jobs and what each one does next:

```
 [Jobs]   Runs

   JOB             TRIGGER           STATE          LAST RUN
▌▲ ask-claude      manual            harness hold   – 5s ago
 ✗ broken                            invalid
 ⏸ nightly-digest  cron 0 7 * * 1-5  paused
 ? review-prs      every 10m         waits for you  ? 12s ago
 ⏸ sync-docs       every 1h          paused
 ● triage-issues   every 15m         next in 14m    ✓ 12s ago

 ask-claude
 manual · normal priority
   1 queued: held: harness
   cause   broken
   text    the harness of job:ask-claude is unhealthy
   action  cue doctor
──────────────────────────────────────────────────────────────────────────────────────────────
[h] clear hold  [e] edit  [⏎] open  [v] card     tab runs  s stats  N new  ? keys  q quit
```

Every screen also has a command, for scripts and for a quick look: `cue inbox`, `cue jobs`,
`cue runs`, `cue show run:<id>`, and `cue stats`. Every command takes `--json`.

## Why cue

Running an agent on a schedule looks like a cron entry and a script. It stops being that
simple once the agent does real work:

- A lock file stays behind after a crash, and every later trigger skips while nothing runs.
- The script and the agent both write one state file, and they disagree about what is done.
- A failed run retries forever, or stops without anyone noticing.
- The agent runs with your full access: every file, every secret in the environment, and
  every command.
- There is no single place to see what ran, what it cost, and what waits for an answer.

cue is one local daemon that owns these problems. A job names a skill, a trigger, and a
gate. cue does the rest:

- **Triggers:** a schedule (`every`, `cron`), a webhook, GitHub events with no tunnel, or
  you.
- **Gates** find the work: a shell command, a typed TypeScript file, or a small model. cue
  stores what the gate found, so the gate keeps no state.
- **Work tracking:** each piece of work is an item with a state. cue never retries work
  silently, and no item loops.
- **Concurrency:** items with the same key never run at the same time, and a fair queue
  shares a fixed number of slots.
- **Containment:** a guard that denies by default checks every tool call. A run never sees
  your secrets.
- **One inbox** for questions, stuck work, and stopped jobs. Answer a question, and the
  run continues in the same Claude Code session.
- **Costs:** token use and cost by run, item, job, and day, with daily budgets.
- **Recovery:** cue survives daemon restarts, crashes, reboots, and sleep, without losing
  work or repeating it silently.

## Install

You need:

- macOS, or Linux with systemd user services
- [Claude Code](https://docs.claude.com/en/docs/claude-code), installed and logged in
- Go 1.26, to build cue
- Node 22.18 or later, for TypeScript gates and job sources
- On Linux: `bubblewrap` and `socat` for the Claude Code sandbox, and `libnotify` for
  desktop alerts

Build cue, install the daemon, and check the installation:

```sh
git clone https://github.com/victorfrederiknielsen/cue
cd cue
go build -o bin/cue ./cmd/cue
bin/cue daemon install                                # copies cue to ~/.local/share/cue/bin and starts the daemon
ln -s ~/.local/share/cue/bin/cue ~/.local/bin/cue     # or add ~/.local/share/cue/bin to your PATH
cue doctor --canaries                                 # checks the installation and proves that containment works
```

On macOS, `cue daemon install` loads two launchd agents. On Linux, it installs systemd user
units. See [Linux](docs/reference.md#linux) for what differs there.

> **macOS:** launchd agents cannot read `~/Documents`, `~/Desktop`, or `~/Downloads`. Give
> each job a working folder (`cwd`) outside them.

To update, run `cue update` in your checkout. It builds `origin/main`, installs the
daemon, and installs each lifecycle that you installed from the checkout. A run in flight
finishes on the old build.

## Your first job

A job is a YAML file in `~/.config/cue/jobs/`. This example reviews a pull request when you
run it with the PR's URL.

1. Write an example job. It starts paused:

   ```sh
   cue init review-prs
   ```

2. Edit `~/.config/cue/jobs/review-prs.yaml`. The important parts are the skill, the
   trigger, and the policy:

   ```yaml
   version: 1
   description: Reviews a GitHub PR when you run it with the PR's URL.

   skill: review                  # a Claude Code skill
   args: "{pr}"

   params:                        # a manual run takes params: cue run job:review-prs --param pr=<url>
     pr: { required: true, pattern: "^https://github.com/.+/pull/\\d+$" }
   item_id: "manual:{pr}"         # the item that a run makes

   cwd: ~/                        # where the run starts

   policy:                        # what the run may do; the guard refuses everything else
     read: ["./**"]
     commands: ["gh pr view", "gh pr diff"]
     skills: [review]
     repos: ["your-org/your-repo"]
     egress:                      # calls that send data off this machine
       - command: "gh pr review"
         secret: GH_TOKEN         # given to this call only, never to the agent
     hosts: [api.github.com]
     env: [GH_TOKEN]
     # system_tls: true           # macOS: gh needs this to verify TLS; it weakens network isolation

   limit:
     timeout: 20m
     max_cost: 1.00               # USD per run
     daily_cost: 5.00             # USD per day
   ```

   To run a job on a schedule, add a trigger, such as `trigger: { every: 10m }`, and a gate
   that finds the work. See [Jobs](docs/reference.md#jobs) and
   [Gates](docs/reference.md#gates).

3. Say where the secret comes from, in `~/.config/cue/config.yaml`:

   ```yaml
   secrets:
     GH_TOKEN: { command: [gh, auth, token] }
   ```

4. Check the job, and test a command against its policy:

   ```sh
   cue validate job:review-prs
   cue guard test job:review-prs -- gh pr view 1 --repo your-org/your-repo
   ```

5. Resume the job, and start a run:

   ```sh
   cue resume job:review-prs
   cue run job:review-prs --param pr=https://github.com/your-org/your-repo/pull/1
   ```

6. Open `cue` and follow the run on the Runs tab.

## How it works

```
 trigger (every, cron, webhook, manual)
        │
        ▼
 gate ── items, gone, cursor ──▶ store (SQLite): items, runs, guard decisions
                                    │ ready items, free key
                                    ▼
                                cue shim ──▶ Claude Code (sandboxed Bash, no secrets)
                                    ▲              │ every tool call
                                    └── cue hook ◀─┘ the guard: allow or deny
                                    │
                         journal + exit record in the run folder
                                    ▼
                    cue daemon ──▶ control API ──▶ TUI, CLI, notifications
```

1. A **trigger** fires: a schedule, a webhook, or you.
2. The job's **gate** looks for work, such as new pull requests, and reports each piece as
   an **item**.
3. cue starts a **run** of the skill in Claude Code for the items. Items with the same
   **key** never run at the same time.
4. The run reports each item `done` or `failed`, or asks you a question.
5. Anything that needs you goes to the **Inbox**.

The words that cue uses:

| Term | Meaning |
|---|---|
| Job | a YAML file with a skill, a trigger, a gate, a policy, and limits |
| Lifecycle | jobs that form one flow, with shared values and hand-overs between them |
| Trigger | what makes a job look for work: `every`, `cron`, a webhook, or you |
| Gate | what finds work: a command, a TypeScript file, or a model |
| Item | one piece of work, with a stable ID from its source |
| Key | items with the same key never run at the same time |
| Run | one Claude Code session for one or more items |
| Queue | work that waits for a free slot |
| Hold | a stop that cue makes by itself: the harness failed, a budget ran out, or runs keep failing |
| Inbox | everything that needs you |

## Safety

A run has no secrets in its environment, and every tool call goes through the guard first.
The guard denies by default and fails closed.

| Layer | What it does |
|---|---|
| Guard | A `PreToolUse` hook sends every tool call, from subagents too, to the run's shim. A call that no rule allows is denied. A guard error denies. |
| Egress rules | Commands and MCP tools that send data out are listed with their limits: repository, channel, and a number of calls per item. A secret goes to one approved call only. |
| Permission rules | The policy is also written as Claude Code permission rules, so a call that gets past the hook still meets the allowlist. |
| Sandbox | Bash runs in the Claude Code sandbox: network only to `policy.hosts`, and writes only to `policy.write`. |
| Probe | The first call of every run must reach the guard within 30 seconds, or cue stops the run. |
| Control socket | It refuses every process inside a run. cue opens no TCP port for control. |
| Never touched | A run never reads credential stores (keyrings, `~/.gnupg`, `~/.kube/config`, the `gh` and Claude Code logins, the transcripts in `~/.claude/projects`), and never writes files that start other programs (services, shell start files, git config, cue's own files). |

`cue audit` lists every guard decision. Why cue has a guard as well as a sandbox: the
Claude Code sandbox contains Bash only, and Read, Grep, Glob, WebFetch, and MCP calls go
around it. The hook sees every call.

What cue guarantees:

- **At least once.** An item that a run started but did not finish becomes `unsure` and
  waits for you. cue never retries it by itself, because it cannot tell whether the work
  happened.
- **No loops.** Attempts and requeues have limits. An item that uses them up is `stuck`.
- **No stale locks.** A key belongs to a live process, so a crash frees it. A daemon
  restart takes over the runs that are still going.
- **Your pause stays.** Clearing a hold never resumes a job that you paused.

## Day to day

### When a run asks you

Press `r` on the question in the Inbox, or run:

```sh
cue reply run:r7f3a --answer item:i4k2q="yes"
```

The run continues in the same Claude Code session, with your answer. To work in the session
yourself, attach to it:

| You want to | TUI | CLI |
|---|---|---|
| open the session of a run that ended | `a` | `cue attach run:r7f3a` |
| stop a running run and take it over | `T` | `cue attach run:r7f3a --take-over` |

### When something goes wrong

cue stops and tells you:

- **stuck:** an item used up its attempts. Read why in the Inbox, then retry it (`R`) or
  dismiss it (`d`).
- **unsure:** a run started an item but did not finish it. You decide whether it needs
  another run.
- **hold:** cue stopped a job because the harness failed, its budget ran out, or its runs
  keep failing. Fix the cause, then clear the hold with `h`.
- **invalid:** the job file does not load. `cue validate job:<name>` says why.

`cue why item:<id>` or `cue why job:<name>` gives the cause, its evidence, and what to do.

### Common tasks

| You want to | TUI | CLI |
|---|---|---|
| pause or resume a job | `p` / `u` | `cue pause job:x` / `cue resume job:x` |
| run a job now | `n` | `cue run job:x` |
| make a job look for work now | `c` | |
| test a job's gate, and store nothing | | `cue check job:x` |
| create a job | `N` | `cue init <name>` |
| delete a job, its runs, and its items | `D` | `cue rm job:x` |
| see what waits for a free slot | | `cue queue` |
| see costs | `s` | `cue stats` |
| change a setting | `,` | edit the YAML file |

cue has a daily budget for all jobs (`daily_cost`, $20 by default), and each job can have
its own. A job that reaches its budget gets a hold until the next day.

### The screens

| Screen | Key | What it shows |
|---|---|---|
| Inbox | `i` | everything that needs you |
| Jobs | `tab` | each job, its state, and its last run |
| Runs | `tab` | every run, newest first, with its status, time, and cost |
| Job | `⏎` on a job | the job's runs, items, gate log, and spec |
| Run | `⏎` on a run | the agent's messages, and every tool call with the guard's decision |
| Card | `v` on a job | what the job does and when its work passes, on one screen |
| Stats | `s` | cost and token use by job, item, day, or run |
| Settings | `,` | the values of a job, its lifecycle, or the global config, and where each comes from |

The key bar shows only the keys that act on the selected row. Press `?` for all keys. Each
colour and glyph has one meaning everywhere: amber `?` waits for you, red `✗` `!` is
broken, violet is unsure, blue is working, green `●` `✓` is active or done, and dim `⏸` is
paused. With `NO_COLOR`, the glyphs keep the meaning.

## Learn more

- [Reference](docs/reference.md): jobs and policies, lifecycles, TypeScript gates and job
  sources, secrets, webhooks, settings, costs, limits, and Linux.
- [Design](docs/design.md): how cue works inside, and the alternatives that were rejected.
- [`contrib/dev-cue`](contrib/dev-cue): a larger example. These jobs take a task from an
  idea to a merged pull request, with lifecycles, TypeScript gates, and GitHub Apps.

### Known limits

- Claude Code is the only agent harness.
- cue is for one user on one machine. It has no web UI and opens no public port. Webhooks
  reach it through `gh webhook forward` or a tunnel that you run.
- cue delivers work at least once, not exactly once.
- MCP servers run outside the sandbox. The guard still decides every MCP call.
- A run loads the Claude Code project settings in its `cwd`, and their hooks run outside
  the guard. `cue validate` warns about them. Give a job that works on code you do not
  trust a `cwd` with no `.claude/settings*.json`.
- A run's sandbox cannot reach an SSH signing agent, and cannot delete files in `.git`.
  Repository housekeeping belongs in the gate, which runs outside the sandbox.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

cue is under the [MIT license](LICENSE). The font atlas in the binary comes with the
license of the Go fonts ([`LICENSES/gofont.txt`](LICENSES/gofont.txt)).
