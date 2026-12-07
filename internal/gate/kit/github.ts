// cue gate kit 12: the git and GitHub base of a gate. Imports only node: modules and ./gate.ts.
// `cue gate init` writes this file to <gate dir>/.cue/github.ts. Do not edit it.
// A gate imports it only when it needs git or GitHub:  import { github, fetchBranch } from "./.cue/github.ts"
//
// The token reaches git only through credentialHelper() in the command. No code here writes
// it to a file, to argv, or to a URL. An error of github() names the status, never the reply.
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fake, type FetchCall, type Result, type Sh } from "./gate.ts";

export const REPO_RE = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;

// ------------------------------------------------------------------ git

const SECRET_NAME_RE = /^[A-Z][A-Z0-9_]{0,63}$/;

/**
 * The git options that give git the token of the environment variable `name`. The helper
 * answers only "get", so git stores nothing. The name goes into a shell function, so it
 * must match SECRET_NAME_RE; any other name throws.
 */
export function credentialHelper(name = "CUE_DEV_TOKEN"): string[] {
  if (typeof name !== "string" || !SECRET_NAME_RE.test(name)) throw new Error(`${JSON.stringify(name)} is not a variable name for the credential helper`);
  return ["-c", "credential.helper=", "-c", `credential.helper=!f() { test "$1" = get && echo username=x-access-token && echo "password=$${name}"; }; f`];
}

// The token comes from the hook's environment (gate.env), never from argv.
export const HELPER = credentialHelper();

export const remoteOf = (v: { repo: string; remote?: string }) => v.remote ?? `https://github.com/${v.repo}.git`;

/**
 * The git errors of a fetch when another fetch into the same clone holds a lock. One webhook
 * delivery starts the checks of several jobs that share the clone at the same time.
 */
export const LOCK_RE = /cannot lock ref|unable to update local ref|Unable to create '[^']*\.lock': File exists|another git process seems to be running/i;
/** The most fetches that fetchBranch makes when another fetch holds a lock. */
export const FETCH_TRIES = 5;

/**
 * Fetches a branch of origin into the clone, as refs/remotes/origin/<branch>. When another
 * fetch holds a lock in the clone (LOCK_RE), it waits and fetches again, up to FETCH_TRIES
 * fetches. Any other error throws at once. wait is for tests.
 */
export async function fetchBranch(sh: Sh, clone: string, env: Record<string, string>, branch: string, wait = (ms: number) => new Promise<void>(r => setTimeout(r, ms))) {
  for (let n = 1; ; n++) {
    const r = await sh.try`git -C ${clone} ${env.CUE_DEV_TOKEN ? HELPER : []} fetch --quiet origin ${`+refs/heads/${branch}:refs/remotes/origin/${branch}`}`;
    if (r.code === 0) return;
    if (n >= FETCH_TRIES || !LOCK_RE.test(r.stderr)) throw new Error(`git fetch of ${branch} exited ${r.code}: ${r.stderr.trim()}`);
    // 250 ms, 500 ms, and so on, with jitter, so that the fetches that waited do not meet again.
    await wait(250 * n + Math.floor(Math.random() * 250));
  }
}

/** The author email of the commits that cue makes. */
export const CUE_EMAIL = "cue@localhost";
/** The identity of a commit that cue makes, as git options. */
export const CUE_IDENTITY = ["-c", "user.name=cue", "-c", `user.email=${CUE_EMAIL}`, "-c", "commit.gpgsign=false"];

// ------------------------------------------------------------------ GitHub

export type GithubInit = {
  method?: string; body?: unknown;
  /** The token to send. The default is env.CUE_DEV_TOKEN. */
  token?: string;
  /** "error" makes fetch refuse a redirect. The default is "follow". */
  redirect?: "error" | "follow";
  /** Sent as x-github-api-version. */
  version?: string;
};

/**
 * Calls the GitHub REST API with CUE_DEV_TOKEN, or with init.token. An error names only the
 * status, never the response. A repo that is not owner/name throws before any call.
 */
export async function github<T>(f: typeof fetch, env: Record<string, string>, repo: string, path: string, init: GithubInit = {}): Promise<{ status: number; data: T }> {
  if (!REPO_RE.test(repo)) throw new Error(`repo ${JSON.stringify(repo)} is not owner/name`);
  const headers: Record<string, string> = { authorization: `Bearer ${init.token ?? env.CUE_DEV_TOKEN}`, accept: "application/vnd.github+json" };
  if (init.version !== undefined) headers["x-github-api-version"] = init.version;
  if (init.body !== undefined) headers["content-type"] = "application/json";
  const res = await f(`https://api.github.com/repos/${repo}${path}`, {
    method: init.method ?? "GET", headers, body: init.body === undefined ? undefined : JSON.stringify(init.body),
    ...(init.redirect === undefined ? {} : { redirect: init.redirect }),
  });
  const text = await res.text();
  let data: any = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  return { status: res.status, data };
}

/** What the GitHub calls of a check need: the API, the repo, and a call count with an optional budget. */
export type GhCtx = { fetch: typeof fetch; env: Record<string, string>; repo: string; calls: number; budget?: number };

/** Thrown when a check has used its call budget. */
export class BudgetError extends Error {}

/** Calls the GitHub API and counts the call against the budget, when the context has one. */
export async function ghCall<T>(o: GhCtx, path: string, init: GithubInit = {}): Promise<{ status: number; data: T }> {
  if (o.budget !== undefined && o.calls >= o.budget) throw new BudgetError("the call budget is used");
  o.calls++;
  return github<T>(o.fetch, o.env, o.repo, path, init);
}

/**
 * Reads one page of a list, size items at most (the default is 100). Returns null for a
 * status other than 200, for a body that is not an array, and for a full page, because a
 * full page can hide more pages.
 */
