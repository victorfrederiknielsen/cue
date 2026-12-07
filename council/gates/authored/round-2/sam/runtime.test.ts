import { test } from "node:test";
import assert from "node:assert/strict";
import { run, fake, gate, t, result } from "./.cue/gate.ts";

const ev = t.union("kind", {
  push: t.object({ sha: t.string(), forced: t.boolean().optional() }),
  comment: t.object({ body: t.string() }),
});
const g = gate({
  data: t.object({ last: ev.optional(), maybe: ev.nullable().optional(), level: t.enum("a", "b").nullable().optional(),
                   rev: t.record(t.object({ state: t.enum("ok", "no") })) }),
  check: ({ open }) => ({ items: open.map(o => ({ id: o.id + "!", title: "t", data: o.data })) as any }),
});
const ok = (data: any) => run(g, "check", { open: [{ id: "o", data }] });

test("union: optional, nullable, nested in an object", async () => {
  await ok({ rev: {} });
  await ok({ rev: {}, last: { kind: "push", sha: "s" } });
  await ok({ rev: {}, maybe: null, level: null });
  await assert.rejects(ok({ rev: {}, last: { kind: "push" } }), /open\[0\]\.data\.last\.sha: required/);
  await assert.rejects(ok({ rev: {}, last: { kind: "push", sha: "s", body: "b" } }), /last\.body: not declared/);
  await assert.rejects(ok({ rev: { bob: { state: "maybe" } } }), /data\.rev\["bob"\]\.state: expected "ok" \| "no"/);
});

test("describe: nullable union and nullable enum", () => {
  const d = g.describe().types.data as any;
  console.log("maybe:", JSON.stringify(d.properties.maybe).slice(0, 200));
  console.log("level:", JSON.stringify(d.properties.level));
});

test("union variant that is not an object, and a variant that redeclares the tag", async () => {
  const u1 = gate({ data: t.union("kind", { a: t.string() }), check: () => ({}) });
  await assert.rejects(run(u1, "check", { open: [{ id: "o", data: { kind: "a" } as any }] }), e => { console.log("u1:", (e as Error).message); return true; });
  const u2 = gate({ data: t.union("kind", { a: t.object({ kind: t.integer() }) }), check: () => ({}) });
  console.log("u2 schema:", JSON.stringify(u2.describe().types.data));
  await run(u2, "check", { open: [{ id: "o", data: { kind: "a" } as any }] }).then(() => console.log("u2: kind 'a' passes"), e => console.log("u2:", e.message));
});

test("sh edge cases", async () => {
  const s = fake.sh({ "": "" } as any);
  const t1 = fake.sh({ gh: "", git: "", "echo": "" });
  await t1`gh pr list ${[]} --json x`; console.log("empty array:", JSON.stringify(t1.calls.at(-1)));
  await t1`gh ${"a b"} c`; console.log("spaces:", JSON.stringify(t1.calls.at(-1)));
  await t1`gh --limit ${50} -n=${1.5} ${true}`; console.log("numbers:", JSON.stringify(t1.calls.at(-1)));
  const cmd = "git";
  await t1`${cmd} log`; console.log("${cmd}:", JSON.stringify(t1.calls.at(-1)));
  await t1`${["git", "log"]} -1`; console.log("array cmd:", JSON.stringify(t1.calls.at(-1)));
  await t1`echo ${""}`; console.log("empty string arg:", JSON.stringify(t1.calls.at(-1)));
  await t1`echo x${""}`; console.log("glued empty:", JSON.stringify(t1.calls.at(-1)));
  await t1`echo ${NaN} ${Infinity}`; console.log("NaN:", JSON.stringify(t1.calls.at(-1)));
  await assert.rejects(t1`${""}`, e => { console.log("empty cmd:", (e as Error).message); return true; });
  await assert.rejects(t1`   `, e => { console.log("blank:", (e as Error).message); return true; });
  await t1`echo ${["a"]}${["b"]}`.then(() => console.log("two arrays glued:", JSON.stringify(t1.calls.at(-1))), e => console.log("two arrays glued:", e.message));
  await t1`echo a${"b"}c ${"x"}${"y"}`; console.log("glue:", JSON.stringify(t1.calls.at(-1)));
  await t1`echo
    multi
    line`; console.log("multiline:", JSON.stringify(t1.calls.at(-1)));
  await t1`echo --url=https://x/?a=1&b=2 $HOME *.ts`; console.log("shell chars:", JSON.stringify(t1.calls.at(-1)));
});

