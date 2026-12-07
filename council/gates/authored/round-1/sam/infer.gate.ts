import { gate, t } from "./.cue/gate.ts";
type Eq<A, B> = (<X>() => X extends A ? 1 : 2) extends (<X>() => X extends B ? 1 : 2) ? true : false;
const ok = <T extends true>() => {};

const data = t.object({
  kind: t.enum("review", "rereview"),
  note: t.string().optional(),
  sha: t.string().nullable(),
  both: t.string().nullable().optional(),
  files: t.array(t.object({ path: t.string(), lines: t.array(t.integer()), state: t.enum("added", "removed").optional() })),
});

export default gate({
  data,
  cursor: t.object({ since: t.string(), seen: t.array(t.string()) }),
  check({ open, cursor, vars }) {
    const d = open[0].data;
    ok<Eq<typeof d.kind, "review" | "rereview">>();
    ok<Eq<typeof d.note, string | undefined>>();
    ok<Eq<typeof d.sha, string | null>>();
    ok<Eq<typeof d.both, string | null | undefined>>();
    ok<Eq<typeof d.files[0]["state"], "added" | "removed" | undefined>>();
    ok<Eq<typeof cursor, { since: string; seen: string[] } | null>>();
    ok<Eq<typeof vars, Record<string, never>>>();
    // correct literals, returned inline: must compile
    return { items: [{ id: "a", title: "a", data: { kind: "review", sha: null, files: [{ path: "x", lines: [1] }] } }],
             cursor: { since: "1", seen: [] } };
  },
});
