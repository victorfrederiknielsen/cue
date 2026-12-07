// Tests for spec.gate.ts. Run: node --test spec.test.ts
// git is real, against a local origin. The GitHub API is a fake.
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { run, fake, KIT, type DataOf, type FetchCall } from "./.cue/gate.ts";
import g, { MAX_SPEC, slug } from "./spec.gate.ts";
import { marker, parsePlan, parseTask, setStatus, cleanText, waiting } from "./lib.ts";

type Data = DataOf<typeof g>;

const git = (cwd: string, ...args: string[]) => execFileSync("git", args, { cwd, encoding: "utf8" }).trim();
const commit = (cwd: string, msg: string) => {
  git(cwd, "add", "-A");
  git(cwd, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", msg);
};
const task = (id: string, title: string, status: string) =>
  `---\nid: ${id}\ntitle: ${title}\nstatus: ${status}\nassignee: []\nlabels: []\n---\n\n## Description\n\nAbout ${title}.\n`;

let tmp: string, origin: string, clone: string, vars: { repo: string; clone: string; branch: string; remote: string };
beforeEach(() => {
  tmp = mkdtempSync(join(tmpdir(), "spec-"));
  origin = join(tmp, "origin");
  mkdirSync(join(origin, "backlog", "tasks"), { recursive: true });
  git(origin, "init", "-q", "-b", "main");
  writeFileSync(join(origin, "backlog/tasks/cue-1 - First.md"), task("CUE-1", "First idea", "Idea"));
  writeFileSync(join(origin, "backlog/tasks/cue-2 - Second.md"), task("CUE-2", "Second", "Done"));
  writeFileSync(join(origin, "backlog/tasks/readme.txt"), "not a task\n");
  commit(origin, "tasks");
  clone = join(tmp, "clone");
  git(tmp, "clone", "-q", origin, clone);
  vars = { repo: "acme/cue", clone, branch: "main", remote: origin };
});

const sh = () => fake.sh({}, { real: ["git"] });

// The ids of the card.refuses entries that a test has seen ended throw.
const refusedIds = new Set<string>();
/** Awaits a refusal, checks its message against re, and checks that it starts with the declared prefix of id. */
async function refuses(p: Promise<unknown>, re: RegExp, id: string) {
  const e = await p.then(() => null, (x: Error) => x);
  assert.ok(e, "expected a refusal");
  assert.match(e.message, re);
  const r = g.card!.refuses.find(x => x.id === id);
  assert.ok(r, `card.refuses has no entry ${id}`);
  assert.ok(e.message.startsWith(r.prefix), `${JSON.stringify(e.message)} does not start with ${JSON.stringify(r.prefix)}`);
  refusedIds.add(id);
}

async function check(cursor: unknown = null, open: { id: string; data: Data }[] = []) {
  return run(g, "check", { vars, cursor, open }, { sh: sh(), env: {} });
}

// ------------------------------------------------------------------ task files

test("parseTask reads plain, quoted, and missing fields", () => {
  assert.deepEqual(parseTask(task("CUE-1", "Plain", "Idea")), { id: "CUE-1", title: "Plain", status: "Idea", deps: [] });
  assert.deepEqual(parseTask("---\nid: 'CUE-2'\ntitle: 'It''s quoted'\nstatus: \"Ready\"\n---\n"), { id: "CUE-2", title: "It's quoted", status: "Ready", deps: [] });
  // Dependencies: an inline list or a block list; a name that is not a task ID is skipped.
  assert.deepEqual(parseTask("---\nid: CUE-5\ntitle: T\nstatus: Idea\ndependencies: [CUE-4, cue-3, ../x]\n---\n")!.deps, ["CUE-4", "CUE-3"]);
  assert.deepEqual(parseTask("---\nid: CUE-5\ntitle: T\ndependencies:\n  - CUE-4\n  - CUE-4.2\nstatus: Idea\n---\n")!.deps, ["CUE-4", "CUE-4.2"]);
  assert.equal(parseTask("---\nid: CUE-3\ntitle: No status\n---\n"), null);
  assert.equal(parseTask("no frontmatter\nstatus: Idea\n"), null);
  // A status line in the body is not the task's status.
  assert.equal(parseTask("---\nid: CUE-4\ntitle: T\n---\nstatus: Idea\n"), null);
});

test("setStatus changes only the frontmatter status", () => {
  const out = setStatus(task("CUE-1", "T", "Idea") + "status: Idea in the body\n", "Ready");
  assert.match(out, /^---\nid: CUE-1\ntitle: T\nstatus: Ready\n/);
  assert.match(out, /status: Idea in the body\n$/);
  assert.throws(() => setStatus("---\nid: CUE-1\n---\n", "Ready"), /no status line/);
});

test("cleanText drops control, bidi, and zero-width characters", () => {
  assert.equal(cleanText("a‮b​c\u0007d", 80), "abcd");
  assert.equal(cleanText("one\ntwo", 80), "onetwo");
  assert.equal(cleanText("one\ntwo", 80, true), "one\ntwo");
  assert.equal(cleanText("x".repeat(100), 80).length, 80);
});

// ------------------------------------------------------------------ check

test("check reports each Idea task on main, once", async () => {
  const r = await check();
  assert.deepEqual(r.items.map(i => i.id), ["CUE-1:spec"]);
  const d = r.items[0].data;
  assert.equal(d.task, "CUE-1");
  assert.equal(d.title, "First idea");
  assert.equal(d.path, "backlog/tasks/cue-1 - First.md");
  assert.equal(d.base, git(origin, "rev-parse", "HEAD"));
  assert.equal(r.summary, "1 idea");
  // Nothing changed: the gate does not read the tasks again.
  const again = await check(r.cursor);
  assert.equal(again.items.length, 0);
  assert.equal(again.summary, "no change");
});

// A check lists the open work and reads no event as truth, so the trigger kind changes nothing:
// the forwarder, the sweep, and a resync all see the same items (docs/specs/cue-11.2.md).
test("check gives the same items for a resync, a webhook, and an interval trigger", async () => {
  const at = new Date().toISOString();
  const ids = async (trigger: unknown) =>
    (await run(g, "check", { vars, cursor: null, open: [], trigger: trigger as any }, { sh: sh(), env: {} })).items.map(i => i.id);
  assert.deepEqual(await ids({ kind: "resync", at }), ["CUE-1:spec"]);
  assert.deepEqual(await ids({ kind: "webhook", at, events: [{ delivery: "d1", event: "push", at, payload: { ref: "refs/heads/main" } }] }), ["CUE-1:spec"]);
  assert.deepEqual(await ids({ kind: "interval", at }), ["CUE-1:spec"]);
});

test("a task on a branch does not count until it is on main", async () => {
  git(origin, "checkout", "-q", "-b", "feature");
  writeFileSync(join(origin, "backlog/tasks/cue-3 - Branch.md"), task("CUE-3", "On a branch", "Idea"));
  commit(origin, "branch task");
  git(origin, "checkout", "-q", "main");
  const r = await check();
  assert.deepEqual(r.items.map(i => i.id), ["CUE-1:spec"]);
});

test("an open item is gone when its task leaves Idea on main", async () => {
  const first = await check();
  writeFileSync(join(origin, "backlog/tasks/cue-1 - First.md"), task("CUE-1", "First idea", "Ready"));
  commit(origin, "move");
  const r = await check(first.cursor, [{ id: "CUE-1:spec", data: first.items[0].data }]);
  assert.deepEqual(r.items, []);
  assert.deepEqual(r.gone, ["CUE-1:spec"]);
});

test("a repository without backlog/tasks has no ideas", async () => {
  git(origin, "rm", "-q", "-r", "backlog");
  commit(origin, "no backlog");
  const r = await check();
  assert.deepEqual(r.items, []);
  assert.deepEqual(r.cursor, { tree: "none" });
});

test("a task with a bad ID is skipped", async () => {
  writeFileSync(join(origin, "backlog/tasks/x.md"), task("../../etc", "Bad", "Idea"));
  commit(origin, "bad id");
  const r = await check();
  assert.deepEqual(r.items.map(i => i.id), ["CUE-1:spec"]);
});

test("check refuses a repo that is not owner/name", async () => {
  vars.repo = "acme/cue/../x";
  await assert.rejects(check(), /not owner\/name/);
});

// ------------------------------------------------------------------ prepare and ended

async function prepared() {
  const r = await check();
  const it = { id: "CUE-1:spec", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const p = await run(g, "prepare", { vars, item: it, dir }, { sh: sh() });
  return { it, dir, prepared: p.prepared };
}

function github(status = 201) {
  return fake.fetch({
    "POST https://api.github.com/repos/acme/cue/pulls": () => new Response(JSON.stringify({ html_url: "https://github.com/acme/cue/pull/9" }), { status }),
    "https://api.github.com/repos/acme/cue/pulls?state=open&head=acme%3Acue%2Fcue-1-spec": [{ html_url: "https://github.com/acme/cue/pull/8" }],
  });
}

test("prepare checks out the base commit and copies the task", async () => {
  const { dir, prepared: p } = await prepared();
  assert.equal(p.worktree, join(dir, "wt"));
  assert.equal(git(p.worktree, "rev-parse", "HEAD"), git(origin, "rev-parse", "HEAD"));
  assert.match(readFileSync(join(dir, p.task), "utf8"), /status: Idea/);
});

test("ended commits when your git config signs every commit through an agent", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# CUE-1: First idea\n");
  const cfg = join(tmp, "gitconfig");
  writeFileSync(cfg, "[commit]\n\tgpgsign = true\n[gpg]\n\tformat = ssh\n[gpg \"ssh\"]\n\tprogram = /usr/bin/false\n");
  const old = process.env.GIT_CONFIG_GLOBAL;
  process.env.GIT_CONFIG_GLOBAL = cfg;
  try {
    await run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  } finally {
    if (old === undefined) delete process.env.GIT_CONFIG_GLOBAL; else process.env.GIT_CONFIG_GLOBAL = old;
  }
  assert.match(git(origin, "log", "-1", "--format=%s", "cue/cue-1-spec"), /CUE-1/);
});

test("ended commits the spec, moves the task to Ready, pushes, and opens a PR", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# CUE-1: First idea\n\n## Problem\nIt hurts.\n");
  writeFileSync(join(dir, "out/summary.md"), "Adds a spec.‮\n\nTwo lines.");
  writeFileSync(join(dir, "out/notes.txt"), "the run's own notes stay out of git\n");
  const logs: string[] = [];
  const f = github();
  const runs = [{ id: "rat36", status: "done" as const, cost: 1.87, outcome: "Wrote the spec for CUE-1" }];
  await run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir, runs }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: m => logs.push(m) });

  const files = git(origin, "show", "--name-only", "--format=", "cue/cue-1-spec").split("\n").sort();
  assert.deepEqual(files, ["backlog/tasks/cue-1 - First.md", "docs/specs/cue-1.md"]);
  assert.match(git(origin, "show", "cue/cue-1-spec:backlog/tasks/cue-1 - First.md"), /status: Ready/);
  assert.equal(git(origin, "show", "cue/cue-1-spec:docs/specs/cue-1.md"), "# CUE-1: First idea\n\n## Problem\nIt hurts.");
  assert.equal(git(origin, "log", "-1", "--format=%s %an", "cue/cue-1-spec"), "Spec CUE-1: First idea cue");
  assert.equal(git(origin, "rev-parse", "cue/cue-1-spec~1"), it.data.base);

  assert.equal(f.calls.length, 1);
  const call = f.calls[0];
  assert.equal(call.headers.authorization, "Bearer tok");
  assert.equal(call.body.head, "cue/cue-1-spec");
  assert.equal(call.body.base, "main");
  assert.equal(call.body.title, "Spec CUE-1: First idea");
  assert.match(call.body.body, /^## What you need to know\nAdds a spec\.\n\nTwo lines\./);
  assert.match(call.body.body, /## How to answer\n.*moves CUE-1 to Ready/);
  assert.match(call.body.body, /_Written by the cue job spec-draft for item CUE-1:spec · run:rat36 · \$1\.87\._$/);
  assert.deepEqual(logs, ["CUE-1: https://github.com/acme/cue/pull/9"]);
  assert.equal(existsSync(join(dir, "commit")), false);
});

