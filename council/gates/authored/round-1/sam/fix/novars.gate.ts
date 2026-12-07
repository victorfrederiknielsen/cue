import { gate, t } from "./.cue/gate.ts";
export default gate({
  data: t.object({ n: t.integer() }),
  check({ vars, cursor }) {
    const r: string = vars.repo;           // no vars declared: should fail
    return { items: [], cursor: { since: "x" } };   // no cursor declared: should fail
  },
});
