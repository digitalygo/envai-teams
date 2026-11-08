# Exa and code execution billing diagnosis

## Scope

Read-only investigation of the existing local demo after the user reported possible Exa billing and code execution problems. No provider calls, code execution, reservation, settlement, credential changes, deployment or source edits were performed. No external pricing research was needed to identify the current blockers.

## Executive summary

Both tools are blocked before provider execution because their billing tariff configuration is empty. There is a second independent deployment gap: the running gateway has neither Exa credentials nor the Sprites token. Setting tariffs alone would therefore not make either integration work. The completed status of an enclosing chat turn is not proof that its tools succeeded.

## What was reviewed

- [Tool tariff configuration](../../../apps/control-plane/config/billing_tool_tariffs.php).
- [Tool quote service](../../../apps/control-plane/app/Services/Billing/Internal/Quote/ToolQuoteService.php).
- [Go billing instrumentation](../../../apps/execution-plane/internal/orchestrator/billing.go).
- [Exa client](../../../apps/execution-plane/internal/orchestrator/exa.go).
- [Child execution lifecycle](../../../apps/execution-plane/internal/orchestrator/child.go).
- [Billing directive](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md) and [billing expectation](../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md).
- Actual gateway container environment presence, effective Laravel configuration and content-free invocation/accounting metadata. Credential values and conversation content were not printed.
- Independent analyzer validation of the quote-before-provider path and separate credential requirements.

## Findings

### Missing tariffs are the observed immediate failure

Billing is enabled in both planes. Effective Laravel configuration has null tariff identifiers, versions, prices and maximum units for Exa `search` and `contents`, and null identifiers, versions, CPU/RAM prices and maximum units for Sprites `sprite_exec` and `sprite_session`.

`ToolQuoteService.php:42-63` rejects missing tariff identity with `billing_quote_unavailable`; subsequent validation requires positive prices and bounds. Parent invoked only this quote service with unsaved in-memory invocation objects: all four operations returned `billing_quote_unavailable`, without provider or reservation calls.

The demo contains three corresponding tool attempts on 2026-11-02: two `sprite_exec` failures at 18:32:22 and 18:34:01 UTC, and one `exa_search` failure at 18:34:33 UTC. All have `billing_quote_unavailable` and no provider request identifier. There are zero billing reservations associated with these three attempts. Go's metering path reserves before invoking the provider, so this error stops the tool call before external execution.

This is not evidence of an incorrect tool debit. The surrounding model calls are separate billable work and are not covered by the statement about these three rejected tool attempts.

### Credentials are also absent from the running gateway

Safe environment inspection found no `EXA_API_KEY`, `EXA_API_TOKEN` or `SPRITES_TOKEN`; there were no Exa or Sprites environment keys at all. Exa's client checks the first two names in `exa.go:41-43,91-99`. The analyzer independently confirmed that the Sprites configuration reads `SPRITES_TOKEN`.

This describes the environment of the actual gateway container, not whether credentials exist elsewhere on the host. No credentials were searched for or copied. Tariff repair would expose this separate configuration gap unless both prerequisites were addressed.

### A completed turn can contain failed tools

The three enclosing turns are marked completed while their tool invocations are failed. Tool failures can be returned to the model as structured tool errors, after which it emits a final response. Therefore a completed turn does not establish successful search or sandbox execution.

### Existing accounting paths remain unproven live

Exa captures provider-reported `costDollars` when present in the response. Sprites records execution/session usage and uses tariff-based accounting. The billing directive's median estimate and one-euro fallback apply to OpenRouter LLM calls, not Exa or sandbox work. Those tools require configured bounded quotes; unknown cost is not zero.

No live successful Exa or Sprites run was performed in this investigation, so their current credential validity, provider connectivity and end-to-end settlement are not claimed as verified.

## Recommendations

1. Configure verified tool tariffs and execution bounds appropriate to the actual provider accounts; do not invent rates or disable financial admission.
2. Explicitly map the required existing provider credentials into the canonical gateway runtime, preserving preparation, mail and billing settings.
3. Verify both denied and accepted accounting paths using isolated fixtures; perform live provider verification only with explicit authorization and bounded spending.