// The kit that the test imports must be KIT 11 or later to send the outcome of a run. Run
// cue gate init in this folder to refresh .cue/gate.ts.
const OUTCOME_KIT = KIT >= 11 ? {} : { skip: ".cue/gate.ts is older than KIT 11; run cue gate init" };

test("ended refuses a run with no outcome, and opens the PR for a run with one", OUTCOME_KIT, async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# CUE-1: First idea\n\n## Problem\nIt hurts.\n");
  const end = (outcome: string, f: ReturnType<typeof github>) =>
    run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir, runs: [{ id: "rat36", status: "done" as const, cost: 1, outcome }] },
      { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  const none = github();
  await assert.rejects(end("", none), /refused: the run's outcome: it has none\. Run cue report summary in the run and retry the item/);
  assert.equal(none.calls.length, 0);
  const some = github();
  await end("Wrote the spec for CUE-1", some);
  assert.equal(some.calls.length, 1);
});

test("a second attempt updates the branch and finds the open PR", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# v1\n");
  await run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  writeFileSync(join(dir, "out/spec.md"), "# v2\n");
  const logs: string[] = [];
  await run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: github(422), env: { CUE_DEV_TOKEN: "tok" }, log: m => logs.push(m) });
  assert.equal(git(origin, "show", "cue/cue-1-spec:docs/specs/cue-1.md"), "# v2");
  assert.deepEqual(logs, ["CUE-1: https://github.com/acme/cue/pull/8"]);
});

