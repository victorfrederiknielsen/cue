# CUE-21 engineering design: real screenshots of prototypes in design reviews

## Summary

Three facts about today's code come first:

- **No run file can be a PNG.** `refuse()` refuses every file that has a NUL byte (`contrib/dev-cue/lib.ts:134`), and `commitRunTree` (`lib.ts:149`) is the only path from a run to a branch. This design keeps that rule.
- **The document commit cannot carry binary files.** `commitFiles` (`lib.ts:2597`) takes strings and adds a `"\n"` to text that has none (`lib.ts:2613-2615`). A PNG through it is corrupt.
- **A spike cannot build Go code that has dependencies.** `cue exec --spike` sets `HOME` to the spike folder (`internal/cli/spike.go:96`). Go then finds no module cache, and a cold build cache filled the 100 MB folder limit in spike 3.

The design: the run writes only ANSI text, `out/screens/round-<n>.ans`. The gate strips the codes, scans the text for secrets, and only then renders a PNG with a new pure-Go package, `internal/shot`, inside the `cue` binary. The gate pushes the images to an append-only branch and links them by commit SHA; the UX document gets the last round's images. council-ux gets `policy.spike` so that a spike can run the prototype, which reverses `docs/specs/cue-13.2.md`. No browser, no new install, and no new Go dependency.

## Design

### `internal/shot` (new) and `internal/cli`

- **Entry point.** `Render(ansi []byte, cols, rows int) (png []byte, err error)` accepts only 80x24 and 100x30.
- **Parsing.** It parses SGR with `charmbracelet/x/ansi` (`go.mod:11`, already required). It measures cell widths with the width functions that the TUI uses, so the image wraps where the TUI wraps.
- **Refusals.** Each refusal returns an error that names the rule and the line number, never the text. `Render` refuses:
  - an escape other than SGR: OSC 8, OSC 52, a title set, a cursor move, or an unterminated `ESC ]`;
  - SGR 8 (conceal);
  - a non-space cell whose foreground colour equals its background colour;
  - a line wider than `cols`, or more lines than `rows`;
  - a rune that has no glyph and no code-drawn shape. The error names the code point.

  The last three rules make sure that the image and its text twin show the same text.
- **Font.** A bitmap atlas of Go Mono and Go Mono Bold (BSD-3), committed as `internal/shot/font.bin` and embedded. A generator in its own module, `internal/shot/gen/`, makes it from `golang.org/x/image/font/gofont`, so cue's `go.mod` gains no dependency. CI checks that the generator's output equals `font.bin`.
- **Pixels.** Each cell is 9x18 px, so 80x24 is 720x432 and 100x30 is 900x540. Box-drawing and block-element runes (U+2500 to U+259F) and the TUI's own status marks are drawn as shapes in code, so borders join and no mark is missing.
- **Colour.** One fixed table maps the 16 ANSI colours. 256-colour and true colour map exactly. Dim blends the foreground halfway to the background. The background is fixed dark. All blending uses integers, so arm64's fused multiply-add cannot change a pixel.
- **CLI.** `internal/cli` adds a hidden `cue shot --cols N --rows N --in <file> --out <file>` and `cue shot --probe`, which prints the renderer version.

### `contrib/dev-cue/lib.ts`

