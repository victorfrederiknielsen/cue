# cue

cue starts agent skills on events. A trigger fires, a gate reports work items, and cue runs
a skill for them in Claude Code. It tracks every item, runs one job per key at a time, and
puts a guard in front of every tool call.

The design in detail, with the alternatives that were rejected, is in
[`docs/design.md`](docs/design.md).

## Why cue exists

Running an agent on a schedule looks like a cron entry and a script. It stops being that
simple once the agent does real work:
- A lock file stays behind after a crash, and every later trigger skips while nothing runs.
- The script and the agent both write one state file, and they disagree about what is done.
- A failed run retries forever, or stops without anyone noticing.
- The agent runs with your full access: every file, every secret in the environment, and
  every command.
- There is no single place to see what ran, what it cost, and what waits for an answer.

cue is one local daemon that owns these concerns. A job is a YAML file that names a skill,
a trigger, and a gate. cue owns the rest: triggering, gating, work tracking, concurrency,
containment, and the place where you answer questions.

## Goals

- Start a skill when a trigger fires and a gate reports work items.
- Track every item and deliver it at least once. When cue cannot tell whether an item's
  side effects happened, it sends the item to you, not to a retry.
- Limit every path that returns an item to work. No item loops.
- Contain runs with a guard that decides every tool call before it runs. The guard denies
  by default and fails closed. The Bash sandbox and permission rules back it up.
- Keep credentials out of the agent, and grant a secret to one approved call only.
- Prove at the start of every run that its containment is loaded.
- Give each run one owner for its whole life: its shim.
- Survive daemon restarts, a lost shim, reboots, harness failures, and sleep, without
  losing work or repeating it silently.
- Give you one inbox, one grammar for references (`job:`, `run:`, `item:`), and one key
  map with one meaning per key.

Not in version 1: remote ingress that cue runs itself (webhooks reach cue through a tunnel
that you run), harnesses other than Claude Code, more than one user, a web UI, and
exactly-once delivery.

## How it works