/** n non-blank lines, with the title line counted: the title line is added by the caller. */
const longPage = (n: number) => Array.from({ length: n - 1 }, (_, i) => `Decision ${i + 1}.`).join("\n");

test("ended refuses a spec with a 45-line page, and creates no branch", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), `# CUE-1: First idea\n${longPage(45)}\n\n## Build appendix\nDetail.\n`);
  await assert.rejects(
    run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" }, log: () => {} }),
    /decision page has 45 lines/,
  );
  assert.equal(git(origin, "branch", "--list", "cue/cue-1-spec"), "");
});

test("ended accepts a spec with a short page and a long appendix", async () => {
  const { it, dir, prepared: p } = await prepared();
  const detail = Array.from({ length: 200 }, (_, i) => `Detail ${i + 1}.`).join("\n");
  writeFileSync(join(dir, "out/spec.md"), `# CUE-1: First idea\n\n## Decision page\nOne change.\n\n## Build appendix\n${detail}\n`);
  await run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  assert.match(git(origin, "show", "cue/cue-1-spec:docs/specs/cue-1.md"), /Detail 200\./);
});

test("ended does nothing for an item that is not done", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# spec\n");
  for (const reason of ["gone", "dismissed", "stuck", "reopened"] as const) {
    const f = github();
    await run(g, "ended", { vars, item: { ...it, prepared: p }, reason, dir }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" } });
    assert.equal(f.calls.length, 0, reason);
  }
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
});

