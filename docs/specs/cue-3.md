# CUE-3: Show why a gate hook failed

## Problem

When a `prepare` or `ended` hook fails, cue keeps only the last line of the hook's stderr
as the reason. `runHook` adds `lastLine(stderr)` to the error
(`internal/daemon/hooks.go:149`, helper at `internal/daemon/hooks.go:186`). That text goes to
the item's `hook_error` (`internal/store/hooks.go:81`, `internal/store/hooks.go:110`), the
inbox row for a failed `ended` (`internal/daemon/actions.go:503`), and the TUI
(`internal/tui/view.go:541`).

A kit gate that throws a plain `Error` prints the whole stack: `serve` writes `e.stack` for
any error that is not a `GateError` or a `ShError` (`internal/gate/kit/gate.ts`, the same
code as `contrib/dev-cue/.cue/gate.ts:388`). The stack's last line is a frame, such as
`at async file:///…/.cue/run.ts:10:1`. The message is on the first line. So the reason that
cue shows names a stack frame, not the failure.

This happened on the first real build of CUE-2. `contrib/dev-cue/build.gate.ts:64` threw
`refused: contrib/dev-listen/.cue/gate.ts is not a regular file`. cue showed only the stack
frame, and a person had to replay the hook by hand to find the reason.

The gate log keeps more: `runHook` appends the stderr tail to the gate log row
(`internal/daemon/hooks.go:84`), and `gate.Hook` keeps the last 20 lines
(`internal/gate/v2.go:397`). But no command shows that row in full for one item.
`cue show job:<name>` cuts each gate log row to 100 characters
(`internal/cli/cli.go:609`). `cue logs item:<id>` reads a run folder named after the item
ID (`internal/cli/cli.go:922`-`926`), so it prints nothing.

## Goal

- When a kit gate's hook throws, the item's `hook_error`, the inbox row, the TUI, and the
  gate log line in `cue show job:<name>` hold the thrown error's message. For the CUE-2 case,
  they hold `refused: contrib/dev-listen/.cue/gate.ts is not a regular file`.
- When a gate that is not a kit gate fails, cue shows its last non-empty stderr line, as
  today.
- `cue logs item:<id>` prints every gate log row of the item's hooks, newest last, with the
  full error and the stderr tail.
- The stored stderr is at most 200 lines and at most 16 KiB for each hook.
- No stored or shown text holds the value of a `gate.env` secret.

## Not in scope

- The `check` hook's error text. It already stores the error with the stderr tail
  (`internal/daemon/runs.go:144`). This spec changes only how the reason line of a failed
  `prepare` or `ended` is chosen.
- Protocol 1 gates and `gate.Run` (`internal/gate/gate.go`).
- The reasons of failed runs (`internal/harness/harness.go:177`), which also use a
  `lastLine` helper.
- Redaction of a secret in a changed form, such as base64 or JSON-escaped. cue redacts only
  the literal value today (`internal/gate/v2.go:489`), and this spec keeps that.
- A new database column. The gate log (`gate_checks`) already stores what `cue logs` needs.

## Design

### 1. The kit writes the message on the last line

In `serve` (`internal/gate/kit/gate.ts`), for an error that is not a `GateError` or a
`ShError`, write the stack as today and then one more line with the message:

```ts
const stack = (e as Error)?.stack;
const text = e instanceof Error ? `${e.name}: ${e.message}` : String(e);
const msg = e instanceof GateError || e instanceof ShError ? e.message
  : stack ? `${stack}\n${oneLine(text)}` : oneLine(text);
```

`oneLine` replaces each run of newlines and spaces with one space. A thrown message with
newlines then still fits on the last line. `GateError` and `ShError` keep their output: it is
the message only.

The last line is the reason, for kit gates and for other gates. The Go side then needs no
marker and no parser for stack traces. Python, for example, already prints the exception on
the last line of a traceback.

