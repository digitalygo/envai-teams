---
type: feature
priority: critical
area: billing
---

# Company credit and spend limits

## Purpose & value

A company needs to pay for AI work in advance, see what it has left, and keep any project or integration from spending more than intended. One prepaid balance per company, with clear caps and honest warnings, avoids surprise bills and unexplained stops.

## Expected outcomes

### Primary outcome

The company holds one euro credit balance. Work consumes it at the provider's real cost with no markup, and the company decides how it is topped up and how much each project and each API key may spend.

### Key behaviors

- **One balance per company**: projects and keys never get their own balance. A cap limits spending, it does not move money.
- **Simple pricing**: when the verified provider amount is the selected settlement basis (not when an OpenRouter catalog calculation is greater), a provider cost of 0.003 in dollars is charged as 0.003 in euros. There is no exchange rate and no margin on consumption.
- **Estimated holds and final charges**: a managed model call holds the P95 observed for the same model and selected reasoning effort. Before 10 valid responses at that level it holds the configured fallback (one euro by default), without using stats for a different level. The wallet and active caps still gate new calls atomically. An explicit valid zero cost reported by OpenRouter charges nothing, regardless of usage. When OpenRouter reports a positive verified cost and a valid frozen catalog calculation is available, Teams charges the higher of the two in euros (with 1:1 dollar-to-euro parity). When only one is verifiable, Teams charges that verifiable amount: the positive provider-reported cost when catalog rates or usage are missing or unusable, or the frozen catalog calculation when the provider cost is missing or unusable but complete valid input, cached input, and output counts (including valid zeros) and valid frozen catalog rates exist. Incomplete usage without a usable provider cost keeps the hold open as pending; complete usage with no usable provider cost and missing or unusable frozen pricing stays distinctly pending for missing pricing rather than inventing zero or any rate. Replaying the same already-settled observation preserves the historical charge without repricing, while a genuine replacement observation adjusts the settlement normally. The charge can exceed the hold and leave a negative balance, which blocks new paid work until credit and applicable caps cover it.
- **Model cost estimates**: the model card and model API can show EUR ranges (P25 to P75), P95 and the corresponding cost band for the model overall and individual reasoning levels. Below 10 valid responses for the displayed scope, show insufficient data rather than a range. Counts and refresh timestamps are not displayed in the model card.
- **Sprites are approximate for now**: until the code execution provider is replaced, a Sprite run is charged as an approximation based on wall time, not as the provider's reported cost, and storage is not included. Costs reported by other providers remain real costs. Unknown outcomes are never treated as free.
- **Version-pinned fallback image generations absorb verified unpriced failed attempts**: by explicit user approval recorded on 20 November 2026, only newly accepted version-pinned image generations that fall back across at least two attempts charge the customer the sum of verified priced attempt costs (including priced failed attempts), while any unpriced attempt that is a certain provider-confirmed failure or trusted explicit upstream rejection is absorbed by the application rather than held against the customer. This is a narrow scoped exception, not a broad waiver: the unknown supplier cost is still not treated as free in internal accounting, ambiguous or uncertain outcomes (such as transport errors, timeouts, unusable responses, cancellations, unpriced successes, or unsupported currencies) remain pending holds, direct non-fallback generations keep normal rules, and the three historical unknown-cost holds remain untouched without retroactive change.
- **Billing disabled is not a feature switch**: protected chat OCR still returns the validated text without a wallet, tariff, or debit when billing was disabled at submission. Turning billing off does not waive settlement for an earlier billed submission.
- **Mistral OCR starts without a monetary hold or billing page pre-count**: to avoid delay before PDF or DOCX document OCR runs, Mistral OCR places no monetary hold on the company balance or spending caps and does not pre-count pages for billing, while keeping existing PDF integrity, password, and completeness checks. Existing Wiki and direct/historical DOCX paths add no new DOCX rendering step, whereas new protected chat DOCX attachments keep the original file intact, convert it locally in isolation to a validated PDF pinned to the original document and send, and submit only that PDF to OCR (stopping before OCR with no fallback to sending the original DOCX if conversion is invalid or incomplete). Starting Mistral OCR still requires a positive available company balance (honoring active holds from other work and any financial review lock), positive remaining room on any active project and API key caps, and a matched frozen Mistral OCR page price. The admitted job is recorded with zero held money, never a tiny fraction or placeholder price. When OCR completes, the full cost for the reported processed pages at the frozen matched price is charged even if that already-started job pushes the company balance negative or goes past a project or API key cap, and any resulting negative balance or reached cap blocks new paid work, while privacy protection after OCR stays unchanged. If an OCR outcome is unknown, it stays recorded as unresolved accounting rather than zero or free, adds no monetary hold for the new OCR record, and is never re-sent blindly to the provider. Existing nonzero holds keep their original behavior until settled or released, and all other formats and providers (model calls, ElevenLabs audio transcription, Exa, Sprites, and media) keep their existing hold and settlement rules.
- **Top-up fee**: a top-up adds a 5.5 percent fee on the credit requested, on top-ups only. Asking for 100 euros of credit costs 105.50 euros plus VAT, and 10 euros of credit costs 10.55 euros plus VAT. Only the requested credit is spendable, never the fee or the VAT.
- **Automatic top-up is a choice**: it is off until the company turns it on. It needs at least 10 euros per top-up and a threshold of at least 5 euros, and it acts once when the balance falls below the threshold, not repeatedly. If it is turned off, a payment already sent still counts, once. If the bank asks for extra confirmation or the result is unclear, no credit is added in advance and the company is told.
- **Caps with or without reset**: each project and each key can have a spending cap that renews on a calendar or never renews. A cap of zero blocks spending, which is different from no cap. A renewal never refills the company balance, and a top-up never renews a cap.
- **Only admins manage money**: company admins and platform super admins top up and set caps. Assigned users see the limits that apply to them but cannot raise them. API keys cannot manage money.
- **Opening a screen never spends**: a person signed in can add funds, but only an explicit message sent with a project key starts paid AI work.
- **Honest warnings in the chat**: when a cap is reached or company credit runs out, the chat shows one of two distinct notices. Reading the chat, following live events, and stopping work still work. The refused message is not resent after a top-up.
- **No hidden internals**: customers see final prices, credit, and VAT, not provider costs or fee breakdowns.
- **Off until enabled**: nothing changes for existing setups until the feature is explicitly turned on, and enabling it on the demo or another environment never resets existing data or grants free credit.

