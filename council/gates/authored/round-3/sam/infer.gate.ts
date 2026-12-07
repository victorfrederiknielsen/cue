import { gate, t } from "./.cue/gate.ts";

const data = t.union("kind", {
  review: t.object({ url: t.string(), reason: t.enum("posted", "mentioned") }),
  rereview: t.object({ url: t.string(), prior: t.string() }),
});
const g = gate({ data, cursor: t.object({ since: t.string() }) });

// Round 2's four forms that failed. Each must compile now.
export const f1 = g.hooks({ async check() {                     // 1. block body, async
  return { items: [{ id: "a", title: "a", data: { kind: "review", url: "u", reason: "posted" } }] };
} });
export const f2 = g.hooks({ check: () => ({                     // 2. expression body, sync
  items: [{ id: "a", title: "a", data: { kind: "rereview", url: "u", prior: "p" } }] }) });
export const f3 = g.hooks({ check({ item }) {                   // 3. mixed with item()
  return { items: [item({ id: "a", title: "a", data: { kind: "review", url: "u", reason: "posted" } }),
                   { id: "b", title: "b", data: { kind: "rereview", url: "u", prior: "p" } }] };
} });
const plain = gate({ data: t.object({ reason: t.enum("posted", "mentioned") }) });
export const f4 = plain.hooks({ check: () => ({ items: [{ id: "a", title: "a", data: { reason: "posted" } }] }) });  // 4. no union

// More forms an agent writes.
export const f5 = g.hooks({ async check({ open }) {            // 5. map over open
  return { items: open.map(o => ({ id: o.id, title: "t", data: o.data })), cursor: { since: "1" } };
} });
export const f6 = g.hooks({ async check() {                     // 6. map to fresh literals: does it widen?
  return { items: ["a", "b"].map(id => ({ id, title: id, data: { kind: "review" as const, url: id, reason: "posted" as const } })) };
} });
export const f7 = g.hooks({ async check() {                     // 7. the same map, without `as const`
  // @ts-expect-error  the map callback has no context; "review" widens to string
  return { items: ["a", "b"].map(id => ({ id, title: id, data: { kind: "review", url: id, reason: "posted" } })) };
} });
export const f8 = g.hooks({ async check({ item }) {             // 8. map with item(): the fix for 7
  return { items: ["a", "b"].map(id => item({ id, title: id, data: { kind: "review", url: id, reason: "posted" } })) };
} });
export const f9 = g.hooks({ async check() {                     // 9. a local array without item()
  const items = [];
  items.push({ id: "a", title: "a", data: { kind: "review", url: "u", reason: "posted" } });
  // @ts-expect-error  an evolving array has no context; it widens
  return { items };
} });
export const f10 = g.hooks({ async check() {                    // 10. conditional return
  if (Math.random() > 0.5) return {};
  return { items: [{ id: "a", title: "a", data: { kind: "review", url: "u", reason: "mentioned" } }], summary: "s" };
} });

// Wrong code that must fail.
export const w1 = g.hooks({ async check() {
  // @ts-expect-error  wrong enum value in a direct literal
  return { items: [{ id: "a", title: "a", data: { kind: "review", url: "u", reason: "postd" } }] };
} });
export const w2 = g.hooks({ async check({ item }) {
  // @ts-expect-error  wrong tag
  return { items: [item({ id: "a", title: "a", data: { kind: "revew", url: "u", reason: "posted" } })] };
} });
export const w3 = g.hooks({ async check({ item }) {
  // @ts-expect-error  a field of the other variant, through item()
  return { items: [item({ id: "a", title: "a", data: { kind: "review", url: "u", reason: "posted", prior: "p" } })] };
} });
export const w4 = g.hooks({ async check() {
  // @ts-expect-error  a field of the other variant, in a direct literal
  return { items: [{ id: "a", title: "a", data: { kind: "review", url: "u", reason: "posted", prior: "p" } }] };
} });
export const w5 = g.hooks({ check: () => ({
  // @ts-expect-error  wrong cursor
  cursor: { since: 1 } }) });
export const w6 = g.hooks({ check: () => ({}),
  // @ts-expect-error  migrate returns a wrong cursor
  migrate: async () => ({ since: 5 }) });
export const ok_m = g.hooks({ check: () => ({}), migrate: async (old) => (typeof old === "string" ? { since: old } : null) });
