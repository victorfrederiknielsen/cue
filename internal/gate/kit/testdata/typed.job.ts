import { writeFileSync } from "node:fs";
import { job, t } from "./.cue/gate.ts";

// A job source with hooks. job.test.ts renders it and runs its gate.
export default job({
  version: 1,
  skill: "x",
  trigger: { every: "3m" },
  policy: { commands: ["ls"] },
  gate: { file: "typed.job.ts", timeout: "1m" },
  env: ["CUE_DEV_TOKEN"],
  vars: { type: t.object({ repo: t.string(), stage: t.string() }), value: { repo: "acme/web", stage: "prd" } },
  data: t.object({ task: t.string() }),
  cursor: t.object({ n: t.integer() }),
}).hooks({
  async check({ vars, env, item }) {
    // A render must never call this hook. MARKER names a file that only a call creates.
    if (process.env.MARKER) writeFileSync(process.env.MARKER, "ran");
    return { items: [item({ id: vars.repo, title: "T " + vars.stage, data: { task: env.CUE_DEV_TOKEN ?? "none" } })], summary: vars.stage };
  },
});
