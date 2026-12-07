// Runs the gates that cue init writes against a fixture mirror, with real git and no
// daemon. test/init-e2e.sh copies this file next to the gates and sets the environment.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { run } from "./.cue/gate.ts";
import { github } from "./init-lib.ts";
import mp from "./migration-pending.gate.ts";
import rb from "./release-brief.gate.ts";

const E = process.env as Record<string, string>;
const vars = {
  src: E.SRC, branch: "main", unit: "studio", marks: E.MARKS,
  migrations: "server/migrations/*.sql", apply: "server/scripts/deploy.sh", also_reads: "**",
};

test("github() of init-lib sends GH_READ, refuses a redirect, sets the API version, and names only the status of an error", async () => {
  const seen: { url: string; init: RequestInit }[] = [];
  const token = "read-" + "r".repeat(8);
  const f = (async (url: string, init: RequestInit) => {
    seen.push({ url, init });
    return url.endsWith("/issues/1") ? new Response(JSON.stringify({ number: 1 }), { status: 200 }) : new Response("secret reply text", { status: 404 });
  }) as unknown as typeof fetch;
  assert.deepEqual(await github(f, { GH_READ: token }, "vfn/app", "issues/1"), { number: 1 });
  assert.equal(seen[0].url, "https://api.github.com/repos/vfn/app/issues/1");
  const h = seen[0].init.headers as Record<string, string>;
  assert.equal(h.authorization, `Bearer ${token}`);
  assert.equal(h["x-github-api-version"], "2022-11-28");
  assert.equal(seen[0].init.redirect, "error");
  assert.equal(seen[0].init.method, "GET");
  await assert.rejects(github(f, { GH_READ: token }, "vfn/app", "issues/2"), (e: Error) => e.message === "GitHub answered 404 for issues/2");
});

test("the graphql path of init-lib sends GH_READ through the kit, refuses a redirect, and names only the status or the error count", async () => {
  const seen: { url: string; init: RequestInit }[] = [];
  const token = "read-" + "r".repeat(8);
  let answer: Response = new Response(JSON.stringify({ data: { ok: true } }), { status: 200 });
  const f = (async (url: string, init: RequestInit) => { seen.push({ url, init }); return answer; }) as unknown as typeof fetch;
  const query = { query: "query { viewer { login } }" };
  assert.deepEqual(await github(f, { GH_READ: token }, "vfn/app", "graphql", query), { data: { ok: true } });
  assert.equal(seen[0].url, "https://api.github.com/graphql");
  const h = seen[0].init.headers as Record<string, string>;
  assert.equal(h.authorization, `Bearer ${token}`);
  assert.equal(h["x-github-api-version"], "2022-11-28");
  assert.equal(seen[0].init.redirect, "error");
  assert.equal(seen[0].init.method, "POST");
  answer = new Response("secret reply text", { status: 502 });
  await assert.rejects(github(f, { GH_READ: token }, "vfn/app", "graphql", query), (e: Error) => e.message === "GitHub answered 502 for graphql");
  answer = new Response("secret reply text", { status: 200 });
  await assert.rejects(github(f, { GH_READ: token }, "vfn/app", "graphql", query), (e: Error) => e.message === "GitHub answered 200 for graphql");
  answer = new Response(JSON.stringify({ errors: [{ message: "secret reply text" }] }), { status: 200 });
  await assert.rejects(github(f, { GH_READ: token }, "vfn/app", "graphql", query), (e: Error) => e.message === "GitHub's GraphQL answer has 1 errors");
});

test("migration-pending starts at the head, then reports each new migration", async () => {
  const first = await run(mp, "check", { vars, cursor: null });
  assert.deepEqual(first.items, []);
  assert.equal((first.cursor as { head: string }).head, E.COMMIT_C);
  const same = await run(mp, "check", { vars, cursor: { head: E.COMMIT_C } });
  assert.deepEqual(same.items, []);

  const out = await run(mp, "check", { vars, cursor: { head: E.COMMIT_A } });
  assert.deepEqual(out.items.map(i => i.id), ["migration:studio:server/migrations/0002_more.sql"]);
  assert.equal(out.items[0].data.commit, E.COMMIT_C);
});

test("prepare gives the run the files it needs and nothing that cue denies", async () => {
  const dir = join(E.ITEMS, "mp");
  await mkdir(join(dir, "out"), { recursive: true });
  const item = { id: "migration:studio:server/migrations/0002_more.sql", uid: "i1", gen: 1, key: "studio",
    data: { file: "server/migrations/0002_more.sql", commit: E.COMMIT_B, unit: "studio" } };
  const res = await run(mp, "prepare", { vars, item, dir });
  const files = (await readFile(join(dir, "files.txt"), "utf8")).trim().split("\n");
  for (const f of ["server/migrations/0002_more.sql", "server/scripts/deploy.sh", "admin/queries/a.sql", "README.md"]) {
    assert.ok(files.includes(f), `${f} is missing from ${files}`);
  }
  for (const f of files) {
    assert.ok(!/(^|\/)\.env/.test(f) && !f.startsWith(".claude/") && f !== ".mcp.json" && !f.endsWith(".dev.vars"), `${f} must never reach an item folder`);
  }
  assert.ok(!files.includes("hosts-link"), "symlinks must be removed");
  assert.equal(res.prepared.files, "files.txt");
});

test("ended records the deploy mark from out/mark.json, only when the item is done", async () => {
  const dir = join(E.ITEMS, "mp");
  await writeFile(join(dir, "out", "mark.json"), JSON.stringify({ commit: E.COMMIT_B }));
  const item = { id: "x", uid: "i1", gen: 1, key: "studio", data: { file: "f", commit: E.COMMIT_B, unit: "studio" } };
  await run(mp, "ended", { vars, item, dir, reason: "dismissed" });
  await assert.rejects(readFile(E.MARKS, "utf8"));
  await run(mp, "ended", { vars, item, dir, reason: "done" });
  assert.equal(JSON.parse(await readFile(E.MARKS, "utf8")).studio.commit, E.COMMIT_B);
  await writeFile(join(dir, "out", "mark.json"), JSON.stringify({ commit: "not a sha; rm -rf /" }));
  await run(mp, "ended", { vars, item, dir, reason: "done" });
  assert.equal(JSON.parse(await readFile(E.MARKS, "utf8")).studio.commit, E.COMMIT_B);
});

test("release-brief makes an item only when you run it, with the changes since the mark", async () => {
  const bv = { src: E.SRC, branch: "main", unit: "studio", marks: E.MARKS, paths: "server/**", deploy: "server/scripts/deploy.sh" };
  const sched = await run(rb, "check", { vars: bv, trigger: { kind: "interval", at: new Date().toISOString() } });
  assert.deepEqual(sched.items, []);
  const man = await run(rb, "check", { vars: bv, trigger: { kind: "manual", at: new Date().toISOString() } });
  assert.equal(man.items.length, 1);
  assert.equal(man.items[0].data.since, E.COMMIT_B);
  const dir = join(E.ITEMS, "rb");
  await mkdir(join(dir, "out"), { recursive: true });
  await run(rb, "prepare", { vars: bv, item: { id: man.items[0].id, uid: "i2", gen: 1, key: "studio", data: man.items[0].data }, dir });
  assert.match(await readFile(join(dir, "log.txt"), "utf8"), /after the mark/);
});
