// Tests for linear.gate.ts. Run: node --test linear.test.ts
// fetch is a fake Linear API; security (the keychain) is a fake sh.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { run, fake, type DataOf } from "./.cue/gate.ts";
import g from "./linear.gate.ts";

const KEY = "lin_api_test";
const vars = { label: "agent", keychain: "cue-linear" };
const sh = () => fake.sh({ "security find-generic-password -s cue-linear -w": KEY + "\n" });

type Call = { auth: string; query: string; variables: any };
type Handler = (c: Call) => unknown;

/** A fake fetch: each request goes to handler, which returns the GraphQL data, or a Response. */
function linear(handler: Handler) {
  const calls: Call[] = [];
  const f = (async (url: string | URL | Request, init?: RequestInit) => {
    assert.equal(String(url), "https://api.linear.app/graphql");
    const { query, variables } = JSON.parse(String(init?.body));
    const call = { auth: (init?.headers as Record<string, string>).Authorization, query, variables };
    calls.push(call);
    const out = handler(call);
    return out instanceof Response ? out : Response.json({ data: out });
  }) as typeof fetch;
  return Object.assign(f, { calls });
}

const issue = (n: number, title = `Issue ${n}`) =>
  ({ id: `uuid-${n}`, identifier: `ENG-${n}`, title, url: `https://linear.app/acme/issue/ENG-${n}`, state: { name: "Todo" }, team: { key: "ENG" } });
const page = (nodes: object[], next: string | null = null) =>
  ({ viewer: { assignedIssues: { nodes, pageInfo: { hasNextPage: next !== null, endCursor: next } } } });
const dataOf = (n: number): DataOf<typeof g> =>
  ({ issue_id: `uuid-${n}`, identifier: `ENG-${n}`, url: `https://linear.app/acme/issue/ENG-${n}`, team: "ENG", state: "Todo" });

const check = (f: typeof fetch, req: { cursor?: unknown; open?: any[] } = {}) => run(g, "check", { vars, ...req }, { sh: sh(), fetch: f });

test("each assigned issue with the label is an item, across pages", async () => {
  const f = linear(c => (c.variables.after === null ? page([issue(1)], "p2") : page([issue(2)])));
  const out = await check(f, { cursor: { seen: ["uuid-1", "uuid-2"] } });
  assert.deepEqual(out.items.map(i => [i.id, i.title]), [["linear:uuid-1", "ENG-1: Issue 1"], ["linear:uuid-2", "ENG-2: Issue 2"]]);
  assert.deepEqual(out.items[0].data, dataOf(1));
  assert.deepEqual(out.cursor, { seen: ["uuid-1", "uuid-2"] });
  assert.equal(f.calls[0].auth, KEY);
  assert.equal(f.calls[0].variables.label, "agent");
  assert.deepEqual(f.calls.map(c => c.variables.after), [null, "p2"]);
});

test("the query asks only for open issues with the label", async () => {
  const f = linear(() => page([]));
  await check(f);
  assert.match(f.calls[0].query, /labels: \{ some: \{ name: \{ eqIgnoreCase: \$label \} \} \}/);
  assert.match(f.calls[0].query, /nin: \["completed", "canceled"\]/);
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
  const stale = [{ id: "linear:uuid-1", data: { old: true } as any, types: "0000" }, { id: "linear:uuid-9", data: {} as any, types: "0000" }];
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

test("an open item is not reopened", async () => {
  const f = linear(() => page([issue(2)]));
  const out = await check(f, { cursor: { seen: [] }, open: [{ id: "linear:uuid-2", data: dataOf(2) }] });
  assert.equal(out.items[0].reopen, undefined);
});

test("a GraphQL error fails the check with its message", async () => {
  const f = linear(() => Response.json({ errors: [{ message: "Authentication required" }] }, { status: 401 }));
  await assert.rejects(check(f), /linear: HTTP 401: Authentication required/);
});

test("a missing keychain item fails the check", async () => {
  const s = fake.sh({ "security find-generic-password": fake.fail("security: SecKeychainSearchCopyNext: The specified item could not be found in the keychain.", 44) });
  await assert.rejects(run(g, "check", { vars }, { sh: s, fetch: linear(() => page([])) }), /exit 44: .*could not be found/);
});

test("prepare writes the description and every comment, oldest first", async () => {
  const dir = mkdtempSync(join(tmpdir(), "linear-"));
  const f = linear(c => {
    const nodes = c.variables.after === null
      ? [{ body: "second", createdAt: "2026-11-02T00:00:00Z", user: { name: "Bo" } }]
      : [{ body: "first", createdAt: "2026-11-01T00:00:00Z", user: null }];
    return { issue: { identifier: "ENG-1", title: "Fix it", url: "u", description: "Do **this**.",
                      comments: { nodes, pageInfo: { hasNextPage: c.variables.after === null, endCursor: "c2" } } } };
  });
  const out = await run(g, "prepare", { vars, item: { id: "linear:uuid-1", data: dataOf(1) }, dir }, { sh: sh(), fetch: f });
  assert.deepEqual(out.prepared, { issue: join(dir, "issue.md"), comments: 2 });
  assert.equal(f.calls[0].variables.id, "uuid-1");
  const md = readFileSync(join(dir, "issue.md"), "utf8");
  assert.match(md, /^# ENG-1: Fix it\n\nu\n\nDo \*\*this\*\*\.\n/);
  assert.ok(md.indexOf("first") < md.indexOf("second"));
  assert.match(md, /### unknown, 2026-11-01/);
});

test("prepare fails when the issue is gone", async () => {
  const f = linear(() => ({ issue: null }));
  await assert.rejects(run(g, "prepare", { vars, item: { id: "linear:uuid-1", data: dataOf(1) } }, { sh: sh(), fetch: f }),
    /issue ENG-1 not found/);
});
