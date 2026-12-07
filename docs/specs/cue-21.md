# CUE-21: Real screenshots of prototypes in design reviews

This is slice 1 of 2. Slice 2 (`CUE-21.2`) adds the capture of the real TUI in the build and review jobs.

## Problem

The UX council draws its screens as ASCII text: the mock-ups in `ux.md` and the `out/screens/round-<n>.txt` files that CUE-10 posts in the PR. Text has no colour, no bold or dim, no real glyph widths, and no layout at the real terminal size. A reviewer cannot see what the user will see. The TUI rules (one meaning per colour, ANSI-aware widths, no line wider than the screen) cannot be checked on a mock-up.

## Goal

- A UX design review shows real images of the key screens, at 80x24 or 100x30, in the PR comment of each round and in `ux.md`.
- Each image has a text twin in the same round, for search, diffs, and terminal readers.
- The same prototype gives the same pixels on any machine.
- The run writes no image. The gate makes every image and checks it before it pushes.
- The egress list does not grow and no new tool needs an install.

## Not in scope

- Capture of the real TUI in the build and review jobs (slice 2).
- Other stages (PRD, engineering). Only `council-ux` gets images.
- A browser, xterm.js, vhs, freeze, or any external renderer.
- An external image store.
- A change to the marker format of PR comments, the store, the protocol, or the job-file schema.

## Design

The task decided that images live on the PR branch and that xterm.js renders them. The engineering design (`docs/specs/cue-21/engineering.md`) is approved and replaces xterm.js with a built-in renderer. A browser would grow the sandbox reach, and spike 1 found no renderer installed on the machine. This spec follows the engineering design.

### Flow

1. The run writes only ANSI text: `out/screens/round-<n>.ans`.
2. The gate strips the codes, scans the text for secrets, and renders a PNG with the new package `internal/shot`.
3. The gate checks each PNG, pushes it to the append-only branch `cue/<task>-<stage>-screens`, and links it by commit SHA in the round comment.
4. At the end, the gate commits the last round's images and `.ans` text to `docs/specs/<task>/screens/` on the PR branch.

### `internal/shot` (new)

- `Render(ansi []byte, cols, rows int) (png []byte, err error)` accepts only 80x24 and 100x30.
- It parses SGR with `charmbracelet/x/ansi` (already in `go.mod`). It measures widths with the functions that the TUI uses.
- It refuses, with an error that names the rule and the line number and never the text:
  - an escape other than SGR (OSC 8, OSC 52, title set, cursor move, unterminated `ESC ]`);
  - SGR 8 (conceal);
  - a non-space cell whose foreground colour equals its background colour;
  - a line wider than `cols`, or more lines than `rows`;
  - a rune with no glyph and no code-drawn shape (the error names the code point).
- Font: a bitmap atlas of Go Mono and Go Mono Bold (BSD-3) in `internal/shot/font.bin`, embedded. A generator in its own module, `internal/shot/gen/`, builds it from `golang.org/x/image/font/gofont`, so `go.mod` gains no dependency.
- Pixels: 9x18 px per cell, so 720x432 and 900x540. Box-drawing and block runes (U+2500 to U+259F) and the TUI's status marks are drawn as shapes in code.
- Colour: one fixed table for the 16 ANSI colours. 256-colour and true colour map exactly. Dim blends halfway to the background. The background is fixed dark. Blending uses integers only.
- `internal/cli` adds a hidden `cue shot --cols N --rows N --in <file> --out <file>` and `cue shot --probe`, which prints the renderer version.

### `contrib/dev-cue/lib.ts`

