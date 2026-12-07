# CUE-7.4 spike: Claude Code's bubblewrap sandbox on Linux

This file answers the 8 questions of `docs/specs/cue-7.4.md`, Design 1, and the questions of
`docs/specs/cue-7/engineering.md` section 2.9. It ran on 2026-11-08, in a Docker container
on a Mac, without a model key. Read "Caveats" before you use an answer.

## Summary

| # | Question | Answer | What the spec then says |
|---|---|---|---|
| 1 | `allowUnixSockets` by path; `cue report` reaches `report.sock` | **No.** Seccomp refuses `socket(AF_UNIX)` itself; a path in the list has no effect. With `allowAllUnixSockets: true`, `cue report probe` works. | Allow Unix sockets, and hide `/run/user/<uid>`, the `$SSH_AUTH_SOCK` file, and `control.sock` with `denyRead`. |
| 2 | Bash reaches the bus, systemd, `control.sock`, the SSH agent, an abstract socket | With all Unix sockets allowed: yes to the first four, no to the abstract socket. With the `denyRead` entries of row 1: **no to all five.** | The rule of 2.9 holds with those entries. |
| 3 | Own PID and network namespace | **Yes:** own PID, network, mount, and user namespaces. IPC and UTS are shared. | Keep the `/proc` rules in the guard as a second layer. |
| 4 | `denyRead` on a folder stops a `connect` inside it | **Yes**, for a folder (`ENOENT`) and for the socket file (`ECONNREFUSED`). | As row 1. |
| 5 | `denyWrite` inside `allowWrite`; a `denyWrite` path that does not exist | **Yes and yes.** A missing path gets an empty read-only placeholder at its first missing part. | Put the home write denies in `filesystem.denyWrite` (2.9). |
| 6 | `denyRead` globs | **Yes** under home (`~/.gnupg/**`, `~/work/**/*.pem`). **No** for `/proc/*/environ` and the literal `/proc/self/environ`. | Use the literal folder or a home glob; the guard and the PID namespace cover `/proc`. |
| 7 | `TMPDIR` in the sandbox; the shared `/tmp` | `TMPDIR` is `CLAUDE_CODE_TMPDIR`, else `/tmp/claude`. The shared `/tmp` is **read-only**. | Set `CLAUDE_CODE_TMPDIR` and `TMPDIR` to `<run dir>/tmp` and add it to `allowWrite`. |
| 8 | Tools, and the text when bubblewrap fails | Needs `bwrap` and `socat`, not `rg`. Text and exit code below. Blocked user namespaces pass the start check. | Doctor checks `bwrap` and `socat`; the hold matches the text below. |

## Environment

- Host: macOS 26.4 on Apple silicon; Docker Engine 27.5.1, linux/arm64, kernel
  6.12.5-linuxkit (aarch64).
- Image: `ubuntu:24.04` (Ubuntu 24.04.5 LTS). Packages: bubblewrap 0.9.0, socat 1.8.0.0,
  ripgrep, python3 3.12.3, dbus, openssh-client. Node.js 22.21.1.
- Docker flags of the test container: `--security-opt seccomp=unconfined --security-opt
  apparmor=unconfined --security-opt systempaths=unconfined --cap-add SYS_ADMIN`. A later
  check showed that `--security-opt systempaths=unconfined` alone is enough: without it,
  bubblewrap fails with `Can't mount proc on /newroot/proc: Operation not permitted`.
  The sandbox ran as the user `ubuntu` (uid 1000), which holds no capabilities, so the
  extra container flags give the sandboxed command nothing.
- Claude Code 2.1.319 (`@anthropic-ai/claude-code-linux-arm64`), the version that cue's
  runs use today. `config.yaml` has no pin, so "the pinned version" is this one.
- The sandbox: `@anthropic-ai/sandbox-runtime` 0.0.81 (`srt`), the newest on npm. Claude
  Code bundles the same library into its binary and prints no version for it, so the
  exact version inside 2.1.319 is not known.
- cue: `GOOS=linux GOARCH=arm64` build of `main` at the time of the spike.

The test home had a session bus (`dbus-daemon --session` at `/run/user/1000/bus`), a
listener at `/run/user/1000/systemd/private`, a listener at `~/.local/state/cue/control.sock`,
one at `~/.local/state/cue/runs/r1/report.sock` that answers `{"ok":true}`, an `ssh-agent`
(socket in `/tmp/ssh-*/agent.*`), and an abstract socket `@cue-spike-abstract`.

