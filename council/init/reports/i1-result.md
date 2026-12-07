**Kenji's "Cite and fill" wins with 4 of 5 votes** (Priya, Ada, Mara, Rosa). Kenji voted for Ada. The members chose Kenji's design for three reasons. Its Go inventory is the only snapshot that is safe as written: it subtracts the deny globs from `git ls-files`, which caught the tracked `.env.production`. It starts the cursor at `HEAD` and does not guess a deploy mark. `dropped[]` and `ideas[]` keep everything visible. Its flaws have agreed, small fixes.

**Safety is the weakest category of every design** (mean 4.4 to 6.0), except Ada's (8.8). Iteration 2 must raise it.

**Kenji's design carries these fixes into Iteration 2:**
- Run check jobs in the item folder, from a `git archive` minus the deny globs. Never run them in the user's working tree.
- Get `node_modules` without install scripts (`npm ci --ignore-scripts`, or `--offline` with no host). Until a design proves this in an e2e test, a check suggestion is "needs a decision" and is not preselected.
- An item in `ideas[]` needs a citation, and cue shows it as a quote, never as free text.
- Show each skill file in the `⏎` preview. Record its hash, and never overwrite a hand edit.

**The members ask to adopt these ideas from the other designs:**
- **Ada:** the Go table of production commands, `cue guard test` before cue writes a job, no production host in `policy.hosts`, and Go token matching in `package.json` scripts and `*.sh` files.
- **Mara:** the inbox carries the audit result; folded rows per recipe (`×7`); every edit is checked again on save; and a row turns red when an edit allows a refused command.
- **Priya:** the fixed step row per unit; a deploy mark that the user records, never one that cue guesses.
- **Rosa:** `cue run --once`, `init --json` and `--select` for a test without the TUI, and the build plan. The CLI runs `gh`, not the daemon. Do not fetch `origin` during the audit.
- **For a monorepo:** one job per unit (one policy each), shown as one folded row.