Make the same change in `contrib/dev-cue/.cue/gate.ts`, the kit copy that the dev-cue gates
use. Bump `kit.Version` (`internal/gate/kit/kit.go`) if the project bumps it for each kit
change (see Open questions).

### 2. Go keeps the last line, and finds it in a safe way

Keep `lastLine` in `internal/daemon/hooks.go:186`, with two changes:

- Skip empty lines from the end, so that trailing blank lines do not give an empty reason.
  (Today `strings.TrimSpace` drops only the trailing ones of the whole text.)
- Cut the line to 300 bytes on a UTF-8 rune boundary. `hook_error` goes into one inbox line
  and one TUI line.

### 3. Keep a longer stderr tail, within a limit

In `gate.Hook` (`internal/gate/v2.go:397`), keep the last 200 lines instead of 20, and at
most 16 KiB. The order is:

1. Read at most 64 KiB of stderr, as today (`internal/gate/v2.go:394`).
2. Redact the secrets in the whole captured text.
3. Take the last 200 lines.
4. If the result is larger than 16 KiB, drop whole lines from the start until it fits, and
   start the text with the line `[… cut]`.
5. Clean the text with `store.Clean`, as `tail` does today (`internal/gate/gate.go:196`).

Redaction comes before every cut, so that a cut cannot split a secret into a piece that the
redaction does not match. Add a helper `hookTail(s string, secrets map[string]string) string`
in `internal/gate/v2.go` for these steps. Do not change `tail`, which `gate.Run` also uses.

The 64 KiB reader can still cut the stream inside a secret at its end. Step 2 then sees only
a prefix of the value. To cover that, `hookTail` also drops the last line when the reader
reached its limit (`limited.over` on the stderr writer). Today the code does not read that
flag for stderr.

### 4. `cue logs item:<id>`

Add `Store.ItemChecks(item string, limit int) ([]GateCheck, error)` in
`internal/store/store.go`, next to `Checks` (`internal/store/store.go:405`). It selects the
`gate_checks` rows `WHERE item=?`, newest first, limit 50.

Add the route `GET /items/{id}/checks` in `internal/daemon/api.go`, next to
`GET /jobs/{job}/checks` (`internal/daemon/api.go:418`). It returns the rows oldest first.

In `cmdLogs` (`internal/cli/cli.go:917`), handle the kind `item` before the run case. For
each row, print:

```
== 14:02:11 ended failed
gate ended exited: exit status 1: refused: contrib/dev-listen/.cue/gate.ts is not a regular file
Error: refused: contrib/dev-listen/.cue/gate.ts is not a regular file
    at listFiles (file:///…/build.gate.ts:64:18)
    …
```

The first line is the time, the hook, and the result. Then print the full `Error` text, or
the `Summary` when `Error` is empty. Do not cut it with `short`. With `--json`, print the
rows as JSON, as other commands do through `o.print`.

When the item has no rows, print `no hook output for item:<id>`.

### 5. Show the stored error where people look

- The inbox row for a failed `ended` (`internal/daemon/actions.go:504`) ends with
  `cue logs item:<id> shows the output`.
- The TUI line for a failed hook (`internal/tui/view.go:541`-`550`) does the same.
- `cue show job:<name>` keeps its 100-character gate log lines. Its first characters are now
  the reason, because `short` joins the lines and the reason comes first.

### docs/design.md

- In "Protocol 2 gates", **Hooks**: add that cue stores the last line of the hook's stderr as
  the reason, and that a kit gate writes the thrown error's message on that line.
- In **Secrets** (`docs/design.md:380`): say that cue keeps at most 200 lines and 16 KiB of
  a hook's stderr, redacts the secrets before it cuts the text, and that
  `cue logs item:<id>` shows it.

## Security

The guard and the policy do not change. The change touches how cue stores text that may
hold a secret from `gate.env`. After the change, cue stores more of a hook's stderr
(200 lines instead of 20), and a new command and route show it. The same redaction applies.

