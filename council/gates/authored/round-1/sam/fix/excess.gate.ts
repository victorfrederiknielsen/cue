import { gate, t } from "./.cue/gate.ts";
export default gate({
  data: t.object({ run_id: t.integer() }),
  check() {
    return { items: [{ id: "x", title: "x", data: { runid: 1 } }] };   // typo in a field name
  },
});
