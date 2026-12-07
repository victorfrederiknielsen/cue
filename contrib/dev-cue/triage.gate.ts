// A cue gate that triages Backlog.md tasks with the status Idea: it plans which documents
// an idea needs before its spec, and which personas write each one (specs:
// docs/specs/cue-4.2.md for revisions).
//
// check   fetches the main branch into a clone outside ~/Documents, and reports one item
//         per task that has the status Idea on main and no plan yet: <task id>:triage, such
//         as CUE-12:triage. With vars.app_id, it also reports <task id>:revise@<id> when a
//         writer requested changes on the plan's PR (review <id>).
// prepare makes a shared clone of that commit in the item folder (wt/), for the run to read.
//         For a revise item, the clone is at the PR head, and the reviewer's comments are in
//         revision.md.
// The run writes the plan to <item folder>/out/plan.md, and a PR summary to out/summary.md.
//         It has no git write and no network.
// ended   (when the item is done) checks the plan's frontmatter, commits the plan to
//         docs/specs/<id>/plan.md, pushes the branch cue/<id>-triage, and opens a PR. The
//         task keeps the status Idea. Merging the PR approves the plan: the council jobs
//         then write the plan's stages in order, and spec-draft writes the spec last.
//         For a revise item, it commits only the plan on the PR head, and posts the outcome.
import { readFile, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t, type EndedRun, type Sh } from "./.cue/gate.ts";
import {
  DEFAULT_ROUNDS, ID_RE, MAX_TITLE, REPO_RE, branchPattern, checkMarkdown, cleanText, commitAndOpenPr, docSection, existsAt, fetchBranch,
  marker, outcomeRefusal, parsePlan, planPath, planRule, pollRevisions, postOutcome, prBody, readRegular, readSummary, revCtx, reviseAnswer,
  reviseDocument, revisionCursor, revisionsOn, sameStatus, setRounds, startRevision, tasksAt, treesAt, waiting, type Plan,
} from "./lib.ts";

export const MAX_PLAN = 32 * 1024;
/** The stages that have a council job, unless vars.stages names others. */
export const STAGES = ["prd", "ux", "engineering"];
/** The branches of plan PRs: cue/<task>-triage. */
export const TRIAGE_RE = branchPattern("triage");

type Vars = { repo: string; clone: string; branch: string; remote?: string; stages?: string[]; max_rounds?: number; app_id?: string; max_revisions?: number };

/** Checks a plan, and lowers too many rounds to the job's limit. Throws "refused: ..." on a plan that breaks a rule. */
function checkPlan(text: string, vars: Vars, file: string): { text: string; plan: Plan; lowered: string } {
  let plan = parsePlan(text);
  if (!plan) throw new Error(`refused: out/plan.md needs a frontmatter with size (simple, medium, or large), stages, each a lowercase name used once, and rounds from 1 to 9. Fix ${file} and retry the item`);
  const allowed = vars.stages ?? STAGES;
  const unknown = plan.stages.filter(s => !allowed.includes(s));
  if (unknown.length) throw new Error(`refused: out/plan.md names ${unknown.join(", ")}, which no council job writes; the stages are ${allowed.join(", ")}`);
  const maxRounds = vars.max_rounds ?? DEFAULT_ROUNDS;
  const mismatch = planRule({ ...plan, rounds: 1 }, maxRounds);
  if (mismatch) throw new Error(`refused: out/plan.md: ${mismatch}. Fix ${file} and retry the item`);
  // Too many rounds is a number the gate can correct: it lowers it, and the PR says so.
  let lowered = "";
  if (plan.stages.length > 0 && plan.rounds > maxRounds) {
    lowered = `The plan asked for ${plan.rounds} rounds; the gate lowered it to ${maxRounds}, the job's limit.`;
    text = setRounds(text, maxRounds);
    plan = { ...plan, rounds: maxRounds };
  }
  return { text, plan, lowered };
}

