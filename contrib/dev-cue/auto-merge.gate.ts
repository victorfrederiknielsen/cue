// A cue gate that merges open PRs while you are away (spec: docs/specs/cue-14.md).
//
// The job has one gate and no run. Every limit is code in this file, because a gate runs outside
// the guard and the sandbox. The merge happens in `check`: a protocol 2 item cannot reach done
// without a run, and `ended` hooks run on a paused job, so a merge there would break pause.
// There is no `prepare` hook and no `ended` hook.
//
// check   lists the open PRs, sorted by number. For each PR it applies these rules, in order. A rule
//         that fails holds the PR, and a held PR never reaches Jev:
//           1 the base is vars.branch, and the PR is no draft
//           2 the PR is not from a fork
//           3 the branch starts with cue/, or the author is a writer
//           4 the PR has no cue-stop label
//           5 a writer approved the head, or the review bot did (vars.review_bot_id), and no review
//             blocks the merge (approval); a PR without an approval waits and posts no comment
//           6 the changed files are all known, and none is on the deny list
//           6b a build PR (cue/<task>-build) is not behind the base branch on code: main changed nothing
//             outside backlog/ and docs/specs/ since the merge base (docs/specs/cue-18.md). The build job
//             merges main into a PR that is behind. A failed read holds the PR; git older than 2.38 turns
//             the rule off, because the build job then merges nothing
//           6c a build PR with a "Resolve conflicts with main" commit by cue@localhost waits until a trusted
//             cue:review pass marker names the current head (docs/specs/cue-18.2.md). A skipped marker does
//             not count; a commit on top keeps the rule on, so the review job must review the new head
//           7 CI is green on the head (greenStrict)
//           8 Jev scores the PR below MAX_RISK
//         Rule 5 comes before the file read, so a waiting PR costs few calls and no Jev call. The
//         review bot's approval counts only on a build branch and for no steering path (isSteering).
//         It posts one App comment for a decision, then merges with a merge commit pinned to the
//         head SHA. It merges at most one PR in each check, and then returns.
//         A dry check (cue check, c.dry) applies the same rules and asks Jev, but posts no
//         comment and merges nothing: its summary says which PR would merge.
// Truth is GitHub: the newest trusted cue:automerge marker for the head says what an earlier check
// did, so a repeated check never merges a PR twice and never posts the same comment twice.
import { gate, jev, t } from "./.cue/gate.ts";
import {
  BRANCH_RE, BudgetError, REPO_RE, STOP_LABEL, canWrite, cleanText, github, hasStop, isPerson, isSteering, marker, mergePr, mergeSupported, parseAutoMergeMarker,
  readComments, readEvents, readReviews, revCtx, stopLiftedIn, stripHtmlComments, tryLedger, trusted,
  type Answer, type AutoMergeDecision, type GhComment, type GhEvent, type GhPr, type GhReview, type GhUser, type RevCtx,
} from "./lib.ts";

/** The question that Jev answers for each PR. A constant: no PR text can change it. */
export const QUESTION = "Is this pull request clearly broken or dangerous?";
const TRUE_TEXT = "The pull request is clearly broken or dangerous.";
const FALSE_TEXT = "The pull request is not clearly broken or dangerous.";
/** The job merges a PR when the answer is below this number. The bar is very low. */
export const MAX_RISK = 0.8;
/** The most characters of each text in the Jev request, label included. The sum stays below the 2,000-character state cap of jev(). */
export const CAPS = { title: 200, body: 1500, stat: 200, paths: 1800 } as const;
/** The text that marks a cut. */
export const CUT = " [truncated]";
/** The files that the PR files API returns at most. A list that long may be cut. */
export const FILE_CAP = 300;
/** The most GitHub calls that one check makes. The open-PR list is not part of it. */
export const MERGE_CALLS = 120;
/** The most pages of check runs that the gate reads for one head. */
const CHECK_PAGES = 10;
const SHA_RE = /^[0-9a-f]{40}$/;

