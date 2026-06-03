---
title: Catalogo errori dei provider AI correnti
created_at: 2026-06-03
audience: engineers
scope: envai-api errori provider-side, di sistema e runtime per i driver integrati (replicate, vertex, fal, openai)
---

# Catalogo errori dei provider AI correnti

## Ambito

Questo documento copre i quattro provider attualmente integrati nel codice, verificati in `app/Providers/AiServiceProvider.php:89-96` e `config/services.php:38-62`:

- **replicate**
- **vertex**
- **fal**
- **openai**

Le direttive richiedono altri provider, ma non sono ancora implementati nel codebase. Questo documento copre solo i provider attualmente integrati.

## A) Errori normalizzati Envai che possiamo ricevere oggi

### Errori del layer condiviso (ErrorNormalizer)

Tutti i driver passano attraverso `app/Services/AI/Helpers/ErrorNormalizer.php`. Quando un `ProviderTransportException` o `ProviderResponseException` viene catturato, il normalizzatore produce codici granulari per ogni HTTP status code distinto:

| Codice normalizzato | Trigger | Messaggio |
| --- | --- | --- |
| `provider_transport_error` | `ProviderTransportException` (qualsiasi) | "Provider transport error occurred." |
| `provider_400` | HTTP 400 | "Provider rejected the request as invalid." |
| `provider_401` | HTTP 401 | "Provider authentication failed." |
| `provider_402` | HTTP 402 | "Provider payment required." |
| `provider_403` | HTTP 403 | "Provider denied access." |
| `provider_404` | HTTP 404 | "Provider resource not found." |
| `provider_timeout` | HTTP 408 | "Provider request timed out." |
| `provider_413` | HTTP 413 | "Provider rejected request as too large." |
| `provider_422` | HTTP 422 | "Provider rejected request parameters." |
| `provider_429` | HTTP 429 | "Provider rate limit exceeded." |
| `provider_5xx` | HTTP >= 500 (non 408/429) | "Provider server error occurred." |
| `provider_4xx` | HTTP >= 400 (non 400-404,408,413,422,429) | "Provider client error occurred." |
| `provider_unknown_error` | default (status non mappato) | "Provider returned an unexpected error." |
| `submission_failure` | `ProviderSubmissionResultData` con `failure_code` nel meta, o default se assente | "Generation submission failed." |

**Fatto verificato da codice**: `ErrorNormalizer::fromException()` a `:24-72` e `ErrorNormalizer::classifyException()` a `:87-109` producono gli stessi codici granulari. Entrambi i metodi distinguono ogni status code 4xx specifico (400, 401, 402, 403, 404, 408, 413, 422, 429) in codici Envai dedicati, mentre i 5xx rimangono collassati in `provider_5xx`. I codici precedentemente non emessi (es. `provider_401`, `provider_403`, `provider_413`) sono ora raggiungibili attraverso tutti i driver perché il normalizzatore condiviso gestisce ogni status code upstream.

### Codici specifici per provider emessi oggi

#### Replicate

| Codice | Origine | File:line |
| --- | --- | --- |
| `replicate_transport_error` | `ConnectionException` durante submit | `ReplicateProviderDriver.php:89` |
| `replicate_poll_transport_error` | `ConnectionException` durante poll | `ReplicateProviderDriver.php:243` |
| `replicate_server_error` | `error_type` in meta per HTTP >= 500 (submit/poll) | `ReplicateProviderDriver.php:102,256` |
| `replicate_client_error` | `error_type` in meta per HTTP >= 400 (submit/poll) | `ReplicateProviderDriver.php:102,256` |
| `replicate_error` | Predizione in stato `failed` (webhook/poll) | `AbstractReplicateImageModelDriver.php:469` |

**Nota**: `replicate_server_error` e `replicate_client_error` sono valore del campo `error_type` nel meta, non il codice normalizzato principale. Il codice principale per risposte HTTP non-2xx da Replicate passa da `ErrorNormalizer` e ora produce codici granulari (es. `provider_401`, `provider_403`, `provider_429`) invece del generico `provider_4xx` o `provider_5xx`. Il codice `replicate_error` viene emesso direttamente da `normalizeFailure()` quando il webhook/poll riporta `status: failed`.

#### Fal

| Codice | Origine | File:line |
| --- | --- | --- |
| `fal_submit_transport_error` | `ConnectionException` durante submit | `FalProviderDriver.php:76` |
| `fal_poll_transport_error` | `ConnectionException` durante poll status | `FalProviderDriver.php:247` |
| `fal_result_transport_error` | `ConnectionException` durante fetch risultato | `FalProviderDriver.php:285` |
| `fal_provider_error` | `error_type` in meta per risposte non-2xx (submit/poll) | `FalProviderDriver.php:93,264` |
| `fal_error` | Webhook/poll con `status: ERROR` o `FAILED` | `AbstractFalImageModelDriver.php:454` |

**Nota**: `fal_provider_error` e valore del campo `error_type` nel meta. Il codice principale per risposte HTTP non-2xx da Fal passa da `ErrorNormalizer` e ora produce codici granulari. `fal_error` e emesso da `normalizeFailure()`.

