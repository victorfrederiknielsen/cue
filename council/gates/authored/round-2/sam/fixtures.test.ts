import { test } from "node:test";
import assert from "node:assert/strict";
import { run, fake, gate, t } from "./.cue/gate.ts";
import g from "./union.gate.ts";
import { p1 } from "./misc.gate.ts";

test("typed fixtures", async () => {
  const out = await run(g, "check", { open: [{ id: "o", data: { pr: "x", history: [], reviewers: {} } }] });
  const k: "push" | "comment" | undefined = out.items[0].data.last?.kind;      // typed result
  // @ts-expect-error  wrong fixture data
  await run(g, "check", { open: [{ id: "o", data: { pr: 1, history: [], reviewers: {} } }] });
  // @ts-expect-error  a var on a gate with no vars
  await run(g, "check", { vars: { x: 1 } });
  // @ts-expect-error  unknown status
  await run(g, "check", { open: [{ id: "o", status: "redy", data: { pr: "x", history: [], reviewers: {} } }] });
  await run(g, "check", { cursor: { anything: 1 } });   // cursor is unknown in CheckIn: no error expected
  // @ts-expect-error  prepare on a gate with no prepared type
  await run(g, "prepare", { item: { id: "i", data: { pr: "x", history: [], reviewers: {} } } });
  const p = await run(p1, "prepare", { item: { id: "i", data: { kind: "review", url: "u" } } });
  const wt: string = p.prepared.wt;
  // @ts-expect-error  wrong reason
  await run(p1, "ended", { item: { id: "i", data: { kind: "review", url: "u" } }, reason: "finished" });
});
