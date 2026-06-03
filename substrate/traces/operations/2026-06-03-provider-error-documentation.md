---
status: completed
created_at: 2026-06-03
updated_at: 2026-06-03
files_edited:
  - substrate/traces/guides/2026-06-03-current-ai-provider-error-catalog.md
  - substrate/traces/operations/2026-06-03-provider-error-documentation.md
rationale:
  - Documentare in modo completo le famiglie di errore provider-side, di sistema e runtime per i quattro provider attualmente integrati (replicate, vertex, fal, openai), separando il comportamento verificato da codice dai fatti desunti dalla documentazione ufficiale.
  - Distinguere chiaramente i codici effettivamente emessi oggi dai driver correnti da quelli solo riconosciuti dal framework di health/fallback ma non ancora raggiungibili.
  - Fornire una mappatura pratica upstream-to-Envai per ogni provider, evidenziando dove il codice corrente collassa dettagli upstream e dove preserva granularità.
  - Catalogare le lacune documentali ufficiali di ogni provider che impediscono una mappatura completa degli errori.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-05-31-vertex-provider-for-nano-banana.md
  - substrate/traces/operations/2026-06-01-fal-provider-integration.md
  - substrate/traces/operations/2026-06-02-openai-direct-image-provider.md
  - app/Providers/AiServiceProvider.php:89-96
  - config/services.php:38-62
  - app/Services/AI/Helpers/ErrorNormalizer.php:24-84
  - app/Services/AI/Replicate/ReplicateProviderDriver.php:82-127,236-259
  - app/Services/AI/Fal/FalProviderDriver.php:71-110,242-340,112-188,415-463
  - app/Services/AI/Vertex/VertexProviderDriver.php:52-121,123-156,195-205
  - app/Services/AI/OpenAI/OpenAIProviderDriver.php:52-123,125-157,177-187
  - app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:455-499
  - app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:440-484
  - app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:277-466
  - app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:349-546
  - app/Jobs/AI/SubmitSynchronousImageGeneration.php:252-329
  - app/Services/AI/Helpers/DtoRehydrationHelper.php:82-119
  - app/Services/AI/Lifecycle/FallbackOrchestrator.php:27-125
  - app/Services/AI/Routing/ProviderHealthFailureCodes.php:7-52
  - https://replicate.com/docs/reference/error-codes
  - https://replicate.com/docs/topics/predictions/rate-limits
  - https://replicate.com/docs/topics/predictions/lifecycle
  - https://replicate.com/docs/topics/webhooks/verify-webhook
  - https://replicate.com/docs/topics/billing/prepaid-credit
  - https://fal.ai/docs/documentation/model-apis/request-errors
  - https://fal.ai/docs/documentation/model-apis/errors
  - https://fal.ai/docs/documentation/model-apis/inference/queue
  - https://fal.ai/docs/documentation/serverless/reliability/retries
  - https://fal.ai/docs/documentation/model-apis/concurrency-limits
  - https://fal.ai/docs/api-reference/platform-apis/authentication
  - https://cloud.google.com/vertex-ai/generative-ai/docs/model-reference/api-errors
  - https://cloud.google.com/vertex-ai/generative-ai/docs/reference/rest/v1/GenerateContentResponse
  - https://cloud.google.com/vertex-ai/generative-ai/docs/multimodal/process-blocked-responses
  - https://cloud.google.com/vertex-ai/generative-ai/docs/provisioned-throughput/error-code-429
  - https://ai.google.dev/gemini-api/docs/troubleshooting
  - https://developers.openai.com/api/docs/guides/error-codes
  - https://developers.openai.com/api/docs/guides/image-generation
  - https://developers.openai.com/api/docs/guides/rate-limits
  - https://developers.openai.com/api/docs/guides/safety-checks
  - https://developers.openai.com/api/docs/guides/moderation
---

# Summary of changes

