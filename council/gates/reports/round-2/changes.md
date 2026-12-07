Round 2 scores: Ada 7, Kenji 8, Rosa 7, Sam 7 (mean 7.25).

Kenji's listen port passes 24 tests, and tsc was clean on the first try. The union and `migrate` added about 10 lines. His new Linear gate (96 lines) passes 10 tests. He read the API key from the keychain himself, because hooks got no secrets.

Kit 3 passes 21 tests. tsc accepts a correct literal that is returned directly, which was Sam's main point. A wrong enum gives a chain that ends in `Did you mean`.

Draft v3 changes:
- **Security (Rosa 1).** A run may write only `<dir>/out/`, and `**/.git` is always refused. Paths are judged by their resolved targets. A Glob pattern is checked too. The attack list is in §2.
- **Life cycle (Ada 1, 2, 3, 6).** A retry after `ended` makes gen + 1. `hook_reason` is stored, and gone or dismiss clears a pending reopen. A reopen comes only from the statuses in design.md. `hook_seq` is the compare-and-swap key. `item clean` counts as a successful `ended`, `RemoveJob` dismisses `preparing` items, and a missing job gives up at once.
- **Types over time (Ada 4, Sam 1, Kenji 2).** `types` goes on every item in every hook, with `""` for protocol 1. On a hash change, cue re-checks the open items. `ended` gets stale items untyped, and `prepare` refuses them.
- **One envelope (Ada 5).** The same request shape for all hooks, with `attempt` and `gen`. Every insert goes through one store function, so manual items get `preparing` too.
- **The v1 to v2 move (Ada r1-5, Rosa 2).** The steps, `cue validate --gate`, and a warning not to report waiting items gone.
- **Hook concurrency (Rosa 4).** Hooks do not hold the check lock. A job runs one hook at a time, with `hook_timeout`.
- **TUI (Rosa 5).** `◌` for `preparing`, a detail line for a failed prepare, and an inbox row for a failed `ended`.
- **Two builds (Rosa 6).** A repeated open ID is ignored, and `last_seen` is updated. `ended` gets 5 tries. On a types change, a `preparing` item that fails becomes stuck.
- **Inference (Sam 2).** Two steps: `gate(types).hooks(hooks)`.
- **Schema (Sam 3).** `nullable` on an enum or a union writes a correct schema.
- **Unions (Sam 4, Kenji 1).** `.doc()` keeps a variant's shape. A variant must be `t.object` and must not declare the tag.
- **`migrate` (Sam 5, Kenji 4).** It is async and gets `{ vars, sh, fetch, now, log }`. `--describe` reports `migrate: true`.
- **`sh` (Sam 6).** It refuses an empty command, NaN, and Infinity. The doc notes what `${[]}` does.
- **The dedup window (Kenji 3).** It counts from the last report. `reopen` on an unknown ID or an open ID is defined.
- **Secrets (Kenji 5).** `gate.env`.
- **Tests (Kenji 6).** `fake.fetch`.
- **Files (Ada §10-2).** `t.file()`, checked at the commit and listed in the field table.
