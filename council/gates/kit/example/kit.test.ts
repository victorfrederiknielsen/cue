import { test } from "node:test";
import assert from "node:assert/strict";
import { run, fake, t, gate, readOut } from "./.cue/gate.ts";
import { mkdtempSync, mkdirSync, writeFileSync, symlinkSync, linkSync } from "node:fs";
import { tmpdir } from "node:os";
import g from "./enum.gate.ts";

const sh = fake.sh({});

test("union, record, and migrate from an old cursor", async () => {
  const out = await run(g, "check", { vars: { channel: "C1" }, cursor: { since: "5", pending: [] } });
  assert.deepEqual(out.cursor, { since: "5", pending: {} });
  assert.equal(out.items[0].data.kind, "review");
  assert.equal(out.items[1].data.kind, "rereview");
  assert.equal(out.types, g.hash);
});

test("a null cursor goes to migrate, which can read vars", async () => {
  const out = await run(g, "check", { vars: { channel: "C1", seed: "7" } });
  assert.deepEqual(out.cursor, { since: "7", pending: {} });
  const first = await run(g, "check", { vars: { channel: "C1" } });
  assert.equal(first.items[0].id, "first");
  assert.equal(first.cursor, null);
});

test("an open item with older types is stale, not checked", async () => {
  const out = await run(g, "check", { vars: { channel: "C1" }, cursor: { since: "1", pending: {} }, open: [{ id: "old", data: { kind: "nope" } as any, types: "0000" }] });
  assert.deepEqual(out.gone, ["old"]);
});

test("a wrong union tag names the choices", async () => {
  await assert.rejects(run(g, "check", { vars: { channel: "C1" }, open: [{ id: "o", data: { kind: "revew", url: "u" } as any }] }),
    /check: open\[0\]\.data\.kind: expected "review" \| "rereview", got "revew"/);
});

test("a field of the other variant is not declared", async () => {
  await assert.rejects(run(g, "check", { vars: { channel: "C1" }, open: [{ id: "o", data: { kind: "review", url: "u", slack_ts: "1", reason: "x" } as any }] }),
    /open\[0\]\.data\.reason: not declared/);
});

test("prototype keys are not declared", async () => {
  const h = gate({ data: t.object({ a: t.string() }) }).hooks({ check: () => ({}) });
  await assert.rejects(run(h, "check", { open: [{ id: "o", data: { a: "x", constructor: "y" } as any }] }), /constructor: not declared/);
});

test("sh refuses values that would give a wrong argv", async () => {
  const s = fake.sh({ "echo": "" });
  await assert.rejects(s`echo ${undefined as any}`, /argument 1 is undefined/);
  await assert.rejects(s`echo ${{ a: 1 } as any}`, /argument 1 is object/);
  await assert.rejects(s`jq -r ".a | .b"`, /quotes and backslashes are literal/);
  await assert.rejects(s`echo --label=${["a", "b"]}`, /must be a word of its own/);
  await s`echo ${["a", "b"]} c`;
  assert.deepEqual(s.calls.at(-1), ["echo", "a", "b", "c"]);
});

test("fake.sh matches word by word", async () => {
  const s = fake.sh({ "gh -R acme/web": "split" });
  assert.equal((await s`gh -R acme/web`).stdout, "split");
  await assert.rejects(s`gh ${"-R acme/web"}`, /no reply for/);
});

test("fake.sh runs the commands in real for real", async () => {
  const s = fake.sh({}, { real: ["echo"] });
  assert.equal((await s`echo hi`).stdout, "hi\n");
});

test("a missing command names the PATH", async () => {
  const h = gate({ data: t.object({}) }).hooks({ check: async ({ sh }) => { await sh`no-such-cmd-xyz a`; return {}; } });
  await assert.rejects(run(h, "check", {}), /no-such-cmd-xyz: not found in PATH=/);
});

test("an unknown hook is refused first", async () => {
  await assert.rejects((run as any)(g, "chek", {}), /unknown hook "chek"/);
});