#### Vertex

| Codice | Origine | File:line |
| --- | --- | --- |
| `vertex_unusable_response` | Risposta 2xx con body vuoto o non-array | `VertexProviderDriver.php:107` |
| `vertex_no_candidates` | `interpretLifecyclePayload`: array candidates vuoto | `AbstractVertexImageModelDriver.php:285` |
| `vertex_invalid_candidate` | `interpretLifecyclePayload`: candidate malformato | `AbstractVertexImageModelDriver.php:297` |
| `vertex_safety_block` | `interpretLifecyclePayload`: finishReason `SAFETY` o safety rating HIGH/MEDIUM | `AbstractVertexImageModelDriver.php:323` |
| `vertex_no_image_parts` | `interpretLifecyclePayload`: risposta valida ma nessuna immagine estratta | `AbstractVertexImageModelDriver.php:336` |

**Nota**: Vertex e sincrono (`submitsSynchronously(): true` a `:144`). Non esiste un percorso webhook/poll, quindi `normalizeFailure()` a `AbstractVertexImageModelDriver.php:447-466` viene usato raramente -- il flusso principale di fallimento passa da `interpretLifecyclePayload()`. Il campo `error_type` nel meta delle eccezioni HTTP contiene il campo `error.code` del payload errore upstream Google (un intero numerico come `400`, `429`, `500`) cosi com'e restituito da `$errorPayload['error']['code']` a `VertexProviderDriver.php:73`. **Nota**: il driver corrente preserva solo il `code` numerico; lo string `error.status` canonico di Google (es. `INVALID_ARGUMENT`, `RESOURCE_EXHAUSTED`) non viene preservato dal driver attuale.

#### OpenAI

| Codice | Origine | File:line |
| --- | --- | --- |
| `openai_unusable_response` | Risposta 2xx con body vuoto o non-array | `OpenAIProviderDriver.php:109` |
| `openai_no_data` | `interpretLifecyclePayload`: array `data` vuoto | `AbstractOpenAIImageModelDriver.php:357` |
| `openai_no_b64_images` | `interpretLifecyclePayload`: nessun `b64_json` estratto (default) | `AbstractOpenAIImageModelDriver.php:367` |
| `openai_inline_image_too_large` | `interpretLifecyclePayload`: immagine inline supera limiti di dimensione | `AbstractOpenAIImageModelDriver.php:367-371` |

**Nota**: OpenAI e sincrono (`submitsSynchronously(): true` a `:144`). Il campo `error_type` nel meta delle eccezioni HTTP contiene il codice errore upstream di OpenAI (es. `invalid_api_key`, `rate_limit_exceeded`) cosi come restituito da `$errorPayload['error']['code']` a `:76`.

### Codici del ciclo di vita / job

| Codice | Origine | File:line |
| --- | --- | --- |
| `provider_worker_timeout` | Job sincrono scaduto prima del completamento | `SubmitSynchronousImageGeneration.php:270` |
| `upload_unavailable` | Upload non trovato o file non disponibile durante reidratazione | `DtoRehydrationHelper.php:89,108` |
| `upload_expired` | Upload scaduto durante reidratazione | `DtoRehydrationHelper.php:97` |
| `internal_rehydration_error` | Errore generico durante `buildDto` nel job | `SubmitSynchronousImageGeneration.php:291` |
| `submission_failure` | `failure_code` da submission result meta, o default | `ErrorNormalizer.php:61` |

## B) Errori upstream documentati ufficialmente dal provider

### Replicate

**Fonte**: <https://replicate.com/docs/reference/error-codes>

| Codice upstream | Significato | Tipo |
| --- | --- | --- |
| `E1000` | Unknown error -- errore non categorizzato | Sistema |
| `E1001` | Model Out of Memory (OOM) -- memoria GPU esaurita | Modello |
| `E4875` | Internal Webhook URL Empty -- webhook URL mancante | Configurazione |
| `E6716` | Timeout Starting Prediction -- timeout avvio predizione | Infrastruttura |
| `E8367` | Prediction Stopped in Non-Terminal State -- predizione interrotta | Ciclo di vita |
| `E8765` | Model Health Check Failed -- health check modello fallito | Infrastruttura |
| `E9243` | Error Starting Prediction -- errore avvio predizione | Infrastruttura |
| `E9825` | Failed to Upload File -- upload file fallito | Input |

**Rate limit**: <https://replicate.com/docs/topics/predictions/rate-limits> -- Replicate documenta HTTP 429 per rate limiting, con body simile a `{"detail":"Request was throttled..."}`. I limiti variano per account e tipo di hardware. **Il comportamento preciso per throttling da credito esaurito o credito basso non e specificato nella documentazione ufficiale.**

**Ciclo di vita predizioni**: <https://replicate.com/docs/topics/predictions/lifecycle> -- Stati: `starting`, `processing`, `succeeded`, `failed`, `canceled`, `aborted`. Lo stato `failed` include un campo `error` stringa con dettaglio testuale.

