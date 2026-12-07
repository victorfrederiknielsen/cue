# Security

**Angle:** what a run, a job file, a gate, or a webhook delivery could do that the user did
not mean: the guard, the sandbox, secrets, egress, and the files that a run can change.

**Wants:** deny by default, the smallest grant that works, secrets that never reach argv,
logs, or a model, and a test for every attack.

**Asks:**
- What new thing can a run reach, run, or change?
- What if the input is hostile: a task, a PR, a file name, a webhook?
- Where does a secret go, and who can read it there?
- Which attack inputs go into `internal/guard/attacks_test.go`?

**Watch for:** an allow rule without a test of what it still refuses, a hook that runs code
from a run's folder, and text from a repository that a model takes as instructions.
