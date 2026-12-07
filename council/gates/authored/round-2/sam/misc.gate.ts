import { gate, t } from "./.cue/gate.ts";

const data = t.union("kind", {
  review: t.object({ url: t.string() }),
  rereview: t.object({ url: t.string(), prior: t.string() }),
});
const cursor = t.object({ since: t.string() });

// 1. migrate typing
export const m1 = gate({ data, cursor, check: () => ({}),
  migrate: old => (typeof old === "string" ? { since: old } : null) });       // ok
export const m2 = gate({ data, cursor, check: () => ({}),
  // @ts-expect-error  wrong cursor shape from migrate
  migrate: old => ({ since: 5 }) });
export const m3 = gate({ data, check: () => ({}),
  migrate: old => ({ since: "x" }) });  // no cursor declared: C = null. Does this fail?

// 2. stale typing
export const s1 = gate({ data, check: ({ stale }) => {
  for (const s of stale) {
    // @ts-expect-error  stale data is unknown
    s.data.url;
  }
  return { gone: stale.map(s => s.id) };
} });

// 3. item() outside push, and no item() at all
export const i1 = gate({ data, check: ({ item }) => {
  const a = item({ id: "a", title: "a", data: { kind: "review", url: "u" } });
  return { items: [a, { id: "b", title: "b", data: { kind: "rereview", url: "u", prior: "p" } }] };   // direct literal
} });
export const i2 = gate({ data, check: () => {
  const items = [];
  items.push({ id: "a", title: "a", data: { kind: "review", url: "u" } });   // no item(): widens
  return { items };
} });
export const i3 = gate({ data, check: ({ item }) => ({
  // @ts-expect-error  extra key on a variant, in a direct literal
  items: [item({ id: "a", title: "a", data: { kind: "review", url: "u", prior: "p" } })] }) });
export const i4 = gate({ data, check: async ({ item }) => {
  const items = await Promise.all([1, 2].map(async n => item({ id: `${n}`, title: "t", data: { kind: "review", url: "u" } })));
  return { items };
} });

// 4. prepare/ended typing
export const p1 = gate({ data, prepared: t.object({ wt: t.string() }), check: () => ({}),
  // @ts-expect-error  extra key in prepared
  prepare: () => ({ wt: "x", extra: 1 }),
  ended: ({ item, reason }) => { const w: string | undefined = item.prepared?.wt; const r: "done" | "gone" | "dismissed" | "reopened" | "stuck" = reason; } });

// 5. a union variant that is not an object
export const u1 = gate({ data: t.union("kind", { a: t.string() }), check: () => ({}) });
// 6. a variant that declares the tag field itself
export const u2 = gate({ data: t.union("kind", { a: t.object({ kind: t.integer() }) }), check: () => ({}) });
