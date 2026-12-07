// Written by cue init (recipe release-brief). It makes one item when you run the job, with
// the changes of the unit since its deploy mark.
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";
import { extract, readMarks, recordMark } from "./init-lib.ts";

export default gate({
  vars: t.object({
    src: t.string().doc("the git folder that cue reads: your clone, or cue's mirror of it"),
    branch: t.string().doc("the branch that production deploys from"),
    unit: t.string().doc("the unit"),
    paths: t.string().doc("a glob of the unit's files"),
    deploy: t.string().doc("the file that deploys the unit"),
    marks: t.string().doc("the deploy marks file of the repository"),
  }),
  data: t.object({
    commit: t.string().doc("the commit of the branch that the brief describes"),
    since: t.string().doc("the unit's deploy mark, or empty when there is none"),
    unit: t.string().doc("the unit"),
  }),
  prepared: t.object({
    tree: t.string().doc("a folder with the unit's files at the commit, and the deploy file"),
    log: t.file().doc("the commits that changed the unit since the deploy mark, newest first"),
    changes: t.file().doc("the files that changed since the deploy mark, with counts"),
  }),
}).hooks({
  async check({ vars, trigger, sh, item }) {
    if (trigger.kind !== "manual") return {};
    const head = (await sh`git -C ${vars.src} rev-parse --verify ${"refs/heads/" + vars.branch}`).stdout.trim();
    const since = (await readMarks(vars.marks))[vars.unit]?.commit ?? "";
    const from = since ? since.slice(0, 7) : "the start";
    return { items: [item({ id: `brief:${vars.unit}:${head.slice(0, 12)}`, key: vars.unit, title: `${vars.unit} since ${from}`, data: { commit: head, since, unit: vars.unit } })] };
  },

  async prepare({ vars, item, dir, sh }) {
    const d = item.data;
    const tree = join(dir, "tree");
    await extract(sh, vars.src, d.commit, [vars.paths, vars.deploy], tree);
    const spec = ":(glob)" + vars.paths;
    const log = d.since
      ? await sh.try`git -C ${vars.src} log --format=%h%x09%ad%x09%s --date=short ${d.since + ".." + d.commit} -- ${spec}`
      : await sh.try`git -C ${vars.src} log --format=%h%x09%ad%x09%s --date=short --max-count=50 ${d.commit} -- ${spec}`;
    const changes = d.since
      ? await sh.try`git -C ${vars.src} diff --stat=120 ${d.since} ${d.commit} -- ${spec}`
      : { stdout: "no deploy mark: run cue mark deployed to set one\n" };
    await writeFile(join(dir, "log.txt"), log.stdout);
    await writeFile(join(dir, "changes.txt"), changes.stdout);
    return { tree, log: "log.txt", changes: "changes.txt" };
  },

  async ended({ vars, dir, reason }) {
    await recordMark(vars.marks, vars.unit, dir, reason);
  },
});