export async function readPage<T>(o: GhCtx, path: string, size = 100): Promise<T[] | null> {
  const r = await ghCall<T[]>(o, `${path}${path.includes("?") ? "&" : "?"}per_page=${size}`);
  return r.status === 200 && Array.isArray(r.data) && r.data.length < size ? r.data : null;
}

export type OpenedPr = { url: string; number: number; created: boolean };

/**
 * Opens a PR, or finds the open PR of the branch when one exists. Returns its URL and number;
 * created is false for a PR that existed. With draft, the PR opens as a draft, and an
 * existing PR counts only when its head is in the repository.
 */
export async function openPr(f: typeof fetch, env: Record<string, string>, repo: string, pr: { title: string; head: string; base: string; body: string; draft?: boolean }): Promise<OpenedPr> {
  const r = await github<{ html_url: string; number: number }>(f, env, repo, "/pulls", { method: "POST", body: pr });
  if (r.status === 201) return { url: r.data.html_url, number: r.data.number, created: true };
  if (r.status === 422) {
    const owner = repo.split("/")[0];
    const q = await github<{ html_url: string; number: number; head?: { repo?: { full_name?: string } | null } }[]>(f, env, repo, `/pulls?state=open&head=${encodeURIComponent(`${owner}:${pr.head}`)}`);
    if (q.status === 200 && Array.isArray(q.data)) {
      const found = pr.draft ? q.data.find(p => p?.head?.repo?.full_name === repo) : q.data[0];
      if (found) return { url: found.html_url, number: found.number, created: false };
    }
  }
  throw new Error(`GitHub refused the PR: status ${r.status}`);
}

/** The remote of a repository: the repo, and a remote URL or path that replaces github.com. */
export type Remote = { repo: string; remote?: string };

/** A full commit ID: 40 lowercase hex digits. */
export const SHA40_RE = /^[0-9a-f]{40}$/;

const AUTHOR_PART = "[^\\s\"'`<>$\\\\;|&@]";
const AUTHOR_RE = new RegExp(`^(?!-)${AUTHOR_PART}+@${AUTHOR_PART}+$`);

/**
 * Checks the author email of the commits that cue makes, and returns it. The default is
 * CUE_EMAIL. The value must be local@domain. Neither part holds white space, a quote, a
 * backtick, or one of < > $ \ ; | &, and the local part does not start with "-". Any other
 * value throws before a git command runs, because a loose value could make every commit
 * "cue's own", and the value goes into `git -c`.
 */
export function checkAuthor(author: string | undefined = CUE_EMAIL): string {
  if (typeof author !== "string" || !AUTHOR_RE.test(author)) throw new Error(`refused: ${JSON.stringify(author)} is not a commit author email`);
  return author;
}

/** The git options of the identity of a commit that cue makes, with this author email. */
const identity = (author: string) => ["-c", "user.name=cue", "-c", `user.email=${author}`, "-c", "commit.gpgsign=false"];

/**
 * Commits files (path → text) on branch, from base, in a new clone c of vars.clone. Removes c
 * first. edit runs after the checkout and returns more paths to add; it may write files in
 * the clone it gets. Throws `commit has no file` when files and edit give no path. The
 * commit's author is author (the default is CUE_EMAIL).
 */
export async function commitFiles(o: {
  sh: Sh; vars: { clone: string }; c: string; base: string; branch: string; files: Record<string, string>;
  edit?: (c: string) => Promise<string[]>; author?: string; title: string;
}): Promise<void> {
  const author = checkAuthor(o.author);
  const { sh, c } = o;
  await rm(c, { recursive: true, force: true });
  await sh`git clone --quiet --shared --no-checkout ${o.vars.clone} ${c}`;
  await sh`git -C ${c} checkout --quiet -B ${o.branch} ${o.base}`;
  const paths = Object.keys(o.files);
  if (o.edit) paths.push(...await o.edit(c));
  if (paths.length === 0) throw new Error("commit has no file");
  for (const [p, text] of Object.entries(o.files)) {
    await mkdir(dirname(join(c, p)), { recursive: true });
    await writeFile(join(c, p), text.endsWith("\n") ? text : text + "\n");
  }
  await sh`git -C ${c} add -- ${paths}`;
  // No signing: the daemon has no SSH or GPG agent, and the commit is the job's, not yours.
  await sh`git -C ${c} ${identity(author)} commit --quiet -m ${o.title}`;
}

/**
 * Commits files (path → text) on branch, from base, in a new clone at <dir>/commit. edit runs
 * after the checkout and returns more paths to add; it may write files in the clone it gets.
 * Pushes the branch and opens a PR, or finds its open PR. Returns the PR's URL and number.
 * Nothing that a run wrote reaches git except files and what edit adds.
 */
export async function commitAndOpenPr(o: {
  sh: Sh; fetch: typeof fetch; env: Record<string, string>;
  vars: { repo: string; clone: string; branch: string; remote?: string };
  dir: string; base: string; branch: string; files: Record<string, string>;
  edit?: (clone: string) => Promise<string[]>;
  title: string; body: string;
}): Promise<OpenedPr> {
  const { sh } = o;
  const c = join(o.dir, "commit");
  await commitFiles({ sh, vars: o.vars, c, base: o.base, branch: o.branch, files: o.files, edit: o.edit, title: o.title });
  await sh`git -C ${c} ${HELPER} push --quiet --force ${remoteOf(o.vars)} ${`HEAD:refs/heads/${o.branch}`}`;
  const pr = await openPr(o.fetch, o.env, o.vars.repo, { title: o.title, head: o.branch, base: o.vars.branch, body: o.body });
  await rm(c, { recursive: true, force: true });
  return pr;
}

