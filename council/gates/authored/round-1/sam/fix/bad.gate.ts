import { gate, t } from "./.cue/gate.ts";
export default gate({
  data: t.object({ kind: t.enum("review", "rereview"), n: t.integer() }),
  check({ open, cursor }) {
    const k: "review" | "rereview" = open[0].data.kind;   // ok
    const c: null = cursor;                                // ok: no cursor declared
    return { items: [{ id: "x", title: "x", data: { kind: "revew", n: 1 } }] };   // error expected
  },
});
