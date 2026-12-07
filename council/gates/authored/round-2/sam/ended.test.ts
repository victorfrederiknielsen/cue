import { test } from "node:test";
import { gate, t, run } from "./.cue/gate.ts";
test("ended and prepare with old data", async () => {
  const g = gate({ data: t.object({ repo: t.string() }), prepared: t.object({ wt: t.string() }), check: () => ({}), prepare: () => ({ wt: "x" }), ended: () => {} });
  await run(g, "ended", { item: { id: "i", data: { url: "old" } as any }, reason: "done" }).catch(e => console.log("ended old data:", e.message));
  await run(g, "check", { open: [{ id: "s", data: { repo: "r" }, prepared: { wt: 5 } as any }] }).catch(e => console.log("check open bad prepared:", e.message));
});
