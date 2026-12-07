# I1 Feedback: Rosa

## Priya: Path map

**Strongest.** The path map is the first thing on the screen: one row of steps per unit, with a glyph for each state. The user sees the gaps before the jobs.

**Most serious problem.** For mono, "one job with `vars.units`" puts all 26 units in one job. Its policy is the union of every unit's paths, with one `daily_cost` and one failure hold. This breaks "the narrowest policy". **Fix:** write one job per unit, and fold the rows on the screen (Mara's `×7`). Do the same for `check after commit` at `every: 30m`, which can make 8 runs a day: batch it to one item a day with key `main`, as Kenji, Mara, and I do.

## Kenji: Cite and fill

**Strongest.** Go builds the inventory with `git ls-files` minus the deny globs. That is how he found that setplanner **tracks** `.env.production`. My design missed that: a clone alone is not enough. His `ideas[]` keep other findings visible without making jobs.

**Most serious problem.** `commits-check` runs in the user's own folder in `~/Documents`. launchd agents cannot read `~/Documents` (AGENTS.md, Rules). So the job needs Full Disk Access, and the job writes to the user's working tree (`node_modules/.vite`). **Fix:** have `prepare` make a `git clone --reference` copy in the item folder. Run `npm ci` inside the sandbox, with the one host `registry.npmjs.org`, and never in `prepare`, where install scripts run with the daemon's rights.

## Ada: Fenced catalogue

**Strongest.** A Go table of production commands. Before cue writes a job, it runs `cue guard test` on each of those commands, and it writes no job that allows one. Production hosts never enter `policy.hosts`, so a changed `npm test` script cannot deploy. This is cheap to build: `cue guard test` exists.

**Most serious problem.** "cue itself runs `gh` in the daemon before the run" adds a new network path and a new action to the daemon, which must stay small. **Fix:** the `cue init` CLI runs `gh` as the user, before `cue run job:… --once`, and the daemon does not change. Also drop the TUI params form: one edit path (`$EDITOR`, checked on save) saves about 300 TUI lines.

## Mara: Drafts first

**Strongest.** The inbox carries the result. `q` keeps the drafts, and `w` can come a day later. The header `0.98 USD/day of 20.00` answers the cost question in one line. Undecided, declined, and broken rows each get one colour.

**Most serious problem.** "Jobs use the `prompt` field, so no skill is missing" does not work in cue today. `prompt` exists only on a gate (`internal/job/job.go:82`, for model gates). `Validate` refuses a claude-code job without a skill (`job.go:279`, "skill is required"). So each prompt-only job fails `cue validate`, and a prompt in YAML cannot be tested or reused. **Fix:** ship one `SKILL.md` per recipe, embedded in the binary as the kit is. Write it to `~/.claude/skills/cue-<recipe>/` only when the user selects the suggestion, with a sum check like `kit.sum`.