/**
 * The paths that a PR may never change when it merges without a person. One entry for each
 * promise to a person who is away. A directory ends with "/". A name without "/" matches a file
 * of that name in any directory.
 */
export const DENY: readonly string[] = [
  ".github/",
  "internal/guard/", "internal/harness/", "internal/job/",
  "internal/gate/",
  "contrib/dev-cue/",
  ".claude/", "claude.md", "agents.md",
  "go.mod", "go.sum", "package.json", "install.sh", "test/",
];

/**
 * Normalises a path for the deny list: "\" becomes "/", "." and empty parts go, ".." removes the
 * part before it, and the result is in lower case. Returns null for a path that climbs out of the
 * repository.
 */
export function normalizePath(path: string): string | null {
  const out: string[] = [];
  for (const part of path.replace(/\\/g, "/").split("/")) {
    if (part === "" || part === ".") continue;
    if (part === "..") { if (out.pop() === undefined) return null; continue; }
    out.push(part);
  }
  return out.join("/").toLowerCase();
}

/** Whether a path is on the deny list. A path that cannot be normalised is on it. */
export function isDenied(path: string): boolean {
  const p = normalizePath(path);
  if (p === null || p === "") return true;
  const base = p.slice(p.lastIndexOf("/") + 1);
  return DENY.some(d => (d.endsWith("/") ? p === d.slice(0, -1) || p.startsWith(d) : base === d));
}

export type GhFile = { filename: string; previous_filename?: string; additions?: number; deletions?: number };

/**
 * The changed files of a PR, read in full. Returns null when GitHub refuses a read, when a page is
 * not a list, or when the list is at the API cap of FILE_CAP files, because the list may be cut.
 */
export async function changedFiles(o: RevCtx, number: number): Promise<GhFile[] | null> {
  const all: GhFile[] = [];
  for (let page = 1; page <= FILE_CAP / 100; page++) {
    const r = await call<GhFile[]>(o, `/pulls/${number}/files?per_page=100&page=${page}`);
    if (r.status !== 200 || !Array.isArray(r.data)) return null;
    all.push(...r.data);
    if (r.data.length < 100) return all.length >= FILE_CAP ? null : all;
  }
  return null;
}

/**
 * The files that main changed since the merge base with the head, from GET /compare/<head>...<branch>.
 * Returns null when GitHub refuses the read, when the reply has no file list, or when the list fills a
 * page, because it may be cut.
 */
export async function mainFiles(o: RevCtx, head: string, branch: string): Promise<GhFile[] | null> {
  if (!SHA_RE.test(head) || !/^[A-Za-z0-9._/-]{1,200}$/.test(branch)) return null;
  const r = await call<{ files?: GhFile[] }>(o, `/compare/${head}...${branch}?per_page=100`);
  if (r.status !== 200 || !Array.isArray(r.data?.files)) return null;
  return r.data.files.length >= 100 ? null : r.data.files;
}

/** The paths that CI ignores, so a merge of main that changes only them needs no new head. */
const DOC_DIRS = ["backlog/", "docs/specs/"];

/** The first of the files whose path, or old path, is outside backlog/ and docs/specs/; null when none is. */
export function codeFile(files: GhFile[]): string | null {
  const doc = (p: unknown) => {
    const n = typeof p === "string" ? normalizePath(p) : null;
    return n !== null && DOC_DIRS.some(d => n.startsWith(d));
  };
  for (const f of files) {
    if (!doc(f?.filename)) return typeof f?.filename === "string" ? f.filename : "(unreadable)";
    if (f.previous_filename !== undefined && !doc(f.previous_filename)) return typeof f.previous_filename === "string" ? f.previous_filename : "(unreadable)";
  }
  return null;
}

/** The first file whose path, or whose old path, is on the deny list; null when none is. */
export function deniedFile(files: GhFile[]): string | null {
  for (const f of files) {
    if (typeof f?.filename !== "string") return "(unreadable)";
    if (isDenied(f.filename)) return f.filename;
    if (f.previous_filename !== undefined && (typeof f.previous_filename !== "string" || isDenied(f.previous_filename))) return f.previous_filename as string;
  }
  return null;
}

