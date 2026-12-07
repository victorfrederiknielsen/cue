---
size: medium
stages: engineering
rounds: 1
---

# Plan for CUE-45: Webhook routing for more than one repository

## Why this size
One reason applies: **state**. A per-repository cap needs the repository on each webhook check, which likely changes the `gate_checks` store schema and adds a `repo` key to the job file that old job files must still load without. The task already answers the product questions (who, scope, success), and the design already shows the forwarder and `POST /hooks`, so there is no product, journey, platform, or reach reason. Delivery data still never reaches an argument, environment variable, or prompt, so the guard and sandbox do not change.

## engineering
- Personas: go-engineer, security, operator
- Focus:
  - How does a delivery name its repository: the payload field (third-party input, compared only with the validated config), or one fixed value per forwarder (for example one secret or URL per entry)?
  - What stored state does the per-repository cap need, and how does an existing store upgrade with no manual step?
  - What does a job without `repo` mean after the change (all repositories, as today), and how does a job or lifecycle name its repository?
  - How do `cue doctor` and `GET /webhook/forward` show each forwarder and its last delivery?
  - Does event-type routing belong here, or in a later task?
- Scores:
  - isolation: a delivery for repository A never starts a gate of repository B. 10: proven for every refusal path, with the same 404.
  - input-safety: the repository name from a delivery is used for nothing but comparison with the validated config. 10: no value from a delivery reaches an argument, an environment variable, or a prompt.
  - upgrade: an existing single-repository setup keeps working. 10: no config edit and no manual migration step at upgrade.
  - fairness: one busy repository cannot drop the deliveries of another. 10: the cap and the gap count for each repository, and a test shows it.

## spec
The spec must cover: the config shape for a list of forwarders, the `repo` key on a job (and on a lifecycle), the routing rule in `POST /hooks`, the per-repository cap and gap, the store change and its upgrade, the `cue doctor` output, and the tests (two repositories, a hostile repository name, an upgrade from the old store). Event-type routing and claiming a task by assignee are out of scope unless the council shows they are needed; events for a team without a central server are a separate task. The work should split into two slices: (1) the `repo` key and routing, (2) the per-repository cap and `cue doctor` display.
