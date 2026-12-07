// Written by cue init (recipe spec-gap). It finds spec files that changed on the branch,
// and gives each run the spec and the code it describes.
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";
import { DENY, extract } from "./init-lib.ts";

export default gate({
  vars: t.object({
    src: t.string().doc("the git folder that cue reads: your clone, or cue's mirror of it"),
    branch: t.string().doc("the branch to watch"),
    unit: t.string().doc("the unit that the specs describe"),
    specs: t.string().doc("a glob of the unit's spec or design files"),
    code: t.string().doc("a glob of the code that the specs describe"),
    marks: t.string().doc("the deploy marks file of the repository"),
  }),
  cursor: t.object({ head: t.string().doc("the last commit of the branch that the gate read") }),
  data: t.object({
    spec: t.string().doc("the spec file that changed, relative to the repository"),
    commit: t.string().doc("the commit of the branch where the gate found the change"),
    unit: t.string().doc("the unit"),
  }),
  prepared: t.object({
    tree: t.string().doc("a folder with the spec and the code it describes, at the commit"),
    files: t.file().doc("the list of files in tree"),
  }),
}).hooks({
  async check({ vars, cursor, sh, item }) {
    const head = (await sh`git -C ${vars.src} rev-parse --verify ${"refs/heads/" + vars.branch}`).stdout.trim();
    if (!cursor) return { cursor: { head }, summary: "starts at " + head.slice(0, 7) };
    if (cursor.head === head) return { cursor };
    const diff = await sh.try`git -C ${vars.src} diff --name-only --diff-filter=AM ${cursor.head} ${head} -- ${":(glob)" + vars.specs} ${DENY.map(g => ":(exclude,glob)" + g)}`;
    if (diff.code !== 0) return { cursor: { head }, summary: "the branch was rewritten; starts again at " + head.slice(0, 7) };
    const specs = diff.lines();
    return {
      items: specs.map(spec => item({ id: `spec:${vars.unit}:${spec}@${head.slice(0, 12)}`, key: vars.unit, title: spec, data: { spec, commit: head, unit: vars.unit } })),
      cursor: { head },
      summary: `${specs.length} changed`,
    };
  },

  async prepare({ vars, item, dir, sh }) {
    const tree = join(dir, "tree");
    const files = await extract(sh, vars.src, item.data.commit, [item.data.spec, vars.code], tree);
    await writeFile(join(dir, "files.txt"), files.join("\n") + "\n");
    return { tree, files: "files.txt" };
  },
});