```
 trigger (every, cron, manual)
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

| Role | Command | Started by |
|---|---|---|
| Client | `cue`, `cue <command>` | you |
| Daemon | `cue daemon` | launchd (`com.cue.daemon`, KeepAlive) on macOS, a systemd user service (`cue-daemon.service`) on Linux |
| Shim | `cue shim <run>` | the daemon for runs and replies; the client for attaches |
| Guard | `cue hook` | Claude Code, before every tool call |
| Grant | `cue exec` | an approved command that needs a secret |
| Watchdog | `cue watchdog` | launchd, every 5 minutes (macOS); a systemd timer, every 5 minutes (Linux) |

### Concepts

- **Job:** a YAML file in `~/.config/cue/jobs/`, with a skill, a trigger, a gate, a
  policy, and limits. A new job starts paused.
- **Trigger:** what makes a job look for work: `every`, `cron`, a webhook delivery, or you
  (`cue run`). A job may have more than one.
- **Gate:** a command (or a small model) that reads JSON on stdin and reports work items,
  items that are gone, and a cursor. The gate's state lives in cue, not in the gate. A
  protocol 2 gate (for example a TypeScript gate written with cue's kit) also declares the
  types of its items and cursor, and can have hooks: `prepare` sets up an item before its
  first run, `progress` shows how far a run is (for example on the item's PR), and `ended`
  cleans up after the item ends.
- **Delivery:** one webhook request, or one `cue fire`. A job with a gate gets its
  deliveries in the next check; a job without one gets an item from each.
- **Item:** one piece of work with a stable ID from its source. Its states are preparing
  (its gate's `prepare` hook has not finished), ready, in_flight, started, waiting (asked
  you a question), unsure, stuck, done, gone, and dismissed.
- **Item folder:** an item of a gate with hooks has its own folder in cue's state folder.
  `prepare` fills it (a checkout, files), the run reads it and writes only to its `out/`
  folder, and cue removes it after the item ends.
- **Key:** items with the same key never run at the same time. A key belongs to a live
  process, the run's shim, so a crash frees it.
- **Queue:** work that waits for a slot. `max_runs` slots are shared by every Claude
  session that cue starts. See [Limits and the queue](#limits-and-the-queue).
- **Run:** one Claude Code session for one or more items. A reply resumes the same session
  as a new run of kind `reply`. An attach opens the session in your terminal. A take-over
  (`T`) stops a running run and attaches to it.
- **Hold:** an automatic stop (harness, budget, failures). Your pause is separate from
  the holds, and clearing a hold never resumes a job that you paused.
- **Inbox:** everything that needs you: questions, unsure and stuck items, invalid jobs,
  holds, and `ended` hooks that keep failing.

### Design decisions

- **Gates own no state.** cue stores the cursor and the items, and commits them together.
  Several pipeline bugs came from a skill and a watcher that both wrote one state file.
- **At least once, never a silent retry.** An item that a run started but did not finish
  becomes unsure, and cue asks you about it. Exactly-once delivery would need every skill
  to keep a transaction log.
- **A shim per run.** The shim owns the process tree, the guard socket, and the journal.
  A daemon restart re-adopts running runs instead of killing them.
- **A guard in front of every tool, not only a sandbox.** The Claude Code sandbox
  contains Bash only. Read, Grep, Glob, WebFetch, and MCP calls go around it. The
  `PreToolUse` hook sees every call, also inside skills and subagents.
- **Fail closed.** A hook that exits 1 or times out fails open in Claude Code. The guard
  therefore denies with exit 2, `dontAsk` mode and the allow rules back it up, and every
  run proves with a probe call that its hook is loaded.
- **Secrets by grant.** A run has no secrets in its environment. The guard rewrites one
  approved call to `cue exec --grant`, which adds the secret for that call only. The value
  comes from the macOS keychain, an environment variable, or a command such as `gh auth token`,
  which cue runs again at each grant, so the tool refreshes its own login.
- **Local only.** A Unix socket with a token and a peer-pid check; no TCP listener.
- **Rejected:** a scheduler plus a shared runner script (stale locks stay possible), and a
  workflow engine such as n8n or Temporal (too heavy for one laptop, with no agent
  sessions and no containment). `docs/design.md` lists every alternative and why it lost.

### The TUI

A three-person design council (information architecture, terminal typography, colour and
glyphs) reviewed the TUI over five rounds. The scores rose from 4 to 9. These rules came
out of it:

- The TUI opens on the inbox when something needs you. After a reply, a retry, or a
  dismiss, the cursor moves to the next row.
- The key bar shows only the keys that act on the selected row. The primary key is bold.
- The detail of the selected row sits in a block at the bottom, above the keys. It shows
  only what the row does not.
- Each colour and each glyph has one meaning everywhere: amber waits for you, red is
  broken, violet is unsure, blue is working, green is active, and dim is settled or paused.
- Columns fit their content. A column that does not fit drops out whole, and the selected
  row always stays in view.
- The palette adapts to light terminals, and `NO_COLOR` keeps the meaning with glyphs,
  reverse video, and faint text.
- A lifecycle has a heading row on the Jobs tab, with its jobs under it in stage order. The
  heading glyph is the worst glyph of its jobs. `p` and `u` on the heading pause and resume the
  whole lifecycle, and the key bar says `lifecycle`. `⏎` does nothing on a heading.
- `v` on a job row opens the card of the job: what it does and when an item passes, on one
  screen. `f` shows every line, and `esc` closes the card.

- A second council redesigned the Run screen over four rounds. It has two tabs. **Message**
  shows the agent's own words: a question or a failure first, then its notes in order,
  then its final report. A dim divider in front of each message counts what happened since
  the last one (`── 12 tool calls · 1 refused · 2m10s ──`). The text is at most 100
  columns wide and shows its Markdown: `code` and links in a teal accent that no state
  colour uses, links clickable (OSC 8), bold, italic, strike, lists, and code blocks. The pane is anchored at the top and
  moves only when you scroll, so a line keeps its place while the run streams; a running
  run adds its latest note and its latest call below the pane. **Tools** lists every tool
  call once, from the guard's log: refusals in red with their rule and reason, cue's own
  calls dim, and `/` filters (try `refused`). It follows new calls only while the cursor
  is on the last row.
- A third council made the top level tabbed. **Jobs** lists the jobs with their state, their
  last run that ended, and an amber `?` for a job that asks you. **Runs** lists every run
  of every job, newest first and in no other order: when, job, what it worked on (the
  item's title, with `reply ·` or `attach ·` in front), status, duration and cost. The
  selection stays on its run while new runs arrive at the top. ⏎ opens the run, and esc
  comes back to the same row with the list's filter. The Job screen's Runs tab is the
  same list without the job column. Ranking by what needs you is the inbox's job, so
  neither run list does it.

The council's brief, reports, and screens are in `council/` (the Run screen's in
`council/runview/`, the Jobs and Runs tabs' in `council/jobs/`).
`test/runview-fixture.sh` starts a sample daemon whose runs have real event streams and
guard decisions; `test/jobs-fixture.sh` adds runs in every state across its jobs.

### Dogfooding

`~/code/cue-board` is a kanban board kept as files, and cue builds it. Three jobs watch
its columns: `board-groom` (inbox), `board-build` (ready), and `board-review` (review).
The review asks you in cue's inbox before it merges a card. It tests the question loop,
retries, the guard, budgets, and gone items on real work.

Lessons from it:
- A run's sandbox cannot reach an SSH signing agent, and cannot delete files in `.git`.
  Repository housekeeping belongs in the gate, which runs outside the sandbox.
- Each run writes 30k to 50k tokens to the prompt cache before it does any work. A reply
  writes 4k to 6k, because it resumes a warm cache.

The `build` job of `contrib/dev-cue` also keeps its PRs current (CUE-18). When `main` gets
new code, its next check merges `main` into each open build PR that is behind, with no run.
The merge commit is by `cue@localhost`, so CI runs on it, the review job reviews it, and
revisions keep working. A conflict or a change under `.github/workflows/` gives an `ask`
item in the inbox, and cue pushes nothing. This needs git 2.38 or later on the machine that
runs the gate. `auto-merge` holds a build PR that is behind `main` on code, so turn on
"Require branches to be up to date before merging" for `main`, which closes the gap between
that rule and the merge. After an upgrade, run `contrib/dev-cue/install.sh build auto-merge`.

## Install

```sh
go build -o bin/cue ./cmd/cue
bin/cue daemon install        # copies cue to ~/.local/share/cue/bin; loads two launchd agents on macOS, installs three systemd user units on Linux
cue doctor --canaries         # checks the installation and runs the containment canaries
```

Or take a release. Each release has four archives, `cue-<version>-<os>-<arch>.tar.gz`,
and one `SHA256SUMS`. `<os>` is `darwin` or `linux`. `<arch>` is `arm64` or `amd64`.

```sh
os=$(uname -s | tr '[:upper:]' '[:lower:]')                      # darwin or linux
arch=$(uname -m | sed -e 's/aarch64/arm64/' -e 's/x86_64/amd64/') # arm64 or amd64
shasum -a 256 -c --ignore-missing SHA256SUMS                      # checks the archives that you downloaded
sha256sum -c --ignore-missing SHA256SUMS                          # the same, when shasum is not installed (Linux)
tar -xzf cue-<version>-$os-$arch.tar.gz
cd cue-<version>-$os-$arch && ./cue daemon install
```

Download the archive for your `$os` and `$arch` and `SHA256SUMS`, run one of the two check
commands, unpack the archive, and run `./cue daemon install` from the unpacked folder.
`cue version` names the build. `cue doctor` says when the daemon runs another build than
the `cue` you call; `cue daemon install` replaces it. The release has a binary for
darwin/amd64 and for linux/arm64. The release tests do not run the darwin/amd64 binary,
and they run the linux/arm64 binary only when the maintainer has set up a runner for it.

To update a checkout after a merge to `main`, run `cue update` in the checkout. It fetches
`origin`, builds one commit in a temporary worktree, runs `cue daemon install`, and installs
each lifecycle that this checkout installed before. It refuses when `HEAD` is not
`origin/main`, or when the fetch fails; `--commit <sha>` names an older commit of `main`.
Uncommitted changes are not installed. A run in flight ends normally, and the update applies
to the next run. An archive install updates from a release, not with `cue update`.

On macOS, launchd agents cannot read `~/Documents`, `~/Desktop`, or `~/Downloads`. Give jobs
a `cwd` outside them, or give `~/.local/share/cue/bin/cue` Full Disk Access. A job whose `cwd`
the daemon cannot read shows a `cwd` condition. To run the daemon in a terminal instead, use
`cue daemon`.

### On Linux

See [Platform differences](#platform-differences) for every difference from macOS. The
service works as follows.

- The service needs systemd with user services. `cue daemon install` stops with a message
  when the user service manager does not answer.
- Lingering keeps the daemon and its runs after your last login ends. `cue daemon install`
  prints `sudo loginctl enable-linger $USER` and exits with code 1 when lingering is off.
- The daemon and the watchdog write their logs to the journal. Read them with
  `journalctl --user -u cue-daemon.service` and `journalctl --user -u cue-watchdog.service`.
- Every alert has the priority warning. To list only alerts, add `-p warning`:
  `journalctl --user -u cue-daemon.service -u cue-watchdog.service -p warning`.
- The journal is in memory on some systems, so a reboot deletes it. As root, set
  `Storage=persistent` in `/etc/systemd/journald.conf` to keep it. `cue doctor` checks this.
- Desktop alerts need `notify-send`. Without a desktop session, alerts go to the journal only.
- Secrets for `env:` go in `~/.config/cue/daemon.env`, with mode `0600`. See
  [Secrets](#secrets).

### Platform differences

| Difference | macOS | Linux | What you do | Where it shows |
|---|---|---|---|---|
| Service manager | launchd agents | systemd user units; lingering keeps them after logout | On Linux, run the `sudo loginctl enable-linger $USER` line that `cue daemon install` prints | `cue doctor` (`linger`) |
| Logs | `daemon.log` and `launchd.log` in the state folder | the journal: `journalctl --user -u cue-daemon.service` | Read the file on macOS, the journal on Linux | `cue doctor` |
| Signing | `cue daemon install` signs the binary with a local identity | none | Nothing | `cue daemon install` |
| Secrets | `keychain:` is the default source | no `keychain:` source and no default; use `command:` or `env:` with `~/.config/cue/daemon.env` | Give each secret an entry in `config.yaml` | `cue validate` (a secret with no source fails) |
| Sandbox | Seatbelt | bubblewrap, which needs user namespaces | On Ubuntu 24.04, allow user namespaces if AppArmor blocks them | `cue doctor` (`sandbox`) |
| Desktop alerts | `osascript` | `notify-send` | Install `libnotify` on Linux; without it, alerts go to the journal | `cue doctor` (`notifier`) |
| Socket path limit | 104 bytes | 108 bytes | Keep `CUE_HOME` short, such as under `/tmp` | an error when the daemon starts |
| `~/Documents`, `~/Desktop`, `~/Downloads` | launchd cannot read them | no such limit | On macOS, give jobs a `cwd` outside them | a `cwd` condition on the job |
| `policy.system_tls` | opens the macOS trust service to Bash | has no effect | Nothing on Linux | `cue validate` |
| `start` value of a run's process | microseconds since the epoch | clock ticks since boot | Treat it as an identity value, never as a time | run JSON |
| The store | never moves between platforms | never moves between platforms | Start a new store on each machine | |

## Write a job

```sh
cue init review-prs --manual  # writes ~/.config/cue/jobs/review-prs.yaml, paused, with comments
cue gate init pr.gate.ts      # optional: writes a TypeScript gate and its kit (.cue/)
cue validate job:review-prs   # schema, templates, policy, environment, sandbox, gate types
cue guard test job:review-prs -- gh pr view 1 --repo your-org/your-repo
cue resume job:review-prs
cue run job:review-prs --param pr=https://github.com/your-org/your-repo/pull/1
```

To act on a whole lifecycle, use `cue pause lifecycle:<name>` and `cue resume lifecycle:<name>`.
Resume undoes only the pause that the lifecycle pause made. `cue install lifecycle:<name> --from
<dir>` writes the lifecycle file, its jobs, gates, and skills, all or none. It also writes an
install record, `~/.config/cue/installs/<name>.yaml`, that holds the folder `<dir>`, so that the
Settings screen can write the source files. `cue remove lifecycle:<name>` deletes the lifecycle
file and the record, and keeps the jobs.

A job is a YAML file in `~/.config/cue/jobs/`. The schema is `schema/job.v1.json`.
Every new job starts paused. The optional `description` is one line of plain text, at most
200 characters, that says what the job does. `cue show`, `cue validate`, `cue jobs --wide`,
and the TUI's job detail block show it.

Jobs that form one flow can share values. Write a lifecycle file, `<name>.lifecycle.yaml`,
in the same folder. It lists the jobs as `stages`, with `vars`, `cwd`, `secrets`, `model`, and
`limit` that each listed job gets. A value in the job file wins. A `limit` value is for each
job: a lifecycle `limit.daily_cost` of $5 gives each job $5, and does not lift the global
`daily_cost`. A lifecycle that sets `model` or `limit` is `version: 2`, and a lifecycle with
neither is `version: 1`. An older daemon refuses a version 2 file and stops the jobs that it
lists, so update the daemon before you use `model` or `limit`. A lifecycle never shares a
policy, a gate, or a trigger. Check it with `cue validate lifecycle:<name>`. A broken
lifecycle file stops the jobs that it lists, with the condition `lifecycle`. The file
`contrib/dev-cue/dev-cue.lifecycle.yaml` is an example. See "Lifecycles" in `docs/design.md`.
`cue jobs` prints one table for each lifecycle, with its stage numbers and a `NEXT` column.
`cue show job:<name>` starts with the card of the job: Items, Run, Pass, Limits, and
Hand-over, in at most 22 lines. `--full` prints every line. The same card shows in `cue job
render` and on the Jobs tab (`v`). The card reads the job file and its lifecycle. A gate
declares its item kinds and its refusals (see `contrib/dev-cue/README.md`); a gate with no
declaration gets a card that says which parts it does not declare. `cue show job:<name>` then
says which values a job gets from its lifecycle, and
`cue show lifecycle:<name>` draws the lifecycle as a graph: one node for each job with its
counts of items, one line for each handover, and one line for each item kind of the job's
gate. The counts leave out work that waits for a merge.

#### A job source in TypeScript

A person who wants one file for a job can write a **job source**: `jobs/x.job.ts`, whose
default export is the job as plain data. `cue job render jobs/x.job.ts` runs it and writes
the **job file** `jobs/x.yaml`, which is the YAML that the daemon reads. The daemon never
runs job code: it loads only `*.yaml`, as before. The YAML form stays and needs no change.

```sh
cue job render ~/.config/cue/jobs/x.job.ts   # writes x.yaml beside it
cue validate --render                        # renders again; fails when x.yaml differs
```

- The render runs under the Node permission model: read access to the jobs folder only, no
  write, no child process, no worker, a clean environment, a 10 s limit, and a 1 MiB output
  limit. The kit also stubs `fetch`, sockets, DNS lookups, and UDP sockets; Node 22 has no network grant. The render
  runs twice, with another clock, seed, and `CI` value each time, and fails when the two
  outputs differ. The Go process checks the output as it checks a YAML job file, then writes
  the job file with a rename.
- The first lines of the job file are `# source <path> sha256:<hash>`, one for the job
  source, each imported `.ts` file, and the `gate.file`. Plain `cue validate` hashes them and
  starts no process. The daemon does the same on each tick: when a hash differs, the job
  keeps running and gets the condition `stale`.
