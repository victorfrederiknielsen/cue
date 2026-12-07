// Tests for listen.gate.ts. Run: node --test listen.test.ts
// gh and claude -p are fakes. git is real, against a local origin with refs/pull/<n>/head.
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { run, fake, type DataOf } from "./.cue/gate.ts";
import g from "./listen.gate.ts";

type Data = DataOf<typeof g>;

const ME_SLACK = "UME", ME_GH = "me", OTHER = "UOTHER";
const NOW = 1_800_000_000;
const MONO = "https://github.com/acme/mono/pull/7";
const API = "repos/acme/mono/pulls/7";

const git = (cwd: string, ...args: string[]) => execFileSync("git", args, { cwd, encoding: "utf8" }).trim();

let tmp: string, clones: string, head: string;
beforeEach(() => {
  tmp = mkdtempSync(join(tmpdir(), "listen-"));
  const origin = join(tmp, "origin");
  mkdirSync(origin);
  git(origin, "init", "-q", "-b", "main");
  git(origin, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "base");
  git(origin, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "pr");
  head = git(origin, "rev-parse", "HEAD");
  git(origin, "update-ref", "refs/pull/7/head", head);
  git(origin, "reset", "-q", "--hard", "HEAD~1");
  clones = join(tmp, "clones");
  mkdirSync(clones);
  git(tmp, "clone", "-q", origin, join(clones, "mono"));
});

type Msg = { ts: string; user: string; text: string; reactions: string[] };
const msg = (ts: string, user: string, text: string, reactions: string[] = []): Msg => ({ ts, user, text, reactions });
const review = (id: number, commit: string, at = "2026-11-01T10:00:00Z") =>
  ({ id, user: { login: ME_GH }, submitted_at: at, commit_id: commit, html_url: `${MONO}#pullrequestreview-${id}` });
const comment = (id: number, login: string, reply_to: number | null = null, at = "2026-11-01T10:00:00Z") =>
  ({ id, user: { login }, in_reply_to_id: reply_to, created_at: at, path: "a.go", line: 3, body: "text", html_url: `${MONO}#discussion_r${id}` });

type PR = { state?: string; reviews?: object[]; requested?: string[]; comments?: object[] };

/** A fake sh: claude -p answers from messages and reactions, gh from one PR, git is real. */
function world({ messages = [] as Msg[], reactions = {} as Record<string, object[]>, pr = {} as PR } = {}) {
  const slackCalls: { since: string; pending: string[] }[] = [];
  const sh = fake.sh({
    "claude -p": argv => {
      const prompt = argv[2];
      const pending = [...prompt.matchAll(/message_ts (\S+)/g)].map(m => m[1]);
      slackCalls.push({ since: /oldest (\S+),/.exec(prompt)![1], pending });
      const data = { messages, reactions: Object.fromEntries(pending.map(ts => [ts, reactions[ts] ?? []])) };
      return { result: JSON.stringify(data), total_cost_usd: 0.01 };
    },
    [`gh pr view ${MONO}`]: { state: pr.state ?? "OPEN", headRefOid: head, title: "Fix it", author: { login: "ann" },
                              baseRefName: "main", headRefName: "fix", url: MONO, commits: [], body: "", files: [] },
    [`gh api --paginate --slurp ${API}/reviews`]: [pr.reviews ?? []],
    [`gh api --paginate --slurp ${API}/comments`]: [pr.comments ?? []],
    [`gh api ${API}/requested_reviewers`]: { users: (pr.requested ?? []).map(login => ({ login })) },
    [`gh pr diff ${MONO}`]: "diff --git a/x b/x\n",
    [`gh pr checks ${MONO}`]: "",
    [`git -C ${join(clones, "mono")} remote get-url origin`]: "git@github.com:acme/mono.git\n",
  }, { real: ["git"] });
  return { sh, slackCalls };
}

const vars = () => ({ channel: "C1", slack_user: ME_SLACK, github_user: ME_GH, repos: ["acme/mono"], clones });
const cur = (c: object = {}) => ({ since: "1800000000.0", pending: {}, watch: [], ...c });
const tools = (sh: any, now = NOW) => ({ sh, now: new Date(now * 1000), log: () => {} });
const check = (w: ReturnType<typeof world>, req: { cursor?: unknown; open?: any[] }, v: any = vars()) =>
  run(g, "check", { vars: v, ...req }, tools(w.sh));

