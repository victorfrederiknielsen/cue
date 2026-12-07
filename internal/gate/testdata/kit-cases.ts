// Writes kit-cases.json: schemas from the kit, values, and the kit's verdict on each.
// Run from this folder: node kit-cases.ts > kit-cases.json
import { t } from "../kit/gate.ts";

const types: Record<string, any> = {
  scalars: t.object({ s: t.string(), i: t.integer(), n: t.number(), b: t.boolean(), o: t.string().optional() }),
  nullable: t.object({ e: t.enum("a", "b").nullable(), s: t.string().nullable() }),
  arrays: t.object({ xs: t.array(t.object({ id: t.integer() })) }),
  record: t.record(t.object({ url: t.string() })),
  union: t.union("kind", {
    review: t.object({ url: t.string(), slack_ts: t.string() }).doc("a PR"),
    rereview: t.object({ url: t.string(), reason: t.enum("re-requested", "reply") }),
  }),
  nullunion: t.union("k", { a: t.object({ x: t.integer() }) }).nullable(),
  file: t.object({ f: t.file() }),
};
const values: [string, unknown][] = [
  ["scalars", { s: "x", i: 1, n: 1.5, b: true }],
  ["scalars", { s: "x", i: 1.5, n: 1, b: true }],
  ["scalars", { s: 1, i: 1, n: 1, b: true }],
  ["scalars", { s: "x", i: 1, n: 1, b: "yes" }],
  ["scalars", { s: "x", i: 1, n: 1 }],
  ["scalars", { s: "x", i: 1, n: 1, b: false, extra: 1 }],
  ["scalars", { s: "x", i: 1, n: 1, b: false, o: "y" }],
  ["scalars", [1]],
  ["nullable", { e: null, s: null }],
  ["nullable", { e: "a", s: "x" }],
  ["nullable", { e: "c", s: "x" }],
  ["arrays", { xs: [{ id: 1 }, { id: "2" }] }],
  ["arrays", { xs: [] }],
  ["arrays", { xs: {} }],
  ["record", { a: { url: "u" }, "b c": { url: "v" } }],
  ["record", { a: { url: 1 } }],
  ["union", { kind: "review", url: "u", slack_ts: "1" }],
  ["union", { kind: "revew", url: "u" }],
  ["union", { kind: "rereview", url: "u", reason: "other" }],
  ["union", { kind: "review", url: "u", slack_ts: "1", reason: "reply" }],
  ["union", { url: "u" }],
  ["union", "x"],
  ["nullunion", null],
  ["nullunion", { k: "a", x: 1 }],
  ["nullunion", { k: "a", x: "1" }],
  ["file", { f: "diff.patch" }],
  ["file", { f: "../x" }],
  ["file", { f: "/etc/hosts" }],
  ["file", { f: 3 }],
];
const out = {
  schemas: Object.fromEntries(Object.entries(types).map(([k, v]) => [k, v.json])),
  cases: values.map(([schema, value]) => ({ schema, value, error: types[schema].test(value, "v") })),
};
console.log(JSON.stringify(out, null, 1));