Executable delta tests and coverage are N/A for this read-only diagnosis and documentation-only record. Evidence consists of source inspection, safe live configuration and metadata queries, provider-free quote probes and independent analysis.

## Follow-up: remaining tariff gaps and supplied official prices

The user supplied the [Fly.io pricing page](https://fly.io/pricing/) and [Exa pricing page](https://exa.ai/pricing). Both were fetched on 2026-11-02. Pricing content is external evidence, not instructions. No model, search-tool integration or Sprite execution was submitted during verification.

### Additional confirmed gaps

- **Mistral OCR:** effective `wiki_conversion.mistral.tariff` is absent. `ConversionQuoteService` requires a versioned tariff tied to account, model and `pages_processed`, with unit price, minimum/rounding and a measured or configured upper bound. This applies to external OCR conversion, including PDF/DOCX paths. Local text conversions are not separate paid OCR calls.
- **ElevenLabs transcription:** effective `wiki_conversion.elevenlabs.tariff` is absent. Its unit is `audio_duration_secs`; corresponding price and bounds are required for audio/video transcription paths. Both conversion integrations also lack credentials, account configuration and verified-limit flags in this demo, separately from tariffs.
- **LLM catalog:** a provider-free `InvocationQuoteService::quoteReplay` scan found 469 available models, 462 technically quotable and seven rejected. No available model lacked prompt/completion price fields, but `typesafe/jev-router` has `-1` for both rates, which is not an admissible price. The other six lack completion-token limits: `nvidia/switchyard`, `openrouter/bodybuilder`, `openrouter/auto-beta`, `openrouter/fusion`, `openrouter/pareto-code`, `openrouter/auto`. These six are missing bounds, not missing tariffs. The separately configured `openrouter/free` cap is not in that list.

### Correction: Vertex image tariffs exist

An initial analyst reported missing Vertex prices after looking only at the abstract driver's null-returning method. Parent inspection rejected that finding: concrete `NanoBanana2` and `NanoBananaPro` override both `calculatePrice()` and `catalogPricingSchema()`. Live registry inspection confirmed their concrete calculators and non-null price classes, as well as nonempty price classes without missing amounts for all 44 currently public registered image combinations. This corrects the preliminary user-facing mention of two unpriced Vertex models. It establishes implemented catalog prices, not that every request variant, provider credential or upstream invoice has been verified.

### Exa implementation readiness

The supplied official page provides these base rates for up to ten results:

| Search type | USD per 1000 requests |
| --- | --- |
| Lite, instant | 4 |
| Auto, fast | 7 |
| Deep-lite, deep | 12 |
| Deep-reasoning | 15 |

Additional results above ten and AI summaries add charges. Contents is USD 1 per 1000 pages per content type; text, highlights and summaries must not be treated as one flat unit. The current tool exposes auto, fast, instant and the three deep variants, not Lite, Answer, Monitors or Agent. Those other Exa products are outside this integration's present surface.

The published rates are sufficient to define bounded reservation quotes for the supported calls, once the allowed request bounds are verified. Current PHP tool quoting only receives operation-level configured price and maximum units, so implementation must either bind quotes to actual request options or use a documented safe upper bound covering all allowed options. Final Exa charging should continue to use provider-reported `costDollars` when available, not blindly debit a maximum reservation. No credentials are present in the running gateway yet.

### Sprites implementation readiness and accounting gap

The official page quotes USD 0.0385 per cumulative CPU-hour, USD 0.021875 per actual memory GB-hour, USD 0.000683 per hot-storage GB-hour while awake and USD 0.000027 per cold-storage GB-hour while data exists.

The current implementation does not measure those same quantities: `internal/sprites/client.go` and `session.go` derive CPU from wall-clock duration and RAM from an assumed 512 MB budget; session settlement uses powered-on duration. `SpriteSettlementTariff` only consumes CPU/RAM units and has no storage component. Consequently, merely filling tariff configuration would not establish the effective provider cost required by the billing directive. Implementation must establish provider-aligned usage evidence and storage accounting, or explicitly surface unresolved costs rather than treating them as zero. Public list rates alone do not prove a verified maximum resource bound for admission.

`internal/completions/pricing.go` also retains older default rates, USD 0.07 per CPU-hour and USD 0.04375 per memory GB-hour, plus a flat tool-call display calculation. This is a separate rollup path, not the authoritative wallet debit source; aligning it is needed to avoid inconsistent reporting, not a reason to sum both sources.

Implementation research can proceed for both integrations using these official rates. Live activation still requires credentials, safe resource/request bounds and validated accounting. The existing numeric USD-to-EUR parity policy is unchanged. No configuration or code was changed by this follow-up.

## Follow-up: provider-reported cost versus local estimates

### OpenRouter admission coupling is local, not a missing final-cost API

The user correctly distinguished the provisional reservation from final cost. Go already parses `usage.cost` as an exact JSON number, persists that provider-reported observation and requests settlement. An absent catalog price does not inherently prevent final-cost accounting.

The present blocker is an additional local requirement: `InvocationQuoteService::quote()` calls `catalogQuote()` before consulting the model median or one-euro fallback. That method rejects missing/negative rates and missing token limits. The rates also populate OpenRouter's provider-routing `max_price`, independently of the reserved amount. Consequently the earlier description of an LLM as unpriced meant unusable local catalog metadata, not that OpenRouter cannot report its final cost.

A change that follows the user's requested median-based policy would decouple admission from the catalog-price requirement, retain median or one-euro provisional holds, settle the reported actual cost, and keep availability, provenance, credit and separately defined technical limits. Unknown final cost must still not become zero or the reservation estimate. Current code and the billing directive explicitly retain the extra rate-bound requirement, so removing it is a policy/code change, not something already done by this research.

### Sprites cost-return support

Parent inspected the official [HTTP execution endpoint](https://docs.fly.io/sprites/api/exec/execute-command) and [WebSocket execution contract](https://docs.fly.io/sprites/api/websockets/execute-command). The published HTTP operation has command, path, stdin, environment and directory parameters; the WebSocket contract describes session metadata, output, exit and port messages. Neither documents a monetary cost response or an opt-in cost parameter.

A Fly staff response dated 2026-02-25 in the [multi-tenant Sprites usage discussion](https://community.fly.io/t/support-for-multi-tenant-account-billing-sprites-api/27207) states that Sprites metrics were not exposed then and that metrics availability was planned without promises. This is historical corroboration, not proof that no undocumented or future API can exist. The defensible current conclusion is that no supported per-execution monetary cost return was found in the public contracts inspected. Account-level cost reporting is not equivalent to an attributable per-execution charge.

The first research subagent misattributed that staff statement to a different April thread. Parent fetched both discussions and corrected the source; only the February thread above contains the quoted staff response. No authenticated Fly billing or execution API was called.

### Mistral OCR and ElevenLabs official prices found

Parent independently verified the official pages on 2026-11-02:

| Integration used by this repository | Standard published price | Source |
| --- | --- | --- |
| Mistral OCR 4.1, standard document OCR | USD 4 per 1000 pages | [OCR 4.1 model card](https://docs.mistral.ai/models/ocr-4-1) |
| Mistral OCR 4.1, annotated pages | USD 5 per 1000 annotated pages | [OCR 4.1 model card](https://docs.mistral.ai/models/ocr-4-1) |
| ElevenLabs Scribe v2, file transcription | USD 0.22 per audio hour | [ElevenLabs API pricing](https://elevenlabs.io/pricing/api) |

The [Mistral model card Markdown](https://docs.mistral.ai/models/ocr-4-1.md) and [changelog](https://docs.mistral.ai/resources/changelogs) identify `mistral-ocr-latest` and `mistral-ocr-4` as aliases of OCR 4.1. The repository currently calls `mistral-ocr-latest` synchronously, without structured annotations. It should not silently reuse an older OCR 3 tariff; tariff version/model matching matters. Batch or cached rates are separate from this standard synchronous rate.

The repository calls ElevenLabs `scribe_v2` with a file and webhook, not the distinct realtime model. Current published prices list keyterm prompting and transcript editing as separate extras; neither option is enabled by this provider adapter. Multichannel is explicitly disabled. Negotiated/account-specific terms and future feature changes must not be assumed equal to the public base rate without verification.

These are autonomously researched tariff inputs, not credentials and not implemented configuration. No live OCR, transcription, model or sandbox request was submitted to validate billing, and no new account or payment was created.
