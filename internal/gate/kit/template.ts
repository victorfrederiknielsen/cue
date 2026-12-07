// A cue gate. cue runs check on each trigger and starts a run for each new item.
// Test it with: node --test <name>.test.ts      Check it with: cue validate job:<name>
import { gate, t } from "./.cue/gate.ts";

export default gate({
  data: t.object({
    url: t.string().doc("the work to do"),
  }),
}).hooks({
  async check({ sh, item }) {
    // Each ${value} is one argument; do not add quotes.
    const prs = (await sh`gh pr list --json url,title`).json<{ url: string; title: string }[]>();
    // id is the item's identity: cue ignores an id that is open or that ended recently.
    return { items: prs.map(p => item({ id: p.url, title: p.title, data: { url: p.url } })) };
  },
});
