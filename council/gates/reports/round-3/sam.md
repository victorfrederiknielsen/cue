# Sam, round 3

`kit/example`: 21 tests pass; tsc gives the 4 expected errors. My files are in `authored/round-3/sam/`. `runtime.test.ts` (13 pass) pins each behavior below.

SCORE: 8. The two-step API fixes inference. One fake, one `sh` hole, and the doc remain.

## Round 2 findings

1. `ended` after a types change: fixed. Old hashes and `""` arrive as `stale: true`.
2. Inference: fixed. All 4 round 2 forms compile, and so does `.map` to a literal. See finding 2.
3. `.nullable()` schema: fixed for enum and union. Go must accept a `oneOf` member `{type:"null"}` that has no `const` tag (§5).
4. `t.union`: fixed. tsc refuses a non-object, `.optional()`, or `.nullable()` variant. A declared tag throws at load.
5. `migrate`: fixed. It is awaited and checked; `--describe` gives `migrate: true`.
6. `sh`: fixed for `${""}`, `NaN`, and `Infinity`. One new hole (finding 3).

Round 1 leftovers: `vars: {x: 1}` on a gate with no vars, and `run(g, "prepare")` with no prepare, still compile. The run-time errors are clear; I accept this.

## FINDINGS

1. **med, `fake.fetch`.** A `Request` object loses its body and its headers. `calls` has no headers, so a test cannot check `Authorization`. Fix: normalize through `Request`:
   ```ts
   const req = new Request(input, init); const text = await req.text();
   let body: any = text || null; try { body = JSON.parse(text); } catch {}
   const headers = Object.fromEntries(req.headers);
   calls.push({ url: req.url, method: req.method, headers, body });
   ```

2. **med, §7 first contact.** The §7 example returns items as direct literals. In a block body, a wrong value then gives a 12-line chain on `check`. An extra key, for example a field from the other variant, compiles. With `item()`, both errors are one line at the field. So §7 is wrong when it says "tsc does not catch an extra key in an item". Fix: make `item()` the one rule, and write "an item without `item()`" in that sentence.

3. **low, `sh`.** In `` sh`${base} log` ``, an empty `base` array drops out, and `log` becomes the command. `/usr/bin/log` exists on macOS. `NaN`, `null`, and objects inside an array become words. Fix: throw `sh: no command` when the first word comes from an empty array, and check each array element the way a single value is checked.

4. **low, `t.file`.** `t.file()` in `data`, `vars`, or `cursor` is accepted, but no part of cue checks it. Fix: make `gate()` throw `t.file() is only for prepared`. Also, the §7 `prepare` returns `diff.patch` but never writes it; write it in the example.

5. **low, `ended`.** A current item's `prepared` is not checked, but its type says `P | null`. `{wt: 5}` reached the hook. Fix: when it is not null, check it with `must(T.prepared, …)`.

6. **low, §7 tests.** §7 never shows `run()` or `fake.sh`; only the kit header does. Fix: add the 8-line `first.test.ts` to §7.

## First contact

`first.gate.ts` is 10 lines and passed tsc and its test on the first try. It needs 8 concepts:

- the `.cue/` import;
- `gate(types).hooks(hooks)`;
- `t.object` and `t.string`;
- `check` and its context;
- `sh` with one argument per `${}`;
- `.json<T>()`;
- `item()`;
- the `{id, title, data}` shape.

The test adds 2: `run()` and `fake.sh` keys. §7 alone teaches neither, nor that `id` is the dedup key.

## Verdict

Kit 3 is ready to embed once findings 1 and 3 are fixed in code. Each fix is under 10 lines. Do 2 and 6 in the doc and the `cue gate init` template. Findings 4 and 5 can come later. None of them blocks build steps 1 to 4.

## README section: Write a gate

A gate is a TypeScript file that finds work. cue runs it on each trigger, and starts a run for each new item.
1. Run `cue gate init pr.gate.ts`. This writes `.cue/gate.ts` and a template.
2. Declare the item data first, then the hooks:

```ts
import { gate, t } from "./.cue/gate.ts";
export default gate({ data: t.object({ url: t.string().doc("the PR to review") }) }).hooks({
  async check({ sh, item }) {
    const prs = (await sh`gh pr list --json url,title`).json<{ url: string; title: string }[]>();
    return { items: prs.map(p => item({ id: p.url, title: p.title, data: { url: p.url } })) };
  },
});
```

3. Test the gate without the daemon. Run `node --test` on a file that calls:
   `await run(g, "check", { vars, cursor, open }, { sh: fake.sh({ "gh pr list": [ … ] }) })`
4. Run `cue validate job:<name> --gate pr.gate.ts`. Then set `gate: { file: pr.gate.ts }` in the job file.

Rules:
- Wrap each new item in `item(…)`. tsc then reports a wrong or extra field in one line, at that field.
- `id` is the item's identity. cue ignores an `id` that is open or that ended recently.
- Each `${value}` in `sh` is one argument. Do not add quotes. An array gives one argument per element.
- Put the `id` of each open item that needs no more work in `gone`.
- Add `vars`, `cursor` with `migrate`, and `prepared` with `prepare` and `ended` only when you need them. See "Gate" in `docs/design.md`.