Documentato il catalogo completo degli errori provider-side, di sistema e runtime per i quattro provider AI attualmente integrati (replicate, vertex, fal, openai). Il deliverable è una guida Markdown in italiano (`substrate/traces/guides/2026-06-03-current-ai-provider-error-catalog.md`) che cataloga: errori normalizzati Envai emessi oggi (layer condiviso, codici provider-specifici, codici ciclo di vita/job), errori upstream documentati ufficialmente da ogni provider, mappatura pratica provider-to-Envai con regole di collasso e preservazione, codici riconosciuti dal framework ma non emessi dai driver correnti, e lacune documentali ufficiali di ogni provider.

# Technical reasoning

Il codebase aveva una gestione degli errori distribuita su tre livelli -- ErrorNormalizer (condiviso), provider driver (submit/poll), e model driver (interpretLifecyclePayload/normalizeFailure) -- più un vocabolario di health/fallback in ProviderHealthFailureCodes e FallbackOrchestrator che riconosce più codici di quanti i driver correnti emettano. Senza una mappa centralizzata, era difficile per un engineer capire quali codici aspettarsi in produzione, quali scenari upstream producono quali codici Envai, e quali lacune esistono nella documentazione ufficiale dei provider.

La guida separa nettamente cinque sezioni per evitare confusione tra ciò che il codice emette oggi e ciò che il framework riconosce per robustezza futura. La sezione D documenta esplicitamente che codici come `provider_502`, `provider_401`, `safety_policy`, `quota_exceeded` sono riconosciuti dal fallback orchestrator ma irraggiungibili con i driver attuali perché l'ErrorNormalizer collassa tutti i 4xx in `provider_4xx` e tutti i 5xx in `provider_5xx`.

La sezione C fornisce una mappatura upstream-to-Envai per ogni provider con una tabella riepilogativa che copre i casi più comuni (E1000, E1001, E9825 per Replicate; `request_timeout`, `runner_scheduling_failure` per Fal; `error.code` numerico, `RESOURCE_EXHAUSTED`, safety block 2xx per Vertex; `invalid_api_key`, `rate_limit_exceeded`, `insufficient_quota` per OpenAI). Per ogni provider viene evidenziato dove il codice corrente perde granularità (es. Fal: tutti gli `error_type` specifici collassano in `provider_5xx` generico; Replicate: i codici `E####` non vengono estratti né mappati).

La sezione E documenta lacune ufficiali rilevanti per le operazioni: Replicate documenta HTTP 429 per rate limit base ma non il comportamento per credito esaurito; Fal documenta HTTP 429 per `concurrent_requests_limit` su richieste dirette ma non i dettagli body per auth fallita; Vertex documenta il percorso 2xx per safety block ma non copre esplicitamente scenari di bordo; OpenAI non specifica il comportamento dei safety check per le API immagini.

# Impact assessment

La guida è il riferimento canonico per chiunque debba comprendere, debuggare o estendere la gestione errori dei provider AI in Envai. Copre tutti i codici emessi oggi (30+ codici verificati da codice con riferimento file:line) e tutti i codici upstream documentati ufficialmente (30+ codici con URL delle fonti). Non modifica alcun file di codice -- è documentazione pura.

# Validation steps

- Letto e verificato ogni file di codice elencato nei riferimenti per confermare l'esatta emissione di ogni codice Envai documentato nella sezione A e nella sezione C.
- Letta la documentazione ufficiale di ogni provider alle URL elencate per verificare i codici upstream nella sezione B e per identificare le lacune documentali nella sezione E.
- Verificato in `app/Providers/AiServiceProvider.php:89-96` che i quattro provider documentati siano effettivamente quelli registrati.
- Verificato in `config/services.php:38-62` che le chiavi di configurazione corrispondano ai provider documentati.
- Controllato che la guida usi sentence case per i titoli, sia scritta in italiano, e segua le convenzioni Markdown del repository.
- Nessun security gate richiesto: operazione documentale pura senza modifiche al codice.
