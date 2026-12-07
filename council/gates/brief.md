# cue gate council: brief

cue is a local Go daemon. A **job** (YAML) has a trigger, a **gate**, and a skill. On each
trigger the daemon runs the gate. The gate reports work **items**, and cue starts a Claude
Code **run** of the skill for the ready items. Read `README.md` and the "Gate" section of
`docs/design.md` for the current protocol, and `internal/gate/gate.go` for the code.

## The problem

Today a gate is any program that reads one JSON object on stdin and prints one on stdout.
The shapes are loose:

- `cursor` is untyped JSON that the gate owns.
- `item.data` is untyped JSON. The skill reads it from `$CUE_INPUT`, and its only
  documentation is a hand-written table in the skill (see
  `contrib/dev-listen/skills/listen-review/SKILL.md`).
- `open` is a list of bare ID strings. A gate re-parses its own IDs to learn what they mean
  (see `check_watch` in `contrib/dev-listen/listen-gate`).
- Work that belongs to the item life cycle is done by hand in each gate:
  - `prepare`: set up a worktree and files outside the sandbox, before the run;
  - `clean`: remove those files after the item ends (the gate guesses this from `open`
    plus a 24h age);
  - `prep_error`: a convention, not a protocol field;
  - `seed`: import state once when the cursor is empty.

`contrib/dev-listen/listen-gate` (Python, 390 lines) is the real example. Most of its lines
are this plumbing, not the logic that finds PRs. Its tests are in
`contrib/dev-listen/test_listen_gate.py`.

## The goal

A **common gate format**, with **common hooks**, so that:

1. The input and output types are easy to read from (the gate reads its cursor, its open
   items with their data) and easy to land into (the skill reads typed item data; the TUI
   and `cue check` can show the fields).
2. Agents write most gates. The format must be easy for an agent to write correctly on the
   first try, and to test without the daemon.
3. The user writes TypeScript. The daemon is Go. A typed language with type inference is a
   good start, but this is open.
4. The daemon keeps its guarantees: one gate check per job at a time, an atomic commit of
   items and cursor, the sandbox and clean environment, control characters stripped, and no
   new Go dependencies without a reason (see `AGENTS.md`).

## The council

- **Ada, protocol designer.** The wire contract: versioning, idempotency, what happens on a
  crash between two hooks, atomicity, how the format evolves, and what the daemon must
  validate. Wants the smallest contract that still carries the types.
- **Kenji, agent author.** He is an agent that writes gates and skills. Every round he
  writes real gates against the draft, with no help except the draft, and reports where he
  hesitated or guessed. He also writes the part of the skill that reads the item data.
- **Rosa, daemon maintainer.** The Go side: cost to build in `internal/gate`,
  `internal/store`, the TUI and `cue check`; the sandbox and secrets; runtimes the user must
  install; failure modes the user sees; dependency rules.
- **Sam, TypeScript and DX engineer.** Type inference quality, editor feedback, error
  messages, how a gate is tested with fakes, and how much ceremony a 20-line gate needs.

## Material

- `council/gates/ideas.md`: the five ideas (round 0).
- `council/gates/drafts/v<N>.md`: the draft under review (rounds 1 to 3).
- `council/gates/reports/round-<N>/changes.md`: what changed since the last round.
- `council/gates/authored/round-<N>/`: Kenji's gates from each round.

## What to return

Write your report to `council/gates/reports/round-<N>/<yourname>.md` in plain text, at most
600 words (Kenji: the report at most 600 words, plus his files). Then return the same text.

1. `SCORE: <1-10>` for the draft (round 0: for each idea), and one line why.
2. From round 2 on: one line per change from the last round: kept, or what is still wrong.
3. `FINDINGS:` at most 6, most important first. Each: severity (high/med/low), the part of
   the draft, what is wrong in one sentence, and a concrete fix. A code or JSON sketch is
   welcome when it makes the fix exact.

Judge the design, not the prose. Do not edit files outside `council/gates/`. Do not touch
the installed daemon or `~/.config/cue`.
