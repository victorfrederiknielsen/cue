import { gate, t } from "./.cue/gate.ts";

// A correct gate with an enum, a union, a record, a cursor with migrate, items pushed in a
// loop, and an item returned directly as a literal.
export default gate({
  vars: t.object({ channel: t.string(), seed: t.string().optional() }),
  cursor: t.object({ since: t.string(), pending: t.record(t.string()).doc("Slack ts to PR URL") }),
  data: t.union("kind", {
    review: t.object({ url: t.string(), slack_ts: t.string() }).doc("a PR that a teammate posted"),
    rereview: t.object({ url: t.string(), prior_commit: t.string(), reason: t.enum("re-requested", "reply and new commits") }),
  }),
}).hooks({
  async migrate(old, { vars }) {
    if (old && typeof old === "object" && "since" in old) return { since: String((old as any).since), pending: {} };
    return vars.seed ? { since: vars.seed, pending: {} } : null;
  },

  check({ cursor, open, stale, item }) {
    if (cursor === null) return { items: [{ id: "first", title: "First", data: { kind: "review", url: "u", slack_ts: "0" } }] };
    const items = [];
    for (const o of open) if (o.data.kind === "review") o.data.slack_ts;          // narrowed by the tag
    items.push(item({ id: "review:x", title: "Review x", data: { kind: "review", url: "u", slack_ts: "1" } }));
    items.push(item({ id: "rereview:y", title: "Re-review y", data: { kind: "rereview", url: "u", prior_commit: "c", reason: "re-requested" } }));
    return { items, gone: stale.map(s => s.id), cursor: { since: cursor.since, pending: {} } };
  },
});