test("ended opens no PR when the run wrote no spec", async () => {
  const { it, dir, prepared: p } = await prepared();
  const f = github();
  const logs: string[] = [];
  await run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: m => logs.push(m) });
  assert.equal(f.calls.length, 0);
  assert.match(logs[0], /wrote no out\/spec.md/);
});

test("ended refuses a spec that is a symlink or too large", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(tmp, "secret"), "secret\n");
  symlinkSync(join(tmp, "secret"), join(dir, "out/spec.md"));
  const req = { vars, item: { ...it, prepared: p }, reason: "done" as const, dir };
  await assert.rejects(run(g, "ended", req, { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" } }), /not a regular file/);
  execFileSync("rm", [join(dir, "out/spec.md")]);
  writeFileSync(join(dir, "out/spec.md"), "x".repeat(MAX_SPEC + 1));
  await assert.rejects(run(g, "ended", req, { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" } }), /the limit is/);
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
});

test("ended needs CUE_DEV_TOKEN", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# spec\n");
  await assert.rejects(run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: github(), env: {} }), /CUE_DEV_TOKEN is not set/);
});

// ------------------------------------------------------------------ slices

test("slug writes a title as Backlog.md does", () => {
  assert.equal(slug("Revisions on: triage, council & spec PRs"), "Revisions-on-triage-council-spec-PRs");
  assert.equal(slug("¿?"), "slice");
});

test("ended turns each later slice into a task that waits for the one before it", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# CUE-1: slice 1\n");
  mkdirSync(join(dir, "out/slices"));
  writeFileSync(join(dir, "out/slices/2.md"), "# Revisions on documents\n\nThe document jobs get revisions.\n");
  writeFileSync(join(dir, "out/slices/3.md"), "# Third: the rest\n\nEverything else.\n");
  writeFileSync(join(dir, "out/slices/notes.md"), "# not a slice\n");
  const f = github();
  await run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });

  const files = git(origin, "show", "--name-only", "--format=", "cue/cue-1-spec").split("\n").sort();
  assert.deepEqual(files, [
    "backlog/tasks/cue-1 - First.md",
    "backlog/tasks/cue-1.2 - Revisions-on-documents.md",
    "backlog/tasks/cue-1.3 - Third-the-rest.md",
    "docs/specs/cue-1.2/plan.md",
    "docs/specs/cue-1.3/plan.md",
    "docs/specs/cue-1.md",
  ]);
  const t2 = parseTask(git(origin, "show", "cue/cue-1-spec:backlog/tasks/cue-1.2 - Revisions-on-documents.md"))!;
  const t3 = parseTask(git(origin, "show", "cue/cue-1-spec:backlog/tasks/cue-1.3 - Third-the-rest.md"))!;
  assert.deepEqual(t2, { id: "CUE-1.2", title: "Revisions on documents", status: "Idea", deps: ["CUE-1"] });
  assert.deepEqual(t3, { id: "CUE-1.3", title: "Third: the rest", status: "Idea", deps: ["CUE-1.2"] });
  assert.match(git(origin, "show", "cue/cue-1-spec:backlog/tasks/cue-1.2 - Revisions-on-documents.md"), /Slice 2 of CUE-1: First idea\. The approved documents are `docs\/specs\/cue-1\/`[\s\S]*The document jobs get revisions\./);
  // A simple plan: no triage and no council for a slice.
  assert.deepEqual(parsePlan(git(origin, "show", "cue/cue-1-spec:docs/specs/cue-1.2/plan.md")), { size: "simple", stages: [], rounds: 2 });
  const body = f.calls[0].body.body as string;
  assert.match(body, /## Slices\n[\s\S]*- \*\*CUE-1\.2\*\* Revisions on documents: waits for CUE-1 to be Done\.\n- \*\*CUE-1\.3\*\* Third: the rest: waits for CUE-1\.2 to be Done\./);
  assert.match(body, /It also adds 2 slice tasks\./);
});