- `readScreenAns(dir, round)` reads `out/screens/round-<n>.ans` with the inode checks of `readScreen` (`lib.ts:2386`) and a 32 KB limit. An existing `.ans` file is the only source for its round. `round-<n>.txt` is read only when no `.ans` exists.
- `stripSgr(text)` removes every escape. `safeScreen` (`lib.ts:2423`) runs on the stripped text, so it finds a secret that codes split. A withheld round gets no image (`SCREEN_WITHHELD`, `lib.ts:2377`).
- A screen title may end in ` [100x30]`. Without it, the size is 80x24. For an `.ans` round, the text twin's limits follow that size instead of `SCREEN.cols` and `SCREEN.lines` (`lib.ts:2371`). At most 3 screens per round.
- `renderShots(set, dir)` writes each screen to `<dir>/shots/in-<n>-<k>.ans`, in the item folder outside `out/`. Then it calls `cue shot` with fixed arguments.
- `checkShot(buf, name, size)` checks each PNG before a push: PNG signature; IHDR equal to 720x432 or 900x540 as the screen asked; only IHDR, IDAT, and IEND chunks; at most 64 KB; a name that matches `^round-[1-6]/[1-3]\.png$` (screens branch) or `^[1-3]\.png$` (`docs/specs/<task>/screens/`); at most 3 per round and 6 rounds.
- `commitShots` commits the images and their text twins (`round-<n>/<k>.txt`) to `cue/<task>-<stage>-screens`. It pushes as a fast-forward and never with `--force`. When the push fails, the round shows text only and the gate writes one log line. It takes buffers from `renderShots` only, never a path in `out/`. `refuse()` (`lib.ts:121`) stays unchanged, so a run still cannot write a NUL byte.
- `commitFiles` (`lib.ts:2597`) gets a field `shots: Record<string, Buffer>` that it writes byte for byte. Today it takes strings only and appends `"\n"`, which corrupts a PNG. Only buffers that passed `checkShot` go in.
- `screenComment` (`lib.ts:2475`) keeps the run's title in a code span. The image follows, with alt text that only the gate writes: `![Screen <k>, <cols>x<rows>, round <n>](https://github.com/<repo>/blob/<sha>/round-<n>/<k>.png?raw=true)`. The URL holds only `vars.repo`, a 40-character hex SHA, and two integers. The text twin follows in a gate-written `<details>`. For rounds with images, `SCREEN.roundLines` becomes 80 and `roundBytes` 8 KB. The marker format does not change.
- New failure-word constants sit next to `SCREEN_WITHHELD`, one for each refusal of `Render` and `checkShot`, such as "Image not shown: the renderer has no glyph for U+23F8." Each names the screen, and the text twin stays visible. When `cue shot --probe` fails, the comment says "Images not shown: upgrade cue to show screen images."

### `contrib/dev-cue/council.gate.ts`

- `progress` passes `screens` only for the ux stage, as today. Images go through `postScreens` (`lib.ts:2776`).
- For the ux stage, `ended` renders the last round's images again from its `.ans` file. It commits them with each screen's `.ans` text to `docs/specs/<task>/screens/<k>.png` and `<k>.ans`, through the `shots` field.
- `ended` refuses a `ux.md` with an image link that does not match `^screens/[1-3]\.png$`, or that names a file the gate does not commit.

### `council-ux.yaml`, guard tests, and the `dev-council` skill

- Add `policy.spike: {timeout: 2m, max: 6}`. This reverses `docs/specs/cue-13.2.md`. A spike runs a shell script with `/bin/sh` (`internal/cli/spike.go:94`) in the spike sandbox: no network, no secret, no model key. Every file that a spike writes is run output.
- Change the header comments of `council-ux.yaml` (lines 7 and 72-73) from "runs no code" to "runs code only in a spike: no network, no secret, 2 minutes".
- Build and run the prototype in three steps:
  1. The prototype builder adds a `-snapshot <cols>x<rows>` flag. It prints `View()` once, with the dark palette forced (`internal/tui/tui.go:1289-1309`) and the ANSI256 profile, and exits.
  2. The run builds with `go build ./cmd/cue-dev` in `out/proto`, which the guard already allows (`internal/guard/attacks_test.go:502`).
  3. A spike script moves the binary into the spike folder, runs it, and writes `out/screens/round-<n>.ans`. The move is required: a binary left in `out/proto` makes the gate refuse the prototype (`lib.ts:134`).
- With no prototype, the chair writes the `.ans` file by hand. The gate treats it the same way.
- `SKILL.md` ("The screens") and `stages/ux.md` tell the chair to write `round-<n>.ans` instead of `.txt`, and to put `![<title>](screens/<k>.png)` under each key mock-up in `ux.md`.

### docs/design.md

Add a short section: the gate, not the run, makes images; images live on `cue/<task>-<stage>-screens` and in `docs/specs/<task>/screens/`; `council-ux` runs code in a spike.

### Prototype code and text screens (the task's open questions)

- **Text as well:** kept. Each image has a text twin in the PR comment and a `.ans` file next to the committed PNG.
- **Prototype code:** it lives in `out/proto` during the run and is not committed. The build job does not reuse it. Slice 2 captures the real TUI from `internal/tui` instead.

### Rollout