- Render only a source that you trust. `--trust-source` renders with no permission grant;
  use it only for a source that you trust, and only when your Node has no permission model.

**The typed form: `job()`.** The gate kit (kit 12) has `job()`. One call holds the job and its
gate, so the `vars` and the `env` list are declared once. Run `cue gate init` in the jobs
folder first, so that `.cue/gate.ts` exists.

```ts
import { job, t } from "./.cue/gate.ts";

export default job({
  version: 1,
  skill: "dev-council",
  trigger: { every: "30m" },
  policy: { read: ["~/work/**"], commands: ["ls", "cat"] },
  limit: { max_runs: 2 },
  gate: { file: "~/.config/cue/jobs/x.job.ts", timeout: "1m", hook_timeout: "5m" },
  env: ["CUE_DEV_TOKEN"],
  vars: {
    type: t.object({ repo: t.string(), stage: t.string() }),
    value: { repo: "acme/web", stage: "prd" },
  },
  data: t.object({ task: t.string() }),
}).hooks({
  async check({ vars, env }) { /* vars.repo is a string; env.CUE_DEV_TOKEN is a string */ return {}; },
});
```

- In a render, the default export is the job data, and no hook runs. In a gate run, it is
  the gate. `job(decl)` with no `.hooks()` is also valid: use it when `gate.file` names
  another file.
