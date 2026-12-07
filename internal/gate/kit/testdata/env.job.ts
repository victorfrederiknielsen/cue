import { job, t } from "./.cue/gate.ts";

// A job source whose hook reads the env object in several ways. vars.probe picks the way.
export default job({
  version: 1,
  skill: "x",
  gate: { file: "env.job.ts" },
  env: ["CUE_DEV_TOKEN", "UNSET_ONE"],
  vars: { type: t.object({ probe: t.string() }), value: { probe: "CUE_DEV_TOKEN" } },
  data: t.object({}),
}).hooks({
  async check({ vars, env }) {
    const e = env as Record<string, string>;
    if (vars.probe === "safe") {
      const awaited = await Promise.resolve(env);
      return { summary: JSON.stringify({
        keys: Object.keys(e), json: JSON.stringify(e), inList: "CUE_DEV_TOKEN" in e, inOther: "PATH" in e,
        unset: e.UNSET_ONE ?? null, symbol: String(e[Symbol.iterator as unknown as string]), awaited: awaited === env,
      }) };
    }
    return { summary: String(e[vars.probe]) };
  },
});
