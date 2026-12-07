import { test } from "node:test";
import assert from "node:assert/strict";
import { run, fake } from "./.cue/gate.ts";
import g from "./ci.gate.ts";

const runs = [
  { databaseId: 9, workflowName: "test", conclusion: "failure", status: "completed", headSha: "abc", url: "u9" },
  { databaseId: 8, workflowName: "lint", conclusion: "success", status: "completed", headSha: "abc", url: "u8" },
];

test("a failing run is an item, a passing workflow is gone", async () => {
  const sh = fake.sh({ "gh run list -R acme/web": runs });
  const out = await run(g, "check", {
    vars: { repos: ["acme/web"] },
    open: [{ id: "ci:acme/web:5", uid: "i1", key: "ci:acme/web", status: "stuck", prepared: null,
             data: { repo: "acme/web", run_id: 5, workflow: "lint", head_sha: "x", url: "u5" } }],
  }, { sh });
  assert.deepEqual(out.items.map(i => i.id), ["ci:acme/web:9"]);
  assert.deepEqual(out.gone, ["ci:acme/web:5"]);
  assert.equal(out.cursor, undefined);
});

test("a wrong var fails with a path", async () => {
  await assert.rejects(run(g, "check", { vars: { repos: "acme/web" } as any }), /vars.repos: expected an array, got "acme\/web"/);
});