/** The head of refs/heads/<branch> on the remote, read from the clone c, or "" when the branch does not exist. */
export async function remoteHead(sh: Sh, c: string, vars: Remote, env: Record<string, string>, branch: string): Promise<string> {
  const ref = `refs/heads/${branch}`;
  const auth = env.CUE_DEV_TOKEN ? HELPER : [];
  const ls = await sh`git -C ${c} ${auth} ls-remote ${remoteOf(vars)} ${ref}`;
  return ls.stdout.split("\n").map(l => l.split("\t")).find(([, r]) => r === ref)?.[0] ?? "";
}

/**
 * Opens a draft PR. When the branch does not exist, pushes a commit of files (and of the paths
 * of edit) to it, with a lease that makes the push work only for a branch that does not
 * exist. When it exists, pushes nothing: a person's commits or an earlier generation's
 * branch stay. Then opens the PR as a draft, or finds its open PR.
 */
export async function openDraft(o: {
  sh: Sh; fetch: typeof fetch; env: Record<string, string>;
  vars: { repo: string; clone: string; branch: string; remote?: string };
  dir: string; base: string; branch: string; files: Record<string, string>;
  edit?: (c: string) => Promise<string[]>; author?: string;
  title: string; body: string;
}): Promise<OpenedPr> {
  const { sh } = o;
  const author = checkAuthor(o.author);
  const ref = `refs/heads/${o.branch}`;
  if (!(await remoteHead(sh, o.vars.clone, o.vars, o.env, o.branch))) {
    const c = join(o.dir, "commit");
    try {
      await commitFiles({ sh, vars: o.vars, c, base: o.base, branch: o.branch, files: o.files, edit: o.edit, author, title: o.title });
      await sh`git -C ${c} ${HELPER} push --quiet ${`--force-with-lease=${ref}:`} ${remoteOf(o.vars)} ${`HEAD:${ref}`}`;
    } finally {
      await rm(c, { recursive: true, force: true });
    }
  }
  return openPr(o.fetch, o.env, o.vars.repo, { title: o.title, head: o.branch, base: o.vars.branch, body: o.body, draft: true });
}

/** The commits in base..head by an author other than `author` (the default is CUE_EMAIL): their SHAs, in git's order. */
export async function foreignCommits(o: { sh: Sh; c: string; base: string; head: string; author?: string }): Promise<string[]> {
  const author = checkAuthor(o.author);
  if (!SHA40_RE.test(o.base) || !SHA40_RE.test(o.head)) throw new Error("progress: the base or the head is not a commit");
  const r = await o.sh`git -C ${o.c} log --format=%H%x09%ae ${`${o.base}..${o.head}`}`;
  return r.stdout.split("\n").filter(Boolean).map(l => l.split("\t")).filter(([sha, email]) => SHA40_RE.test(sha ?? "") && email !== author).map(([sha]) => sha);
}

/**
 * Pushes HEAD of the clone c over the branch, for an item that has a PR. Refuses when the
 * branch has a commit that cue did not make (one by an author other than `author`). Pushes
 * with a lease at the head that it checked, so a push after the check makes the push fail.
 * Never uses --force. base is the commit that the branch starts from.
 */
export async function pushOver(o: { sh: Sh; c: string; vars: Remote; env: Record<string, string>; branch: string; base: string; author?: string }): Promise<void> {
  const { sh, c } = o;
  const author = checkAuthor(o.author);
  const ref = `refs/heads/${o.branch}`;
  const auth = o.env.CUE_DEV_TOKEN ? HELPER : [];
  const remote = remoteOf(o.vars);
  const head = await remoteHead(sh, c, o.vars, o.env, o.branch);
  if (head) {
    await sh`git -C ${c} ${auth} fetch --quiet ${remote} ${`+${ref}:refs/cue/remote`}`;
    const bad = await foreignCommits({ sh, c, base: o.base, head, author });
    if (bad.length) throw new Error(`refused: the branch has commits that cue did not make: ${bad[0].slice(0, 12)}`);
  }
  const p = await sh.try`git -C ${c} ${auth} push --quiet ${`--force-with-lease=${ref}:${head}`} ${remote} ${`HEAD:${ref}`}`;
  if (p.code !== 0) {
    if (/stale info|rejected/.test(p.stderr)) throw new Error(`refused: ${o.branch} moved while cue pushed to it`);
    throw new Error(`git push of ${o.branch}: exit ${p.code}: ${p.stderr.trim().split("\n").slice(-3).join(" | ")}`);
  }
}

/**
 * Commits files (and the paths of edit) on base in a new clone at <dir>/commit, and pushes
 * the commit over the branch with pushOver. Removes the clone on every path.
 */
export async function pushFinal(o: {
  sh: Sh; env: Record<string, string>; vars: { repo: string; clone: string; remote?: string };
  dir: string; base: string; branch: string; files: Record<string, string>;
  edit?: (c: string) => Promise<string[]>; author?: string; title: string;
}): Promise<void> {
  const author = checkAuthor(o.author);
  const c = join(o.dir, "commit");
  try {
    await commitFiles({ sh: o.sh, vars: o.vars, c, base: o.base, branch: o.branch, files: o.files, edit: o.edit, author, title: o.title });
    await pushOver({ sh: o.sh, c, vars: o.vars, env: o.env, branch: o.branch, base: o.base, author });
  } finally {
    await rm(c, { recursive: true, force: true });
  }
}

/** Sets the body of a PR. */
export async function setPrBody(f: typeof fetch, env: Record<string, string>, repo: string, number: number, body: string): Promise<void> {
  const r = await github(f, env, repo, `/pulls/${number}`, { method: "PATCH", body: { body } });
  if (r.status !== 200) throw new Error(`GitHub refused the PR body of #${number}: status ${r.status}`);
}

