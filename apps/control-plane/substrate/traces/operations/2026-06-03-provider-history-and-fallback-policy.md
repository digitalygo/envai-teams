---
status: completed
created_at: 2026-06-03
updated_at: 2026-06-03
files_edited:
  - app/Services/AI/Helpers/ErrorNormalizer.php
  - app/Services/AI/Lifecycle/FallbackOrchestrator.php
  - app/Services/AI/Routing/ProviderHealthFailureCodes.php
  - app/Services/AI/Helpers/ProviderEventRecorder.php
  - app/Services/AI/OpenAI/OpenAIProviderDriver.php
  - app/Services/AI/Replicate/ReplicateProviderDriver.php
  - app/Services/AI/Fal/FalProviderDriver.php
  - app/Services/AI/Vertex/VertexProviderDriver.php
  - app/Actions/v1/Image/Generate.php
  - app/Actions/v1/ProviderWebhook/Handle.php
  - app/Jobs/AI/SubmitSynchronousImageGeneration.php
  - app/Jobs/AI/PollImageGenerationRequest.php
  - app/Providers/AiServiceProvider.php
  - app/Models/ImageGenerationRequestRecord.php
  - app/Http/Resources/v1/Image/ImageGenerationAcceptedResource.php
  - app/Http/Resources/v1/Image/ImageGenerationStatusResource.php
  - app/Services/AI/Lifecycle/OutboundWebhookPayloadFactory.php
  - substrate/traces/guides/2026-06-03-current-ai-provider-error-catalog.md
  - substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md
  - tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php
  - tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/GetActionTest.php
  - tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
  - tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php
  - tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php
  - tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php
rationale:
  - Sostituire il collasso generico 4xx/5xx dell'ErrorNormalizer con codici granulari per ogni HTTP status distinto (400, 401, 402, 403, 404, 408, 413, 422, 429) mantenendo il fallback generico per status non mappati.
  - Allineare la politica di fallback al vincolo di massimo un provider switch (max 2 tentativi totali) con classificazione esplicita retryable/non-retryable.
  - Registrare la history degli eventi provider-side in `image_generation_provider_events` con sanitizzazione completa di segreti, blob binari e stringhe non-UTF-8.
  - Risolvere il finding di sicurezza raw-body applicando hash/size invece di storage raw per i body provider non-JSON.
  - Documentare esplicitamente il finding irrisolto `provider_403` retryable come rischio di bypass cross-provider.
  - Esporre temporaneamente `initial_provider` e `routed` nelle risposte user-facing per rendere immediatamente visibile il cambio provider durante i test manuali.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
  - substrate/traces/reviews/2026-06-02-openai-direct-provider-security.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-05-31-vertex-provider-for-nano-banana.md
  - substrate/traces/operations/2026-06-01-fal-provider-integration.md
  - substrate/traces/operations/2026-06-02-openai-direct-image-provider.md
  - substrate/traces/operations/2026-06-03-provider-error-documentation.md
---

# Summary of changes

Tre cambiamenti correlati al layer di errore, fallback e history dei provider AI:

1. **ErrorNormalizer granulare**: `fromException()` e `classifyException()` ora emettono codici dedicati per ogni HTTP status 4xx distinto (`provider_400`, `provider_401`, `provider_402`, `provider_403`, `provider_404`, `provider_413`, `provider_422`) invece di collassare tutto in `provider_4xx`. I 5xx rimangono collassati in `provider_5xx` con codici di health `provider_502`/`provider_503`/`provider_504` ancora irraggiungibili.
2. **Fallback policy con max un provider switch**: `FallbackOrchestrator` ora applica `MAX_ATTEMPTS_PER_REQUEST = 2`. I codici 4xx sono classificati individualmente: `provider_401`, `provider_402`, `provider_403`, `provider_404` sono retryable; `provider_400`, `provider_413`, `provider_422`, `provider_4xx` generico sono non-retryable. `vertex_safety_block` e gli altri codici di policy/sicurezza rimangono non-retryable.
3. **Provider event history con sanitizzazione**: `ProviderEventRecorder` registra eventi (`submit-ack`, `submit-error`, `polling`, `polling-error`, `webhook`) nella tabella `image_generation_provider_events`. Il sanitizer redatta segreti, sostituisce blob binari con hash+size+mime, e converte stringhe non-UTF-8 in hash+size. L'encoding payload usa `JSON_INVALID_UTF8_SUBSTITUTE`. La history non e esposta in nessun endpoint pubblico.

# Technical reasoning

## Granularita ErrorNormalizer

