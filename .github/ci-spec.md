# Repository CI specification

This document supplements the canonical Digitalygo CI specification for `digitalygo/envai-teams` (old remote alias `digitalygo/1-1-5-envai-aaas`).

## Runner placement

The runner placement for Envai Teams workflows is the standard GitHub-hosted `ubuntu-24.04` Linux x64 runner, keeping the existing `linux/amd64` target. `digitalygo/envai-teams` is public, so public-repository routing never uses the persistent self-hosted pool. The scoped, temporary, and historical exceptions below remain preserved verbatim for provenance and govern only their stated scopes. Protected refs, permissions, scans, and publication gates still apply.

## Current CI and vulnerability monitoring stage

- **Dev release channel**: The `dev` branch uses the standard release and container publishing path (`vX.Y.Z-dev.N` tags, immutable `X.Y.Z-dev.N-<12-hex-sha>` tags, and the rolling `dev` alias) with the same four production image repositories, promotion gate, Swarm dispatch, and notifications as `alpha`, `beta`, and `main`. Credentialed release publication and trigger push jobs require `github.ref_protected` across all four release refs (`dev`, `alpha`, `beta`, and `main`). There is no separate `dev-<sha>` candidate workflow or `envai-teams-dev-*` package.
- **Protected-ref release guard**: Credentialed release publication and trigger push jobs enforce `github.ref_protected` in an explicit first fail-closed step across all four release refs (`dev`, `alpha`, `beta`, and `main`), before `RELEASE_TOKEN` is exposed, checkout runs, or any write occurs, instead of silently skipping an unprotected ref; the existing per-write checks remain as defense in depth. The verified bounded user decision in this task retains the existing protected-branch bypass for team `dev` as intentional under their controlled team, states that no remote `dev` branch currently exists, and asserts no approval to modify or restore branch protection or repository policies and no retrofit of unprotected `dev` releases.
- **Publish gate migrated to weekly monitoring**: On 2026-12-23, explicit chat approval from the requester (repo admin and company-wide CI supervisor) removed the fixable HIGH/CRITICAL vulnerability scan from `.github/workflows/docker-publish-staged.yml`. The publish job keeps its fail-closed exact-image secret scan, digest verification, evidence, the four-component promotion gate, release tagging, Swarm dispatch, and notifications; the on-runner staging boundary is documented below. Weekly monitoring replaces the publish severity gate under two approved repository-specific deviations from the shared template defaults: (1) no complete raw Trivy JSON, independent Syft inventory JSON, or normalized triage JSON report retention is required, so no complete report is retained on the public repository; and (2) vulnerability triage and disposition are handled outside GitHub as a standing process, so no in-GitHub per-release triage or maintainer disposition step runs before publication; the weekly GitHub issue records the commit reference and the fact that vulnerabilities exist, which is sufficient record, and the triaging agent re-runs a full scan. Pilot run `51246942512` on `main` scanned all 12 legs and opened bot issues #81, #82, #83. That run did not exercise in GitHub an issue update, manual closure followed by a new failure, stale run or attempt rejection, human note preservation, maintainer notification delivery, artifact expiry, or a later successful run leaving existing issues untouched; the reporter paths among these are covered only by local tests. The approver declared the pilot sufficient and waived those remaining live checks as a prerequisite for the switch.
- **No persistent Trivy cache**: The weekly scan job configures `cache: 'false'` and job-local scratch under `$RUNNER_TEMP/teams-ci.*`. The release publisher provisions checksum-verified Trivy 0.75.0 into job-local storage and uses isolated temporary scanner directories under `$RUNNER_TEMP/envai-oci.*`; each scan has a separate cache and JSON report, removed after use even on failure. No durable Trivy cache, raw scan report, or image artifact is restored, saved, or uploaded. The disposable hosted runner discards remaining job-local images and binaries on teardown.
- **Weekly monitoring inventory**: `.github/workflows/weekly-vulnerability-monitoring.yml` invokes the reviewed twelve-leg inventory (`latest` on `main`, `beta` on `beta`, `alpha` on `alpha`, across `control-plane`, `execution-plane`, `edge`, and `console`) through twelve explicit static callers of the local reusable `.github/workflows/weekly-vulnerability-scan-leg.yml`. It excludes the `dev` channel because `dev` aliases are not part of the supported weekly inventory. Each leg scans the exact immutable `linux/amd64` digest with pinned Trivy and independently with pinned checksummed Syft (`v1.58.0`), then fails operationally unless complete scoped inventories match: final runtime DPKG plus installed Composer packages on `control-plane`, and APK plus Go module build information on `execution-plane`, `edge`, and `console`.
- **Weekly outcome transport and failure semantics**: Raw reports and outcome files stay job-local; each scan leg emits a bounded allowlisted sanitized outcome envelope through its static reusable-workflow job output, and a sanitized envelope may be delivered again on rerun while stale-attempt envelopes are rejected. The trusted reporting job materializes the static outputs into job-local scratch, separates stale or attempt-mismatched envelopes from malformed inputs, and validates every expected channel/component result. Clean and confirmed-finding outcomes for observed current-attempt scan jobs are successful; confirmed findings open or update one issue per affected branch while the run remains successful. Missing scan jobs, stale or attempt-mismatched outputs, and partial or reporter-only reruns do not synthesize current results or update issues for unobserved legs, and the reporting job fails red as incomplete. Only genuine findings and operational failures from observed current-attempt legs are published on their correct branches; malformed current outputs for an observed job are reported operationally, while bad input for one leg does not suppress reporting for other branches. Actionability is derived from completed, validated triage and evaluation output rather than a raw exit code 1, so a crash or malformed output fails operationally. The workflow uploads and downloads no GitHub Actions artifacts and emits only the safe per-leg summary with a validated result, digest, and exact run-attempt link.
- **Reporter and issue verification**: A separate trusted reporting job (`issues: write`, `actions: read`, `contents: read`) checks out the trusted workflow commit, filters and reads bounded pages of the workflow bot's issues (`state=all&creator=github-actions[bot]`) and their comments, and verifies REST author id `41898282`, login `github-actions[bot]`, and type `Bot` before parsing markers. Issue bodies remain immutable by the reporter and carry the branch anchor, durable creation generation, and initial summary; later failures update one verified bot-owned status comment using run-number and attempt ordering, never PATCHing the issue body, title, state, or human comments. A fresh issue-state read precedes comment mutation and confirms afterward; closure wins without reopening, and missing compare-and-swap races or lost responses are surfaced or converged by reading markers rather than blind retries. Before issuing `POST /issues`, `POST /issues/{number}/comments`, or `PATCH /issues/comments/{comment_id}`, the reporter requires confirmed acquisition of an unattached, deterministic repository label used as a lock record (`weekly-fence-issue-<branch>` for issue creation, `weekly-fence-status-<branch>-<issue_number>` for initial status comment creation, and `weekly-fence-update-<branch>-<issue_number>` for in-place status comment updates; description `wvf1:<issue|status|update>:<run_id_hex>:<run_number_hex>:<run_attempt_hex>`). The reporter never attaches fence labels to issues; the attached issue label remains `weekly-security-scan`. If fence acquisition fails, loses its response, or hits a conflict without a valid existing marker, no issue POST, comment POST, or comment PATCH is sent. Once acquired, the fence is retained across ambiguous failures, timeouts, lost responses, or delayed completion until a verified canonical bot-owned resource matching the fence's exact `(run_id, run_number, run_attempt)` state is observed, at which point the fence is released only after re-verifying its exact current identity and deleting it via the pinned GraphQL `deleteLabel` mutation with the bounded immutable REST `node_id` variable (never REST `DELETE` by reusable name), handling GraphQL errors even on HTTP 200 and confirming absence; malformed, wrong-origin, foreign, missing, or ambiguous matches fail closed without writes. A successful comment PATCH releases its update fence only after the exact recorded status marker is re-read, and any unresolved update fence blocks all later branch writes, including fresh issue creation after closure, until exact reconciliation. No automation removes unresolved fences and no automatic retry is issued for unresolved updates; a human may clear an unresolved fence only after positively confirming no outstanding mutation remains.
- **Attempt scoping**: Sanitized outcome transport envelopes, materialized outcome filenames, and job lookups are scoped to `github.run_id`, `github.run_number`, and `github.run_attempt` and validated against the current run and attempt before any issue write. Stale attempt output is recorded distinctly from malformed input and never treated as a current clean, finding, or operational result; a partial rerun or missing current scan job leaves the reporting run incomplete without issue writes for unobserved legs.
- **Evidence boundaries**: The workflow uploads and downloads no GitHub Actions artifacts and configures no artifact retention. On both public and private repositories, raw Trivy JSON, independent Syft inventory JSON, normalized triage JSON, evaluation result JSON, identity status, and sanitized outcome files remain job-local scratch under `$RUNNER_TEMP` and are discarded with the disposable GitHub-hosted runner at job end. Only allowlisted sanitized outcome metadata is transported through static job outputs and validated in reporter job-local scratch. Issues include only allowlisted sanitized metadata and links to the trusted Actions run attempt and scan jobs; raw reports, arbitrary Trivy fields, secrets, and exception register approval or evidence are never published in issues or summaries. No public full evidence store and no external private evidence store are implemented. Public sanitized metadata supports issue and coverage verification only; it is not complete raw or normalized evidence, and complete-report retention is not required under the approved specialization recorded above.