/**
 * Calls the GitHub GraphQL API with CUE_DEV_TOKEN, or with init.token, which goes only in the
 * authorization header. Returns the status and the parsed reply, or the text of a reply that
 * is not JSON. Does not throw for a status: each caller decides, and each error names the
 * status, never the reply.
 */
export async function graphql<T>(
  f: typeof fetch, env: Record<string, string>, body: { query: string; variables?: unknown },
  init: { token?: string; redirect?: "error" | "follow"; version?: string } = {},
): Promise<{ status: number; data: T | string | null }> {
  const headers: Record<string, string> = { authorization: `Bearer ${init.token ?? env.CUE_DEV_TOKEN}`, accept: "application/vnd.github+json", "content-type": "application/json" };
  if (init.version !== undefined) headers["x-github-api-version"] = init.version;
  const res = await f("https://api.github.com/graphql", {
    method: "POST", headers, body: JSON.stringify(body),
    ...(init.redirect === undefined ? {} : { redirect: init.redirect }),
  });
  const text = await res.text();
  let data: T | string | null = null;
  try { data = text ? JSON.parse(text) as T : null; } catch { data = text; }
  return { status: res.status, data };
}

/**
 * Marks a draft PR ready for review. Does nothing for a PR that is not a draft. The REST API
 * has no route for it, so this calls GraphQL. The error names the status, never the response.
 */
export async function markReady(o: { fetch: typeof fetch; env: Record<string, string>; pr: { number: number; draft?: boolean; node_id?: string } }): Promise<void> {
  if (o.pr.draft !== true) return;
  const fail = (status: number | string) => new Error(`GitHub refused to mark PR #${o.pr.number} ready: status ${status}`);
  const id = o.pr.node_id ?? "";
  if (!/^[A-Za-z0-9_=-]{1,100}$/.test(id)) throw fail("no node ID");
  const query = "mutation($id: ID!) { markPullRequestReadyForReview(input: { pullRequestId: $id }) { pullRequest { number isDraft } } }";
  const r = await graphql<{ errors?: unknown }>(o.fetch, o.env, { query, variables: { id } });
  if (r.status !== 200 || !r.data || typeof r.data !== "object" || r.data.errors) throw fail(r.status);
}

/** Closes a PR. */
export async function closePr(o: { fetch: typeof fetch; env: Record<string, string>; repo: string; number: number }): Promise<void> {
  const r = await github(o.fetch, o.env, o.repo, `/pulls/${o.number}`, { method: "PATCH", body: { state: "closed" } });
  if (r.status !== 200) throw new Error(`GitHub refused to close PR #${o.number}: status ${r.status}`);
}

/**
 * Merges a PR with a merge commit, pinned to sha: GitHub answers 409 when the head moved.
 * "merged" for status 200. "refused" for 403, 405, and 409. Throws for any other status.
 */
export async function mergePr(o: { fetch: typeof fetch; env: Record<string, string>; repo: string; number: number; sha: string }): Promise<"merged" | "refused"> {
  if (!SHA40_RE.test(o.sha)) throw new Error(`the head of PR #${o.number} is not a commit`);
  const r = await github(o.fetch, o.env, o.repo, `/pulls/${o.number}/merge`, { method: "PUT", body: { merge_method: "merge", sha: o.sha } });
  if (r.status === 200) return "merged";
  if (r.status === 403 || r.status === 405 || r.status === 409) return "refused";
  throw new Error(`GitHub refused to merge PR #${o.number}: status ${r.status}`);
}

/** An issue comment, as GitHub lists it. */
export type IssueComment = { id?: number; body?: string | null; user?: { login?: string; type?: string; id?: number } | null; created_at?: string; updated_at?: string };

/** Reads the issue comments of a PR: one page. Returns null on a status other than 200 or a full page. */
export function readComments<T = IssueComment>(o: GhCtx, number: number): Promise<T[] | null> {
  return readPage<T>(o, `/issues/${number}/comments`);
}

/** Posts an issue comment on a PR. Returns the status; the caller decides what a status means. */
export async function postComment(o: GhCtx, number: number, body: string): Promise<number> {
  return (await ghCall(o, `/issues/${number}/comments`, { method: "POST", body: { body } })).status;
}

/** Edits an issue comment. Returns the status. Throws before any call unless id is a positive safe integer. */
export async function editComment(o: GhCtx, id: number, body: string): Promise<number> {
  if (!Number.isSafeInteger(id) || id <= 0) throw new Error("refused: the comment ID is not a positive integer");
  return (await ghCall(o, `/issues/comments/${id}`, { method: "PATCH", body: { body } })).status;
}

// ------------------------------------------------------------------ merges of main (docs/specs/cue-18.md)

/** The answer of a check that can fail to read: yes, no, or error. */
export type Answer = "yes" | "no" | "error";

/** The environment of every merge command of a gate: no user or system config, no attributes from the system. */
const MERGE_ENV = ["GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1"];
/** The git options of every merge command: no hook, no fsmonitor, no rerere, and plain conflict markers. */
const MERGE_OPTS = ["-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=", "-c", "rerere.enabled=false", "-c", "merge.conflictStyle=merge"];
const TREE_RE = /^[0-9a-f]{40}(?:[0-9a-f]{24})?$/;

/**
 * Runs one git command of a merge in the clone c: merge-tree, merge, commit, and the commands
 * that read their paths. A gate runs outside the guard, so no user config, hook, merge driver,
 * or filter may take part. The caller adds --no-verify to a commit and -z to a path list.
 * Does not throw on a non-zero exit.
 */
export function gitMerge(sh: Sh, c: string, args: readonly (string | number)[]): Promise<Result> {
  return sh.try`env ${MERGE_ENV} git -C ${c} ${MERGE_OPTS} ${args}`;
}

