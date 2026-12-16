// cue gate kit 13: the output of a run, for a gate that commits the files that a run wrote.
// Imports only node: modules, types from ./gate.ts, and HELPER, remoteOf, and CUE_IDENTITY from ./github.ts.
// `cue gate init` writes this file to <gate dir>/.cue/output.ts. Do not edit it.
// A gate imports it only when it commits a run's files:  import { checkRunTree, commitRunTree } from "./.cue/output.ts"
//
// A run's files reach a commit only after walk, keptLinks, diffTrees, and refuse. The kit reads
// the run's folder and never writes to it, and it never runs git there. Two rules have no off
// switch: a run may not change git metadata (.git, .gitattributes, .gitmodules), and every
// changed file is scanned for lines that look like a secret. A gate can add to both.
// The kit opens each file of the run once, without following a symlink, and refuses a file
// with more than one link. applyChange writes the bytes that refuse scanned.
import { constants } from "node:fs";
import { lstat, mkdir, open, readdir, readFile, readlink, rm, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import type { Sh } from "./gate.ts";
import { CUE_IDENTITY, HELPER, remoteOf } from "./github.ts";

// ------------------------------------------------------------------ the policy

/** The limits on the files that a run changes: per file, per change, and while walking. */
export const TREE_LIMITS = { file: 1 << 20, files: 200, total: 2 << 20, walk: 20000 };

/** Paths that a run may never add, change, or remove. A gate adds to this list and cannot remove from it. */
export const ALWAYS_DENY: { re: RegExp; why: string }[] = [
  { re: /(^|\/)\.gitattributes$/, why: "git attributes" },
  { re: /(^|\/)\.gitmodules$/, why: "submodules" },
  { re: /(^|\/)\.git(\/|$)/, why: "git metadata" },
];

/** Lines that look like a secret. A change that adds one is refused. A gate adds to this list. */
export const SECRETS: RegExp[] = [
  /ghp_[A-Za-z0-9]{20,}/, /github_pat_[A-Za-z0-9_]{20,}/, /gho_[A-Za-z0-9]{20,}/,
  /sk-ant-[A-Za-z0-9_-]{10,}/, /AKIA[0-9A-Z]{16}/, /-----BEGIN [A-Z ]*PRIVATE KEY-----/,
];

export type Change = { changed: string[]; added: string[]; deleted: string[]; ignored: string[] };

/** What a gate decides about a run's files. It is data that the gate author writes. It never comes from the run. */
export type TreePolicy = {
  /** Added to ALWAYS_DENY. */
  deny?: { re: RegExp; why: string }[];
  /** When set, a changed path must match one pattern. */
  allow?: RegExp[];
  /** Each value is a positive safe integer. */
  limits?: Partial<typeof TREE_LIMITS>;
  /** Added to SECRETS. */
  secrets?: RegExp[];
};

type Resolved = { deny: { re: RegExp; why: string }[]; allow: RegExp[] | null; limits: typeof TREE_LIMITS; secrets: RegExp[] };

/** A regular expression without the flags that keep state between tests. */
const stateless = (re: RegExp) => (re.global || re.sticky ? new RegExp(re.source, re.flags.replace(/[gy]/g, "")) : re);

/**
 * Checks a policy and merges it with the defaults. Throws a plain Error, not a refusal, for a
 * policy that is wrong: that is a bug of the gate.
 */
function resolvePolicy(p: TreePolicy = {}): Resolved {
  if (p.allow !== undefined && (!Array.isArray(p.allow) || p.allow.length === 0 || !p.allow.every(r => r instanceof RegExp)))
    throw new Error("the tree policy allow list must be a list of patterns with at least one entry");
  const limits = { ...TREE_LIMITS };
  for (const [k, v] of Object.entries(p.limits ?? {})) {
    if (!(k in TREE_LIMITS)) throw new Error(`the tree policy has an unknown limit: ${JSON.stringify(k)}`);
    if (typeof v !== "number" || !Number.isSafeInteger(v) || v <= 0) throw new Error(`the tree policy limit ${k} must be a positive safe integer`);
    (limits as Record<string, number>)[k] = v;
  }
  for (const d of p.deny ?? []) if (!(d?.re instanceof RegExp) || typeof d.why !== "string") throw new Error("each tree policy deny entry needs a pattern and a reason");
  for (const s of p.secrets ?? []) if (!(s instanceof RegExp)) throw new Error("each tree policy secret must be a pattern");
  return {
    deny: [...(p.deny ?? []), ...ALWAYS_DENY].map(d => ({ ...d, re: stateless(d.re) })),
    allow: p.allow ? p.allow.map(stateless) : null,
    limits,
    secrets: [...SECRETS, ...(p.secrets ?? [])].map(stateless),
  };
}

// ------------------------------------------------------------------ the refusal

export type Rule =
  | "not-a-folder" | "walk-limit" | "control-name" | "special-file" | "hard-link"
  | "symlink" | "forbidden-path" | "too-many-files" | "file-too-large"
  | "change-too-large" | "not-text" | "secret";

export type Refusal = {
  rule: Rule;
  /** Relative to the run's folder. */
  path?: string;
  /** 1-based. Set only for "secret". */
  line?: number;
  /** What is wrong, in plain words. Never holds the text of a line. */
  what: string;
  /** What the run must change. */
  fix: string;
};

/** A refusal as an error. The message is refusalText(refusal), so it starts with "refused: ". */
export class RefusedError extends Error {
  readonly refusal: Refusal;
  // No parameter property: Node strips types and does not run that syntax.
  constructor(refusal: Refusal) {
    super(refusalText(refusal));
    this.refusal = refusal;
  }
}

const CONTROL = /[\x00-\x1f\x7f]/;

/** Writes a refusal as `refused: <path>, line <n>: <what>. To fix: <fix>`. It leaves out the path and the line when the refusal has none. */
export function refusalText(r: Refusal): string {
  let where = "";
  if (r.path !== undefined) {
    where = CONTROL.test(r.path) ? JSON.stringify(r.path) : r.path;
    if (r.line !== undefined) where += `, line ${r.line}`;
    where += ": ";
  }
  return `refused: ${where}${r.what}. To fix: ${r.fix.charAt(0).toLowerCase()}${r.fix.slice(1)}`;
}

const FIX = {
  secret: 'Remove the line. If it is test data, build the text at run time, such as "ghp_" + "x".repeat(36), so that no line of the file matches.',
  forbidden: "Undo the change to this path.",
  notText: "Write a text file, or remove it.",
  symlink: "Use a regular file. Do not add or change a symlink.",
  rename: "Rename the file.",
  special: "Remove the file.",
  hardLink: "Write a new file. Do not add a hard link.",
  walk: "Remove generated files, such as node_modules.",
  folder: "Do not remove or replace the folder.",
};

const refusal = (rule: Rule, what: string, fix: string, path?: string, line?: number): Refusal => {
  const r: Refusal = { rule, what, fix };
  if (path !== undefined) r.path = path;
  if (line !== undefined) r.line = line;
  return r;
};

// ------------------------------------------------------------------ walk, keptLinks, diffTrees

/**
 * Lists the regular files under root, by path relative to root. Skips root/.git. Puts each
 * symlink's target in links, by path. Throws a RefusedError on another special file. label
 * names root in a refusal, such as out/wt. max is the most entries that it visits.
 */
export async function walk(root: string, links: Map<string, string> = new Map(), label = "out/wt", max = TREE_LIMITS.walk): Promise<Map<string, string>> {
  const files = new Map<string, string>();
  let seen = 0;
  const visit = async (dir: string, rel: string) => {
    for (const e of await readdir(dir, { withFileTypes: true })) {
      if (++seen > max) throw new RefusedError(refusal("walk-limit", `${label} has more than ${max} entries`, FIX.walk));
      const r = rel ? `${rel}/${e.name}` : e.name;
      if (r === ".git") continue;
      if (CONTROL.test(e.name)) throw new RefusedError(refusal("control-name", "the name has a control character", FIX.rename, r));
      const abs = join(dir, e.name);
      if (e.isDirectory()) await visit(abs, r);
      else if (e.isFile()) {
        const st = await lstat(abs);
        if (st.nlink > 1) throw new RefusedError(refusal("hard-link", `the file has ${st.nlink} links`, FIX.hardLink, r));
        files.set(r, abs);
      } else if (e.isSymbolicLink()) links.set(r, await readlink(abs));
      else throw new RefusedError(refusal("special-file", "it is not a regular file", FIX.special, r));
    }
  };
  const st = await lstat(root).catch(() => null);
  if (!st?.isDirectory()) throw new RefusedError(refusal("not-a-folder", `${label} is missing or not a folder`, FIX.folder));
  await visit(root, "");
  return files;
}

/** The content of each run file that the kit read, by the files map of walk and then by path. */
const contents = new WeakMap<Map<string, string>, Map<string, Buffer>>();

/**
 * Returns the content of the run's file rel from the files map of walk. It reads each file once:
 * it opens the path with O_NOFOLLOW and O_NONBLOCK, and checks through the open descriptor that
 * the file is regular and has one link. Throws a RefusedError otherwise. keep stores the
 * content for the next call.
 */
async function runFile(files: Map<string, string>, rel: string, keep = true): Promise<Buffer> {
  const known = contents.get(files)?.get(rel);
  if (known) return known;
  const abs = files.get(rel);
  if (abs === undefined) throw new Error(`${rel} is not a file of the run`);
  let fh;
  try {
    fh = await open(abs, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK);
  } catch (e) {
    if ((e as { code?: string }).code === "ELOOP") throw new RefusedError(refusal("symlink", "it is a symlink", FIX.symlink, rel));
    throw e;
  }
  try {
    const st = await fh.stat();
    if (!st.isFile()) throw new RefusedError(refusal("special-file", "it is not a regular file", FIX.special, rel));
    if (st.nlink > 1) throw new RefusedError(refusal("hard-link", `the file has ${st.nlink} links`, FIX.hardLink, rel));
    const buf = await fh.readFile();
    if (keep) {
      if (!contents.has(files)) contents.set(files, new Map());
      contents.get(files)!.set(rel, buf);
    }
    return buf;
  } finally {
    await fh.close();
  }
}

/**
 * Returns the paths of the run's symlinks that the clone has at its checked-out commit, with
 * the same target. Throws a RefusedError on a symlink that is new or points somewhere else: a
 * run may not add or change one.
 */
export async function keptLinks(clone: string, links: Map<string, string>): Promise<Set<string>> {
  for (const [rel, target] of links) {
    const st = await lstat(join(clone, rel)).catch(() => null);
    if (!st?.isSymbolicLink() || (await readlink(join(clone, rel))) !== target)
      throw new RefusedError(refusal("symlink", "it is a symlink that the start commit does not have", FIX.symlink, rel));
  }
  return new Set(links.keys());
}

/** Returns the first folder in path, below root, that is a symlink in root, or null. */
async function linkedParent(root: string, path: string): Promise<string | null> {
  const parts = path.split("/").slice(0, -1);
  for (let i = 1; i <= parts.length; i++) {
    const p = parts.slice(0, i).join("/");
    const st = await lstat(join(root, p)).catch(() => null);
    if (st?.isSymbolicLink()) return p;
  }
  return null;
}

/**
 * Compares the run's files with the clone's tracked files at its checked-out commit. kept
 * holds the unchanged symlinks; they are not deleted. Throws a RefusedError for a file below a
 * symlink of the clone, for a file that replaces one, and for a tracked run file that is no
 * longer a regular file with one link.
 */
export async function diffTrees(sh: Sh, clone: string, files: Map<string, string>, kept: Set<string> = new Set()): Promise<Change> {
  const tracked = new Set((await sh`git -C ${clone} ls-files -z`).stdout.split("\0").filter(Boolean));
  const changed: string[] = [], newFiles: string[] = [];
  for (const rel of files.keys()) {
    // Never read or write through a symlink in the clone.
    const parent = await linkedParent(clone, rel);
    if (parent) throw new RefusedError(refusal("symlink", `it is below ${parent}, a symlink at the start commit`, FIX.symlink, rel));
    if ((await lstat(join(clone, rel)).catch(() => null))?.isSymbolicLink())
      throw new RefusedError(refusal("symlink", "it replaces a symlink", FIX.symlink, rel));
    if (!tracked.has(rel)) { newFiles.push(rel); continue; }
    // Only a changed file keeps its content: refuse scans it, and applyChange writes it.
    const [a, b] = await Promise.all([runFile(files, rel, false), readFile(join(clone, rel))]);
    if (!a.equals(b)) {
      changed.push(rel);
      if (!contents.has(files)) contents.set(files, new Map());
      contents.get(files)!.set(rel, a);
    }
  }
  const deleted = [...tracked].filter(p => !files.has(p) && !kept.has(p));
  // New files that the repository's .gitignore (at the commit, not the run's copy) ignores, such as bin/.
  let ignored: string[] = [];
  if (newFiles.length) {
    // One path per line: walk refuses names with control characters, so no name holds a newline.
    const r = await sh.try`git -C ${clone} -c core.quotePath=false check-ignore -- ${newFiles}`;
    ignored = r.stdout.split("\n").filter(Boolean);
  }
  const added = newFiles.filter(p => !ignored.includes(p));
  return { changed: changed.sort(), added: added.sort(), deleted: deleted.sort(), ignored };
}

// ------------------------------------------------------------------ refuse

/**
 * Returns the first reason that the change is refused, or null. base reads a path's content at
 * the start commit. A line that the base file already has is not a new secret. A refusal never
 * holds the text of a line.
 */
export async function refuse(ch: Change, files: Map<string, string>, base: (p: string) => Promise<string>, policy?: TreePolicy): Promise<Refusal | null> {
  const pol = resolvePolicy(policy);
  const all = [...ch.changed, ...ch.added, ...ch.deleted];
  if (all.length > pol.limits.files)
    return refusal("too-many-files", `${all.length} files change; the limit is ${pol.limits.files}`, `Change at most ${pol.limits.files} files.`);
  for (const p of all) {
    const d = pol.deny.find(x => x.re.test(p));
    const why = d ? d.why : pol.allow && !pol.allow.some(re => re.test(p)) ? "not in the paths that this job allows" : null;
    if (why) return refusal("forbidden-path", `it is in a path that a run may not change (${why})`, FIX.forbidden, p);
  }
  let total = 0;
  for (const p of [...ch.changed, ...ch.added]) {
    let buf: Buffer;
    try {
      buf = await runFile(files, p);
    } catch (e) {
      if (e instanceof RefusedError) return e.refusal;
      throw e;
    }
    if (buf.length > pol.limits.file)
      return refusal("file-too-large", `the file is ${buf.length} bytes; the limit is ${pol.limits.file}`, `Make the file smaller than ${pol.limits.file} bytes, or remove it.`, p);
    total += buf.length;
    if (total > pol.limits.total)
      return refusal("change-too-large", `the change is more than ${pol.limits.total} bytes`, "Change fewer bytes in total.");
    if (buf.includes(0)) return refusal("not-text", "the file is not text", FIX.notText, p);
    const old = new Set(ch.changed.includes(p) ? (await base(p)).split("\n") : []);
    const lines = buf.toString("utf8").split("\n");
    for (let i = 0; i < lines.length; i++) {
      if (old.has(lines[i])) continue;
      if (pol.secrets.some(re => re.test(lines[i]))) return refusal("secret", "the line looks like a secret", FIX.secret, p, i + 1);
    }
  }
  return null;
}

// ------------------------------------------------------------------ checkRunTree, applyChange, commitRunTree

/**
 * Runs walk, keptLinks, diffTrees, and refuse, in that order, on the run's folder src and the
 * caller's clone. A RefusedError from any step becomes { refused, refusal }, and refused is
 * refusalText(refusal). Any other error is thrown. It does not clone, write, or run a git write
 * command. The caller has made clone and has checked out the start commit. base reads a path's
 * content at the start commit.
 */
export async function checkRunTree(o: {
  sh: Sh; clone: string; src: string; label: string; base: (p: string) => Promise<string>; policy?: TreePolicy;
}): Promise<{ change: Change; files: Map<string, string> } | { refused: string; refusal: Refusal }> {
  const pol = resolvePolicy(o.policy);
  try {
    const links = new Map<string, string>();
    const files = await walk(o.src, links, o.label, pol.limits.walk);
    const kept = await keptLinks(o.clone, links);
    const change = await diffTrees(o.sh, o.clone, files, kept);
    const r = await refuse(change, files, o.base, o.policy);
    if (r) return { refused: refusalText(r), refusal: r };
    return { change, files };
  } catch (e) {
    if (e instanceof RefusedError) return { refused: e.message, refusal: e.refusal };
    throw e;
  }
}

/** Writes the changed and added files into the clone c, and removes the deleted ones with git rm. */
export async function applyChange(sh: Sh, c: string, files: Map<string, string>, ch: { changed: string[]; added: string[]; deleted: string[] }): Promise<void> {
  for (const p of [...ch.changed, ...ch.added]) {
    await mkdir(dirname(join(c, p)), { recursive: true });
    await writeFile(join(c, p), await runFile(files, p));
  }
  if (ch.deleted.length) await sh`git -C ${c} rm --quiet -- ${ch.deleted}`;
}

/**
 * Commits the files that a run changed in src to branch, from base, in a new clone at
 * <dir>/<name>, and pushes the branch with --force. Applies checkRunTree, and never runs git in
 * src. Returns the change, or a refusal and no push. refused has no "refused: " start and no
 * end period, so that a caller can put it in a sentence. The branch must belong to the job.
 */
export async function commitRunTree(o: {
  sh: Sh; vars: { repo: string; clone: string; remote?: string }; dir: string; name: string;
  src: string; label: string; base: string; branch: string; title: string; policy?: TreePolicy;
}): Promise<{ change: Change } | { refused: string; refusal: Refusal }> {
  const { sh } = o;
  resolvePolicy(o.policy);
  const c = join(o.dir, o.name);
  await rm(c, { recursive: true, force: true });
  try {
    await sh`git clone --quiet --shared --no-checkout ${o.vars.clone} ${c}`;
    await sh`git -C ${c} checkout --quiet -B ${o.branch} ${o.base}`;
    const r = await checkRunTree({ sh, clone: c, src: o.src, label: o.label, base: p => readFile(join(c, p), "utf8"), policy: o.policy });
    if ("refused" in r) return { refused: r.refused.replace(/^refused: /, "").replace(/\.$/, ""), refusal: r.refusal };
    const ch = r.change;
    if (ch.changed.length + ch.added.length + ch.deleted.length === 0) return { change: ch };
    await applyChange(sh, c, r.files, ch);
    await sh`git -C ${c} add -A`;
    // No signing: the daemon has no SSH or GPG agent, and the commit is the job's, not yours.
    await sh`git -C ${c} ${CUE_IDENTITY} commit --quiet -m ${o.title}`;
    await sh`git -C ${c} ${HELPER} push --quiet --force ${remoteOf(o.vars)} ${`HEAD:refs/heads/${o.branch}`}`;
    return { change: ch };
  } finally {
    await rm(c, { recursive: true, force: true });
  }
}
