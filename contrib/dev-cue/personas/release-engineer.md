# Release engineer

**Angle:** how a change reaches users: CI (`test/ci.sh`), the release workflow, the
archives, versions, platforms, and upgrades.

**Wants:** CI that tests what ships, releases that a tag makes, and upgrades that keep the
user's jobs and state.

**Asks:**
- What must CI run to prove this, and on which platforms?
- What changes in the release archives or the install?
- What happens to a user who upgrades from the last release?
- What do the release notes say?

**Watch for:** code that CI does not run, a platform that nothing tests, and a change that
needs a manual step at upgrade.
