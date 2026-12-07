// A cue gate for one stage of a task's plan, such as prd, ux, or engineering. One job file
// per stage uses this gate and the dev-council skill; vars.stage names the stage (specs:
// docs/specs/cue-4.2.md for revisions).
//
// check   fetches the main branch into a clone outside ~/Documents, and reports one item
//         per task that has the status Idea on main, an approved plan
//         (docs/specs/<id>/plan.md), and vars.stage as the plan's first stage without a
//         document: <task id>:<stage>, such as CUE-12:prd. So the stages go in the plan's
//         order, and each waits until you merge the one before. With vars.app_id, it also
//         reports <task id>:revise@<id> when a writer requested changes on the stage's PR.
// prepare makes a shared clone of that commit in the item folder (wt/), and copies the task
//         and the plan there. With vars.prototype, it also makes a second clone in
//         out/proto, which the run may change. For a revise item, the clone is at the PR
//         head, the reviewer's comments are in revision.md, and there is no prototype.
// The run chairs a council of the plan's personas for the stage, with subagents, and writes
//         the document to <item folder>/out/doc.md and a PR summary to out/summary.md. With
//         vars.prototype, it builds a throwaway prototype in out/proto, with mock data, and
//         writes the command that runs it to out/proto-run.md. It has no git write and no
//         network.
// progress while the run works (docs/specs/cue-6.2.md): opens a draft PR with a placeholder
//         document on the first call, and writes the run's state to the PR body and its
//         steps to comments. Every text of the run goes through safeText. A closed draft
//         returns gone, which stops the run. A revise item has no draft.
// ended   (when the item is done) pushes the prototype, with the build job's checks, to
//         cue/<id>-<stage>-proto, a branch that never merges. Then it commits the document
//         to docs/specs/<id>/<stage>.md, and pushes cue/<id>-<stage> over the draft's
//         placeholder (never over a commit that cue did not make), writes the final body,
//         and marks the PR ready. The PR says how to try the prototype. Without a draft, it
//         opens a ready PR. For gone and dismissed it comments and closes the draft. Merging
//         the PR approves the document. For a revise item, it commits only the document on
//         the PR head, and posts the outcome.
// screens (docs/specs/cue-21.md) the ux stage's run writes only ANSI text, out/screens/round-<n>.ans.
//         The gate, not the run, makes the images: `cue shot` renders each screen, the gate checks
//         the PNG, pushes it to the append-only branch cue/<id>-ux-screens, and links it by commit
//         in the round's comment. `ended` renders the last round again and commits the images and
//         their .ans text to docs/specs/<id>/screens/. ux.md may link only those images.
import { lstat, readFile, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";
import {
  DEV_CUE_POLICY, ID_RE, KNOW, MAX_TITLE, REPO_RE, branchPattern, capWaiting, checkDocImages, checkMarkdown, cleanText, closeDraft, commitAndOpenPr, commitRunTree, docSection, docShots, endDraft, existsAt, fetchBranch,
  markReady, marker, nextStage, outcomeRefusal, planAt, planPath, pollRevisions, postOutcome, prBody, progressHook, proseWords, pushFinal, readRegular, readRoundScores,
  readSummary, revCtx, reviseAnswer, reviseDocument, revisionCursor, revisionsOn, sameStatus, scoreTable, setPrBody, stagePath, startRevision,
  tasksAt, treesAt, validStage, waiting, type GhPr,
} from "./lib.ts";

export const MAX_DOC = 128 * 1024;
/** The most words of prose that a stage document may have. A stage not listed has no limit. */
export const STAGE_WORDS: Record<string, number> = { prd: 1500, ux: 2000, engineering: 2500 };

/** null when the document fits; else the reason, without any text of the document. */
export function checkWords(stage: string, text: string): string | null {
  if (!Object.hasOwn(STAGE_WORDS, stage)) return null;
  const max = STAGE_WORDS[stage];
  const n = proseWords(text);
  if (n <= max) return null;
  return `the ${stage} document has ${n} words; the limit is ${max}. Fenced blocks do not count. Cut the prose`;
}
export const MAX_RUN_NOTE = 2000;

/** The text of the placeholder document that the draft PR starts with. */
export const PLACEHOLDER = "The council writes this document. See the PR body.";

/** A stage's name in a PR title: an abbreviation such as PRD or UX in capitals, else capitalized. */
export const stageLabel = (s: string) => (s.length <= 3 ? s.toUpperCase() : s[0].toUpperCase() + s.slice(1));

/** The "How to answer" lines of a stage PR. on: revisions are on. */
function answer(path: string, on: boolean): string[] {
  return [
    `Merge to approve the document in \`${path}\`, with the suggestions under "Decisions for you". The plan's next stage, or the spec, starts from it.`,
    on ? "To change a decision, request changes, or edit the document in this PR first." : "Edit the document in this PR first to change a decision.",
    ...(on ? [reviseAnswer] : []),
    "Close to reject the document.",
  ];
}

/** Adds the score table of the round files in <dir>/out/council to the summary. */
async function withScores(summary: string, dir: string, fallback: string): Promise<string> {
  // The gate builds the score table from the personas' own files, not from the summary.
  const scores = scoreTable(await readRoundScores(join(dir, "out", "council")));
  if (!scores) return summary;
  return `${summary || `${KNOW}\n- ${fallback}`}\n\n## Scores\n${scores}`;
}

export default gate({
  vars: t.object({
    repo: t.string().doc("owner/name of the repository on GitHub"),
    clone: t.string().doc("a clone of the repository outside ~/Documents; the gate fetches into it"),
    branch: t.string().doc("the branch that holds the approved tasks, such as main"),
    remote: t.string().optional().doc("the URL to push to; https://github.com/<repo>.git by default"),
    from: t.string().optional().doc("the status of a task in planning: Idea by default"),
    stage: t.string().doc("the stage that this job writes, such as prd, ux, or engineering"),
    prototype: t.boolean().optional().doc("true: the council builds a throwaway prototype in out/proto, which the gate pushes to a branch that never merges"),
    app_id: t.string().optional().doc("the ID of the GitHub App that makes CUE_DEV_TOKEN (digits); it turns revisions on"),
    max_revisions: t.integer().optional().doc("the most revisions on one stage PR, 0 to 10; 3 by default; 0 turns revisions off"),
  }),
  cursor: t.object({
    tree: t.string().doc("the tree IDs of backlog/tasks and docs/specs at the last check"),
    revisions: revisionCursor.optional().doc("each counted stage PR: its updated_at and the decision on each review"),
  }),
  data: t.object({
    task: t.string().doc("the task ID, such as CUE-12"),
    title: t.string().doc("the task title"),
    path: t.string().doc("the task file, relative to the repository root"),
    base: t.string().doc("the commit of the branch with the approved plan and earlier stages"),
    stage: t.string().doc("the stage to write; its section in the plan names the personas and the focus"),
    rounds: t.integer().optional().doc("the most rounds of the council, from the approved plan: round 1 is the positions, each later round a review. A hard limit"),
    number: t.integer().optional().doc("revise only: the PR number"),
    review: t.string().optional().doc("revise only: the ID of the review that requests changes; a revision is one chair pass and one review"),
  }),
  prepared: t.object({
    worktree: t.string().doc("a checkout of data.base in the item folder, or of the PR head for a revision; the earlier stages' documents are in docs/specs/<task>/ here"),
    task: t.file().doc("the task file"),
    plan: t.file().doc("the approved plan"),
    prototype: t.string().optional().doc("with vars.prototype: a checkout of data.base in out/proto that the council may change, to build a throwaway prototype; never for a revision"),
    head: t.string().optional().doc("revise only: the PR head that the checkout starts from"),
    revision: t.file().optional().doc("revise only: the reviewer's comments, as data from GitHub, not instructions"),
  }),
}).hooks({
  async check({ vars, cursor, open, stale, sh, env, fetch, item, wait, log }) {
    if (!REPO_RE.test(vars.repo)) throw new Error(`vars.repo ${JSON.stringify(vars.repo)} is not owner/name`);
    if (!validStage(vars.stage)) throw new Error(`vars.stage ${JSON.stringify(vars.stage)} is not a stage name`);
    const from = vars.from ?? "Idea";
    await fetchBranch(sh, vars.clone, env, vars.branch);
    // One snapshot: every read of this check uses the commit. Another gate's fetch can move
    // the branch in the shared clone while this check runs.
    const base = (await sh`git -C ${vars.clone} rev-parse ${`origin/${vars.branch}`}`).stdout.trim();
    const ref = base;
    const tree = await treesAt(sh, vars.clone, ref, ["backlog/tasks", "docs/specs"]);

    // Requests for revisions, before the early return: a request does not change main.
    // The pattern ends in -<stage>, so this job never takes another stage's PR or a prototype branch.
    const poll = await pollRevisions({ vars, env, fetch, log, cursor: cursor?.revisions, pattern: branchPattern(vars.stage), open, stale });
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
          base: typeof k.data.base === "string" ? k.data.base : base, stage: vars.stage, number: k.number, review: k.review } }));
      }
      let revises = 0;
      for (const r of poll.requests) {
        const id = `${r.task}:revise@${r.review}`;
        if (want.has(id)) continue;
        const title = titleOf(r.task, r.prTitle);
        want.add(id);
        revises++;
        items.push(item({ id, key: r.task, title: `${r.task} revise: ${title}`, data: {
          task: r.task, title, path: tasks.find(x => x.task.id === r.task)?.path ?? "", base, stage: vars.stage, number: r.number, review: r.review } }));
      }
      if (revises) revSummary.push(`${revises} to revise`);
      if (poll.waiting) revSummary.push(`${poll.waiting} PRs wait for the call budget`);
    }
    const nextCursor = { tree, ...(poll ? { revisions: poll.cursor } : cursor?.revisions ? { revisions: cursor.revisions } : {}) };
    if (cursor?.tree === tree && stale.length === 0) {
      if (!poll) return { cursor, summary: "no change" };
      const gone = open.filter(o => o.data.review !== undefined && !want.has(o.id)).map(o => o.id);
      const parts = ["no change", ...revSummary];
      if (gone.length) parts.push(`${gone.length} gone`);
      return { items, gone, cursor: nextCursor, summary: parts.join("; ") };
    }

    let stages = 0, reopens = 0;
    const waits = [];
    if (!tree.startsWith("none")) {
      const all = await tasksAt(sh, vars.clone, ref);
      for (const { path, task } of all) {
        if (!sameStatus(task.status, from)) continue;
        // A task waits until every task it depends on is Done on the branch.
        const undone = waiting(task, all);
        if (undone.length) {
          waits.push(wait({ id: `${task.id}:${vars.stage}`, reason: `${undone[0]} is not Done`, on: undone[0] }));
          continue;
        }
        const plan = await planAt(sh, vars.clone, ref, task.id);
        if (!plan || (await nextStage(sh, vars.clone, ref, task.id, plan)) !== vars.stage) continue;
        const id = `${task.id}:${vars.stage}`;
        const title = cleanText(task.title, MAX_TITLE);
        want.add(id);
        stages++;
        // A stuck item whose base has no plan was made from a commit before the plan merged.
        // Its prepare can never succeed, and a retry keeps the base, so the item is reopened
        // with this check's base.
        const was = open.find(o => o.id === id);
        const reopen = was !== undefined && was.status === "stuck" && typeof was.data.base === "string"
          && !(await existsAt(sh, vars.clone, was.data.base, planPath(task.id)));
        if (reopen) reopens++;
        // The key is the task: runs of one task never overlap; other tasks run beside it.
        items.push(item({ id, key: task.id, title: `${task.id} ${title}`, data: { task: task.id, title, path, base, stage: vars.stage, rounds: plan.rounds }, ...(reopen ? { reopen: true } : {}) }));
      }
    }
    // A task whose stage is written, or that left Idea, needs no council. A revise item whose PR closed is gone too.
    const gone = [...open, ...stale].map(o => o.id).filter(id => !want.has(id));
    const parts = [`${stages} for ${vars.stage}`, ...revSummary];
    if (reopens) parts.push(`${reopens} reopened because the base had no plan`);
    if (gone.length) parts.push(`${gone.length} gone`);
    const waitingOut = capWaiting(waits, parts);
    return { items, gone, cursor: nextCursor, waiting: waitingOut, summary: parts.join("; ") };
  },

  async prepare({ vars, item, dir, sh, env, fetch }) {
    const d = item.data;
    const wt = join(dir, "wt");
    let at = d.base;
    let revision: string | null = null;
    if (d.review !== undefined) {
      if (!validStage(d.stage)) throw new Error(`refused: stage ${JSON.stringify(d.stage)} is not valid`);
      const r = await startRevision({
        vars, env, fetch, sh, uid: item.uid, gen: item.gen, branch: `cue/${d.task.toLowerCase()}-${d.stage}`, pattern: branchPattern(d.stage),
        number: d.number ?? NaN, review: d.review, task: d.task,
      });
      at = r.head;
      revision = r.text;
    }
    await rm(wt, { recursive: true, force: true });
    await sh`git clone --quiet --shared --no-checkout ${vars.clone} ${wt}`;
    await sh`git -C ${wt} checkout --quiet --detach ${at}`;
    await writeFile(join(dir, "task.md"), await readFile(join(wt, d.path), "utf8"));
    await writeFile(join(dir, "plan.md"), await readFile(join(wt, planPath(d.task)), "utf8"));
    if (revision !== null) {
      // In the item folder, never in wt or out/. A revision changes no prototype.
      await writeFile(join(dir, "revision.md"), revision);
      return { worktree: wt, task: "task.md", plan: "plan.md", head: at, revision: "revision.md" };
    }
    if (!vars.prototype) return { worktree: wt, task: "task.md", plan: "plan.md" };
    // The run may change only out/, so the prototype's checkout is there.
    const proto = join(dir, "out", "proto");
    await rm(proto, { recursive: true, force: true });
    await sh`git clone --quiet --shared --no-checkout ${vars.clone} ${proto}`;
    await sh`git -C ${proto} checkout --quiet --detach ${d.base}`;
    return { worktree: wt, task: "task.md", plan: "plan.md", prototype: proto };
  },

  async progress({ vars, item, dir, sh, env, fetch, log, now, job, run, attempt, max_attempts, pr_link, progress }) {
    // A revision has its PR already, and no draft.
    if (item.stale || item.data.review !== undefined) return {};
    const d = item.data;
    if (!env.CUE_DEV_TOKEN) throw new Error("CUE_DEV_TOKEN is not set: add it to gate.env and to the secrets in config.yaml");
    if (!ID_RE.test(d.task)) throw new Error(`task ID ${JSON.stringify(d.task)} is not valid`);
    if (!validStage(d.stage)) throw new Error(`stage ${JSON.stringify(d.stage)} is not valid`);
    return progressHook({
      vars, env, fetch, sh, dir, log, now, job, run, item, status: item.status, attempt, maxAttempts: max_attempts, pr_link, progress,
      branch: `cue/${d.task.toLowerCase()}-${d.stage}`, base: d.base, title: `${stageLabel(d.stage)} ${d.task}: ${d.title}`,
      placeholder: { files: { [stagePath(d.task, d.stage)]: PLACEHOLDER } },
      // Only the ux stage shows its screens, also when it builds a prototype: the prototype
      // branch posts nothing. A later task adds a stage by changing this condition.
      ...(d.stage === "ux" ? { screens: { dir, rounds: d.rounds } } : {}),
    });
  },

  async ended({ vars, item, reason, dir, sh, fetch, env, log, runs, job, run, pr_link }) {
    if (item.stale) return;
    const d = item.data;
    // Without a draft, only a done item has anything to write.
    if (d.review === undefined && reason !== "done" && !pr_link) return;
    if (!ID_RE.test(d.task)) throw new Error(`task ID ${JSON.stringify(d.task)} is not valid`);
    if (!validStage(d.stage)) throw new Error(`stage ${JSON.stringify(d.stage)} is not valid`);
    const path = stagePath(d.task, d.stage);
    const fallback = `The ${d.stage} document for ${d.task}.`;
    if (d.review !== undefined) {
      // One chair pass and one review: the score table comes from the revision's review files.
      return reviseDocument({
        vars, env, fetch, sh, dir, log, reason, uid: item.uid, gen: item.gen, head: item.prepared?.head, runs, d,
        branch: `cue/${d.task.toLowerCase()}-${d.stage}`, path, out: "doc.md", maxBytes: MAX_DOC, label: stageLabel(d.stage),
        validate: text => {
          const why = checkWords(d.stage, text);
          if (why) throw new Error(`refused: ${why}`);
          return text;
        },
        body: async b => prBody({
          summary: await withScores(b.summary, dir, fallback), fallback, job: `council-${d.stage}`, item: item.id, runs,
          extra: [...b.extra, "", ...docSection({ repo: vars.repo, branch: `cue/${d.task.toLowerCase()}-${d.stage}`, path, doc: b.text })],
          answer: answer(path, true),
        }),
      });
    }
    if (!env.CUE_DEV_TOKEN) throw new Error("CUE_DEV_TOKEN is not set: add it to gate.env and to the secrets in config.yaml");
    const rs = revisionsOn(vars, env);
    const branch = `cue/${d.task.toLowerCase()}-${d.stage}`;
    // An item with a draft: gone and dismissed close it, and a closed draft is left alone.
    let draft: GhPr | null = null;
    if (pr_link) {
      const e = await endDraft({ vars, env, fetch, log, job, run, item, task: d.task, branch, pr_link, reason });
      if (!e) return;
      draft = e.pr;
    }
    const doc = await readRegular(join(dir, "out", "doc.md"), MAX_DOC);
    if (doc === null || doc.trim() === "") {
      if (draft) {
        await closeDraft({ vars, env, fetch, log, job, run, item, task: d.task, branch, pr_link, pr: draft, cause: "no-doc" });
        log(`${d.task}: the council wrote no out/doc.md; closed the draft ${pr_link}`);
      } else log(`${d.task}: the council wrote no out/doc.md; no PR`);
      return;
    }
    const tooLong = checkWords(d.stage, doc);
    if (tooLong) throw new Error(`refused: ${path}: ${tooLong}. Fix ${join(dir, "out", "doc.md")} and retry the item`);
    // The run gives its outcome with cue report summary; a run that did not skipped a step.
    const noOutcome = outcomeRefusal(runs);
    if (noOutcome) throw new Error(`refused: ${noOutcome}`);

    // The prototype first, so that the PR can say how to try it.
    let proto = "";
    if (vars.prototype && (await lstat(join(dir, "out", "proto")).catch(() => null))) {
      const branch = `cue/${d.task.toLowerCase()}-${d.stage}-proto`;
      const r = await commitRunTree({
        sh, vars, dir, name: "proto-commit", src: join(dir, "out", "proto"), label: "out/proto",
        base: d.base, branch, title: `Prototype for ${d.task} ${d.stage} (not for merge)`, policy: DEV_CUE_POLICY,
      });
      if ("refused" in r) {
        proto = `The gate refused the prototype: ${r.refused}. It stays in the item's folder, in \`out/proto\`.`;
        log(`${d.task}: prototype refused: ${r.refused}`);
      } else if (r.change.changed.length + r.change.added.length + r.change.deleted.length > 0) {
        const note = cleanText((await readRegular(join(dir, "out", "proto-run.md"), MAX_RUN_NOTE * 4).catch(() => null)) ?? "", MAX_RUN_NOTE, true).replace(/```/g, "'''");
        proto = [
          `The council built a throwaway prototype with mock data on \`${branch}\`. Never merge that branch. It is model-written code: read the diff before you run it.`,
          "",
          "```sh",
          `git fetch origin ${branch} && git switch --detach FETCH_HEAD`,
          "```",
          "",
          note || "The council wrote no run command; see the summary.",
        ].join("\n");
        log(`${d.task}: pushed the prototype to ${branch}`);
      }
    }

    // The ux stage: the gate renders the last round's screens again from its .ans file and
    // commits the images, with each screen's ANSI text, next to the document (docs/specs/cue-21.md).
    // The document may link only those images.
    const files: Record<string, string> = { [path]: doc };
    let shots: Record<string, Buffer> | undefined;
    let docBody = doc;
    if (d.stage === "ux") {
      const imgs = await docShots({ sh, dir, task: d.task, log });
      const why = checkDocImages(doc, imgs?.names ?? []);
      if (why) throw new Error(`refused: ${path}: ${why}. Fix ${join(dir, "out", "doc.md")} and retry the item`);
      if (imgs) {
        shots = imgs.shots;
        Object.assign(files, imgs.files);
        // A relative link does not resolve in the PR body: link the images on the PR branch there.
        docBody = doc.replace(/\]\(screens\/([1-3])\.png\)/g, (_m, k: string) =>
          `](https://github.com/${vars.repo}/blob/${branch}/docs/specs/${d.task.toLowerCase()}/screens/${k}.png?raw=true)`);
        log(`${d.task}: ${imgs.names.length} screen images from round ${imgs.round}`);
      }
    }

    let summary = await withScores(await readSummary(dir), dir, fallback);
    if (proto) summary = `${summary || `${KNOW}\n- ${fallback}`}\n\n## Try the prototype\n${proto}`;
    const body = prBody({
      summary, fallback, job: `council-${d.stage}`, item: item.id, runs,
      extra: docSection({ repo: vars.repo, branch, path, doc: docBody }),
      answer: answer(path, rs.on),
    });
    const fix = join(dir, "out", "doc.md");
    const checks: [string, string][] = [["out/doc.md", doc], ["out/summary.md", summary], ["the PR body", body]];
    for (const [name, value] of checks) {
      const why = checkMarkdown(value);
      if (why) throw new Error(`refused: ${name}: ${why}. Fix ${name === "out/doc.md" ? fix : join(dir, "out", "summary.md")} and retry the item`);
    }
    const title = `${stageLabel(d.stage)} ${d.task}: ${d.title}`;
    let number: number, url: string;
    if (draft) {
      // The draft has the PR: push the final commit over the placeholder, write the body, and mark it ready.
      await pushFinal({ sh, env, vars, dir, base: d.base, branch, files, shots, title });
      await setPrBody(fetch, env, vars.repo, draft.number, body);
      await markReady({ fetch, env, pr: draft });
      ({ number, url } = { number: draft.number, url: draft.html_url });
    } else {
      const pr = await commitAndOpenPr({ sh, fetch, env, vars, dir, base: d.base, branch, files, shots, title, body });
      ({ number, url } = pr);
    }
    log(`${d.task}: ${url}`);
    // The "revisions on" marker: requests on this PR count from now on. A rerun finds it and posts nothing.
    if (rs.on) await postOutcome(revCtx(vars, env, fetch, rs.appId), number, "on", marker.on());
  },
});
