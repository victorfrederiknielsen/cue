# CUE-7.3: Secrets on Linux

This spec covers **slice 3** of the approved design (`docs/specs/cue-7/engineering.md`,
sections 2.7 and 8). Slices 1 and 2 are on main: the `keychainLookup` split
(`internal/config/secrets_darwin.go`, `secrets_linux.go`), the systemd service, and the
Linux doctor checks (`internal/cli/doctor_linux.go`). Slices 4 and 5 have their own tasks.
The PRD (`docs/specs/cue-7/prd.md`, R15) and the engineering design are approved. This spec
does not reopen them: Linux has no built-in keyring source and no default source.

## Problem

A Linux user who sets up a secret meets four gaps today.

1. **A secret with no source fails late and with the wrong words.** A name with no entry in
   `config.yaml` means `keychain:cue/<name>` (`internal/config/secrets.go:47-49`). On Linux
   `Resolve` then says "`keychain:` sources exist only on macOS", although the user never
   wrote `keychain:`. The failure shows only when a run asks for the secret.
2. **`cue validate` does not check secrets at all.** `cmdValidate` (`internal/cli/cli.go:1181`)
   reads job files only. R15 asks that `cue validate` fail a secret with no usable source.
3. **`cue doctor` runs `security` on Linux.** The `secret` check
   (`internal/cli/system.go:279-282`) runs `security find-generic-password` for any secret
   without a `command:` source. On Linux that command does not exist, and the failure text
   says "in the keychain" (R8). The check also never looks at `env:` sources. On Linux the
   daemon does not see the shell's environment, so a user cannot tell whether an `env:`
   secret reaches it.
4. **The docs and templates name macOS only.** `cue init` writes a job whose `env:` line
   names `security add-generic-password` (`internal/cli/cli.go:1334`). The README says a
   secret without an entry is a keychain item (`README.md:348`, `:361`). Nothing shows a
   Linux user the `secret-tool` route that the design promises (R15).

A further gap is in the code, not in the text. The daemon runs a `command:` source with
`harness.CleanEnv(d.Env)` (`internal/daemon/daemon.go:583`). `CleanEnv`
(`internal/harness/harness.go:85-96`) drops `DBUS_SESSION_BUS_ADDRESS` and `XDG_RUNTIME_DIR`.
`secret-tool` needs the session bus, so the README example would fail when the daemon runs
it. This spec could not run `secret-tool` (the job has no Linux desktop), so the cause is
read from the code. Open question 2 asks the reviewer to confirm it.

## Goal

When this slice is done:

1. On Linux, `Resolve` of a secret with no source fails with a message that says how to give
   it one. `Resolve` of an explicit `keychain:` source fails with the R15 message from slice 1.
   Both name `env:` and `command:`. Neither runs a command.
2. On Linux, `cue validate` fails a job whose secret has no source or a `keychain:` source.
   The failure prints the same message as `Resolve`. On macOS `cue validate` is unchanged.
3. On Linux, `cue doctor` checks each secret that a job names:
   - a `command:` source runs, as today;
   - an `env:NAME` source passes when `daemon.env` holds a line for `NAME`, and fails with the
     steps to add it otherwise;
   - a `keychain:` source or no source fails with the R15 message.
   `cue doctor` never prints a secret value, and never prints the content of `daemon.env`.
4. On macOS, `cue doctor` runs the same `security` check as today. Its output is the same.
5. A `command:` source gets `DBUS_SESSION_BUS_ADDRESS` and `XDG_RUNTIME_DIR` when the daemon
   has them. A run does not get them.
6. `cue init` writes a template whose secrets comment is right for the platform.
7. The README, `docs/design.md`, and the job schema describe the Linux sources. The README
   shows a `secret-tool` example for a desktop user and the `daemon.env` route for a server.

## Not in scope

- A built-in keyring source or a default source on Linux (PRD, open question 1: decided).
- The guard's refusal of `secret-tool` and the other desktop tools, the guard's read deny on
  `daemon.env`, and the denied environment variables of a run (slice 4).
- The `daemon.env` mode check and the unit's `EnvironmentFile=`: slice 2 did them
  (`internal/cli/doctor_linux.go:32-40`).
- A check of the `unknown source` case on macOS. `Resolve` still reports it at run time.
- The README platform table (slice 5).

## Design