test("sh real: missing command, exit code, stderr", async () => {
  const h = gate({ data: t.object({}), check: async ({ sh }) => {
    const r = await sh.try`ls /nope-xyz`; console.log("try:", r.code, JSON.stringify(r.stderr.trim()));
    await sh`ls /nope-xyz`; return {};
  } });
  await assert.rejects(run(h, "check", {}), e => { console.log("strict:", (e as Error).message); return true; });
});

test("fake.sh with real", async () => {
  const s = fake.sh({ "git push": "faked" }, { real: ["git"] });
  assert.equal((await s`git push`).stdout, "faked");
  const r = await s`git --version`; console.log("real git:", r.stdout.trim());
  console.log("calls:", JSON.stringify(s.calls));
  await assert.rejects(s`gh pr list`, e => { console.log("unknown:", (e as Error).message); return true; });
  const s2 = fake.sh({ gh: fake.fail("boom", 4) });
  await assert.rejects(s2`gh x`, e => { console.log("fake.fail:", (e as Error).message); return true; });
  const s3 = fake.sh({ gh: { code: 0, stdout: "x" } });   // looks like a Result but has no stderr/json
  await s3`gh`.then(r => console.log("result-like object:", JSON.stringify(r.stdout), typeof r.json), e => console.log("result-like:", e.message));
  const s4 = fake.sh({ gh: null as any });
  await s4`gh`.then(r => console.log("null reply:", JSON.stringify(r.stdout)), e => console.log("null reply:", e.message));
});

test("stale and migrate", async () => {
  const c = gate({ data: t.object({ a: t.string() }), cursor: t.object({ n: t.integer() }), check: ({ cursor, stale }) => ({ cursor: { n: (cursor?.n ?? 0) + 1 }, summary: `${stale.length}` }) });
  await assert.rejects(run(c, "check", { cursor: { n: "x" } }), e => { console.log("bad cursor, no migrate:", (e as Error).message); return true; });
  const out = await run(c, "check", { open: [{ id: "s", data: { a: 1 } as any, types: c.hash }] }).catch(e => e.message);
  console.log("open with the current hash and bad data:", out);
  const out2 = await run(c, "check", { open: [{ id: "s", data: { a: 1 } as any, types: "other" }] });
  console.log("stale:", out2.summary);
  const m = gate({ data: t.object({}), cursor: t.object({ n: t.integer() }), migrate: () => ({ n: "bad" } as any), check: () => ({}) });
  await assert.rejects(run(m, "check", {}), e => { console.log("migrate bad:", (e as Error).message); return true; });
  const m2 = gate({ data: t.object({}), cursor: t.object({ n: t.integer() }), migrate: () => { throw new Error("x"); }, check: () => ({}) });
  await assert.rejects(run(m2, "check", {}), e => { console.log("migrate throws:", (e as Error).message); return true; });
  const m3 = gate({ data: t.object({}), cursor: t.object({ n: t.integer() }), migrate: async () => ({ n: 1 }) as any, check: ({ cursor }) => ({ summary: JSON.stringify(cursor) }) });
  await run(m3, "check", {}).then(r => console.log("async migrate:", r.summary, JSON.stringify(r.cursor)), e => console.log("async migrate:", e.message));
});

test("prepare result extra key, ended defaults", async () => {
  const p = gate({ data: t.object({ a: t.string() }), prepared: t.object({ wt: t.string() }), check: () => ({}),
    prepare: () => ({ wt: "x", extra: 1 }), ended: ({ item, reason, dir }) => console.log("ended:", JSON.stringify(item), reason, dir) });
  await assert.rejects(run(p, "prepare", { item: { id: "i", data: { a: "x" } } }), e => { console.log("prepare extra:", (e as Error).message); return true; });
  await run(p, "ended", { item: { id: "i", data: { a: "x" } } });
  await run(p, "ended", { item: { id: "i", data: { a: "x" }, prepared: { wt: 5 } as any } }).then(() => console.log("ended: bad prepared accepted"));
});