- **Reading.** `readScreenAns(dir, round)` reads `out/screens/round-<n>.ans` with the inode checks of `readScreen` (`lib.ts:2386`) and a 32 KB limit. When the `.ans` file exists, it is the only source of the round. `round-<n>.txt` is read only when no `.ans` exists, so old runs and other stages keep working.
- **Text twin.** `stripSgr(text)` removes every escape. `safeScreen` (`lib.ts:2423`) runs on the stripped text, so it finds a secret that codes split (`AK\e[0mIA…`). A withheld round gets no image (`SCREEN_WITHHELD`, `lib.ts:2377`).
- **Screen sizes.** A title may end in ` [100x30]`; without it, the size is 80x24. For an `.ans` round, the text twin's limits follow that size, 80x24 or 100x30, instead of `SCREEN.cols` and `SCREEN.lines` (`lib.ts:2438-2442`). At most 3 screens per round (`SCREEN.screens`).
- **Rendering.** `renderShots(set, dir)` writes each screen's ANSI text to `<dir>/shots/in-<n>-<k>.ans`. That folder is in the item folder, outside `out/`, so the run cannot write there. Then the gate calls `cue shot` with fixed arguments through `sh`.
- **Image checks.** `checkShot(buf, name, size)` checks each PNG before a push, even though the gate made it: the PNG signature; IHDR equal to 720x432 or 900x540, as the screen asked; only IHDR, IDAT, and IEND chunks; at most 64 KB; a name that matches `^round-[1-6]/[1-3]\.png$` (screens branch) or `^[1-3]\.png$` (`docs/specs/<task>/screens/`); at most 3 per round and 6 rounds.
- **Pushing.** `commitShots` commits the images and their text twins (`round-<n>/<k>.txt`) to `cue/<task>-<stage>-screens`. It pushes as a fast-forward from the remote head, never with `--force`. When the push fails, the round shows text only and the gate writes one log line. `commitShots` takes buffers from `renderShots` only, never a path in `out/`, and `refuse()` stays unchanged.
- **Comment.** `screenComment` (`lib.ts:2475`) keeps the run's title in a code span, as today (`lib.ts:2458`). The image follows, with alt text that only the gate writes: `![Screen <k>, <cols>x<rows>, round <n>](https://github.com/<repo>/blob/<sha>/round-<n>/<k>.png?raw=true)`. The URL holds only `vars.repo`, a 40-character hex SHA, and two integers. The text twin follows, folded in a gate-written `<details>`. For rounds with images, `SCREEN.roundLines` becomes 80 and `roundBytes` 8 KB. The marker format (`lib.ts:2191-2194`) does not change, and images use no extra edit.
- **Failure words.** New constants next to `SCREEN_WITHHELD`, one for each refusal of `Render` and `checkShot`, such as "Image not shown: the renderer has no glyph for U+23F8." Each names the screen, and the text twin stays visible. When `cue shot --probe` fails: "Images not shown: upgrade cue to show screen images."
- **Binary commit.** `commitFiles` gets a separate field, `shots: Record<string, Buffer>`, that it writes byte for byte. Only buffers from `renderShots` that passed `checkShot` go into it.

### `contrib/dev-cue/council.gate.ts`

- **During the run.** `progress` (`council.gate.ts:222`) passes `screens` only for the ux stage, as today. The images go through `postScreens` (`lib.ts:2776`).
- **At the end.** For the ux stage, `ended` (`council.gate.ts:226`) renders the last round's images again from its `.ans` file. It commits them, with each screen's `.ans` text, to `docs/specs/<task>/screens/<k>.png` and `<k>.ans`, through the `shots` field.
- **Document links.** `ended` refuses a `ux.md` with an image link that does not match `^screens/[1-3]\.png$`, or that names a file the gate does not commit.

### `contrib/dev-cue/council-ux.yaml`, the guard tests, and the `dev-council` skill

- **The new reach.** Add `policy.spike: {timeout: 2m, max: 6}`, one spike for each round. This reverses `docs/specs/cue-13.2.md`. A spike runs any shell script with `/bin/sh` (`internal/cli/spike.go:94`), not only the prototype, in the spike sandbox. The reason: a real screenshot needs the prototype to run, and the spike is the narrowest existing grant that does that. Every file that a spike writes is run output.
- **Tests that change.**
  - `TestDevCueSpikeGrant` (`internal/job/contrib_test.go:118-150`) changes to the 2m/6 limit. It allows `go build` with a spike only for council-ux, and with no flags.
  - `TestDevCueSpikeJobs` (`internal/guard/spike_jobs_test.go:28-77`) changes to allow the council-ux spike path. It keeps every other refusal.
- **Header comments.** `council-ux.yaml:7` and `council-ux.yaml:72-73` change from "runs no code" to "runs code only in a spike: no network, no secret, 2 minutes".
- **Building and running the prototype.**
  1. The builder adds a `-snapshot <cols>x<rows>` flag. It prints `View()` once, with the dark palette forced (`internal/tui/tui.go:1289-1309`) and the ANSI256 profile, and exits.
  2. The run builds with `go build ./cmd/cue-dev` in `out/proto`, which the guard allows (`internal/guard/attacks_test.go:502`). The binary is at `out/proto/cue-dev`.
  3. A spike script moves the binary into the spike folder, runs it, and writes `out/screens/round-<n>.ans`. The move is required: a binary left in `out/proto` makes the gate refuse the prototype (`lib.ts:134`).
