# Native tasks and tenancy integration

This integration combines native tasks from PR 56 (`18ce9124604874d8d4bac784b521171d2ff9e064`) with the current tenancy, cron, project skills and billing implementation from PR 53 (`b91e217f942b9365301cee01febf24fe43945fea`). It retains both features; native delivery and cron synthetic injection remain distinct operations.

## Execution identity

Execution is project scoped. The initiating project API key is immutable execution and billing provenance, independent of the key observing a stream or later controlling the chat. Detaching work releases the parent turn, not its authorization requirements. New paid steps recheck key authorization and company credit and project/key limits. Cancellation and settlement must still record already admitted work correctly after revocation.

A native job retains its original payer through child cohorts and synthesis, including when an unrelated turn uses the same target chat between those stages. Native results wait for the safe terminal boundary. Cron delivery retains its existing active-turn inbox, admission and freshness rules. Neither path can silently adopt the current subscriber's key.

Phase and finite-choice classification use a separate durable classification admission scope. Deduplication is project scoped; changing to another key in the same project cannot repeat an admitted request or replace its payer. Classification participates in the billing reservation/settlement path and does not fabricate a parent turn journal claim. Detached task proof and public completion metadata remain distinct: public turn terminal snapshots do not expose task records as turn terminals.

## Client cutover

The native extension header and endpoint request shapes remain supported. Authentication now requires a project API key; an old personal key or a human browser session is not an equivalent execution credential. Control-plane resources expose project ownership fields such as `project_id` and `created_by_user_id` instead of the old `user_id` shape.

SDK snapshots generated from the pre-tenancy contract require a separate synchronization and validation before use with the combined server. Accepting the native extension does not establish compatibility with the tenancy CRUD resources. Smidja's configured key and project resources must follow the tenancy cutover runbook; this integration does not change deployed credentials or automatically migrate a client installation.

## Merge ordering

PR 56 incorporates the exact PR 53 commit with a merge commit, preserving ancestry. A normal merge of that same PR 53 head into alpha lets Git recognize the shared history. This is not a guarantee for future changes: if PR 53 advances, or is squash-merged or rebase-merged, fetch the new base and repeat merge simulation and relevant checks before merging PR 56.

The integration does not merge either pull request, deploy the server, activate billing, run production migrations or create credentials. The PR description records the tested heads, completed checks and remaining verification limits.