- `vars.type` declares the vars. `vars.value` holds the values. A typo, a wrong type, or a
  missing var fails `cue job render` and names the source, the key, and the fix.
- `env` is the list of secret names. The render writes it to `gate.env`, so do not write
  `gate.env` in the call. A hook can read only these names: `env.NAME` for another name is
  a type error in an editor, and it throws at run time.
- A job with hooks needs `gate.file` to end in the name of the source file.
- `job()` renders any job field unchanged. Its `policy`, `trigger`, and `limit` are loose
  objects: the Go check of `cue job render` is the check, as for YAML.

cue runs no `tsc`. This table says when each error shows:

| error | fails at |
|---|---|
| a `vars` typo, a wrong value type, a missing var | `cue job render`, `cue validate --render` |
| `gate.env` in the call, a bad env name, a bad job field or policy | `cue job render` |
| a hand edit of `gate.env` in `x.yaml` | `cue validate --render` |
| `env.NAME` outside the list in a hook | the editor or `tsc --noEmit`; else the first hook that reads it |
| a computed `env` or `policy.env` list | the editor or `tsc --noEmit` only |

### Suggest jobs for a repository

`cue init` with a folder audits that repository and suggests jobs:

```sh
cue init ~/code/app                                # snapshot, one audit run (at most 1.50 USD), checked findings
cue init ~/code/app --show migration-pending:api   # what the job does, reads, refuses, and every file it writes
cue init ~/code/app --select migration-pending:api # writes that job, paused
cue init ~/code/app --decline release-brief:api    # a later audit does not offer it again
cue init ~/code/app --tracker github               # the tracker recipes may read the origin on GitHub (or: none)
cue mark deployed ~/code/app api                   # production runs this commit of the unit
cue init ~/code/app --reset                        # remove the jobs, hooks, mirror, and audits that cue init wrote
```

`--reset` removes only what cue init wrote and nobody changed, and asks first. If you
changed one of those files, it changes nothing and names the file; `--force` removes it
too. It never touches your own files or hooks, or the shared `cue-init` audit job.

1. cue copies the tracked files at `HEAD`, without secrets, `.claude/`, or symlinks, and
   lists what it removed. It asks before it starts the audit.
2. The audit run reads only that copy, with no network and no secrets. It finds the
   units that deploy on their own and walks each from idea to production. It suggests a
   recipe only where one saves work, and cites a line for every claim.
3. cue checks every citation, prints each unit as a row of its steps, and lists the
   suggestions. `--select` writes only a job that `--show` printed.

In the TUI, `I` does the same on the Init screen. The grid fills in while the audit runs:
one row per unit, one column per step. The `repo` row carries only idea, spec, merge, and
release. A blank cell is not read yet, `·` is read and unseen, and `–` is a step that the
row never has. Under the grid, ⏎ reviews a suggestion's draft, `w` writes the draft you
reviewed, `d` declines it, `z` restores a declined one (`/ declined` lists them), `D`
deletes a written job after you type its name, and `x` cancels the audit. `esc` leaves the
screen and the audit keeps running; `I` comes back to it.

Two recipes read the tracker: `issue-intake` sorts new issues, and `pr-link` finds the
issue of a merged PR. When the origin is on github.com, cue asks GitHub once before the
audit, with your `gh` login. If it cannot, it asks you instead: `--tracker github` or
`none`. Their gate reads GitHub with the `GH_READ` secret, a fine-grained token with
Issues and Pull requests read only, which you add under `secrets:` in `config.yaml`. The
run gets only cleaned ticket text, with no token and no network, and writes nothing to
GitHub.

For a clone in `~/Documents`, which the daemon cannot read, the jobs read a mirror that a
git hook in your clone fills; `--show` prints the hook first. The recipes never deploy:
a job that reaches production asks you, and you run the command. See "cue init" in
`docs/design.md`.

### Gates

A gate reads JSON on stdin and prints JSON:

```json
{"version": 1, "items": [{"id": "pr:org/repo#12:opened", "title": "New PR", "key": "pr:org/repo#12", "data": {"url": "…"}}],
 "gone": ["pr:org/repo#9:opened"], "cursor": {"since": "…"}, "summary": "1 new"}
```

- An `id` that cue already tracks is ignored, unless the item has `"reopen": true`.
- `gone` marks work that no longer exists.
- The cursor and the items commit together.

A job without a gate makes one item per trigger. A model gate runs `claude -p` with read-only
tools.

#### TypeScript gates (protocol 2)

A gate can also be a TypeScript file written with cue's gate kit. It declares the types of
its item data first, and then its hooks. cue checks every reply against the types, and a
run sees the item data with those types.

1. Run `cue gate init pr.gate.ts`. This writes `.cue/gate.ts` (the kit) and a template.
2. Declare the item data first, then the hooks:

   ```ts
   import { gate, t } from "./.cue/gate.ts";
   export default gate({ data: t.object({ url: t.string().doc("the PR to review") }) }).hooks({
     async check({ sh, item }) {
       const prs = (await sh`gh pr list --json url,title`).json<{ url: string; title: string }[]>();
       return { items: prs.map(p => item({ id: p.url, title: p.title, data: { url: p.url } })) };
     },
   });
   ```

