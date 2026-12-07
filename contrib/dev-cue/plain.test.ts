// Tests for plain.gate.ts and council-plain.yaml. Run: node --test plain.test.ts
// git is real, against a local origin. The GitHub API is a fake.
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { run, fake, type DataOf } from "./.cue/gate.ts";
import g, {
  DIR, GUIDE, MAX_DOC, PLAIN_BRANCH, REPORT_BRANCH, abOrder, checkCompare, comparePath, councilBase, councilPath, nameSides, plainPath, reportPath, sampleOf,
} from "./plain.gate.ts";
import { MAX_DOC as COUNCIL_MAX_DOC } from "./council.gate.ts";

type Data = DataOf<typeof g>;

const git = (cwd: string, ...args: string[]) => execFileSync("git", args, { cwd, encoding: "utf8" }).trim();
const commit = (cwd: string, msg: string) => {
  git(cwd, "add", "-A");
  git(cwd, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", msg);
};
const task = (id: string, title: string, status: string) =>
  `---\nid: ${id}\ntitle: ${title}\nstatus: ${status}\nassignee: []\nlabels: []\n---\n\n## Description\n\nAbout ${title}.\n`;
const write = (root: string, path: string, text: string) => {
  mkdirSync(join(root, path, ".."), { recursive: true });
  writeFileSync(join(root, path), text);
};
const lines = (n: number) => Array.from({ length: n }, (_, i) => `line ${i + 1}`).join("\n") + "\n";

let tmp: string, origin: string, clone: string, vars: { repo: string; clone: string; branch: string; remote: string; sample: string[] };
/** The commit that each council took as its base. */
let bases: Record<string, string>;

/** A council for a task: a branch from main with the document, and a merge commit after main moved on. */
function councilMerge(id: string, n: number) {
  const lc = id.toLowerCase();
  bases[id] = git(origin, "rev-parse", "HEAD");
  git(origin, "checkout", "-q", "-b", `cue/${lc}-engineering`);
  write(origin, councilPath(id), lines(n));
  commit(origin, `${id} engineering`);
  git(origin, "checkout", "-q", "main");
  write(origin, `other/${lc}.txt`, "main moved\n");
  commit(origin, `main moves after ${id}`);
  git(origin, "-c", "user.name=t", "-c", "user.email=t@t", "merge", "--no-ff", "-q", "-m", `Merge ${id} engineering`, `cue/${lc}-engineering`);
}

beforeEach(() => {
  tmp = mkdtempSync(join(tmpdir(), "plain-"));
  origin = join(tmp, "origin");
  mkdirSync(origin, { recursive: true });
  git(origin, "init", "-q", "-b", "main");
  bases = {};
  write(origin, "backlog/tasks/cue-11 - Eleven.md", task("CUE-11", "Eleven", "Idea"));
  write(origin, "backlog/tasks/cue-15 - Fifteen.md", task("CUE-15", "Fifteen", "Idea"));
  write(origin, "docs/specs/cue-11/plan.md", "# Plan 11\n\n## engineering\nFocus: x\nPersonas: a, b\n");
  write(origin, "docs/specs/cue-15/plan.md", "# Plan 15\n\n## engineering\nFocus: y\nPersonas: c\n");
  write(origin, GUIDE, "# The engineering guide\n");
  commit(origin, "tasks and plans");
  councilMerge("CUE-11", 4);
  councilMerge("CUE-15", 9);
  clone = join(tmp, "clone");
  git(tmp, "clone", "-q", origin, clone);
  vars = { repo: "acme/cue", clone, branch: "main", remote: origin, sample: ["CUE-11", "CUE-15"] };
});

const sh = () => fake.sh({}, { real: ["git"] });
const at = () => new Date().toISOString();

async function check(trigger: unknown = { kind: "manual", at: at() }, open: { id: string; data: Data }[] = []) {
  return run(g, "check", { vars, cursor: null, open, trigger: trigger as any }, { sh: sh(), env: {}, log: () => {} });
}

function github() {
  return fake.fetch({
    "POST https://api.github.com/repos/acme/cue/pulls": () => new Response(JSON.stringify({ html_url: "https://github.com/acme/cue/pull/9", number: 9 }), { status: 201 }),
  });
}

let n = 0;
async function prepare(it: { id: string; data: Data }) {
  const dir = join(tmp, `item${n++}`);
  mkdirSync(join(dir, "out"), { recursive: true });
  const p = await run(g, "prepare", { vars, item: it, dir }, { sh: sh(), env: {} });
  return { dir, prepared: p.prepared };
}

async function end(it: { id: string; data: Data }, dir: string, prepared: unknown) {
  const logs: string[] = [];
  await run(g, "ended", { vars, item: { ...it, prepared } as any, reason: "done", dir, runs: [{ id: "r1", status: "done" as const, cost: 1.5 }] },
    { sh: sh(), fetch: github(), env: { CUE_DEV_TOKEN: "tok" }, log: m => logs.push(m) });
  return logs;
}

const merge = (branch: string) => git(origin, "-c", "user.name=t", "-c", "user.email=t@t", "merge", "--no-ff", "-q", "-m", `merge ${branch}`, branch);

// ------------------------------------------------------------------ the pure parts

test("the plain gate uses the size limit of the council gate", () => {
  assert.equal(MAX_DOC, COUNCIL_MAX_DOC);
});

test("abOrder is the same for the same input and can differ between tasks", () => {
  assert.equal(abOrder("CUE-11", "text"), abOrder("CUE-11", "text"));
  const seen = new Set(Array.from({ length: 20 }, (_, i) => abOrder(`CUE-${i}`, `text ${i}`)));
  assert.equal(seen.size, 2);
});

test("sampleOf checks the list", () => {
  assert.deepEqual(sampleOf({ sample: ["cue-1", "CUE-2.3"] }), ["CUE-1", "CUE-2.3"]);
  assert.throws(() => sampleOf({ sample: [] }), /1 to 9/);
  assert.throws(() => sampleOf({ sample: ["CUE-1", "cue-1"] }), /twice/);
  assert.throws(() => sampleOf({ sample: ["../x"] }), /not a task ID/);
});

test("checkCompare wants a list or None for both sides", () => {
  assert.equal(checkCompare("## Only in A\n- one. Section: Design. Mark: minor\n\n## Only in B\nNone.\n"), null);
  assert.match(checkCompare("## Only in A\n- one\n")!, /no "## Only in B"/);
  assert.match(checkCompare("## Only in A\nwords only\n\n## Only in B\n- x\n")!, /Only in A.*no list item/);
  assert.match(checkCompare("## Only in A\n- x\n\n## Only in B\n\n## Other\n- y\n")!, /Only in B.*no list item/);
});

test("nameSides names the sides by the order", () => {
  const text = "## Only in A\n- a1\n\n## Only in B\nNone.\n";
  assert.match(nameSides("CUE-11", text, "council-first"), /A is the document of the council\. B is the document of the plain run\.[\s\S]*## Only the council\n- a1[\s\S]*## Only the plain run\nNone\./);
  assert.match(nameSides("CUE-11", text, "plain-first"), /## Only the plain run\n- a1[\s\S]*## Only the council\nNone\./);
});

test("councilBase is the branch point of the merged council branch", async () => {
  for (const id of ["CUE-11", "CUE-15"]) assert.equal(await councilBase(sh(), origin, "main", id), bases[id]);
  assert.equal(await councilBase(sh(), origin, "main", "CUE-99"), null);
});

// ------------------------------------------------------------------ check

test("check reports items only for a manual run", async () => {
  assert.deepEqual((await check({ kind: "interval", at: at() })).items ?? [], []);
  assert.deepEqual((await check({ kind: "webhook", at: at() })).items ?? [], []);
  const r = await check();
  assert.equal(r.items.length, 2);
});

test("check reports a plain item for each sample task, at the council's base", async () => {
  const r = await check();
  assert.deepEqual(r.items.map(i => i.id), ["CUE-11:plain", "CUE-15:plain"]);
  for (const i of r.items) {
    assert.equal(i.key, "measure");
    assert.equal(i.data.kind, "plain");
    assert.equal(i.data.base, bases[i.data.task]);
    assert.match(i.data.path, /^backlog\/tasks\/cue-\d+ - /);
  }
  assert.equal(r.items[0].data.title, "Eleven");
});

test("check refuses a sample whose documents have the same length", async () => {
  git(origin, "checkout", "-q", "-b", "same");
  write(origin, councilPath("CUE-15"), lines(4));
  commit(origin, "same length");
  git(origin, "checkout", "-q", "main");
  merge("same");
  await assert.rejects(check(), /same length/);
});

test("check skips a task with no engineering document on main", async () => {
  vars.sample = ["CUE-11", "CUE-15", "CUE-77"];
  const r = await check();
  assert.deepEqual(r.items.map(i => i.id), ["CUE-11:plain", "CUE-15:plain"]);
});

test("the last comparison is flagged even when a sample task has no document", async () => {
  vars.sample = ["CUE-11", "CUE-15", "CUE-77"];
  await plainRun("CUE-11");
  await plainRun("CUE-15");
  merge(PLAIN_BRANCH);
  const items = (await check()).items;
  assert.deepEqual(items[0].data.sample, ["CUE-11", "CUE-15"]);
  const { prepared: first } = await prepare({ id: items[0].id, data: items[0].data });
  assert.equal(first.report, false);
  const second = items[1];
  // Once CUE-11 is compared, CUE-15 is the last, although CUE-77 has no comparison.
  const one = await prepare({ id: items[0].id, data: items[0].data });
  writeFileSync(join(one.dir, "out/compare.md"), COMPARE);
  await end({ id: items[0].id, data: items[0].data }, one.dir, one.prepared);
  const { prepared: last } = await prepare({ id: second.id, data: second.data });
  assert.equal(last.report, true);
});

test("check reports nothing once the report is on main", async () => {
  const data = (await check()).items[0].data;
  write(origin, reportPath, "# Report\n");
  commit(origin, "report");
  const r = await check(undefined, [{ id: "CUE-11:plain", data }]);
  assert.deepEqual(r.items, []);
  assert.deepEqual(r.gone, ["CUE-11:plain"]);
});

// ------------------------------------------------------------------ prepare

test("prepare for a plain item checks out the council's base, without the council's document", async () => {
  const r = await check();
  const it = { id: r.items[0].id, data: r.items[0].data };
  const { dir, prepared: p } = await prepare(it);
  assert.equal(existsSync(join(p.worktree, councilPath("CUE-11"))), false);
  // The checkout has no git folder, so `git show` cannot reach the council's commits.
  assert.equal(existsSync(join(p.worktree, ".git")), false);  assert.match(readFileSync(join(dir, p.task), "utf8"), /id: CUE-11/);
  assert.match(readFileSync(join(dir, p.plan!), "utf8"), /# Plan 11/);
  assert.equal(readFileSync(join(dir, p.guide!), "utf8"), "# The engineering guide\n");
});

test("prepare refuses a plain item whose checkout has the council's document", async () => {
  const r = await check();
  const data = { ...r.items[0].data, base: git(origin, "rev-parse", "HEAD") };
  const dir = join(tmp, "refused");
  mkdirSync(join(dir, "out"), { recursive: true });
  await assert.rejects(run(g, "prepare", { vars, item: { id: "CUE-11:plain", data }, dir }, { sh: sh(), env: {} }), /may not see the council's document/);
});

// ------------------------------------------------------------------ ended: plain

async function plainRun(id: string, text = `# ${id} plain\n\n## Summary\nIt works.\n`) {
  const r = await check();
  const it = r.items.find(i => i.id === `${id}:plain`)!;
  const { dir, prepared } = await prepare({ id: it.id, data: it.data });
  writeFileSync(join(dir, "out/doc.md"), text);
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- A plain document.\n");
  writeFileSync(join(dir, "out/notes.txt"), "stays out of git\n");
  await end({ id: it.id, data: it.data }, dir, prepared);
}

test("ended commits only the plain document, and the next run adds to the branch", async () => {
  await plainRun("CUE-11");
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", PLAIN_BRANCH).split("\n"), [plainPath("CUE-11")]);
  await plainRun("CUE-15");
  const files = git(origin, "ls-tree", "-r", "--name-only", PLAIN_BRANCH, "--", DIR).split("\n");
  assert.deepEqual(files, [plainPath("CUE-11"), plainPath("CUE-15")]);
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", PLAIN_BRANCH).split("\n"), [plainPath("CUE-15")]);
  // Nothing outside the measurement folder changes.
  assert.equal(git(origin, "diff", "--name-only", "main", PLAIN_BRANCH).split("\n").filter(p => !p.startsWith(DIR)).length, 0);
  // The docs/specs folder has no new file.
  assert.equal(git(origin, "ls-tree", "-r", "--name-only", PLAIN_BRANCH, "--", "docs/specs/cue-11/").includes("plain"), false);
});

test("ended refuses a plain document over MAX_DOC", async () => {
  const r = await check();
  const it = r.items[0];
  const { dir, prepared } = await prepare({ id: it.id, data: it.data });
  writeFileSync(join(dir, "out/doc.md"), "x".repeat(MAX_DOC + 1));
  await assert.rejects(end({ id: it.id, data: it.data }, dir, prepared), /limit is/);
});

test("ended writes nothing when the run wrote no document", async () => {
  const r = await check();
  const it = r.items[0];
  const { dir, prepared } = await prepare({ id: it.id, data: it.data });
  const logs = await end({ id: it.id, data: it.data }, dir, prepared);
  assert.match(logs.join("\n"), /wrote no out\/doc\.md/);
  assert.equal(git(origin, "branch", "--list", PLAIN_BRANCH), "");
});

test("a plain document on the branch is not reported again, and a comparison waits for main", async () => {
  await plainRun("CUE-11");
  await plainRun("CUE-15");
  const after = await check();
  assert.deepEqual(after.items, []);
  merge(PLAIN_BRANCH);
  const r = await check();
  assert.deepEqual(r.items.map(i => i.id), ["CUE-11:compare", "CUE-15:compare"]);
  assert.deepEqual(r.items[0].data.sample, ["CUE-11", "CUE-15"]);
});

// ------------------------------------------------------------------ compare

async function compareItems() {
  await plainRun("CUE-11");
  await plainRun("CUE-15");
  merge(PLAIN_BRANCH);
  return (await check()).items;
}

const COMPARE = "## Only in A\n- A decides x. Section: Design. Mark: material\n\n## Only in B\nNone.\n";

test("prepare for a compare item hides the sources in a recorded order", async () => {
  const items = await compareItems();
  const it = items[0];
  const { dir, prepared: p } = await prepare({ id: it.id, data: it.data });
  const council = readFileSync(join(origin, councilPath("CUE-11")), "utf8");
  const plain = readFileSync(join(origin, plainPath("CUE-11")), "utf8");
  const first = abOrder("CUE-11", council) === "council-first";
  assert.equal(readFileSync(join(dir, p.a!), "utf8"), first ? council : plain);
  assert.equal(readFileSync(join(dir, p.b!), "utf8"), first ? plain : council);
  // A retry gets the same order.
  const again = await prepare({ id: it.id, data: it.data });
  assert.equal(readFileSync(join(again.dir, again.prepared.a!), "utf8"), readFileSync(join(dir, p.a!), "utf8"));
  assert.equal(p.report, false);
  assert.equal(existsSync(join(p.earlier!, "cue-15.compare.md")), false);
});

test("ended for a compare item names the sides and commits only the comparison", async () => {
  const items = await compareItems();
  const it = items[0];
  const { dir, prepared } = await prepare({ id: it.id, data: it.data });
  writeFileSync(join(dir, "out/compare.md"), COMPARE);
  writeFileSync(join(dir, "out/summary.md"), "## What you need to know\n- One material entry for A.\n");
  await end({ id: it.id, data: it.data }, dir, prepared);
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", REPORT_BRANCH).split("\n"), [comparePath("CUE-11")]);
  const text = git(origin, "show", `${REPORT_BRANCH}:${comparePath("CUE-11")}`);
  assert.match(text, /## Only the (council|plain run)\n- A decides x/);
  assert.doesNotMatch(text, /## Only in [AB]/);
  // The comparison is not reported again.
  assert.deepEqual((await check()).items.map(i => i.id), ["CUE-15:compare"]);
});

test("ended refuses a comparison without a list for both sides", async () => {
  const items = await compareItems();
  const it = items[0];
  const { dir, prepared } = await prepare({ id: it.id, data: it.data });
  writeFileSync(join(dir, "out/compare.md"), "## Only in A\n- x\n");
  await assert.rejects(end({ id: it.id, data: it.data }, dir, prepared), /no "## Only in B"/);
});

test("the last comparison needs the report, and commits it with the comparison", async () => {
  const items = await compareItems();
  const first = items[0];
  const one = await prepare({ id: first.id, data: first.data });
  writeFileSync(join(one.dir, "out/compare.md"), COMPARE);
  await end({ id: first.id, data: first.data }, one.dir, one.prepared);

  const last = items[1];
  const two = await prepare({ id: last.id, data: last.data });
  assert.equal(two.prepared.report, true);
  assert.match(readFileSync(join(two.prepared.earlier!, "cue-11.compare.md"), "utf8"), /# CUE-11: council against plain run/);
  writeFileSync(join(two.dir, "out/compare.md"), COMPARE);
  await assert.rejects(end({ id: last.id, data: last.data }, two.dir, two.prepared), /no out\/report\.md/);
  writeFileSync(join(two.dir, "out/report.md"), "# The report\n\n## Answer\nIt depends.\n");
  await end({ id: last.id, data: last.data }, two.dir, two.prepared);
  assert.deepEqual(git(origin, "show", "--name-only", "--format=", REPORT_BRANCH).split("\n").sort(), [comparePath("CUE-15"), reportPath].sort());
  const files = git(origin, "ls-tree", "-r", "--name-only", REPORT_BRANCH, "--", DIR).split("\n");
  assert.ok(files.includes(comparePath("CUE-11")));
  // Once the report is on main, nothing is left to report.
  merge(REPORT_BRANCH);
  assert.deepEqual((await check()).items, []);
});

// ------------------------------------------------------------------ the job file

const here = import.meta.dirname;
/** The lines of a top-level block of a YAML file, without comments. */
const block = (file: string, key: string) => {
  const out: string[] = [];
  let inside = false;
  for (const line of readFileSync(join(here, file), "utf8").split("\n")) {
    if (line.startsWith("#")) continue;
    if (/^\S/.test(line)) inside = line.startsWith(`${key}:`);
    else if (inside && line.trim() && !line.trim().startsWith("#")) out.push(line);
  }
  return out;
};

test("council-plain.yaml has the policy of council-engineering.yaml without agents", () => {
  const plain = block("council-plain.yaml", "policy");
  const council = block("council-engineering.yaml", "policy");
  assert.equal(plain.some(l => /^\s{2}agents:/.test(l)), false);
  assert.equal(council.some(l => /^\s{2}agents:/.test(l)), true);
  // Every key and every command of the plain policy is in the council's, except the skill.
  for (const l of plain) {
    if (l.includes("plain-engineering")) continue;
    assert.ok(council.includes(l), `the council's policy lacks: ${l}`);
  }
  assert.match(readFileSync(join(here, "council-plain.yaml"), "utf8"), /^model: opus$/m);
  assert.match(readFileSync(join(here, "council-plain.yaml"), "utf8"), /^  max_cost: 30\.00$/m);
});

test("the council-plain.yaml spike rule is the council's", () => {
  const spike = (f: string) => block(f, "policy").filter(l => /spike|timeout: 5m|max: 3/.test(l));
  assert.deepEqual(spike("council-plain.yaml"), spike("council-engineering.yaml"));
});
