# CI specification for digitalygo/envai-teams

Behavioral CI supplement for `digitalygo/envai-teams`. Precedence, highest first:

1. Nonwaivable shared invariants (public routing, untrusted code boundary on the
   persistent self-hosted pool, immutable runtime pins, checksum and cache
   gates, host mutation and privilege limits, secrets handling, and image scan
   gates).
2. The approved scoped runner exception recorded below.
3. Shared defaults everywhere else.

## Scope and non-goals

```text
covers:
    explicitly approved GitHub-hosted runner placement exception for
        Control plane CI (.github/workflows/control-plane-ci.yml) jobs
        phpunit (Control plane / PHPUnit) and pint (Control plane / Pint)
does not cover:
    any other workflow, job, trigger, or caller
    any runner migration, new secrets, new privileges, publication
        authority, or security/quality gate waivers
    all other workflows and jobs remain on shared defaults
```

Links to covered workflow and allowed caller:

- [Control plane CI workflow](workflows/control-plane-ci.yml)
- [Release workflow](workflows/release.yml)

## Runner exceptions

Default: every private repository job runs on `ci-contabo`. A job uses a
GitHub-hosted runner only when explicitly listed below with a verified approval.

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
