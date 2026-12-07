import { gate, t } from "./.cue/gate.ts";
// the ci.gate.ts style: build items in a local array, then return it
export default gate({
  data: t.object({ kind: t.enum("review", "rereview"), n: t.integer() }),
  check() {
    const items = [];
    items.push({ id: "x", title: "x", data: { kind: "review", n: 1 } });   // a correct value
    return { items };
  },
});
