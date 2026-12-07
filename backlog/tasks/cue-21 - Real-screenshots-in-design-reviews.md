---
id: CUE-21
title: 'Real screenshots of prototypes in design reviews'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

The UX council draws its screens as ASCII text: the mock-ups in the UX document, and the
`out/screens/round-<n>.txt` files that CUE-10 posts in the PR. Text is an approximation.
It has no colour, no bold or dim, no real glyph widths, and no layout at the real terminal
size. A reviewer cannot see what the user will see, and the TUI rules (one meaning per
colour, ANSI-aware widths, no line wider than the screen) cannot be checked on a mock-up.

Let a design review show real images:

- **Prototypes.** The UX council builds a prototype of each key screen that runs in a
  terminal, even for a terminal app. For cue, that is a small Bubble Tea program or a
  script that prints the screen with ANSI codes, at a fixed size such as 80×24 and
  100×30.
- **Screenshots.** Render the prototype in a real terminal emulator and take a PNG.
  Options: xterm.js in a headless browser, charmbracelet/vhs (a tape file to PNG or
  GIF), or charmbracelet/freeze (ANSI to PNG or SVG).
- **Upload to GitHub.** The images are part of the communication: the PR comment of each
  round, and the UX document, show them inline.
- The build and review jobs can use the same tool to capture the real TUI next to the
  approved prototype.

## Decisions (2026-11-09)

- **Images live on the PR branch.** The run commits the PNGs to the PR branch, such as
  `docs/specs/<task>/screens/`, and the PR comment and the document link them.
- **xterm.js renders the screens.** The prototype runs in xterm.js in a headless browser,
  and the run takes the PNG there. The design says how this runs inside the run's
  sandbox and guard, and which font it uses.

## Open questions

- **Text as well.** Keep the text screens next to the images, for search, diffs, and
  readers in a terminal.
- **Prototype code.** Where the prototype lives, and whether the build may reuse it.