## Container outputs

This repository produces four release container images built from root Dockerfiles and published to `ghcr.io/<owner>/<repository>-<component>` using job-local OCI builds, a Trivy secret scan on the exact verified single-platform image before any registry transfer, runner-local staging, and a four-component promotion gate before any final registry transfer, tagging or Swarm dispatch:

```text
outputs:
    control-plane:
        dockerfile: ./Dockerfile.control-plane
        context: ./apps/control-plane
        target: default final stage
    execution-plane:
        dockerfile: ./Dockerfile.execution-plane
        context: ./apps/execution-plane
        target: default final stage
    edge:
        dockerfile: ./Dockerfile.edge
        context: ./infra/edge
        target: default final stage
    console:
        dockerfile: ./Dockerfile.console
        context: ./apps/console
        target: console-runtime

staging and scan:
    one disposable GitHub-hosted promotion runner, four sequential local OCI layouts
    validate OCI manifest, config, layer hashes and linux/amd64 before every scan
    run checksum-pinned Trivy secret and image-config scanners on the original verified OCI
    also scan every exact referenced layer individually with a scanner-only OCI projection
        that hardlinks the unchanged original compressed layer bytes and has no base-CMD history;
        never publishes or rewrites the original image, catches recognized base and deleted layers
    verify locally generated scanner reports against exact input/config/ordered layer and diff digests
    isolate scanner cwd/environment; disable ambient ignore and secret configuration
    discard raw scanner output and reports; emit only component/digest/platform, bounded
        severity/rule detection counts, and distinct finding versus operational failure
    preserve outputs and bounded clean evidence only in the runner's temp directory
    no image registry login or write until all four component scans succeed
    do not upload OCI layouts, evidence artifacts, build records, or external build caches
    prune only the job-owned Buildx builder's intermediate cache between components
    require at least 6 GiB free disk before each component build
    revalidate all four local layouts and exact evidence, then preflight immutable pins
    push all four verified digests to the unchanged final repositories
    verify all four final digests before applying immutable and rolling tags
    retain the existing promotion mutex, release coordinates, and alias eligibility
    use publication helper from exact workflow revision; build from release commit
    transport only bounded outcomes and verified final references in job outputs

runtime version variable:
    inject DIGITALYGO_CONTAINER_VERSION from the validated normalized release SemVer
    retain DIGITALYGO_CONTAINER_VERSION in the final runtime environment of all four images
    keep browser bundles free of DIGITALYGO_CONTAINER_VERSION

swarm dispatch:
    gated by the four-component promotion job
    keeps the existing renovate-run client_payload contract unchanged (no console_reference)
```