/** Whether git is 2.38 or later, the first version with merge-tree --write-tree. */
export async function mergeSupported(sh: Sh): Promise<boolean> {
  const r = await sh.try`git version`;
  const m = /(\d+)\.(\d+)/.exec(r.stdout);
  if (r.code !== 0 || !m) return false;
  return Number(m[1]) > 2 || (Number(m[1]) === 2 && Number(m[2]) >= 38);
}

/** One stage of a conflicted path: the mode, the object, the stage (1 base, 2 ours, 3 theirs), and the path. */
export type Stage = { mode: string; oid: string; stage: number; path: string };

/** The most conflicted files that a merge run resolves. A merge with more gives an ask. */
export const MAX_CONFLICT_FILES = 20;

const STAGE_RECORD_RE = /^(\d{6}) ([0-9a-f]{40}(?:[0-9a-f]{24})?) ([123])[\t ]([\s\S]+)$/;

/**
 * Parses the records of the conflicted file info: "<mode> <object> <stage><TAB><path>", one for
 * each stage of each path (git merge-tree -z and git ls-files -u -z, each record ended by a NUL).
 * Stops at the first empty record, where merge-tree starts its messages. Skips a record that does not parse.
 */
export function parseStages(records: string[]): Stage[] {
  const out: Stage[] = [];
  for (const r of records) {
    if (r === "") break;
    const m = STAGE_RECORD_RE.exec(r);
    if (m) out.push({ mode: m[1], oid: m[2], stage: Number(m[3]), path: m[4] });
  }
  return out;
}

/** The result of merge-tree: the exit code (0 clean, 1 conflict), the tree, the conflicted paths, and their stages. */
export type MergeTree = { code: number; tree: string; conflicts: string[]; stages: Stage[]; stderr: string };

/** Merges the commits a and b in memory (git merge-tree --write-tree). Both are 40-hex commits. */
export async function mergeTree(sh: Sh, c: string, a: string, b: string): Promise<MergeTree> {
  if (!SHA40_RE.test(a) || !SHA40_RE.test(b)) throw new Error("merge: a side is not a commit");
  const r = await gitMerge(sh, c, ["merge-tree", "--write-tree", "-z", a, b]);
  const parts = r.stdout.split("\0");
  const stages = r.code === 1 ? parseStages(parts.slice(1)) : [];
  const conflicts = [...new Set(stages.map(s => s.path))];
  return { code: r.code, tree: (parts[0] ?? "").trim(), conflicts, stages, stderr: r.stderr };
}

/** A conflicted path, and whether it is a content conflict: text in a regular file on all three sides. */
export type Conflict = { path: string; content: boolean };

/**
 * Reads the kind of each conflicted path from its stages, sorted by path. A path is a content
 * conflict when it has stages 1, 2, and 3, each a regular file (mode 100644 or 100755), and no
 * stage holds a NUL byte or is longer than maxBytes (the default is 1 MiB). A rename, delete,
 * symlink, submodule, add/add, or binary conflict is not one. Reads the blobs of c with git cat-file.
 */
export async function mergeConflicts(sh: Sh, c: string, stages: Stage[], maxBytes = 1 << 20): Promise<Conflict[]> {
  const by = new Map<string, Stage[]>();
  for (const s of stages) by.set(s.path, [...(by.get(s.path) ?? []), s]);
  const out: Conflict[] = [];
  for (const path of [...by.keys()].sort()) {
    const ss = by.get(path)!;
    // Past the limit the plan asks anyway: read no more blobs.
    let content = out.length <= MAX_CONFLICT_FILES && [1, 2, 3].every(n => ss.filter(s => s.stage === n).length === 1) && ss.length === 3
      && ss.every(s => s.mode === "100644" || s.mode === "100755");
    for (const s of content ? ss : []) {
      const size = await gitMerge(sh, c, ["cat-file", "-s", s.oid]);
      if (size.code !== 0 || !(Number(size.stdout.trim()) <= maxBytes)) { content = false; break; }
      const blob = await gitMerge(sh, c, ["cat-file", "blob", s.oid]);
      if (blob.code !== 0 || blob.stdout.includes("\0")) { content = false; break; }
    }
    out.push({ path, content });
  }
  return out;
}

/** What a merge does about a set of conflicts: the gate resolves the PR's own file, a run resolves text, or an ask. */
export type ConflictPlan = { act: "task" } | { act: "ask" } | { act: "resolve"; paths: string[] };

/** A path that a run may edit: no control character, no "." or ".." part, not absolute. */
const safePath = (p: string) => !/[\x00-\x1f\x7f]/.test(p) && !p.startsWith("/") && !p.split("/").some(s => s === "" || s === "." || s === "..");

/**
 * Decides, in this order: only the PR's own file (`own`) conflicts, or no other path does: "task"
 * (the gate resolves it). No conflict at all, more than MAX_CONFLICT_FILES paths, a path that is
 * not a content conflict, a path that is unsafe, a path under .github/, or a path that o.refuse
 * refuses: "ask". Else "resolve" with the content conflicts without the own file. The checks
 * of safePath and .github/ are in code: no option switches them off.
 */
export function planConflicts(cs: Conflict[], own: string, o: { refuse?: (path: string) => boolean } = {}): ConflictPlan {
  if (!cs.length) return { act: "ask" };
  const rest = cs.filter(x => x.path !== own);
  if (!rest.length) return { act: "task" };
  if (cs.length > MAX_CONFLICT_FILES) return { act: "ask" };
  for (const x of rest) {
    if (!x.content || !safePath(x.path) || x.path.startsWith(".github/") || o.refuse?.(x.path)) return { act: "ask" };
  }
  return { act: "resolve", paths: rest.map(x => x.path) };
}

