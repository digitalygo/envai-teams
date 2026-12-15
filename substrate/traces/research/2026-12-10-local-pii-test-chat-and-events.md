---
created_at: 2026-12-10
---

# Local PII events and the missing test-chat opt-in

## Scope

Compared the running Envai Teams consoles on loopback ports `18111` and `28111`
using read-only container inspection and the JavaScript served for
`/console/team/test/`. No credentials were exposed, no chat messages were sent,
and no workloads were restarted.

## Findings

- The ordinary local stack on `18111` points at the local analyzer,
  `http://pii:5005`. Its gateway and the `pii` container share the private
  Compose PII network. The separate `envai-teams-verda` stack on `28111` points
  at the Verda test endpoint. The [Din Din investigation][din-din] separately
  records successful local analyzer requests in the checked turn windows.
- The ordinary edge serves `envai-console:local`, built on November 25, 2026,
  before commit `1b79618` added test-chat opt-in on November 27. The route's
  served scripts lack `test-chat-anonymize`, `pii_anonymization`, and
  `turn.dictionary.delta`. The `28111` Console image
  (`envai-console:verda-pii-local-20261130-sse202`) serves those markers. The
  [opt-in deployment record][opt-in] confirms only the isolated Console was
  refreshed at the time.
- The current [Console controller][controller] requires both the
  `pii_anonymization` feature and the `turn.dictionary.delta` event from
  authenticated ATP v3 capabilities before the [composer][composer] displays
  the default-off checkbox. The [gateway][gateway] advertises these only with
  its PII service configured. Unauthenticated requests returned `401` on both
  stacks. An authenticated browser session was not exercised in this check.
- `turn.anonymization.started` is emitted [before analysis][preflight] and the
  [initial dictionary delta][delta] may be empty. Neither entry proves an
  outbound HTTP call or identifies an analyzer. `turn.anonymization.finished`
  reports only the initial privacy check in the live stream; the
  [trace projection][trace] drops its `status`. Use analyzer access logs, not
  the presence of these events, to verify which analyzer handled a request.

## Next check

To expose the opt-in on `18111`, refresh just the ordinary Console image and
verify the two fields in an authenticated capabilities response. This does not
change analyzer routing to Verda. For a separate Verda test, keep the isolated
`28111` stack and use only synthetic data, following the
[Verda smoke record][smoke].

[din-din]: 2026-12-10-din-din-pdf-tool-arguments-and-verda-routing.md
[opt-in]: ../operations/2026-11-27-console-test-chat-pii-opt-in.md
[controller]: ../../../apps/console/src/lib/test-chat/use-test-chat.ts#L273-L276
[composer]: ../../../apps/console/src/components/test-chat/chat-conversation.tsx#L234
[gateway]: ../../../apps/execution-plane/internal/gateway/handlers.go#L764-L774
[preflight]: ../../../apps/execution-plane/internal/chat/privacy.go#L74
[delta]: ../../../apps/execution-plane/internal/chat/chat.go#L765-L782
[trace]: ../../../apps/execution-plane/internal/chat/persist.go#L156-L164
[smoke]: ../operations/2026-11-27-verda-simulated-model-smoke.md
