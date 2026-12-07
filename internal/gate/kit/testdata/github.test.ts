// Tests of the git and GitHub base of the kit (../github.ts). Real git runs against a local
// origin (origin-fake.ts); the GitHub API is a fake.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fake, type Sh } from "./.cue/gate.ts";
import {
  BudgetError, CUE_EMAIL, CUE_IDENTITY, FETCH_TRIES, HELPER, ghCall, github, commitAndOpenPr, credentialHelper, fakeGithub, fetchBranch, openPr, readPage,
  closePr, commitFiles, editComment, foreignCommits, graphql, markReady, mergePr, openDraft, postComment, pushFinal, pushOver, readComments, remoteHead, setPrBody,
  gitMerge, mainChanges, mergeConflicts, mergeMain, mergeState, mergeSupported, mergeTree, ownCommit, parseStages, planConflicts, stateConflicts, workflowChanges,
  type Answer, type GhCtx,
} from "../github.ts";
import { BRANCH, TASK_PATH, draftRepos, git as mgit, mergeRepo, originFake, realSh, taskText, type MergeRepo } from "./origin-fake.ts";

const API = "https://api.github.com/repos/acme/cue";
const ENV = { CUE_DEV_TOKEN: "tok" };
const reply = (status: number, body: unknown = {}) => new Response(JSON.stringify(body), { status });

// ------------------------------------------------------------------ fetchBranch

/** A shell whose sh.try returns the given results in order, and records each command. */
function fetchSh(results: { code: number; stderr: string }[]) {
  const cmds: string[] = [];
  const run = async (parts: TemplateStringsArray, ...args: unknown[]) => {
    cmds.push(parts.reduce((s, p, i) => s + p + (i < args.length ? [args[i]].flat().join(" ") : ""), ""));
    const r = results.shift() ?? { code: 0, stderr: "" };
    return { ...r, stdout: "", json: () => null as any, lines: () => [] };
  };
  const sh = Object.assign(async () => { throw new Error("fetchBranch must use sh.try"); }, { try: run }) as unknown as Sh;
  return { sh, cmds };
}

test("fetchBranch fetches again when another fetch holds a lock, and throws other errors at once", async () => {
  const lock = { code: 1, stderr: "error: cannot lock ref 'refs/remotes/origin/main': is at 9dd5777 but expected ece07e2" };
  const waits: number[] = [];
  const wait = async (ms: number) => { waits.push(ms); };
  // A lock error, then success: two fetches and one wait.
  let f = fetchSh([lock, { code: 0, stderr: "" }]);
  await fetchBranch(f.sh, "/c", {}, "main", wait);
  assert.equal(f.cmds.length, 2);
  assert.match(f.cmds[0], /git -C \/c\s+fetch --quiet origin \+refs\/heads\/main:refs\/remotes\/origin\/main/);
  assert.equal(waits.length, 1);
  assert.ok(waits[0] >= 250 && waits[0] < 500);
  // The other lock messages of git are lock errors too.
  f = fetchSh([{ code: 128, stderr: "fatal: Unable to create '/c/.git/shallow.lock': File exists." }, { code: 0, stderr: "" }]);
  await fetchBranch(f.sh, "/c", {}, "main", wait);
  assert.equal(f.cmds.length, 2);
  // A lock that stays: FETCH_TRIES fetches, then the error.
  f = fetchSh(Array(FETCH_TRIES + 2).fill(lock));
  await assert.rejects(fetchBranch(f.sh, "/c", {}, "main", wait), /git fetch of main exited 1: error: cannot lock ref/);
  assert.equal(f.cmds.length, FETCH_TRIES);
  // Any other error: one fetch, no wait.
  waits.length = 0;
  f = fetchSh([{ code: 128, stderr: "fatal: Authentication failed" }]);
  await assert.rejects(fetchBranch(f.sh, "/c", {}, "main", wait), /Authentication failed/);
  assert.equal(f.cmds.length, 1);
  assert.equal(waits.length, 0);
});

test("fetchBranch: six fetches into one clone at the same time all succeed", async () => {
  const o = originFake();
  await Promise.all(Array.from({ length: 6 }, () => fetchBranch(o.sh, o.clone, {}, "main")));
  assert.equal(o.inClone("origin/main"), o.second);
});

// ------------------------------------------------------------------ the token and git

test("credentialHelper: the fetch command names the variable, and holds no token value", async () => {
  const token = "marker-" + "z".repeat(8);
  const sh = fake.sh({ git: "" });
  await fetchBranch(sh, "/c", { CUE_DEV_TOKEN: token }, "main");
  const argv = sh.calls[0];
  assert.ok(argv.includes("credential.helper="), argv.join(" "));
  const helper = argv.find(a => a.startsWith("credential.helper=!f()"));
  assert.ok(helper, argv.join(" "));
  assert.ok(helper.includes("$CUE_DEV_TOKEN"));
  assert.ok(!argv.some(a => a.includes(token)), "the token must not be in argv");
  // Without a token in the environment, git gets no helper.
  const bare = fake.sh({ git: "" });
  await fetchBranch(bare, "/c", {}, "main");
  assert.ok(!bare.calls[0].some(a => a.startsWith("credential.helper")));
});

test("credentialHelper takes any variable name that matches, and refuses the rest", () => {
  assert.deepEqual(credentialHelper(), HELPER);
  assert.deepEqual(credentialHelper("CUE_DEV_TOKEN"), HELPER);
  assert.ok(credentialHelper("GH_READ")[3].includes('"password=$GH_READ"'));
  const attacks = ["X; rm -rf ~", "X$(id)", "x y", "X\n", "", "A".repeat(65), "lower", "1X", "X-Y"];
  for (const name of attacks) assert.throws(() => credentialHelper(name), /not a variable name/, JSON.stringify(name));
  assert.doesNotThrow(() => credentialHelper("A".repeat(64)));
  // The helper answers only "get", and writes nothing.
  assert.match(HELPER[3], /^credential\.helper=!f\(\) \{ test "\$1" = get && echo username=x-access-token && echo "password=\$CUE_DEV_TOKEN"; \}; f$/);
});

// ------------------------------------------------------------------ github()

test("github() sends init.token when it is set, and CUE_DEV_TOKEN otherwise, and an error holds no token", async () => {
  const calls: { auth: string }[] = [];
  const f = fake.fetch({ [`${API}/pulls/1`]: (q: any) => { calls.push({ auth: q.headers.authorization }); return new Response("{}", { status: 200 }); } });
  const env = { CUE_DEV_TOKEN: "dev-" + "a".repeat(6) };
  await github(f, env, "acme/cue", "/pulls/1");
  await github(f, env, "acme/cue", "/pulls/1", { token: "rev-" + "b".repeat(6) });
  assert.deepEqual(calls.map(c => c.auth), [`Bearer ${env.CUE_DEV_TOKEN}`, "Bearer rev-bbbbbb"]);
  await assert.rejects(github(f, env, "not a repo", "/pulls/1", { token: "rev-" + "b".repeat(6) }), (e: Error) => !e.message.includes("rev-bbbbbb") && !e.message.includes(env.CUE_DEV_TOKEN));
});

test("github() sends redirect and x-github-api-version only when it is asked to", async () => {
  const seen: RequestInit[] = [];
  const f = (async (_url: string, init: RequestInit) => { seen.push(init); return new Response("{}", { status: 200 }); }) as unknown as typeof fetch;
  await github(f, ENV, "acme/cue", "/pulls/1");
  assert.equal("redirect" in seen[0], false);
  assert.equal((seen[0].headers as Record<string, string>)["x-github-api-version"], undefined);
  await github(f, ENV, "acme/cue", "/pulls/1", { redirect: "error", version: "2022-11-28" });
  assert.equal(seen[1].redirect, "error");
  assert.equal((seen[1].headers as Record<string, string>)["x-github-api-version"], "2022-11-28");
  assert.equal((seen[1].headers as Record<string, string>).authorization, "Bearer tok");
});

test("github() refuses a repo that is not owner/name before any call, and parses JSON or keeps the text", async () => {
  const f = fake.fetch({});
  for (const repo of ["acme", "acme/cue/x", "../x/y", "a b/c", "evil.com/x?"]) await assert.rejects(github(f, ENV, repo, "/pulls"), /is not owner\/name/, repo);
  assert.equal(f.calls.length, 0);
  const g = fake.fetch({ [`${API}/a`]: reply(200, { n: 1 }), [`${API}/b`]: new Response("plain text", { status: 500 }), [`${API}/c`]: new Response(null, { status: 204 }) });
  assert.deepEqual(await github(g, ENV, "acme/cue", "/a"), { status: 200, data: { n: 1 } });
  assert.deepEqual(await github(g, ENV, "acme/cue", "/b"), { status: 500, data: "plain text" });
  assert.deepEqual(await github(g, ENV, "acme/cue", "/c"), { status: 204, data: null });
});

// ------------------------------------------------------------------ ghCall and readPage

const ctx = (f: typeof fetch, budget?: number): GhCtx => ({ fetch: f, env: ENV, repo: "acme/cue", calls: 0, budget });

test("ghCall counts every call, and the call after budget calls throws BudgetError", async () => {
  const o = ctx(fake.fetch({ [`${API}/x`]: { ok: true } }), 2);
  assert.deepEqual(await ghCall(o, "/x"), { status: 200, data: { ok: true } });
  await ghCall(o, "/x");
  assert.equal(o.calls, 2);
  await assert.rejects(ghCall(o, "/x"), BudgetError);
  assert.equal(o.calls, 2, "a refused call is not counted");
  assert.equal((o.fetch as any).calls.length, 2, "a refused call reaches no fetch");
  // Without a budget, there is no limit, and calls still counts.
  const free = ctx(fake.fetch({ [`${API}/x`]: {} }));
  for (let i = 0; i < 5; i++) await ghCall(free, "/x");
  assert.equal(free.calls, 5);
});