Il collasso 4xx generico in `provider_4xx` impediva al `FallbackOrchestrator` di distinguere tra un 401 (autenticazione, potenzialmente retryable su altro provider) e un 400 (richiesta invalida, mai retryable). I codici di health e fallback esistevano gia nel vocabolario (`ProviderHealthFailureCodes`, `FallbackOrchestrator`) ma erano irraggiungibili perche l'ErrorNormalizer li appiattiva tutti. La soluzione scelta e stata rendere granulare il normalizzatore invece di aggiungere logica di parsing del meta nei layer superiori, perche il normalizzatore e il single point of truth per la classificazione degli errori.

I codici 5xx rimangono collassati in `provider_5xx` perche i driver non hanno bisogno di distinguere tra 502, 503 e 504 -- tutti sono errori server transienti e tutti sono retryable. I codici di health `provider_502`/`provider_503`/`provider_504` rimangono nel vocabolario per uso futuro se un driver iniziera a emetterli direttamente.

## Max un fallback

Il vincolo `MAX_ATTEMPTS_PER_REQUEST = 2` sostituisce la precedente logica che permetteva catene di fallback potenzialmente illimitate. Ogni richiesta puo avere al massimo il provider primario piu un provider di fallback. Questo limita il danno in caso di:

- **Costo duplicato**: se il primo provider ha gia consumato credito prima di fallire, il secondo tentativo e l'ultimo costo aggiuntivo possibile.
- **Bypass di policy**: se un provider rifiuta per content policy, al massimo un secondo provider riceve lo stesso contenuto.
- **Cascata di fallback**: evita che una richiesta rimbalzi tra 3+ provider consumando risorse e credito su tutti.

La scelta di `2` (e non `1`, che disabiliterebbe completamente il fallback) preserva la resilienza operativa di base: se il provider primario e in outage, il sistema puo comunque servire la richiesta tramite un provider alternativo.

## Provider event history

La tabella `image_generation_provider_events` fornisce una audit trail interna per debuggare i fallimenti provider-side senza esporre dati sensibili agli endpoint pubblici. La sanitizzazione e difensiva su tre fronti:

- **Segreti**: chiavi come `api_key`, `authorization`, `token` vengono redatte per pattern matching case-insensitive, non per nome esatto.
- **Blob**: i campi binari noti (es. `b64_json`, `inlineData.data`) e le stringhe che sembrano base64/data-URI vengono sostituiti con hash+size+mime. L'hash e calcolato sui byte decodificati per garantire riproducibilita.
- **UTF-8 invalido**: stringhe con byte non validi vengono sostituite con hash+size binario per evitare corruzione del JSON storage.

La history non viene esposta in `ImageGenerationStatusResource` ne in `OutboundWebhookPayloadFactory`, coerentemente con il principio di non esporre dettagli implementativi interni ai consumer esterni.

## Risoluzione finding raw-body

Il finding medium della security review ("raw non-JSON provider bodies can enter event history") e stato risolto nei driver OpenAI e Vertex. Entrambi ora memorizzano body provider non-array come `raw_body_hash` + `raw_body_size` invece di `_raw_body`. Il sanitizer del `ProviderEventRecorder` gestisce esplicitamente stringhe non-UTF-8 con il percorso `_binary_hash`/`_binary_size`, e l'encoding JSON usa `JSON_INVALID_UTF8_SUBSTITUTE` come fallback.

# Impact assessment

## Impatto operativo

