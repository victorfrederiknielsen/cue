// Written by cue init (recipe test-gap). It finds commits on the branch that change code
// and no tests, and gives each run that commit's diff.
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";
import { DENY } from "./init-lib.ts";

// The largest diff, in bytes, that a run gets. A longer diff is cut, and the run is told.
const MAX_DIFF = 200_000;

// The pathspecs of the unit's files without the files that never enter an item folder.
const only = (glob: string) => [":(glob)" + glob, ...DENY.map(g => ":(exclude,glob)" + g)];

export default gate({
  vars: t.object({
    src: t.string().doc("the git folder that cue reads: your clone, or cue's mirror of it"),
    branch: t.string().doc("the branch to watch"),
    unit: t.string().doc("the unit"),
    code: t.string().doc("a glob of the unit's code"),
    tests: t.string().doc("a glob of the unit's tests"),
    marks: t.string().doc("the deploy marks file of the repository"),
  }),
  cursor: t.object({ head: t.string().doc("the last commit of the branch that the gate read") }),
  data: t.object({
    commit: t.string().doc("the commit that changes code and no tests"),
    subject: t.string().doc("the commit's subject line, as git reports it"),
    unit: t.string().doc("the unit"),
  }),
  prepared: t.object({
    diff: t.file().doc("the commit's diff of the unit's code, cut at 200 KB"),
  }),
}).hooks({
  async check({ vars, cursor, sh, item }) {
    const head = (await sh`git -C ${vars.src} rev-parse --verify ${"refs/heads/" + vars.branch}`).stdout.trim();
    if (!cursor) return { cursor: { head }, summary: "starts at " + head.slice(0, 7) };
    if (cursor.head === head) return { cursor };
    const log = await sh.try`git -C ${vars.src} rev-list --no-merges --reverse ${cursor.head + ".." + head}`;
    if (log.code !== 0) return { cursor: { head }, summary: "the branch was rewritten; starts again at " + head.slice(0, 7) };
    const items = [];
    for (const sha of log.lines()) {
      const code = (await sh`git -C ${vars.src} diff-tree --no-commit-id --name-only -r ${sha} -- ${only(vars.code)}`).lines();
      if (code.length === 0) continue;
      const tests = (await sh`git -C ${vars.src} diff-tree --no-commit-id --name-only -r ${sha} -- ${only(vars.tests)}`).lines();
      if (tests.length > 0) continue;
      const subject = (await sh`git -C ${vars.src} log -1 --format=%s ${sha}`).stdout.trim().slice(0, 120);
      items.push(item({ id: `test-gap:${vars.unit}:${sha.slice(0, 12)}`, key: vars.unit, title: subject, data: { commit: sha, subject, unit: vars.unit } }));
    }
    return { items, cursor: { head }, summary: `${items.length} without tests` };
  },

  async prepare({ vars, item, dir, sh }) {
    const out = (await sh`git -C ${vars.src} show --format=%H%n%an%n%s%n --patch ${item.data.commit} -- ${only(vars.code)}`).stdout;
    const body = out.length > MAX_DIFF ? out.slice(0, MAX_DIFF) + "\n[cut at 200 KB]\n" : out;
    await writeFile(join(dir, "diff.patch"), body);
    return { diff: "diff.patch" };
  },
});