- **Hand-written screens.** With no prototype, the chair writes the `.ans` file by hand. The gate treats it the same way.
- **Skill text.** `SKILL.md` "The screens" and `stages/ux.md` say to write and empty `round-<n>.ans` as `.txt` today, and to put `![<title>](screens/<k>.png)` under each key mock-up in `ux.md`.

### Slice 2: `internal/tui`, the build job, and the review job

- **Snapshot.** Move the fixture of `goldenModel` (`internal/tui/jobrows_test.go:758-785`) to a non-test `internal/tui/snapshot.go`. Export `Snapshot(w, h int) string`. It renders `View()` of the unexported `model` (`tui.go:205`) with the dark palette and ANSI256. It restores both package settings before it returns. Its output equals today's goldens.
- **Build run.** When `docs/specs/<task>/ux.md` has images, the build run runs `TestShots`. The test writes the real TUI's `.ans` for each key screen to `CUE_SHOTS` (`<dir>/out/shots`).
- **Build gate.** The gate renders the approved `docs/specs/<task>/screens/<k>.ans` and the real `.ans` with the same `cue` binary, so a `cue` upgrade between stages shows no false difference. It posts one comment with the two images side by side, each with its text twin, and pushes them to `cue/<task>-build-screens`.
- **Review job.** The review job reads that comment. It runs no renderer.

## Data and state

- **New:** the run file `out/screens/round-<n>.ans` (32 KB at most); the gate folder `<dir>/shots/`; the append-only branch `cue/<task>-<stage>-screens`, which the gate keeps after the PR closes; and at most 3 pairs of `docs/specs/<task>/screens/<k>.png` and `<k>.ans` per UX document.
- **Unchanged:** `.txt` screen files, the store, the protocol, the job-file schema, and the marker format. An open UX PR from the last release keeps its text comments, and the new gate edits them.

## Security

**New reach.** A council-ux run can run any shell script in the spike sandbox (6 times, 2 minutes, no network, no secret, no model key) and write an `.ans` file. It still cannot write an image that reaches GitHub, call `cue shot`, run a browser, put its text inside image syntax, or name a path that the gate reads. The gate runs only its own `cue` binary with fixed arguments, never a file in `out/`. The egress list does not grow.

**`internal/guard/attacks_test.go`**, each refused for council-ux: `cue shot --in x --out y`; `freeze`, `vhs`, `ttyd`, `chromium`, `npx playwright`; `out/proto/cue-dev -snapshot 80x24` as a plain command; `go run ./cmd/cue-dev`; `go build -o x ./cmd/cue-dev`; `sh out/spikes/1/run.sh`; a spike path outside `out/spikes/<n>/run.sh`; a seventh spike. The full refused-command list also runs against `council-ux.yaml`.

**`test/claude-spike-e2e.sh`** gets a council-ux case: a spike has no network, cannot read `~/.config/gh` or `~/.local/state/cue`, and cannot write `out/doc.md` or `out/council/`.

**`lib.test.ts`** (the gate):

- `.ans` with OSC 8, OSC 52, a title set, a cursor move, an unterminated `ESC ]`, SGR 8, foreground equal to background, or 32 KB + 1 byte: the text twin shows, the image is refused.
- A symlink named `round-1.ans`; an `out/screens` replaced during the read; a run-written `round-1.png` (ignored).
- A secret split by SGR codes: the round is withheld.
- A title with `](https://evil.example/x.png)`: it stays in a code span.
- A `ux.md` link to `screens/../x.png`, `https://…`, or `screens/4.png`: `ended` refuses it.
- PNGs with wrong magic bytes, a 100000x100000 IHDR, a `tEXt` or `zTXt` chunk, 64 KB + 1 byte, a fourth image, or the names `../x.png` and `round-7/1.png`: refused.

## Tests

Besides the attack inputs above:

- **`internal/shot`:** a golden SHA-256 of the decoded RGBA pixels (not the PNG bytes, so a Go compression change does not fail CI) at 80x24 and 100x30; two renders give identical bytes; each non-ASCII rune in `internal/tui/*.go` has a glyph or a shape; one case per refusal.
- **`internal/cli`:** `cue shot --probe` prints the version; a bad size exits non-zero.
- **`internal/guard` and `internal/job`:** the changed `TestDevCueSpikeGrant` and `TestDevCueSpikeJobs`.
- **`contrib/dev-cue`:** each `checkShot` limit; the comment with and without images; text only when `--probe` fails or the fast-forward fails; an old-format marker is edited; the committed blob in `ended` has the SHA-256 of the rendered buffer.
- **`internal/tui`** (slice 2): `Snapshot` equals today's goldens.