3. Test the gate without the daemon. Run `node --test` on a file that calls
   `await run(g, "check", { vars, cursor, open }, { sh: fake.sh({ "gh pr list": [ … ] }) })`.
4. Set `gate: { file: pr.gate.ts }` in the job, and run `cue validate job:<name>`.

Rules:
- Wrap each new item in `item(…)`. Then TypeScript reports a wrong or an extra field in
  one line, at that field.
- `id` is the item's identity. cue ignores an `id` that is open or that ended recently.
- Each `${value}` in `sh` is one argument. Do not add quotes.
- Put the `id` of each open item that needs no more work in `gone`.
- Add `vars`, a `cursor` with `migrate`, and `prepared` with the `prepare` and `ended`
  hooks only when you need them. `prepare` sets up an item folder before the first run
  (a clone, files), outside the sandbox. `ended` cleans up after the item ends, and gets
  the item's runs with their costs in `runs`. `progress` gets the run's
  `cue report progress` texts and status changes while the run works, at most once a
  minute per item, and can reply with the `link` of a PR. See "Protocol 2 gates" in
  `docs/design.md`.
- Add `.context()` to a `t.file()` field of `prepared` (the schema keyword `context`) when
  every run of the item needs that file. The run gets `input.json` and the text of each
  context file in its first message, up to 32 KiB for each file and 96 KiB in total. A larger
  file gets a stub with its path, size, and line count, and the run reads it with the Read
  tool. A cue binary from before this keyword refuses the gate, so update cue first.

A check that needs a judgment that code cannot make can ask a model typed questions with
`jev(tools, { state, questions })` (kit 6, run `cue gate init` to refresh `.cue/gate.ts`). It
sends only the `state` text, the questions, and the pinned model name to TypeSafe, and
returns range-checked answers and the cost. Name `TYPESAFE_API_KEY` in `gate.env`, and list
the hosts in `gate.hosts`. `cue validate` prints them; cue does not enforce them. A failed
call fails the check. In a test, give the answers with `fake.fetch`.

Node 22.18 or later runs the kit. cue finds `node` in `path` in `config.yaml`, or else in
its own PATH. A command gate can speak the same protocol with `protocol: 2`.

### Secrets

A job names the secrets it needs in `policy.env` and gives each one to an egress rule
(`secret: GH_TOKEN`). Where the value comes from is set in `~/.config/cue/config.yaml`:

```yaml
secrets:
  GH_TOKEN: { command: [gh, auth, token] }          # runs at each grant; gh refreshes its login
  GCP_TOKEN: { command: [gcloud, auth, print-access-token], cache: 5m }
  OTHER: env:OTHER_TOKEN                             # on macOS, a name without an entry: keychain:cue/<name>
```

A command runs in the daemon, outside the sandbox, with a 10-second `timeout`. Its stdout
is the value. `cue doctor` checks that each command works. A command gets the variables
`DBUS_SESSION_BUS_ADDRESS` and `XDG_RUNTIME_DIR` when the daemon has them. A run does not.

On Linux, there is no default source and no `keychain:` source. Each secret needs an entry.

- **Desktop.** Store the value once:
  `secret-tool store --label="cue GH_TOKEN" service cue name GH_TOKEN`. Then read it with
  `GH_TOKEN: { command: [secret-tool, lookup, service, cue, name, GH_TOKEN] }`. This works
  only in a session with an unlocked keyring.
- **Server.** Write `OTHER: env:OTHER_TOKEN` in `config.yaml`. Add the line
  `OTHER_TOKEN=<value>` to `~/.config/cue/daemon.env`, with mode `0600`. Then run
  `systemctl --user restart cue-daemon.service`. A user service does not see the
  environment of your shell.

`cue validate` fails a job whose secret has no source. `cue doctor` runs each command,
and checks that each `env:` name is in `daemon.env`. Neither prints a value.

### Webhooks

A job with `trigger.webhook` starts from `POST /hooks/<job>`. Turn the listener on in
`~/.config/cue/config.yaml`; it is off by default:

```yaml
webhooks: { listen: 127.0.0.1:7460 }
secrets: { github-hook: env:GITHUB_HOOK_SECRET }   # on macOS, keychain:cue/github-hook is the default
```

```yaml
trigger:
  every: 10m                    # optional: a sweep that catches missed deliveries
  webhook:
    secret: github-hook         # required
    signature: github           # github (X-Hub-Signature-256) | hmac (X-Cue-Signature) | token
    events: [pull_request]      # X-GitHub-Event or X-Cue-Event must be one of these
    when:                       # every path must have one of its values
      action: [opened, synchronize]
      pull_request.draft: [false]
    params:                     # a job without a gate: params from the payload
      pr: pull_request.number
      repo: repository.full_name
params:
  pr:   { required: true, pattern: '^[0-9]+$' }    # a param from a payload needs a pattern
  repo: { required: true, pattern: '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$' }
item_id: "pr:{repo}#{pr}"
```

- **Without a gate**, each delivery becomes one item, named by `item_id`. A delivery for an
  item that exists starts no second run. Put the head SHA in `item_id` when every push is
  new work.
- **With a gate**, the next check gets every waiting delivery in
  `trigger.events: [{delivery, event, at, payload}]`. It runs at once, and deliveries that
  arrive while it runs go to the next check together.
- The skill reads the payload from `$CUE_INPUT`, in the item's `data.webhook.payload`.
- cue answers 202 for work it took, 200 for a filtered or known delivery, 404 for a bad
  signature or an unknown job (the same answer), 413 over 1 MB, 422 for a payload that fails
  the params, and 429 when `limit.max_queue` is full. A replay of a delivery that cue took
  gets the first answer; a refused one may come again with the same delivery ID.
- cue opens no public port. For GitHub, the daemon can run `gh webhook forward` for you
  (see "GitHub events without a tunnel" below), or you run another tunnel yourself.
- `cue fire job:<name> --data @payload.json --event pull_request` sends a delivery through
  the control socket, with no signature. Use it to test a job.
- The Gate log tab lists each delivery and what cue did with it. The Spec tab shows the URL
  and the filters.

#### GitHub events without a tunnel