**Webhook**: <https://replicate.com/docs/topics/webhooks/verify-webhook> -- Firma HMAC-SHA256. Nessun codice di errore specifico documentato per fallimenti di verifica.

**Credito prepagato**: <https://replicate.com/docs/topics/billing/prepaid-credit> -- Documenta esaurimento credito ma **non specifica** quale HTTP status o codice errore viene restituito quando il credito e esaurito.

### Fal

**Fonte**: <https://fal.ai/docs/documentation/model-apis/request-errors>, <https://fal.ai/docs/documentation/model-apis/errors>

| `error_type` upstream | HTTP status tipico | Significato |
| --- | --- | --- |
| `request_timeout` | 504 | Timeout elaborazione richiesta |
| `startup_timeout` | 504 | Runner non avviato in tempo |
| `runner_scheduling_failure` | 503 | Nessun runner disponibile |
| `runner_connection_timeout` | 503 | Timeout connessione runner |
| `runner_disconnected` | 503 | Runner disconnesso durante elaborazione |
| `runner_connection_refused` | 503 | Runner ha rifiutato connessione |
| `runner_connection_error` | 503 | Errore generico connessione runner |
| `runner_incomplete_response` | 502 | Risposta incompleta dal runner |
| `runner_server_error` | 500 | Errore interno runner |
| `client_disconnected` | 499 | Client ha chiuso connessione |
| `client_cancelled` | 499 | Richiesta cancellata dal client |
| `bad_request` | 400 | Richiesta malformata |
| `internal_error` | 500 | Errore interno imprevisto |

**Rate limit / concorrenza**: <https://fal.ai/docs/documentation/model-apis/concurrency-limits> -- Fal limita per concorrenza, non per richieste/minuto. Richieste dirette (`run()`-style) possono restituire HTTP 429 con `type: "concurrent_requests_limit"` e header `X-Fal-needs-retry: 1`, mentre le richieste in coda (queue) vengono trattenute e ritentate automaticamente anziche essere respinte. **Inferenza**: il comportamento preciso per auth 401/403 non e documentato nei dettagli del body di risposta.

**Queue**: <https://fal.ai/docs/documentation/model-apis/inference/queue> -- Stati: `IN_QUEUE`, `IN_PROGRESS`, `COMPLETED`. Il campo `error_type` e disponibile anche nelle risposte di stato per richieste fallite.

**Retry**: <https://fal.ai/docs/documentation/serverless/reliability/retries> -- Fal ritenta automaticamente alcuni errori. La documentazione menziona `X-Fal-Error-Type` header per accesso programmatico.

**Autenticazione**: <https://fal.ai/docs/api-reference/platform-apis/authentication> -- Header `Authorization: Key {api_key}`. **Non documenta** il comportamento preciso per chiave invalida o scaduta.

### Vertex (Google Cloud)

**Fonte**: <https://cloud.google.com/vertex-ai/generative-ai/docs/model-reference/api-errors>

Vertex AI restituisce errori nel formato Google API standard: oggetto `error` con `code` (intero), `message` (stringa), `status` (stringa), e array `details`.

**Codici HTTP standard Google**:

| HTTP | Significato |
| --- | --- |
| 400 | `INVALID_ARGUMENT` -- parametri non validi |
| 401 | `UNAUTHENTICATED` -- credenziali mancanti o invalide |
| 403 | `PERMISSION_DENIED` -- autorizzazione negata |
| 404 | `NOT_FOUND` -- risorsa non trovata |
| 429 | `RESOURCE_EXHAUSTED` -- quota o rate limit superato |
| 500 | `INTERNAL` -- errore interno Google |
| 503 | `UNAVAILABLE` -- servizio temporaneamente non disponibile |

**Rate limit 429**: <https://cloud.google.com/vertex-ai/generative-ai/docs/provisioned-throughput/error-code-429> -- Documenta esplicitamente HTTP 429 con `RESOURCE_EXHAUSTED` e fornisce strategie di retry con backoff esponenziale.

**Safety block**: <https://cloud.google.com/vertex-ai/generative-ai/docs/multimodal/process-blocked-responses> -- Il percorso documentato per il safety block e una risposta 2xx con `finishReason: SAFETY` e `safetyRatings` nei candidates. La documentazione ufficiale non esclude esplicitamente altri scenari di bordo in cui la risposta potrebbe avere forma diversa.

**GenerateContentResponse**: <https://cloud.google.com/vertex-ai/generative-ai/docs/reference/rest/v1/GenerateContentResponse> -- Documenta `candidates[]`, `promptFeedback`, `safetyRatings`. L'assenza di `candidates` puo indicare blocco totale.

**Troubleshooting**: <https://ai.google.dev/gemini-api/docs/troubleshooting> -- Guida complementare per errori comuni Gemini.

### OpenAI

**Fonte**: <https://developers.openai.com/api/docs/guides/error-codes>

