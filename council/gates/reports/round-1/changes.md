Round 1 scores: Ada 6, Kenji 7, Rosa 7, Sam 7 (mean 6.75).

Kenji ported `listen-gate` to the kit. 19 tests pass and tsc is clean. The gate went from 321 code lines to 219, and the tests from 221 to 194. The plumbing that went away: argparse, the page decoder, `item_dir`, the `item.json` cache, `prep_error`, `clean` with its 24h scan, and the open-ID regex.

Sam found that tsc rejected a correct enum value that `check` returned. So the `"revew"` catch reported after round 0 proved nothing. Kit 2 fixes the inference with `NoInfer`. It has 13 tests: an enum, a union, and a record, each pushed in a loop, pass tsc, and the three planted errors in `bad.gate.ts` each give one line.

Draft v2 changes:
- **Kit inference (Sam 1, 4; Kenji 3).** `NoInfer` on the hooks, and the `item()` helper. `vars` is `{}` when it is not declared. `prepare` without a `prepared` type is an error that names the fix.
- **`sh` (Sam 2).** It refuses `undefined`, null, objects, glued arrays, and quotes in the template. A missing command names the PATH.
- **Tests (Sam 3, 6; Kenji 6).** Typed `run()` with defaults. `fake.sh` matches word by word, and `real` passes commands through.
- **The validator (Sam 5).** Own keys only, NaN, unknown hooks, and the hook name in each input error.
- **Types (Kenji 1, 2).** `t.union(tag, …)` (`oneOf` with a `const` tag), `t.record` (`additionalProperties` as a schema), and `migrate(old)` for the cursor.
- **Stale open items (Ada 4).** A `types` hash on each item, and stale items in their own list.
- **Life cycle (Ada 1, 2, 3; Kenji 5; Rosa r0-4).** Retry rules, and reopen through `ended` (reason `reopened`) with a stored pending reopen. A compare-and-swap on hook results. `ended` runs with reason `stuck` after the last failed prepare. The attempts reset after a successful prepare. `preparing` counts toward `max_queue`.
- **Protocol choice (Ada 5).** It is set at job load (`file:`, or `protocol: 2`).
- **Bookkeeping (Ada 6; Rosa 4).** A `types` hash in each reply, and a describe cache that hashes every `.ts` file plus the node version. `ended` has its own attempts. `PruneEnded` keeps a row while a hook is pending. A deleted job is cleaned up.
- **Folder access (Rosa 1; Kenji 4).** `guard.Context.ItemDirs`.
- **Runtime (Rosa 2).** `config.path`, then the plist PATH. The node version is checked and cached, and the error names the node it found.
- **Kit delivery (Rosa 3).** `go:embed`, `cue gate init`, an edit check, and a kit version.
- **System prompt (Rosa 5).** The types go in `harness.Request`, keep their declared order, are cleaned, and are capped at 4 KiB.
- **Webhooks (Rosa 6).** `trigger.events` is kept.
- **Vars (Rosa build; Kenji).** Vars can be lists. A list renders joined by `,`, and a leading `~/` is expanded.
- **Rejected: the `hint` from check to prepare (Kenji 5).** `prepare` should read fresh state.
