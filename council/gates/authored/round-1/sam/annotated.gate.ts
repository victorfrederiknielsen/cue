import { gate, t } from "./.cue/gate.ts";
export default gate({
  data: t.object({ kind: t.enum("review", "rereview"), n: t.integer() }),
  check() { return { items: [{ id: "x", title: "x", data: { kind: "review" as const, n: 1 } }] }; },
});
