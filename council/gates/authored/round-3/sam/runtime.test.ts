import { test } from "node:test";
import assert from "node:assert/strict";
import { run, fake, t, gate } from "./.cue/gate.ts";

const inner = t.union("op", { add: t.object({ n: t.integer() }), del: t.object({}) });

test("schema: a nullable union and a nullable enum accept null", () => {
  assert.deepEqual(inner.nullable().json.oneOf!.at(-1), { type: "null" });
  assert.deepEqual(t.enum("a", "b").nullable().json, { type: ["string", "null"], enum: ["a", "b", null] });
  assert.equal(inner.nullable().test(null, "x"), null);
});

test("schema: .doc on a nullable union sits on the oneOf root", () => {
  const j = inner.nullable().doc("d").json;
  assert.equal(j.description, "d");
  assert.equal(j.oneOf!.length, 3);
});

test("runtime: a variant with .optional() passes t.union at load (tsc refuses it)", () => {
  assert.doesNotThrow(() => t.union("kind", { a: (t.object({}).optional() as any) }));
});

test("runtime: an empty tag name is accepted", () => {
  assert.doesNotThrow(() => t.union("", { a: t.object({}) }));
});

test("nested union: the inner error names the path", async () => {
  const g = gate({ data: t.union("kind", { change: t.object({ what: inner }) }) }).hooks({ check: () => ({}) });
  await assert.rejects(run(g, "check", { open: [{ id: "o", data: { kind: "change", what: { op: "ad" } } as any }] }),
    /open\[0\]\.data\.what\.op: expected "add" \| "del", got "ad"/);
});

test("t.file: the edges", () => {
  const f = t.file();
  const ok = (v: unknown) => f.test(v, "p") === null;
  assert.ok(ok("a.patch") && ok("out/a.patch") && ok("./a") && ok("a..b"));
  assert.ok(!ok("") && !ok("/etc/passwd") && !ok("../x") && !ok("a/../../x") && !ok(1));
  // Not refused by the kit; cue's commit check must catch these.
  assert.ok(ok("a\\..\\x"), "a backslash path passes");
  assert.ok(ok("."), "the folder itself passes");
  assert.ok(ok("a\u0000b"), "a NUL passes");
});

test("t.file in data (not prepared) is accepted, but nothing checks it", async () => {
  const g = gate({ data: t.object({ f: t.file() }) }).hooks({ check: () => ({ items: [{ id: "a", title: "a", data: { f: "x" } }] }) });
  const out = await run(g, "check", {});
  assert.equal(out.items[0].data.f, "x");
});

test("async migrate is awaited and its result checked", async () => {
  const g = gate({ data: t.object({}), cursor: t.object({ n: t.integer() }) })
    .hooks({ async migrate(old) { await new Promise(r => setTimeout(r, 1)); return { n: Number(old) }; }, check: ({ cursor }) => ({ summary: String(cursor?.n) }) });
  const out = await run(g, "check", { cursor: "4" });
  assert.equal(out.summary, "4");
  assert.deepEqual(out.cursor, { n: 4 });
  const bad = gate({ data: t.object({}), cursor: t.object({ n: t.integer() }) })
    .hooks({ migrate: async () => ({ n: "x" }) as any, check: () => ({}) });
  await assert.rejects(run(bad, "check", { cursor: "4" }), /check: migrate: result\.n: expected an integer, got "x"/);
  assert.equal(g.describe().migrate, true);
  assert.deepEqual(g.describe().hooks, ["check"]);
});

test("a migrate that throws gives a stack, not a GateError", async () => {
  const g = gate({ data: t.object({}), cursor: t.object({ n: t.integer() }) })
    .hooks({ migrate: async () => { throw new Error("boom"); }, check: () => ({}) });
  await assert.rejects(run(g, "check", { cursor: "4" }), /boom/);
});

