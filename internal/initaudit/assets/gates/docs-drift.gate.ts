// Written by cue init (recipe docs-drift). When code reaches the branch, it gives each run
// the diff of that code and the doc pages, so the run can list the pages that the change
// makes stale.
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";
import { DENY, extract } from "./init-lib.ts";

// The largest diff, in bytes, that a run gets. A longer diff is cut, and the run is told.
const MAX_DIFF = 200_000;

const only = (glob: string) => [":(glob)" + glob, ...DENY.map(g => ":(exclude,glob)" + g)];

export default gate({
  vars: t.object({
    src: t.string().doc("the git folder that cue reads: your clone, or cue's mirror of it"),
    branch: t.string().doc("the branch to watch"),
    unit: t.string().doc("the unit"),
    docs: t.string().doc("a glob of the doc pages"),
    code: t.string().doc("a glob of the code that the docs describe"),
    marks: t.string().doc("the deploy marks file of the repository"),
  }),
  cursor: t.object({ head: t.string().doc("the last commit of the branch that the gate read") }),
  data: t.object({
    from: t.string().doc("the commit before the change"),
    to: t.string().doc("the last commit of the change"),
    files: t.integer().doc("the number of code files that changed"),
    unit: t.string().doc("the unit"),
  }),
  prepared: t.object({
    diff: t.file().doc("the diff of the code from the commit before to the last commit, cut at 200 KB"),
    tree: t.string().doc("a folder with the doc pages at the last commit"),
  }),
}).hooks({
  async check({ vars, cursor, sh, item }) {
    const head = (await sh`git -C ${vars.src} rev-parse --verify ${"refs/heads/" + vars.branch}`).stdout.trim();
    if (!cursor) return { cursor: { head }, summary: "starts at " + head.slice(0, 7) };
    if (cursor.head === head) return { cursor };
    const diff = await sh.try`git -C ${vars.src} diff --name-only ${cursor.head} ${head} -- ${only(vars.code)}`;
    if (diff.code !== 0) return { cursor: { head }, summary: "the branch was rewritten; starts again at " + head.slice(0, 7) };
    const files = diff.lines();
    if (files.length === 0) return { cursor: { head }, summary: "no code changed" };
    return {
      items: [item({ id: `drift:${vars.unit}:${head.slice(0, 12)}`, key: vars.unit, title: `${files.length} code files changed up to ${head.slice(0, 7)}`,
        data: { from: cursor.head, to: head, files: files.length, unit: vars.unit } })],
      cursor: { head },
      summary: `${files.length} code files changed`,
    };
  },

  async prepare({ vars, item, dir, sh }) {
    const out = (await sh`git -C ${vars.src} diff ${item.data.from} ${item.data.to} -- ${only(vars.code)}`).stdout;
    const body = out.length > MAX_DIFF ? out.slice(0, MAX_DIFF) + "\n[cut at 200 KB]\n" : out;
    await writeFile(join(dir, "diff.patch"), body);
    const tree = join(dir, "tree");
    await extract(sh, vars.src, item.data.to, [vars.docs], tree);
    return { diff: "diff.patch", tree };
  },
});