### 1. `internal/config`: one message for each failure, in three places

`Resolve` (`internal/config/secrets.go:69-86`) keeps its `switch`. Two small changes.

- The `keychain:` case keeps calling `keychainLookup(name, svc)`.
- The empty-`Ref` case calls a new per-platform function `defaultLookup(name string)
  (string, error)`. On darwin it returns `keychainLookup(name, "cue/"+name)`, so macOS
  behaves as today. On Linux it returns the no-source error below.

New per-platform function and an exported wrapper, both with no command run:

```go
// CheckSource returns the error that Resolve would return for s on this platform, or nil
// when the source can work. It runs nothing and reads nothing.
func CheckSource(name string, s SecretSource) error
```

- `secrets_darwin.go`: returns nil. A Keychain item cannot be checked without a command, so
  `cue validate` stays as it is on macOS and `cue doctor` keeps its `security` check.
- `secrets_linux.go`: returns the no-source error when `len(s.Command) == 0 && s.Ref == ""`,
  the `keychain:` error (already in the file) when `s.Ref` starts with `keychain:`, and nil
  otherwise.

The no-source error on Linux, in the style of the slice 1 message:

> secret NAME: has no source. Add one under `secrets:` in config.yaml: `NAME: env:NAME` with
> the value in `daemon.env`, or `NAME: { command: [secret-tool, lookup, service, cue, name,
> NAME] }`.

`Resolve` on Linux returns the output of `CheckSource` for those two cases, so the three
callers (the daemon, `cue validate`, and `cue doctor`) give one text for one failure. The
text names no macOS mechanism. The error holds the secret name and never a value, as the
comment at `secrets.go:67-68` requires.

### 2. `internal/harness`: the environment of a secret command

Add to `internal/harness/harness.go`:

```go
// SecretEnv is the environment of a secret command: CleanEnv, plus the variables that a
// desktop keyring tool needs to find the session bus.
func SecretEnv(base []string) []string
```

It returns `CleanEnv(base)` and appends `DBUS_SESSION_BUS_ADDRESS` and `XDG_RUNTIME_DIR`
from `base` when they are set. It uses no platform test: on macOS those variables are
normally not set, so nothing changes there.

Two callers change:

- `Daemon.Secret` (`internal/daemon/daemon.go:583`) passes `harness.SecretEnv(d.Env)`.
- `cmdDoctor` (`internal/cli/system.go:247`) builds `secretEnv` with `harness.SecretEnv`.

`CleanEnv` and `RunEnv` (`harness.go:100`) do not change. A run still gets neither variable.
A secret command is trusted code that the user wrote in `config.yaml`, and it runs outside
the sandbox today.

### 3. `internal/cli`: `cue doctor`

The secret loop (`system.go:268-284`) keeps one list of names. A new helper `secretNames(j)`
returns the unique names from `j.Policy.Env`, `gateEnv(j)`, and `j.Trigger.Webhook.Secret`
(`internal/job/webhook.go:16`) when a webhook is set. `cue validate` uses it too. Open
question 3 covers the webhook name.

The `switch` keeps its `command:` case. The `keychain` case moves to a per-platform function,
called for every other source:

```go
func platformSecretCheck(check checkFunc, name string, src config.SecretSource)
```