What must still be true: no `gate_checks.error`, `items.hook_error`, inbox row, or
`cue logs item:<id>` output holds the value of a `gate.env` secret of 4 or more characters.

Add these cases to `TestHookSendsTheEnvelopeAndRedactsSecrets`
(`internal/gate/v2_test.go:91`), or to a new `TestHookTailRedactsBeforeItCuts` there. Each
case has a fake gate that writes to stderr and exits 1:

1. The secret on line 1 of 250 lines. The line drops out by the 200-line cut; the secret
   must not appear anywhere.
2. The secret on the last line, which is the reason. `hook_error` shows `[secret]`.
3. A secret across the 16 KiB byte cut: the cut point falls inside the value. No prefix of
   the value of 4 or more characters may appear in the result.
4. More than 64 KiB of stderr, with the secret starting 3 bytes before the 64 KiB limit.
   The partial value must not appear.
5. The secret inside a thrown message with newlines. The kit's `oneLine` joins the lines,
   and the value must still be redacted.
6. Two secrets, one a prefix of the other (`abcd` and `abcdef`). Neither value may appear.

`internal/guard/attacks_test.go` covers the guard. This change does not touch the guard, so
it needs no new case there. Add one there anyway if the reviewer wants each secret rule
listed in one place (see Open questions).

The new route `GET /items/{id}/checks` is on the control socket, as `GET /items/{id}` is.
It shows only text that cue already stores and that `cue show job:<name>` already shows in
part.

## Tests

- `internal/gate/kit/testdata/kit.test.ts`: a gate whose hook throws `new Error("refused: x")`
  makes `serve` write stderr whose last line is `Error: refused: x`. A message with a newline
  ends up on one line. A `GateError` still writes only its message.
- `internal/gate/v2_test.go`: the six cases in Security. One more case checks the
  200-line limit, the 16 KiB limit, and the `[… cut]` line.
- `internal/daemon/hooks_test.go`: next to `TestEndedFailuresGoToTheInboxAndCleanGivesUp`
  (`internal/daemon/hooks_test.go:162`), add `TestAFailedHookStoresTheLastLineAsTheReason`. A
  fake gate prints a stack-like stderr whose last line is the reason, followed by blank
  lines. `hook_error` and the inbox row hold the reason; the gate log row holds the whole
  tail.
- `internal/store/store_test.go` (or the file that tests `Checks`): `ItemChecks` returns only
  the item's rows, newest first, within the limit.
- `internal/cli`: `cue logs item:<id>` prints each row's full error, and prints
  `no hook output for item:<id>` when there are none.
- `internal/gate/node_test.go` `TestAKitGateRunsOnNode`: add a failing hook, and check that
  the error that `gate.Hook` returns with the tail ends with the thrown message.

## Open questions

1. **Last line or a marker?** This spec has the kit add the message as the last line, so
   the Go side keeps `lastLine`. The other choice is a marker line, such as
   `cue-error: <message>`, that Go looks for first. A marker is exact, but it adds a rule
   to the protocol that other gates must learn. Which do you want?
2. **The kit copies.** The kit is in `internal/gate/kit/gate.ts`. Copies are in
   `contrib/dev-cue/.cue/gate.ts`, `council/gates/kit/gate.ts`, and
   `council/gates/authored/round-1/sam/fix/.cue/gate.ts`. This spec changes the first two.
   Should the build also change the `council/` copies, or leave them as records?
3. **`kit.Version`.** Does a change to `serve`'s stderr output need a new kit version?
4. **Limits.** Are 200 lines, 16 KiB of stored stderr, and 300 bytes for the reason the
   right limits? `gate_checks` rows stay as long as the gate log does; at 16 KiB a row, a
   job with many failing hooks grows the database faster than today.
5. **The attacks test.** Should `internal/guard/attacks_test.go` get a case for secret
   redaction in hook output, even though the guard does not change?
