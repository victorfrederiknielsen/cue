// Tests for pulls.gate.ts. Run: node --test pulls.test.ts
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { run, fake, type Trigger, type DataOf } from "./.cue/gate.ts";
import g from "./pulls.gate.ts";

const vars = { repos: ["acme/web", "acme/api"] };
const AT = "2026-11-05T10:00:00Z";

type Opts = { action?: string; label?: string; labels?: string[]; state?: string; base?: string; repo?: string; event?: string };
const delivery = (n: number, o: Opts = {}) => ({
  delivery: `d-${n}-${o.action ?? "opened"}`, event: o.event ?? "pull_request", at: AT,
  payload: {
    action: o.action ?? "opened", ...(o.label ? { label: { name: o.label } } : {}),
    pull_request: { number: n, title: `PR ${n}`, html_url: `https://github.com/${o.repo ?? "acme/web"}/pull/${n}`,
                    state: o.state ?? "open", base: { ref: o.base ?? "main" },
                    labels: (o.labels ?? ["needs-agent"]).map(name => ({ name })), user: { login: "ann" } },
    repository: { full_name: o.repo ?? "acme/web" },
  },
});
const hook = (...events: ReturnType<typeof delivery>[]): Trigger => ({ kind: "webhook", at: AT, events });
const sweep: Trigger = { kind: "interval", at: AT };
const listed = (n: number, repo = "acme/web") => ({ number: n, title: `PR ${n}`, url: `https://github.com/${repo}/pull/${n}`,
  state: "OPEN", baseRefName: "main", labels: [{ name: "needs-agent" }, { name: "x" }], author: { login: "bo" } });
const dataOf = (n: number, repo = "acme/web"): DataOf<typeof g> =>
  ({ repo, number: n, url: `https://github.com/${repo}/pull/${n}`, author: "ann" });

const LIST = "gh pr list -R";
const ARGS = "--base main --label needs-agent --state open --limit 200 --json number,title,url,state,baseRefName,labels,author";
const gh = (web: object[] = [], api: object[] = []) =>
  fake.sh({ [`${LIST} acme/web ${ARGS}`]: web, [`${LIST} acme/api ${ARGS}`]: api });

const check = (trigger: Trigger, open: any[] = [], sh = gh()) => run(g, "check", { vars, trigger, open }, { sh });

test("an opened PR with the label is an item; a delivery runs no gh", async () => {
  const sh = gh();
  const out = await check(hook(delivery(5)), [], sh);
  assert.deepEqual(out.items.map(i => [i.id, i.title, i.reopen]), [["pr:acme/web#5", "web#5: PR 5", undefined]]);
  assert.deepEqual(out.items[0].data, dataOf(5));
  assert.deepEqual(sh.calls, []);
});

test("other repos, other bases, other events, and PRs without the label make no item", async () => {
  const out = await check(hook(delivery(1, { repo: "other/x" }), delivery(2, { base: "dev" }),
                               delivery(3, { event: "push" }), delivery(4, { labels: ["bug"] })));
  assert.deepEqual(out.items, []);
});

test("a closed PR and a removed label make the open item gone", async () => {
  const open = [{ id: "pr:acme/web#5", data: dataOf(5) }, { id: "pr:acme/web#6", data: dataOf(6) }, { id: "pr:acme/web#7", data: dataOf(7) }];
  const out = await check(hook(delivery(5, { action: "closed", state: "closed" }),
                               delivery(6, { action: "unlabeled", label: "needs-agent", labels: [] })), open);
  assert.deepEqual(out.gone, ["pr:acme/web#5", "pr:acme/web#6"]);
  assert.equal(out.summary, "0 with needs-agent; 2 gone");
});

test("the last delivery for a PR wins", async () => {
  const off = delivery(5, { action: "unlabeled", label: "needs-agent", labels: [] });
  const on = delivery(5, { action: "labeled", label: "needs-agent" });
  assert.deepEqual((await check(hook(on, off), [{ id: "pr:acme/web#5", data: dataOf(5) }])).gone, ["pr:acme/web#5"]);
  const out = await check(hook(off, on));
  assert.deepEqual(out.items.map(i => [i.id, i.reopen]), [["pr:acme/web#5", true]]);
});

test("a PR that gets the label again, or opens again, is reopened; other actions are not", async () => {
  const out = await check(hook(delivery(1, { action: "labeled", label: "needs-agent" }), delivery(2, { action: "reopened" }),
                               delivery(3, { action: "labeled", label: "bug" }), delivery(4, { action: "synchronize" })));
  assert.deepEqual(out.items.map(i => [i.id, !!i.reopen]),
    [["pr:acme/web#1", true], ["pr:acme/web#2", true], ["pr:acme/web#3", false], ["pr:acme/web#4", false]]);
});

test("the sweep lists each repo; an open item that it does not list is gone", async () => {
  const sh = gh([listed(5)], [listed(9, "acme/api")]);
  const open = [{ id: "pr:acme/web#5", data: dataOf(5) }, { id: "pr:acme/web#6", data: dataOf(6) }];
  const out = await check(sweep, open, sh);
  assert.deepEqual(out.items.map(i => i.id), ["pr:acme/web#5", "pr:acme/api#9"]);
  assert.equal(out.items[1].data.author, "bo");
  assert.deepEqual(out.gone, ["pr:acme/web#6"]);
  assert.deepEqual(sh.calls.map(c => c[4]), ["acme/web", "acme/api"]);
});

test("a webhook check leaves the items that no delivery names", async () => {
  const out = await check(hook(delivery(5)), [{ id: "pr:acme/web#6", data: dataOf(6) }]);
  assert.deepEqual(out.gone, []);
});

test("in a sweep, a delivery that waited is newer than the list", async () => {
  const off = delivery(5, { action: "unlabeled", label: "needs-agent", labels: [] });
  const out = await check({ ...sweep, events: [off] }, [{ id: "pr:acme/web#5", data: dataOf(5) }], gh([listed(5)]));
  assert.deepEqual([out.items, out.gone], [[], ["pr:acme/web#5"]]);
});

test("a stale item is judged by its ID", async () => {
  const stale = [{ id: "pr:acme/web#5", data: { old: 1 } as any, types: "" }, { id: "pr:acme/web#6", data: {} as any, types: "" }];
  const out = await check(sweep, stale, gh([listed(5)]));
  assert.deepEqual(out.gone, ["pr:acme/web#6"]);
});

test("prepare writes the diff as a file in the item folder", async () => {
  const dir = mkdtempSync(join(tmpdir(), "pulls-"));
  const url = "https://github.com/acme/web/pull/5";
  const sh = fake.sh({ [`gh pr view ${url} --json headRefOid`]: { headRefOid: "abc" }, [`gh pr diff ${url}`]: "diff --git a/x b/x\n" });
  const out = await run(g, "prepare", { vars, item: { id: "pr:acme/web#5", data: dataOf(5) }, dir }, { sh });
  assert.deepEqual(out.prepared, { head_sha: "abc", diff: "diff.patch" });
  assert.ok(statSync(join(dir, out.prepared.diff)).isFile());   // cue checks t.file() at the commit
  assert.equal(readFileSync(join(dir, out.prepared.diff), "utf8"), "diff --git a/x b/x\n");
});

test("a failed gh fails prepare with its stderr", async () => {
  const sh = fake.sh({ "gh pr view": fake.fail("GraphQL: Could not resolve to a PullRequest", 1) });
  await assert.rejects(run(g, "prepare", { vars, item: { id: "pr:acme/web#5", data: dataOf(5) }, dir: tmpdir() }, { sh }),
    /exit 1: GraphQL: Could not resolve/);
});
