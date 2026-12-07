The five members worked alone and arrived at the same core. The LLM never writes YAML, gate code, or policy. It picks **recipes** from a catalogue that ships with cue, fills their typed parameters, and cites evidence (path, line, quote). Go checks every citation and renders each job. The audit is an ordinary, read-only cue run with a cost cap. cue, not the LLM, collects the facts and the counts from git and `gh`. Every design has a declined list, a hash of each written file, and a diff for hand edits.

The designs differ in these points:

| | Priya: Path map | Kenji: Cite and fill | Ada: Fenced catalogue | Mara: Drafts first | Rosa: Recipe init |
|---|---|---|---|---|---|
| Lead idea | the path map per unit, step by step | an inventory in Go; `ideas[]` for work no recipe fits | a production-command table in Go; `cue guard test` before writing | the inbox carries the result; prompt-only jobs, no skills | the build plan: about 2,000 lines, a store table, `cue run --once` |
| Snapshot | the `prepare` hook | `git archive` of tracked files | the clone, with deny globs | `git archive HEAD` | `git clone --reference` after a fetch |
| Skills | a skill per recipe | a skill per recipe | a skill per recipe | none: the `prompt` field | a bundled `SKILL.md` per recipe |
| Monorepo | one job with `vars.units` | the 8 busiest units first | one job per unit, grouped | folded rows (`×7`) | one job per unit |
| Remembers "no" in | a state file | the store | a state file | `decisions.json` | the `init_choices` table |

**Found on the sample:** setplanner tracks `.env.production` in git (Kenji). A snapshot of tracked files alone would put it in the audit, so every design needs a deny list on top of `git ls-files`. Kenji also found that `cd server && npm test` starts `wrangler dev`. A check job therefore needs a sandbox test before anyone trusts it.