test("ended: an item with older types is stale; a current one is checked", async () => {
  const seen: any[] = [];
  const g = gate({ data: t.object({ url: t.string() }), prepared: t.object({ wt: t.string() }) })
    .hooks({ check: () => ({}), prepare: () => ({ wt: "w" }), ended: ({ item, reason }) => { seen.push([item.stale, item.data, item.prepared, reason]); } });
  await run(g, "ended", { item: { id: "a", data: { old: 1 } as any, prepared: { gone: true } as any, types: "0000" }, reason: "gone" });
  assert.deepEqual(seen[0], [true, { old: 1 }, { gone: true }, "gone"]);
  await run(g, "ended", { item: { id: "b", data: { url: "u" }, types: g.hash } });
  assert.deepEqual(seen[1], [false, { url: "u" }, null, "done"]);
  // Stale "" (protocol 1) is also stale.
  await run(g, "ended", { item: { id: "c", data: {} as any, types: "" } });
  assert.equal(seen[2][0], true);
  // A current item whose prepared has a wrong shape is not checked.
  await run(g, "ended", { item: { id: "d", data: { url: "u" }, prepared: { wt: 5 } as any, types: g.hash } });
  assert.deepEqual(seen[3][2], { wt: 5 });
  // A current item whose data fails the types fails ended.
  await assert.rejects(run(g, "ended", { item: { id: "e", data: { url: 1 } as any, types: g.hash } }), /ended: item\.data\.url/);
});

test("fake.fetch: a Request object and headers", async () => {
  let got: any;
  const f = fake.fetch({ "POST https://api.x/q": (r: any) => { got = r; return { ok: 1 }; } });
  const res = await f(new Request("https://api.x/q", { method: "POST", headers: { Authorization: "Bearer k" }, body: JSON.stringify({ a: 1 }) }));
  assert.deepEqual(await res.json(), { ok: 1 });
  // Findings: from a Request, the body and the headers are lost.
  assert.equal(got.body, null, "body of a Request is dropped");
  assert.deepEqual(got.headers, {}, "headers of a Request are dropped");
  // With init, headers reach the reply function, but calls do not record them.
  await f("https://api.x/q", { method: "post", headers: { "X-K": "v" }, body: "{\"b\":2}" });
  assert.equal(got.headers["x-k"], "v");
  assert.deepEqual(got.body, { b: 2 });
  assert.equal("headers" in f.calls[1], false, "calls have no headers");
  // URLSearchParams and a URL object.
  await f(new URL("https://api.x/q"), { method: "POST", body: new URLSearchParams({ a: "1" }) });
  assert.ok(got.body instanceof URLSearchParams);
  await assert.rejects(f("https://api.x/other"), /fake\.fetch: no reply for: GET https:\/\/api\.x\/other/);
  // A query string must match exactly.
  await assert.rejects(f("https://api.x/q?x=1", { method: "POST" }), /no reply for: POST https:\/\/api\.x\/q\?x=1/);
});

test("fake.fetch: a reply function can return a status", async () => {
  const f = fake.fetch({ "https://api.x/a": () => new Response("no", { status: 401 }) });
  const r = await f("https://api.x/a");
  assert.equal(r.status, 401);
});

test("sh: the new refusals", async () => {
  const s = fake.sh({ echo: "" });
  await assert.rejects(s`${""} log`, /sh: no command/);
  // Finding: an empty array in the command place drops out, and the next word becomes the command.
  await assert.rejects(s`${[]} log`, /fake\.sh: no reply for: \["log"\]/);
  await assert.rejects(s`echo ${NaN}`, /argument 1 is NaN/);
  await assert.rejects(s`echo ${-Infinity}`, /argument 1 is -Infinity/);
  await assert.rejects(s`echo ${null as any}`, /argument 1 is null/);
  await assert.rejects(s`echo ${(() => 1) as any}`, /argument 1 is function/);
  await assert.rejects(s`echo ${[1, NaN] as any}`, /NaN/).catch(() => {});
  await s`echo ${[1, NaN]}`;
  assert.deepEqual(s.calls.at(-1), ["echo", "1", "NaN"], "NaN inside an array is not refused");
  await s`echo ${[null, undefined] as any}`;
  assert.deepEqual(s.calls.at(-1), ["echo", "null", "undefined"], "null inside an array is not refused");
  await s`echo ${[{ a: 1 }] as any}`;
  assert.deepEqual(s.calls.at(-1), ["echo", "[object Object]"], "an object inside an array is not refused");
  await s`echo ${" "}`;
  assert.deepEqual(s.calls.at(-1), ["echo", " "]);
  await s`echo ${""}`;
  assert.deepEqual(s.calls.at(-1), ["echo", ""], "an empty string is one empty argument");
  await s`echo a${""}b`;
  assert.deepEqual(s.calls.at(-1), ["echo", "ab"]);
  await assert.rejects(s`echo 'x'`, /quotes and backslashes/);
  await assert.rejects(s`echo --label=${["a"]}`, /must be a word of its own/);
});
