# Protected client tools model mapping

The [independent Go checker][model] covers the mandatory formal scope of the
immutable shared plan `2026-12-10-protected-llm-output-and-local-tool-resolution`:
a proposed signed foreground protected client tool call, receiver verification
of the scoped signature and tenant, known field and dictionary checks,
placeholder copy resolution, exactly one dispatch, revocation and cancellation
interleavings, duplicate delivery, and protected next-model egress. It is not
imported by the application and uses only the Go standard library.

The receiver half of the chain lives in the isolated BudgetMind repository
(not imported by this application), present at BudgetMind Git base `5f1bbe4`:
the production `ChatClientToolExecutor`
(`app/Services/Chat/Tools/ChatClientToolExecutor.php`) guards the turn and
delegates to the SDK runner `handleScoped`, and `PlaceholderArguments`
(`app/Services/Chat/Tools/PlaceholderArguments.php`) performs the receiver-side
local-only placeholder resolution for statically known exact string fields.
This repository still has no receiver endpoint and imports none of that code.

## Bounds and effects

- One turn and one call. Three roots vary only the immutable turn flags: a
  foreground protected turn, a background turn, and an unprotected turn. Only
  the first root can accept, propose, sign, dispatch, or reach a model call.
- Breadth-first search applies all 19 inputs at every reachable state,
  including duplicates and adversarial deliveries, and stops only at a checked
  fixed point or the first invariant violation. A stutter means no change to
  the tracked effects, not necessarily an API refusal.
- Counters for signs, verifications, resolutions, dispatches, and model calls
  distinguish zero, one, and two or more effects, so a second effect is
  observable instead of wrapping or saturating silently at one.
- Signature validity, tenant match, field knowledge, and dictionary knowledge
  are abstracted as distinct receiver inputs. A good delivery verifies; a bad
  signature, a wrong tenant, and an unknown dictionary placeholder each reject
  before resolution. An unknown field or placeholder at proposal time denies
  the call before signing.
- Dispatch is one atomic edge that consumes the verified and resolved claim.
  Revocation or cancellation before that edge blocks dispatch, resolution,
  verification, and signing. After dispatch, the result may still return and
  be protected, but no next-model call is allowed on a stopped turn.
- A rejected or denied call can still reach the next model call, but only
  through a safe error result that has been protected. A raw receiver result
  can never reach the next model call.

## Refinement and conformance targets