test("readPage returns null for a full page, a status other than 200, and a body that is not an array", async () => {
  const page = (n: number) => Array.from({ length: n }, (_, i) => ({ id: i }));
  const f = fake.fetch({
    [`${API}/l99?per_page=100`]: page(99),
    [`${API}/l100?per_page=100`]: page(100),
    [`${API}/forbidden?per_page=100`]: reply(403, page(1)),
    [`${API}/obj?per_page=100`]: { items: page(1) },
    [`${API}/q?state=open&per_page=100`]: page(1),
    [`${API}/small?per_page=3`]: page(3),
  });
  const o = ctx(f);
  assert.equal((await readPage<{ id: number }>(o, "/l99"))?.length, 99);
  assert.equal(await readPage(o, "/l100"), null);
  assert.equal(await readPage(o, "/forbidden"), null);
  assert.equal(await readPage(o, "/obj"), null);
  // A path that has a query gets &per_page. size changes the page length.
  assert.equal((await readPage(o, "/q?state=open"))?.length, 1);
  assert.equal(await readPage(o, "/small", 3), null);
  assert.equal(o.calls, 6);
});

// ------------------------------------------------------------------ openPr

test("openPr returns the URL and the number, for a new PR and for an open one", async () => {
  const pr = { title: "t", head: "cue/x", base: "main", body: "b" };
  const f = fake.fetch({ [`POST ${API}/pulls`]: reply(201, { html_url: "https://github.com/acme/cue/pull/9", number: 9 }) });
  assert.deepEqual(await openPr(f, ENV, "acme/cue", pr), { url: "https://github.com/acme/cue/pull/9", number: 9, created: true });
  const g = fake.fetch({
    [`POST ${API}/pulls`]: reply(422),
    [`${API}/pulls?state=open&head=acme%3Acue%2Fx`]: [{ html_url: "https://github.com/acme/cue/pull/8", number: 8 }],
  });
  assert.deepEqual(await openPr(g, ENV, "acme/cue", pr), { url: "https://github.com/acme/cue/pull/8", number: 8, created: false });
});

test("openPr with draft sends draft, and takes an open PR only from the repository", async () => {
  const s = fakeGithub({ branch: "cue/x" });
  const link = "https://github.com/acme/cue/pull/9";
  const o = { title: "t", head: "cue/x", base: "main", body: "b", draft: true };
  assert.deepEqual(await openPr(s.f, ENV, "acme/cue", o), { url: link, number: 9, created: true });
  assert.equal(s.opened[0].draft, true);
  // A PR is open already: it counts when its head is in the repository.
  s.exists = true;
  assert.deepEqual(await openPr(s.f, ENV, "acme/cue", o), { url: link, number: 9, created: false });
  // A 422 whose open PR has a head repository that is not the repo.
  s.listHeadRepo = "evil/cue";
  await assert.rejects(openPr(s.f, ENV, "acme/cue", o), /GitHub refused the PR: status 422/);
  // Without draft, the first open PR counts.
  assert.deepEqual(await openPr(s.f, ENV, "acme/cue", { title: "t", head: "cue/x", base: "main", body: "b" }), { url: link, number: 9, created: false });
  assert.equal(s.opened.at(-1).draft, undefined);
});

// ------------------------------------------------------------------ commitAndOpenPr

test("commitAndOpenPr commits files, runs edit and adds its paths, pushes to the origin, and opens the PR", async () => {
  const o = originFake();
  const hub = fakeGithub({ branch: "cue/x" });
  const dir = mkdtempSync(join(tmpdir(), "commit-"));
  let editedIn = "";
  const token = "tk-" + "q".repeat(12);
  const pr = await commitAndOpenPr({
    sh: o.sh, fetch: hub.f, env: { CUE_DEV_TOKEN: token },
    vars: { repo: "acme/cue", clone: o.clone, branch: "main", remote: o.origin },
    dir, base: o.first, branch: "cue/x", files: { "docs/a.txt": "from files" },
    edit: async c => {
      editedIn = c;
      writeFileSync(join(c, "extra.txt"), "from edit\n");
      return ["extra.txt"];
    },
    title: "Build x", body: "the body",
  });
  assert.deepEqual(pr, { url: hub.url, number: 9, created: true });
  assert.equal(editedIn, join(dir, "commit"));
  assert.deepEqual(hub.opened[0], { title: "Build x", head: "cue/x", base: "main", body: "the body" });
  // The origin has the branch, one commit on the base, with both files and cue's identity.
  assert.equal(o.git(o.origin, "rev-parse", "cue/x~1"), o.first);
  assert.equal(o.git(o.origin, "show", "cue/x:docs/a.txt"), "from files");
  assert.equal(o.git(o.origin, "show", "cue/x:extra.txt"), "from edit");
  assert.equal(o.git(o.origin, "log", "-1", "--format=%ae|%s", "cue/x"), `${CUE_EMAIL}|Build x`);
  // The token is in no argv, and the temporary clone is gone.
  assert.ok(!o.sh.calls.flat().some(a => a.includes(token)), "the token must not be in argv");
  assert.throws(() => o.git(dir, "-C", join(dir, "commit"), "status"));
});

test("commitAndOpenPr without edit commits only files, and a failing edit stops before the commit", async () => {
  const o = originFake();
  const hub = fakeGithub({ branch: "cue/y" });
  const dir = mkdtempSync(join(tmpdir(), "commit-"));
  const base = { sh: o.sh, fetch: hub.f, env: ENV, vars: { repo: "acme/cue", clone: o.clone, branch: "main", remote: o.origin }, dir, base: o.first, branch: "cue/y", title: "t", body: "b" };
  await assert.rejects(commitAndOpenPr({ ...base, files: { "a.txt": "x" }, edit: async () => { throw new Error("refused: edit"); } }), /refused: edit/);
  assert.throws(() => o.at("cue/y"));
  assert.equal(hub.opened.length, 0);
  await commitAndOpenPr({ ...base, files: { "a.txt": "x\n" } });
  assert.equal(o.git(o.origin, "diff", "--name-only", "cue/y~1", "cue/y"), "a.txt");
  assert.equal(hub.opened.length, 1);
});

// ------------------------------------------------------------------ commitFiles and author

test("commitFiles commits files and the paths of edit, with cue@localhost or a set author, and removes the old clone first", async () => {
  const o = originFake();
  const c = join(mkdtempSync(join(tmpdir(), "cf-")), "c");
  mkdirSync(c);
  writeFileSync(join(c, "stale"), "left by an earlier run");
  const base = { sh: o.sh, vars: { clone: o.clone }, c, base: o.first, branch: "cue/x", title: "t1" };
  await commitFiles({ ...base, files: { "d/a.txt": "one" }, edit: async dir => { writeFileSync(join(dir, "e.txt"), "two\n"); return ["e.txt"]; } });
  assert.ok(!existsSync(join(c, "stale")), "the old clone is removed");
  assert.equal(o.git(c, "log", "-1", "--format=%ae|%an|%s"), `${CUE_EMAIL}|cue|t1`);
  assert.equal(o.git(c, "show", "--name-only", "--format=", "HEAD"), "d/a.txt\ne.txt");
  assert.equal(o.git(c, "show", "HEAD:d/a.txt"), "one");
  assert.equal(o.git(c, "rev-parse", "HEAD~1"), o.first);
  await commitFiles({ ...base, title: "t2", files: { "a.txt": "x" }, author: "ann@example.com" });
  assert.equal(o.git(c, "log", "-1", "--format=%ae|%s"), "ann@example.com|t2");
  // No file from files and none from edit: nothing to commit.
  await assert.rejects(commitFiles({ ...base, files: {}, edit: async () => [] }), /commit has no file/);
  await assert.rejects(commitFiles({ ...base, files: {} }), /commit has no file/);
});

const ATTACKS = ["", "x y", "a@b\n", "a@b;rm -rf ~", "$(id)@x", "-c@x", "cue@localhost extra", "no-at-sign", "a@b@c", "a@b`id`", "a@\"b\"", "a|b@c", "a@b&c", "<a>@b", "a\\b@c"];

test("author: every odd value throws from commitFiles, pushOver, foreignCommits, openDraft, and pushFinal before any git command", async () => {
  const sha = "a".repeat(40);
  for (const author of ATTACKS) {
    const sh = fake.sh({ git: "" });
    const vars = { repo: "acme/cue", clone: "/clone", branch: "main" };
    const dir = "/nowhere";
    const f = fake.fetch({});
    const why = JSON.stringify(author);
    await assert.rejects(commitFiles({ sh, vars, c: "/c", base: sha, branch: "b", files: { a: "x" }, title: "t", author }), /not a commit author email/, why);
    await assert.rejects(pushOver({ sh, c: "/c", vars, env: {}, branch: "b", base: sha, author }), /not a commit author email/, why);
    await assert.rejects(foreignCommits({ sh, c: "/c", base: sha, head: sha, author }), /not a commit author email/, why);
    await assert.rejects(openDraft({ sh, fetch: f, env: {}, vars, dir, base: sha, branch: "b", files: { a: "x" }, title: "t", body: "b", author }), /not a commit author email/, why);
    await assert.rejects(pushFinal({ sh, env: {}, vars, dir, base: sha, branch: "b", files: { a: "x" }, title: "t", author }), /not a commit author email/, why);
    assert.equal(sh.calls.length, 0, `no git command for ${why}`);
    assert.equal(f.calls.length, 0);
  }
  // A plain address, and one with a plus tag, pass the check.
  const ok = fake.sh({ git: "" });
  await foreignCommits({ sh: ok, c: "/c", base: sha, head: sha, author: "ann+tag@example.com" });
  assert.equal(ok.calls.length, 1);
});