## Approved scoped runner exception

```text
repository: digitalygo/envai-teams (private)
workflow: .github/workflows/docker-publish-staged.yml
approved jobs: validate, promote, dispatch, notify (the former build-scan work is now part of promote; these four jobs only)
trigger scope: release published
platform scope: Linux X64 (linux/amd64)
chosen hosted family: GitHub-hosted ubuntu-24.04
reason: retain existing GitHub-hosted runner placement for container release publishing while adding the console release container
approving person: requester (account holder name not asserted)
approval date: 2026-11-28
approval source: explicit chat approval in the implementation session
duration and revalidation:
    valid until changed
    revalidate whenever repository visibility, workflow triggers, platform coverage, or job scope change
    never expand this exception automatically to other workflows, triggers, or jobs
```

## Approved temporary pull request runner exception

```text
repository: digitalygo/envai-teams (private)
pull request scope: PR #50 (head: feature/pii-anonymization, base: alpha)
workflows and approved jobs (these eight YAML job IDs only):
    .github/workflows/control-plane-ci.yml: phpunit, pint
    .github/workflows/execution-plane-ci.yml:
        go-test, golangci-lint, debug-ui-contract
    .github/workflows/release-automation-ci.yml: release-automation, edge-image
    .github/workflows/console-ci.yml: console
trigger scope:
    pull_request only (excludes workflow_call, workflow_dispatch, push,
    and all other pull requests or branches)
platform scope: Linux X64 (linux/amd64)
chosen hosted family: GitHub-hosted ubuntu-24.04
reason:
    run the existing PR #50 verification checks on GitHub-hosted ubuntu-24.04
    while completing the CI repair without migrating PR workflows to
    self-hosted runners
approving person: requester (account holder name not asserted)
approval date: 2026-12-08
approval source:
    requester authorization through Hermes as confirmed by current direct
    message (referencing ci-repair-approval.md)
duration and revalidation:
    temporary exception for PR #50 only; expires automatically on closure of
    PR #50 (merged, closed, or superseded) or upon withdrawal or change of scope
    revalidate whenever repository visibility, head or base branches, workflow
    triggers, platform coverage, or job scope change
    everything outside this scope and the existing release exception remains
    unapproved
    never expand this exception automatically to other pull requests, branches,
    workflows, triggers, or jobs
```