- `doctor_darwin.go`: today's code, moved. For `src.Keychain(name) != ""`, run `security
  find-generic-password -s <svc>` and call `check(err == nil, "secret", name+" in the
  keychain as "+svc)`. The text is the same as now.
- `doctor_linux.go`:
  1. If `config.CheckSource(name, src)` returns an error, call `check(false, "secret",
     err.Error())`.
  2. Else if `src.Ref` starts with `env:`, read the names in `daemon.env`. The file is
     `filepath.Join(paths.ConfigDir(), "daemon.env")`, as in `platformChecks`.
     - The name is in the file: `check(true, "secret", "NAME is set in daemon.env")`.
     - Not in the file, or no file: `check(false, "secret", "env:NAME is not in <path>. Add
       the line NAME=<value> to that file, set its mode to 0600, and run: " +
       serviceRestartHint())`.

`serviceRestartHint()` is the slice 2 function (`docs/specs/cue-7.2.md`, section 9).

`daemonEnvNames(path string) (map[string]bool, error)` in `doctor_linux.go` reads the file
line by line and keeps only the text before the first `=`. It skips blank lines and lines
that start with `#` or `;`, as systemd does for `EnvironmentFile=`. It keeps no value and
returns none. A test checks that a value never reaches the output.

### 4. `internal/cli`: `cue validate`

`cmdValidate` (`cli.go:1181`) loads the config once, after the job loop starts:
`cfg := config.Load()`. After the gate check (`cli.go:1225-1230`) and before the line
`✓ job:<n> is valid` (`:1231`), it runs:

```go
for _, s := range secretNames(j) {
    if err := config.CheckSource(s, cfg.Secrets[s]); err != nil { ... }
}
```

On an error it prints in the existing format, counts the job as bad, and goes on to the next
job (the same shape as `printGateCheck`, `internal/cli/gatecmd.go:167-177`):

```
✗ job:review-prs is invalid
    secret GH_TOKEN: has no source. Add one under `secrets:` in config.yaml: ...
```

On macOS `CheckSource` returns nil, so nothing prints and the exit code does not change.
`validate` does not run a `command:` source and does not read `daemon.env`. `cue doctor` does
that.

### 5. Text that names a platform

- `cue init` template (`internal/cli/cli.go:1334`): the comment on the `env:` line comes from
  a per-platform constant `secretsHint`.
  - darwin: today's text, `secrets, from the keychain: security add-generic-password -s
    cue/GH_TOKEN -a cue -w`.
  - Linux: `secrets: set the source in config.yaml, such as GH_TOKEN: { command: [gh, auth,
    token] }`.
  `exampleJob` takes the constant as `%[2]s`. `jobs_test.go:53` renders it with one name, so
  that test changes to pass the second argument.
- `schema/job.v1.json:48`: the description of `secret` becomes "The secret name. Its source
  is in the `secrets` entry of config.yaml." The text is neutral, so one schema serves both
  platforms.
- `internal/config/config.go:27` and `secrets.go:22-26` are comments, not output. They stay.

### 6. Docs

Each slice updates the docs when it lands (R29).

- `README.md:121`: "The value comes from the macOS keychain, an environment variable, or a
  command such as `gh auth token`".
- `README.md` "Secrets" (`:339-352`): add a short Linux part after the config example.
  - macOS: a name without an entry is `keychain:cue/<name>`. Keep `:348` and `:361` as
    comments that say "on macOS".
  - Linux: there is no default source and no keyring source. Each secret needs an entry.
  - Desktop: store the value with `secret-tool store --label="cue GH_TOKEN" service cue name
    GH_TOKEN`, and read it with `GH_TOKEN: { command: [secret-tool, lookup, service, cue,
    name, GH_TOKEN] }`. This works only in a session with an unlocked keyring.
  - Server: `OTHER: env:OTHER_TOKEN`, with the line `OTHER_TOKEN=<value>` in
    `~/.config/cue/daemon.env`, mode `0600`. Restart with `systemctl --user restart
    cue-daemon.service`. A user service does not see your shell's environment.
  - `cue validate` and `cue doctor` show each failure.
- `README.md:218` (the "On Linux" list): the daemon.env bullet points to the Secrets section.
- `README.md:565`: the limit "install, secrets, and the sandbox on Linux are not done yet"
  becomes "the sandbox on Linux is not done yet".
- `docs/design.md:738-741`: "A name without an entry is `keychain:cue/<name>` on macOS. On
  Linux it is an error, and the only sources are `env:` and `command:`."
- `docs/design.md:855-859`: add the Linux `secret` check, and make "a keychain entry exists"
  macOS only. Add one sentence: a `command:` source gets the session bus variables, and a
  run does not.

## Security

The guard and the job policy do not change. Nothing that the guard refuses today becomes
allowed. The secret handling changes in two ways, and each has a test.

- **A `command:` source gets two more variables.** `DBUS_SESSION_BUS_ADDRESS` and
  `XDG_RUNTIME_DIR` let `secret-tool` reach the keyring. The command is trusted, and it
  already runs outside the sandbox with `PATH` and `HOME`. A run must still not get the
  variables: `RunEnv` keeps using `CleanEnv`. The test `TestRunEnvDropsBusVariables` shows
  that, and slice 4 adds the same names to the denied list of the Claude Code settings.
  Slice 4 also refuses `secret-tool` in a run, so a run cannot read the keyring by itself.
  This spec adds no input to `internal/guard/attacks_test.go`; slice 4 owns those inputs
  (engineering 4.4).
- **`cue doctor` reads `daemon.env`.** It keeps only the names. It prints no value and no
  line. A test writes a marker value and checks that the output never holds it. The file's
  mode check (slice 2) is unchanged.
- **No message holds a value.** The three new messages hold the secret name, and the
  `env:` name, never the value. The existing test of `command:` output and the log (slice 2,
  `internal/daemon/secrets_test.go`) still passes.

## Tests

| File | Test | Platform |
|---|---|---|
| `internal/config/secrets_linux_test.go` | Change `TestKeychainOnLinux`: `keychain:x` returns the R15 message (holds `env:`, `command:`, `only on macOS`). Add: `SecretSource{}` returns the no-source message (holds `env:`, `command:`, the secret name, not `only on macOS`). Both run with an empty `PATH`, so a command would fail loudly. | Linux |
| `internal/config/secrets_linux_test.go` | New: `CheckSource` is nil for `env:X` and for a `command:` source, and returns the two errors above. It runs no command. | Linux |
| `internal/config/secrets_darwin_test.go` (new) | New: `CheckSource` is nil for `keychain:x`, for no source, and for `env:X`. | macOS |
| `internal/harness/harness_test.go` | New: `SecretEnv` keeps `DBUS_SESSION_BUS_ADDRESS` and `XDG_RUNTIME_DIR` when set, adds nothing when unset, and drops `GH_TOKEN`. `TestRunEnvDropsBusVariables`: `RunEnv` with both variables in `BaseEnv` returns neither. | both |
| `internal/daemon/secrets_test.go` | New case: a `command:` source that prints `$DBUS_SESSION_BUS_ADDRESS` returns the value that the daemon holds. | both |
| `internal/cli/doctor_linux_test.go` | New: `platformSecretCheck` passes for `env:X` with `X=...` in `daemon.env`; fails with the steps when the file lacks `X` or does not exist; fails with the R15 message for `keychain:x` and for no source. A marker value in the file never reaches any check text. Comments, blank lines, and `;` lines in the file are skipped. | Linux |
| `internal/cli/validate_linux_test.go` (new) | New: `cmdValidate` on a job with a secret that has no source prints `✗ job:<n> is invalid` and the message, and returns 1. With `env:X` or a `command:` source it returns 0. It names a webhook secret as well. | Linux |
| `internal/cli/system_test.go` | New: `secretNames` returns unique names from `policy.env`, the gate's `env`, and the webhook secret, in a stable order. | both |
| `internal/cli/text_linux_test.go` | Add the three secret messages to `TestLinuxTextHasNoMacWords`. The list of macOS words stays. | Linux |
| `internal/cli/text_darwin_test.go` | Check that the darwin `secretsHint` is today's text. | macOS |
| `internal/cli/jobs_test.go` | `exampleJob` renders with the second argument. | both |

Every existing test passes on both platforms. The `linux` and `test` CI jobs run all of them.

## Open questions

1. **What counts as "set" for an `env:` secret in `cue doctor` on Linux.** This spec counts
   only a line in `daemon.env`, because the service does not see the shell's environment. A
   user who runs `cue daemon` by hand in a shell that exports the variable then gets a failed
   check. Suggestion: count only `daemon.env`, because the service is the supported way to
   run the daemon on Linux, and a false pass is worse than a false failure.
2. **Does `secret-tool` need the bus variables from the daemon?** The code drops them today
   (`harness.go:85-96`), so this spec passes them to `command:` sources (Design 2). This job
   could not run a Linux desktop to confirm that `secret-tool` fails without them.
   Suggestion: accept the change. The reviewer, or the build with a fake program, confirms
   that the variables arrive. Run `secret-tool lookup` once on a desktop before the release.
3. **The webhook secret in `cue doctor` and `cue validate`.** Today `cue doctor` checks only
   `policy.env` and the gate's `env`. A webhook secret with no source fails at the first
   request with "cannot be read" (`internal/daemon/webhook.go:95`). This spec adds the
   webhook secret to both commands, on both platforms. On macOS it adds one `secret` row of
   `cue doctor` for each job with a webhook. Suggestion: yes, because R15 asks that a secret
   with no source fail at `cue validate` and `cue doctor`.
