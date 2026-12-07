import { test } from "node:test";
import assert from "node:assert/strict";
import { run, fake, t, gate, readOut, failure, totalCost, GateError, ShError, HOOKS, KIT, LIMITS } from "./.cue/gate.ts";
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

test(".context() marks a file field and keeps nullable and doc", () => {
  const f = t.file().context();
  assert.deepEqual(f.json, { type: "string", format: "file", context: true });
  assert.deepEqual(f.nullable().json, { type: ["string", "null"], format: "file", context: true });
  assert.equal(f.doc("the task").json.context, true);
  assert.equal(t.file().json.context, undefined);
  const h = gate({ data: t.object({}), prepared: t.object({ task: t.file().context(), wt: t.file() }) }).hooks({ check: () => ({}) });
  const props = (h.describe().types as any).prepared.properties;
  assert.equal(props.task.context, true);
  assert.equal(props.wt.context, undefined);
});

test(".context() refuses a type that is not a file", () => {
  assert.throws(() => t.string().context(), /context\(\) belongs on t\.file\(\)/);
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

test("a thrown error ends its stderr with its message on one line", () => {
  const lines = failure(new Error("refused: x")).split("\n");
  assert.equal(lines[lines.length - 1], "Error: refused: x");
  assert.ok(lines.length > 2 && lines[1].trim().startsWith("at "));
  const multi = failure(new TypeError("first\n\n  second   third")).split("\n");
  assert.equal(multi[multi.length - 1], "TypeError: first second third");
  assert.equal(failure("plain\ntext"), "plain text");
});

test("a GateError and an ShError write only their message", () => {
  assert.equal(failure(new GateError("no such repo")), "no such repo");
  const e = new ShError(["git", "push"], { code: 1, stdout: "", stderr: "denied\n" } as any);
  assert.equal(failure(e), "git push: exit 1: denied");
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

test("HOOKS and describe list the progress hook", () => {
  assert.ok(HOOKS.includes("progress"));
  const h = gate({ data: t.object({ url: t.string() }) }).hooks({ check: () => ({}), progress: () => {} });
  assert.deepEqual(h.describe().hooks, ["check", "progress"]);
  const plain = gate({ data: t.object({}) }).hooks({ check: () => ({}) });
  assert.deepEqual(plain.describe().hooks, ["check"]);
});

test("a progress handler gets the request in its context", async () => {
  let seen: any;
  const h = gate({ data: t.object({ url: t.string() }) }).hooks({
    check: () => ({}),
    progress: ctx => { seen = ctx; return { link: "https://github.com/acme/cue/pull/142" }; },
  });
  const out = await run(h, "progress", {
    item: { id: "a", data: { url: "u" }, status: "started", pr_link: "https://github.com/acme/cue/pull/141" },
    run: "r4k9x", max_attempts: 3, attempt: 2, dir: "/tmp/x",
    progress: { text: "Round 2 of 2", at: "2026-11-06T14:31:15Z", steps: [{ seq: 4, text: "Round 1 done", at: "2026-11-06T14:20:00Z" }] },
  });
  assert.deepEqual(out, { version: 2, types: h.hash, link: "https://github.com/acme/cue/pull/142" });
  assert.equal(seen.run, "r4k9x");
  assert.equal(seen.max_attempts, 3);
  assert.equal(seen.attempt, 2);
  assert.equal(seen.pr_link, "https://github.com/acme/cue/pull/141");
  assert.equal(seen.item.status, "started");
  assert.equal(seen.item.data.url, "u");
  assert.equal(seen.progress.text, "Round 2 of 2");
  assert.equal(seen.progress.steps[0].seq, 4);
  assert.equal(seen.progress.question, "");
});

test("a progress reply can mark only its own item gone, and needs an https link", async () => {
  const h = gate({ data: t.object({}) }).hooks({ check: () => ({}), progress: () => ({ gone: true }) });
  assert.deepEqual(await run(h, "progress", { item: { id: "a", data: {} } }), { version: 2, types: h.hash, gone: ["a"] });
  const bad = gate({ data: t.object({}) }).hooks({ check: () => ({}), progress: () => ({ link: "http://x" }) });
  await assert.rejects(run(bad, "progress", { item: { id: "a", data: {} } }), /link: expected an https:\/\/ URL/);
  const none = gate({ data: t.object({}) }).hooks({ check: () => ({}) });
  await assert.rejects(run(none, "progress", { item: { id: "a", data: {} } }), /no progress hook/);
});

test("ended gets the run, the attempts limit, and the PR link", async () => {
  let seen: any;
  const h = gate({ data: t.object({}) }).hooks({ check: () => ({}), ended: ctx => { seen = ctx; } });
  await run(h, "ended", { item: { id: "a", data: {}, pr_link: "https://github.com/acme/cue/pull/142" }, run: "r1", max_attempts: 2 });
  assert.equal(seen.run, "r1");
  assert.equal(seen.max_attempts, 2);
  assert.equal(seen.pr_link, "https://github.com/acme/cue/pull/142");
});

test("ended gets runs: [] when the request has none", async () => {
  let seen: any;
  const h = gate({ data: t.object({}) }).hooks({ check: () => ({}), ended: ({ runs }) => { seen = runs; } });
  await run(h, "ended", { item: { id: "o", data: {} } });
  assert.deepEqual(seen, []);
});

test("ended gets the runs of the request, and refuses a bad shape", async () => {
  let seen: any;
  const h = gate({ data: t.object({}) }).hooks({ check: () => ({}), ended: ({ runs }) => { seen = runs; } });
  const runs = [{ id: "ra", status: "failed", cost: null, outcome: "" }, { id: "rb", status: "done", cost: 1.25, outcome: "Did it\nresult: u" }, { id: "rc", status: "lost", cost: 0, outcome: "" }];
  await run(h, "ended", { item: { id: "o", data: {} }, runs: runs as any });
  assert.deepEqual(seen, runs);
  await assert.rejects(run(h, "ended", { item: { id: "o", data: {} }, runs: [{ id: "ra", status: "done", cost: "1.20" }] as any }),
    (e: any) => e instanceof GateError && /ended: runs\[0\]\.cost: expected a number or null, got "1.20"/.test(e.message));
  await assert.rejects(run(h, "ended", { item: { id: "o", data: {} }, runs: [{ status: "done", cost: 1 }] as any }), /runs\[0\]\.id: expected a string/);
  await assert.rejects(run(h, "ended", { item: { id: "o", data: {} }, runs: {} as any }), /runs: expected an array/);
});

test("ended reads the outcome of a run: missing is empty, a string is kept, a number is refused", async () => {
  let seen: any;
  const h = gate({ data: t.object({}) }).hooks({ check: () => ({}), ended: ({ runs }) => { seen = runs; } });
  await run(h, "ended", { item: { id: "o", data: {} }, runs: [{ id: "ra", status: "done", cost: 1 }] as any });
  assert.equal(seen[0].outcome, "");
  await run(h, "ended", { item: { id: "o", data: {} }, runs: [{ id: "ra", status: "done", cost: 1, outcome: "Wrote it" }] as any });
  assert.equal(seen[0].outcome, "Wrote it");
  await assert.rejects(run(h, "ended", { item: { id: "o", data: {} }, runs: [{ id: "ra", status: "done", cost: 1, outcome: 7 }] as any }),
    (e: any) => e instanceof GateError && /ended: runs\[0\]\.outcome: expected a string, got 7/.test(e.message));
});

test("totalCost adds the costs, and is null when one is unknown", () => {
  assert.equal(totalCost([]), 0);
  assert.equal(totalCost([{ id: "a", status: "done", cost: 1.5, outcome: "" }, { id: "b", status: "failed", cost: 0.25, outcome: "" }]), 1.75);
  assert.equal(totalCost([{ id: "a", status: "done", cost: 1.5, outcome: "" }, { id: "b", status: "canceled", cost: null, outcome: "" }]), null);
});

test("describe returns the card, and check fails for an item that matches no declared kind", async () => {
  const card = {
    kinds: [{ name: "a", match: "^a:[0-9]+$", starts: "a thing starts" }],
    refuses: [{ id: "x", prefix: "refused: ", text: "a bad file" }],
  };
  const h = gate({ data: t.object({}) }).hooks({
    card,
    check: ({ vars }) => ({ items: ((vars as any).ids ?? []).map((id: string) => ({ id, title: id, data: {} })) }),
  });
  assert.deepEqual(h.describe().card, card);
  // The describe answer names the kit that the gate runs on.
  assert.equal(h.describe().kit, KIT);
  const withIds = (ids: string[]) => run(gate({ data: t.object({}), vars: t.object({ ids: t.array(t.string()) }) }).hooks({
    card, check: ({ vars }) => ({ items: vars.ids.map(id => ({ id, title: id, data: {} })) }),
  }), "check", { vars: { ids } });
  assert.deepEqual((await withIds(["a:1", "a:22"])).items.map(i => i.id), ["a:1", "a:22"]);
  await assert.rejects(withIds(["a:1", "b:2"]), /item b:2 matches no declared kind in card\.kinds/);
  // A gate with no card has no kind check, and its describe output has no card.
  const plain = gate({ data: t.object({}) }).hooks({ check: () => ({ items: [{ id: "any", title: "any", data: {} }] }) });
  assert.equal("card" in plain.describe(), false);
  assert.equal((await run(plain, "check", {})).items.length, 1);
});

test("check sends waiting through wait(), sends [] as [], and sends no field without it", async () => {
  const mk = (out: (w: (x: { id: string; reason: string; on?: string }) => any) => any) =>
    gate({ data: t.object({}) }).hooks({ check: ({ wait }) => out(wait) });
  const one = await run(mk(wait => ({ waiting: [wait({ id: "CUE-2:build", reason: "CUE-1 is not Done", on: "CUE-1" }), wait({ id: "x", reason: "r" })] })), "check", {});
  assert.deepEqual(one.waiting, [{ id: "CUE-2:build", reason: "CUE-1 is not Done", on: "CUE-1" }, { id: "x", reason: "r" }]);
  const empty = await run(mk(() => ({ waiting: [] })), "check", {});
  assert.deepEqual(empty.waiting, []);
  const none = await run(mk(() => ({})), "check", {});
  assert.ok(!("waiting" in none));
  // The kit cuts the reason at LIMITS.reason.
  const long = await run(mk(wait => ({ waiting: [wait({ id: "a", reason: "x".repeat(500) })] })), "check", {});
  assert.equal(long.waiting![0].reason.length, LIMITS.reason);
});

test("check refuses a bad waiting list in the words of the Go check", async () => {
  const mk = (waiting: any) => gate({ data: t.object({}) }).hooks({ check: () => ({ waiting }) });
  const bad = async (waiting: any, re: RegExp) => assert.rejects(run(mk(waiting), "check", {}), re);
  await bad(Array.from({ length: 101 }, (_, i) => ({ id: `w${i}`, reason: "r" })), /check: 101 waiting entries; the limit is 100/);
  await bad([{ id: "a", reason: "r" }, { id: "a", reason: "s" }], /check: waiting\[1\]\.id: a appears twice/);
  await bad([{ id: "", reason: "r" }], /check: waiting\[0\]\.id: required/);
  await bad([{ id: "a", reason: "" }], /check: waiting\[0\]\.reason: required/);
  await bad([{ id: "x".repeat(300), reason: "r" }], /check: waiting\[0\]\.id: longer than 256 characters/);
  await bad([{ id: "a", reason: "r", on: "x".repeat(300) }], /check: waiting\[0\]\.on: longer than 256 characters/);
  assert.equal(LIMITS.waiting, 100);
});

test("check gets dry: true only for a dry check", async () => {
  const seen: boolean[] = [];
  const h = gate({ data: t.object({}) }).hooks({ check: ({ dry }) => { seen.push(dry); return {}; } });
  await run(h, "check", {});
  await run(h, "check", { dry: true });
  await run(h, "check", { dry: false });
  assert.deepEqual(seen, [false, true, false]);
});

test("check reads c.counters and c.limits from the request", async () => {
  const seen: unknown[] = [];
  const h = gate({ data: t.object({}) }).hooks({
    check: c => { seen.push(c.counters.get("T#1", "fixes"), c.counters.get("T#1", "merges"), c.counters.get("other", "fixes"), c.counters.get("__proto__", "x"), c.limits); return {}; },
  });
  await run(h, "check", { counters: { "T#1": { fixes: 2 } }, limits: { fixes: 3 } });
  await run(h, "check", {});
  assert.deepEqual(seen, [2, 0, 0, 0, { fixes: 3 }, 0, 0, 0, 0, {}]);
});

test("item({ count }) goes into the reply, and a bad count is refused", async () => {
  const mk = (count: unknown) => gate({ data: t.object({}) }).hooks({ check: c => ({ items: [c.item({ id: "a", title: "A", data: {}, count: count as any })] }) });
  const ok = await run(mk([{ scope: "T#1", name: "fixes" }]), "check", {});
  assert.deepEqual(ok.items[0].count, [{ scope: "T#1", name: "fixes" }]);
  const none = await run(mk(undefined), "check", {});
  assert.equal("count" in none.items[0], false);
  const five = Array.from({ length: 5 }, () => ({ scope: "s", name: "n" }));
  for (const bad of [five, [{ scope: "a", name: "n" }, { scope: "b", name: "n" }], [{ scope: "a b", name: "n" }], [{ scope: "a", name: "Bad" }], [{ scope: "a", name: "n", }, { scope: "a" }], "x"]) {
    await assert.rejects(run(mk(bad), "check", {}), /count/);
  }
});
