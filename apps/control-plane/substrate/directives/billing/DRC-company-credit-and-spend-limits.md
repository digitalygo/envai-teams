---
type: logic
priority: critical
area: billing
---

# Company credit, top-ups, and spend limits

## Purpose & context

Envai Teams needs a prepaid money model. A company owns one euro wallet. Paid work consumes it at the effective provider cost, projects and API keys can carry spend caps, and the company can top it up through Stripe, manually or automatically. This directive is the normative authority for the wallet, the pricing convention, caps and their resets, reservations and settlement, Stripe top-ups and the automatic top-up, the money channel between the planes, the two ATP billing events, the typed HTTP error, role rights, privacy and media retention, and rollout.

The business outcomes are defined in [Company credit and spend limits expectation](../../expectations/billing/EXP-company-credit-and-spend-limits.md). The execution plans are `substrate/traces/plans/2026-10-30-company-credit-billing.md` and, for statistical model-median LLM reservations, `substrate/traces/plans/2026-11-01-model-median-credit-reservations.md`, whose baselines are the authority for phasing and evidence. Where this directive touches an area owned by another directive, the touch is minimal and stated there:

- [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) for principals, the permission matrix, attribution, and media aggregates.
- [Control and execution plane directive](../infrastructure/DRC-envai-aaas-control-execution-plane.md) for schema authority, Go grants, Redis, and rollout order.
- [Chat execution model directive](../streaming/DRC-envai-aaas-chat-execution-model.md) and [Streaming interface directive](../streaming/DRC-envai-aaas-streaming-interface.md) for chats, turns, and ATP v3.
- [Generation-scoped media retention directive](../images/DRC-generation-scoped-media-retention.md) for the retention boundary this directive must not weaken.

Status: the wallet, payments, caps, internal money channel, ATP billing events, and console screens are implemented in source and are off by default until an operator activates them (see rollout and the [billing operator guide](../../../../../docs/guides/billing.md)); statistical model-median LLM reservations are implemented and verified in source, with evidence in `substrate/traces/plans/2026-11-01-model-median-credit-reservations.md`. The provider billing activation plan (`substrate/traces/plans/2026-11-02-provider-billing-activation.md`) records implementation and deployment evidence per slice. The user-approved Mistral OCR no-hold admission and post-execution settlement exception, including incremental schema support for zero-valued OCR admission records, is implemented and locally verified in source on 2026-11-05; it is not activated in the live runtime. Deploying that source slice requires applying `2026_11_05_000001_add_admission_mode_to_billing_reservations` before serving the new code, with no database reset or reseed. This directive does not claim a deployment, a verified real Stripe account or payment, or completed quality verification.

## Actors and roles

- **Company admin**: reads the company wallet and its transactions, tops up, configures the automatic top-up, and sets project and key caps in own company.
- **Global super admin**: same powers on every company.
- **Company user**: assigned to projects. Reads the remaining limits that apply to the assigned project and its keys. Cannot read the wallet, cannot top up, cannot configure the automatic top-up, and cannot set or raise any cap.
- **Project key**: a project credential with no financial management at all. It cannot read the wallet, top up, change caps, or see sibling project consumption. It still reads events and history and still requests Stop when credit is exhausted.
- **Human session**: may fund the wallet and manage caps when authorized. A session never starts paid AI work. Funding is not spending.
- **Laravel control plane**: sole owner of money. It holds wallet, caps, reservations, ledger, and Stripe state.
- **Go gateway**: asks Laravel for admission and settlement. It holds no money grants.
- **Stripe**: external payment and tax provider. Its objects are verified, never trusted from the browser.

No new role is created. The tenancy permission matrix gains the financial operations above as an explicit extension, not as a new principal.

## Implementation requirements

### Wallet and money primitives

- One wallet per company, denominated in EUR. Projects and keys have caps, never separate wallets, and setting a cap moves no funds.
- Amounts are exact decimals with 12 fractional digits (`NUMERIC(30,12)` compatible). Never use `float`. Never round per token or per call to cents. Stripe amounts use minor units.
- The wallet tracks posted balance, active reservations, and available (posted minus reservations). Entries are append-only movements with idempotency keys. A correction is a compensating movement, never an edit or delete.

### Provider cost convention

- When an upstream cost substitutes for a missing customer tariff or is the settlement basis, its USD numeric value is the EUR amount. No exchange rate, foreign exchange source, conversion step, or exchange-rate table is introduced.
- The billing calculation adds no separate markup to the selected tariff or provider-cost fallback. The catalog-managed OpenRouter customer amount may differ from the retained supplier cost.
- EUR provider costs are unchanged. Costs in any other currency are not treated as 1:1 automatically: they stay unpriced for wallet purposes and, while billing is enabled, the paid step that would incur them fails closed or is held as unknown until a separate decision exists, except when a valid frozen OpenRouter catalog calculation determines the EUR customer charge. The currency question is closed and is not reopened here.
- The original provider cost observation (amount and currency, for example USD) is retained unchanged. The wallet movement points to that observation and records the final EUR customer amount separately.
- Actual provider cost is the canonical settlement basis except for managed OpenRouter model tariffs below and the existing Fly.io Sprites approximation. Exa `costDollars` stays actual cost, and OCR and ElevenLabs unit work keeps its existing published tariff. Neither exception authorizes approximation for unrelated providers or categories.
- Each cost category has one canonical source. Wallet debits never sum `completions` and `ai_invocations` projections of the same work. The float rollup used for turn totals is never a debit source.

### Temporary Sprites approximate settlement

- Until the Sprites provider is replaced, and by explicit user approval, Sprite settlement is a versioned approximation of wall time at 1 CPU and 0.5 GB RAM using the official Fly.io rates of `0.0385` USD per CPU hour and `0.021875` USD per GB hour (numeric USD to EUR parity applies). The rate version is frozen at admission reservation and used at settlement, matching frozen tariffs.
- Storage cost is omitted from the approximation. The observation is recorded as an explicit approximation, never as an actual provider report, and is not a `provider_reported` sample.
- Power and cleanup durations are finite and bounded. An unknown outcome is not free: its hold stays open under the existing unknown cost rule.
- This is not a general permission for approximate costs. It ends when a replacement provider reports actual cost, and a new directive revision must then remove it.

### Top-up fee and tax