| HTTP | Tipi di errore documentati |
| --- | --- |
| 401 | Invalid Authentication, API key non corretta, IP non autorizzato, account senza organizzazione |
| 403 | Paese/regione non supportato |
| 429 | Rate limit superato, quota esaurita, credito esaurito |
| 500 | Errore interno server |
| 503 | Server sovraccarico, "Slow Down" (throttling adattivo) |

**Rate limit**: <https://developers.openai.com/api/docs/guides/rate-limits> -- OpenAI distingue tra rate limit (RPM/RPD) e quota/credito. Entrambi restituiscono HTTP 429 ma con messaggi diversi. Header di risposta includono `x-ratelimit-*`.

**Image generation**: <https://developers.openai.com/api/docs/guides/image-generation> -- L'endpoint immagini segue gli stessi codici di errore HTTP dell'API generale. La guida ufficiale non documenta codici di errore specifici per la generazione immagini oltre a quelli gia elencati nella sezione errori generale.

**Safety checks**: <https://developers.openai.com/api/docs/guides/safety-checks> -- OpenAI introduce safety check pre-generazione. **La documentazione ufficiale non specifica se i safety block restituiscono HTTP errore o risposta 2xx con payload vuoto/bloccato**.

**Moderation**: <https://developers.openai.com/api/docs/guides/moderation> -- Endpoint separato per moderation. Non direttamente integrato nel flusso immagini.

## C) Mappatura pratica provider -> errori Envai e comportamento di fallback

### Come il codice corrente collassa o preserva i fallimenti upstream

#### Regola generale (ErrorNormalizer)

Per ogni eccezione HTTP da qualsiasi provider:

- `ConnectionException` -> `ProviderTransportException` -> `provider_transport_error`
- HTTP 400 -> `provider_400`
- HTTP 401 -> `provider_401`
- HTTP 402 -> `provider_402`
- HTTP 403 -> `provider_403`
- HTTP 404 -> `provider_404`
- HTTP 408 -> `provider_timeout`
- HTTP 413 -> `provider_413`
- HTTP 422 -> `provider_422`
- HTTP 429 -> `provider_429`
- HTTP >= 500 -> `provider_5xx`
- HTTP >= 400 (non mappato sopra) -> `provider_4xx`
- Non classificato -> `provider_unknown_error`

**Il codice upstream originale viene preservato nel campo `error_type` del meta**, non nel codice normalizzato principale. Questo significa che un 401 da OpenAI arriva come codice `provider_401` con meta `{error_type: "invalid_api_key", http_status: 401}`.

### Politica di fallback corrente

Il fallback orchestrator in `app/Services/AI/Lifecycle/FallbackOrchestrator.php` applica queste regole:

- **Massimo un fallback**: `MAX_ATTEMPTS_PER_REQUEST = 2` (un tentativo primario + al massimo un tentativo di fallback). Non sono possibili terzi tentativi.
- **Codici retryable** (attivano fallback automatico):
  - `provider_401` -- autenticazione fallita
  - `provider_402` -- pagamento richiesto
  - `provider_403` -- accesso negato
  - `provider_404` -- risorsa non trovata
  - `provider_429` -- rate limit
  - `provider_5xx` / `provider_502` / `provider_503` / `provider_504` -- errori server
  - `provider_timeout` / `provider_transport_error` / `provider_connection_error` -- errori di rete
  - `provider_unavailable` / `provider_unknown_error` -- errori transienti generici
  - `polling_unexpected_response` -- polling anomalo
- **Codici non-retryable** (fallimento terminale, nessun fallback):
  - `provider_400` -- richiesta invalida
  - `provider_413` -- payload troppo grande
  - `provider_422` -- parametri rifiutati
  - `provider_4xx` (generico) -- errore client non specifico
  - `vertex_safety_block` / `safety_policy` / `content_filter` -- blocchi di sicurezza
  - `validation_error` / `unsupported_parameter` / `malformed_response` -- errori di validazione
  - `quota_exceeded` -- quota esaurita

**Il fallback viene eseguito solo se** l'attempt e in stato `Failed`, il codice e retryable, l'attempt non e gia stato superseded, il numero di attempt totali e inferiore a `MAX_ATTEMPTS_PER_REQUEST`, e il provider di fallback e diverso dal provider che ha fallito.

### Avvertenza di sicurezza irrisolta: `provider_403` retryable

**Questo e un finding di sicurezza non risolto**, documentato in `substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md` (sezione "Update: 2026-06-03", finding medium).

Il codice `provider_403` e attualmente nella lista `RETRYABLE_FAILURE_CODES` del `FallbackOrchestrator`. Un HTTP 403 upstream puo significare:

- **Caso legittimo di fallback**: outage di configurazione/auth del provider, modello non disponibile per l'account, restrizione regionale temporanea. In questi scenari, passare a un altro provider ha senso operativo.
- **Caso problematico**: content policy denial, accesso bloccato per violazione delle policy, blocco per prompt o immagini non consentiti. In questi scenari, il fallback automatico invia lo stesso prompt e le stesse immagini a un altro provider senza prova che il rifiuto sia provider-owned, creando un **bypass cross-provider delle policy di denial** e **costo duplicato**.

