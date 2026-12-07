# Sam, round 1

I ran `node --test` (2 pass) and tsc 5.6.3 on `kit/example` and on my gates in `authored/round-1/sam/`.

SCORE: 7. The kit runs and its run-time errors are good. But tsc rejects a correct gate that has an enum.

## Round 0 findings

1. Run-time validation with a path: fixed. Optional `tsc`: in the draft, but see finding 1.
2. Fakes through the context, `node --test`: fixed. `run()` is untyped (finding 3).
3. `prepared` separate from `data`: fixed.
4. `const` enum, stripper rules: fixed. `t.enum` infers the union.
5. Typed `open`: fixed. Optional, nullable, nested arrays and the cursor all infer correctly.
6. Ceremony: fixed. One gap: with no `vars`, the type is `Record<string, never>`, so `vars.repo` is `never` and compiles.

## FINDINGS

1. **high, §6 `gate()`.** A correct `data: { kind: "review" }` returned from `check` fails tsc: `Type 'string' is not assignable to '"review" | "rereview"'`. The literal widens because `check` is inferred in the same call as `data`. `ci.gate.ts` passes only because it has no enum. Fix: two steps, so the types are fixed before the hooks are checked. Tested: correct gates pass, `"revew"` gives `Did you mean '"review"'?`, `vars.repo` fails, and `prepare` without `prepared` names the fix:
   ```ts
   type NoPrepared = { "declare `prepared: t.object({...})` to use a prepare hook": never };
   export function gate<D, V = {}, C = null, P = NoPrepared>(types: { data: Type<D>; vars?: Type<V>; cursor?: Type<C>; prepared?: Type<P> }):
     { hooks(h: Hooks<V, C, D, P>): Gate<V, C, D, P> };
   export default gate({ data, prepared }).hooks({ async check({ open }) { … } });
   ```
   tsc never catches an extra key in a returned item; only the run-time check does. Say so in §6.

2. **high, §6 `sh`.** Four values give a wrong argv and no error. `${undefined}` gives `"undefined"`. `${obj}` gives `"[object Object]"`. `jq -r ".a | .b"` gives `".a`, `|`, `.b"`. `--label=${arr}` gives `--label=`, `a`, `b`. Fix in `argvOf`:
   ```ts
   if (a == null || (typeof a === "object" && !Array.isArray(a)) || typeof a === "function")
     throw new GateError(`sh: argument ${i + 1} is ${a === null ? "null" : typeof a}`);
   if (Array.isArray(a) && cur !== null) throw new GateError("sh: an array must be a word of its own");
   if (/["']/.test(part)) throw new GateError("sh: quotes are literal here; pass the value as ${…}");
   ```
   A missing command gives `no-such-cmd-xyz a: exit 127: `. Say "not found in PATH=<the job's PATH>".

3. **med, §6 tests.** `run()` takes `req: any` and returns `any`. A wrong fixture compiles, and asserts need `(i: any)`. An `open` fixture repeats `uid`, `key`, `status` and `prepared`, which `run()` never reads. Fix: typed overloads that default those fields:
   ```ts
   export function run<V, C, D, P>(g: Gate<V, C, D, P>, hook: "check",
     req: { vars?: V; cursor?: C | null; open?: (Pick<Open<D, P>, "id" | "data"> & Partial<Open<D, P>>)[] }, tools?: Partial<Tools>): Promise<CheckOut<C, D>>;
   ```

4. **med, §6 editor feedback.** tsc puts the error on the `check` key, with an eight-line chain. `const items = []; items.push({…})`, the style of `ci.gate.ts`, widens too. Fix: add `item(i: NewItem<D>)` to the check context. I tested it: the error is one line at the bad literal, `(5,48): Type '"revew"' is not assignable … Did you mean '"review"'?`.

5. **low, the validator.** `k in shape` reads the prototype, so the keys `constructor` and `toString` pass. Go will refuse them. Use `Object.hasOwn(shape, k)`. `NaN` reports `got null`. An unknown hook (`"chek"`) reports `item.data: expected an object`; refuse it first. Start the input errors (`vars.…`) with the hook name, as the output errors do.

6. **low, `fake.sh`.** It matches on `argv.join(" ")`, so `${"-R acme/web"}` (one argument) matches the key `-R acme/web` (two arguments). Fix: split each key on whitespace and compare it with the argv, word for word.