With `webhooks.forward`, the daemon runs `gh webhook forward` for each repository and posts
the events to `POST /hooks`. Each forwarder has its own secret, which cue derives from
`forward.secret` (cue makes it) and the repository. The route finds the entry whose secret
verifies the delivery, and checks that the payload names the same repository. It passes the
delivery to each job with `trigger.webhook` and a gate whose `trigger.webhook.repo` is the
repository of the entry, or empty. A job without `repo` takes every repository. A lifecycle
may set `repo` for all its stage jobs. A merge then starts the next check at once, and the
job's `every` is only a sweep. Install the
extension once with `gh extension install cli/gh-webhook`:

```yaml
webhooks:
  listen: 127.0.0.1:7460
  forward:
    - repo: owner/name
      events: [push, pull_request, pull_request_review, check_suite]
```

A job names its repository like this:

```yaml
trigger:
  webhook: { secret: github-hook, signature: github, repo: owner/name }
```

- `cue webhook forward status` shows the state of each forwarder, and `cue stats` shows the
  `missed events` of each job: the runs that a sweep found and no delivery announced.
- After a daemon start, a forwarder restart, or a sleep, each job gets one `resync` check.
- A job gets at most one webhook check a minute, and 60 an hour. Deliveries that arrive
  within the minute go to the next check together. The sweep takes what is left. While a
  forwarder is down, the sweep runs at least every 5 minutes, for the jobs of its repository.
- The child runs with your `gh` login. The secret of its entry is in the argument list of
  `gh`, so another user of the machine can see it with `ps`.

### Inside a run

The skill reads its items from the JSON file in `$CUE_INPUT`. Each item has its `ref`, its
source ID, its title, and its `data`. For a protocol 2 gate, each item also has `types`,
and, when the gate has hooks, `prepared` (what `prepare` returned), `dir` (the item
folder), and `files` (each file that `prepare` wrote, as an absolute path). The run's
system prompt then has an "Item fields" table, built from the gate's types and their
`.doc()` text, so the skill needs no field table of its own. A run writes its own files
only to `<dir>/out/`.

The skill reports per item:

```sh
cue report started item:i4k2q
cue report progress item:i4k2q "Round 2 of 2: 1 of 4 reviews written"
cue report progress item:i4k2q --step "Round 1 of 2 done: 2 of 4 approve"
cue report done item:i4k2q
cue report failed item:i4k2q "the PR is a draft"
cue report needs-input item:i4k2q "Approve with the open nit?"
```

When a report fails, the skill must stop working on that item. `cue report progress` is the
exception: it has no side effect on the item, so when it cannot reach cue it says
"Go on with the work" and exits 0. cue keeps one line of at most 200 characters per report,
and shows the newest in the Runs tab and in `cue show item:<id>`. When the gate has a
`progress` hook, cue also sends it there; `--step` marks a text that the gate keeps as a
step, such as one PR comment per round.

## What cue guarantees

- **At least once.** An item that a run reported `started` but not `done` becomes `unsure`
  and waits for you in the inbox. cue never retries it by itself.
- **No loops.** A run that ends `done` without reporting an item charges that item an
  attempt. Cancels and harness failures count requeues. Both have limits that end in
  `stuck`.
- **No stale locks.** A key belongs to a live process, the run's shim. A crashed process
  frees its key. A daemon restart re-adopts runs that are still in progress.
- **Your pause stays.** Automatic holds (harness, budget, failures) are kept apart from
  your pause. Clearing a hold never resumes a job that you paused.

## Containment

| Layer | What it does |
|---|---|
| Guard | A `PreToolUse` hook sends every tool call, from subagents too, to the shim. A call with no rule is denied. A guard error denies. |
| Egress rules | Outbound commands and MCP tools are listed with their limits: repo, channel, a cap per item. A secret goes to one approved call through `cue exec`. |
| Permission rules | The policy is also written as Claude Code rules, with `dontAsk`. A call that fails open still meets the allowlist. |
| Sandbox | Bash runs in the Claude Code sandbox: network only to `policy.hosts`, writes only to `policy.write`, and secrets hidden. Go tools such as `gh` need `policy.system_tls: true` to verify TLS, which weakens network isolation for that job. |
| Probe | The first call of every run must reach the guard within 30 seconds, or the run stops as a harness failure. |
| Control socket | It refuses every process inside a run, and every caller that it cannot identify. |
| Never touched | A run never reads credential stores (keyrings, `~/.gnupg`, `~/.kube/config`, `~/.config/gh/hosts.yml`, `~/.claude/.credentials.json`, `/proc/*/environ`, the transcripts in `~/.claude/projects`), never writes files that start other programs (systemd user units, `~/.config/git`, `~/.local/share/cue`, shell start files), and never runs `systemctl`, `secret-tool`, `dbus-send`, `bwrap`, `su`, or the dynamic loader. |

Every guard decision is in `cue audit`. `cue stats` shows only the tool and a shape of a
refused call, such as `Bash curl`, and never its arguments. cue deletes the decisions of a run
with its folder, after `keep_runs`.

## Use it

```sh
cue                 # the TUI: Inbox, Jobs and Runs (tab), Job (Runs, Items, Gate log, Spec), Run (Message, Tools), Stats
cue inbox           # everything that needs you
cue board           # the tasks of a lifecycle, one row each, and what waits for you
cue queue           # what waits for a slot, in start order, and why
cue why item:i4k2q  # why an item or a job does not move: one cause, the evidence, the action
cue fire job:pr-review --data @payload.json --event pull_request   # send a webhook delivery
cue stats           # cost, start-up share, jobs, costliest items
cue webhook forward status   # the state of each gh webhook forward process
cue show run:r7f3a  # a run with its items and guard decisions
cue reply run:r7f3a --answer item:i4k2q="yes"
cue attach run:r7f3a               # open an ended run's session (TUI: a)
cue attach run:r7f3a --take-over   # stop a running run and open its session (TUI: T)
cue rm job:review-prs  # cancel its runs, dismiss its items, delete its file (TUI: D)
cue validate job:listen --gate listen.gate.ts   # read a new gate's types against the open items
cue item clean item:i4k2q          # remove an item's folder when its ended hook keeps failing
cue clean --older-than 7d          # list the run, item, and orphan folders that cue can delete, then ask; --yes skips the question
```

In the TUI, each key does one thing on every screen. Press `?` to list the keys.

### Settings

Press `,` in the TUI to open the Settings screen. On a job row it opens the **Job** tab of that
job. On a lifecycle heading it opens the **Lifecycle** tab. Elsewhere it opens the **Global**
tab. Each row shows its value and where the value comes from: `job`, `lifecycle`, or `global`
when a file sets the key, and `default` when none does. `tab` goes through the tabs of the
screen: Job, Lifecycle, Global. The Lifecycle tab is dim for a job that is in no lifecycle, and
`tab` skips it.

