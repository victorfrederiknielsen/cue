// Written by cue init (recipe migration-pending). It finds migration files that reach the
// branch that production deploys from, and gives each run only the files it reviews.
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";
import { extract, recordMark } from "./init-lib.ts";

export default gate({
  vars: t.object({
    src: t.string().doc("the git folder that cue reads: your clone, or cue's mirror of it"),
    branch: t.string().doc("the branch that production deploys from"),
    unit: t.string().doc("the unit that the migrations belong to"),
    migrations: t.string().doc("a glob of the unit's migration files"),
    apply: t.string().doc("the file that applies migrations to production"),
    also_reads: t.string().optional().doc("a glob of code that uses the same database"),
    marks: t.string().doc("the deploy marks file of the repository"),
  }),
  cursor: t.object({ head: t.string().doc("the last commit of the branch that the gate read") }),
  data: t.object({
    file: t.string().doc("the new migration file, relative to the repository"),
    commit: t.string().doc("the commit of the branch where the gate found the file"),
    unit: t.string().doc("the unit"),
  }),
  prepared: t.object({
    tree: t.string().doc("a folder with the files of the commit that the review needs: the migration, the apply file, and the code that uses the database"),
    files: t.file().doc("the list of files in tree"),
  }),
}).hooks({
  async check({ vars, cursor, sh, item }) {
    const head = (await sh`git -C ${vars.src} rev-parse --verify ${"refs/heads/" + vars.branch}`).stdout.trim();
    if (!cursor) return { cursor: { head }, summary: "starts at " + head.slice(0, 7) };
    if (cursor.head === head) return { cursor };
    const diff = await sh.try`git -C ${vars.src} diff --name-only --diff-filter=A ${cursor.head} ${head} -- ${":(glob)" + vars.migrations}`;
    if (diff.code !== 0) return { cursor: { head }, summary: "the branch was rewritten; starts again at " + head.slice(0, 7) };
    const files = diff.lines();
    return {
      items: files.map(file => item({ id: `migration:${vars.unit}:${file}`, key: vars.unit, title: file, data: { file, commit: head, unit: vars.unit } })),
      cursor: { head },
      summary: `${files.length} new`,
    };
  },

  async prepare({ vars, item, dir, sh }) {
    const tree = join(dir, "tree");
    const globs = [item.data.file, vars.apply, ...(vars.also_reads ? [vars.also_reads] : [])];
    const files = await extract(sh, vars.src, item.data.commit, globs, tree);
    await writeFile(join(dir, "files.txt"), files.join("\n") + "\n");
    return { tree, files: "files.txt" };
  },

  async ended({ vars, dir, reason }) {
    await recordMark(vars.marks, vars.unit, dir, reason);
  },
});
