// A cue gate that finds PRs to review in a Slack channel. Port of contrib/dev-listen/listen-gate.
//
// It reports one item per PR:
//   review:<owner>/<repo>#<n>             a teammate posted the PR and it has :pr-open:
//   rereview:<owner>/<repo>#<n>:<review>  the author re-requested your review, or replied
//                                         to one of your comments and pushed new commits
//
// prepare fetches the PR head into a detached worktree in the item folder and writes the
// PR data next to it, so the run needs no git network access. ended removes the worktree
// from the clone; cue removes the folder.
import { readdir, readFile, writeFile, stat } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import { gate, t, type Infer, type NewItem, type Sh } from "./.cue/gate.ts";

const PR_RE = /https?:\/\/github\.com\/([\w.-]+\/[\w.-]+)\/pull\/(\d+)/g;
const BOTS = /\[bot\]$|^dependabot|^renovate|^github-actions/;
const READY = "pr-open";
const PENDING_MAX_AGE = 7 * 24 * 3600;
const SLACK_TOOLS = ["mcp__claude_ai_Slack__slack_read_channel", "mcp__claude_ai_Slack__slack_get_reactions"];

// ------------------------------------------------------------------ helpers

const home = (p: string) => (p.startsWith("~/") ? join(homedir(), p.slice(2)) : p);
const prUrl = (repo: string, n: number) => `https://github.com/${repo}/pull/${n}`;
const short = (repo: string, n: number) => `${repo.split("/")[1]}#${n}`;
function parsePr(text: string): { repo: string; n: number } | null {
  const m = new RegExp(PR_RE.source).exec(text);
  return m ? { repo: m[1], n: Number(m[2]) } : null;
}
const exists = (p: string) => stat(p).then(() => true, () => false);

async function ghList<T>(sh: Sh, path: string): Promise<T[]> {
  return (await sh`gh api --paginate --slurp ${path}`).json<T[][]>().flat();
}

type Review = { id: number; user: { login: string }; submitted_at?: string; commit_id?: string; html_url?: string };
type Comment = { id: number; user: { login: string }; in_reply_to_id?: number | null; created_at: string;
                 path?: string; line?: number; body?: string; html_url?: string };
type PrInfo = { state: string; headRefOid: string; title?: string; author?: { login: string } | null };

// ------------------------------------------------------------------ Slack

type Msg = { ts: string; user?: string; text?: string; reactions?: string[] };
type Slack = { messages: Msg[]; reactions: Record<string, { name: string; users?: string[] }[]>; cost: number };

/** Reads Slack through the claude.ai connector with a small `claude -p` run. */
async function readSlack(sh: Sh, channel: string, since: string, pending: string[]): Promise<Slack> {
  const calls = [`slack_read_channel with channel_id ${channel}, oldest ${since}, limit 100, response_format detailed`,
                 ...pending.map(ts => `slack_get_reactions with channel_id ${channel}, message_ts ${ts}`)];
  const prompt =
    "Make these Slack tool calls, all in one turn:\n- " + calls.join("\n- ") + "\n" +
    "Then reply with one JSON object and nothing else, in this shape:\n" +
    '{"messages": [{"ts": "<Message TS>", "user": "<user ID>", "text": "<message text>", ' +
    '"reactions": ["<emoji name>"]}], ' +
    '"reactions": {"<message_ts>": [{"name": "<emoji>", "users": ["<user ID>"]}]}}\n' +
    "messages lists every message from slack_read_channel. Copy every URL in a message " +
    "text exactly. reactions has one key per slack_get_reactions call.";
  const out = await sh.try`claude -p ${prompt} --model haiku --allowedTools ${SLACK_TOOLS.join(",")} --permission-mode dontAsk --no-session-persistence --output-format json`;
  const start = out.stdout.indexOf("{");
  if (start < 0) throw new Error(`claude -p printed no JSON: ${out.stderr.trim().slice(0, 300)}`);
  const res = JSON.parse(out.stdout.slice(start));
  if (res.is_error) throw new Error(`claude -p failed: ${String(res.result).slice(0, 300)}`);
  const text: string = res.result ?? "";
  const data = JSON.parse(text.slice(text.indexOf("{"), text.lastIndexOf("}") + 1));
  return { messages: data.messages ?? [], reactions: data.reactions ?? {}, cost: res.total_cost_usd ?? 0 };
}

