# Sam, round 2

`kit/example`: `node --test` 13 pass; tsc 5.6.3 gives only the 3 expected errors. My files are in `authored/round-2/sam/`. Everything runs on plain Node 24.11 with no flags. The kit is 384 lines, 21 KB (7 KB gzipped).

SCORE: 7. Most of round 1 is fixed. But `ended` breaks after a types change, and a plain `return { items: [{…}] }` still fails tsc.

## Round 1 findings

1. Enum widening: partly fixed. `item()` passes. A correct literal returned directly still widens (finding 2).
2. `sh` values: fixed. A missing command names the PATH.
3. Typed `run()`: fixed. Gaps that compile: `vars: { x: 1 }` on a gate with no vars, and `run(g, "prepare")` with no `prepared`.
4. `item()`: fixed. The error is one line.
5. Validator: fixed. Input that is not JSON prints a stack trace.
6. `fake.sh` word by word: fixed. `real: ["git"]` works, and faked keys win.

## FINDINGS

1. **high, §3/§5, `ended` after a types change.** `run()` checks `item.data` against the current types before `ended`. An item from older types fails with `ended: item.data.url: not declared` on all 5 tries, and its folder stays. Fix: send `types` on the ended item, and give old data untyped, as `check` does with `stale`:
   ```ts
   item: (ItemRef<D> & { stale: false; prepared: P | null }) | (ItemRef<unknown> & { stale: true; prepared: unknown })
   ```

2. **med, §7 inference.** `NoInfer` fixes only the `item()` path. A correct literal that is returned directly fails in 4 forms (block body, expression body, mixed with `item()`, no context). The error has 12 lines and ends at `Type 'string' is not assignable to type '"rereview"'`. In a copy of the kit, this two-step form passes all 4, and `"revew"` gives the one-line `Did you mean`:
   ```ts
   export function types<D, V = {}, C = null, P = NoPrepared>(ty: { data: Type<D>; vars?: Type<V>; cursor?: Type<C>; prepared?: Type<P> }) {
     return { hooks: (h: Hooks<V, C, D, P>): Gate<V, C, D, P> => gate({ ...ty, ...h } as any) as any };
   }
   ```
   tsc does not catch an extra key in a `prepare` result (a TypeScript limit). Say so in §7.

3. **med, §5 schema.** `.nullable()` writes a wrong JSON Schema. On an enum it gives `{"type":["string","null"],"enum":["a","b"]}`, which refuses null. On a union it gives `{oneOf:[…], type:["null"]}`, which no value satisfies. The kit accepts null, so the kit and Go disagree. Fix: add `null` to `enum`. For a union, use `oneOf: [...variants, { type: "null" }]`.

4. **med, `t.union`.** tsc accepts a variant that is not an object (`a: t.string()`). It also accepts a variant that declares the tag again (`a: t.object({ kind: t.integer() })`). That variant gives `required: ["kind","kind"]` and data of type `never`, so it refuses every value. The agent sees `No overload matches this call`, far from the cause. Fix: type `t.object` as `Type<O> & { shape: S }`, and constrain `M` to it. Make `t.union` throw `variant "a" declares the tag "kind"`.

5. **low, `migrate`.** An async `migrate` fails tsc. With `as any`, the run-time error is `migrate: result.n: required, got nothing`. Fix: `await` it, and type it `C | null | Promise<C | null>`. `--describe` lists `migrate` in `hooks`, but cue never calls it. Report it as `"migrate": true`.

6. **low, `sh`.** These work: `${cmd} log`, a value with spaces, numbers, and literal `$HOME` and `*`. These need a fix:
   - `${""}` as the command gives argv `[""]`. Throw `sh: no command`.
   - `NaN` and `Infinity` become words. Throw for them.
   - `--label ${[]}` drops the value but keeps the flag. Note this in the doc.
