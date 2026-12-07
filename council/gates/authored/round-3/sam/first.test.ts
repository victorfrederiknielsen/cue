import { test } from "node:test";
import assert from "node:assert/strict";
import { run, fake } from "./.cue/gate.ts";
import g from "./first.gate.ts";

test("one PR gives one item", async () => {
  const sh = fake.sh({ "gh pr list": [{ url: "https://github.com/a/b/pull/1", title: "Fix" }] });
  const out = await run(g, "check", {}, { sh });
  assert.deepEqual(out.items.map(i => i.data.url), ["https://github.com/a/b/pull/1"]);
});

test("round 1 gaps: vars on a gate with no vars, prepare on a gate with no prepare", async () => {
  // @ts-expect-error  vars on a gate with no vars
  await run(g, "check", { vars: { x: 1 } }, { sh: fake.sh({ "gh pr list": [] }) }).catch(() => {});
  // @ts-expect-error  prepare on a gate with no prepare hook
  await assert.rejects(run(g, "prepare", { item: { id: "a", data: { url: "u" } } }), /no prepare hook/);
});