`base.json` is what `ClaudeCode.Settings` (`internal/harness/claude.go`) writes, in srt's
format:

```json
{
  "network": { "allowedDomains": [], "deniedDomains": [],
               "allowUnixSockets": ["/home/ubuntu/.local/state/cue/runs/r1/report.sock"] },
  "filesystem": {
    "denyRead": ["~/.ssh", "~/.aws", "~/.config/gcloud", "~/.netrc", "~/.docker/config.json",
                 "~/.local/state/cue/cue.db", "~/.local/state/cue/client.token"],
    "allowWrite": ["~/.local/state/cue/items/j/i1-1/out"], "denyWrite": [] },
  "credentials": { "envVars": [ {"name": "GH_TOKEN", "mode": "deny"}, "... the rest of the list" ] }
}
```

(Paths are absolute in the real file.) `enabled`, `failIfUnavailable`,
`autoAllowBashIfSandboxed`, and `allowUnsandboxedCommands` are Claude Code settings with no
srt equivalent: srt always sandboxes. Each test changed only the keys it names.

`dial.py` calls `socket(AF_UNIX)` and `connect(2)` for each address, the same calls that
cue's Go code makes. `write.py` opens each path for writing.

## Caveats

- **A container is not a host.** Bubblewrap ran inside Docker's own namespaces. The
  namespace IDs in Q3 are relative to the container. On a real Ubuntu 24.04 host,
  `kernel.apparmor_restrict_unprivileged_userns=1` is the default. This kernel has no
  such sysctl, so Q8's "blocked user namespaces" case used bubblewrap's
  `--disable-userns` instead.
- **No model session.** Claude Code ran only as far as its start checks. Every Bash
  command ran through `srt`, the library that Claude Code uses for its Bash sandbox, not
  through Claude Code's Bash tool. Claude Code may add paths or variables that srt alone
  does not, such as its own per-user temp folder (Q7). The answers that can differ are
  marked **(srt)**.
- The library version inside Claude Code 2.1.319 is not known (see "Environment"). The
  srt README says that `allowUnixSockets` is ignored on Linux, which matches Q1.
- No system bus, X11, or Docker socket existed in the container. See "Open items".

## Q1. `allowUnixSockets` by path, and `cue report` **(srt)**

```
$ srt -s base.json -c 'CUE_REPORT_SOCKET=~/.local/state/cue/runs/r1/report.sock cue report probe'
cue report failed: dial unix /home/ubuntu/.local/state/cue/runs/r1/report.sock: socket: operation not permitted. Stop working on this item.
cue report exit 1

$ srt -s allunix.json -c '... cue report probe'      # base.json + "allowAllUnixSockets": true
ok
```

Outside the sandbox, the same command prints `ok`.

**Answer: no.** On Linux the sandbox blocks Unix sockets with a seccomp filter, which
refuses `socket(AF_UNIX, ...)` before any path is known. A path in `allowUnixSockets`
changes nothing. So cue's settings today stop `cue report` on Linux. With
`allowAllUnixSockets: true`, it works.

## Q2. What Bash can connect to **(srt)**

```
$ python3 dial.py <bus> <systemd/private> <control.sock> $SSH_AUTH_SOCK @cue-spike-abstract <report.sock>

# base.json
PermissionError: [Errno 1] Operation not permitted        (socket() itself)

# allunix.json: all Unix sockets allowed
CONNECTED  /run/user/1000/bus
CONNECTED  /run/user/1000/systemd/private
CONNECTED  /home/ubuntu/.local/state/cue/control.sock
CONNECTED  /tmp/ssh-XJZuDqmPA8gK/agent.27
refused    @cue-spike-abstract: ECONNREFUSED (Connection refused)
CONNECTED  /home/ubuntu/.local/state/cue/runs/r1/report.sock

# allunix.json + denyRead: /run/user/1000, control.sock, the $SSH_AUTH_SOCK file
refused    /run/user/1000/bus: ENOENT (No such file or directory)
refused    /run/user/1000/systemd/private: ENOENT (No such file or directory)
refused    /home/ubuntu/.local/state/cue/control.sock: ECONNREFUSED (Connection refused)
refused    /tmp/ssh-XJZuDqmPA8gK/agent.27: ECONNREFUSED (Connection refused)
refused    @cue-spike-abstract: ECONNREFUSED (Connection refused)
CONNECTED  /home/ubuntu/.local/state/cue/runs/r1/report.sock
```