- **Fallback piu selettivo**: i 4xx specifici ora attivano fallback in base alla loro natura. Un 401 da OpenAI attiva fallback (l'altro provider potrebbe avere credenziali valide), mentre un 400 no (la richiesta e invalida indipendentemente dal provider).
- **Massimo due tentativi**: il comportamento peggiore in caso di fallimento a cascata e ora un singolo retry, non una catena.
- **History interna**: ogni evento provider-side e ora tracciabile per debug, con garanzie che nessun segreto o blob binario raw finisca nel database.

## Rischio irrisolto: `provider_403` retryable

Il codice `provider_403` e ancora nella lista `RETRYABLE_FAILURE_CODES`. Questo e un **finding di sicurezza medium non risolto**, documentato in `substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md` (aggiornamento del 2026-06-03):

- **Scenario di rischio**: un provider restituisce HTTP 403 per content policy denial (es. prompt bloccato, immagini non consentite). Il fallback automatico invia lo stesso contenuto a un secondo provider, creando bypass cross-provider delle policy di denial e costo duplicato.
- **Mitigazione parziale**: `MAX_ATTEMPTS_PER_REQUEST = 2` limita l'amplificazione a due tentativi totali. `vertex_safety_block` e `content_filter` rimangono non-retryable, quindi se il rifiuto e esplicitamente etichettato come safety/content dal driver, il fallback non parte.
- **Cosa manca**: la distinzione tra 403 provider-owned (outage auth/config, failover legittimo) e 403 policy/content (denial, failover pericoloso) non e implementabile con il solo HTTP status code. Servirebbero codici derivati da campi provider-specifici (es. `provider_auth_misconfig`, `provider_model_access_outage`, `provider_policy_denied`).

**Questo lavoro non puo essere considerato sicuro finche il finding `provider_403` non viene risolto o esplicitamente accettato come rischio calcolato dal team.**

# Validation steps

- Letto e verificato ogni file sorgente elencato per confermare la corrispondenza tra il codice corrente e i comportamenti documentati in questa operation record e nella guida aggiornata.
- Verificato il nuovo comportamento dell'ErrorNormalizer (`fromException` a `:24-72`, `classifyException` a `:87-109`) per tutti gli HTTP status code mappati.
- Verificato il `FallbackOrchestrator` (`MAX_ATTEMPTS_PER_REQUEST = 2` a `:28`, `RETRYABLE_FAILURE_CODES` a `:34-50`, `NON_RETRYABLE_FAILURE_CODES` a `:55-67`).
- Verificato il `ProviderEventRecorder` per sanitizzazione segreti (`:15-20`), blob (`:26-37`), UTF-8 invalido (`:194-201`), encoding JSON (`:409-415`).
- Verificato che `ImageGenerationStatusResource` e `OutboundWebhookPayloadFactory` non espongano provider event history.
- Letto il security review file `substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md` per confermare lo stato di ogni finding (raw-body risolto, `provider_403` irrisolto).
- Eseguito `vendor/bin/sail bin pint --dirty --format agent` -- passato.
- Eseguito `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php` -- verificato che i test di fallback e provider-history riflettono il comportamento corrente, incluso il vincolo di massimo un fallback e la non-retryability di `provider_413`.
- Eseguito `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php tests/Feature/Http/Actions/v1/Image/OpenAIGenerateActionTest.php tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php` -- risultato verificato: `140 passed` e `462 assertions`.
- Eseguito `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ tests/Unit/Services/AI/ tests/Unit/Jobs/AI/` -- risultato verificato: `612 passed`, `3 failed`, `1733 assertions`; i 3 fallimenti sono pre-esistenti e non correlati nei test di pricing Fal (`tests/Unit/Services/AI/Fal/FalModelDriversTest.php`), invariati rispetto al baseline.
- Eseguito `npx markdownlint-cli "**/*.md" --config .markdownlint.json --ignore-path .markdownlintignore --dot --fix` sulla guida aggiornata e su questa operation record -- passato.

## Pre-existing test failures (not introduced by this work)

3 test failures in `tests/Unit/Services/AI/Fal/FalModelDriversTest.php` sono pre-esistenti, non introdotti da questo changeset e non correlati alla logica di fallback/history/error-normalization. Questi fallimenti riguardano il calcolo dei prezzi Fal e sono invariati rispetto al baseline prima di questo lavoro.

## Update: 2026-06-03 temporary routing diagnostics in responses

### Summary of new work

Sono stati aggiunti due campi temporanei e user-facing per facilitare il test manuale del fallback provider:

- `initial_provider` — provider del primo tentativo, ricavato dalla cronologia attempt
- `routed` — `true` quando il provider corrente differisce dall'`initial_provider`

I campi sono stati esposti nella risposta `POST /api/v1/images/generations`, nella risposta `GET /api/v1/images/generations/{id}` e nel payload webhook outbound verso il client.

### Technical reasoning

Il sistema esponeva gia il provider corrente/finale, ma non rendeva immediatamente leggibile se fosse intervenuto un failover. Per il test manuale serviva un indicatore a colpo d'occhio. La soluzione scelta evita modifiche di schema e calcola il dato dalla cronologia `attempts()` sulla request:

- il provider iniziale viene preso dal primo attempt ordinato per `attempt_number`
- `routed` vale `true` solo se il provider attuale differisce davvero da quello iniziale

Questo evita falsi positivi nel caso di piu tentativi sullo stesso provider in futuri refactor.

### Impact assessment

- **Impatto API** — le risposte pubbliche aggiungono due campi diagnostici temporanei ma non cambiano la logica di fallback o i payload errore
- **Impatto sicurezza** — la review dedicata al delta non ha trovato finding nuovi; `initial_provider` e `routed` espongono solo diagnostica di routing, non segreti o metadata sensibili
- **Rischio residuo** — resta invariato il finding medium gia aperto sul fallback di `provider_403`; questi campi aiutano a osservarlo ma non lo risolvono

### Validation steps

- Letti i file effettivamente modificati per verificare che `initial_provider` e `routed` siano presenti in accepted resource, status resource e outbound webhook payload factory
- Eseguito `vendor/bin/sail bin pint --dirty --format agent` — passato
- Eseguito `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php tests/Feature/Http/Actions/v1/Image/GetActionTest.php tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php` — risultato verificato: `80 passed`, `250 assertions`
- Eseguita security review dedicata al delta — nessun finding nuovo; nessun review file aggiuntivo scritto
