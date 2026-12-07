import { job, t } from "./.cue/gate.ts";

// A fixture for `tsc --noEmit`: TestJobTypesFailTsc expects a type error on each line that ends
// with the word BAD, and on no other line of this file. cue never runs tsc.

const computed: string[] = ["CUE_DEV_TOKEN"];

export const good = job({
  version: 1,
  env: ["CUE_DEV_TOKEN"],
  vars: { type: t.object({ repo: t.string() }), value: { repo: "a" } },
  data: t.object({}),
}).hooks({
  check({ vars, env }) {
    const a: string = vars.repo;
    const b: string = env.CUE_DEV_TOKEN;
    return { summary: a + b };
  },
});

export const outsideTheList = job({
  version: 1,
  env: ["CUE_DEV_TOKEN"],
  data: t.object({}),
}).hooks({
  check({ env }) {
    return { summary: env.CUE_OTHER }; // BAD
  },
});

export const computedList = job({
  version: 1,
  env: computed, // BAD
});