test("ended refuses a slice whose task already exists, and a slice without a title", async () => {
  writeFileSync(join(origin, "backlog/tasks/cue-1.2 - Taken.md"), task("CUE-1.2", "Taken", "Idea"));
  commit(origin, "taken");
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# spec\n");
  mkdirSync(join(dir, "out/slices"));
  writeFileSync(join(dir, "out/slices/2.md"), "# Two\n");
  const req = { vars, item: { ...it, prepared: p }, reason: "done" as const, dir };
  await refuses(run(g, "ended", req, { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" } }), /CUE-1\.2, which already exists/, "slice");
  writeFileSync(join(dir, "out/slices/2.md"), "no title line\n");
  await assert.rejects(run(g, "ended", req, { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" } }), /needs a first line "# <title>"/);
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
});

test("a task waits until its dependencies are Done on main", async () => {
  writeFileSync(join(origin, "backlog/tasks/cue-3 - Next.md"), "---\nid: CUE-3\ntitle: Next\nstatus: Idea\ndependencies: [CUE-2, CUE-9]\n---\n");
  commit(origin, "next");
  // CUE-2 is Done, but CUE-9 does not exist: CUE-3 waits.
  assert.deepEqual((await check()).items.map(i => i.id), ["CUE-1:spec"]);
  writeFileSync(join(origin, "backlog/tasks/cue-9 - Dep.md"), task("CUE-9", "Dep", "Ready"));
  commit(origin, "dep ready");
  assert.deepEqual((await check()).items.map(i => i.id), ["CUE-1:spec"]);
  writeFileSync(join(origin, "backlog/tasks/cue-9 - Dep.md"), task("CUE-9", "Dep", "Done"));
  commit(origin, "dep done");
  assert.deepEqual((await check()).items.map(i => i.id).sort(), ["CUE-1:spec", "CUE-3:spec"]);
  assert.deepEqual(waiting(parseTask("---\nid: X-1\ntitle: t\nstatus: Idea\ndependencies: [X-2]\n---\n")!, []), ["X-2"]);
});

test("a task that waits for a dependency is in waiting, with on", async () => {
  writeFileSync(join(origin, "backlog/tasks/cue-3 - Next.md"), "---\nid: CUE-3\ntitle: Next\nstatus: Idea\ndependencies: [CUE-2, CUE-9, CUE-8]\n---\n");
  commit(origin, "next");
  const r = await check();
  // CUE-2 is Done; CUE-9 is the first dependency that is not.
  assert.deepEqual(r.waiting, [{ id: "CUE-3:spec", reason: "CUE-9 is not Done", on: "CUE-9" }]);
  // A task whose dependencies are Done gives no entry, and the list is [] so the stored one clears.
  writeFileSync(join(origin, "backlog/tasks/cue-3 - Next.md"), "---\nid: CUE-3\ntitle: Next\nstatus: Idea\ndependencies: [CUE-2]\n---\n");
  commit(origin, "deps done");
  assert.deepEqual((await check()).waiting, []);
});

test("the no-change return of the spec gate has no waiting field", async () => {
  writeFileSync(join(origin, "backlog/tasks/cue-3 - Next.md"), "---\nid: CUE-3\ntitle: Next\nstatus: Idea\ndependencies: [CUE-9]\n---\n");
  commit(origin, "next");
  const first = await check();
  assert.equal(first.waiting?.length, 1);
  const again = await check(first.cursor);
  assert.equal(again.summary, "no change");
  assert.ok(!("waiting" in again), "the reply sends no field, so cue keeps the stored list");
});

test("101 waiting tasks give 100 entries and a count in the summary", async () => {
  for (let i = 0; i < 101; i++) {
    const id = `CUE-${100 + i}`;
    writeFileSync(join(origin, `backlog/tasks/${id.toLowerCase()} - W.md`), `---\nid: ${id}\ntitle: W\nstatus: Idea\ndependencies: [CUE-900]\n---\n`);
  }
  commit(origin, "many");
  const r = await check();
  assert.equal(r.waiting?.length, 100);
  assert.match(r.summary, /1 more waiting tasks not listed/);
});

test("the token never reaches argv", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# spec\n");
  const s = sh();
  await run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: s, fetch: github(), env: { CUE_DEV_TOKEN: "tok-secret" }, log: () => {} });
  assert.ok(s.calls.length > 0);
  for (const argv of s.calls) assert.ok(!argv.join(" ").includes("tok-secret"), argv.join(" "));
});

// ------------------------------------------------------------------ revisions (docs/specs/cue-4.2.md)
// The secrets in these tests are built at run time, so no line of this file looks like one.

const API = "https://api.github.com/repos/acme/cue";
const APP = 77;
const TOK = { CUE_DEV_TOKEN: "tok" };
const CANARY = "CANARY-9e4a21";
const TASK1 = "backlog/tasks/cue-1 - First.md";
const T0 = Date.parse("2026-11-01T00:00:00Z");
const at = (min: number) => new Date(T0 + min * 60000).toISOString();
let cid = 0;
const appComment = (body: string, min: number) => ({
  id: ++cid, body, user: { login: "cue-app[bot]", type: "Bot" }, created_at: at(min), updated_at: at(min), performed_via_github_app: { id: APP },
});
const rvars = () => ({ ...vars, app_id: String(APP) });

/** Makes cue/cue-1-spec as a first run did: the spec, the task at Ready, and a slice task. Returns its head. */
function specBranch(specText = "# CUE-1 spec v1\n"): string {
  git(origin, "checkout", "-q", "-b", "cue/cue-1-spec", "main");
  writeFileSync(join(origin, TASK1), task("CUE-1", "First idea", "Ready"));
  mkdirSync(join(origin, "docs/specs/cue-1.2"), { recursive: true });
  writeFileSync(join(origin, "docs/specs/cue-1.md"), specText);
  writeFileSync(join(origin, "backlog/tasks/cue-1.2 - Second-slice.md"), "---\nid: CUE-1.2\ntitle: 'Second slice'\nstatus: Idea\ndependencies: [CUE-1]\n---\n");
  writeFileSync(join(origin, "docs/specs/cue-1.2/plan.md"), "---\nsize: simple\nstages: []\n---\n");
  commit(origin, "first run");
  git(origin, "checkout", "-q", "main");
  return git(origin, "rev-parse", "cue/cue-1-spec");
}

/** A fake GitHub with state: PR #9 of cue/cue-1-spec, its reviews, comments, and permissions. */
function hub(head: string) {
  const s = {
    pr: { number: 9, title: "Spec CUE-1: First idea", html_url: "https://github.com/acme/cue/pull/9", state: "open", updated_at: at(20),
      labels: [] as { name: string }[], base: { ref: "main" }, head: { ref: "cue/cue-1-spec", sha: head, repo: { full_name: "acme/cue" } } as { ref: string; sha: string; repo: { full_name: string } } },
    list: null as unknown[] | null,
    comments: [appComment(`Request changes on this PR to start a revision.\n\n${marker.on()}`, 0)] as any[],
    reviews: [{ id: 101, state: "CHANGES_REQUESTED", body: `Please tighten the spec. ${CANARY}`, user: { login: "ann", type: "User" }, submitted_at: at(10) }] as any[],
    perms: { ann: "write" } as Record<string, string>,
    posted: [] as string[],
    patched: [] as string[],
    opened: [] as string[],
    f: undefined as unknown as typeof fetch & { calls: FetchCall[] },
  };
  const reply = (v: unknown, code = 200) => new Response(JSON.stringify(v), { status: code });
  const r: Record<string, any> = {
    [`${API}/pulls?state=open&per_page=100`]: () => s.list ?? [s.pr],
    [`${API}/pulls/9`]: () => s.pr,
    [`PATCH ${API}/pulls/9`]: (q: FetchCall) => { s.patched.push(q.body.body); return s.pr; },
    [`${API}/pulls/9/reviews?per_page=100`]: () => s.reviews,
    [`${API}/pulls/9/reviews/101`]: () => s.reviews.find(v => v.id === 101) ?? reply({}, 404),
    [`${API}/pulls/9/reviews/101/comments?per_page=100`]: [],
    [`${API}/issues/9/comments?per_page=100`]: () => s.comments,
    [`POST ${API}/issues/9/comments`]: (q: FetchCall) => {
      s.posted.push(q.body.body);
      const c = appComment(q.body.body, 1000 + s.comments.length);
      s.comments.push(c);
      return reply(c, 201);
    },
    [`${API}/issues/9/events?per_page=100`]: [],
    [`POST ${API}/pulls`]: (q: FetchCall) => { s.opened.push(q.body.body); return s.opened.length > 1 ? reply({}, 422) : reply({ html_url: s.pr.html_url, number: 9 }, 201); },
    [`${API}/pulls?state=open&head=acme%3Acue%2Fcue-1-spec`]: () => [{ html_url: s.pr.html_url, number: 9 }],
  };
  for (const login of ["ann", "bob"]) r[`${API}/collaborators/${login}/permission`] = () => (s.perms[login] ? { role_name: s.perms[login] } : reply({}, 404));
  s.f = fake.fetch(r);
  return s;
}

const rdata = (base: string): Data => ({ task: "CUE-1", title: "First idea", path: TASK1, base, number: 9, review: "101" });

async function specRev(specText?: string) {
  const head = specBranch(specText);
  const s = hub(head);
  const it = { id: "CUE-1:revise@101", data: rdata(git(origin, "rev-parse", "main")) };
  const dir = join(tmp, "rev");
  mkdirSync(join(dir, "out"), { recursive: true });
  const p = (await run(g, "prepare", { vars: rvars(), item: it, dir }, { sh: sh(), env: TOK, fetch: s.f })).prepared;
  const ended = async () => {
    const logs: string[] = [];
    await run(g, "ended", { vars: rvars(), item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: s.f, env: TOK, log: m => logs.push(m) });
    return logs;
  };
  return { head, s, it, dir, p, ended };
}

test("spec check reports a writer's request, also when main did not change, and none without app_id", async () => {
  const head = specBranch();
  const first = await check();
  const s = hub(head);
  const logs: string[] = [];
  const r = await run(g, "check", { vars: rvars(), cursor: first.cursor, open: [] }, { sh: sh(), env: TOK, fetch: s.f, log: m => logs.push(m) });
  assert.deepEqual(r.items.map(i => i.id), ["CUE-1:revise@101"]);
  assert.deepEqual(r.items[0].data, rdata(git(origin, "rev-parse", "main")));
  assert.equal(r.items[0].title, "CUE-1 revise: First idea");
  assert.equal(r.summary, "no change; 1 to revise");
  assert.equal(r.cursor?.revisions?.["9"]?.updated, at(20));
  assert.ok(!JSON.stringify(r).includes(CANARY) && !logs.join("\n").includes(CANARY));
  // The full path reports it beside the spec items.
  const full = await run(g, "check", { vars: rvars(), cursor: null, open: [] }, { sh: sh(), env: TOK, fetch: hub(head).f, log: () => {} });
  assert.deepEqual(full.items.map(i => i.id).sort(), ["CUE-1:revise@101", "CUE-1:spec"]);
  assert.equal(full.summary, "1 idea; 1 to revise");
  // Without app_id: no GitHub call.
  const off = hub(head);
  const r2 = await run(g, "check", { vars, cursor: null, open: [] }, { sh: sh(), env: TOK, fetch: off.f, log: () => {} });
  assert.deepEqual(r2.items.map(i => i.id), ["CUE-1:spec"]);
  assert.equal(off.f.calls.length, 0);
});

test("a spec PR from a fork, onto another base, or without the marker starts nothing", async () => {
  const head = specBranch();
  const cases: [string, (s: ReturnType<typeof hub>) => void][] = [
    ["a fork", s => { s.pr.head.repo = { full_name: "evil/cue" }; }],
    ["another base", s => { s.pr.base = { ref: "release" }; }],
    ["no marker", s => { s.comments = []; }],
    ["a non-writer", s => { s.reviews[0].user = { login: "bob", type: "User" }; s.perms.bob = "read"; }],
    ["a bot", s => { s.reviews[0].user = { login: "renovate[bot]", type: "Bot" }; }],
  ];
  for (const [name, change] of cases) {
    const s = hub(head);
    change(s);
    const r = await run(g, "check", { vars: rvars(), cursor: null, open: [] }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} });
    assert.ok(!r.items.some(i => i.id.includes(":revise@")), name);
    assert.equal(s.posted.length, 0, name);
  }
});

test("an open spec revise item stays after its started marker, and is gone when the PR closes", async () => {
  const head = specBranch();
  const first = await check();
  const open = [{ id: "CUE-1:revise@101", data: rdata(git(origin, "rev-parse", "main")) }];
  for (const cursor of [first.cursor, null]) {
    const s = hub(head);
    s.comments.push(appComment(marker.started("101", 1, "test-1"), 30));
    s.pr.updated_at = at(31);
    const r = await run(g, "check", { vars: rvars(), cursor, open }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} });
    assert.ok(r.items.some(i => i.id === "CUE-1:revise@101"));
    assert.ok(!r.gone.includes("CUE-1:revise@101"));
    s.list = [];
    const r2 = await run(g, "check", { vars: rvars(), cursor, open }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} });
    assert.ok(r2.gone.includes("CUE-1:revise@101"));
  }
  // A full PR list throws, so no open item goes gone.
  const s = hub(head);
  s.list = Array.from({ length: 100 }, (_, i) => ({ ...s.pr, number: 100 + i }));
  await assert.rejects(run(g, "check", { vars: rvars(), cursor: null, open }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} }), /100 PRs/);
});

