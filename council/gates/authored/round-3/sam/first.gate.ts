import { gate, t } from "./.cue/gate.ts";

type PR = { url: string; title: string };

export default gate({ data: t.object({ url: t.string().doc("the PR to review") }) }).hooks({
  async check({ sh, item }) {
    const prs = (await sh`gh pr list --search review-requested:@me --json url,title`).json<PR[]>();
    return { items: prs.map(p => item({ id: p.url, title: p.title, data: { url: p.url } })) };
  },
});