// ------------------------------------------------------------------ pushOver and foreignCommits

test("pushOver pushes to a new branch, and over cue's own commits", async () => {
  const r = draftRepos();
  const args = { sh: r.sh, c: r.c, vars: r.vars, env: {}, branch: "cue/cue-6-ux", base: r.base };
  const first = r.commit(r.c, "cue@localhost", "doc.md", "placeholder");
  await pushOver(args);
  assert.equal(r.git(r.origin, "rev-parse", "cue/cue-6-ux"), first);
  // The final commit replaces the placeholder: cue made every commit on the branch.
  r.git(r.c, "reset", "-q", "--hard", r.base);
  const final = r.commit(r.c, "cue@localhost", "doc.md", "final");
  await pushOver(args);
  assert.equal(r.git(r.origin, "rev-parse", "cue/cue-6-ux"), final);
  // A rerun pushes the same content again.
  await pushOver(args);
  assert.equal(r.git(r.origin, "rev-parse", "cue/cue-6-ux"), final);
});

test("pushOver refuses a commit that cue did not make, and leaves the branch as it is", async () => {
  const r = draftRepos();
  const args = { sh: r.sh, c: r.c, vars: r.vars, env: {}, branch: "cue/cue-6-ux", base: r.base };
  r.commit(r.c, "cue@localhost", "doc.md", "placeholder");
  await pushOver(args);
  r.git(r.origin, "checkout", "-q", "cue/cue-6-ux");
  const ann = r.commit(r.origin, "ann@example.com", "ann.txt", "a person's fix");
  r.git(r.origin, "checkout", "-q", "main");
  r.git(r.c, "reset", "-q", "--hard", r.base);
  r.commit(r.c, "cue@localhost", "doc.md", "final");
  await assert.rejects(pushOver(args), (e: Error) => e.message === `refused: the branch has commits that cue did not make: ${ann.slice(0, 12)}`);
  assert.equal(r.git(r.origin, "rev-parse", "cue/cue-6-ux"), ann);
});