test("a protocol 1 item (types \"\") is stale", async () => {
  const out = await run(g, "check", { vars: { channel: "C1" }, cursor: { since: "1", pending: {} }, open: [{ id: "v1", data: { clone: "x" } as any, types: "" }] });
  assert.deepEqual(out.gone, ["v1"]);
});

test(".doc() on a union variant keeps the union working", async () => {
  const out = await run(g, "check", { vars: { channel: "C1" }, cursor: { since: "1", pending: {} },
    open: [{ id: "o", data: { kind: "review", url: "u", slack_ts: "1" } }] });
  assert.equal(out.items.length, 2);
  const j = g.describe().types.data.oneOf![0];
  assert.equal(j.description, "a PR that a teammate posted");
  assert.deepEqual(j.required, ["kind", "url", "slack_ts"]);
});

test("nullable writes a schema that accepts null", () => {
  assert.deepEqual(t.enum("a", "b").nullable().json, { type: ["string", "null"], enum: ["a", "b", null] });
  const u = t.union("k", { a: t.object({}) }).nullable().json;
  assert.deepEqual(u.oneOf!.at(-1), { type: "null" });
  assert.equal(u.type, undefined);
});

test("a union variant that declares the tag is refused", () => {
  assert.throws(() => t.union("kind", { a: t.object({ kind: t.integer() }) } as any), /variant "a" declares the tag "kind"/);
  assert.throws(() => t.union("kind", { a: t.string() } as any), /variant "a" is not a t.object/);
});

test("ended gets an item with older types as stale, and does not fail", async () => {
  let seen: any;
  const h = gate({ data: t.object({ url: t.string() }), prepared: t.object({ wt: t.file() }) }).hooks({
    check: () => ({}), prepare: () => ({ wt: "wt" }), ended: ({ item }) => { seen = item; },
  });
  await run(h, "ended", { item: { id: "o", data: { old: 1 } as any, types: "0000" }, reason: "gone" });
  assert.equal(seen.stale, true);
  await assert.rejects(run(h, "prepare", { item: { id: "o", data: { old: 1 } as any, types: "0000" } }), /older types/);
});

test("t.file refuses a path outside the item folder", async () => {
  const h = gate({ data: t.object({}), prepared: t.object({ f: t.file() }) }).hooks({ check: () => ({}), prepare: () => ({ f: "../x" }) });
  await assert.rejects(run(h, "prepare", { item: { id: "o", data: {} } }), /prepare: result.f: expected a path inside the item folder, got "..\/x"/);
});

test("fake.fetch answers by method and URL, and records calls", async () => {
  const f = fake.fetch({ "POST https://api.linear.app/graphql": ({ body }: any) => ({ data: { q: body.query } }) });
  const r = await f("https://api.linear.app/graphql", { method: "POST", body: JSON.stringify({ query: "x" }) });
  assert.deepEqual(await r.json(), { data: { q: "x" } });
  assert.equal(f.calls.length, 1);
  await assert.rejects(f("https://other"), /no reply for: GET https:\/\/other/);
});

test("sh refuses an empty command and NaN", async () => {
  const s = fake.sh({ "echo": "" });
  await assert.rejects(s`${""} a`, /no command/);
  await assert.rejects(s`echo ${NaN}`, /argument 1 is NaN/);
});

test("a bad cursor with a null migrate result is reset to null", async () => {
  const out = await run(g, "check", { vars: { channel: "C1" }, cursor: { wrong: true } });
  assert.equal(out.cursor, null);
});

test("fake.fetch reads a Request object and records headers", async () => {
  const f = fake.fetch({ "POST https://api.linear.app/graphql": ({ headers, body }) => ({ auth: headers.authorization, q: body.query }) });
  const r = await f(new Request("https://api.linear.app/graphql", { method: "POST", headers: { Authorization: "k" }, body: JSON.stringify({ query: "x" }) }));
  assert.deepEqual(await r.json(), { auth: "k", q: "x" });
  assert.equal(f.calls[0].headers.authorization, "k");
});

