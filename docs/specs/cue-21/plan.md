---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-21: Real screenshots of prototypes in design reviews

## Why this size
One reason applies: **reach**. A renderer must run inside the run's sandbox and guard, and
committed PNGs add a new kind of file that a run may change. No other reason applies:
there is no stored-state change, no new platform, no multi-screen user journey, and the
task answers the product question (reviewers see real screens).

## engineering
- Personas: security, go-engineer, release-engineer, ux-designer
- Focus:
  - Which renderer (xterm.js in a headless browser, vhs, or freeze) runs inside the
    sandbox and guard, and what each needs: a browser, network, fonts, binaries.
  - Where PNGs live and how they reach the PR comment, given that GitHub has no image
    upload API. Which paths may a run write, and how the gate limits file type and size.
  - Where prototype code lives, how the guard treats a run that executes it, and whether
    the build may reuse it.
  - How the text screens stay next to the images (CUE-10 `out/screens/round-<n>.txt`).
  - How build and review jobs capture the real TUI beside the approved prototype.
- Scores:
  - containment: the renderer and the prototype run with no new reach. 10: every guard
    canary still passes and the egress list does not grow.
  - reproducibility: the same prototype gives the same PNG on any machine. 10: fixed
    fonts and size, and two runs give identical pixels.
  - image-safety: the gate accepts only safe images. 10: type, size, count, and path are
    checked and each has a test.
  - install-cost: a user of cue needs few new tools. 10: no new install step on macOS
    or Linux.
  - text-parity: the text screens remain for search and diffs. 10: each image has a text
    twin in the same round.

## spec
The spec must cover: the chosen renderer and its install path; the file layout under
`docs/specs/<task>/screens/`; the gate checks for image files; the change to the
`dev-council` skill for `council-ux`; how the PR comment links the images; and how the
build and review jobs capture the real TUI. Split into two slices: (1) renderer, gate
checks, and `council-ux` output; (2) build and review capture of the real TUI.
