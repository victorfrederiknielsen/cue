// Idea 2: one failing GitHub Actions run on main = one item. Written from ideas.md only.
// HESITATION markers (H1..) list every place where I guessed.
import { gate, t } from "./.cue/gate.ts";

// H1: vars.repos. Is vars typed? The core says "params" are declared, but the sketch has
// no `params:` field and uses vars.channel untyped. I guess vars is Record<string, string>
// and split a comma list. Could it be an array if the YAML gives one?
const repoList = (v: Record<string, string>) =>
  String(v.repos ?? "").split(",").map(s => s.trim()).filter(Boolean);

type Run = { databaseId: number; workflowName: string; conclusion: string; status: string;
             headSha: string; url: string; displayTitle: string; createdAt: string };

export default gate({
  // H2: this gate needs no cursor. Can I leave `cursor` out, or must I declare an empty one?
  cursor: t.object({}),
  data: t.object({
    repo: t.string(),
    run_id: t.number(),        // H3: is there t.integer()? JSON Schema would want integer.
    workflow: t.string(),
    head_sha: t.string(),
    url: t.string(),
    log: t.string().optional(), // set by prepare. H4: can a field be required after prepare
                                // but absent in check? The skill must treat it as optional.
  }),

  async check({ open, vars, sh }) {
    const items = [];
    const gone: string[] = [];
    const repos = repoList(vars);
    for (const repo of repos) {
      // H5: what does sh`` return: stdout string, an object with .stdout, or .json()?
      // H6: does a check have network and GH_TOKEN? I guess the job's env and hosts apply.
      const out = await sh`gh run list -R ${repo} --branch main --limit 50
                           --json databaseId,workflowName,conclusion,status,headSha,url,displayTitle,createdAt`;
      const runs: Run[] = JSON.parse(out);
      // gh lists newest first. The newest completed run per workflow decides the state.
      const latest = new Map<string, Run>();
      for (const r of runs) if (r.status === "completed" && !latest.has(r.workflowName)) latest.set(r.workflowName, r);

      for (const r of latest.values()) {
        if (r.conclusion !== "failure") continue;
        items.push({
          id: `ci:${repo}:${r.databaseId}`,   // H7: any rule for ID characters or length?
          key: `ci:${repo}`,
          title: `CI failed: ${repo} ${r.workflowName}`, // H8: title limit? listen-gate cuts at 200.
          data: { repo, run_id: r.databaseId, workflow: r.workflowName, head_sha: r.headSha, url: r.url },
        });
      }
      // A run that later passes is gone: an open item whose workflow now ends green,
      // or whose own run_id was re-run green.
      for (const o of open) {               // H9: is open[i] { id, data }? Is it all open items
        if (o.data.repo !== repo) continue;  // or only this job's? Does it include `stuck`?
        const now = latest.get(o.data.workflow);
        if (now && now.conclusion === "success" && now.databaseId >= o.data.run_id) gone.push(o.id);
      }
    }
    // H10: repos removed from vars leave open items behind. I report them gone too.
    for (const o of open) if (!repos.includes(o.data.repo)) gone.push(o.id);

    // H11: the sketch returns { items, cursor }. I guess `gone` and `summary` are the same
    // fields as today's protocol. Is cursor required when it never changes?
    return { items, gone, cursor: {}, summary: `${items.length} failing, ${gone.length} gone` };
  },

  // H12: is `dir` made and owned by cue (per item, outside the sandbox)? Does it exist yet?
  // Is prepare called again for the same item after a crash (must it be idempotent)?
  async prepare({ item, dir, sh }) {
    // H13: how do I write a file? There is no fs in the context. I guess node:fs is allowed.
    // H14: --log-failed output can be large. Is there a size limit on the item folder?
    const log = await sh`gh run view ${item.data.run_id} -R ${item.data.repo} --log-failed`;
    const { writeFile } = await import("node:fs/promises");
    await writeFile(`${dir}/failed.log`, log);
    // H15: if this throws, what happens? A prep_error field, a retry, or a failed item?
    return { log: `${dir}/failed.log` }; // merged into data
  },

  // H16: does ended get `item` too? Does it run for `gone` and `dismissed`, not only `done`?
  // If cue owns `dir`, does it delete it itself, so this hook is empty?
  async ended({ dir, sh }) {
    await sh`rm -rf ${dir}`; // H17: is rm allowed in a hook sandbox? I would rather use fs.rm.
  },
});
