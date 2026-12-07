# Iteration 1, Feedback: Kenji

## Priya: Path map

**Strongest.** The fixed step row (idea, spec, code, check, merge, release, deploy, operate). I can fill it for each unit without guessing which steps to look for.

**Problem.** The facts come from `prepare`, which runs outside the sandbox with the daemon's rights, and the daemon cannot read `~/Documents`. `migration-pending` lists "commits since the last deploy mark", but setplanner has 0 tags. I would invent that mark.

**Fix.** Collect the facts in the `cue init` client, with the user's access. Make the deploy mark a param from the user, or start the cursor at `HEAD`.

**Where I guess.** "Spec review" fires on any new `docs/design/*.md`. I cannot tell a spec from a results file.

## Ada: Fenced catalogue

**Strongest.** A Go table of production commands, `cue guard test` on each before cue writes a job, and no production host in `policy.hosts`. The sandbox then blocks a deploy hidden in a changed `npm test` script.

**Problem.** "The audit adds repository scripts that call these, and cue confirms each." cue cannot confirm that `deploy.sh` calls `wrangler` without parsing shell, so this rests on the model's word.

**Fix.** Go matches the table's tokens in `package.json` scripts and `*.sh`. The audit may only add to that list.

**Where I guess.** `server/wrangler.jsonc:45` and `admin/wrangler.jsonc:30` hold a `name`, not a route. They pass the quote check but prove no deployment.

## Mara: Drafts first

**Strongest.** The result waits in the inbox, so quit and resume is free. The screen mock-up is the clearest of the five.

**Problem.** "Jobs use the `prompt` field." `schema/job.v1.json` has `prompt` only under `gate` (line 61). A job has `skill` and no prompt, so this needs a schema and harness change. Also, `head-check` runs `npm run build`, which writes `dist/`, but its policy grants no write.

**Fix.** Ship a skill for each recipe, as the other designs do, or cost the schema change openly. Grant a write to `dist/**` in the item folder, or drop the build.

**Where I guess.** "4 PRs ever" needs `gh`; git alone cannot show it.

## Rosa: Recipe init

**Strongest.** A real build plan, reuse of `cue run --once`, and `cue init --json` and `--select`, which make the flow testable without the TUI or a model.

**Problem.** `main-check` runs `npm ci` with the host `registry.npmjs.org`. It runs every dependency's install scripts with network access: the widest grant of all five. Also, `cue init` fetches `origin`, which changes the user's refs during the audit (out of scope).

**Fix.** Use `npm ci --ignore-scripts --offline` with no host, or mark `main-check` "needs a decision". Replace the fetch with a warning from the age of `FETCH_HEAD`.

**Where I guess.** `app` and `server` are separate units, but `deploy.sh` deploys them as one Worker. I cannot name the hand-off between them.

## For all, mine included

No design says how a check job gets `node_modules` without running install scripts. Until that is settled, a `*-check` suggestion ships as "needs a decision", not preselected.