- A manual or automatic top-up requests a nominal credit amount. The fee is 550 basis points of that nominal amount, applied to top-ups only, rounded half-up to the cent. The customer pays nominal plus fee, plus VAT.
- Examples: nominal `100.00` credit costs `105.50` plus VAT (fee `5.50`). Nominal `10.00` credit costs `10.55` plus VAT (fee `0.55`).
- The wallet receives only the nominal amount. Fee and VAT are never spendable credit.
- VAT is computed by Stripe Tax from the configured tax setup. No fixed rate such as 22 percent is coded or assumed.
- Every top-up freezes the fee policy version, the paid amount, the nominal credit, the fee, and the tax at creation. A later policy change never reprices a started payment.
- Refunds and disputes are compensating movements. They never erase history. A reversal that cannot be reconciled leaves a conservative, visible financial state, not an invented formula.

### Stripe top-ups

- Manual top-up is a one-off Checkout payment in EUR, created by Laravel for an authorized company admin or super admin, with CSRF on the human endpoint. No subscription is used.
- The browser never declares a payment successful, and the success redirect credits nothing.
- A dedicated public webhook authenticates by Stripe signature over the raw body and a bounded timestamp window, in place of CSRF on that route only. It stores the event durably, answers quickly, and processes asynchronously.
- Credit is posted once per payment object, not once per event identifier. Amount, currency, customer, test or live mode, and the link to the local top-up are verified. Only a payment that is actually paid credits the wallet. `no_payment_required`, processing, and pending payments do not.
- Duplicate, concurrent, and out-of-order deliveries never duplicate credit.
- Payloads, card data, and secrets are never logged or stored beyond what reconciliation needs. Transport is an approved split. The official Stripe SDK (`stripe/stripe-php` 22.1.0, API version `2026-09-30.endive`) is used for webhook raw body signature verification. Ordinary Stripe REST calls use the Laravel `Http` client with a pinned `Stripe-Version` header, so the existing global HTTP isolation and `Http::fake()` keep tests from making any live call. The SDK is not used for those calls because its global static `ApiRequestor` HTTP client cannot be faked through Laravel `Http` (it would bypass the test guard) and is unsafe to share across requests under FrankenPHP. No custom cryptography is added. Not every Stripe API request goes through the SDK.

### Automatic top-up

- Opt-in, off by default, and company-scoped. Enabling and disabling are explicit actions by an authorized human, with documented off-session consent (when it charges, how the amount is determined, how to cancel).
- Amount is at least `10` EUR nominal. Threshold is at least `5` EUR nominal. A balance equal to the threshold has not crossed it. Only a posted balance strictly below the threshold triggers.
- The trigger observes the posted balance, not available-after-reservations. A provisional hold never causes a charge.
- A downward crossing of the posted balance opens one episode. At most one automatic top-up is pending per company. Webhooks, redirects, toggles, and credits never chain further charges. A top-up that leaves the balance below threshold does not charge again until a new downward crossing re-arms the episode, and the interface reports the remaining shortfall.
- Enabling while the posted balance is already below threshold states the possible first charge in the consent.
- Disabling blocks new authorizations and cancels queued work that has not been authorized. A payment already sent to Stripe may still succeed, and a successful payment is credited exactly once even after the option was disabled. The transition into submitting is serialized with the toggle.
- The off-session payment method requires valid consent. Authentication required (SCA), unknown outcome, or failure never advance credit, never retry in a loop, and stay visible with an authenticated recovery path.
- The automatic top-up minimums are not applied to manual top-ups.

### Spend caps

- Caps exist at two levels, project and API key. A cap is absent, or an explicit amount. Zero is an explicit cap of zero, not unlimited.
- A cap resets on a calendar (hour, day, week, or month, positive frequency, anchor, IANA timezone) or never resets and is then a forever cumulative cap.
- Periods are computed or recorded entities, not a column zeroed by a cron. Missed periods during downtime grant no extension and no double renewal. A reservation belongs to the period in which it was authorized, and a late settlement updates that period.
- A cap counts only new financial consumption from its activation. No backfill of earlier observed costs.
- Changing an amount never clears consumed spend. Changing the calendar keeps the current period and adopts the new schedule at the next future boundary. Lowering a cap below spent plus reserved blocks new reservations and never cancels cost already authorized.
- A cap reset never touches the wallet, and wallet top-ups never reset a cap.
- Every new spend must be covered at admission by company available credit, the project cap remainder, and the paying key cap remainder, in one transaction with locks in a stable order (requiring full coverage of the hold for reserved steps, and strictly positive available credit and active cap remainders for the Mistral OCR no-hold exception below, whose final settlement may overshoot the remainder at admission). A new key never recreates company credit or project remainder.
- Only company admins and super admins set, change, or raise caps. Assigned users read the limits that apply to them and never raise their own. Keys never manage caps.
- The existing no cumulative per-chat budget rule is unchanged. Wallet and caps are scoped to company, project, and key, never to the sum of one chat history.

### Reservation and settlement