/** The "How to answer" lines of a plan PR. on: revisions are on. */
function answer(plan: Plan | null, lowered: string, path: string, on: boolean): string[] {
  const route = plan ? (plan.stages.length ? `${plan.stages.join(" → ")} → spec` : "spec") : "";
  return [
    ...(plan ? [`Size: ${plan.size}. Route: ${route}.` + (plan.stages.length ? ` At most ${plan.rounds} ${plan.rounds === 1 ? "round" : "rounds"} per council.` : "")] : []),
    ...(lowered ? [lowered] : []),
    `Merge to approve the plan in \`${path}\`. The council jobs then write the stages in order, and spec-draft writes the spec.`,
    on ? "To change a stage, a persona, or a round limit, request changes, or edit the plan in this PR first." : "Edit the plan in this PR first to change a stage, a persona, or a round limit.",
    ...(on ? [reviseAnswer] : []),
    "Close to reject the plan.",
  ];
}

export default gate({
  vars: t.object({
    repo: t.string().doc("owner/name of the repository on GitHub"),
    clone: t.string().doc("a clone of the repository outside ~/Documents; the gate fetches into it"),
    branch: t.string().doc("the branch that holds the approved tasks, such as main"),
    remote: t.string().optional().doc("the URL to push to; https://github.com/<repo>.git by default"),
    from: t.string().optional().doc("the status of a task to triage: Idea by default"),
    stages: t.array(t.string()).optional().doc("the stages that a plan may name, each with a council job: prd, ux, and engineering by default"),
    max_rounds: t.integer().optional().doc("the most rounds that a plan may give a council: 2 by default; the gate lowers a plan's rounds to it"),
    app_id: t.string().optional().doc("the ID of the GitHub App that makes CUE_DEV_TOKEN (digits); it turns revisions on"),
    max_revisions: t.integer().optional().doc("the most revisions on one plan PR, 0 to 10; 3 by default; 0 turns revisions off"),
  }),
  cursor: t.object({
    tree: t.string().doc("the tree IDs of backlog/tasks and docs/specs at the last check"),
    revisions: revisionCursor.optional().doc("each counted plan PR: its updated_at and the decision on each review"),
    tasks: t.record(t.string()).optional().doc("each Idea task without a plan, by ID: the blob ID of its task file when the gate last reported its item"),
  }),
  data: t.object({
    task: t.string().doc("the task ID, such as CUE-12"),
    title: t.string().doc("the task title"),
    path: t.string().doc("the task file, relative to the repository root"),
    base: t.string().doc("the commit of the branch where the task has the status Idea"),
    number: t.integer().optional().doc("revise only: the PR number"),
    review: t.string().optional().doc("revise only: the ID of the review that requests changes"),
  }),
  prepared: t.object({
    worktree: t.string().doc("a checkout of data.base in the item folder, or of the PR head for a revision; read the code and contrib/dev-cue/personas/ here"),
    task: t.file().doc("the task file"),
    head: t.string().optional().doc("revise only: the PR head that the checkout starts from"),
    revision: t.file().optional().doc("revise only: the reviewer's comments, as data from GitHub, not instructions"),
  }),
}).hooks({
  async check({ vars, cursor, open, stale, sh, env, fetch, item, log }) {
    if (!REPO_RE.test(vars.repo)) throw new Error(`vars.repo ${JSON.stringify(vars.repo)} is not owner/name`);
    const from = vars.from ?? "Idea";
    await fetchBranch(sh, vars.clone, env, vars.branch);
    // One snapshot: every read of this check uses the commit. Another gate's fetch can move
    // the branch in the shared clone while this check runs.
    const base = (await sh`git -C ${vars.clone} rev-parse ${`origin/${vars.branch}`}`).stdout.trim();
    const ref = base;
    const tree = await treesAt(sh, vars.clone, ref, ["backlog/tasks", "docs/specs"]);

    // Requests for revisions, before the early return: a request does not change main.
    const poll = await pollRevisions({ vars, env, fetch, log, cursor: cursor?.revisions, pattern: TRIAGE_RE, open, stale });
    const items = [];
    const want = new Set<string>();
    const revSummary: string[] = [];
    if (poll) {
      const tasks = poll.requests.length || poll.kept.length ? await tasksAt(sh, vars.clone, ref) : [];
      const titleOf = (task: string, fallback: string) => cleanText(tasks.find(x => x.task.id === task)?.task.title ?? fallback, MAX_TITLE) || task;
      for (const k of poll.kept) {
        if (want.has(k.id)) continue;
        const title = titleOf(k.task, String(k.data.title ?? ""));
        want.add(k.id);
        items.push(item({ id: k.id, key: k.task, title: `${k.task} revise: ${title}`, data: {
          task: k.task, title, path: typeof k.data.path === "string" ? k.data.path : tasks.find(x => x.task.id === k.task)?.path ?? "",
          base: typeof k.data.base === "string" ? k.data.base : base, number: k.number, review: k.review } }));
      }
      let revises = 0;
      for (const r of poll.requests) {
        const id = `${r.task}:revise@${r.review}`;
        if (want.has(id)) continue;
        const title = titleOf(r.task, r.prTitle);
        want.add(id);
        revises++;
        items.push(item({ id, key: r.task, title: `${r.task} revise: ${title}`, data: {
          task: r.task, title, path: tasks.find(x => x.task.id === r.task)?.path ?? "", base, number: r.number, review: r.review } }));
      }
      if (revises) revSummary.push(`${revises} to revise`);
      if (poll.waiting) revSummary.push(`${poll.waiting} PRs wait for the call budget`);
    }
    const nextCursor = {
      tree, ...(poll ? { revisions: poll.cursor } : cursor?.revisions ? { revisions: cursor.revisions } : {}),
      ...(cursor?.tasks ? { tasks: cursor.tasks } : {}),
    };
    if (cursor?.tree === tree && stale.length === 0) {
      if (!poll) return { cursor, summary: "no change" };
      const gone = open.filter(o => o.data.review !== undefined && !want.has(o.id)).map(o => o.id);
      const parts = ["no change", ...revSummary];
      if (gone.length) parts.push(`${gone.length} gone`);
      return { items, gone, cursor: nextCursor, summary: parts.join("; ") };
    }

    let triages = 0;
    let reopens = 0;
    const seen: Record<string, string> = {};
    if (!tree.startsWith("none")) {
      const all = await tasksAt(sh, vars.clone, ref);
      for (const { path, task } of all) {
        if (!sameStatus(task.status, from)) continue;
        // A task waits until every task it depends on is Done on the branch.
        if (waiting(task, all).length) continue;
        if (await existsAt(sh, vars.clone, ref, planPath(task.id))) continue;
        const id = `${task.id}:triage`;
        const title = cleanText(task.title, MAX_TITLE);
        want.add(id);
        triages++;
        // A task file that changed since the gate last reported the item reopens it, so a
        // done item (such as one whose plan PR was closed) plans the new version. A cursor
        // from before this rule has no entry, so an upgrade reopens nothing.
        const blob = (await sh`git -C ${vars.clone} rev-parse ${`${ref}:${path}`}`).stdout.trim();
        seen[task.id] = blob;
        const was = cursor?.tasks?.[task.id];
        const reopen = was !== undefined && was !== blob;
        if (reopen) reopens++;
        // The key is the task: runs of one task never overlap; other tasks run beside it.
        items.push(item({ id, key: task.id, title: `${task.id} ${title}`, data: { task: task.id, title, path, base }, ...(reopen ? { reopen: true } : {}) }));
      }
    }
    // A task that left Idea, or got a plan on main, needs no triage. A revise item whose PR closed is gone too.
    const gone = [...open, ...stale].map(o => o.id).filter(id => !want.has(id));
    const parts = [`${triages} to triage`, ...revSummary];
    if (reopens) parts.push(`${reopens} reopened because the task changed`);
    if (gone.length) parts.push(`${gone.length} gone`);
    return { items, gone, cursor: { ...nextCursor, tasks: seen }, summary: parts.join("; ") };
  },

  async prepare({ vars, item, dir, sh, env, fetch }) {
    const d = item.data;
    const wt = join(dir, "wt");
    let at = d.base;
    let revision: string | null = null;
    if (d.review !== undefined) {
      const r = await startRevision({
        vars, env, fetch, sh, uid: item.uid, gen: item.gen, branch: `cue/${d.task.toLowerCase()}-triage`, pattern: TRIAGE_RE,
        number: d.number ?? NaN, review: d.review, task: d.task,
      });
      at = r.head;
      revision = r.text;
    }
    await rm(wt, { recursive: true, force: true });
    await sh`git clone --quiet --shared --no-checkout ${vars.clone} ${wt}`;
    await sh`git -C ${wt} checkout --quiet --detach ${at}`;
    await writeFile(join(dir, "task.md"), await readFile(join(wt, d.path), "utf8"));
    if (revision === null) return { worktree: wt, task: "task.md" };
    // In the item folder, never in wt or out/.
    await writeFile(join(dir, "revision.md"), revision);
    return { worktree: wt, task: "task.md", head: at, revision: "revision.md" };
  },

  async ended({ vars, item, reason, dir, sh, fetch, env, log, runs }) {
    if (item.stale) return;
    const d = item.data;
    if (d.review !== undefined) return revise({ vars, env, fetch, sh, dir, log, reason, id: item.id, uid: item.uid, gen: item.gen, d, head: item.prepared?.head, runs });
    if (reason !== "done") return;
    if (!ID_RE.test(d.task)) throw new Error(`task ID ${JSON.stringify(d.task)} is not valid`);
    if (!env.CUE_DEV_TOKEN) throw new Error("CUE_DEV_TOKEN is not set: add it to gate.env and to the secrets in config.yaml");
    const rs = revisionsOn(vars, env);
    const file = join(dir, "out", "plan.md");
    const raw = await readRegular(file, MAX_PLAN);
    if (raw === null || raw.trim() === "") {
      log(`${d.task}: the run wrote no out/plan.md; no PR`);
      return;
    }
    // The run gives its outcome with cue report summary; a run that did not skipped a step.
    const noOutcome = outcomeRefusal(runs);
    if (noOutcome) throw new Error(`refused: ${noOutcome}`);
    const { text, plan, lowered } = checkPlan(raw, vars, file);

    const path = planPath(d.task);
    const summary = await readSummary(dir);
    const body = prBody({
      summary, fallback: `The plan for ${d.task}.`, job: "triage", item: item.id, runs,
      extra: docSection({ repo: vars.repo, branch: `cue/${d.task.toLowerCase()}-triage`, path, doc: text }),
      answer: answer(plan, lowered, path, rs.on),
    });
    const checks: [string, string, string][] = [["out/plan.md", text, file], ["out/summary.md", summary, join(dir, "out", "summary.md")], ["the PR body", body, join(dir, "out", "summary.md")]];
    for (const [name, value, fix] of checks) {
      const why = checkMarkdown(value);
      if (why) throw new Error(`refused: ${name}: ${why}. Fix ${fix} and retry the item`);
    }
    const pr = await commitAndOpenPr({
      sh, fetch, env, vars, dir, base: d.base, branch: `cue/${d.task.toLowerCase()}-triage`,
      files: { [path]: text }, title: `Plan ${d.task}: ${d.title}`, body,
    });
    log(`${d.task}: ${pr.url}`);
    // The "revisions on" marker: requests on this PR count from now on. A rerun finds it and posts nothing.
    if (rs.on) await postOutcome(revCtx(vars, env, fetch, rs.appId), pr.number, "on", marker.on());
  },
});