## Rollout

- **CI.** `go test -race` (`test/ci.sh:25`) runs the pixel-hash test on linux-amd64 (`ci.yml:43`). The Mac run before a tag (`release.yml:5-7`) runs it on darwin-arm64, and adds `GOARCH=amd64 go test ./internal/shot` under Rosetta. linux-arm64 stays untested. `go vet ./...` skips the generator's own module, so `test/ci.sh` runs the generator and fails when its output differs from `font.bin`.
- **Release archives.** Add `LICENSES/gofont.txt` at `test/release-build.sh:33`. Add a check in `test/ci.sh:63-64` that the extracted archive holds it. The atlas adds an estimated 100 to 200 KB to the binary; the build PR measures it.
- **Upgrade.** The user upgrades `cue`, then runs `contrib/dev-cue/install.sh council-ux` again. A new gate with an old `cue` posts text and the "upgrade cue" line. An old job file has no spike policy, so the chair writes `.ans` by hand. Nothing breaks.
- **Release notes.** Upgrade `cue`, then run `install.sh` again. Give the binary size change and the font licence. Text screens remain. council-ux now runs code in a spike.
- **`docs/specs/**`.** CI ignores it (`ci.yml:23`), so `checkShot` and the `ended` link check are the only checks of committed images.

## Alternatives

- **vhs:** ttyd, ffmpeg, and Chromium, so a browser in the sandbox and three installs.
- **xterm.js in a headless browser:** closest to a real terminal, but it grows the reach and the egress.
- **freeze** (security, round 1): a separate install that the release does not ship. Security accepted the built-in renderer in round 2.
- **A vector font from `golang.org/x/image`:** a new dependency, and float math can differ between CPUs.
- **The run writes the PNGs:** `refuse()` refuses them, and the gate would parse model-written images.
- **Images on the prototype branch** (UX designer, round 1): `commitRunTree` force-pushes it at the end (`council.gate.ts:270`) and drops the round commits.
- **Images on the stage branch during the run:** an image commit there races `ended`.
- **A `.txt` and an `.ans` file that the gate compares** (go-engineer, round 1): one source makes a mismatch impossible.
- **An external image store:** it adds egress and a secret.

## Slices

1. **Renderer, gate checks, and council-ux output:** every part of the Design except slice 2, with its tests. The PR may split after `internal/shot`, which is testable alone.
2. **Build and review capture:** the "Slice 2" part of the Design.

## Spikes

### Spike 1: which renderers does a cue user's machine have?

**Question.** vhs, freeze, and a headless browser each need tools. Which ones exist on a macOS machine that runs cue? The chair's reason: install cost decides between an external tool and a built-in renderer.

**Status.** Answered, for one machine.

**Script.**

```sh
#!/bin/sh
for t in vhs freeze ttyd ffmpeg chromium google-chrome node npx go; do
  p=$(command -v "$t" 2>/dev/null)
  if [ -n "$p" ]; then echo "found: $t"; else echo "missing: $t"; fi
done
echo "go version: $(go version 2>/dev/null)"
cache=$(go env GOMODCACHE 2>/dev/null)
if [ -d "$cache/golang.org/x" ]; then
  echo "x modules in cache:"
  ls "$cache/golang.org/x" | grep -E '^image@' || echo "  no golang.org/x/image"
else
  echo "no golang.org/x in module cache"
fi
ls /Applications 2>/dev/null | grep -i -E 'chrome|chromium' || echo "no Chrome app in /Applications"
```

**Command.** `out/spikes/1/run.sh`

**Output.**

```
missing: vhs
missing: freeze
missing: ttyd
found: ffmpeg
missing: chromium
missing: google-chrome
found: node
found: npx
found: go
go version: go version go1.22.1 darwin/arm64
no golang.org/x in module cache
Google Chrome.app
```

**Answer.** Every external renderer is a new install, and `golang.org/x/image` is not in the module cache (the run has `GOPROXY=off`). Decision: build the renderer into `cue`, with a committed atlas.

### Spike 2: does a stdlib-only Go renderer give identical PNG bytes?

**Question.** Can the standard library alone turn a grid of coloured cells into a PNG, and do two renders give the same bytes? The chair's reason: the reproducibility angle depends on it.

**Status.** Answered, on darwin/arm64.

