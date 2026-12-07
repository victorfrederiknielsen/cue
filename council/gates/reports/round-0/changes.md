Round 0 chose idea 2, TypeScript with an inferring schema builder, on idea 1's JSON wire contract. Mean scores: idea 1 6.0, idea 2 7.75, idea 3 5.25, idea 4 3.5, idea 5 3.5. All four reviewers made the same choice.

Draft v1 takes these findings:
- **Life cycle (Ada, Rosa).** Items get a `uid` and a `gen`, and a new status, `preparing`. cue owns a folder for each generation. An outbox column runs the `prepare` and `ended` hooks under the job's check lock, so the hooks must be idempotent. `ended` fires only when the item is terminal and no run holds it. A reopen waits for `ended`.
- **Types (Ada, Rosa, Sam).** A closed JSON Schema subset, validated in Go with no new dependency. cue reads the types with `--describe` and stores them per hash. `vars` is typed.
- **The prepared object (Kenji, Sam).** `prepared` is separate from `data`. A prepare error is not a `prep_error` field.
- **Context and return types (Kenji).** Every hook's context and return type is written out. A missing `cursor` keeps the old one, and the cursor is `null` before the first commit.
- **Where hooks run (Rosa).** Hooks run outside the sandbox, as gates do today. The design doc is corrected.
- **The runtime (Rosa).** `runtime: node` resolves to an absolute path, because nvm paths change.
- **Run-time validation (Sam).** Validation with paths in the error messages, `fake.sh` and `run()` for `node --test`, an optional pinned `tsc`, and the rules of the type stripper.
- **Descriptions (Kenji).** `.doc()` text becomes the field table in the run's system prompt.
- **Limits (Ada, Rosa).** Limits on item data, the cursor, the reply, and items per check.

The prototype kit is in `council/gates/kit/`. Its tests pass under `node --test` on Node 24.11. A pinned tsc 5.6.3 type-checks the example and catches the deliberate `"revew"` error. The first run of the kit failed on a parameter property, which is the trap that Sam named.
