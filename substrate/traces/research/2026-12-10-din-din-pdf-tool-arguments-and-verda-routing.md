---
created_at: 2026-12-10
---

# Din Din PDF tool arguments and Verda routing

## Scope

Read-only review of the two protected Din Din PDF turns on 2026-12-10 around 11:00 CET, using project-scoped Teams PostgreSQL metadata, BudgetMind turn status, filtered gateway and analyzer logs, and the running Compose configuration. No content or credentials were collected, and no turn was replayed.

## Findings

- The first turn was admitted at 10:58:07 CET with its private PDF snapshot ready. Mistral OCR completed for one page, initial anonymization succeeded, and OpenRouter completed the orchestrator invocation using `openai/gpt-6-luna`. At 10:58:47 CET the gateway logged `unsupported_json`, `has_tool_calls=true`, `rejected_field=tool_call_arguments`, and `detail=rejected_numeric_value`. Teams emitted `turn.failed` with `pii_protection_failed`, without tool execution events or a final assistant text event; BudgetMind persisted no response.
- The deployed assistant-response diagnostic maps both a JSON number with at least seven total digits and a numeric literal rewritten by the analyzer to `rejected_numeric_value`. It does not record which branch fired, the value, the argument name, or the tool name. Earlier instances of `unsupported_json` cannot be attributed retroactively to the same guard.
- The second turn was admitted at 11:00:24 CET. The private snapshot, one-page Mistral OCR, initial anonymization, and OpenRouter orchestrator call all completed. Teams emitted both `agent.text.done` and `turn.completed`; BudgetMind persisted the answer and marked it complete at 11:01:19 CET.
- BudgetMind points to the ordinary local Teams runtime, whose edge listens on `127.0.0.1:18111`. Its gateway uses `http://pii:5005` on the shared Compose network. Local analyzer logs show successful analysis requests from that gateway during both turn windows. The separate `envai-teams-verda` runtime on `127.0.0.1:28111` points at Verda and was not on the Din Din path. In the checked seven-day Din Din provider-invocation window, only Mistral and OpenRouter appear, with records on December 9 and 10. The analyzer requests are verified separately from provider invocation accounting.

## Interpretation

The failed PDF turn reached the model and stopped at final privacy validation of a proposed tool call. This is different from the earlier storage write refusal and the DOCX failure during OCR submission. The successful PDF verifies the end-to-end local path, not a Verda-backed PII deployment. A future regression test should isolate the numeric guard with synthetic arguments and keep the privacy validation in place.

## References

- [PII anonymization guide and Verda setup](../../../docs/guides/pii-anonymization.md)
- [Gateway analyzer configuration](../../../apps/execution-plane/internal/gateway/pii.go)
- [Assistant response protection](../../../apps/execution-plane/internal/orchestrator/privacy.go)
- [Din Din local test operations](../operations/2026-12-09-din-din-local-test-credit.md)
- [Separate Verda local startup](../operations/2026-11-26-envai-teams-verda-local-startup.md)
