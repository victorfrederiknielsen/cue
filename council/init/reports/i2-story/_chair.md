All five designs start from Kenji's "Cite and fill" and now share most of the mechanism:
- a snapshot in the CLI that deletes denied files;
- a hidden built-in audit job started with `cue run --once`, whose result waits in the inbox;
- a Go table of production commands, matched against the repository's scripts;
- `cue guard test` before cue writes a job;
- no production host in any policy;
- check jobs with `--ignore-scripts` that stay "needs a decision" until an e2e test passes;
- the step row per unit, and a deploy mark that only the user records;
- one job per unit, shown as one folded row;
- the `init_choices` table.

The designs still differ in these points:

| Question | Options and who chose them |
|---|---|
| Where a job gets the code | **A mirror that cue owns**, fetched by the gate with `GH_TOKEN`: no Full Disk Access, but the gate holds a secret and sees only pushed commits (Mara, Kenji). **`prepare` archives from the user's clone**: commits that are not pushed count too, but the daemon needs Full Disk Access for `~/Documents` (Priya, Ada, Rosa). |
| How a check job gets `node_modules` | A cache keyed by the lockfile hash (Priya). A lockfile host check, an empty `.npmrc`, and an APFS clone of the cache (Ada). `--offline`, where a cache miss fails the item (Kenji). A plain `npm ci --ignore-scripts` (Mara, Rosa). |
| Where skills go | The job's own `cwd`, so the user's Claude Code sessions never load them (Mara). `~/.claude/skills/cue-<recipe>/` (Kenji, Rosa). |
| Repository instructions | The audit runs from an empty folder, and the snapshot deletes `.claude/` and `.mcp.json`, so the repository's `CLAUDE.md` and settings never load as instructions (Rosa). |
| Secret scan | Delete files that hold key patterns (`-----BEGIN`, `AKIA`, `ghp_`) (Ada, Kenji). |
| Build size | About 2,800 lines and 3 weeks, with no new dependency (Rosa). |

**Facts the members checked:**
- Ada: every `resolved` URL in setplanner's lockfiles is on `registry.npmjs.org`. `esbuild` and `workerd` ship install scripts, and only the e2e test can show whether they work without them.
- Kenji: `admin/scripts/analytics.sh:42` also runs `npx … --remote`. The `db-migrate-*` workflows in mono start only through `gh workflow run`, which stays refused.
