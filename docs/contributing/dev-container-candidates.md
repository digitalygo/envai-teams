# Dev container candidates and vulnerability monitoring

A push to protected `dev` runs the Dev candidate workflow on standard
GitHub-hosted `ubuntu-24.04` Linux amd64 runners. It has no production release or deployment credentials,
does not dispatch Swarm, and cannot publish to the production package names.
The job checks out the exact Dev commit, verifies the registry digest, Linux
amd64 platform and embedded source revision for each component, and scans it
for secrets. Only after all four scans and evidence uploads pass does it
publish `dev-<40-character-source-SHA>` in the four `envai-teams-dev-*`
packages. It will not replace a tag with a different digest. Use the four
`IMAGE@sha256:…` references in the successful workflow's
`dev-image-manifest` artifact for the demo stack; do not use partial tags
from an unsuccessful promotion. Deployment is separate.

Weekly monitoring runs on the protected default branch. For the supported
stable, beta and alpha channels, it resolves the four published aliases to
immutable Linux amd64 digests, then scans those digests without filtering
unfixed findings. These aliases are the supported inventory, not all
historical versions or disposable Dev builds. If an alias or its identity
cannot be verified, the corresponding check fails operationally. On a private repository, raw and evaluated reports stay in GitHub Actions
artifacts for 14 days. On a public repository, the workflow does not upload those
reports; it still evaluates findings and publishes the run outcome.

The evaluator checks .security/vulnerabilities.json. A scoped reviewed
exception has an expiry and cannot mask a new fix, new severity, a different
digest or a different installed version. An actionable high or critical
finding fails the workflow, as do missing reports or scanner errors; the
summary distinguishes these outcomes. Keep existing production build-time
vulnerability enforcement until the scheduled workflow has reached the
default branch and the pilot verifies real scan coverage, evidence retention
and delivery of failing CI notifications to the responsible maintainers.
The build-time exact-digest secret gate remains separate.
