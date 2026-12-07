# Sam, round 0

I tested Node 24.11: `node a.ts` ran `const x: number = "oops"` without an error, and
`enum` failed with ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX. No `tsc` is installed or cached. An
agent's only type feedback is a runtime validator and tests.

## Scores

1. Protocol first. SCORE: 5. Any language works, but a TS author gets no inference, and
   the generated types go stale beside the YAML shorthand.
2. TypeScript schema builder. SCORE: 8. One declaration gives the types and the JSON
   Schema. Node runs it without a build. The weak point is no type check.
3. Go gate kit. SCORE: 6. `go build` is the best type checker on this machine and needs no
   install. But a 20-line gate needs about 40 lines of structs, tags and generics, and the
   user writes TS.
4. Starlark. SCORE: 3. It has dynamic types only. An agent's mistakes show up at check
   time in a language it knows less well, and every service needs a Go builtin.
5. Declarative and CEL. SCORE: 5. Its errors at load time are the best of the five, but
   only for built-in sources. `listen-gate` falls back to a command gate.

My choice is idea 2.

## FINDINGS

1. **high, idea 2, type check.** No `tsc` exists, so type errors such as `kind: "revew"`
   or a missing `head_sha` pass at load. Fix: the builder validates every hook output at
   run time, in the gate process, before it prints. Then `cue gate test` fails with a
   path, the expected type, and the value it got:
   `check: items[0].data.kind: expected "review" | "rereview", got "revew"`.
   Add `cue gate typecheck` as an optional step. It runs a TypeScript version that cue
   pins, through `npx`, when the network allows it. Do not make it a requirement.

2. **high, idea 2, tests with fakes.** `sh`, `fetch`, `now` and `dir` must come in through
   the hook context and never be imported. A test can then call the hook directly with
   `node --test`, which ships with Node and needs no dependency:
   ```ts
   import g from "./listen.gate.ts"; import { fake } from "./.cue/gate.ts";
   test("pr-open makes a review", async () => {
     const out = await g.check(fake.check({ cursor: { since: "1", pending: [] },
       sh: fake.sh({ "gh pr view": { state: "OPEN", headRefOid: "abc" } }) }));
     assert.deepEqual(out.items.map(i => i.id), ["review:acme/mono#7"]);
   });
   ```
   This replaces the monkeypatching in `test_listen_gate.py` (`setattr(lg, "run", ...)`).

3. **med, idea 2, prepare output.** `prepare` merges into `data`, so `worktree` must be
   `.optional()` in `data`. Every reader then handles `undefined`, even after
   `prepare` has run. Fix: declare `prepared: t.object({...})` on its own line. Type
   `ended`, and the skill document, as `data & prepared`. A failure in `prepare` is
   a thrown error that cue records. It is not a `prep_error` field.

4. **med, idea 2, inference traps.** The builder must use `const` type parameters, so that
   `t.enum("review", "rereview")` infers a union and not `string`. It must also use no
   TS syntax that the type stripper refuses: no `enum`, no `namespace`, no parameter
   properties. Imports need the `.ts` extension. Ship a test that loads `gate.ts` with plain
   `node` on Node 24, with no flags, to keep that true.

5. **med, all ideas, open items.** Type `open` as `{ id, key, data, state }[]` from the
   same declaration. The gate then reads `open[i].data.url` and does not parse its IDs
   with a regex, as `check_watch` does today.

6. **low, idea 2, ceremony.** A 20-line gate needs only `gate({ data, check })`. Make
   `cursor`, `params`, `prepare` and `ended` optional. Default `cursor` to `t.null()`.
   `node gate.ts --describe` must work with no stdin, so `cue check` can show the fields.