/**
 * The conflict set of the merge in progress in the clone c (git ls-files -u -z), for a run that
 * resolves it: the paths to resolve, whether the own file conflicts too, and the stages of each
 * path. Throws when the set is empty, holds only the own file, or is not safe for a run (see planConflicts).
 * The field taskFile names the own file.
 */
export async function stateConflicts(sh: Sh, c: string, own: string, o: { refuse?: (path: string) => boolean } = {}): Promise<{ paths: string[]; taskFile: boolean; stages: Map<string, Stage[]> }> {
  const u = await gitMerge(sh, c, ["ls-files", "-u", "-z"]);
  if (u.code !== 0) throw new Error(`git ls-files exited ${u.code}`);
  const stages = parseStages(u.stdout.split("\0"));
  const cs = await mergeConflicts(sh, c, stages);
  if (!cs.length) throw new Error("the merge has no conflict");
  const plan = planConflicts(cs, own, o);
  if (plan.act === "task") throw new Error("only the task file conflicts");
  if (plan.act === "ask") throw new Error("the conflicts are not text files that a run may change");
  const by = new Map<string, Stage[]>();
  for (const s of stages) by.set(s.path, [...(by.get(s.path) ?? []), s]);
  return { paths: plan.paths, taskFile: cs.some(x => x.path === own), stages: by };
}

/** The paths under .github/workflows/ that the tree differs from the commit head. Throws on a git error. */
export async function workflowChanges(sh: Sh, c: string, head: string, tree: string): Promise<string[]> {
  const wf = await gitMerge(sh, c, ["diff-tree", "-r", "--name-only", "-z", "--no-renames", head, tree, "--", ".github/workflows/"]);
  if (wf.code !== 0) throw new Error(`git diff-tree exited ${wf.code}`);
  return wf.stdout.split("\0").filter(Boolean);
}

/**
 * Whether the commit sha is the work of the author (the default is CUE_EMAIL), read from git in
 * the clone. "yes" when its author email is `author`, or when it is a clean merge of
 * origin/<base>: exactly two parents, the second an ancestor of origin/<base>, the tree equal
 * to what merge-tree makes of the two parents (exit 0), and the first parent the author's by
 * the same rule. A clean "Update branch" merge passes; a hand resolution, committed markers, a
 * third parent, and a second parent off main do not. "no" when the commit is not in the clone
 * after a fetch. A failed read is "error". The author is checked before any git command.
 */
export async function ownCommit(o: { sh: Sh; clone: string; env: Record<string, string>; base: string; sha: string; author?: string }): Promise<Answer> {
  const author = checkAuthor(o.author);
  const { sh, clone: c, sha } = o;
  const have = async () => (await sh.try`git -C ${c} cat-file -e ${`${sha}^{commit}`}`).code === 0;
  if (!(await have())) {
    await sh.try`git -C ${c} ${o.env.CUE_DEV_TOKEN ? HELPER : []} fetch --quiet origin ${sha}`;
    if (!(await have())) return "no";
  }
  try {
    await fetchBranch(sh, c, o.env, o.base);
  } catch {
    return "error";
  }
  const main = `origin/${o.base}`;
  let cur = sha;
  for (let depth = 0; depth < 64; depth++) {
    const info = await sh.try`git -C ${c} log -1 --format=%ae%n%P%n%T ${cur}`;
    if (info.code !== 0) return "error";
    const [email, parents, tree] = info.stdout.split("\n");
    if (email === author) return "yes";
    const ps = (parents ?? "").split(" ").filter(Boolean);
    if (ps.length !== 2 || !ps.every(p => SHA40_RE.test(p))) return "no";
    const anc = await sh.try`git -C ${c} merge-base --is-ancestor ${ps[1]} ${main}`;
    if (anc.code === 1) return "no";
    if (anc.code !== 0) return "error";
    const mt = await mergeTree(sh, c, ps[0], ps[1]);
    if (mt.code === 1) return "no";
    if (mt.code !== 0) return "error";
    if (mt.tree !== tree) return "no";
    cur = ps[0];
  }
  return "no";
}

/** What mergeState decides for one build PR. */
export type MergeVerdict =
  | { act: "none"; why: string; log?: boolean }
  | { act: "ask"; why: MergeWhy; head: string }
  | { act: "merge"; head: string; conflict: boolean }
  | { act: "resolve"; head: string; conflicts: string[] };
/** The reason of a merge ask: the text that the build skill puts in its question. */
export type MergeWhy = "a conflict" | "a change under .github/workflows/" | "the merge failed";

/** The paths that main changed since the merge base of head and main. null when there is no merge base. */
export async function mainChanges(sh: Sh, c: string, head: string, main: string): Promise<string[] | null> {
  if (!SHA40_RE.test(head) || !SHA40_RE.test(main)) throw new Error("merge: a side is not a commit");
  const mb = await gitMerge(sh, c, ["merge-base", head, main]);
  const base = mb.stdout.trim();
  if (mb.code !== 0 || !SHA40_RE.test(base)) return null;
  const d = await gitMerge(sh, c, ["diff", "--name-only", "-z", "--no-renames", base, main]);
  if (d.code !== 0) throw new Error(`git diff exited ${d.code}`);
  return d.stdout.split("\0").filter(Boolean);
}

/**
 * What a gate does about a PR when main moves. head is the PR head, main the commit of the base
 * branch that the check read, and taskPath the PR's own file on main ("" for none). Fetches the
 * branch into the clone; never pushes. The order of the checks stays, because each one gates the
 * next and the GitHub reads come late: head and main are commits; fetch; the branch has not
 * moved; merge-tree; the changes of main; the docs-only rule (o.docPaths); o.own; the change
 * under .github/workflows/; the conflict plan (with o.refuse); and o.ci, for a clean merge only.
 * See "mergeState" in docs/specs/cue-18.md.
 */