// ------------------------------------------------------------------ worktrees

async function cloneFor(sh: Sh, clones: string, repo: string): Promise<string | null> {
  const root = home(clones);
  const names = await readdir(root).catch(() => [] as string[]);
  for (const name of names.sort()) {
    const d = join(root, name);
    if (!(await exists(join(d, ".git")))) continue;
    const url = (await sh.try`git -C ${d} remote get-url origin`).stdout.trim();
    const m = /github\.com[:/]([\w.-]+\/[\w.-]+?)(?:\.git)?\/?$/.exec(url);
    if (m && m[1].toLowerCase() === repo.toLowerCase()) return d;
  }
  return null;
}

async function removeWorktree(sh: Sh, clone: string, wt: string) {
  if (await exists(wt)) await sh.try`git -C ${clone} worktree remove --force ${wt}`;
  await sh.try`git -C ${clone} worktree prune`;
}

// ------------------------------------------------------------------ gate

// The item data, hoisted so that check can name its type (NewItem<Data>).
const Data = t.object({
  kind: t.enum("review", "rereview").doc("review: a new PR; rereview: a follow-up"),
  url: t.string().doc("the PR URL"),
  repo: t.string().doc("owner/name"),
  number: t.integer().doc("the PR number"),
  head_sha: t.string().doc("the head commit that you review"),
  author: t.string().optional().doc("the PR author's GitHub login (review)"),
  slack_channel: t.string().optional().doc("the channel of the Slack post (review)"),
  slack_ts: t.string().optional().doc("the ts of the Slack post (review)"),
  slack_link: t.string().optional().doc("a link to the Slack post (review)"),
  reason: t.enum("re-requested", "reply and new commits").optional().doc("why a rereview started (rereview)"),
  prior_commit: t.string().optional().doc("the commit of your earlier review (rereview)"),
  prior_review_url: t.string().optional().doc("the URL of your earlier review (rereview)"),
});
type Data = Infer<typeof Data>;

