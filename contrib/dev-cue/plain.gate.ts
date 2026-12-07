// A cue gate that measures what a council adds over one plain run (docs/specs/cue-36.md).
// It follows council.gate.ts: check, prepare, and ended hooks, the same clone, and the same
// PR helpers. It has no progress hook, so a run opens no draft PR.
//
// check   reports items only for a manual run (`cue run`). For each task in vars.sample whose
//         engineering document is on main it reports:
//         <task>:plain    when the task has no plain document on main or on cue/cue-36-plain;
//         <task>:compare  when the plain document is on main and the task has no comparison
//                         on main or on cue/cue-36-report.
//         It reports nothing once docs/measure/council-vs-plain/report.md is on main.
//         Every item has the key "measure", so the runs never overlap: each run adds to a branch.
// prepare for a plain item: a checkout of the commit that the council took as its base (the
//         parent of the first commit on cue/<task>-engineering), the task and the plan as they
//         were then, and the stage guide of main. It refuses a checkout that already has the
//         council's document.
//         It removes the checkout's .git folder, so the run cannot read the council's commits.
//         for a compare item: the two documents as A.md and B.md in a random order (abOrder),
//         the comparisons that exist, and the flag report, true for the last comparison.
// ended   for a plain item: commits out/doc.md to docs/measure/council-vs-plain/<task>.plain.md
//         on cue/cue-36-plain, on top of the branch when it exists, and opens or updates its PR.
//         for a compare item: checks that out/compare.md has a list for A and for B, names the
//         sides, and commits it to <task>.compare.md on cue/cue-36-report. The last item also
//         commits out/report.md as report.md.
import { lstat, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { createHash } from "node:crypto";
import { join } from "node:path";
import { gate, t, type Sh } from "./.cue/gate.ts";
import {
  ID_RE, KNOW, MAX_TITLE, REPO_RE, checkMarkdown, cleanText, commitAndOpenPr, existsAt, fetchBranch, prBody, readRegular, readSummary, setPrBody, tasksAt,
} from "./lib.ts";

/** The most bytes of a document. The same limit as MAX_DOC in council.gate.ts. */
export const MAX_DOC = 128 * 1024;
export const MAX_COMPARE = 64 * 1024;
export const MAX_SAMPLE = 9;
/** The folder of the measurement in the repository. */
export const DIR = "docs/measure/council-vs-plain";
export const PLAIN_BRANCH = "cue/cue-36-plain";
export const REPORT_BRANCH = "cue/cue-36-report";
/** The key of every item: one run at a time. */
export const KEY = "measure";
/** The stage guide that the council and the plain run share. */
export const GUIDE = "contrib/dev-cue/skills/dev-council/stages/engineering.md";

export const councilPath = (task: string) => `docs/specs/${task.toLowerCase()}/engineering.md`;
export const planPath = (task: string) => `docs/specs/${task.toLowerCase()}/plan.md`;
export const plainPath = (task: string) => `${DIR}/${task.toLowerCase()}.plain.md`;
export const comparePath = (task: string) => `${DIR}/${task.toLowerCase()}.compare.md`;
export const reportPath = `${DIR}/report.md`;

/**
 * Which document the run sees as A. It comes from the task and the council's text, so it looks
 * random to the run, and a retry of the item gets the same order.
 */
export function abOrder(task: string, councilText: string): "council-first" | "plain-first" {
  const h = createHash("sha256").update(`${task}\n${councilText}`).digest();
  return h[0] % 2 === 0 ? "council-first" : "plain-first";
}

/** The heading that a comparison has for each side, before the gate names the sides. */
const SIDE_RE = (side: "A" | "B") => new RegExp(`^## Only in ${side}[ \\t]*$`, "m");

/**
 * Checks out/compare.md: a section "## Only in A" and a section "## Only in B", each with a
 * list item or the word None. Returns the problem, or null.
 */
export function checkCompare(text: string): string | null {
  for (const side of ["A", "B"] as const) {
    const m = SIDE_RE(side).exec(text);
    if (!m) return `it has no "## Only in ${side}" section`;
    const rest = text.slice(m.index + m[0].length);
    const next = /^## /m.exec(rest);
    const body = (next ? rest.slice(0, next.index) : rest).trim();
    if (!/^[-*] \S/m.test(body) && !/^None\.?$/m.test(body)) return `the "Only in ${side}" section has no list item and no "None"`;
  }
  return null;
}

/** The comparison with the sides named: A and B become the council and the plain run. */
export function nameSides(task: string, text: string, order: "council-first" | "plain-first"): string {
  const [a, b] = order === "council-first" ? ["the council", "the plain run"] : ["the plain run", "the council"];
  const body = text
    .replace(SIDE_RE("A"), `## Only ${a}`)
    .replace(SIDE_RE("B"), `## Only ${b}`);
  return `# ${task}: council against plain run\n\nA is the document of ${a}. B is the document of ${b}.\n\n${body.trim()}\n`;
}

/** The head of a branch of origin after a fetch, or null when the branch does not exist. */
async function branchHead(sh: Sh, clone: string, env: Record<string, string>, branch: string): Promise<string | null> {
  try {
    await fetchBranch(sh, clone, env, branch);
  } catch (e) {
    if (/couldn't find remote ref/.test(String((e as Error).message))) return null;
    throw e;
  }
  return (await sh`git -C ${clone} rev-parse ${`refs/remotes/origin/${branch}`}`).stdout.trim();
}

/**
 * The commit that the council of a task took as its base: the parent of the first commit on
 * cue/<task>-engineering. It finds the first commit on main's first-parent line that touches the
 * document. For a merge commit it takes the merge base of the two parents; for any other commit,
 * its parent. Returns null when the document has no commit.
 */
export async function councilBase(sh: Sh, clone: string, ref: string, task: string): Promise<string | null> {
  const path = councilPath(task);
  const first = (await sh`git -C ${clone} log --first-parent --reverse --format=%H ${ref} -- ${path}`).stdout.trim().split("\n")[0];
  if (!first) return null;
  const parents = (await sh`git -C ${clone} rev-list --parents -n 1 ${first}`).stdout.trim().split(" ").slice(1);
  if (parents.length === 0) return null;
  if (parents.length === 1) return parents[0];
  return (await sh`git -C ${clone} merge-base ${parents[0]} ${parents[1]}`).stdout.trim();
}

/** Whether the task has the file on one of the refs. A null ref is skipped. */
async function onAny(sh: Sh, clone: string, refs: (string | null)[], path: string): Promise<boolean> {
  for (const r of refs) if (r && (await existsAt(sh, clone, r, path))) return true;
  return false;
}

/** The sample of vars, checked and in upper case. */
export function sampleOf(vars: { sample: string[] }): string[] {
  if (vars.sample.length === 0 || vars.sample.length > MAX_SAMPLE) throw new Error(`vars.sample needs 1 to ${MAX_SAMPLE} tasks`);
  const out = vars.sample.map(s => s.toUpperCase());
  for (const s of out) if (!ID_RE.test(s)) throw new Error(`vars.sample: ${JSON.stringify(s)} is not a task ID`);
  if (new Set(out).size !== out.length) throw new Error("vars.sample lists a task twice");
  return out;
}

const lineCount = (text: string) => text.split("\n").length - (text.endsWith("\n") ? 1 : 0);

export default gate({
  vars: t.object({
    repo: t.string().doc("owner/name of the repository on GitHub"),
    clone: t.string().doc("a clone of the repository outside ~/Documents; the gate fetches into it"),
    branch: t.string().doc("the branch that holds the approved documents, such as main"),
    remote: t.string().optional().doc("the URL to push to; https://github.com/<repo>.git by default"),
    sample: t.array(t.string()).doc("the tasks to measure: each has a finished engineering document on the branch"),
  }),
  cursor: t.object({
    sig: t.string().doc("the commits of the branch and of the two measurement branches at the last check"),
  }),
  data: t.object({
    kind: t.enum("plain", "compare").doc("plain: write the document again with one run. compare: compare it with the council's"),
    task: t.string().doc("the task ID, such as CUE-11"),
    title: t.string().doc("the task title"),
    path: t.string().doc("the task file, relative to the repository root, at data.base"),
    base: t.string().doc("plain: the commit that the council took as its base. compare: the commit of the branch"),
    sample: t.array(t.string()).optional().doc("compare only: every task of the sample that has an engineering document on the branch"),
  }),
  prepared: t.object({
    worktree: t.string().doc("plain: a checkout of data.base, where the council's document does not exist. compare: a checkout of the branch, with both documents of every task"),
    task: t.file().doc("the task file at data.base"),
    plan: t.file().optional().doc("plain only: the plan as it was at data.base"),
    guide: t.file().optional().doc("plain only: the stage guide of the branch"),
    a: t.file().optional().doc("compare only: one document, with its source hidden"),
    b: t.file().optional().doc("compare only: the other document, with its source hidden"),
    earlier: t.string().optional().doc("compare only: a folder with the comparisons that are done, as <task>.compare.md"),
    report: t.boolean().optional().doc("compare only: true when this comparison is the last, so the run also writes the report"),
  }),
}).hooks({
  async check({ vars, trigger, open, sh, env, item, log }) {
    if (trigger.kind !== "manual") return {};
    if (!REPO_RE.test(vars.repo)) throw new Error(`vars.repo ${JSON.stringify(vars.repo)} is not owner/name`);
    const sample = sampleOf(vars);
    await fetchBranch(sh, vars.clone, env, vars.branch);
    const main = `origin/${vars.branch}`;
    const mainSha = (await sh`git -C ${vars.clone} rev-parse ${main}`).stdout.trim();
    if (await existsAt(sh, vars.clone, main, reportPath)) {
      return { items: [], gone: open.map(o => o.id), summary: "the report is on main" };
    }
    const plainHead = await branchHead(sh, vars.clone, env, PLAIN_BRANCH);
    const reportHead = await branchHead(sh, vars.clone, env, REPORT_BRANCH);

    // The sample must differ in document length, or it shows nothing about size.
    const lengths = new Map<string, number>();
    for (const task of sample) {
      const text = (await sh.try`git -C ${vars.clone} show ${`${main}:${councilPath(task)}`}`);
      if (text.code === 0) lengths.set(task, lineCount(text.stdout));
    }
    const seen = new Map<number, string>();
    for (const [task, n] of lengths) {
      const other = seen.get(n);
      if (other) throw new Error(`vars.sample: ${other} and ${task} have engineering documents of the same length (${n} lines); pick tasks of different sizes`);
      seen.set(n, task);
    }

    // The tasks that can be compared: a skipped task never gets a comparison, so the last one
    // must not wait for it.
    const measured = sample.filter(task => lengths.has(task));
    const items = [];
    const want = new Set<string>();
    for (const task of sample) {
      if (!lengths.has(task)) {
        log(`${task}: no engineering document on ${vars.branch}; skipped`);
        continue;
      }
      const plainOnMain = await existsAt(sh, vars.clone, main, plainPath(task));
      const hasPlain = plainOnMain || (await onAny(sh, vars.clone, [plainHead], plainPath(task)));
      if (!hasPlain) {
        const base = await councilBase(sh, vars.clone, main, task);
        const at = base ? (await tasksAt(sh, vars.clone, base)).find(x => x.task.id === task) : undefined;
        if (!base || !at) {
          log(`${task}: cannot find the council's base commit or the task file there; skipped`);
          continue;
        }
        const id = `${task}:plain`;
        const title = cleanText(at.task.title, MAX_TITLE);
        want.add(id);
        items.push(item({ id, key: KEY, title: `${task} plain: ${title}`, data: { kind: "plain", task, title, path: at.path, base } }));
        continue;
      }
      if (!plainOnMain) continue; // the plain PR is not merged yet
      if (await onAny(sh, vars.clone, [main, reportHead], comparePath(task))) continue;
      const at = (await tasksAt(sh, vars.clone, main)).find(x => x.task.id === task);
      if (!at) {
        log(`${task}: no task file on ${vars.branch}; skipped`);
        continue;
      }
      const id = `${task}:compare`;
      const title = cleanText(at.task.title, MAX_TITLE);
      want.add(id);
      items.push(item({ id, key: KEY, title: `${task} compare: ${title}`, data: { kind: "compare", task, title, path: at.path, base: mainSha, sample: measured } }));
    }
    const gone = open.map(o => o.id).filter(id => !want.has(id));
    return { items, gone, cursor: { sig: [mainSha, plainHead ?? "-", reportHead ?? "-"].join(" ") }, summary: `${items.length} to run` };
  },

  async prepare({ vars, item, dir, sh, env }) {
    const d = item.data;
    if (!ID_RE.test(d.task)) throw new Error(`task ID ${JSON.stringify(d.task)} is not valid`);
    const wt = join(dir, "wt");
    await rm(wt, { recursive: true, force: true });
    await sh`git clone --quiet --shared --no-checkout ${vars.clone} ${wt}`;
    await sh`git -C ${wt} checkout --quiet --detach ${d.base}`;
    await writeFile(join(dir, "task.md"), await readFile(join(wt, d.path), "utf8"));

    if (d.kind === "plain") {
      // The plain run must not see the council's document.
      if (await lstat(join(wt, councilPath(d.task))).catch(() => null)) {
        throw new Error(`refused: ${councilPath(d.task)} exists at ${d.base.slice(0, 12)}; a plain run may not see the council's document`);
      }
      await writeFile(join(dir, "plan.md"), await readFile(join(wt, planPath(d.task)), "utf8"));
      // The guide of the branch, not of the old commit: the council read the guide that was current.
      const guide = await sh`git -C ${vars.clone} show ${`origin/${vars.branch}:${GUIDE}`}`;
      await writeFile(join(dir, "guide.md"), guide.stdout);
      // The checkout shares its objects with the clone. Remove its git folder, so that
      // `git show` and `git log` cannot reach the council's commits.
      await rm(join(wt, ".git"), { recursive: true, force: true });
      return { worktree: wt, task: "task.md", plan: "plan.md", guide: "guide.md" };
    }

    const council = await readFile(join(wt, councilPath(d.task)), "utf8");
    const plain = await readFile(join(wt, plainPath(d.task)), "utf8");
    const councilFirst = abOrder(d.task, council) === "council-first";
    await writeFile(join(dir, "A.md"), councilFirst ? council : plain);
    await writeFile(join(dir, "B.md"), councilFirst ? plain : council);

    // The comparisons that are done: on main, or on the report branch.
    const earlier = join(dir, "earlier");
    await rm(earlier, { recursive: true, force: true });
    await mkdir(earlier, { recursive: true });
    const reportHead = await branchHead(sh, vars.clone, env, REPORT_BRANCH);
    const others = (d.sample ?? []).filter(x => x !== d.task);
    let done = 0;
    for (const other of others) {
      for (const ref of [`origin/${vars.branch}`, reportHead]) {
        if (!ref) continue;
        const r = await sh.try`git -C ${vars.clone} show ${`${ref}:${comparePath(other)}`}`;
        if (r.code !== 0) continue;
        await writeFile(join(earlier, `${other.toLowerCase()}.compare.md`), r.stdout);
        done++;
        break;
      }
    }
    return { worktree: wt, task: "task.md", a: "A.md", b: "B.md", earlier, report: others.length === done };
  },

  async ended({ vars, item, reason, dir, sh, fetch, env, log, runs }) {
    if (item.stale || reason !== "done") return;
    const d = item.data;
    if (!ID_RE.test(d.task)) throw new Error(`task ID ${JSON.stringify(d.task)} is not valid`);
    if (!env.CUE_DEV_TOKEN) throw new Error("CUE_DEV_TOKEN is not set: add it to gate.env and to the secrets in config.yaml");
    const sample = sampleOf(vars);
    await fetchBranch(sh, vars.clone, env, vars.branch);
    const main = `origin/${vars.branch}`;
    const mainSha = (await sh`git -C ${vars.clone} rev-parse ${main}`).stdout.trim();

    if (d.kind === "plain") {
      const doc = await readRegular(join(dir, "out", "doc.md"), MAX_DOC);
      if (doc === null || doc.trim() === "") {
        log(`${d.task}: the plain run wrote no out/doc.md; no PR`);
        return;
      }
      const why = checkMarkdown(doc);
      if (why) throw new Error(`refused: out/doc.md: ${why}. Fix ${join(dir, "out", "doc.md")} and retry the item`);
      // On top of the branch when it exists, so that the three runs add to one PR.
      const head = await branchHead(sh, vars.clone, env, PLAIN_BRANCH);
      const base = head ?? mainSha;
      const have: string[] = [];
      for (const task of sample) {
        if (task === d.task || (await onAny(sh, vars.clone, [main, head], plainPath(task)))) have.push(task);
      }
      const summary = await readSummary(dir);
      const body = prBody({
        summary, fallback: `The plain document of ${d.task}.`, job: "council-plain", item: item.id, runs,
        extra: ["## Plain documents", ...sample.map(task => `- ${task}: ${have.includes(task) ? "written" : "not yet"}`)],
        answer: [
          `Merge to add the plain documents in \`${DIR}/\`. The comparisons start from main, so merge when all ${sample.length} are written.`,
          "Close to reject them.",
        ],
      });
      const bad = checkMarkdown(body);
      if (bad) throw new Error(`refused: the PR body: ${bad}. Fix ${join(dir, "out", "summary.md")} and retry the item`);
      const pr = await commitAndOpenPr({
        sh, fetch, env, vars, dir, base, branch: PLAIN_BRANCH, files: { [plainPath(d.task)]: doc },
        title: "Plain twins of finished engineering documents", body,
      });
      if (!pr.created) await setPrBody(fetch, env, vars.repo, pr.number, body);
      log(`${d.task}: ${pr.url}`);
      return;
    }

    // A comparison.
    const raw = await readRegular(join(dir, "out", "compare.md"), MAX_COMPARE);
    if (raw === null || raw.trim() === "") {
      log(`${d.task}: the run wrote no out/compare.md; no PR`);
      return;
    }
    const bad = checkCompare(raw);
    if (bad) throw new Error(`refused: out/compare.md: ${bad}. Fix ${join(dir, "out", "compare.md")} and retry the item`);
    const council = await readFile(join(item.prepared?.worktree ?? join(dir, "wt"), councilPath(d.task)), "utf8");
    const named = nameSides(d.task, raw, abOrder(d.task, council));
    const files: Record<string, string> = { [comparePath(d.task)]: named };
    const last = item.prepared?.report === true;
    if (last) {
      const report = await readRegular(join(dir, "out", "report.md"), MAX_DOC);
      if (report === null || report.trim() === "") {
        throw new Error(`refused: ${d.task} is the last comparison and the run wrote no out/report.md. Write ${join(dir, "out", "report.md")} and retry the item`);
      }
      files[reportPath] = report;
    }
    for (const [p, text] of Object.entries(files)) {
      const why = checkMarkdown(text);
      if (why) throw new Error(`refused: ${p}: ${why}. Fix the file in ${join(dir, "out")} and retry the item`);
    }
    const head = await branchHead(sh, vars.clone, env, REPORT_BRANCH);
    const have: string[] = [];
    for (const task of sample) {
      if (task === d.task || (await onAny(sh, vars.clone, [main, head], comparePath(task)))) have.push(task);
    }
    const summary = await readSummary(dir);
    const body = prBody({
      summary: summary || `${KNOW}\n- The comparison of ${d.task}.`, fallback: `The comparison of ${d.task}.`, job: "council-plain", item: item.id, runs,
      extra: [
        "## Comparisons",
        ...sample.map(task => `- ${task}: ${have.includes(task) ? "compared" : "not yet"}`),
        ...(last ? [
          "",
          "## Cost",
          "The report has no cost, because a gate cannot read the runs of another job. For each task, paste the output of this command in a comment:",
          ...sample.map(task => `- \`cue stats --by run item:${task}:engineering\` (the council) and \`cue stats --by run item:${task}:plain\` (the plain run)`),
        ] : []),
      ],
      answer: last
        ? [
          "Mark each *material* entry in the report as real, wrong, or doubtful, in a comment or in the file. Merging does not accept the list.",
          "Merge when the marks and the costs are in the report.",
          "Close to reject the report.",
        ]
        : ["Wait for the other comparisons: this PR holds the comparisons so far.", "Close to reject them."],
    });
    const badBody = checkMarkdown(body);
    if (badBody) throw new Error(`refused: the PR body: ${badBody}. Fix ${join(dir, "out", "summary.md")} and retry the item`);
    const pr = await commitAndOpenPr({
      sh, fetch, env, vars, dir, base: head ?? mainSha, branch: REPORT_BRANCH, files,
      title: "Measure a council against a plain run: comparisons and report", body,
    });
    if (!pr.created) await setPrBody(fetch, env, vars.repo, pr.number, body);
    log(`${d.task}: ${pr.url}`);
  },
});
