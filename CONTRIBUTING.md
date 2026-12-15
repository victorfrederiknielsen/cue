# Contributing to cue

Thank you for your interest in cue. Issues and pull requests are welcome.

- Read [`AGENTS.md`](AGENTS.md) first. It has the layout of the code, the build and test
  commands, and the rules for a change. It is written for coding agents and for people.
- [`docs/design.md`](docs/design.md) has the full design: the item states, the guard, the
  shim, recovery, and the alternatives that were rejected. Change it when your change
  alters the design.
- Open an issue before a large change, so that we can agree on the approach first.

## Build and test

You need Go 1.26 and Node 22.18 or later.

```sh
go build -o bin/cue ./cmd/cue
test/ci.sh           # what CI runs: gofmt, vet on both platforms, go test -race, release scripts, QUICK e2e
QUICK=1 test/e2e.sh  # daemon, gate, shim, journal, crash recovery; no model calls
```

These tests run real Claude Code with Haiku, and cost a few cents each:

```sh
test/claude-e2e.sh            # the guard
test/claude-items-e2e.sh      # item folders of a TypeScript gate
test/claude-settings-e2e.sh   # project settings in a run's cwd
```

Do not test against your own daemon or jobs. The test scripts start a sample daemon with
its own `CUE_HOME` and `CUE_CONFIG` under `/tmp`.

## Work on the TUI

```sh
go run ./cmd/cue-dev   # the TUI from source; rebuilds and restarts on every save
test/demo.sh           # the TUI on a sample daemon in /tmp/cue-demo, with work in every state
test/demo.sh stop      # stop the sample daemon
```

`cue-dev` runs against the installed daemon. A change to the daemon, the shim, or the guard
reaches the installed daemon only through `bin/cue daemon install`.

The TUI keeps these rules:

- It opens on the inbox when something needs you.
- The key bar shows only the keys that act on the selected row. A key means the same thing
  on every screen.
- The detail of the selected row is in a block at the bottom, above the keys.
- Each colour and each glyph has one meaning everywhere.
- Columns fit their content. A column that does not fit drops out whole. No line is wider
  than the screen.

TUI changes extend `internal/tui/view_test.go`.

## Rules for a change

- Every change comes with tests.
- The guard denies by default. A rule that allows more needs a test in
  `internal/guard/attacks_test.go` that shows what it still refuses.
- Platform code goes in `_darwin.go` and `_linux.go` files with the same functions.
- Scripts that CI runs use `#!/bin/bash` and bash 3.2 syntax, the bash of macOS.
- Write prose in plain language: short sentences, active voice, one term for one concept.
  Code comments say what the code does. The reasons for a change go in the commit message.

## Security

If you find a way for a run to get around the guard or the sandbox, please do not open a
public issue. Report it privately through GitHub's
[security advisories](https://github.com/victorfrederiknielsen/cue/security/advisories/new).
