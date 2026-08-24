---
status: completed
created_at: 2026-08-24
updated_at: 2026-08-24
files_edited:
  - apps/control-plane/routes/api.php
  - apps/control-plane/routes/console.php
  - apps/control-plane/bootstrap/app.php
  - apps/control-plane/config/envai.php
  - apps/control-plane/database/migrations/2026_08_24_000001_add_user_id_to_image_tables.php
  - apps/control-plane/database/migrations/2026_08_24_000002_add_usage_to_image_generation_requests_table.php
  - apps/control-plane/database/factories/ImageGenerationRequestRecordFactory.php
  - apps/control-plane/database/factories/ImageUploadRecordFactory.php
  - apps/control-plane/app/Actions/v1/Image/Generate.php
  - apps/control-plane/app/Actions/v1/Image/Get.php
  - apps/control-plane/app/Actions/v1/Image/Upload.php
  - apps/control-plane/app/Http/Requests/v1/Image/GenerateRequest.php
  - apps/control-plane/app/Http/Resources/v1/Image/ImageGenerationStatusResource.php
  - apps/control-plane/app/Models/ImageGenerationRequestRecord.php
  - apps/control-plane/app/Models/ImageUploadRecord.php
  - apps/control-plane/app/Services/AI/Lifecycle/ResultFinalizer.php
  - infra/edge/Caddyfile
  - apps/control-plane/tests/Feature/Http/Actions/v1/Image/AuthOwnershipTest.php
  - apps/control-plane/tests/Unit/Services/AI/Lifecycle/ResultFinalizerUsageTest.php
rationale: "Portare gli endpoint immagini in produzione richiedeva autenticazione api-key, ownership utente, tracciamento usage/costo e hardening anti-DoS; il gate env.local_testing non era una misura di sicurezza."
files_edited_extra:
  - packages/contracts/openapi.yaml
supporting_docs:
  - "YouTrack: ENVAS-16, ENVAS-17, ENVAS-18, ENVAS-19"
---

# Images API: autenticazione, ownership e usage tracking per produzione

## Summary of changes

Gli endpoint `/api/v1/images/*` del control plane passano dal gate `env.local_testing` all'autenticazione `auth:web,api-key`, con ownership `user_id` su `image_generation_requests` e `image_uploads`, tracciamento idempotente di usage e costo (`usage` jsonb, `cost_usd`, `duration_ms`) nel lifecycle, throttle per route, quota disco atomica per utente sugli upload e pruning orario riattivato.

## Technical reasoning

Il gruppo immagini era l'unico senza auth: la sicurezza poggiava solo sul 404 in ambiente non-local, quindi qualsiasi misconfigurazione di `APP_ENV` lo avrebbe reso pubblico. La proposta della solution-architect ha escluso una tabella usage dedicata (duplicherebbe il lifecycle di `image_generation_requests`) in favore di colonne aggregate sulla request stessa, ricalcolate in modo sostitutivo dagli attempt dentro l'update condizionale esistente: callback duplicati, retry e fallback multi-attempt non raddoppiano mai il costo, e valute miste lasciano `cost_usd` a null invece di inventare conversioni FX.

Le due security review hanno prodotto tre correzioni:

1. Existence leak: i validator di `GenerateRequest` facevano lookup non scoped con messaggi distinti per assente/scaduto/file mancante; ora il lookup è scoped per utente e assente/altrui/legacy/scaduto restituiscono lo stesso `Upload record not found.`
2. DoS da upload: endpoint da 10 MB senza limiti e pruning disabilitato; aggiunti `throttle:20,1` (uploads) e `throttle:30,1` (generations), quota atomica per utente (200 MB default, lock Redis con scrittura record sotto lock e cleanup su errore), `PruneExpiredArtifacts` schedulato hourly e renderer JSON per il 429.
3. Quota non atomica: il lock v1 veniva rilasciato prima della scrittura; ora check quota + scrittura file + create del record avvengono sotto lo stesso lock distribuito, con cancellazione del file su fallimento.

Scelte conservate dai requisiti originali: i record legacy con `user_id NULL` restano inaccessibili via API (404), nessun backfill; i webhook provider continuano a usare il `callback_token` degli attempt.

## Impact assessment

- Breaking per chi chiamava le route immagini senza token: ora 401. Il gate env locale resta solo sulla route di test `/v1/tests/images/generate`.
- Edge Caddyfile instrada `/api/v1/images*` al control plane.
- Nuova config `envai.images.upload_quota_bytes`; nuove colonne richiedono `make migrate` al deploy.
- I job asincroni non serializzano user né JWT; l'owner si risolve dalla request.
- Restano aperti (nota, fuori scope): storage locale degli upload non condiviso tra più istanze, assenza di idempotency-key su Generate, nessun rate limit dedicato per api key oltre al throttler standard.

## Validation steps

- Diff ispezionato indipendentemente dall'orchestrator a ogni incremento (nessun file fuori ambito).
- `make pint`: PASS a ogni iterazione.
- `make test-laravel`: 1637 passed, 5166 assertions, 1 risky preesistente (fuori delta).
- Quality gate incrementale: PASS a ogni checkpoint (cursor finale `36d068f0`, hash diff cumulativo verificato sul worktree).
- Security review dedicata cumulativa: FAIL v1 (2 finding), FAIL v2 (1 finding), PASS v3 sul package frozen `36d068f0...`.

## Update 2026-08-24: allineamento contratto OpenAPI

### Summary of new work

`packages/contracts/openapi.yaml` allineato al codice: le quattro route `/images/*` ora documentano `session` + `bearerAuth` (stesso pattern delle altre risorse autenticate), con 401/429 dove implementati; rimosse le descrizioni `No authentication` / `env.local_testing`; `/tests/images/generate` corretta da 403 a 404 fuori ambiente (comportamento reale del middleware); `ImageGenerationStatusRecord` esteso con `usage` (`ImageUsage`: schema_version, attempts_total, attempts_priced), `cost_usd` e `duration_ms` opzionali; quota upload e ownership documentate; `info.version` bumped a 1.1.0.

### Technical reasoning specific to the update

Il contratto descriveva lo stato pre-produzione (`security: []`, gate ambientale) e sarebbe stato fuorviante per i client. Il pattern security usato replica le sezioni workspaces/chats esistenti; lo schema `session` era già definito nei components.

### Impact assessment

Nessun codice eseguibile toccato: solo il contratto (delta verificato con `git diff --stat`). I consumatori che integravano sulle route immagini senza token devono migrare a bearer api key dalla versione 1.1.0.

### Validation steps

- `python3 yaml.safe_load`: OK, version 1.1.0, 34 path.
- Grep: unica occorrenza residua di `security: []` nelle sezioni immagini su `/tests/images/generate`; nessun riferimento residuo a `env.local_testing` o 403 nelle route `/images/*`.
- Quality gate diretto: contenuto non eseguibile, validazione nativa YAML effettuata, test N/A giustificati. PASS.
- Security: delta documentale puro, nessuna superficie eseguibile nuova; il verdetto PASS v3 sul codice resta valido.