test("pushOver fails when the branch moved after it read the head", async () => {
  const r = draftRepos();
  const first = r.commit(r.c, "cue@localhost", "doc.md", "placeholder");
  await pushOver({ sh: r.sh, c: r.c, vars: r.vars, env: {}, branch: "cue/cue-6-ux", base: r.base });
  r.git(r.c, "reset", "-q", "--hard", r.base);
  r.commit(r.c, "cue@localhost", "doc.md", "final");
  // Git runs for real. After the fetch, a person's push moves the branch.
  const sh = fake.sh({
    git: argv => {
      try {
        const out = execFileSync("git", argv.slice(1), { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
        if (argv.includes("fetch")) r.git(r.origin, "update-ref", "refs/heads/cue/cue-6-ux", r.base);
        return out;
      } catch (e) {
        const x = e as { stderr?: string; status?: number; message: string };
        return fake.fail(String(x.stderr ?? x.message), x.status ?? 1);
      }
    },
  });
  await assert.rejects(pushOver({ sh, c: r.c, vars: r.vars, env: {}, branch: "cue/cue-6-ux", base: r.base }), /refused: cue\/cue-6-ux moved while cue pushed to it/);
  assert.equal(r.git(r.origin, "rev-parse", "cue/cue-6-ux"), r.base);
  assert.notEqual(first, r.base);
});

test("foreignCommits lists the commits by an author other than cue@localhost, and the author option changes which count", async () => {
  const r = draftRepos();
  r.git(r.origin, "checkout", "-q", "-b", "cue/cue-6-ux");
  r.commit(r.origin, "cue@localhost", "one.txt", "cue's");
  const ann = r.commit(r.origin, "ann@example.com", "two.txt", "ann's");
  const again = r.commit(r.origin, "cue@localhost", "three.txt", "cue's again");
  const head = r.git(r.origin, "rev-parse", "HEAD");
  r.git(r.c, "fetch", "-q", r.origin, "+refs/heads/cue/cue-6-ux:refs/cue/remote");
  assert.deepEqual(await foreignCommits({ sh: r.sh, c: r.c, base: r.base, head }), [ann]);
  assert.deepEqual(await foreignCommits({ sh: r.sh, c: r.c, base: r.base, head: r.base }), []);
  await assert.rejects(foreignCommits({ sh: r.sh, c: r.c, base: "main", head }), /not a commit/);
  // With ann as the author, the two commits of cue are the foreign ones. git lists newest first.
  assert.deepEqual(await foreignCommits({ sh: r.sh, c: r.c, base: r.base, head, author: "ann@example.com" }), [again, r.git(r.origin, "rev-parse", `${ann}~1`)]);
});

// ------------------------------------------------------------------ openDraft and pushFinal

test("openDraft pushes the commit to a branch that does not exist and opens a draft, and for a branch that exists it pushes nothing", async () => {
  const o = originFake();
  const hub = fakeGithub({ branch: "cue/d" });
  const dir = mkdtempSync(join(tmpdir(), "draft-"));
  let edits = 0;
  const args = {
    sh: o.sh, fetch: hub.f, env: ENV, vars: { repo: "acme/cue", clone: o.clone, branch: "main", remote: o.origin },
    dir, base: o.first, branch: "cue/d", files: { "docs/a.txt": "from files" }, title: "Draft", body: "the body",
    edit: async (c: string) => { edits++; writeFileSync(join(c, "extra.txt"), "from edit\n"); return ["extra.txt"]; },
  };
  const pr = await openDraft(args);
  assert.deepEqual(pr, { url: hub.url, number: 9, created: true });
  assert.equal(hub.opened[0].draft, true);
  assert.equal(edits, 1);
  assert.equal(o.git(o.origin, "rev-parse", "cue/d~1"), o.first);
  assert.equal(o.git(o.origin, "show", "cue/d:docs/a.txt"), "from files");
  assert.equal(o.git(o.origin, "show", "cue/d:extra.txt"), "from edit");
  assert.equal(o.git(o.origin, "log", "-1", "--format=%ae", "cue/d"), CUE_EMAIL);
  assert.ok(!existsSync(join(dir, "commit")), "the clone is removed");
  // The push used the lease with an empty expected value: the branch must not exist.
  assert.ok(o.sh.calls.some(a => a.includes("--force-with-lease=refs/heads/cue/d:")), "the empty lease");
  assert.ok(!o.sh.calls.some(a => a.includes("--force")), "no --force");
  // The branch exists now, with a person's commit on it. openDraft finds the PR and pushes nothing.
  const head = o.at("cue/d");
  hub.exists = true;
  const again = await openDraft({ ...args, files: { "docs/a.txt": "changed" } });
  assert.deepEqual(again, { url: hub.url, number: 9, created: false });
  assert.equal(o.at("cue/d"), head);
  assert.equal(edits, 1, "edit does not run for a branch that exists");
});

test("pushFinal commits with edit and pushes over a branch of cue's commits, and removes its clone when pushOver throws", async () => {
  const o = originFake();
  const dir = mkdtempSync(join(tmpdir(), "final-"));
  const args = { sh: o.sh, env: {}, vars: { repo: "acme/cue", clone: o.clone, remote: o.origin }, dir, base: o.first, branch: "cue/f", title: "Final" };
  const edit = (text: string) => async (c: string) => { writeFileSync(join(c, "e.txt"), text); return ["e.txt"]; };
  await pushFinal({ ...args, files: { "a.txt": "1" }, edit: edit("first\n") });
  const one = o.at("cue/f");
  await pushFinal({ ...args, files: { "a.txt": "2" }, edit: edit("second\n") });
  assert.notEqual(o.at("cue/f"), one);
  assert.equal(o.git(o.origin, "show", "cue/f:a.txt"), "2");
  assert.equal(o.git(o.origin, "show", "cue/f:e.txt"), "second");
  assert.equal(o.git(o.origin, "rev-parse", "cue/f~1"), o.first);
  assert.ok(!existsSync(join(dir, "commit")));
  // A person's commit on the branch: pushOver refuses, the branch stays, and the clone is gone.
  o.git(o.seed, "checkout", "-q", "-b", "cue/g", o.first);
  writeFileSync(join(o.seed, "p.txt"), "ann\n");
  o.git(o.seed, "add", "p.txt");
  o.git(o.seed, "-c", "user.name=ann", "-c", "user.email=ann@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "ann");
  o.git(o.seed, "push", "--quiet", "origin", "cue/g");
  const ann = o.at("cue/g");
  await assert.rejects(pushFinal({ ...args, branch: "cue/g", files: { "a.txt": "3" } }), /refused: the branch has commits that cue did not make/);
  assert.equal(o.at("cue/g"), ann);
  assert.ok(!existsSync(join(dir, "commit")), "the clone is removed after an error");
  // remoteHead reads the head of a branch, or "" for a branch that does not exist.
  assert.equal(await remoteHead(o.sh, o.clone, args.vars, {}, "cue/g"), ann);
  assert.equal(await remoteHead(o.sh, o.clone, args.vars, {}, "cue/none"), "");
});

test("no command that openDraft, pushOver, pushFinal, remoteHead, and commitAndOpenPr run holds the token", async () => {
  const token = "tok-marker-" + "k".repeat(10);
  const env = { CUE_DEV_TOKEN: token };
  const o = originFake();
  const dir = mkdtempSync(join(tmpdir(), "tokens-"));
  const vars = { repo: "acme/cue", clone: o.clone, branch: "main", remote: o.origin };
  const hub = fakeGithub({ branch: "cue/t1" });
  await openDraft({ sh: o.sh, fetch: hub.f, env, vars, dir, base: o.first, branch: "cue/t1", files: { "a.txt": "x" }, title: "t", body: "b" });
  await pushFinal({ sh: o.sh, env, vars, dir, base: o.first, branch: "cue/t2", files: { "a.txt": "x" }, title: "t" });
  await remoteHead(o.sh, o.clone, vars, env, "cue/t2");
  await commitAndOpenPr({ sh: o.sh, fetch: fakeGithub({ branch: "cue/t3" }).f, env, vars, dir, base: o.first, branch: "cue/t3", files: { "a.txt": "x" }, title: "t", body: "b" });
  const r = draftRepos();
  r.commit(r.c, "cue@localhost", "doc.md", "placeholder");
  await pushOver({ sh: r.sh, c: r.c, vars: r.vars, env, branch: "cue/cue-6-ux", base: r.base });
  await pushOver({ sh: r.sh, c: r.c, vars: r.vars, env, branch: "cue/cue-6-ux", base: r.base });
  const calls = [...o.sh.calls, ...r.sh.calls];
  assert.ok(calls.length > 10, "the commands were recorded");
  assert.ok(!calls.flat().some(a => a.includes(token)), "the token is in no argument");
  // The helper names the variable. It does not hold its value.
  const helpers = calls.flat().filter(a => a.startsWith("credential.helper=!"));
  assert.ok(helpers.length > 0);
  for (const h of helpers) assert.ok(h.includes("$CUE_DEV_TOKEN") && !h.includes(token));
});

// ------------------------------------------------------------------ setPrBody, closePr, mergePr, markReady

test("setPrBody and closePr send their request, and an error names the status and never the reply", async () => {
  const s = fakeGithub({ branch: "cue/x" });
  await setPrBody(s.f, ENV, "acme/cue", 9, "new body");
  assert.deepEqual(s.patched, ["new body"]);
  await closePr({ fetch: s.f, env: ENV, repo: "acme/cue", number: 9 });
  assert.equal(s.closes, 1);
  const bad = () => fake.fetch({ [`PATCH ${API}/pulls/9`]: () => new Response("a secret reply", { status: 500 }) });
  await assert.rejects(setPrBody(bad(), ENV, "acme/cue", 9, "b"), (e: Error) => e.message === "GitHub refused the PR body of #9: status 500");
  await assert.rejects(closePr({ fetch: bad(), env: ENV, repo: "acme/cue", number: 9 }), (e: Error) => e.message === "GitHub refused to close PR #9: status 500");
});

test("markReady marks a draft ready through GraphQL, and never prints the response", async () => {
  const s = fakeGithub({ branch: "cue/x" });
  await markReady({ fetch: s.f, env: ENV, pr: s.pr as any });
  assert.equal(s.graphql.length, 1);
  assert.match(s.graphql[0].query, /markPullRequestReadyForReview/);
  assert.deepEqual(s.graphql[0].variables, { id: "PR_kwDOABC123" });
  const call = s.f.calls.find(c => c.url === "https://api.github.com/graphql")!;
  assert.equal(call.method, "POST");
  assert.equal(call.headers.authorization, "Bearer tok");
  // A PR that is not a draft needs no call.
  await markReady({ fetch: s.f, env: ENV, pr: { ...s.pr, draft: false } as any });
  assert.equal(s.graphql.length, 1);
  // A 200 with errors fails, and the error holds the status only.
  const bad = fakeGithub({ branch: "cue/x" });
  bad.readyFails = true;
  await assert.rejects(markReady({ fetch: bad.f, env: ENV, pr: bad.pr as any }), (e: Error) => e.message === "GitHub refused to mark PR #9 ready: status 200");
  const f403 = fake.fetch({ "POST https://api.github.com/graphql": () => new Response("a secret reply", { status: 403 }) });
  // s.pr is no longer a draft after the first call, so use a draft copy.
  await assert.rejects(markReady({ fetch: f403, env: ENV, pr: { ...s.pr, draft: true } as any }), (e: Error) => e.message === "GitHub refused to mark PR #9 ready: status 403");
  // A node ID outside the pattern is refused before any call.
  const none = fake.fetch({});
  for (const id of ["x y", "", "a".repeat(101), "a\"b", "a{b}"]) {
    await assert.rejects(markReady({ fetch: none, env: ENV, pr: { number: 9, draft: true, node_id: id } }), /no node ID/, id);
  }
  assert.equal(none.calls.length, 0);
});

const MSHA = "d".repeat(40);

test("mergePr sends a merge commit request pinned to the head SHA", async () => {
  const f = fake.fetch({ [`PUT ${API}/pulls/7/merge`]: { merged: true } });
  assert.equal(await mergePr({ fetch: f, env: ENV, repo: "acme/cue", number: 7, sha: MSHA }), "merged");
  assert.equal(f.calls.length, 1);
  assert.equal(f.calls[0].method, "PUT");
  assert.deepEqual(f.calls[0].body, { merge_method: "merge", sha: MSHA });
  assert.equal(f.calls[0].headers.authorization, "Bearer tok");
});

test("mergePr maps 403, 405, and 409 to refused, and any other status to an error that names the status", async () => {
  for (const code of [403, 405, 409]) {
    const f = fake.fetch({ [`PUT ${API}/pulls/7/merge`]: reply(code, { message: "secret text" }) });
    assert.equal(await mergePr({ fetch: f, env: ENV, repo: "acme/cue", number: 7, sha: MSHA }), "refused");
  }
  for (const code of [404, 422, 500]) {
    const f = fake.fetch({ [`PUT ${API}/pulls/7/merge`]: reply(code, { message: "secret text" }) });
    await assert.rejects(mergePr({ fetch: f, env: ENV, repo: "acme/cue", number: 7, sha: MSHA }), (e: Error) => e.message.includes(String(code)) && !e.message.includes("secret"));
  }
});

test("mergePr refuses a head that is not a commit, and makes no call", async () => {
  const f = fake.fetch({});
  for (const sha of ["abc", "D".repeat(40), "d".repeat(41), "", `${"d".repeat(39)}\n`]) {
    await assert.rejects(mergePr({ fetch: f, env: ENV, repo: "acme/cue", number: 7, sha }), /not a commit/, JSON.stringify(sha));
  }
  assert.equal(f.calls.length, 0);
});

// ------------------------------------------------------------------ graphql

test("graphql sends the token in the authorization header, and redirect and version only when they are set", async () => {
  const seen: { url: string; init: RequestInit }[] = [];
  const f = (async (url: string, init: RequestInit) => { seen.push({ url, init }); return new Response("{}", { status: 200 }); }) as unknown as typeof fetch;
  const body = { query: "query { viewer { login } }", variables: { a: 1 } };
  await graphql(f, ENV, body);
  assert.equal(seen[0].url, "https://api.github.com/graphql");
  assert.equal(seen[0].init.method, "POST");
  assert.equal(seen[0].init.body, JSON.stringify(body));
  const h0 = seen[0].init.headers as Record<string, string>;
  assert.equal(h0.authorization, "Bearer tok");
  assert.equal(h0["x-github-api-version"], undefined);
  assert.equal("redirect" in seen[0].init, false);
  await graphql(f, ENV, body, { token: "other-token", redirect: "error", version: "2022-11-28" });
  const h1 = seen[1].init.headers as Record<string, string>;
  assert.equal(h1.authorization, "Bearer other-token");
  assert.equal(h1["x-github-api-version"], "2022-11-28");
  assert.equal(seen[1].init.redirect, "error");
  assert.ok(!String(seen[1].init.body).includes("other-token"), "the token is not in the body");
});

test("graphql returns the status and the parsed data, or the text of a body that is not JSON, and does not throw for a status", async () => {
  const at = (text: string | null, status: number) => (async () => new Response(text, { status })) as unknown as typeof fetch;
  const body = { query: "q" };
  assert.deepEqual(await graphql(at(JSON.stringify({ data: { a: 1 } }), 200), ENV, body), { status: 200, data: { data: { a: 1 } } });
  assert.deepEqual(await graphql(at("<html>bad gateway</html>", 502), ENV, body), { status: 502, data: "<html>bad gateway</html>" });
  assert.deepEqual(await graphql(at(null, 204), ENV, body), { status: 204, data: null });
  assert.deepEqual(await graphql(at(JSON.stringify({ message: "no" }), 403), ENV, body), { status: 403, data: { message: "no" } });
  // A failed request is the caller's error, as it is for github().
  const down = (async () => { throw new Error("network down"); }) as unknown as typeof fetch;
  await assert.rejects(graphql(down, ENV, body), /network down/);
});

// ------------------------------------------------------------------ comments

test("readComments returns one page, null for a full page, and the comment primitives return the status", async () => {
  const s = fakeGithub({ branch: "cue/x" });
  const o = ctx(s.f);
  assert.deepEqual(await readComments(o, 9), []);
  assert.equal(await postComment(o, 9, "hello"), 201);
  assert.deepEqual(s.posted, ["hello"]);
  const list = await readComments<{ id?: number; body?: string | null }>(o, 9);
  assert.equal(list?.[0].body, "hello");
  const id = list![0].id!;
  assert.equal(await editComment(o, id, "edited"), 200);
  assert.deepEqual(s.edited, ["edited"]);
  assert.equal(s.comments[0].body, "edited");
  assert.equal(o.calls, 4);
  // A full page can hide more pages: null.
  const full = ctx(fake.fetch({ [`${API}/issues/9/comments?per_page=100`]: Array.from({ length: 100 }, (_, i) => ({ id: i })) }));
  assert.equal(await readComments(full, 9), null);
  // A refused status is a number, not an error.
  const refused = ctx(fake.fetch({ [`POST ${API}/issues/9/comments`]: reply(403), [`PATCH ${API}/issues/comments/5`]: reply(404), [`${API}/issues/9/comments?per_page=100`]: reply(500, []) }));
  assert.equal(await postComment(refused, 9, "x"), 403);
  assert.equal(await editComment(refused, 5, "x"), 404);
  assert.equal(await readComments(refused, 9), null);
});

test("the comment primitives count against the budget, and editComment refuses an ID that is not a positive safe integer before any call", async () => {
  const s = fakeGithub({ branch: "cue/x" });
  const o = ctx(s.f, 2);
  await readComments(o, 9);
  await postComment(o, 9, "one");
  await assert.rejects(postComment(o, 9, "two"), BudgetError);
  await assert.rejects(editComment(o, 500, "x"), BudgetError);
  await assert.rejects(readComments(o, 9), BudgetError);
  assert.equal(o.calls, 2);
  assert.deepEqual(s.posted, ["one"]);
  const free = ctx(fake.fetch({}));
  for (const id of [0, -1, 1.5, NaN, Infinity, 2 ** 53, "5" as unknown as number, null as unknown as number]) {
    await assert.rejects(editComment(free, id, "x"), /not a positive integer/, String(id));
  }
  assert.equal(free.calls, 0);
  assert.equal((free.fetch as any).calls.length, 0);
});

// ------------------------------------------------------------------ fakeGithub

test("fakeGithub answers its routes, fails the test on an unknown route, and answers 422 when exists is set", async () => {
  const s = fakeGithub({ branch: "cue/x", number: 4 });
  const base = "https://api.github.com/repos/acme/cue";
  const json = async (r: Response) => r.json() as Promise<any>;
  const made = await s.f(`${base}/pulls`, { method: "POST", body: JSON.stringify({ title: "t" }) });
  assert.equal(made.status, 201);
  assert.deepEqual(await json(made), { html_url: "https://github.com/acme/cue/pull/4", number: 4 });
  assert.deepEqual(s.opened, [{ title: "t" }]);
  const list = await json(await s.f(`${base}/pulls?state=open&head=acme%3Acue%2Fx`));
  assert.equal(list[0].number, 4);
  assert.equal((await json(await s.f(`${base}/pulls/4`))).head.ref, "cue/x");
  await s.f(`${base}/pulls/4`, { method: "PATCH", body: JSON.stringify({ body: "new" }) });
  assert.deepEqual(s.patched, ["new"]);
  await s.f(`${base}/pulls/4`, { method: "PATCH", body: JSON.stringify({ state: "closed" }) });
  assert.equal(s.closes, 1);
  assert.equal(s.pr.state, "closed");
  const posted = await s.f(`${base}/issues/4/comments`, { method: "POST", body: JSON.stringify({ body: "hello" }) });
  assert.equal(posted.status, 201);
  assert.deepEqual(s.posted, ["hello"]);
  assert.equal((await json(await s.f(`${base}/issues/4/comments?per_page=100`)))[0].body, "hello");
  await assert.rejects(s.f(`${base}/nothing`), /fake\.fetch: no reply for: GET/);
  s.exists = true;
  assert.equal((await s.f(`${base}/pulls`, { method: "POST", body: "{}" })).status, 422);
  // extra adds a route that gets the fake.
  const e = fakeGithub({ branch: "b", extra: hub => ({ [`POST ${hub.api}/graphql-ish`]: () => ({ number: hub.number }) }) });
  assert.deepEqual(await json(await e.f(`${e.api}/graphql-ish`, { method: "POST", body: "{}" })), { number: 9 });
});

test("fakeGithub answers the GraphQL route and the comment PATCH route, and fails the test for an unknown comment ID", async () => {
  const s = fakeGithub({ branch: "cue/x", number: 4 });
  const json = async (r: Response) => r.json() as Promise<any>;
  const gql = "https://api.github.com/graphql";
  // The GraphQL route records the body and marks the PR ready.
  assert.equal(s.pr.draft, true);
  const ok = await s.f(gql, { method: "POST", body: JSON.stringify({ query: "q", variables: { id: "x" } }) });
  assert.deepEqual(s.graphql, [{ query: "q", variables: { id: "x" } }]);
  assert.equal(s.pr.draft, false);
  assert.deepEqual(await json(ok), { data: { markPullRequestReadyForReview: { pullRequest: { number: 4, isDraft: false } } } });
  // readyFails makes the reply hold errors, and the PR stays as it is.
  s.pr.draft = true;
  s.readyFails = true;
  const bad = await json(await s.f(gql, { method: "POST", body: "{}" }));
  assert.equal(bad.errors.length, 1);
  assert.equal(s.pr.draft, true);
  // The PATCH route edits a comment that exists and records the body.
  await s.f(`${s.api}/issues/4/comments`, { method: "POST", body: JSON.stringify({ body: "first" }) });
  const id = s.comments[0].id;
  const edited = await s.f(`${s.api}/issues/comments/${id}`, { method: "PATCH", body: JSON.stringify({ body: "second" }) });
  assert.equal(edited.status, 200);
  assert.deepEqual(s.edited, ["second"]);
  assert.equal(s.comments[0].body, "second");
  // A known ID with no comment answers 404. An ID that the fake does not know fails the test.
  assert.equal((await s.f(`${s.api}/issues/comments/3`, { method: "PATCH", body: JSON.stringify({ body: "x" }) })).status, 404);
  await assert.rejects(s.f(`${s.api}/issues/comments/1200`, { method: "PATCH", body: "{}" }), /fake\.fetch: no reply for: PATCH/);
  // commentIds sets how many IDs the route knows.
  const few = fakeGithub({ branch: "cue/x", commentIds: 2 });
  assert.equal((await few.f(`${few.api}/issues/comments/1`, { method: "PATCH", body: JSON.stringify({ body: "x" }) })).status, 404);
  await assert.rejects(few.f(`${few.api}/issues/comments/2`, { method: "PATCH", body: "{}" }), /fake\.fetch: no reply for: PATCH/);
  await assert.rejects(s.f(`${s.api}/issues/comments/-1`, { method: "PATCH", body: "{}" }), /fake\.fetch: no reply for: PATCH/);
});

// ------------------------------------------------------------------ merges of main (docs/specs/cue-18.md)
// Real git against a local origin (origin-fake.ts). The caller's hooks are stubs.

const ANN = "ann@example.com";
/** A main that conflicts with the PR in f.txt. */
const CONFLICT_IN_CODE = { "f.txt": "l1 main\nl2\nl3\nl4\nl5\n" };
/** A main that conflicts with the PR in its task file only. */
const CONFLICT_IN_TASK = { [TASK_PATH]: taskText("In Progress") };
const DOCS = ["backlog/", "docs/specs/"];

/** Runs f in origin with the build branch checked out, then goes back to main. */
const onPr = <T>(m: MergeRepo, f: () => T): T => {
  mgit(m.origin, "checkout", "-q", BRANCH);
  try { return f(); } finally { mgit(m.origin, "checkout", "-q", "main"); }
};
/** A push hook: pushes HEAD of the new clone to the build branch of origin with a lease at the head. */
const leasePush = (m: MergeRepo, head: string, seen: { c?: string; title?: string; calls: number } = { calls: 0 }) => async (c: string, title: string) => {
  seen.c = c;
  seen.title = title;
  seen.calls++;
  mgit(c, "push", "--quiet", `--force-with-lease=refs/heads/${BRANCH}:${head}`, m.origin, `HEAD:refs/heads/${BRANCH}`);
  return { status: "pushed" as const, sha: mgit(c, "rev-parse", "HEAD") };
};
const mmerge = (m: MergeRepo, o: Partial<Parameters<typeof mergeMain>[0]> = {}) =>
  mergeMain({ sh: realSh(), clone: m.clone, base: "main", branch: BRANCH, head: m.head, main: m.main, push: leasePush(m, m.head), ...o });
const NEVER_PUSH = async (): Promise<never> => { throw new Error("push was called"); };

test("mergeSupported reads the git version: 2.38 or later", async () => {
  const v = (out: string, code = 0) => mergeSupported(fake.sh({ "git version": code ? fake.fail(out, code) : out }));
  for (const ok of ["git version 2.50.1 (Apple Git-155)\n", "git version 2.38.0\n", "git version 2.43.0\n", "git version 3.0.1\n"]) assert.equal(await v(ok), true, ok);
  for (const old of ["git version 2.37.9\n", "git version 2.30.2\n", "git version 1.9.0\n", "no version here\n"]) assert.equal(await v(old), false, old);
  assert.equal(await v("git: not found", 127), false);
});

test("mergeTree reports a clean merge and a conflict with its paths, and takes only commits", async () => {
  const clean = mergeRepo();
  const c = await mergeTree(realSh(), clean.clone, clean.head, clean.main);
  assert.equal(c.code, 0);
  assert.match(c.tree, /^[0-9a-f]{40}$/);
  assert.deepEqual(c.conflicts, []);
  const bad = mergeRepo({ main: { ...CONFLICT_IN_CODE, "g.txt": "two\n" } });
  const x = await mergeTree(realSh(), bad.clone, bad.head, bad.main);
  assert.equal(x.code, 1);
  assert.deepEqual(x.conflicts, ["f.txt"]);
  // A side that is not 40 hex characters never reaches git.
  await assert.rejects(mergeTree(realSh(), bad.clone, "--output=x", bad.main), /not a commit/);
  await assert.rejects(mergeTree(realSh(), bad.clone, bad.head, "origin/main"), /not a commit/);
  await assert.rejects(mainChanges(realSh(), bad.clone, "--output=x", bad.main), /not a commit/);
  await assert.rejects(mainChanges(realSh(), bad.clone, bad.head, "origin/main"), /not a commit/);
});

test("mainChanges lists the paths that main changed, and workflowChanges the workflow paths of a tree", async () => {
  const m = mergeRepo({ main: { "g.txt": "two\n", "docs/specs/cue-2.md": "# two\n", ".github/workflows/ci.yml": "on: pull_request\n" } });
  assert.deepEqual((await mainChanges(realSh(), m.clone, m.head, m.main))!.sort(), [".github/workflows/ci.yml", "docs/specs/cue-2.md", "g.txt"]);
  const mt = await mergeTree(realSh(), m.clone, m.head, m.main);
  assert.deepEqual(await workflowChanges(realSh(), m.clone, m.head, mt.tree), [".github/workflows/ci.yml"]);
  const plain = mergeRepo();
  const pt = await mergeTree(realSh(), plain.clone, plain.head, plain.main);
  assert.deepEqual(await workflowChanges(realSh(), plain.clone, plain.head, pt.tree), []);
});

test("gitMerge ignores hostile global config, hooks, and merge drivers", async () => {
  const m = mergeRepo({ pr: { "f.txt": "l1 pr\nl2\nl3\nl4\nl5\n", ".gitattributes": "f.txt merge=evil\n" }, main: { "f.txt": "l1\nl2\nl3\nl4\nl5 main\n" } });
  const dir = mkdtempSync(join(tmpdir(), "hostile-"));
  const ran = join(dir, "ran");
  const hooks = join(dir, "hooks");
  mkdirSync(hooks);
  for (const h of ["pre-commit", "pre-merge-commit", "commit-msg", "post-merge", "post-commit"]) writeFileSync(join(hooks, h), `#!/bin/sh\ntouch ${ran}\n`, { mode: 0o755 });
  const cfg = join(dir, "gitconfig");
  writeFileSync(cfg, `[core]\n\thooksPath = ${hooks}\n[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = /usr/bin/false\n[merge "evil"]\n\tdriver = touch ${ran}\n`);
  const old = process.env.GIT_CONFIG_GLOBAL;
  process.env.GIT_CONFIG_GLOBAL = cfg;
  try {
    // The helper reads none of it.
    assert.equal((await gitMerge(realSh(), m.clone, ["config", "--get", "commit.gpgsign"])).code, 1);
    assert.equal((await gitMerge(realSh(), m.clone, ["config", "--get", "core.hooksPath"])).stdout.trim(), "/dev/null");
    assert.equal((await mmerge(m)).status, "pushed");
  } finally {
    if (old === undefined) delete process.env.GIT_CONFIG_GLOBAL; else process.env.GIT_CONFIG_GLOBAL = old;
  }
  assert.equal(existsSync(ran), false, "a hook or a merge driver ran");
  // The default merge made the result: both changes are in it.
  assert.equal(mgit(m.origin, "show", `${BRANCH}:f.txt`), "l1 pr\nl2\nl3\nl4\nl5 main");
});

test("parseStages reads the records of the file info, and stops at the empty record", () => {
  const oid = "a".repeat(40);
  assert.deepEqual(parseStages([`100644 ${oid} 1\tf.txt`, `100755 ${oid} 3\ta b/c.txt`, "", "Auto-merging g.txt"]), [
    { mode: "100644", oid, stage: 1, path: "f.txt" }, { mode: "100755", oid, stage: 3, path: "a b/c.txt" }]);
  assert.deepEqual(parseStages(["not a record", `100644 ${oid} 2\tx`]), [{ mode: "100644", oid, stage: 2, path: "x" }]);
});

test("mergeConflicts: only text on all three sides is a content conflict", async () => {
  const m = mergeRepo({ main: CONFLICT_IN_CODE });
  const sh = realSh();
  const mt = await mergeTree(sh, m.clone, m.head, m.main);
  assert.deepEqual(mt.stages.map(s => [s.stage, s.mode, s.path]), [[1, "100644", "f.txt"], [2, "100644", "f.txt"], [3, "100644", "f.txt"]]);
  assert.deepEqual(await mergeConflicts(sh, m.clone, mt.stages), [{ path: "f.txt", content: true }]);
  const oid = mt.stages[0].oid;
  const st = (stage: number, path: string, mode = "100644") => ({ stage, mode, oid, path });
  const kind = async (stages: ReturnType<typeof st>[]) => (await mergeConflicts(sh, m.clone, stages))[0].content;
  assert.equal(await kind([st(1, "a"), st(2, "a"), st(3, "a", "100755")]), true);
  // A delete or an add/add misses a stage; a rename leaves the base at another path.
  assert.equal(await kind([st(1, "a"), st(2, "a")]), false);
  assert.equal(await kind([st(2, "a"), st(3, "a")]), false);
  assert.equal(await kind([st(1, "a"), st(2, "a"), st(2, "a"), st(3, "a")]), false);
  // A symlink and a submodule.
  assert.equal(await kind([st(1, "a", "120000"), st(2, "a", "120000"), st(3, "a", "120000")]), false);
  assert.equal(await kind([st(1, "a", "160000"), st(2, "a", "160000"), st(3, "a", "160000")]), false);
  // A blob that git does not have.
  assert.equal(await kind([st(1, "a"), st(2, "a"), { ...st(3, "a"), oid: "1".repeat(40) }]), false);
  // The paths come sorted, one entry for each.
  const two = await mergeConflicts(sh, m.clone, [st(1, "b"), st(2, "b"), st(3, "b"), st(1, "a"), st(2, "a"), st(3, "a")]);
  assert.deepEqual(two.map(x => x.path), ["a", "b"]);
});

test("mergeConflicts: the default maxBytes is 1 MiB, and a fourth argument changes it", async () => {
  const m = mergeRepo();
  const sh = realSh();
  const blob = (n: number) => {
    const file = join(m.tmp, `blob-${n}`);
    writeFileSync(file, "a".repeat(n));
    return mgit(m.clone, "hash-object", "-w", file);
  };
  const st = (oid: string) => [1, 2, 3].map(stage => ({ stage, mode: "100644", oid, path: "a" }));
  assert.equal((await mergeConflicts(sh, m.clone, st(blob(1 << 20))))[0].content, true);
  assert.equal((await mergeConflicts(sh, m.clone, st(blob((1 << 20) + 1))))[0].content, false);
  assert.equal((await mergeConflicts(sh, m.clone, st(blob(10)), 9))[0].content, false);
  assert.equal((await mergeConflicts(sh, m.clone, st(blob(10)), 10))[0].content, true);
});

test("planConflicts decides in order: own file, ask, resolve; refuse adds a path, and the code keeps the unsafe paths", () => {
  const c = (path: string, content = true) => ({ path, content });
  const OWN = TASK_PATH;
  assert.deepEqual(planConflicts([c(OWN)], OWN), { act: "task" });
  assert.deepEqual(planConflicts([c(OWN, false)], OWN), { act: "task" });
  assert.deepEqual(planConflicts([], OWN), { act: "ask" });
  assert.deepEqual(planConflicts([c("a.go"), c(OWN)], OWN), { act: "resolve", paths: ["a.go"] });
  assert.deepEqual(planConflicts([c("a.go", false)], OWN), { act: "ask" });
  assert.deepEqual(planConflicts(Array.from({ length: 21 }, (_, i) => c(`f${i}`)), OWN), { act: "ask" });
  assert.equal(planConflicts(Array.from({ length: 20 }, (_, i) => c(`f${i}`)), OWN).act, "resolve");
  // The default refuse refuses nothing else.
  assert.deepEqual(planConflicts([c("docs/specs/x.md"), c("backlog/tasks/other.md")], OWN), { act: "resolve", paths: ["docs/specs/x.md", "backlog/tasks/other.md"] });
  // A path that refuse refuses is an ask.
  const refuse = (p: string) => p.startsWith("docs/");
  assert.deepEqual(planConflicts([c("docs/specs/x.md")], OWN, { refuse }), { act: "ask" });
  assert.deepEqual(planConflicts([c("a.go"), c("docs/x.md")], OWN, { refuse }), { act: "ask" });
  assert.deepEqual(planConflicts([c("a.go")], OWN, { refuse }), { act: "resolve", paths: ["a.go"] });
  // An unsafe path and a path under .github/ are asks with no refuse, and with a refuse that allows everything.
  for (const bad of [".github/x", ".github/workflows/ci.yml", "../x", "a/../b", "/etc/x", "/abs", "a//b", "a/./b", "a\nb", "a\x00b", "a\x7fb"]) {
    assert.deepEqual(planConflicts([c(bad)], OWN), { act: "ask" }, bad);
    assert.deepEqual(planConflicts([c(bad)], OWN, { refuse: () => false }), { act: "ask" }, bad);
  }
});

/** A work clone with the merge of main into the PR head in progress. */
async function inProgress(o: Parameters<typeof mergeRepo>[0]) {
  const m = mergeRepo(o);
  const w = join(m.tmp, "work");
  mgit(m.tmp, "clone", "-q", m.origin, w);
  mgit(w, "checkout", "-q", "--detach", m.head);
  await gitMerge(realSh(), w, [...CUE_IDENTITY, "merge", "--no-commit", "--no-ff", "--no-verify", m.main]);
  return { m, w };
}

test("stateConflicts reads the conflicts of a merge in progress, and throws for an empty set, the own file only, and a path that is not safe", async () => {
  const a = await inProgress({ main: CONFLICT_IN_CODE });
  const r = await stateConflicts(realSh(), a.w, TASK_PATH);
  assert.deepEqual(r.paths, ["f.txt"]);
  assert.equal(r.taskFile, false);
  assert.deepEqual([...r.stages.keys()], ["f.txt"]);
  assert.deepEqual(r.stages.get("f.txt")!.map(s => s.stage), [1, 2, 3]);
  // The own file conflicts too: it is not in the paths.
  const b = await inProgress({ main: { ...CONFLICT_IN_CODE, ...CONFLICT_IN_TASK } });
  const rb = await stateConflicts(realSh(), b.w, TASK_PATH);
  assert.deepEqual(rb.paths, ["f.txt"]);
  assert.equal(rb.taskFile, true);
  // No conflict, the own file only, and a delete that is not a content conflict.
  const none = await inProgress({});
  await assert.rejects(stateConflicts(realSh(), none.w, TASK_PATH), /the merge has no conflict/);
  const own = await inProgress({ main: CONFLICT_IN_TASK });
  await assert.rejects(stateConflicts(realSh(), own.w, TASK_PATH), /only the task file conflicts/);
  const del = await inProgress({ main: { "f.txt": null } });
  await assert.rejects(stateConflicts(realSh(), del.w, TASK_PATH), /not text files that a run may change/);
  // refuse makes a path an ask.
  await assert.rejects(stateConflicts(realSh(), a.w, TASK_PATH, { refuse: p => p === "f.txt" }), /not text files that a run may change/);
  assert.deepEqual((await stateConflicts(realSh(), a.w, TASK_PATH, { refuse: p => p === "other" })).paths, ["f.txt"]);
});

test("ownCommit: a commit by the author, and a clean merge of main, are own; the author option changes the answer", async () => {
  const own = (m: MergeRepo, sha: string, author?: string) => ownCommit({ sh: realSh(), clone: m.clone, env: {}, base: "main", sha, author });
  const m = mergeRepo();
  assert.equal(await own(m, m.head), "yes");
  assert.equal(await own(m, m.head, ANN), "no");
  const hand = mergeRepo({ prAuthor: ANN });
  assert.equal(await own(hand, hand.head), "no");
  assert.equal(await own(hand, hand.head, ANN), "yes");
  // A person's clean merge of main (what GitHub's "Update branch" makes) on cue's head.
  const h = onPr(m, () => m.merge(ANN, "--no-edit", "main"));
  m.fetch();
  assert.equal(await own(m, h), "yes");
  // Two such merges in a row: each first parent counts.
  m.commit("t@t", "main moves again", { "g.txt": "three\n" });
  m.fetch();
  const h2 = onPr(m, () => m.merge(ANN, "--no-edit", "main"));
  m.fetch();
  assert.equal(await own(m, h2), "yes");
});

test("ownCommit: a hand resolution, markers, a third parent, a side branch, and a changed tree are not own", async () => {
  const no = async (m: MergeRepo, sha: string) => { m.fetch(); return ownCommit({ sh: realSh(), clone: m.clone, env: {}, base: "main", sha }); };
  const conflict = () => mergeRepo({ main: CONFLICT_IN_CODE });
  const tryMerge = (m: MergeRepo) => { try { m.merge(ANN, "--no-edit", "main"); } catch { /* the conflict is the point */ } };

  // A hand resolution of a conflict.
  const a = conflict();
  assert.equal(await no(a, onPr(a, () => { tryMerge(a); return a.commit(ANN, "Merge main", { "f.txt": "l1 resolved\nl2\nl3\nl4\nl5\n" }); })), "no", "hand resolution");
  // Committed markers.
  const b = conflict();
  assert.equal(await no(b, onPr(b, () => { tryMerge(b); return b.commit(ANN, "Merge main"); })), "no", "markers");
  // A third parent, and a second parent that is not on main.
  const c = mergeRepo();
  mgit(c.origin, "checkout", "-q", "-b", "side", c.base);
  c.commit("t@t", "side", { "s.txt": "s\n" });
  mgit(c.origin, "checkout", "-q", "main");
  assert.equal(await no(c, onPr(c, () => c.merge(ANN, "--no-edit", "main", "side"))), "no", "third parent");
  const d = mergeRepo();
  mgit(d.origin, "checkout", "-q", "-b", "side", d.base);
  d.commit("t@t", "side", { "s.txt": "s\n" });
  mgit(d.origin, "checkout", "-q", "main");
  assert.equal(await no(d, onPr(d, () => d.merge(ANN, "--no-edit", "side"))), "no", "second parent off main");
  // A clean merge whose tree differs from what merge-tree makes: a merge driver or a person added a file.
  const e = mergeRepo();
  assert.equal(await no(e, onPr(e, () => { e.merge(ANN, "--no-edit", "--no-commit", "main"); return e.commit(ANN, "Merge main", { "extra.txt": "x\n" }); })), "no", "changed tree");
  // The first parent is a person's commit.
  const f = mergeRepo();
  assert.equal(await no(f, onPr(f, () => { f.commit(ANN, "a person's fix", { "h.txt": "h\n" }); return f.merge(ANN, "--no-edit", "main"); })), "no", "person's first parent");
});

test("ownCommit: an unknown commit is no, a failed fetch is an error, and a bad author throws before any git command", async () => {
  const m = mergeRepo();
  const lost = "f".repeat(40);
  assert.equal(await ownCommit({ sh: realSh(), clone: m.clone, env: {}, base: "main", sha: lost }), "no");
  // The commit is in the clone, and origin is gone: the fetch of the branch fails.
  mgit(m.clone, "remote", "set-url", "origin", join(m.tmp, "gone"));
  assert.equal(await ownCommit({ sh: realSh(), clone: m.clone, env: {}, base: "main", sha: m.head, author: ANN }), "error");
  // The shell has no command: a git command would fail the test.
  for (const bad of ["", "x y", "a@b\n", "a@b;rm -rf ~", "$(id)@x", "-c@x", "no-at-sign", "a@b`id`"]) {
    await assert.rejects(ownCommit({ sh: fake.sh({}), clone: m.clone, env: {}, base: "main", sha: m.head, author: bad }), /is not a commit author email/, JSON.stringify(bad));
  }
});

type StateStubs = { own?: (head: string) => Promise<Answer>; ci?: (head: string) => Promise<string>; docPaths?: readonly string[]; refuse?: (p: string) => boolean; head?: string };
const mstate = (m: MergeRepo, o: StateStubs = {}) => mergeState({
  sh: realSh(), env: {}, clone: m.clone, branch: BRANCH, head: o.head ?? m.head, main: m.main, taskPath: TASK_PATH,
  docPaths: o.docPaths ?? DOCS, refuse: o.refuse, own: o.own ?? (async () => "yes"), ci: o.ci ?? (async () => "green"),
});

test("mergeState: a clean merge with green CI is a candidate; red and running CI wait", async () => {
  const m = mergeRepo();
  assert.deepEqual(await mstate(m), { act: "merge", head: m.head, conflict: false });
  const red = await mstate(m, { ci: async () => "red" });
  assert.equal(red.act, "none");
  assert.match((red as any).why, /CI is red/);
  const running = await mstate(m, { ci: async () => "running" });
  assert.equal(running.act, "none");
  assert.match((running as any).why, /CI is running/);
});

test("mergeState: a main that changed only the doc paths, or that the head holds, needs no merge", async () => {
  const docs = mergeRepo({ main: { "docs/specs/cue-2.md": "# two\n", "backlog/tasks/cue-2 - Two.md": taskText("Idea", "Another task.") } });
  assert.deepEqual(await mstate(docs), { act: "none", why: "up to date", log: false });
  // With no doc paths, the same main needs a merge.
  assert.deepEqual(await mstate(docs, { docPaths: [] }), { act: "merge", head: docs.head, conflict: false });
  // A head that holds main already.
  const m = mergeRepo();
  const h = onPr(m, () => m.merge("cue@localhost", "--no-edit", "main"));
  m.fetch();
  assert.equal((await mstate(m, { head: h })).act, "none");
});

test("mergeState: a conflict in the own file only is a candidate; a text conflict is a resolve; any other conflict is an ask", async () => {
  const t = mergeRepo({ main: CONFLICT_IN_TASK });
  assert.deepEqual(await mstate(t), { act: "merge", head: t.head, conflict: true });
  // A conflict wins over a red head.
  assert.equal((await mstate(t, { ci: async () => "red" })).act, "merge");
  const code = mergeRepo({ main: CONFLICT_IN_CODE });
  assert.deepEqual(await mstate(code), { act: "resolve", head: code.head, conflicts: ["f.txt"] });
  assert.equal((await mstate(code, { ci: async () => "red" })).act, "resolve");
  // The own file is not in the list: the gate resolves it.
  const both = mergeRepo({ main: { ...CONFLICT_IN_CODE, ...CONFLICT_IN_TASK } });
  assert.deepEqual(await mstate(both), { act: "resolve", head: both.head, conflicts: ["f.txt"] });
  // The conflicts come sorted.
  const two = mergeRepo({ pr: { "f.txt": "l1 pr\nl2\nl3\nl4\nl5\n", "g.txt": "pr\n" }, main: { ...CONFLICT_IN_CODE, "g.txt": "main\n" } });
  assert.deepEqual(await mstate(two), { act: "resolve", head: two.head, conflicts: ["f.txt", "g.txt"] });
});

test("mergeState: refuse makes a path an ask; a delete, an add/add, a binary file, and a long list are an ask", async () => {
  const ask = (m: MergeRepo, o: StateStubs = {}) => mstate(m, o).then(v => v.act === "ask" ? v.why : v.act);
  const spec = () => mergeRepo({ pr: { "docs/specs/cue-1.md": "# pr\n" }, main: { "docs/specs/cue-1.md": "# main\n" } });
  assert.equal(await ask(spec()), "resolve");
  assert.equal(await ask(spec(), { refuse: p => p.startsWith("docs/specs/") }), "a conflict");
  // The PR changes a file that main deletes.
  assert.equal(await ask(mergeRepo({ main: { "f.txt": null } })), "a conflict");
  // Both sides add the same path.
  assert.equal(await ask(mergeRepo({ pr: { "n.txt": "pr\n" }, main: { "n.txt": "main\n" } })), "a conflict");
  // A binary file: a NUL byte on every side.
  assert.equal(await ask(mergeRepo({ base: { "b.bin": "a\0base\n" }, pr: { "b.bin": "a\0pr\n" }, main: { "b.bin": "a\0main\n" } })), "a conflict");
  // More than 20 conflicted files.
  const many = (n: number, side: string) => Object.fromEntries(Array.from({ length: n }, (_, i) => [`m${i}.txt`, `${side}\n`]));
  assert.equal(await ask(mergeRepo({ base: many(21, "base"), pr: many(21, "pr"), main: many(21, "main") })), "a conflict");
  // 20 files are still a resolve.
  assert.equal(await ask(mergeRepo({ base: many(20, "base"), pr: many(20, "pr"), main: many(20, "main") })), "resolve");
});

test("mergeState: a change under .github/workflows/ is an ask, clean or not", async () => {
  const wf = { ".github/workflows/ci.yml": "on: [push, pull_request]\n" };
  const clean = mergeRepo({ main: wf });
  assert.deepEqual(await mstate(clean), { act: "ask", why: "a change under .github/workflows/", head: clean.head });
  const conflict = mergeRepo({ main: { ...wf, ...CONFLICT_IN_CODE } });
  assert.deepEqual(await mstate(conflict), { act: "ask", why: "a change under .github/workflows/", head: conflict.head });
});

test("mergeState: a head that own refuses, or that moved, or that is not a commit, gives no action", async () => {
  const m = mergeRepo();
  const no = await mstate(m, { own: async () => "no" });
  assert.equal(no.act, "none");
  assert.equal((no as any).log, true);
  assert.match((no as any).why, /is not cue's/);
  const err = await mstate(m, { own: async () => "error" });
  assert.equal(err.act, "none");
  assert.equal((err as any).log, true);
  assert.match((err as any).why, /GitHub refused the commit/);
  const moved = await mstate(m, { head: m.base });
  assert.equal(moved.act, "none");
  assert.match((moved as any).why, /moved from/);
  // A side that is not 40 hex digits reaches no git command and no hook.
  const bad = await mergeState({ sh: fake.sh({}), env: {}, clone: m.clone, branch: BRANCH, head: "--output=x", main: m.main, taskPath: TASK_PATH, own: NEVER_PUSH, ci: NEVER_PUSH });
  assert.deepEqual(bad, { act: "none", why: "a head or a main that is not a commit", log: true });
  const bad2 = await mergeState({ sh: fake.sh({}), env: {}, clone: m.clone, branch: BRANCH, head: m.head, main: "origin/main", taskPath: TASK_PATH, own: NEVER_PUSH, ci: NEVER_PUSH });
  assert.equal(bad2.act, "none");
});

test("mergeState: ci is not called for a conflict, and own is not called before the docs check", async () => {
  const calls: string[] = [];
  const own = async () => { calls.push("own"); return "yes" as const; };
  const ci = async () => { calls.push("ci"); return "green"; };
  await mstate(mergeRepo({ main: CONFLICT_IN_CODE }), { own, ci });
  assert.deepEqual(calls, ["own"]);
  calls.length = 0;
  await mstate(mergeRepo({ main: { "docs/specs/cue-2.md": "# two\n" } }), { own, ci });
  assert.deepEqual(calls, [], "up to date: no hook runs");
  await mstate(mergeRepo(), { own, ci });
  assert.deepEqual(calls, ["own", "ci"]);
  // A change under .github/workflows/ asks before ci.
  calls.length = 0;
  await mstate(mergeRepo({ main: { ".github/workflows/ci.yml": "on: pull_request\n" } }), { own, ci });
  assert.deepEqual(calls, ["own"]);
});

test("mergeMain pushes a merge commit by cue with the head and main as parents, through the push hook only", async () => {
  const m = mergeRepo();
  const seen = { calls: 0 } as { c?: string; title?: string; calls: number };
  const r = await mmerge(m, { push: leasePush(m, m.head, seen) });
  assert.equal(r.status, "pushed");
  assert.equal(r.title, "Merge main into cue/cue-1-build");
  assert.equal(seen.title, "Merge main into cue/cue-1-build");
  assert.equal(seen.calls, 1);
  const tip = m.at(BRANCH);
  assert.equal(r.sha, tip);
  assert.equal(mgit(m.origin, "rev-list", "--parents", "-n", "1", BRANCH), `${tip} ${m.head} ${m.main}`);
  assert.equal(mgit(m.origin, "log", "-1", "--format=%ae%n%an%n%s", BRANCH), "cue@localhost\ncue\nMerge main into cue/cue-1-build");
  assert.equal(mgit(m.origin, "show", `${BRANCH}:g.txt`), "two");
  assert.equal(mgit(m.origin, "show", `${BRANCH}:f.txt`), "l1 pr\nl2\nl3\nl4\nl5");
  // The clone is removed after the push.
  assert.equal(existsSync(dirname(seen.c!)), false);
  // The kit never pushes by itself: a hook that does nothing leaves origin as it is.
  const k = mergeRepo();
  const out = await mmerge(k, { push: async () => ({ done: true }) });
  assert.deepEqual(out, { done: true, title: "Merge main into cue/cue-1-build" });
  assert.equal(k.at(BRANCH), k.head);
});

test("mergeMain takes main's text of the own file through edit when only that file conflicts", async () => {
  const m = mergeRepo({ main: CONFLICT_IN_TASK });
  const got: string[] = [];
  const ownFile = { path: TASK_PATH, edit: (t: string) => { got.push(t); return t.replace(/^status: .*$/m, "status: Done"); } };
  const r = await mmerge(m, { ownFile });
  assert.equal(r.status, "pushed");
  assert.deepEqual(got, [taskText("In Progress")]);
  assert.equal(mgit(m.origin, "show", `${BRANCH}:${TASK_PATH}`), taskText("Done").trim());
  assert.equal(mgit(m.origin, "show", `${BRANCH}:f.txt`), "l1 pr\nl2\nl3\nl4\nl5");
  assert.equal(mgit(m.origin, "rev-list", "--parents", "-n", "1", BRANCH), `${m.at(BRANCH)} ${m.head} ${m.main}`);
});

test("mergeMain pushes nothing for another conflict, a bad commit, or a merge with other parents, and removes its clone", async () => {
  const seen = { calls: 0 } as { c?: string; title?: string; calls: number };
  const push = async (c: string, t: string) => { seen.c = c; seen.calls++; return { t }; };
  // Another conflict, with and without an own file.
  const c = mergeRepo({ main: CONFLICT_IN_CODE });
  await assert.rejects(mmerge(c, { push, ownFile: { path: TASK_PATH, edit: t => t } }), /conflicts in 1 files/);
  await assert.rejects(mmerge(c, { push }), /conflicts in 1 files/);
  // The own file conflicts and no ownFile is given.
  const t = mergeRepo({ main: CONFLICT_IN_TASK });
  await assert.rejects(mmerge(t, { push }), /conflicts in 1 files/);
  // The only conflict is not the own file.
  const gone = mergeRepo({ main: CONFLICT_IN_TASK });
  await assert.rejects(mmerge(gone, { push, ownFile: { path: "nope.md", edit: x => x } }), /conflicts in 1 files/);
  // A side that is not a commit never reaches git.
  const m = mergeRepo();
  await assert.rejects(mmerge(m, { push, head: "not-a-commit" }), /not a commit/);
  await assert.rejects(mmerge(m, { push, main: "--output=x" }), /not a commit/);
  // A main that the head holds already makes no merge commit.
  await assert.rejects(mmerge(m, { push, main: m.base }), /other parents than the head and main/);
  assert.equal(seen.calls, 0);
  assert.equal(m.at(BRANCH), m.head);
  assert.equal(c.at(BRANCH), c.head);
  // A push that throws leaves no clone, and its error reaches the caller.
  let kept = "";
  await assert.rejects(mmerge(m, { push: async (cl: string) => { kept = cl; throw new Error("push failed"); } }), /push failed/);
  assert.equal(existsSync(dirname(kept)), false);
  // A moved branch is the push hook's business: the hook says moved, and the kit hands it back.
  const moved = onPr(m, () => m.commit(ANN, "pushed after check", { "p.txt": "p\n" }));
  const res = await mmerge(m, { push: async () => ({ status: "moved" as const }) });
  assert.equal(res.status, "moved");
  assert.equal(m.at(BRANCH), moved);
});