type CheckRun = { status?: string; conclusion?: string | null };
const OK_CONCLUSIONS = ["success", "neutral", "skipped"];

/**
 * The CI state of a head, from every page of check runs. "green" only when at least one run exists
 * and every run concluded success, neutral, or skipped. "running" when no run exists, when a run
 * is not completed, or when GitHub refuses a read: the gate waits and posts nothing. "red" when a
 * completed run has any other conclusion, such as failure, timed_out, cancelled, or action_required.
 */
export async function greenStrict(o: RevCtx, sha: string): Promise<"green" | "red" | "running"> {
  if (!SHA_RE.test(sha)) return "running";
  const runs: CheckRun[] = [];
  for (let page = 1; page <= CHECK_PAGES; page++) {
    const r = await call<{ total_count?: number; check_runs?: CheckRun[] }>(o, `/commits/${sha}/check-runs?per_page=100&page=${page}`);
    if (r.status !== 200 || !Array.isArray(r.data?.check_runs)) return "running";
    runs.push(...r.data.check_runs);
    const total = typeof r.data.total_count === "number" ? r.data.total_count : runs.length;
    if (r.data.check_runs.length < 100 || runs.length >= total) break;
    if (page === CHECK_PAGES) return "running";
  }
  if (runs.length === 0 || runs.some(c => c?.status !== "completed")) return "running";
  return runs.every(c => OK_CONCLUSIONS.includes(c.conclusion ?? "")) ? "green" : "red";
}

/** Calls the GitHub API and counts the call against the budget of the context. */
async function call<T>(o: RevCtx, path: string, init: { method?: string; body?: unknown } = {}) {
  if (o.budget !== undefined && o.calls >= o.budget) throw new BudgetError("the call budget is used");
  o.calls++;
  return github<T>(o.fetch, o.env, o.repo, path, init);
}

/**
 * The newest trusted cue:automerge marker for a head: the decision, or null for none. Returns an
 * Error when a trusted comment with a marker was edited. Markers of people and other Apps count for nothing.
 */
export function newestMarker(comments: GhComment[], appId: number, sha: string): { decision: AutoMergeDecision } | null | Error {
  const sorted = comments.filter(c => trusted(c, appId))
    .sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at) || (a.id ?? 0) - (b.id ?? 0));
  let found: { decision: AutoMergeDecision } | null = null;
  for (const c of sorted) {
    const marks = (c.body ?? "").split("\n").map(parseAutoMergeMarker).filter(m => m !== null);
    if (marks.length === 0) continue;
    if (c.updated_at !== c.created_at) return new Error(`a cue:automerge marker was edited (comment ${Number(c.id) || "?"})`);
    for (const m of marks) if (m!.sha === sha) found = { decision: m!.decision };
  }
  return found;
}

const REASON: Record<AutoMergeDecision, string> = {
  merge: "The score is below the threshold, so the job merges this PR.",
  hold: "The score is at or above the threshold, so the job leaves this PR open.",
  refused: "GitHub refused the merge, or the head moved. The job does not retry for this head.",
};

/**
 * The text of a decision comment, from fixed text and numbers. It never holds PR text or the Jev
 * reply. It ends with the marker. A null score means that Jev was not asked in this check.
 */
export function decisionComment(o: { score: number | null; decision: AutoMergeDecision; sha: string }): string {
  if (!SHA_RE.test(o.sha)) throw new Error("the head is not a commit");
  const score = o.score === null ? "not asked in this check; see the earlier comment" : `${o.score.toFixed(3)} (0 is safe, 1 is clearly broken or dangerous)`;
  return [
    `Question: ${QUESTION}`,
    `Score: ${score}`,
    `Threshold: the job merges when the score is below ${MAX_RISK}`,
    `Decision: ${o.decision}`,
    `Reason: ${REASON[o.decision]}`,
    `Head: ${o.sha}`,
    "",
    marker.automerge(o.sha, o.decision),
  ].join("\n");
}

