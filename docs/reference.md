# cue reference

This page describes jobs, gates, runs, secrets, webhooks, settings, costs, limits, and the
Linux service in detail. Start with the [README](../README.md) for what cue is and how to
set it up. The design and the alternatives that were rejected are in
[`design.md`](design.md).

- [Jobs](#jobs)
  - [Lifecycles](#lifecycles)
  - [Job sources in TypeScript](#job-sources-in-typescript)
  - [Plugins and MCP servers](#plugins-and-mcp-servers)
- [Gates](#gates)
  - [TypeScript gates](#typescript-gates)
- [Inside a run](#inside-a-run)
- [Secrets](#secrets)
- [Webhooks](#webhooks)
  - [GitHub events without a tunnel](#github-events-without-a-tunnel)
- [Settings](#settings)
- [Costs and stats](#costs-and-stats)
- [Limits and the queue](#limits-and-the-queue)
- [Linux](#linux)
- [Processes](#processes)

## Jobs

A job is a YAML file in `~/.config/cue/jobs/`. The schema is
[`schema/job.v1.json`](../schema/job.v1.json), and editors with a YAML language server
check a job against it. Every new job starts paused.

```sh
cue init review-prs           # writes ~/.config/cue/jobs/review-prs.yaml, paused, with comments
cue gate init pr.gate.ts      # optional: writes a TypeScript gate and its kit (.cue/)
cue validate job:review-prs   # schema, templates, policy, environment, sandbox, gate types
cue check job:review-prs      # runs the gate once and stores nothing
cue guard test job:review-prs -- gh pr view 1 --repo your-org/your-repo
cue resume job:review-prs
```

The main fields:

| Field | What it holds |
|---|---|
| `description` | one line of plain text, at most 200 characters, that says what the job does |
| `skill`, `args` | the Claude Code skill to run, and its arguments |
| `trigger` | `every`, `cron`, `webhook`, or none for a job that you run by hand |
| `gate` | how the job finds work: a command, a TypeScript file, or a model prompt |
| `params`, `item_id` | the parameters of a manual run, and the item that it makes |
| `vars` | values that templates and gates read |
| `cwd` | where the run starts |
| `model` | the Claude model of the run |
| `permission` | `auto`, `ask`, `plan`, or `dontAsk` |
| `policy` | what the run may do; the guard denies everything else |
| `limit` | attempts, timeout, cost per run and per day, priority, queue size |
| `plugins`, `mcp_servers` | the Claude Code plugins and MCP servers that a run gets |

`cue show job:<name>` starts with the job's card: its items, its run, when its work passes,
its limits, and its hand-over to the next job. `--full` prints every line. The Jobs tab
shows the same card with `v`. A gate can declare its item kinds and its refusals; the card
says which parts a gate does not declare.

### Policy

The policy lists what a run may do. The guard denies every call that no entry allows.

| Key | What it allows |
|---|---|
| `read`, `write` | paths, as globs. `./**` means the job's `cwd` |
| `commands` | Bash commands, each as its verb, such as `gh pr view`. No wildcards |
| `egress` | commands that send data off the machine, each with an optional secret |
| `max_egress` | outbound calls per item |
| `repos` | the GitHub repositories that every `gh` call must name. `owner/*` names all repositories of an owner |
| `hosts` | the network hosts that Bash commands may reach |
| `web` | the domains that WebFetch may read; `search` allows WebSearch |
| `skills`, `agents` | the skills and subagent types that the run may start |
| `mcp` | MCP tools, as `mcp__server__tool` |
| `env` | the secret names that the job uses |
| `test` | lets the run run `go test` with listed prefixes, in an item's out folder |
| `system_tls` | opens the macOS trust service to Bash, for Go tools such as `gh`. This weakens network isolation for the job |
| `write_instructions` | the agent instruction files that a run may write where `write` allows it: `CLAUDE.md`, `CLAUDE.local.md`, `AGENTS.md`, `.claude`. Without it, a run never writes them. `.claude/settings.json` and `.claude/settings.local.json` are never writable |

Test a call against a policy before you resume a job:

```sh
cue guard test job:review-prs -- gh pr view 1 --repo your-org/your-repo
cue guard test job:review-prs --tool Read --input '{"file_path": "/etc/hosts"}'
```

A run that changes its folder with `cd` keeps the policy of its start folder: `./**` still
means the job's `cwd`. The guard checks each call from the folder that Claude Code reports,
and refuses a folder that the run may not read.

### Lifecycles

Jobs that form one flow can share values. Write a lifecycle file,
`<name>.lifecycle.yaml`, in the jobs folder. It lists the jobs as `stages`, with `vars`,
`cwd`, `secrets`, `model`, and `limit` that each listed job gets. A value in the job file
wins.

- A `limit` value applies to each job: a lifecycle `limit.daily_cost` of $5 gives each job
  $5, and does not lift the global `daily_cost`.
- A lifecycle that sets `model` or `limit` is `version: 2`. A lifecycle with neither is
  `version: 1`.
- A lifecycle never shares a policy, a gate, or a trigger.
- Check it with `cue validate lifecycle:<name>`. A broken lifecycle file stops the jobs
  that it lists, with the condition `lifecycle`.

`cue jobs` prints one table for each lifecycle, with its stage numbers and a `NEXT` column.
`cue show lifecycle:<name>` draws the lifecycle as a graph: one node for each job with its
item counts, and one line for each hand-over. On the Jobs tab, a lifecycle has a heading
row with its jobs under it in stage order.

| You want to | Command |
|---|---|
| pause or resume every job of a lifecycle | `cue pause lifecycle:<name>`, `cue resume lifecycle:<name>` |
| install a lifecycle, its jobs, gates, and skills from a folder, all or none | `cue install lifecycle:<name> --from <dir>` |
| delete the lifecycle file, and keep the jobs | `cue remove lifecycle:<name>` |

Resume undoes only the pause that the lifecycle pause made. `cue install` first shows the
plan: each file, whether it is new, the same, or changed, and what the install adds to what
a run may do. Then it asks: type `y`, or the lifecycle name when the install widens a run.
Pass `--yes` in a script; without a terminal and without `--yes`, it writes nothing. It
refuses a job that another lifecycle lists, a gate or a skill that another lifecycle
installed, a `cwd` that is the home folder, and a gate import that is not a `.ts` file in
the source folder. `cue install` also writes an
install record, `~/.config/cue/installs/<name>.yaml`, so that the Settings screen can edit
the source files and `cue update` can install the lifecycle again.

[`contrib/dev-cue/dev-cue.lifecycle.yaml`](../contrib/dev-cue/dev-cue.lifecycle.yaml) is an
example.

### Job sources in TypeScript

You can write a job and its gate in one TypeScript file, a **job source**:
`jobs/x.job.ts`. `cue job render jobs/x.job.ts` runs it and writes the **job file**
`jobs/x.yaml`, which is what the daemon reads. The daemon never runs job code. A YAML file
alone is a complete job, so a job source is optional.

```sh
cue gate init x.job.ts                       # once: writes the kit to .cue/gate.ts
cue job render ~/.config/cue/jobs/x.job.ts   # writes x.yaml beside it
cue validate --render                        # renders again; fails when x.yaml differs
```

The kit's `job()` holds the job and its gate, so the `vars` and the secret names are
declared once, with types:

```ts
import { job, t } from "./.cue/gate.ts";

export default job({
  version: 1,
  skill: "triage",
  trigger: { every: "30m" },
  policy: { read: ["~/work/**"], commands: ["ls", "cat"] },
  limit: { max_runs: 2 },
  gate: { file: "~/.config/cue/jobs/x.job.ts", timeout: "1m", hook_timeout: "5m" },
  env: ["GH_TOKEN"],
  vars: {
    type: t.object({ repo: t.string(), stage: t.string() }),
    value: { repo: "acme/web", stage: "prd" },
  },
  data: t.object({ task: t.string() }),
}).hooks({
  async check({ vars, env }) { /* vars.repo is a string; env.GH_TOKEN is a string */ return {}; },
});
```

- A typo in `vars`, a wrong type, or a missing var fails `cue job render`, and the message
  names the source, the key, and the fix.
- `env` lists the secret names. The render writes it to `gate.env`. A hook can read only
  these names.
- A job with hooks needs `gate.file` to end in the name of the source file.
- `job()` passes every other job field through unchanged. `cue job render` checks the result
  as it checks a YAML job file.

The render is contained. It runs under the Node permission model, with read access to the
jobs folder only, no writes, no child processes, no network, a clean environment, and a
10-second limit. It runs twice, with a different clock and seed, and fails when the two
outputs differ. Render only a source that you trust: `--trust-source` drops the permission
model.

The job file starts with `# source <path> sha256:<hash>` lines for the source and each file
that it imports. When a hash no longer matches, the job keeps running and gets the
condition `stale` until you render it again. A render replaces only a job file that starts
with a `# source` line: a `x.yaml` that you wrote stops the render, unless you pass
`--replace`. A failed render shows the file and line of the error and the stack frames in
your files.

### Plugins and MCP servers

- A run loads only the Claude Code plugins that its job uses. A skill or agent named
  `plugin:name`, such as `dev:review`, loads its plugin at the installed version. To pin a
  version, name it in `plugins`, for example `plugins: { dev@acme-plugins: 1.0.24 }`. The
  version must be in Claude Code's plugin cache.
- With `mcp_servers`, a run gets exactly those servers. A job whose policy names no MCP
  tool gets none. A job that names MCP tools but declares no servers gets the servers of
  your Claude Code setup.

## Gates

A gate finds work. It reads JSON on stdin and prints JSON:

```json
{"version": 1,
 "items": [{"id": "pr:org/repo#12:opened", "title": "New PR", "key": "pr:org/repo#12", "data": {"url": "…"}}],
 "gone": ["pr:org/repo#9:opened"],
 "cursor": {"since": "…"},
 "summary": "1 new"}
```

- An `id` that cue already tracks is ignored, unless the item has `"reopen": true`.
- `gone` marks work that no longer exists.
- cue stores the cursor and the items together, and gives the cursor back on the next
  check.
- An `id`, a `key`, and a `gone` entry are at most 256 bytes, with no control character.
  `data` and `cursor` are JSON objects. An ID in both `items` and `gone`, or text after the
  JSON, fails the check.
- At `gate.timeout` (default 2m), cue stops the gate and every process that it started.

A job without a gate makes one item per trigger. A model gate runs Claude Code with the gate
input on stdin, no MCP server, and only the read-only tools in `gate.tools`: `Read`, `Grep`,
and `Glob`.

### TypeScript gates

A gate can be a TypeScript file that uses cue's gate kit. It declares the types of its item
data, and then its hooks. cue checks every reply against the types, and the run sees the
item data with those types.

| Hook | When it runs | What it does |
|---|---|---|
| `check` | on each trigger | finds work and reports items |
| `prepare` | before an item's first run | sets up the item folder, such as a checkout, outside the sandbox |
| `progress` | while a run works, at most once a minute per item | shows progress, for example on the item's PR |
| `ended` | after the item ends | cleans up, and gets the item's runs with their costs |

1. Run `cue gate init pr.gate.ts`. This writes the kit to `.cue/gate.ts`, and a template.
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

- Wrap each new item in `item(…)`. TypeScript then reports a wrong or extra field at that
  field.
- `id` is the item's identity. cue ignores an `id` that is open or that ended recently.
- Each `${value}` in `sh` is one argument. Do not add quotes.
- Put the `id` of each open item that needs no more work in `gone`.
- Add `vars`, a `cursor` with `migrate`, and `prepared` only when you need them.
- Add `.context()` to a `t.file()` field of `prepared` when every run of the item needs
  that file. The run gets the file's text in its first message, up to 32 KiB per file and
  96 KiB in total. A larger file gets a stub with its path and size.

A check that needs a judgment that code cannot make can ask a model typed questions with
`jev(tools, { state, questions })`. It sends only the `state` text and the questions to the
[TypeSafe](https://docs.typesafe.ai) API, and returns range-checked answers and the cost.
Name `TYPESAFE_API_KEY` in `gate.env`.

The kit needs Node 22.18 or later. cue finds `node` in `path` in `config.yaml`, or in its
own `PATH`. A command gate can speak the same protocol with `protocol: 2`.

Before you switch a job to a new gate, check the gate's types against the open items with
`cue validate job:<name> --gate <file>`.

## Inside a run

The skill reads its items from the JSON file in `$CUE_INPUT`. Each item has its `ref`, its
source ID, its title, and its `data`. For a TypeScript gate with hooks, each item also has
`prepared` (what `prepare` returned), `dir` (the item folder), and `files` (each file that
`prepare` wrote). The run's system prompt has a table of the item fields, built from the
gate's types and their `.doc()` text. A run writes its own files only to `<dir>/out/`.

The skill reports on each item:

```sh
cue report started item:i4k2q
cue report progress item:i4k2q "Round 2 of 2: 1 of 4 reviews written"
cue report done item:i4k2q
cue report failed item:i4k2q "the PR is a draft"
cue report needs-input item:i4k2q "Approve with the open nit?"
```

When a report fails, the skill must stop working on that item. `cue report progress` is
the exception: it changes nothing about the item, so it exits 0 when it cannot reach cue.
cue keeps the newest progress line of each item, and shows it on the Runs tab and in
`cue show item:<id>`.

## Secrets

A run never has a secret in its environment. A job names the secrets that it needs in
`policy.env`, and gives each one to an egress rule (`secret: GH_TOKEN`). The guard rewrites
that one approved call to `cue exec --grant`, which adds the secret for that call only.

Set where each value comes from in `~/.config/cue/config.yaml`:

```yaml
secrets:
  GH_TOKEN: { command: [gh, auth, token] }          # runs at each grant, so gh refreshes its login
  GCP_TOKEN: { command: [gcloud, auth, print-access-token], cache: 5m }
  OTHER: env:OTHER_TOKEN
```

- A `command` runs in the daemon, outside the sandbox, with a 10-second timeout. Its stdout
  is the value.
- On macOS, a name with no entry comes from the keychain, as `keychain:cue/<name>`.
- On Linux, there is no default source. Each secret needs an entry:
  - **Desktop:** store the value once with
    `secret-tool store --label="cue GH_TOKEN" service cue name GH_TOKEN`. Then read it with
    `GH_TOKEN: { command: [secret-tool, lookup, service, cue, name, GH_TOKEN] }`. This works
    only in a session with an unlocked keyring.
  - **Server:** write `OTHER: env:OTHER_TOKEN` in `config.yaml`. Add the line
    `OTHER_TOKEN=<value>` to `~/.config/cue/daemon.env`, with mode `0600`. Then run
    `systemctl --user restart cue-daemon.service`.

A gate gets secrets only through `gate.env`. `cue validate` fails a job whose secret has no
source. `cue doctor` checks each source. Neither prints a value.

## Webhooks

A job with `trigger.webhook` starts from `POST /hooks/<job>`. The listener is off by
default. Turn it on in `~/.config/cue/config.yaml`:

```yaml
webhooks: { listen: 127.0.0.1:7460 }
secrets: { github-hook: env:GITHUB_HOOK_SECRET }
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
- **With a gate**, the next check gets the waiting deliveries in `trigger.events`. It runs
  at once. Deliveries that arrive while it runs go to the next check together.
- The skill reads the payload from `$CUE_INPUT`, in the item's `data.webhook.payload`.
- cue answers 202 for work it took, 200 for a filtered or known delivery, 404 for a bad
  signature or an unknown job (the same answer for both), 413 over 1 MB, 422 for a payload
  that fails the params, and 429 when `limit.max_queue` is full. A signed body counts once
  for 24 hours for each job: the same body with a new delivery ID is a replay.
- A param pattern must match the whole value (`[0-9]+` refuses `12x`), and a param value
  cannot hold a line break or another control character.
- `cue fire job:<name> --data @payload.json --event pull_request` sends a delivery through
  the control socket, with no signature. Use it to test a job.

cue opens no public port. For GitHub, the daemon can forward events for you (see the next
section), or you can run your own tunnel.

### GitHub events without a tunnel

With `webhooks.forward`, the daemon runs `gh webhook forward` for each repository and posts
the events to `POST /hooks`. Install the extension once with
`gh extension install cli/gh-webhook`.

```yaml
webhooks:
  listen: 127.0.0.1:7460
  forward:
    - repo: owner/name
      events: [push, pull_request, pull_request_review, check_suite]
```

A job names its repository in `trigger.webhook.repo`. A job without `repo` takes events of
every forwarded repository. A lifecycle can set `repo` for all of its jobs.

- Each forwarder gets its own secret, which cue derives from its own `forward.secret` and
  the repository. No run can read `forward.secret`.
- After a daemon start, a forwarder restart, or a sleep, each job gets one `resync` check.
- A job gets at most one webhook check a minute, and 60 an hour. While a forwarder is down,
  the job's sweep runs at least every 5 minutes.
- `cue webhook forward status` shows each forwarder. `cue stats` shows the missed events of
  each job: work that a sweep found and no delivery announced.
- The forwarder runs with your `gh` login. Its secret is in the argument list of `gh`, so
  other users of the machine can see it with `ps`.

## Settings

Press `,` in the TUI to open the Settings screen. It has three tabs: **Job**, **Lifecycle**,
and **Global**. Each row shows its value and where the value comes from: `job`,
`lifecycle`, `global`, or `default`.

- `⏎` changes the value. A bad value keeps the form open and says why.
- `del` removes the value from its file, so the default shows again.
- `e` opens the file in `$EDITOR`.
- `z` undoes the last change of this session. It writes back the bytes that the file had
  before the change, so a cleared key returns to its line with its comment.

The app writes only that value, in the file that holds it. Comments, key order, and other
fields stay as they were. A save checks that the file did not change since the form opened,
loads the new file the way the daemon does, and writes all of it or nothing.

| Tab | What it changes |
|---|---|
| Global | `max_runs`, `max_gates`, `max_runs_per_hour`, `daily_cost`, `notify`, `keep_runs` |
| Job | the `limit` values, `model`, `trigger.every`, `trigger.cron`, `gate.model`, and the rows that widen a run |
| Lifecycle | `model`, `cwd`, and the `limit` values of the lifecycle file |

A change that raises a cost, such as a higher budget or a costlier model, asks for `y`
first. Raising a job's `limit.daily_cost` above today's spend clears its budget hold.

**Rows that widen a run.** Five rows of the Job tab change what a run can reach:
`permission`, `policy`, `cwd`, `gate.env`, and `mcp_servers`. A change that adds power,
such as a new policy entry or a mode that asks less, opens a confirm that shows what is
added. You type the job's name to save it. A change that only removes needs no confirm.

**Job sources and installed lifecycles.** For a job that a `.job.ts` source renders, the
app edits the source and renders it again. For a job that a lifecycle installed, it also
writes the install folder. A value that the source computes shows `set in code`.

The daemon reads the six global keys again on its next tick, with no restart. `path`,
`harnesses`, `webhooks`, and `secrets` are read only at daemon start. A run that is active
keeps the limits that it started with. Each change leaves one line in the job's gate log or
the daemon log.

## Costs and stats

```sh
cue stats                           # the last 30 days: cost, jobs, costliest items
cue stats --by run|item|job|day     # one table; --wide adds the token columns
cue stats job:review-prs --since 7d
cue stats --by run --json           # one JSON object a line; --csv for CSV
```

In the TUI, `s` opens the Stats screen. `tab` changes what a row is, `⏎` opens the run, and
`f` changes the period.

When a run ends, cue stores its token use: cache writes, cache reads, output, turns, tool
calls, and the start-up, which is the cache write of its first API call. The summary also
has a block of gate checks for each job: the checks by trigger, the share that found no
work, their median duration, and the events that a webhook missed.

Run folders and ended items stay for 30 days. Set `keep_runs: 90d` in `config.yaml` to keep
them longer. The token use stays in the database after a folder is gone.
`cue clean --older-than 7d` lists the folders that cue can delete, then asks.

## Limits and the queue

cue starts at most `max_runs` Claude sessions at once. A **slot** is one of them. Runs,
replies, manual runs, and model gate checks each take a slot. Command gates take none. An
attach is you at the terminal: it never waits, and it may borrow a slot above the limit.

Work that finds no free slot waits in the **queue**. When a slot frees, cue starts, in this
order:

1. queued replies, oldest first;
2. manual runs, oldest first;
3. model gate checks that are due;
4. other runs by job priority. Jobs with the same priority take turns: the job with the
   fewest running runs goes next. Within a job, the key with the oldest item goes first.

A job keeps at most `limit.max_queue` ready items. When its queue is full, cue skips its
gate check. `cue queue` lists what waits, in start order, and why.

| Key | Where | Default | What it does |
|---|---|---|---|
| `max_runs` | config | 4 | Claude sessions at once |
| `max_gates` | config | 2 | model gate checks at once; each also takes a slot |
| `max_runs_per_hour` | config | 0 (off) | runs that may start in an hour; replies and manual runs do not wait for it |
| `daily_cost` | config | 20.00 | USD per local day for all jobs |
| `limit.priority` | job | `normal` | `high`, `normal`, or `low` |
| `limit.max_runs` | job | 1 | runs of the job at once |
| `limit.max_queue` | job | 50 | ready items that the job keeps |
| `limit.max_attempts` | job | 3 | attempts per item before it is stuck |
| `limit.max_items` | job | 20 | items in one run |
| `limit.max_revisions` | job | 3 | revisions that cue starts for one item (0 turns them off) |
| `limit.max_cost` | job | — | USD per run |
| `limit.daily_cost` | job | — | USD per local day for the job |
| `limit.timeout` | job | 20m | the longest a run may take |

## Linux

`cue daemon install` installs systemd user units on Linux.

- The service needs systemd with user services.
- Lingering keeps the daemon and its runs after your last login ends. When lingering is
  off, `cue daemon install` prints `sudo loginctl enable-linger $USER` and exits with
  code 1.
- The daemon and the watchdog log to the journal:
  `journalctl --user -u cue-daemon.service -u cue-watchdog.service`. Add `-p warning` to
  see only alerts.
- On some systems the journal is in memory, so a reboot deletes it. Set
  `Storage=persistent` in `/etc/systemd/journald.conf` to keep it. `cue doctor` checks
  this.

| Difference | macOS | Linux |
|---|---|---|
| Service | launchd agents | systemd user units |
| Logs | `daemon.log` in the state folder | the journal |
| Signing | `cue daemon install` signs the binary with a local identity, so macOS keeps its file-access decisions | none |
| Secrets | `keychain:` is the default source | no default; use `command:` or `env:` |
| Sandbox | Seatbelt | bubblewrap and socat; on Ubuntu 24.04, allow user namespaces if AppArmor blocks them |
| Desktop alerts | `osascript` | `notify-send` (libnotify); without it, alerts go to the journal |
| Socket path limit | 104 bytes | 108 bytes; keep `CUE_HOME` short |
| `~/Documents`, `~/Desktop`, `~/Downloads` | launchd agents cannot read them | no limit |

`cue doctor` checks each of these.

## Processes

| Role | Command | Started by |
|---|---|---|
| Client | `cue`, `cue <command>` | you |
| Daemon | `cue daemon` | launchd (`com.cue.daemon`) on macOS, a systemd user service (`cue-daemon.service`) on Linux |
| Shim | `cue shim <run>` | the daemon, one for each run |
| Guard | `cue hook` | Claude Code, before every tool call |
| Grant | `cue exec` | an approved command that needs a secret |
| Watchdog | `cue watchdog` | launchd or a systemd timer, every 5 minutes |

To run the daemon in a terminal instead, use `cue daemon`.

The state is in `~/.local/state/cue`, the jobs and the config in `~/.config/cue`, and the
installed binary in `~/.local/share/cue/bin`. `CUE_HOME`, `CUE_CONFIG`, and `CUE_SHARE` move
them. One daemon serves one state folder: a second `cue daemon` with the same `CUE_HOME`
exits with an error that names the first. `cue watchdog` acts only on the service daemon of
its own `CUE_HOME`, and `cue doctor` and `cue daemon status` say when `CUE_HOME` is not the
service's state folder.
