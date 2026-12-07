import { gate, t } from "./.cue/gate.ts";

type Run = { databaseId: number; workflowName: string; conclusion: string; status: string; headSha: string; url: string };

export default gate({
  vars: t.object({ repos: t.array(t.string()).doc("owner/name of each repo to watch") }),
  data: t.object({
    repo: t.string().doc("owner/name"),
    run_id: t.integer().doc("the failed Actions run"),
    workflow: t.string(),
    head_sha: t.string(),
    url: t.string(),
  }),
  prepared: t.object({ log: t.file().doc("the failed jobs log") }),
}).hooks({
  async check({ vars, open, sh, item }) {
    const items = [], gone: string[] = [];
    for (const repo of vars.repos) {
      const runs = (await sh`gh run list -R ${repo} --branch main --limit 50 --json databaseId,workflowName,conclusion,status,headSha,url`).json<Run[]>();
      const latest = new Map<string, Run>();
      for (const r of runs) if (r.status === "completed" && !latest.has(r.workflowName)) latest.set(r.workflowName, r);
      for (const r of latest.values())
        if (r.conclusion === "failure")
          items.push(item({ id: `ci:${repo}:${r.databaseId}`, key: `ci:${repo}`, title: `CI failed: ${repo} ${r.workflowName}`,
                       data: { repo, run_id: r.databaseId, workflow: r.workflowName, head_sha: r.headSha, url: r.url } }));
      for (const o of open)
        if (o.data.repo === repo && latest.get(o.data.workflow)?.conclusion === "success") gone.push(o.id);
    }
    return { items, gone, summary: `${items.length} failing` };
  },

  async prepare({ item, dir, sh }) {
    const { writeFile } = await import("node:fs/promises");
    const log = await sh`gh run view ${item.data.run_id} -R ${item.data.repo} --log-failed`;
    await writeFile(`${dir}/failed.log`, log.stdout);
    return { log: "failed.log" };
  },
});
