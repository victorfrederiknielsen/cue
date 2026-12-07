// Runs the docs-links and docs-drift gates against the fixture repository of TestGapGates.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdir, readFile } from "node:fs/promises";
import { join } from "node:path";
import { run } from "./.cue/gate.ts";
import dl from "./docs-links.gate.ts";
import dd from "./docs-drift.gate.ts";

const E = process.env as Record<string, string>;
const base = { src: E.SRC, branch: "main", unit: "app", marks: join(E.ITEMS, "marks.json") };
const lv = { ...base, docs: "guide/**/*.md", summary: "guide/SUMMARY.md" };
const dv = { ...base, docs: "docs/**", code: "src/**" };

test("docs-links reports the problems of the head once", async () => {
  const out = await run(dl, "check", { vars: lv, cursor: null });
  // The first check reads the head, D, which has one broken link and one unlisted page.
  assert.equal(out.items.length, 1);
  assert.equal(out.items[0].data.broken, 1);
  assert.equal(out.items[0].data.unlisted, 1);
  const same = await run(dl, "check", { vars: lv, cursor: { head: E.COMMIT_D } });
  assert.deepEqual(same.items, []);
  const quiet = await run(dl, "check", { vars: lv, cursor: { head: E.COMMIT_B } });
  assert.deepEqual(quiet.items.map(i => i.id), ["links:app:" + E.COMMIT_D.slice(0, 12)]);
});

test("docs-links skips a range that changes no doc page", async () => {
  const out = await run(dl, "check", { vars: lv, cursor: { head: E.COMMIT_B }, open: [] });
  assert.equal(out.items.length, 1);
  const none = await run(dl, "check", { vars: { ...lv, docs: "nothing/**/*.md", summary: "nothing/SUMMARY.md" }, cursor: { head: E.COMMIT_A } });
  assert.deepEqual(none.items, []);
});

test("docs-links prepare lists each problem and leaves out external links and anchors", async () => {
  const dir = join(E.ITEMS, "dl");
  await mkdir(join(dir, "out"), { recursive: true });
  const item = { id: "links:app:x", uid: "i1", gen: 1, key: "app", data: { commit: E.COMMIT_D, unit: "app", broken: 1, unlisted: 1 } };
  const res = await run(dl, "prepare", { vars: lv, item, dir });
  const lines = (await readFile(join(dir, res.prepared.problems as string), "utf8")).trim().split("\n");
  assert.deepEqual(lines.sort(), ["broken guide/new.md:3 old.md", "unlisted guide/new.md"]);
});

test("docs-drift reports a code change with the docs, and skips a range without code", async () => {
  const out = await run(dd, "check", { vars: dv, cursor: { head: E.COMMIT_A } });
  assert.equal(out.items.length, 1);
  assert.equal(out.items[0].data.files, 2, "B changes a.ts and its test, C changes a.ts");
  assert.equal(out.items[0].data.from, E.COMMIT_A);
  const none = await run(dd, "check", { vars: dv, cursor: { head: E.COMMIT_C } });
  assert.deepEqual(none.items, [], "D changes the spec and a secret file, and no code");

  const dir = join(E.ITEMS, "dd");
  await mkdir(join(dir, "out"), { recursive: true });
  const item = { id: "drift:app:x", uid: "i2", gen: 1, key: "app", data: { from: E.COMMIT_A, to: E.COMMIT_D, files: 1, unit: "app" } };
  const res = await run(dd, "prepare", { vars: dv, item, dir });
  const diff = await readFile(join(dir, res.prepared.diff as string), "utf8");
  assert.match(diff, /\+export const a = 3;/);
  assert.doesNotMatch(diff, /TOKEN/);
  assert.equal(await readFile(join(res.prepared.tree as string, "docs/spec.md"), "utf8"), "# Spec\n\nThe a value is 3.\n");
});