Il limite di un solo fallback (`MAX_ATTEMPTS_PER_REQUEST = 2`) limita l'amplificazione a due tentativi ma non elimina il rischio di bypass o il costo duplicato. La remediation raccomandata dalla security review e di rimuovere `provider_403` dalla lista retryable di default e introdurre codici espliciti provider-owned (es. `provider_auth_misconfig`, `provider_model_access_outage`) per i soli casi in cui il fallback e sicuro.

Questa avvertenza **non e risolta** e rimane un rischio medium attivo nel codebase corrente. La decisione se accettare o mitigare questo rischio spetta al team.

#### Mappa Replicate

| Scenario upstream | Codice Envai finale |
| --- | --- |
| Errore di connessione submit | `provider_transport_error` (normalizzato) + meta `{error_code: "replicate_transport_error"}` |
| Errore di connessione poll | `provider_transport_error` (normalizzato) + meta `{error_code: "replicate_poll_transport_error"}` |
| HTTP 400 | `provider_400` |
| HTTP 401 | `provider_401` |
| HTTP 402 | `provider_402` |
| HTTP 403 | `provider_403` |
| HTTP 404 | `provider_404` |
| HTTP 413 | `provider_413` |
| HTTP 422 | `provider_422` |
| HTTP 429 | `provider_429` |
| HTTP 5xx | `provider_5xx` + meta `{error_type: "replicate_server_error"}` |
| Predizione `failed` via webhook/poll | `replicate_error` (da `normalizeFailure`) |
| Predizione `canceled` via webhook/poll | `GenerationStatus::Cancelled` (senza codice errore) |

**Osservazione**: Replicate usa `E####` codici proprietari che il driver corrente **non estrae ne mappa**. Il campo `error` della predizione viene loggato ma non classificato per tipo specifico.

#### Mappa Fal

| Scenario upstream | Codice Envai finale |
| --- | --- |
| Errore di connessione submit | `provider_transport_error` + meta `{error_code: "fal_submit_transport_error"}` |
| Errore di connessione poll | `provider_transport_error` + meta `{error_code: "fal_poll_transport_error"}` |
| Errore di connessione result fetch | `provider_transport_error` + meta `{error_code: "fal_result_transport_error"}` |
| HTTP 400 | `provider_400` + meta `{error_type: "fal_provider_error"}` |
| HTTP 401 | `provider_401` + meta `{error_type: "fal_provider_error"}` |
| HTTP 403 | `provider_403` + meta `{error_type: "fal_provider_error"}` |
| HTTP 413 | `provider_413` + meta `{error_type: "fal_provider_error"}` |
| HTTP 5xx | `provider_5xx` + meta `{error_type: "fal_provider_error"}` |
| Result fetch HTTP non-2xx | envelope con `status: "ERROR"` -> `fal_error` (da `normalizeFailure`) |
| Nessuna image URL in risultato completato | envelope con `status: "ERROR"` -> `fal_error` |
| Webhook/poll con `status: ERROR`/`FAILED` | `fal_error` (da `normalizeFailure`) |

**Lacuna**: i `error_type` specifici di Fal (`request_timeout`, `runner_scheduling_failure`, ecc.) non vengono mappati a codici Envai distinti. Tutti collassano nel binario `provider_4xx`/`provider_5xx` dell'ErrorNormalizer o in `fal_error` dal model driver.

#### Mappa Vertex (sincrono)

| Scenario upstream | Codice Envai finale |
| --- | --- |
| Errore di connessione | `provider_transport_error` |
| HTTP 400 `INVALID_ARGUMENT` | `provider_400` + meta `{error_type: <error.code numerico Google>}` |
| HTTP 401 `UNAUTHENTICATED` | `provider_401` + meta `{error_type: <error.code numerico Google>}` |
| HTTP 403 `PERMISSION_DENIED` | `provider_403` + meta `{error_type: <error.code numerico Google>}` |
| HTTP 429 `RESOURCE_EXHAUSTED` | `provider_429` + meta `{error_type: <error.code numerico Google>}` |
| HTTP 5xx | `provider_5xx` + meta `{error_type: <error.code numerico Google>}` |
| Risposta 2xx non utilizzabile | `vertex_unusable_response` (failure_code) |
| Nessun candidate | `vertex_no_candidates` |
| Candidate malformato | `vertex_invalid_candidate` |
| Safety block (`finishReason: SAFETY` o rating HIGH/MEDIUM) | `vertex_safety_block` |
| Nessuna immagine estratta | `vertex_no_image_parts` |

**Punto importante**: Vertex e l'unico provider che gestisce esplicitamente il safety block a livello di modello (`vertex_safety_block`). Per OpenAI, il safety check **non** e gestito dal driver corrente -- non esiste `openai_safety_block`.

#### Mappa OpenAI (sincrono)