- `⏎` changes the value. The form shows the old value and the file that the app writes. A bad
  value keeps the form open and says why.
- `del` (backspace) removes the value from the file, so the default shows again.
- `e` opens the file in `$EDITOR`.

The app writes only that value, in the file that holds it: `~/.config/cue/config.yaml`,
`~/.config/cue/jobs/<job>.yaml`, or the lifecycle file. Comments, key order, and other fields
stay as they were. There is no override file. A save checks that the file did not change since
the form opened, loads the new file the way `cue job` load does, and writes it all or not at
all. A failed save changes nothing and says why.

A job that a `.job.ts` source renders has a source that the app edits. A job that a lifecycle
installed has an install folder, which the install record names. The app writes in this order:

1. The source, when the job has one. The app edits one number, one string, or one list of
   strings in the `job({...})` literal. It runs no code to find it.
2. The job file in the install folder, when the job has one.
3. The job file in the jobs folder.

When the job has a source, the app renders the source with `TrustSource` off and writes the
result. When the render fails, the app writes the old source back. A value that the source
computes shows `set in code`. `⏎` does nothing on that row, and `e` opens the source.

Before the app reads or runs a file of an install folder, it checks that the file is the
installed copy, that the source is the one that was last rendered, and that each path of the
`# source` header stays inside the folder. A failed check writes nothing and says
`not saved: <file> changed since the last install or render. Check it, then run cue install.`
A lifecycle that was installed before cue kept the record says
`<lifecycle> was installed before cue recorded its folder`. Run `cue install lifecycle:<name>
--from <dir>` once, then try again.

The Global tab changes `max_runs`, `max_gates`, `max_runs_per_hour`, `daily_cost`, `notify`,
and `keep_runs`. Raising `max_runs`, `max_runs_per_hour`, or `daily_cost`, or clearing a cap so
that it is `none`, asks for `y` first. The Job tab changes `limit.daily_cost`, `limit.max_cost`,
the other `limit` numbers and times, `limit.priority`, `model`, `trigger.every`,
`trigger.cron`, and `gate.model`. A source has a code gate, so the `gate.model` row of a
rendered job shows `edit in file`.

#### Rows that widen a run

Five rows of the Job tab change what a run can reach. They are under **Widens a run**:
`permission`, `policy`, `cwd`, `gate.env`, and `mcp_servers`. The Lifecycle tab has `cwd` there.
These rows are editable, and each change that adds power is deliberate.

- `permission` is one of `auto`, `ask`, `plan`, and `dontAsk`. `bypassPermissions` is refused.
- `policy` has a form with one input for each entry, in ten groups: `read`, `write`,
  `commands`, `skills`, `agents`, `mcp`, `repos`, `web`, `hosts`, and `env`. `policy.egress`,
  `policy.spike`, `policy.system_tls`, and `policy.max_egress` stay `edit in file`.
- `cwd` is a folder that exists, as an absolute path or as `~/…`.
- `gate.env` is a list of secret names. A name needs a source under `secrets:` in `config.yaml`,
  as `cue validate` checks.
- `mcp_servers` has one line for each server: `name command arg…`. An argument cannot have a
  space. A server that did not change keeps its `env`. A changed server loses it, and the confirm
  says so.

In a list form, `tab` and `⏎` move to the next input, and `ctrl+s` saves. Type in the empty
input at the end of a group to add an entry. Clear an input to remove its entry. A new value must
load the way `cue job` load does, and a policy must pass the checks of `cue validate`. A value
that fails shows its reason under the inputs, in the words of `cue validate`, and the form stays
open.

A change **widens** a run when it adds a `policy` entry, a `gate.env` name, or an MCP server;
clears `mcp_servers`; changes `cwd`; or moves `permission` to a mode that asks less (`plan` asks
most, then `ask`, `dontAsk`, and `auto`). A widening change opens a confirm. It shows what is
added, one sentence about what runs can now do, and the files that the app writes. On the
Lifecycle tab it names the jobs that change. You type the name of the job, or the name of the
lifecycle on the Lifecycle tab. A wrong name keeps the confirm open with `✗ the name does not
match`. `esc` goes back to the edit form with your edits. A change that only removes needs no
confirm. `Save` enforces the name: a caller that does not send it writes nothing, runs no render,
and tells no one.

`z` puts back the last change of this session, through the same checks and the same confirm. An
undo that adds an entry again asks for the name again. The undo lives in memory only, and the key
bar shows `z undo` only after a change. A second `z` does nothing. The undo fails with
`changed on disk` when a file changed since the save.

When a job reached its `limit.daily_cost`, the daemon holds it. A raise of that limit on the Job
tab clears the hold when the new limit is above today's spend. The edit form names the hold, and
the flash says that it cleared. A job that you paused stays paused. Other changes, such as the
lifecycle limit or the global cap, leave the hold: press `h`.

The Lifecycle tab changes `model`, `cwd`, and the `limit` numbers and times of the lifecycle
file. Each job of the lifecycle that sets none gets the value. The tab also shows `vars` and
`secrets`, and they show as `edit in file`. A change that raises the cost asks for `y` first:
a model that is higher in the order haiku, sonnet, opus, or a model with no place in that order,
and a higher `limit` value or a clear that leaves no limit. The confirm names the jobs that get
the value and the jobs that keep their own. A lifecycle file that sets `model` or `limit` is
`version: 2`. The app sets the version when it saves the first of them, and sets it back to 1
when a clear removes the last of them.

The daemon reads these six global keys again at the next tick, with no restart: `max_runs`,
`max_gates`, `max_runs_per_hour`, `daily_cost`, `notify`, and `keep_runs`. A `config.yaml` that
does not decode keeps the last good values; the Global tab shows `✗ not loaded` with the
reason. `path`, `harnesses`, `webhooks`, and `secrets` are still read only at daemon start. A
run that is active keeps the limits that it started with.

Each change leaves one line in the log, such as
`setting limit.daily_cost $5 → $10 in board-build.yaml (tui)`. A job's line is in its gate log
(`cue logs job:<name>`); a global line is in the daemon log. The end says `tui` for a change
from the Settings screen and `file` for a hand edit. A value that the lifecycle gave names the
lifecycle file, and each job of the lifecycle logs its own line. The five rows that widen a run log
each entry, such as `setting policy.commands +gh pr view in board-build.yaml (tui)`, and `−` for
an entry that left. A secret shows by name, and an MCP server shows by name and command.