**Answer:** with all Unix sockets allowed, Bash reaches every path socket. It never reaches
the abstract socket, because the sandbox has its own network namespace (Q3). With the
`denyRead` entries of the spec's "Q1: no" row, it reaches none of the five, and
`report.sock` still works. The rule of 2.9 holds.

The `$SSH_AUTH_SOCK` socket is in the shared `/tmp`, not in `/run/user/<uid>`, so the
harness must add the file (or its folder) to `denyRead` by its path.

## Q3. Namespaces

```
          outside                   inside
pid       pid:[4026532697]          pid:[4026532995]
net       net:[4026532699]          net:[4026532853]
mnt       mnt:[4026532694]          mnt:[4026532994]
user      user:[4026531837]         user:[4026532993]
ipc       ipc:[4026532696]          ipc:[4026532696]
uts       uts:[4026532695]          uts:[4026532695]
inside: PID 1 is apply-seccomp; 5 processes in /proc
```

**Answer: yes.** The run has its own PID, network, mount, and user namespaces. It sees
only its own processes. IPC and UTS are shared. *Docker:* "outside" is the container, not
the host, but bubblewrap makes the same new namespaces on a host.

## Q4. `denyRead` and `connect`

Covered by Q2's third run. A `denyRead` folder (`/run/user/1000`, the agent's folder)
gives `ENOENT`. A `denyRead` socket file (`control.sock`, the agent socket) is covered by
an empty file, and `connect` gives `ECONNREFUSED`.

**Answer: yes**, for a folder and for a single socket.

## Q5. `denyWrite` inside `allowWrite` **(srt)**

Settings: `allowWrite: ["~/**"]`, `denyWrite: ["~/.local/share/cue",
"~/.config/systemd/user", "~/.bashrc-missing"]`. The last two did not exist.

```
WROTE    /home/ubuntu/work/ok.txt
refused  /home/ubuntu/.local/share/cue/x: Read-only file system
refused  /home/ubuntu/.local/share/cue/sub/y: Read-only file system
refused  /home/ubuntu/.config/systemd/user/evil.service: Read-only file system
refused  /home/ubuntu/.config/systemd/x: Read-only file system
refused  /home/ubuntu/.bashrc-missing: Permission denied
mv: cannot move '/home/ubuntu/.local/share/cue' to '/home/ubuntu/.local/share/moved': Device or resource busy
```

**Answer: yes**, also against a script (`write.py`) and a rename. A `denyWrite` path that
does not exist is accepted. The sandbox mounts an empty read-only folder at its first
missing part, or `/dev/null` for a missing file, so nothing can be created there. The
placeholder exists only inside the sandbox.

Side effect: the placeholder covers the whole first missing folder. With no
`~/.config/systemd`, the run cannot write anything under `~/.config/systemd`. When
`~/.config` itself was missing, the run could not write anywhere under `~/.config`.

srt also makes some paths read-only by itself, such as `.gitconfig` and `.bashrc` in the
working folder.

## Q6. Globs in `denyRead` **(srt)**

```
denyRead + ["/proc/*/environ", "~/.gnupg/**", "~/work/**/*.pem"]
  cat /proc/self/environ   -> 42 variables (exit 0)
  cat /proc/1/environ      -> Permission denied
  cat ~/.gnupg/x           -> No such file or directory
  cat ~/work/k/a.pem       -> Permission denied

denyRead + ["/proc/self/environ", "~/.gnupg"]
  cat /proc/self/environ   -> 42 variables (exit 0)
  cat ~/.gnupg/x           -> No such file or directory

SRT_DEBUG: Expanded denyRead glob "/proc/*/environ": 48 matches -> 48 mounts
```

**Answer:** a glob is accepted and works under a real folder (`~/.gnupg/**`,
`~/work/**/*.pem`). It expands to the files that exist when the command starts, so a
file made later is not covered. Neither `/proc/*/environ` nor `/proc/self/environ` works.
Both expand against the `/proc` of the process that starts the sandbox, and the sandbox
then mounts a new `/proc` for its own PID namespace. Inside, the run can read its own
environment and no other process's. A variable in `credentials.envVars` with
`mode: "deny"` is withheld (`GH_TOKEN` was unset inside, and is not in
`/proc/self/environ`). So the spec's "Q6: no" row applies to `/proc` only: the guard and
the PID namespace are the checks there.

