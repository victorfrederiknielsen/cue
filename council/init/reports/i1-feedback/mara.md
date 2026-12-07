# Iteration 1, Feedback: Mara

## Priya: Path map

**Strongest idea.** The Init screen shows the path of each unit as a row of step glyphs
before any suggestion. The user sees the gap ("check: missing"), then the job that fills
it.

**Most serious problem.** In mono, one job with `vars.units` holds many units. The user
cannot decline one unit, the policy is the union of all units, and the cost is shown for
the whole job. Selection loses its grain.

**Fix.** Show one row per unit, folded per recipe (`migration-pending ×7`). Render the
selected units into `vars.units` of one job, and record each declined unit under its own
key `(repo, recipe, unit)`.

## Kenji: Cite and fill

**Strongest idea.** `dropped[]` and `ideas[]` are visible, and his "where I hesitated"
list found real traps: setplanner tracks `.env.production`, and `cd server && npm test`
starts `wrangler dev`.

**Most serious problem.** cue writes skills to `~/.claude/skills/cue-<recipe>/`. That
changes the user's interactive Claude Code sessions too. The user does not see these
files on the selection screen, and a second init has no rule for a skill that the user
edited.

**Fix.** List each skill file in the `⏎` preview with the job. Record its hash next to the
job's hash, and apply the same "never overwrite a hand edit" rule. Or use the job's
`prompt` field, so init writes nothing outside `~/.config/cue/jobs/`.

## Ada: Fenced catalogue

**Strongest idea.** cue runs `cue guard test` on every production command before it writes
a job, and production hosts never enter `policy.hosts`. A deploy that hides in a changed
`npm test` script still fails in the sandbox.

**Most serious problem.** The story has no quit and no resume. Ratified outcome 4 says the
user can quit at any point, and the audit result stays. Also, "presses enter" writes the
jobs. In the TUI, `⏎` opens or drills down on every screen.

**Fix.** Keep `audit.json` after a quit, and reopen it with `cue init --resume` or from an
inbox row. Write the jobs with `w`, and keep `⏎` for the preview.

## Rosa: Recipe init

**Strongest idea.** The build plan is concrete: `cue run --once` exists, cost per run
comes from the median in `cue stats`, and `--json` and `--select a,b` give a path without
the TUI. That path is also the fixture test.

**Most serious problem.** `main-check` runs `npm ci` with the host `registry.npmjs.org`.
`npm ci` runs the install scripts of every package, with network access, inside a job
that the user approved as "runs the tests". The detail block cannot show that risk in one
line. Also, `cue-init` lands in `~/.config/cue/jobs/`, a job the user did not choose.

**Fix.** Use `npm ci --ignore-scripts` in `prepare`, and show "installs packages from
registry.npmjs.org" on the `touches` line. Better still, run the check on the user's
tree under a read-only policy, with the build output in the item folder. Make `cue-init`
built in: hide it from the Jobs tab, and show its runs in the Runs tab.
