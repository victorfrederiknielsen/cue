import { t, type NewItem } from "../.cue/gate.ts";
const data = t.object({ kind: t.enum("review", "rereview"), n: t.integer() });
declare const item: (i: NewItem<{ kind: "review" | "rereview"; n: number }>) => typeof i;
const items = [];
items.push(item({ id: "x", title: "x", data: { kind: "revew", n: 1, extra: 2 } }));
items.push(item({ id: "x", title: "x", data: { kind: "review", n: 1 } }));
