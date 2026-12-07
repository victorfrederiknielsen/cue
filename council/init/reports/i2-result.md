**Ada's "Cite, fill, fence" wins with 4 of 5 votes** (Priya, Kenji, Mara, Rosa). Ada voted for Rosa. The members named three reasons:
- every member adopted Ada's fenced install;
- her e2e fixture tests the whole fence in one run;
- she found that cue's runs load project settings today.

Every design's total rose from iteration 1 (32.6 to 35.8) to iteration 2 (35.8 to 37.2). Safety rose for Kenji, Mara, and Rosa, but stays the weakest category of every design except Ada's.

**Iteration 3 starts from Ada's design, with these agreed changes:**
- **The sandbox is the fence for check jobs.** The script scan is a hint only: `admin/test/setup.ts` and `server/test/setup.ts` start `npx wrangler` as child processes. The e2e fixture hides its deploy in a test setup file.
- **Every run has a `cwd` that cue owns.** Every archive (snapshot, mirror, item) deletes `.claude/` and `.mcp.json` after Go records the signals. A fixture with a tracked `.claude/settings.json` hook proves that the hook never runs.
- **Install:** the fenced install, with the cache keyed by the lockfile hash and APFS clones.
- **Skills:** in the job's `cwd`, with an e2e assertion that the run loads them.
- **The production table:** it tells `--local` from `--remote`. The detail block shows only real production effects; the preview shows the rest.
- **No model free text on screen:** drop `why`.
- **Secret patterns:** anchor them, and show each removed file.
- **Build:** a write grant to the item folder for `npm run build`, or no build.
- **Keep from the others:** Priya's deploy mark and `cue mark deployed`; Mara's screen, preview, and re-check on save; Rosa's empty audit `cwd` and build plan; Kenji's taint through script chains and his route citations.

**Still open for iteration 3: where a job gets the code.**
- A mirror with a read-only token for one repository (Mara, Ada, Rosa).
- The clone where the deploy reads it, when the daemon can read it without Full Disk Access (Priya, Kenji).

setplanner deploys from the local tree and pushes only on request. Iteration 3 must settle this choice.