export default gate({
  vars: t.object({
    channel: t.string().doc("the Slack channel ID to watch"),
    slack_user: t.string().doc("your Slack user ID"),
    github_user: t.string().doc("your GitHub login"),
    repos: t.array(t.string()).doc("owner/name of each repo to review"),
    clones: t.string().doc("the folder with one git clone per repo"),
    seed: t.string().optional().doc("a /dev:listen state file, read once while the cursor is null"),
  }),
  cursor: t.object({
    since: t.string().doc("the ts of the newest Slack message read"),
    pending: t.array(t.object({ ts: t.string(), url: t.string() })).doc("PR posts that wait for :pr-open:"),
    watch: t.array(t.string()).doc("PR URLs to watch for a re-review"),
  }),
  data: Data,
  prepared: t.object({
    clone: t.string().doc("the clone that holds the worktree"),
    worktree: t.string().doc("a detached worktree at head_sha; read the code only here"),
  }),

  async check({ vars, cursor, open, sh, now }) {
    const nowS = now.getTime() / 1000;
    const repos = new Set(vars.repos.map(r => r.toLowerCase()));
    const items: NewItem<Data>[] = [];
    const gone: string[] = [];
    const notes: string[] = [];

    // The first check starts from a /dev:listen state file, or from now.
    let since: string, watch: string[];
    let pending: Map<string, string>;
    if (cursor === null) {
      const seed = vars.seed && (await exists(home(vars.seed))) ? JSON.parse(await readFile(home(vars.seed), "utf8")) : null;
      since = seed?.since ?? nowS.toFixed(6);
      pending = new Map(Object.entries(seed?.pending ?? {}) as [string, string][]);
      watch = Object.keys(seed?.reviewed ?? {});
    } else {
      since = cursor.since;
      pending = new Map(cursor.pending.map(p => [p.ts, p.url]));
      watch = [...cursor.watch];
    }

    // ---- Slack: new PR posts
    const slack = await readSlack(sh, vars.channel, since, [...pending.keys()]);
    let newest = since;
    const ready: [string, { repo: string; n: number }][] = [];
    for (const m of slack.messages) {
      if (Number(m.ts) <= Number(since)) continue;
      if (Number(m.ts) > Number(newest)) newest = m.ts;
      const pr = parsePr(m.text ?? "");
      if (!pr || m.user === vars.slack_user) continue;
      if (m.reactions?.includes(READY)) ready.push([m.ts, pr]);
      else pending.set(m.ts, prUrl(pr.repo, pr.n));
    }
    for (const [ts, rs] of Object.entries(slack.reactions)) {
      const url = pending.get(ts);
      if (url === undefined) continue;
      const pr = parsePr(url)!;
      if (rs.some(r => r.users?.includes(vars.slack_user))) { pending.delete(ts); notes.push(`you handled ${short(pr.repo, pr.n)}`); }
      else if (rs.some(r => r.name === READY)) { pending.delete(ts); ready.push([ts, pr]); }
    }
    for (const ts of pending.keys()) if (nowS - Number(ts) > PENDING_MAX_AGE) pending.delete(ts);
    since = newest;

    for (const [ts, { repo, n }] of ready) {
      if (!repos.has(repo.toLowerCase())) { notes.push(`skipped ${short(repo, n)}: ${repo} is not in repos`); continue; }
      const info = (await sh`gh pr view ${prUrl(repo, n)} --json state,headRefOid,title,author`).json<PrInfo>();
      if (info.state !== "OPEN") { notes.push(`skipped ${short(repo, n)}: ${info.state.toLowerCase()}`); continue; }
      items.push({
        id: `review:${repo}#${n}`, key: `pr:${repo}#${n}`, title: `Review ${short(repo, n)}: ${info.title ?? ""}`,
        data: { kind: "review", url: prUrl(repo, n), repo, number: n, head_sha: info.headRefOid,
                author: info.author?.login ?? "", slack_channel: vars.channel, slack_ts: ts,
                slack_link: `https://slack.com/archives/${vars.channel}/p${ts.replace(".", "")}` },
      });
      if (!watch.includes(prUrl(repo, n))) watch.push(prUrl(repo, n));
    }

    // ---- GitHub: re-review triggers, and the open items of closed PRs
    const me = vars.github_user;
    const openByUrl = new Map<string, string[]>();
    for (const o of open) openByUrl.set(o.data.url, [...(openByUrl.get(o.data.url) ?? []), o.id]);
    for (const url of new Set([...watch, ...openByUrl.keys()])) {
      const { repo, n } = parsePr(url)!;
      const info = (await sh`gh pr view ${url} --json state,headRefOid,title`).json<PrInfo>();
      if (info.state !== "OPEN") {
        watch = watch.filter(w => w !== url);
        gone.push(...(openByUrl.get(url) ?? []));
        continue;
      }
      if (!watch.includes(url)) continue;
      const mine = (await ghList<Review>(sh, `repos/${repo}/pulls/${n}/reviews`)).filter(r => r.user.login === me && r.submitted_at);
      if (!mine.length) continue;
      const last = mine.reduce((a, b) => (b.submitted_at! > a.submitted_at! ? b : a));
      const requested = ((await sh`gh api repos/${repo}/pulls/${n}/requested_reviewers`).json<{ users?: { login: string }[] }>().users ?? []).map(u => u.login);
      const comments = await ghList<Comment>(sh, `repos/${repo}/pulls/${n}/comments`);
      const myIds = new Set(comments.filter(c => c.user.login === me).map(c => c.id));
      const replies = comments.filter(c => c.in_reply_to_id != null && myIds.has(c.in_reply_to_id) && c.user.login !== me
                                           && !BOTS.test(c.user.login) && c.created_at > last.submitted_at!);
      let reason: "re-requested" | "reply and new commits";
      if (requested.includes(me)) reason = "re-requested";
      else if (replies.length && info.headRefOid !== last.commit_id) reason = "reply and new commits";
      else continue;
      items.push({
        id: `rereview:${repo}#${n}:${last.id}`, key: `pr:${repo}#${n}`,
        title: `Re-review ${short(repo, n)} (${reason}): ${info.title ?? ""}`,
        data: { kind: "rereview", reason, url, repo, number: n, head_sha: info.headRefOid,
                prior_commit: last.commit_id ?? "", prior_review_url: last.html_url ?? "" },
      });
    }

    const parts = items.map(i => i.title.split(":")[0]);
    if (gone.length) parts.push(`${gone.length} gone`);
    parts.push(...notes);
    if (pending.size) parts.push(`${pending.size} wait for :${READY}:`);
    return {
      items, gone, cost: slack.cost,
      cursor: { since, pending: [...pending].map(([ts, url]) => ({ ts, url })), watch },
      summary: (parts.join("; ") || "quiet").slice(0, 200),
    };
  },

  async prepare({ vars, item, dir, sh }) {
    const d = item.data;
    const clone = await cloneFor(sh, vars.clones, d.repo);
    if (!clone) throw new Error(`no clone of ${d.repo} in ${vars.clones}`);
    const wt = join(dir, "wt");
    await removeWorktree(sh, clone, wt);   // a retry after a crash starts again
    await sh`git -C ${clone} fetch --quiet origin pull/${d.number}/head`;
    await sh`git -C ${clone} worktree add --quiet --detach ${wt} ${d.head_sha}`;
    const pr = (await sh`gh pr view ${d.url} --json title,body,baseRefName,headRefName,url,commits,mergeable,mergeStateStatus,headRefOid,author,files`).json<{ baseRefName: string }>();
    await writeFile(join(dir, "pr.json"), JSON.stringify(pr, null, 2) + "\n");
    await writeFile(join(dir, "diff.patch"), (await sh`gh pr diff ${d.url}`).stdout);
    await writeFile(join(dir, "checks.txt"), (await sh.try`gh pr checks ${d.url}`).stdout);
    await sh`git -C ${clone} fetch --quiet origin ${pr.baseRefName}`;
    const merge = await sh.try`git -C ${wt} merge-tree --write-tree --name-only origin/${pr.baseRefName} ${d.head_sha}`;
    await writeFile(join(dir, "merge.txt"), merge.code === 0 ? "merges clean\n" : "conflicts:\n" + merge.stdout);
    if (d.kind === "rereview") {
      const comments = await ghList<Comment>(sh, `repos/${d.repo}/pulls/${d.number}/comments`);
      const myIds = new Set(comments.filter(c => c.user.login === vars.github_user).map(c => c.id));
      const prior = comments
        .filter(c => myIds.has(c.id) || (c.in_reply_to_id != null && myIds.has(c.in_reply_to_id)))
        .map(c => ({ id: c.id, in_reply_to_id: c.in_reply_to_id ?? null, path: c.path, line: c.line, body: c.body,
                     created_at: c.created_at, html_url: c.html_url, author: c.user.login }));
      await writeFile(join(dir, "prior-comments.json"), JSON.stringify(prior, null, 2) + "\n");
    }
    return { clone, worktree: wt };
  },

  async ended({ vars, item, dir, sh }) {
    const clone = item.prepared?.clone ?? (await cloneFor(sh, vars.clones, item.data.repo));
    if (clone) await removeWorktree(sh, clone, join(dir, "wt"));
  },
});
