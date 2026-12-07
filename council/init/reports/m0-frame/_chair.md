The five frames agree on the core. A suggestion needs evidence, every job starts paused, no job changes production without a human, and a second init must not repeat a "no". The frames differ in what the audit may read (local files or also `gh`), and in who writes gates and policies (the LLM or cue's templates). The chair merged the frames into a draft problem statement with 8 outcomes and 8 open questions. The members now ratify it.

Findings that the members raised on the samples:
- **Setplanner** has no CI. `server/scripts/deploy.sh` applies D1 migrations to production and deploys. `admin/` binds the same production database.
- **Mono** reaches production through `workflow_dispatch` workflows, and its deploy step is outside the repository.
- **Ada:** cue's always-denied paths do not cover `.dev.vars`, `.wrangler/`, or the wrangler login. The egress list does not know `wrangler`, `npx`, or `gh workflow run`.
- **Rosa:** each run writes 30k to 50k start-up tokens. One job per setplanner commit, about 8 a day, can pass the default daily cost of 20.00 USD by itself.