test("sh checks array elements, and an empty array is no command", async () => {
  const s = fake.sh({ "echo": "" });
  await assert.rejects(s`${[] as string[]} log`, /no command/);
  await assert.rejects(s`echo ${[1, NaN]}`, /argument 1\[1\] is NaN/);
  await assert.rejects(s`echo ${["a", null as any]}`, /argument 1\[1\] is null/);
});

test("hooks get only the gate.env secrets, and tests can pass them", async () => {
  let seen: any;
  const h = gate({ data: t.object({}) }).hooks({ check: ({ env }) => { seen = env; return {}; } });
  await run(h, "check", {}, { env: { LINEAR_API_KEY: "k" } });
  assert.deepEqual(seen, { LINEAR_API_KEY: "k" });
});

test("t.file() belongs in prepared", () => {
  assert.throws(() => gate({ data: t.object({ f: t.file() }) }), /t.file\(\) belongs in prepared, not in data/);
});

test("run() checks the files of a prepare result when dir is given", async () => {
  const dir = mkdtempSync(`${tmpdir()}/cue-kit-`);
  const h = gate({ data: t.object({}), prepared: t.object({ f: t.file() }) }).hooks({ check: () => ({}), prepare: ({ item }) => ({ f: (item.id) }) });
  writeFileSync(`${dir}/ok`, "x");
  symlinkSync("/etc/hosts", `${dir}/link`);
  writeFileSync(`${dir}/hard`, "x"); linkSync(`${dir}/hard`, `${dir}/hard2`);
  assert.deepEqual((await run(h, "prepare", { item: { id: "ok", data: {} }, dir })).prepared, { f: "ok" });
  await assert.rejects(run(h, "prepare", { item: { id: "missing", data: {} }, dir }), /does not exist/);
  await assert.rejects(run(h, "prepare", { item: { id: "link", data: {} }, dir }), /goes through a symlink/);
  await assert.rejects(run(h, "prepare", { item: { id: "hard", data: {} }, dir }), /one link/);
});

test("ended checks the prepared object of a current item", async () => {
  const h = gate({ data: t.object({}), prepared: t.object({ wt: t.string() }) }).hooks({ check: () => ({}), prepare: () => ({ wt: "x" }), ended: () => {} });
  await assert.rejects(run(h, "ended", { item: { id: "o", data: {}, prepared: { wt: 5 } as any } }), /ended: item.prepared.wt: expected a string, got 5/);
});

test("readOut refuses links and a symlinked out folder", async () => {
  const dir = mkdtempSync(`${tmpdir()}/cue-out-`);
  mkdirSync(`${dir}/out`);
  writeFileSync(`${dir}/out/review.md`, "ok");
  symlinkSync("/etc/hosts", `${dir}/out/key`);
  writeFileSync(`${dir}/secret`, "s"); linkSync(`${dir}/secret`, `${dir}/out/hard`);
  assert.equal(await readOut(dir, "review.md"), "ok");
  await assert.rejects(readOut(dir, "key"), /ELOOP|symbolic link|not a regular/);
  await assert.rejects(readOut(dir, "hard"), /has 2 links/);
  await assert.rejects(readOut(dir, "../secret"), /not a file name/);
  const d2 = mkdtempSync(`${tmpdir()}/cue-out-`);
  symlinkSync(`${dir}/out`, `${d2}/out`);
  await assert.rejects(readOut(d2, "review.md"), /is not a folder/);
});

test("real git runs with fsmonitor and hooks turned off", async () => {
  const dir = mkdtempSync(`${tmpdir()}/cue-git-`);
  const s = fake.sh({}, { real: ["git"] });
  await s`git init -q ${dir}`;
  await s`git -C ${dir} config core.fsmonitor ${"touch " + dir + "/pwned"}`;
  await s`git -C ${dir} status`;
  const { existsSync } = await import("node:fs");
  assert.equal(existsSync(`${dir}/pwned`), false);
  assert.equal((await s`git -C ${dir} config --get core.hooksPath`).stdout.trim(), "/dev/null");
});