### User segments

- **Company admins and super admins**: fund the balance, choose automatic top-up, and set caps.
- **Assigned users**: see their project limits and understand why work stopped.
- **API integrators**: receive a clear, distinct refusal and event, and keep reading and stopping work.

## Success criteria

- [ ] A company sees one euro balance, and projects and keys only show caps and what remains.
- [ ] When the verified provider amount is the selected settlement basis (not when an OpenRouter catalog calculation is greater), a provider cost of 0.003 in dollars appears as 0.003 in euros, with no exchange rate and no margin.
- [ ] Managed model calls hold P95 for the exact model and effort, or the configured fallback with insufficient data. Concurrent calls that cannot fit the unreserved balance or caps are refused. The eventual charge can exceed the hold and leave a negative wallet.
- [ ] A managed model call with an explicit valid zero provider cost never results in a charge. When both a positive verified provider-reported cost and a valid frozen catalog calculation exist, the higher amount in euros is charged; when only one is verifiable (positive provider cost with incomplete usage or missing rates, or missing or unusable provider cost with complete valid input, cached input, and output counts including valid zeros and valid frozen rates), that verifiable amount is charged. Incomplete usage without a usable provider cost keeps the hold open, complete usage with missing or unusable frozen pricing and no usable provider cost stays distinctly pending for missing pricing rather than inventing a charge, and unknown outcomes do not charge the estimate. Replaying the same already-settled observation does not reprice the historical charge, while a genuine replacement observation preserves adjustment behavior. The model API and card do not expose a range below 10 responses.
- [ ] A Sprite run is charged as a wall time approximation without storage, clearly not as a provider reported cost, while other providers keep their real or published costs, and an unknown outcome is never free.
- [ ] Newly accepted version-pinned fallback image generations (at least two attempts) charge the customer only for verified priced attempts and absorb unpriced certain provider-confirmed failures or trusted upstream rejections without retroactive changes to legacy operations or the three historical unknown-cost holds, while ambiguous, uncertain, cancelled, unpriced-success, and unsupported-currency outcomes remain pending rather than free.
- [ ] Mistral OCR on PDF and DOCX documents starts without a monetary hold or billing page pre-count while keeping PDF integrity, password, and completeness checks (with no new DOCX rendering step for existing Wiki or direct/historical runs, and with new protected chat DOCX attachments conserving the original, converting locally in isolation to a validated PDF pinned to the original document and send, and aborting before OCR with no original fallback if conversion is invalid or incomplete), requires a positive available company balance (after other providers' active holds and when not under financial review) and positive remaining project and API key cap room with a matched frozen price, records zero held money rather than a fraction or placeholder, charges the full processed-page cost at completion even if that drives the balance negative or overshoots a project or API key cap (which then blocks new paid work), keeps privacy protection after OCR unchanged, leaves unknown OCR outcomes as unresolved accounting without a monetary hold or blind replay, and leaves existing nonzero holds and all other formats and providers unchanged.
- [ ] A 100 euro credit top-up costs 105.50 euros plus VAT and adds exactly 100 euros of spendable credit, and a 10 euro top-up costs 10.55 euros plus VAT.
- [ ] Automatic top-up stays off until chosen, respects the 10 euro and 5 euro minimums, and does not charge repeatedly or in a chain.
- [ ] A cap can renew on a calendar or never renew, zero blocks spending, and neither renewals nor top-ups change the other.
- [ ] Users and API keys cannot raise their own limits or manage the balance.
- [ ] A cap reached and a company credit shortfall produce two different notices in the same chat, and reading, live events, and stop keep working.
- [ ] A top-up never resends a message that was refused for lack of funds.
- [ ] Customers never see provider costs, fee breakdowns, or other projects' balances.
- [ ] Nothing changes for existing setups until the feature is explicitly enabled.

## Out of scope

- Subscriptions, free credit, or a markup on consumption. The [one-time synthetic credit for local Din Din acceptance](../../directives/billing/DRC-company-credit-and-spend-limits.md#one-time-local-credit-for-din-din-acceptance) is a test-only exception, not a customer-facing feature.
- Separate balances for projects or keys, and a total budget for a single chat.
- Exchange rates or automatic equivalence for other currencies.
- Refund and dispute policy details beyond keeping the history intact.
- Resetting or seeding demo data with free credit, or making real payments as part of this expectation (explicitly requested test-mode activation on the local demo is allowed and preserves existing accounts, projects, keys, and zero starting balances).