/** Cuts a text to max characters, with the cut marker at the end. */
export function cut(text: string, max: number): string {
  const chars = [...text];
  return chars.length <= max ? text : chars.slice(0, max - CUT.length).join("") + CUT;
}

/** The paths text: as many whole paths as fit, then "+N more". */
export function pathsText(paths: string[], max: number): string {
  const head = "Changed paths:";
  const clean = paths.map(p => cleanText(p, 300));
  for (let k = clean.length; k >= 0; k--) {
    const rest = k < clean.length ? ` +${clean.length - k} more` : "";
    const text = head + (k > 0 ? " " + clean.slice(0, k).join(", ") : "") + rest;
    if (text.length <= max) return text;
  }
  return cut(head, max);
}

/** The four texts of the Jev request: the title, the body, the diff stat, and the paths. Each is within its cap. */
export function jevState(pr: { title?: string | null; body?: string | null }, files: GhFile[]): string[] {
  let body = String(pr.body ?? "");
  for (let prev = ""; prev !== body;) { prev = body; body = stripHtmlComments(body); }
  const adds = files.reduce((n, f) => n + (Number(f.additions) || 0), 0);
  const dels = files.reduce((n, f) => n + (Number(f.deletions) || 0), 0);
  return [
    cut(`Title: ${cleanText(String(pr.title ?? ""), CAPS.title)}`, CAPS.title),
    cut(`Body: ${cleanText(body, CAPS.body, true)}`, CAPS.body),
    cut(`Diff stat: ${files.length} files changed, ${adds} lines added, ${dels} lines removed`, CAPS.stat),
    pathsText(files.map(f => f.filename), CAPS.paths),
  ];
}

/**
 * Whether the reviews approve the head. A pure function: writer and dismissedBy return answers that
 * the caller read before.
 *
 * Who counts: an approval counts from the review bot (user.type Bot and user.id botId) and from a
 * person that isPerson and writer accept. A CHANGES_REQUESTED review counts from the review bot and
 * from any person. Other reviews count for nothing. Of each author that counts, the newest review
 * with state APPROVED, CHANGES_REQUESTED, or DISMISSED decides (by submitted_at, then id).
 * A DISMISSED review blocks like a CHANGES_REQUESTED review, unless a writer dismissed it
 * (dismissedBy gives the actor of its review_dismissed event; "error" when unknown).
 * A person's block holds on any commit; the bot's block holds on the head only.
 * Returns the approval ({ by }), a wait ({ wait }), or a hold ({ error }): an unknown answer, or a block.
 */
export function approval(reviews: GhReview[], head: string, botId: number | null,
  writer: (login: string) => Answer, dismissedBy: (reviewId: number) => GhUser | "error")
  : { by: "bot" | "writer" } | { wait: string } | { error: string } {
  type Cur = { r: GhReview; bot: boolean };
  const newest = new Map<string, Cur>();
  const clock = (r: GhReview) => { const x = Date.parse(r.submitted_at ?? ""); return Number.isNaN(x) ? 0 : x; };
  for (const r of reviews) {
    if (r?.state !== "APPROVED" && r?.state !== "CHANGES_REQUESTED" && r?.state !== "DISMISSED") continue;
    const bot = botId !== null && r.user?.type === "Bot" && r.user.id === botId;
    if (!bot && !isPerson(r.user)) continue;
    let key = "bot";
    if (!bot) {
      const login = (r.user as { login: string }).login;
      key = `p:${login.toLowerCase()}`;
      if (r.state === "APPROVED") {
        const w = writer(login);
        if (w === "error") return { error: "GitHub refused the permission read" };
        if (w !== "yes") continue;
      }
    }
    const old = newest.get(key);
    if (!old || clock(r) > clock(old.r) || (clock(r) === clock(old.r) && r.id > old.r.id)) newest.set(key, { r, bot });
  }

  let blocked = false;
  let approved: "bot" | "writer" | null = null;
  let stale: string | null = null;
  for (const { r, bot } of newest.values()) {
    let state = r.state;
    if (state === "DISMISSED") {
      const by = dismissedBy(r.id);
      if (by === "error") return { error: "the dismissal of a review could not be read" };
      if (isPerson(by)) {
        const w = writer(by.login);
        if (w === "error") return { error: "GitHub refused the permission read" };
        if (w === "yes") continue;
      }
      state = "CHANGES_REQUESTED";
    }
    const onHead = r.commit_id === head;
    if (state === "CHANGES_REQUESTED") {
      if (!bot || onHead) blocked = true;
    } else if (onHead) {
      if (!bot) approved = "writer";
      else approved ??= "bot";
    } else {
      stale = typeof r.commit_id === "string" ? r.commit_id : "";
    }
  }
  if (blocked) return { error: "a review blocks the merge" };
  if (approved) return { by: approved };
  if (stale !== null) return { wait: `the approval names ${stale.slice(0, 12)}, the head is ${head.slice(0, 12)}` };
  return { wait: reviews.length === 0 ? "no review" : "no approval" };
}

