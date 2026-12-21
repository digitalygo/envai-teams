# Repository CI specification

This document supplements the canonical Digitalygo CI specification for `digitalygo/envai-teams` (old remote alias `digitalygo/1-1-5-envai-aaas`).

## Runner placement

All current Envai Teams workflows use the standard GitHub-hosted `ubuntu-24.04`
Linux x64 runner. The pool is free for public repositories and keeps the existing
`linux/amd64` target. This changes runner placement only: protected refs,
permissions, scans, and publication gates still apply.

## Container outputs

This repository produces four release container images built from root Dockerfiles and published to `ghcr.io/<owner>/<repository>-<component>` using digest-only builds, remote Trivy vulnerability and secret scans on the exact pushed digest, and a four-component promotion gate before tagging or swarm dispatch:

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
workflow: .github/workflows/docker-publish.yml
approved jobs: validate, build-scan, promote, dispatch, notify (these five jobs only)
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