A model name must use letters, digits, and `.-_:[]`, and must not start with `-`. A job file
with another model name does not load.

### Stats

```sh
cue stats                           # the last 30 days: cost, start-up share, jobs, costliest items
cue stats --by run|item|job|day     # one table; --wide adds the token columns
cue stats job:board-build item:card:0002 --since 7d
cue stats --by run --json           # one JSON object a line; --csv for CSV
```

The summary ends with a "gate checks" block for each job: the checks by trigger kind, the
quiet share, the median duration, and the median time from a change to the start of the
check ("at most", because a check without webhook deliveries gives an upper bound), and the
missed events: checks that found work although no webhook delivery announced it (`n/a` for a
job without `trigger.webhook`).

In the TUI, `s` opens the Stats page. `tab` changes what a row is (job, item, day, run),
`⏎` drills down to the Run screen, and `f` changes the period.

When a run ends, the daemon stores its token use: cache writes, cache reads, output, turns,
tool calls, and the **start-up**, the cache write of its first API call. It reads them from
the run's events, or for an attach from the Claude Code session transcript. A reply is
priced from its own tokens. Runs that ended before this existed are read at daemon start.

Run folders and ended items stay for 30 days. To keep them longer, set `keep_runs: 90d`
in `~/.config/cue/config.yaml`. The token use of a run stays in the database after its
folder is gone.

### Limits and the queue

cue starts at most `max_runs` Claude sessions at once. A **slot** is one of them. Runs,
replies, manual runs, and model gate checks each take a slot. Command gates take none.
An attach or a take-over is you at the terminal: it never waits, and it may borrow a slot
above the limit. The header then shows `5/4 running`.

Work that finds no free slot waits in the **queue**. When a slot frees, cue starts, in
this order:

1. queued replies, oldest first;
2. manual runs (`n`, `cue run`), oldest first;
3. model gate checks that are due;
4. the other runs by job priority. Within a priority the jobs take turns: the job with
   the fewest running runs goes next, and among equals the one that waits longest.
   Within a job, the key with the oldest item goes first.

Keys, the job's `max_runs`, pauses, holds, and budgets still apply. A job keeps at most
`limit.max_queue` ready items. When its queue is full, cue skips its gate check, at no
cost. When a check reports more items than fit, cue stores what fits and keeps the
cursor, so the gate reports the rest again later.

```sh
cue queue                 # what waits, in start order: POS, JOB, ITEM, WAITING, WHY
cue queue job:review-prs  # one job
```

| Key | Where | Default | What it does |
|---|---|---|---|
| `max_runs` | config | 4 | slots: Claude sessions at once |
| `max_gates` | config | 2 | model gate checks at once; each also takes a slot |
| `max_runs_per_hour` | config | 0 (off) | runs that may start in an hour; replies and manual runs do not wait for it |
| `daily_cost` | config | 20.00 | USD per local day for all jobs |
| `limit.priority` | job | `normal` | `high`, `normal`, or `low` |
| `limit.max_runs` | job | 1 | runs of the job at once |
| `limit.max_queue` | job | 50 | ready items the job keeps |
| `limit.max_revisions` | job | 3 | requests for a revision that cue starts for one item (0 to 10; 0 turns revisions off) |
| `limit.daily_cost` | job | — | USD per local day for the job |

The daemon reads the `config` keys again at each tick: a change needs no restart (see
"Settings"). A run that has started keeps its limits.


## Work on the TUI

```sh
go run ./cmd/cue-dev
```

`cue-dev` runs the TUI from source, against the installed daemon. When a Go file changes, it
rebuilds and restarts the TUI on the same screen, job, tab, and selection. A failed build
prints the compiler errors and waits for the next save. `q` in the TUI ends `cue-dev`.

Changes to the daemon, the shim, or the guard reach the running daemon only through
`bin/cue daemon install`.

To browse the TUI with sample data, run `test/demo.sh`. It starts a second daemon in
`/tmp/cue-demo` with jobs, runs, and items in every state, and opens the TUI on it.
Your own daemon and jobs are not touched. `test/demo.sh open` opens it again, and
`test/demo.sh stop` stops the sample daemon.

## Tests

```sh
test/ci.sh           # what CI runs on macOS and Linux, with bash: gofmt, vet, go test -race, release scripts, QUICK e2e, init e2e; needs node
go test ./...
test/e2e.sh          # daemon, gate, shim, journal, crash recovery; no model calls
test/upgrade-check.sh bin/cue  # starts a new binary on state that the last release wrote; needs gh and a token, or UPGRADE_FROM
test/claude-e2e.sh   # the guard on real Claude Code with Haiku; a few cents
test/claude-items-e2e.sh  # item folders of a protocol 2 gate on real Claude Code; a few cents
test/claude-settings-e2e.sh  # project settings in a run's cwd on real Claude Code; a few cents
test/webhook-e2e.sh  # signed deliveries with curl, cue fire, batching for a gate; no model calls
zsh test/forward-e2e.sh  # the forwarder with a fake gh: a push starts a check within 2 s; no model calls
test/init-e2e.sh     # cue init on a fixture with canned findings; no model calls; build bin/cue first (test/build.sh bin/cue) or set CUE
```

## Limits

- Process tracking reads the BSD process table and `kern.procargs2` on macOS, and `/proc`
  on Linux. macOS hides the environment of system binaries, so tracking relies on the
  process tree.
- Claude Code is the only agent harness. `exec` runs trusted commands with no guard.
- MCP servers run outside the sandbox. The guard still decides every MCP call.
- A run loads the Claude Code project settings in its `cwd`. Their hooks run outside the
  guard and the sandbox. `cue validate` warns about them. Give a job that works on code you
  do not trust a `cwd` that holds no `.claude/settings*.json`.
- A run loads the Claude Code plugins that its job uses, not all of yours. A skill or an
  agent in the form `plugin:name` (such as `dev:review`) loads its plugin at the installed
  version. To pin a version, name it in `plugins`, for example
  `plugins: { dev@acmecorp-internal: 1.0.24 }`. The version must be in Claude Code's plugin
  cache. `cue validate` and `cue show run:<id>` show the versions.
- A job picks its MCP servers. With `mcp_servers`, a run gets exactly those servers. A job
  whose policy names no MCP tool gets none. A job that names MCP tools but declares no
  servers keeps the servers of your Claude Code setup.
- Webhooks from outside this machine need a tunnel that you run. cue opens no public port.

## Licence

cue is under the MIT licence (`LICENSE`). The font atlas in the binary comes with the
licence of the Go fonts (`LICENSES/gofont.txt`).
