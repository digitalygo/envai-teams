---
created_at: 2026-12-10
---

# Protected PDF stream reset and numeric rewrite

## Scope

Read-only comparison of the two Din Din PDF turns after the local diagnostic rollout, using scoped database metadata, edge access logs and the new Teams logs. No PDF, response text, argument value or credential was read or recorded for this comparison. Times are CET.

## Findings

- **12:33 send:** S3 snapshot, one-page Mistral OCR (HTTP 200), local PII preflight, OpenRouter `openai/gpt-6-luna` and final assistant-response privacy validation all succeeded. The Teams journal recorded `turn.completed` at 12:34:37. BudgetMind received the admission acknowledgement but recorded `uncertain` / `stream_reset` at 12:33:56 and has no projected events or response for that turn. Teams' event trace contains no record for the new turn; the same chat's older trace occupies sequences 1 through 112. The edge saw BudgetMind resume from `after=112`. The gateway was recreated at 12:30:20, and new resident chats begin at sequence 1. This is strong evidence of cursor mismatch after restart. The exact rejected frame was not retained. The trace writer ignores `(chat_id, seq)` conflicts, which explains how reused sequence numbers can disappear from the trace without a write error.
- **12:36 send:** S3, one-page Mistral OCR (HTTP 200), local PII preflight, and OpenRouter completed. At 12:36:55 Teams rejected one proposed `client` tool call with two top-level arguments: `rejected_kind=numeric_rewritten`, `numeric_shape=integer`, `digit_bucket=lt7`, `preorder_position=2`, `preorder_depth=1`. The rejection is the first value in key-sorted traversal, not necessarily the first key in the original JSON. The privacy pass changed the literal representation; the seven-digit guard was not the trigger. Tool name, key and literal were not logged. The journal and BudgetMind both record failure, with no tool execution event and no final assistant response.
- Neither send exhibits the earlier S3 or OCR failure. No runtime, billing or turn was modified during investigation.

## Synthetic verification of the numeric rewrite

The API was exercised in a disposable, network-disabled container from the exact image running the local PII service, with the baked `rizzo-pii-0.3B-v1.5.0` model on CPU. The Flask test client used only synthetic text and a synthetic token, without connecting to Teams, a database, or an external provider. All 13 requests returned HTTP 200.

- With an empty dictionary, `2` was unchanged, `42` became `[AGE_1]`, `123`, `255`, `2026`, and `12345` became `[BUILDINGNUM_1]`, and `123456` and `314159` became `[ZIPCODE_1]`. These bare inputs produced no regex hits. Each rewrite produced one new dictionary entry.
- The synthetic `Quantità: 42 pezzi` and `Totale: 42 euro` still tagged `42` as `AGE`. In `Indirizzo di prova: Via Esempio 42`, the same number became `BUILDINGNUM` alongside a separate `STREET` placeholder.
- With a synthetic existing `[BUILDINGNUM_1]` mapping for `42`, the output reused that placeholder, without a new dictionary entry. With the mapping instead holding `17`, the input `42` was classified as `AGE` again and a new entry was created. Literal matching against the existing dictionary is a separate mechanism from a new model classification.

Teams walks JSON arguments and sends each short number as its own string with the turn dictionary, without the field name or the tool schema. `protectNumberDetailed` rejects a changed representation instead of substituting a text placeholder into a numeric argument. The existing Go tests `TestAssistantDiagnosticNumericBranches` and `TestAssistantResponseProtectionDiagnosticWrapper` both passed offline with simulated analyzer responses. These tests establish the gateway behavior separately from the real analyzer tests. They do not establish which entity label, original value, or dictionary-match mechanism applied to the historical PDF turn, or whether the rewrite in that turn was a false positive.

## Follow-up

Investigate sequence epoch or cursor reconciliation after gateway restart separately from the numeric argument rejection. A metadata-only terminal lookup can reconcile state but cannot recover answer text. Treat context-free number classification as a potential false-positive source, and keep the privacy guard for unknown numeric fields. Any follow-up should verify the intended tool schema with synthetic typed values and cover both new detections and known dictionary matches.

## Chiarimento pre-esecuzione sulla risposta del modello

Nel [piano per risposte e tool di Din Din](../plans/2026-12-10-protected-llm-output-and-local-tool-resolution.md), il blocco della risposta finale per un nuovo dato personale apparente era una proposta da approvare. L'utente l'ha respinta: nella risposta mostrata all'utente autorizzato, Teams non deve né riscrivere né bloccare il testo per il solo fatto che il modello abbia emesso un nuovo valore che sembra un dato personale. Il fatto che un valore compaia nell'output non dimostra che sia inventato o vero. Restano distinti i controlli strutturali, i permessi di accesso e la risoluzione dei soli segnaposto noti nel destinatario autorizzato.

Il chiarimento riguarda la pubblicazione della risposta, non i dati che rientrano verso un provider. Cronologia e risultati dei tool restano soggetti alla protezione prima di ogni nuova richiesta al modello. Sul canale firmato dei tool non si inseriscono originali recuperati dal dizionario; la risoluzione rimane locale ai campi e ai tool autorizzati dopo verifica di firma e permessi. Nessun cambiamento è stato implementato e la baseline del piano non è stata riscritta.

## References

- [Activated diagnostic fields](../operations/2026-12-10-protected-turn-diagnostics.md)
- [Earlier PDF numeric refusal evidence](2026-12-10-din-din-pdf-tool-arguments-and-verda-routing.md)
- [Gateway stream replay](../../../apps/execution-plane/internal/chat/stream.go)
- [Gateway chat sequence initialization](../../../apps/execution-plane/internal/chat/chat.go)
- [Teams trace writer sequence deduplication](../../../apps/execution-plane/internal/trace/writer.go)

BudgetMind sources: `app/Services/Chat/ChatTurnEventProjector.php:145,222`, `app/Actions/v1/ChatReplay/SyncChatAction.php:30–43`.