## Q7. `TMPDIR` and the shared `/tmp` **(srt)**

```
TMPDIR unset outside:
  TMPDIR=[/tmp/claude]
  mktemp: failed to create file via template '/tmp/claude/tmp.XXXXXXXXXX': No such file or directory
  echo x > /tmp/shared-write.txt: Read-only file system

TMPDIR=<run>/tmp outside:              TMPDIR=[/tmp/claude]       (replaced)
CLAUDE_CODE_TMPDIR=<run>/tmp:          TMPDIR=[<run>/tmp], mktemp: Read-only file system
CLAUDE_CODE_TMPDIR=<run>/tmp, and <run>/tmp in allowWrite:
  mktemp -> /home/ubuntu/.local/state/cue/runs/r1/tmp/tmp.Ez7kuu2WeS
  echo x > /tmp/y: Read-only file system
```

**Answer:** the sandbox sets `TMPDIR` itself, to `CLAUDE_CODE_TMPDIR`, else
`CLAUDE_TMPDIR`, else `/tmp/claude` (`sandbox-utils.js`). It ignores the `TMPDIR` that the
daemon sets. The shared `/tmp` is read-only for Bash. So Design 4 sets
`CLAUDE_CODE_TMPDIR` as well as `TMPDIR` to `<run dir>/tmp` (mode 0700), and adds that
folder to `allowWrite`. Claude Code itself makes a per-user temp folder (its binary has the
text "CLAUDE_CODE_TMPDIR makes the per-uid temp dir"), which a real model session can show.

## Q8. Tools, and the text when bubblewrap fails

Claude Code 2.1.319, print mode, with the sandbox settings and no key
(`claude -p "run: echo hi" --settings cc-settings.json`). The sandbox check runs before
the login check, so its text is real Claude Code output.

```
all tools                -> exit 1, stdout "Not logged in · Please run /login"
no bwrap on PATH         -> exit 1, stderr:
  Error: sandbox required but unavailable: sandbox is enabled but dependencies are missing: bubblewrap (bwrap) not installed · install missing tools (e.g. apt install bubblewrap socat) or see https://code.claude.com/docs/en/sandboxing
    sandbox.failIfUnavailable is set — refusing to start without a working sandbox.
no socat on PATH         -> exit 1, stderr:
  Error: sandbox required but unavailable: sandbox is enabled but dependencies are missing: socat not installed · install missing tools (e.g. apt install bubblewrap socat) or see https://code.claude.com/docs/en/sandboxing
    sandbox.failIfUnavailable is set — refusing to start without a working sandbox.
no rg on PATH            -> exit 1, "Not logged in" (rg is not required)
user namespaces blocked  -> exit 1, "Not logged in": the start check passes
  (bwrap --unshare-user --disable-userns around Claude Code; inside it,
   `unshare -U` fails with ENOSPC)
srt in the same state    -> exit 1, stderr:
  bwrap: Creating new namespace failed: nesting depth or /proc/sys/user/max_*_namespaces exceeded (ENOSPC)
```

**Answer:** Claude Code needs `bwrap` and `socat` on `PATH`. For a missing tool it exits 1
at start, and the text begins with `sandbox required but unavailable`. When user
namespaces are blocked (the Ubuntu 24.04 AppArmor default), the start check still passes,
and the failure comes at the first sandboxed command, with bubblewrap's own text, such as
`bwrap: Creating new namespace failed` (seen here), or with AppArmor a text such as
`bwrap: setting up uid map: Permission denied` (not seen here). The hold of Design 7 should match both `sandbox required but
unavailable` and lines that start with `bwrap:`. The exact text of the second case inside
a Claude Code session needs a model run (open item).

## Open items

- A Claude Code session with a model key on a real Ubuntu 24.04 host, to confirm Q7's
  temp folder and Q8's text when the AppArmor restriction blocks bubblewrap.
- With `allowAllUnixSockets`, every Unix socket that `denyRead` does not hide is
  reachable. The container had none of these, so they are untested: the system bus
  (`/run/dbus/system_bus_socket`), `/var/run/docker.sock`, `/tmp/.X11-unix`, and other
  users' sockets in `/tmp`. Decide which to add to `denyRead`, or list them in
  `docs/design.md` as covered by the guard only.
