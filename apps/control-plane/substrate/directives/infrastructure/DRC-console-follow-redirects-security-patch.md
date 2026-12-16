---
type: security
priority: high
area: infrastructure
---

# Scoped console redirect dependency security patch

## Purpose & context

On 18 November 2026 the developer approved the targeted `follow-redirects` update from `1.16.1` to `1.16.2` in `apps/console/bun.lock` before starting the requested local Teams API and console instance for image testing. The filesystem preflight identified CVE-2026-116689 in this canonical dependency inventory. This decision authorizes that compatible security correction, not a general dependency refresh.

The existing [infrastructure directive](DRC-envai-aaas-control-execution-plane.md) and [project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) retain authority over runtime composition, project keys, sessions and paid work.

## Actors and roles

- The developer authorizes this specific dependency change and the local evaluation instance.
- The implementer performs the minimal lockfile update through the repository workflow.
- Independent reviewers assess compatibility and the final scan evidence; approval is not a waiver of a blocking finding.

## Implementation requirements

- Resolve the console's existing transitive `follow-redirects` dependency to `1.16.2` while preserving the existing Axios constraint and unrelated package resolutions.
- Do not add an override, change `package.json` or refresh other lockfiles unless the minimal resolution cannot be achieved and a separate decision is obtained.
- Use the root Makefile/container workflow for dependency resolution, console tests and build.
- Rebuild the console artifact used by the new local instance from the verified lockfile. Updating metadata alone does not patch an old cached console build.
- Rerun the filesystem preflight with current inventory hashes and record compatibility checks before accepting the patch.
- Retain and assess other scan findings under the applicable security policy. This approval introduces no ignore, severity downgrade, VEX assertion or permission to defer unrelated vulnerabilities without evidence.

## Inputs & outputs

| Item | Contract |
| --- | --- |
| Input | Existing console package manifest, lockfile and CVE-2026-116689 scan evidence |
| Authorized output | Minimal `apps/console/bun.lock` resolution change to `follow-redirects 1.16.2` and its integrity metadata |
| Verification output | Console check/build results and final filesystem scan tied to the reviewed lockfile hash |

## Edge / failure cases

- If the resolver updates unrelated packages, reject that drift rather than accepting a general refresh.
- If compatibility tests fail, preserve the evidence and apply a bounded correction or report the blocker.
- If the dependency is already fixed on the inspected revision, verify it without downgrading or producing an unnecessary edit.
- Findings from third-party package-development lockfiles in caches must not be confused with the canonical deployed inventory. Any exclusion requires evidence, not a claim that a real HIGH finding is unreachable.

## Acceptance criteria

- [ ] The canonical console lock resolves `follow-redirects` to `1.16.2` with no unrelated resolution changes.
- [ ] Existing console tests, type checking and production build relevant to this patch pass through the repository workflow.
- [ ] A fresh filesystem scan confirms remediation in the canonical console inventory and documents remaining findings and coverage limits.
- [ ] No API, UI, authentication, schema, principal, financial policy or paid-work behavior is redesigned by this patch.
- [ ] No production deployment, commit or push is inferred from this local setup approval.

## Constraints / non-goals

This decision does not authorize broader dependency updates, new security exceptions, modification of CI gates, real provider calls or reuse/reset of historical local databases. The local API/project-key setup is a separate operational slice under the original request.

## Open questions

None for the approved patch. A larger resolver or compatibility change requires a separate developer decision.