test("spec prepare posts one started comment, checks out the PR head, and writes revision.md outside wt and out", async () => {
  const { head, s, dir, p } = await specRev();
  assert.equal(p.head, head);
  assert.equal(git(p.worktree, "rev-parse", "HEAD"), head);
  assert.match(readFileSync(join(dir, p.task), "utf8"), /status: Ready/);
  assert.match(readFileSync(join(dir, "revision.md"), "utf8"), /Please tighten the spec\./);
  assert.equal(existsSync(join(p.worktree, "revision.md")), false);
  assert.equal(existsSync(join(dir, "out/revision.md")), false);
  assert.equal(s.posted.length, 1);
  assert.match(s.posted[0], /^Revision 1 of 3 started\./);
});

test("spec ended commits only the spec, never the task or the slices, and lists the slice tasks at the head", async () => {
  const { head, s, dir, p, ended } = await specRev();
  writeFileSync(join(dir, "out/spec.md"), "# CUE-1 spec v2\n");
  writeFileSync(join(dir, "out/changes.md"), "- Answered: tightened.\n");
  // A run that writes a slice or a task: ignored.
  mkdirSync(join(dir, "out/slices"));
  writeFileSync(join(dir, "out/slices/2.md"), "# A new second slice\n");
  writeFileSync(join(dir, "out/task.md"), task("CUE-1", "First idea", "Done"));
  const logs = await ended();
  assert.ok(logs.includes("CUE-1: a revision ignores out/slices/"), logs.join("\n"));
  assert.ok(logs.includes("CUE-1: pushed revision 1 to cue/cue-1-spec"));
  assert.equal(git(origin, "rev-parse", "cue/cue-1-spec~1"), head);
  assert.equal(git(origin, "log", "-1", "--format=%s", "cue/cue-1-spec"), "Revise spec CUE-1, revision 1");
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-1-spec").split("\n"), ["docs/specs/cue-1.md"]);
  assert.match(git(origin, "show", `cue/cue-1-spec:${TASK1}`), /status: Ready/);
  assert.equal(git(origin, "show", "cue/cue-1-spec:backlog/tasks/cue-1.2 - Second-slice.md"), git(origin, "show", `${head}:backlog/tasks/cue-1.2 - Second-slice.md`));
  const body = s.patched[0];
  assert.match(body, /## Slices\n[\s\S]*- \*\*CUE-1\.2\*\* Second slice: waits for CUE-1 to be Done\./);
  assert.match(body, /## Changes since the last revision\nhttps:\/\/github\.com\/acme\/cue\/commit\/[0-9a-f]{40}\n\n- Answered: tightened\.\n\nRevision 1 of 3\./);
  assert.match(body, /It also adds 1 slice task\./);
  assert.match(body, /- To change the spec, request changes, or edit it in this PR first\./);
  assert.match(s.posted[1], /^Revision 1 pushed /);
  for (const text of [...s.posted, body]) assert.ok(!text.includes(CANARY));
});

test("a hand push to the spec branch while the revision ran: one moved comment, no push", async () => {
  const { s, dir, ended } = await specRev();
  writeFileSync(join(dir, "out/spec.md"), "# CUE-1 spec v2\n");
  git(origin, "checkout", "-q", "cue/cue-1-spec");
  writeFileSync(join(origin, "docs/specs/cue-1.md"), "# by hand\n");
  commit(origin, "by hand");
  git(origin, "checkout", "-q", "main");
  const hand = git(origin, "rev-parse", "cue/cue-1-spec");
  await ended();
  assert.equal(git(origin, "rev-parse", "cue/cue-1-spec"), hand);
  assert.equal(s.posted.length, 2);
  assert.match(s.posted[1], /^Revision 1 pushed nothing, because the branch moved while it ran\./);
  assert.equal(s.patched.length, 0);
});

test("a spec revision with no new spec posts no-change, and one with an img tag posts failed", async () => {
  const a = await specRev();
  await a.ended();
  assert.equal(git(origin, "rev-parse", "cue/cue-1-spec"), a.head);
  assert.match(a.s.posted[1], /^Revision 1 ended with no change\./);
  assert.match(a.s.patched[0], /Revision 1 changed no file\./);
  git(origin, "branch", "-D", "cue/cue-1-spec");

  const b = await specRev();
  writeFileSync(join(b.dir, "out/spec.md"), '# v2\n\n<img src="//evil.example/p">\n');
  await refuses(b.ended(), /refused: out\/spec.md: an image loads from a remote host/, "document");
  assert.equal(git(origin, "rev-parse", "cue/cue-1-spec"), b.head);
  assert.equal(b.s.posted.length, 2);
  assert.match(b.s.posted[1], /^Revision 1 failed\./);
});

test("a spec revision with an over-long page posts failed and pushes nothing", async () => {
  const b = await specRev();
  writeFileSync(join(b.dir, "out/spec.md"), `# v2\n\n${longPage(45)}\n## Build appendix\nx\n`);
  await assert.rejects(b.ended(), /refused: the decision page has 45 lines/);
  assert.equal(git(origin, "rev-parse", "cue/cue-1-spec"), b.head);
  assert.equal(b.s.posted.length, 2);
  assert.match(b.s.posted[1], /^Revision 1 failed\./);
});

test("a spec first run refuses a secret in a slice file, and posts the revisions on marker once", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# spec\n");
  mkdirSync(join(dir, "out/slices"));
  writeFileSync(join(dir, "out/slices/2.md"), `# Two\n\nkey ${"sk-ant-" + "z".repeat(20)}\n`);
  const s = hub("c".repeat(40));
  s.comments = [];
  const end = () => run(g, "ended", { vars: rvars(), item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: s.f, env: TOK, log: () => {} });
  await refuses(end(), /refused: the slice file backlog\/tasks\/cue-1\.2 - Two\.md: a line looks like a secret/, "slice-file");
  assert.equal(s.opened.length, 0);
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
  writeFileSync(join(dir, "out/slices/2.md"), "# Two\n\nThe rest.\n");
  await end();
  await end();
  assert.equal(s.posted.length, 1);
  assert.ok(s.posted[0].endsWith(marker.on()));
  assert.match(s.opened[0], /- To change the spec, request changes, or edit it in this PR first\.\n- Request changes to start a revision\./);
});

test("a spec first run refuses a summary with a remote image", async () => {
  const { it, dir, prepared: p } = await prepared();
  writeFileSync(join(dir, "out/spec.md"), "# spec\n");
  writeFileSync(join(dir, "out/summary.md"), "![x](https://evil.example/p.png)\n");
  const f = github();
  await refuses(run(g, "ended", { vars, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: f, env: TOK, log: () => {} }), /refused: out\/summary.md: an image loads from a remote host/, "document");
  assert.equal(f.calls.length, 0);
});

// ------------------------------------------------------------------ the card

test("each card.kinds entry matches its own item IDs, and describe returns the card", () => {
  const ids: Record<string, string> = { spec: "CUE-1:spec", revise: "CUE-1:revise@101" };
  const kinds = g.card!.kinds;
  assert.deepEqual(kinds.map(k => k.name).sort(), Object.keys(ids).sort());
  for (const k of kinds) for (const [name, id] of Object.entries(ids)) assert.equal(new RegExp(k.match).test(id), name === k.name, `${k.name} against ${id}`);
  assert.deepEqual(g.describe().card, g.card);
});

test("every card.refuses entry has a refusal test above", () => {
  // The refusal tests above add each id that they saw ended throw. They run before this test.
  assert.deepEqual([...refusedIds].sort(), g.card!.refuses.map(r => r.id).sort());
});
