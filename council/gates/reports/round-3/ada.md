Ada, protocol designer. Round 3.

STATE MACHINE OF V3 (gate with `prepare`; "x" = v3 gives no outcome or a wrong one)

| State (status, hook) | prepare ok / fail | ended ok / fail | run end | gone | dismiss | retry | reopen | types fail |
|---|---|---|---|---|---|---|---|---|
| P preparing, prepare | R / P backoff, or K | n/a | n/a | E gone | E dismissed | x (retry now?) | ignored | K "types changed" |
| R ready | n/a | n/a | n/a | E gone | E dismissed | n/a | ignored | keeps old hash |
| L in_flight, started | n/a | n/a | design.md rows; done gives E | marked; at end | design.md | n/a | ignored | keeps old hash |
| W waiting | n/a | n/a | n/a | E gone | E dismissed | n/a | ignored | keeps old hash; reply: L |
| U unsure, stuck (run), gen live | n/a | n/a | n/a | marked | E dismissed | R, same gen | x: "open, ignored" vs "reopenable" | keeps old hash |
| K stuck, ended(stuck) due | n/a | K' / K, then G | n/a | marked | E dismissed | x | O | n/a |
| K' stuck, gen ended | n/a | n/a | n/a | marked | x: second ended on a removed dir | P, gen + 1 | x: second ended | n/a |
| E done/gone/dismissed, ended due | n/a | T / E, then G | n/a | reason only | reason only | as reopen | O | stale to ended |
| T terminal, gen ended | n/a | n/a | n/a | n/a | n/a | as reopen | x: second ended | n/a |
| O pending reopen, ended due | n/a | P, gen + 1 / O, then G | n/a | E, pending cleared | E, pending cleared | x | ignored | n/a |
| G ended gave up (inbox) | n/a | `r`: back to due; `item clean`: as ended ok | n/a | reason only | reason only | `r` | O | n/a |

Every state has a way out. Each "x" lacks a single outcome.

SCORE: 8. Two gaps in the store model remain, and one race can report every open item gone.

ROUND 2:
1. Stuck retry: fixed for K'. K (retry while ended(stuck) is due) has no outcome. See F1.
2. Pending reopen: fixed for gone and dismiss. The reopen rule contradicts itself for unsure and stuck. See F2.
3. hook_seq: fixed. One gap is in the folder removal (F1).
4. Types over time: fixed in the envelope. A new race opens when the gate file changes (F3).
5. Envelope and one store function: fixed.
6. Ways out: fixed.

FINDINGS:

1. High. §3, "generation has ended" is not stored. cue cannot tell K from K', or E from T. So dismiss, reopen, and retry --force on K', and reopen on T, run `ended` a second time on a removed folder. §2 also removes the folder before it clears the hook. If that compare-and-swap loses to a reopen, the hook runs `ended(reopened)` again on a missing folder. Fix: add `ended_gen`. An `ended` success sets `ended_gen = gen` whenever `gen` matches, even when `hook_seq` lost. It then applies the current `hook_reason` (pending reopen: `preparing`, gen + 1) and does not call `ended` again. cue removes the folder after the commit, and recovery removes the folders of ended generations. When `ended_gen = gen`, an event changes the status directly. A retry on K is stored as a pending reopen.

2. High. §3, reopen on unsure and stuck. One sentence says "`reopen` on an open item is ignored". The table row says unsure and stuck can reopen. design.md lists both as open. Fix: "ignored on preparing, ready, in_flight, started, waiting". Also state that a terminal reopen keeps the row and `uid` and makes gen + 1. design.md creates a new item instead.

3. High. §4 and §5, hash race. The kit takes its hash from the file on disk, and cue takes it from the last describe. After an edit, the next check sees every item as stale, and §7's `gone: stale.map(...)` reports them all gone. A prepare is refused and uses an attempt. Fix: before each hook, compare the describe-cache key, and re-check the items before cue builds the request. If a reply's `types` does not match the hash that cue sent, cue drops the reply, runs describe, and tries again without using an attempt.

4. Med. §4 and §9, `""` items. §4 re-checks "each open item", which promotes protocol 1 items that pass. §9 says they stay stale. Pick promotion, and fix §9 step 4.

5. Low. Kit, `migrate` returns `null`. Line 297 sends no cursor, so the bad cursor stays and `migrate` runs on every check. Fix: `else if (migrated) out.cursor = cursor;`.

6. Low. Kit, `ended` after a prepare that lost the compare-and-swap. It gets `prepared: null`, but the worktree exists. Document this: `ended` cleans by `dir`, not by `prepared`. Also P plus retry: define "retry now" (same gen, backoff cleared).

ENVELOPE VS KIT: they match in field names, the `--describe` shape, the replies, `EndReason`, and `Status`. The kit defaults (`uid: "test"`, `gen: 1`, `key: id`, `reason: "done"`, `dir: "."`, a missing `types` is current) apply only to tests. The hash is sha256 over the schema JSON, `.doc()` text included, cut to 16 hex characters. Go never computes it. A doc edit triggers a re-check, which is harmless after F3.

VERDICT: Ready to build after the fixes. Fix F1 and F2 before commit 1: they change the store columns and the transitions. Fix F3 before commit 5. F4 to F6 can go in their own commits.
