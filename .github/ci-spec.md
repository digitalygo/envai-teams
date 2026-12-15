# Repository CI specification

This document supplements the canonical Digitalygo CI specification for `digitalygo/envai-teams` (private repository; old remote alias `digitalygo/1-1-5-envai-aaas`).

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