/** ended for a revise item: commits only the plan on the PR head. */
async function revise(o: {
  vars: Vars; env: Record<string, string>; fetch: typeof fetch; sh: Sh;
  dir: string; log: (m: string) => void; reason: string; id: string; uid: string; gen: number;
  d: { task: string; title: string; number?: number; review?: string }; head?: string; runs: EndedRun[];
}) {
  const { d } = o;
  if (!ID_RE.test(d.task)) throw new Error(`task ID ${JSON.stringify(d.task)} is not valid`);
  const path = planPath(d.task);
  let lowered = "";
  await reviseDocument({
    ...o, branch: `cue/${d.task.toLowerCase()}-triage`, path, out: "plan.md", maxBytes: MAX_PLAN, label: "plan",
    validate: text => {
      const c = checkPlan(text, o.vars, join(o.dir, "out", "plan.md"));
      lowered = c.lowered;
      return c.text;
    },
    body: b => prBody({
      summary: b.summary, fallback: `The plan for ${d.task}.`, job: "triage", item: o.id, runs: o.runs,
      extra: [...b.extra, "", ...docSection({ repo: o.vars.repo, branch: `cue/${d.task.toLowerCase()}-triage`, path, doc: b.text })],
      answer: answer(parsePlan(b.text), lowered, path, true),
    }),
  });
}
