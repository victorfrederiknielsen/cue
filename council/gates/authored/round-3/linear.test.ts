// Tests for linear.gate.ts. Run: node --test linear.test.ts
// fetch is a fake Linear API. The key comes from LINEAR_API_KEY, as gate.env sets it.
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { run, fake, type DataOf } from "./.cue/gate.ts";
import g from "./linear.gate.ts";

const KEY = "lin_api_test";
const API = "POST https://api.linear.app/graphql";
const vars = { label: "agent" };
beforeEach(() => { process.env.LINEAR_API_KEY = KEY; });

type Body = { query: string; variables: any };
/** A fake Linear API: handler returns the GraphQL data, or a Response. */
const linear = (handler: (b: Body) => unknown) => {
  const auth: string[] = [];
  // fake.fetch types its replies as unknown, so the reply function needs its own types.
  const f = fake.fetch({ [API]: ({ body, headers }: { body: Body; headers: Record<string, string> }) => {
    auth.push(headers.authorization);
    const out = handler(body);
    return out instanceof Response ? out : { data: out };
  } });
  return Object.assign(f, { auth });
};

const issue = (n: number, title = `Issue ${n}`) =>
  ({ id: `uuid-${n}`, identifier: `ENG-${n}`, title, url: `https://linear.app/acme/issue/ENG-${n}`, state: { name: "Todo" }, team: { key: "ENG" } });
const page = (nodes: object[], next: string | null = null) =>
  ({ viewer: { assignedIssues: { nodes, pageInfo: { hasNextPage: next !== null, endCursor: next } } } });
const dataOf = (n: number): DataOf<typeof g> =>
  ({ issue_id: `uuid-${n}`, identifier: `ENG-${n}`, url: `https://linear.app/acme/issue/ENG-${n}`, team: "ENG", state: "Todo" });

const check = (f: typeof fetch, req: { cursor?: unknown; open?: any[] } = {}) => run(g, "check", { vars, ...req }, { fetch: f });

test("each assigned issue with the label is an item, across pages", async () => {
  const f = linear(b => (b.variables.after === null ? page([issue(1)], "p2") : page([issue(2)])));
  const out = await check(f, { cursor: { seen: ["uuid-1", "uuid-2"] } });
  assert.deepEqual(out.items.map(i => [i.id, i.title]), [["linear:uuid-1", "ENG-1: Issue 1"], ["linear:uuid-2", "ENG-2: Issue 2"]]);
  assert.deepEqual(out.items[0].data, dataOf(1));
  assert.deepEqual(out.cursor, { seen: ["uuid-1", "uuid-2"] });
  assert.deepEqual(f.auth, [KEY, KEY]);
  assert.equal(f.calls[0].body.variables.label, "agent");
  assert.deepEqual(f.calls.map(c => c.body.variables.after), [null, "p2"]);
});

test("the query asks only for open issues with the label", async () => {
  const f = linear(() => page([]));
  await check(f);
  assert.match(f.calls[0].body.query, /labels: \{ some: \{ name: \{ eqIgnoreCase: \$label \} \} \}/);
  assert.match(f.calls[0].body.query, /nin: \["completed", "canceled"\]/);
});

test("an open item whose issue the query does not find is gone", async () => {
  const f = linear(() => page([issue(1)]));
  const open = [{ id: "linear:uuid-1", data: dataOf(1) }, { id: "linear:uuid-2", data: dataOf(2) }];
  const out = await check(f, { cursor: { seen: ["uuid-1", "uuid-2"] }, open });
  assert.deepEqual(out.gone, ["linear:uuid-2"]);
  assert.deepEqual(out.cursor, { seen: ["uuid-1"] });
  assert.equal(out.summary, "1 with agent; 1 gone");
});

test("a stale item is kept while its issue is found", async () => {
  const f = linear(() => page([issue(1)]));
  const stale = [{ id: "linear:uuid-1", data: { old: true } as any, types: "0000" }, { id: "linear:uuid-9", data: {} as any, types: "" }];
  const out = await check(f, { cursor: { seen: ["uuid-1"] }, open: stale });
  assert.deepEqual(out.gone, ["linear:uuid-9"]);
});

test("an issue that comes back is reopened; the first check reopens nothing", async () => {
  const f = linear(() => page([issue(1), issue(2)]));
  const first = await check(f, { cursor: null });
  assert.deepEqual(first.items.map(i => !!i.reopen), [false, false]);
  const later = await check(f, { cursor: { seen: ["uuid-1"] } });
  assert.deepEqual(later.items.map(i => !!i.reopen), [false, true]);
  assert.equal(later.summary, "2 with agent; 1 back");
});

test("a GraphQL error fails the check with its message", async () => {
  const f = linear(() => Response.json({ errors: [{ message: "Authentication required" }] }, { status: 401 }));
  await assert.rejects(check(f), /linear: HTTP 401: Authentication required/);
});

test("a missing key fails the check and names gate.env", async () => {
  delete process.env.LINEAR_API_KEY;
  await assert.rejects(check(linear(() => page([]))), /LINEAR_API_KEY is not set; add it to gate.env/);
});

test("prepare writes the description and every comment, oldest first", async () => {
  const dir = mkdtempSync(join(tmpdir(), "linear-"));
  const f = linear(b => {
    const nodes = b.variables.after === null
      ? [{ body: "second", createdAt: "2026-11-02T00:00:00Z", user: { name: "Bo" } }]
      : [{ body: "first", createdAt: "2026-11-01T00:00:00Z", user: null }];
    return { issue: { identifier: "ENG-1", title: "Fix it", url: "u", description: "Do **this**.",
                      comments: { nodes, pageInfo: { hasNextPage: b.variables.after === null, endCursor: "c2" } } } };
  });
  const out = await run(g, "prepare", { vars, item: { id: "linear:uuid-1", data: dataOf(1) }, dir }, { fetch: f });
  assert.deepEqual(out.prepared, { issue: "issue.md", comments: 2 });
  assert.ok(statSync(join(dir, out.prepared.issue)).isFile());   // cue checks t.file() at the commit
  assert.equal(f.calls[0].body.variables.id, "uuid-1");
  const md = readFileSync(join(dir, out.prepared.issue), "utf8");
  assert.match(md, /^# ENG-1: Fix it\n\nu\n\nDo \*\*this\*\*\.\n/);
  assert.ok(md.indexOf("first") < md.indexOf("second"));
  assert.match(md, /### unknown, 2026-11-01/);
});

test("prepare fails when the issue is gone", async () => {
  const f = linear(() => ({ issue: null }));
  await assert.rejects(run(g, "prepare", { vars, item: { id: "linear:uuid-1", data: dataOf(1) } }, { fetch: f }),
    /issue ENG-1 not found/);
});