/** Runs prepare as cue does: a fresh item folder per generation. */
async function prepare(w: ReturnType<typeof world>, item: { id: string; data: Data }, dir = join(tmp, "items", "u1-1")) {
  mkdirSync(dir, { recursive: true });
  const out = await run(g, "prepare", { vars: vars(), item: { uid: "u1", gen: 1, ...item }, dir }, tools(w.sh));
  // cue checks the t.file() fields when prepare commits; the kit does not, so the test does.
  for (const [k, s] of Object.entries(g.types.prepared!.json.properties!))
    if (s.format === "file" && (out.prepared as any)[k] !== undefined)
      assert.ok(statSync(join(dir, (out.prepared as any)[k])).isFile(), `prepared.${k}`);
  return { prepared: out.prepared, dir };
}

test("a new PR with :pr-open: becomes a review item, and prepare checks it out", async () => {
  const w = world({ messages: [msg("1800000001.000100", OTHER, `please look <${MONO}/files>`, ["pr-open"])] });
  const out = await check(w, { cursor: cur({ since: "1800000000.000000" }) });
  assert.deepEqual(out.items.map(i => i.id), ["review:acme/mono#7"]);
  const item = out.items[0];
  assert.equal(item.key, "pr:acme/mono#7");
  assert.equal(item.data.kind, "review");
  if (item.data.kind === "review") assert.equal(item.data.slack_ts, "1800000001.000100");
  assert.equal(item.data.head_sha, head);
  assert.equal(out.cursor?.since, "1800000001.000100");
  assert.deepEqual(out.cursor?.watch, [MONO]);

  const { prepared, dir } = await prepare(w, item);
  assert.equal(git(prepared.worktree, "rev-parse", "HEAD"), head);
  assert.deepEqual([prepared.pr, prepared.diff, prepared.checks, prepared.merge, prepared.prior_comments],
                   ["pr.json", "diff.patch", "checks.txt", "merge.txt", undefined]);
  assert.equal(readFileSync(join(dir, prepared.merge), "utf8"), "merges clean\n");
});

test("own posts, other repos, unready PRs, and posts without a link make no item", async () => {
  const w = world({ messages: [
    msg("1800000001.1", ME_SLACK, MONO, ["pr-open"]),
    msg("1800000002.1", OTHER, "https://github.com/other/x/pull/1", ["pr-open"]),
    msg("1800000003.1", OTHER, MONO),
    msg("1800000004.1", OTHER, "no link here", ["pr-open"]),
  ] });
  const out = await check(w, { cursor: cur() });
  assert.deepEqual(out.items, []);
  assert.deepEqual(out.cursor?.pending, { "1800000003.1": MONO });
  assert.equal(out.cursor?.since, "1800000004.1");
  assert.match(out.summary, /other\/x is not in repos/);
});

test("a pending PR that gets :pr-open: later becomes an item", async () => {
  const w = world({ reactions: { "1800000003.1": [{ name: "pr-open", users: [OTHER] }] } });
  const out = await check(w, { cursor: cur({ since: "1800000005.0", pending: { "1800000003.1": MONO } }) });
  assert.deepEqual(out.items.map(i => i.id), ["review:acme/mono#7"]);
  assert.deepEqual(out.cursor?.pending, {});
  assert.deepEqual(w.slackCalls[0].pending, ["1800000003.1"]);
});

test("a pending PR that you reacted to is dropped", async () => {
  const w = world({ reactions: { "1800000003.1": [{ name: "eyes", users: [ME_SLACK] }] } });
  const out = await check(w, { cursor: cur({ since: "1800000005.0", pending: { "1800000003.1": MONO } }) });
  assert.deepEqual(out.items, []);
  assert.deepEqual(out.cursor?.pending, {});
});

test("old pending posts expire", async () => {
  const out = await check(world(), { cursor: cur({ since: "1800000005.0", pending: { "1790000000.1": MONO } }) });
  assert.deepEqual(out.cursor?.pending, {});
});