- With EnvAI billing disabled, provider-backed product features keep working without new EnvAI financial admission or debit. Existing authorized charges keep their normal reconciliation. Protected chat OCR binds the billing requirement atomically to the validated submission, not the current configuration at receipt time. Its document, authorization, privacy, expiry, and one-submit rules apply in both modes.
- Every paid step passes atomic admission before it runs and settles after it observes: orchestrator and subagent model calls, compaction, title generation, billed tools, Sprites, wiki, attachment conversion, and media. Not only the first message. Every paid step places a positive monetary reservation before paying except Mistral OCR (PDF and DOCX) conversion work under the explicit no-hold exception below.
- A reservation covers a verifiable maximum cost or an explicit bounded rate, with two explicit exceptions: OpenRouter LLM invocations (orchestrator, subagent, compaction, and title generation through the shared client) reserve a statistical model/reasoning estimate when the catalog manages the model, with the legacy model median retained only for unmigrated rows instead of the full context-window theoretical maximum, and Mistral OCR (PDF and DOCX) wiki and attachment conversion work performs admission without a monetary reservation or billing page pre-count. Billed tools (including Exa), ElevenLabs audio transcription, other non-LLM wiki and attachment conversion work, and media keep verified maximum or explicit bounded-rate quotes and positive monetary holds, and fail closed when unquotable while billing is enabled. Sprites reserve under the temporary approximation exception, using the bounded provisional CPU and RAM rates of the Sprites approximation section, not a verified actual provider maximum, and fail closed when those rates are unavailable. A refusal creates no turn and no completion and never invokes the provider.
- For Mistral OCR (PDF and DOCX) only, by explicit user request to avoid pre-execution latency and explicit user confirmation of the resulting overage risk, no monetary credit reservation is held and no billing page pre-count or configured page-maximum bound is required before calling Mistral. No new DOCX rendering service is introduced for Wiki conversion, direct/prior historical runs, or non-`docx_pdf` paths; new protected chat DOCX attachments are governed by the `docx_pdf` rule in the next bullet. Existing PDF integrity, password, and completeness validation checks remain mandatory; only the billing page pre-count and billing page-bound requirement is removed. At admission, within the same distributed PostgreSQL critical section and lock order, the company wallet must not be in a financial-review lock, company available credit (posted balance minus active reservations from other providers and steps) must be strictly positive (`> 0`), every active project and paying API key cap must have a strictly positive remainder (`> 0`), and a valid frozen exact model-, account-, unit-, and version-matched Mistral OCR page tariff must be present. Admission creates a strictly attributed, source-bound durable admission and settlement record (verified against the persisted invocation, provider, purpose, active attempt, owner, claim, fence, project, and paying key) with the frozen tariff snapshot and a held amount of exactly `0.000000000000` EUR, never a technical epsilon (`0.000000000001` EUR) and never a placeholder or fallback price. Ordinary reservation paths for all other providers continue to reject zero holds. Supporting durable zero-hold Mistral OCR admission records requires a narrowly scoped incremental Laravel schema migration in source that operators must apply before running the new code, with no live demo migration or database reset performed as part of the policy or source slice. When Mistral OCR completes, final settlement multiplies the provider-reported `usage_info.pages_processed` by the frozen matched page tariff and idempotently debits the full cost against the company wallet, the reservation's project cap period, and the paying key cap period even when the cost exceeds the credit or cap remainder that was available at admission, which may drive the company wallet negative and overshoot active project or API key caps. If the Mistral OCR outcome is unknown, the durable record stays in an unresolved accounting state: it is never settled at zero or treated as free, never triggers a blind provider replay to learn the cost, and holds no monetary reservation on the wallet for the new zero-hold record. Existing nonzero reservations (including any prior nonzero OCR reservations) keep their original hold, settlement, and release semantics until settled or released normally.
- By explicit user approval, superseding the no-DOCX-render rule for new protected chat DOCX attachments only: the original DOCX is conserved unchanged, a local isolated renderer produces a validated PDF artifact of kind `docx_pdf` pinned to the originating attachment revision and authorized send, and only that validated PDF is admitted to Mistral via a private short-lived URL. If conversion is invalid or incomplete, processing aborts before calling Mistral with no fallback to sending the original DOCX. For protected chat attachments of type XLSX and CSV only, when Teams itself generates a complete, validated server-controlled PDF representation (all sheets, rows, and columns with no formula evaluation or external execution) and submits that PDF to Mistral, that OCR likewise uses the PDF no-monetary-hold policy above. Eligibility for all such rendered PDFs is scoped to a server-controlled PDF artifact with immutable provenance to the originating attachment revision and authorized send, never client-supplied MIME types or extension renaming. Zero hold does not mean free: admission still requires strictly positive available wallet credit, strictly positive active project and paying API key cap remainders, no financial-review lock, and a frozen exact matched Mistral OCR page tariff; there is no monetary pre-count, actual processed pages (`usage_info.pages_processed`) are charged idempotently, privacy handling after OCR remains unchanged, and unknown outcomes stay unresolved with no blind provider replay. Server-side PDF completeness validation remains distinct from billing pre-count and does not reintroduce a billing page pre-count or page-maximum bound. Wiki runs, prior historical runs, direct XLSX, CSV, or raw protected chat DOCX submission to Mistral, and other raw attachment types including TXT remain unchanged and excluded from this rendering approval, with no new pricing chosen for them here.
- For catalog-managed OpenRouter LLM invocations, reserve the P95 of known completed paid responses for the exact requested model and selected reasoning effort. Use at least 10 positive canonical provider-report observations in USD or EUR; each invocation contributes at most one sample under existing observation precedence. Prefer the corresponding settled EUR customer amount, excluding a managed invocation with a frozen tariff pending settlement; old completed invocations without a frozen tariff can contribute the corresponding provider cost under numeric parity. Unrecorded historical reasoning contributes only to the aggregate. Quotes, holds, and unresolved managed costs do not contribute. The legacy median calculation remains limited to unmigrated model rows.
- For managed models with fewer than 10 samples at the selected reasoning effort, reserve the configured fallback (`BILLING_LLM_FALLBACK_HOLD_EUR`, default `1.000000000000` EUR), not a different reasoning effort or the all-reasoning aggregate. Legacy models use the same fallback only when they have no median. A valid zero estimate keeps the `0.000000000001` EUR technical minimum hold, which is not a debit. The provisional hold is not a customer price. Availability and validity of context bounds are still required. Managed model rates are customer tariffs, never sent as provider `max_price`; the legacy quote may still emit valid provider caps. The legacy completion bound remains required in the internal quote contract: a null value falls back to 4096 clipped to context, while an invalid non-null value is rejected.
- By explicit user approval, the Go OpenRouter paths (the shared Go OpenRouter Chat client via `OpenRouterClient.Chat` and `OpenRouterClient.ChatStream` for orchestrator, subagent, compaction, and title calls, and the wiki Decisions client) omit any automatic `max_tokens` at every level: top-level request, `provider.options.<slug>`, and any other field. No replacement token parameter and no history truncation is introduced, and no per-agent `maxTokens` is added. The provider's current default and hard limits apply: this is neither an unlimited output claim nor proof of a real provider-side fix. The internal quote and reservation response keeps the required `max_tokens` field and its PHP producer rules unchanged for older peers. Go decodes that field but ignores it when building requests, and does not reject a zero or negative value on that field alone. PHP admission is not claimed to stop reading catalog bounds, and the availability and context guards are unchanged. The existing handling of `require_parameters` and trusted routing applies. Legacy malformed or partial provider caps still fail closed in Go and release the reservation with no-call proof; managed customer tariffs are never treated as provider caps. This behavior is verified in unit tests without deployment or live paid provider call proof.
- The shared cost cache keeps model/effort estimates and the legacy medians for six hours and rebuilds on a cache miss. The existing `billing:compute-model-medians` job refreshes both every six hours on one server without overlapping; query errors never become a zero hold. Authenticated model catalog reads can expose aggregate and per-effort EUR cost statistics: discrete P25, P75, and P95 when at least 10 valid responses exist, otherwise an insufficient-data status. Neither individual costs, tenants, dates, nor sample counts appear in the model estimate. The four cost bands compare P95 against the P25, P50, and P75 cutoffs of the available model-aggregate P95 values.
- The wallet retains reserved credit (`reserved_amount` in storage, `reserved` in wallet JSON). The historical quote field `max_amount` carries the estimated hold, not a final price ceiling. Provider technical bounds are separate; the required legacy `max_tokens` field remains unused on the provider wire and `max_price` is optional.
- Admission and reservation remain atomic under the existing PostgreSQL lock ordering for the company, project, and key. For example, with `1.00` EUR available, one `0.70` EUR hold leaves only `0.30` EUR free; another `0.70` EUR hold is rejected until capacity changes. Inference itself is not serialized.
- A reservation freezes its hold at admission. For managed models it also freezes the available per-million-token rates from the exact catalog Git revision. Retries reuse the frozen hold and never create a second hold or take a new tariff. Reconciliation does not read prices from the current revision.
- OpenRouter settlement settles an explicit valid `provider_reported` zero cost in a supported currency (`USD` or `EUR`) at `0.000000000000` EUR regardless of token usage or frozen rates (non-provider zero is not an explicit zero). When a positive verified `provider_reported` cost in `USD` or `EUR` and a valid frozen catalog calculation both exist, settlement charges the higher of the two after 1:1 USD-to-EUR numeric parity at the 12-decimal EUR scale. When only one is verifiable, settlement uses the verifiable amount: a usable positive `provider_reported` cost when frozen rates or usage dimensions are missing or unusable, or the frozen catalog calculation when the supplier cost is missing or unusable (for example `unknown` provenance, `null` amount, non-`provider_reported` provenance, or unsupported currency) and complete valid `input_tokens`, `cached_read_tokens`, `cached_write_tokens` (with optional `cached_write_1h_tokens`), and `output_tokens` counts (including legitimate zeros) exist alongside valid frozen catalog rates. The frozen catalog calculation computes each non-zero token class (`prompt` excluding cached read and write, `completion`, `input_cache_read`, `input_cache_write` excluding 1h writes, and `input_cache_write_1h`) times its rate divided by one million, summing before half-up rounding once to 12 decimals so cached tokens are not counted again at the normal input rate. When neither a usable provider cost nor a valid catalog calculation exists, incomplete or inconsistent usage keeps the hold open as `unknown` with reason `unknown_cost` (retaining `negative_cost` for a negative amount or `unsupported_currency` for a non-negative unsupported-currency amount when non-`unknown` provenance, amount, and currency are present), while complete valid usage with a missing or unusable frozen tariff (including an invalid frozen revision or a missing rate for a non-zero token class) overrides that reason and stays distinctly pending as `unknown` with reason `missing_pricing` rather than inventing zero or any rate. The supplier amount itself is never converted. Replaying the same already-settled OpenRouter observation preserves the posted historical debit without repricing, while a genuine replacement by a different canonical observation preserves existing `consumption_adjustment` semantics. In every settled case, the full customer amount is debited idempotently even when it exceeds the hold, so the balance and active caps can overshoot and further admissions can be refused.
- An unknown cost is not zero and is never settled at a statistical estimate or a provisional hold. A hold with unknown outcome is never freed by TTL, client loss, or end of turn. Recovery never repeats a provider call to learn its cost.
- Attribution is immutable per turn: project and paying key are fixed at admission, as the tenancy directive defines.
- The posted balance may become technically negative only through costs already incurred (an actual cost above its reservation, an already-started Mistral OCR job settling above the unreserved remainder at admission, or a reversal). It is reconciled and signaled. A negative or empty wallet, or an exhausted active project or API key cap, never allows a new paid admission or reservation.

