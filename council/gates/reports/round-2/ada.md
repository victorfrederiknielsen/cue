Ada, protocol designer. Round 2.

SCORE: 7. The outbox, generations, and compare-and-swap are in, but `stuck` reuses a closed generation, and a pending reopen can bring back a dismissed or gone item.

ROUND 1:
1. Retry: partly fixed; see F1 and F5.
2. Reopen: kept; gaps in F2.
3. Compare-and-swap: kept; gap in F3.
4. Stale items: fixed for `check`, not for `prepare` and `ended` (F4).
5. Protocol at load: kept. The v1-to-v2 item migration was dropped: restore it (open items get gen 1, `ready` moves to `preparing`).
6. Bookkeeping: kept, except F6.

FINDINGS:

1. High. Section 3, "stuck with no `prepared`". `ended(stuck)` has already run for this gen and removed `dir`, and then retry runs `prepare` in the same gen. A second `ended` follows with another reason. Fix: this retry follows the reopen rule, gen + 1.

2. High. Section 3, pending reopen. A dismiss or a gone report can arrive before `ended` succeeds. The success transaction then makes a dismissed or gone row `preparing`. "Any" also widens reopen to `ready` and `in_flight`, which `CommitGateQueue` ignores today. Fix: store `hook_reason`. Dismiss and gone clear `pending_*` and set the reason. Reopen applies only to the statuses in design.md. State that `ended` can run more than once per gen, and the last call has the final reason.

3. Med. Section 3, the swap key. `(uid, gen, hook, status)` stays the same when a retry writes the same status and hook. "The outbox then holds `ended`" is wrong after a retry, which sets `prepare`. Fix: add `hook_seq`, which goes up on every write to `status`, `hook`, or `pending_*`. A result commits `WHERE id=? AND hook_seq=?`. The outbox holds what the winning write set.

4. High. Sections 4 and 5, types change while items prepare. The `prepare` and `ended` requests carry no item `types`, so the kit checks old data against new types on every try. A stale item becomes `stuck`, and each stale `ended` fails 5 times. Fix: send `item.types` to every hook, and let the kit pass stale items as `stale: true, data: unknown`. On a hash change, cue checks each open item against the new types and gives the new hash to the items that pass. A new hash in a `prepare` reply runs `--describe`.

5. Med. Section 4, missing fields. `prepare` and `ended` list no `vars`, `job`, `version`, or `gen`. Fix: one envelope for all hooks: `{version, hook, job, vars, item:{id,uid,gen,key,types,data,prepared}, dir, attempt}`, plus `reason` for `ended`. `ended` does not need the run outcome: `reason` carries it. Open items in `check` add `gen` and `gone`. Also, `actions.go:57-77` makes manual param items `ready` with no `prepared`. Fix: send every insert through one store function that picks `preparing`, so a `ready` item of a job with `prepare` always has `prepared`.

6. Med. Section 3, no way out. After 5 failures, `ended` keeps `hook` set, so `PruneEnded` keeps the row and a pending reopen never applies. `RemoveJob` and `DismissItem` skip `preparing`, so a removed job's preparing items stay there forever. Fix: `cue item clean` counts as an `ended` success: it removes the folder, applies the pending transition, and clears `hook`. `RemoveJob` dismisses `preparing` items. A missing job gives up on `ended` at once.

SECTION 10:
1. Yes, as an advisory line, only when `tsc` is cached. `cue validate` never fetches it; the run-time validator is the contract.
2. Yes. `t.file(doc)` becomes `{type: string}` plus `"files"` in `--describe`. At the `prepare` commit, cue checks that each path is relative, has no `..`, and names a regular file in `dir`. That enforces the access rule in code.