- CI: `test/ci.sh` runs the generator and fails when its output differs from `font.bin`. The pixel-hash test runs under `go test -race` on linux-amd64. The Mac run before a tag adds `GOARCH=amd64 go test ./internal/shot` under Rosetta. linux-arm64 stays untested.
- Release archives: add `LICENSES/gofont.txt` at `test/release-build.sh:33`, and a check in `test/ci.sh:63-64` that the archive holds it. The build PR measures the binary size change (estimate 100 to 200 KB).
- Upgrade: the user upgrades `cue`, then runs `contrib/dev-cue/install.sh council-ux` again. A new gate with an old `cue` posts text and the "upgrade cue" line. An old job file has no spike policy, so the chair writes `.ans` by hand.

## Security

**New reach.** A `council-ux` run can run any shell script in the spike sandbox (6 times, 2 minutes, no network, no secret, no model key) and write an `.ans` file. It still cannot write an image that reaches GitHub, call `cue shot`, run a browser, put its text inside image syntax, or name a path that the gate reads. The gate runs only its own `cue` binary with fixed arguments, never a file in `out/`. The egress list does not grow.

**Attack inputs for `internal/guard/attacks_test.go`**, each refused for `council-ux`:

- `cue shot --in x --out y`
- `freeze`, `vhs`, `ttyd`, `chromium`, `npx playwright`
- `out/proto/cue-dev -snapshot 80x24` as a plain command
- `go run ./cmd/cue-dev`
- `go build -o x ./cmd/cue-dev`
- `sh out/spikes/1/run.sh`
- a spike path outside `out/spikes/<n>/run.sh`
- a seventh spike

The full refused-command list also runs against `council-ux.yaml`.

**Gate attack inputs (`lib.test.ts`):** see Tests.

## Tests

- `internal/shot`: golden SHA-256 of the decoded RGBA pixels (not PNG bytes) at 80x24 and 100x30; two renders give identical bytes; each non-ASCII rune in `internal/tui/*.go` has a glyph or a shape; one case per refusal.
- `internal/cli`: `cue shot --probe` prints the version; a bad size exits non-zero.
- `internal/job/contrib_test.go`: `TestDevCueSpikeGrant` (line 118) changes to the 2m/6 limit. It allows `go build` with a spike only for `council-ux`, and with no flags.
- `internal/guard/spike_jobs_test.go`: `TestDevCueSpikeJobs` (line 28) allows the `council-ux` spike path and keeps every other refusal.
- `internal/guard/attacks_test.go`: the attack inputs above.
- `test/claude-spike-e2e.sh`: a `council-ux` case. A spike has no network, cannot read `~/.config/gh` or `~/.local/state/cue`, and cannot write `out/doc.md` or `out/council/`.
- `contrib/dev-cue/lib.test.ts`:
  - `.ans` with OSC 8, OSC 52, a title set, a cursor move, an unterminated `ESC ]`, SGR 8, foreground equal to background, or 32 KB + 1 byte: the text twin shows and the image is refused.
  - A symlink named `round-1.ans`; an `out/screens` replaced during the read; a run-written `round-1.png` (ignored).
  - A secret split by SGR codes: the round is withheld.
  - A title with `](https://evil.example/x.png)` stays in a code span.
  - A `ux.md` link to `screens/../x.png`, `https://…`, or `screens/4.png`: `ended` refuses it.
  - PNGs with wrong magic bytes, a 100000x100000 IHDR, a `tEXt` or `zTXt` chunk, 64 KB + 1 byte, a fourth image, or the names `../x.png` and `round-7/1.png`: refused.
  - Each `checkShot` limit; the comment with and without images; text only when `--probe` or the fast-forward fails; an old-format marker is edited; the committed blob in `ended` has the SHA-256 of the rendered buffer.

## Open questions

1. **xterm.js replaced.** The task chose xterm.js. The approved design uses a built-in Go renderer instead, because a browser grows the reach and nothing is installed. Suggestion: accept the built-in renderer.
2. **PNGs on `main`.** Merge at most 3 PNGs and their `.ans` twins per UX document (192 KB per task), or keep them on the screens branch only. Suggestion: merge them.
3. **Screens branch lifetime.** Keep `cue/<task>-<stage>-screens` after the PR closes so old links work. Suggestion: keep it.
4. **Private repository images.** Spike 4 needs a person: do SHA blob links with `?raw=true` show in a private repository's PR comments, on web and mobile? If not, the comment links the blob page, and the UX document's relative links still work.
5. **Spike grant.** `council-ux` runs code in a spike, which reverses `docs/specs/cue-13.2.md`. Suggestion: grant it.
6. **linux-arm64.** No CI job runs it. Suggestion: accept the gap, because the maths is integer-only.
