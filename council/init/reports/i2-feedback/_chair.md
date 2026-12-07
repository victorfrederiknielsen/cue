The council now agrees on two of the three open choices:
- **`node_modules` (5 of 5):** Ada's fenced install with Priya's cache. `prepare` refuses lockfile hosts other than `registry.npmjs.org` and `git+` or `file:` dependencies. It deletes `.npmrc` and runs `npm ci --ignore-scripts --userconfig <empty>` with no secret in its environment. It caches by lockfile hash, and later items get an APFS clone. Kenji drops `--offline`.
- **Skills (5 of 5):** in the job's own `cwd`, so the user's own Claude Code sessions never load them. Rosa asks for an e2e assertion that a run loads them from there.

**Where a job gets the code (still split):**
- **A mirror** (Mara, Ada, Rosa). No Full Disk Access is needed. The mirror uses a read-only token for one repository, not `gh auth token`. Only the fetch step gets the token. The row says "pushed commits only".
- **Where the deploy reads the code** (Priya, Kenji). setplanner deploys from the local tree and pushes only on request (`CLAUDE.md:33`), so the mirror can see a migration after production does. Use the clone when the daemon can read it, and the mirror otherwise. Kenji never asks for Full Disk Access; Priya grants it to the cue binary only.

**Two findings change the design:**
1. **The script scan is only a hint** (Kenji). setplanner's `admin/test/setup.ts:15-16` and `server/test/setup.ts:29` start `npx wrangler` as child processes of `npm test`. The guard never sees child processes. The fence for check jobs is the sandbox (no hosts, no credentials, no write outside the item folder). The e2e fixture must hide its `wrangler deploy` in a test setup file.
2. **Project settings load in cue's runs today** (Ada; the chair checked the code). Runs pass `--settings` but no `--setting-sources` (`internal/harness/claude.go:111-114`). Only the probe on line 35 limits them. A tracked `.claude/settings.json` in a run's `cwd` therefore loads, and its hooks may run outside the guard. This is untested. The fix for init: every run's `cwd` is a folder that cue owns, every archive deletes `.claude/` and `.mcp.json`, and an e2e fixture with a hook that writes a marker proves it. This finding also affects cue as it is now, not only init.

**Smaller points:**
- Anchor the secret patterns (`sk-` also matches "task-"), and show each removed file (Rosa).
- A tracked `.npmrc` can send `${GH_TOKEN}` to another host even with `--ignore-scripts` (Ada).
- `--local` is not production (`db:migrate --local`) (Priya, Mara).
- Record the signals in Go before deleting `.claude/` (Kenji).
- Drop `why`, the model's free text (Rosa).
- `npm run build` writes `dist/`, so drop it or grant a write to the item folder only (Kenji, Ada).
- Rosa's build estimate is now about 3,100 lines and 3 weeks.
