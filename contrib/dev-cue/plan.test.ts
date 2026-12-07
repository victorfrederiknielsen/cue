// Tests for triage.gate.ts, council.gate.ts, parsePlan, and spec.gate.ts with vars.plan.
// Run: node --test plan.test.ts. git is real, against a local origin. The GitHub API is a fake.
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { createHash } from "node:crypto";
import { crc32, deflateSync } from "node:zlib";
import { run, fake, KIT, type EndReason, type FetchCall } from "./.cue/gate.ts";
import triage from "./triage.gate.ts";
import council, { PLACEHOLDER, STAGE_WORDS, checkWords, stageLabel } from "./council.gate.ts";
import spec from "./spec.gate.ts";
import { MAX_DOC_IN_BODY, docSection, marker, parsePlan, parseScores, planRule, prBody, readRoundScores, runFooter, scoreTable, setRounds } from "./lib.ts";
import { draftHub, personComment } from "./draft-fake.ts";

const git = (cwd: string, ...args: string[]) => execFileSync("git", args, { cwd, encoding: "utf8" }).trim();
const put = (root: string, path: string, text: string) => {
  mkdirSync(dirname(join(root, path)), { recursive: true });
  writeFileSync(join(root, path), text);
};
const commit = (msg: string) => {
  git(origin, "add", "-A");
  git(origin, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", msg);
};
const task = (id: string, title: string, status: string) => `---\nid: ${id}\ntitle: ${title}\nstatus: ${status}\n---\n\nAbout ${title}.\n`;
const plan = (size: string, stages: string) => `---\nsize: ${size}\nstages: ${stages}\n---\n\n# Plan\n\n## prd\n- product\n`;

let tmp: string, origin: string, clone: string;
let vars: { repo: string; clone: string; branch: string; remote: string };
beforeEach(() => {
  tmp = mkdtempSync(join(tmpdir(), "plan-"));
  origin = join(tmp, "origin");
  mkdirSync(origin);
  git(origin, "init", "-q", "-b", "main");
  put(origin, "backlog/tasks/cue-4 - Linux.md", task("CUE-4", "Support Linux", "Idea"));
  put(origin, "backlog/tasks/cue-5 - Colour.md", task("CUE-5", "Change a colour", "Idea"));
  put(origin, "backlog/tasks/cue-6 - Done.md", task("CUE-6", "Done", "Done"));
  put(origin, "docs/specs/README.md", "# Specs\n");
  commit("tasks");
  clone = join(tmp, "clone");
  git(tmp, "clone", "-q", origin, clone);
  vars = { repo: "acme/cue", clone, branch: "main", remote: origin };
});

const sh = () => fake.sh({}, { real: ["git"] });
const ids = (r: { items: { id: string }[] }) => r.items.map(i => i.id).sort();
const github = (branch: string) => fake.fetch({
  "POST https://api.github.com/repos/acme/cue/pulls": () => new Response(JSON.stringify({ html_url: "https://github.com/acme/cue/pull/9" }), { status: 201 }),
  [`https://api.github.com/repos/acme/cue/pulls?state=open&head=${encodeURIComponent(`acme:${branch}`)}`]: [],
});

// ------------------------------------------------------------------ parsePlan

test("parsePlan reads the size, the stages, and the rounds", () => {
  assert.deepEqual(parsePlan(plan("large", "prd, ux, engineering")), { size: "large", stages: ["prd", "ux", "engineering"], rounds: 2 });
  assert.deepEqual(parsePlan(plan("Simple", "[]")), { size: "simple", stages: [], rounds: 2 });
  assert.deepEqual(parsePlan(plan("medium", "[PRD]")), { size: "medium", stages: ["prd"], rounds: 2 });
  assert.deepEqual(parsePlan("---\nsize: simple\nstages:\n---\n"), { size: "simple", stages: [], rounds: 2 });
  assert.deepEqual(parsePlan("---\nsize: medium\nstages: engineering\nrounds: 1\n---\n"), { size: "medium", stages: ["engineering"], rounds: 1 });
});

test("planRule fits the stages to the size, and limits the rounds", () => {
  const p = (size: "simple" | "medium" | "large", stages: string[], rounds = 2) => ({ size, stages, rounds });
  assert.equal(planRule(p("simple", []), 2), null);
  assert.equal(planRule(p("medium", ["engineering"], 1), 2), null);
  assert.equal(planRule(p("large", ["prd", "engineering"]), 2), null);
  assert.equal(planRule(p("large", ["prd", "ux", "engineering"]), 2), null);
  assert.match(planRule(p("simple", ["prd"]), 2)!, /a simple plan has 0 stages, and this one has 1/);
  assert.match(planRule(p("medium", []), 2)!, /a medium plan has 1 stage, and this one has 0/);
  assert.match(planRule(p("medium", ["prd", "ux"]), 2)!, /a medium plan has 1 stage, and this one has 2/);
  assert.match(planRule(p("large", ["prd"]), 2)!, /a large plan has 2 to 3 stages, and this one has 1/);
  assert.match(planRule(p("large", ["prd", "ux"], 3), 2)!, /rounds is 3; the most is 2/);
  // A simple plan has no council, so its rounds do not count.
  assert.equal(planRule(p("simple", [], 5), 2), null);
});

test("setRounds replaces or adds the rounds line in the frontmatter only", () => {
  assert.match(setRounds("---\nsize: large\nstages: prd, ux\nrounds: 4\n---\nrounds: 4 in the body\n", 2), /^---\nsize: large\nstages: prd, ux\nrounds: 2\n---\nrounds: 4 in the body\n$/);
  assert.match(setRounds("---\nsize: large\nstages: prd, ux\n---\n", 1), /^---\nsize: large\nstages: prd, ux\nrounds: 1\n---\n$/);
});

test("parsePlan refuses a plan without a valid size or stages", () => {
  for (const bad of [
    "no frontmatter",
    "---\nstages: prd\n---\n",
    "---\nsize: huge\nstages: prd\n---\n",
    "---\nsize: large\n---\n",
    plan("large", "prd, prd"),
    plan("large", "../x"),
    plan("large", "a b"),
    plan("large", "plan"),
    plan("large", "build"),
    plan("large", "spec"),
    plan("large", "triage"),
    plan("large", "ux, ux-proto"),
    "---\nsize: large\nstages: prd, ux\nrounds: 0\n---\n",
    "---\nsize: large\nstages: prd, ux\nrounds: many\n---\n",
    "---\nsize: large\nstages: prd, ux\nrounds: 12\n---\n",
  ]) assert.equal(parsePlan(bad), null, bad);
});

test("parseScores reads the SCORES block and skips what is not valid", () => {
  const text = "CHANGES\n- tighten R4\n\nSCORES\ncontainment: 6\n- headless: 4/10\nupgrade : 8\nBad Name: 5\nzero: 0\neleven: 11\ncontainment: 9\n\nlater: 3\n";
  assert.deepEqual([...parseScores(text)], [["containment", 6], ["headless", 4], ["upgrade", 8]]);
  assert.equal(parseScores("no block here\nheadless: 4").size, 0);
});

test("scoreTable shows the mean and the lowest score of each angle per round", async () => {
  const folder = join(tmp, "council");
  mkdirSync(folder);
  writeFileSync(join(folder, "r1-product.md"), "Position.\n\nSCORES\nheadless: 4\ncontainment: 6\n");
  writeFileSync(join(folder, "r1-security.md"), "Position.\n\nSCORES\nheadless: 2\ncontainment: 3\n");
  writeFileSync(join(folder, "r2-product.md"), "APPROVE\n\nSCORES\nheadless: 8\ncontainment: 9\n");
  writeFileSync(join(folder, "r2-security.md"), "CHANGES\n\nSCORES\nheadless: 7\ncontainment: 8\n");
  writeFileSync(join(folder, "notes.md"), "SCORES\nheadless: 1\n");
  writeFileSync(join(folder, "r2-operator.md"), "No scores in this one.\n");
  const t = scoreTable(await readRoundScores(folder));
  assert.equal(t.split("\n").slice(0, 4).join("\n"), [
    "| Angle | Round 1 (the task) | Round 2 |",
    "|---|---|---|",
    "| containment | 4.5 / 3 | 8.5 / 8 |",
    "| headless | 3.0 / 2 | 7.5 / 7 |",
  ].join("\n"));
  assert.match(t, /of product, security\./);
  assert.equal(scoreTable([]), "");
  assert.equal(scoreTable(await readRoundScores(join(tmp, "missing"))), "");
});

test("prBody puts the run's summary under the standard sections, then how to answer", () => {
  const o = { fallback: "The plan.", answer: ["Merge to approve.", "Close to reject."], job: "triage", item: "CUE-4:triage" };
  assert.equal(prBody({ ...o, summary: "" }),
    "## What you need to know\n- The plan.\n\n## How to answer\n- Merge to approve.\n- Close to reject.\n\n_Written by the cue job triage for item CUE-4:triage._");
  // A summary without the first heading gets it.
  assert.match(prBody({ ...o, summary: "- Large." }), /^## What you need to know\n- Large\.\n\n## How to answer/);
  // A summary in the format keeps its sections as written.
  const s = "## What you need to know\n- Large.\n\n## Decisions for you\n1. Ubuntu first?";
  assert.ok(prBody({ ...o, summary: s }).startsWith(s + "\n\n## How to answer"));
  // With runs, the footer names the last run and its cost.
  const runs = [{ id: "rat36", status: "done" as const, cost: 1.87 }];
  assert.ok(prBody({ ...o, summary: "", runs }).endsWith("\n\n_Written by the cue job triage for item CUE-4:triage · run:rat36 · $1.87._"));
  assert.ok(prBody({ ...o, summary: "", runs: [] }).endsWith("_Written by the cue job triage for item CUE-4:triage._"));
});

test("docSection links the document on its branch and shows it in a section that opens", () => {
  const o = { repo: "o/r", branch: "cue/cue-16-ux", path: "docs/specs/cue-16/ux.md" };
  const link = "[`docs/specs/cue-16/ux.md`](https://github.com/o/r/blob/cue/cue-16-ux/docs/specs/cue-16/ux.md) on `cue/cue-16-ux`.";
  assert.deepEqual(docSection({ ...o, doc: "\n# UX\n\nText.\n" }),
    ["## The document", link, "", "<details><summary>Read the document</summary>", "", "# UX\n\nText.", "", "</details>"]);
  // A document over the limit gets the link only.
  assert.deepEqual(docSection({ ...o, doc: "x".repeat(MAX_DOC_IN_BODY + 1) }), ["## The document", `${link} It is too long to show here.`]);
  // prBody puts the section after the summary and before how to answer.
  const body = prBody({ summary: "- Large.", fallback: "", answer: ["Merge."], job: "council-ux", item: "CUE-16:ux", extra: docSection({ ...o, doc: "# UX" }) });
  assert.match(body, /- Large\.\n\n## The document\n.*\n\n<details><summary>Read the document<\/summary>\n\n# UX\n\n<\/details>\n\n## How to answer/);
});

test("runFooter names the last run, its cost, and the total of more than one run", () => {
  assert.equal(runFooter([]), "");
  assert.equal(runFooter([{ id: "rat36", status: "done", cost: 1.87 }]), " · run:rat36 · $1.87");
  assert.equal(runFooter([{ id: "ra", status: "failed", cost: 2.33 }, { id: "rat36", status: "done", cost: 1.87 }]),
    " · run:rat36 · $1.87 · 2 runs, $4.20 in total");
  assert.equal(runFooter([{ id: "ra", status: "failed", cost: null }, { id: "rat36", status: "done", cost: 1.87 }]),
    " · run:rat36 · $1.87 · 2 runs, cost unknown in total");
  assert.equal(runFooter([{ id: "rat36", status: "canceled", cost: null }]), " · run:rat36 · cost unknown");
  assert.equal(runFooter([{ id: "rat36", status: "done", cost: 0 }]), " · run:rat36 · $0.00");
});

test("stageLabel names a stage in a PR title", () => {
  assert.equal(stageLabel("prd"), "PRD");
  assert.equal(stageLabel("ux"), "UX");
  assert.equal(stageLabel("engineering"), "Engineering");
});

// ------------------------------------------------------------------ triage

test("triage reports each Idea task without a plan", async () => {
  put(origin, "docs/specs/cue-5/plan.md", plan("simple", "[]"));
  commit("cue-5 planned");
  const r = await run(triage, "check", { vars, cursor: null, open: [] }, { sh: sh(), env: {} });
  assert.deepEqual(ids(r), ["CUE-4:triage"]);
  assert.equal(r.items[0].data.base, git(origin, "rev-parse", "HEAD"));
  // The key is the task, so two tasks may run at once, and one task's runs never overlap.
  assert.equal(r.items[0].key, "CUE-4");
  // A new plan on main makes the open item gone.
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd"));
  commit("cue-4 planned");
  const r2 = await run(triage, "check", { vars, cursor: r.cursor, open: [{ id: "CUE-4:triage", data: r.items[0].data }] }, { sh: sh(), env: {} });
  assert.deepEqual(r2.items, []);
  assert.deepEqual(r2.gone, ["CUE-4:triage"]);
});

test("triage reopens an Idea task whose file changed since it reported the item", async () => {
  const reopened = (r: { items: { id: string; reopen?: boolean }[] }) => r.items.filter(i => i.reopen).map(i => i.id).sort();
  // A cursor from before the rule has no tasks: the upgrade reopens nothing, and records each task.
  const r1 = await run(triage, "check", { vars, cursor: { tree: "old" }, open: [] }, { sh: sh(), env: {} });
  assert.deepEqual(ids(r1), ["CUE-4:triage", "CUE-5:triage"]);
  assert.deepEqual(reopened(r1), []);
  assert.deepEqual(Object.keys(r1.cursor.tasks).sort(), ["CUE-4", "CUE-5"]);
  // CUE-4's file changes on main, for example after its plan PR was closed. CUE-5's does not.
  put(origin, "backlog/tasks/cue-4 - Linux.md", task("CUE-4", "Support Linux and BSD", "Idea"));
  commit("cue-4 rewritten");
  const r2 = await run(triage, "check", { vars, cursor: r1.cursor, open: [] }, { sh: sh(), env: {} });
  assert.deepEqual(reopened(r2), ["CUE-4:triage"]);
  const it = r2.items.find(i => i.id === "CUE-4:triage")!;
  assert.equal(it.data.title, "Support Linux and BSD");
  assert.equal(it.data.base, git(origin, "rev-parse", "HEAD"));
  assert.match(r2.summary, /1 reopened because the task changed/);
  // Another change on main reopens nothing, because both files are as the cursor saw them.
  put(origin, "docs/specs/notes.md", "notes\n");
  commit("notes");
  const r3 = await run(triage, "check", { vars, cursor: r2.cursor, open: [] }, { sh: sh(), env: {} });
  assert.deepEqual(reopened(r3), []);
  // A task with a plan on main leaves the cursor.
  put(origin, "docs/specs/cue-5/plan.md", plan("simple", "[]"));
  commit("cue-5 planned");
  const r4 = await run(triage, "check", { vars, cursor: r3.cursor, open: [] }, { sh: sh(), env: {} });
  assert.deepEqual(Object.keys(r4.cursor.tasks), ["CUE-4"]);
  assert.deepEqual(reopened(r4), []);
});

async function triaged(planText: string | null) {
  const r = await run(triage, "check", { vars, cursor: null, open: [] }, { sh: sh(), env: {} });
  const it = { id: "CUE-4:triage", data: r.items.find(i => i.id === "CUE-4:triage")!.data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const p = (await run(triage, "prepare", { vars, item: it, dir }, { sh: sh() })).prepared;
  if (planText !== null) writeFileSync(join(dir, "out/plan.md"), planText);
  writeFileSync(join(dir, "out/summary.md"), "Large: Linux touches the sandbox.");
  return { req: { vars, item: { ...it, prepared: p }, reason: "done" as const, dir }, dir };
}

test("triage ended commits the plan and opens a PR; the task stays Idea", async () => {
  const { req } = await triaged(plan("large", "prd, ux, engineering"));
  const f = github("cue/cue-4-triage");
  const logs: string[] = [];
  const runs = [{ id: "rat36", status: "done" as const, cost: 0.42, outcome: "Planned CUE-4 as large" }];
  await run(triage, "ended", { ...req, runs }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: m => logs.push(m) });
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-triage").split("\n"), ["docs/specs/cue-4/plan.md"]);
  assert.match(git(origin, "show", "cue/cue-4-triage:backlog/tasks/cue-4 - Linux.md"), /status: Idea/);
  assert.equal(git(origin, "log", "-1", "--format=%s|%an", "cue/cue-4-triage"), "Plan CUE-4: Support Linux|cue");
  assert.equal(f.calls[0].body.title, "Plan CUE-4: Support Linux");
  assert.match(f.calls[0].body.body, /Size: large\. Route: prd → ux → engineering → spec\./);
  assert.match(f.calls[0].body.body, /_Written by the cue job triage for item CUE-4:triage · run:rat36 · \$0\.42\._$/);
  assert.deepEqual(logs, ["CUE-4: https://github.com/acme/cue/pull/9"]);
});

// The kit that the test imports must be KIT 11 or later to send the outcome of a run. Run
// cue gate init in this folder to refresh .cue/gate.ts.
const OUTCOME_KIT = KIT >= 11 ? {} : { skip: ".cue/gate.ts is older than KIT 11; run cue gate init" };

test("triage ended refuses a run with no outcome, and opens the PR for a run with one", OUTCOME_KIT, async () => {
  const { req } = await triaged(plan("large", "prd, ux, engineering"));
  const end = (outcome: string, f: ReturnType<typeof github>) =>
    run(triage, "ended", { ...req, runs: [{ id: "rat36", status: "done" as const, cost: 1, outcome }] },
      { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  const none = github("cue/cue-4-triage");
  await assert.rejects(end("", none), /refused: the run's outcome: it has none\. Run cue report summary in the run and retry the item/);
  assert.equal(none.calls.length, 0);
  const some = github("cue/cue-4-triage");
  await end("Planned CUE-4 as large", some);
  assert.equal(some.calls.length, 1);
});

test("council ended refuses a run with no outcome, and opens the PR for a run with one", OUTCOME_KIT, async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  commit("plan");
  const r = await councilCheck("prd");
  const it = { id: "CUE-4:prd", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const p = (await run(council, "prepare", { vars: councilVars("prd"), item: it, dir }, { sh: sh() })).prepared;
  writeFileSync(join(dir, "out/doc.md"), "# CUE-4 PRD: Support Linux\n\nRequirements.\n");
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- Two rounds; all approved.\n");
  const end = (outcome: string, f: ReturnType<typeof github>) =>
    run(council, "ended", { vars: councilVars("prd"), item: { ...it, prepared: p }, reason: "done", dir, runs: [{ id: "rb", status: "done" as const, cost: 1, outcome }] },
      { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  const none = github("cue/cue-4-prd");
  await assert.rejects(end("", none), /refused: the run's outcome: it has none\. Run cue report summary in the run and retry the item/);
  assert.equal(none.calls.length, 0);
  const some = github("cue/cue-4-prd");
  await end("Wrote the PRD for CUE-4", some);
  assert.equal(some.calls.length, 1);
});

test("triage ended refuses a plan that does not parse, or names a stage without a council", async () => {
  for (const [text, why] of [
    ["# just text\n", /needs a frontmatter with size/],
    [plan("large", "prd, legal"), /names legal, which no council job writes/],
  ] as const) {
    const { req } = await triaged(text);
    await assert.rejects(run(triage, "ended", req, { sh: sh(), fetch: github("cue/cue-4-triage"), env: { CUE_DEV_TOKEN: "tok" } }), why);
  }
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
});

test("triage ended refuses a plan whose stages do not fit its size", async () => {
  for (const [text, why] of [
    [plan("simple", "prd"), /a simple plan has 0 stages, and this one has 1/],
    [plan("medium", "prd, engineering"), /a medium plan has 1 stage, and this one has 2/],
    [plan("large", "engineering"), /a large plan has 2 to 3 stages, and this one has 1/],
  ] as const) {
    const { req } = await triaged(text);
    await assert.rejects(run(triage, "ended", req, { sh: sh(), fetch: github("cue/cue-4-triage"), env: { CUE_DEV_TOKEN: "tok" } }), why);
  }
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
});

test("triage ended lowers too many rounds to the job's limit, and the PR says so", async () => {
  const { req } = await triaged("---\nsize: large\nstages: prd, engineering\nrounds: 4\n---\n\n# Plan\n");
  const f = github("cue/cue-4-triage");
  await run(triage, "ended", req, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  assert.match(git(origin, "show", "cue/cue-4-triage:docs/specs/cue-4/plan.md"), /^---\nsize: large\nstages: prd, engineering\nrounds: 2\n---/);
  assert.match(f.calls[0].body.body, /At most 2 rounds per council\./);
  assert.match(f.calls[0].body.body, /The plan asked for 4 rounds; the gate lowered it to 2, the job's limit\./);
  // vars.max_rounds sets the limit.
  const again = await triaged("---\nsize: medium\nstages: engineering\nrounds: 3\n---\n");
  again.req.vars = { ...vars, max_rounds: 1 } as typeof vars;
  await run(triage, "ended", again.req, { sh: sh(), fetch: github("cue/cue-4-triage"), env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  assert.match(git(origin, "show", "cue/cue-4-triage:docs/specs/cue-4/plan.md"), /rounds: 1\n/);
});

test("triage ended takes the stages from vars.stages", async () => {
  const { req } = await triaged(plan("medium", "legal"));
  req.vars = { ...vars, stages: ["legal"] } as typeof vars;
  await run(triage, "ended", req, { sh: sh(), fetch: github("cue/cue-4-triage"), env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  assert.match(git(origin, "show", "cue/cue-4-triage:docs/specs/cue-4/plan.md"), /stages: legal/);
});

test("triage ended opens no PR without a plan, and refuses a symlink", async () => {
  const { req, dir } = await triaged(null);
  const f = github("cue/cue-4-triage");
  const logs: string[] = [];
  await run(triage, "ended", req, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: m => logs.push(m) });
  assert.equal(f.calls.length, 0);
  assert.match(logs[0], /wrote no out\/plan.md/);
  writeFileSync(join(tmp, "secret"), "x\n");
  symlinkSync(join(tmp, "secret"), join(dir, "out/plan.md"));
  await assert.rejects(run(triage, "ended", req, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" } }), /not a regular file/);
});

// ------------------------------------------------------------------ council

const councilVars = (stage: string) => ({ ...vars, stage });
const councilCheck = (stage: string, cursor: unknown = null, open: { id: string; data: any }[] = []) =>
  run(council, "check", { vars: councilVars(stage), cursor, open }, { sh: sh(), env: {} });

test("the councils take a plan's stages in order, each after the one before is on main", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux, engineering"));
  put(origin, "docs/specs/cue-5/plan.md", plan("simple", "[]"));
  commit("plans");
  assert.deepEqual(ids(await councilCheck("prd")), ["CUE-4:prd"]);
  assert.deepEqual(ids(await councilCheck("ux")), []);
  assert.deepEqual(ids(await councilCheck("engineering")), []);

  put(origin, "docs/specs/cue-4/prd.md", "# PRD\n");
  commit("prd approved");
  assert.deepEqual(ids(await councilCheck("prd")), []);
  const ux = await councilCheck("ux");
  assert.deepEqual(ids(ux), ["CUE-4:ux"]);
  assert.equal(ux.items[0].data.stage, "ux");
  assert.equal(ux.items[0].key, "CUE-4");
  // The plan's rounds reach the chair as data: 2 when the plan names none.
  assert.equal(ux.items[0].data.rounds, 2);

  put(origin, "docs/specs/cue-4/ux.md", "# UX\n");
  commit("ux approved");
  assert.deepEqual(ids(await councilCheck("engineering")), ["CUE-4:engineering"]);
});

test("a council gives waiting, with on, for a task that waits for a dependency, and none otherwise", async () => {
  put(origin, "backlog/tasks/cue-7 - Next.md", "---\nid: CUE-7\ntitle: Next\nstatus: Idea\ndependencies: [CUE-6, CUE-8]\n---\n");
  put(origin, "docs/specs/cue-7/plan.md", plan("large", "prd, ux"));
  commit("waiting task");
  const r = await councilCheck("ux");
  assert.deepEqual(ids(r), []);
  assert.deepEqual(r.waiting, [{ id: "CUE-7:ux", reason: "CUE-8 is not Done", on: "CUE-8" }]);
  // CUE-8 is Done: the task no longer waits, and the list is [].
  put(origin, "backlog/tasks/cue-8 - Dep.md", task("CUE-8", "Dep", "Done"));
  commit("dependency done");
  assert.deepEqual((await councilCheck("ux")).waiting, []);
  // The no-change return sends no field, so cue keeps the stored list.
  const first = await councilCheck("ux");
  const again = await councilCheck("ux", first.cursor);
  assert.equal(again.summary, "no change");
  assert.ok(!("waiting" in again));
});

// A check lists the open work and reads no event as truth, so the trigger kind changes nothing
// (docs/specs/cue-11.2.md). A council takes push and pull_request events that it ignores.
test("triage and the councils give the same items for a resync, a webhook, and an interval trigger", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd"));
  commit("plan");
  const at = new Date().toISOString();
  const triggers = [
    { kind: "resync", at },
    { kind: "webhook", at, events: [{ delivery: "d1", event: "push", at, payload: { ref: "refs/heads/main" } }] },
    { kind: "webhook", at, events: [{ delivery: "d2", event: "pull_request", at, payload: { action: "opened" } }] },
    { kind: "interval", at },
  ];
  for (const trigger of triggers) {
    const c = await run(council, "check", { vars: councilVars("prd"), cursor: null, open: [], trigger: trigger as any }, { sh: sh(), env: {} });
    assert.deepEqual(ids(c), ["CUE-4:prd"], trigger.kind);
    const t = await run(triage, "check", { vars, cursor: null, open: [], trigger: trigger as any }, { sh: sh(), env: {} });
    // CUE-4 has a plan, so triage reports only CUE-5, which has none.
    assert.deepEqual(ids(t), ["CUE-5:triage"], trigger.kind);
  }
});

test("a council item is gone when its document reaches main, or the task leaves Idea", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd"));
  commit("plan");
  const first = await councilCheck("prd");
  put(origin, "docs/specs/cue-4/prd.md", "# PRD\n");
  commit("prd");
  const r = await councilCheck("prd", first.cursor, [{ id: "CUE-4:prd", data: first.items[0].data }]);
  assert.deepEqual(r.gone, ["CUE-4:prd"]);
});

// Several gates fetch into one clone. A fetch that lands in the middle of a check must not
// give an item a base commit that is older than the plan that the check read.
test("a council check reads one commit when another fetch moves the branch", async () => {
  const real = sh();
  let moved = false;
  const racing: any = async (s: TemplateStringsArray, ...v: unknown[]) => {
    const r = await real(s, ...v);
    if (!moved && s.join(" ").includes("rev-parse")) {
      moved = true;
      put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd"));
      commit("plan");
      git(clone, "fetch", "-q", "origin");
    }
    return r;
  };
  Object.assign(racing, real);
  const first = await run(council, "check", { vars: councilVars("prd"), cursor: null, open: [] }, { sh: racing, env: {} });
  assert.equal(moved, true);
  assert.deepEqual(ids(first), []);

  const second = await councilCheck("prd");
  assert.deepEqual(ids(second), ["CUE-4:prd"]);
  // The item's base has the plan, so prepare can read it.
  git(clone, "cat-file", "-e", `${second.items[0].data.base}:docs/specs/cue-4/plan.md`);
});

test("a council check reopens a stuck item whose base has no plan, and no other item", async () => {
  const old = git(origin, "rev-parse", "HEAD");
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd"));
  commit("plan");
  const now = git(origin, "rev-parse", "HEAD");
  const data = (base: string) => ({ task: "CUE-4", title: "Support Linux", path: "backlog/tasks/cue-4 - Linux.md", base, stage: "prd", rounds: 2 });
  const check = (status: string, base: string) =>
    run(council, "check", { vars: councilVars("prd"), cursor: null, open: [{ id: "CUE-4:prd", uid: "u1", gen: 1, key: "CUE-4", status, data: data(base), prepared: null } as any] }, { sh: sh(), env: {} });

  const stuckOld = await check("stuck", old);
  assert.equal(stuckOld.items[0].reopen, true);
  assert.equal(stuckOld.items[0].data.base, now);
  assert.match(stuckOld.summary, /1 reopened because the base had no plan/);

  // A stuck item with a good base, and a ready item with an old base, stay as they are.
  assert.equal((await check("stuck", now)).items[0].reopen, undefined);
  assert.equal((await check("ready", old)).items[0].reopen, undefined);
});

test("a plan that does not parse starts no council", async () => {
  put(origin, "docs/specs/cue-4/plan.md", "# no frontmatter\n");
  commit("bad plan");
  assert.deepEqual(ids(await councilCheck("prd")), []);
});

test("check refuses a stage name that is not valid", async () => {
  for (const s of ["../x", "spec", "plan", "Has Space"]) await assert.rejects(councilCheck(s), /not a stage name/, s);
});

test("council prepare copies the plan; ended commits the document and opens a PR", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  commit("plan");
  const r = await councilCheck("prd");
  const it = { id: "CUE-4:prd", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const p = (await run(council, "prepare", { vars: councilVars("prd"), item: it, dir }, { sh: sh() })).prepared;
  assert.equal(p.plan, "plan.md");
  assert.match(execFileSync("cat", [join(dir, "plan.md")], { encoding: "utf8" }), /stages: prd, ux/);

  writeFileSync(join(dir, "out/doc.md"), "# CUE-4 PRD: Support Linux\n\nRequirements.\n");
  const screen = "┌ jobs ─────┐\n│ build   ● │\n└───────────┘";
  writeFileSync(join(dir, "out/summary.md"), `## What you need to know\n- Two rounds; all approved.\n\n## Screenshots\n\`\`\`\n${screen}\n\`\`\`\n`);
  writeFileSync(join(dir, "out/notes-product.md"), "a persona's notes stay out of git\n");
  const f = github("cue/cue-4-prd");
  const runs = [{ id: "ra", status: "failed" as const, cost: 3 }, { id: "rb", status: "done" as const, cost: 2.5, outcome: "Wrote the PRD for CUE-4" }];
  await run(council, "ended", { vars: councilVars("prd"), item: { ...it, prepared: p }, reason: "done", dir, runs }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-prd").split("\n"), ["docs/specs/cue-4/prd.md"]);
  assert.equal(git(origin, "log", "-1", "--format=%s", "cue/cue-4-prd"), "PRD CUE-4: Support Linux");
  const body = f.calls[0].body.body;
  // The run's sections come first, unchanged, with a text capture intact.
  assert.match(body, /^## What you need to know\n- Two rounds; all approved\.\n\n## Screenshots\n```\n┌ jobs/);
  assert.ok(body.includes(screen));
  assert.match(body, /## How to answer\n- Merge to approve the document in `docs\/specs\/cue-4\/prd.md`/);
  assert.match(body, /_Written by the cue job council-prd for item CUE-4:prd · run:rb · \$2\.50 · 2 runs, \$5\.50 in total\._$/);
  // No round files with scores: no score table.
  assert.ok(!body.includes("## Scores"));
});

test("council ended commits an engineering document with a Spikes section, and keeps the spike files out of git", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("medium", "engineering"));
  commit("plan");
  const r = await councilCheck("engineering");
  const it = { id: "CUE-4:engineering", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out/spikes/1"), { recursive: true });
  const script = "echo one\nls -1 /\n";
  const output = "one\nApplications\nbin\n";
  const spike = (out: string) => [
    "## 9. Spikes", "", "### Spike 1", "", "- **Question**: Does the check pass?", "- **Status**: Answered", "- **Script**:", "",
    "```sh", script.trimEnd(), "```", "", "- **Command**: `out/spikes/1/run.sh`", "- **Output**:", "", "```", out.trimEnd(), "```", "",
    "- **Answer**: Yes. The design keeps one check.", "",
  ].join("\n");
  const doc = `# CUE-4 engineering\n\n## 1. Summary\nOne check.\n\n${spike(output)}\n## 10. Open questions\nNone.\n`;
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- Spike 1: Answered.\n");
  writeFileSync(join(dir, "out/spikes/1/run.sh"), script);
  writeFileSync(join(dir, "out/spikes/1/log"), output);
  const req = { vars: councilVars("engineering"), item: { ...it, prepared: null }, reason: "done" as const, dir };
  const env = { CUE_DEV_TOKEN: "tok" };

  // A secret inside a fenced spike output is refused, and nothing is pushed.
  const secret = "ghp_" + "a".repeat(36);
  writeFileSync(join(dir, "out/doc.md"), `# CUE-4 engineering\n\n${spike(`${output}token ${secret}\n`)}`);
  const f0 = github("cue/cue-4-engineering");
  await assert.rejects(run(council, "ended", req, { sh: sh(), fetch: f0, env, log: () => {} }), /refused: out\/doc\.md: a line looks like a secret/);
  assert.equal(f0.calls.length, 0);

  // A document over the size limit is refused, also when most of it is a fenced block.
  const big = Array.from({ length: 9000 }, (_, i) => `line ${i} of the spike output`).join("\n");
  writeFileSync(join(dir, "out/doc.md"), `# CUE-4 engineering\n\n${spike(big)}`);
  const f1 = github("cue/cue-4-engineering");
  await assert.rejects(run(council, "ended", req, { sh: sh(), fetch: f1, env, log: () => {} }), /the limit is/);
  assert.equal(f1.calls.length, 0);

  // A good document is committed alone, with its text intact.
  writeFileSync(join(dir, "out/doc.md"), doc);
  const f = github("cue/cue-4-engineering");
  await run(council, "ended", req, { sh: sh(), fetch: f, env, log: () => {} });
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-engineering").split("\n"), ["docs/specs/cue-4/engineering.md"]);
  assert.equal(git(origin, "show", "cue/cue-4-engineering:docs/specs/cue-4/engineering.md") + "\n", doc);
  assert.equal(git(origin, "log", "-1", "--format=%s", "cue/cue-4-engineering"), "Engineering CUE-4: Support Linux");
  assert.equal(f.calls.length, 1);
  assert.match(f.calls[0].body.body, /docs\/specs\/cue-4\/engineering\.md/);
});

test("council ended puts the score table from the round files in the PR", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  commit("plan");
  const r = await councilCheck("prd");
  const it = { id: "CUE-4:prd", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out/council"), { recursive: true });
  writeFileSync(join(dir, "out/doc.md"), "# PRD\n");
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- Done.\n\n## Details\nmore");
  writeFileSync(join(dir, "out/council/r1-product.md"), "pos\n\nSCORES\nheadless: 3\n");
  writeFileSync(join(dir, "out/council/r2-product.md"), "APPROVE\n\nSCORES\nheadless: 8\n");
  const f = github("cue/cue-4-prd");
  await run(council, "ended", { vars: councilVars("prd"), item: { ...it, prepared: null }, reason: "done", dir }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  const body = f.calls[0].body.body as string;
  assert.match(body, /## Scores\n\| Angle \| Round 1 \(the task\) \| Round 2 \|\n\|---\|---\|---\|\n\| headless \| 3\.0 \/ 3 \| 8\.0 \/ 8 \|/);
  // The round files stay out of git.
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-prd").split("\n"), ["docs/specs/cue-4/prd.md"]);
});

test("council ended opens no PR without a document, and needs the token", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd"));
  commit("plan");
  const r = await councilCheck("prd");
  const it = { id: "CUE-4:prd", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const req = { vars: councilVars("prd"), item: { ...it, prepared: null }, reason: "done" as const, dir };
  const f = github("cue/cue-4-prd");
  await run(council, "ended", req, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  assert.equal(f.calls.length, 0);
  writeFileSync(join(dir, "out/doc.md"), "# doc\n");
  await assert.rejects(run(council, "ended", req, { sh: sh(), fetch: f, env: {} }), /CUE_DEV_TOKEN is not set/);
});

// ------------------------------------------------------------------ word limits of stage documents (docs/specs/cue-35.2.md)

/** n words of prose. */
const words = (n: number) => Array.from({ length: n }, () => "w").join(" ");

test("council ended refuses a prd over 1500 words, with counts only, and pushes nothing", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd"));
  commit("plan");
  const r = await councilCheck("prd");
  const it = { id: "CUE-4:prd", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const req = { vars: councilVars("prd"), item: { ...it, prepared: null }, reason: "done" as const, dir };
  const env = { CUE_DEV_TOKEN: "tok" };

  writeFileSync(join(dir, "out/doc.md"), `secretword ${words(1500)}\n`);
  const f = github("cue/cue-4-prd");
  let msg = "";
  await assert.rejects(run(council, "ended", req, { sh: sh(), fetch: f, env, log: () => {} }), (e: Error) => {
    msg = e.message;
    return /the prd document has 1501 words; the limit is 1500\. Fenced blocks do not count\. Cut the prose\. Fix .*doc\.md and retry the item/.test(msg);
  });
  assert.ok(!msg.includes("secretword"));
  assert.equal(f.calls.length, 0);
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");

  // Exactly 1500 words passes.
  writeFileSync(join(dir, "out/doc.md"), `${words(1500)}\n`);
  await run(council, "ended", req, { sh: sh(), fetch: f, env, log: () => {} });
  assert.equal(f.calls.length, 1);
});

test("council ended does not count the fenced blocks of an engineering document", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("medium", "engineering"));
  commit("plan");
  const r = await councilCheck("engineering");
  const it = { id: "CUE-4:engineering", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const req = { vars: councilVars("engineering"), item: { ...it, prepared: null }, reason: "done" as const, dir };
  const env = { CUE_DEV_TOKEN: "tok" };
  writeFileSync(join(dir, "out/doc.md"), `${words(2500)}\n\n\`\`\`\n${words(3000)}\n\`\`\`\n`);
  const f = github("cue/cue-4-engineering");
  await run(council, "ended", req, { sh: sh(), fetch: f, env, log: () => {} });
  assert.equal(f.calls.length, 1);
});

test("checkWords has no limit for a stage that has no entry, and names the stage and counts", () => {
  assert.equal(checkWords("other", words(5000)), null);
  assert.equal(checkWords("toString", words(5000)), null);
  assert.equal(checkWords("ux", words(2000)), null);
  assert.equal(checkWords("ux", words(2001)), "the ux document has 2001 words; the limit is 2000. Fenced blocks do not count. Cut the prose");
  assert.deepEqual(STAGE_WORDS, { prd: 1500, ux: 2000, engineering: 2500 });
});

test("council ended refuses an over-limit document before the prototype is pushed", async () => {
  const { dir, proto, endedRaw } = await protoItem();
  put(proto, "main.go", "package main\n\nfunc main() { mock() }\n");
  put(proto, "mock.go", "package main\n\nfunc mock() {}\n");
  writeFileSync(join(dir, "out/doc.md"), `${words(2001)}\n`);
  const f = github("cue/cue-4-ux");
  await assert.rejects(endedRaw(f), /the ux document has 2001 words; the limit is 2000/);
  assert.equal(f.calls.length, 0);
  assert.equal(protoBranch(), "");
});

// ------------------------------------------------------------------ screen images (docs/specs/cue-21.md)

/** A small PNG with the chunks that checkShot reads. The pixels are not real: the gate decodes nothing. */
function shotPng(w: number, h: number): Buffer {
  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const body = Buffer.concat([Buffer.from(type, "latin1"), data]);
    const c = Buffer.alloc(4);
    c.writeUInt32BE(crc32(body));
    return Buffer.concat([len, body, c]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr[8] = 8;
  ihdr[9] = 2;
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk("IHDR", ihdr), chunk("IDAT", deflateSync(Buffer.alloc(64))), chunk("IEND", Buffer.alloc(0)),
  ]);
}
const SCREEN_PNGS: Record<string, Buffer> = { "80": shotPng(720, 432), "100": shotPng(900, 540) };

/** A fake `cue` that renders every screen to the PNG of its size; git is real. */
const cueShot = (o: { probe?: boolean } = {}) => fake.sh({
  ...(o.probe === false ? {} : { "cue shot --probe": "shot-1\n" }),
  "cue shot --cols": argv => {
    writeFileSync(argv[argv.indexOf("--out") + 1], SCREEN_PNGS[argv[argv.indexOf("--cols") + 1]]);
    return "";
  },
}, { real: ["git"] });

async function uxItem(doc: string, rounds: Record<number, string>) {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "ux"));
  if (git(origin, "status", "--porcelain")) commit("plan");
  const r = await councilCheck("ux");
  const it = { id: "CUE-4:ux", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out/screens"), { recursive: true });
  for (const [n, text] of Object.entries(rounds)) writeFileSync(join(dir, `out/screens/round-${n}.ans`), text);
  writeFileSync(join(dir, "out/doc.md"), doc);
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- A new screen.\n");
  const ended = (sh: ReturnType<typeof fake.sh>, f = github("cue/cue-4-ux"), logs: string[] = []) =>
    run(council, "ended", { vars: councilVars("ux"), item: { ...it, prepared: null }, reason: "done", dir }, { sh, fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: m => logs.push(m) }).then(() => f);
  return { dir, ended };
}

test("council ux ended commits the last round's images and their ANSI text, and the document links them", async () => {
  const doc = "# CUE-4 UX\n\n## Screens\n\n![Jobs](screens/1.png)\n\n![Detail](screens/2.png)\n";
  const { ended } = await uxItem(doc, {
    1: "--- Old\nold\n",
    2: "--- Jobs\n\x1b[31m●\x1b[0m build\n--- Detail [100x30]\nrow\n",
  });
  const f = await ended(cueShot());
  const names = git(origin, "show", "--name-only", "--format=", "cue/cue-4-ux").split("\n").sort();
  assert.deepEqual(names, [
    "docs/specs/cue-4/screens/1.ans", "docs/specs/cue-4/screens/1.png", "docs/specs/cue-4/screens/2.ans", "docs/specs/cue-4/screens/2.png", "docs/specs/cue-4/ux.md",
  ]);
  const blob = (p: string) => execFileSync("git", ["show", `cue/cue-4-ux:${p}`], { cwd: origin });
  const sha = (b: Buffer) => createHash("sha256").update(b).digest("hex");
  // The committed blob is the rendered buffer, byte for byte.
  assert.equal(sha(blob("docs/specs/cue-4/screens/1.png")), sha(SCREEN_PNGS["80"]));
  assert.equal(sha(blob("docs/specs/cue-4/screens/2.png")), sha(SCREEN_PNGS["100"]));
  assert.equal(blob("docs/specs/cue-4/screens/1.ans").toString("utf8"), "\x1b[31m●\x1b[0m build\n");
  assert.equal(blob("docs/specs/cue-4/ux.md").toString("utf8"), doc);
  // The PR body shows the document with the images linked on the PR branch, where a relative link does not resolve.
  const body = f.calls[0].body.body as string;
  assert.ok(body.includes("](https://github.com/acme/cue/blob/cue/cue-4-ux/docs/specs/cue-4/screens/1.png?raw=true)"));
  assert.ok(body.includes("](https://github.com/acme/cue/blob/cue/cue-4-ux/docs/specs/cue-4/screens/2.png?raw=true)"));
});

test("council ux ended refuses a document that links an image the gate does not commit", async () => {
  const remote = "!" + "[x](https://" + "evil.example/x.png)";
  for (const link of ["![x](screens/4.png)", "![x](screens/../x.png)", remote, "![x](screens/2.png)", "![x](screens/1.png?raw=true)"]) {
    const { ended } = await uxItem(`# UX\n\n${link}\n`, { 1: "--- Only\nrow\n" });
    const f = github("cue/cue-4-ux");
    await assert.rejects(ended(cueShot(), f), /refused: docs\/specs\/cue-4\/ux\.md: the document (has an image link|links screens\/2\.png)/, link);
    assert.equal(f.calls.length, 0, `${link}: no PR`);
    assert.equal(git(origin, "branch", "--list", "cue/cue-4-ux"), "", `${link}: no branch`);
  }
});

test("council ux ended with an old cue commits the document alone, and refuses a link to an image", async () => {
  const { ended } = await uxItem("# UX\n\nNo images.\n", { 1: "--- Only\nrow\n" });
  // fake.sh has no `cue` reply: the probe fails, as it does for a cue without `cue shot`.
  const logs: string[] = [];
  await ended(fake.sh({}, { real: ["git"] }), github("cue/cue-4-ux"), logs);
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-ux").split("\n"), ["docs/specs/cue-4/ux.md"]);
  assert.ok(logs.some(l => l.includes("cue shot --probe")));
  const again = await uxItem("# UX\n\n![x](screens/1.png)\n", { 1: "--- Only\nrow\n" });
  await assert.rejects(again.ended(fake.sh({}, { real: ["git"] })), /which the gate does not commit/);
});

test("council ux ended without an .ans file reads no image, and the other stages never do", async () => {
  const { ended } = await uxItem("# UX\n\nNo images.\n", {});
  await ended(cueShot());
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-ux").split("\n"), ["docs/specs/cue-4/ux.md"]);
  // The prd stage ignores an .ans file.
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd"));
  commit("prd plan");
  const r = await councilCheck("prd");
  const dir = join(tmp, "item-prd");
  mkdirSync(join(dir, "out/screens"), { recursive: true });
  writeFileSync(join(dir, "out/screens/round-1.ans"), "--- A\nx\n");
  writeFileSync(join(dir, "out/doc.md"), "# PRD\n");
  const sh = cueShot();
  await run(council, "ended", { vars: councilVars("prd"), item: { id: "CUE-4:prd", data: r.items[0].data, prepared: null }, reason: "done", dir }, { sh, fetch: github("cue/cue-4-prd"), env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-prd").split("\n"), ["docs/specs/cue-4/prd.md"]);
  assert.ok(!sh.calls.some(c => c[0] === "cue"), "the prd stage runs no cue shot");
});

// ------------------------------------------------------------------ prototypes

async function protoItem() {
  put(origin, "main.go", "package main\n\nfunc main() {}\n");
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "ux"));
  commit("plan with code");
  const pv = { ...councilVars("ux"), prototype: true };
  const r = await run(council, "check", { vars: pv, cursor: null, open: [] }, { sh: sh(), env: {} });
  const it = { id: "CUE-4:ux", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const p = (await run(council, "prepare", { vars: pv, item: it, dir }, { sh: sh() })).prepared;
  writeFileSync(join(dir, "out/doc.md"), "# CUE-4 UX\n");
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- A new screen.");
  const ended = async () => {
    const f = github("cue/cue-4-ux");
    const logs: string[] = [];
    await run(council, "ended", { vars: pv, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: m => logs.push(m) });
    return { body: f.calls[0].body.body as string, logs };
  };
  const endedRaw = (f: ReturnType<typeof github>) =>
    run(council, "ended", { vars: pv, item: { ...it, prepared: p }, reason: "done", dir }, { sh: sh(), fetch: f, env: { CUE_DEV_TOKEN: "tok" }, log: () => {} });
  return { dir, p, proto: join(dir, "out/proto"), ended, endedRaw };
}
const protoBranch = () => git(origin, "branch", "--list", "cue/cue-4-ux-proto");

test("with vars.prototype, prepare makes a checkout in out/proto", async () => {
  const { dir, p, proto } = await protoItem();
  assert.equal(p.prototype, join(dir, "out/proto"));
  assert.equal(git(proto, "rev-parse", "HEAD"), git(origin, "rev-parse", "main"));
  // Without vars.prototype there is none.
  const r = await councilCheck("ux");
  const dir2 = join(tmp, "item2");
  mkdirSync(join(dir2, "out"), { recursive: true });
  const p2 = (await run(council, "prepare", { vars: councilVars("ux"), item: { id: "CUE-4:ux", data: r.items[0].data }, dir: dir2 }, { sh: sh() })).prepared;
  assert.equal(p2.prototype, undefined);
});

test("ended pushes the prototype to its own branch, and the PR says how to try it", async () => {
  const { dir, proto, ended } = await protoItem();
  put(proto, "main.go", "package main\n\nfunc main() { mock() }\n");
  put(proto, "mock.go", "package main\n\nfunc mock() {}\n");
  writeFileSync(join(dir, "out/proto-run.md"), "Run `go run .` and look at the new screen.\n```\nescape\n```");
  const { body, logs } = await ended();
  // The prototype is on its own branch, from the same base; the document's branch has only the document.
  assert.deepEqual(git(origin, "show", "--name-status", "--format=", "cue/cue-4-ux-proto").split("\n").sort(), ["A\tmock.go", "M\tmain.go"]);
  assert.equal(git(origin, "log", "-1", "--format=%s|%an", "cue/cue-4-ux-proto"), "Prototype for CUE-4 ux (not for merge)|cue");
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-ux").split("\n"), ["docs/specs/cue-4/ux.md"]);
  assert.match(body, /^## What you need to know\n- A new screen\.\n\n## Try the prototype\n/);
  assert.match(body, /git fetch origin cue\/cue-4-ux-proto && git switch --detach FETCH_HEAD/);
  assert.match(body, /Never merge that branch/);
  assert.match(body, /Run `go run \.` and look at the new screen\./);
  // The run's note cannot close the gate's code block.
  assert.ok(!body.includes("```\nescape"));
  assert.ok(logs.includes("CUE-4: pushed the prototype to cue/cue-4-ux-proto"));
});

test("a refused prototype pushes nothing, and the document's PR still opens", async () => {
  const { proto, ended } = await protoItem();
  put(proto, ".github/workflows/x.yml", "on: push\n");
  const { body, logs } = await ended();
  assert.equal(protoBranch(), "");
  assert.match(body, /## Try the prototype\nThe gate refused the prototype: \.github\/workflows\/x\.yml: it is in a path that a run may not change \(CI workflows\)\. To fix: undo the change to this path\. It stays in/);
  assert.ok(logs.some(l => /prototype refused/.test(l)));
  assert.equal(git(origin, "branch", "--list", "cue/cue-4-ux").trim(), "cue/cue-4-ux");
});

test("a prototype with a new symlink is refused", async () => {
  const { proto, ended } = await protoItem();
  symlinkSync("/etc/hosts", join(proto, "hosts"));
  const { body } = await ended();
  assert.equal(protoBranch(), "");
  assert.match(body, /The gate refused the prototype: hosts: it is a symlink that the start commit does not have\. To fix: use a regular file/);
});

test("an unchanged prototype adds no branch and no section", async () => {
  const { ended } = await protoItem();
  const { body } = await ended();
  assert.equal(protoBranch(), "");
  assert.ok(!body.includes("Try the prototype"));
});

// ------------------------------------------------------------------ spec-draft with vars.plan

test("with vars.plan, spec-draft waits for the plan and every stage's document", async () => {
  const check = () => run(spec, "check", { vars: { ...vars, plan: true }, cursor: null, open: [] }, { sh: sh(), env: {} });
  assert.deepEqual(ids(await check()), []);
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  put(origin, "docs/specs/cue-5/plan.md", plan("simple", "[]"));
  commit("plans");
  assert.deepEqual(ids(await check()), ["CUE-5:spec"]);
  put(origin, "docs/specs/cue-4/prd.md", "# PRD\n");
  commit("prd");
  assert.deepEqual(ids(await check()), ["CUE-5:spec"]);
  put(origin, "docs/specs/cue-4/ux.md", "# UX\n");
  commit("ux");
  const both = await check();
  assert.deepEqual(ids(both), ["CUE-4:spec", "CUE-5:spec"]);
  // Each item's key is its task, so the two specs may run at once.
  assert.deepEqual(both.items.map(i => i.key).sort(), ["CUE-4", "CUE-5"]);
  // Without vars.plan, every Idea task counts, as before.
  const plain = await run(spec, "check", { vars, cursor: null, open: [] }, { sh: sh(), env: {} });
  assert.deepEqual(ids(plain), ["CUE-4:spec", "CUE-5:spec"]);
});

test("with vars.plan, a new document on main changes the cursor", async () => {
  const check = (cursor: unknown) => run(spec, "check", { vars: { ...vars, plan: true }, cursor, open: [] }, { sh: sh(), env: {} });
  const first = await check(null);
  put(origin, "docs/specs/cue-5/plan.md", plan("simple", "[]"));
  commit("plan");
  const r = await check(first.cursor);
  assert.notEqual(r.summary, "no change");
  assert.deepEqual(ids(r), ["CUE-5:spec"]);
});

// ------------------------------------------------------------------ revisions (docs/specs/cue-4.2.md)
// The secrets in these tests are built at run time, so no line of this file looks like one.

const API = "https://api.github.com/repos/acme/cue";
const APP = 77;
const TOK = { CUE_DEV_TOKEN: "tok" };
const CANARY = "CANARY-5d1c0b";
const T0 = Date.parse("2026-11-01T00:00:00Z");
const at = (min: number) => new Date(T0 + min * 60000).toISOString();
let cid = 0;
const appComment = (body: string, min: number) => ({
  id: ++cid, body, user: { login: "cue-app[bot]", type: "Bot" }, created_at: at(min), updated_at: at(min), performed_via_github_app: { id: APP },
});
const SECRET = () => "ghp_" + "s".repeat(30);

/** Makes the PR branch from main with files, as a first run did. Returns its head. */
function prBranch(branch: string, files: Record<string, string>): string {
  git(origin, "checkout", "-q", "-b", branch, "main");
  for (const [p, text] of Object.entries(files)) put(origin, p, text);
  commit(`first run on ${branch}`);
  git(origin, "checkout", "-q", "main");
  return git(origin, "rev-parse", branch);
}

/** A fake GitHub with state: PR #9 of branch, its reviews, comments, events, and permissions. */
function hub(branch: string, head: string) {
  const s = {
    pr: { number: 9, title: "Plan CUE-4: Support Linux", html_url: "https://github.com/acme/cue/pull/9", state: "open", updated_at: at(20),
      labels: [] as { name: string }[], base: { ref: "main" }, head: { ref: branch, sha: head, repo: { full_name: "acme/cue" } } } as any,
    list: null as unknown[] | null,
    comments: [appComment(`Request changes on this PR to start a revision.\n\n${marker.on()}`, 0)] as any[],
    reviews: [{ id: 101, state: "CHANGES_REQUESTED", body: `Please add a stage. ${CANARY}`, user: { login: "ann", type: "User" }, submitted_at: at(10) }] as any[],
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
    [`${API}/pulls?state=open&head=${encodeURIComponent(`acme:${branch}`)}`]: () => [{ html_url: s.pr.html_url, number: 9 }],
  };
  for (const login of ["ann", "bob"]) r[`${API}/collaborators/${login}/permission`] = () => (s.perms[login] ? { role_name: s.perms[login] } : reply({}, 404));
  s.f = fake.fetch(r);
  return s;
}

// The triage revision of CUE-4: the plan PR on cue/cue-4-triage.
const TASK4 = "backlog/tasks/cue-4 - Linux.md";
const tvars = () => ({ ...vars, app_id: String(APP) });
const tdata = (base: string) => ({ task: "CUE-4", title: "Support Linux", path: TASK4, base, number: 9, review: "101" });

async function triageRev(planText = plan("large", "prd, ux")) {
  const head = prBranch("cue/cue-4-triage", { "docs/specs/cue-4/plan.md": planText });
  const s = hub("cue/cue-4-triage", head);
  const it = { id: "CUE-4:revise@101", data: tdata(git(origin, "rev-parse", "main")) };
  const dir = join(tmp, "rev");
  mkdirSync(join(dir, "out"), { recursive: true });
  const prepare = () => run(triage, "prepare", { vars: tvars(), item: it, dir }, { sh: sh(), env: TOK, fetch: s.f });
  const ended = async (p: unknown, reason: "done" | "stuck" | "gone" = "done") => {
    const logs: string[] = [];
    await run(triage, "ended", { vars: tvars(), item: { ...it, prepared: p as any }, reason, dir }, { sh: sh(), fetch: s.f, env: TOK, log: m => logs.push(m) });
    return logs;
  };
  return { head, s, it, dir, prepare, ended };
}

test("triage check reports a writer's request, and makes no GitHub call without app_id", async () => {
  const head = prBranch("cue/cue-4-triage", { "docs/specs/cue-4/plan.md": plan("large", "prd, ux") });
  const s = hub("cue/cue-4-triage", head);
  const logs: string[] = [];
  const r = await run(triage, "check", { vars: tvars(), cursor: null, open: [] }, { sh: sh(), env: TOK, fetch: s.f, log: m => logs.push(m) });
  const it = r.items.find(i => i.id === "CUE-4:revise@101");
  assert.deepEqual(it?.data, tdata(git(origin, "rev-parse", "main")));
  assert.equal(it?.title, "CUE-4 revise: Support Linux");
  assert.equal(it?.key, "CUE-4");
  assert.equal(r.summary, "2 to triage; 1 to revise");
  assert.ok(logs.includes("CUE-4 PR #9 review 101 by ann: take (new), revision 1/3"), logs.join("\n"));
  assert.ok(!JSON.stringify(r).includes(CANARY));
  assert.ok(!logs.join("\n").includes(CANARY));

  const g = hub("cue/cue-4-triage", head);
  const off: string[] = [];
  const r2 = await run(triage, "check", { vars, cursor: null, open: [] }, { sh: sh(), env: TOK, fetch: g.f, log: m => off.push(m) });
  assert.ok(!r2.items.some(i => i.id.includes(":revise@")));
  assert.equal(g.f.calls.length, 0);
  assert.deepEqual(off, ["revisions off: no app_id"]);
});

test("triage check finds a request when main did not change, and returns the new cursor", async () => {
  const head = prBranch("cue/cue-4-triage", { "docs/specs/cue-4/plan.md": plan("large", "prd, ux") });
  const first = await run(triage, "check", { vars, cursor: null, open: [] }, { sh: sh(), env: TOK, log: () => {} });
  const s = hub("cue/cue-4-triage", head);
  const r = await run(triage, "check", { vars: tvars(), cursor: first.cursor, open: [] }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} });
  assert.deepEqual(ids(r), ["CUE-4:revise@101"]);
  assert.equal(r.summary, "no change; 1 to revise");
  assert.equal(r.cursor?.tree, first.cursor?.tree);
  assert.equal(r.cursor?.revisions?.["9"]?.updated, at(20));
});

test("an open revise item stays after its started marker, and is gone when the PR closes", async () => {
  const head = prBranch("cue/cue-4-triage", { "docs/specs/cue-4/plan.md": plan("large", "prd, ux") });
  const base = await run(triage, "check", { vars, cursor: null, open: [] }, { sh: sh(), env: TOK, log: () => {} });
  const open = [{ id: "CUE-4:revise@101", data: tdata(git(origin, "rev-parse", "main")) }];
  for (const cursor of [base.cursor, null]) {
    const s = hub("cue/cue-4-triage", head);
    s.comments.push(appComment(marker.started("101", 1, "test-1"), 30));
    s.pr.updated_at = at(31);
    const r = await run(triage, "check", { vars: tvars(), cursor, open }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} });
    assert.ok(r.items.some(i => i.id === "CUE-4:revise@101"), String(cursor));
    assert.ok(!r.gone.includes("CUE-4:revise@101"));
    s.list = [];
    const r2 = await run(triage, "check", { vars: tvars(), cursor, open }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} });
    assert.ok(r2.gone.includes("CUE-4:revise@101"), String(cursor));
  }
});

test("check throws on a PR list of 100, so no open item goes gone", async () => {
  const s = hub("cue/cue-4-triage", "a".repeat(40));
  s.list = Array.from({ length: 100 }, (_, i) => ({ ...s.pr, number: 100 + i }));
  const open = [{ id: "CUE-4:revise@101", data: tdata("b".repeat(40)) }];
  await assert.rejects(run(triage, "check", { vars: tvars(), cursor: null, open }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} }), /the PR list has 100 PRs/);
  await assert.rejects(run(council, "check", { vars: { ...councilVars("prd"), app_id: String(APP) }, cursor: null, open: [] }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} }), /the PR list has 100 PRs/);
});

test("items without number and review still fit the types", async () => {
  const data = { task: "CUE-4", title: "Support Linux", path: TASK4, base: git(origin, "rev-parse", "main") };
  const r = await run(triage, "check", { vars, cursor: null, open: [{ id: "CUE-4:triage", data }] }, { sh: sh(), env: {}, log: () => {} });
  assert.deepEqual(r.gone, []);
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  commit("plan");
  const c = await run(council, "check", { vars: councilVars("prd"), cursor: null, open: [{ id: "CUE-4:prd", data: { ...data, stage: "prd", rounds: 2 } }] }, { sh: sh(), env: {}, log: () => {} });
  assert.deepEqual(c.gone, []);
});

test("triage prepare posts one started comment, checks out the PR head, and writes revision.md outside wt and out", async () => {
  const { head, s, dir, prepare } = await triageRev();
  const p = (await prepare()).prepared;
  assert.equal(p.head, head);
  assert.equal(git(p.worktree, "rev-parse", "HEAD"), head);
  assert.match(readFileSync(join(p.worktree, "docs/specs/cue-4/plan.md"), "utf8"), /stages: prd, ux/);
  assert.match(readFileSync(join(dir, p.task), "utf8"), /id: CUE-4/);
  assert.equal(p.revision, "revision.md");
  assert.match(readFileSync(join(dir, "revision.md"), "utf8"), /Please add a stage\./);
  assert.equal(existsSync(join(p.worktree, "revision.md")), false);
  assert.equal(existsSync(join(dir, "out", "revision.md")), false);
  assert.equal(s.posted.length, 1);
  assert.match(s.posted[0], /^Revision 1 of 3 started\./);
  await prepare();
  assert.equal(s.posted.length, 1);
});

test("triage ended commits only the plan on the head, posts pushed, and updates the PR body", async () => {
  const { head, s, dir, prepare, ended } = await triageRev();
  const p = (await prepare()).prepared;
  writeFileSync(join(dir, "out/plan.md"), plan("large", "prd, ux, engineering"));
  writeFileSync(join(dir, "out/changes.md"), "- Answered: added engineering.\n");
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- Three stages.\n");
  // A run that writes other files, such as a task with a new status: they never reach git.
  writeFileSync(join(dir, "out/task.md"), "---\nid: CUE-4\ntitle: Support Linux\nstatus: Done\n---\n");
  writeFileSync(join(p.worktree, TASK4), "---\nid: CUE-4\ntitle: Support Linux\nstatus: Done\n---\n");
  const logs = await ended(p);
  assert.equal(git(origin, "rev-parse", "cue/cue-4-triage~1"), head);
  assert.equal(git(origin, "log", "-1", "--format=%s|%ae", "cue/cue-4-triage"), "Revise plan CUE-4, revision 1|cue@localhost");
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-triage").split("\n"), ["docs/specs/cue-4/plan.md"]);
  assert.equal(git(origin, "show", `cue/cue-4-triage:${TASK4}`), git(origin, "show", `${head}:${TASK4}`));
  const sha = git(origin, "rev-parse", "cue/cue-4-triage");
  assert.deepEqual(logs, ["CUE-4: pushed revision 1 to cue/cue-4-triage"]);
  assert.equal(s.posted.length, 2);
  assert.ok(s.posted[1].startsWith(`Revision 1 pushed ${sha.slice(0, 12)}.`));
  assert.equal(s.patched.length, 1);
  const body = s.patched[0];
  assert.ok(body.startsWith("## What you need to know\n- Three stages.\n\n## Changes since the last revision\n"
    + `https://github.com/acme/cue/commit/${sha}\n\n- Answered: added engineering.\n\nRevision 1 of 3.\n\n## The document\n`), body);
  // The body shows the revised plan.
  assert.match(body, /<details><summary>Read the document<\/summary>\n\n---\nsize: large\nstages: prd, ux, engineering\n---\n[\s\S]*\n\n<\/details>\n\n## How to answer\n/);
  assert.match(body, /Route: prd → ux → engineering → spec\./);
  assert.match(body, /- To change a stage, a persona, or a round limit, request changes, or edit the plan in this PR first\./);
  assert.match(body, /- Request changes to start a revision\./);
  for (const text of [...s.posted, body, git(origin, "log", "-1", "--format=%B", "cue/cue-4-triage")]) assert.ok(!text.includes(CANARY));

  // A rerun of ended after the push: no second commit, and no second pushed comment.
  await ended(p);
  assert.equal(git(origin, "rev-parse", "cue/cue-4-triage"), sha);
  assert.equal(s.posted.length, 2);
});

test("triage ended refuses a revised plan that does not parse, with one failed comment", async () => {
  const { head, s, dir, prepare, ended } = await triageRev();
  const p = (await prepare()).prepared;
  writeFileSync(join(dir, "out/plan.md"), "# no frontmatter\n");
  await assert.rejects(ended(p), /refused: out\/plan.md needs a frontmatter/);
  assert.equal(git(origin, "rev-parse", "cue/cue-4-triage"), head);
  assert.equal(s.posted.length, 2);
  assert.match(s.posted[1], /^Revision 1 failed\./);
  assert.equal(s.patched.length, 0);
});

test("a triage revision refuses a new secret line, but not one that the plan at the head has", async () => {
  const old = `${plan("large", "prd, ux")}\nkey ${SECRET()}\n`;
  const { head, s, dir, prepare, ended } = await triageRev(old);
  const p = (await prepare()).prepared;
  writeFileSync(join(dir, "out/plan.md"), `${old}\nkey ${"ghp_" + "n".repeat(30)}\n`);
  await assert.rejects(ended(p), /refused: out\/plan.md: a line looks like a secret/);
  assert.equal(git(origin, "rev-parse", "cue/cue-4-triage"), head);
  assert.match(s.posted[1], /^Revision 1 failed\./);
  // The same line as at the head is not refused again. The item ended failed, so a new generation runs.
  const t = await triageRev2(old, "u2");
  writeFileSync(join(t.dir, "out/plan.md"), `${old}\nOne more line.\n`);
  await t.ended(t.p);
  assert.match(git(origin, "show", "cue/cue-4-triage:docs/specs/cue-4/plan.md"), /One more line\./);
});

/** A second item on an existing triage PR branch: another request, its own generation. */
async function triageRev2(_planText: string, uid: string) {
  const head = git(origin, "rev-parse", "cue/cue-4-triage");
  const s = hub("cue/cue-4-triage", head);
  const it = { id: "CUE-4:revise@101", uid, data: tdata(git(origin, "rev-parse", "main")) };
  const dir = join(tmp, `rev-${uid}`);
  mkdirSync(join(dir, "out"), { recursive: true });
  const p = (await run(triage, "prepare", { vars: tvars(), item: it, dir }, { sh: sh(), env: TOK, fetch: s.f })).prepared;
  const ended = (pp: unknown) => run(triage, "ended", { vars: tvars(), item: { ...it, prepared: pp as any }, reason: "done", dir }, { sh: sh(), fetch: s.f, env: TOK, log: () => {} });
  return { s, dir, p, ended };
}

test("a request from a non-writer or a bot starts nothing", async () => {
  const head = prBranch("cue/cue-4-triage", { "docs/specs/cue-4/plan.md": plan("large", "prd, ux") });
  const s = hub("cue/cue-4-triage", head);
  s.perms.bob = "read";
  s.reviews = [
    { id: 101, state: "CHANGES_REQUESTED", body: "x", user: { login: "bob", type: "User" }, submitted_at: at(10) },
    { id: 102, state: "CHANGES_REQUESTED", body: "x", user: { login: "dependabot[bot]", type: "Bot" }, submitted_at: at(10) },
    { id: 103, state: "COMMENTED", body: "x", user: { login: "ann", type: "User" }, submitted_at: at(10) },
    { id: 104, state: "APPROVED", body: "x", user: { login: "ann", type: "User" }, submitted_at: at(10) },
  ];
  const r = await run(triage, "check", { vars: tvars(), cursor: null, open: [] }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} });
  assert.ok(!r.items.some(i => i.id.includes(":revise@")));
  assert.equal(s.posted.length, 0);
});

test("triage ended of a first run posts the revisions on marker once, and names the third answer only when on", async () => {
  const { req } = await triaged(plan("large", "prd, ux"));
  const s = hub("cue/cue-4-triage", "c".repeat(40));
  s.comments = [];
  const end = () => run(triage, "ended", { ...req, vars: tvars() }, { sh: sh(), fetch: s.f, env: TOK, log: () => {} });
  await end();
  assert.equal(s.posted.length, 1);
  assert.ok(s.posted[0].endsWith(marker.on()));
  assert.match(s.opened[0], /- To change a stage, a persona, or a round limit, request changes, or edit the plan in this PR first\.\n- Request changes to start a revision\./);
  await end();
  assert.equal(s.posted.length, 1);
  // Without app_id: today's lines, and no App comment.
  const f = github("cue/cue-4-triage");
  await run(triage, "ended", req, { sh: sh(), fetch: f, env: TOK, log: () => {} });
  assert.match(f.calls[0].body.body, /- Edit the plan in this PR first to change a stage, a persona, or a round limit\.\n- Close to reject the plan\./);
  assert.ok(!f.calls[0].body.body.includes("Request changes"));
});

test("a triage first run refuses a plan or a summary with a secret or a remote image, and opens no PR", async () => {
  for (const [planText, summary, why] of [
    [`${plan("large", "prd, ux")}\nkey ${SECRET()}\n`, "ok", /refused: out\/plan.md: a line looks like a secret\. Fix .*plan\.md and retry the item/],
    [plan("large", "prd, ux"), "![x][r]\n\n[r]: https://evil.example/p.png\n", /refused: out\/summary.md: an image loads from a remote host/],
  ] as const) {
    const { req, dir } = await triaged(planText);
    writeFileSync(join(dir, "out/summary.md"), summary);
    const f = github("cue/cue-4-triage");
    await assert.rejects(run(triage, "ended", req, { sh: sh(), fetch: f, env: TOK, log: () => {} }), why);
    assert.equal(f.calls.length, 0);
  }
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
});

// The council revision of CUE-4's PRD: the PR on cue/cue-4-prd.
const cvars = (stage = "prd", extra: Record<string, unknown> = {}) => ({ ...councilVars(stage), app_id: String(APP), ...extra });

async function councilRev(stage = "prd", extra: Record<string, unknown> = {}) {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  commit("plan");
  const head = prBranch(`cue/cue-4-${stage}`, { [`docs/specs/cue-4/${stage}.md`]: "# PRD v1\n\nRequirements.\n" });
  const s = hub(`cue/cue-4-${stage}`, head);
  s.pr.title = "PRD CUE-4: Support Linux";
  const data = { task: "CUE-4", title: "Support Linux", path: TASK4, base: git(origin, "rev-parse", "main"), stage, number: 9, review: "101" };
  const it = { id: "CUE-4:revise@101", data };
  const dir = join(tmp, "crev");
  mkdirSync(join(dir, "out"), { recursive: true });
  const v = cvars(stage, extra);
  const prepare = () => run(council, "prepare", { vars: v, item: it, dir }, { sh: sh(), env: TOK, fetch: s.f });
  const ended = (p: unknown) => run(council, "ended", { vars: v, item: { ...it, prepared: p as any }, reason: "done", dir }, { sh: sh(), fetch: s.f, env: TOK, log: () => {} });
  return { head, s, dir, data, prepare, ended, v };
}

test("council check takes only its own stage's PRs, never another stage or a prototype branch", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  commit("plan");
  for (const [branch, stage, want] of [["cue/cue-4-prd", "prd", true], ["cue/cue-4-ux", "prd", false], ["cue/cue-4-ux-proto", "ux", false], ["cue/cue-4-ux", "ux", true]] as const) {
    const s = hub(branch, "a".repeat(40));
    const r = await run(council, "check", { vars: cvars(stage), cursor: null, open: [] }, { sh: sh(), env: TOK, fetch: s.f, log: () => {} });
    assert.equal(r.items.some(i => i.id === "CUE-4:revise@101"), want, `${branch} polled by council-${stage}`);
    if (want) {
      const d = r.items.find(i => i.id === "CUE-4:revise@101")!.data;
      assert.equal(d.stage, stage);
      assert.equal(d.rounds, undefined);
    }
  }
});

test("council prepare copies the task and the plan from the head, and makes no prototype", async () => {
  const { head, s, dir, prepare } = await councilRev("ux", { prototype: true });
  const p = (await prepare()).prepared;
  assert.equal(p.head, head);
  assert.equal(git(p.worktree, "rev-parse", "HEAD"), head);
  assert.match(readFileSync(join(dir, p.plan), "utf8"), /stages: prd, ux/);
  assert.equal(p.prototype, undefined);
  assert.equal(existsSync(join(dir, "out/proto")), false);
  assert.equal(s.posted.length, 1);
});

test("council prepare refuses at the limit of 1, and posts one limit comment", async () => {
  const { s, prepare } = await councilRev("prd", { max_revisions: 1 });
  s.comments.push(appComment(marker.started("90", 1, "old-1"), 5));
  await assert.rejects(prepare(), /refused: the revision limit is reached/);
  await assert.rejects(prepare(), /refused/);
  assert.equal(s.posted.length, 1);
  assert.match(s.posted[0], /^This PR has had 1 revisions, the limit\./);
});

test("council ended commits only the document, and builds the score table from the review files", async () => {
  const { head, s, dir, prepare, ended } = await councilRev();
  const p = (await prepare()).prepared;
  writeFileSync(join(dir, "out/doc.md"), "# PRD v2\n\nBetter requirements.\n");
  mkdirSync(join(dir, "out/council"), { recursive: true });
  writeFileSync(join(dir, "out/council/r2-product.md"), "APPROVE\n\nSCORES\nheadless: 8\n");
  writeFileSync(join(dir, "out/council/r2-security.md"), "CHANGES\n\nSCORES\nheadless: 6\n");
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- Better.\n");
  await ended(p);
  assert.equal(git(origin, "rev-parse", "cue/cue-4-prd~1"), head);
  assert.equal(git(origin, "log", "-1", "--format=%s", "cue/cue-4-prd"), "Revise PRD CUE-4, revision 1");
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", "cue/cue-4-prd").split("\n"), ["docs/specs/cue-4/prd.md"]);
  const body = s.patched[0];
  assert.match(body, /## Scores\n\| Angle \| Round 2 \|\n\|---\|---\|\n\| headless \| 7\.0 \/ 6 \|/);
  assert.match(body, /Revision 1 of 3\./);
  assert.match(body, /- To change a decision, request changes, or edit the document in this PR first\./);
  assert.match(s.posted[1], /^Revision 1 pushed /);
});

test("a council revision with vars.prototype pushes no prototype branch", async () => {
  const { s, dir, prepare, ended } = await councilRev("ux", { prototype: true });
  const p = (await prepare()).prepared;
  writeFileSync(join(dir, "out/doc.md"), "# UX v2\n");
  mkdirSync(join(dir, "out/proto"), { recursive: true });
  writeFileSync(join(dir, "out/proto/x.go"), "package x\n");
  await ended(p);
  assert.equal(git(origin, "branch", "--list", "cue/cue-4-ux-proto"), "");
  assert.equal(git(origin, "log", "-1", "--format=%s", "cue/cue-4-ux"), "Revise UX CUE-4, revision 1");
  assert.ok(!s.patched[0].includes("Try the prototype"));
});

test("a council revision refuses a remote image in the document, with one failed comment", async () => {
  const { head, s, dir, prepare, ended } = await councilRev();
  const p = (await prepare()).prepared;
  writeFileSync(join(dir, "out/doc.md"), "# PRD v2\n\n![x](https://evil.example/p.png)\n");
  await assert.rejects(ended(p), /refused: out\/doc.md: an image loads from a remote host/);
  assert.equal(git(origin, "rev-parse", "cue/cue-4-prd"), head);
  assert.equal(s.posted.length, 2);
  assert.match(s.posted[1], /^Revision 1 failed\./);
});

test("a council revision refuses a ux document over 2000 words, with one failed comment", async () => {
  const { head, s, dir, prepare, ended } = await councilRev("ux");
  const p = (await prepare()).prepared;
  writeFileSync(join(dir, "out/doc.md"), `${words(2001)}\n`);
  await assert.rejects(ended(p), /refused: the ux document has 2001 words; the limit is 2000/);
  assert.equal(git(origin, "rev-parse", "cue/cue-4-ux"), head);
  assert.equal(s.posted.length, 2);
  assert.match(s.posted[1], /^Revision 1 failed\./);
});

test("a council first run refuses a remote image, and posts the revisions on marker when it opens the PR", async () => {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  commit("plan");
  const r = await councilCheck("prd");
  const it = { id: "CUE-4:prd", data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  writeFileSync(join(dir, "out/doc.md"), "# PRD\n\n![x](https://evil.example/p.png)\n");
  const s = hub("cue/cue-4-prd", "c".repeat(40));
  s.comments = [];
  const end = () => run(council, "ended", { vars: cvars(), item: { ...it, prepared: null }, reason: "done", dir }, { sh: sh(), fetch: s.f, env: TOK, log: () => {} });
  await assert.rejects(end(), /refused: out\/doc.md: an image loads from a remote host\. Fix .*doc\.md and retry the item/);
  assert.equal(s.opened.length, 0);
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
  writeFileSync(join(dir, "out/doc.md"), "# PRD\n\n![x](docs/a.png)\n");
  await end();
  assert.match(s.opened[0], /- To change a decision, request changes, or edit the document in this PR first\.\n- Request changes to start a revision\./);
  await end();
  assert.equal(s.posted.length, 1);
  assert.ok(s.posted[0].endsWith(marker.on()));
});

// ------------------------------------------------------------------ progress and the draft PR

const DBR = "cue/cue-4-prd";
const DOC = "docs/specs/cue-4/prd.md";
const NOW = new Date("2026-11-01T14:31:00Z");
const STEP_AT = "2026-11-01T14:40:00Z";

/** A council item for CUE-4:prd with a fake GitHub. prog calls the progress hook; end calls ended. */
async function councilDraft() {
  put(origin, "docs/specs/cue-4/plan.md", plan("large", "prd, ux"));
  commit("plan");
  const r = await councilCheck("prd");
  const it = { id: "CUE-4:prd", uid: "i7m2q", gen: 1, data: r.items[0].data };
  const dir = join(tmp, "item");
  mkdirSync(join(dir, "out"), { recursive: true });
  const s = draftHub({ branch: DBR });
  const shell = sh();
  const logs: string[] = [];
  const prog = (o: { status?: string; link?: string; progress?: Record<string, unknown>; attempt?: number; env?: Record<string, string> } = {}, item: any = it) =>
    run(council, "progress", {
      vars: councilVars("prd"), item: { ...item, status: o.status ?? "in_flight", pr_link: o.link ?? "" }, dir, job: "council-prd", run: "r4k9x",
      attempt: o.attempt ?? 1, max_attempts: 3, progress: o.progress as any,
    }, { sh: shell, fetch: s.f, env: o.env ?? TOK, log: m => logs.push(m), now: NOW });
  const end = (reason: EndReason, link = s.url, env: Record<string, string> = TOK) =>
    run(council, "ended", { vars: councilVars("prd"), item: { ...it, prepared: null, pr_link: link }, reason, dir, job: "council-prd", run: "r4k9x" },
      { sh: sh(), fetch: s.f, env, log: m => logs.push(m) });
  const finish = (doc = "# PRD\n\nFinal.\n", summary = "## What you need to know\n- Done.\n") => {
    writeFileSync(join(dir, "out/doc.md"), doc);
    writeFileSync(join(dir, "out/summary.md"), summary);
  };
  return { it, dir, s, shell, logs, prog, end, finish };
}
const step = (seq: number, text: string) => ({ seq, text, at: STEP_AT });

test("the first council progress call pushes the placeholder with an empty lease, and opens a draft", async () => {
  const { s, shell, prog } = await councilDraft();
  const r = await prog({ progress: { text: "Round 1 of 2: writing positions" } });
  assert.equal(r.link, s.url);
  assert.equal(r.gone, undefined);
  assert.equal(git(origin, "show", `${DBR}:${DOC}`), PLACEHOLDER);
  assert.equal(git(origin, "log", "-1", "--format=%an|%ae|%s", DBR), "cue|cue@localhost|PRD CUE-4: Support Linux");
  assert.equal(git(origin, "rev-parse", `${DBR}~1`), git(origin, "rev-parse", "main"));
  assert.ok(shell.calls.some(a => a.includes(`--force-with-lease=refs/heads/${DBR}:`)), "an empty lease");
  assert.ok(!shell.calls.some(a => a.includes("--force")), "no plain force");
  assert.equal(s.opened.length, 1);
  const { body: openBody, ...openRest } = s.opened[0];
  assert.deepEqual(openRest, { title: "PRD CUE-4: Support Linux", head: DBR, base: "main", draft: true });
  assert.equal(openBody, s.patched[0]);
  assert.match(s.opened[0].body, /^\*\*Working\*\* · attempt 1 of 3 · updated 14:31 UTC\n`Round 1 of 2: writing positions`\n/);
  // The body is written once more, after the PR is checked. No comment.
  assert.deepEqual(s.patched, [s.opened[0].body]);
  assert.equal(s.posted.length, 0);
});

test("a council progress call for a branch that exists pushes nothing", async () => {
  const { s, shell, prog } = await councilDraft();
  const head = prBranch(DBR, { [DOC]: "# a person's start\n" });
  const r = await prog();
  assert.equal(r.link, s.url);
  assert.equal(git(origin, "rev-parse", DBR), head);
  assert.ok(!shell.calls.some(a => a.includes("push")));
  assert.equal(s.opened.length, 1);
});

test("a later council progress call only edits the body, and a step makes one comment", async () => {
  const { s, shell, logs, prog } = await councilDraft();
  await prog();
  const pushes = shell.calls.filter(a => a.includes("push")).length;
  const steps = [step(1, "Round 1 of 2 done: 2 of 4 approve; open: does a closed draft stop the run?")];
  const r = await prog({ link: s.url, progress: { text: "Round 2 of 2", steps } });
  assert.equal(r.link, undefined);
  assert.equal(s.opened.length, 1);
  assert.equal(shell.calls.filter(a => a.includes("push")).length, pushes);
  assert.match(s.patched.at(-1)!, /^\*\*Working\*\* · attempt 1 of 3 · updated 14:31 UTC\n`Round 2 of 2`\n/);
  assert.equal(s.posted.length, 1);
  assert.match(s.posted[0], /^\*\*`Round 1 of 2 done: 2 of 4 approve; open: does a closed draft stop the run\?`\*\* · attempt 1 of 3\n\n_cue run r4k9x, council-prd, item CUE-4:prd_\n<!-- cue:progress item=i7m2q-1 seq=1 -->$/);
  // The same step again, as after a restart: no second comment.
  await prog({ link: s.url, progress: { steps } });
  assert.equal(s.posted.length, 1);
  // A step with a secret makes no comment and no log of its text; the next step goes on.
  await prog({ link: s.url, progress: { steps: [step(2, `token ${SECRET()}`), step(3, "Writing the summary")] } });
  assert.equal(s.posted.length, 2);
  assert.match(s.posted[1], /^\*\*`Writing the summary`\*\*/);
  assert.ok(logs.includes("refused: the text looks like a secret"));
  assert.ok(!logs.join("\n").includes("ghp_"));
  assert.ok(!s.patched.concat(s.posted).join("\n").includes("ghp_"));
});

test("council progress comments for Waiting, Unsure, and Stuck, and none for a retry", async () => {
  const { s, prog } = await councilDraft();
  await prog();
  await prog({ link: s.url, status: "waiting", progress: { question: "Is Ubuntu the first Linux target, or Fedora?" } });
  assert.equal(s.posted.length, 1);
  assert.match(s.posted[0], /^\*\*Waiting for you\*\* · The run asks: `Is Ubuntu the first Linux target, or Fedora\?`\nAnswer in cue: press `r` on its inbox row, or run\n`cue reply run:r4k9x --answer item:i7m2q=<text>`/);
  assert.match(s.posted[0], /\n<!-- cue:progress item=i7m2q-1 status=waiting h=[0-9a-f]{8} -->$/);
  assert.match(s.patched.at(-1)!, /^\*\*Waiting for you\*\* · attempt 1 of 3 · updated 14:31 UTC\nThe run asks: `Is Ubuntu/);
  // The same question makes no second comment; a new question makes one.
  await prog({ link: s.url, status: "waiting", progress: { question: "Is Ubuntu the first Linux target, or Fedora?" } });
  assert.equal(s.posted.length, 1);
  await prog({ link: s.url, status: "waiting", progress: { question: "Which Fedora?" } });
  assert.equal(s.posted.length, 2);
  // A retry: the body says Retrying, and there is no comment.
  await prog({ link: s.url, status: "ready", progress: { reason: "the council wrote no out/doc.md", next_at: "2026-11-01T14:55:00Z" } });
  assert.equal(s.posted.length, 2);
  assert.match(s.patched.at(-1)!, /^\*\*Retrying\*\* · attempt 1 of 3 failed · next attempt 14:55 UTC · updated 14:31 UTC\nThe attempt failed: `the council wrote no out\/doc.md`\n/);
  // Stuck and unsure.
  await prog({ link: s.url, status: "stuck", attempt: 3, progress: { reason: "the plan names no ux section" } });
  assert.equal(s.posted.length, 3);
  assert.match(s.posted[2], /^\*\*Stuck\*\* · The attempt failed: `the plan names no ux section`\n.*`cue retry item:i7m2q`.*\n/s);
  assert.match(s.patched.at(-1)!, /^\*\*Stuck\*\* · 3 of 3 attempts failed · updated 14:31 UTC\n/);
  await prog({ link: s.url, status: "unsure" });
  assert.equal(s.posted.length, 4);
  assert.match(s.posted[3], /^\*\*Unsure\*\*\ncue does not know whether the run finished its work\./);
});

test("council progress returns gone for a closed PR, and writes nothing", async () => {
  const { s, prog } = await councilDraft();
  await prog();
  s.pr.state = "closed";
  const patched = s.patched.length;
  const r = await prog({ link: s.url, progress: { steps: [step(1, "x")] } });
  assert.deepEqual(r.gone, ["CUE-4:prd"]);
  assert.equal(r.link, undefined);
  assert.equal(s.patched.length, patched);
  assert.equal(s.posted.length, 0);
  assert.equal(s.opened.length, 1);
});

test("council progress writes only to the PR that is the item's", async () => {
  const { s, prog } = await councilDraft();
  await prog();
  const calls = s.f.calls.length;
  s.pr.head.repo = { full_name: "evil/cue" };
  await assert.rejects(prog({ link: s.url }), /refused: the PR is not the item's/);
  s.pr.head.repo = { full_name: "acme/cue" };
  const after = s.f.calls.length;
  await assert.rejects(prog({ link: "https://github.com/evil/cue/pull/9" }), /refused: the PR is not the item's/);
  assert.equal(s.f.calls.length, after, "a link to another repository makes no call");
  assert.equal(s.patched.length, 1);
  assert.equal(s.posted.length, 0);
  assert.ok(after > calls);
  // No token: the hook throws before it reads or writes.
  await assert.rejects(prog({ env: {} }), /CUE_DEV_TOKEN is not set/);
});

test("council progress returns nothing for a revise item or an old item, and makes no call", async () => {
  const { s, it, prog } = await councilDraft();
  const revise = { ...it, id: "CUE-4:revise@101", data: { ...it.data, number: 9, review: "101" } };
  assert.equal((await prog({ link: s.url }, revise)).link, undefined);
  assert.equal((await prog({ link: s.url }, { ...revise, types: "0123456789abcdef" })).gone, undefined);
  assert.equal((await prog({}, { ...it, types: "0123456789abcdef" })).link, undefined);
  assert.equal(s.f.calls.length, 0);
  assert.equal(git(origin, "branch", "--list", "cue/*"), "");
});

test("council ended for done pushes over the placeholder, writes the final body, and marks the PR ready", async () => {
  const { s, prog, end, finish } = await councilDraft();
  await prog({ progress: { text: "Writing the summary" } });
  finish();
  await end("done");
  assert.equal(git(origin, "show", `${DBR}:${DOC}`), "# PRD\n\nFinal.");
  assert.equal(git(origin, "rev-parse", `${DBR}~1`), git(origin, "rev-parse", "main"), "the final commit replaces the placeholder");
  assert.equal(git(origin, "log", "-1", "--format=%s", DBR), "PRD CUE-4: Support Linux");
  const body = s.patched.at(-1)!;
  assert.match(body, /^## What you need to know\n- Done\.\n\n## The document\n.*\(https:\/\/github\.com\/acme\/cue\/blob\/cue\/cue-4-prd\/docs\/specs\/cue-4\/prd\.md\)/);
  assert.match(body, /<details><summary>Read the document<\/summary>\n\n# PRD\n\nFinal\.\n\n<\/details>\n\n## How to answer\n- Merge to approve the document in `docs\/specs\/cue-4\/prd.md`/);
  assert.match(body, /_Written by the cue job council-prd for item CUE-4:prd\._$/);
  assert.ok(!body.includes("Working"), "no progress text stays in the body");
  assert.equal(s.graphql.length, 1);
  assert.equal(s.pr.draft, false);
  assert.equal(s.opened.length, 1, "no second PR");
  assert.equal(s.closes, 0);
  // A rerun finds a ready PR and cue's own commits: it pushes again and marks nothing.
  await end("done");
  assert.equal(git(origin, "show", `${DBR}:${DOC}`), "# PRD\n\nFinal.");
  assert.equal(s.graphql.length, 1);
  assert.equal(s.opened.length, 1);
});

for (const [reason, text] of [["gone", "The task CUE-4 is gone, so cue stopped the run."], ["dismissed", "You dismissed item `i7m2q` in cue."]] as const) {
  test(`council ended for ${reason} comments once and closes the draft`, async () => {
    const { s, prog, end } = await councilDraft();
    await prog();
    await end(reason);
    assert.equal(s.closes, 1);
    assert.equal(s.posted.length, 1);
    assert.ok(s.posted[0].startsWith(`**Closed** · ${text}`), s.posted[0]);
    assert.ok(s.posted[0].endsWith("\n_cue run r4k9x, council-prd, item CUE-4:prd_\n<!-- cue:progress item=i7m2q-1 closed -->"));
    // The PR is closed now: a rerun writes nothing.
    await end(reason);
    assert.equal(s.closes, 1);
    assert.equal(s.posted.length, 1);
    assert.equal(s.graphql.length, 0);
  });
}

test("council ended writes nothing for a PR that is closed, and for stuck and reopened", async () => {
  const { s, prog, end, finish } = await councilDraft();
  await prog();
  finish();
  const calls = s.f.calls.length;
  await end("stuck");
  await end("reopened");
  assert.equal(s.f.calls.length, calls, "stuck and reopened read and write nothing");
  s.pr.state = "closed";
  const head = git(origin, "rev-parse", DBR);
  for (const reason of ["done", "gone", "dismissed"] as const) await end(reason);
  assert.equal(git(origin, "rev-parse", DBR), head);
  assert.equal(s.posted.length, 0);
  assert.equal(s.closes, 0);
  assert.equal(s.graphql.length, 0);
});

test("council ended closes the draft when the council wrote no document", async () => {
  const { s, prog, end } = await councilDraft();
  await prog();
  const head = git(origin, "rev-parse", DBR);
  await end("done");
  assert.equal(s.closes, 1);
  assert.equal(s.posted.length, 1);
  assert.ok(s.posted[0].startsWith("**Closed** · The council wrote no document."));
  assert.equal(git(origin, "rev-parse", DBR), head, "the placeholder stays");
  assert.equal(s.graphql.length, 0);
});

test("council ended never overwrites a commit that cue did not make", async () => {
  const { s, prog, end, finish } = await councilDraft();
  await prog();
  git(origin, "checkout", "-q", DBR);
  put(origin, "ann.txt", "a person's fix\n");
  commit("a person's push");
  const ann = git(origin, "rev-parse", "HEAD");
  git(origin, "checkout", "-q", "main");
  finish();
  await assert.rejects(end("done"), (e: Error) => e.message === `refused: the branch has commits that cue did not make: ${ann.slice(0, 12)}`);
  assert.equal(git(origin, "rev-parse", DBR), ann);
  assert.equal(s.patched.length, 1, "the body stays as it was");
  assert.equal(s.graphql.length, 0);
  assert.equal(s.pr.draft, true);
});

test("council ended refuses a secret or a remote image in the summary, with a draft, and pushes nothing", async () => {
  const { s, prog, end, finish } = await councilDraft();
  await prog();
  const head = git(origin, "rev-parse", DBR);
  finish("# PRD\n", `## What you need to know\n- ${SECRET()}\n`);
  await assert.rejects(end("done"), /refused: out\/summary.md: a line looks like a secret/);
  finish("# PRD\n", "## What you need to know\n- ![x](https://evil.example/x.png)\n");
  await assert.rejects(end("done"), /refused: out\/summary.md: an image loads from a remote host/);
  assert.equal(git(origin, "rev-parse", DBR), head);
  assert.equal(s.graphql.length, 0);
});

test("council ended without a draft opens a ready PR, as before, and does nothing for gone", async () => {
  const { s, end, finish } = await councilDraft();
  const calls = s.f.calls.length;
  await end("gone", "");
  await end("dismissed", "");
  assert.equal(s.f.calls.length, calls);
  finish();
  await end("done", "");
  assert.equal(s.opened.length, 1);
  assert.equal(s.opened[0].draft, undefined);
  assert.equal(s.graphql.length, 0);
  assert.equal(git(origin, "show", `${DBR}:${DOC}`), "# PRD\n\nFinal.");
});

// ------------------------------------------------------------------ screens in the council-ux draft (docs/specs/cue-10.md)

const UXBR = "cue/cue-4-ux";

/** A council item for CUE-4:ux with a draft PR that exists. shot(n, text) writes out/screens/round-<n>.txt. */
async function uxDraft(o: { stage?: string; prototype?: boolean } = {}) {
  const base = await councilDraft();
  const stage = o.stage ?? "ux";
  const it = { ...base.it, id: `CUE-4:${stage}`, data: { ...base.it.data, stage, rounds: 2 } };
  const s = draftHub({ branch: `cue/cue-4-${stage}` });
  const logs: string[] = [];
  const dir = join(tmp, "uxitem");
  mkdirSync(join(dir, "out/screens"), { recursive: true });
  const prog = (o2: { progress?: Record<string, unknown>; item?: any; link?: string; status?: string } = {}) =>
    run(council, "progress", {
      vars: { ...councilVars(stage), ...(o.prototype ? { prototype: true } : {}) }, item: { ...(o2.item ?? it), status: o2.status ?? "in_flight", pr_link: o2.link ?? s.url }, dir, job: "council-ux", run: "r4k9x",
      attempt: 1, max_attempts: 3, progress: o2.progress as any,
    }, { sh: sh(), fetch: s.f, env: TOK, log: m => logs.push(m), now: NOW });
  const shot = (n: number, text: string) => writeFileSync(join(dir, `out/screens/round-${n}.txt`), text);
  return { s, it, dir, logs, prog, shot };
}

const SCREENS_OF = (s: { comments: Record<string, any>[] }) => s.comments.filter(c => /screens=\d v=\d -->$/.test(c.body));

test("ux progress posts one comment for a round with a file, and nothing for the same text again", async () => {
  const { s, shot, prog, logs } = await uxDraft();
  await prog();
  assert.equal(s.posted.length, 0, "no file, no comment");
  shot(1, "--- Run list\n  CUE-4  Support Linux   ready\n--- Item detail\n  CUE-4\n");
  await prog();
  assert.equal(s.posted.length, 1);
  assert.equal(s.posted[0], [
    "**Screens, round 1 of 2** · attempt 1 of 3", "`Run list`", "```", "  CUE-4  Support Linux   ready", "```", "",
    "<details><summary>Screen 2</summary>", "", "`Item detail`", "```", "  CUE-4", "```", "", "</details>", "",
    "_cue run r4k9x, council-ux, item CUE-4:ux_", "<!-- cue:progress item=i7m2q-1 screens=1 v=1 -->",
  ].join("\n"));
  await prog();
  await prog();
  assert.equal(s.posted.length, 1);
  assert.equal(s.edited.length, 0);
  assert.deepEqual(logs, []);
});

test("ux progress edits a round whose file changed, at most twice, and posts no second comment", async () => {
  const { s, shot, prog, logs } = await uxDraft();
  shot(1, "--- A\none");
  await prog();
  shot(1, "--- A\ntwo");
  await prog();
  shot(1, "--- A\nthree");
  await prog();
  shot(1, "--- A\nfour");
  await prog();
  await prog();
  assert.equal(s.posted.length, 1);
  assert.equal(s.edited.length, 2);
  assert.match(s.edited[1], /three[^]*screens=1 v=3 -->$/);
  assert.match(SCREENS_OF(s)[0].body, /three/);
  assert.deepEqual(logs.filter(l => l.startsWith("limited")), ["limited: round 1 comment is at version 3; the edit is not written", "limited: round 1 comment is at version 3; the edit is not written"]);
});

test("ux progress posts two rounds of one call in order, after the step comments", async () => {
  const { s, shot, prog } = await uxDraft();
  shot(2, "--- Second\nb");
  shot(1, "--- First\na");
  await prog({ progress: { steps: [step(1, "Round 1 of 2 done: 2 of 4 approve"), step(2, "Round 2 of 2 done: 3 of 4 approve")] } });
  assert.equal(s.posted.length, 4);
  assert.match(s.posted[0], /^\*\*`Round 1 of 2 done/);
  assert.match(s.posted[1], /^\*\*`Round 2 of 2 done/);
  assert.match(s.posted[2], /^\*\*Screens, round 1 of 2\*\*[^]*First/);
  assert.match(s.posted[3], /^\*\*Screens, round 2 of 2\*\*[^]*Second/);
});

test("ux progress posts at most 6 screen comments on a PR, over all generations", async () => {
  const { s, it, shot, prog, logs } = await uxDraft();
  for (let n = 1; n <= 6; n++) shot(n, `--- R${n}\nrow ${n}`);
  await prog();
  assert.equal(s.posted.length, 6);
  assert.ok(!s.posted[4].includes("This is the last screen comment"));
  assert.ok(s.posted[5].includes("This is the last screen comment that this PR allows."));
  // A reopen is a new generation: its markers are new, and the limit still holds.
  await prog({ item: { ...it, gen: 2 } });
  assert.equal(s.posted.length, 6);
  assert.equal(logs.filter(l => l === "limited: over 6 screen comments").length, 6, "one log line for each skipped round");
  await prog();
  assert.equal(s.posted.length, 6);
  assert.equal(s.edited.length, 0);
});

test("ux progress posts no screen comment when the PR has 90 comments", async () => {
  const { s, shot, prog, logs } = await uxDraft();
  s.comments = Array.from({ length: 90 }, (_, i) => personComment("ann", "x", 2000 + i));
  shot(1, "--- A\none");
  await prog({ progress: { steps: [step(1, "Round 1 done")] } });
  assert.equal(SCREENS_OF(s).length, 0);
  assert.deepEqual(logs, ["limited: the PR has 90 comments or more"]);
  assert.equal(s.posted.length, 1, "the step comment still posts");
});

test("ux progress withholds a round for a secret, with a placeholder, a log line without the text, and the steps still post", async () => {
  const { s, shot, prog, logs } = await uxDraft();
  shot(1, `--- A\nrow\n--- B\n${SECRET().slice(0, 14)}\n${SECRET().slice(14)}\n`);
  shot(2, "--- Fine\nrow");
  await prog({ progress: { steps: [step(1, "Round 1 done")] } });
  assert.equal(s.posted.length, 3);
  assert.match(s.posted[1], /^\*\*Screens, round 1 of 2\*\* · attempt 1 of 3\nScreens withheld: the text looks like a secret\.\n\n_cue run r4k9x, council-ux, item CUE-4:ux_\n<!-- cue:progress item=i7m2q-1 screens=1 v=1 -->$/);
  assert.match(s.posted[2], /Fine/, "the next round goes on");
  assert.deepEqual(logs, ["refused: round 1 screen looks like a secret"]);
  assert.ok(!s.posted.join("\n").includes("ghp_"));
  assert.ok(!logs.join("\n").includes("ghp_"));
});

test("ux progress leaves a placeholder for a symlink, an oversize file, and a symlinked directory, and the steps still post", async () => {
  const { s, dir, shot, prog, logs } = await uxDraft();
  writeFileSync(join(tmp, "outside.txt"), "--- X\nfrom outside\n");
  symlinkSync(join(tmp, "outside.txt"), join(dir, "out/screens/round-1.txt"));
  shot(2, "x".repeat(16 * 1024 + 1));
  shot(3, "--- Fine\nrow");
  writeFileSync(join(dir, "out/screens/round-7.txt"), "--- Never\nread");
  writeFileSync(join(dir, "out/screens/other.txt"), "--- Never\nread");
  await prog({ progress: { steps: [step(1, "Round 1 done")] } });
  assert.equal(s.posted.length, 4);
  assert.match(s.posted[0], /^\*\*`Round 1 done`\*\*/);
  for (const i of [1, 2]) assert.match(s.posted[i], /\nScreens not shown: the file could not be read\.\n/);
  assert.match(s.posted[3], /Fine/);
  assert.ok(!s.posted.join("\n").includes("from outside") && !s.posted.join("\n").includes("Never"));
  assert.equal(logs.length, 2);
  assert.match(logs[0], /^refused: round 1 screen file could not be read: .*round-1\.txt is not a regular file$/);
  assert.match(logs[1], /^refused: round 2 screen file could not be read: .*the limit is 16384$/);
});

test("ux progress shows no file of a symlinked out/screens, and every round leaves a placeholder", async () => {
  const { s, dir, prog } = await uxDraft();
  rmSync(join(dir, "out/screens"), { recursive: true });
  mkdirSync(join(tmp, "elsewhere"));
  writeFileSync(join(tmp, "elsewhere/round-1.txt"), "--- X\nfrom outside\n");
  symlinkSync(join(tmp, "elsewhere"), join(dir, "out/screens"));
  await prog();
  assert.ok(!s.posted.join("\n").includes("from outside"));
  assert.equal(s.posted.length, 6);
  assert.ok(s.posted.every(b => b.includes("Screens not shown: the file could not be read.")));
});

// The shipped council-ux job builds a prototype; the prototype branch posts nothing, but the
// run's screens still go to the stage's PR.
test("ux progress posts the screens also when the council builds a prototype", async () => {
  const { s, shot, prog } = await uxDraft({ prototype: true });
  shot(1, "--- A\none");
  await prog({ progress: { steps: [step(1, "Round 1 done")] } });
  assert.ok(s.posted.some(p => /\*\*Screens, round 1/.test(p)), s.posted.join("\n---\n"));
});

for (const [name, o] of [["the prd stage", { stage: "prd" }]] as const) {
  test(`progress reads no screen file for ${name}`, async () => {
    const { s, dir, shot, prog, logs } = await uxDraft(o);
    shot(1, "--- A\none");
    symlinkSync(join(tmp, "nowhere"), join(dir, "out/screens/round-2.txt"));
    await prog({ progress: { steps: [step(1, "Round 1 done")] } });
    assert.equal(s.posted.length, 1);
    assert.match(s.posted[0], /^\*\*`Round 1 done`\*\*/);
    assert.deepEqual(logs, []);
  });
}

test("progress reads no screen file for a revise item, and makes no call", async () => {
  const { s, it, shot, prog } = await uxDraft();
  shot(1, "--- A\none");
  const revise = { ...it, id: "CUE-4:revise@101", data: { ...it.data, number: 9, review: "101" } };
  await prog({ item: revise });
  assert.equal(s.f.calls.length, 0);
  assert.equal(s.posted.length, 0);
});

test("ux progress returns gone for a closed PR, and writes no screen", async () => {
  const { s, shot, prog } = await uxDraft();
  shot(1, "--- A\none");
  s.pr.state = "closed";
  const r = await prog();
  assert.deepEqual(r.gone, ["CUE-4:ux"]);
  assert.equal(s.posted.length, 0);
  assert.equal(s.edited.length, 0);
});

test("ux progress ignores a screens marker by another user, and a forged comment does not use up the limit", async () => {
  const { s, shot, prog } = await uxDraft();
  for (let n = 1; n <= 6; n++) {
    s.comments.push(personComment("mallory", `Fake\n\n<!-- cue:progress item=i7m2q-1 screens=${n} v=3 -->`, 3000 + n));
  }
  shot(1, "--- A\none");
  await prog();
  assert.equal(s.posted.length, 1);
  assert.equal(s.edited.length, 0);
});