| Scenario upstream | Codice Envai finale |
| --- | --- |
| Errore di connessione | `provider_transport_error` |
| HTTP 400 | `provider_400` |
| HTTP 401 `invalid_api_key` | `provider_401` + meta `{error_type: "invalid_api_key"}` |
| HTTP 403 | `provider_403` |
| HTTP 429 `rate_limit_exceeded` | `provider_429` + meta `{error_type: "rate_limit_exceeded"}` |
| HTTP 429 `insufficient_quota` | `provider_429` |
| HTTP 5xx | `provider_5xx` |
| Risposta 2xx non utilizzabile | `openai_unusable_response` (failure_code) |
| Nessun `data` nella risposta | `openai_no_data` |
| Nessun `b64_json` nelle immagini | `openai_no_b64_images` (default) |
| Immagine inline supera limiti dimensione | `openai_inline_image_too_large` |
| Safety block (se presente) | **non gestito**. **Inferenza / non documentato ufficialmente**: potrebbe collassare in `openai_no_data` o `openai_no_b64_images`, ma il comportamento esatto delle API immagini non e specificato da OpenAI. |

### Tabella riepilogativa: da upstream a Envai

| Provider | Upstream | Envai |
| --- | --- | --- |
| Replicate | `E1000` (unknown) | `replicate_error` |
| Replicate | `E1001` (OOM) | `replicate_error` |
| Replicate | `E9825` (upload failed) | `replicate_error` |
| Replicate | HTTP 429 | `provider_429` |
| Replicate | HTTP 401 (token invalido) | `provider_401` |
| Replicate | HTTP 403 | `provider_403` |
| Fal | `request_timeout` (504) | `provider_5xx` (collassato) |
| Fal | `runner_scheduling_failure` (503) | `provider_5xx` (collassato) |
| Fal | `bad_request` (400) | `provider_400` |
| Fal | Result fetch HTTP non-2xx | `fal_error` |
| Vertex | HTTP 400 `INVALID_ARGUMENT` | `provider_400` + meta `{error_type: "400"}` (il driver preserva `error.code` numerico, non lo `status` string `INVALID_ARGUMENT`) |
| Vertex | HTTP 401 `UNAUTHENTICATED` | `provider_401` |
| Vertex | HTTP 403 `PERMISSION_DENIED` | `provider_403` |
| Vertex | HTTP 429 `RESOURCE_EXHAUSTED` | `provider_429` |
| Vertex | Safety block 2xx | `vertex_safety_block` |
| OpenAI | HTTP 400 | `provider_400` |
| OpenAI | HTTP 401 `invalid_api_key` | `provider_401` + meta `{error_type: "invalid_api_key"}` |
| OpenAI | HTTP 429 `rate_limit_exceeded` | `provider_429` |
| OpenAI | HTTP 429 `insufficient_quota` | `provider_429` |
| OpenAI | HTTP 5xx | `provider_5xx` |
| OpenAI | Safety block (se presente) | **non gestito**. **Inferenza / non documentato ufficialmente**: potrebbe collassare in `openai_no_data` o `openai_no_b64_images`, ma il comportamento esatto delle API immagini non e specificato da OpenAI. |

## D) Errori riconosciuti dal framework ma non emessi oggi dai driver correnti

I seguenti codici sono riconosciuti da `app/Services/AI/Routing/ProviderHealthFailureCodes.php:7-51` e `app/Services/AI/Lifecycle/FallbackOrchestrator.php:27-67`, ma **nessun driver corrente li emette**:

### Codici di health (ProviderHealthFailureCodes::PROVIDER_HEALTH_CODES)

| Codice | Riconosciuto da | Emesso oggi? |
| --- | --- | --- |
| `provider_connection_error` | Health + fallback retryable | **No** -- l'ErrorNormalizer mappa `ConnectionException` a `provider_transport_error` |
| `provider_502` | Health + fallback retryable | **No** -- collassa in `provider_5xx` |
| `provider_503` | Health + fallback retryable | **No** -- collassa in `provider_5xx` |
| `provider_504` | Health + fallback retryable | **No** -- collassa in `provider_5xx` |
| `provider_unavailable` | Health + fallback retryable | **No** |
| `polling_unexpected_response` | Health + fallback retryable | **No** |

### Codici non-retryable aggiuntivi (solo FallbackOrchestrator)

| Codice | Emesso oggi? |
| --- | --- |
| `safety_policy` | **No** |
| `content_filter` | **No** |
| `validation_error` | **No** |
| `unsupported_parameter` | **No** |
| `malformed_response` | **No** |
| `quota_exceeded` | **No** |

**Implicazione pratica**: questi codici esistono per robustezza futura. Se un provider futuro iniziasse a emettere `provider_502` o `safety_policy`, il sistema di fallback e health monitoring li gestirebbe correttamente senza modifiche. Oggi sono irraggiungibili perche l'ErrorNormalizer collassa tutti i 5xx in `provider_5xx` e i codici di policy/sicurezza non sono ancora emessi dai driver.

### Codici 4xx che erano precedentemente non emessi