export async function mergeState(o: {
  sh: Sh; env: Record<string, string>; clone: string; branch: string; head: string; main: string; taskPath: string;
  /** Main changes only here: "up to date". The default is none. */
  docPaths?: readonly string[];
  refuse?: (path: string) => boolean;
  /** Whether the gate made the head. */
  own: (head: string) => Promise<Answer>;
  /** The state of the checks of the head: "green", or another state. */
  ci: (head: string) => Promise<string>;
}): Promise<MergeVerdict> {
  const { sh, env } = o, c = o.clone, docPaths = o.docPaths ?? [];
  const none = (why: string, log = false): MergeVerdict => ({ act: "none", why, log });
  if (!SHA40_RE.test(o.head) || !SHA40_RE.test(o.main)) return none("a head or a main that is not a commit", true);
  await fetchBranch(sh, c, env, o.branch);
  const now = (await sh`git -C ${c} rev-parse ${`origin/${o.branch}`}`).stdout.trim();
  if (now !== o.head) return none(`${o.branch} moved from ${o.head.slice(0, 12)} to ${now.slice(0, 12)}`);
  const mt = await mergeTree(sh, c, o.head, o.main);
  if (mt.code !== 0 && mt.code !== 1) return none(`git merge-tree exited ${mt.code}: ${mt.stderr.trim().split("\n").slice(-2).join(" | ")}`, true);
  if (!TREE_RE.test(mt.tree)) return none("git merge-tree wrote no tree", true);
  const changed = await mainChanges(sh, c, o.head, o.main);
  if (changed === null) return none("the head and main have no merge base", true);
  // CI ignores backlog/ and docs/specs/, so a merge for them would only add noise.
  if (mt.code === 0 && changed.every(p => docPaths.some(d => p.startsWith(d)))) return none("up to date");
  const made = await o.own(o.head);
  if (made === "error") return none(`GitHub refused the commit ${o.head.slice(0, 12)}`, true);
  if (made === "no") return none(`the head ${o.head.slice(0, 12)} is not cue's; main is not merged`, true);
  const wf = await gitMerge(sh, c, ["diff-tree", "-r", "--name-only", "-z", "--no-renames", o.head, mt.tree, "--", ".github/workflows/"]);
  if (wf.code !== 0) return none(`git diff-tree exited ${wf.code}`, true);
  if (wf.stdout.split("\0").some(Boolean)) return { act: "ask", why: "a change under .github/workflows/", head: o.head };
  if (mt.code === 1) {
    // The PR's own file: the gate resolves it. Text conflicts in files that a run may change: a run resolves them.
    const plan = planConflicts(await mergeConflicts(sh, c, mt.stages), o.taskPath, { refuse: o.refuse });
    if (plan.act === "task") return { act: "merge", head: o.head, conflict: true };
    if (plan.act === "resolve") return { act: "resolve", head: o.head, conflicts: plan.paths };
    return { act: "ask", why: "a conflict", head: o.head };
  }
  const state = await o.ci(o.head);
  if (state === "green") return { act: "merge", head: o.head, conflict: false };
  return none(`CI is ${state} on ${o.head.slice(0, 12)}`);
}

/**
 * Merges main into the PR branch in a shared clone in a new folder under os.tmpdir(), removed
 * on every path. When only ownFile.path conflicts, it takes main's text of that file through
 * ownFile.edit. The commit is by cue@localhost, has the head and main as its parents, and is
 * titled "Merge <base> into <branch>". Then it calls push in the new clone with the clone and
 * the title, and returns what push returns with the title. It never pushes by itself. Throws
 * on any other conflict or error.
 */
