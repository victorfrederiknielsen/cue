import { job, t } from "./.cue/gate.ts";

// job() with no .hooks(): the form for a job whose gate is another file.
export default job({
  version: 1,
  skill: "x",
  gate: { file: "ci.gate.ts" },
  env: ["CUE_DEV_TOKEN"],
  vars: { type: t.object({ repos: t.array(t.string()) }), value: { repos: ["acme/web"] } },
});