A differenza della versione precedente di questo catalogo, i codici `provider_400`, `provider_401`, `provider_402`, `provider_403`, `provider_404`, `provider_413`, `provider_422` **sono ora emessi** dall'ErrorNormalizer per ogni driver. Non compaiono piu in questa sezione D perche sono raggiungibili in produzione.

## E) Lacune documentali del provider

### Replicate

- **Rate limiting credito esaurito**: Replicate documenta HTTP 429 per rate limit base, ma **non specifica** il comportamento esatto per throttling da credito prepagato esaurito o credito basso.
- **Credito prepagato esaurito**: la doc sul billing menziona il concetto ma **non specifica** quale HTTP status o codice `E####` viene restituito quando il credito e finito.
- **Timeout avvio predizione**: il codice `E6716` e documentato, ma **non e chiaro** se venga restituito come HTTP errore o come stato `failed` nella predizione.

### Fal

- **Superamento limiti concorrenza (richieste dirette)**: per richieste dirette (`run()`), Fal documenta HTTP 429 con `type: "concurrent_requests_limit"`. Per le richieste in coda (queue), Fal le ritiene e le ritenta. **Inferenza**: i dettagli del body per auth fallita (401/403) rimangono non documentati ufficialmente.
- **Chiave API invalida/scaduta**: **non documentato** il comportamento per autenticazione fallita. La doc elenca `bad_request` (400) ma non menziona errori 401 specifici.
- **Errori modello-specifici**: la doc distingue tra "request errors" (infrastruttura) e "model errors" (validazione), ma la pagina model errors (`https://fal.ai/docs/documentation/model-apis/errors`) non e stata verificata in questa sessione.

### Vertex

- **Safety block**: la doc documenta il percorso 2xx con `finishReason: SAFETY` e `safetyRatings`, ma non copre esplicitamente scenari di bordo in cui la risposta potrebbe assumere forme diverse. Il driver corrente assume sempre 2xx + `finishReason`.
- **Formato errore specifico per generazione immagini**: la pagina `api-errors` e generica per tutta Vertex AI. **Non esiste** (o non e stata trovata) una pagina dedicata agli errori specifici dell'endpoint `generateContent` per immagini.
- **Rate limit 429**: ben documentato con backoff consigliato. **Non chiaro** se ci sono header `Retry-After` standard.

### OpenAI

