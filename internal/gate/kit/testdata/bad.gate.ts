import { gate, t } from "./.cue/gate.ts";
export default gate({
  data: t.object({ kind: t.enum("review", "rereview"), n: t.integer() }),
}).hooks({
  check({ open, vars }) {
    const k: "review" | "rereview" = open[0].data.kind;   // ok
    vars.channel;                                          // error expected: no vars declared
    return { items: [{ id: "x", title: "x", data: { kind: "revew", n: 1 } }] };   // error expected
  },
  prepare() { return {}; },                                // error expected: no prepared type
});
export const u = t.union("kind", { a: t.object({ kind: t.integer() }) });   // throws at load: the tag is declared
export const v = t.union("kind", { a: t.string() });                         // error expected: not an object
