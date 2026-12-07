// Runs the spec-gap and test-gap gates against a fixture repository, with real git and no
// daemon. TestGapGates copies this file next to the gates and sets the environment.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdir, readFile } from "node:fs/promises";
import { join } from "node:path";
import { run } from "./.cue/gate.ts";
import sg from "./spec-gap.gate.ts";
import tg from "./test-gap.gate.ts";

const E = process.env as Record<string, string>;
const base = { src: E.SRC, branch: "main", unit: "app", marks: join(E.ITEMS, "marks.json") };
const sv = { ...base, specs: "docs/**", code: "src/**" };
const tv = { ...base, code: "src/**", tests: "src/**/*.test.ts" };

test("spec-gap starts at the head, then reports each changed spec once", async () => {
  const first = await run(sg, "check", { vars: sv, cursor: null });
  assert.deepEqual(first.items, []);
  assert.equal((first.cursor as { head: string }).head, E.COMMIT_D);
  assert.deepEqual((await run(sg, "check", { vars: sv, cursor: { head: E.COMMIT_D } })).items, []);

  const out = await run(sg, "check", { vars: sv, cursor: { head: E.COMMIT_A } });
  assert.deepEqual(out.items.map(i => i.data.spec), ["docs/spec.md"]);
  assert.equal(out.items[0].data.commit, E.COMMIT_D);
});

test("spec-gap starts again when the branch was rewritten", async () => {
  const out = await run(sg, "check", { vars: sv, cursor: { head: "0".repeat(40) } });
  assert.deepEqual(out.items, []);
  assert.match(out.summary ?? "", /rewritten/);
});

test("spec-gap prepare gives the run the spec and the code, and nothing that cue denies", async () => {
  const dir = join(E.ITEMS, "sg");
  await mkdir(join(dir, "out"), { recursive: true });
  const item = { id: "spec:app:docs/spec.md", uid: "i1", gen: 1, key: "app", data: { spec: "docs/spec.md", commit: E.COMMIT_D, unit: "app" } };
  const res = await run(sg, "prepare", { vars: sv, item, dir });
  const files = (await readFile(join(dir, "files.txt"), "utf8")).trim().split("\n");
  assert.deepEqual(files, ["docs/spec.md", "src/a.test.ts", "src/a.ts"]);
  assert.equal(res.prepared.files, "files.txt");
});

test("test-gap reports each commit that changes code and no tests", async () => {
  const first = await run(tg, "check", { vars: tv, cursor: null });
  assert.deepEqual(first.items, []);
  const out = await run(tg, "check", { vars: tv, cursor: { head: E.COMMIT_A } });
  assert.deepEqual(out.items.map(i => i.data.commit), [E.COMMIT_C]);
  assert.equal(out.items[0].data.subject, "change a without a test");
  assert.equal(out.items[0].id, "test-gap:app:" + E.COMMIT_C.slice(0, 12));
});

test("test-gap prepare gives the run the diff of the code only", async () => {
  const dir = join(E.ITEMS, "tg");
  await mkdir(join(dir, "out"), { recursive: true });
  const item = { id: "test-gap:app:x", uid: "i2", gen: 1, key: "app", data: { commit: E.COMMIT_C, subject: "s", unit: "app" } };
  const res = await run(tg, "prepare", { vars: tv, item, dir });
  const diff = await readFile(join(dir, res.prepared.diff as string), "utf8");
  assert.match(diff, /\+export const a = 3;/);
  assert.doesNotMatch(diff, /docs\/spec\.md/);
});

test("test-gap never reports or shows a file that cue denies", async () => {
  const out = await run(tg, "check", { vars: tv, cursor: { head: E.COMMIT_C } });
  assert.deepEqual(out.items, [], "a commit that adds only src/.env changes no code");
  const dir = join(E.ITEMS, "tg-deny");
  await mkdir(join(dir, "out"), { recursive: true });
  const item = { id: "test-gap:app:y", uid: "i3", gen: 1, key: "app", data: { commit: E.COMMIT_D, subject: "s", unit: "app" } };
  const res = await run(tg, "prepare", { vars: tv, item, dir });
  assert.doesNotMatch(await readFile(join(dir, res.prepared.diff as string), "utf8"), /TOKEN/);
});
