import { gate, t, type Infer } from "./.cue/gate.ts";

// A union nested in an object, a union with optional fields, .optional() on a union, a record of objects.
const ev = t.union("kind", {
  push: t.object({ sha: t.string(), forced: t.boolean().optional() }),
  comment: t.object({ body: t.string(), author: t.string().nullable() }),
});
type Ev = Infer<typeof ev>;
const e1: Ev = { kind: "push", sha: "a" };                       // ok: forced optional
const e2: Ev = { kind: "comment", body: "b", author: null };     // ok
// @ts-expect-error  missing author
const e3: Ev = { kind: "comment", body: "b" };
// @ts-expect-error  wrong field for the variant
const e4: Ev = { kind: "push", body: "b" };

const data = t.object({
  pr: t.string(),
  last: ev.optional(),
  history: t.array(ev),
  reviewers: t.record(t.object({ login: t.string(), state: t.enum("approved", "changes") })),
});
type D = Infer<typeof data>;
const d1: D = { pr: "x", history: [], reviewers: {} };          // ok without last

export default gate({
  data,
  check({ open, item }) {
    for (const o of open) {
      const l = o.data.last;
      if (l?.kind === "push") { const s: string = l.sha; const f: boolean | undefined = l.forced; }
      if (l && l.kind === "comment") { const a: string | null = l.author; }
      // @ts-expect-error  sha is not on comment
      if (l?.kind === "comment") l.sha;
      for (const h of o.data.history) if (h.kind === "push") h.sha;
      const r = o.data.reviewers["bob"];
      const st: "approved" | "changes" = r.state;   // no undefined: index is not checked
      switch (o.data.last?.kind) { case "push": break; case "comment": break; case undefined: break;
        // @ts-expect-error  not a kind
        case "pull": break; }
    }
    const items = [];
    items.push(item({ id: "a", title: "a", data: { pr: "x", history: [{ kind: "push", sha: "s" }], reviewers: { bob: { login: "bob", state: "approved" } } } }));
    // @ts-expect-error  wrong enum in a record of objects
    items.push(item({ id: "b", title: "b", data: { pr: "x", history: [], reviewers: { bob: { login: "bob", state: "aproved" } } } }));
    // @ts-expect-error  wrong tag in a nested union
    items.push(item({ id: "c", title: "c", data: { pr: "x", history: [{ kind: "pusj", sha: "s" }], reviewers: {} } }));
    return { items };
  },
});