## Approved temporary pull request runner exception (PR #62)

```text
repository: digitalygo/envai-teams (private)
pull request scope: PR #62 (head: fix/cost-format, base: alpha)
workflows and approved jobs (these eight existing YAML job IDs only):
    .github/workflows/control-plane-ci.yml: phpunit, pint
    .github/workflows/execution-plane-ci.yml:
        go-test, golangci-lint, debug-ui-contract
    .github/workflows/release-automation-ci.yml: release-automation, edge-image
    .github/workflows/console-ci.yml: console
        (pull_request path filter covered by unchanged apps/console/bun.lock diff)
trigger scope:
    pull_request only (excludes push, workflow_call, workflow_dispatch,
    release, and all other pull requests, branches, or jobs)
platform scope: Linux x64 (linux/amd64)
chosen hosted family: GitHub-hosted ubuntu-24.04
reason:
    run the eight existing PR #62 verification checks observed in workflow
    YAML and the prior exact head jobs on GitHub-hosted ubuntu-24.04
approving person: Luca
approval date: 2026-12-15
approval source: explicit confirmation on Orca item 36 (e250)
duration and revalidation:
    temporary exception for PR #62 (fix/cost-format -> alpha) only; expires
    automatically on closure, merge, or any scope change
    revalidate whenever repository visibility, head or base branches, workflow
    triggers, platform coverage, or job scope change
    grants runner placement only: no secrets, elevated privileges,
    pull_request_target, unsafe checkouts of untrusted refs, or gate waivers
    everything outside this scope, the unchanged PR #50 record, and the
    unchanged release exception remains unapproved under this authorization
    never expand this exception automatically to other pull requests, branches,
    workflows, triggers, or jobs
```

## Control plane CI runner exception (historical record, outside PR #62 authority)

The historical approval below is preserved for provenance only. It is not authoritative to widen Luca's 2026-12-15 PR #62 authorization (`fix/cost-format` -> `alpha`, `pull_request` only, the eight named jobs only) and grants no new authority. Its broad `pull_request`, `workflow_dispatch`, and `workflow_call` claim contradicts the PR #62 `pull_request`-only temporary boundary and does not authorize additional triggers, jobs, or branches. Its PHP version also describes the original repair, not the current runtime pin.

```text
exception control-plane-ci-hosted-placement
    repository: digitalygo/envai-teams
    workflow: .github/workflows/control-plane-ci.yml (Control plane CI)
    jobs:
        - phpunit (Control plane / PHPUnit)
        - pint (Control plane / Pint)
    trigger and platform scope:
        triggers: pull_request, workflow_dispatch, and workflow_call
            limited to the existing same-repository release workflow
            caller (.github/workflows/release.yml)
        os/arch: Linux x64
    hosted family or image: GitHub-hosted ubuntu-24.04
    reason: preserve existing hosted placement for isolated exact
        PHP 8.5.12 CI repair without runner migration
    approved by: Cristian Prati
    approval date and source: 2026-11-21, explicit Telegram reply in the
        PR 62 CI-correction conversation (approval summary only; no
        transcript)
    duration or revalidation: no fixed expiration; revalidate on any
        scope, platform, trigger, or repository visibility change

effect:
    grants explicit runner placement only for the named workflow, jobs,
        triggers, and platform
    grants no other jobs, triggers, or scope, and no new privileges,
        secrets, publication authority, or gate waivers
    shared nonwaivable invariants and shared defaults remain in force
    never use pull_request_target or unsafe checkout of untrusted refs,
        and never run untrusted pull request code on persistent
        self-hosted runners
```

The CI-only weekly vulnerability issue lifecycle formal model under `verification/weekly-vulnerability/` was retired as a scoped formal-verification decision because CI and repository automation have no repository mandate; equivalent executable reporter, workflow-boundary, and issue-history regressions remain under `.github/scripts/tests/`.
