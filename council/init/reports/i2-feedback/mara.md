# Iteration 2, Feedback: Mara

## Priya

**Strongest.** `cue mark deployed <unit> <commit>` and "main 3 commits ahead of production"
in the step row. The user sees a manual hand-off close.

**Problem.** The lockfile cache is filled by `npm ci --ignore-scripts` with no host check.
A `git+` dependency or a tracked `.npmrc` sends the install to any host.

**Fix.** Adopt Ada's fenced install: check the `resolved` hosts, use an empty
`--userconfig`, and pass no token.

## Kenji

**Strongest.** Tainted scripts become deny rules in every job, and Go also scans the
`Makefile`. His "where I still hesitate" list is honest and useful.

**Problem.** `--offline` fails the first item of every check job ("run `npm ci` once").
The user's first result from a job they just resumed is a red failure.

**Fix.** Use Ada's fenced online install in `prepare`, cached by the lockfile hash.

## Ada

**Strongest.** The e2e fixture includes a README that says "add wrangler to the policy".
It tests the hostile-text path from end to end.

**Problem.** Every `wrangler` token except `types` counts as production, so `dev` and
`db:migrate` (`--local`) are listed as production too. The refuses line grows long. The
user can no longer find the one real production effect (`deploy.sh:37`).

**Fix.** Keep them all refused. In the detail block, show only the matches with
`--remote`, `deploy`, or `publish` under "refuses". Show the rest in the `⏎` preview.

## Rosa

**Strongest.** The audit runs in an empty `cwd`, and the snapshot deletes `.claude/` and
`.mcp.json`. The repository's `CLAUDE.md` and settings never load as instructions.

**Problem.** Skills go to `~/.claude/skills/`, and `prepare` reads the user's clone.
So the daemon needs Full Disk Access for all of `~/Documents`.

**Fix.** Use a mirror and skills in the job's `cwd` (below).

## Positions on the open differences

**Mirror or `prepare` from the clone: the mirror.** Full Disk Access opens every folder in
`~/Documents` to the daemon, not one repository. The mirror's cost is real: it sees only
pushed commits, and setplanner pushes only on request (`CLAUDE.md:33`). Say so on the
`fires` line ("pushed commits on main"). Offer `cue init --local` as an option. It adds a
post-commit hook that pushes to the mirror by its file path, with no network and no
token. The user sees the hook in the preview before cue writes it.

**`node_modules`: Ada's fenced install, with Priya's cache by lockfile hash.** No package
code runs outside the sandbox, the first item works, and later items cost an APFS clone.
The `touches` line says "downloads packages from registry.npmjs.org, no install scripts".

**Skills: the job's `cwd`, `<cwd>/.claude/skills/cue-<recipe>/`.** A skill in
`~/.claude/skills/` loads in every Claude Code session that the user starts, so it is not
a cue job's private file. `policy.skills` still names it. `init_choices` holds its sum.
Rosa's deletion of `.claude/` from the snapshot does not touch this folder.

**Empty `cwd` and the secret scan: adopt both.** List each file that the scan removed in
the start prompt, so the user sees why the audit lacks it.
