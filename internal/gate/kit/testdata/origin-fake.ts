// Local git fixtures for the tests of github.ts. They use real git and no network, and are not part
// of any gate. originFake and draftRepos: a bare origin with main, a seed clone that pushes to it,
// and the gate's clone. mergeRepo: an origin with main and the build branch cue/cue-1-build, and a
// clone of it, for the tests of the merges of main (docs/specs/cue-18.md). The tests of
// contrib/dev-cue (lib.test.ts, build.test.ts) import it too.
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fake } from "./.cue/gate.ts";

export const git =(cwd: string, ...args: string[]) => execFileSync("git", args, { cwd, encoding: "utf8" }).trim();

/**
 * Builds the bare origin with two commits on main, and a clone of it taken after the first
 * commit, so that the clone has a commit to fetch. `sh` runs git for real. `commit(n)` adds
 * a commit to main in origin through the seed clone. `at(ref)` is a commit of origin.
 */
export function originFake() {
  const root = mkdtempSync(join(tmpdir(), "origin-fake-"));
  const origin = join(root, "origin.git");
  const seed = join(root, "seed");
  const clone = join(root, "clone");
  git(root, "init", "--quiet", "--bare", "-b", "main", "origin.git");
  git(root, "clone", "--quiet", origin, "seed");
  const commit = (n: number) => {
    writeFileSync(join(seed, "f"), String(n));
    git(seed, "add", "f");
    git(seed, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", String(n));
    git(seed, "push", "--quiet", "origin", "main");
    return git(seed, "rev-parse", "HEAD");
  };
  const first = commit(1);
  git(root, "clone", "--quiet", origin, "clone");
  const second = commit(2);
  return {
    root, origin, seed, clone, first, second, commit,
    sh: fake.sh({}, { real: ["git"] }),
    /** The commit of a ref in origin. */
    at: (ref: string) => git(origin, "rev-parse", ref),
    /** The commit of a ref in the clone. */
    inClone: (ref: string) => git(clone, "rev-parse", ref),
    git,
  };
}
export type OriginFake = ReturnType<typeof originFake>;

/**
 * A checked-out (non-bare) origin with one commit on main, a clone of it, and a work clone `c`
 * on the branch cue/cue-6-ux at the base. The tests of pushOver need an origin that has a
 * working tree, so that they can add a person's commit to a branch. `commit(cwd, email, file, msg)`
 * commits a file in a repository as the author with that email, and returns the new HEAD.
 */
export function draftRepos() {
  const tmp = mkdtempSync(join(tmpdir(), "draft-"));
  const origin = join(tmp, "origin");
  mkdirSync(origin);
  git(origin, "init", "-q", "-b", "main");
  const commit = (cwd: string, email: string, file: string, msg: string) => {
    writeFileSync(join(cwd, file), `${msg}\n`);
    git(cwd, "add", "-A");
    git(cwd, "-c", "user.name=t", "-c", `user.email=${email}`, "-c", "commit.gpgsign=false", "commit", "-q", "-m", msg);
    return git(cwd, "rev-parse", "HEAD");
  };
  commit(origin, "t@t", "a.txt", "base");
  const base = git(origin, "rev-parse", "HEAD");
  const clone = join(tmp, "clone");
  git(tmp, "clone", "-q", origin, clone);
  const c = join(tmp, "commit");
  git(tmp, "clone", "-q", "--shared", "--no-checkout", clone, c);
  git(c, "checkout", "-q", "-B", "cue/cue-6-ux", base);
  const vars = { repo: "acme/cue", remote: origin };
  return { tmp, origin, clone, c, base, vars, commit, sh: fake.sh({}, { real: ["git"] }), git };
}

export const BRANCH = "cue/cue-1-build";
export const TASK_PATH = "backlog/tasks/cue-1 - Build.md";
export const taskText = (status: string, body = "About it.") => `---\nid: CUE-1\ntitle: Build it\nstatus: ${status}\n---\n\n${body}\n`;
/** The files of the base commit of mergeRepo. */
export const BASE_FILES: Record<string, string> = {
  "f.txt": "l1\nl2\nl3\nl4\nl5\n",
  "g.txt": "one\n",
  "docs/specs/cue-1.md": "# spec\n",
  [TASK_PATH]: taskText("Ready"),
  ".github/workflows/ci.yml": "on: push\n",
};

/** A sh that runs git and env for real, as the merge helper needs. */
export const realSh = () => fake.sh({}, { real: ["git", "env"] });

export type Files = Record<string, string | null>;

/**
 * Builds origin (main with a base commit, the build branch with a commit by pr.author, then one
 * commit on main) and a clone of it. A value null in a files object deletes the file. The origin
 * has main checked out, so a push to the build branch works.
 */
export function mergeRepo(o: { pr?: Files; main?: Files; prAuthor?: string; base?: Files } = {}) {
  const tmp = mkdtempSync(join(tmpdir(), "merge-"));
  const origin = join(tmp, "origin");
  mkdirSync(origin);
  const put = (files: Files) => {
    for (const [p, text] of Object.entries(files)) {
      if (text === null) { rmSync(join(origin, p), { force: true }); continue; }
      mkdirSync(dirname(join(origin, p)), { recursive: true });
      writeFileSync(join(origin, p), text);
    }
  };
  /** Commits the files in origin, on the branch that is checked out, and returns the commit. */
  const commit = (email: string, msg: string, files: Files = {}) => {
    put(files);
    git(origin, "add", "-A");
    git(origin, "-c", "user.name=t", "-c", `user.email=${email}`, "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", msg);
    return git(origin, "rev-parse", "HEAD");
  };
  /** A merge in origin, on the branch that is checked out. Returns the commit. */
  const merge = (email: string, ...args: string[]) => {
    git(origin, "-c", "user.name=t", "-c", `user.email=${email}`, "-c", "commit.gpgsign=false", "merge", "-q", ...args);
    return git(origin, "rev-parse", "HEAD");
  };
  git(origin, "init", "-q", "-b", "main");
  const base = commit("t@t", "base", { ...BASE_FILES, ...o.base });
  git(origin, "checkout", "-q", "-b", BRANCH);
  const head = commit(o.prAuthor ?? "cue@localhost", "Build CUE-1: x", o.pr ?? { "f.txt": "l1 pr\nl2\nl3\nl4\nl5\n", [TASK_PATH]: taskText("Done") });
  git(origin, "checkout", "-q", "main");
  const main = commit("t@t", "main moves", o.main ?? { "g.txt": "two\n" });
  const clone = join(tmp, "clone");
  git(tmp, "clone", "-q", origin, clone);
  return {
    tmp, origin, clone, base, head, main, put, commit, merge,
    /** Fetches every branch of origin into the clone. */
    fetch: () => git(clone, "fetch", "-q", "origin"),
    /** The commit of a ref in origin. */
    at: (ref: string) => git(origin, "rev-parse", ref),
  };
}
export type MergeRepo = ReturnType<typeof mergeRepo>;
