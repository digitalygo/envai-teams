---
status: completed
created_at: 2026-11-27
files_edited:
  - apps/console/src/components/test-chat/chat-conversation.tsx
  - apps/console/src/components/test-chat/chat-turn.tsx
  - apps/console/src/components/test-chat/test-chat-session.tsx
  - apps/console/src/lib/test-chat/events.ts
  - apps/console/src/lib/test-chat/reducer.ts
  - apps/console/src/lib/test-chat/transport.ts
  - apps/console/src/lib/test-chat/use-test-chat.ts
  - apps/console/messages/it/test-chat.json
  - apps/console/tests/test-chat-controller.test.tsx
  - apps/console/tests/test-chat-presentation.test.tsx
  - apps/console/tests/test-chat-protocol.test.ts
  - apps/console/tests/test-chat-view.test.tsx
  - apps/console/e2e/test-chat.spec.ts
  - docs/contributing/console.md
rationale:
  - Support explicitly protected sends and show their anonymization status inside the existing team test chat.
supporting_docs:
  - ../../../docs/contributing/console.md
  - ../../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md
  - ./2026-10-24-console-team-test-chat.md
  - ./2026-11-26-envai-teams-verda-local-startup.md
---

# Console test chat PII opt-in

## Summary of changes

The team test chat on `feature/pii-anonymization` adds a default-off `Anonimizza dati personali` checkbox when the gateway advertises both privacy capabilities. The console displays the outcome without rendering or retaining dictionary originals.

## Technical reasoning

A protected send must be explicit. A missing or invalid acknowledgment, lost capability, or invalid stream does not fall back to a plain send. A validated protected message acknowledgment and the matching initial dictionary event following nonblank sanitized input are needed to report processing; a cancellation acknowledgment or a delta by itself is insufficient. The parser validates the dictionary and removes it before handing the event to the transcript. Model failure remains distinct from privacy preflight failure. Existing project scope and temporary key handling are unchanged.

## Impact assessment

Only the console was refreshed in `envai-teams-verda` on `127.0.0.1:28111`, using the private `envai-console:verda-pii-local` image. The gateway, database, other stack services, and ordinary console were not replaced. No provider calls, production rollout, or Git publication were performed. An operator can restore the prior console with the private runtime's `console-rollback` Make target.

## Validation steps

- The root Make console lint, format, typecheck, and static export passed. The unit suite passed 2,292 tests in 122 files; changed executable line coverage was 164/173 (94.80%). All 227 browser tests passed with mocked APIs.
- Independent quality and security reviews passed after corrections. Markdown lint and `git diff --check` passed.
- Verified PII migrations were already applied and the isolated edge served the new chat route and assets. No live chat message was sent; the Teams-to-Verda path still needs a synthetic turn from the console.
