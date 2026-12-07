import { gate, t } from "./.cue/gate.ts";
export default gate({
  data: t.object({ n: t.integer() }),
  check: () => ({}),
  async prepare({ dir }) { return { log: `${dir}/x` }; },   // no prepared type declared
});