export async function mergeMain<P>(o: {
  sh: Sh; clone: string; base: string; branch: string; head: string; main: string;
  ownFile?: { path: string; edit: (mainText: string) => string };
  push: (c: string, title: string) => Promise<P>;
}): Promise<P & { title: string }> {
  const { sh } = o;
  if (!SHA40_RE.test(o.head) || !SHA40_RE.test(o.main)) throw new Error("merge: a side is not a commit");
  const title = `Merge ${o.base} into ${o.branch}`;
  const dir = await mkdtemp(join(tmpdir(), "cue-merge-"));
  const c = join(dir, "c");
  try {
    await sh`git clone --quiet --shared --no-checkout ${o.clone} ${c}`;
    const co = await gitMerge(sh, c, ["checkout", "--quiet", "--detach", o.head]);
    if (co.code !== 0) throw new Error(`git checkout exited ${co.code}: ${co.stderr.trim()}`);
    const m = await gitMerge(sh, c, [...CUE_IDENTITY, "merge", "--no-ff", "--no-edit", "--no-verify", "-m", title, o.main]);
    if (m.code === 1) {
      const un = await gitMerge(sh, c, ["diff", "--name-only", "--diff-filter=U", "-z"]);
      const paths = un.stdout.split("\0").filter(Boolean);
      const own = o.ownFile;
      if (!own || paths.length !== 1 || paths[0] !== own.path) throw new Error(`the merge conflicts in ${paths.length} files`);
      const theirs = await gitMerge(sh, c, ["show", `${o.main}:${own.path}`]);
      if (theirs.code !== 0) throw new Error(`the task file ${own.path} is not on ${o.base}`);
      await writeFile(join(c, own.path), own.edit(theirs.stdout));
      const add = await gitMerge(sh, c, ["add", "--", own.path]);
      if (add.code !== 0) throw new Error(`git add exited ${add.code}`);
      const done = await gitMerge(sh, c, [...CUE_IDENTITY, "commit", "--quiet", "--no-verify", "-m", title]);
      if (done.code !== 0) throw new Error(`git commit exited ${done.code}: ${done.stderr.trim()}`);
    } else if (m.code !== 0) {
      throw new Error(`git merge exited ${m.code}: ${m.stderr.trim().split("\n").slice(-2).join(" | ")}`);
    }
    // The commit names both parents by SHA: the head that the check read and the main that it read.
    const rl = await gitMerge(sh, c, ["rev-list", "--parents", "-n", "1", "HEAD"]);
    const [, ...parents] = rl.stdout.trim().split(" ");
    if (parents.length !== 2 || parents[0] !== o.head || parents[1] !== o.main) throw new Error("the merge commit has other parents than the head and main");
    const p = await o.push(c, title);
    return { ...p, title };
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

// ------------------------------------------------------------------ a fake GitHub for tests

type Routes = Parameters<typeof fake.fetch>[0];
/** The state of fakeGithub. */
export type GithubFake = {
  api: string; number: number; url: string;
  pr: Record<string, any>; comments: Record<string, any>[];
  opened: any[]; posted: string[]; patched: string[]; closes: number;
  /** The bodies of the comment edits (PATCH of /issues/comments/<id>). */
  edited: string[];
  /** The bodies of the POST calls to /graphql. */
  graphql: any[];
  exists: boolean; listHeadRepo: string;
  /** Set it to make the GraphQL answer hold errors. */
  readyFails: boolean;
  f: typeof fetch & { calls: FetchCall[] };
};

/**
 * A fake GitHub for the tests of a gate: one PR of a branch and its comments. It answers
 * POST /pulls, the list of open PRs, GET and PATCH of the PR, the issue comments, the edit
 * of a comment, and POST /graphql (it marks the PR ready). An unknown request fails the
 * test. Change the fields of the result to change the answers: `pr` (the PR), `comments`,
 * `exists` (a PR is open already: POST /pulls answers 422), `listHeadRepo` (the head
 * repository in the list of open PRs), and `readyFails` (the GraphQL answer holds errors).
 * `opened`, `posted`, `patched`, `edited`, and `graphql` hold the bodies of the calls.
 * commentIds is the number of comment IDs that the edit route knows: 0 to commentIds - 1
 * (the default is 1200), because fake.fetch matches whole URLs. extra adds routes; it gets the fake.
 */
export function fakeGithub(o: { branch: string; repo?: string; number?: number; draft?: boolean; author?: string; commentIds?: number; extra?: (s: GithubFake) => Routes }): GithubFake {
  const repo = o.repo ?? "acme/cue";
  const api = `https://api.github.com/repos/${repo}`;
  const author = o.author ?? "cue-app[bot]";
  const number = o.number ?? 9;
  const url = `https://github.com/${repo}/pull/${number}`;
  const s: GithubFake = {
    api,
    number,
    url,
    pr: {
      number, title: "PR", html_url: url, state: "open", draft: o.draft ?? true, node_id: "PR_kwDOABC123",
      user: { login: author, type: "Bot" },
      head: { ref: o.branch, sha: "a".repeat(40), repo: { full_name: repo } }, base: { ref: "main" },
    },
    comments: [],
    opened: [],
    posted: [],
    patched: [],
    edited: [],
    graphql: [],
    closes: 0,
    exists: false,
    listHeadRepo: repo,
    readyFails: false,
    f: undefined as unknown as GithubFake["f"],
  };
  const reply = (v: unknown, code = 200) => new Response(JSON.stringify(v), { status: code });
  s.f = fake.fetch({
    [`POST ${api}/pulls`]: (q: FetchCall) => {
      s.opened.push(q.body);
      return s.exists ? reply({}, 422) : reply({ html_url: url, number }, 201);
    },
    [`${api}/pulls?state=open&head=${encodeURIComponent(`${repo.split("/")[0]}:${o.branch}`)}`]: () => [{ html_url: url, number, head: { repo: { full_name: s.listHeadRepo } } }],
    [`${api}/pulls/${number}`]: () => s.pr,
    [`PATCH ${api}/pulls/${number}`]: (q: FetchCall) => {
      if (q.body.state === "closed") {
        s.closes++;
        s.pr.state = "closed";
      } else s.patched.push(q.body.body);
      return s.pr;
    },
    [`${api}/issues/${number}/comments?per_page=100`]: () => s.comments,
    [`POST ${api}/issues/${number}/comments`]: (q: FetchCall) => {
      s.posted.push(q.body.body);
      const at = new Date(Date.parse("2026-11-01T00:00:00Z") + s.comments.length * 60000).toISOString();
      const c = { id: 500 + s.comments.length, body: q.body.body, user: { login: author, type: "Bot" }, created_at: at, updated_at: at };
      s.comments.push(c);
      return reply(c, 201);
    },
    "POST https://api.github.com/graphql": (q: FetchCall) => {
      s.graphql.push(q.body);
      if (s.readyFails) return reply({ errors: [{ message: "Resource not accessible by integration" }] });
      s.pr.draft = false;
      return reply({ data: { markPullRequestReadyForReview: { pullRequest: { number, isDraft: false } } } });
    },
    // PATCH of a comment, for the IDs 0 to commentIds - 1 (fake.fetch matches whole URLs).
    ...Object.fromEntries(Array.from({ length: o.commentIds ?? 1200 }, (_, id) => [`PATCH ${api}/issues/comments/${id}`, (q: FetchCall) => {
      const c = s.comments.find(x => x.id === id);
      if (!c) return reply({}, 404);
      c.body = q.body.body;
      s.edited.push(q.body.body);
      return reply(c);
    }])),
    ...(o.extra ? o.extra(s) : {}),
  });
  return s;
}