test("a closed PR is skipped", async () => {
  const w = world({ messages: [msg("1800000001.1", OTHER, MONO, ["pr-open"])], pr: { state: "MERGED" } });
  const out = await check(w, { cursor: cur() });
  assert.deepEqual(out.items, []);
  assert.match(out.summary, /merged/);
});

test("a missing clone fails prepare", async () => {
  const w = world({ messages: [msg("1800000001.1", OTHER, MONO, ["pr-open"])] });
  const out = await check(w, { cursor: cur() });
  mkdirSync(join(tmp, "empty"));
  const dir = join(tmp, "items", "u1-1");
  mkdirSync(dir, { recursive: true });
  await assert.rejects(
    run(g, "prepare", { vars: { ...vars(), clones: join(tmp, "empty") }, item: out.items[0], dir }, tools(w.sh)),
    /no clone of acme\/mono/);
});

const watching = () => cur({ since: "1800000005.0", watch: [MONO] });

test("a re-request makes a rereview item, and prepare writes the prior comments", async () => {
  const w = world({ pr: { reviews: [review(41, "old")], requested: [ME_GH], comments: [comment(1, ME_GH), comment(2, "ann", 1)] } });
  const out = await check(w, { cursor: watching() });
  assert.deepEqual(out.items.map(i => i.id), ["rereview:acme/mono#7:41"]);
  const d = out.items[0].data;
  assert.ok(d.kind === "rereview");
  assert.deepEqual([d.reason, d.prior_commit], ["re-requested", "old"]);
  const { dir, prepared } = await prepare(w, out.items[0]);
  const prior = JSON.parse(readFileSync(join(dir, prepared.prior_comments!), "utf8"));
  assert.deepEqual(prior.map((c: any) => c.id), [1, 2]);
});

test("a reply with new commits makes a rereview item", async () => {
  const w = world({ pr: { reviews: [review(41, "old")], comments: [comment(1, ME_GH), comment(2, "ann", 1, "2026-11-02T00:00:00Z")] } });
  const out = await check(w, { cursor: watching() });
  const d = out.items[0].data;
  assert.equal(d.kind === "rereview" && d.reason, "reply and new commits");
});

test("no rereview without a trigger", async t => {
  const later = "2026-11-02T00:00:00Z";
  const cases: Record<string, () => PR> = {
    "reply on the same commit": () => ({ reviews: [review(41, head)], comments: [comment(1, ME_GH), comment(2, "ann", 1, later)] }),
    "reply before the last review": () => ({ reviews: [review(41, "old", "2026-11-03T00:00:00Z")], comments: [comment(1, ME_GH), comment(2, "ann", 1, later)] }),
    "bot reply": () => ({ reviews: [review(41, "old")], comments: [comment(1, ME_GH), comment(2, "renovate[bot]", 1, later)] }),
    "requested but never reviewed": () => ({ requested: [ME_GH] }),
  };
  for (const [name, pr] of Object.entries(cases))
    await t.test(name, async () => {
      const out = await check(world({ pr: pr() }), { cursor: watching() });
      assert.deepEqual(out.items, []);
    });
});

const reviewData: Data = { kind: "review", url: MONO, repo: "acme/mono", number: 7, head_sha: "x",
                           author: "ann", slack_channel: "C1", slack_ts: "1.1", slack_link: "l" };

test("a closed PR leaves watch, and its open items are gone", async () => {
  const open = [{ id: "review:acme/mono#7", status: "started" as const, data: reviewData }];
  const out = await check(world({ pr: { state: "CLOSED" } }), { cursor: watching(), open });
  assert.deepEqual(out.gone, ["review:acme/mono#7"]);
  assert.deepEqual(out.cursor?.watch, []);
});

test("a stale item from the Python gate is gone when its PR closes", async () => {
  // The Python gate wrote data with clone, dir, and worktree in it, and no types hash.
  const old = { kind: "review", url: MONO, repo: "acme/mono", number: 7, clone: "/c", dir: "/d", worktree: "/d/wt" };
  const open = [{ id: "review:acme/mono#7", data: old as any, types: "v1" }];
  const shut = await check(world({ pr: { state: "CLOSED" } }), { cursor: cur(), open });
  assert.deepEqual(shut.gone, ["review:acme/mono#7"]);
  const live = await check(world(), { cursor: cur(), open });
  assert.deepEqual(live.gone, []);
});