**Script.** `run.sh` runs a 90-line `main.go`, in the item folder at `out/spikes/2/main.go`. The program draws 80x24 cells with a stand-in 5x7 bitmap glyph and integer colours. It encodes them twice with `png.Encoder{CompressionLevel: png.BestCompression}` and compares the SHA-256 values.

```sh
#!/bin/sh
cd "$(dirname "$0")" || exit 1
GOTOOLCHAIN=local GOFLAGS=-mod=mod GOPROXY=off go run . ./out.png
```

**Command.** `out/spikes/2/run.sh`

**Output.**

```
size 80x24 -> 640x384 px, png bytes 3155
run1 sha256 c1e28df16ccddffeb22b32506889e88919c87eb993884f51ea7f78cfad898977
run2 sha256 c1e28df16ccddffeb22b32506889e88919c87eb993884f51ea7f78cfad898977
identical: true
size 100x30 -> 800x480 px, png bytes 6058
```

**Answer.** Yes, on one machine. The pipeline needs no dependency, and a dense synthetic screen is 3 to 6 KB, well under 64 KB. Real glyphs with soft atlas edges compress less well, so the build PR measures them.

### Spike 3: are the bytes the same for an amd64 build?

**Question.** Does the spike 2 program give the same hash when it is built for amd64 and runs under Rosetta? The chair's reason: CI runs on linux-amd64, and the release run uses darwin-arm64.

**Status.** Not answered. The spike hit the 100 MB folder limit.

**Script.**

```sh
#!/bin/sh
cd "$(dirname "$0")/../2" || exit 1
echo "native:"
GOTOOLCHAIN=local GOFLAGS=-mod=mod GOPROXY=off go run . 2>&1 | grep sha256
echo "amd64 (Rosetta):"
GOTOOLCHAIN=local GOFLAGS=-mod=mod GOPROXY=off GOARCH=amd64 go run . 2>&1 | grep -E 'sha256|error|bad CPU|exec' || echo "amd64 run gave no hash"
```

**Command.** `out/spikes/3/run.sh`

**Output.**

```
native:
run1 sha256 c1e28df16ccddffeb22b32506889e88919c87eb993884f51ea7f78cfad898977
run2 sha256 c1e28df16ccddffeb22b32506889e88919c87eb993884f51ea7f78cfad898977
amd64 (Rosetta):

cue: the spike was stopped by the size limit of 104857600 bytes in the spike folder
```

**Answer.** Unknown for amd64; the CI steps in Rollout answer it in the build PR. The failure shows that a cold Go build cache under the spike's `HOME` fills the 100 MB limit, so the run builds the prototype and the spike only runs it.

### Spike 4: do SHA blob links to images show in PR comments of a private repository?

**Question.** Does `![x](https://github.com/<owner>/<repo>/blob/<sha>/round-1/1.png?raw=true)` show inline in a PR comment of a private repository, on the web and in the mobile app?

**Status.** Needs a person. The spike needs the network, a token, and a test repository.

**Script.**

```sh
#!/bin/sh
# Needs: gh logged in, a private test repository checked out here, and a PNG at ./1.png.
repo="<owner>/<private-test-repo>"
git switch -c screens-test && mkdir -p round-1 && cp 1.png round-1/1.png
git add round-1/1.png && git commit -m "screens test" && git push -u origin screens-test
sha=$(git rev-parse HEAD)
gh pr create --repo "$repo" --draft --title "screens test" --body "test" --head screens-test
gh pr comment --repo "$repo" screens-test --body "![round 1](https://github.com/$repo/blob/$sha/round-1/1.png?raw=true)"
```

**Answer, to come.** If the image shows, the design stands. If not, the comment links the blob page instead; the UX document's relative links work either way.

## Open questions

1. **PNGs on `main`.** The design merges at most 3 PNGs and their `.ans` twins per UX document. The other choice keeps them on the screens branch only. Suggestion: merge them; the cap is 192 KB per task.
2. **Screens branch lifetime.** Keep it after the PR closes so that old links work, or delete it at merge? Suggestion: keep it.
3. **Private repository images.** Spike 4 needs a person.
4. **The council-ux spike grant.** It reverses `docs/specs/cue-13.2.md`. Without it, the chair writes every `.ans` by hand, and the images do not show the prototype's real output. Suggestion: grant it.
5. **linux-arm64.** No CI job runs it. Suggestion: accept the gap, because the math is integer-only.