### Internal money channel

- Laravel is the sole money owner. The gateway never receives money DML grants, no money table is added to the Go role, and the gateway never talks to Stripe.
- Go calls Laravel over a dedicated internal HMAC channel with its own secret, separate from the cron and wiki service secrets and never reused from a public key. The channel is not exposed by the edge.
- Each call is source-bound: it carries the project and key provenance plus the proof of the originating work (intent, claim, fence, turn, or operation), and Laravel revalidates tenant and fence. A declared project alone is never proof. Replays are rejected or return the original result. Anything not provably bound fails closed.
- An unavailable channel blocks new paid operations only. It never blocks reads, SSE, Stop, or settlement of work already admitted.

### Media

- Reservations and per-generation contribution markers live inside the ephemeral generation graph. While the graph lives, the wallet and caps are updated by difference.
- After purge, only the allowed aggregate by project, key, UTC day, currency, and category survives, with exact totals and counters of priced and unknown observations.
- No persistent per-generation financial ledger, hash, or replacement opaque identifier exists. A permanent per-generation journal, even without its identifier, is forbidden. The planned separate project-scoped typed no-TTL image-generation summary projection (not yet implemented) is strictly non-financial: it will never store per-generation costs, currencies, prices, fees, API key IDs, or idempotency hashes, and any live cost shown in the console will be read from the active generation graph only while `now < expires_at` and the Redis unwrapping key is available, becoming `null` at expiry or key loss.
- Unknown holds on media are never auto-released as a side effect of purge. Purge is never delayed to reconstruct a bill.

### Version-pinned fallback image generation financial policy

By explicit user approval on 20 November 2026, a narrow financial scope exception (`verified-fallback-v1`) applies only to newly accepted, version-pinned image fallback generations that execute at least two total attempts. It is not a general waiver for AI or media work, and it is strictly non-retroactive: legacy unmarked operations and the three historical unknown-cost holds remain untouched.