- **Safety block nelle immagini**: la doc menziona safety checks (<https://developers.openai.com/api/docs/guides/safety-checks>) ma **non specifica** il comportamento per le API immagini -- se il blocco restituisce HTTP errore (e quale) o risposta 2xx con payload vuoto.
- **Moderation integrata**: non chiaro se l'endpoint immagini applichi moderation automaticamente e con quali codici di errore.
- **Rate limit header**: OpenAI espone `x-ratelimit-*` header. I driver correnti **non li leggono ne li propagano** nel meta dell'errore.

## F) Registrazione interna della history dei provider

### Dove viene archiviata

La history degli eventi provider-side viene archiviata nella tabella `image_generation_provider_events` tramite `app/Services/AI/Helpers/ProviderEventRecorder.php`. Ogni evento registrato include:

- `request_id` e `attempt_id` -- collegamento alla richiesta e al tentativo
- `provider` -- il provider che ha generato l'evento
- `event_kind` -- uno dei seguenti tipi evento:
  - `submit-ack` -- acknowledge della submission (chiamato dopo `submit()` riuscito)
  - `submit-error` -- errore durante la submission (chiamato nel catch di eccezioni HTTP/transport)
  - `polling` -- evento di polling periodico
  - `polling-error` -- errore durante il polling
  - `webhook` -- evento ricevuto via webhook dal provider
- `payload` -- il payload dell'evento, sanitizzato
- `payload_hash` -- hash SHA-256 del payload JSON
- `status` -- stato dell'evento (es. `Accepted`)

### Cosa viene redatto

Il sanitizer (`ProviderEventRecorder::sanitize()`) applica queste protezioni prima di archiviare:

1. **Chiavi segrete**: tutte le chiavi che contengono pattern come `authorization`, `api_key`, `token`, `secret`, `password`, `signature`, `private_key` vengono sostituite con `[redacted]`.
2. **Blob binari**: campi come `b64_json`, `inlineData.data`, `base64`, `image_bytes`, data-URI e stringhe base64 di dimensione >100 byte vengono sostituiti con `{_blob_hash, _blob_size, _blob_mime?}`. L'hash e calcolato sui byte decodificati, non sulla stringa codificata.
3. **Stringhe non-UTF-8**: qualsiasi stringa che non supera `mb_check_encoding($value, 'UTF-8')` viene sostituita con `{_binary_hash, _binary_size}`.
4. **Encoding JSON**: l'encoding del payload usa `JSON_INVALID_UTF8_SUBSTITUTE` per evitare eccezioni su byte non validi residui.

### Cosa NON viene esposto pubblicamente

- Lo status resource (`ImageGenerationStatusResource`) non include mai la history dei provider event.
- Il payload degli outbound webhook (`OutboundWebhookPayloadFactory`) non include mai la history dei provider event.
- La history e accessibile solo internamente via database e non e esposta in nessun endpoint API pubblico.

### Risoluzione del finding di sicurezza raw-body

Il finding medium "raw non-JSON provider bodies can enter event history" (documentato in `substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md`) e stato risolto:

- OpenAI e Vertex ora memorizzano i body provider non-array come `raw_body_hash` + `raw_body_size` invece di `_raw_body` (`OpenAIProviderDriver.php:98-116`, `VertexProviderDriver.php:96-114`).
- Il sanitizer gestisce esplicitamente stringhe non-UTF-8 con hash/size (`ProviderEventRecorder.php:194-201`).
- L'encoding payload usa `JSON_INVALID_UTF8_SUBSTITUTE` (`ProviderEventRecorder.php:409-415`).

---

## Riferimenti ai file nel codebase

| File | Linee | Ruolo |
| --- | --- | --- |
| `app/Services/AI/Helpers/ErrorNormalizer.php` | 24-72,87-109 | Normalizzazione condivisa eccezioni HTTP e transport (codici granulari 4xx) |
| `app/Services/AI/Helpers/ProviderEventRecorder.php` | 12-430 | Registrazione e sanitizzazione eventi provider |
| `app/Services/AI/Routing/ProviderHealthFailureCodes.php` | 7-51 | Vocabolario codici per health monitoring |
| `app/Services/AI/Lifecycle/FallbackOrchestrator.php` | 28-125 | Logica retry/fallback con classificazione codici e max 2 tentativi |
| `app/Services/AI/Lifecycle/OutboundWebhookPayloadFactory.php` | 14-36 | Payload outbound webhook (nessuna history provider) |
| `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php` | 15-49 | Status resource pubblico (nessuna history provider) |
| `app/Services/AI/Replicate/ReplicateProviderDriver.php` | 82-127,236-259 | Submit e poll Replicate |
| `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php` | 455-499 | normalizeFailure Replicate |
| `app/Services/AI/Fal/FalProviderDriver.php` | 71-110,242-340 | Submit, poll e result fetch Fal |
| `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php` | 440-484 | normalizeFailure Fal |
| `app/Services/AI/Vertex/VertexProviderDriver.php` | 52-121 | Submit sincrono Vertex |
| `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php` | 277-466 | interpretLifecyclePayload e normalizeFailure Vertex |
| `app/Services/AI/OpenAI/OpenAIProviderDriver.php` | 52-123 | Submit sincrono OpenAI |
| `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php` | 349-546 | interpretLifecyclePayload e normalizeFailure OpenAI |
| `app/Jobs/AI/SubmitSynchronousImageGeneration.php` | 252-329 | Gestione errori job sincrono |
| `app/Services/AI/Helpers/DtoRehydrationHelper.php` | 82-119 | Codici reidratazione upload |
| `substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md` | 26-75 | Security review con finding risolti e irrisolti |

## Riferimenti alla documentazione ufficiale

| Provider | URL |
| --- | --- |
| Replicate error codes | <https://replicate.com/docs/reference/error-codes> |
| Replicate rate limits | <https://replicate.com/docs/topics/predictions/rate-limits> |
| Replicate lifecycle | <https://replicate.com/docs/topics/predictions/lifecycle> |
| Replicate webhook verify | <https://replicate.com/docs/topics/webhooks/verify-webhook> |
| Replicate prepaid credit | <https://replicate.com/docs/topics/billing/prepaid-credit> |
| Fal request errors | <https://fal.ai/docs/documentation/model-apis/request-errors> |
| Fal model errors | <https://fal.ai/docs/documentation/model-apis/errors> |
| Fal queue | <https://fal.ai/docs/documentation/model-apis/inference/queue> |
| Fal retries | <https://fal.ai/docs/documentation/serverless/reliability/retries> |
| Fal concurrency | <https://fal.ai/docs/documentation/model-apis/concurrency-limits> |
| Fal authentication | <https://fal.ai/docs/api-reference/platform-apis/authentication> |
| Vertex API errors | <https://cloud.google.com/vertex-ai/generative-ai/docs/model-reference/api-errors> |
| Vertex GenerateContentResponse | <https://cloud.google.com/vertex-ai/generative-ai/docs/reference/rest/v1/GenerateContentResponse> |
| Vertex blocked responses | <https://cloud.google.com/vertex-ai/generative-ai/docs/multimodal/process-blocked-responses> |
| Vertex error 429 | <https://cloud.google.com/vertex-ai/generative-ai/docs/provisioned-throughput/error-code-429> |
| Gemini troubleshooting | <https://ai.google.dev/gemini-api/docs/troubleshooting> |
| OpenAI error codes | <https://developers.openai.com/api/docs/guides/error-codes> |
| OpenAI image generation | <https://developers.openai.com/api/docs/guides/image-generation> |
| OpenAI rate limits | <https://developers.openai.com/api/docs/guides/rate-limits> |
| OpenAI safety checks | <https://developers.openai.com/api/docs/guides/safety-checks> |
| OpenAI moderation | <https://developers.openai.com/api/docs/guides/moderation> |
