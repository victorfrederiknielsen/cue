# Meeting 0, Frame: Mara, the developer who selects

## The problem

A developer who wants automation on a repository must today write each job by hand with
`cue init <name>`, which writes one commented template and never reads the repository
(`internal/cli/cli.go`, `cmdInit`). They cannot see what is worth automating, or choose
among options with a clear view of what each job does, touches, and costs.

## Who has it

- **The solo owner** (main case). Setplanner has one author, 246 commits, 5 merges, and no
  `.github/`. Its path to production is in prose: `CLAUDE.md` "Commands" and the
  `site/` and `admin/` READMEs say "deploy only with the user's go-ahead". The owner
  already uses Claude scheduled tasks (`.claude/scheduled_tasks.lock`).
- **A small team** on a monorepo. `acmecorp/mono` has 19 workflows, 7 of them
  `db-migrate-*.yml`. There, many suggestions compete, and a choice must be per service.

## A good outcome

- One screen lists the suggestions, grouped by deployable unit, each with: what it does,
  its trigger, what it may touch, its cost per day, and the evidence (a path).
- The user selects, edits, or declines each one before cue writes a file.
- cue writes only the selected jobs. Each passes `cue validate` and starts paused.
- A second init shows only what changed, and never repeats a declined suggestion.
- The screen keeps the TUI rules (README, "The TUI"): valid keys only, the detail block at
  the bottom, one meaning per colour.

## Out of scope

- Running or resuming any job from init.
- Any job that deploys without a human. Setplanner says so twice.
- Hosting, teams, and shared job files.

## Questions the design must answer

1. How does a user judge one suggestion in under 30 seconds: what fields, in what order,
   and where is the evidence?
2. Where does editing happen before creation: in the TUI, in `$EDITOR` on a draft YAML,
   or both, and how does a bad edit fail?
3. How does init run again: how does it match a suggestion to an existing job, and where
   does it remember a "no"?