| Model input or effect | Production boundary | Conformance target |
| --- | --- | --- |
| Accept, propose, check | [`wrapPrivacyProvider`][wrap] installs the provider wrapper at turn start; [`validateAssistantMessageForDisplay`][display] admits an approved call only when offered as a client tool and foreground approval is present, then [`validateApprovedToolArguments`][budgetmind] checks known fields, selector cardinality, bounds, and known dictionary placeholders | `TestApprovedToolApprovalRequiresOfferedClientKindAndForeground`, `TestValidateApprovedToolArgumentsClosedShapes`, `TestPrivacyAssistantDisplayAndApprovedToolCallTwoRounds` |
| Sign scoped | [`Broker.Request`][broker] on the foreground broker created by [`NewForegroundBroker`][foreground] at turn start canonicalizes arguments fail-closed through [`scopedCanonicalArgs`][broker], signs the legacy payload and the scoped preimage joining chat, turn, call, tool, and canonical placeholder arguments | `TestForegroundRequestHasLegacyAndScopedProofs`, `TestRealEd25519BothProofsVerify`, `TestForegroundInvalidCoordinatesFailClosed`, `TestForegroundInvalidArgsFailClosed`, `TestScopedSigningErrorFailsClosedWithoutFallback`, `TestApprovedToolCallBrokerSignatureStaging` |
| Verify, resolve copy, dispatch once | The isolated BudgetMind production receiver at Git base `5f1bbe4` is the receiver in the plan terminology: `ChatClientToolExecutor::handleScoped` (`app/Services/Chat/Tools/ChatClientToolExecutor.php`) re-checks the executable turn guard before and after delegating to the SDK `ClientToolRunner::handleScoped`, and `PlaceholderArguments` (`app/Services/Chat/Tools/PlaceholderArguments.php`) resolves known placeholders only into exact string fields of the local execution copy. The in-repo contract evidence is that the scoped proof verifies against the emitted representation and fails when the chat, turn, call, tool, arguments, or prefix is rebound; the BudgetMind-side conformance is the named Pest tests in [Isolated BudgetMind receiver conformance](#isolated-budgetmind-receiver-conformance) below | `TestForegroundValidEdgeArgsVerifyEmittedRepresentation`, `TestRealEd25519RebindRejected`, `TestForegroundScopedProofBindsEnvelope`, capability gating in `TestCapabilitiesScopeSignatureGating`, schema cases in `TestScopedSignatureSchemaPositive` and `TestScopedSignatureSchemaReject`, plus the BudgetMind Pest tests named below |
| Duplicate and stop interleavings | The broker tombstones resolved and timed-out calls for the turn lifetime and rejects duplicates; cancellation drops pending calls without a result event at turn end | Broker tests above plus `TestForegroundAlreadyCancelledReturnsCtxErrorWithoutSigning`; the model additionally interleaves stop actions at every stage |
| Protected result, next model | [`protectRequest`][protect] rewrites every message and tool before the provider sees them on each loop iteration in [`executeParentLoop`][loop]; events pass through [`ProtectEvent`][scopeevent], which leaves the scoped signature untouched | `TestPrivacyAssistantDisplayAndApprovedToolCallTwoRounds`, `TestPrivacyStreamingWrapperPublishesFragmentedUnknownPlaceholder`, `TestProtectEventLeavesScopedSignatureUntouched` |

## Exact exclusions

No other calls, turns, tenants, or parallel deliveries; no second dictionary
revision or dictionary mutation; no background or detached broker path (the
legacy broker intentionally carries no scoped proof); no timeout, clock, or
lease semantics; no byte-level JSON canonicalization, Ed25519, key rotation,
or envelope handling; no Laravel HTTP surface in this repository, because the
receiver (`ChatClientToolExecutor` with SDK `handleScoped`) lives in the
isolated BudgetMind repository; no network, process, or persistence behavior; and
no fairness or eventual-completion claim. Transitions are atomic edges, so
the model proves ordering between edges, not the internal atomicity of any
single production operation. Duplicate inputs stand for replayed deliveries,
not for process history.

## Isolated BudgetMind receiver conformance

At BudgetMind Git base `5f1bbe4`, the isolated BudgetMind production receiver
is `ChatClientToolExecutor` delegating to the SDK `ClientToolRunner` method
`handleScoped`, with `PlaceholderArguments` resolving placeholders locally.
The new Pest tests in the isolated BudgetMind working tree, in
`tests/Feature/Services/Chat/ChatClientToolScopedSignatureTest.php`, map the
receiver half of the chain as follows:

- Bad binding: `rejects a signed counterparty lookup whose scoped signature
  binds different coordinates without side effects` (rebound turn, tool, call,
  and restored-argument preimages reject with no tool-output POST and no
  mutation), and `rejects a scoped counterparty lookup without a signature
  without delivering tool output`.
- Stale, revoked, or cancelled before dispatch: `does not dispatch a signed
  counterparty lookup when the persisted context is stale revoked or
  cancelled`, with the dataset rows `stale reader lease`, `revoked author`,
  and `cancelled turn`; each fails before any dispatch or tool-output POST.
- Unknown, sibling, or expired token: `fails closed on a signed scoped lookup
  with an unknown name token without leaking stored values`, `fails closed on
  a signed scoped lookup with an expired name token without leaking stored
  values`, and `fails closed on a signed scoped lookup with a token bound to a
  sibling chat` (each returns the `placeholder_unresolvable` error without
  leaking stored values, the token, or the selected id).
- Actual authorized tool chain: `resolves a signed scoped name token into a
  counterparty lookup and a contract list by selected id` (the signed
  `[FULLNAME_1]` lookup and the `[DOCID_1]` contract list execute through the real
  production tools and deliver exactly one output each), `restores tokens only
  in known exact string fields through the signed receiver`, and `does not log
  restored counterparty data through the scoped runner log adapter`.
- Replay: `executes a signed counterparty lookup at most once across a fresh
  executor redelivery`, alongside the baseline `rejects a replayed scoped
  request without re-executing the handler or re-delivering`.

Run those BudgetMind tests from the isolated BudgetMind repository root with
the exact command:

```bash
vendor/bin/sail pest --compact tests/Feature/Services/Chat/ChatClientToolScopedSignatureTest.php
```

## Proof limitations of the separate runs

The checker proves the transition invariants only inside the bounds above. The
Go conformance tests prove the provider-side check, the broker signature over
the emitted representation, and the protected egress wrapper as separate
units, and the BudgetMind Pest tests above prove the isolated receiver
verifying, resolving its dictionary copy, and dispatching as a separate
component. These are separate component conformances observed in their own
repositories; no single run exercises this gateway and the BudgetMind receiver
together across the wire, so no single cross-stack end-to-end proof is
asserted. Composing the green checker, the green Go tests, and the green
BudgetMind Pest tests therefore does not constitute an end-to-end proof.

## Run the checker

From the repository root with the local toolchain container:

```bash
make go ARGS='test -race -count=1 -cover -v ./internal/protectedclienttoolsformal'
```

With the repository-pinned Go 1.26.10 already installed, the equivalents are:

```bash
cd apps/execution-plane
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off \
  go test -race -count=1 -cover -v ./internal/protectedclienttoolsformal
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go vet ./internal/protectedclienttoolsformal
```

The checker explores 55 states and 1045 edges from the foreground protected
root, and one state from each ineligible root.

## Run the mapped conformance tests

From `apps/execution-plane`, offline with the pinned toolchain:

```bash
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go test -race -count=1 \
  -run 'TestForeground|TestRealEd25519|TestScopedSigning|TestLegacyBrokerOmitsScoped|TestSequenceSignerKeepsSeparate|TestForegroundValidEdge' \
  ./internal/clienttools
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go test -race -count=1 \
  -run 'TestApproved|TestValidateApproved|TestPrivacyAssistantDisplayAndApproved|TestProtectEventLeavesScoped|TestPrivacyStreamingWrapperPublishesFragmented' \
  ./internal/orchestrator
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go test -race -count=1 \
  -run 'TestForegroundScopedProofBindsEnvelope' ./internal/chat
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go test -race -count=1 \
  -run 'TestScopedSignatureSchema|TestCapabilitiesScopeSignatureGating' \
  ./internal/atp ./internal/gateway
```

These runs use fake or local test signers and never contact a provider. They
cover the Go segments mapped above; the BudgetMind Pest command in
the receiver-conformance section above covers the isolated receiver segment
separately, and no single cross-stack end-to-end run is claimed.

[model]: ../../apps/execution-plane/internal/protectedclienttoolsformal
[wrap]: ../../apps/execution-plane/internal/orchestrator/privacy.go
[display]: ../../apps/execution-plane/internal/orchestrator/privacy.go
[budgetmind]: ../../apps/execution-plane/internal/orchestrator/privacy_budgetmind.go
[broker]: ../../apps/execution-plane/internal/clienttools/broker.go
[foreground]: ../../apps/execution-plane/internal/chat/chat.go
[protect]: ../../apps/execution-plane/internal/orchestrator/privacy.go
[loop]: ../../apps/execution-plane/internal/orchestrator/loop.go
[scopeevent]: ../../apps/execution-plane/internal/orchestrator/privacy.go
