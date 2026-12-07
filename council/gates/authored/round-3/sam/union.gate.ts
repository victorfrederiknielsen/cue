import { gate, t, type DataOf } from "./.cue/gate.ts";

// 1. Variant modifiers.
export const vDoc = t.union("kind", { a: t.object({ x: t.string() }).doc("A"), b: t.object({ y: t.integer() }) });
export const vOpt = t.union("kind", { a: t.object({ x: t.string() }).optional(), b: t.object({ y: t.integer() }) });
export const vNull = t.union("kind", { a: t.object({ x: t.string() }).nullable(), b: t.object({ y: t.integer() }) });

const gOpt = gate({ data: vOpt });
export const o1 = gOpt.hooks({ check({ open, item }) {
  for (const o of open) if (o.data.kind === "a") { const x: string = o.data.x; }
  return { items: [item({ id: "a", title: "a", data: { kind: "a", x: "1" } })] };
} });
type OptData = DataOf<typeof o1>;
// What does a variant's .optional() do to the data type? (shown by the error, if any)
export const probeOpt: OptData = { kind: "a", x: "1" };

// 2. Union modifiers, as a field.
const inner = t.union("op", { add: t.object({ n: t.integer() }), del: t.object({}) });
const outer = t.object({
  a: inner.doc("the change"),
  b: inner.optional(),
  c: inner.nullable(),
  d: inner.nullable().optional().doc("both"),
});
const gField = gate({ data: outer });
export const u1 = gField.hooks({ check: ({ open }) => {
  for (const o of open) {
    if (o.data.a.op === "add") { const n: number = o.data.a.n; }
    if (o.data.c?.op === "del") {}
    // @ts-expect-error  c may be null
    o.data.c.op;
    // @ts-expect-error  b may be absent
    o.data.b.op;
  }
  return { items: [{ id: "x", title: "x", data: { a: { op: "del" }, c: null } }] };
} });

// 3. Nested unions: a union inside a variant, and a union as a variant.
const nested = t.union("kind", {
  change: t.object({ what: inner, url: t.string() }),
  note: t.object({ text: t.string() }),
});
export const n1 = gate({ data: nested }).hooks({ check: () => ({
  items: [{ id: "x", title: "x", data: { kind: "change", url: "u", what: { op: "add", n: 1 } } }] }) });
export const n2 = gate({ data: nested }).hooks({ check: () => ({
  // @ts-expect-error  wrong inner tag
  items: [{ id: "x", title: "x", data: { kind: "change", url: "u", what: { op: "ad", n: 1 } } }] }) });
// @ts-expect-error  a union is not a variant
export const n3 = t.union("kind", { u: inner });

// 4. A union nested with the same tag name in an inner field.
export const sameTag = t.union("kind", { a: t.object({ sub: t.union("kind", { p: t.object({}), q: t.object({ z: t.string() }) }) }) });

// 5. Tag edge cases.
// @ts-expect-error  an empty tag name should be refused
export const emptyTag = t.union("", { a: t.object({}) });
export const numTag = t.union("kind", { "1": t.object({}), b: t.object({}) });
