// Written by cue init. Shared code of the gates that cue init writes. cue init keeps its
// hash and writes it again when cue changes it.
import { lstat, mkdir, readdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { Sh } from "./.cue/gate.ts";
import { github as kitGithub, graphql as kitGraphql } from "./.cue/github.ts";

const API_VERSION = "2022-11-28";

// The files that never enter an item folder: secrets, local state, Claude Code settings.
// cue init writes this list from its own deny list.
export const DENY: string[] = /*DENY*/[];

// extract writes the files of commit that match the globs into dest, leaves out DENY, and
// removes symlinks. It returns the files, relative to dest, sorted.
export async function extract(sh: Sh, src: string, commit: string, globs: string[], dest: string): Promise<string[]> {
  await rm(dest, { recursive: true, force: true });
  await mkdir(dest, { recursive: true });
  const excludes = DENY.map(g => ":(exclude,glob)" + g);
  const tar = dest + ".tar";
  for (const g of globs) {
    // One archive per glob: git refuses a whole archive when one pathspec matches nothing.
    const r = await sh.try`git -C ${src} archive --format=tar -o ${tar} ${commit} -- ${":(glob)" + g} ${excludes}`;
    if (r.code !== 0) continue;
    await sh`tar -xf ${tar} -C ${dest}`;
  }
  await rm(tar, { force: true });
  const files: string[] = [];
  await walk(dest, "", files);
  return files.sort();
}

async function walk(root: string, rel: string, out: string[]): Promise<void> {
  for (const e of await readdir(join(root, rel))) {
    const p = rel ? rel + "/" + e : e;
    const st = await lstat(join(root, p));
    if (st.isSymbolicLink()) await rm(join(root, p), { force: true });
    else if (st.isDirectory()) await walk(root, p, out);
    else if (st.isFile()) out.push(p);
  }
}

// The ID of git's empty tree. A diff from it lists every file of a commit, and, unlike
// ls-tree, it takes glob pathspecs.
const EMPTY_TREE = "4b825dc642cb6eb9a060e54bf8d69288fbee4904";

// listFiles returns the files of commit that match the globs, without DENY, sorted.
export async function listFiles(sh: Sh, src: string, commit: string, globs: string[]): Promise<string[]> {
  const specs = [...globs.map(g => ":(glob)" + g), ...DENY.map(g => ":(exclude,glob)" + g)];
  return (await sh`git -C ${src} diff --name-only --no-renames ${EMPTY_TREE} ${commit} -- ${specs}`).lines().sort();
}

const REPO = /^[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+$/;

// github calls GitHub's API at api.github.com with the GH_READ token, and returns the
// JSON. It reaches no other host. An error names the status, never the reply, so a reply
// cannot carry text into the gate log.
export async function github(fetch: typeof globalThis.fetch, env: Record<string, string>, repo: string, path: string, body?: unknown): Promise<any> {
  if (!REPO.test(repo)) throw new Error(`${JSON.stringify(repo)} is not owner/name`);
  const token = env.GH_READ;
  if (!token) throw new Error("the gate has no GH_READ secret: add it to gate.env and to secrets in config.yaml");
  if (path !== "graphql") {
    // A repo path goes through the kit client, with no redirect.
    const r = await kitGithub<any>(fetch, env, repo, `/${path}`, { method: body === undefined ? "GET" : "POST", body, token, redirect: "error", version: API_VERSION });
    if (r.status < 200 || r.status > 299) throw new Error(`GitHub answered ${r.status} for ${path}`);
    return r.data;
  }
  // The GraphQL route takes only a POST. A call has a body.
  const r = await kitGraphql<any>(fetch, env, body as { query: string; variables?: unknown }, { token, redirect: "error", version: API_VERSION });
  if (r.status < 200 || r.status > 299 || !r.data || typeof r.data !== "object") throw new Error(`GitHub answered ${r.status} for ${path}`);
  if (r.data.errors) throw new Error(`GitHub's GraphQL answer has ${r.data.errors.length} errors`);
  return r.data;
}

// The caps of a ticket's title and body, in code points.
export const MAX_TITLE = 80;
export const MAX_BODY = 4000;

// invisible reports whether a code point changes how text reads without being seen: C0
// and C1 controls, bidi controls, and zero-width characters.
function invisible(c: number): boolean {
  return c < 0x20 || c === 0x7f || (c >= 0x80 && c <= 0x9f) ||
    (c >= 0x202a && c <= 0x202e) || (c >= 0x2066 && c <= 0x2069) || c === 0x200e || c === 0x200f || c === 0x061c ||
    (c >= 0x200b && c <= 0x200d) || c === 0x2060 || c === 0xfeff || c === 0x180e || c === 0x00ad || c === 0xfffd ||
    (c >= 0xd800 && c <= 0xdfff);
}

// cleanText is the gate side of cue's ticket-text filter (initaudit.CleanText in Go): it
// removes invisible characters and caps text at max code points, with "…" at a cut. A
// title keeps no line breaks; a body keeps its newlines.
export function cleanText(s: string, max: number, body: boolean): string {
  let out = "";
  let n = 0;
  let space = false;
  for (const ch of s) {
    const c = ch.codePointAt(0)!;
    let w = ch;
    if (c === 0x0a && body) {
      space = false;
    } else if (c === 0x09 || c === 0x0a || c === 0x0d) {
      if (c === 0x0d && body) continue;
      if (space) continue;
      w = " ";
      space = true;
    } else if (invisible(c)) {
      continue;
    } else {
      space = false;
    }
    if (n === max) return out.replace(/ +$/, "") + "…";
    out += w;
    n++;
  }
  return out;
}

export type Mark = { commit: string; at: string; by: string };

// readMarks reads the deploy marks of the repository, by unit.
export async function readMarks(path: string): Promise<Record<string, Mark>> {
  try {
    return JSON.parse(await readFile(path, "utf8"));
  } catch {
    return {};
  }
}

const SHA = /^[0-9a-f]{40}$/;

// recordMark reads out/mark.json of an item that ended done, and records the commit as the
// unit's deploy mark. The run writes that file after you answer that the work is deployed.
export async function recordMark(marks: string, unit: string, dir: string, reason: string): Promise<void> {
  if (reason !== "done") return;
  let m: { commit?: unknown };
  try {
    m = JSON.parse(await readFile(join(dir, "out", "mark.json"), "utf8"));
  } catch {
    return;
  }
  if (typeof m.commit !== "string" || !SHA.test(m.commit)) return;
  const all = await readMarks(marks);
  all[unit] = { commit: m.commit, at: new Date().toISOString(), by: "inbox" };
  await writeFile(marks + ".tmp", JSON.stringify(all, null, 2) + "\n");
  await rename(marks + ".tmp", marks);
}