- **Customer charge vs. supplier cost**: the customer is billed the exact `decimal:12` sum of verified priced attempt costs (including priced failed attempts) under 1:1 USD-to-EUR numeric parity with no FX and no margin. Any unpriced attempt that is a certain provider-confirmed failure or a trusted explicit upstream rejection is absorbed by the application with `unknown` supplier source provenance (never `0` as a supplier cost) and is not held against the customer. Original supplier amounts and currencies are retained unchanged.
- **Non-absorbed outcomes**: ambiguous or uncertain outcomes (transport errors, timeouts, unusable 2xx responses, cancellations), unpriced successes, missing prices with a known unsupported currency, and direct or single-attempt non-fallback generations are never absorbed; they keep the normal unknown-hold or normal settlement rules. A generic failure status alone never classifies an attempt as free.
- **Frozen absorbed set**: the set of absorbed failed unpriced attempts is frozen server-side before first settlement. If supplier prices arrive later for those absorbed attempts, they are never retroactively charged to the customer; supplier accounting and `unknown` source counters remain accurate.
- **Server-owned policy pin**: policy pinning (`verified-fallback-v1`) and absorption state live in private server-owned metadata (`usage` / `price_breakdown`) recorded at new acceptance only, never in client-supplied fields. Unknown, malformed, or unsupported policy versions fail closed.
- **Native status contract and privacy**: the existing status `GET` `billing` object retains its original source provenance, amount, and currency (`cost_usd` is `null` when unknown). When applicable, it exposes an optional `billing.customer_charge` object with:
  - `version`: `'verified-fallback-v1'`
  - `scope`: `'verified_components'`
  - `provenance`: `'priced'`
  - `amount`: non-negative `decimal:12` sum of verified priced attempt costs
  - `currency`: `'USD'` or `'EUR'`
  - `currency_kind`: `'currency'`
  - `observation_unit`: `'generation'`
  - `cost_category`: `'image_generation'`
  - `attempts_total`: integer `>= 2`
  - `submitted_attempts`: integer `>= 1` and not greater than `attempts_total`
  - `priced_attempts`: integer `>= 0`
  - `absorbed_unknown_failed_attempts`: integer `>= 1`
  - `unresolved_attempts`: `0`
  - `absorption_frozen`: `true`
  - `source_cost_provenance`: `'unknown'`, `'partial'`, or `'known'` (implementations may match original provenance `priced` or `unknown` where applicable)
  - Counter invariant: `priced_attempts + absorbed_unknown_failed_attempts == submitted_attempts`, with at least 2 total attempts for fallback.
  - No attempt IDs, prompt or media content, or credentials may appear in `billing.customer_charge`.
- **Source binding and aggregates**: `SourceBinding` money settlement consumes the verified `billing.customer_charge` policy evidence when present. Original `MediaSource` aggregates are never converted to known and preserve their `unknown` observation counters, while `BillingMediaAggregate` (or existing JSON storage, without forcing a new schema) can track the separate customer-charged amount. No permanent per-generation financial evidence or retention extension is added, and existing idempotency, tenancy, fences, and native SDK-only transport rules remain intact.

### Deletion-time billing reconciliation and pre-charge evidence decision record (PR #62, 2026-12-15)

Authoritative decisions confirmed by Luca on 2026-12-15 (Orca item 36, `e250`) for PR #62 (`fix/cost-format` -> `alpha`). This subsection is a docs-only decision record and does not claim code implementation or runtime verification.

- **Deletion-time billing reconciliation**:
  - Both deletion paths may first debit only an exact customer amount and currency that were already attested and frozen before immutable expiry (`expires_at`), atomically with deletion, once.
  - Deletion-time reconciliation must never use unwrapping keys or key material, call providers, recompute pricing, perform historical backfill, or delay deletion or purge.
  - Historical ordinary holds (without an attested frozen customer charge) and fallback-pinned records without attestation become an unknown aggregate without charge and without hold release.
  - Already-settled generations incur no re-debit.
  - Live semantics while `now < expires_at` are otherwise preserved, and supplier accounting remains separate from customer charge.
- **Pre-charge evidence admissibility**:
  - Before the first charge, consider recoverable, durable, relevant, same-attempt evidence with no automatic source preference.
  - Apply a single canonical verified price or concordant price once.
  - An unresolved admissible conflict, or evidence that is irrecoverable and not independently verified, stays unknown without charging.
  - Duplicate evidence, unrelated evidence, or the absence of relevant evidence do not by themselves block.
  - The API contract and existing frozen or posted records do not reopen.

### ATP v3 events and HTTP error

- Two new additive v3 event types: `billing.limit_reached` (scope `project` or `api_key`, currency EUR, nullable `reset_at`) and `billing.credit_exhausted` (company credit unavailable). Reasons distinguish a truly exhausted balance, temporarily reserved funds, and credit that is positive but insufficient for the next step, and never claim a false balance.
- The event is emitted in the existing chat, never in a new chat. Before admission, `turn_id` is null and no fake completion exists. Mid-turn, the real turn ID is used. The event never replaces the single terminal event of an admitted turn and adds no second terminal.
- `events.json`, capabilities, the decoder, the reducer, and trace sanitization are updated. `events-v2.json` stays frozen and unchanged.
- The HTTP response for a refused admission is a typed `402`, never `401` or `403`. It does not revoke the key and never triggers an automatic retry. A message that failed for funds is not retried automatically after a top-up.
- The decision and its identifier are durable. ATP buffering is not the ledger. Notification deduplication and replay limits at restart are defined without claiming guarantees the transport lacks.
- Reads, SSE, and Stop stay available at zero credit. Payloads to a project key never include the balance or consumption of sibling projects.

### Customer payload privacy

- New customer-facing payloads expose final prices, credit amounts, and VAT only. They never expose provider cost, fee derivation, margin, or internal breakdown. Internal accounting keeps those. Earlier observation contracts keep their meaning.

### Console and API surface

- Company credit page, top-up, automatic top-up, and cap editors for project and key are the approved console surface (phase 5 of the user-approved plan), implemented and off by default until operator activation, and use only the financial rights enumerated in this directive, with no new roles, no human-started paid AI, and no unrelated UI. They use only real endpoints and never show invented values. Each new Laravel endpoint is action-first, generated with the repository generator.
- The console never starts paid work from these screens. Opening or rendering anything sends no message.

### Rollout

- The feature is off by default in versioned configuration, and initial code delivery did not modify the demo. That code-only boundary is not a permanent ban on operator activation: under explicit user authorization for the local demo (`APP_ENV=local`, Compose project `envai-console-demo-20261022`), a private rollout profile under `/home/lorenzo/.cache/envai-demo-billing-20261030` is prepared and not yet promoted or activated, with no real Stripe configuration or webhook tunnel started. Bounded activation is permitted after taking private custom-format backups of the two preserved demo databases (`console_demo` and `envai_fake_filesystem`, never the disposable Pest `testing` database) and recording only backup targets and PDO/database aggregate metadata (never actual dump content), applying only the two incremental billing schema migrations with no database reset, reseed, free credit, or changes to users, passwords, roles, permissions, or API keys, preserving the shared database cache, database queue, HMAC secret, non-root `queue` and `scheduler` workers, and existing data, and keeping shipped defaults outside the demo `false`. Laravel (`billing.enabled`) and Go (`BILLING_ENABLED`) gates must enable together so existing companies start with automatic top-up off and zero credit, where new paid admissions return typed `402` while reads, SSE, and Stop still work; Stripe stays test-only (`livemode = false`, with no live account login or payment performed), and the deployment flag `billing_payments.enabled` (`BILLING_PAYMENTS_ENABLED`) may be set to `true` while payment readiness remains false (`enabled: true` and `payments_configured: false` in the wallet JSON response) until Stripe test credentials, the webhook secret, `stripe.tax_code`, and checkout and setup URLs are set.
- Schema changes are incremental Laravel migrations, schema only. Test data uses seeders, which stay a no-op outside local environments.
- No exchange-rate or foreign exchange schema exists.