test("prepare runs again after a crash, and ended removes the worktree", async () => {
  const w = world({ pr: { reviews: [review(41, "old")], requested: [ME_GH] } });
  const item = (await check(w, { cursor: watching() })).items[0];
  const first = await prepare(w, item);
  const again = await prepare(w, item);
  assert.deepEqual(again.prepared, first.prepared);
  assert.equal(git(first.prepared.worktree, "rev-parse", "HEAD"), head);

  await run(g, "ended", { vars: vars(), reason: "done", item: { ...item, prepared: first.prepared }, dir: first.dir }, tools(w.sh));
  assert.equal(existsSync(first.prepared.worktree), false);
  assert.doesNotMatch(git(join(clones, "mono"), "worktree", "list"), /items\/u1-1\/wt/);
});

test("ended after a stuck prepare finds the clone without prepared", async () => {
  const w = world({ pr: { reviews: [review(41, "old")], requested: [ME_GH] } });
  const item = (await check(w, { cursor: watching() })).items[0];
  const { dir } = await prepare(w, item);
  await run(g, "ended", { vars: vars(), reason: "stuck", item: { ...item, prepared: null }, dir }, tools(w.sh));
  assert.equal(existsSync(join(dir, "wt")), false);
});

test("ended removes the worktree of a stale item, and skips a protocol 1 item", async () => {
  const w = world({ pr: { reviews: [review(41, "old")], requested: [ME_GH] } });
  const item = (await check(w, { cursor: watching() })).items[0];
  const { dir, prepared } = await prepare(w, item);
  const old = { clone: prepared.clone, worktree: prepared.worktree };   // round 2 had only these
  await run(g, "ended", { vars: vars(), reason: "gone", item: { ...item, types: "0000", prepared: old as any }, dir }, tools(w.sh));
  assert.equal(existsSync(join(dir, "wt")), false);
  const v1 = { id: "review:acme/mono#7", data: { kind: "review", url: MONO, worktree: "/d/wt" } as any, types: "" };
  await run(g, "ended", { vars: vars(), reason: "gone", item: v1, dir: join(tmp, "v1") }, tools(w.sh));
});

test("the Python gate's cursor passes as is", async () => {
  const w = world();
  const out = await check(w, { cursor: { since: "1800000005.0", pending: { "1800000003.1": MONO }, watch: [] } });
  assert.deepEqual(out.cursor?.pending, { "1800000003.1": MONO });
  assert.deepEqual(w.slackCalls[0].pending, ["1800000003.1"]);
});

test("an early Python cursor without pending and watch is migrated", async () => {
  const w = world();
  const out = await check(w, { cursor: { since: "1800000005.0" } });
  assert.deepEqual(out.cursor, { since: "1800000005.0", pending: {}, watch: [] });
});

test("a cursor that migrate cannot read fails with a path", async () => {
  await assert.rejects(check(world(), { cursor: { since: "1", pending: { a: 1 } } }), /migrate: result\.pending\["a"\]: expected a string, got 1/);
});

test("the first check reads the seed file", async () => {
  const seed = join(tmp, "C1.json");
  writeFileSync(seed, JSON.stringify({ since: "1800000009.5", pending: { "1800000008.1": MONO }, reviewed: { [MONO]: { commit: "x" } } }));
  const w = world();
  const out = await check(w, { cursor: null }, { ...vars(), seed });
  assert.equal(w.slackCalls[0].since, "1800000009.5");
  assert.deepEqual(out.cursor?.watch, [MONO]);
});

test("without a seed the first check starts now", async () => {
  const out = await check(world(), { cursor: null });
  assert.equal(Number(out.cursor?.since), NOW);
  assert.equal(out.summary, "quiet");
});

test("repos as a comma list fails with a path", async () => {
  await assert.rejects(check(world(), { cursor: null }, { ...vars(), repos: "acme/mono,acme/web" }),
    /vars.repos: expected an array, got "acme\/mono,acme\/web"/);
});