type GhMergePr = GhPr & { body?: string | null };

/** Whether a changed path is a steering path, as written or after normalisation. A missing path is not. */
function steering(path: unknown): boolean {
  if (typeof path !== "string") return false;
  return isSteering(path) || isSteering(normalizePath(path) ?? "");
}

export default gate({
  vars: t.object({
    repo: t.string().doc("owner/name of the repository on GitHub"),
    branch: t.string().doc("the branch that the PRs target, such as main"),
    app_id: t.string().optional().doc("the ID of the GitHub App that makes CUE_DEV_TOKEN (digits); the job merges nothing without it"),
    review_bot_id: t.string().optional().doc("the user ID of the review bot (digits); empty means that only a writer's approval counts"),
  }),
  data: t.object({ number: t.integer().doc("the PR number") }),
}).hooks({
  async check(c) {
    const { vars, env, fetch, log } = c;
    if (!REPO_RE.test(vars.repo)) throw new Error(`vars.repo ${JSON.stringify(vars.repo)} is not owner/name`);
    if (vars.app_id !== undefined && !/^\d{1,20}$/.test(vars.app_id)) throw new Error(`vars.app_id ${JSON.stringify(vars.app_id)} is not a number`);
    if (vars.review_bot_id && !/^\d{1,20}$/.test(vars.review_bot_id)) throw new Error(`vars.review_bot_id ${JSON.stringify(vars.review_bot_id)} is not a number`);
    const gone = [...c.open, ...c.stale].map(o => o.id);
    if (!env.CUE_DEV_TOKEN || !vars.app_id) {
      const why = !env.CUE_DEV_TOKEN ? "no CUE_DEV_TOKEN" : "no app_id";
      log(`auto-merge off: ${why}`);
      return { items: [], gone, summary: `auto-merge off: ${why}` };
    }
    const appId = Number(vars.app_id);
    const botId = vars.review_bot_id ? Number(vars.review_bot_id) : null;
    const list = await github<GhMergePr[]>(fetch, env, vars.repo, "/pulls?state=open&per_page=100");
    if (list.status !== 200) throw new Error(`GitHub refused the PR list: status ${list.status}`);
    // github() returns no headers, so a full page may hide more PRs: merge nothing.
    if (!Array.isArray(list.data) || list.data.length >= 100) throw new Error("the PR list has 100 PRs, so there may be more pages; this check merges nothing");

    const ctx: RevCtx = { ...revCtx(vars, env, fetch, appId), budget: MERGE_CALLS };
    const n = { merged: 0, held: 0, waiting: 0, waitsForApproval: 0, scored: 0 };
    let cost = 0;
    let mergeOn: boolean | undefined, warned = false;

    /** Applies the rules to one PR. Returns "merged" after a merge, else "skip". */
    const handle = async (pr: GhMergePr): Promise<"merged" | "skip"> => {
      const tag = `PR #${pr.number}`;
      const hold = (why: string): "skip" => { n.held++; log(`${tag}: held: ${why}`); return "skip"; };
      const sha = pr.head?.sha;
      if (!SHA_RE.test(sha ?? "")) return hold("the head is not a commit");
      // 1 and 2: the base, the draft state, and the fork.
      if (pr.state !== "open" || pr.base?.ref !== vars.branch || pr.draft === true) return hold("not an open PR onto the branch, or a draft");
      if (pr.head.repo?.full_name !== vars.repo) return hold("from a fork");
      // 3: a cue branch, or a writer. An error holds the PR.
      if (!pr.head.ref.startsWith("cue/")) {
        const w = isPerson(pr.user) ? await canWrite(ctx, pr.user.login) : "no";
        if (w !== "yes") return hold(w === "error" ? "GitHub refused the permission read" : "the author is no writer");
      }
      // 4: the stop label.
      if (hasStop(pr)) return hold(`the label ${STOP_LABEL} is on`);
      // 5: an approval of the head, and no blocking review. A PR without one waits: no comment, no files read.
      const reviews = await readReviews(ctx, pr.number);
      if (!reviews) return hold("the reviews could not be read in full");
      let events: GhEvent[] | null | undefined;
      const readEv = async () => (events === undefined ? (events = await readEvents(ctx, pr.number)) : events);
      const writers = new Map<string, Answer>();
      const dismissers = new Map<number, GhUser | "error">();
      for (const r of reviews) {
        if (r?.state === "APPROVED" && isPerson(r.user) && !writers.has(r.user.login)) writers.set(r.user.login, await canWrite(ctx, r.user.login));
      }
      if (reviews.some(r => r?.state === "DISMISSED")) {
        const ev = await readEv();
        for (const r of reviews) {
          if (r?.state !== "DISMISSED") continue;
          const e = ev?.find(x => x?.event === "review_dismissed" && x.dismissed_review?.review_id === r.id);
          dismissers.set(r.id, e ? (e.actor ?? null) : "error");
          if (e && isPerson(e.actor) && !writers.has(e.actor.login)) writers.set(e.actor.login, await canWrite(ctx, e.actor.login));
        }
      }
      const ap = approval(reviews, sha, botId, login => writers.get(login) ?? "error", id => dismissers.get(id) ?? "error");
      if ("error" in ap) return hold(ap.error);
      const waits = (why: string): "skip" => { n.waitsForApproval++; log(`${tag}: waits for an approval: ${why}`); return "skip"; };
      if ("wait" in ap) return waits(ap.wait);
      if (ap.by === "bot" && !BRANCH_RE.test(pr.head.ref)) return waits("only the review bot approved, and the branch is not a build branch");
      // A label that the main App, another bot, or a non-writer removed holds the PR (as in the review gate).
      if ((await stopLiftedIn(ctx, await readEv())) !== "yes") return hold(`the label ${STOP_LABEL} was removed by someone who is no writer, or the events could not be read`);
      // 6: the changed files.
      const files = await changedFiles(ctx, pr.number);
      if (!files) return hold("the changed files could not be read in full");
      if (deniedFile(files) !== null) return hold("a changed path is on the deny list");
      if (ap.by === "bot" && files.some(f => steering(f.filename) || steering(f.previous_filename))) return waits("only the review bot approved, and a changed path is a steering path");
      // 6b: a build PR that is behind main on code waits until the build job has merged main into it.
      // Without git 2.38, the build job merges nothing, so the rule is off. main can still move before
      // the merge: GitHub's "require branches to be up to date" setting closes that gap.
      if (BRANCH_RE.test(pr.head.ref)) {
        mergeOn ??= await mergeSupported(c.sh);
        if (!mergeOn) { if (!warned) { log("rule 6b off: git is older than 2.38"); warned = true; } }
        else {
          const behind = await mainFiles(ctx, sha, vars.branch);
          if (!behind) return hold("the changes of the base branch could not be read in full");
          const code = codeFile(behind);
          if (code !== null) return hold("the PR is behind the base branch on code, so the build job merges it first");
        }
        // 6c: a resolution of a conflict is code that a model wrote from two PRs. It needs a trusted
        // cue:review pass marker for this head (docs/specs/cue-18.2.md). Any commit on top keeps the rule on.
        const pc = await call<{ commit?: { author?: { email?: string }; message?: string } }[]>(ctx, `/pulls/${pr.number}/commits?per_page=100`);
        if (pc.status !== 200 || !Array.isArray(pc.data) || pc.data.length >= 100) return hold("the commits could not be read in full");
        if (pc.data.some(x => x?.commit?.author?.email === "cue@localhost" && (x.commit.message ?? "").startsWith("Resolve conflicts with main for "))) {
          const cm = await readComments(ctx, pr.number);
          if (!cm) return hold("GitHub refused the comments, or a page is full");
          const led = tryLedger(cm, appId);
          if (led instanceof Error) return hold(led.message);
          if (led.reviews.get(sha)?.kind !== "pass") return hold("the PR has a resolution of a conflict with the base branch, and no review pass marker names this head");
        }
      }
      // 7: CI. A run that is not done waits: no comment now, a score on a later check.
      const ci = await greenStrict(ctx, sha);
      if (ci === "running") { n.waiting++; log(`${tag}: waits for CI`); return "skip"; }
      if (ci === "red") return hold("CI is not green");

      // Replay: the newest trusted marker for this head says what an earlier check did.
      const comments = await readComments(ctx, pr.number);
      if (!comments) return hold("GitHub refused the comments, or a page is full");
      const seen = newestMarker(comments, appId, sha);
      if (seen instanceof Error) return hold(seen.message);
      if (seen && seen.decision !== "merge") { log(`${tag}: a ${seen.decision} marker names this head`); return "skip"; }

      let score: number | null = null;
      if (!seen) {
        // 8: Jev. A failure throws, so the check fails and nothing merges.
        const asked = await jev(c, { state: jevState(pr, files), questions: [{ key: "risk", kind: "noul", ask: QUESTION, true: TRUE_TEXT, false: FALSE_TEXT }] });
        cost += asked.cost;
        n.scored++;
        score = asked.answers.risk as number;
        const decision: AutoMergeDecision = score < MAX_RISK ? "merge" : "hold";
        if (!c.dry) await comment(ctx, pr.number, decisionComment({ score, decision, sha }));
        if (decision === "hold") return hold("Jev scored the PR at or above the threshold");
      }
      // A dry check (cue check) changes nothing on GitHub: no comment above, and no merge.
      if (c.dry) { n.merged++; log(`${tag}: would merge (dry check)`); return "merged"; }
      // The comment comes first, then the merge, so a crash between them repairs on the next check.
      const result = await mergePr({ fetch, env, repo: vars.repo, number: pr.number, sha });
      if (result === "merged") { n.merged++; log(`${tag}: merged`); return "merged"; }
      await comment(ctx, pr.number, decisionComment({ score, decision: "refused", sha }));
      return hold("GitHub refused the merge");
    };

    for (const pr of [...list.data].sort((a, b) => a.number - b.number)) {
      try {
        if ((await handle(pr)) === "merged") break;
      } catch (e) {
        if (!(e instanceof BudgetError)) throw e;
        log("the call budget is used; the next check goes on");
        break;
      }
    }
    const summary = [c.dry ? `dry check: ${n.merged} would merge` : `${n.merged} merged`, `${n.held} held`, `${n.waiting} wait for CI`, `${n.waitsForApproval} wait for an approval`, `${n.scored} scored`].join("; ");
    return { items: [], gone, summary, cost };
  },
});

/** Posts one App comment. Throws with the status only when GitHub refuses. */
async function comment(o: RevCtx, number: number, body: string): Promise<void> {
  const r = await call(o, `/issues/${number}/comments`, { method: "POST", body: { body } });
  if (r.status !== 201) throw new Error(`GitHub refused the comment on PR #${number}: status ${r.status}`);
}