### One-time local credit for Din Din acceptance

For the Din Din acceptance test only, an authorized operator may apply a
one-time synthetic balance adjustment directly to the existing `Din Din
local acceptance` company wallet in the usual local Teams database.
This adjustment does not require Stripe, a seeder, a separate database,
or a wallet movement. It is an exception to the wallet movement and
no-free-credit rules above, not a feature of the billing system.

Before applying it, verify the local database and the exact company ID,
back up the database, and record the approved amount, prior balance, and
expiry. Use synthetic inputs and dedicated test provider keys. Leave
admission checks, project and key spending limits, and actual-cost
settlement enabled. At the end, remove the synthetic credit without
deleting or undoing actual provider usage records. The exception does
not apply to other companies or to shared or deployed environments.

## Inputs & outputs

### Inputs

| Input | Source | Notes |
| --- | --- | --- |
| Top-up request (nominal credit) | Authorized human session | Nominal is credit, fee and VAT are added |
| Automatic top-up configuration | Authorized human session | Enabled, amount at least 10, threshold at least 5, payment method reference, consent |
| Cap configuration | Authorized human session | Amount or absent, reset calendar or none |
| Admission, reserve, settle, release | Go gateway over the internal channel | Source-bound, HMAC signed, replay safe |
| Stripe webhook | Stripe | Signature on raw body, timestamp window |

### Outputs

| Output | Audience | Content |
| --- | --- | --- |
| Wallet and transactions | Company admins, super admins | Nominal credit, final amounts, VAT, movements |
| Remaining limits | Assigned users, admins | Caps and residuals for their scope |
| `billing.limit_reached` | Chat subscribers | Scope, EUR, nullable `reset_at`, reason |
| `billing.credit_exhausted` | Chat subscribers | Reason, no sibling balances |
| Typed `402` | Caller of a refused admission | Distinct code, no revocation |

## Edge / failure cases

| Scenario | Expected result |
| --- | --- |
| Provider cost `0.003` USD (when the verified provider amount is the selected settlement basis, not when an OpenRouter catalog calculation is greater) | Wallet debit `0.003` EUR, original USD observation unchanged |
| Provider cost in another currency | Supplier amount is never converted (not auto 1:1); fails closed or stays `unknown` (`unsupported_currency` when non-negative with non-`unknown` provenance and incomplete usage), except when a valid frozen OpenRouter catalog calculation from complete usage determines the EUR customer charge |
| Cap of zero | Blocks new spend, distinct from no cap |
| Balance equal to threshold | No automatic top-up |
| Two workers cross the threshold together | One pending automatic top-up for the company |
| Top-up leaves balance below threshold | No chained charge until a new downward crossing |
| Disabled while submitting is queued | Queued work cancelled, a payment already sent is credited once |
| SCA required or unknown outcome | No credit, visible state, no loop |
| Duplicate or reordered webhook | Credit posted once per payment |
| Late settlement after cap reset | Counts in the reservation period |
| Managed LLM with at least 10 valid samples for the exact model and selected effort | Reserves the exact discrete P95 for that model and effort |
| Managed LLM with fewer than 10 valid samples for the selected effort | Uses the configured fallback, default `1.000000000000` EUR, without borrowing samples from another effort |
| Computed LLM hold estimate is zero | Holds the existing technical epsilon and never charges the epsilon as a settlement amount |
| Retry or replay after model estimate refresh | Reuses the frozen hold and tariff without opening a second reservation |
| Managed model with missing rates or unusable usage dimensions | Keeps the P95 or provisional hold; uses positive verified provider-reported cost as settlement fallback when present, and sends no customer-tariff provider cap |
| Managed OpenRouter call with explicit valid `provider_reported` zero in USD or EUR | Settles at `0.000000000000` EUR regardless of token usage or frozen catalog rates; non-provider zero is not treated as explicit zero |
| Managed OpenRouter call with positive verified provider cost and valid frozen catalog calculation | Charges the higher of the two at 12-decimal EUR scale under 1:1 USD-to-EUR numeric parity |
| Managed OpenRouter call with missing or unusable provider cost and complete valid usage (including legitimate zeros) plus valid frozen catalog rates | Settles at the frozen catalog calculation (`0.000000000000` EUR when all valid token counts are zero) |
| Managed OpenRouter call with missing or unusable provider cost and complete valid usage, but missing or unusable frozen tariff or rate | Remains pending (`unknown`) with reason `missing_pricing` (overriding `unknown_cost`, `negative_cost`, or `unsupported_currency`) without inventing zero or any rate |
| Managed OpenRouter call with missing or unusable provider cost and incomplete or inconsistent usage | Remains pending (`unknown`) with reason `unknown_cost` (or retains `negative_cost` / `unsupported_currency` when non-`unknown` provenance, amount, and currency are present) |
| Replay of the same already-settled OpenRouter observation vs genuine replacement observation | Same-observation replay preserves the historical posted debit without repricing; a different canonical observation applies existing `consumption_adjustment` semantics |
| Go builds an OpenRouter request (orchestrator, subagent, compaction, title, or wiki Decisions, streaming or not) | No automatic `max_tokens` at any level, no replacement token parameter, no history truncation. The legacy response field is decoded and ignored, and a zero or negative value on it alone is not rejected |
| Sprite run settled | Versioned approximate wall time cost at 1 CPU and 0.5 GB RAM, storage omitted, recorded as approximation |
| Sprite outcome unknown | Hold stays open, not free |
| Mistral OCR (PDF or DOCX) with positive available credit and positive active cap remainders | Admitted without billing page pre-count (and without a new DOCX renderer for Wiki or direct/historical runs; new protected chat DOCX uses `docx_pdf` below) while keeping PDF integrity, password, and completeness checks; records a source-bound durable admission with frozen exact model/account/unit/version tariff and exact `0.000000000000` EUR hold (never epsilon or placeholder) |
| Mistral OCR (PDF or DOCX) when available credit or an active project or key cap remainder is zero or negative, or wallet is in financial review | Refused at admission (`402` on credit or cap exhaustion), honoring other providers' outstanding holds, with no provider call |
| Mistral OCR settles from `usage_info.pages_processed` above remaining credit or active cap | Full cost from `usage_info.pages_processed` and frozen matched tariff idempotently debited; wallet may go negative and project or key cap may overshoot, blocking new paid admissions |
| Mistral OCR outcome unknown | Record remains unresolved accounting, never zero or free, with no monetary hold on the new zero-hold record and no blind provider replay; existing nonzero holds keep their original semantics |
| New protected chat DOCX attachment rendered by local isolated renderer to validated PDF (`docx_pdf`) and submitted to Mistral OCR | Original DOCX conserved; only the validated PDF pinned to original revision and send is admitted via private short-lived URL under the PDF no-monetary-hold policy (`0.000000000000` EUR hold, no monetary pre-count, actual `usage_info.pages_processed` charged at frozen matched tariff, privacy after OCR unchanged, no blind replay on unknown outcome) |
| New protected chat DOCX attachment with invalid or incomplete conversion | Aborts before Mistral with no fallback to sending the original DOCX, zero Mistral calls, and no OCR charge |
| Protected chat attachment XLSX or CSV rendered by Teams to a complete, validated server-controlled PDF and submitted to Mistral OCR | Uses the PDF no-monetary-hold policy (`0.000000000000` EUR hold, strictly positive available credit and active caps, frozen matched tariff, idempotent `usage_info.pages_processed` settlement, no billing page pre-count, no blind replay on unknown outcome), with immutable provenance to the originating attachment revision and authorized send and complete sheets, rows, and columns without formula or external execution |
| Direct XLSX, CSV, or raw protected chat DOCX submission, client MIME or extension renaming, or other raw attachment types including TXT | Excluded from the rendered-PDF Mistral OCR approval; not admitted under this exception, with no new pricing chosen here and Wiki/prior historical runs unchanged |
| Unknown cost on a hold | Hold stays open, never freed by TTL and never charged at a statistical estimate or fallback hold |
| Actual cost above reservation (for example `0.70` EUR hold, `50.00` EUR actual) | Full actual cost debited on wallet and caps, technical negative balance recorded and signaled, no new reservation allowed |
| Refused before admission | Event with null `turn_id`, `402`, no completion, no provider call |
| Credit exhausted mid-turn | Event with the real turn ID, no extra terminal event |
| Money channel unavailable | New paid steps refused, reads, SSE, Stop work |
| Media purge with an unknown hold | Aggregate survives, hold not auto-released |
| Deletion path with exact customer amount and currency attested and frozen before `expires_at` | Debits that exact frozen amount and currency atomically with deletion once, without key/material use, provider calls, recompute, backfill, or delay |
| Deletion path on historical ordinary hold or fallback pin without attestation | Becomes unknown aggregate without charge and without hold release; already-settled records incur no re-debit |
| Pre-charge evidence with single canonical verified or concordant price (no automatic source preference) | Applies that single canonical verified or concordant price once; duplicates, unrelated evidence, or no relevant evidence do not by themselves block |
| Pre-charge evidence with unresolved admissible conflict or irrecoverable unverified evidence | Outcome stays unknown without charging; API contract and existing frozen or posted records do not reopen |
| Top-up after a failed message | Message not resent |

