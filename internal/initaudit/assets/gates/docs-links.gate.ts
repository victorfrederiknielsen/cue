// Written by cue init (recipe docs-links). When the docs change on the branch, it finds
// internal links that point to no file, and pages that the summary does not list. It finds
// them without a model; the run proposes the fixes.
import { writeFile } from "node:fs/promises";
import { join, posix } from "node:path";
import { gate, t, type Sh } from "./.cue/gate.ts";
import { extract, listFiles } from "./init-lib.ts";

// The most problems that one item lists. The rest are counted.
const MAX_PROBLEMS = 200;

export default gate({
  vars: t.object({
    src: t.string().doc("the git folder that cue reads: your clone, or cue's mirror of it"),
    branch: t.string().doc("the branch to watch"),
    unit: t.string().doc("the unit that the docs belong to"),
    docs: t.string().doc("a glob of the doc pages, for example docs/**/*.md"),
    summary: t.string().doc("the table of contents, for example docs/SUMMARY.md"),
    marks: t.string().doc("the deploy marks file of the repository"),
  }),
  cursor: t.object({ head: t.string().doc("the last commit of the branch that the gate read") }),
  data: t.object({
    commit: t.string().doc("the commit of the branch that the gate checked"),
    unit: t.string().doc("the unit"),
    broken: t.integer().doc("the number of links that point to no file"),
    unlisted: t.integer().doc("the number of pages that the summary does not list"),
  }),
  prepared: t.object({
    problems: t.file().doc("each problem on one line: the page, the line, and the link or the page"),
    tree: t.string().doc("a folder with the doc pages at the commit"),
  }),
}).hooks({
  async check({ vars, cursor, sh, item }) {
    const head = (await sh`git -C ${vars.src} rev-parse --verify ${"refs/heads/" + vars.branch}`).stdout.trim();
    if (cursor?.head === head) return { cursor };
    if (cursor) {
      const diff = await sh.try`git -C ${vars.src} diff --name-only ${cursor.head} ${head} -- ${":(glob)" + vars.docs} ${vars.summary}`;
      if (diff.code === 0 && diff.lines().length === 0) return { cursor: { head } };
    }
    const found = await problems(sh, vars, head);
    const broken = found.filter(p => p.startsWith("broken")).length;
    const unlisted = found.length - broken;
    if (found.length === 0) return { cursor: { head }, summary: "no problems" };
    return {
      items: [item({ id: `links:${vars.unit}:${head.slice(0, 12)}`, key: vars.unit, title: `${broken} broken links, ${unlisted} unlisted pages`,
        data: { commit: head, unit: vars.unit, broken, unlisted } })],
      cursor: { head },
      summary: `${broken} broken, ${unlisted} unlisted`,
    };
  },

  async prepare({ vars, item, dir, sh }) {
    const found = await problems(sh, vars, item.data.commit);
    const shown = found.slice(0, MAX_PROBLEMS);
    if (found.length > MAX_PROBLEMS) shown.push(`and ${found.length - MAX_PROBLEMS} more`);
    await writeFile(join(dir, "problems.txt"), shown.join("\n") + "\n");
    const tree = join(dir, "tree");
    await extract(sh, vars.src, item.data.commit, [vars.docs, vars.summary], tree);
    return { problems: "problems.txt", tree };
  },
});

type Vars = { src: string; docs: string; summary: string };

// problems lists the broken internal links of the doc pages at commit, and the pages that
// the summary does not list. A link with a scheme, an anchor alone, or a mail address is
// not internal.
async function problems(sh: Sh, vars: Vars, commit: string): Promise<string[]> {
  const all = new Set((await sh`git -C ${vars.src} ls-tree -r --name-only ${commit}`).lines());
  const pages = (await listFiles(sh, vars.src, commit, [vars.docs])).filter(p => p.endsWith(".md"));
  const out: string[] = [];
  const linked = new Set<string>();
  const link = /\]\(([^)\s]+)(?:\s+"[^"]*")?\)/g;
  for (const page of [...pages, ...(all.has(vars.summary) ? [vars.summary] : [])]) {
    const text = (await sh`git -C ${vars.src} show ${commit + ":" + page}`).stdout;
    text.split("\n").forEach((line, i) => {
      for (const m of line.matchAll(link)) {
        const target = m[1];
        if (/^[a-z][a-z0-9+.-]*:/i.test(target) || target.startsWith("#")) continue;
        const path = decodeURIComponent(target.split("#")[0]);
        const resolved = path.startsWith("/") ? path.slice(1) : posix.normalize(posix.join(posix.dirname(page), path));
        if (page === vars.summary) linked.add(resolved);
        if (!all.has(resolved) && !all.has(posix.join(resolved, "README.md"))) out.push(`broken ${page}:${i + 1} ${target}`);
      }
    });
  }
  if (all.has(vars.summary)) {
    for (const p of pages) {
      if (p !== vars.summary && !linked.has(p)) out.push(`unlisted ${p}`);
    }
  }
  return out;
}