## Acceptance criteria

- [ ] Numeric parity holds when upstream cost is used for settlement; the original observation is retained unchanged, and no exchange rate, foreign exchange source, or schema exists.
- [ ] Other currencies are never automatically treated as 1:1, and completions plus invocations of the same work are never summed twice.
- [ ] A `100.00` nominal top-up costs `105.50` plus VAT and a `10.00` nominal top-up costs `10.55` plus VAT, the wallet receives only nominal credit, and no fixed 22 percent rate exists in code.
- [ ] A top-up credits once per payment object under duplicate, concurrent, and out-of-order webhooks, and never on redirect, `no_payment_required`, or pending status.
- [ ] Automatic top-up is opt-in, enforces minimums 10 and 5, triggers only strictly below threshold on the posted balance, runs one pending attempt per company, never chains, credits an already sent payment once after disable, and never advances credit on SCA, unknown, or failure.
- [ ] Caps exist for project and key with calendar reset or none, zero differs from absent, a reset never touches the wallet, and only admins and super admins change them.
- [ ] Atomic admission and the existing hold/cap locking are preserved. Managed OpenRouter LLM calls use their exact model/effort P95 at 10 or more eligible samples and otherwise use the configurable fallback (default 1 EUR), with no cross-effort fallback; replays preserve the frozen hold and tariff. OpenRouter settlement keeps an explicit valid `provider_reported` zero in USD or EUR free regardless of usage, charges the higher of a positive verified `provider_reported` cost and a valid frozen catalog calculation at 12-decimal EUR scale (1:1 USD-to-EUR parity) or whichever alone is verifiable (including catalog settlement from complete valid input, cached input, and output counts with legitimate zeros when supplier cost is missing or unusable), keeps incomplete usage pending as `unknown` (`unknown_cost`, or `negative_cost` / `unsupported_currency` when non-`unknown` provenance, amount, and currency are present) and complete usage with missing/unusable frozen pricing distinctly pending as `missing_pricing` (overriding those reasons) without inventing a charge, preserves posted historical debits on same-observation replays while keeping `consumption_adjustment` semantics on genuine replacement observations, and debits the full customer amount even if it exceeds the hold. Unknown cost does not settle at an estimated or fallback hold.
- [ ] Managed customer tariff data is not passed as provider `max_price`. Existing availability and context guards stay in force and the legacy internal 4096 completion fallback is clipped to context.
- [ ] Go OpenRouter chat, streaming, and wiki Decisions requests carry no automatic `max_tokens` at any level and no replacement token parameter or history truncation, the required legacy `max_tokens` response field is retained for older peers and ignored by Go without rejecting zero or negative values on that field alone, legacy provider `max_price` handling, `require_parameters`, and trusted routing remain enforced, and no new per-agent `maxTokens` exists.
- [ ] Sprites settle as a versioned approximation (wall time, 1 CPU, 0.5 GB RAM, `0.0385` USD per CPU hour, `0.021875` USD per GB hour, storage omitted) recorded as approximation, with finite power and cleanup bounds and unknown outcomes held, while Exa `costDollars` and OCR and ElevenLabs exact tariffs stay unchanged and no other provider is approximated.
- [ ] Mistral OCR (PDF and DOCX) performs no monetary reservation and no billing page pre-count or page-maximum check and adds no new DOCX renderer for Wiki or direct/historical runs while preserving existing PDF integrity, password, and completeness checks; admission requires strictly positive available wallet credit (honoring other providers' holds and financial-review locks), strictly positive active project and paying key cap remainders, and a frozen exact model-, account-, unit-, and version-matched tariff, records a strictly attributed source-bound durable admission with held amount `0.000000000000` EUR (supported by a narrow incremental schema migration required before running new code, never epsilon or a placeholder price), idempotently debits full cost from `usage_info.pages_processed` times the frozen tariff even when that leaves a negative wallet or overshoots project or key caps, keeps unknown outcomes as unresolved accounting without blind replay or a monetary hold on the new record, and leaves ElevenLabs, OpenRouter, Exa, Sprites, media, and existing nonzero reservations unchanged.
- [ ] By explicit user approval, for new protected chat DOCX attachments (`docx_pdf`), the original DOCX is conserved, a local isolated renderer produces a validated PDF pinned to the original revision and authorized send, only that validated PDF is admitted to Mistral via a private short-lived URL, invalid or incomplete conversion aborts before Mistral with no original DOCX fallback, no monetary pre-count is performed, actual processed pages (`usage_info.pages_processed`) are charged, privacy after OCR stays unchanged, unknown outcomes never trigger blind replay, and Wiki, direct/historical runs, and all other formats remain unchanged; likewise for protected chat attachments of type XLSX and CSV only, when Teams itself creates a complete, validated server-controlled PDF representation (all sheets, rows, and columns, with no formula or external execution) with immutable provenance to the originating attachment revision and authorized send (never client MIME or extension renaming) and submits that PDF to Mistral, OCR uses the existing PDF no-monetary-hold policy while direct XLSX/CSV/raw protected chat DOCX and other raw attachment types including TXT are excluded with no new pricing chosen.
- [ ] A refusal before admission emits one event with null `turn_id`, returns typed `402`, creates no completion or provider call, and a mid-turn event carries the real turn ID without a second terminal event.
- [ ] Reads, SSE, and Stop remain available at zero credit, and no payload leaks sibling balances or provider cost.
- [ ] The gateway has no money grants, uses only the dedicated HMAC source-bound channel, and fails closed on any unbound call.
- [ ] Media keeps no per-generation financial record after purge, only the allowed aggregate.
- [ ] Version-pinned fallback image generations (`verified-fallback-v1`, at least two attempts) separate `billing.customer_charge` (verified priced attempt sum at `decimal:12` 1:1 USD/EUR parity, `unresolved_attempts: 0`, `absorption_frozen: true`, `priced_attempts + absorbed_unknown_failed_attempts == submitted_attempts`, no attempt IDs/content/credentials) from original `billing` supplier cost/provenance (`cost_usd` `null` when unknown), while `MediaSource` unknown observation counters remain unconverted and `BillingMediaAggregate` tracks customer-charged amounts separately.
- [ ] Legacy unmarked image operations, direct non-fallback generations, and the three historical unknown-cost holds remain untouched and non-retroactive; ambiguous, uncertain, cancelled, unpriced-success, and unsupported-currency outcomes are never absorbed and retain unknown holds, and frozen absorbed attempts are never retroactively charged to the customer if supplier prices arrive later.
- [ ] Under the 2026-12-15 PR #62 decision record (Luca, Orca item 36 `e250`), both deletion paths may first debit only an exact customer amount and currency already attested and frozen before `expires_at`, atomically with deletion once, with no key/material use, provider use, recompute, historical backfill, or delay; historical ordinary holds and fallback pins without attestation become unknown aggregates without charge or release, already-settled generations incur no re-debit, live semantics are otherwise preserved, and supplier accounting remains separate.
- [ ] Under the 2026-12-15 PR #62 decision record (Luca, Orca item 36 `e250`), pre-charge resolution considers recoverable, durable, relevant, same-attempt evidence with no automatic source preference, applies a single canonical verified or concordant price once, leaves unresolved admissible conflicts or irrecoverable unverified evidence unknown, does not block solely on duplicates, unrelated evidence, or absence of relevant evidence, and never reopens the API contract or existing frozen or posted records.
- [ ] `events-v2.json` is unchanged and the feature is off by default until explicit configuration.
- [ ] Bounded local demo activation (`envai-console-demo-20261022`, prepared in `/home/lorenzo/.cache/envai-demo-billing-20261030` and not yet promoted) backs up the two preserved demo databases (`console_demo` and `envai_fake_filesystem`, never the disposable Pest `testing` database) and records only backup targets and PDO/database snapshot metadata (not dump content) first, runs only the two incremental billing migrations with zero provider or payment calls, and preserves all existing users, passwords, roles, permissions, projects, keys, cache/queue/HMAC worker settings, and data without reset, reseed, or free credit.
- [ ] Postflight on an activated local demo confirms Laravel (`billing.enabled`) and Go (`BILLING_ENABLED`) gates are enabled together while shipped defaults outside the demo remain `false`, unfunded companies with automatic top-up off receive typed `402` on new paid work while reads, SSE, and Stop continue to work, and enabling `billing_payments.enabled` in test mode (`livemode = false`) leaves payment readiness false (`enabled: true` and `payments_configured: false` in the wallet JSON) until Stripe test secrets, `stripe.tax_code`, and return URLs are supplied.

## Constraints / non-goals

- No per-chat budget, no per-project or per-key wallet, no subscription credit, and no consumption margin. No free credit except as explicitly allowed under [One-time local credit for Din Din acceptance](#one-time-local-credit-for-din-din-acceptance).
- No new role, no key that manages money, and no paid work started by a session.
- No automatic retry of paid messages after a top-up.
- No exchange-rate, foreign exchange, or ECB schema or feed, and no reopening of the currency question.
- No demo fixture reset, no unrequested demo mutation outside the explicitly authorized local demo activation (`envai-console-demo-20261022`), no real payment, and no credential in this directive.
- No actual cost approximation beyond the temporary Sprites exception, no automatic paid retry, no schema change in the provider billing changes beyond the narrow incremental migration permitting zero-valued Mistral OCR admission records (with no live migration or database reset in the policy or source slice), no new DOCX renderer for Wiki or direct/historical runs (superseded only for new protected chat DOCX attachments rendered locally in isolation to a validated `docx_pdf` PDF), and no free credit from the provider billing changes.
- No claim of production deployment, verified real Stripe account operation, or live payment.
- No claim of code implementation or runtime verification for the 2026-12-15 PR #62 decision record (Luca, Orca item 36 `e250`), and no reopening of the API contract or existing frozen or posted records.

## Open questions

- Reversal formulas for partial refunds and disputes beyond the conservative state described above.
- Stripe processing fee treatment in company reporting.
